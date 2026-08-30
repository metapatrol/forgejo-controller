package controller

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/forge-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forge-operator/internal/clients"
	"forgejo.metapatrol.local/platform/forge-operator/internal/operator"
)

const forgeFinalizerName = "forge.metapatrol.com/forge-cleanup"

// OrganizationReconciler reconciles a Organization object.
type OrganizationReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=organizations,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=organizations/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=organizations/finalizers,verbs=update

func (r *OrganizationReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var org forgev1alpha1.Organization
	if err := r.Get(ctx, req.NamespacedName, &org); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Handle deletion
	if !org.DeletionTimestamp.IsZero() {
		return r.handleOrgDeletion(ctx, &org)
	}

	// The claim comes before the finalizer, and that order is the whole safety
	// of this: a resource that loses must not carry one. If it did, removing the
	// duplicate manifest would run its deletion path and delete the real Forgejo
	// object — which belongs to the winner, not to it.
	var contenders forgev1alpha1.OrganizationList
	if err := r.List(ctx, &contenders); err != nil {
		return ctrl.Result{}, err
	}
	if owner, mine := claimIsOurs(&org, itemPtrs(contenders.Items)); !mine {
		org.Status.LastError = claimConflictMessage(owner)
		if controllerutil.RemoveFinalizer(&org, forgeFinalizerName) {
			if err := r.Update(ctx, &org); err != nil {
				return ctrl.Result{}, err
			}
		}
		if statusErr := r.setOrgStatus(ctx, &org, phaseError, claimConflictMessage(owner)); statusErr != nil {
			logger.Error(statusErr, "failed to update Organization status")
		}
		org.Status.RetryCount++
		return ctrl.Result{RequeueAfter: requeueBackoff(org.Status.RetryCount)}, nil
	}

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&org, forgeFinalizerName) {
		controllerutil.AddFinalizer(&org, forgeFinalizerName)
		if err := r.Update(ctx, &org); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, &org)
	if err != nil {
		if forgejoNotReady(err) {
			logger.Info("the bound Forgejo has not reconciled yet, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		// What is left is configuration: the instance does not exist, or this
		// namespace may not bind to it. Requeuing quietly would leave that
		// invisible in `kubectl get`.
		org.Status.RetryCount++
		org.Status.LastError = fmt.Sprintf("resolving the bound Forgejo: %v", err)
		if statusErr := r.setOrgStatus(ctx, &org, phaseError, fmt.Sprintf("resolving the bound Forgejo: %v", err)); statusErr != nil {
			logger.Error(statusErr, "failed to update Organization status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(org.Status.RetryCount)}, nil
	}

	spec := forgejoAdapter.OrgSpec{
		Name:        org.Name,
		DisplayName: org.Spec.DisplayName,
		Visibility:  org.Spec.Visibility,
		Description: org.Spec.Description,
		Website:     org.Spec.Website,
		Location:    org.Spec.Location,
		Email:       org.Spec.Email,
	}

	result, err := forgeClient.EnsureOrg(ctx, spec)
	if err != nil {
		logger.Error(err, "failed to ensure Forgejo organization", "org", org.Name)
		org.Status.RetryCount++
		org.Status.LastError = err.Error()
		if statusErr := r.setOrgStatus(ctx, &org, phaseError, fmt.Sprintf("EnsureOrg failed: %v", err)); statusErr != nil {
			logger.Error(statusErr, "failed to update Organization status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(org.Status.RetryCount)}, nil
	}

	// Forgejo accepts a visibility change on an organisation that already exists
	// and does not make it — it answers 200 and leaves it alone. Reporting Ready
	// there would claim the spec was met when it was not, the same way a
	// default branch that does not exist would. It applies at creation, so this
	// only ever concerns an organisation adopted or created with another value.
	if org.Spec.Visibility != "" && result.Visibility != "" && result.Visibility != org.Spec.Visibility {
		msg := fmt.Sprintf("spec.visibility is %q but the organization is %q: Forgejo applies visibility when an organization is created and ignores it afterwards",
			org.Spec.Visibility, result.Visibility)
		org.Status.RetryCount++
		org.Status.LastError = msg
		if statusErr := r.setOrgStatus(ctx, &org, phaseError, msg); statusErr != nil {
			logger.Error(statusErr, "failed to update Organization status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(org.Status.RetryCount)}, nil
	}

	logger.Info("Organization synced", "name", org.Name)

	org.Status.RetryCount = 0
	org.Status.LastError = ""
	if err := r.setOrgStatus(ctx, &org, phaseReady, "Organization synced successfully"); err != nil {
		return ctrl.Result{}, err
	}

	var orgList forgev1alpha1.OrganizationList
	if err := r.List(ctx, &orgList); err == nil {
		operator.SetManagedObjects("Organization", len(orgList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *OrganizationReconciler) handleOrgDeletion(ctx context.Context, org *forgev1alpha1.Organization) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(org, forgeFinalizerName) {
		if org.Spec.DeletionPolicy == forgev1alpha1.DeletionPolicyDelete {
			fc, err := forgeClientFor(ctx, r.Client, r.Clients, org)
			if err == nil {
				if delErr := fc.DeleteOrg(ctx, org.Name); delErr != nil {
					logger.Error(delErr, "failed to delete Forgejo organization, continuing with finalizer removal", "org", org.Name)
				}
			} else {
				logger.Error(err, "Forgejo client not ready during deletion, continuing with finalizer removal", "org", org.Name)
			}
		}
		controllerutil.RemoveFinalizer(org, forgeFinalizerName)
		if err := r.Update(ctx, org); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (r *OrganizationReconciler) setOrgStatus(ctx context.Context, org *forgev1alpha1.Organization, phase, message string) error {
	now := metav1.Now()
	org.Status.Phase = phase
	org.Status.LastSyncedAt = &now
	// RetryCount and LastError are set by the caller before invoking setOrgStatus.

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: org.Generation,
		LastTransitionTime: now,
	}
	if phase == phaseReady {
		condition.Status = metav1.ConditionTrue
		condition.Reason = "Synced"
		condition.Message = message
	} else {
		condition.Status = metav1.ConditionFalse
		condition.Reason = "SyncFailed"
		condition.Message = message
	}
	meta.SetStatusCondition(&org.Status.Conditions, condition)

	var latest forgev1alpha1.Organization
	if err := r.Get(ctx, client.ObjectKeyFromObject(org), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = org.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *OrganizationReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgev1alpha1.Organization{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		// A change to the instance has to reach what is bound to it. Without this
		// a tightened spec.allowedFrom, a rotated credential or a moved URL
		// takes effect only on resources that happen to change afterwards.
		// Filtered on generation, so the instance's own status writes — one per
		// reconcile — do not wake everything.
		Watches(
			&forgev1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.organizationsForForgejo),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("organization").
		Complete(r)
}

// organizationsForForgejo enqueues the Organizations bound to a changed Forgejo.
func (r *OrganizationReconciler) organizationsForForgejo(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgev1alpha1.OrganizationList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	return boundToForgejo(itemPtrs(list.Items), client.ObjectKeyFromObject(obj))
}

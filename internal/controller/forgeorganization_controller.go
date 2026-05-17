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
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
)

const forgeFinalizerName = "metapatrol.local/forge-cleanup"

// ForgeOrganizationReconciler reconciles a ForgeOrganization object.
type ForgeOrganizationReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeorganizations,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeorganizations/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeorganizations/finalizers,verbs=update

func (r *ForgeOrganizationReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var org platformv1alpha1.ForgeOrganization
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

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&org, forgeFinalizerName) {
		controllerutil.AddFinalizer(&org, forgeFinalizerName)
		if err := r.Update(ctx, &org); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	forgeClient, err := r.Clients.Forgejo()
	if err != nil {
		logger.Info("Forgejo client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	spec := forgejoAdapter.OrgSpec{
		Name:        org.Name,
		DisplayName: org.Spec.DisplayName,
		Visibility:  org.Spec.Visibility,
	}

	if err := forgeClient.EnsureOrg(ctx, spec); err != nil {
		logger.Error(err, "failed to ensure Forgejo organization", "org", org.Name)
		org.Status.RetryCount++
		org.Status.LastError = err.Error()
		if statusErr := r.setOrgStatus(ctx, &org, phaseError, fmt.Sprintf("EnsureOrg failed: %v", err)); statusErr != nil {
			logger.Error(statusErr, "failed to update ForgeOrganization status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(org.Status.RetryCount)}, nil
	}

	logger.Info("ForgeOrganization synced", "name", org.Name)

	org.Status.RetryCount = 0
	org.Status.LastError = ""
	if err := r.setOrgStatus(ctx, &org, phaseReady, "Organization synced successfully"); err != nil {
		return ctrl.Result{}, err
	}

	var orgList platformv1alpha1.ForgeOrganizationList
	if err := r.List(ctx, &orgList); err == nil {
		operator.SetManagedObjects("ForgeOrganization", len(orgList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *ForgeOrganizationReconciler) handleOrgDeletion(ctx context.Context, org *platformv1alpha1.ForgeOrganization) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(org, forgeFinalizerName) {
		if org.Spec.DeletionPolicy == platformv1alpha1.DeletionPolicyDelete {
			fc, err := r.Clients.Forgejo()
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

func (r *ForgeOrganizationReconciler) setOrgStatus(ctx context.Context, org *platformv1alpha1.ForgeOrganization, phase, message string) error {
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

	var latest platformv1alpha1.ForgeOrganization
	if err := r.Get(ctx, client.ObjectKeyFromObject(org), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = org.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *ForgeOrganizationReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.ForgeOrganization{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("forgeorganization").
		Complete(r)
}

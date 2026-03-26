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
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
)

const teamMemberFinalizerName = "metapatrol.local/teammember-cleanup"

// TeamMemberReconciler reconciles a TeamMember object.
type TeamMemberReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=teammembers,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=teammembers/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=teammembers/finalizers,verbs=update

func (r *TeamMemberReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var member platformv1alpha1.TeamMember
	if err := r.Get(ctx, req.NamespacedName, &member); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Handle deletion
	if !member.DeletionTimestamp.IsZero() {
		return r.handleMemberDeletion(ctx, &member)
	}

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&member, teamMemberFinalizerName) {
		controllerutil.AddFinalizer(&member, teamMemberFinalizerName)
		if err := r.Update(ctx, &member); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	// Look up PlatformUser by userRef
	var platformUser platformv1alpha1.PlatformUser
	if err := r.Get(ctx, client.ObjectKey{Name: member.Spec.UserRef}, &platformUser); err != nil {
		if apierrors.IsNotFound(err) {
			logger.Info("PlatformUser not found, waiting", "userRef", member.Spec.UserRef)
			if statusErr := r.setStatus(ctx, &member, phaseWaiting, fmt.Sprintf("waiting for PlatformUser %q to be created", member.Spec.UserRef)); statusErr != nil {
				logger.Error(statusErr, "failed to update TeamMember status")
			}
			return ctrl.Result{RequeueAfter: requeueBackoff(member.Status.RetryCount)}, nil
		}
		return ctrl.Result{}, err
	}

	// Check if PlatformUser is ready
	if platformUser.Status.Phase != phaseReady {
		logger.Info("PlatformUser not ready, waiting",
			"userRef", member.Spec.UserRef,
			"phase", platformUser.Status.Phase)
		if statusErr := r.setStatus(ctx, &member, phaseWaiting, fmt.Sprintf("waiting for PlatformUser %q to become Ready (current: %s)", member.Spec.UserRef, platformUser.Status.Phase)); statusErr != nil {
			logger.Error(statusErr, "failed to update TeamMember status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(member.Status.RetryCount)}, nil
	}

	forgeClient, err := r.Clients.Forgejo()
	if err != nil {
		logger.Info("Forgejo client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	username := platformUser.Spec.Username

	// --- Forgejo: org membership ---
	if err := forgeClient.EnsureOrgMembership(ctx, member.Spec.OrganizationRef, username); err != nil {
		return r.fail(ctx, &member, fmt.Sprintf("EnsureOrgMembership failed: %v", err))
	}

	// --- Forgejo: team membership ---
	if member.Spec.Team != "" {
		if err := forgeClient.EnsureTeamMembership(ctx, member.Spec.OrganizationRef, member.Spec.Team, username); err != nil {
			return r.fail(ctx, &member, fmt.Sprintf("EnsureTeamMembership failed: %v", err))
		}
	}

	logger.Info("TeamMember synced", "userRef", member.Spec.UserRef, "org", member.Spec.OrganizationRef)

	member.Status.RetryCount = 0
	member.Status.LastError = ""
	if err := r.setStatus(ctx, &member, phaseReady, "Member synced successfully"); err != nil {
		return ctrl.Result{}, err
	}

	var memberList platformv1alpha1.TeamMemberList
	if err := r.List(ctx, &memberList); err == nil {
		operator.SetManagedObjects("TeamMember", len(memberList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *TeamMemberReconciler) fail(ctx context.Context, member *platformv1alpha1.TeamMember, message string) (ctrl.Result, error) {
	member.Status.RetryCount++
	member.Status.LastError = message
	_ = r.setStatus(ctx, member, phaseError, message)
	return ctrl.Result{RequeueAfter: requeueBackoff(member.Status.RetryCount)}, nil
}

func (r *TeamMemberReconciler) setStatus(
	ctx context.Context,
	member *platformv1alpha1.TeamMember,
	phase, message string,
) error {
	now := metav1.Now()
	member.Status.Phase = phase
	member.Status.LastSyncedAt = &now

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: member.Generation,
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
	meta.SetStatusCondition(&member.Status.Conditions, condition)

	return r.Status().Update(ctx, member)
}

func (r *TeamMemberReconciler) handleMemberDeletion(ctx context.Context, member *platformv1alpha1.TeamMember) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(member, teamMemberFinalizerName) {
		if member.Spec.DeletionPolicy == platformv1alpha1.DeletionPolicyDelete {
			// Look up PlatformUser to get the username
			var platformUser platformv1alpha1.PlatformUser
			username := ""
			if err := r.Get(ctx, client.ObjectKey{Name: member.Spec.UserRef}, &platformUser); err == nil {
				username = platformUser.Spec.Username
			} else {
				logger.Info("PlatformUser not found during deletion, skipping org membership removal",
					"userRef", member.Spec.UserRef)
			}

			if username != "" {
				fc, err := r.Clients.Forgejo()
				if err == nil {
					if rmErr := fc.RemoveOrgMember(ctx, member.Spec.OrganizationRef, username); rmErr != nil {
						logger.Error(rmErr, "failed to remove Forgejo org membership, continuing with finalizer removal",
							"org", member.Spec.OrganizationRef, "username", username)
					}
				} else {
					logger.Error(err, "Forgejo client not ready during deletion, continuing with finalizer removal",
						"userRef", member.Spec.UserRef)
				}
			}
		}

		controllerutil.RemoveFinalizer(member, teamMemberFinalizerName)
		if err := r.Update(ctx, member); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (r *TeamMemberReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.TeamMember{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("teammember").
		Complete(r)
}

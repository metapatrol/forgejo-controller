package controller

import (
	"context"
	"fmt"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	mmAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mattermost"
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
		return ctrl.Result{}, nil
	}

	forgeClient, err := r.Clients.Forgejo()
	if err != nil {
		logger.Info("Forgejo client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	mmClient, err := r.Clients.Mattermost()
	if err != nil {
		logger.Info("Mattermost client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	status := member.Status

	// --- Forgejo: ensure user exists ---
	created, err := forgeClient.EnsureUser(ctx, forgejoAdapter.UserSpec{
		LoginName: member.Spec.Username,
		Email:     member.Spec.Email,
		FullName:  member.Spec.FullName,
		Password:  generateInitialPassword(member.Spec.Username),
	})
	if err != nil {
		return r.fail(ctx, &member, fmt.Sprintf("EnsureUser failed: %v", err))
	}
	status.ForgeUserCreated = created

	// --- Forgejo: org membership ---
	if member.Spec.ForgeOrganization != "" {
		if err := forgeClient.EnsureOrgMembership(ctx, member.Spec.ForgeOrganization, member.Spec.Username); err != nil {
			return r.fail(ctx, &member, fmt.Sprintf("EnsureOrgMembership failed: %v", err))
		}
	}

	// --- Forgejo: SSH key ---
	if member.Spec.SSHPublicKey != "" {
		keyTitle := fmt.Sprintf("%s-operator-managed", member.Spec.Username)
		if err := forgeClient.EnsureSSHKey(ctx, member.Spec.Username, keyTitle, member.Spec.SSHPublicKey); err != nil {
			return r.fail(ctx, &member, fmt.Sprintf("EnsureSSHKey failed: %v", err))
		}
	}

	// --- Mattermost: ensure user exists ---
	mmUserID, err := mmClient.EnsureUser(ctx, mmAdapter.UserSpec{
		Username:  member.Spec.Username,
		Email:     member.Spec.Email,
		FirstName: member.Spec.FullName,
		Password:  generateInitialPassword(member.Spec.Username),
	})
	if err != nil {
		return r.fail(ctx, &member, fmt.Sprintf("Mattermost EnsureUser failed: %v", err))
	}
	status.MattermostUserID = mmUserID

	// --- Mattermost: team membership ---
	if member.Spec.MattermostTeam != "" {
		if err := mmClient.EnsureTeamMembership(ctx, member.Spec.MattermostTeam, mmUserID); err != nil {
			return r.fail(ctx, &member, fmt.Sprintf("EnsureTeamMembership failed: %v", err))
		}
	}

	logger.Info("TeamMember synced", "username", member.Spec.Username)

	member.Status.RetryCount = 0
	member.Status.LastError = ""
	if err := r.setStatus(ctx, &member, phaseReady, "Member synced successfully", status.ForgeUserCreated, status.MattermostUserID); err != nil {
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
	_ = r.setStatus(ctx, member, phaseError, message, member.Status.ForgeUserCreated, member.Status.MattermostUserID)
	return ctrl.Result{RequeueAfter: requeueBackoff(member.Status.RetryCount)}, nil
}

func (r *TeamMemberReconciler) setStatus(
	ctx context.Context,
	member *platformv1alpha1.TeamMember,
	phase, message string,
	forgeUserCreated bool,
	mmUserID string,
) error {
	now := metav1.Now()
	member.Status.Phase = phase
	member.Status.LastSyncedAt = &now
	member.Status.ForgeUserCreated = forgeUserCreated
	if mmUserID != "" {
		member.Status.MattermostUserID = mmUserID
	}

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
			fc, err := r.Clients.Forgejo()
			if err == nil {
				if member.Spec.ForgeOrganization != "" {
					if rmErr := fc.RemoveOrgMember(ctx, member.Spec.ForgeOrganization, member.Spec.Username); rmErr != nil {
						logger.Error(rmErr, "failed to remove Forgejo org membership, continuing with finalizer removal",
							"org", member.Spec.ForgeOrganization, "username", member.Spec.Username)
					}
				}
			} else {
				logger.Error(err, "Forgejo client not ready during deletion, continuing with finalizer removal",
					"username", member.Spec.Username)
			}

			mm, mmErr := r.Clients.Mattermost()
			if mmErr == nil {
				if member.Status.MattermostUserID != "" {
					if deactErr := mm.DeactivateUser(ctx, member.Status.MattermostUserID); deactErr != nil {
						logger.Error(deactErr, "failed to deactivate Mattermost user, continuing with finalizer removal",
							"userID", member.Status.MattermostUserID)
					}
				}
			} else {
				logger.Error(mmErr, "Mattermost client not ready during deletion, continuing with finalizer removal",
					"username", member.Spec.Username)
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
		For(&platformv1alpha1.TeamMember{}).
		Named("teammember").
		Complete(r)
}

// generateInitialPassword generates a deterministic initial password.
// The user must change it on first login.
func generateInitialPassword(username string) string {
	// Simple deterministic password; real implementations should use a proper secret or SSO.
	return fmt.Sprintf("Change-Me-%s-1!", username)
}



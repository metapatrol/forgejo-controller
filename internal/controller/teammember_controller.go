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

	// Adding the user to the team is the authoritative grant of org membership in Forgejo —
	// there is no separate "org membership" call.
	if err := forgeClient.EnsureTeamMembership(ctx, member.Spec.OrganizationRef, member.Spec.Team, username); err != nil {
		return r.fail(ctx, &member, fmt.Sprintf("EnsureTeamMembership failed: %v", err))
	}

	logger.Info("TeamMember synced", "userRef", member.Spec.UserRef, "org", member.Spec.OrganizationRef, "team", member.Spec.Team)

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

	var latest platformv1alpha1.TeamMember
	if err := r.Get(ctx, client.ObjectKeyFromObject(member), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = member.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *TeamMemberReconciler) handleMemberDeletion(ctx context.Context, member *platformv1alpha1.TeamMember) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(member, teamMemberFinalizerName) {
		if member.Spec.DeletionPolicy == platformv1alpha1.DeletionPolicyDelete {
			// Resolve PlatformUser to get the Forgejo username.
			var platformUser platformv1alpha1.PlatformUser
			username := ""
			if err := r.Get(ctx, client.ObjectKey{Name: member.Spec.UserRef}, &platformUser); err == nil {
				username = platformUser.Spec.Username
			} else {
				logger.Info("PlatformUser not found during deletion, skipping team membership removal",
					"userRef", member.Spec.UserRef)
			}

			if username != "" {
				fc, err := r.Clients.Forgejo()
				if err == nil {
					if rmErr := fc.RemoveTeamMembership(ctx, member.Spec.OrganizationRef, member.Spec.Team, username); rmErr != nil {
						logger.Error(rmErr, "failed to remove Forgejo team membership, continuing with finalizer removal",
							"org", member.Spec.OrganizationRef, "team", member.Spec.Team, "username", username)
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
		Watches(
			&platformv1alpha1.PlatformUser{},
			handler.EnqueueRequestsFromMapFunc(r.findMembersForUser),
		).
		Watches(
			&platformv1alpha1.ForgeTeam{},
			handler.EnqueueRequestsFromMapFunc(r.findMembersForTeam),
		).
		Named("teammember").
		Complete(r)
}

// findMembersForUser returns reconcile requests for all TeamMembers whose
// spec.userRef points at the given PlatformUser. This unblocks TeamMembers that
// were waiting for a missing or not-yet-Ready PlatformUser without depending on
// the exponential backoff retry interval.
func (r *TeamMemberReconciler) findMembersForUser(ctx context.Context, obj client.Object) []ctrl.Request {
	var members platformv1alpha1.TeamMemberList
	if err := r.List(ctx, &members); err != nil {
		return nil
	}
	userRef := obj.GetName()
	var requests []ctrl.Request
	for _, m := range members.Items {
		if m.Spec.UserRef == userRef {
			requests = append(requests, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&m)})
		}
	}
	return requests
}

// findMembersForTeam returns reconcile requests for all TeamMembers that
// reference the given ForgeTeam (matched by the team's effective Forgejo name —
// spec.name if set, otherwise metadata.name — and its organizationRef).
func (r *TeamMemberReconciler) findMembersForTeam(ctx context.Context, obj client.Object) []ctrl.Request {
	team, ok := obj.(*platformv1alpha1.ForgeTeam)
	if !ok {
		return nil
	}
	var members platformv1alpha1.TeamMemberList
	if err := r.List(ctx, &members); err != nil {
		return nil
	}
	teamName := team.TeamName()
	orgRef := team.Spec.OrganizationRef
	var requests []ctrl.Request
	for _, m := range members.Items {
		if m.Spec.Team == teamName && m.Spec.OrganizationRef == orgRef {
			requests = append(requests, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&m)})
		}
	}
	return requests
}

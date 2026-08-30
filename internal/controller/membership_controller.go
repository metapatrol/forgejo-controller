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
	"forgejo.metapatrol.local/platform/forge-operator/internal/clients"
	"forgejo.metapatrol.local/platform/forge-operator/internal/operator"
)

const teamMemberFinalizerName = "forge.metapatrol.com/membership-cleanup"

// MembershipReconciler reconciles a Membership object.
type MembershipReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=memberships,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=memberships/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=memberships/finalizers,verbs=update

func (r *MembershipReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var member forgev1alpha1.Membership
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

	// The claim comes before the finalizer, and that order is the whole safety
	// of this: a resource that loses must not carry one. If it did, removing the
	// duplicate manifest would run its deletion path and delete the real Forgejo
	// object — which belongs to the winner, not to it.
	var contenders forgev1alpha1.MembershipList
	if err := r.List(ctx, &contenders); err != nil {
		return ctrl.Result{}, err
	}
	if owner, mine := claimIsOurs(&member, itemPtrs(contenders.Items)); !mine {
		member.Status.LastError = claimConflictMessage(owner)
		if controllerutil.RemoveFinalizer(&member, teamMemberFinalizerName) {
			if err := r.Update(ctx, &member); err != nil {
				return ctrl.Result{}, err
			}
		}
		if statusErr := r.setStatus(ctx, &member, phaseError, claimConflictMessage(owner)); statusErr != nil {
			logger.Error(statusErr, "failed to update Membership status")
		}
		member.Status.RetryCount++
		return ctrl.Result{RequeueAfter: requeueBackoff(member.Status.RetryCount)}, nil
	}

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&member, teamMemberFinalizerName) {
		controllerutil.AddFinalizer(&member, teamMemberFinalizerName)
		if err := r.Update(ctx, &member); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	// Look up User by userRef
	var user forgev1alpha1.User
	if err := r.Get(ctx, client.ObjectKey{Namespace: member.Namespace, Name: member.Spec.UserRef}, &user); err != nil {
		if apierrors.IsNotFound(err) {
			logger.Info("User not found, waiting", "userRef", member.Spec.UserRef)
			if statusErr := r.setStatus(ctx, &member, phaseWaiting, fmt.Sprintf("waiting for User %q to be created", member.Spec.UserRef)); statusErr != nil {
				logger.Error(statusErr, "failed to update Membership status")
			}
			return ctrl.Result{RequeueAfter: requeueBackoff(member.Status.RetryCount)}, nil
		}
		return ctrl.Result{}, err
	}

	// Check if User is ready
	if user.Status.Phase != phaseReady {
		logger.Info("User not ready, waiting",
			"userRef", member.Spec.UserRef,
			"phase", user.Status.Phase)
		if statusErr := r.setStatus(ctx, &member, phaseWaiting, fmt.Sprintf("waiting for User %q to become Ready (current: %s)", member.Spec.UserRef, user.Status.Phase)); statusErr != nil {
			logger.Error(statusErr, "failed to update Membership status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(member.Status.RetryCount)}, nil
	}

	forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, &member)
	if err != nil {
		if forgejoNotReady(err) {
			logger.Info("the bound Forgejo has not reconciled yet, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		// What is left is configuration: the instance does not exist, or this
		// namespace may not bind to it. Requeuing quietly would leave that
		// invisible in `kubectl get`.
		return r.fail(ctx, &member, fmt.Sprintf("resolving the bound Forgejo: %v", err))
	}

	username := user.Spec.Username

	// Adding the user to the team is the authoritative grant of org membership in Forgejo —
	// there is no separate "org membership" call.
	if err := forgeClient.EnsureTeamMembership(ctx, member.Spec.OrganizationRef, member.Spec.Team, username); err != nil {
		return r.fail(ctx, &member, fmt.Sprintf("EnsureTeamMembership failed: %v", err))
	}

	// Visibility is a separate call, and only made when declared — Forgejo's
	// default is private and flipping it unasked would expose a membership.
	if member.Spec.Public != nil {
		if err := forgeClient.SetOrgMembershipVisibility(ctx, member.Spec.OrganizationRef, username, *member.Spec.Public); err != nil {
			return r.fail(ctx, &member, fmt.Sprintf("setting membership visibility failed: %v", err))
		}
	}

	logger.Info("Membership synced", "userRef", member.Spec.UserRef, "org", member.Spec.OrganizationRef, "team", member.Spec.Team)

	member.Status.RetryCount = 0
	member.Status.LastError = ""
	if err := r.setStatus(ctx, &member, phaseReady, "Member synced successfully"); err != nil {
		return ctrl.Result{}, err
	}

	var memberList forgev1alpha1.MembershipList
	if err := r.List(ctx, &memberList); err == nil {
		operator.SetManagedObjects("Membership", len(memberList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *MembershipReconciler) fail(ctx context.Context, member *forgev1alpha1.Membership, message string) (ctrl.Result, error) {
	member.Status.RetryCount++
	member.Status.LastError = message
	_ = r.setStatus(ctx, member, phaseError, message)
	return ctrl.Result{RequeueAfter: requeueBackoff(member.Status.RetryCount)}, nil
}

func (r *MembershipReconciler) setStatus(
	ctx context.Context,
	member *forgev1alpha1.Membership,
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

	var latest forgev1alpha1.Membership
	if err := r.Get(ctx, client.ObjectKeyFromObject(member), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = member.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *MembershipReconciler) handleMemberDeletion(ctx context.Context, member *forgev1alpha1.Membership) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(member, teamMemberFinalizerName) {
		if member.Spec.DeletionPolicy == forgev1alpha1.DeletionPolicyDelete {
			// Resolve User to get the Forgejo username.
			var user forgev1alpha1.User
			username := ""
			if err := r.Get(ctx, client.ObjectKey{Namespace: member.Namespace, Name: member.Spec.UserRef}, &user); err == nil {
				username = user.Spec.Username
			} else {
				logger.Info("User not found during deletion, skipping team membership removal",
					"userRef", member.Spec.UserRef)
			}

			if username != "" {
				fc, err := forgeClientFor(ctx, r.Client, r.Clients, member)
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

func (r *MembershipReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgev1alpha1.Membership{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(
			&forgev1alpha1.User{},
			handler.EnqueueRequestsFromMapFunc(r.findMembersForUser),
		).
		Watches(
			&forgev1alpha1.Team{},
			handler.EnqueueRequestsFromMapFunc(r.findMembersForTeam),
		).
		// A change to the instance has to reach what is bound to it. Without this
		// a tightened spec.allowedFrom, a rotated credential or a moved URL
		// takes effect only on resources that happen to change afterwards.
		// Filtered on generation, so the instance's own status writes — one per
		// reconcile — do not wake everything.
		Watches(
			&forgev1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.membershipsForForgejo),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("membership").
		Complete(r)
}

// findMembersForUser returns reconcile requests for all Memberships whose
// spec.userRef points at the given User. This unblocks Memberships that
// were waiting for a missing or not-yet-Ready User without depending on
// the exponential backoff retry interval.
func (r *MembershipReconciler) findMembersForUser(ctx context.Context, obj client.Object) []ctrl.Request {
	var members forgev1alpha1.MembershipList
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

// findMembersForTeam returns reconcile requests for all Memberships that
// reference the given Team (matched by the team's effective Forgejo name —
// spec.name if set, otherwise metadata.name — and its organizationRef).
func (r *MembershipReconciler) findMembersForTeam(ctx context.Context, obj client.Object) []ctrl.Request {
	team, ok := obj.(*forgev1alpha1.Team)
	if !ok {
		return nil
	}
	var members forgev1alpha1.MembershipList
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

// membershipsForForgejo enqueues the Memberships bound to a changed Forgejo.
func (r *MembershipReconciler) membershipsForForgejo(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgev1alpha1.MembershipList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	return boundToForgejo(itemPtrs(list.Items), client.ObjectKeyFromObject(obj))
}

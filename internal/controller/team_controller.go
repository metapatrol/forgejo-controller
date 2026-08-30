package controller

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"

	fjAdapter "forgejo.metapatrol.local/platform/forge-operator/internal/adapters/forgejo"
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

const requeueNotReady = 10 * time.Second

// TeamReconciler reconciles a Team object.
type TeamReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=teams,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=teams/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=teams/finalizers,verbs=update

func (r *TeamReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var team forgev1alpha1.Team
	if err := r.Get(ctx, req.NamespacedName, &team); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Handle deletion
	if !team.DeletionTimestamp.IsZero() {
		return r.handleTeamDeletion(ctx, &team)
	}

	// The claim comes before the finalizer, and that order is the whole safety
	// of this: a resource that loses must not carry one. If it did, removing the
	// duplicate manifest would run its deletion path and delete the real Forgejo
	// object — which belongs to the winner, not to it.
	var contenders forgev1alpha1.TeamList
	if err := r.List(ctx, &contenders); err != nil {
		return ctrl.Result{}, err
	}
	if owner, mine := claimIsOurs(&team, itemPtrs(contenders.Items)); !mine {
		team.Status.LastError = claimConflictMessage(owner)
		if controllerutil.RemoveFinalizer(&team, forgeFinalizerName) {
			if err := r.Update(ctx, &team); err != nil {
				return ctrl.Result{}, err
			}
		}
		if statusErr := r.setTeamStatus(ctx, &team, phaseError, claimConflictMessage(owner)); statusErr != nil {
			logger.Error(statusErr, "failed to update Team status")
		}
		team.Status.RetryCount++
		return ctrl.Result{RequeueAfter: requeueBackoff(team.Status.RetryCount)}, nil
	}

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&team, forgeFinalizerName) {
		controllerutil.AddFinalizer(&team, forgeFinalizerName)
		if err := r.Update(ctx, &team); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, &team)
	if err != nil {
		if forgejoNotReady(err) {
			logger.Info("the bound Forgejo has not reconciled yet, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		// What is left is configuration: the instance does not exist, or this
		// namespace may not bind to it. Requeuing quietly would leave that
		// invisible in `kubectl get`.
		team.Status.RetryCount++
		team.Status.LastError = fmt.Sprintf("resolving the bound Forgejo: %v", err)
		if statusErr := r.setTeamStatus(ctx, &team, phaseError, fmt.Sprintf("resolving the bound Forgejo: %v", err)); statusErr != nil {
			logger.Error(statusErr, "failed to update Team status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(team.Status.RetryCount)}, nil
	}

	teamName := team.TeamName()

	// Team declares the team itself only (permission, units, includesAllRepositories).
	// Membership is authoritatively owned by Membership CRs — this controller never touches members.
	if _, err := forgeClient.EnsureTeam(ctx, fjAdapter.TeamSpec{
		Organization:            team.Spec.OrganizationRef,
		Name:                    teamName,
		Permission:              team.Spec.Permission,
		Units:                   team.Spec.Units,
		IncludesAllRepositories: team.Spec.IncludesAllRepositories,
		Description:             team.Spec.Description,
		CanCreateOrgRepo:        team.Spec.CanCreateOrgRepo,
	}); err != nil {
		logger.Error(err, "failed to ensure Team", "team", teamName, "org", team.Spec.OrganizationRef)
		team.Status.RetryCount++
		team.Status.LastError = err.Error()
		if statusErr := r.setTeamStatus(ctx, &team, phaseError, fmt.Sprintf("EnsureTeam failed: %v", err)); statusErr != nil {
			logger.Error(statusErr, "failed to update Team status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(team.Status.RetryCount)}, nil
	}

	logger.Info("Team synced", "name", teamName, "org", team.Spec.OrganizationRef)

	team.Status.RetryCount = 0
	team.Status.LastError = ""
	if err := r.setTeamStatus(ctx, &team, phaseReady, "Team synced successfully"); err != nil {
		return ctrl.Result{}, err
	}

	var teamList forgev1alpha1.TeamList
	if err := r.List(ctx, &teamList); err == nil {
		operator.SetManagedObjects("Team", len(teamList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *TeamReconciler) handleTeamDeletion(ctx context.Context, team *forgev1alpha1.Team) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(team, forgeFinalizerName) {
		if team.Spec.DeletionPolicy == forgev1alpha1.DeletionPolicyDelete {
			fc, err := forgeClientFor(ctx, r.Client, r.Clients, team)
			if err == nil {
				if delErr := fc.DeleteTeam(ctx, team.Spec.OrganizationRef, team.TeamName()); delErr != nil {
					logger.Error(delErr, "failed to delete Forgejo team, continuing with finalizer removal", "team", team.TeamName(), "org", team.Spec.OrganizationRef)
				}
			} else {
				logger.Error(err, "Forgejo client not ready during deletion, continuing with finalizer removal", "team", team.TeamName())
			}
		}
		controllerutil.RemoveFinalizer(team, forgeFinalizerName)
		if err := r.Update(ctx, team); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (r *TeamReconciler) setTeamStatus(ctx context.Context, team *forgev1alpha1.Team, phase, message string) error {
	now := metav1.Now()
	team.Status.Phase = phase
	team.Status.LastSyncedAt = &now

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: team.Generation,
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
	meta.SetStatusCondition(&team.Status.Conditions, condition)

	var latest forgev1alpha1.Team
	if err := r.Get(ctx, client.ObjectKeyFromObject(team), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = team.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *TeamReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgev1alpha1.Team{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(
			&forgev1alpha1.Organization{},
			handler.EnqueueRequestsFromMapFunc(r.findTeamsForOrg),
		).
		// A change to the instance has to reach what is bound to it. Without this
		// a tightened spec.allowedFrom, a rotated credential or a moved URL
		// takes effect only on resources that happen to change afterwards.
		// Filtered on generation, so the instance's own status writes — one per
		// reconcile — do not wake everything.
		Watches(
			&forgev1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.teamsForForgejo),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("team").
		Complete(r)
}

// findTeamsForOrg returns reconcile requests for Teams whose
// spec.organizationRef points at the given Organization. This unblocks
// teams that lost the create race (org reconciled after the team CR was
// applied) without depending on the exponential backoff retry interval.
func (r *TeamReconciler) findTeamsForOrg(ctx context.Context, obj client.Object) []ctrl.Request {
	var teams forgev1alpha1.TeamList
	if err := r.List(ctx, &teams); err != nil {
		return nil
	}
	orgRef := obj.GetName()
	var requests []ctrl.Request
	for _, t := range teams.Items {
		if t.Spec.OrganizationRef == orgRef {
			requests = append(requests, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&t)})
		}
	}
	return requests
}

// teamsForForgejo enqueues the Teams bound to a changed Forgejo.
func (r *TeamReconciler) teamsForForgejo(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgev1alpha1.TeamList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	return boundToForgejo(itemPtrs(list.Items), client.ObjectKeyFromObject(obj))
}

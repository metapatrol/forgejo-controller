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
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
)

const requeueNotReady = 10 * time.Second

// ForgeTeamReconciler reconciles a ForgeTeam object.
type ForgeTeamReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeteams,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeteams/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgeteams/finalizers,verbs=update

func (r *ForgeTeamReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var team platformv1alpha1.ForgeTeam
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

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&team, forgeFinalizerName) {
		controllerutil.AddFinalizer(&team, forgeFinalizerName)
		if err := r.Update(ctx, &team); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	forgeClient, err := r.Clients.Forgejo()
	if err != nil {
		logger.Info("Forgejo client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	teamName := team.TeamName()

	// Ensure the named team exists with the right permission.
	if _, err := forgeClient.EnsureTeam(ctx, team.Spec.OrganizationRef, teamName, team.Spec.Permission, team.Spec.Units, team.Spec.IncludesAllRepositories); err != nil {
		logger.Error(err, "failed to ensure ForgeTeam", "team", teamName, "org", team.Spec.OrganizationRef)
		team.Status.RetryCount++
		team.Status.LastError = err.Error()
		if statusErr := r.setTeamStatus(ctx, &team, phaseError, fmt.Sprintf("EnsureTeam failed: %v", err)); statusErr != nil {
			logger.Error(statusErr, "failed to update ForgeTeam status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(team.Status.RetryCount)}, nil
	}

	// Sync team members.
	if err := forgeClient.SyncNamedTeamMembers(ctx, team.Spec.OrganizationRef, teamName, team.Spec.Members); err != nil {
		logger.Error(err, "failed to sync ForgeTeam members", "team", teamName)
		team.Status.RetryCount++
		team.Status.LastError = err.Error()
		if statusErr := r.setTeamStatus(ctx, &team, phaseError, fmt.Sprintf("SyncNamedTeamMembers failed: %v", err)); statusErr != nil {
			logger.Error(statusErr, "failed to update ForgeTeam status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(team.Status.RetryCount)}, nil
	}

	logger.Info("ForgeTeam synced", "name", teamName, "org", team.Spec.OrganizationRef, "members", len(team.Spec.Members))

	team.Status.RetryCount = 0
	team.Status.LastError = ""
	if err := r.setTeamStatus(ctx, &team, phaseReady, "Team synced successfully"); err != nil {
		return ctrl.Result{}, err
	}

	var teamList platformv1alpha1.ForgeTeamList
	if err := r.List(ctx, &teamList); err == nil {
		operator.SetManagedObjects("ForgeTeam", len(teamList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *ForgeTeamReconciler) handleTeamDeletion(ctx context.Context, team *platformv1alpha1.ForgeTeam) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(team, forgeFinalizerName) {
		if team.Spec.DeletionPolicy == platformv1alpha1.DeletionPolicyDelete {
			fc, err := r.Clients.Forgejo()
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

func (r *ForgeTeamReconciler) setTeamStatus(ctx context.Context, team *platformv1alpha1.ForgeTeam, phase, message string) error {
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

	return r.Status().Update(ctx, team)
}

func (r *ForgeTeamReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.ForgeTeam{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("forgeteam").
		Complete(r)
}

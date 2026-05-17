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
)

const ciCronJobFinalizer = "platform.metapatrol.local/cicronjob"

// CICronJobReconciler reconciles a CICronJob object.
type CICronJobReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

func (r *CICronJobReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var cron platformv1alpha1.CICronJob
	if err := r.Get(ctx, req.NamespacedName, &cron); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Handle deletion
	if !cron.DeletionTimestamp.IsZero() {
		return r.handleDeletion(ctx, &cron)
	}

	// Add finalizer
	if !controllerutil.ContainsFinalizer(&cron, ciCronJobFinalizer) {
		controllerutil.AddFinalizer(&cron, ciCronJobFinalizer)
		if err := r.Update(ctx, &cron); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	wpClient, err := r.Clients.Woodpecker()
	if err != nil {
		logger.Info("Woodpecker client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	// Resolve repo ID
	repoID, err := wpClient.RepoIDByName(cron.Spec.RepositoryRef)
	if err != nil {
		cron.Status.RetryCount++
		cron.Status.LastError = err.Error()
		_ = r.setCronStatus(ctx, &cron, phaseError, fmt.Sprintf("repo lookup failed: %v", err))
		return ctrl.Result{RequeueAfter: requeueBackoff(cron.Status.RetryCount)}, nil
	}

	// Ensure cron job
	branch := cron.Spec.Branch
	if branch == "" {
		branch = "main"
	}
	cronID, err := wpClient.EnsureCron(repoID, cron.Spec.Name, cron.Spec.Schedule, branch)
	if err != nil {
		cron.Status.RetryCount++
		cron.Status.LastError = err.Error()
		_ = r.setCronStatus(ctx, &cron, phaseError, fmt.Sprintf("EnsureCron failed: %v", err))
		return ctrl.Result{RequeueAfter: requeueBackoff(cron.Status.RetryCount)}, nil
	}

	logger.Info("CICronJob synced", "name", cron.Spec.Name, "repo", cron.Spec.RepositoryRef, "cronID", cronID)

	cron.Status.CronID = cronID
	cron.Status.RetryCount = 0
	cron.Status.LastError = ""
	if err := r.setCronStatus(ctx, &cron, phaseReady, "Cron job synced successfully"); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

func (r *CICronJobReconciler) handleDeletion(ctx context.Context, cron *platformv1alpha1.CICronJob) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(cron, ciCronJobFinalizer) {
		if cron.Status.CronID != 0 {
			wpClient, err := r.Clients.Woodpecker()
			if err == nil {
				repoID, lookupErr := wpClient.RepoIDByName(cron.Spec.RepositoryRef)
				if lookupErr == nil {
					if delErr := wpClient.DeleteCron(repoID, cron.Status.CronID); delErr != nil {
						logger.Error(delErr, "failed to delete cron, continuing", "cronID", cron.Status.CronID)
					}
				}
			} else {
				logger.Error(err, "Woodpecker client not ready during deletion, continuing")
			}
		}

		controllerutil.RemoveFinalizer(cron, ciCronJobFinalizer)
		if err := r.Update(ctx, cron); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (r *CICronJobReconciler) setCronStatus(ctx context.Context, cron *platformv1alpha1.CICronJob, phase, message string) error {
	now := metav1.Now()
	cron.Status.Phase = phase
	cron.Status.LastSyncedAt = &now

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: cron.Generation,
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
	meta.SetStatusCondition(&cron.Status.Conditions, condition)

	var latest platformv1alpha1.CICronJob
	if err := r.Get(ctx, client.ObjectKeyFromObject(cron), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = cron.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *CICronJobReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.CICronJob{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("cicronjob").
		Complete(r)
}

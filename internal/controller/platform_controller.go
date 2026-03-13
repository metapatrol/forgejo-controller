package controller

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

const (
	conditionTypeSynced = "Synced"
	phaseReady          = "Ready"
	phaseError          = "Error"
)

// PlatformReconciler reconciles a Platform object.
type PlatformReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=platforms,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=platforms/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=platforms/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch

func (r *PlatformReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var platform platformv1alpha1.Platform
	if err := r.Get(ctx, req.NamespacedName, &platform); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Refresh shared adapter clients from current Platform spec.
	if err := r.Clients.Refresh(ctx, r.Client, &platform); err != nil {
		logger.Error(err, "failed to build adapter clients from Platform")
		platform.Status.RetryCount++
		platform.Status.LastError = err.Error()
		if statusErr := r.setStatus(ctx, &platform, phaseError, err.Error()); statusErr != nil {
			logger.Error(statusErr, "failed to update Platform status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(platform.Status.RetryCount)}, nil
	}

	logger.Info("Platform clients refreshed", "name", platform.Name)

	platform.Status.RetryCount = 0
	platform.Status.LastError = ""
	if err := r.setStatus(ctx, &platform, phaseReady, "Clients initialized successfully"); err != nil {
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

func (r *PlatformReconciler) setStatus(ctx context.Context, platform *platformv1alpha1.Platform, phase, message string) error {
	now := metav1.Now()
	platform.Status.Phase = phase
	platform.Status.LastSyncedAt = &now

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: platform.Generation,
		LastTransitionTime: now,
	}
	if phase == phaseReady {
		condition.Status = metav1.ConditionTrue
		condition.Reason = "ClientsReady"
		condition.Message = message
	} else {
		condition.Status = metav1.ConditionFalse
		condition.Reason = "ClientError"
		condition.Message = message
	}
	meta.SetStatusCondition(&platform.Status.Conditions, condition)

	return r.Status().Update(ctx, platform)
}

func (r *PlatformReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.Platform{}).
		Named("platform").
		Complete(r)
}

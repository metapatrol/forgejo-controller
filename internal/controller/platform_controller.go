package controller

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
)

const (
	conditionTypeSynced = "Synced"
	phaseReady          = "Ready"
	phaseError          = "Error"
	phaseWaiting        = "Waiting"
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

	var platformList platformv1alpha1.PlatformList
	if err := r.List(ctx, &platformList); err == nil {
		operator.SetManagedObjects("Platform", len(platformList.Items))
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

	var latest platformv1alpha1.Platform
	if err := r.Get(ctx, client.ObjectKeyFromObject(platform), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = platform.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

// findPlatformsForSecret maps a Secret to all Platform CRs that reference it.
// It is used as a watch handler so that changes to referenced Secrets trigger
// an immediate reconcile of the owning Platform.
func (r *PlatformReconciler) findPlatformsForSecret(ctx context.Context, obj client.Object) []reconcile.Request {
	logger := log.FromContext(ctx)

	// Only react to secrets in the operator's own namespace.
	if obj.GetNamespace() != clients.OperatorNamespace() {
		return nil
	}

	var platformList platformv1alpha1.PlatformList
	if err := r.List(ctx, &platformList); err != nil {
		logger.Error(err, "failed to list Platforms for Secret watch")
		return nil
	}

	secretName := obj.GetName()

	var requests []reconcile.Request
	for _, platform := range platformList.Items {
		if referencesSecret(&platform, secretName) {
			requests = append(requests, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: platform.Name},
			})
		}
	}

	return requests
}

// referencesSecret returns true if the Platform references the given secret name
// in any of its secretRef fields.
func referencesSecret(platform *platformv1alpha1.Platform, secretName string) bool {
	var refs []corev1.SecretKeySelector
	if platform.Spec.Forgejo.TokenSecretRef != nil {
		refs = append(refs, *platform.Spec.Forgejo.TokenSecretRef)
	}
	if platform.Spec.Forgejo.CredentialsSecretRef != nil {
		refs = append(refs, *platform.Spec.Forgejo.CredentialsSecretRef)
	}
	refs = append(refs, platform.Spec.Woodpecker.TokenSecretRef)
	for _, ref := range refs {
		if ref.Name == secretName {
			return true
		}
	}
	return false
}

func (r *PlatformReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.Platform{}).
		Watches(
			&corev1.Secret{},
			handler.EnqueueRequestsFromMapFunc(r.findPlatformsForSecret),
		).
		Named("platform").
		Complete(r)
}

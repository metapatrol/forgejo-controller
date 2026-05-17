package controller

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	wpAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/woodpecker"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
)

// CIRepositorySecretReconciler reconciles a CIRepositorySecret object.
type CIRepositorySecretReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=cirepositorysecrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=cirepositorysecrets/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=cirepositorysecrets/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch

func (r *CIRepositorySecretReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var crs platformv1alpha1.CIRepositorySecret
	if err := r.Get(ctx, req.NamespacedName, &crs); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	wpClient, err := r.Clients.Woodpecker()
	if err != nil {
		logger.Info("Woodpecker client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	// Resolve the secret value from Kubernetes (operator namespace via Downward API).
	secretValue, err := r.resolveSecret(ctx, crs.Spec.SecretRef)
	if err != nil {
		return r.failCIRepoSecret(ctx, &crs, fmt.Sprintf("resolving secret: %v", err))
	}

	hash := secretHash(secretValue)

	// Skip sync if value unchanged and already synced.
	if crs.Status.SecretHash == hash && crs.Status.Phase == phaseReady {
		return ctrl.Result{}, nil
	}

	// Resolve Woodpecker repo ID.
	repoID, err := wpClient.RepoIDByName(crs.Spec.RepositoryRef)
	if err != nil {
		return r.failCIRepoSecret(ctx, &crs, fmt.Sprintf("resolving repo ID for %s: %v", crs.Spec.RepositoryRef, err))
	}

	// Sync secret to Woodpecker.
	if err := wpClient.EnsureSecret(wpAdapter.SecretTarget{RepoID: repoID}, crs.Spec.Woodpecker.Name, secretValue, crs.Spec.Woodpecker.Events); err != nil {
		return r.failCIRepoSecret(ctx, &crs, fmt.Sprintf("EnsureSecret failed: %v", err))
	}

	logger.Info("CIRepositorySecret synced", "name", crs.Name, "repo", crs.Spec.RepositoryRef)

	crs.Status.RetryCount = 0
	crs.Status.LastError = ""
	if err := r.setCIRepoSecretStatus(ctx, &crs, phaseReady, "Secret synced successfully", hash); err != nil {
		return ctrl.Result{}, err
	}

	var crsList platformv1alpha1.CIRepositorySecretList
	if err := r.List(ctx, &crsList); err == nil {
		operator.SetManagedObjects("CIRepositorySecret", len(crsList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *CIRepositorySecretReconciler) resolveSecret(ctx context.Context, ref corev1.SecretKeySelector) (string, error) {
	ns := clients.OperatorNamespace()
	var secret corev1.Secret
	if err := r.Get(ctx, types.NamespacedName{Namespace: ns, Name: ref.Name}, &secret); err != nil {
		return "", fmt.Errorf("getting secret %s/%s: %w", ns, ref.Name, err)
	}
	val, ok := secret.Data[ref.Key]
	if !ok {
		return "", fmt.Errorf("key %q not found in secret %s/%s", ref.Key, ns, ref.Name)
	}
	return string(val), nil
}

func (r *CIRepositorySecretReconciler) failCIRepoSecret(ctx context.Context, crs *platformv1alpha1.CIRepositorySecret, message string) (ctrl.Result, error) {
	crs.Status.RetryCount++
	crs.Status.LastError = message
	_ = r.setCIRepoSecretStatus(ctx, crs, phaseError, message, crs.Status.SecretHash)
	return ctrl.Result{RequeueAfter: requeueBackoff(crs.Status.RetryCount)}, nil
}

func (r *CIRepositorySecretReconciler) setCIRepoSecretStatus(
	ctx context.Context,
	crs *platformv1alpha1.CIRepositorySecret,
	phase, message, hash string,
) error {
	now := metav1.Now()
	crs.Status.Phase = phase
	crs.Status.LastSyncedAt = &now
	if hash != "" {
		crs.Status.SecretHash = hash
	}

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: crs.Generation,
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
	meta.SetStatusCondition(&crs.Status.Conditions, condition)

	var latest platformv1alpha1.CIRepositorySecret
	if err := r.Get(ctx, client.ObjectKeyFromObject(crs), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = crs.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *CIRepositorySecretReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.CIRepositorySecret{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("cirepositorysecret").
		Complete(r)
}

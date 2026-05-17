package controller

import (
	"context"
	"crypto/sha256"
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

// CIOrganizationSecretReconciler reconciles a CIOrganizationSecret object.
type CIOrganizationSecretReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=ciorganizationsecrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=ciorganizationsecrets/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=ciorganizationsecrets/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch

func (r *CIOrganizationSecretReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var cis platformv1alpha1.CIOrganizationSecret
	if err := r.Get(ctx, req.NamespacedName, &cis); err != nil {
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
	secretValue, err := r.resolveSecret(ctx, cis.Spec.SecretRef)
	if err != nil {
		return r.failCIOrgSecret(ctx, &cis, fmt.Sprintf("resolving secret: %v", err))
	}

	hash := secretHash(secretValue)

	// Skip sync if value unchanged and already synced.
	if cis.Status.SecretHash == hash && cis.Status.Phase == phaseReady {
		return ctrl.Result{}, nil
	}

	// Resolve Woodpecker org ID.
	orgID, err := wpClient.OrgIDByName(cis.Spec.OrganizationRef)
	if err != nil {
		return r.failCIOrgSecret(ctx, &cis, fmt.Sprintf("resolving org ID for %s: %v", cis.Spec.OrganizationRef, err))
	}

	// Sync secret to Woodpecker.
	if err := wpClient.EnsureSecret(wpAdapter.SecretTarget{OrgID: orgID}, cis.Spec.Woodpecker.Name, secretValue, cis.Spec.Woodpecker.Events); err != nil {
		return r.failCIOrgSecret(ctx, &cis, fmt.Sprintf("EnsureSecret failed: %v", err))
	}

	logger.Info("CIOrganizationSecret synced", "name", cis.Name, "org", cis.Spec.OrganizationRef)

	cis.Status.RetryCount = 0
	cis.Status.LastError = ""
	if err := r.setCIOrgSecretStatus(ctx, &cis, phaseReady, "Secret synced successfully", hash); err != nil {
		return ctrl.Result{}, err
	}

	var cisList platformv1alpha1.CIOrganizationSecretList
	if err := r.List(ctx, &cisList); err == nil {
		operator.SetManagedObjects("CIOrganizationSecret", len(cisList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *CIOrganizationSecretReconciler) resolveSecret(ctx context.Context, ref corev1.SecretKeySelector) (string, error) {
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

func (r *CIOrganizationSecretReconciler) failCIOrgSecret(ctx context.Context, cis *platformv1alpha1.CIOrganizationSecret, message string) (ctrl.Result, error) {
	cis.Status.RetryCount++
	cis.Status.LastError = message
	_ = r.setCIOrgSecretStatus(ctx, cis, phaseError, message, cis.Status.SecretHash)
	return ctrl.Result{RequeueAfter: requeueBackoff(cis.Status.RetryCount)}, nil
}

func (r *CIOrganizationSecretReconciler) setCIOrgSecretStatus(
	ctx context.Context,
	cis *platformv1alpha1.CIOrganizationSecret,
	phase, message, hash string,
) error {
	now := metav1.Now()
	cis.Status.Phase = phase
	cis.Status.LastSyncedAt = &now
	if hash != "" {
		cis.Status.SecretHash = hash
	}

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: cis.Generation,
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
	meta.SetStatusCondition(&cis.Status.Conditions, condition)

	var latest platformv1alpha1.CIOrganizationSecret
	if err := r.Get(ctx, client.ObjectKeyFromObject(cis), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = cis.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *CIOrganizationSecretReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.CIOrganizationSecret{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("ciorganizationsecret").
		Complete(r)
}

// secretHash returns a short SHA256 hex digest of the secret value for change detection.
func secretHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return fmt.Sprintf("%x", sum[:8])
}

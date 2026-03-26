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
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
)

const ciGlobalSecretFinalizer = "ciglobalsecret.metapatrol.local/finalizer"

// CIGlobalSecretReconciler reconciles a CIGlobalSecret object.
type CIGlobalSecretReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=ciglobalsecrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=ciglobalsecrets/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=ciglobalsecrets/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch

func (r *CIGlobalSecretReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var cgs platformv1alpha1.CIGlobalSecret
	if err := r.Get(ctx, req.NamespacedName, &cgs); err != nil {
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

	// Handle deletion.
	if !cgs.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&cgs, ciGlobalSecretFinalizer) {
			for _, entry := range cgs.Spec.Secrets {
				if err := wpClient.DeleteGlobalSecret(entry.Name); err != nil {
					logger.Error(err, "failed to delete global secret", "name", entry.Name)
					// continue trying to delete remaining secrets
				}
			}
			controllerutil.RemoveFinalizer(&cgs, ciGlobalSecretFinalizer)
			if err := r.Update(ctx, &cgs); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	// Add finalizer if not present.
	if !controllerutil.ContainsFinalizer(&cgs, ciGlobalSecretFinalizer) {
		controllerutil.AddFinalizer(&cgs, ciGlobalSecretFinalizer)
		if err := r.Update(ctx, &cgs); err != nil {
			return ctrl.Result{}, err
		}
	}

	// Sync each secret entry.
	for _, entry := range cgs.Spec.Secrets {
		value, err := r.resolveSecretEntry(ctx, &cgs, entry)
		if err != nil {
			return r.failCIGlobalSecret(ctx, &cgs, fmt.Sprintf("resolving secret %q: %v", entry.Name, err))
		}

		if err := wpClient.EnsureGlobalSecret(entry.Name, value, nil); err != nil {
			return r.failCIGlobalSecret(ctx, &cgs, fmt.Sprintf("EnsureGlobalSecret %q failed: %v", entry.Name, err))
		}
		logger.Info("CIGlobalSecret synced", "name", cgs.Name, "secret", entry.Name)
	}

	cgs.Status.RetryCount = 0
	cgs.Status.LastError = ""
	if err := r.setCIGlobalSecretStatus(ctx, &cgs, phaseReady, "All global secrets synced successfully"); err != nil {
		return ctrl.Result{}, err
	}

	var cgsList platformv1alpha1.CIGlobalSecretList
	if err := r.List(ctx, &cgsList); err == nil {
		operator.SetManagedObjects("CIGlobalSecret", len(cgsList.Items))
	}
	return ctrl.Result{}, nil
}

// resolveSecretEntry returns the string value for a SecretEntry.
func (r *CIGlobalSecretReconciler) resolveSecretEntry(ctx context.Context, cgs *platformv1alpha1.CIGlobalSecret, entry platformv1alpha1.SecretEntry) (string, error) {
	// Inline value.
	if entry.Value != "" {
		return entry.Value, nil
	}

	if entry.ValueFrom == nil {
		return "", fmt.Errorf("secret entry %q has neither value nor valueFrom", entry.Name)
	}

	// From Kubernetes Secret.
	if entry.ValueFrom.SecretRef != nil {
		ns := clients.OperatorNamespace()
		ref := entry.ValueFrom.SecretRef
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

	// From PlatformUser CR.
	if entry.ValueFrom.PlatformUserRef != nil {
		return r.resolvePlatformUserField(ctx, cgs, entry.ValueFrom.PlatformUserRef)
	}

	return "", fmt.Errorf("secret entry %q: valueFrom has neither secretRef nor platformUserRef", entry.Name)
}

// resolvePlatformUserField fetches a PlatformUser CR and extracts the requested field.
func (r *CIGlobalSecretReconciler) resolvePlatformUserField(ctx context.Context, cgs *platformv1alpha1.CIGlobalSecret, ref *platformv1alpha1.PlatformUserField) (string, error) {
	var pu platformv1alpha1.PlatformUser
	if err := r.Get(ctx, types.NamespacedName{Name: ref.Name}, &pu); err != nil {
		return "", fmt.Errorf("getting PlatformUser %q: %w", ref.Name, err)
	}

	switch ref.Field {
	case "username":
		return pu.Spec.Username, nil

	case "registrySecretName":
		if pu.Status.RegistrySecretName == "" {
			return "", fmt.Errorf("PlatformUser %q has no registrySecretName in status", ref.Name)
		}
		return pu.Status.RegistrySecretName, nil

	case "registryToken":
		if pu.Status.RegistrySecretName == "" {
			return "", fmt.Errorf("PlatformUser %q has no registrySecretName in status", ref.Name)
		}
		ns := clients.OperatorNamespace()
		var secret corev1.Secret
		if err := r.Get(ctx, types.NamespacedName{Namespace: ns, Name: pu.Status.RegistrySecretName}, &secret); err != nil {
			return "", fmt.Errorf("getting registry secret %s/%s: %w", ns, pu.Status.RegistrySecretName, err)
		}
		val, ok := secret.Data["api-key"]
		if !ok {
			return "", fmt.Errorf("key \"api-key\" not found in secret %s/%s", ns, pu.Status.RegistrySecretName)
		}
		return string(val), nil

	default:
		return "", fmt.Errorf("unknown PlatformUser field %q (supported: username, registryToken, registrySecretName)", ref.Field)
	}
}

func (r *CIGlobalSecretReconciler) failCIGlobalSecret(ctx context.Context, cgs *platformv1alpha1.CIGlobalSecret, message string) (ctrl.Result, error) {
	cgs.Status.RetryCount++
	cgs.Status.LastError = message
	_ = r.setCIGlobalSecretStatus(ctx, cgs, phaseError, message)
	return ctrl.Result{RequeueAfter: requeueBackoff(int(cgs.Status.RetryCount))}, nil
}

func (r *CIGlobalSecretReconciler) setCIGlobalSecretStatus(
	ctx context.Context,
	cgs *platformv1alpha1.CIGlobalSecret,
	phase, message string,
) error {
	now := metav1.Now()

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: cgs.Generation,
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
	meta.SetStatusCondition(&cgs.Status.Conditions, condition)

	return r.Status().Update(ctx, cgs)
}

func (r *CIGlobalSecretReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.CIGlobalSecret{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("ciglobalsecret").
		Complete(r)
}

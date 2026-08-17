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
		value, err := resolveValue(ctx, r.Client, entry.Name, entry.Value, entry.ValueFrom)
		if err != nil {
			return r.failCIGlobalSecret(ctx, &cgs, fmt.Sprintf("resolving secret %q: %v", entry.Name, err))
		}

		if err := wpClient.EnsureGlobalSecret(entry.Name, value, entry.Events); err != nil {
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

	var latest platformv1alpha1.CIGlobalSecret
	if err := r.Get(ctx, client.ObjectKeyFromObject(cgs), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = cgs.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *CIGlobalSecretReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.CIGlobalSecret{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("ciglobalsecret").
		Complete(r)
}

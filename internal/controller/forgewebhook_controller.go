package controller

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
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
	forgejoAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

const forgeWebhookFinalizer = "platform.metapatrol.local/forgewebhook"

// ForgeWebhookReconciler reconciles a ForgeWebhook object.
type ForgeWebhookReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

func (r *ForgeWebhookReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var hook platformv1alpha1.ForgeWebhook
	if err := r.Get(ctx, req.NamespacedName, &hook); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !hook.DeletionTimestamp.IsZero() {
		return r.handleDeletion(ctx, &hook)
	}

	if !controllerutil.ContainsFinalizer(&hook, forgeWebhookFinalizer) {
		controllerutil.AddFinalizer(&hook, forgeWebhookFinalizer)
		if err := r.Update(ctx, &hook); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	forgeClient, err := r.Clients.Forgejo()
	if err != nil {
		logger.Info("Forgejo client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	// Resolve webhook secret
	var secret string
	if hook.Spec.SecretRef != nil {
		ns := clients.OperatorNamespace()
		val, err := resolveWebhookSecret(ctx, r.Client, ns, *hook.Spec.SecretRef)
		if err != nil {
			hook.Status.RetryCount++
			hook.Status.LastError = err.Error()
			_ = r.setWebhookStatus(ctx, &hook, phaseError, fmt.Sprintf("resolving secret: %v", err))
			return ctrl.Result{RequeueAfter: requeueBackoff(hook.Status.RetryCount)}, nil
		}
		secret = val
	}

	events := hook.Spec.Events
	if len(events) == 0 {
		events = []string{"push"}
	}

	contentType := hook.Spec.ContentType
	if contentType == "" {
		contentType = "json"
	}

	webhookSpec := forgejoAdapter.WebhookSpec{
		URL:         hook.Spec.URL,
		ContentType: contentType,
		Events:      events,
		Active:      hook.Spec.Active,
		Secret:      secret,
	}

	var hookID int64

	if hook.Spec.RepositoryRef != "" {
		// Repo-level webhook
		parts := strings.SplitN(hook.Spec.RepositoryRef, "/", 2)
		if len(parts) != 2 {
			_ = r.setWebhookStatus(ctx, &hook, phaseError, "repositoryRef must be owner/name format")
			return ctrl.Result{}, nil
		}
		hookID, err = forgeClient.EnsureRepoWebhook(ctx, parts[0], parts[1], webhookSpec)
	} else if hook.Spec.OwnerRef != nil {
		// Org-level webhook
		hookID, err = forgeClient.EnsureOrgWebhook(ctx, hook.Spec.OwnerRef.Name, webhookSpec)
	} else {
		_ = r.setWebhookStatus(ctx, &hook, phaseError, "either ownerRef or repositoryRef must be set")
		return ctrl.Result{}, nil
	}

	if err != nil {
		hook.Status.RetryCount++
		hook.Status.LastError = err.Error()
		_ = r.setWebhookStatus(ctx, &hook, phaseError, fmt.Sprintf("EnsureWebhook failed: %v", err))
		return ctrl.Result{RequeueAfter: requeueBackoff(hook.Status.RetryCount)}, nil
	}

	logger.Info("ForgeWebhook synced", "hookID", hookID, "url", hook.Spec.URL)

	hook.Status.HookID = hookID
	hook.Status.RetryCount = 0
	hook.Status.LastError = ""
	if err := r.setWebhookStatus(ctx, &hook, phaseReady, "Webhook synced successfully"); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

func (r *ForgeWebhookReconciler) handleDeletion(ctx context.Context, hook *platformv1alpha1.ForgeWebhook) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(hook, forgeWebhookFinalizer) {
		if hook.Status.HookID != 0 {
			fc, err := r.Clients.Forgejo()
			if err == nil {
				if hook.Spec.RepositoryRef != "" {
					parts := strings.SplitN(hook.Spec.RepositoryRef, "/", 2)
					if len(parts) == 2 {
						if delErr := fc.DeleteRepoWebhook(ctx, parts[0], parts[1], hook.Status.HookID); delErr != nil {
							logger.Error(delErr, "failed to delete repo webhook, continuing")
						}
					}
				} else if hook.Spec.OwnerRef != nil {
					if delErr := fc.DeleteOrgWebhook(ctx, hook.Spec.OwnerRef.Name, hook.Status.HookID); delErr != nil {
						logger.Error(delErr, "failed to delete org webhook, continuing")
					}
				}
			} else {
				logger.Error(err, "Forgejo client not ready during deletion, continuing")
			}
		}

		controllerutil.RemoveFinalizer(hook, forgeWebhookFinalizer)
		if err := r.Update(ctx, hook); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (r *ForgeWebhookReconciler) setWebhookStatus(ctx context.Context, hook *platformv1alpha1.ForgeWebhook, phase, message string) error {
	now := metav1.Now()
	hook.Status.Phase = phase
	hook.Status.LastSyncedAt = &now

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: hook.Generation,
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
	meta.SetStatusCondition(&hook.Status.Conditions, condition)

	var latest platformv1alpha1.ForgeWebhook
	if err := r.Get(ctx, client.ObjectKeyFromObject(hook), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = hook.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

// resolveWebhookSecret reads the webhook secret from a K8s Secret.
func resolveWebhookSecret(ctx context.Context, k8s client.Client, namespace string, ref corev1.SecretKeySelector) (string, error) {
	var secret corev1.Secret
	if err := k8s.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, &secret); err != nil {
		return "", fmt.Errorf("getting secret %s/%s: %w", namespace, ref.Name, err)
	}
	key := ref.Key
	if key == "" {
		key = "token"
	}
	val, ok := secret.Data[key]
	if !ok {
		return "", fmt.Errorf("key %q not found in secret %s/%s", key, namespace, ref.Name)
	}
	return string(val), nil
}

func (r *ForgeWebhookReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.ForgeWebhook{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("forgewebhook").
		Complete(r)
}

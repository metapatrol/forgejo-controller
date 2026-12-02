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
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

const forgeWebhookFinalizer = "forgejo.metapatrol.com/webhook"

// WebhookReconciler reconciles a Webhook object.
type WebhookReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

func (r *WebhookReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var hook forgejov1alpha1.Webhook
	if err := r.Get(ctx, req.NamespacedName, &hook); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !hook.DeletionTimestamp.IsZero() {
		return r.handleDeletion(ctx, &hook)
	}

	// The claim comes before the finalizer, and that order is the whole safety
	// of this: a resource that loses must not carry one. If it did, removing the
	// duplicate manifest would run its deletion path and delete the real Forgejo
	// object — which belongs to the winner, not to it.
	var contenders forgejov1alpha1.WebhookList
	if err := r.List(ctx, &contenders); err != nil {
		return ctrl.Result{}, err
	}
	if owner, mine := claimIsOurs(&hook, itemPtrs(contenders.Items)); !mine {
		hook.Status.LastError = claimConflictMessage(owner)
		if controllerutil.RemoveFinalizer(&hook, forgeWebhookFinalizer) {
			if err := r.Update(ctx, &hook); err != nil {
				return ctrl.Result{}, err
			}
		}
		_ = r.setWebhookStatus(ctx, &hook, phaseError, claimConflictMessage(owner))
		hook.Status.RetryCount++
		return ctrl.Result{RequeueAfter: requeueBackoff(hook.Status.RetryCount)}, nil
	}

	if !controllerutil.ContainsFinalizer(&hook, forgeWebhookFinalizer) {
		controllerutil.AddFinalizer(&hook, forgeWebhookFinalizer)
		if err := r.Update(ctx, &hook); err != nil {
			return ctrl.Result{}, err
		}
		return requeueNow, nil
	}

	forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, &hook)
	if err != nil {
		if forgejoNotReady(err) {
			logger.Info("the bound Forgejo has not reconciled yet, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		// What is left is configuration: the instance does not exist, or this
		// namespace may not bind to it. Requeuing quietly would leave that
		// invisible in `kubectl get`.
		hook.Status.RetryCount++
		hook.Status.LastError = fmt.Sprintf("resolving the bound Forgejo: %v", err)
		_ = r.setWebhookStatus(ctx, &hook, phaseError, fmt.Sprintf("resolving the bound Forgejo: %v", err))
		return ctrl.Result{RequeueAfter: requeueBackoff(hook.Status.RetryCount)}, nil
	}

	// Resolve webhook secret
	var secret string
	if hook.Spec.SecretRef != nil {
		ns := hook.Namespace
		val, err := resolveWebhookSecret(ctx, r.Client, ns, *hook.Spec.SecretRef)
		if err != nil {
			hook.Status.RetryCount++
			hook.Status.LastError = err.Error()
			_ = r.setWebhookStatus(ctx, &hook, phaseError, fmt.Sprintf("resolving secret: %v", err))
			return ctrl.Result{RequeueAfter: requeueBackoff(hook.Status.RetryCount)}, nil
		}
		secret = val
	}

	// The Authorization header is a credential like the secret beside it, so it
	// comes from a Secret rather than the manifest.
	var authHeader string
	if hook.Spec.AuthorizationHeaderRef != nil {
		val, err := resolveWebhookSecret(ctx, r.Client, hook.Namespace, *hook.Spec.AuthorizationHeaderRef)
		if err != nil {
			hook.Status.RetryCount++
			hook.Status.LastError = err.Error()
			_ = r.setWebhookStatus(ctx, &hook, phaseError, fmt.Sprintf("resolving authorizationHeaderRef: %v", err))
			return ctrl.Result{RequeueAfter: requeueBackoff(hook.Status.RetryCount)}, nil
		}
		authHeader = val
	}

	events := hook.Spec.Events
	switch {
	case len(events) == 0:
		events = []string{"push"}
	case len(events) == 1 && events[0] == "*":
		// Forgejo reads "*" as no event at all, so it is spelled out here.
		events = forgejoAdapter.AllWebhookEvents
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

		Type:                hook.Spec.Type,
		BranchFilter:        hook.Spec.BranchFilter,
		AuthorizationHeader: authHeader,
	}

	var hookID int64

	if hook.Spec.System {
		// Instance-wide: every repository, those of users included.
		hookID, err = forgeClient.EnsureSystemWebhook(ctx, webhookSpec)
	} else if hook.Spec.RepositoryRef != "" {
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
		_ = r.setWebhookStatus(ctx, &hook, phaseError, "one of system, ownerRef or repositoryRef must be set")
		return ctrl.Result{}, nil
	}

	if err != nil {
		hook.Status.RetryCount++
		hook.Status.LastError = err.Error()
		_ = r.setWebhookStatus(ctx, &hook, phaseError, fmt.Sprintf("EnsureWebhook failed: %v", err))
		return ctrl.Result{RequeueAfter: requeueBackoff(hook.Status.RetryCount)}, nil
	}

	logger.Info("Webhook synced", "hookID", hookID, "url", hook.Spec.URL)

	hook.Status.HookID = hookID
	hook.Status.RetryCount = 0
	hook.Status.LastError = ""
	if err := r.setWebhookStatus(ctx, &hook, phaseReady, "Webhook synced successfully"); err != nil {
		return ctrl.Result{}, err
	}

	// Webhook was the one kind that never reported itself, so it was missing
	// from the object count and from every dashboard built on it.
	var hookList forgejov1alpha1.WebhookList
	if err := r.List(ctx, &hookList); err == nil {
		recordResources("Webhook", itemPtrs(hookList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *WebhookReconciler) handleDeletion(ctx context.Context, hook *forgejov1alpha1.Webhook) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(hook, forgeWebhookFinalizer) {
		if hook.Status.HookID != 0 {
			fc, err := forgeClientFor(ctx, r.Client, r.Clients, hook)
			if err == nil {
				if hook.Spec.System {
					if delErr := fc.DeleteSystemWebhook(ctx, hook.Status.HookID); delErr != nil {
						logger.Error(delErr, "failed to delete system webhook, continuing")
					}
				} else if hook.Spec.RepositoryRef != "" {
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

func (r *WebhookReconciler) setWebhookStatus(ctx context.Context, hook *forgejov1alpha1.Webhook, phase, message string) error {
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

	var latest forgejov1alpha1.Webhook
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

func (r *WebhookReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgejov1alpha1.Webhook{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		// A change to the instance has to reach what is bound to it. Without this
		// a tightened spec.allowedFrom, a rotated credential or a moved URL
		// takes effect only on resources that happen to change afterwards.
		// Filtered on generation, so the instance's own status writes — one per
		// reconcile — do not wake everything.
		Watches(
			&forgejov1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.webhooksForForgejo),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("webhook").
		Complete(r)
}

// webhooksForForgejo enqueues the Webhooks bound to a changed Forgejo.
func (r *WebhookReconciler) webhooksForForgejo(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgejov1alpha1.WebhookList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	return boundToForgejo(itemPtrs(list.Items), client.ObjectKeyFromObject(obj))
}

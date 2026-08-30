package controller

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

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
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forge-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forge-operator/internal/clients"
	"forgejo.metapatrol.local/platform/forge-operator/internal/operator"
)

const (
	forgeActionSecretFinalizer = "actionsecret.forge.metapatrol.com/finalizer"

	// actionSecretResyncInterval forces a re-write even when nothing in the spec
	// changed. Forgejo never returns secret values, so a secret deleted in the web
	// UI is invisible to us — rewriting on a slow cadence repairs it.
	actionSecretResyncInterval = 15 * time.Minute
)

// ActionSecretReconciler reconciles a ActionSecret object.
type ActionSecretReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=actionsecrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=actionsecrets/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=actionsecrets/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch

func (r *ActionSecretReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var fas forgev1alpha1.ActionSecret
	if err := r.Get(ctx, req.NamespacedName, &fas); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !fas.DeletionTimestamp.IsZero() {
		return r.handleActionSecretDeletion(ctx, &fas)
	}

	forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, &fas)
	if err != nil {
		if forgejoNotReady(err) {
			logger.Info("the bound Forgejo has not reconciled yet, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		// What is left is configuration: the instance does not exist, or this
		// namespace may not bind to it. Requeuing quietly would leave that
		// invisible in `kubectl get`.
		return r.failActionSecret(ctx, &fas, fmt.Sprintf("resolving the bound Forgejo: %v", err))
	}

	if !controllerutil.ContainsFinalizer(&fas, forgeActionSecretFinalizer) {
		controllerutil.AddFinalizer(&fas, forgeActionSecretFinalizer)
		if err := r.Update(ctx, &fas); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	// Resolve every scope up front: writing half a fan-out and failing on the
	// second scope would leave the value in some organizations but not others.
	targets, err := resolveActionScopes(ctx, r.Client, fas.Namespace, fas.Spec.Scopes)
	if err != nil {
		return r.failActionSecret(ctx, &fas, fmt.Sprintf("resolving scopes: %v", err))
	}

	// Resolve values once — the same set is written to every scope.
	values, err := r.resolveEntryValues(ctx, &fas)
	if err != nil {
		return r.failActionSecret(ctx, &fas, err.Error())
	}

	// Ownership here is per (scope, entry name), not per resource: a resource
	// fans a set of entries across a set of scopes, and two resources may
	// overlap in part. It writes the pairs it holds and reports the rest rather
	// than standing aside entirely or overwriting.
	selfPairs := map[actionPair]bool{}
	for scope := range targets {
		for _, v := range values {
			selfPairs[actionPair{Scope: scope, Name: v.name}] = true
		}
	}
	contenders, err := actionSecretClaimants(ctx, r.Client, *fas.Status.ForgejoRef)
	if err != nil {
		return r.failActionSecret(ctx, &fas, err.Error())
	}
	lostPairs := pairOwners(actionClaimant{
		Namespace: fas.Namespace, Name: fas.Name,
		Created: fas.CreationTimestamp.Unix(), Pairs: selfPairs,
	}, contenders)

	// A scope dropped from the spec keeps its secrets until we remove them here.
	// Best effort: a scope that has since been deleted in Forgejo must not block
	// the remaining work.
	desiredScopes := make(map[string]bool, len(targets))
	for scope := range targets {
		desiredScopes[scope] = true
	}
	remaining := make([]forgev1alpha1.SyncedActionScope, 0, len(fas.Status.SyncedScopes))
	for _, prev := range fas.Status.SyncedScopes {
		if desiredScopes[prev.Scope] {
			remaining = append(remaining, prev)
			continue
		}
		oldTarget, parseErr := fjAdapter.ParseActionScope(prev.Scope)
		if parseErr != nil {
			logger.Error(parseErr, "cannot clean up removed scope", "scope", prev.Scope)
			continue
		}
		for _, secret := range prev.Secrets {
			if delErr := forgeClient.DeleteActionSecret(ctx, oldTarget, secret.Name); delErr != nil {
				logger.Error(delErr, "failed to delete secret from removed scope",
					"scope", prev.Scope, "secret", secret.Name)
			}
		}
		logger.Info("Actions secret scope removed", "name", fas.Name, "scope", prev.Scope)
	}
	previousByScope := make(map[string][]forgev1alpha1.SyncedActionSecret, len(remaining))
	for _, prev := range remaining {
		previousByScope[prev.Scope] = prev.Secrets
	}

	stale := fas.Status.LastSyncedAt == nil ||
		time.Since(fas.Status.LastSyncedAt.Time) > actionSecretResyncInterval

	synced := make([]forgev1alpha1.SyncedActionScope, 0, len(targets))
	written := 0
	for _, scope := range sortedKeys(targets) {
		target := targets[scope]

		previous := make(map[string]string, len(previousByScope[scope]))
		for _, prev := range previousByScope[scope] {
			previous[normalizeActionName(prev.Name)] = prev.Hash
		}

		scopeSecrets := make([]forgev1alpha1.SyncedActionSecret, 0, len(values))
		for _, v := range values {
			if _, lost := lostPairs[actionPair{Scope: scope, Name: v.name}]; lost {
				continue
			}
			if prevHash, ok := previous[v.name]; !ok || prevHash != v.hash || stale {
				if err := forgeClient.EnsureActionSecret(ctx, target, v.name, v.value); err != nil {
					return r.failActionSecret(ctx, &fas, fmt.Sprintf("EnsureActionSecret %q in %s failed: %v", v.name, scope, err))
				}
				written++
			}
			scopeSecrets = append(scopeSecrets, forgev1alpha1.SyncedActionSecret{Name: v.name, Hash: v.hash})
		}

		// Entries dropped from the spec are deleted in Forgejo — the CR is the sole
		// owner of the secrets it lists.
		for _, prev := range previousByScope[scope] {
			name := normalizeActionName(prev.Name)
			if containsEntryName(values, name) {
				continue
			}
			if err := forgeClient.DeleteActionSecret(ctx, target, name); err != nil {
				return r.failActionSecret(ctx, &fas, fmt.Sprintf("DeleteActionSecret %q in %s failed: %v", name, scope, err))
			}
			logger.Info("Actions secret removed", "name", fas.Name, "scope", scope, "secret", name)
		}

		synced = append(synced, forgev1alpha1.SyncedActionScope{Scope: scope, Secrets: scopeSecrets})
	}

	logger.Info("ActionSecret synced",
		"name", fas.Name, "scopes", len(synced), "secrets", len(values), "written", written)

	fas.Status.RetryCount = 0
	fas.Status.LastError = ""
	fas.Status.SyncedScopes = synced
	fas.Status.ScopeSummary = summarizeScopes(sortedKeys(targets))
	msg := fmt.Sprintf("%d secret(s) synced to %d scope(s)", len(values), len(synced))
	phase := phaseReady
	if len(lostPairs) > 0 {
		// Ready would be a lie: some of what the spec asks for is not written.
		// The message names each pair and its owner so the fix is obvious.
		phase = phaseError
		msg = msg + "; " + actionConflictMessage(lostPairs)
		fas.Status.LastError = actionConflictMessage(lostPairs)
	}
	if err := r.setActionSecretStatus(ctx, &fas, phase, msg); err != nil {
		return ctrl.Result{}, err
	}

	var fasList forgev1alpha1.ActionSecretList
	if err := r.List(ctx, &fasList); err == nil {
		operator.SetManagedObjects("ActionSecret", len(fasList.Items))
	}

	return ctrl.Result{RequeueAfter: actionSecretResyncInterval}, nil
}

// handleActionSecretDeletion removes the secrets from Forgejo (unless the
// deletion policy retains them) and drops the finalizer. Failures are logged but
// never block deletion — a dangling CR is worse than a dangling secret.
func (r *ActionSecretReconciler) handleActionSecretDeletion(
	ctx context.Context,
	fas *forgev1alpha1.ActionSecret,
) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if !controllerutil.ContainsFinalizer(fas, forgeActionSecretFinalizer) {
		return ctrl.Result{}, nil
	}

	if fas.Spec.DeletionPolicy != forgev1alpha1.DeletionPolicyRetain && len(fas.Status.SyncedScopes) > 0 {
		forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, fas)
		if err != nil {
			logger.Error(err, "Forgejo client not ready during deletion, continuing with finalizer removal",
				"name", fas.Name)
		} else {
			for _, scope := range fas.Status.SyncedScopes {
				target, parseErr := fjAdapter.ParseActionScope(scope.Scope)
				if parseErr != nil {
					logger.Error(parseErr, "cannot delete secrets, unrecognised scope in status",
						"scope", scope.Scope)
					continue
				}
				for _, secret := range scope.Secrets {
					if delErr := forgeClient.DeleteActionSecret(ctx, target, secret.Name); delErr != nil {
						logger.Error(delErr, "failed to delete Actions secret, continuing with finalizer removal",
							"scope", scope.Scope, "secret", secret.Name)
					}
				}
			}
		}
	}

	controllerutil.RemoveFinalizer(fas, forgeActionSecretFinalizer)
	if err := r.Update(ctx, fas); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

func (r *ActionSecretReconciler) resolveEntryValues(
	ctx context.Context,
	fas *forgev1alpha1.ActionSecret,
) ([]resolvedEntry, error) {
	seen := make(map[string]bool, len(fas.Spec.Secrets))
	values := make([]resolvedEntry, 0, len(fas.Spec.Secrets))

	for _, entry := range fas.Spec.Secrets {
		name := normalizeActionName(entry.Name)
		if seen[name] {
			return nil, fmt.Errorf("duplicate secret name %q (Forgejo stores names upper-cased, so they collide)", name)
		}
		seen[name] = true

		value, err := resolveValue(ctx, r.Client, fas.Namespace, entry.Name, entry.Value, entry.ValueFrom)
		if err != nil {
			return nil, fmt.Errorf("resolving secret %q: %w", entry.Name, err)
		}
		values = append(values, resolvedEntry{name: name, value: value, hash: secretHash(value)})
	}
	return values, nil
}

func (r *ActionSecretReconciler) failActionSecret(
	ctx context.Context,
	fas *forgev1alpha1.ActionSecret,
	message string,
) (ctrl.Result, error) {
	fas.Status.RetryCount++
	fas.Status.LastError = message
	_ = r.setActionSecretStatus(ctx, fas, phaseError, message)
	return ctrl.Result{RequeueAfter: requeueBackoff(fas.Status.RetryCount)}, nil
}

func (r *ActionSecretReconciler) setActionSecretStatus(
	ctx context.Context,
	fas *forgev1alpha1.ActionSecret,
	phase, message string,
) error {
	now := metav1.Now()
	fas.Status.Phase = phase
	if phase == phaseReady {
		fas.Status.LastSyncedAt = &now
	}

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: fas.Generation,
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
	meta.SetStatusCondition(&fas.Status.Conditions, condition)

	var latest forgev1alpha1.ActionSecret
	if err := r.Get(ctx, client.ObjectKeyFromObject(fas), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = fas.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

// secretToActionSecrets maps a changed Kubernetes Secret to the ActionSecret
// resources that read from it. Without this a rotated Secret would only reach
// Forgejo on the next resync, since a Secret change does not bump the CR's
// generation.
func (r *ActionSecretReconciler) secretToActionSecrets(ctx context.Context, obj client.Object) []reconcile.Request {
	// A Secret can only be read by an ActionSecret in its own namespace, so the
	// candidates are exactly the ones there.
	var list forgev1alpha1.ActionSecretList
	if err := r.List(ctx, &list, client.InNamespace(obj.GetNamespace())); err != nil {
		return nil
	}

	var requests []reconcile.Request
	for i := range list.Items {
		for _, entry := range list.Items[i].Spec.Secrets {
			if entry.ValueFrom == nil || entry.ValueFrom.SecretRef == nil {
				continue
			}
			if entry.ValueFrom.SecretRef.Name != obj.GetName() {
				continue
			}
			requests = append(requests, reconcile.Request{
				NamespacedName: types.NamespacedName{Namespace: list.Items[i].Namespace, Name: list.Items[i].Name},
			})
			break
		}
	}
	return requests
}

func (r *ActionSecretReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgev1alpha1.ActionSecret{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(&corev1.Secret{}, handler.EnqueueRequestsFromMapFunc(r.secretToActionSecrets)).
		// A change to the instance has to reach what is bound to it. Without this
		// a tightened spec.allowedFrom, a rotated credential or a moved URL
		// takes effect only on resources that happen to change afterwards.
		// Filtered on generation, so the instance's own status writes — one per
		// reconcile — do not wake everything.
		Watches(
			&forgev1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.actionSecretsForForgejo),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("actionsecret").
		Complete(r)
}

// secretHash returns a short SHA256 hex digest of a secret value, so a change
// can be detected without keeping the value itself in status. Forgejo Actions
// secrets are write-only, so this hash is the only handle on what was written.
func secretHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return fmt.Sprintf("%x", sum[:8])
}

// actionSecretsForForgejo enqueues the ActionSecrets bound to a changed Forgejo.
func (r *ActionSecretReconciler) actionSecretsForForgejo(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgev1alpha1.ActionSecretList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	return boundToForgejo(itemPtrs(list.Items), client.ObjectKeyFromObject(obj))
}

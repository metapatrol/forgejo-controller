package controller

import (
	"context"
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
	forgeActionVariableFinalizer = "actionvariable.forge.metapatrol.com/finalizer"

	// actionVariableResyncInterval bounds how long an out-of-band edit in the web
	// UI survives. Unlike secrets this is a cheap exact check, not a blind
	// rewrite: the adapter reads the stored value and only writes on a difference.
	actionVariableResyncInterval = 15 * time.Minute
)

// ActionVariableReconciler reconciles a ActionVariable object.
type ActionVariableReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=actionvariables,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=actionvariables/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=actionvariables/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=configmaps,verbs=get;list;watch

func (r *ActionVariableReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var fav forgev1alpha1.ActionVariable
	if err := r.Get(ctx, req.NamespacedName, &fav); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !fav.DeletionTimestamp.IsZero() {
		return r.handleActionVariableDeletion(ctx, &fav)
	}

	forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, &fav)
	if err != nil {
		if forgejoNotReady(err) {
			logger.Info("the bound Forgejo has not reconciled yet, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		// What is left is configuration: the instance does not exist, or this
		// namespace may not bind to it. Requeuing quietly would leave that
		// invisible in `kubectl get`.
		return r.failActionVariable(ctx, &fav, fmt.Sprintf("resolving the bound Forgejo: %v", err))
	}

	if !controllerutil.ContainsFinalizer(&fav, forgeActionVariableFinalizer) {
		controllerutil.AddFinalizer(&fav, forgeActionVariableFinalizer)
		if err := r.Update(ctx, &fav); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	// Resolve scopes and values up front so a failure cannot leave a fan-out
	// half-written across organizations.
	targets, err := resolveActionScopes(ctx, r.Client, fav.Namespace, fav.Spec.Scopes)
	if err != nil {
		return r.failActionVariable(ctx, &fav, fmt.Sprintf("resolving scopes: %v", err))
	}

	values, err := r.resolveVariableEntries(ctx, &fav)
	if err != nil {
		return r.failActionVariable(ctx, &fav, err.Error())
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
	contenders, err := actionVariableClaimants(ctx, r.Client, *fav.Status.ForgejoRef)
	if err != nil {
		return r.failActionVariable(ctx, &fav, err.Error())
	}
	lostPairs := pairOwners(actionClaimant{
		Namespace: fav.Namespace, Name: fav.Name,
		Created: fav.CreationTimestamp.Unix(), Pairs: selfPairs,
	}, contenders)

	// Clean up scopes that were dropped from the spec. Best effort: a scope that
	// no longer exists must not block the remaining work.
	desiredScopes := make(map[string]bool, len(targets))
	for scope := range targets {
		desiredScopes[scope] = true
	}
	previousByScope := make(map[string][]string, len(fav.Status.SyncedScopes))
	for _, prev := range fav.Status.SyncedScopes {
		if desiredScopes[prev.Scope] {
			previousByScope[prev.Scope] = prev.Variables
			continue
		}
		oldTarget, parseErr := fjAdapter.ParseActionScope(prev.Scope)
		if parseErr != nil {
			logger.Error(parseErr, "cannot clean up removed scope", "scope", prev.Scope)
			continue
		}
		for _, name := range prev.Variables {
			if delErr := forgeClient.DeleteActionVariable(ctx, oldTarget, name); delErr != nil {
				logger.Error(delErr, "failed to delete variable from removed scope",
					"scope", prev.Scope, "variable", name)
			}
		}
		logger.Info("Actions variable scope removed", "name", fav.Name, "scope", prev.Scope)
	}

	synced := make([]forgev1alpha1.SyncedVariableScope, 0, len(targets))
	written := 0
	for _, scope := range sortedKeys(targets) {
		target := targets[scope]

		names := make([]string, 0, len(values))
		for _, v := range values {
			if _, lost := lostPairs[actionPair{Scope: scope, Name: v.name}]; lost {
				continue
			}
			changed, err := forgeClient.EnsureActionVariable(ctx, target, v.name, v.value)
			if err != nil {
				return r.failActionVariable(ctx, &fav, fmt.Sprintf("EnsureActionVariable %q in %s failed: %v", v.name, scope, err))
			}
			if changed {
				written++
			}
			names = append(names, v.name)
		}

		// Entries dropped from the spec are deleted in Forgejo — the CR is the sole
		// owner of the variables it lists.
		for _, prev := range previousByScope[scope] {
			name := normalizeActionName(prev)
			if containsEntryName(values, name) {
				continue
			}
			if err := forgeClient.DeleteActionVariable(ctx, target, name); err != nil {
				return r.failActionVariable(ctx, &fav, fmt.Sprintf("DeleteActionVariable %q in %s failed: %v", name, scope, err))
			}
			logger.Info("Actions variable removed", "name", fav.Name, "scope", scope, "variable", name)
		}

		synced = append(synced, forgev1alpha1.SyncedVariableScope{Scope: scope, Variables: names})
	}

	logger.Info("ActionVariable synced",
		"name", fav.Name, "scopes", len(synced), "variables", len(values), "written", written)

	fav.Status.RetryCount = 0
	fav.Status.LastError = ""
	fav.Status.SyncedScopes = synced
	fav.Status.ScopeSummary = summarizeScopes(sortedKeys(targets))
	msg := fmt.Sprintf("%d variable(s) synced to %d scope(s)", len(values), len(synced))
	phase := phaseReady
	if len(lostPairs) > 0 {
		phase = phaseError
		msg = msg + "; " + actionConflictMessage(lostPairs)
		fav.Status.LastError = actionConflictMessage(lostPairs)
	}
	if err := r.setActionVariableStatus(ctx, &fav, phase, msg); err != nil {
		return ctrl.Result{}, err
	}

	var favList forgev1alpha1.ActionVariableList
	if err := r.List(ctx, &favList); err == nil {
		operator.SetManagedObjects("ActionVariable", len(favList.Items))
	}

	return ctrl.Result{RequeueAfter: actionVariableResyncInterval}, nil
}

// handleActionVariableDeletion removes the variables from Forgejo (unless the
// deletion policy retains them) and drops the finalizer. Failures are logged but
// never block deletion.
func (r *ActionVariableReconciler) handleActionVariableDeletion(
	ctx context.Context,
	fav *forgev1alpha1.ActionVariable,
) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if !controllerutil.ContainsFinalizer(fav, forgeActionVariableFinalizer) {
		return ctrl.Result{}, nil
	}

	if fav.Spec.DeletionPolicy != forgev1alpha1.DeletionPolicyRetain && len(fav.Status.SyncedScopes) > 0 {
		forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, fav)
		if err != nil {
			logger.Error(err, "Forgejo client not ready during deletion, continuing with finalizer removal",
				"name", fav.Name)
		} else {
			for _, scope := range fav.Status.SyncedScopes {
				target, parseErr := fjAdapter.ParseActionScope(scope.Scope)
				if parseErr != nil {
					logger.Error(parseErr, "cannot delete variables, unrecognised scope in status",
						"scope", scope.Scope)
					continue
				}
				for _, name := range scope.Variables {
					if delErr := forgeClient.DeleteActionVariable(ctx, target, name); delErr != nil {
						logger.Error(delErr, "failed to delete Actions variable, continuing with finalizer removal",
							"scope", scope.Scope, "variable", name)
					}
				}
			}
		}
	}

	controllerutil.RemoveFinalizer(fav, forgeActionVariableFinalizer)
	if err := r.Update(ctx, fav); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// resolveVariableEntries resolves every spec entry once; the same values are
// written to each scope.
func (r *ActionVariableReconciler) resolveVariableEntries(
	ctx context.Context,
	fav *forgev1alpha1.ActionVariable,
) ([]resolvedEntry, error) {
	seen := make(map[string]bool, len(fav.Spec.Variables))
	values := make([]resolvedEntry, 0, len(fav.Spec.Variables))

	for _, entry := range fav.Spec.Variables {
		name := normalizeActionName(entry.Name)
		if seen[name] {
			return nil, fmt.Errorf("duplicate variable name %q (Forgejo stores names upper-cased, so they collide)", name)
		}
		seen[name] = true

		value, err := resolveVariableValue(ctx, r.Client, fav.Namespace, entry.Name, entry.Value, entry.ValueFrom)
		if err != nil {
			return nil, fmt.Errorf("resolving variable %q: %w", entry.Name, err)
		}
		values = append(values, resolvedEntry{name: name, value: value})
	}
	return values, nil
}

func (r *ActionVariableReconciler) failActionVariable(
	ctx context.Context,
	fav *forgev1alpha1.ActionVariable,
	message string,
) (ctrl.Result, error) {
	fav.Status.RetryCount++
	fav.Status.LastError = message
	_ = r.setActionVariableStatus(ctx, fav, phaseError, message)
	return ctrl.Result{RequeueAfter: requeueBackoff(fav.Status.RetryCount)}, nil
}

func (r *ActionVariableReconciler) setActionVariableStatus(
	ctx context.Context,
	fav *forgev1alpha1.ActionVariable,
	phase, message string,
) error {
	now := metav1.Now()
	fav.Status.Phase = phase
	if phase == phaseReady {
		fav.Status.LastSyncedAt = &now
	}

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: fav.Generation,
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
	meta.SetStatusCondition(&fav.Status.Conditions, condition)

	var latest forgev1alpha1.ActionVariable
	if err := r.Get(ctx, client.ObjectKeyFromObject(fav), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = fav.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

// configMapToActionVariables maps a changed ConfigMap to the ActionVariable
// resources that read from it — a ConfigMap change does not bump the CR's
// generation, so without this the new value would wait for the resync.
func (r *ActionVariableReconciler) configMapToActionVariables(ctx context.Context, obj client.Object) []reconcile.Request {
	// A ConfigMap can only be read by an ActionVariable in its own namespace, so
	// the candidates are exactly the ones there.
	var list forgev1alpha1.ActionVariableList
	if err := r.List(ctx, &list, client.InNamespace(obj.GetNamespace())); err != nil {
		return nil
	}

	var requests []reconcile.Request
	for i := range list.Items {
		for _, entry := range list.Items[i].Spec.Variables {
			if entry.ValueFrom == nil || entry.ValueFrom.ConfigMapRef == nil {
				continue
			}
			if entry.ValueFrom.ConfigMapRef.Name != obj.GetName() {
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

func (r *ActionVariableReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgev1alpha1.ActionVariable{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(&corev1.ConfigMap{}, handler.EnqueueRequestsFromMapFunc(r.configMapToActionVariables)).
		// A change to the instance has to reach what is bound to it. Without this
		// a tightened spec.allowedFrom, a rotated credential or a moved URL
		// takes effect only on resources that happen to change afterwards.
		// Filtered on generation, so the instance's own status writes — one per
		// reconcile — do not wake everything.
		Watches(
			&forgev1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.actionVariablesForForgejo),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("actionvariable").
		Complete(r)
}

// actionVariablesForForgejo enqueues the ActionVariables bound to a changed Forgejo.
func (r *ActionVariableReconciler) actionVariablesForForgejo(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgev1alpha1.ActionVariableList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	return boundToForgejo(itemPtrs(list.Items), client.ObjectKeyFromObject(obj))
}

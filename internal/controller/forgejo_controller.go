package controller

import (
	"context"
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

const (
	conditionTypeSynced = "Synced"
	phaseReady          = "Ready"
	phaseError          = "Error"
	phaseWaiting        = "Waiting"
)

// ForgejoReconciler reconciles a Forgejo object.
type ForgejoReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=forgejos,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=forgejos/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=forgejos/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
// Namespaces are read to evaluate a Forgejo's spec.allowedFrom selector.
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=get;list;watch

func (r *ForgejoReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var instance forgejov1alpha1.Forgejo
	if err := r.Get(ctx, req.NamespacedName, &instance); err != nil {
		if apierrors.IsNotFound(err) {
			// The instance is gone; so is any reason to hold a client for it.
			// Resources still pointing at it now fail to resolve, which is the
			// honest outcome — they name something that does not exist.
			r.Clients.Forget(req.NamespacedName)
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Competing defaults are reported where they are made, not only where they
	// are felt. Without this the instances both look healthy and every resource
	// that names none goes to Error with a message about a cluster-level
	// disagreement neither of them admits to.
	if instance.Spec.Default {
		others, err := otherDefaults(ctx, r.Client, &instance)
		if err != nil {
			return ctrl.Result{}, err
		}
		if len(others) > 0 {
			msg := fmt.Sprintf("spec.default is also set on %s: exactly one Forgejo may be the default, so none of them is",
				strings.Join(others, ", "))
			instance.Status.RetryCount++
			instance.Status.LastError = msg
			if statusErr := r.setStatus(ctx, &instance, phaseError, msg); statusErr != nil {
				logger.Error(statusErr, "failed to update Forgejo status")
			}
			return ctrl.Result{RequeueAfter: requeueBackoff(instance.Status.RetryCount)}, nil
		}
	}

	// Refresh shared adapter clients from current Forgejo spec.
	if err := r.Clients.Refresh(ctx, r.Client, &instance); err != nil {
		logger.Error(err, "failed to build adapter clients from Forgejo")
		instance.Status.RetryCount++
		instance.Status.LastError = err.Error()
		if statusErr := r.setStatus(ctx, &instance, phaseError, err.Error()); statusErr != nil {
			logger.Error(statusErr, "failed to update Forgejo status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(instance.Status.RetryCount)}, nil
	}

	logger.Info("Forgejo clients refreshed", "name", instance.Name)

	attached, err := countAttached(ctx, r.Client, types.NamespacedName{Namespace: instance.Namespace, Name: instance.Name})
	if err != nil {
		return ctrl.Result{}, err
	}
	instance.Status.Attached = attached
	instance.Status.RetryCount = 0
	instance.Status.LastError = ""
	if err := r.setStatus(ctx, &instance, phaseReady, "Clients initialized successfully"); err != nil {
		return ctrl.Result{}, err
	}

	var forgejoList forgejov1alpha1.ForgejoList
	if err := r.List(ctx, &forgejoList); err == nil {
		recordResources("Forgejo", itemPtrs(forgejoList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *ForgejoReconciler) setStatus(ctx context.Context, instance *forgejov1alpha1.Forgejo, phase, message string) error {
	now := metav1.Now()
	instance.Status.Phase = phase
	instance.Status.LastSyncedAt = &now

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: instance.Generation,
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
	meta.SetStatusCondition(&instance.Status.Conditions, condition)

	var latest forgejov1alpha1.Forgejo
	if err := r.Get(ctx, client.ObjectKeyFromObject(instance), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = instance.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

// findForgejosForSecret maps a Secret to all Forgejo CRs that reference it.
// It is used as a watch handler so that changes to referenced Secrets trigger
// an immediate reconcile of the owning Forgejo.
func (r *ForgejoReconciler) findForgejosForSecret(ctx context.Context, obj client.Object) []reconcile.Request {
	logger := log.FromContext(ctx)

	// A Forgejo's credentials live in its own namespace, so only the Forgejos
	// there can be referring to this Secret.
	var forgejoList forgejov1alpha1.ForgejoList
	if err := r.List(ctx, &forgejoList, client.InNamespace(obj.GetNamespace())); err != nil {
		logger.Error(err, "failed to list Forgejos for Secret watch")
		return nil
	}

	secretName := obj.GetName()

	var requests []reconcile.Request
	for _, instance := range forgejoList.Items {
		if referencesSecret(&instance, secretName) {
			requests = append(requests, reconcile.Request{
				NamespacedName: types.NamespacedName{Namespace: instance.Namespace, Name: instance.Name},
			})
		}
	}

	return requests
}

// referencesSecret returns true if the Forgejo references the given secret name
// in any of its secretRef fields.
func referencesSecret(instance *forgejov1alpha1.Forgejo, secretName string) bool {
	if instance.Spec.TokenSecretRef != nil && instance.Spec.TokenSecretRef.Name == secretName {
		return true
	}
	if instance.Spec.CredentialsSecretRef != nil && instance.Spec.CredentialsSecretRef.Name == secretName {
		return true
	}
	return false
}

func (r *ForgejoReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		// Filtered on generation like every other kind. Every failed reconcile
		// writes status.retryCount, and without the filter that write woke the
		// reconcile straight away: RequeueAfter never got to wait, and an
		// instance with a missing credentials Secret retried hundreds of times a
		// second. Deletion still passes, and a fixed Secret arrives through the
		// Secret watch below.
		For(&forgejov1alpha1.Forgejo{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(
			&corev1.Secret{},
			handler.EnqueueRequestsFromMapFunc(r.findForgejosForSecret),
		).
		// A Forgejo's own health depends on the others: marking a second one
		// spec.default makes the first one wrong, and it would not otherwise
		// find out until its next resync. GenerationChangedPredicate keeps this
		// off status writes, which every reconcile makes — without it the
		// instances would wake each other forever.
		Watches(
			&forgejov1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.otherForgejos),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		// status.attached has to be right when someone reads it before deleting an
		// instance, so attachment changes wake the Forgejo. Create and delete
		// only: a status write on a bound resource does not change how many
		// there are, and there is one of those per reconcile of every resource
		// in the cluster.
		Watches(
			&forgejov1alpha1.User{},
			handler.EnqueueRequestsFromMapFunc(r.forgejoOf),
			builder.WithPredicates(attachmentChanged()),
		).
		Watches(
			&forgejov1alpha1.Organization{},
			handler.EnqueueRequestsFromMapFunc(r.forgejoOf),
			builder.WithPredicates(attachmentChanged()),
		).
		Watches(
			&forgejov1alpha1.Team{},
			handler.EnqueueRequestsFromMapFunc(r.forgejoOf),
			builder.WithPredicates(attachmentChanged()),
		).
		Watches(
			&forgejov1alpha1.Membership{},
			handler.EnqueueRequestsFromMapFunc(r.forgejoOf),
			builder.WithPredicates(attachmentChanged()),
		).
		Watches(
			&forgejov1alpha1.Repository{},
			handler.EnqueueRequestsFromMapFunc(r.forgejoOf),
			builder.WithPredicates(attachmentChanged()),
		).
		Watches(
			&forgejov1alpha1.Webhook{},
			handler.EnqueueRequestsFromMapFunc(r.forgejoOf),
			builder.WithPredicates(attachmentChanged()),
		).
		Watches(
			&forgejov1alpha1.ActionSecret{},
			handler.EnqueueRequestsFromMapFunc(r.forgejoOf),
			builder.WithPredicates(attachmentChanged()),
		).
		Watches(
			&forgejov1alpha1.ActionVariable{},
			handler.EnqueueRequestsFromMapFunc(r.forgejoOf),
			builder.WithPredicates(attachmentChanged()),
		).
		Watches(
			&forgejov1alpha1.OAuthApplication{},
			handler.EnqueueRequestsFromMapFunc(r.forgejoOf),
			builder.WithPredicates(attachmentChanged()),
		).
		Named("forgejo").
		Complete(r)
}

// otherDefaults names the Forgejos besides this one that claim spec.default.
func otherDefaults(ctx context.Context, c client.Client, self *forgejov1alpha1.Forgejo) ([]string, error) {
	var list forgejov1alpha1.ForgejoList
	if err := c.List(ctx, &list); err != nil {
		return nil, fmt.Errorf("listing Forgejos: %w", err)
	}
	var names []string
	for i := range list.Items {
		o := &list.Items[i]
		if o.Spec.Default && o.UID != self.UID {
			names = append(names, o.Namespace+"/"+o.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// otherForgejos enqueues every Forgejo except the one that changed.
func (r *ForgejoReconciler) otherForgejos(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgejov1alpha1.ForgejoList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	var out []reconcile.Request
	for i := range list.Items {
		o := &list.Items[i]
		if o.Namespace == obj.GetNamespace() && o.Name == obj.GetName() {
			continue
		}
		out = append(out, reconcile.Request{
			NamespacedName: types.NamespacedName{Namespace: o.Namespace, Name: o.Name},
		})
	}
	return out
}

// countAttached counts the resources bound to one instance, across every kind
// that can be.
//
// Nine cached lists per Forgejo reconcile, which costs no API call — the client
// reads from the informer cache. The alternative, a counter maintained by each
// controller, would need every path that binds or unbinds to remember to move
// it, and would drift the first time one did not.
func countAttached(ctx context.Context, c client.Client, key types.NamespacedName) (int, error) {
	total := 0
	count := func(err error, n int) error {
		if err != nil {
			return err
		}
		total += n
		return nil
	}

	var users forgejov1alpha1.UserList
	var orgs forgejov1alpha1.OrganizationList
	var teams forgejov1alpha1.TeamList
	var members forgejov1alpha1.MembershipList
	var repos forgejov1alpha1.RepositoryList
	var hooks forgejov1alpha1.WebhookList
	var secrets forgejov1alpha1.ActionSecretList
	var vars forgejov1alpha1.ActionVariableList
	var apps forgejov1alpha1.OAuthApplicationList

	for _, step := range []func() error{
		func() error { return count(c.List(ctx, &users), len(boundToForgejo(itemPtrs(users.Items), key))) },
		func() error { return count(c.List(ctx, &orgs), len(boundToForgejo(itemPtrs(orgs.Items), key))) },
		func() error { return count(c.List(ctx, &teams), len(boundToForgejo(itemPtrs(teams.Items), key))) },
		func() error { return count(c.List(ctx, &members), len(boundToForgejo(itemPtrs(members.Items), key))) },
		func() error { return count(c.List(ctx, &repos), len(boundToForgejo(itemPtrs(repos.Items), key))) },
		func() error { return count(c.List(ctx, &hooks), len(boundToForgejo(itemPtrs(hooks.Items), key))) },
		func() error { return count(c.List(ctx, &secrets), len(boundToForgejo(itemPtrs(secrets.Items), key))) },
		func() error { return count(c.List(ctx, &vars), len(boundToForgejo(itemPtrs(vars.Items), key))) },
		func() error { return count(c.List(ctx, &apps), len(boundToForgejo(itemPtrs(apps.Items), key))) },
	} {
		if err := step(); err != nil {
			return 0, err
		}
	}
	return total, nil
}

// attachmentChanged fires when a resource appears or disappears, which is when
// the number bound to an instance changes. Updates are ignored: the binding is
// recorded once and refused thereafter, so an update cannot move a resource from
// one instance to another.
func attachmentChanged() predicate.Predicate {
	return predicate.Funcs{
		CreateFunc:  func(event.CreateEvent) bool { return true },
		DeleteFunc:  func(event.DeleteEvent) bool { return true },
		UpdateFunc:  func(event.UpdateEvent) bool { return false },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}

// forgejoOf enqueues the instance a resource is bound to. A resource that has
// not recorded a binding yet could belong to any of them, so all are woken —
// there are few, and this only fires on create and delete.
func (r *ForgejoReconciler) forgejoOf(ctx context.Context, obj client.Object) []reconcile.Request {
	b, ok := obj.(bound)
	if !ok {
		return nil
	}
	ref := b.GetStatusForgejoRef()
	if ref == nil {
		ref = b.GetForgejoRef()
	}
	if ref == nil {
		var list forgejov1alpha1.ForgejoList
		if err := r.List(ctx, &list); err != nil {
			return nil
		}
		out := make([]reconcile.Request, 0, len(list.Items))
		for i := range list.Items {
			out = append(out, reconcile.Request{NamespacedName: types.NamespacedName{
				Namespace: list.Items[i].Namespace, Name: list.Items[i].Name}})
		}
		return out
	}
	resolved := ref.ResolveIn(obj.GetNamespace())
	return []reconcile.Request{{NamespacedName: types.NamespacedName{
		Namespace: resolved.Namespace, Name: resolved.Name}}}
}

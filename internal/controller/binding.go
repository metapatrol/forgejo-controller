package controller

import (
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forge-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forge-operator/internal/clients"
)

// boundTo resolves the Forgejo a resource belongs to.
//
// The ref is required by the schema, so there is nothing to guess here: the only
// work is filling in the namespace, which defaults to the resource's own. That
// default is what makes the common shape — an instance and its resources in one
// namespace — free of boilerplate, without making the binding implicit when they
// are apart.
func boundTo(ref forgev1alpha1.ForgejoRef, namespace string) types.NamespacedName {
	r := ref.ResolveIn(namespace)
	return types.NamespacedName{Namespace: r.Namespace, Name: r.Name}
}

// forgeClientFor resolves a resource's binding and hands back the client for it,
// having first checked that the resource's namespace is allowed to bind.
//
// The check lives here rather than in each controller so that a new kind cannot
// be added without it: there is one way to reach Forgejo, and it goes through
// the policy.
func forgeClientFor(
	ctx context.Context,
	c client.Client,
	store *clients.Store,
	ref forgev1alpha1.ForgejoRef,
	namespace string,
) (fjAdapter.Client, error) {
	key := boundTo(ref, namespace)

	var instance forgev1alpha1.Forgejo
	if err := c.Get(ctx, key, &instance); err != nil {
		return nil, fmt.Errorf("reading Forgejo %s: %w", key, err)
	}
	if err := allowedToBind(ctx, c, &instance, namespace); err != nil {
		return nil, err
	}

	fj, err := store.Forgejo(key)
	if err != nil {
		// Distinct from the two above: the instance exists and this namespace
		// may use it, the operator has simply not built its client yet. That
		// resolves on its own, so it requeues instead of going to Error.
		return nil, fmt.Errorf("%w: %s", errForgejoNotReady, err)
	}
	return fj, nil
}

// errForgejoNotReady marks the transient half of a binding failure: the Forgejo
// is named correctly and permitted, but has not reconciled yet.
var errForgejoNotReady = errors.New("the bound Forgejo has not reconciled yet")

// forgejoNotReady reports whether an error from forgeClientFor is the transient
// kind, which requeues, rather than the configuration kind, which is a status.
func forgejoNotReady(err error) bool { return errors.Is(err, errForgejoNotReady) }

// allowedToBind reports whether a resource in namespace may bind to the instance.
func allowedToBind(ctx context.Context, c client.Client, instance *forgev1alpha1.Forgejo, namespace string) error {
	if instance.Spec.AllowedFrom == nil || instance.Spec.AllowedFrom.NamespaceSelector == nil {
		return nil
	}
	// The instance's own namespace always may. Someone who can edit the Forgejo
	// can point it anywhere, so locking out the resources beside it protects
	// nothing and only surprises.
	if namespace == instance.Namespace {
		return nil
	}

	selector, err := metav1.LabelSelectorAsSelector(instance.Spec.AllowedFrom.NamespaceSelector)
	if err != nil {
		return fmt.Errorf("spec.allowedFrom.namespaceSelector on Forgejo %s/%s is invalid: %w",
			instance.Namespace, instance.Name, err)
	}

	var ns corev1.Namespace
	if err := c.Get(ctx, types.NamespacedName{Name: namespace}, &ns); err != nil {
		return fmt.Errorf("reading namespace %q to check spec.allowedFrom: %w", namespace, err)
	}
	if !selector.Matches(labels.Set(ns.Labels)) {
		return fmt.Errorf("namespace %q may not bind to Forgejo %s/%s: it does not match spec.allowedFrom.namespaceSelector",
			namespace, instance.Namespace, instance.Name)
	}
	return nil
}

package controller

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

// boundTo resolves the Forgejo a resource belongs to.
//
// The ref is required by the schema, so there is nothing to guess here: the only
// work is filling in the namespace, which defaults to the resource's own. That
// default is what makes the common shape — an instance and its resources in one
// namespace — free of boilerplate, without making the binding implicit when they
// are apart.
func boundTo(ref *forgejov1alpha1.ForgejoRef, namespace string) types.NamespacedName {
	if ref == nil {
		return types.NamespacedName{}
	}
	r := ref.ResolveIn(namespace)
	return types.NamespacedName{Namespace: r.Namespace, Name: r.Name}
}

// bound is a resource that belongs to a Forgejo: it may name one, and it records
// the one it was bound to.
type bound interface {
	client.Object
	GetForgejoRef() *forgejov1alpha1.ForgejoRef
	GetStatusForgejoRef() *forgejov1alpha1.ForgejoRef
	SetStatusForgejoRef(*forgejov1alpha1.ForgejoRef)
}

// resolveBinding decides which Forgejo a resource belongs to, and records the
// answer so it is never decided twice.
//
// Order: what status already says, then what the spec says, then the instance
// marked spec.default.
//
// Resolving once is the point. StorageClass's admission plugin writes the
// resolved class into the PVC at creation for the same reason: a default that
// changes later must not re-target what is already bound. Here that would mean
// creating the organisation on a second instance and orphaning the first, with
// nothing reporting a change.
func resolveBinding(ctx context.Context, c client.Client, obj bound) (forgejov1alpha1.ForgejoRef, bool, error) {
	spec := obj.GetForgejoRef()

	if recorded := obj.GetStatusForgejoRef(); recorded != nil {
		// Changing spec.forgejoRef on a bound resource is a migration between
		// instances, not an edit. It needs a human, so it is refused rather than
		// performed.
		if spec != nil {
			want := spec.ResolveIn(obj.GetNamespace())
			if want != *recorded {
				return forgejov1alpha1.ForgejoRef{}, false, fmt.Errorf(
					"spec.forgejoRef names %s/%s but this resource is bound to %s/%s: rebinding is not automatic, delete and recreate it",
					want.Namespace, want.Name, recorded.Namespace, recorded.Name)
			}
		}
		return *recorded, false, nil
	}

	if spec != nil {
		return spec.ResolveIn(obj.GetNamespace()), true, nil
	}

	def, err := defaultForgejo(ctx, c)
	if err != nil {
		return forgejov1alpha1.ForgejoRef{}, false, err
	}
	return def, true, nil
}

// defaultForgejo finds the instance marked spec.default.
//
// It fails closed on both edges. None means the resource named no instance and
// none volunteered, which is a manifest that says nothing about where it belongs.
// More than one means the cluster disagrees with itself, and picking any of them
// would bind resources to an arbitrary instance — quietly, and permanently, since
// the choice is then recorded.
func defaultForgejo(ctx context.Context, c client.Client) (forgejov1alpha1.ForgejoRef, error) {
	var list forgejov1alpha1.ForgejoList
	if err := c.List(ctx, &list); err != nil {
		return forgejov1alpha1.ForgejoRef{}, fmt.Errorf("listing Forgejos to find the default: %w", err)
	}
	var found []forgejov1alpha1.ForgejoRef
	for i := range list.Items {
		if list.Items[i].Spec.Default {
			found = append(found, forgejov1alpha1.ForgejoRef{
				Namespace: list.Items[i].Namespace, Name: list.Items[i].Name,
			})
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return forgejov1alpha1.ForgejoRef{}, fmt.Errorf(
			"no spec.forgejoRef and no Forgejo marked spec.default")
	default:
		names := make([]string, 0, len(found))
		for _, f := range found {
			names = append(names, f.Namespace+"/"+f.Name)
		}
		sort.Strings(names)
		return forgejov1alpha1.ForgejoRef{}, fmt.Errorf(
			"no spec.forgejoRef, and %d Forgejos claim spec.default (%s): exactly one may",
			len(found), strings.Join(names, ", "))
	}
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
	obj bound,
) (fjAdapter.Client, error) {
	ref, isNew, err := resolveBinding(ctx, c, obj)
	if err != nil {
		return nil, err
	}
	namespace := obj.GetNamespace()
	key := types.NamespacedName{Namespace: ref.Namespace, Name: ref.Name}

	var instance forgejov1alpha1.Forgejo
	if err := c.Get(ctx, key, &instance); err != nil {
		return nil, fmt.Errorf("reading Forgejo %s: %w", key, err)
	}
	if err := allowedToBind(ctx, c, &instance, namespace); err != nil {
		return nil, err
	}
	if isNew {
		// Recorded last, and only once the instance is known to exist and to
		// admit this namespace. A binding that cannot be used is not one worth
		// making permanent — and permanent is what recording it means.
		obj.SetStatusForgejoRef(&ref)
		if err := c.Status().Update(ctx, obj); err != nil {
			return nil, fmt.Errorf("recording the binding on %s: %w", obj.GetName(), err)
		}
	}

	fj, err := store.Forgejo(key)
	if err != nil {
		// Distinct from the two above: the instance exists and this namespace
		// may use it, the controller has simply not built its client yet. That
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
func allowedToBind(ctx context.Context, c client.Client, instance *forgejov1alpha1.Forgejo, namespace string) error {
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

// boundToForgejo turns a listed set into requests for the resources bound to one
// instance.
//
// A resource that has recorded nothing yet is woken regardless: it is bound to
// whichever Forgejo is the default, and this change may have decided that.
func boundToForgejo[T bound](items []T, key types.NamespacedName) []reconcile.Request {
	var out []reconcile.Request
	for _, o := range items {
		ref := o.GetStatusForgejoRef()
		if ref == nil {
			ref = o.GetForgejoRef()
		}
		if ref != nil {
			r := ref.ResolveIn(o.GetNamespace())
			if r.Namespace != key.Namespace || r.Name != key.Name {
				continue
			}
		}
		out = append(out, reconcile.Request{
			NamespacedName: types.NamespacedName{Namespace: o.GetNamespace(), Name: o.GetName()},
		})
	}
	return out
}

package controller

import (
	"sort"

	"sigs.k8s.io/controller-runtime/pkg/client"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
)

// claimable is what the claim machinery needs of a resource: its identity in
// Kubernetes, the Forgejo object it manages, and the instance it manages it on.
type claimable interface {
	client.Object
	forgejov1alpha1.Claimant
	GetForgejoRef() *forgejov1alpha1.ForgejoRef
	GetStatusForgejoRef() *forgejov1alpha1.ForgejoRef
}

// claimHolder names the resource that owns a claim.
type claimHolder struct {
	Namespace string
	Name      string
}

func (c claimHolder) String() string { return c.Namespace + "/" + c.Name }

// claimOwner picks the owner of a claim from everything that claims it.
//
// It is a pure function of the observed set rather than a race for a claim
// field: every reconcile computes the same answer from the same input, so
// concurrent reconciles agree without coordinating, and a stale cache resolves
// itself instead of leaving a claim wrongly held.
//
// The order is (creationTimestamp, namespace, name). The timestamp alone is not
// enough — its resolution is one second and Flux applies a whole kustomization
// within one, so without the tiebreak the owner would flicker between resources
// of equal age.
//
// A useful consequence: an owner keeps owning until it is deleted. The candidate
// set only ever grows with newer timestamps, so ownership never moves away from
// a live resource. Deletion is the only transfer, which makes it the only case
// that needs testing.
func claimOwner[T claimable](candidates []T) (T, bool) {
	var zero T
	if len(candidates) == 0 {
		return zero, false
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		ta, tb := a.GetCreationTimestamp(), b.GetCreationTimestamp()
		if !ta.Equal(&tb) {
			return ta.Before(&tb)
		}
		if a.GetNamespace() != b.GetNamespace() {
			return a.GetNamespace() < b.GetNamespace()
		}
		return a.GetName() < b.GetName()
	})
	return candidates[0], true
}

// contendersFor narrows a listed set to the resources claiming the same Forgejo
// object as self — same claim key, same instance.
func contendersFor[T claimable](self T, all []T) []T {
	// The recorded binding decides, because that is the instance the resource
	// actually writes to; the spec is only what it asked for.
	key := func(o T) string {
		ref := o.GetStatusForgejoRef()
		if ref == nil {
			ref = o.GetForgejoRef()
		}
		if ref == nil {
			// Bound to whatever the default turns out to be — the same one for
			// everyone, so it still contends.
			return "default|" + o.ClaimKey()
		}
		return forgejov1alpha1.ScopedClaimKey(*ref, o.GetNamespace(), o.ClaimKey())
	}
	want := key(self)
	out := make([]T, 0, len(all))
	for _, c := range all {
		if key(c) == want {
			out = append(out, c)
		}
	}
	return out
}

// claimIsOurs reports whether self owns its claim, naming the owner when not.
//
// Listing every resource of the kind is cheap here: controller-runtime reads
// from the informer cache, so it costs no API call. A field index would save
// the filtering, not the round trip, and is worth adding when the filtering
// starts to show.
func claimIsOurs[T claimable](self T, all []T) (claimHolder, bool) {
	owner, ok := claimOwner(contendersFor(self, all))
	if !ok {
		return claimHolder{}, true
	}
	holder := claimHolder{Namespace: owner.GetNamespace(), Name: owner.GetName()}
	// Namespace and name, not UID. They are the identity Kubernetes enforces as
	// unique, and they are never empty — a UID comparison reads as "everyone
	// wins" for any object that does not have one yet.
	return holder, holder.Namespace == self.GetNamespace() && holder.Name == self.GetName()
}

// claimConflictMessage is the one wording every kind reports, so the reason
// reads the same wherever it surfaces.
func claimConflictMessage(owner claimHolder) string {
	return "conflict: the same Forgejo object is already claimed by " + owner.String()
}

// itemPtrs turns a List's Items into the pointers the claim helpers take.
func itemPtrs[T any](items []T) []*T {
	out := make([]*T, len(items))
	for i := range items {
		out[i] = &items[i]
	}
	return out
}

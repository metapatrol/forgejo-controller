package controller

import (
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/operator"
)

// phased is a resource that records a lifecycle phase.
type phased interface {
	GetStatusPhase() string
}

// recordResources publishes both counts for one kind: how many objects there
// are, and how many of them are in which phase.
//
// The two go together deliberately. Every controller already lists its own kind
// at the end of a successful reconcile to set the count, so the phase tally is
// the same list read once more — and a count without a phase is the number that
// looks healthy while half of them are in Error.
func recordResources[T phased](kind string, items []T) {
	byPhase := make(map[string]int, 3)
	for _, item := range items {
		byPhase[item.GetStatusPhase()]++
	}
	operator.SetManagedObjects(kind, len(items))
	operator.SetResourcePhases(kind, byPhase)
}

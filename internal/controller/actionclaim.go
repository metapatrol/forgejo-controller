package controller

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
)

// ActionSecret and ActionVariable do not claim one Forgejo object; they claim
// one per (scope, entry name) pair, because a single resource fans a set of
// entries out across a set of scopes. Two resources may overlap in part — the
// same secret name in one shared organisation while differing everywhere else —
// so ownership is per pair rather than per resource.
//
// The pair, not the resource, is what Forgejo stores: an Actions secret lives at
// a scope under a name, and two writers of that name are two writers of one
// value.

// actionPair identifies one Actions secret or variable in Forgejo.
type actionPair struct {
	Scope string // as Forgejo addresses it: orgs/x, repos/x/y, user
	Name  string // normalised, because Forgejo upper-cases names
}

func (p actionPair) String() string { return p.Scope + "/" + p.Name }

// actionClaimant is the part of an ActionSecret or ActionVariable the pair-wise
// claim needs.
type actionClaimant struct {
	Namespace string
	Name      string
	Created   int64
	Pairs     map[actionPair]bool
}

// pairOwners decides, for each pair self wants, who owns it.
//
// Same rule as the single-key claim — (creationTimestamp, namespace, name),
// oldest wins — applied once per pair rather than once per resource. Returns the
// pairs self does not own, mapped to the resource that does.
func pairOwners(self actionClaimant, all []actionClaimant) map[actionPair]claimHolder {
	lost := map[actionPair]claimHolder{}
	for pair := range self.Pairs {
		var contenders []actionClaimant
		for _, c := range all {
			if c.Pairs[pair] {
				contenders = append(contenders, c)
			}
		}
		sort.Slice(contenders, func(i, j int) bool {
			a, b := contenders[i], contenders[j]
			if a.Created != b.Created {
				return a.Created < b.Created
			}
			if a.Namespace != b.Namespace {
				return a.Namespace < b.Namespace
			}
			return a.Name < b.Name
		})
		if len(contenders) == 0 {
			continue
		}
		if w := contenders[0]; w.Namespace != self.Namespace || w.Name != self.Name {
			lost[pair] = claimHolder{Namespace: w.Namespace, Name: w.Name}
		}
	}
	return lost
}

// actionConflictMessage names what was skipped and who holds it, sorted so the
// same conflict reads the same way twice.
func actionConflictMessage(lost map[actionPair]claimHolder) string {
	parts := make([]string, 0, len(lost))
	for pair, owner := range lost {
		parts = append(parts, fmt.Sprintf("%s (%s)", pair, owner))
	}
	sort.Strings(parts)
	return "skipped, already claimed elsewhere: " + strings.Join(parts, ", ")
}

// actionSecretClaimants resolves every ActionSecret bound to the same instance
// into its set of pairs.
//
// Scopes are resolved per resource because a scope may name a User rather than a
// Forgejo account directly, and two spellings of one account have to land on the
// same pair or they would not conflict when they should.
func actionSecretClaimants(
	ctx context.Context,
	c client.Client,
	instance forgejov1alpha1.ForgejoRef,
) ([]actionClaimant, error) {
	var list forgejov1alpha1.ActionSecretList
	if err := c.List(ctx, &list); err != nil {
		return nil, fmt.Errorf("listing ActionSecrets: %w", err)
	}
	out := make([]actionClaimant, 0, len(list.Items))
	for i := range list.Items {
		item := &list.Items[i]
		if !boundToSame(item.Spec.ForgejoRef, item.Status.ForgejoRef, item.Namespace, instance) {
			continue
		}
		targets, err := resolveActionScopes(ctx, c, item.Namespace, item.Spec.Scopes)
		if err != nil {
			// A resource whose scopes do not resolve claims nothing: it cannot
			// write, so it cannot be in the way.
			continue
		}
		pairs := map[actionPair]bool{}
		for scope := range targets {
			for _, e := range item.Spec.Secrets {
				pairs[actionPair{Scope: scope, Name: normalizeActionName(e.Name)}] = true
			}
		}
		out = append(out, actionClaimant{
			Namespace: item.Namespace, Name: item.Name,
			Created: item.CreationTimestamp.Unix(), Pairs: pairs,
		})
	}
	return out, nil
}

// actionVariableClaimants is the same for ActionVariable.
func actionVariableClaimants(
	ctx context.Context,
	c client.Client,
	instance forgejov1alpha1.ForgejoRef,
) ([]actionClaimant, error) {
	var list forgejov1alpha1.ActionVariableList
	if err := c.List(ctx, &list); err != nil {
		return nil, fmt.Errorf("listing ActionVariables: %w", err)
	}
	out := make([]actionClaimant, 0, len(list.Items))
	for i := range list.Items {
		item := &list.Items[i]
		if !boundToSame(item.Spec.ForgejoRef, item.Status.ForgejoRef, item.Namespace, instance) {
			continue
		}
		targets, err := resolveActionScopes(ctx, c, item.Namespace, item.Spec.Scopes)
		if err != nil {
			continue
		}
		pairs := map[actionPair]bool{}
		for scope := range targets {
			for _, e := range item.Spec.Variables {
				pairs[actionPair{Scope: scope, Name: normalizeActionName(e.Name)}] = true
			}
		}
		out = append(out, actionClaimant{
			Namespace: item.Namespace, Name: item.Name,
			Created: item.CreationTimestamp.Unix(), Pairs: pairs,
		})
	}
	return out, nil
}

// boundToSame reports whether a resource belongs to the given instance, reading
// the recorded binding first and falling back to what the spec asks for — the
// same order resolveBinding uses, without writing anything.
func boundToSame(spec *forgejov1alpha1.ForgejoRef, recorded *forgejov1alpha1.ForgejoRef, namespace string, want forgejov1alpha1.ForgejoRef) bool {
	if recorded != nil {
		return *recorded == want
	}
	if spec == nil {
		// Bound to the default, which is the same default for everyone: a
		// resource that has not recorded yet still contends.
		return true
	}
	return spec.ResolveIn(namespace) == want
}

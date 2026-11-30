package v1alpha1

import (
	"fmt"
	"strings"
)

// ClaimKey identifies the Forgejo object a resource manages, as Forgejo itself
// identifies it — not as Kubernetes names it.
//
// Two resources with the same key on the same instance describe the same thing,
// and only one of them may act. That can happen once resources are namespaced:
// Forgejo's names are instance-global, so `games/Organization/games` and
// `sandbox/Organization/games` are two Kubernetes objects for one organisation.
//
// The key never includes the instance. Callers combine it with the resolved
// forgejoRef, because the same name on two Forgejos is two different objects.
//
// +kubebuilder:object:generate=false
type Claimant interface {
	ClaimKey() string
}

// A Forgejo organisation is named by the resource itself.
func (o *Organization) ClaimKey() string { return "organization/" + o.Name }

// A user is named by spec.username, not by the resource: two resources may name
// the same Forgejo account under different Kubernetes names.
func (u *User) ClaimKey() string { return "user/" + u.Spec.Username }

// A team is named within its organisation. spec.name is optional and falls back
// to the resource name, so the key has to resolve it the same way the
// reconciler does.
func (t *Team) ClaimKey() string {
	name := t.Spec.Name
	if name == "" {
		name = t.Name
	}
	return fmt.Sprintf("team/%s/%s", t.Spec.OrganizationRef, name)
}

// A membership is the relation itself.
func (m *Membership) ClaimKey() string {
	return fmt.Sprintf("membership/%s/%s/%s", m.Spec.OrganizationRef, m.Spec.Team, m.Spec.UserRef)
}

// A repository is named by owner and its Forgejo name, which spec.name may set
// apart from the resource name.
func (r *Repository) ClaimKey() string {
	return fmt.Sprintf("repository/%s/%s", r.Spec.OwnerRef.Name, r.ForgejoName())
}

// A webhook has no unique key in Forgejo — several may share a URL on one
// target, and they are told apart by an ID the API assigns. Target plus URL is
// still the right *claim* granularity: two resources that both manage "the hook
// to X" should conflict, whatever Forgejo would let them do.
func (w *Webhook) ClaimKey() string {
	target := w.Spec.RepositoryRef
	if target == "" && w.Spec.OwnerRef != nil {
		target = w.Spec.OwnerRef.Name
	}
	// A system hook belongs to the instance. "/" cannot be an owner name, so it
	// cannot collide with one.
	if w.Spec.System {
		target = "/system"
	}
	return fmt.Sprintf("webhook/%s/%s", target, w.Spec.URL)
}

// An OAuth application is named by spec.name, falling back to the resource name.
func (a *OAuthApplication) ClaimKey() string {
	name := a.Spec.Name
	if name == "" {
		name = a.Name
	}
	return "oauthapplication/" + name
}

// ScopedClaimKey prefixes a claim key with the instance it applies to, which is
// what makes the same organisation name on two Forgejos two different claims.
func ScopedClaimKey(ref ForgejoRef, namespace, key string) string {
	r := ref.ResolveIn(namespace)
	return strings.Join([]string{r.Namespace, r.Name, key}, "|")
}

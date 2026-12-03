package cmd

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// snapshot is one consistent-enough read of every forgejo CRD in the cluster.
//
// The commands that span resources — status, tree, describe — all work from a
// snapshot rather than querying per resource, so they issue a fixed 14 list
// calls no matter how large the forgejo grows.
type snapshot struct {
	Forgejos      []forgejov1alpha1.Forgejo
	Users         []forgejov1alpha1.User
	Orgs          []forgejov1alpha1.Organization
	Teams         []forgejov1alpha1.Team
	Members       []forgejov1alpha1.Membership
	Repos         []forgejov1alpha1.Repository
	Webhooks      []forgejov1alpha1.Webhook
	ActionSecrets []forgejov1alpha1.ActionSecret
	ActionVars    []forgejov1alpha1.ActionVariable
	OAuthApps     []forgejov1alpha1.OAuthApplication
	BranchRules   []forgejov1alpha1.BranchProtection

	// Warnings records kinds that could not be listed — an uninstalled CRD, or
	// RBAC that stops short of it. A partial answer beats no answer, so these
	// are reported alongside the result instead of aborting it.
	Warnings []string
}

// fetchSnapshot lists every forgejo CRD, concurrently. Kinds the caller cannot
// read are recorded in Warnings and left empty.
func fetchSnapshot(ctx context.Context, c client.Client, opts ...client.ListOption) (*snapshot, error) {
	s := &snapshot{}
	f := newFetcher(ctx, c, s, opts...)

	var forgejos forgejov1alpha1.ForgejoList
	f.list("Forgejo", &forgejos, func() { s.Forgejos = forgejos.Items })
	var users forgejov1alpha1.UserList
	f.list("User", &users, func() { s.Users = users.Items })
	var orgs forgejov1alpha1.OrganizationList
	f.list("Organization", &orgs, func() { s.Orgs = orgs.Items })
	var teams forgejov1alpha1.TeamList
	f.list("Team", &teams, func() { s.Teams = teams.Items })
	var members forgejov1alpha1.MembershipList
	f.list("Membership", &members, func() { s.Members = members.Items })
	var repos forgejov1alpha1.RepositoryList
	f.list("Repository", &repos, func() { s.Repos = repos.Items })
	var webhooks forgejov1alpha1.WebhookList
	f.list("Webhook", &webhooks, func() { s.Webhooks = webhooks.Items })
	var actionSecrets forgejov1alpha1.ActionSecretList
	f.list("ActionSecret", &actionSecrets, func() { s.ActionSecrets = actionSecrets.Items })
	var actionVars forgejov1alpha1.ActionVariableList
	f.list("ActionVariable", &actionVars, func() { s.ActionVars = actionVars.Items })
	var oauthApps forgejov1alpha1.OAuthApplicationList
	f.list("OAuthApplication", &oauthApps, func() { s.OAuthApps = oauthApps.Items })

	var branchRules forgejov1alpha1.BranchProtectionList
	f.list("BranchProtection", &branchRules, func() { s.BranchRules = branchRules.Items })

	f.wait()

	if len(s.Warnings) == len(kindOrder) {
		return nil, fmt.Errorf("no forge resources are readable: %s", s.Warnings[0])
	}
	return s, nil
}

// fetcher runs the per-kind list calls concurrently.
//
// Sequentially a snapshot costs ten round trips: ten times the latency
// against a remote cluster, and ten times the connect timeout when the API
// server is unreachable — which is what a kubeconfig left pointing at the wrong
// context looks like from the outside. Concurrently it costs one of either.
type fetcher struct {
	ctx  context.Context
	c    client.Client
	snap *snapshot
	opts []client.ListOption

	wg sync.WaitGroup
	mu sync.Mutex
}

func newFetcher(ctx context.Context, c client.Client, snap *snapshot, opts ...client.ListOption) *fetcher {
	return &fetcher{ctx: ctx, c: c, snap: snap, opts: opts}
}

// list schedules one kind. The list call itself runs unsynchronised; assign and
// the warning append both run under the lock, so a goroutine only ever touches
// the snapshot while holding it.
func (f *fetcher) list(kind string, into client.ObjectList, assign func()) {
	f.wg.Add(1)
	go func() {
		defer f.wg.Done()
		err := f.c.List(f.ctx, into, f.opts...)

		f.mu.Lock()
		defer f.mu.Unlock()
		if err != nil {
			f.snap.Warnings = append(f.snap.Warnings, fmt.Sprintf("%s: %v", kind, err))
			return
		}
		assign()
	}()
}

// wait blocks until every kind is in, then restores a deterministic warning
// order — goroutines finish in whatever order they please.
func (f *fetcher) wait() {
	f.wg.Wait()
	sort.Strings(f.snap.Warnings)
}

// byKind returns the objects of one kind, in the order the API returned them.
func (s *snapshot) byKind(kind string) []client.Object {
	switch kind {
	case "Forgejo":
		return objectsOf(s.Forgejos)
	case "User":
		return objectsOf(s.Users)
	case "Organization":
		return objectsOf(s.Orgs)
	case "Team":
		return objectsOf(s.Teams)
	case "Membership":
		return objectsOf(s.Members)
	case "Repository":
		return objectsOf(s.Repos)
	case "Webhook":
		return objectsOf(s.Webhooks)
	case "ActionSecret":
		return objectsOf(s.ActionSecrets)
	case "ActionVariable":
		return objectsOf(s.ActionVars)
	case "OAuthApplication":
		return objectsOf(s.OAuthApps)
	case "BranchProtection":
		return objectsOf(s.BranchRules)
	default:
		return nil
	}
}

// objectsOf turns a typed item slice into client.Objects without copying the
// items — the pointers stay live into the snapshot.
func objectsOf[T any, PT interface {
	*T
	client.Object
}](items []T) []client.Object {
	out := make([]client.Object, len(items))
	for i := range items {
		out[i] = PT(&items[i])
	}
	return out
}

// ─── instance binding ────────────────────────────────────────────────────────

// boundObject is a resource that belongs to one Forgejo instance. Every kind but
// Forgejo itself is one.
type boundObject interface {
	client.Object
	GetForgejoRef() *forgejov1alpha1.ForgejoRef
	GetStatusForgejoRef() *forgejov1alpha1.ForgejoRef
}

// instanceKey identifies a Forgejo across namespaces. Two instances may share a
// name as long as they live apart, so the name alone is not enough.
type instanceKey struct {
	Namespace string
	Name      string
}

// String renders the key the way kubectl renders a namespaced object.
func (k instanceKey) String() string {
	if k.Name == "" {
		return ""
	}
	return k.Namespace + "/" + k.Name
}

// keyOf returns the key of a Forgejo resource.
func keyOf(p *forgejov1alpha1.Forgejo) instanceKey {
	return instanceKey{Namespace: p.Namespace, Name: p.Name}
}

// instanceOf answers which Forgejo a resource belongs to, the way the
// controller decides it: the binding it recorded in status.forgejoRef, then
// spec.forgejoRef, then the instance marked spec.default. A resource the
// controller has not bound yet still shows where it is headed.
//
// The last fallback, the only instance there is, covers resources that predate
// the binding fields. The zero key means no instance can be named.
func (s *snapshot) instanceOf(obj boundObject) instanceKey {
	for _, ref := range []*forgejov1alpha1.ForgejoRef{obj.GetStatusForgejoRef(), obj.GetForgejoRef()} {
		if ref != nil && ref.Name != "" {
			r := ref.ResolveIn(obj.GetNamespace())
			return instanceKey{Namespace: r.Namespace, Name: r.Name}
		}
	}
	var defaults []instanceKey
	for i := range s.Forgejos {
		if s.Forgejos[i].Spec.Default {
			defaults = append(defaults, keyOf(&s.Forgejos[i]))
		}
	}
	if len(defaults) == 1 {
		return defaults[0]
	}
	if len(defaults) == 0 && len(s.Forgejos) == 1 {
		return keyOf(&s.Forgejos[0])
	}
	return instanceKey{}
}

// namespaces counts the distinct namespaces the snapshot's resources live in,
// which decides whether output has to name them.
func (s *snapshot) namespaces() int {
	seen := map[string]bool{}
	for _, kind := range kindOrder {
		for _, obj := range s.byKind(kind) {
			seen[obj.GetNamespace()] = true
		}
	}
	return len(seen)
}

// ─── generic status access ────────────────────────────────────────────────────

// resourceState is the part of a status every forge CRD shares. Reading it
// through the unstructured converter rather than a type switch keeps this file
// from needing an arm per kind — the field names are conventional across all eleven.
type resourceState struct {
	Kind       string
	Namespace  string
	Name       string
	Phase      string
	Message    string
	Created    time.Time
	Deleting   bool
	Conditions []metav1.Condition
}

func stateOf(kind string, obj client.Object) resourceState {
	st := resourceState{
		Kind:      kind,
		Namespace: obj.GetNamespace(),
		Name:      obj.GetName(),
		Created:   obj.GetCreationTimestamp().Time,
		Deleting:  obj.GetDeletionTimestamp() != nil,
	}

	u, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		st.Phase = "Unknown"
		st.Message = err.Error()
		return st
	}

	st.Phase, _, _ = unstructured.NestedString(u, "status", "phase")
	st.Message, _, _ = unstructured.NestedString(u, "status", "lastError")
	st.Conditions = conditionsOf(u)

	if st.Deleting {
		st.Phase = "Terminating"
	}
	return st
}

// ready reports whether the resource is in its healthy steady state. A resource
// that has never been reconciled has no phase at all and is not ready.
func (s resourceState) ready() bool { return s.Phase == "Ready" }

func conditionsOf(u map[string]any) []metav1.Condition {
	raw, ok, _ := unstructured.NestedSlice(u, "status", "conditions")
	if !ok {
		return nil
	}
	out := make([]metav1.Condition, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		c := metav1.Condition{}
		c.Type, _, _ = unstructured.NestedString(m, "type")
		status, _, _ := unstructured.NestedString(m, "status")
		c.Status = metav1.ConditionStatus(status)
		c.Reason, _, _ = unstructured.NestedString(m, "reason")
		c.Message, _, _ = unstructured.NestedString(m, "message")
		if ts, ok, _ := unstructured.NestedString(m, "lastTransitionTime"); ok {
			if t, err := time.Parse(time.RFC3339, ts); err == nil {
				c.LastTransitionTime = metav1.NewTime(t)
			}
		}
		out = append(out, c)
	}
	return out
}

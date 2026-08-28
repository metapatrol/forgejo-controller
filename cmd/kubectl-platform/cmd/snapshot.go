package cmd

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// snapshot is one consistent-enough read of every platform CRD in the cluster.
//
// The commands that span resources — status, tree, describe — all work from a
// snapshot rather than querying per resource, so they issue a fixed 14 list
// calls no matter how large the platform grows.
type snapshot struct {
	Platforms     []platformv1alpha1.Platform
	Users         []platformv1alpha1.PlatformUser
	Orgs          []platformv1alpha1.ForgeOrganization
	Teams         []platformv1alpha1.ForgeTeam
	Members       []platformv1alpha1.TeamMember
	Repos         []platformv1alpha1.ForgeRepository
	Webhooks      []platformv1alpha1.ForgeWebhook
	ActionSecrets []platformv1alpha1.ForgeActionSecret
	ActionVars    []platformv1alpha1.ForgeActionVariable
	OAuthApps     []platformv1alpha1.ForgeOAuthApplication
	GlobalSecrets []platformv1alpha1.CIGlobalSecret
	OrgSecrets    []platformv1alpha1.CIOrganizationSecret
	RepoSecrets   []platformv1alpha1.CIRepositorySecret
	CronJobs      []platformv1alpha1.CICronJob

	// Warnings records kinds that could not be listed — an uninstalled CRD, or
	// RBAC that stops short of it. A partial answer beats no answer, so these
	// are reported alongside the result instead of aborting it.
	Warnings []string
}

// fetchSnapshot lists every platform CRD, concurrently. Kinds the caller cannot
// read are recorded in Warnings and left empty.
func fetchSnapshot(ctx context.Context, c client.Client) (*snapshot, error) {
	s := &snapshot{}
	f := newFetcher(ctx, c, s)

	var platforms platformv1alpha1.PlatformList
	f.list("Platform", &platforms, func() { s.Platforms = platforms.Items })
	var users platformv1alpha1.PlatformUserList
	f.list("PlatformUser", &users, func() { s.Users = users.Items })
	var orgs platformv1alpha1.ForgeOrganizationList
	f.list("ForgeOrganization", &orgs, func() { s.Orgs = orgs.Items })
	var teams platformv1alpha1.ForgeTeamList
	f.list("ForgeTeam", &teams, func() { s.Teams = teams.Items })
	var members platformv1alpha1.TeamMemberList
	f.list("TeamMember", &members, func() { s.Members = members.Items })
	var repos platformv1alpha1.ForgeRepositoryList
	f.list("ForgeRepository", &repos, func() { s.Repos = repos.Items })
	var webhooks platformv1alpha1.ForgeWebhookList
	f.list("ForgeWebhook", &webhooks, func() { s.Webhooks = webhooks.Items })
	var actionSecrets platformv1alpha1.ForgeActionSecretList
	f.list("ForgeActionSecret", &actionSecrets, func() { s.ActionSecrets = actionSecrets.Items })
	var actionVars platformv1alpha1.ForgeActionVariableList
	f.list("ForgeActionVariable", &actionVars, func() { s.ActionVars = actionVars.Items })
	var oauthApps platformv1alpha1.ForgeOAuthApplicationList
	f.list("ForgeOAuthApplication", &oauthApps, func() { s.OAuthApps = oauthApps.Items })
	var globalSecrets platformv1alpha1.CIGlobalSecretList
	f.list("CIGlobalSecret", &globalSecrets, func() { s.GlobalSecrets = globalSecrets.Items })
	var orgSecrets platformv1alpha1.CIOrganizationSecretList
	f.list("CIOrganizationSecret", &orgSecrets, func() { s.OrgSecrets = orgSecrets.Items })
	var repoSecrets platformv1alpha1.CIRepositorySecretList
	f.list("CIRepositorySecret", &repoSecrets, func() { s.RepoSecrets = repoSecrets.Items })
	var cronJobs platformv1alpha1.CICronJobList
	f.list("CICronJob", &cronJobs, func() { s.CronJobs = cronJobs.Items })

	f.wait()

	if len(s.Warnings) == len(kindOrder) {
		return nil, fmt.Errorf("no platform resources are readable: %s", s.Warnings[0])
	}
	return s, nil
}

// fetcher runs the per-kind list calls concurrently.
//
// Sequentially a snapshot costs fourteen round trips: fourteen times the latency
// against a remote cluster, and fourteen times the connect timeout when the API
// server is unreachable — which is what a kubeconfig left pointing at the wrong
// context looks like from the outside. Concurrently it costs one of either.
type fetcher struct {
	ctx  context.Context
	c    client.Client
	snap *snapshot

	wg sync.WaitGroup
	mu sync.Mutex
}

func newFetcher(ctx context.Context, c client.Client, snap *snapshot) *fetcher {
	return &fetcher{ctx: ctx, c: c, snap: snap}
}

// list schedules one kind. The list call itself runs unsynchronised; assign and
// the warning append both run under the lock, so a goroutine only ever touches
// the snapshot while holding it.
func (f *fetcher) list(kind string, into client.ObjectList, assign func()) {
	f.wg.Add(1)
	go func() {
		defer f.wg.Done()
		err := f.c.List(f.ctx, into)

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
	case "Platform":
		return objectsOf(s.Platforms)
	case "PlatformUser":
		return objectsOf(s.Users)
	case "ForgeOrganization":
		return objectsOf(s.Orgs)
	case "ForgeTeam":
		return objectsOf(s.Teams)
	case "TeamMember":
		return objectsOf(s.Members)
	case "ForgeRepository":
		return objectsOf(s.Repos)
	case "ForgeWebhook":
		return objectsOf(s.Webhooks)
	case "ForgeActionSecret":
		return objectsOf(s.ActionSecrets)
	case "ForgeActionVariable":
		return objectsOf(s.ActionVars)
	case "ForgeOAuthApplication":
		return objectsOf(s.OAuthApps)
	case "CIGlobalSecret":
		return objectsOf(s.GlobalSecrets)
	case "CIOrganizationSecret":
		return objectsOf(s.OrgSecrets)
	case "CIRepositorySecret":
		return objectsOf(s.RepoSecrets)
	case "CICronJob":
		return objectsOf(s.CronJobs)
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

// ─── generic status access ────────────────────────────────────────────────────

// resourceState is the part of a status every platform CRD shares. Reading it
// through the unstructured converter rather than a type switch keeps this file
// from needing an arm per kind — the field names are conventional across all
// fourteen, and a kind that omits phase falls back to its Synced condition.
type resourceState struct {
	Kind       string
	Name       string
	Phase      string
	Message    string
	Created    time.Time
	Deleting   bool
	Conditions []metav1.Condition
}

func stateOf(kind string, obj client.Object) resourceState {
	st := resourceState{
		Kind:     kind,
		Name:     obj.GetName(),
		Created:  obj.GetCreationTimestamp().Time,
		Deleting: obj.GetDeletionTimestamp() != nil,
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

	// CIGlobalSecret carries no phase field; derive one from its condition so
	// the health table has something to show.
	if st.Phase == "" {
		if c := findCondition(st.Conditions, "Synced"); c != nil {
			switch c.Status {
			case metav1.ConditionTrue:
				st.Phase = "Ready"
			case metav1.ConditionFalse:
				st.Phase = "Error"
			default:
				st.Phase = "Unknown"
			}
			if st.Message == "" && c.Status != metav1.ConditionTrue {
				st.Message = c.Message
			}
		}
	}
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

func findCondition(conds []metav1.Condition, condType string) *metav1.Condition {
	for i := range conds {
		if conds[i].Type == condType {
			return &conds[i]
		}
	}
	return nil
}

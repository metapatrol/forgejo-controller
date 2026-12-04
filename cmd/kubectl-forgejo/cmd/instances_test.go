package cmd

import (
	"testing"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// twoInstances is a cluster with two Forgejos that share every name: each is
// called "default", lives in its own namespace, and carries an organization
// "platform" with a team, a user "automation" and a repository. Every resource
// records its binding in status, as the controller writes it.
func twoInstances() []client.Object {
	var objs []client.Object
	for _, ns := range []string{"team-a", "team-b"} {
		bound := &forgejov1alpha1.ForgejoRef{Namespace: ns, Name: "default"}
		objs = append(objs,
			&forgejov1alpha1.Forgejo{
				ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "default"},
				Spec:       forgejov1alpha1.ForgejoSpec{URL: "https://" + ns + ".example.com"},
				Status:     forgejov1alpha1.ForgejoStatus{Phase: "Ready"},
			},
			&forgejov1alpha1.User{
				ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "automation"},
				Spec:       forgejov1alpha1.UserSpec{Username: "automation", ForgejoRef: &forgejov1alpha1.ForgejoRef{Name: "default"}},
				Status:     forgejov1alpha1.UserStatus{Phase: "Ready", ForgejoRef: bound},
			},
			&forgejov1alpha1.Organization{
				ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "platform"},
				Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: &forgejov1alpha1.ForgejoRef{Name: "default"}},
				Status:     forgejov1alpha1.OrganizationStatus{Phase: "Ready", ForgejoRef: bound},
			},
			&forgejov1alpha1.Team{
				ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "maintainers"},
				Spec: forgejov1alpha1.TeamSpec{
					ForgejoRef:      &forgejov1alpha1.ForgejoRef{Name: "default"},
					OrganizationRef: "platform", Permission: "write",
				},
				Status: forgejov1alpha1.TeamStatus{Phase: "Ready", ForgejoRef: bound},
			},
			&forgejov1alpha1.Repository{
				ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "app"},
				Spec: forgejov1alpha1.RepositorySpec{
					ForgejoRef: &forgejov1alpha1.ForgejoRef{Name: "default"},
					OwnerRef:   forgejov1alpha1.OwnerRef{Name: "platform"},
				},
				Status: forgejov1alpha1.RepositoryStatus{Phase: "Ready", ForgejoRef: bound},
			},
		)
	}
	return objs
}

// snapshotOf builds a snapshot from objects without an API server.
func snapshotOf(t *testing.T, objs []client.Object) *snapshot {
	t.Helper()
	_, c := newTestOptions(objs...)
	snap, err := fetchSnapshot(t.Context(), c, "")
	require.NoError(t, err)
	return snap
}

func TestBuildTreeGivesEveryInstanceItsOwnTree(t *testing.T) {
	forest := buildTree(snapshotOf(t, twoInstances()))
	require.Len(t, forest, 2, "two Forgejos and nothing unbound")

	for _, ns := range []string{"team-a", "team-b"} {
		root := findNodes(forest, "Forgejo", ns, "default")
		require.Len(t, root, 1)

		org := findNodes(forest, "Organization", ns, "platform")
		require.Len(t, org, 1)
		assert.Same(t, root[0], findParent(forest, org[0]), "%s: the organization hangs from its own instance", ns)

		team := findNodes(forest, "Team", ns, "maintainers")
		require.Len(t, team, 1)
		assert.Same(t, org[0], findParent(forest, team[0]), "%s: the team finds the organization of the same name on its own instance", ns)

		repo := findNodes(forest, "Repository", ns, "app")
		require.Len(t, repo, 1)
		assert.Same(t, org[0], findParent(forest, repo[0]), ns)

		user := findNodes(forest, "User", ns, "automation")
		require.Len(t, user, 1)
		assert.Same(t, root[0], findParent(forest, user[0]), ns)
	}
}

func TestBuildTreeFollowsABindingIntoAnotherNamespace(t *testing.T) {
	// The common production shape: the Forgejo CR next to the instance, the
	// resources in the controller's namespace, bound by spec.forgejoRef.
	snap := snapshotOf(t, []client.Object{
		&forgejov1alpha1.Forgejo{ObjectMeta: metav1.ObjectMeta{Namespace: "forgejo", Name: "default"}},
		&forgejov1alpha1.Forgejo{ObjectMeta: metav1.ObjectMeta{Namespace: "staging", Name: "default"}},
		&forgejov1alpha1.Organization{
			ObjectMeta: metav1.ObjectMeta{Namespace: "forge-system", Name: "platform"},
			Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: &forgejov1alpha1.ForgejoRef{Namespace: "forgejo", Name: "default"}},
		},
	})
	forest := buildTree(snap)

	org := findNode(forest, "Organization", "platform")
	require.NotNil(t, org)
	parent := findParent(forest, org)
	require.NotNil(t, parent)
	assert.Equal(t, "forgejo", parent.Namespace, "a spec.forgejoRef not yet recorded in status still decides")
}

func TestBuildTreeShowsAnInstanceOutsideTheListing(t *testing.T) {
	// Listing one namespace leaves out the Forgejo of another; its resources
	// still group under it rather than under "no Forgejo".
	snap := snapshotOf(t, []client.Object{
		&forgejov1alpha1.Organization{
			ObjectMeta: metav1.ObjectMeta{Namespace: "forge-system", Name: "platform"},
			Status:     forgejov1alpha1.OrganizationStatus{ForgejoRef: &forgejov1alpha1.ForgejoRef{Namespace: "forgejo", Name: "default"}},
		},
	})
	snap.Scope = "forge-system"
	forest := buildTree(snap)
	require.Len(t, forest, 1)
	assert.Equal(t, "Forgejo/default", forest[0].ref())
	assert.Equal(t, "forgejo", forest[0].Namespace)
	assert.Equal(t, "not in this listing", forest[0].Detail)

	// Listed across every namespace, the same placeholder means the instance
	// does not exist, and says so.
	snap.Scope = ""
	assert.Equal(t, "does not exist", buildTree(snap)[0].Detail)
}

// The controller looks up a repository's ownerRef in the repository's own
// namespace. An organization of that name elsewhere, even on the same
// instance, is not its owner, and the tree must not draw it as one.
func TestBuildTreeResolvesARepositoryOwnerInItsOwnNamespace(t *testing.T) {
	ref := &forgejov1alpha1.ForgejoRef{Namespace: "forge", Name: "a"}
	snap := snapshotOf(t, []client.Object{
		&forgejov1alpha1.Forgejo{ObjectMeta: metav1.ObjectMeta{Namespace: "forge", Name: "a"}},
		&forgejov1alpha1.Organization{
			ObjectMeta: metav1.ObjectMeta{Namespace: "forge", Name: "platform"},
			Status:     forgejov1alpha1.OrganizationStatus{ForgejoRef: ref},
		},
		&forgejov1alpha1.Repository{
			ObjectMeta: metav1.ObjectMeta{Namespace: "apps", Name: "service"},
			Spec:       forgejov1alpha1.RepositorySpec{OwnerRef: forgejov1alpha1.OwnerRef{Name: "platform"}},
			Status:     forgejov1alpha1.RepositoryStatus{ForgejoRef: ref},
		},
		&forgejov1alpha1.Repository{
			ObjectMeta: metav1.ObjectMeta{Namespace: "forge", Name: "app"},
			Spec:       forgejov1alpha1.RepositorySpec{OwnerRef: forgejov1alpha1.OwnerRef{Name: "platform"}},
			Status:     forgejov1alpha1.RepositoryStatus{ForgejoRef: ref},
		},
	})
	forest := buildTree(snap)

	app := findNodes(forest, "Repository", "forge", "app")
	require.Len(t, app, 1)
	assert.Equal(t, "Organization/platform", findParent(forest, app[0]).ref())

	service := findNodes(forest, "Repository", "apps", "service")
	require.Len(t, service, 1)
	assert.Equal(t, "(external)", findParent(forest, service[0]).Kind)
}

func TestBuildTreeBindsUnboundResourcesToTheDefaultInstance(t *testing.T) {
	snap := snapshotOf(t, []client.Object{
		&forgejov1alpha1.Forgejo{ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "one"}},
		&forgejov1alpha1.Forgejo{
			ObjectMeta: metav1.ObjectMeta{Namespace: "b", Name: "two"},
			Spec:       forgejov1alpha1.ForgejoSpec{Default: true},
		},
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "platform"}},
	})
	forest := buildTree(snap)
	parent := findParent(forest, findNode(forest, "Organization", "platform"))
	require.NotNil(t, parent)
	assert.Equal(t, "Forgejo/two", parent.ref())
}

func TestBuildTreeDoesNotGuessBetweenInstances(t *testing.T) {
	snap := snapshotOf(t, []client.Object{
		&forgejov1alpha1.Forgejo{ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "one"}},
		&forgejov1alpha1.Forgejo{ObjectMeta: metav1.ObjectMeta{Namespace: "b", Name: "two"}},
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "platform"}},
	})
	forest := buildTree(snap)
	parent := findParent(forest, findNode(forest, "Organization", "platform"))
	require.NotNil(t, parent)
	assert.Equal(t, "(no Forgejo)", parent.Kind)
}

func TestPrintTreeNamesNamespacesWhenItSpansSeveral(t *testing.T) {
	o, _ := newTestOptions(twoInstances()...)
	o.namespace = ""

	out, _, err := run(t, newTreeCommand(o))
	require.NoError(t, err)
	assert.Contains(t, out, "NAMESPACE")
	assert.Contains(t, out, "team-a")
	assert.Contains(t, out, "team-b")

	_, _, err = run(t, newTreeCommand(o), "organization/platform")
	assert.ErrorContains(t, err, "several namespaces (team-a, team-b)")
}

func TestStatusNamesTheInstanceOfEveryResource(t *testing.T) {
	report := buildStatusReport(snapshotOf(t, twoInstances()), false)
	require.NotEmpty(t, report.Resources)
	for _, e := range report.Resources {
		if e.Kind == "Forgejo" {
			assert.Empty(t, e.Forgejo)
			continue
		}
		assert.Equal(t, e.Namespace+"/default", e.Forgejo, "%s %s/%s", e.Kind, e.Namespace, e.Name)
	}
	assert.Equal(t, 2, report.Instances)
	assert.Equal(t, 2, report.Namespaces)
}

func TestStatusSpansNamespacesUnlessOneIsNamed(t *testing.T) {
	o, _ := newTestOptions(twoInstances()...)

	// -n names one: only its resources, and no namespace or instance column.
	o.namespace = "team-a"
	out, _, err := run(t, newStatusCommand(o))
	require.NoError(t, err)
	assert.Contains(t, out, "5 resources")
	assert.NotContains(t, out, "team-b")
	assert.NotContains(t, out, "FORGEJO")

	// Without -n: every namespace, with both columns.
	o.namespace = ""
	out, _, err = run(t, newStatusCommand(o))
	require.NoError(t, err)
	assert.Contains(t, out, "10 resources")
	assert.Contains(t, out, "NAMESPACE")
	assert.Contains(t, out, "FORGEJO")
	assert.Contains(t, out, "team-b/default")
}

func TestDescribeFindsAUniqueNameFromAnyNamespace(t *testing.T) {
	objs := []client.Object{
		&forgejov1alpha1.Forgejo{ObjectMeta: metav1.ObjectMeta{Namespace: "forgejo", Name: "default"}},
		&forgejov1alpha1.Organization{
			ObjectMeta: metav1.ObjectMeta{Namespace: "forge-system", Name: "platform"},
			Status:     forgejov1alpha1.OrganizationStatus{ForgejoRef: &forgejov1alpha1.ForgejoRef{Namespace: "forgejo", Name: "default"}},
		},
	}
	o, _ := newTestOptions(objs...)
	o.namespace, o.resolvedNS = "", "default" // the kubeconfig's namespace holds nothing

	out, _, err := run(t, newDescribeCommand(o), "organization/platform")
	require.NoError(t, err)
	assert.Contains(t, out, "Namespace: forge-system")
	assert.Contains(t, out, "Forgejo:   forgejo/default")
	assert.Contains(t, out, "belongs to")

	// An explicit -n is not second-guessed.
	o.namespace = "default"
	_, _, err = run(t, newDescribeCommand(o), "organization/platform")
	assert.ErrorContains(t, err, "not found in namespace default")
}

func TestDescribeAsksForANamespaceWhenTheNameIsAmbiguous(t *testing.T) {
	o, _ := newTestOptions(twoInstances()...)
	o.namespace, o.resolvedNS = "", "default"

	_, _, err := run(t, newDescribeCommand(o), "organization/platform")
	assert.ErrorContains(t, err, "several namespaces (team-a, team-b)")

	o.namespace = "team-b"
	out, _, err := run(t, newDescribeCommand(o), "organization/platform")
	require.NoError(t, err)
	assert.Contains(t, out, "Forgejo:   team-b/default")
}

// oneNamespaceTwoInstances keeps two Forgejos side by side in one namespace,
// with resources bound to either by spec.forgejoRef alone.
func oneNamespaceTwoInstances() []client.Object {
	on := func(name string) *forgejov1alpha1.ForgejoRef { return &forgejov1alpha1.ForgejoRef{Name: name} }
	meta := func(name string) metav1.ObjectMeta { return metav1.ObjectMeta{Namespace: "forge", Name: name} }
	return []client.Object{
		&forgejov1alpha1.Forgejo{ObjectMeta: meta("a")},
		&forgejov1alpha1.Forgejo{ObjectMeta: meta("b")},
		&forgejov1alpha1.User{ObjectMeta: meta("bot"), Spec: forgejov1alpha1.UserSpec{ForgejoRef: on("a"), Username: "bot"}},
		&forgejov1alpha1.Organization{ObjectMeta: meta("platform"), Spec: forgejov1alpha1.OrganizationSpec{ForgejoRef: on("a")}},
		&forgejov1alpha1.Organization{ObjectMeta: meta("tools"), Spec: forgejov1alpha1.OrganizationSpec{ForgejoRef: on("b")}},
		// Names an organization whose CR belongs to the other instance.
		&forgejov1alpha1.Team{ObjectMeta: meta("devs"), Spec: forgejov1alpha1.TeamSpec{ForgejoRef: on("b"), OrganizationRef: "platform", Permission: "read"}},
		&forgejov1alpha1.Repository{ObjectMeta: meta("dotfiles"), Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: on("a"), OwnerRef: forgejov1alpha1.OwnerRef{Name: "bot", Kind: "User"},
		}},
		// The same User CR, but from a repository on the other instance.
		&forgejov1alpha1.Repository{ObjectMeta: meta("elsewhere"), Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: on("b"), OwnerRef: forgejov1alpha1.OwnerRef{Name: "bot", Kind: "User"},
		}},
		&forgejov1alpha1.OAuthApplication{ObjectMeta: meta("sso"), Spec: forgejov1alpha1.OAuthApplicationSpec{
			ForgejoRef: on("b"), OwnerRef: &forgejov1alpha1.OAuthApplicationOwnerRef{Name: "bot"},
		}},
	}
}

func TestBuildTreeKeepsInstancesInOneNamespaceApart(t *testing.T) {
	forest := buildTree(snapshotOf(t, oneNamespaceTwoInstances()))

	parentOf := func(kind, name string) string {
		n := findNode(forest, kind, name)
		require.NotNil(t, n, "%s/%s", kind, name)
		p := findParent(forest, n)
		require.NotNil(t, p, "%s/%s", kind, name)
		return p.ref()
	}
	assert.Equal(t, "Forgejo/a", parentOf("Organization", "platform"))
	assert.Equal(t, "Forgejo/b", parentOf("Organization", "tools"))
	assert.Equal(t, "User/bot", parentOf("Repository", "dotfiles"), "same instance: under the user")

	// A User CR describes an account on its own instance only. From the other
	// instance the name is not declared by any CR, so these are external — not
	// hung under a user or an organization on the wrong instance.
	for _, ref := range [][2]string{{"Team", "devs"}, {"Repository", "elsewhere"}, {"OAuthApplication", "sso"}} {
		assert.Equal(t, "(external)/references no CR declares", parentOf(ref[0], ref[1]), "%s/%s", ref[0], ref[1])
	}
}

func TestStatusTellsInstancesInOneNamespaceApart(t *testing.T) {
	o, _ := newTestOptions(oneNamespaceTwoInstances()...)
	o.namespace = "forge"

	out, _, err := run(t, newStatusCommand(o))
	require.NoError(t, err)
	assert.Contains(t, out, "FORGEJO")
	assert.Contains(t, out, "forge/a")
	assert.Contains(t, out, "forge/b")
	assert.NotContains(t, out, "NAMESPACE", "one namespace needs no column for it")
}

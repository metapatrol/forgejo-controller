package cmd

import (
	"bytes"
	"testing"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// testSnapshot is a small but complete forge: one organization with a team,
// a member and a repository, plus a service account that owns an OAuth app.
func testSnapshot() *snapshot {
	return &snapshot{
		Forgejos: []forgejov1alpha1.Forgejo{{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "default"},
			Spec:       forgejov1alpha1.ForgejoSpec{URL: "https://forgejo.example.com"},
			Status:     forgejov1alpha1.ForgejoStatus{Phase: "Ready"},
		}},
		Users: []forgejov1alpha1.User{
			{
				ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "automation"},
				Spec:       forgejov1alpha1.UserSpec{Username: "automation", ServiceAccount: true},
				Status:     forgejov1alpha1.UserStatus{Phase: "Ready"},
			},
			{
				ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "jdoe"},
				Spec:       forgejov1alpha1.UserSpec{Username: "jdoe"},
				Status:     forgejov1alpha1.UserStatus{Phase: "Ready"},
			},
		},
		Orgs: []forgejov1alpha1.Organization{{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "platform"},
			Spec:       forgejov1alpha1.OrganizationSpec{Visibility: "private"},
			Status:     forgejov1alpha1.OrganizationStatus{Phase: "Ready"},
		}},
		Teams: []forgejov1alpha1.Team{{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "maintainers"},
			Spec: forgejov1alpha1.TeamSpec{
				OrganizationRef: "platform",
				Permission:      "write",
			},
			Status: forgejov1alpha1.TeamStatus{Phase: "Ready"},
		}},
		Members: []forgejov1alpha1.Membership{{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "jdoe-maintainers"},
			Spec: forgejov1alpha1.MembershipSpec{
				UserRef:         "jdoe",
				OrganizationRef: "platform",
				Team:            "maintainers",
			},
			Status: forgejov1alpha1.MembershipStatus{Phase: "Ready"},
		}},
		Repos: []forgejov1alpha1.Repository{{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "forgejo-controller"},
			Spec: forgejov1alpha1.RepositorySpec{
				OwnerRef: forgejov1alpha1.OwnerRef{Name: "platform"},
				Private:  true,
			},
			Status: forgejov1alpha1.RepositoryStatus{Phase: "Ready"},
		}},
		OAuthApps: []forgejov1alpha1.OAuthApplication{{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "envoy-gateway"},
			Spec: forgejov1alpha1.OAuthApplicationSpec{
				OwnerRef:     &forgejov1alpha1.OAuthApplicationOwnerRef{Name: "automation"},
				RedirectURIs: []string{"https://id.example.com/oauth2/callback"},
			},
			Status: forgejov1alpha1.OAuthApplicationStatus{Phase: "Ready", ClientID: "abc-123"},
		}},
	}
}

func TestBuildTreeNestsResourcesUnderWhatTheyReference(t *testing.T) {
	forest := buildTree(testSnapshot())
	require.Len(t, forest, 1, "one Forgejo means one root")

	root := forest[0]
	assert.Equal(t, "Forgejo/default", root.ref())

	org := findNode(forest, "Organization", "platform")
	require.NotNil(t, org)

	team := findNode(forest, "Team", "maintainers")
	require.NotNil(t, team)
	assert.Same(t, org, findParent(forest, team), "a team hangs from its organization")

	member := findNode(forest, "Membership", "jdoe-maintainers")
	require.NotNil(t, member)
	assert.Same(t, team, findParent(forest, member), "a member hangs from its team")

	repo := findNode(forest, "Repository", "forgejo-controller")
	require.NotNil(t, repo)
	assert.Same(t, org, findParent(forest, repo))

	app := findNode(forest, "OAuthApplication", "envoy-gateway")
	require.NotNil(t, app)
	assert.Equal(t, "User/automation", findParent(forest, app).ref(),
		"spec.ownerRef binds the application to a User")
}

func TestBuildTreeResolvesUserOwnedRepositoriesByUsername(t *testing.T) {
	snap := testSnapshot()
	// A repository owned by a user is addressed by the Forgejo username, which
	// the CR may spell differently from its resource name.
	snap.Users[1].Spec.Username = "jane.doe"
	snap.Repos = append(snap.Repos, forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "dotfiles"},
		Spec: forgejov1alpha1.RepositorySpec{
			OwnerRef: forgejov1alpha1.OwnerRef{Name: "jdoe", Kind: "User"},
		},
	})
	forest := buildTree(snap)
	repo := findNode(forest, "Repository", "dotfiles")
	require.NotNil(t, repo)
	assert.Equal(t, "User/jdoe", findParent(forest, repo).ref())
}

func TestBuildTreeListsUndeclaredReferencesSeparately(t *testing.T) {
	snap := testSnapshot()
	// The Owners team is built into Forgejo and needs no Team CR, so this
	// member falls back to the organization rather than becoming an orphan.
	snap.Members = append(snap.Members, forgejov1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "jdoe-owners"},
		Spec: forgejov1alpha1.MembershipSpec{
			UserRef: "jdoe", OrganizationRef: "platform", Team: "Owners",
		},
	})
	// This one names an organization no CR declares.
	snap.Members = append(snap.Members, forgejov1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "jdoe-elsewhere"},
		Spec: forgejov1alpha1.MembershipSpec{
			UserRef: "jdoe", OrganizationRef: "not-declared", Team: "devs",
		},
	})

	forest := buildTree(snap)

	owners := findNode(forest, "Membership", "jdoe-owners")
	require.NotNil(t, owners)
	assert.Equal(t, "Organization/platform", findParent(forest, owners).ref())

	external := forest[len(forest)-1]
	assert.Equal(t, "(external)", external.Kind)
	require.Len(t, external.Children, 1)
	assert.Equal(t, "Membership/jdoe-elsewhere", external.Children[0].ref())
}

func TestBuildTreePlacesScopedActionSecretsOncePerScope(t *testing.T) {
	snap := testSnapshot()
	snap.ActionSecrets = append(snap.ActionSecrets, forgejov1alpha1.ActionSecret{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "registry"},
		Spec: forgejov1alpha1.ActionSecretSpec{
			Scopes: []forgejov1alpha1.ActionScope{
				{OrganizationRef: "platform"},
				{RepositoryRef: "platform/forgejo-controller"},
			},
			Secrets: []forgejov1alpha1.ActionSecretEntry{{Name: "ZOT_TOKEN", Value: "x"}},
		},
	})

	forest := buildTree(snap)
	org := findNode(forest, "Organization", "platform")
	repo := findNode(forest, "Repository", "forgejo-controller")

	var underOrg, underRepo int
	for _, c := range org.Children {
		if c.ref() == "ActionSecret/registry" {
			underOrg++
		}
	}
	for _, c := range repo.Children {
		if c.ref() == "ActionSecret/registry" {
			underRepo++
		}
	}
	assert.Equal(t, 1, underOrg, "the organization scope shows the secret once")
	assert.Equal(t, 1, underRepo, "so does the repository scope — the same CR writes to both")
}

func TestBuildTreeSurvivesAMissingForgejo(t *testing.T) {
	snap := testSnapshot()
	snap.Forgejos = nil

	forest := buildTree(snap)
	require.NotEmpty(t, forest)
	assert.Equal(t, "(no Forgejo)", forest[0].Kind)
	assert.NotNil(t, findNode(forest, "Organization", "platform"),
		"resources are still shown when the Forgejo singleton is unreadable")
}

func TestPrintTreeDrawsConnectors(t *testing.T) {
	var buf bytes.Buffer
	printTree(&buf, buildTree(testSnapshot()))
	out := buf.String()

	assert.Contains(t, out, "Forgejo/default")
	assert.Contains(t, out, "├─ User/automation")
	assert.Contains(t, out, "│  └─ OAuthApplication/envoy-gateway")
	assert.Contains(t, out, "└─ Organization/platform")
	assert.Contains(t, out, "   ├─ Team/maintainers")
	assert.Contains(t, out, "   │  └─ Membership/jdoe-maintainers")
}

func TestParseResourceArgAcceptsAliasesAndBothForms(t *testing.T) {
	for _, tc := range []struct {
		args []string
		kind string
		name string
	}{
		{[]string{"organization/platform"}, "Organization", "platform"},
		{[]string{"orgs/platform"}, "Organization", "platform"},
		{[]string{"oauthapp", "envoy-gateway"}, "OAuthApplication", "envoy-gateway"},
		{[]string{"OAuthApplication/envoy-gateway"}, "OAuthApplication", "envoy-gateway"},
	} {
		kind, name, err := parseResourceArg(tc.args)
		require.NoError(t, err, tc.args)
		assert.Equal(t, tc.kind, kind)
		assert.Equal(t, tc.name, name)
	}

	_, _, err := parseResourceArg([]string{"widgets/foo"})
	assert.ErrorContains(t, err, "unknown kind")

	_, _, err = parseResourceArg([]string{"forgejo"})
	assert.EqualError(t, err, "missing resource name: forgejo/<name>")

	_, _, err = parseResourceArg([]string{"nothing"})
	assert.ErrorContains(t, err, "expected kind/name")

	_, _, err = parseResourceArg([]string{"org/platform", "extra"})
	assert.ErrorContains(t, err, "not both")

	_, _, err = parseResourceArg([]string{"/platform"})
	assert.EqualError(t, err, `missing kind before "/platform"`)
}

func TestBuildTreeHangsASystemWebhookFromItsForgejo(t *testing.T) {
	snap := testSnapshot()
	snap.Webhooks = append(snap.Webhooks, forgejov1alpha1.Webhook{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "atlas-all-events"},
		Spec:       forgejov1alpha1.WebhookSpec{System: true, URL: "http://atlas.invalid/hooks"},
	})
	forest := buildTree(snap)
	hook := findNode(forest, "Webhook", "atlas-all-events")
	require.NotNil(t, hook)
	assert.Equal(t, "Forgejo/default", findParent(forest, hook).ref())
}

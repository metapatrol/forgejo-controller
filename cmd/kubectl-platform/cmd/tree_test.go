package cmd

import (
	"bytes"
	"testing"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// testSnapshot is a small but complete platform: one organization with a team,
// a member and a repository, plus a service account that owns an OAuth app.
func testSnapshot() *snapshot {
	return &snapshot{
		Platforms: []platformv1alpha1.Platform{{
			ObjectMeta: metav1.ObjectMeta{Name: "default"},
			Spec: platformv1alpha1.PlatformSpec{
				Forgejo: platformv1alpha1.ForgejoConfig{URL: "https://forgejo.example.com"},
			},
			Status: platformv1alpha1.PlatformStatus{Phase: "Ready"},
		}},
		Users: []platformv1alpha1.PlatformUser{
			{
				ObjectMeta: metav1.ObjectMeta{Name: "automation"},
				Spec:       platformv1alpha1.PlatformUserSpec{Username: "automation", ServiceAccount: true},
				Status:     platformv1alpha1.PlatformUserStatus{Phase: "Ready"},
			},
			{
				ObjectMeta: metav1.ObjectMeta{Name: "denis"},
				Spec:       platformv1alpha1.PlatformUserSpec{Username: "denis"},
				Status:     platformv1alpha1.PlatformUserStatus{Phase: "Ready"},
			},
		},
		Orgs: []platformv1alpha1.ForgeOrganization{{
			ObjectMeta: metav1.ObjectMeta{Name: "platform"},
			Spec:       platformv1alpha1.ForgeOrganizationSpec{Visibility: "private"},
			Status:     platformv1alpha1.ForgeOrganizationStatus{Phase: "Ready"},
		}},
		Teams: []platformv1alpha1.ForgeTeam{{
			ObjectMeta: metav1.ObjectMeta{Name: "maintainers"},
			Spec: platformv1alpha1.ForgeTeamSpec{
				OrganizationRef: "platform",
				Permission:      "write",
			},
			Status: platformv1alpha1.ForgeTeamStatus{Phase: "Ready"},
		}},
		Members: []platformv1alpha1.TeamMember{{
			ObjectMeta: metav1.ObjectMeta{Name: "denis-maintainers"},
			Spec: platformv1alpha1.TeamMemberSpec{
				UserRef:         "denis",
				OrganizationRef: "platform",
				Team:            "maintainers",
			},
			Status: platformv1alpha1.TeamMemberStatus{Phase: "Ready"},
		}},
		Repos: []platformv1alpha1.ForgeRepository{{
			ObjectMeta: metav1.ObjectMeta{Name: "platform-operator"},
			Spec: platformv1alpha1.ForgeRepositorySpec{
				OwnerRef: platformv1alpha1.OwnerRef{Name: "platform"},
				Private:  true,
				CI:       &platformv1alpha1.ForgeRepositoryCISpec{Enabled: true},
			},
			Status: platformv1alpha1.ForgeRepositoryStatus{Phase: "Ready"},
		}},
		CronJobs: []platformv1alpha1.CICronJob{{
			ObjectMeta: metav1.ObjectMeta{Name: "nightly"},
			Spec: platformv1alpha1.CICronJobSpec{
				RepositoryRef: "platform/platform-operator",
				Name:          "nightly",
				Schedule:      "0 2 * * *",
			},
			Status: platformv1alpha1.CICronJobStatus{Phase: "Ready"},
		}},
		OAuthApps: []platformv1alpha1.ForgeOAuthApplication{{
			ObjectMeta: metav1.ObjectMeta{Name: "envoy-gateway"},
			Spec: platformv1alpha1.ForgeOAuthApplicationSpec{
				OwnerRef:     &platformv1alpha1.OAuthApplicationOwnerRef{Name: "automation"},
				RedirectURIs: []string{"https://id.example.com/oauth2/callback"},
			},
			Status: platformv1alpha1.ForgeOAuthApplicationStatus{Phase: "Ready", ClientID: "abc-123"},
		}},
	}
}

func TestBuildTreeNestsResourcesUnderWhatTheyReference(t *testing.T) {
	forest := buildTree(testSnapshot())
	require.Len(t, forest, 1, "one Platform means one root")

	root := forest[0]
	assert.Equal(t, "Platform/default", root.ref())

	org := findNode(forest, "ForgeOrganization", "platform")
	require.NotNil(t, org)

	team := findNode(forest, "ForgeTeam", "maintainers")
	require.NotNil(t, team)
	assert.Same(t, org, findParent(forest, team), "a team hangs from its organization")

	member := findNode(forest, "TeamMember", "denis-maintainers")
	require.NotNil(t, member)
	assert.Same(t, team, findParent(forest, member), "a member hangs from its team")

	repo := findNode(forest, "ForgeRepository", "platform-operator")
	require.NotNil(t, repo)
	assert.Same(t, org, findParent(forest, repo))

	cron := findNode(forest, "CICronJob", "nightly")
	require.NotNil(t, cron)
	assert.Same(t, repo, findParent(forest, cron), "a cron job resolves through the repository's full name")

	app := findNode(forest, "ForgeOAuthApplication", "envoy-gateway")
	require.NotNil(t, app)
	assert.Equal(t, "PlatformUser/automation", findParent(forest, app).ref(),
		"spec.ownerRef binds the application to a PlatformUser")
}

func TestBuildTreeResolvesUserOwnedRepositoriesByUsername(t *testing.T) {
	snap := testSnapshot()
	// A repository owned by a user is addressed in Woodpecker by the Forgejo
	// username, which the CR may spell differently from its resource name.
	snap.Users[1].Spec.Username = "dneuling"
	snap.Repos = append(snap.Repos, platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "dotfiles"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "denis", Kind: "PlatformUser"},
		},
	})
	snap.RepoSecrets = append(snap.RepoSecrets, platformv1alpha1.CIRepositorySecret{
		ObjectMeta: metav1.ObjectMeta{Name: "dotfiles-token"},
		Spec: platformv1alpha1.CIRepositorySecretSpec{
			RepositoryRef: "dneuling/dotfiles",
			Woodpecker:    platformv1alpha1.WoodpeckerSecretSpec{Name: "token"},
		},
	})

	forest := buildTree(snap)
	repo := findNode(forest, "ForgeRepository", "dotfiles")
	require.NotNil(t, repo)
	assert.Equal(t, "PlatformUser/denis", findParent(forest, repo).ref())

	secret := findNode(forest, "CIRepositorySecret", "dotfiles-token")
	require.NotNil(t, secret)
	assert.Same(t, repo, findParent(forest, secret))
}

func TestBuildTreeListsUndeclaredReferencesSeparately(t *testing.T) {
	snap := testSnapshot()
	// The Owners team is built into Forgejo and needs no ForgeTeam CR, so this
	// member falls back to the organization rather than becoming an orphan.
	snap.Members = append(snap.Members, platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "denis-owners"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef: "denis", OrganizationRef: "platform", Team: "Owners",
		},
	})
	// This one names an organization no CR declares.
	snap.Members = append(snap.Members, platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "denis-elsewhere"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef: "denis", OrganizationRef: "not-declared", Team: "devs",
		},
	})

	forest := buildTree(snap)

	owners := findNode(forest, "TeamMember", "denis-owners")
	require.NotNil(t, owners)
	assert.Equal(t, "ForgeOrganization/platform", findParent(forest, owners).ref())

	external := forest[len(forest)-1]
	assert.Equal(t, "(external)", external.Kind)
	require.Len(t, external.Children, 1)
	assert.Equal(t, "TeamMember/denis-elsewhere", external.Children[0].ref())
}

func TestBuildTreePlacesScopedActionSecretsOncePerScope(t *testing.T) {
	snap := testSnapshot()
	snap.ActionSecrets = append(snap.ActionSecrets, platformv1alpha1.ForgeActionSecret{
		ObjectMeta: metav1.ObjectMeta{Name: "registry"},
		Spec: platformv1alpha1.ForgeActionSecretSpec{
			Scopes: []platformv1alpha1.ForgeActionScope{
				{OrganizationRef: "platform"},
				{RepositoryRef: "platform/platform-operator"},
			},
			Secrets: []platformv1alpha1.ForgeActionSecretEntry{{Name: "ZOT_TOKEN", Value: "x"}},
		},
	})

	forest := buildTree(snap)
	org := findNode(forest, "ForgeOrganization", "platform")
	repo := findNode(forest, "ForgeRepository", "platform-operator")

	var underOrg, underRepo int
	for _, c := range org.Children {
		if c.ref() == "ForgeActionSecret/registry" {
			underOrg++
		}
	}
	for _, c := range repo.Children {
		if c.ref() == "ForgeActionSecret/registry" {
			underRepo++
		}
	}
	assert.Equal(t, 1, underOrg, "the organization scope shows the secret once")
	assert.Equal(t, 1, underRepo, "so does the repository scope — the same CR writes to both")
}

func TestBuildTreeSurvivesAMissingPlatform(t *testing.T) {
	snap := testSnapshot()
	snap.Platforms = nil

	forest := buildTree(snap)
	require.NotEmpty(t, forest)
	assert.Equal(t, "(no Platform)", forest[0].Kind)
	assert.NotNil(t, findNode(forest, "ForgeOrganization", "platform"),
		"resources are still shown when the Platform singleton is unreadable")
}

func TestPrintTreeDrawsConnectors(t *testing.T) {
	var buf bytes.Buffer
	printTree(&buf, buildTree(testSnapshot()))
	out := buf.String()

	assert.Contains(t, out, "Platform/default")
	assert.Contains(t, out, "├─ PlatformUser/automation")
	assert.Contains(t, out, "│  └─ ForgeOAuthApplication/envoy-gateway")
	assert.Contains(t, out, "└─ ForgeOrganization/platform")
	assert.Contains(t, out, "   ├─ ForgeTeam/maintainers")
	assert.Contains(t, out, "   │  └─ TeamMember/denis-maintainers")
	assert.Contains(t, out, "      └─ CICronJob/nightly")
}

func TestParseResourceArgAcceptsAliasesAndBothForms(t *testing.T) {
	for _, tc := range []struct {
		args []string
		kind string
		name string
	}{
		{[]string{"forgeorganization/platform"}, "ForgeOrganization", "platform"},
		{[]string{"orgs/platform"}, "ForgeOrganization", "platform"},
		{[]string{"oauthapp", "envoy-gateway"}, "ForgeOAuthApplication", "envoy-gateway"},
		{[]string{"ForgeOAuthApplication/envoy-gateway"}, "ForgeOAuthApplication", "envoy-gateway"},
	} {
		kind, name, err := parseResourceArg(tc.args)
		require.NoError(t, err, tc.args)
		assert.Equal(t, tc.kind, kind)
		assert.Equal(t, tc.name, name)
	}

	_, _, err := parseResourceArg([]string{"widgets/foo"})
	assert.ErrorContains(t, err, "unknown kind")

	_, _, err = parseResourceArg([]string{"platform"})
	assert.ErrorContains(t, err, "expected kind/name")
}

package integration_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
)

// TestForgejoEnsureOrg creates an organization via the real Forgejo adapter,
// verifies it exists, and cleans up on exit.
func TestForgejoEnsureOrg(t *testing.T) {
	skipUnlessIntegration(t)
	ctx := context.Background()
	client := forgejoClient(t)

	orgName := fmt.Sprintf("integration-test-%d", time.Now().Unix())

	t.Cleanup(func() {
		if err := client.DeleteOrg(ctx, orgName); err != nil {
			t.Logf("cleanup: deleting org %s: %v", orgName, err)
		}
	})

	spec := forgejo.OrgSpec{
		Name:        orgName,
		DisplayName: "Integration Test Org",
		Visibility:  "private",
	}

	_, err := client.EnsureOrg(ctx, spec)
	require.NoError(t, err, "EnsureOrg should not return an error")

	// Call EnsureOrg again — should be idempotent
	_, err = client.EnsureOrg(ctx, spec)
	assert.NoError(t, err, "EnsureOrg should be idempotent")
}

// TestForgejoEnsureRepo creates a repo inside a temporary org,
// verifies it exists, and cleans up on exit.
func TestForgejoEnsureRepo(t *testing.T) {
	skipUnlessIntegration(t)
	ctx := context.Background()
	client := forgejoClient(t)

	ts := time.Now().Unix()
	orgName := fmt.Sprintf("integration-test-%d", ts)
	repoName := fmt.Sprintf("repo-%d", ts)

	// Create the parent org first
	_, err := client.EnsureOrg(ctx, forgejo.OrgSpec{
		Name:        orgName,
		DisplayName: "Integration Test Org",
		Visibility:  "private",
	})
	require.NoError(t, err, "creating parent org")

	t.Cleanup(func() {
		if err := client.DeleteRepo(ctx, orgName, repoName); err != nil {
			t.Logf("cleanup: deleting repo %s/%s: %v", orgName, repoName, err)
		}
		if err := client.DeleteOrg(ctx, orgName); err != nil {
			t.Logf("cleanup: deleting org %s: %v", orgName, err)
		}
	})

	spec := forgejo.RepoSpec{
		Owner:       orgName,
		Name:        repoName,
		Description: "integration test repository",
		Private:     true,
	}

	result, err := client.EnsureRepo(ctx, spec)
	require.NoError(t, err, "EnsureRepo should not return an error")
	assert.True(t, result.Exists, "repo should exist after EnsureRepo")
	assert.NotZero(t, result.ID, "repo ID should be non-zero")
	assert.NotEmpty(t, result.HTMLURL, "repo HTMLURL should not be empty")

	// Call EnsureRepo again — should be idempotent
	result2, err := client.EnsureRepo(ctx, spec)
	require.NoError(t, err, "EnsureRepo should be idempotent")
	assert.Equal(t, result.ID, result2.ID, "repo ID should be the same on second call")
}

// TestForgejoEnsureTeam creates a team inside a temporary org,
// verifies it exists, and cleans up on exit.
func TestForgejoEnsureTeam(t *testing.T) {
	skipUnlessIntegration(t)
	ctx := context.Background()
	client := forgejoClient(t)

	ts := time.Now().Unix()
	orgName := fmt.Sprintf("integration-test-%d", ts)
	teamName := fmt.Sprintf("team-%d", ts)

	// Create the parent org first
	_, err := client.EnsureOrg(ctx, forgejo.OrgSpec{
		Name:        orgName,
		DisplayName: "Integration Test Org",
		Visibility:  "private",
	})
	require.NoError(t, err, "creating parent org")

	t.Cleanup(func() {
		if err := client.DeleteTeam(ctx, orgName, teamName); err != nil {
			t.Logf("cleanup: deleting team %s/%s: %v", orgName, teamName, err)
		}
		if err := client.DeleteOrg(ctx, orgName); err != nil {
			t.Logf("cleanup: deleting org %s: %v", orgName, err)
		}
	})

	teamID, err := client.EnsureTeam(ctx, forgejo.TeamSpec{Organization: orgName, Name: teamName, Permission: "write"})
	require.NoError(t, err, "EnsureTeam should not return an error")
	assert.NotZero(t, teamID, "team ID should be non-zero")

	// Call EnsureTeam again — should be idempotent
	teamID2, err := client.EnsureTeam(ctx, forgejo.TeamSpec{Organization: orgName, Name: teamName, Permission: "write"})
	require.NoError(t, err, "EnsureTeam should be idempotent")
	assert.Equal(t, teamID, teamID2, "team ID should be the same on second call")
}

// TestForgejoOAuthApplication exercises the full OAuth2 application lifecycle
// against a real Forgejo instance and pins the two API properties the controller
// is built around: reads never return the client secret, and an update
// regenerates it.
func TestForgejoOAuthApplication(t *testing.T) {
	skipUnlessIntegration(t)
	ctx := context.Background()
	client := forgejoClient(t)

	name := fmt.Sprintf("integration-test-oauth-%d", time.Now().Unix())
	spec := forgejo.OAuthAppSpec{
		Name:               name,
		RedirectURIs:       []string{"https://integration.example.com/callback"},
		ConfidentialClient: true,
	}

	created, err := client.CreateOAuthApp(ctx, "", spec)
	require.NoError(t, err, "CreateOAuthApp should not return an error")
	require.NotZero(t, created.ID)
	assert.NotEmpty(t, created.ClientID, "the client ID comes back on create")
	assert.NotEmpty(t, created.ClientSecret, "the client secret only comes back on create")

	t.Cleanup(func() {
		if err := client.DeleteOAuthApp(ctx, "", created.ID); err != nil {
			t.Logf("cleanup: deleting oauth2 application %d: %v", created.ID, err)
		}
	})

	fetched, err := client.GetOAuthApp(ctx, "", created.ID)
	require.NoError(t, err)
	require.NotNil(t, fetched)
	assert.Equal(t, created.ClientID, fetched.ClientID)
	assert.Equal(t, spec.RedirectURIs, fetched.RedirectURIs)
	assert.Empty(t, fetched.ClientSecret,
		"a read must not return the secret — the controller's whole design rests on this")

	found, err := client.FindOAuthApp(ctx, "", name)
	require.NoError(t, err)
	require.NotNil(t, found, "the application must be discoverable by name for adoption")
	assert.Equal(t, created.ID, found.ID)

	updated, err := client.UpdateOAuthApp(ctx, "", created.ID, forgejo.OAuthAppSpec{
		Name:               name,
		RedirectURIs:       append(spec.RedirectURIs, "https://integration.example.com/other"),
		ConfidentialClient: true,
	})
	require.NoError(t, err)
	assert.Equal(t, created.ClientID, updated.ClientID, "the client ID survives an update")
	assert.NotEmpty(t, updated.ClientSecret)
	assert.NotEqual(t, created.ClientSecret, updated.ClientSecret,
		"Forgejo regenerates the client secret on every update")
	assert.Len(t, updated.RedirectURIs, 2)

	require.NoError(t, client.DeleteOAuthApp(ctx, "", created.ID))
	gone, err := client.GetOAuthApp(ctx, "", created.ID)
	require.NoError(t, err)
	assert.Nil(t, gone, "a deleted application reads back as nil, not as an error")
	assert.NoError(t, client.DeleteOAuthApp(ctx, "", created.ID), "deletion is idempotent")
}

// TestForgejoOAuthApplicationMissing pins the lookup contract the controller
// relies on when its recorded application ID no longer resolves.
func TestForgejoOAuthApplicationMissing(t *testing.T) {
	skipUnlessIntegration(t)
	ctx := context.Background()
	client := forgejoClient(t)

	app, err := client.GetOAuthApp(ctx, "", 999999999)
	require.NoError(t, err, "a missing application is not an error")
	assert.Nil(t, app)

	found, err := client.FindOAuthApp(ctx, "", fmt.Sprintf("no-such-app-%d", time.Now().UnixNano()))
	require.NoError(t, err)
	assert.Nil(t, found)
}

// TestForgejoOAuthApplicationSudo pins the behaviour OAuthApplication's
// spec.ownerRef rests on: the OAuth2 endpoints honour the Sudo header, so admin
// credentials reach another account's applications without that user's password.
// Set FORGEJO_SUDO_USER to an existing account to run it.
func TestForgejoOAuthApplicationSudo(t *testing.T) {
	skipUnlessIntegration(t)
	owner := os.Getenv("FORGEJO_SUDO_USER")
	if owner == "" {
		t.Skip("skipping: set FORGEJO_SUDO_USER to the account to act as")
	}
	ctx := context.Background()
	client := forgejoClient(t)

	name := fmt.Sprintf("integration-test-sudo-%d", time.Now().Unix())
	created, err := client.CreateOAuthApp(ctx, owner, forgejo.OAuthAppSpec{
		Name:               name,
		RedirectURIs:       []string{"https://integration.example.com/callback"},
		ConfidentialClient: true,
	})
	require.NoError(t, err, "admin credentials plus Sudo must create under the target account")
	t.Cleanup(func() {
		if err := client.DeleteOAuthApp(ctx, owner, created.ID); err != nil {
			t.Logf("cleanup: deleting oauth2 application %d: %v", created.ID, err)
		}
	})
	assert.NotEmpty(t, created.ClientSecret)

	found, err := client.FindOAuthApp(ctx, owner, name)
	require.NoError(t, err)
	require.NotNil(t, found, "the application must be discoverable under its owner")

	// The controller's own account must not see it — that per-account scoping is
	// exactly why a retargeted owner has to recreate rather than update.
	elsewhere, err := client.FindOAuthApp(ctx, "", name)
	require.NoError(t, err)
	assert.Nil(t, elsewhere, "an application is invisible outside the account that owns it")

	require.NoError(t, client.DeleteOAuthApp(ctx, owner, created.ID))
}

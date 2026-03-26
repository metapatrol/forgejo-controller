package integration_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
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

	err := client.EnsureOrg(ctx, spec)
	require.NoError(t, err, "EnsureOrg should not return an error")

	// Call EnsureOrg again — should be idempotent
	err = client.EnsureOrg(ctx, spec)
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
	err := client.EnsureOrg(ctx, forgejo.OrgSpec{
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
	err := client.EnsureOrg(ctx, forgejo.OrgSpec{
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

	teamID, err := client.EnsureTeam(ctx, orgName, teamName, "write", nil, nil)
	require.NoError(t, err, "EnsureTeam should not return an error")
	assert.NotZero(t, teamID, "team ID should be non-zero")

	// Call EnsureTeam again — should be idempotent
	teamID2, err := client.EnsureTeam(ctx, orgName, teamName, "write", nil, nil)
	require.NoError(t, err, "EnsureTeam should be idempotent")
	assert.Equal(t, teamID, teamID2, "team ID should be the same on second call")
}

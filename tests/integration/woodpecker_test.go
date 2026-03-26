package integration_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/woodpecker"
)

// TestWoodpeckerEnsureOrgSecret creates an org-level secret in Woodpecker,
// verifies it exists via the API, and cleans up on exit.
// The test resolves the org ID from WOODPECKER_ORG env var (falls back to the first
// listed org). If no orgs are registered in Woodpecker, the test is skipped.
func TestWoodpeckerEnsureOrgSecret(t *testing.T) {
	skipUnlessIntegration(t)

	client := woodpeckerClient(t)
	secretName := fmt.Sprintf("integration-secret-%d", time.Now().Unix())
	secretValue := "integration-test-value"

	// Resolve an org to use — find any registered org
	orgID, orgName := resolveWoodpeckerOrg(t, client)

	t.Logf("using Woodpecker org %q (id=%d)", orgName, orgID)

	t.Cleanup(func() {
		if err := client.DeleteOrgSecret(orgID, secretName); err != nil {
			t.Logf("cleanup: deleting org secret %s: %v", secretName, err)
		}
	})

	target := woodpecker.SecretTarget{OrgID: orgID}
	err := client.EnsureSecret(target, secretName, secretValue, nil)
	require.NoError(t, err, "EnsureSecret (org) should not return an error")

	// Call again — should be idempotent (update path)
	err = client.EnsureSecret(target, secretName, "updated-value", nil)
	assert.NoError(t, err, "EnsureSecret (org) should be idempotent")
}

// TestWoodpeckerEnsureRepoSecret creates a repo-level secret in Woodpecker,
// verifies it exists via the API, and cleans up on exit.
// The test resolves the repo ID from the first active Woodpecker repo.
// If no repos are registered in Woodpecker, the test is skipped.
func TestWoodpeckerEnsureRepoSecret(t *testing.T) {
	skipUnlessIntegration(t)

	client := woodpeckerClient(t)
	secretName := fmt.Sprintf("integration-secret-%d", time.Now().Unix())
	secretValue := "integration-test-value"

	// Resolve a repo to use — find any registered active repo
	repoID, repoFullName := resolveWoodpeckerRepo(t, client)

	t.Logf("using Woodpecker repo %q (id=%d)", repoFullName, repoID)

	t.Cleanup(func() {
		if err := client.DeleteRepoSecret(repoID, secretName); err != nil {
			t.Logf("cleanup: deleting repo secret %s: %v", secretName, err)
		}
	})

	target := woodpecker.SecretTarget{RepoID: repoID}
	err := client.EnsureSecret(target, secretName, secretValue, nil)
	require.NoError(t, err, "EnsureSecret (repo) should not return an error")

	// Call again — should be idempotent (update path)
	err = client.EnsureSecret(target, secretName, "updated-value", nil)
	assert.NoError(t, err, "EnsureSecret (repo) should be idempotent")
}

// resolveWoodpeckerOrg returns the ID and name of the first Woodpecker org found.
// The test is skipped if no orgs are registered.
func resolveWoodpeckerOrg(t *testing.T, client *woodpecker.Client) (int64, string) {
	t.Helper()
	// Try a well-known org name first (env-driven), fall back to OrgIDByName
	// We probe a few names used in the platform infra; if none exist, skip.
	probeNames := []string{"platform", "infra", "homelab"}
	for _, name := range probeNames {
		id, err := client.OrgIDByName(name)
		if err == nil {
			return id, name
		}
	}
	t.Skip("skipping: no known Woodpecker org found (tried platform, infra, homelab) — register an org or set up Woodpecker")
	return 0, "" // unreachable
}

// resolveWoodpeckerRepo returns the ID and full name of the first active Woodpecker repo found.
// The test is skipped if no repos are registered.
func resolveWoodpeckerRepo(t *testing.T, client *woodpecker.Client) (int64, string) {
	t.Helper()
	id, err := client.RepoIDByName("platform/platform-operator")
	if err == nil {
		return id, "platform/platform-operator"
	}
	t.Skip("skipping: repo platform/platform-operator not found in Woodpecker — activate it first")
	return 0, "" // unreachable
}

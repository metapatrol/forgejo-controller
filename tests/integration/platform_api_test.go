package integration_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"forgejo.metapatrol.local/platform/platform-operator/cmd/platformctl/client"
)

// TestPlatformAPIListPlatforms calls ListPlatforms against the real platform-operator HTTP API.
// The test is skipped if PLATFORM_API_URL is not set.
func TestPlatformAPIListPlatforms(t *testing.T) {
	skipUnlessIntegration(t)

	apiURL := os.Getenv("PLATFORM_API_URL")
	if apiURL == "" {
		t.Skip("skipping: PLATFORM_API_URL not set")
	}

	ctx := context.Background()
	c := client.NewClient(apiURL)

	platforms, err := c.ListPlatforms(ctx)
	require.NoError(t, err, "ListPlatforms should not return an error")
	// The list may be empty; we just verify no error occurs
	assert.NotNil(t, platforms, "platforms list should not be nil")
	t.Logf("found %d platform(s)", len(platforms))
}

// TestPlatformAPIListForgeOrganizations calls ListForgeOrganizations against the real API.
// The test is skipped if PLATFORM_API_URL is not set.
func TestPlatformAPIListForgeOrganizations(t *testing.T) {
	skipUnlessIntegration(t)

	apiURL := os.Getenv("PLATFORM_API_URL")
	if apiURL == "" {
		t.Skip("skipping: PLATFORM_API_URL not set")
	}

	ctx := context.Background()
	c := client.NewClient(apiURL)

	orgs, err := c.ListForgeOrganizations(ctx)
	require.NoError(t, err, "ListForgeOrganizations should not return an error")
	assert.NotNil(t, orgs, "organizations list should not be nil")
	t.Logf("found %d forge organization(s)", len(orgs))
}

package integration_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"forgejo.metapatrol.local/platform/forge-operator/cmd/forgectl/client"
)

// TestForgejoAPIListForgejos calls ListForgejos against the real forge-operator HTTP API.
// The test is skipped if PLATFORM_API_URL is not set.
func TestForgejoAPIListForgejos(t *testing.T) {
	skipUnlessIntegration(t)

	apiURL := os.Getenv("PLATFORM_API_URL")
	if apiURL == "" {
		t.Skip("skipping: PLATFORM_API_URL not set")
	}

	ctx := context.Background()
	c := client.NewClient(apiURL)

	forgejos, err := c.ListForgejos(ctx)
	require.NoError(t, err, "ListForgejos should not return an error")
	// The list may be empty; we just verify no error occurs
	assert.NotNil(t, forgejos, "forgejos list should not be nil")
	t.Logf("found %d forgejo(s)", len(forgejos))
}

// TestForgejoAPIListOrganizations calls ListOrganizations against the real API.
// The test is skipped if PLATFORM_API_URL is not set.
func TestForgejoAPIListOrganizations(t *testing.T) {
	skipUnlessIntegration(t)

	apiURL := os.Getenv("PLATFORM_API_URL")
	if apiURL == "" {
		t.Skip("skipping: PLATFORM_API_URL not set")
	}

	ctx := context.Background()
	c := client.NewClient(apiURL)

	orgs, err := c.ListOrganizations(ctx)
	require.NoError(t, err, "ListOrganizations should not return an error")
	assert.NotNil(t, orgs, "organizations list should not be nil")
	t.Logf("found %d forge organization(s)", len(orgs))
}

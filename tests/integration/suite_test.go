// Package integration_test contains integration tests for platform-operator adapters.
// All tests in this package are skipped unless INTEGRATION=true is set in the environment.
//
// Required environment variables:
//
//	FORGEJO_URL      — base URL of the Forgejo instance (e.g. https://forgejo.example.com)
//	FORGEJO_TOKEN    — Forgejo admin API token
//	WOODPECKER_URL   — base URL of the Woodpecker CI instance
//	WOODPECKER_TOKEN — Woodpecker API token
//
// Optional:
//
//	PLATFORM_API_URL — base URL of the platform-operator HTTP API
package integration_test

import (
	"os"
	"testing"

	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/woodpecker"
)

// skipUnlessIntegration skips the test unless INTEGRATION=true is set.
func skipUnlessIntegration(t *testing.T) {
	t.Helper()
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("skipping integration test: set INTEGRATION=true to run")
	}
}

// forgejoClient returns a Forgejo client configured from environment variables.
// It skips the test if the required environment variables are not set.
func forgejoClient(t *testing.T) forgejo.Client {
	t.Helper()
	url := os.Getenv("FORGEJO_URL")
	token := os.Getenv("FORGEJO_TOKEN")
	if url == "" || token == "" {
		t.Skip("skipping: FORGEJO_URL and FORGEJO_TOKEN must be set")
	}
	c, err := forgejo.New(forgejo.Config{
		URL:        url,
		AdminToken: token,
		Insecure:   true,
	})
	if err != nil {
		t.Fatalf("creating forgejo client: %v", err)
	}
	return c
}

// woodpeckerClient returns a Woodpecker client configured from environment variables.
// It skips the test if the required environment variables are not set.
func woodpeckerClient(t *testing.T) *woodpecker.Client {
	t.Helper()
	server := os.Getenv("WOODPECKER_URL")
	token := os.Getenv("WOODPECKER_TOKEN")
	if server == "" || token == "" {
		t.Skip("skipping: WOODPECKER_URL and WOODPECKER_TOKEN must be set")
	}
	return woodpecker.NewClient(server, token)
}

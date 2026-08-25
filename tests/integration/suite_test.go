// Package integration_test contains integration tests for platform-operator adapters.
// All tests in this package are skipped unless INTEGRATION=true is set in the environment.
//
// Required environment variables:
//
//	FORGEJO_URL      — base URL of the Forgejo instance (e.g. https://forgejo.example.com)
//	FORGEJO_TOKEN    — Forgejo admin API token, or FORGEJO_USERNAME + FORGEJO_PASSWORD
//	                   for Basic Auth (the mode a SOPS-managed Platform uses). A token
//	                   additionally needs the write:user scope for the OAuth2
//	                   application endpoints.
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
// Either authentication mode the adapter supports works: FORGEJO_TOKEN, or
// FORGEJO_USERNAME + FORGEJO_PASSWORD for Basic Auth. It skips the test if
// neither is configured.
func forgejoClient(t *testing.T) forgejo.Client {
	t.Helper()
	url := os.Getenv("FORGEJO_URL")
	token := os.Getenv("FORGEJO_TOKEN")
	username := os.Getenv("FORGEJO_USERNAME")
	password := os.Getenv("FORGEJO_PASSWORD")
	if url == "" || (token == "" && (username == "" || password == "")) {
		t.Skip("skipping: FORGEJO_URL plus FORGEJO_TOKEN or FORGEJO_USERNAME/FORGEJO_PASSWORD must be set")
	}
	c, err := forgejo.New(forgejo.Config{
		URL:        url,
		AdminToken: token,
		Username:   username,
		Password:   password,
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

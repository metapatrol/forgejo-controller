package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	api "forgejo.metapatrol.local/platform/platform-operator/api"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runStatusWithServer starts a mock server, overrides apiURL, and invokes runStatus
// with a cobra.Command whose output is captured into a bytes.Buffer.
// Returns the captured output and any error.
func runStatusWithServer(t *testing.T, handler http.HandlerFunc) (string, error) {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(func() { srv.Close() })

	oldURL := apiURL
	apiURL = srv.URL
	t.Cleanup(func() { apiURL = oldURL })

	var buf bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&buf)
	cmd.SetContext(context.Background())

	err := runStatus(cmd, nil)
	return buf.String(), err
}

func TestRunStatus_NoPlatforms(t *testing.T) {
	out, err := runStatusWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewEncoder(w).Encode(api.PlatformList{Items: []api.Platform{}}))
	})

	require.NoError(t, err)
	assert.Contains(t, out, "No Platform resource found")
}

func TestRunStatus_SinglePlatform(t *testing.T) {
	phase := api.ResourceStatusPhaseReady
	platform := api.Platform{
		Name: "my-platform",
		Spec: api.PlatformSpec{
			Forgejo:    api.ServiceConfig{Url: "https://forgejo.example.com"},
			Woodpecker: api.ServiceConfig{Url: "https://woodpecker.example.com"},
			Mattermost: api.ServiceConfig{Url: "https://mattermost.example.com"},
		},
		Status: &api.ResourceStatus{
			Phase: &phase,
		},
	}

	out, err := runStatusWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewEncoder(w).Encode(api.PlatformList{
			Items: []api.Platform{platform},
		}))
	})

	require.NoError(t, err)
	assert.Contains(t, out, "my-platform")
	assert.Contains(t, out, "Ready")
	assert.Contains(t, out, "Forgejo")
	assert.Contains(t, out, "Woodpecker")
	assert.Contains(t, out, "Mattermost")
	assert.Contains(t, out, "✓ configured")
}

func TestRunStatus_NotConfiguredAdapters(t *testing.T) {
	phase := api.ResourceStatusPhasePending
	platform := api.Platform{
		Name: "bare-platform",
		Spec: api.PlatformSpec{
			// All URLs left empty — adapters not configured.
		},
		Status: &api.ResourceStatus{
			Phase: &phase,
		},
	}

	out, err := runStatusWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewEncoder(w).Encode(api.PlatformList{
			Items: []api.Platform{platform},
		}))
	})

	require.NoError(t, err)
	assert.Contains(t, out, "bare-platform")
	assert.Contains(t, out, "Pending")
	assert.Equal(t, 3, strings.Count(out, "not configured"), "expected 3 not-configured adapters")
}

func TestPrintPlatformStatus_NoStatus(t *testing.T) {
	p := &api.Platform{
		Name: "no-status-platform",
		Spec: api.PlatformSpec{
			Forgejo:    api.ServiceConfig{Url: "https://forgejo.example.com"},
			Woodpecker: api.ServiceConfig{Url: ""},
			Mattermost: api.ServiceConfig{Url: "https://mattermost.example.com"},
		},
	}

	var buf bytes.Buffer
	printPlatformStatus(&buf, p)

	out := buf.String()
	assert.Contains(t, out, "no-status-platform")
	assert.Contains(t, out, "<unknown>")
	assert.Contains(t, out, "Forgejo")
	assert.Contains(t, out, "✓ configured")
	assert.Contains(t, out, "✗ not configured")
}

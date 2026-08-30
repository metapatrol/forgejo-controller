package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	api "forgejo.metapatrol.local/platform/forge-operator/api"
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

func TestRunStatus_NoForgejos(t *testing.T) {
	out, err := runStatusWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewEncoder(w).Encode(api.ForgejoList{Items: []api.Forgejo{}}))
	})

	require.NoError(t, err)
	assert.Contains(t, out, "No Forgejo resource found")
}

func TestRunStatus_SingleForgejo(t *testing.T) {
	phase := api.ResourceStatusPhaseReady
	instance := api.Forgejo{
		Name: "my-instance",
		Spec: api.ForgejoSpec{
			Forgejo: api.ServiceConfig{Url: "https://instance.example.com"},
		},
		Status: &api.ResourceStatus{
			Phase: &phase,
		},
	}

	out, err := runStatusWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewEncoder(w).Encode(api.ForgejoList{
			Items: []api.Forgejo{instance},
		}))
	})

	require.NoError(t, err)
	assert.Contains(t, out, "my-instance")
	assert.Contains(t, out, "Ready")
	assert.Contains(t, out, "Forgejo")
	assert.Contains(t, out, "✓ configured")
}

func TestRunStatus_NotConfiguredAdapters(t *testing.T) {
	phase := api.ResourceStatusPhasePending
	instance := api.Forgejo{
		Name: "bare-instance",
		Spec: api.ForgejoSpec{
			// All URLs left empty — adapters not configured.
		},
		Status: &api.ResourceStatus{
			Phase: &phase,
		},
	}

	out, err := runStatusWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewEncoder(w).Encode(api.ForgejoList{
			Items: []api.Forgejo{instance},
		}))
	})

	require.NoError(t, err)
	assert.Contains(t, out, "bare-instance")
	assert.Contains(t, out, "Pending")
	assert.Equal(t, 1, strings.Count(out, "not configured"), "expected 1 not-configured adapter")
}

func TestPrintForgejoStatus_NoStatus(t *testing.T) {
	p := &api.Forgejo{
		Name: "no-status-instance",
		Spec: api.ForgejoSpec{
			Forgejo: api.ServiceConfig{Url: "https://instance.example.com"},
		},
	}

	var buf bytes.Buffer
	printForgejoStatus(&buf, p)

	out := buf.String()
	assert.Contains(t, out, "no-status-instance")
	assert.Contains(t, out, "<unknown>")
	assert.Contains(t, out, "Forgejo")
	assert.Contains(t, out, "✓ configured")
}

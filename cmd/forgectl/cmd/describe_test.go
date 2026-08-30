package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	api "forgejo.metapatrol.local/platform/forge-operator/api"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runDescribeWithServer starts a mock HTTP server, overrides apiURL and describeOutputFormat,
// then invokes runDescribe with a cobra.Command whose output is captured into a bytes.Buffer.
func runDescribeWithServer(t *testing.T, handler http.HandlerFunc, args []string, outputFmt string) (string, error) {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(func() { srv.Close() })

	oldURL := apiURL
	apiURL = srv.URL
	t.Cleanup(func() { apiURL = oldURL })

	oldFmt := describeOutputFormat
	describeOutputFormat = outputFmt
	t.Cleanup(func() { describeOutputFormat = oldFmt })

	var buf bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&buf)
	cmd.SetContext(context.Background())

	err := runDescribe(cmd, args)
	return buf.String(), err
}

// TestDescribe_UnknownResource ensures an unsupported resource type returns an error.
func TestDescribe_UnknownResource(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}
	_, err := runDescribeWithServer(t, handler, []string{"doesnotexist", "foo"}, "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown resource type")
	assert.Contains(t, err.Error(), "doesnotexist")
}

// TestDescribe_Forgejo_YAML verifies YAML output for a Forgejo resource.
func TestDescribe_Forgejo_YAML(t *testing.T) {
	phase := api.ResourceStatusPhaseReady
	plat := api.Forgejo{
		Name: "my-forgejo",
		Spec: api.ForgejoSpec{
			Forgejo: api.ServiceConfig{Url: "https://forgejo.example.com"},
		},
		Status: &api.ResourceStatus{Phase: &phase},
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/forgejos/my-forgejo", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(plat))
	}

	out, err := runDescribeWithServer(t, handler, []string{"platform", "my-forgejo"}, "yaml")
	require.NoError(t, err)
	assert.Contains(t, out, "my-forgejo")
	assert.Contains(t, out, "Ready")
	assert.Contains(t, out, "forgejo.example.com")
}

// TestDescribe_Organization_JSON verifies JSON output for a Organization.
func TestDescribe_Organization_JSON(t *testing.T) {
	vis := api.Private
	org := api.Organization{
		Name: "my-org",
		Spec: api.OrganizationSpec{
			Visibility: &vis,
		},
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/organizations/my-org", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(org))
	}

	out, err := runDescribeWithServer(t, handler, []string{"organization", "my-org"}, "json")
	require.NoError(t, err)
	assert.Contains(t, out, "my-org")
	assert.Contains(t, out, "private")
}

// TestDescribe_Membership_YAML verifies YAML output for a Membership.
func TestDescribe_Membership_YAML(t *testing.T) {
	phase := api.MembershipStatusPhaseReady
	tm := api.Membership{
		Name: "alice",
		Spec: api.MembershipSpec{
			UserRef:      "alice",
			Organization: "my-org",
		},
		Status: &api.MembershipStatus{Phase: &phase},
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/memberships/alice", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(tm))
	}

	out, err := runDescribeWithServer(t, handler, []string{"membership", "alice"}, "yaml")
	require.NoError(t, err)
	assert.Contains(t, out, "alice")
	assert.Contains(t, out, "Ready")
}

// TestDescribe_InvalidOutputFormat verifies that an unknown -o flag returns an error.
func TestDescribe_InvalidOutputFormat(t *testing.T) {
	phase := api.ResourceStatusPhaseReady
	plat := api.Forgejo{
		Name:   "my-forgejo",
		Status: &api.ResourceStatus{Phase: &phase},
	}

	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(plat))
	}

	_, err := runDescribeWithServer(t, handler, []string{"platform", "my-forgejo"}, "table")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown output format")
}

// TestDescribe_APIError verifies that an API error (non-2xx) is propagated.
func TestDescribe_APIError(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"not found"}`))
	}

	_, err := runDescribeWithServer(t, handler, []string{"platform", "missing"}, "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "404")
}

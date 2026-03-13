package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	api "forgejo.metapatrol.local/platform/platform-operator/api"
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

// TestDescribe_Platform_YAML verifies YAML output for a Platform resource.
func TestDescribe_Platform_YAML(t *testing.T) {
	phase := api.ResourceStatusPhaseReady
	plat := api.Platform{
		Name: "my-platform",
		Spec: api.PlatformSpec{
			Forgejo:    api.ServiceConfig{Url: "https://forgejo.example.com"},
			Woodpecker: api.ServiceConfig{Url: "https://woodpecker.example.com"},
			Mattermost: api.ServiceConfig{Url: "https://mattermost.example.com"},
		},
		Status: &api.ResourceStatus{Phase: &phase},
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/platforms/my-platform", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(plat))
	}

	out, err := runDescribeWithServer(t, handler, []string{"platform", "my-platform"}, "yaml")
	require.NoError(t, err)
	assert.Contains(t, out, "my-platform")
	assert.Contains(t, out, "Ready")
	assert.Contains(t, out, "forgejo.example.com")
}

// TestDescribe_ForgeOrganization_JSON verifies JSON output for a ForgeOrganization.
func TestDescribe_ForgeOrganization_JSON(t *testing.T) {
	vis := api.Private
	org := api.ForgeOrganization{
		Name: "my-org",
		Spec: api.ForgeOrganizationSpec{
			Visibility: &vis,
		},
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/forgeorganizations/my-org", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(org))
	}

	out, err := runDescribeWithServer(t, handler, []string{"forgeorganization", "my-org"}, "json")
	require.NoError(t, err)
	assert.Contains(t, out, "my-org")
	assert.Contains(t, out, "private")
}

// TestDescribe_TeamMember_YAML verifies YAML output for a TeamMember.
func TestDescribe_TeamMember_YAML(t *testing.T) {
	phase := api.TeamMemberStatusPhaseReady
	tm := api.TeamMember{
		Name: "alice",
		Spec: api.TeamMemberSpec{
			Email:    "alice@example.com",
			Username: "alice",
		},
		Status: &api.TeamMemberStatus{Phase: &phase},
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/teammembers/alice", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(tm))
	}

	out, err := runDescribeWithServer(t, handler, []string{"teammember", "alice"}, "yaml")
	require.NoError(t, err)
	assert.Contains(t, out, "alice")
	assert.Contains(t, out, "Ready")
}

// TestDescribe_CIOrgSecret_JSON verifies JSON output for a CIOrganizationSecret.
func TestDescribe_CIOrgSecret_JSON(t *testing.T) {
	sec := api.CIOrganizationSecret{
		Name: "my-secret",
		Spec: api.CIOrganizationSecretSpec{
			Organization: "my-org",
			Woodpecker:   api.WoodpeckerSecretSpec{Name: "MY_SECRET"},
		},
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/ciorganizationsecrets/my-secret", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(sec))
	}

	out, err := runDescribeWithServer(t, handler, []string{"ciorgsecret", "my-secret"}, "json")
	require.NoError(t, err)
	assert.Contains(t, out, "my-secret")
	assert.Contains(t, out, "MY_SECRET")
}

// TestDescribe_CIRepoSecret_YAML verifies YAML output for a CIRepositorySecret.
func TestDescribe_CIRepoSecret_YAML(t *testing.T) {
	sec := api.CIRepositorySecret{
		Name: "repo-secret",
		Spec: api.CIRepositorySecretSpec{
			Repository: "my-org/my-repo",
			Woodpecker: api.WoodpeckerSecretSpec{Name: "REPO_SECRET"},
		},
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/cirepositorysecrets/repo-secret", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(sec))
	}

	out, err := runDescribeWithServer(t, handler, []string{"cireposecret", "repo-secret"}, "yaml")
	require.NoError(t, err)
	assert.Contains(t, out, "repo-secret")
	assert.Contains(t, out, "my-org/my-repo")
}

// TestDescribe_InvalidOutputFormat verifies that an unknown -o flag returns an error.
func TestDescribe_InvalidOutputFormat(t *testing.T) {
	phase := api.ResourceStatusPhaseReady
	plat := api.Platform{
		Name:   "my-platform",
		Status: &api.ResourceStatus{Phase: &phase},
	}

	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(plat))
	}

	_, err := runDescribeWithServer(t, handler, []string{"platform", "my-platform"}, "table")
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

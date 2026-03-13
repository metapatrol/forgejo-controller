package client_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	api "forgejo.metapatrol.local/platform/platform-operator/api"
	"forgejo.metapatrol.local/platform/platform-operator/cmd/platformctl/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestServer creates a mock HTTP server that returns the given response for any path.
func newTestServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *client.Client) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv, client.NewClient(srv.URL)
}

func TestListPlatforms_Single(t *testing.T) {
	items := []api.Platform{
		{Name: "platform-1"},
		{Name: "platform-2"},
	}
	srv, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/platforms", r.URL.Path)
		resp := api.PlatformList{Items: items}
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	})
	_ = srv

	got, err := c.ListPlatforms(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 2)
	assert.Equal(t, "platform-1", got[0].Name)
	assert.Equal(t, "platform-2", got[1].Name)
}

func TestListPlatforms_Pagination(t *testing.T) {
	cursor1 := "next-page"
	page1 := api.PlatformList{
		Items: []api.Platform{{Name: "platform-1"}},
		Meta:  api.ListMeta{NextCursor: &cursor1},
	}
	page2 := api.PlatformList{
		Items: []api.Platform{{Name: "platform-2"}},
	}

	callCount := 0
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		callCount++
		if r.URL.Query().Get("cursor") == "" {
			require.NoError(t, json.NewEncoder(w).Encode(page1))
		} else {
			assert.Equal(t, "next-page", r.URL.Query().Get("cursor"))
			require.NoError(t, json.NewEncoder(w).Encode(page2))
		}
	})

	got, err := c.ListPlatforms(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, callCount)
	assert.Len(t, got, 2)
	assert.Equal(t, "platform-1", got[0].Name)
	assert.Equal(t, "platform-2", got[1].Name)
}

func TestListPlatforms_ErrorStatus(t *testing.T) {
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("internal error"))
	})

	_, err := c.ListPlatforms(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "500")
}

func TestListForgeOrganizations(t *testing.T) {
	items := []api.ForgeOrganization{{Name: "org-1"}}
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/forgeorganizations", r.URL.Path)
		require.NoError(t, json.NewEncoder(w).Encode(api.ForgeOrganizationList{Items: items}))
	})

	got, err := c.ListForgeOrganizations(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "org-1", got[0].Name)
}

func TestListForgeTeams(t *testing.T) {
	items := []api.ForgeTeam{{Name: "team-1"}}
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/forgeteams", r.URL.Path)
		require.NoError(t, json.NewEncoder(w).Encode(api.ForgeTeamList{Items: items}))
	})

	got, err := c.ListForgeTeams(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "team-1", got[0].Name)
}

func TestListForgeRepositories(t *testing.T) {
	org := "org-1"
	items := []api.ForgeRepository{{Name: "repo-1", Spec: api.ForgeRepositorySpec{Organization: org}}}
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/forgerepositories", r.URL.Path)
		require.NoError(t, json.NewEncoder(w).Encode(api.ForgeRepositoryList{Items: items}))
	})

	got, err := c.ListForgeRepositories(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "repo-1", got[0].Name)
}

func TestListTeamMembers(t *testing.T) {
	items := []api.TeamMember{{
		Name: "member-1",
		Spec: api.TeamMemberSpec{
			Username: "member-1",
			Email:    "member-1@example.com",
		},
	}}
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/teammembers", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(api.TeamMemberList{Items: items}); err != nil {
			t.Errorf("encoding response: %v", err)
		}
	})

	got, err := c.ListTeamMembers(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "member-1", got[0].Name)
}

func TestListCIOrgSecrets(t *testing.T) {
	items := []api.CIOrganizationSecret{{Name: "secret-1"}}
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/ciorganizationsecrets", r.URL.Path)
		require.NoError(t, json.NewEncoder(w).Encode(api.CIOrganizationSecretList{Items: items}))
	})

	got, err := c.ListCIOrgSecrets(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "secret-1", got[0].Name)
}

func TestListCIRepoSecrets(t *testing.T) {
	items := []api.CIRepositorySecret{{Name: "secret-1"}}
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/cirepositorysecrets", r.URL.Path)
		require.NoError(t, json.NewEncoder(w).Encode(api.CIRepositorySecretList{Items: items}))
	})

	got, err := c.ListCIRepoSecrets(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "secret-1", got[0].Name)
}

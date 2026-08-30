package client_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	api "forgejo.metapatrol.local/platform/forge-operator/api"
	"forgejo.metapatrol.local/platform/forge-operator/cmd/forgectl/client"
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

func TestListForgejos_Single(t *testing.T) {
	items := []api.Forgejo{
		{Name: "forgejo-1"},
		{Name: "forgejo-2"},
	}
	srv, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/forgejos", r.URL.Path)
		resp := api.ForgejoList{Items: items}
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	})
	_ = srv

	got, err := c.ListForgejos(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 2)
	assert.Equal(t, "forgejo-1", got[0].Name)
	assert.Equal(t, "forgejo-2", got[1].Name)
}

func TestListForgejos_Pagination(t *testing.T) {
	cursor1 := "next-page"
	page1 := api.ForgejoList{
		Items: []api.Forgejo{{Name: "forgejo-1"}},
		Meta:  api.ListMeta{NextCursor: &cursor1},
	}
	page2 := api.ForgejoList{
		Items: []api.Forgejo{{Name: "forgejo-2"}},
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

	got, err := c.ListForgejos(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, callCount)
	assert.Len(t, got, 2)
	assert.Equal(t, "forgejo-1", got[0].Name)
	assert.Equal(t, "forgejo-2", got[1].Name)
}

func TestListForgejos_ErrorStatus(t *testing.T) {
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("internal error"))
	})

	_, err := c.ListForgejos(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "500")
}

func TestListOrganizations(t *testing.T) {
	items := []api.Organization{{Name: "org-1"}}
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/organizations", r.URL.Path)
		require.NoError(t, json.NewEncoder(w).Encode(api.OrganizationList{Items: items}))
	})

	got, err := c.ListOrganizations(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "org-1", got[0].Name)
}

func TestListTeams(t *testing.T) {
	items := []api.Team{{Name: "team-1"}}
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/teams", r.URL.Path)
		require.NoError(t, json.NewEncoder(w).Encode(api.TeamList{Items: items}))
	})

	got, err := c.ListTeams(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "team-1", got[0].Name)
}

func TestListForgeRepositories(t *testing.T) {
	org := "org-1"
	items := []api.Repository{{Name: "repo-1", Spec: api.RepositorySpec{Organization: org}}}
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/repositories", r.URL.Path)
		require.NoError(t, json.NewEncoder(w).Encode(api.RepositoryList{Items: items}))
	})

	got, err := c.ListForgeRepositories(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "repo-1", got[0].Name)
}

func TestListMemberships(t *testing.T) {
	items := []api.Membership{{
		Name: "member-1",
		Spec: api.MembershipSpec{
			UserRef:      "alice",
			Organization: "my-org",
		},
	}}
	_, c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/memberships", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(api.MembershipList{Items: items}); err != nil {
			t.Errorf("encoding response: %v", err)
		}
	})

	got, err := c.ListMemberships(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "member-1", got[0].Name)
}

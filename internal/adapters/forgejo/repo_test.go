package forgejo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// repoServer serves the endpoints EnsureRepo touches on an existing repository
// and records the PATCH bodies it receives.
func repoServer(t *testing.T, repo map[string]any) (*httptest.Server, *[]map[string]any) {
	t.Helper()
	var patches []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"15.0.6+gitea-1.22.0"}`))
		case r.URL.Path == "/api/v1/repos/test-org/my-repo" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(repo)
		case r.URL.Path == "/api/v1/repos/test-org/my-repo" && r.Method == http.MethodPatch:
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			patches = append(patches, body)
			for k, v := range body {
				repo[k] = v
			}
			_ = json.NewEncoder(w).Encode(repo)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	return srv, &patches
}

func existingRepo(hasActions bool) map[string]any {
	return map[string]any{
		"id":          int64(42),
		"name":        "my-repo",
		"full_name":   "test-org/my-repo",
		"description": "A test repo",
		"private":     false,
		"html_url":    "https://forgejo/test-org/my-repo",
		"has_actions": hasActions,
	}
}

func TestEnsureRepo_EnablesActionsUnit(t *testing.T) {
	stored := existingRepo(false)
	srv, patches := repoServer(t, stored)
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	enabled := true
	res, err := c.EnsureRepo(context.Background(), RepoSpec{
		Owner:       "test-org",
		Name:        "my-repo",
		Description: "A test repo",
		HasActions:  &enabled,
	})
	require.NoError(t, err)

	require.Len(t, *patches, 1)
	assert.Equal(t, true, (*patches)[0]["has_actions"])
	assert.True(t, res.ActionsEnabled)
}

// A repository whose unit already matches must not be edited — otherwise every
// reconcile would write to Forgejo for nothing.
func TestEnsureRepo_ActionsUnitAlreadyMatching(t *testing.T) {
	stored := existingRepo(true)
	srv, patches := repoServer(t, stored)
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	enabled := true
	res, err := c.EnsureRepo(context.Background(), RepoSpec{
		Owner:       "test-org",
		Name:        "my-repo",
		Description: "A test repo",
		HasActions:  &enabled,
	})
	require.NoError(t, err)

	assert.Empty(t, *patches, "no edit when nothing differs")
	assert.True(t, res.ActionsEnabled)
}

func TestEnsureRepo_DisablesActionsUnit(t *testing.T) {
	stored := existingRepo(true)
	srv, patches := repoServer(t, stored)
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	disabled := false
	res, err := c.EnsureRepo(context.Background(), RepoSpec{
		Owner:       "test-org",
		Name:        "my-repo",
		Description: "A test repo",
		HasActions:  &disabled,
	})
	require.NoError(t, err)

	require.Len(t, *patches, 1)
	assert.Equal(t, false, (*patches)[0]["has_actions"])
	assert.False(t, res.ActionsEnabled)
}

// An unset HasActions must leave the unit out of the edit entirely, even when
// the repository is edited for another reason.
func TestEnsureRepo_UnmanagedUnitStaysOutOfTheEdit(t *testing.T) {
	stored := existingRepo(true)
	srv, patches := repoServer(t, stored)
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	res, err := c.EnsureRepo(context.Background(), RepoSpec{
		Owner:       "test-org",
		Name:        "my-repo",
		Description: "A changed description",
	})
	require.NoError(t, err)

	require.Len(t, *patches, 1)
	_, present := (*patches)[0]["has_actions"]
	assert.False(t, present, "unmanaged unit must not appear in the patch")
	assert.Equal(t, "A changed description", (*patches)[0]["description"])
	assert.True(t, res.ActionsEnabled, "observed state is still reported")
}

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

// createServer serves a repository that does not exist until it is created,
// and records every write in order.
func createServer(t *testing.T) (*httptest.Server, *[]string, func() map[string]any) {
	t.Helper()
	var writes []string
	var repo map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const path = "/api/v1/repos/test-org/my-repo"
		switch {
		case r.URL.Path == "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"16.0.5+gitea-1.22.0"}`))
		case r.URL.Path == path && r.Method == http.MethodGet:
			if repo == nil {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"not found"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(repo)
		case r.URL.Path == "/api/v1/orgs/test-org/repos" && r.Method == http.MethodPost:
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			writes = append(writes, "create")
			// What Forgejo gives a new repository, whatever the spec says.
			repo = map[string]any{
				"id": int64(7), "name": "my-repo", "full_name": "test-org/my-repo",
				"description": body["description"], "private": body["private"],
				"default_branch": body["default_branch"], "html_url": "https://forgejo/test-org/my-repo",
				"has_issues": true, "has_wiki": true, "has_pull_requests": true, "has_actions": false,
				"allow_merge_commits": true, "allow_rebase": true, "allow_rebase_explicit": true,
				"allow_squash_merge": true, "default_merge_style": "merge",
				"default_delete_branch_after_merge": false,
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(repo)
		case r.URL.Path == path && r.Method == http.MethodPatch:
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			if repo["archived"] == true {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"repo is archived"}`))
				return
			}
			for k, v := range body {
				repo[k] = v
			}
			if body["archived"] == true {
				writes = append(writes, "archive")
			} else {
				writes = append(writes, "edit")
			}
			_ = json.NewEncoder(w).Encode(repo)
		case r.URL.Path == path+"/topics" && r.Method == http.MethodPut:
			writes = append(writes, "topics")
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	return srv, &writes, func() map[string]any { return repo }
}

// One reconcile must be enough: a repository created with merge settings and
// units carries them at once, not after the next resync (#43).
func TestEnsureRepo_NewRepositoryGetsItsSettings(t *testing.T) {
	srv, writes, stored := createServer(t)
	defer srv.Close()
	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	yes, no := true, false
	website := "https://example.com"
	res, err := c.EnsureRepo(context.Background(), RepoSpec{
		Owner: "test-org", Name: "my-repo", Description: "d",
		Topics:     []string{"go"},
		HasActions: &yes, HasWiki: &no,
		AllowMerge: &no, AllowSquash: &no, AllowRebase: &yes,
		DefaultMergeStyle:      "rebase",
		DeleteBranchAfterMerge: &yes,
		Website:                &website,
	})
	require.NoError(t, err)

	assert.Equal(t, []string{"create", "edit", "topics"}, *writes)
	repo := stored()
	assert.Equal(t, false, repo["allow_merge_commits"])
	assert.Equal(t, false, repo["allow_squash_merge"])
	assert.Equal(t, "rebase", repo["default_merge_style"])
	assert.Equal(t, true, repo["default_delete_branch_after_merge"])
	assert.Equal(t, false, repo["has_wiki"])
	assert.Equal(t, website, repo["website"])
	assert.True(t, res.ActionsEnabled)
	assert.Equal(t, int64(7), res.ID)
}

// A repository declared archived from the start gets its settings first and
// is archived last — the other way round, Forgejo refuses the edit, and every
// later reconcile stops at the archived flag.
func TestEnsureRepo_NewArchivedRepositoryIsArchivedLast(t *testing.T) {
	srv, writes, stored := createServer(t)
	defer srv.Close()
	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	yes, no := true, false
	_, err = c.EnsureRepo(context.Background(), RepoSpec{
		Owner: "test-org", Name: "my-repo",
		AllowSquash: &no, Archived: &yes,
	})
	require.NoError(t, err)

	assert.Equal(t, []string{"create", "edit", "archive"}, *writes)
	repo := stored()
	assert.Equal(t, false, repo["allow_squash_merge"])
	assert.Equal(t, true, repo["archived"])
}

// The update style travels outside the SDK's edit: it is compared with what
// Forgejo reports and sent alone, and only what differs (#42).
func TestEnsureRepo_UpdateStyle(t *testing.T) {
	stored := existingRepo(true)
	stored["allow_rebase_update"] = true
	stored["default_update_style"] = "merge"
	srv, patches := repoServer(t, stored)
	defer srv.Close()
	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	yes := true
	spec := RepoSpec{
		Owner: "test-org", Name: "my-repo", Description: "A test repo",
		AllowRebaseUpdate: &yes, DefaultUpdateStyle: "rebase",
	}
	_, err = c.EnsureRepo(context.Background(), spec)
	require.NoError(t, err)
	require.Len(t, *patches, 1)
	assert.Equal(t, map[string]any{"default_update_style": "rebase"}, (*patches)[0])

	_, err = c.EnsureRepo(context.Background(), spec)
	require.NoError(t, err)
	assert.Len(t, *patches, 1, "no edit once it matches")
}

func TestEnsureRepo_NewRepositoryGetsItsUpdateStyle(t *testing.T) {
	srv, writes, stored := createServer(t)
	defer srv.Close()
	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	no := false
	_, err = c.EnsureRepo(context.Background(), RepoSpec{
		Owner: "test-org", Name: "my-repo",
		AllowSquash: &no, DefaultUpdateStyle: "rebase",
	})
	require.NoError(t, err)

	assert.Equal(t, []string{"create", "edit", "edit"}, *writes)
	assert.Equal(t, "rebase", stored()["default_update_style"])
}

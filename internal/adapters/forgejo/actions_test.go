package forgejo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	gitea "code.gitea.io/sdk/gitea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newRawClient builds a GiteaClient that only uses the hand-rolled HTTP path.
// The SDK client is deliberately nil: the Actions endpoints never touch it, and
// gitea.NewClient would probe the test server for a version on construction.
func newRawClient(baseURL string) *GiteaClient {
	return &GiteaClient{baseURL: baseURL, adminToken: "admin-token"}
}

func TestActionScope_ScopePathRoundTrip(t *testing.T) {
	tests := []struct {
		name   string
		target ActionScope
		scope  string
	}{
		{"org", OrgScope("bots"), "orgs/bots"},
		{"repo", RepoScope("bots", "build"), "repos/bots/build"},
		{"user", UserScope("automation"), "user/automation"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			scope, err := tc.target.ScopePath()
			require.NoError(t, err)
			assert.Equal(t, tc.scope, scope)

			parsed, err := ParseActionScope(scope)
			require.NoError(t, err)
			assert.Equal(t, tc.target, parsed)
		})
	}
}

func TestActionScope_ScopePathRejectsAmbiguousTargets(t *testing.T) {
	tests := map[string]ActionScope{
		"no scope":       {},
		"org and repo":   {Organization: "bots", Owner: "bots", Repository: "build"},
		"org and user":   {Organization: "bots", User: "automation"},
		"repo and user":  {Owner: "bots", Repository: "build", User: "automation"},
		"partial repo":   {Owner: "bots"},
		"repo name only": {Repository: "build"},
	}
	for name, target := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := target.ScopePath()
			assert.Error(t, err)
		})
	}
}

func TestParseActionSecretScope_Invalid(t *testing.T) {
	for _, scope := range []string{"", "orgs", "orgs/", "repos/bots", "teams/bots", "user/", "orgs/bots/extra"} {
		_, err := ParseActionScope(scope)
		assert.Error(t, err, "scope %q must not parse", scope)
	}
}

func TestEnsureActionSecret_OrgScope(t *testing.T) {
	var gotMethod, gotPath, gotAuth, gotSudo string
	var gotBody map[string]string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotAuth, gotSudo = r.Header.Get("Authorization"), r.Header.Get("Sudo")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	err := newRawClient(srv.URL).EnsureActionSecret(context.Background(), OrgScope("bots"), "MY_TOKEN", "s3cr3t")
	require.NoError(t, err)

	assert.Equal(t, http.MethodPut, gotMethod)
	assert.Equal(t, "/api/v1/orgs/bots/actions/secrets/MY_TOKEN", gotPath)
	assert.Equal(t, "token admin-token", gotAuth)
	assert.Empty(t, gotSudo, "org scope must not sudo")
	assert.Equal(t, map[string]string{"data": "s3cr3t"}, gotBody)
}

func TestEnsureActionSecret_RepoScope(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusNoContent) // Forgejo answers 204 when updating
	}))
	defer srv.Close()

	err := newRawClient(srv.URL).EnsureActionSecret(context.Background(), RepoScope("bots", "build"), "TOKEN", "v")
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/repos/bots/build/actions/secrets/TOKEN", gotPath)
}

// The user endpoint always acts on the authenticated user, so the target user
// has to travel in the Sudo header — losing it would silently write the secret
// to the admin's own scope.
func TestEnsureActionSecret_UserScopeSendsSudoHeader(t *testing.T) {
	var gotPath, gotSudo string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotSudo = r.URL.Path, r.Header.Get("Sudo")
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	err := newRawClient(srv.URL).EnsureActionSecret(context.Background(), UserScope("automation"), "TOKEN", "v")
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/user/actions/secrets/TOKEN", gotPath)
	assert.Equal(t, "automation", gotSudo)
}

func TestEnsureActionSecret_BasicAuth(t *testing.T) {
	var gotUser, gotPass string
	var ok bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, ok = r.BasicAuth()
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	c := &GiteaClient{baseURL: srv.URL, adminUsername: "admin", adminPassword: "hunter2"}
	require.NoError(t, c.EnsureActionSecret(context.Background(), OrgScope("bots"), "TOKEN", "v"))
	assert.True(t, ok)
	assert.Equal(t, "admin", gotUser)
	assert.Equal(t, "hunter2", gotPass)
}

func TestEnsureActionSecret_NoCredentials(t *testing.T) {
	c := &GiteaClient{baseURL: "https://forgejo.invalid"}
	err := c.EnsureActionSecret(context.Background(), OrgScope("bots"), "TOKEN", "v")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no admin credentials")
}

// A repository with the Actions unit disabled answers 404 exactly like a missing
// scope — the error must point at that, since it is invisible otherwise.
func TestEnsureActionSecret_NotFoundNamesTheActionsUnit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	err := newRawClient(srv.URL).EnsureActionSecret(context.Background(), RepoScope("bots", "build"), "TOKEN", "v")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "repos/bots/build")
	assert.Contains(t, err.Error(), "Actions disabled")
}

func TestEnsureActionSecret_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	}))
	defer srv.Close()

	err := newRawClient(srv.URL).EnsureActionSecret(context.Background(), OrgScope("bots"), "TOKEN", "v")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "500")
	assert.Contains(t, err.Error(), "boom")
}

func TestDeleteActionSecret(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		wantErr bool
	}{
		{"deleted", http.StatusNoContent, false},
		{"already gone", http.StatusNotFound, false},
		{"server error", http.StatusInternalServerError, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotMethod, gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath = r.Method, r.URL.Path
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()

			err := newRawClient(srv.URL).DeleteActionSecret(context.Background(), OrgScope("bots"), "TOKEN")
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, http.MethodDelete, gotMethod)
			assert.Equal(t, "/api/v1/orgs/bots/actions/secrets/TOKEN", gotPath)
		})
	}
}

func TestActionSecretMethods_RejectInvalidTarget(t *testing.T) {
	c := newRawClient("https://forgejo.invalid")
	require.Error(t, c.EnsureActionSecret(context.Background(), ActionScope{}, "TOKEN", "v"))
	require.Error(t, c.DeleteActionSecret(context.Background(), ActionScope{}, "TOKEN"))
}

// Forgejo returns a team's units in its own order, so comparing the slices
// directly would report a change on every reconcile and edit the team forever.
func TestSameUnitsIgnoresOrder(t *testing.T) {
	a := []gitea.RepoUnitType{gitea.RepoUnitCode, gitea.RepoUnitIssues, gitea.RepoUnitPulls}
	b := []gitea.RepoUnitType{gitea.RepoUnitPulls, gitea.RepoUnitCode, gitea.RepoUnitIssues}
	assert.True(t, sameUnits(a, b))
	assert.False(t, sameUnits(a, b[:2]), "a shorter set is a different set")
	assert.False(t, sameUnits(a, []gitea.RepoUnitType{gitea.RepoUnitCode, gitea.RepoUnitCode, gitea.RepoUnitIssues}),
		"duplicates are not the same as distinct units")
}

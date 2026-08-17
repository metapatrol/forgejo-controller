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

// variableServer replays Forgejo's actual variable semantics (verified against
// 15.0.6): GET 404 when absent, POST creates (204) and 409s on a duplicate, PUT
// updates (204) and 404s when absent.
func variableServer(t *testing.T, stored map[string]string) (*httptest.Server, *[]string) {
	t.Helper()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Path[len("/api/v1/orgs/bots/actions/variables/"):]
		calls = append(calls, r.Method+" "+name)
		_, exists := stored[name]

		switch r.Method {
		case http.MethodGet:
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(actionVariable{Name: name, Data: stored[name]})
		case http.MethodPost:
			if exists {
				w.WriteHeader(http.StatusConflict)
				return
			}
			var body createOrUpdateVariableRequest
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			stored[name] = body.Value
			w.WriteHeader(http.StatusNoContent)
		case http.MethodPut:
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			var body createOrUpdateVariableRequest
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			stored[name] = body.Value
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(stored, name)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	return srv, &calls
}

func TestEnsureActionVariable_CreatesWithPost(t *testing.T) {
	stored := map[string]string{}
	srv, calls := variableServer(t, stored)
	defer srv.Close()

	changed, err := newRawClient(srv.URL).EnsureActionVariable(context.Background(), OrgScope("bots"), "REGION", "eu-central")
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, "eu-central", stored["REGION"])
	assert.Equal(t, []string{"GET REGION", "POST REGION"}, *calls,
		"POST does not update in Forgejo, so the value must be read first")
}

func TestEnsureActionVariable_UpdatesWithPut(t *testing.T) {
	stored := map[string]string{"REGION": "eu-west"}
	srv, calls := variableServer(t, stored)
	defer srv.Close()

	changed, err := newRawClient(srv.URL).EnsureActionVariable(context.Background(), OrgScope("bots"), "REGION", "eu-central")
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, "eu-central", stored["REGION"])
	assert.Equal(t, []string{"GET REGION", "PUT REGION"}, *calls)
}

// Values are readable, so an unchanged variable costs one GET and no write —
// this is the difference to secrets, which can only be overwritten blindly.
func TestEnsureActionVariable_SkipsWhenValueMatches(t *testing.T) {
	stored := map[string]string{"REGION": "eu-central"}
	srv, calls := variableServer(t, stored)
	defer srv.Close()

	changed, err := newRawClient(srv.URL).EnsureActionVariable(context.Background(), OrgScope("bots"), "REGION", "eu-central")
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, []string{"GET REGION"}, *calls)
}

func TestEnsureActionVariable_RepairsOutOfBandEdit(t *testing.T) {
	stored := map[string]string{"REGION": "edited-in-the-ui"}
	srv, _ := variableServer(t, stored)
	defer srv.Close()

	changed, err := newRawClient(srv.URL).EnsureActionVariable(context.Background(), OrgScope("bots"), "REGION", "eu-central")
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, "eu-central", stored["REGION"])
}

func TestEnsureActionVariable_UserScopeSendsSudoHeader(t *testing.T) {
	var gotPath, gotSudo string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotSudo = r.URL.Path, r.Header.Get("Sudo")
		w.WriteHeader(http.StatusNotFound) // GET: absent → adapter follows with POST
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	_, _ = newRawClient(srv.URL).EnsureActionVariable(context.Background(), UserScope("automation"), "REGION", "v")
	assert.Equal(t, "/api/v1/user/actions/variables/REGION", gotPath)
	assert.Equal(t, "automation", gotSudo)
}

// A concurrent create between our read and our write must not look like success.
func TestEnsureActionVariable_ConflictIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusConflict)
	}))
	defer srv.Close()

	changed, err := newRawClient(srv.URL).EnsureActionVariable(context.Background(), OrgScope("bots"), "REGION", "v")
	require.Error(t, err)
	assert.False(t, changed)
	assert.Contains(t, err.Error(), "created concurrently")
}

func TestEnsureActionVariable_NotFoundNamesTheActionsUnit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	// GET 404 reads as "absent" → POST → the scope-level 404 surfaces here.
	_, err := newRawClient(srv.URL).EnsureActionVariable(context.Background(), RepoScope("bots", "build"), "REGION", "v")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Actions disabled")
}

func TestDeleteActionVariable(t *testing.T) {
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

			err := newRawClient(srv.URL).DeleteActionVariable(context.Background(), OrgScope("bots"), "REGION")
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, http.MethodDelete, gotMethod)
			assert.Equal(t, "/api/v1/orgs/bots/actions/variables/REGION", gotPath)
		})
	}
}

func TestActionVariableMethods_RejectInvalidScope(t *testing.T) {
	c := newRawClient("https://forgejo.invalid")
	_, err := c.EnsureActionVariable(context.Background(), ActionScope{}, "REGION", "v")
	require.Error(t, err)
	require.Error(t, c.DeleteActionVariable(context.Background(), ActionScope{}, "REGION"))
}

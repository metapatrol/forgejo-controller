package forgejo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetUser_ReadsAccountState(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"15.0.6+gitea-1.22.0"}`))
		case "/api/v1/users/automation":
			_, _ = w.Write([]byte(`{"login":"automation","login_name":"automation","source_id":3,"is_admin":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	account, err := c.GetUser(context.Background(), "automation")
	require.NoError(t, err)
	assert.Equal(t, UserAccount{Username: "automation", LoginName: "automation", SourceID: 3, IsAdmin: true}, account)
}

// Forgejo's user PATCH overwrites login_name and source_id with whatever the
// request carries — and the gitea SDK always serialises both. Dropping them
// silently clears the account's auth-source binding, so they must be sent back
// unchanged.
func TestSetUserAdmin_PreservesLoginNameAndSourceID(t *testing.T) {
	var patched map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"15.0.6+gitea-1.22.0"}`))
		case r.URL.Path == "/api/v1/admin/users/automation" && r.Method == http.MethodPatch:
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &patched)
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	account := UserAccount{Username: "automation", LoginName: "automation", SourceID: 3, IsAdmin: false}
	require.NoError(t, c.SetUserAdmin(context.Background(), account, true))

	assert.Equal(t, true, patched["admin"])
	assert.Equal(t, "automation", patched["login_name"])
	assert.Equal(t, float64(3), patched["source_id"])
}

func TestSetUserAdmin_Demotes(t *testing.T) {
	var patched map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/version" {
			_, _ = w.Write([]byte(`{"version":"15.0.6+gitea-1.22.0"}`))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &patched)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	require.NoError(t, c.SetUserAdmin(context.Background(), UserAccount{Username: "alice"}, false))
	assert.Equal(t, false, patched["admin"])
}

func TestSetUserAdmin_NeedsUsername(t *testing.T) {
	c := &GiteaClient{}
	require.Error(t, c.SetUserAdmin(context.Background(), UserAccount{}, true))
}

func TestCountAdmins_PaginatesAndCounts(t *testing.T) {
	// Two full pages plus a short one, so the loop has to page and then stop.
	pages := map[string]string{
		"1": adminPage(adminListPageSize, 2),
		"2": adminPage(adminListPageSize, 3),
		"3": adminPage(7, 1),
	}
	var requestedPages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/version" {
			_, _ = w.Write([]byte(`{"version":"15.0.6+gitea-1.22.0"}`))
			return
		}
		page := r.URL.Query().Get("page")
		requestedPages = append(requestedPages, page)
		body, ok := pages[page]
		if !ok {
			body = "[]"
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	count, err := c.CountAdmins(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 6, count)
	assert.Equal(t, []string{"1", "2", "3"}, requestedPages, "must stop on the first short page")
}

// adminPage renders a user list of the given size where the first admins entries
// carry the admin flag.
func adminPage(size, admins int) string {
	out := "["
	for i := 0; i < size; i++ {
		if i > 0 {
			out += ","
		}
		out += fmt.Sprintf(`{"login":"u%d","is_admin":%t}`, i, i < admins)
	}
	return out + "]"
}

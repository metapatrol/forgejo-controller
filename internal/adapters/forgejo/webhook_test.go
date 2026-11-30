package forgejo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeAdminHooks is the admin hook API as Forgejo 17 behaves: a created hook
// is a system hook only when its config says is_system_webhook, and the list
// shows system hooks alone. honour=false is an instance that ignores the key.
type fakeAdminHooks struct {
	honour  bool
	nextID  int64
	system  map[int64]map[string]string // id -> config
	other   map[int64]map[string]string // default hooks, invisible to the list
	created []map[string]any
	edited  []int64
	deleted []int64
}

func (f *fakeAdminHooks) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"17.0.1+gitea-1.22.0"}`))
		case r.URL.Path == "/api/v1/admin/hooks" && r.Method == http.MethodGet:
			var out []map[string]any
			if r.URL.Query().Get("page") == "1" {
				for id, cfg := range f.system {
					out = append(out, map[string]any{"id": id, "type": "forgejo", "config": cfg, "active": true})
				}
			}
			_ = json.NewEncoder(w).Encode(out)
		case r.URL.Path == "/api/v1/admin/hooks" && r.Method == http.MethodPost:
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			f.created = append(f.created, body)
			cfg := map[string]string{}
			for k, v := range body["config"].(map[string]any) {
				cfg[k] = v.(string)
			}
			f.nextID++
			if f.honour && cfg["is_system_webhook"] == "true" {
				f.system[f.nextID] = map[string]string{"url": cfg["url"], "content_type": cfg["content_type"]}
			} else {
				f.other[f.nextID] = cfg
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"id":%d,"type":"forgejo","config":{"url":%q},"active":true}`, f.nextID, cfg["url"])
		case strings.HasPrefix(r.URL.Path, "/api/v1/admin/hooks/"):
			var id int64
			_, _ = fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/api/v1/admin/hooks/"), "%d", &id)
			switch r.Method {
			case http.MethodPatch:
				f.edited = append(f.edited, id)
				_, _ = fmt.Fprintf(w, `{"id":%d,"type":"forgejo","config":{},"active":true}`, id)
			case http.MethodDelete:
				f.deleted = append(f.deleted, id)
				delete(f.system, id)
				delete(f.other, id)
				w.WriteHeader(http.StatusNoContent)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func newFakeAdminHooks(t *testing.T, honour bool) (*fakeAdminHooks, Client) {
	t.Helper()
	f := &fakeAdminHooks{honour: honour, system: map[int64]map[string]string{}, other: map[int64]map[string]string{}}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)
	return f, c
}

// The admin API makes a *default* hook — copied into new repositories only —
// unless the config says otherwise, so the key has to be sent.
func TestEnsureSystemWebhook_CreatesASystemHook(t *testing.T) {
	f, c := newFakeAdminHooks(t, true)

	id, err := c.EnsureSystemWebhook(context.Background(), WebhookSpec{
		URL: "http://atlas.invalid/hooks", ContentType: "json", Events: []string{"push"}, Active: true, Type: "forgejo",
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), id)
	require.Len(t, f.created, 1)
	assert.Equal(t, "true", f.created[0]["config"].(map[string]any)["is_system_webhook"])
	assert.Empty(t, f.deleted)
}

func TestEnsureSystemWebhook_UpdatesTheOneAtTheSameURL(t *testing.T) {
	f, c := newFakeAdminHooks(t, true)
	f.system[42] = map[string]string{"url": "http://atlas.invalid/hooks"}

	id, err := c.EnsureSystemWebhook(context.Background(), WebhookSpec{URL: "http://atlas.invalid/hooks", Active: true})
	require.NoError(t, err)
	assert.Equal(t, int64(42), id)
	assert.Empty(t, f.created, "no second hook")
	assert.Equal(t, []int64{42}, f.edited)
}

// An instance that ignores the key makes a default hook that never fires for
// the repositories that exist. That must not pass for a working system hook.
func TestEnsureSystemWebhook_RemovesADefaultHookAndFails(t *testing.T) {
	f, c := newFakeAdminHooks(t, false)

	_, err := c.EnsureSystemWebhook(context.Background(), WebhookSpec{URL: "http://atlas.invalid/hooks", Active: true})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "default webhook instead of a system webhook")
	assert.Equal(t, []int64{1}, f.deleted, "the default hook it made is removed again")
	assert.Empty(t, f.other)
}

func TestAllWebhookEventsHasNoDuplicatesAndNoWildcard(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range AllWebhookEvents {
		assert.False(t, seen[e], "duplicate %q", e)
		assert.NotEqual(t, "*", e)
		seen[e] = true
	}
	assert.Len(t, AllWebhookEvents, 39, "what Forgejo 17.0.1 accepts")
}

package forgejo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The fields the gitea SDK does not model are the reason these calls go past
// it, so they are what has to arrive: branch_filter and public_key on the way
// in, branch_filter and use_ssh on the way out.
func TestListPushMirrors_ReadsBranchFilterAndPublicKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"16.0.5+gitea-1.22.0"}`))
		case "/api/v1/repos/platform/x/push_mirrors":
			_, _ = w.Write([]byte(`[{"remote_name":"remote_mirror_a","remote_address":"ssh://git@github.com/example-org/x.git",
				"interval":"8h0m0s","sync_on_commit":true,"branch_filter":"main, develop",
				"public_key":"ssh-ed25519 AAAA","last_update":"2026-10-05T10:00:00Z","last_error":""}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	got, err := c.ListPushMirrors(context.Background(), "platform", "x")
	require.NoError(t, err)
	assert.Equal(t, []PushMirrorState{{
		RemoteAddress: "ssh://git@github.com/example-org/x.git",
		RemoteName:    "remote_mirror_a",
		Interval:      "8h0m0s",
		SyncOnCommit:  true,
		BranchFilter:  "main, develop",
		PublicKey:     "ssh-ed25519 AAAA",
		LastUpdate:    "2026-10-05T10:00:00Z",
	}}, got)
}

func TestCreatePushMirror_SSHSendsNoCredentialAndReturnsTheKey(t *testing.T) {
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"16.0.5+gitea-1.22.0"}`))
		case r.URL.Path == "/api/v1/repos/platform/x/push_mirrors" && r.Method == http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(&sent)
			_, _ = w.Write([]byte(`{"remote_name":"remote_mirror_b","remote_address":"ssh://git@github.com/example-org/x.git",
				"branch_filter":"main","public_key":"ssh-ed25519 BBBB"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	got, err := c.CreatePushMirror(context.Background(), "platform", "x", PushMirrorSpec{
		RemoteAddress: "ssh://git@github.com/example-org/x.git",
		BranchFilter:  "main",
		UseSSH:        true,
		// Ignored for an SSH mirror; must not reach Forgejo.
		Username: "git",
		Password: "secret",
	})
	require.NoError(t, err)
	assert.Equal(t, "ssh-ed25519 BBBB", got.PublicKey)
	assert.Equal(t, "remote_mirror_b", got.RemoteName)

	assert.Equal(t, true, sent["use_ssh"])
	assert.Equal(t, "main", sent["branch_filter"])
	assert.NotContains(t, sent, "remote_username")
	assert.NotContains(t, sent, "remote_password")
}

func TestCreatePushMirror_ReportsWhatForgejoRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/version" {
			_, _ = w.Write([]byte(`{"version":"16.0.5+gitea-1.22.0"}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid remote address"}`))
	}))
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, AdminToken: "t"})
	require.NoError(t, err)

	_, err = c.CreatePushMirror(context.Background(), "platform", "x", PushMirrorSpec{RemoteAddress: "nope"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "HTTP 400")
	assert.Contains(t, err.Error(), "invalid remote address")
}

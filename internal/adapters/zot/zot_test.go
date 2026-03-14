package zot_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/zot"
)

const testAdminToken = "test-admin-api-key"

// newTestServer creates a mock HTTP server and a configured Zot client pointing at it.
func newTestServer(handler http.Handler) (*httptest.Server, *zot.Client) {
	srv := httptest.NewServer(handler)
	client := zot.New(srv.URL, testAdminToken, false)
	return srv, client
}

// assertAdminToken verifies the request carries the correct X-API-KEY header.
func assertAdminToken(t *testing.T, r *http.Request) {
	t.Helper()
	assert.Equal(t, testAdminToken, r.Header.Get("X-API-KEY"), "X-API-KEY header should match admin token")
}

func TestCreateAPIKey_Success(t *testing.T) {
	want := zot.CreateAPIKeyResponse{
		APIKey: "raw-api-key-value",
		UUID:   "550e8400-e29b-41d4-a716-446655440000",
		Label:  "platform-operator:alice",
	}

	srv, client := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/zot/auth/apikey", r.URL.Path)
		assertAdminToken(t, r)

		var req zot.CreateAPIKeyRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		assert.Equal(t, "platform-operator:alice", req.Label)
		assert.Equal(t, zot.ExpirationDate, req.ExpirationDate)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(want)
	}))
	defer srv.Close()

	apiKey, keyID, err := client.CreateAPIKey(context.Background(), "platform-operator:alice")
	require.NoError(t, err)
	assert.Equal(t, want.APIKey, apiKey)
	assert.Equal(t, want.UUID, keyID)
}

func TestCreateAPIKey_ServerError(t *testing.T) {
	srv, client := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("internal server error"))
	}))
	defer srv.Close()

	_, _, err := client.CreateAPIKey(context.Background(), "platform-operator:alice")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "500")
}

func TestCreateAPIKey_Unauthorized(t *testing.T) {
	srv, client := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("unauthorized"))
	}))
	defer srv.Close()

	_, _, err := client.CreateAPIKey(context.Background(), "platform-operator:alice")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "401")
}

func TestListAPIKeys_Success(t *testing.T) {
	wantKeys := []zot.APIKey{
		{UUID: "uuid-1", Label: "platform-operator:alice", IsAdmin: true},
		{UUID: "uuid-2", Label: "platform-operator:bob", IsAdmin: true},
	}

	srv, client := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/zot/auth/apikey", r.URL.Path)
		assertAdminToken(t, r)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"APIKeys": wantKeys,
		})
	}))
	defer srv.Close()

	keys, err := client.ListAPIKeys(context.Background())
	require.NoError(t, err)
	require.Len(t, keys, 2)
	assert.Equal(t, "platform-operator:alice", keys[0].Label)
	assert.Equal(t, "uuid-1", keys[0].UUID)
	assert.Equal(t, "platform-operator:bob", keys[1].Label)
	assert.Equal(t, "uuid-2", keys[1].UUID)
}

func TestListAPIKeys_Empty(t *testing.T) {
	srv, client := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"APIKeys": []}`))
	}))
	defer srv.Close()

	keys, err := client.ListAPIKeys(context.Background())
	require.NoError(t, err)
	assert.Empty(t, keys)
}

func TestListAPIKeys_ServerError(t *testing.T) {
	srv, client := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	_, err := client.ListAPIKeys(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "500")
}

func TestRevokeAPIKey_Success(t *testing.T) {
	const wantUUID = "550e8400-e29b-41d4-a716-446655440001"

	srv, client := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodDelete, r.Method)
		assert.Equal(t, "/zot/auth/apikey", r.URL.Path)
		assert.Equal(t, wantUUID, r.URL.Query().Get("id"))
		assertAdminToken(t, r)

		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	err := client.RevokeAPIKey(context.Background(), wantUUID)
	require.NoError(t, err)
}

func TestRevokeAPIKey_NotFound_IsIdempotent(t *testing.T) {
	srv, client := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	// 404 should be treated as success (idempotent revoke)
	err := client.RevokeAPIKey(context.Background(), "non-existent-uuid")
	require.NoError(t, err)
}

func TestRevokeAPIKey_NoContent_Success(t *testing.T) {
	srv, client := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	err := client.RevokeAPIKey(context.Background(), "some-uuid")
	require.NoError(t, err)
}

func TestRevokeAPIKey_ServerError(t *testing.T) {
	srv, client := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("internal error"))
	}))
	defer srv.Close()

	err := client.RevokeAPIKey(context.Background(), "some-uuid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "500")
}

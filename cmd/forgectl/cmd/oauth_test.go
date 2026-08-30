package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTokenServer starts a test HTTP server that serves the token endpoint.
// handler is invoked for every POST /token request.
func newTokenServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/token", handler)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchToken_Success(t *testing.T) {
	want := "my-access-token"
	srv := newTokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "application/x-www-form-urlencoded", r.Header.Get("Content-Type"))

		require.NoError(t, r.ParseForm())
		assert.Equal(t, "client_credentials", r.FormValue("grant_type"))
		assert.Equal(t, "my-client-id", r.FormValue("client_id"))
		assert.Equal(t, "my-client-secret", r.FormValue("client_secret"))

		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(tokenResponse{
			AccessToken: want,
			TokenType:   "Bearer",
			ExpiresIn:   3600,
		}))
	})

	cfg := oauthConfig{
		ClientID:     "my-client-id",
		ClientSecret: "my-client-secret",
		TokenURL:     srv.URL + "/token",
	}

	got, err := fetchToken(context.Background(), cfg)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestFetchToken_WithScopes(t *testing.T) {
	srv := newTokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		assert.Equal(t, "read write", r.FormValue("scope"))

		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(tokenResponse{AccessToken: "tok"}))
	})

	cfg := oauthConfig{
		ClientID:     "id",
		ClientSecret: "secret",
		TokenURL:     srv.URL + "/token",
		Scopes:       []string{"read", "write"},
	}

	got, err := fetchToken(context.Background(), cfg)
	require.NoError(t, err)
	assert.Equal(t, "tok", got)
}

func TestFetchToken_4xxPermanentError(t *testing.T) {
	callCount := 0
	srv := newTokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.WriteHeader(http.StatusUnauthorized)
	})

	cfg := oauthConfig{
		ClientID:     "bad-id",
		ClientSecret: "bad-secret",
		TokenURL:     srv.URL + "/token",
	}

	_, err := fetchToken(context.Background(), cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "client error")
	// Must NOT retry on 4xx — exactly 1 attempt.
	assert.Equal(t, 1, callCount, "expected exactly 1 attempt for 4xx, got %d", callCount)
}

func TestFetchToken_EmptyAccessToken(t *testing.T) {
	srv := newTokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Return response with empty access_token.
		require.NoError(t, json.NewEncoder(w).Encode(tokenResponse{AccessToken: ""}))
	})

	cfg := oauthConfig{
		ClientID:     "id",
		ClientSecret: "secret",
		TokenURL:     srv.URL + "/token",
	}

	_, err := fetchToken(context.Background(), cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty access_token")
}

func TestFetchToken_5xxRetries(t *testing.T) {
	callCount := 0
	srv := newTokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(tokenResponse{AccessToken: "retried-ok"}))
	})

	// Shorten delays so the test runs fast: create a cfg and call fetchToken.
	// Since delay constants are package-level, we test the retry logic indirectly
	// by verifying the token is obtained after transient 5xx errors.
	cfg := oauthConfig{
		ClientID:     "id",
		ClientSecret: "secret",
		TokenURL:     srv.URL + "/token",
	}

	got, err := fetchToken(context.Background(), cfg)
	require.NoError(t, err)
	assert.Equal(t, "retried-ok", got)
	assert.Equal(t, 3, callCount)
}

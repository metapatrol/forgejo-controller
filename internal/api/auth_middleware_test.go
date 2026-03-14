package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"forgejo.metapatrol.local/platform/platform-operator/internal/api"
	"forgejo.metapatrol.local/platform/platform-operator/internal/auth"
)

// mockAuthenticator is a simple test double for auth.Authenticator.
type mockAuthenticator struct {
	identity auth.AgentIdentity
	err      error
}

func (m *mockAuthenticator) Authenticate(_ *http.Request) (auth.AgentIdentity, error) {
	return m.identity, m.err
}

// okHandler is a simple 200 handler that optionally checks the identity in context.
func okHandler(t *testing.T, wantIdentity *auth.AgentIdentity) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wantIdentity != nil {
			got := api.IdentityFromContext(r.Context())
			if got == nil {
				t.Error("expected identity in context, got nil")
			} else if got.AgentID != wantIdentity.AgentID {
				t.Errorf("identity AgentID: got %q, want %q", got.AgentID, wantIdentity.AgentID)
			}
		}
		w.WriteHeader(http.StatusOK)
	})
}

func TestAuthMiddleware_Authenticated(t *testing.T) {
	identity := auth.AgentIdentity{AgentID: "agent-1"}
	mock := &mockAuthenticator{identity: identity}
	mw := api.AuthMiddleware(mock)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/something", nil)
	rec := httptest.NewRecorder()

	mw(okHandler(t, &identity)).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestAuthMiddleware_Unauthenticated(t *testing.T) {
	mock := &mockAuthenticator{err: auth.ErrUnauthenticated}
	mw := api.AuthMiddleware(mock)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/something", nil)
	rec := httptest.NewRecorder()

	mw(okHandler(t, nil)).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestAuthMiddleware_Unauthorized(t *testing.T) {
	mock := &mockAuthenticator{err: auth.ErrUnauthorized}
	mw := api.AuthMiddleware(mock)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/something", nil)
	req.Header.Set("Authorization", "Bearer bad-token")
	rec := httptest.NewRecorder()

	mw(okHandler(t, nil)).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestAuthMiddleware_Forbidden(t *testing.T) {
	mock := &mockAuthenticator{err: auth.ErrForbidden}
	mw := api.AuthMiddleware(mock)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/something", nil)
	req.Header.Set("Authorization", "Bearer valid-but-insufficient")
	rec := httptest.NewRecorder()

	mw(okHandler(t, nil)).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestAuthMiddleware_HealthEndpointsBypassAuth(t *testing.T) {
	// Authenticator that always rejects — health endpoints must bypass it.
	mock := &mockAuthenticator{err: auth.ErrUnauthenticated}
	mw := api.AuthMiddleware(mock)

	publicPaths := []string{"/healthz", "/readyz"}
	for _, path := range publicPaths {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()

			mw(okHandler(t, nil)).ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Errorf("path %s: status: got %d, want %d", path, rec.Code, http.StatusOK)
			}
		})
	}
}

func TestAuthMiddleware_MetricsBypassAuth(t *testing.T) {
	mock := &mockAuthenticator{err: auth.ErrUnauthenticated}
	mw := api.AuthMiddleware(mock)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()

	mw(okHandler(t, nil)).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestIdentityFromContext_NoIdentity(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	got := api.IdentityFromContext(req.Context())
	if got != nil {
		t.Errorf("expected nil identity, got %+v", got)
	}
}

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"forgejo.metapatrol.local/platform/platform-operator/internal/auth"
	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
)

type contextKey string

const identityContextKey contextKey = "agent-identity"

// IdentityFromContext returns the AgentIdentity from the request context.
// Returns nil if no identity is set (e.g. auth disabled or health endpoint).
func IdentityFromContext(ctx context.Context) *auth.AgentIdentity {
	id, ok := ctx.Value(identityContextKey).(*auth.AgentIdentity)
	if !ok {
		return nil
	}
	return id
}

// AuthMiddleware returns a chi middleware that authenticates requests.
// Health/readiness endpoints (/healthz, /readyz, /metrics) bypass auth.
// On success, the AgentIdentity is stored in the request context.
func AuthMiddleware(authenticator auth.Authenticator) func(http.Handler) http.Handler {
	public := map[string]bool{
		"/healthz": true,
		"/readyz":  true,
		"/metrics": true,
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if public[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}
			identity, err := authenticator.Authenticate(r)
			if err != nil {
				w.Header().Set("Content-Type", "application/json")
				if errors.Is(err, auth.ErrForbidden) {
					operator.AuthErrors.WithLabelValues("forbidden").Inc()
					w.WriteHeader(http.StatusForbidden)
					_ = json.NewEncoder(w).Encode(map[string]string{"error": "forbidden"})
					return
				}
				// ErrUnauthorized → invalid token; ErrUnauthenticated → missing token.
				if errors.Is(err, auth.ErrUnauthorized) {
					operator.AuthErrors.WithLabelValues("invalid_token").Inc()
				} else {
					operator.AuthErrors.WithLabelValues("missing_token").Inc()
				}
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "unauthorized"})
				return
			}
			ctx := context.WithValue(r.Context(), identityContextKey, &identity)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

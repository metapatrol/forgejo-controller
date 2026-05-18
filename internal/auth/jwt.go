package auth

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

// JWKSRefreshInterval is the period at which the JWKS is refreshed in the
// background by Refresh(). On-demand refreshes (triggered by a verification
// failure with an unknown kid) happen independently.
const JWKSRefreshInterval = 60 * time.Minute

// JWTAuthenticator implements Authenticator using JWT tokens with JWKS validation.
// The authenticator fetches and caches the JSON Web Key Set (JWKS) from a remote
// endpoint (e.g. Ory Hydra) at initialization. The cached keyset is refreshed
// periodically by Refresh() (when wired into the manager) and on-demand when a
// signature verification fails with an unknown kid — which happens after issuer
// key rotation. Identity and permissions are extracted from OAuth scope claims.
// The authenticator is safe for concurrent use.
type JWTAuthenticator struct {
	cfg     *JWTConfig
	mapping ScopeMappingConfig // resolved with defaults

	mu     sync.RWMutex
	keyset jwk.Set

	// refreshing serialises on-demand refreshes triggered by Authenticate so
	// a burst of failed validations only triggers one JWKS fetch.
	refreshing sync.Mutex
}

// JWTPermissions holds the resolved permission flags extracted from OAuth scopes.
// Each field corresponds to one OAuth scope string.
type JWTPermissions struct {
	PrivateRead  bool
	PrivateWrite bool
	SharedRead   bool
	SharedWrite  bool
	GlobalRead   bool
	GlobalWrite  bool
	Admin        bool
}

// NewJWTAuthenticator creates a new JWTAuthenticator from the given JWTConfig.
// It immediately fetches the JWKS from cfg.JWKSUrl and caches it.
// Returns an error if the JWKS fetch fails.
//
// The keyset is NOT refreshed automatically by the constructor alone. To keep
// the cached keyset healthy across issuer key rotations, call StartBackgroundRefresh
// once and rely on the on-demand refresh path that triggers from a failed
// signature verification with an unknown kid.
func NewJWTAuthenticator(cfg *JWTConfig) (*JWTAuthenticator, error) {
	keyset, err := fetchJWKS(context.Background(), cfg.JWKSUrl)
	if err != nil {
		return nil, fmt.Errorf("fetch JWKS from %s: %w", cfg.JWKSUrl, err)
	}

	return &JWTAuthenticator{
		cfg:     cfg,
		keyset:  keyset,
		mapping: cfg.ScopeMapping.withDefaults(),
	}, nil
}

// StartBackgroundRefresh launches a goroutine that re-fetches the JWKS every
// JWKSRefreshInterval. It returns when ctx is cancelled. Fetch failures are
// logged and do not replace the active keyset.
func (ja *JWTAuthenticator) StartBackgroundRefresh(ctx context.Context, log *slog.Logger) {
	go func() {
		ticker := time.NewTicker(JWKSRefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := ja.refreshJWKS(ctx); err != nil && log != nil {
					log.Warn("JWKS background refresh failed (keeping cached keyset)", "err", err)
				}
			}
		}
	}()
}

// refreshJWKS fetches a fresh JWKS and atomically replaces the cached keyset
// on success. Coalesces concurrent callers so only one fetch happens at a time.
func (ja *JWTAuthenticator) refreshJWKS(ctx context.Context) error {
	ja.refreshing.Lock()
	defer ja.refreshing.Unlock()
	fresh, err := fetchJWKS(ctx, ja.cfg.JWKSUrl)
	if err != nil {
		return err
	}
	ja.mu.Lock()
	ja.keyset = fresh
	ja.mu.Unlock()
	return nil
}

// currentKeyset returns the cached keyset under a read lock.
func (ja *JWTAuthenticator) currentKeyset() jwk.Set {
	ja.mu.RLock()
	defer ja.mu.RUnlock()
	return ja.keyset
}

// newJWTAuthenticatorWithKeyset is an internal constructor for testing.
// It creates a JWTAuthenticator with a pre-made keyset, bypassing the JWKS fetch.
func newJWTAuthenticatorWithKeyset(cfg *JWTConfig, keyset jwk.Set) *JWTAuthenticator {
	return &JWTAuthenticator{
		cfg:     cfg,
		keyset:  keyset,
		mapping: cfg.ScopeMapping.withDefaults(),
	}
}

// Authenticate parses the Authorization header as a Bearer JWT,
// validates its signature against the cached JWKS, and extracts identity and permissions
// from OAuth scope claims.
//
// Returns:
//   - AgentIdentity on success.
//   - ErrUnauthenticated if the Authorization header is absent or not a Bearer token.
//   - ErrUnauthorized if the token is invalid, expired, or has wrong issuer/audience.
//   - ErrUnauthorized if the agent_id claim is missing or empty.
//   - ErrForbidden if the token is valid but contains no recognized scope claims
//     (token is trusted but grants no permissions — chain stops).
func (ja *JWTAuthenticator) Authenticate(r *http.Request) (AgentIdentity, error) {
	token, err := extractBearerToken(r)
	if err != nil {
		return AgentIdentity{}, err
	}

	// If the token doesn't look like a JWT, return ErrUnauthenticated so the
	// chain can fall through to the next method (e.g. apikey).
	if !looksLikeJWT(token) {
		return AgentIdentity{}, ErrUnauthenticated
	}

	// Parse and validate the JWT.
	// Note: WithValidate=false here because we validate claims manually.
	// This prevents validation errors that might occur before we check issuer/audience.
	parsedToken, err := jwt.Parse(
		[]byte(token),
		jwt.WithKeySet(ja.currentKeyset(), jws.WithInferAlgorithmFromKey(true)),
		jwt.WithVerify(true),
		jwt.WithValidate(false),
	)
	if err != nil {
		// Signature verification failed. The most common cause in long-running
		// deployments is issuer key rotation: the cached JWKS no longer
		// contains the kid the token was signed with. Try a synchronous
		// refresh and re-validate exactly once before declining.
		if refreshErr := ja.refreshJWKS(r.Context()); refreshErr == nil {
			parsedToken, err = jwt.Parse(
				[]byte(token),
				jwt.WithKeySet(ja.currentKeyset(), jws.WithInferAlgorithmFromKey(true)),
				jwt.WithVerify(true),
				jwt.WithValidate(false),
			)
		}
		if err != nil {
			return AgentIdentity{}, ErrUnauthorized
		}
	}

	// Validate expiration manually
	if err := jwt.Validate(parsedToken); err != nil {
		return AgentIdentity{}, ErrUnauthorized
	}

	// Validate issuer.
	if iss, ok := parsedToken.Get("iss"); !ok || iss != ja.cfg.Issuer {
		return AgentIdentity{}, ErrUnauthorized
	}

	// Validate audience.
	// The "aud" claim can be a string or array of strings.
	var validAudience bool
	if aud, ok := parsedToken.Get("aud"); ok {
		switch audVal := aud.(type) {
		case string:
			validAudience = audVal == ja.cfg.Audience
		case []interface{}:
			for _, a := range audVal {
				if audStr, ok := a.(string); ok && audStr == ja.cfg.Audience {
					validAudience = true
					break
				}
			}
		case []string:
			for _, audStr := range audVal {
				if audStr == ja.cfg.Audience {
					validAudience = true
					break
				}
			}
		}
	}
	// Only enforce audience check if one is configured.
	if ja.cfg.Audience != "" && !validAudience {
		return AgentIdentity{}, ErrUnauthorized
	}

	// Extract agent_id from the configured claim (default: "sub").
	agentIDClaim := ja.cfg.agentClaimOrDefault()
	agentIDVal, ok := parsedToken.Get(agentIDClaim)
	if !ok {
		return AgentIdentity{}, ErrUnauthorized
	}
	agentID, ok := agentIDVal.(string)
	if !ok || agentID == "" {
		return AgentIdentity{}, ErrUnauthorized
	}

	// Extract OAuth scopes. Returns nil if no recognized scope claim is present.
	// If nil: token is valid but grants nothing → ErrForbidden (stops chain).
	scopes := extractScopes(parsedToken, ja.cfg.scopeClaimOrDefault())
	if scopes == nil {
		return AgentIdentity{}, ErrForbidden
	}

	// Map OAuth scopes to internal permissions.
	perms := scopesToPermissions(scopes, ja.mapping)

	// Convert JWTPermissions to AgentIdentity.
	return jwtPermissionsToIdentity(agentID, perms), nil
}

// extractScopes extracts OAuth scope strings from a parsed JWT token.
//
// If scopeClaim is non-empty, only that specific claim is checked (no fallback).
// Otherwise, checks in order:
//  1. "scope"  — space-separated string (RFC 9068, default)
//  2. "scp"    — array of strings (Ory Hydra style)
//  3. "scopes" — array of strings (alternative)
//
// Returns nil if no recognized scope claim is present (not an empty slice).
func extractScopes(token jwt.Token, scopeClaim string) []string {
	if scopeClaim != "" {
		// Explicit claim configured — only check that one.
		if val, ok := token.Get(scopeClaim); ok {
			return extractScopeValue(val)
		}
		return nil
	}

	// Default fallback chain: scope → scp → scopes
	if val, ok := token.Get("scope"); ok {
		if s, ok := val.(string); ok && s != "" {
			return strings.Fields(s)
		}
	}
	if val, ok := token.Get("scp"); ok {
		if result := extractStringArray(val); len(result) > 0 {
			return result
		}
	}
	if val, ok := token.Get("scopes"); ok {
		if result := extractStringArray(val); len(result) > 0 {
			return result
		}
	}
	return nil
}

// extractScopeValue extracts scope strings from a single claim value.
// Handles both space-separated strings and string arrays.
func extractScopeValue(val any) []string {
	if s, ok := val.(string); ok && s != "" {
		return strings.Fields(s)
	}
	return extractStringArray(val)
}

// extractStringArray extracts []string from a []any claim value.
func extractStringArray(val any) []string {
	arr, ok := val.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(arr))
	for _, s := range arr {
		if str, ok := s.(string); ok {
			result = append(result, str)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// scopesToPermissions maps OAuth scope strings to the internal JWTPermissions struct
// using the provided ScopeMappingConfig. Unknown scopes are silently ignored for
// forward compatibility.
func scopesToPermissions(scopes []string, mapping ScopeMappingConfig) JWTPermissions {
	p := JWTPermissions{}
	for _, s := range scopes {
		switch s {
		case mapping.PrivateRead:
			p.PrivateRead = true
		case mapping.PrivateWrite:
			p.PrivateWrite = true
		case mapping.SharedRead:
			p.SharedRead = true
		case mapping.SharedWrite:
			p.SharedWrite = true
		case mapping.GlobalRead:
			p.GlobalRead = true
		case mapping.GlobalWrite:
			p.GlobalWrite = true
		case mapping.Admin:
			p.Admin = true
		}
	}
	return p
}

// jwtPermissionsToIdentity converts JWTPermissions to an AgentIdentity.
//
// Scope mapping:
//   - SharedWrite → Scopes["shared"] = PermReadWrite
//   - SharedRead only → Scopes["shared"] = PermReadOnly
//   - GlobalWrite → Scopes["global"] = PermReadWrite
//   - GlobalRead only → Scopes["global"] = PermReadOnly
//   - Admin → Admin = true
//   - PrivateRead/PrivateWrite → explicitly set (JWT must grant access)
func jwtPermissionsToIdentity(agentID string, p JWTPermissions) AgentIdentity {
	scopes := make(map[string]Permission)
	if p.PrivateWrite {
		scopes["private"] = PermReadWrite
	} else if p.PrivateRead {
		scopes["private"] = PermReadOnly
	}
	if p.SharedWrite {
		scopes["shared"] = PermReadWrite
	} else if p.SharedRead {
		scopes["shared"] = PermReadOnly
	}
	if p.GlobalWrite {
		scopes["global"] = PermReadWrite
	} else if p.GlobalRead {
		scopes["global"] = PermReadOnly
	}
	return AgentIdentity{
		AgentID: agentID,
		Admin:   p.Admin,
		Scopes:  scopes,
	}
}

// looksLikeJWT returns true if the token has the three-segment JWT structure.
func looksLikeJWT(token string) bool {
	parts := strings.SplitN(token, ".", 3)
	return len(parts) == 3 && len(parts[0]) > 0 && len(parts[1]) > 0 && len(parts[2]) > 0
}

// fetchJWKS fetches the JSON Web Key Set from the given URL using an HTTP GET request.
// Returns an error if the fetch fails or the response is not valid JWKS.
func fetchJWKS(ctx context.Context, url string) (jwk.Set, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("JWKS endpoint returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	keyset, err := jwk.Parse(body)
	if err != nil {
		return nil, fmt.Errorf("parse JWKS: %w", err)
	}

	return keyset, nil
}

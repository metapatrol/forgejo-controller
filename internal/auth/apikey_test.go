package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// testAPIKeyConfig returns a valid APIKeyConfig for use in tests.
func testAPIKeyConfig() *APIKeyConfig {
	return &APIKeyConfig{
		Agents: map[string]AgentConfig{
			"magnus": {
				APIKey: "token-magnus-secret",
				Admin:  false,
				Scopes: map[string]Permission{
					"shared": PermReadWrite,
					"global": PermReadOnly,
				},
			},
			"ada": {
				APIKey: "token-ada-secret",
				Admin:  true,
				Scopes: map[string]Permission{
					"shared": PermReadOnly,
				},
			},
			"readonly-agent": {
				APIKey: "token-readonly",
				Admin:  false,
				Scopes: map[string]Permission{},
			},
		},
	}
}

// bearerRequest creates a test HTTP request with a Bearer token Authorization header.
func bearerRequest(token string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

// TestApikeyAuthenticator_ValidToken ensures a valid token resolves to the correct identity.
func TestApikeyAuthenticator_ValidToken(t *testing.T) {
	a := NewApikeyAuthenticator(testAPIKeyConfig())

	r := bearerRequest("token-magnus-secret")
	id, err := a.Authenticate(r)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if id.AgentID != "magnus" {
		t.Errorf("expected AgentID=magnus, got %q", id.AgentID)
	}
	if id.Admin {
		t.Error("expected Admin=false for magnus")
	}
	if id.Scopes["shared"] != PermReadWrite {
		t.Errorf("expected shared=read-write, got %q", id.Scopes["shared"])
	}
	if id.Scopes["global"] != PermReadOnly {
		t.Errorf("expected global=read-only, got %q", id.Scopes["global"])
	}
}

// TestApikeyAuthenticator_InvalidToken ensures an unknown token returns ErrUnauthorized.
func TestApikeyAuthenticator_InvalidToken(t *testing.T) {
	a := NewApikeyAuthenticator(testAPIKeyConfig())

	r := bearerRequest("not-a-real-token")
	_, err := a.Authenticate(r)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized, got: %v", err)
	}
}

// TestApikeyAuthenticator_AdminFlag ensures admin flag is propagated correctly.
func TestApikeyAuthenticator_AdminFlag(t *testing.T) {
	a := NewApikeyAuthenticator(testAPIKeyConfig())

	r := bearerRequest("token-ada-secret")
	id, err := a.Authenticate(r)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if id.AgentID != "ada" {
		t.Errorf("expected AgentID=ada, got %q", id.AgentID)
	}
	if !id.Admin {
		t.Error("expected Admin=true for ada")
	}
}

// TestApikeyAuthenticator_ScopePermissions ensures scopes are resolved correctly.
func TestApikeyAuthenticator_ScopePermissions(t *testing.T) {
	a := NewApikeyAuthenticator(testAPIKeyConfig())

	tests := []struct {
		token          string
		expectedAgent  string
		expectedScopes map[string]Permission
	}{
		{
			token:         "token-magnus-secret",
			expectedAgent: "magnus",
			expectedScopes: map[string]Permission{
				"shared": PermReadWrite,
				"global": PermReadOnly,
			},
		},
		{
			token:         "token-ada-secret",
			expectedAgent: "ada",
			expectedScopes: map[string]Permission{
				"shared": PermReadOnly,
			},
		},
		{
			token:          "token-readonly",
			expectedAgent:  "readonly-agent",
			expectedScopes: map[string]Permission{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.expectedAgent, func(t *testing.T) {
			r := bearerRequest(tt.token)
			id, err := a.Authenticate(r)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if id.AgentID != tt.expectedAgent {
				t.Errorf("expected AgentID=%q, got %q", tt.expectedAgent, id.AgentID)
			}
			if len(id.Scopes) != len(tt.expectedScopes) {
				t.Errorf("expected %d scopes, got %d", len(tt.expectedScopes), len(id.Scopes))
			}
			for scope, perm := range tt.expectedScopes {
				if id.Scopes[scope] != perm {
					t.Errorf("scope %q: expected %q, got %q", scope, perm, id.Scopes[scope])
				}
			}
		})
	}
}

// TestApikeyAuthenticator_DuplicateKeyPanics ensures that duplicate API keys cause a panic at startup.
func TestApikeyAuthenticator_DuplicateKeyPanics(t *testing.T) {
	cfg := &APIKeyConfig{
		Agents: map[string]AgentConfig{
			"agent-a": {APIKey: "same-token"},
			"agent-b": {APIKey: "same-token"}, // duplicate!
		},
	}

	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic for duplicate apikey, but did not panic")
		}
	}()

	NewApikeyAuthenticator(cfg)
}

// TestApikeyAuthenticator_EmptyToken ensures an empty Authorization header returns ErrUnauthenticated.
func TestApikeyAuthenticator_EmptyToken(t *testing.T) {
	a := NewApikeyAuthenticator(testAPIKeyConfig())

	// No Authorization header at all.
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	_, err := a.Authenticate(r)
	if !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("expected ErrUnauthenticated for missing header, got: %v", err)
	}
}

// TestApikeyAuthenticator_MalformedHeader tests various malformed Authorization header formats.
func TestApikeyAuthenticator_MalformedHeader(t *testing.T) {
	a := NewApikeyAuthenticator(testAPIKeyConfig())

	cases := []struct {
		name   string
		header string
	}{
		{"basic auth", "Basic dXNlcjpwYXNz"},
		{"bearer no token", "Bearer "},
		{"bearer prefix only", "Bearer"},
		{"random string", "token-magnus-secret"},
		{"empty value", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.header != "" {
				r.Header.Set("Authorization", tc.header)
			}
			_, err := a.Authenticate(r)
			if !errors.Is(err, ErrUnauthenticated) {
				t.Errorf("header=%q: expected ErrUnauthenticated, got: %v", tc.header, err)
			}
		})
	}
}

// TestApikeyAuthenticator_Reload verifies that a valid config reload replaces the key index.
func TestApikeyAuthenticator_Reload(t *testing.T) {
	a := NewApikeyAuthenticator(testAPIKeyConfig())

	// Old token should work.
	r := bearerRequest("token-magnus-secret")
	_, err := a.Authenticate(r)
	if err != nil {
		t.Fatalf("old token: expected no error, got: %v", err)
	}

	// Reload with new config that changes the token.
	newCfg := &APIKeyConfig{
		Agents: map[string]AgentConfig{
			"magnus": {
				APIKey: "token-magnus-new",
				Scopes: map[string]Permission{"shared": PermReadWrite},
			},
		},
	}
	if err := a.Reload(newCfg); err != nil {
		t.Fatalf("reload failed: %v", err)
	}

	// Old token should no longer work.
	_, err = a.Authenticate(bearerRequest("token-magnus-secret"))
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("old token after reload: expected ErrUnauthorized, got: %v", err)
	}

	// New token should work.
	id, err := a.Authenticate(bearerRequest("token-magnus-new"))
	if err != nil {
		t.Fatalf("new token after reload: expected no error, got: %v", err)
	}
	if id.AgentID != "magnus" {
		t.Errorf("expected AgentID=magnus, got %q", id.AgentID)
	}
}

// TestApikeyAuthenticator_ReloadDuplicateRejected ensures a reload with duplicate keys is rejected
// and the existing config remains active.
func TestApikeyAuthenticator_ReloadDuplicateRejected(t *testing.T) {
	a := NewApikeyAuthenticator(testAPIKeyConfig())

	badCfg := &APIKeyConfig{
		Agents: map[string]AgentConfig{
			"agent-x": {APIKey: "dup-token"},
			"agent-y": {APIKey: "dup-token"}, // duplicate
		},
	}

	err := a.Reload(badCfg)
	if err == nil {
		t.Fatal("expected reload to fail on duplicate keys, but it succeeded")
	}

	// Original config must still be active.
	id, err := a.Authenticate(bearerRequest("token-magnus-secret"))
	if err != nil {
		t.Fatalf("after rejected reload: expected valid token to work, got: %v", err)
	}
	if id.AgentID != "magnus" {
		t.Errorf("expected AgentID=magnus after rejected reload, got %q", id.AgentID)
	}
}

// TestApikeyAuthenticator_ImplementsInterface ensures ApikeyAuthenticator satisfies Authenticator.
func TestApikeyAuthenticator_ImplementsInterface(t *testing.T) {
	var _ Authenticator = (*ApikeyAuthenticator)(nil)
}

// TestApikeyAuthenticator_ScopesIsolation ensures the returned Scopes map is a copy,
// so mutations by callers do not affect the authenticator's internal state.
func TestApikeyAuthenticator_ScopesIsolation(t *testing.T) {
	a := NewApikeyAuthenticator(testAPIKeyConfig())

	id, err := a.Authenticate(bearerRequest("token-magnus-secret"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Mutate the returned scopes.
	id.Scopes["shared"] = PermNone

	// Authenticate again — must return the original permissions.
	id2, err := a.Authenticate(bearerRequest("token-magnus-secret"))
	if err != nil {
		t.Fatalf("unexpected error on second auth: %v", err)
	}
	if id2.Scopes["shared"] != PermReadWrite {
		t.Errorf("scope mutation leaked into authenticator: got %q, want read-write", id2.Scopes["shared"])
	}
}

package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v2/jwk"
)

// stubAuthenticator is a simple test double for Authenticator.
type stubAuthenticator struct {
	identity AgentIdentity
	err      error
	called   bool
}

func (m *stubAuthenticator) Authenticate(r *http.Request) (AgentIdentity, error) {
	m.called = true
	return m.identity, m.err
}

func newSuccessStub(agentID string) *stubAuthenticator {
	return &stubAuthenticator{
		identity: AgentIdentity{AgentID: agentID, Scopes: map[string]Permission{}},
	}
}

func newUnauthenticatedStub() *stubAuthenticator {
	return &stubAuthenticator{err: ErrUnauthenticated}
}

func newUnauthorizedStub() *stubAuthenticator {
	return &stubAuthenticator{err: ErrUnauthorized}
}

// newTestKeyset creates a jwk.Set from a single public jwk.Key.
func newTestKeyset(t *testing.T, pubKey jwk.Key) jwk.Set {
	t.Helper()
	keyset := jwk.NewSet()
	if err := keyset.AddKey(pubKey); err != nil {
		t.Fatalf("failed to add key to keyset: %v", err)
	}
	return keyset
}

// TestChainAuthenticator_NoMethods ensures NewChainAuthenticator panics with no methods.
func TestChainAuthenticator_NoMethods(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic with no methods, got none")
		}
	}()
	NewChainAuthenticator()
}

// TestChainAuthenticator_FirstSucceeds ensures the chain returns on first success.
func TestChainAuthenticator_FirstSucceeds(t *testing.T) {
	first := newSuccessStub("agent-one")
	second := newSuccessStub("agent-two")

	chain := NewChainAuthenticator(first, second)
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	id, err := chain.Authenticate(req)
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if id.AgentID != "agent-one" {
		t.Errorf("expected agent-one, got %q", id.AgentID)
	}
	if second.called {
		t.Error("second authenticator should not have been called")
	}
}

// TestChainAuthenticator_FallsThrough ensures ErrUnauthenticated causes the next method to be tried.
func TestChainAuthenticator_FallsThrough(t *testing.T) {
	first := newUnauthenticatedStub()
	second := newSuccessStub("agent-two")

	chain := NewChainAuthenticator(first, second)
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	id, err := chain.Authenticate(req)
	if err != nil {
		t.Fatalf("expected success after fallthrough, got %v", err)
	}
	if id.AgentID != "agent-two" {
		t.Errorf("expected agent-two, got %q", id.AgentID)
	}
}

// TestChainAuthenticator_StopsOnUnauthorized ensures ErrUnauthorized stops the chain immediately.
func TestChainAuthenticator_StopsOnUnauthorized(t *testing.T) {
	first := newUnauthorizedStub()
	second := newSuccessStub("agent-two")

	chain := NewChainAuthenticator(first, second)
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	_, err := chain.Authenticate(req)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized, got %v", err)
	}
	if second.called {
		t.Error("second authenticator must NOT be called when first returns ErrUnauthorized")
	}
}

// TestChainAuthenticator_AllUnauthenticated ensures ErrUnauthenticated is returned
// when all methods return ErrUnauthenticated.
func TestChainAuthenticator_AllUnauthenticated(t *testing.T) {
	chain := NewChainAuthenticator(newUnauthenticatedStub(), newUnauthenticatedStub())
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	_, err := chain.Authenticate(req)
	if !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("expected ErrUnauthenticated, got %v", err)
	}
}

// TestChainAuthenticator_ApikeyOnly_ValidKey tests a chain with apikey only and valid key.
func TestChainAuthenticator_ApikeyOnly_ValidKey(t *testing.T) {
	cfg := &APIKeyConfig{
		Agents: map[string]AgentConfig{
			"agent-test": {APIKey: "secret-key-123"},
		},
	}
	chain := NewChainAuthenticator(NewApikeyAuthenticator(cfg))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer secret-key-123")

	id, err := chain.Authenticate(req)
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if id.AgentID != "agent-test" {
		t.Errorf("expected agent-test, got %q", id.AgentID)
	}
}

// TestChainAuthenticator_ApikeyOnly_UnknownKey tests a chain with apikey only and unknown key.
func TestChainAuthenticator_ApikeyOnly_UnknownKey(t *testing.T) {
	cfg := &APIKeyConfig{
		Agents: map[string]AgentConfig{
			"agent-test": {APIKey: "secret-key-123"},
		},
	}
	chain := NewChainAuthenticator(NewApikeyAuthenticator(cfg))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer unknown-key")

	_, err := chain.Authenticate(req)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized, got %v", err)
	}
}

// TestChainAuthenticator_JWTAndApikey_JWTToken ensures JWT-format tokens go through the JWT authenticator.
func TestChainAuthenticator_JWTAndApikey_JWTToken(t *testing.T) {
	privKey, pubKey := generateTestKeyPair(t)
	keyset := newTestKeyset(t, pubKey)

	jwtCfg := testJWTConfig()
	jwtAuth := newJWTAuthenticatorWithKeyset(jwtCfg, keyset)

	apikeyCfg := &APIKeyConfig{
		Agents: map[string]AgentConfig{
			"agent-apikey": {APIKey: "my-api-key"},
		},
	}
	chain := NewChainAuthenticator(jwtAuth, NewApikeyAuthenticator(apikeyCfg))

	now := time.Now()
	claims := map[string]interface{}{
		"iss":   jwtCfg.Issuer,
		"aud":   jwtCfg.Audience,
		"sub":   "agent-jwt",
		"scope": "platform:private:read platform:private:write",
		"exp":   now.Add(1 * time.Hour).Unix(),
		"iat":   now.Unix(),
	}
	signed := signToken(t, privKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	id, err := chain.Authenticate(req)
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if id.AgentID != "agent-jwt" {
		t.Errorf("expected agent-jwt, got %q", id.AgentID)
	}
}

// TestChainAuthenticator_JWTAndApikey_NonJWTToken ensures opaque tokens fall through to apikey.
func TestChainAuthenticator_JWTAndApikey_NonJWTToken(t *testing.T) {
	_, pubKey := generateTestKeyPair(t)
	keyset := newTestKeyset(t, pubKey)

	jwtCfg := testJWTConfig()
	jwtAuth := newJWTAuthenticatorWithKeyset(jwtCfg, keyset)

	apikeyCfg := &APIKeyConfig{
		Agents: map[string]AgentConfig{
			"agent-apikey": {APIKey: "my-api-key"},
		},
	}
	chain := NewChainAuthenticator(jwtAuth, NewApikeyAuthenticator(apikeyCfg))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer my-api-key") // opaque token, not a JWT

	id, err := chain.Authenticate(req)
	if err != nil {
		t.Fatalf("expected success via apikey fallthrough, got %v", err)
	}
	if id.AgentID != "agent-apikey" {
		t.Errorf("expected agent-apikey, got %q", id.AgentID)
	}
}

// TestChainAuthenticator_JWTAndApikey_BadJWTSig ensures a JWT-format token with bad signature
// returns ErrUnauthorized and does NOT fall through to apikey.
func TestChainAuthenticator_JWTAndApikey_BadJWTSig(t *testing.T) {
	_, pubKey := generateTestKeyPair(t)
	keyset := newTestKeyset(t, pubKey)

	jwtCfg := testJWTConfig()
	jwtAuth := newJWTAuthenticatorWithKeyset(jwtCfg, keyset)

	apikeyMock := newSuccessStub("agent-apikey")
	chain := NewChainAuthenticator(jwtAuth, apikeyMock)

	// Sign with a different (unknown) key — looks like JWT but fails sig check
	otherPrivKey, _ := generateTestKeyPair(t)
	now := time.Now()
	claims := map[string]interface{}{
		"iss":   jwtCfg.Issuer,
		"aud":   jwtCfg.Audience,
		"sub":   "agent-jwt",
		"scope": "platform:private:read",
		"exp":   now.Add(1 * time.Hour).Unix(),
		"iat":   now.Unix(),
	}
	signed := signToken(t, otherPrivKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	_, err := chain.Authenticate(req)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized for bad JWT sig, got %v", err)
	}
	if apikeyMock.called {
		t.Error("apikey authenticator must NOT be called when JWT sig is bad")
	}
}

// TestLooksLikeJWT_ValidFormat ensures looksLikeJWT correctly identifies JWT structure.
func TestLooksLikeJWT_ValidFormat(t *testing.T) {
	cases := []struct {
		token string
		want  bool
	}{
		{"header.payload.signature", true},
		{"eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJhZ2VudCJ9.sig", true},
		{"a.b.c", true},
		{"opaque-api-key", false},
		{"", false},
		{"only.two", false},
		{".payload.sig", false},    // empty header
		{"header..sig", false},     // empty payload
		{"header.payload.", false}, // empty signature
	}

	for _, tc := range cases {
		got := looksLikeJWT(tc.token)
		if got != tc.want {
			t.Errorf("looksLikeJWT(%q) = %v, want %v", tc.token, got, tc.want)
		}
	}
}

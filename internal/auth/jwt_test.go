package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

// testJWTConfig returns a valid JWTConfig for use in tests.
// It uses placeholder JWKS URL and issuer; tests will set up a local JWKS server.
func testJWTConfig() *JWTConfig {
	return &JWTConfig{
		JWKSUrl:  "http://localhost/jwks", // Overridden in tests
		Issuer:   "http://test-issuer",
		Audience: "test-audience",
	}
}

// generateTestKeyPair generates a new RSA key pair for testing.
// Returns private and public keys as lestrrat-go/jwx jwk.Key objects.
func generateTestKeyPair(t *testing.T) (jwk.Key, jwk.Key) {
	t.Helper()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("Failed to generate RSA key: %v", err)
	}

	// Create JWK objects for signing and verification.
	privKey, err := jwk.FromRaw(rsaKey)
	if err != nil {
		t.Fatalf("Failed to create private JWK: %v", err)
	}
	if err := privKey.Set(jwk.KeyIDKey, "test-key-id"); err != nil {
		t.Fatalf("Failed to set key ID: %v", err)
	}

	pubKey, err := jwk.FromRaw(&rsaKey.PublicKey)
	if err != nil {
		t.Fatalf("Failed to create public JWK: %v", err)
	}
	if err := pubKey.Set(jwk.KeyIDKey, "test-key-id"); err != nil {
		t.Fatalf("Failed to set key ID on public key: %v", err)
	}

	return privKey, pubKey
}

// signToken creates and signs a JWT with the given claims and private key.
func signToken(t *testing.T, privKey jwk.Key, claims map[string]interface{}) []byte {
	t.Helper()
	builder := jwt.NewBuilder()

	// Set all custom claims.
	for k, v := range claims {
		builder = builder.Claim(k, v)
	}

	token, err := builder.Build()
	if err != nil {
		t.Fatalf("Failed to build token: %v", err)
	}

	signed, err := jwt.Sign(token, jwt.WithSignOption(
		jws.WithKey(jwa.RS256, privKey),
	))
	if err != nil {
		t.Fatalf("Failed to sign token: %v", err)
	}

	return signed
}

// startLocalJWKSServer starts a test HTTP server that serves a JWKS with the given key.
// Returns the server URL.
func startLocalJWKSServer(t *testing.T, pubKey jwk.Key) string {
	t.Helper()
	keyset := jwk.NewSet()
	if err := keyset.AddKey(pubKey); err != nil {
		t.Fatalf("Failed to add key to keyset: %v", err)
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		jwksJSON, err := json.Marshal(keyset)
		if err != nil {
			t.Errorf("Failed to marshal JWKS: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write(jwksJSON); err != nil {
			t.Errorf("failed to write JWKS response: %v", err)
		}
	})

	server := httptest.NewServer(handler)
	t.Cleanup(func() { server.Close() })

	return server.URL
}

// TestJWTAuthenticator_ValidToken ensures a valid JWT resolves to the correct identity.
// Uses RFC 9068 "scope" claim with OAuth scope strings.
func TestJWTAuthenticator_ValidToken(t *testing.T) {
	privKey, pubKey := generateTestKeyPair(t)

	// Create keyset directly without HTTP server
	keyset := jwk.NewSet()
	if err := keyset.AddKey(pubKey); err != nil {
		t.Fatalf("failed to add key to keyset: %v", err)
	}

	// Create JWTAuthenticator with pre-built keyset
	cfg := testJWTConfig()
	a := newJWTAuthenticatorWithKeyset(cfg, keyset)

	now := time.Now()
	claims := map[string]interface{}{
		"iss":   cfg.Issuer,
		"aud":   cfg.Audience,
		"sub":   "agent-magnus",
		"scope": "platform:private:read platform:private:write platform:shared:read platform:shared:write platform:global:read",
		"exp":   now.Add(1 * time.Hour).Unix(),
		"iat":   now.Unix(),
	}
	signed := signToken(t, privKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	identity, err := a.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}

	if identity.AgentID != "agent-magnus" {
		t.Errorf("Expected AgentID='agent-magnus', got %q", identity.AgentID)
	}
	if identity.Admin != false {
		t.Errorf("Expected Admin=false, got %v", identity.Admin)
	}
	if identity.Scopes["shared"] != PermReadWrite {
		t.Errorf("Expected shared permission=read-write, got %v", identity.Scopes["shared"])
	}
	if identity.Scopes["global"] != PermReadOnly {
		t.Errorf("Expected global permission=read-only, got %v", identity.Scopes["global"])
	}
}

// TestJWTAuthenticator_NoBearerHeader ensures missing Bearer header returns ErrUnauthenticated.
func TestJWTAuthenticator_NoBearerHeader(t *testing.T) {
	_, pubKey := generateTestKeyPair(t)
	jwksURL := startLocalJWKSServer(t, pubKey)

	cfg := testJWTConfig()
	cfg.JWKSUrl = jwksURL

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("Failed to create JWTAuthenticator: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	// No Authorization header

	_, err = a.Authenticate(req)
	if !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("Expected ErrUnauthenticated, got %v", err)
	}
}

// TestJWTAuthenticator_ExpiredToken ensures an expired token returns ErrUnauthorized.
func TestJWTAuthenticator_ExpiredToken(t *testing.T) {
	privKey, pubKey := generateTestKeyPair(t)
	jwksURL := startLocalJWKSServer(t, pubKey)

	cfg := testJWTConfig()
	cfg.JWKSUrl = jwksURL

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("Failed to create JWTAuthenticator: %v", err)
	}

	// Token expired 1 hour ago
	claims := map[string]interface{}{
		"iss":   cfg.Issuer,
		"aud":   cfg.Audience,
		"sub":   "agent-magnus",
		"scope": "platform:private:read",
		"exp":   time.Now().Add(-1 * time.Hour).Unix(),
		"iat":   time.Now().Add(-2 * time.Hour).Unix(),
	}
	signed := signToken(t, privKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	_, err = a.Authenticate(req)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("Expected ErrUnauthorized for expired token, got %v", err)
	}
}

// TestJWTAuthenticator_WrongIssuer ensures a token with wrong issuer returns ErrUnauthorized.
func TestJWTAuthenticator_WrongIssuer(t *testing.T) {
	privKey, pubKey := generateTestKeyPair(t)
	jwksURL := startLocalJWKSServer(t, pubKey)

	cfg := testJWTConfig()
	cfg.JWKSUrl = jwksURL

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("Failed to create JWTAuthenticator: %v", err)
	}

	claims := map[string]interface{}{
		"iss":   "http://wrong-issuer", // Wrong issuer
		"aud":   cfg.Audience,
		"sub":   "agent-magnus",
		"scope": "platform:private:read",
		"exp":   time.Now().Add(1 * time.Hour).Unix(),
		"iat":   time.Now().Unix(),
	}
	signed := signToken(t, privKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	_, err = a.Authenticate(req)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("Expected ErrUnauthorized for wrong issuer, got %v", err)
	}
}

// TestJWTAuthenticator_WrongAudience ensures a token with wrong audience returns ErrUnauthorized.
func TestJWTAuthenticator_WrongAudience(t *testing.T) {
	privKey, pubKey := generateTestKeyPair(t)
	jwksURL := startLocalJWKSServer(t, pubKey)

	cfg := testJWTConfig()
	cfg.JWKSUrl = jwksURL

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("Failed to create JWTAuthenticator: %v", err)
	}

	claims := map[string]interface{}{
		"iss":   cfg.Issuer,
		"aud":   "http://wrong-audience", // Wrong audience
		"sub":   "agent-magnus",
		"scope": "platform:private:read",
		"exp":   time.Now().Add(1 * time.Hour).Unix(),
		"iat":   time.Now().Unix(),
	}
	signed := signToken(t, privKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	_, err = a.Authenticate(req)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("Expected ErrUnauthorized for wrong audience, got %v", err)
	}
}

// TestJWTAuthenticator_MissingAgentClaim ensures missing agent_id claim returns ErrUnauthorized.
func TestJWTAuthenticator_MissingAgentClaim(t *testing.T) {
	privKey, pubKey := generateTestKeyPair(t)
	jwksURL := startLocalJWKSServer(t, pubKey)

	cfg := testJWTConfig()
	cfg.JWKSUrl = jwksURL

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("Failed to create JWTAuthenticator: %v", err)
	}

	claims := map[string]interface{}{
		"iss":   cfg.Issuer,
		"aud":   cfg.Audience,
		"scope": "platform:private:read",
		// Missing "sub" (agent_id)
		"exp": time.Now().Add(1 * time.Hour).Unix(),
		"iat": time.Now().Unix(),
	}
	signed := signToken(t, privKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	_, err = a.Authenticate(req)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("Expected ErrUnauthorized for missing agent claim, got %v", err)
	}
}

// TestJWTAuthenticator_AdminViaScope ensures platform:admin scope sets Admin=true.
func TestJWTAuthenticator_AdminViaScope(t *testing.T) {
	privKey, pubKey := generateTestKeyPair(t)
	jwksURL := startLocalJWKSServer(t, pubKey)

	cfg := testJWTConfig()
	cfg.JWKSUrl = jwksURL

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("Failed to create JWTAuthenticator: %v", err)
	}

	claims := map[string]interface{}{
		"iss":   cfg.Issuer,
		"aud":   cfg.Audience,
		"sub":   "agent-ada",
		"scope": "platform:admin platform:private:read",
		"exp":   time.Now().Add(1 * time.Hour).Unix(),
		"iat":   time.Now().Unix(),
	}
	signed := signToken(t, privKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	identity, err := a.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}

	if identity.Admin != true {
		t.Errorf("Expected Admin=true, got %v", identity.Admin)
	}
}

// TestJWTAuthenticator_ScopesExtracted ensures scopes are correctly extracted and mapped.
func TestJWTAuthenticator_ScopesExtracted(t *testing.T) {
	privKey, pubKey := generateTestKeyPair(t)
	jwksURL := startLocalJWKSServer(t, pubKey)

	cfg := testJWTConfig()
	cfg.JWKSUrl = jwksURL

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("Failed to create JWTAuthenticator: %v", err)
	}

	claims := map[string]interface{}{
		"iss":   cfg.Issuer,
		"aud":   cfg.Audience,
		"sub":   "agent-magnus",
		"scope": "platform:shared:read platform:global:write",
		"exp":   time.Now().Add(1 * time.Hour).Unix(),
		"iat":   time.Now().Unix(),
	}
	signed := signToken(t, privKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	identity, err := a.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}

	if len(identity.Scopes) != 2 {
		t.Errorf("Expected 2 scopes, got %d: %v", len(identity.Scopes), identity.Scopes)
	}
	// shared:read only → PermReadOnly
	if identity.Scopes["shared"] != PermReadOnly {
		t.Errorf("Expected shared=read-only, got %v", identity.Scopes["shared"])
	}
	// global:write → PermReadWrite (write implies read)
	if identity.Scopes["global"] != PermReadWrite {
		t.Errorf("Expected global=read-write, got %v", identity.Scopes["global"])
	}
}

// TestJWTAuthenticator_CustomClaimNames ensures custom agent_claim and scope_claim configs are respected.
func TestJWTAuthenticator_CustomClaimNames(t *testing.T) {
	privKey, pubKey := generateTestKeyPair(t)
	jwksURL := startLocalJWKSServer(t, pubKey)

	cfg := testJWTConfig()
	cfg.JWKSUrl = jwksURL
	cfg.AgentClaim = "custom_agent_id"
	cfg.ScopeClaim = "custom_scopes"

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("Failed to create JWTAuthenticator: %v", err)
	}

	claims := map[string]interface{}{
		"iss":             cfg.Issuer,
		"aud":             cfg.Audience,
		"custom_agent_id": "agent-custom",
		"custom_scopes":   "platform:shared:write platform:admin",
		"exp":             time.Now().Add(1 * time.Hour).Unix(),
		"iat":             time.Now().Unix(),
	}
	signed := signToken(t, privKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	identity, err := a.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}

	if identity.AgentID != "agent-custom" {
		t.Errorf("Expected custom AgentID, got %q", identity.AgentID)
	}
	if identity.Admin != true {
		t.Errorf("Expected admin flag=true from platform:admin scope, got %v", identity.Admin)
	}
	if identity.Scopes["shared"] != PermReadWrite {
		t.Errorf("Expected shared=read-write, got %v", identity.Scopes)
	}
}

// TestJWTAuthenticator_AudienceAsArray ensures audience can be an array.
func TestJWTAuthenticator_AudienceAsArray(t *testing.T) {
	privKey, pubKey := generateTestKeyPair(t)
	jwksURL := startLocalJWKSServer(t, pubKey)

	cfg := testJWTConfig()
	cfg.JWKSUrl = jwksURL

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("Failed to create JWTAuthenticator: %v", err)
	}

	// Audience as array
	claims := map[string]interface{}{
		"iss":   cfg.Issuer,
		"aud":   []interface{}{"other-service", cfg.Audience, "another-service"},
		"sub":   "agent-magnus",
		"scope": "platform:private:read",
		"exp":   time.Now().Add(1 * time.Hour).Unix(),
		"iat":   time.Now().Unix(),
	}
	signed := signToken(t, privKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	identity, err := a.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}

	if identity.AgentID != "agent-magnus" {
		t.Errorf("Expected AgentID='agent-magnus', got %q", identity.AgentID)
	}
}

// TestJWTAuthenticator_InvalidSignature ensures invalid signature returns ErrUnauthorized.
func TestJWTAuthenticator_InvalidSignature(t *testing.T) {
	_, pubKey := generateTestKeyPair(t)
	jwksURL := startLocalJWKSServer(t, pubKey)

	cfg := testJWTConfig()
	cfg.JWKSUrl = jwksURL

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("Failed to create JWTAuthenticator: %v", err)
	}

	// Create token with wrong key
	otherPrivKey, _ := generateTestKeyPair(t)
	claims := map[string]interface{}{
		"iss":   cfg.Issuer,
		"aud":   cfg.Audience,
		"sub":   "agent-magnus",
		"scope": "platform:private:read",
		"exp":   time.Now().Add(1 * time.Hour).Unix(),
		"iat":   time.Now().Unix(),
	}
	signed := signToken(t, otherPrivKey, claims)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	_, err = a.Authenticate(req)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("Expected ErrUnauthorized for invalid signature, got %v", err)
	}
}

// TestJWTAuthenticator_OnDemandJWKSRefresh simulates an issuer key rotation:
// the authenticator boots with the OLD JWKS, the issuer rotates to a NEW key
// (the test JWKS server now returns the new key), a token is presented signed
// by the NEW key, and the authenticator must trigger an on-demand JWKS
// re-fetch and ultimately accept the token.
func TestJWTAuthenticator_OnDemandJWKSRefresh(t *testing.T) {
	// Old keypair: will be served at server start.
	oldPriv, oldPub := generateTestKeyPair(t)
	_ = oldPriv
	// New keypair: served after we "rotate".
	newPriv, newPub := generateTestKeyPair(t)

	// Mutex-protected pointer the test JWKS handler reads.
	currentKey := oldPub
	var mu sync.Mutex
	rotate := func(k jwk.Key) {
		mu.Lock()
		defer mu.Unlock()
		currentKey = k
	}
	get := func() jwk.Key {
		mu.Lock()
		defer mu.Unlock()
		return currentKey
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		set := jwk.NewSet()
		_ = set.AddKey(get())
		w.Header().Set("Content-Type", "application/json")
		js, _ := json.Marshal(set)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(js)
	})
	server := httptest.NewServer(handler)
	t.Cleanup(func() { server.Close() })

	cfg := testJWTConfig()
	cfg.JWKSUrl = server.URL

	a, err := NewJWTAuthenticator(cfg)
	if err != nil {
		t.Fatalf("NewJWTAuthenticator failed: %v", err)
	}

	// Simulate issuer rotation: server now returns only the NEW key.
	rotate(newPub)

	// Token signed with the new key — should NOT validate against the cached
	// old keyset, triggering the on-demand refresh path.
	now := time.Now()
	signed := signToken(t, newPriv, map[string]interface{}{
		"iss":   cfg.Issuer,
		"aud":   cfg.Audience,
		"sub":   "agent-rotated",
		"scope": "platform:private:read",
		"exp":   now.Add(time.Hour).Unix(),
		"iat":   now.Unix(),
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))

	id, err := a.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate should succeed after JWKS rotation, got %v", err)
	}
	if id.AgentID != "agent-rotated" {
		t.Errorf("expected agent-rotated, got %q", id.AgentID)
	}
}

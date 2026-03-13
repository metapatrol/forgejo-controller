package auth

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfig_APIKeyValid(t *testing.T) {
	cfg := `{
		"apikey": {
			"agents": {
				"magnus": {
					"apikey": "key-1",
					"admin": true,
					"scopes": {"shared": "read-write", "global": "read-only"}
				},
				"ada": {
					"apikey": "key-2",
					"scopes": {"shared": "read-only"}
				}
			}
		}
	}`
	path := writeTemp(t, cfg)
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.APIKey == nil {
		t.Fatal("expected apikey config")
	}
	if len(c.APIKey.Agents) != 2 {
		t.Fatalf("expected 2 agents, got %d", len(c.APIKey.Agents))
	}
	magnus := c.APIKey.Agents["magnus"]
	if !magnus.Admin {
		t.Error("expected magnus admin=true")
	}
	if magnus.APIKey != "key-1" {
		t.Errorf("expected key-1, got %s", magnus.APIKey)
	}
	if magnus.Scopes["shared"] != PermReadWrite {
		t.Errorf("expected shared=read-write, got %s", magnus.Scopes["shared"])
	}
}

func TestLoadConfig_JWTValid(t *testing.T) {
	cfg := `{
		"jwt": {
			"jwks_url": "https://hydra.example.com/.well-known/jwks.json",
			"issuer": "https://hydra.example.com",
			"audience": "platform-operator",
			"agent_claim": "sub",
			"scope_claim": "plat_scopes",
			"admin_claim": "plat_admin"
		}
	}`
	path := writeTemp(t, cfg)
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.JWT == nil {
		t.Fatal("expected jwt config")
	}
	if c.JWT.JWKSUrl != "https://hydra.example.com/.well-known/jwks.json" {
		t.Errorf("unexpected jwks_url: %s", c.JWT.JWKSUrl)
	}
	if c.JWT.agentClaimOrDefault() != "sub" {
		t.Errorf("unexpected agent_claim: %s", c.JWT.agentClaimOrDefault())
	}
	if c.JWT.scopeClaimOrDefault() != "plat_scopes" {
		t.Errorf("unexpected scope_claim: %s", c.JWT.scopeClaimOrDefault())
	}
}

func TestLoadConfig_BothMethodsValid(t *testing.T) {
	cfg := `{
		"apikey": {
			"agents": {
				"magnus": {"apikey": "key-1", "scopes": {"shared": "read-write"}}
			}
		},
		"jwt": {
			"jwks_url": "https://hydra.example.com/.well-known/jwks.json",
			"issuer": "https://hydra.example.com",
			"audience": "platform-operator"
		}
	}`
	path := writeTemp(t, cfg)
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.APIKey == nil || c.JWT == nil {
		t.Fatal("expected both apikey and jwt")
	}
}

func TestValidate_NoMethodConfigured(t *testing.T) {
	c := &Config{}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for empty config")
	}
}

func TestValidate_APIKeyDuplicateKey(t *testing.T) {
	c := &Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"magnus": {APIKey: "same-key"},
				"ada":    {APIKey: "same-key"},
			},
		},
	}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for duplicate apikey")
	}
}

func TestValidate_APIKeyMissingKey(t *testing.T) {
	c := &Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"magnus": {APIKey: ""},
			},
		},
	}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for empty apikey")
	}
}

func TestValidate_APIKeyEmptyAgents(t *testing.T) {
	c := &Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{},
		},
	}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for empty agents map")
	}
}

func TestValidate_APIKeyInvalidScope(t *testing.T) {
	c := &Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"magnus": {APIKey: "key-1", Scopes: map[string]Permission{"private": "read-write"}},
			},
		},
	}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for invalid scope name")
	}
}

func TestValidate_APIKeyInvalidPermission(t *testing.T) {
	c := &Config{
		APIKey: &APIKeyConfig{
			Agents: map[string]AgentConfig{
				"magnus": {APIKey: "key-1", Scopes: map[string]Permission{"shared": "admin"}},
			},
		},
	}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for invalid permission")
	}
}

func TestValidate_JWTMissingFields(t *testing.T) {
	tests := []struct {
		name string
		cfg  JWTConfig
	}{
		{"missing jwks_url", JWTConfig{Issuer: "x", Audience: "y"}},
		{"missing issuer", JWTConfig{JWKSUrl: "x", Audience: "y"}},
		// audience is optional — not a required field
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Config{JWT: &tt.cfg}
			if err := c.Validate(); err == nil {
				t.Fatalf("expected error for %s", tt.name)
			}
		})
	}
}

func TestJWTDefaults(t *testing.T) {
	j := &JWTConfig{}
	if j.agentClaimOrDefault() != "sub" {
		t.Errorf("expected default agent_claim=sub, got %s", j.agentClaimOrDefault())
	}
	// Empty string means "use OAuth fallback chain" (scope → scp → scopes)
	if j.scopeClaimOrDefault() != "" {
		t.Errorf("expected default scope_claim='' (OAuth fallback chain), got %s", j.scopeClaimOrDefault())
	}
	if j.adminClaimOrDefault() != "platform_admin" {
		t.Errorf("expected default admin_claim=platform_admin, got %s", j.adminClaimOrDefault())
	}
}

func TestLoadConfig_APIKeyValid_YAML(t *testing.T) {
	path := filepath.Join("testdata", "apikey-valid.yaml")
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.APIKey == nil {
		t.Fatal("expected apikey config")
	}
	if len(c.APIKey.Agents) != 2 {
		t.Fatalf("expected 2 agents, got %d", len(c.APIKey.Agents))
	}
	magnus := c.APIKey.Agents["magnus"]
	if !magnus.Admin {
		t.Error("expected magnus admin=true")
	}
	if magnus.APIKey != "key-1" {
		t.Errorf("expected key-1, got %s", magnus.APIKey)
	}
	if magnus.Scopes["shared"] != PermReadWrite {
		t.Errorf("expected shared=read-write, got %s", magnus.Scopes["shared"])
	}
}

func TestLoadConfig_JWTValid_YAML(t *testing.T) {
	path := filepath.Join("testdata", "jwt-valid.yaml")
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.JWT == nil {
		t.Fatal("expected jwt config")
	}
	if c.JWT.JWKSUrl != "https://hydra.example.com/.well-known/jwks.json" {
		t.Errorf("unexpected jwks_url: %s", c.JWT.JWKSUrl)
	}
	if c.JWT.agentClaimOrDefault() != "sub" {
		t.Errorf("unexpected agent_claim: %s", c.JWT.agentClaimOrDefault())
	}
	if c.JWT.scopeClaimOrDefault() != "plat_scopes" {
		t.Errorf("unexpected scope_claim: %s", c.JWT.scopeClaimOrDefault())
	}
}

func TestLoadConfig_EnvVarSubstitution(t *testing.T) {
	t.Setenv("TEST_APIKEY", "my-key")
	content := `apikey:
  agents:
    magnus:
      apikey: "${TEST_APIKEY}"
      admin: true
      scopes:
        shared: "read-write"
`
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.yaml")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.APIKey == nil {
		t.Fatal("expected apikey config")
	}
	magnus := c.APIKey.Agents["magnus"]
	if magnus.APIKey != "my-key" {
		t.Errorf("expected apikey=my-key after env substitution, got %q", magnus.APIKey)
	}
}

func TestLoadConfig_EnvVarUnset_ReturnsError(t *testing.T) {
	// Ensure the env var is unset
	t.Setenv("TEST_APIKEY", "")
	content := `apikey:
  agents:
    magnus:
      apikey: "${TEST_APIKEY}"
`
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.yaml")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	_, err := LoadConfig(path)
	if err == nil {
		t.Fatal("expected error when env var is unset (empty apikey)")
	}
}

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	return path
}

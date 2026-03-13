package auth

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the top-level auth configuration.
// Exactly one of APIKey or JWT must be set.
type Config struct {
	APIKey *APIKeyConfig `json:"apikey,omitempty" yaml:"apikey,omitempty"`
	JWT    *JWTConfig    `json:"jwt,omitempty" yaml:"jwt,omitempty"`
}

// APIKeyConfig holds the static agent→key mapping with scope permissions.
// Hot-reloadable at runtime.
type APIKeyConfig struct {
	// Agents maps agent_id → agent config.
	// Both agent_id keys and APIKey values must be globally unique.
	// Uniqueness is enforced at startup (panic) and on reload (reject + log).
	Agents map[string]AgentConfig `json:"agents" yaml:"agents"`
}

// AgentConfig defines auth credentials and scope permissions for a single agent.
type AgentConfig struct {
	// APIKey is the Bearer token for this agent. Must be unique across all agents.
	APIKey string `json:"apikey" yaml:"apikey"`

	// Admin grants read-only access to private scopes of all agents.
	// Write to a foreign private scope is never allowed, even for admins.
	Admin bool `json:"admin,omitempty" yaml:"admin,omitempty"`

	// Scopes defines permissions for shared and global scopes.
	// Private scope is always implicit (own-agent read-write).
	// Valid values: "read-write", "read-only". Absent = no access.
	Scopes map[string]Permission `json:"scopes,omitempty" yaml:"scopes,omitempty"`
}

// ScopeMappingConfig maps internal permission roles to OAuth scope strings.
// Empty fields fall back to the default scope names (platform:private:read etc.).
type ScopeMappingConfig struct {
	PrivateRead  string `json:"private_read,omitempty" yaml:"private_read"`
	PrivateWrite string `json:"private_write,omitempty" yaml:"private_write"`
	SharedRead   string `json:"shared_read,omitempty" yaml:"shared_read"`
	SharedWrite  string `json:"shared_write,omitempty" yaml:"shared_write"`
	GlobalRead   string `json:"global_read,omitempty" yaml:"global_read"`
	GlobalWrite  string `json:"global_write,omitempty" yaml:"global_write"`
	Admin        string `json:"admin,omitempty" yaml:"admin"`
}

// withDefaults returns a copy with empty fields filled with the default scope names.
func (s ScopeMappingConfig) withDefaults() ScopeMappingConfig {
	if s.PrivateRead == "" {
		s.PrivateRead = "platform:private:read"
	}
	if s.PrivateWrite == "" {
		s.PrivateWrite = "platform:private:write"
	}
	if s.SharedRead == "" {
		s.SharedRead = "platform:shared:read"
	}
	if s.SharedWrite == "" {
		s.SharedWrite = "platform:shared:write"
	}
	if s.GlobalRead == "" {
		s.GlobalRead = "platform:global:read"
	}
	if s.GlobalWrite == "" {
		s.GlobalWrite = "platform:global:write"
	}
	if s.Admin == "" {
		s.Admin = "platform:admin"
	}
	return s
}

// JWTConfig holds configuration for JWT-based authentication.
// Identity and permissions are extracted from token claims.
// The issuer (e.g. Ory Hydra) is the sole authority — no per-agent server-side config needed.
type JWTConfig struct {
	// JWKSUrl is the endpoint to fetch the JSON Web Key Set for signature validation.
	// e.g. https://hydra.ory.svc.cluster.local/.well-known/jwks.json
	JWKSUrl string `json:"jwks_url" yaml:"jwks_url"`

	// Issuer is the expected JWT issuer (iss claim).
	Issuer string `json:"issuer" yaml:"issuer"`

	// Audience is the expected JWT audience (aud claim).
	Audience string `json:"audience" yaml:"audience"`

	// AgentClaim is the JWT claim containing the agent_id. Default: "sub".
	AgentClaim string `json:"agent_claim,omitempty" yaml:"agent_claim,omitempty"`

	// ScopeClaim is the JWT claim to use for OAuth scope extraction.
	// Expected formats: space-separated string (RFC 9068) or array of strings.
	// If empty (default), claims are tried in order: "scope" → "scp" → "scopes".
	// If set explicitly, only that claim is checked (no fallback).
	// Example values: "scope", "scp", "scopes"
	ScopeClaim string `json:"scope_claim,omitempty" yaml:"scope_claim,omitempty"`

	// AdminClaim is the JWT claim for admin flag. Default: "platform_admin".
	AdminClaim string `json:"admin_claim,omitempty" yaml:"admin_claim,omitempty"`

	// ScopeMapping allows customizing the OAuth scope strings used for each permission.
	// If a field is empty, the default scope name is used (e.g. "platform:private:read").
	// This is fully backward-compatible — omitting the section uses the defaults.
	ScopeMapping ScopeMappingConfig `json:"scope_mapping,omitempty" yaml:"scope_mapping"`
}

// agentClaimOrDefault returns AgentClaim with fallback to "sub".
func (j *JWTConfig) agentClaimOrDefault() string {
	if j.AgentClaim != "" {
		return j.AgentClaim
	}
	return "sub"
}

// scopeClaimOrDefault returns ScopeClaim, or empty string meaning "use OAuth fallback chain".
// Empty string causes extractScopes to try "scope" → "scp" → "scopes" in order.
func (j *JWTConfig) scopeClaimOrDefault() string {
	return j.ScopeClaim
}

// adminClaimOrDefault returns AdminClaim with fallback to "platform_admin".
func (j *JWTConfig) adminClaimOrDefault() string {
	if j.AdminClaim != "" {
		return j.AdminClaim
	}
	return "platform_admin"
}

// LoadConfig reads an auth config from a JSON or YAML file.
// Format is detected by file extension (.yaml, .yml = YAML; others = JSON).
// Environment variables in the format ${VAR} or $VAR are expanded before parsing.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read auth config %s: %w", path, err)
	}
	data = []byte(os.Expand(string(data), os.Getenv))
	var cfg Config
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".yaml" || ext == ".yml" {
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("parse auth config (yaml) %s: %w", path, err)
		}
	} else {
		if err := json.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("parse auth config (json) %s: %w", path, err)
		}
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid auth config %s: %w", path, err)
	}
	return &cfg, nil
}

// Validate checks the config for logical consistency.
// Returns an error describing the first problem found.
// On startup, callers should panic on error. On reload, callers should reject + log.
func (c *Config) Validate() error {
	if c.APIKey == nil && c.JWT == nil {
		return fmt.Errorf("at least one auth method (apikey or jwt) must be configured")
	}
	// Both methods can be configured simultaneously:
	// apikey for local agents, jwt for external. No conflict.
	if c.APIKey != nil {
		if err := c.APIKey.validate(); err != nil {
			return fmt.Errorf("apikey: %w", err)
		}
	}
	if c.JWT != nil {
		if err := c.JWT.validate(); err != nil {
			return fmt.Errorf("jwt: %w", err)
		}
	}
	return nil
}

func (a *APIKeyConfig) validate() error {
	if len(a.Agents) == 0 {
		return fmt.Errorf("agents map must not be empty")
	}

	seenKeys := make(map[string]string, len(a.Agents)) // apikey → agent_id (for uniqueness)
	for agentID, agent := range a.Agents {
		if agentID == "" {
			return fmt.Errorf("agent_id must not be empty")
		}
		if agent.APIKey == "" {
			return fmt.Errorf("agent %q: apikey must not be empty", agentID)
		}
		if existing, conflict := seenKeys[agent.APIKey]; conflict {
			return fmt.Errorf("agent %q: apikey is already used by agent %q — apikey values must be unique", agentID, existing)
		}
		seenKeys[agent.APIKey] = agentID

		for scope, perm := range agent.Scopes {
			if scope != "shared" && scope != "global" {
				return fmt.Errorf("agent %q: unknown scope %q (valid: shared, global)", agentID, scope)
			}
			if perm != PermReadWrite && perm != PermReadOnly {
				return fmt.Errorf("agent %q: invalid permission %q for scope %q (valid: read-write, read-only)", agentID, perm, scope)
			}
		}
	}
	return nil
}

func (j *JWTConfig) validate() error {
	if j.JWKSUrl == "" {
		return fmt.Errorf("jwks_url is required")
	}
	if j.Issuer == "" {
		return fmt.Errorf("issuer is required")
	}
	// Audience is optional — if empty, aud claim is not validated.
	return nil
}

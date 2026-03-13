package auth

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
)

// ApikeyAuthenticator implements Authenticator using a static Bearer-token → agent_id mapping.
// The mapping is loaded from APIKeyConfig and may be hot-reloaded at runtime.
// Key uniqueness is enforced: duplicate keys cause a panic at startup and a rejected reload.
// The authenticator is safe for concurrent use.
type ApikeyAuthenticator struct {
	mu    sync.RWMutex
	index map[string]resolvedAgent // apikey → resolved agent identity components
}

// resolvedAgent holds the pre-resolved data for a single agent from config.
type resolvedAgent struct {
	agentID string
	admin   bool
	scopes  map[string]Permission
}

// NewApikeyAuthenticator creates a new ApikeyAuthenticator from the given APIKeyConfig.
// Panics if the config contains duplicate API keys (startup invariant).
func NewApikeyAuthenticator(cfg *APIKeyConfig) *ApikeyAuthenticator {
	a := &ApikeyAuthenticator{}
	if err := a.load(cfg); err != nil {
		panic(fmt.Sprintf("auth: apikey startup validation failed: %v", err))
	}
	return a
}

// Reload updates the authenticator's key index from a new config.
// On duplicate keys, the reload is rejected and the existing config stays active.
// Safe to call concurrently with Authenticate.
func (a *ApikeyAuthenticator) Reload(cfg *APIKeyConfig) error {
	if err := a.load(cfg); err != nil {
		slog.Error("auth: apikey config reload rejected", "err", err)
		return err
	}
	slog.Info("auth: apikey config reloaded successfully")
	return nil
}

// load builds the key index from a config and atomically replaces the current index.
// Returns an error if duplicate API keys are detected.
func (a *ApikeyAuthenticator) load(cfg *APIKeyConfig) error {
	index := make(map[string]resolvedAgent, len(cfg.Agents))
	for agentID, agentCfg := range cfg.Agents {
		if _, exists := index[agentCfg.APIKey]; exists {
			return fmt.Errorf("duplicate apikey detected for agent %q — all apikey values must be unique", agentID)
		}
		// Copy scopes to avoid aliasing.
		scopes := make(map[string]Permission, len(agentCfg.Scopes))
		for k, v := range agentCfg.Scopes {
			scopes[k] = v
		}
		index[agentCfg.APIKey] = resolvedAgent{
			agentID: agentID,
			admin:   agentCfg.Admin,
			scopes:  scopes,
		}
	}

	a.mu.Lock()
	a.index = index
	a.mu.Unlock()
	return nil
}

// Authenticate parses the Authorization header and resolves the Bearer token to an AgentIdentity.
//
// Returns:
//   - AgentIdentity on success.
//   - ErrUnauthenticated if the Authorization header is absent or not a Bearer token.
//   - ErrUnauthorized if the token is present but unknown.
func (a *ApikeyAuthenticator) Authenticate(r *http.Request) (AgentIdentity, error) {
	token, err := extractBearerToken(r)
	if err != nil {
		return AgentIdentity{}, err
	}

	a.mu.RLock()
	agent, ok := a.index[token]
	a.mu.RUnlock()

	if !ok {
		return AgentIdentity{}, ErrUnauthorized
	}

	// Copy scopes to prevent caller mutations from affecting internal state.
	scopes := make(map[string]Permission, len(agent.scopes))
	for k, v := range agent.scopes {
		scopes[k] = v
	}
	return AgentIdentity{
		AgentID: agent.agentID,
		Admin:   agent.admin,
		Scopes:  scopes,
	}, nil
}

// extractBearerToken reads the Authorization header and extracts the Bearer token value.
// Returns ErrUnauthenticated if the header is missing or not in "Bearer <token>" format.
func extractBearerToken(r *http.Request) (string, error) {
	header := r.Header.Get("Authorization")
	if header == "" {
		return "", ErrUnauthenticated
	}
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return "", ErrUnauthenticated
	}
	token := strings.TrimPrefix(header, prefix)
	if token == "" {
		return "", ErrUnauthenticated
	}
	return token, nil
}

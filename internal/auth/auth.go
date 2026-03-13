// Package auth provides the method-agnostic authentication interface for platform-operator.
//
// Two auth methods are supported:
//   - apikey: static agent_id→key mapping, server is authority, hot-reloadable
//   - jwt:    Bearer JWT, issuer (Ory Hydra) is authority, claims carry permissions
//
// Identity and permissions always come from the auth layer — client-provided
// agent_id is never trusted.
package auth

import "net/http"

// Permission represents the access level for a memory scope.
type Permission string

const (
	PermReadWrite Permission = "read-write"
	PermReadOnly  Permission = "read-only"
	PermNone      Permission = "none"
)

// AgentIdentity is the resolved identity returned by a successful authentication.
type AgentIdentity struct {
	// AgentID is the resolved agent identifier (from key lookup or JWT claim).
	AgentID string

	// Admin grants read-only access to the private scope of all agents.
	// Write to a foreign private scope is never allowed, even for admins.
	Admin bool

	// Scopes holds the resolved permissions for shared and global scopes.
	// Private scope is always implicit (own-agent read-write) and not included here.
	Scopes map[string]Permission
}

// CanWrite reports whether this identity may write to the given scope.
// For "private": only the owning agent may write (enforced by store layer via AgentID).
// For other scopes: checks the Scopes map.
func (id AgentIdentity) CanWrite(scope string) bool {
	if scope == "private" {
		// If private is explicitly set (e.g. JWT scopes), respect it.
		if perm, ok := id.Scopes["private"]; ok {
			return perm == PermReadWrite
		}
		// API key default: own private scope is always writable.
		return true
	}
	return id.Scopes[scope] == PermReadWrite
}

// CanRead reports whether this identity may read the given scope.
// For "private" (own): always true.
// For "private" (foreign): only if Admin is true.
// For other scopes: checks the Scopes map.
func (id AgentIdentity) CanRead(scope, ownerAgentID string) bool {
	if scope == "private" {
		if id.AgentID == ownerAgentID {
			return true
		}
		return id.Admin
	}
	p := id.Scopes[scope]
	return p == PermReadWrite || p == PermReadOnly
}

// AllowedReadScopes returns the scopes this identity is allowed to read.
// Always includes "private" (own). Adds "shared"/"global" based on Scopes.
func (id AgentIdentity) AllowedReadScopes() []string {
	scopes := []string{"private"}
	if p := id.Scopes["shared"]; p == PermReadWrite || p == PermReadOnly {
		scopes = append(scopes, "shared")
	}
	if p := id.Scopes["global"]; p == PermReadWrite || p == PermReadOnly {
		scopes = append(scopes, "global")
	}
	return scopes
}

// Authenticator is the method-agnostic interface for auth methods.
// Implementations must be safe for concurrent use.
type Authenticator interface {
	// Authenticate parses and validates the request credentials.
	// Returns the resolved AgentIdentity on success.
	// Returns ErrUnauthenticated if no credentials are present.
	// Returns ErrUnauthorized if credentials are invalid or the agent is unknown.
	Authenticate(r *http.Request) (AgentIdentity, error)
}

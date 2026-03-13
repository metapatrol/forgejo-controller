package auth

import (
	"errors"
	"net/http"
)

// ChainAuthenticator tries multiple Authenticator implementations in order.
// It stops on the first success or on ErrUnauthorized (bad credentials).
// ErrUnauthenticated (no credentials recognized) causes the next method to be tried.
type ChainAuthenticator struct {
	methods []Authenticator
}

// NewChainAuthenticator creates a ChainAuthenticator from the given methods.
// At least one method must be provided.
func NewChainAuthenticator(methods ...Authenticator) *ChainAuthenticator {
	if len(methods) == 0 {
		panic("auth: ChainAuthenticator requires at least one method")
	}
	return &ChainAuthenticator{methods: methods}
}

// Authenticate tries each method in order, returning on first success or hard failure.
func (c *ChainAuthenticator) Authenticate(r *http.Request) (AgentIdentity, error) {
	for _, m := range c.methods {
		id, err := m.Authenticate(r)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, ErrUnauthenticated) {
			// ErrUnauthorized: invalid/expired/wrong-issuer credentials — stop chain.
			// ErrForbidden: valid trusted JWT but insufficient scopes — stop chain.
			// Both must NOT fall through; only ErrUnauthenticated triggers fallthrough.
			return AgentIdentity{}, err
		}
		// ErrUnauthenticated — token not recognized by this method, try next
	}
	return AgentIdentity{}, ErrUnauthenticated
}

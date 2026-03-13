package auth

import "errors"

// ErrUnauthenticated is returned when no credentials are present in the request.
var ErrUnauthenticated = errors.New("unauthenticated")

// ErrUnauthorized is returned when credentials are present but invalid,
// or the resolved agent is not permitted.
var ErrUnauthorized = errors.New("unauthorized")

// ErrForbidden is returned when a JWT is valid and trusted but lacks the required scopes.
// Unlike ErrUnauthenticated, this stops the authenticator chain — the token is trusted
// but deliberately grants insufficient access.
var ErrForbidden = errors.New("forbidden")

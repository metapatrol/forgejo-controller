// Personal Access Token management for individual Forgejo users.
//
// Forgejo's PAT API (POST/DELETE /api/v1/users/{user}/tokens) only accepts
// Basic Auth as the target user — there is no admin sudo for this endpoint.
// All operations in this file therefore build a one-shot HTTP client that
// authenticates as the user, using a caller-provided password.
//
// The standard *GiteaClient (admin token / admin basic-auth) cannot be reused.
package forgejo

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const userPATsPathFmt = "/api/v1/users/%s/tokens"

// createPATRequest is the body for POST /api/v1/users/{user}/tokens.
type createPATRequest struct {
	Name   string   `json:"name"`
	Scopes []string `json:"scopes,omitempty"`
}

// createPATResponse is the body returned by POST /api/v1/users/{user}/tokens.
// The "sha1" field is the actual token value and is only returned on creation.
type createPATResponse struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	SHA1   string   `json:"sha1"`
	Scopes []string `json:"scopes"`
}

// listPATResponse is the body returned by GET /api/v1/users/{user}/tokens.
type listPATResponse struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
}

// CreateUserPAT issues a Personal Access Token for the named user. See the
// Client interface for the contract; the implementation authenticates as the
// user via Basic Auth.
func (g *GiteaClient) CreateUserPAT(ctx context.Context, username, password, tokenName string, scopes []string) (string, int64, error) {
	body, err := json.Marshal(createPATRequest{Name: tokenName, Scopes: scopes})
	if err != nil {
		return "", 0, fmt.Errorf("forgejo: marshal CreateUserPAT body: %w", err)
	}
	resp, err := g.doUserRequest(ctx, http.MethodPost, fmt.Sprintf(userPATsPathFmt, username), username, password, bytes.NewReader(body))
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(resp.Body)
		return "", 0, fmt.Errorf("forgejo: POST tokens for %q returned %d: %s", username, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out createPATResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", 0, fmt.Errorf("forgejo: decode CreateUserPAT response: %w", err)
	}
	return out.SHA1, out.ID, nil
}

// RevokeUserPAT deletes a PAT by ID. Returns nil on 404 (already gone) or 204.
func (g *GiteaClient) RevokeUserPAT(ctx context.Context, username, password string, id int64) error {
	url := fmt.Sprintf(userPATsPathFmt+"/%d", username, id)
	resp, err := g.doUserRequest(ctx, http.MethodDelete, url, username, password, nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK, http.StatusNotFound:
		return nil
	default:
		raw, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("forgejo: DELETE token %d for %q returned %d: %s", id, username, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
}

// ListUserPATs returns all PATs for the named user.
func (g *GiteaClient) ListUserPATs(ctx context.Context, username, password string) ([]UserPAT, error) {
	resp, err := g.doUserRequest(ctx, http.MethodGet, fmt.Sprintf(userPATsPathFmt, username), username, password, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("forgejo: GET tokens for %q returned %d: %s", username, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var raw []listPATResponse
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, fmt.Errorf("forgejo: decode ListUserPATs response: %w", err)
	}
	out := make([]UserPAT, len(raw))
	for i, t := range raw {
		out[i] = UserPAT(t)
	}
	return out, nil
}

// doUserRequest builds an HTTP request authenticated as a specific Forgejo
// user (Basic Auth) and executes it against the same base URL the adapter was
// configured with. We reuse the underlying client's URL/TLS posture but
// deliberately do NOT reuse its admin authentication.
func (g *GiteaClient) doUserRequest(ctx context.Context, method, path, username, password string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, g.baseURL+path, body)
	if err != nil {
		return nil, fmt.Errorf("forgejo: build %s %s: %w", method, path, err)
	}
	req.SetBasicAuth(username, password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	return g.rawHTTPClient().Do(req)
}

// rawHTTPClient returns an http.Client mirroring the adapter's TLS config so
// that hand-rolled requests behave consistently with the SDK's requests (e.g.
// self-signed CAs). Carries the same per-request timeout as the SDK client so a
// hung Forgejo backend can't stall a reconcile.
func (g *GiteaClient) rawHTTPClient() *http.Client {
	c := &http.Client{Timeout: adapterHTTPTimeout}
	if g.insecure {
		c.Transport = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // internal CA
		}
	}
	// Measured like the SDK's client. These are the token endpoints, so they
	// are also the calls where a 401 means the stored password is wrong — the
	// one thing forgejo_controller_auth_errors_total exists to show.
	c.Transport = &meteredTransport{base: c.Transport, host: hostOf(g.baseURL)}
	return c
}

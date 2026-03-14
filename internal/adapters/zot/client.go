// Package zot provides an HTTP adapter for the Zot OCI registry management API.
package zot

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	// ExpirationDate is a quasi-unlimited expiration date for created API keys.
	ExpirationDate = "2100-01-01T00:00:00Z"

	apiKeyPath = "/zot/auth/apikey"
)

// Interface defines the Zot registry operations used by controllers.
type Interface interface {
	// CreateAPIKey creates a new API key with the given label.
	// Returns the raw API key value and its UUID.
	CreateAPIKey(ctx context.Context, label string) (apiKey, keyID string, err error)

	// ListAPIKeys returns all API keys for the authenticated admin user.
	ListAPIKeys(ctx context.Context) ([]APIKey, error)

	// RevokeAPIKey revokes (deletes) an API key by its UUID.
	RevokeAPIKey(ctx context.Context, keyID string) error
}

// compile-time interface check
var _ Interface = (*Client)(nil)

// Client is the Zot registry HTTP client.
type Client struct {
	baseURL    string
	adminToken string
	http       *http.Client
}

// New creates a new Zot adapter client.
// baseURL is the registry base URL (e.g. https://registry.example.com).
// adminToken is the admin API key used to authenticate all requests.
// insecure disables TLS certificate verification (for internal CAs).
func New(baseURL, adminToken string, insecure bool) *Client {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: insecure}, //nolint:gosec // internal CA
	}
	return &Client{
		baseURL:    baseURL,
		adminToken: adminToken,
		http:       &http.Client{Transport: transport, Timeout: 30 * time.Second},
	}
}

// CreateAPIKeyRequest is the request body for POST /zot/auth/apikey.
type CreateAPIKeyRequest struct {
	Label          string   `json:"label"`
	ExpirationDate string   `json:"expirationDate,omitempty"`
	Scopes         []string `json:"scopes,omitempty"`
}

// CreateAPIKeyResponse is the response body from POST /zot/auth/apikey.
type CreateAPIKeyResponse struct {
	APIKey         string `json:"apiKey"`
	UUID           string `json:"uuid"`
	Label          string `json:"label"`
	CreatedAt      string `json:"createdAt,omitempty"`
	ExpirationDate string `json:"expirationDate,omitempty"`
}

// APIKey represents an existing API key entry returned by GET /zot/auth/apikey.
type APIKey struct {
	UUID           string `json:"uuid"`
	Label          string `json:"label"`
	CreatedAt      string `json:"createdAt,omitempty"`
	ExpirationDate string `json:"expirationDate,omitempty"`
	IsExpired      bool   `json:"isExpired,omitempty"`
	IsAdmin        bool   `json:"isAdmin,omitempty"`
}

// listAPIKeysResponse is the envelope returned by GET /zot/auth/apikey.
type listAPIKeysResponse struct {
	APIKeys []APIKey `json:"APIKeys"`
}

// CreateAPIKey creates a new admin-scoped API key with the given label.
// The label should follow the format "platform-operator:<username>" to identify
// which PlatformUser the key belongs to.
// Returns the raw API key value (only available at creation time) and the key UUID.
func (c *Client) CreateAPIKey(ctx context.Context, label string) (apiKey, keyID string, err error) {
	reqBody := CreateAPIKeyRequest{
		Label:          label,
		ExpirationDate: ExpirationDate,
	}
	body, err := json.Marshal(reqBody)
	if err != nil {
		return "", "", fmt.Errorf("zot: marshaling CreateAPIKey request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+apiKeyPath, bytes.NewReader(body))
	if err != nil {
		return "", "", fmt.Errorf("zot: building CreateAPIKey request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-KEY", c.adminToken)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("zot: POST /zot/auth/apikey: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		return "", "", fmt.Errorf("zot: POST /zot/auth/apikey returned %d: %s", resp.StatusCode, string(b))
	}

	var result CreateAPIKeyResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", "", fmt.Errorf("zot: decoding CreateAPIKey response: %w", err)
	}

	return result.APIKey, result.UUID, nil
}

// ListAPIKeys returns all API keys associated with the authenticated admin user.
func (c *Client) ListAPIKeys(ctx context.Context) ([]APIKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+apiKeyPath, nil)
	if err != nil {
		return nil, fmt.Errorf("zot: building ListAPIKeys request: %w", err)
	}
	req.Header.Set("X-API-KEY", c.adminToken)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("zot: GET /zot/auth/apikey: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("zot: GET /zot/auth/apikey returned %d: %s", resp.StatusCode, string(b))
	}

	var result listAPIKeysResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("zot: decoding ListAPIKeys response: %w", err)
	}

	return result.APIKeys, nil
}

// RevokeAPIKey revokes an API key by its UUID.
// This is idempotent: if the key doesn't exist, Zot returns 200/404.
func (c *Client) RevokeAPIKey(ctx context.Context, keyID string) error {
	url := fmt.Sprintf("%s%s?id=%s", c.baseURL, apiKeyPath, keyID)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
	if err != nil {
		return fmt.Errorf("zot: building RevokeAPIKey request: %w", err)
	}
	req.Header.Set("X-API-KEY", c.adminToken)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("zot: DELETE /zot/auth/apikey: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent, http.StatusNotFound:
		// All treated as success (idempotent)
		return nil
	default:
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("zot: DELETE /zot/auth/apikey returned %d: %s", resp.StatusCode, string(b))
	}
}

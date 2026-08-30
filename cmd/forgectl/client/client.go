// Package client provides an HTTP client for the forge-operator API.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	api "forgejo.metapatrol.local/platform/forge-operator/api"
)

// Client is an HTTP client for the forge-operator API.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client

	// authToken is the Bearer token injected into every request when non-empty.
	authToken string

	// OnUnauthorized is called when the server returns HTTP 401.
	// It should return a fresh Bearer token. When set, the failing request
	// is retried exactly once with the new token. If it returns an error
	// or the retry also yields 401, the request fails.
	OnUnauthorized func() (string, error)
}

// NewClient creates a new Client with the given base URL.
func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL:    baseURL,
		HTTPClient: &http.Client{},
	}
}

// SetAuthToken stores a Bearer token that is injected into every HTTP request.
func (c *Client) SetAuthToken(token string) {
	c.authToken = token
}

// doGet performs a GET request to path and decodes the JSON response into dest.
func (c *Client) doGet(ctx context.Context, path string, dest interface{}) error {
	return c.doGetWithToken(ctx, path, dest, c.authToken, false)
}

// doGetWithToken executes a single GET, injecting token as Bearer auth.
// If the server returns 401 and retried == false, OnUnauthorized is invoked
// to obtain a fresh token and the request is retried once.
func (c *Client) doGetWithToken(ctx context.Context, path string, dest interface{}, token string, retried bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("performing request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	// Handle 401: refresh token and retry once when OAuth is configured.
	if resp.StatusCode == http.StatusUnauthorized && !retried && c.OnUnauthorized != nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		newToken, refreshErr := c.OnUnauthorized()
		if refreshErr != nil {
			return fmt.Errorf("token refresh on 401: %w", refreshErr)
		}
		c.authToken = newToken
		return c.doGetWithToken(ctx, path, dest, newToken, true)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	if err := json.Unmarshal(body, dest); err != nil {
		return fmt.Errorf("decoding response: %w", err)
	}
	return nil
}

// listPath builds a paginated path with an optional cursor query param.
func listPath(base, cursor string) string {
	if cursor == "" {
		return base
	}
	return base + "?cursor=" + url.QueryEscape(cursor)
}

// ListForgejos returns all Forgejo resources, following pagination.
func (c *Client) ListForgejos(ctx context.Context) ([]api.Forgejo, error) {
	var all []api.Forgejo
	cursor := ""
	for {
		var page api.ForgejoList
		if err := c.doGet(ctx, listPath("/api/v1/forgejos", cursor), &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if page.Meta.NextCursor == nil || *page.Meta.NextCursor == "" {
			break
		}
		cursor = *page.Meta.NextCursor
	}
	return all, nil
}

// ListOrganizations returns all Organization resources, following pagination.
func (c *Client) ListOrganizations(ctx context.Context) ([]api.Organization, error) {
	var all []api.Organization
	cursor := ""
	for {
		var page api.OrganizationList
		if err := c.doGet(ctx, listPath("/api/v1/organizations", cursor), &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if page.Meta.NextCursor == nil || *page.Meta.NextCursor == "" {
			break
		}
		cursor = *page.Meta.NextCursor
	}
	return all, nil
}

// ListTeams returns all Team resources, following pagination.
func (c *Client) ListTeams(ctx context.Context) ([]api.Team, error) {
	var all []api.Team
	cursor := ""
	for {
		var page api.TeamList
		if err := c.doGet(ctx, listPath("/api/v1/teams", cursor), &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if page.Meta.NextCursor == nil || *page.Meta.NextCursor == "" {
			break
		}
		cursor = *page.Meta.NextCursor
	}
	return all, nil
}

// ListForgeRepositories returns all Repository resources, following pagination.
func (c *Client) ListForgeRepositories(ctx context.Context) ([]api.Repository, error) {
	var all []api.Repository
	cursor := ""
	for {
		var page api.RepositoryList
		if err := c.doGet(ctx, listPath("/api/v1/repositories", cursor), &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if page.Meta.NextCursor == nil || *page.Meta.NextCursor == "" {
			break
		}
		cursor = *page.Meta.NextCursor
	}
	return all, nil
}

// ListUsers returns all User resources, following pagination.
func (c *Client) ListUsers(ctx context.Context) ([]api.User, error) {
	var all []api.User
	cursor := ""
	for {
		var page api.UserList
		if err := c.doGet(ctx, listPath("/api/v1/users", cursor), &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if page.Meta.NextCursor == nil || *page.Meta.NextCursor == "" {
			break
		}
		cursor = *page.Meta.NextCursor
	}
	return all, nil
}

// GetUser returns a single User resource by name.
func (c *Client) GetUser(ctx context.Context, name string) (*api.User, error) {
	var r api.User
	if err := c.doGet(ctx, "/api/v1/users/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// ListMemberships returns all Membership resources, following pagination.
func (c *Client) ListMemberships(ctx context.Context) ([]api.Membership, error) {
	var all []api.Membership
	cursor := ""
	for {
		var page api.MembershipList
		if err := c.doGet(ctx, listPath("/api/v1/memberships", cursor), &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if page.Meta.NextCursor == nil || *page.Meta.NextCursor == "" {
			break
		}
		cursor = *page.Meta.NextCursor
	}
	return all, nil
}

// GetForgejo returns a single Forgejo resource by name.
func (c *Client) GetForgejo(ctx context.Context, name string) (*api.Forgejo, error) {
	var p api.Forgejo
	if err := c.doGet(ctx, "/api/v1/forgejos/"+url.PathEscape(name), &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// GetOrganization returns a single Organization resource by name.
func (c *Client) GetOrganization(ctx context.Context, name string) (*api.Organization, error) {
	var r api.Organization
	if err := c.doGet(ctx, "/api/v1/organizations/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetTeam returns a single Team resource by name.
func (c *Client) GetTeam(ctx context.Context, name string) (*api.Team, error) {
	var r api.Team
	if err := c.doGet(ctx, "/api/v1/teams/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetRepository returns a single Repository resource by name.
func (c *Client) GetRepository(ctx context.Context, name string) (*api.Repository, error) {
	var r api.Repository
	if err := c.doGet(ctx, "/api/v1/repositories/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetMembership returns a single Membership resource by name.
func (c *Client) GetMembership(ctx context.Context, name string) (*api.Membership, error) {
	var r api.Membership
	if err := c.doGet(ctx, "/api/v1/memberships/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Package client provides an HTTP client for the platform-operator API.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	api "forgejo.metapatrol.local/platform/platform-operator/api"
)

// Client is an HTTP client for the platform-operator API.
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

// ListPlatforms returns all Platform resources, following pagination.
func (c *Client) ListPlatforms(ctx context.Context) ([]api.Platform, error) {
	var all []api.Platform
	cursor := ""
	for {
		var page api.PlatformList
		if err := c.doGet(ctx, listPath("/api/v1/platforms", cursor), &page); err != nil {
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

// ListForgeOrganizations returns all ForgeOrganization resources, following pagination.
func (c *Client) ListForgeOrganizations(ctx context.Context) ([]api.ForgeOrganization, error) {
	var all []api.ForgeOrganization
	cursor := ""
	for {
		var page api.ForgeOrganizationList
		if err := c.doGet(ctx, listPath("/api/v1/forgeorganizations", cursor), &page); err != nil {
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

// ListForgeTeams returns all ForgeTeam resources, following pagination.
func (c *Client) ListForgeTeams(ctx context.Context) ([]api.ForgeTeam, error) {
	var all []api.ForgeTeam
	cursor := ""
	for {
		var page api.ForgeTeamList
		if err := c.doGet(ctx, listPath("/api/v1/forgeteams", cursor), &page); err != nil {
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

// ListForgeRepositories returns all ForgeRepository resources, following pagination.
func (c *Client) ListForgeRepositories(ctx context.Context) ([]api.ForgeRepository, error) {
	var all []api.ForgeRepository
	cursor := ""
	for {
		var page api.ForgeRepositoryList
		if err := c.doGet(ctx, listPath("/api/v1/forgerepositories", cursor), &page); err != nil {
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

// ListPlatformUsers returns all PlatformUser resources, following pagination.
func (c *Client) ListPlatformUsers(ctx context.Context) ([]api.PlatformUser, error) {
	var all []api.PlatformUser
	cursor := ""
	for {
		var page api.PlatformUserList
		if err := c.doGet(ctx, listPath("/api/v1/platformusers", cursor), &page); err != nil {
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

// GetPlatformUser returns a single PlatformUser resource by name.
func (c *Client) GetPlatformUser(ctx context.Context, name string) (*api.PlatformUser, error) {
	var r api.PlatformUser
	if err := c.doGet(ctx, "/api/v1/platformusers/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// ListTeamMembers returns all TeamMember resources, following pagination.
func (c *Client) ListTeamMembers(ctx context.Context) ([]api.TeamMember, error) {
	var all []api.TeamMember
	cursor := ""
	for {
		var page api.TeamMemberList
		if err := c.doGet(ctx, listPath("/api/v1/teammembers", cursor), &page); err != nil {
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

// ListCIOrgSecrets returns all CIOrganizationSecret resources, following pagination.
func (c *Client) ListCIOrgSecrets(ctx context.Context) ([]api.CIOrganizationSecret, error) {
	var all []api.CIOrganizationSecret
	cursor := ""
	for {
		var page api.CIOrganizationSecretList
		if err := c.doGet(ctx, listPath("/api/v1/ciorganizationsecrets", cursor), &page); err != nil {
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

// GetPlatform returns a single Platform resource by name.
func (c *Client) GetPlatform(ctx context.Context, name string) (*api.Platform, error) {
	var p api.Platform
	if err := c.doGet(ctx, "/api/v1/platforms/"+url.PathEscape(name), &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// GetForgeOrganization returns a single ForgeOrganization resource by name.
func (c *Client) GetForgeOrganization(ctx context.Context, name string) (*api.ForgeOrganization, error) {
	var r api.ForgeOrganization
	if err := c.doGet(ctx, "/api/v1/forgeorganizations/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetForgeTeam returns a single ForgeTeam resource by name.
func (c *Client) GetForgeTeam(ctx context.Context, name string) (*api.ForgeTeam, error) {
	var r api.ForgeTeam
	if err := c.doGet(ctx, "/api/v1/forgeteams/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetForgeRepository returns a single ForgeRepository resource by name.
func (c *Client) GetForgeRepository(ctx context.Context, name string) (*api.ForgeRepository, error) {
	var r api.ForgeRepository
	if err := c.doGet(ctx, "/api/v1/forgerepositories/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetTeamMember returns a single TeamMember resource by name.
func (c *Client) GetTeamMember(ctx context.Context, name string) (*api.TeamMember, error) {
	var r api.TeamMember
	if err := c.doGet(ctx, "/api/v1/teammembers/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetCIOrgSecret returns a single CIOrganizationSecret resource by name.
func (c *Client) GetCIOrgSecret(ctx context.Context, name string) (*api.CIOrganizationSecret, error) {
	var r api.CIOrganizationSecret
	if err := c.doGet(ctx, "/api/v1/ciorganizationsecrets/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetCIRepoSecret returns a single CIRepositorySecret resource by name.
func (c *Client) GetCIRepoSecret(ctx context.Context, name string) (*api.CIRepositorySecret, error) {
	var r api.CIRepositorySecret
	if err := c.doGet(ctx, "/api/v1/cirepositorysecrets/"+url.PathEscape(name), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// ListCIRepoSecrets returns all CIRepositorySecret resources, following pagination.
func (c *Client) ListCIRepoSecrets(ctx context.Context) ([]api.CIRepositorySecret, error) {
	var all []api.CIRepositorySecret
	cursor := ""
	for {
		var page api.CIRepositorySecretList
		if err := c.doGet(ctx, listPath("/api/v1/cirepositorysecrets", cursor), &page); err != nil {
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

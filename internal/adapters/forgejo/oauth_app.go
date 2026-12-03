// OAuth2 application management — the client registrations that let other
// services use Forgejo as an OAuth2/OIDC provider.
//
// Forgejo exposes these only under /user/applications/oauth2, so an application
// always belongs to an account; there is no instance-wide endpoint (the global
// applications in the admin UI carry uid 0 and the API neither lists nor creates
// them). The endpoints do honour the Sudo header, so the controller reaches any
// user's applications with its own admin credentials — unlike the per-user PAT
// endpoints, which require Basic Auth as the target user. An empty owner acts on
// the controller's own account.
//
// The client secret is returned exactly once per write: the create and update
// responses carry it, reads leave it empty. Updating an application always
// regenerates it — Forgejo documents the PATCH as "this includes regenerating
// the client secret" — so callers must treat every UpdateOAuthApp as a rotation.
package forgejo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	oauthAppsPath = "/api/v1/user/applications/oauth2"

	// oauthAppPageSize is the page size used when scanning for an application by
	// name. A single page covers any realistic number of managed applications.
	oauthAppPageSize = 50
)

// OAuthApp is a Forgejo OAuth2 application.
type OAuthApp struct {
	// ID is the numeric application ID used for updates and deletion.
	ID int64
	// Name is the application name shown in Forgejo.
	Name string
	// ClientID is the public OAuth2 client identifier.
	ClientID string
	// ClientSecret is only populated by CreateOAuthApp and UpdateOAuthApp.
	// Reads always leave it empty — Forgejo does not hand the secret out twice.
	ClientSecret string
	// RedirectURIs are the registered OAuth2 callback URLs.
	RedirectURIs []string
	// ConfidentialClient reports whether Forgejo enforces the client secret.
	ConfidentialClient bool
}

// OAuthAppSpec is the desired state of an OAuth2 application.
type OAuthAppSpec struct {
	Name               string
	RedirectURIs       []string
	ConfidentialClient bool
}

// oauthAppPayload is the wire format of both the request and the response.
type oauthAppPayload struct {
	ID                 int64    `json:"id,omitempty"`
	Name               string   `json:"name"`
	ClientID           string   `json:"client_id,omitempty"`
	ClientSecret       string   `json:"client_secret,omitempty"`
	RedirectURIs       []string `json:"redirect_uris"`
	ConfidentialClient bool     `json:"confidential_client"`
}

// FindOAuthApp returns the application with the given name owned by the given
// account, or nil if there is none. Forgejo permits duplicate names; the first
// match wins. Applications owned by anyone else are invisible here — that is the
// same uid filter that hides the admin UI's global applications.
func (g *GiteaClient) FindOAuthApp(ctx context.Context, owner, name string) (*OAuthApp, error) {
	for page := 1; ; page++ {
		path := fmt.Sprintf("%s?page=%d&limit=%d", oauthAppsPath, page, oauthAppPageSize)
		resp, err := g.doAdminRequest(ctx, http.MethodGet, path, owner, nil)
		if err != nil {
			return nil, fmt.Errorf("forgejo: listing oauth2 applications%s: %w", ownerSuffix(owner), err)
		}
		apps, err := decodeOAuthApps(resp, owner)
		if err != nil {
			return nil, err
		}
		for _, app := range apps {
			if app.Name == name {
				out := app.toOAuthApp()
				return &out, nil
			}
		}
		if len(apps) < oauthAppPageSize {
			return nil, nil
		}
	}
}

// GetOAuthApp returns the application with the given ID, or nil if it no longer
// exists or belongs to a different account.
func (g *GiteaClient) GetOAuthApp(ctx context.Context, owner string, id int64) (*OAuthApp, error) {
	resp, err := g.doAdminRequest(ctx, http.MethodGet, fmt.Sprintf("%s/%d", oauthAppsPath, id), owner, nil)
	if err != nil {
		return nil, fmt.Errorf("forgejo: getting oauth2 application %d%s: %w", id, ownerSuffix(owner), err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		var payload oauthAppPayload
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			return nil, fmt.Errorf("forgejo: decoding oauth2 application %d: %w", id, err)
		}
		out := payload.toOAuthApp()
		return &out, nil
	case http.StatusNotFound, http.StatusForbidden:
		return nil, nil
	default:
		return nil, oauthAppError(resp, "GET", fmt.Sprintf("application %d", id), owner)
	}
}

// CreateOAuthApp registers a new OAuth2 application under the given account. The
// returned ClientSecret is the only copy Forgejo ever hands out.
func (g *GiteaClient) CreateOAuthApp(ctx context.Context, owner string, spec OAuthAppSpec) (OAuthApp, error) {
	body, err := json.Marshal(payloadFor(spec))
	if err != nil {
		return OAuthApp{}, fmt.Errorf("forgejo: marshal CreateOAuthApp body: %w", err)
	}
	resp, err := g.doAdminRequest(ctx, http.MethodPost, oauthAppsPath, owner, bytes.NewReader(body))
	if err != nil {
		return OAuthApp{}, fmt.Errorf("forgejo: creating oauth2 application %q%s: %w", spec.Name, ownerSuffix(owner), err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return OAuthApp{}, oauthAppError(resp, "POST", fmt.Sprintf("application %q", spec.Name), owner)
	}
	var payload oauthAppPayload
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return OAuthApp{}, fmt.Errorf("forgejo: decoding created oauth2 application: %w", err)
	}
	return payload.toOAuthApp(), nil
}

// UpdateOAuthApp rewrites an application's registration. Forgejo regenerates the
// client secret as part of the update and returns the new value, invalidating
// the previous one — call this only when the registration actually needs to
// change, or when the stored secret has been lost.
func (g *GiteaClient) UpdateOAuthApp(ctx context.Context, owner string, id int64, spec OAuthAppSpec) (OAuthApp, error) {
	body, err := json.Marshal(payloadFor(spec))
	if err != nil {
		return OAuthApp{}, fmt.Errorf("forgejo: marshal UpdateOAuthApp body: %w", err)
	}
	resp, err := g.doAdminRequest(ctx, http.MethodPatch, fmt.Sprintf("%s/%d", oauthAppsPath, id), owner, bytes.NewReader(body))
	if err != nil {
		return OAuthApp{}, fmt.Errorf("forgejo: updating oauth2 application %d%s: %w", id, ownerSuffix(owner), err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return OAuthApp{}, oauthAppError(resp, "PATCH", fmt.Sprintf("application %d", id), owner)
	}
	var payload oauthAppPayload
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return OAuthApp{}, fmt.Errorf("forgejo: decoding updated oauth2 application %d: %w", id, err)
	}
	return payload.toOAuthApp(), nil
}

// DeleteOAuthApp removes an application. Idempotent: an application that is
// already gone — or that the account cannot see — is not an error.
func (g *GiteaClient) DeleteOAuthApp(ctx context.Context, owner string, id int64) error {
	resp, err := g.doAdminRequest(ctx, http.MethodDelete, fmt.Sprintf("%s/%d", oauthAppsPath, id), owner, nil)
	if err != nil {
		return fmt.Errorf("forgejo: deleting oauth2 application %d%s: %w", id, ownerSuffix(owner), err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK, http.StatusNotFound:
		return nil
	default:
		return oauthAppError(resp, "DELETE", fmt.Sprintf("application %d", id), owner)
	}
}

func payloadFor(spec OAuthAppSpec) oauthAppPayload {
	return oauthAppPayload{
		Name:               spec.Name,
		RedirectURIs:       spec.RedirectURIs,
		ConfidentialClient: spec.ConfidentialClient,
	}
}

// toOAuthApp converts the wire payload to the adapter type. The two differ only
// in their tags, so the conversion is field-for-field — keep them in step.
func (p oauthAppPayload) toOAuthApp() OAuthApp {
	return OAuthApp(p)
}

func decodeOAuthApps(resp *http.Response, owner string) ([]oauthAppPayload, error) {
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, oauthAppError(resp, "GET", "application list", owner)
	}
	var apps []oauthAppPayload
	if err := json.NewDecoder(resp.Body).Decode(&apps); err != nil {
		return nil, fmt.Errorf("forgejo: decoding oauth2 application list: %w", err)
	}
	return apps, nil
}

func oauthAppError(resp *http.Response, method, what, owner string) error {
	raw, _ := io.ReadAll(resp.Body)
	return fmt.Errorf("forgejo: %s oauth2 %s%s returned %d: %s",
		method, what, ownerSuffix(owner), resp.StatusCode, strings.TrimSpace(string(raw)))
}

// ownerSuffix renders the acting account for error messages.
func ownerSuffix(owner string) string {
	if owner == "" {
		return ""
	}
	return fmt.Sprintf(" as %q", owner)
}

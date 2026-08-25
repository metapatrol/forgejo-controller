// OAuth2 application management — the client registrations that let other
// services use Forgejo as an OAuth2/OIDC provider.
//
// Forgejo exposes these only under /user/applications/oauth2, so an application
// always belongs to the account the request authenticates as. The operator uses
// its own admin credentials, which means every managed application is owned by
// the admin account from Platform.spec.forgejo. Both authentication modes the
// adapter supports (admin token and admin Basic Auth) are accepted here, unlike
// the per-user PAT endpoints.
//
// The client secret is returned exactly once per write: the create and update
// responses carry it, reads leave it empty. Updating an application always
// regenerates it — Forgejo documents the PATCH as "this includes regenerating
// the client secret" — so callers must treat every UpdateOAuthApp as a rotation.
package forgejo

import (
	"context"
	"fmt"
	"net/http"

	gitea "code.gitea.io/sdk/gitea"
)

// oauthAppPageSize is the page size used when scanning for an application by
// name. Forgejo caps the page size well above this; a single page covers any
// realistic number of platform-managed applications.
const oauthAppPageSize = 50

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

// FindOAuthApp returns the application with the given name, or nil if the
// account owns no application by that name. Forgejo permits duplicate names; the
// first match wins.
func (g *GiteaClient) FindOAuthApp(_ context.Context, name string) (*OAuthApp, error) {
	for page := 1; ; page++ {
		apps, _, err := g.inner.ListOauth2(gitea.ListOauth2Option{
			ListOptions: gitea.ListOptions{Page: page, PageSize: oauthAppPageSize},
		})
		if err != nil {
			return nil, fmt.Errorf("listing oauth2 applications: %w", err)
		}
		for _, app := range apps {
			if app.Name == name {
				return toOAuthApp(app), nil
			}
		}
		if len(apps) < oauthAppPageSize {
			return nil, nil
		}
	}
}

// GetOAuthApp returns the application with the given ID, or nil if it no longer
// exists (deleted in the web UI, or owned by a different account).
func (g *GiteaClient) GetOAuthApp(_ context.Context, id int64) (*OAuthApp, error) {
	app, resp, err := g.inner.GetOauth2(id)
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden) {
			return nil, nil
		}
		return nil, fmt.Errorf("getting oauth2 application %d: %w", id, err)
	}
	return toOAuthApp(app), nil
}

// CreateOAuthApp registers a new OAuth2 application. The returned ClientSecret
// is the only copy Forgejo ever hands out.
func (g *GiteaClient) CreateOAuthApp(_ context.Context, spec OAuthAppSpec) (OAuthApp, error) {
	app, _, err := g.inner.CreateOauth2(gitea.CreateOauth2Option{
		Name:               spec.Name,
		RedirectURIs:       spec.RedirectURIs,
		ConfidentialClient: spec.ConfidentialClient,
	})
	if err != nil {
		return OAuthApp{}, fmt.Errorf("creating oauth2 application %q: %w", spec.Name, err)
	}
	return *toOAuthApp(app), nil
}

// UpdateOAuthApp rewrites an application's registration. Forgejo regenerates the
// client secret as part of the update and returns the new value, invalidating
// the previous one — call this only when the registration actually needs to
// change, or when the stored secret has been lost.
func (g *GiteaClient) UpdateOAuthApp(_ context.Context, id int64, spec OAuthAppSpec) (OAuthApp, error) {
	app, _, err := g.inner.UpdateOauth2(id, gitea.CreateOauth2Option{
		Name:               spec.Name,
		RedirectURIs:       spec.RedirectURIs,
		ConfidentialClient: spec.ConfidentialClient,
	})
	if err != nil {
		return OAuthApp{}, fmt.Errorf("updating oauth2 application %d: %w", id, err)
	}
	return *toOAuthApp(app), nil
}

// DeleteOAuthApp removes an application. Idempotent: an application that is
// already gone is not an error.
func (g *GiteaClient) DeleteOAuthApp(_ context.Context, id int64) error {
	resp, err := g.inner.DeleteOauth2(id)
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return nil
		}
		return fmt.Errorf("deleting oauth2 application %d: %w", id, err)
	}
	return nil
}

func toOAuthApp(app *gitea.Oauth2) *OAuthApp {
	return &OAuthApp{
		ID:                 app.ID,
		Name:               app.Name,
		ClientID:           app.ClientID,
		ClientSecret:       app.ClientSecret,
		RedirectURIs:       app.RedirectURIs,
		ConfidentialClient: app.ConfidentialClient,
	}
}

package forgejo

import (
	"context"
	"fmt"

	gitea "code.gitea.io/sdk/gitea"
)

// WebhookSpec describes the desired state of a webhook.
type WebhookSpec struct {
	URL         string
	ContentType string
	Events      []string
	Active      bool
	Secret      string

	// Type is the hook flavour — "forgejo" and "gitea" post Forgejo's own
	// payload, the others post what that service expects. Empty means gitea,
	// which is what every hook was before this field existed.
	Type string
	// BranchFilter limits which branches fire the hook (glob, e.g. "main" or
	// "release/*"). Empty means all.
	BranchFilter string
	// AuthorizationHeader is sent verbatim as the Authorization header. It is a
	// credential and comes from a Secret, like the hook secret beside it.
	AuthorizationHeader string
}

// EnsureRepoWebhook creates or updates a webhook on a repository.
func (g *GiteaClient) EnsureRepoWebhook(_ context.Context, owner, repo string, opts WebhookSpec) (int64, error) {
	hooks, _, err := g.inner.ListRepoHooks(owner, repo, gitea.ListHooksOptions{})
	if err != nil {
		return 0, fmt.Errorf("listing webhooks for %s/%s: %w", owner, repo, err)
	}

	// Find existing hook by URL
	for _, h := range hooks {
		if h.Config["url"] == opts.URL {
			// Update
			active := opts.Active
			_, err = g.inner.EditRepoHook(owner, repo, h.ID, gitea.EditHookOption{
				Config: map[string]string{
					"url":          opts.URL,
					"content_type": opts.ContentType,
					"secret":       opts.Secret,
				},
				Events:              opts.Events,
				Active:              &active,
				BranchFilter:        opts.BranchFilter,
				AuthorizationHeader: opts.AuthorizationHeader,
			})
			if err != nil {
				return 0, fmt.Errorf("updating webhook on %s/%s: %w", owner, repo, err)
			}
			return h.ID, nil
		}
	}

	// Create
	hook, _, err := g.inner.CreateRepoHook(owner, repo, gitea.CreateHookOption{
		Type: hookType(opts.Type),
		Config: map[string]string{
			"url":          opts.URL,
			"content_type": opts.ContentType,
			"secret":       opts.Secret,
		},
		Events:              opts.Events,
		Active:              opts.Active,
		BranchFilter:        opts.BranchFilter,
		AuthorizationHeader: opts.AuthorizationHeader,
	})
	if err != nil {
		return 0, fmt.Errorf("creating webhook on %s/%s: %w", owner, repo, err)
	}
	return hook.ID, nil
}

// EnsureOrgWebhook creates or updates a webhook on an organization.
func (g *GiteaClient) EnsureOrgWebhook(_ context.Context, org string, opts WebhookSpec) (int64, error) {
	hooks, _, err := g.inner.ListOrgHooks(org, gitea.ListHooksOptions{})
	if err != nil {
		return 0, fmt.Errorf("listing webhooks for org %s: %w", org, err)
	}

	for _, h := range hooks {
		if h.Config["url"] == opts.URL {
			active := opts.Active
			_, err = g.inner.EditOrgHook(org, h.ID, gitea.EditHookOption{
				Config: map[string]string{
					"url":          opts.URL,
					"content_type": opts.ContentType,
					"secret":       opts.Secret,
				},
				Events:              opts.Events,
				Active:              &active,
				BranchFilter:        opts.BranchFilter,
				AuthorizationHeader: opts.AuthorizationHeader,
			})
			if err != nil {
				return 0, fmt.Errorf("updating webhook on org %s: %w", org, err)
			}
			return h.ID, nil
		}
	}

	hook, _, err := g.inner.CreateOrgHook(org, gitea.CreateHookOption{
		Type: hookType(opts.Type),
		Config: map[string]string{
			"url":          opts.URL,
			"content_type": opts.ContentType,
			"secret":       opts.Secret,
		},
		Events:              opts.Events,
		Active:              opts.Active,
		BranchFilter:        opts.BranchFilter,
		AuthorizationHeader: opts.AuthorizationHeader,
	})
	if err != nil {
		return 0, fmt.Errorf("creating webhook on org %s: %w", org, err)
	}
	return hook.ID, nil
}

// DeleteRepoWebhook removes a webhook from a repository.
func (g *GiteaClient) DeleteRepoWebhook(_ context.Context, owner, repo string, hookID int64) error {
	_, err := g.inner.DeleteRepoHook(owner, repo, hookID)
	if err != nil {
		return fmt.Errorf("deleting webhook %d from %s/%s: %w", hookID, owner, repo, err)
	}
	return nil
}

// DeleteOrgWebhook removes a webhook from an organization.
func (g *GiteaClient) DeleteOrgWebhook(_ context.Context, org string, hookID int64) error {
	_, err := g.inner.DeleteOrgHook(org, hookID)
	if err != nil {
		return fmt.Errorf("deleting webhook %d from org %s: %w", hookID, org, err)
	}
	return nil
}

// hookType maps the declared flavour onto the SDK's type, defaulting to the one
// every hook had before the field existed.
func hookType(t string) gitea.HookType {
	if t == "" {
		return gitea.HookTypeGitea
	}
	return gitea.HookType(t)
}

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

// AllWebhookEvents is every event Forgejo 17 accepts through its API, which
// is what "*" in a manifest expands to. Forgejo has no "send everything"
// through the API — the flag exists, but the API never sets it — and it
// reads an unknown name, "*" among them, as nothing, so a hook would fire on
// no event at all. "issues" and "pull_request" switch on their sub-events as
// well; they are listed anyway, so that the list reads as what it means.
//
// A newer Forgejo may add events; they are not in here until this list is.
var AllWebhookEvents = []string{
	"create", "delete", "fork", "push",
	"issues", "issue_assign", "issue_label", "issue_milestone", "issue_comment",
	"pull_request", "pull_request_assign", "pull_request_label", "pull_request_milestone",
	"pull_request_comment", "pull_request_review_approved", "pull_request_review_rejected",
	"pull_request_review_comment", "pull_request_sync", "pull_request_review_request",
	"wiki", "repository", "release", "package",
	"action_run_failure", "action_run_success",
	"workflow_run_blocked", "workflow_run_cancelled", "workflow_run_failure", "workflow_run_running",
	"workflow_run_skipped", "workflow_run_success", "workflow_run_waiting",
	"workflow_job_blocked", "workflow_job_cancelled", "workflow_job_failure", "workflow_job_running",
	"workflow_job_skipped", "workflow_job_success", "workflow_job_waiting",
}

// EnsureSystemWebhook creates or updates an instance-wide hook, matched by URL
// among the instance's system hooks.
//
// Forgejo's admin API creates a *default* hook unless the config carries
// is_system_webhook — a hook copied into each repository created afterwards,
// which never fires for the ones that exist. An instance from before that key
// was honoured (Forgejo 1.21.4) silently does the same. So a created hook is
// looked for again among the system hooks, and if it is not there, it is
// deleted and the call fails: a default hook would look as if it worked and
// leave every existing repository out.
func (g *GiteaClient) EnsureSystemWebhook(_ context.Context, opts WebhookSpec) (int64, error) {
	existing, err := g.findSystemHook(opts.URL)
	if err != nil {
		return 0, err
	}
	if existing != nil {
		active := opts.Active
		_, _, err = g.inner.EditAdminHook(existing.ID, gitea.EditHookOption{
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
			return 0, fmt.Errorf("updating system webhook %d: %w", existing.ID, err)
		}
		return existing.ID, nil
	}

	hook, _, err := g.inner.CreateAdminHook(gitea.CreateHookOption{
		Type: hookType(opts.Type),
		Config: map[string]string{
			"url":               opts.URL,
			"content_type":      opts.ContentType,
			"secret":            opts.Secret,
			"is_system_webhook": "true",
		},
		Events:              opts.Events,
		Active:              opts.Active,
		BranchFilter:        opts.BranchFilter,
		AuthorizationHeader: opts.AuthorizationHeader,
	})
	if err != nil {
		return 0, fmt.Errorf("creating system webhook: %w", err)
	}

	made, err := g.findSystemHook(opts.URL)
	if err != nil {
		return 0, err
	}
	if made == nil || made.ID != hook.ID {
		if _, delErr := g.inner.DeleteAdminHook(hook.ID); delErr != nil {
			return 0, fmt.Errorf("this Forgejo created a default webhook (%d) instead of a system webhook, and removing it failed: %w", hook.ID, delErr)
		}
		return 0, fmt.Errorf("this Forgejo created a default webhook instead of a system webhook, and it was removed again: system webhooks through the API need Forgejo 1.21.4 or later")
	}
	return hook.ID, nil
}

// findSystemHook returns the system hook posting to url, or nil. The admin
// list holds system hooks only, which is what makes a default hook at the same
// URL invisible to it.
func (g *GiteaClient) findSystemHook(url string) (*gitea.Hook, error) {
	for page := 1; ; page++ {
		hooks, _, err := g.inner.ListAdminHooks(gitea.ListAdminHooksOptions{
			ListOptions: gitea.ListOptions{Page: page, PageSize: 50},
			Type:        "system",
		})
		if err != nil {
			return nil, fmt.Errorf("listing system webhooks: %w", err)
		}
		for _, h := range hooks {
			if h.Config["url"] == url {
				return h, nil
			}
		}
		if len(hooks) < 50 {
			return nil, nil
		}
	}
}

// DeleteSystemWebhook removes an instance-wide hook.
func (g *GiteaClient) DeleteSystemWebhook(_ context.Context, hookID int64) error {
	if _, err := g.inner.DeleteAdminHook(hookID); err != nil {
		return fmt.Errorf("deleting system webhook %d: %w", hookID, err)
	}
	return nil
}

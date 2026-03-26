package woodpecker

import (
	"fmt"
	"strings"

	wp "go.woodpecker-ci.org/woodpecker/v3/woodpecker-go/woodpecker"
)

// SecretTarget identifies where a secret should be synced.
type SecretTarget struct {
	RepoID int64 // Woodpecker repo ID for repo-level secret
	OrgID  int64 // Woodpecker org ID for org-level secret
}

// defaultSecretEvents is used when no events are specified.
// Uses official woodpecker-go constants to prevent typos at compile time.
var defaultSecretEvents = []string{
	wp.EventPush,
	wp.EventTag,
	wp.EventPull,
	wp.EventDeploy,
	wp.EventManual,
	wp.EventCron,
}

// EnsureSecret creates or updates a Woodpecker secret at the repo or org level.
// If events is empty, all events are allowed.
func (c *Client) EnsureSecret(target SecretTarget, name, value string, events []string) error {
	if len(events) == 0 {
		events = defaultSecretEvents
	}
	if target.RepoID != 0 {
		return c.ensureRepoSecret(target.RepoID, name, value, events)
	}
	if target.OrgID != 0 {
		return c.ensureOrgSecret(target.OrgID, name, value, events)
	}
	return fmt.Errorf("secret target must specify either RepoID or OrgID")
}

// RepoIDByName looks up the Woodpecker repo ID by full name (owner/repo).
func (c *Client) RepoIDByName(fullName string) (int64, error) {
	repo, err := c.inner.RepoLookup(fullName)
	if err != nil {
		return 0, fmt.Errorf("looking up repo %s: %w", fullName, err)
	}
	return repo.ID, nil
}

// OrgIDByName looks up the Woodpecker org ID by name.
func (c *Client) OrgIDByName(name string) (int64, error) {
	orgs, err := c.inner.OrgList(wp.ListOptions{})
	if err != nil {
		return 0, fmt.Errorf("listing orgs: %w", err)
	}
	for _, o := range orgs {
		if o.Name == name {
			return o.ID, nil
		}
	}
	return 0, fmt.Errorf("org %s not found in woodpecker", name)
}

func (c *Client) ensureRepoSecret(repoID int64, name, value string, events []string) error {
	secrets, err := c.inner.SecretList(repoID, wp.SecretListOptions{})
	if err != nil {
		return fmt.Errorf("listing secrets for repo %d: %w", repoID, err)
	}

	for _, s := range secrets {
		if s.Name == name {
			if _, err := c.inner.SecretUpdate(repoID, &wp.Secret{Name: name, Value: value, Events: events}); err != nil {
				return fmt.Errorf("updating secret %s in repo %d: %w", name, repoID, err)
			}
			return nil
		}
	}

	if _, err := c.inner.SecretCreate(repoID, &wp.Secret{Name: name, Value: value, Events: events}); err != nil {
		return fmt.Errorf("creating secret %s in repo %d: %w", name, repoID, err)
	}
	return nil
}

// DeleteRepoSecret removes a secret from a Woodpecker repository by name.
// Returns nil if the secret does not exist (idempotent).
func (c *Client) DeleteRepoSecret(repoID int64, name string) error {
	if err := c.inner.SecretDelete(repoID, name); err != nil {
		return fmt.Errorf("deleting secret %s from repo %d: %w", name, repoID, err)
	}
	return nil
}

// DeleteOrgSecret removes a secret from a Woodpecker organization by name.
// Returns nil if the secret does not exist (idempotent).
func (c *Client) DeleteOrgSecret(orgID int64, name string) error {
	if err := c.inner.OrgSecretDelete(orgID, name); err != nil {
		return fmt.Errorf("deleting secret %s from org %d: %w", name, orgID, err)
	}
	return nil
}

// EnsureGlobalSecret creates or updates a global (instance-level) Woodpecker secret.
func (c *Client) EnsureGlobalSecret(name, value string, events []string) error {
	if len(events) == 0 {
		events = defaultSecretEvents
	}
	secrets, err := c.inner.GlobalSecretList(wp.SecretListOptions{})
	if err != nil {
		return fmt.Errorf("listing global secrets: %w", err)
	}

	for _, s := range secrets {
		if s.Name == name {
			if _, err := c.inner.GlobalSecretUpdate(&wp.Secret{Name: name, Value: value, Events: events}); err != nil {
				return fmt.Errorf("updating global secret %s: %w", name, err)
			}
			return nil
		}
	}

	if _, err := c.inner.GlobalSecretCreate(&wp.Secret{Name: name, Value: value, Events: events}); err != nil {
		return fmt.Errorf("creating global secret %s: %w", name, err)
	}
	return nil
}

// DeleteGlobalSecret removes a global (instance-level) Woodpecker secret by name.
// Returns nil if the secret does not exist (idempotent).
func (c *Client) DeleteGlobalSecret(name string) error {
	if err := c.inner.GlobalSecretDelete(name); err != nil {
		// 404 is expected when secret doesn't exist — treat as success (idempotent)
		if strings.Contains(err.Error(), "404") {
			return nil
		}
		return fmt.Errorf("deleting global secret %s: %w", name, err)
	}
	return nil
}

func (c *Client) ensureOrgSecret(orgID int64, name, value string, events []string) error {
	secrets, err := c.inner.OrgSecretList(orgID, wp.SecretListOptions{})
	if err != nil {
		return fmt.Errorf("listing secrets for org %d: %w", orgID, err)
	}

	for _, s := range secrets {
		if s.Name == name {
			if _, err := c.inner.OrgSecretUpdate(orgID, &wp.Secret{Name: name, Value: value, Events: events}); err != nil {
				return fmt.Errorf("updating secret %s in org %d: %w", name, orgID, err)
			}
			return nil
		}
	}

	if _, err := c.inner.OrgSecretCreate(orgID, &wp.Secret{Name: name, Value: value, Events: events}); err != nil {
		return fmt.Errorf("creating secret %s in org %d: %w", name, orgID, err)
	}
	return nil
}

// EnsureCron creates or updates a cron job on a Woodpecker repo.
func (c *Client) EnsureCron(repoID int64, name, schedule, branch string) (int64, error) {
	crons, err := c.inner.CronList(repoID, wp.CronListOptions{})
	if err != nil {
		return 0, fmt.Errorf("listing crons for repo %d: %w", repoID, err)
	}

	for _, cr := range crons {
		if cr.Name == name {
			// Update if schedule or branch changed
			if cr.Schedule != schedule || cr.Branch != branch {
				updated, err := c.inner.CronUpdate(repoID, &wp.Cron{
					ID:       cr.ID,
					Name:     name,
					Schedule: schedule,
					Branch:   branch,
				})
				if err != nil {
					return 0, fmt.Errorf("updating cron %s: %w", name, err)
				}
				return updated.ID, nil
			}
			return cr.ID, nil
		}
	}

	created, err := c.inner.CronCreate(repoID, &wp.Cron{
		Name:     name,
		Schedule: schedule,
		Branch:   branch,
	})
	if err != nil {
		return 0, fmt.Errorf("creating cron %s: %w", name, err)
	}
	return created.ID, nil
}

// DeleteCron removes a cron job by ID.
func (c *Client) DeleteCron(repoID, cronID int64) error {
	if err := c.inner.CronDelete(repoID, cronID); err != nil {
		if strings.Contains(err.Error(), "404") {
			return nil // already deleted
		}
		return fmt.Errorf("deleting cron %d: %w", cronID, err)
	}
	return nil
}

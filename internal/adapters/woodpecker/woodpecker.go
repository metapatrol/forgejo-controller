// Package woodpecker provides an adapter for managing Woodpecker CI repository registration.
package woodpecker

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"time"

	wp "go.woodpecker-ci.org/woodpecker/v3/woodpecker-go/woodpecker"
)

// Interface defines the Woodpecker CI operations used by controllers.
type Interface interface {
	EnsureRepoActive(ctx context.Context, fullName string, forgeRepoID int64) error
	EnsureRepoInactive(ctx context.Context, owner, name string) error

	// EnsureSecret creates or updates a secret at repo or org level.
	// Events specifies which pipeline events the secret is available for.
	// If empty, defaults to all events.
	EnsureSecret(target SecretTarget, name, value string, events []string) error

	// EnsureGlobalSecret creates or updates a global (instance-level) Woodpecker secret.
	// Events specifies which pipeline events the secret is available for.
	// If empty, defaults to all events.
	EnsureGlobalSecret(name, value string, events []string) error

	// DeleteGlobalSecret removes a global (instance-level) Woodpecker secret by name.
	DeleteGlobalSecret(name string) error

	// --- Cron jobs ---

	// EnsureCron creates or updates a cron job on a Woodpecker repo.
	EnsureCron(repoID int64, name, schedule, branch string) (int64, error)

	// DeleteCron removes a cron job by ID.
	DeleteCron(repoID, cronID int64) error

	// OrgIDByName resolves a Woodpecker org ID by organization name.
	OrgIDByName(name string) (int64, error)

	// RepoIDByName resolves a Woodpecker repo ID by full name (owner/repo).
	RepoIDByName(fullName string) (int64, error)

	// EnsureUser creates a Woodpecker user with the given login if it does not exist.
	// Returns true if the user was created, false if it already existed.
	EnsureUser(ctx context.Context, login string) (bool, error)

	// DeleteUser removes a Woodpecker user by login. Returns nil if user does not exist.
	DeleteUser(ctx context.Context, login string) error

}

// compile-time interface check
var _ Interface = (*Client)(nil)

// Client wraps the Woodpecker API client for forge-operator operations.
type Client struct {
	inner  wp.Client
	server string
}

// tokenTransport injects the Bearer token into every request.
type tokenTransport struct {
	token    string
	upstream http.RoundTripper
}

func (t *tokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+t.token)
	return t.upstream.RoundTrip(req)
}

// NewClient creates a new Woodpecker adapter client.
//
// The HTTP client carries a 30s per-request timeout. Without this, a hung
// Woodpecker backend would block the reconcile worker indefinitely (the
// Woodpecker SDK doesn't accept a context, so this is the only safety net).
func NewClient(server, token string) *Client {
	transport := &tokenTransport{
		token: token,
		upstream: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // internal CA
		},
	}
	httpClient := &http.Client{
		Transport: transport,
		Timeout:   adapterHTTPTimeout,
	}
	return &Client{inner: wp.NewClient(server, httpClient), server: server}
}

// adapterHTTPTimeout is the per-request budget for adapter HTTP calls.
// It is intentionally larger than typical reconcile latencies but small
// enough that a hung backend can't pin a worker for long.
const adapterHTTPTimeout = 30 * time.Second

// EnsureRepoActive ensures a repository is activated in Woodpecker CI.
// forgeRepoID is the numeric Forgejo repository ID.
func (c *Client) EnsureRepoActive(_ context.Context, fullName string, forgeRepoID int64) error {
	// Lookup first — this makes Woodpecker fetch/sync the repo from the forge
	// if it doesn't know about it yet. Without this, RepoPost fails with 500
	// for newly created repos (race condition between Forgejo create and
	// Woodpecker's internal repo discovery).
	repo, err := c.inner.RepoLookup(fullName)
	if err == nil && repo.IsActive {
		return nil // already active — no-op
	}

	if _, err := c.inner.RepoPost(wp.RepoPostOptions{ForgeRemoteID: forgeRepoID}); err != nil {
		return fmt.Errorf("activating repo %s in woodpecker: %w", fullName, err)
	}
	return nil
}

// EnsureRepoInactive deactivates a repository in Woodpecker by its Forgejo repo ID.
func (c *Client) EnsureRepoInactive(_ context.Context, owner, name string) error {
	repos, err := c.inner.RepoList(wp.RepoListOptions{All: true})
	if err != nil {
		return fmt.Errorf("listing woodpecker repos for deletion: %w", err)
	}

	fullName := fmt.Sprintf("%s/%s", owner, name)
	for _, r := range repos {
		if r.FullName == fullName {
			if err := c.inner.RepoDel(r.ID); err != nil {
				return fmt.Errorf("deactivating repo %s in woodpecker: %w", fullName, err)
			}
			return nil
		}
	}
	return nil // not found — already inactive
}

// EnsureUser creates a Woodpecker user for the given login if it does not exist.
// Returns (true, nil) if created, (false, nil) if already present.
func (c *Client) EnsureUser(_ context.Context, login string) (bool, error) {
	// Check if user already exists.
	existing, err := c.inner.UserList(wp.UserListOptions{})
	if err != nil {
		return false, fmt.Errorf("listing woodpecker users: %w", err)
	}
	for _, u := range existing {
		if u.Login == login {
			return false, nil
		}
	}

	// Create the user.
	if _, err := c.inner.UserPost(&wp.User{Login: login}); err != nil {
		return false, fmt.Errorf("creating woodpecker user %s: %w", login, err)
	}
	return true, nil
}

// DeleteUser removes a Woodpecker user by login. Returns nil if the user does not exist.
func (c *Client) DeleteUser(_ context.Context, login string) error {
	users, err := c.inner.UserList(wp.UserListOptions{})
	if err != nil {
		return fmt.Errorf("listing woodpecker users: %w", err)
	}
	for _, u := range users {
		if u.Login == login {
			if err := c.inner.UserDel(login); err != nil {
				return fmt.Errorf("deleting woodpecker user %s: %w", login, err)
			}
			return nil
		}
	}
	return nil // already absent
}



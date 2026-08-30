package forgejo

import (
	"context"
	"fmt"

	"code.gitea.io/sdk/gitea"
)

// A deploy key is an SSH key that reaches exactly one repository, optionally
// read-only. It is not more capability than a service account — it is less, and
// that is the point: a machine that needs one repository gets one repository,
// and revoking it touches nothing else.

// DeployKeySpec is one desired key.
type DeployKeySpec struct {
	// Title identifies the key on the repository. Forgejo allows duplicates by
	// content but not by title, so the title is what a manifest matches on.
	Title string
	// PublicKey in authorized_keys form.
	PublicKey string
	// ReadOnly denies push. The default, because a key that can write is a key
	// that can rewrite history.
	ReadOnly bool
}

// DeployKeyState is one key as Forgejo reports it.
type DeployKeyState struct {
	ID        int64
	Title     string
	PublicKey string
	ReadOnly  bool
}

// ListDeployKeys reports the keys on a repository.
func (g *GiteaClient) ListDeployKeys(_ context.Context, owner, repo string) ([]DeployKeyState, error) {
	keys, _, err := g.inner.ListDeployKeys(owner, repo, gitea.ListDeployKeysOptions{
		ListOptions: gitea.ListOptions{PageSize: deployKeyPageSize},
	})
	if err != nil {
		return nil, fmt.Errorf("listing deploy keys on %s/%s: %w", owner, repo, err)
	}
	out := make([]DeployKeyState, 0, len(keys))
	for _, k := range keys {
		if k == nil {
			continue
		}
		out = append(out, DeployKeyState{ID: k.ID, Title: k.Title, PublicKey: k.Key, ReadOnly: k.ReadOnly})
	}
	return out, nil
}

// CreateDeployKey adds one key.
func (g *GiteaClient) CreateDeployKey(_ context.Context, owner, repo string, spec DeployKeySpec) (DeployKeyState, error) {
	key, _, err := g.inner.CreateDeployKey(owner, repo, gitea.CreateKeyOption{
		Title:    spec.Title,
		Key:      spec.PublicKey,
		ReadOnly: spec.ReadOnly,
	})
	if err != nil {
		return DeployKeyState{}, fmt.Errorf("creating deploy key %q on %s/%s: %w", spec.Title, owner, repo, err)
	}
	return DeployKeyState{ID: key.ID, Title: key.Title, PublicKey: key.Key, ReadOnly: key.ReadOnly}, nil
}

// DeleteDeployKey removes one key.
func (g *GiteaClient) DeleteDeployKey(_ context.Context, owner, repo string, id int64) error {
	if _, err := g.inner.DeleteDeployKey(owner, repo, id); err != nil {
		return fmt.Errorf("deleting deploy key %d on %s/%s: %w", id, owner, repo, err)
	}
	return nil
}

const deployKeyPageSize = 50

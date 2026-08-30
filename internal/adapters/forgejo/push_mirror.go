package forgejo

import (
	"context"
	"fmt"

	"code.gitea.io/sdk/gitea"
)

// A push mirror makes Forgejo push a repository outwards on a schedule, or on
// every commit. Three properties of the API shape everything here.
//
// There is no update. The endpoints are create, list, get-by-remote-name and
// delete, so a changed mirror is a delete followed by a create rather than an
// edit.
//
// The identity is a name Forgejo assigns. CreatePushMirrorOption carries no
// name, but the response does, and delete addresses by it. The remote address is
// therefore what a spec is matched on, and the assigned name is what the caller
// has to remember in order to remove one later.
//
// The credential is write-only. The response returns neither username nor
// password, so a caller cannot tell whether the one Forgejo holds still matches
// the Secret. Comparing a hash the caller keeps is the only way, which is why
// PushMirrorSpec carries one rather than the operator guessing.

// PushMirrorSpec is one desired mirror.
type PushMirrorSpec struct {
	RemoteAddress string
	Interval      string
	SyncOnCommit  bool
	Username      string
	Password      string
	// CredentialHash identifies the credential without exposing it. A change
	// here is what tells the caller to replace a mirror whose password it cannot
	// read back.
	CredentialHash string
}

// PushMirrorState is one mirror as Forgejo reports it.
type PushMirrorState struct {
	RemoteAddress string
	RemoteName    string
	Interval      string
	SyncOnCommit  bool
	LastUpdate    string
	LastError     string
}

// ListPushMirrors reports the mirrors configured on a repository.
func (g *GiteaClient) ListPushMirrors(_ context.Context, owner, repo string) ([]PushMirrorState, error) {
	mirrors, _, err := g.inner.ListPushMirrors(owner, repo, gitea.ListOptions{PageSize: pushMirrorPageSize})
	if err != nil {
		return nil, fmt.Errorf("listing push mirrors on %s/%s: %w", owner, repo, err)
	}
	out := make([]PushMirrorState, 0, len(mirrors))
	for _, m := range mirrors {
		if m == nil {
			continue
		}
		out = append(out, PushMirrorState{
			RemoteAddress: m.RemoteAddress,
			RemoteName:    m.RemoteName,
			Interval:      m.Interval,
			SyncOnCommit:  m.SyncONCommit,
			LastUpdate:    m.LastUpdate,
			LastError:     m.LastError,
		})
	}
	return out, nil
}

// CreatePushMirror adds one mirror and reports it as Forgejo named it.
func (g *GiteaClient) CreatePushMirror(_ context.Context, owner, repo string, spec PushMirrorSpec) (PushMirrorState, error) {
	created, _, err := g.inner.PushMirrors(owner, repo, gitea.CreatePushMirrorOption{
		Interval:       spec.Interval,
		RemoteAddress:  spec.RemoteAddress,
		RemoteUsername: spec.Username,
		RemotePassword: spec.Password,
		SyncONCommit:   spec.SyncOnCommit,
	})
	if err != nil {
		return PushMirrorState{}, fmt.Errorf("creating push mirror to %s on %s/%s: %w", spec.RemoteAddress, owner, repo, err)
	}
	if created == nil {
		return PushMirrorState{}, fmt.Errorf("creating push mirror to %s on %s/%s: no mirror returned", spec.RemoteAddress, owner, repo)
	}
	return PushMirrorState{
		RemoteAddress: created.RemoteAddress,
		RemoteName:    created.RemoteName,
		Interval:      created.Interval,
		SyncOnCommit:  created.SyncONCommit,
		LastUpdate:    created.LastUpdate,
		LastError:     created.LastError,
	}, nil
}

// DeletePushMirror removes one mirror by the name Forgejo gave it.
func (g *GiteaClient) DeletePushMirror(_ context.Context, owner, repo, remoteName string) error {
	if _, err := g.inner.DeletePushMirror(owner, repo, remoteName); err != nil {
		return fmt.Errorf("deleting push mirror %q on %s/%s: %w", remoteName, owner, repo, err)
	}
	return nil
}

const pushMirrorPageSize = 50

package forgejo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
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
// PushMirrorSpec carries one rather than the controller guessing.
//
// Listing and creating go past the gitea SDK. Its CreatePushMirrorOption and
// PushMirrorResponse stop at the fields Gitea had years ago: no branch_filter,
// no use_ssh, no public_key — and v0.25.1 is the newest release. Forgejo's API
// has all three, and an SSH mirror whose key Forgejo generates is the one way
// to push outwards without handing a write credential to a second database.

// PushMirrorSpec is one desired mirror.
type PushMirrorSpec struct {
	RemoteAddress string
	Interval      string
	SyncOnCommit  bool
	// BranchFilter limits the branches pushed, as Forgejo takes it: a comma
	// separated list of names or globs. Empty pushes every branch.
	BranchFilter string
	// UseSSH has Forgejo generate a key pair and push over SSH. Username and
	// Password are then not used.
	UseSSH   bool
	Username string
	Password string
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
	BranchFilter  string
	// PublicKey is the public half of the key an SSH mirror pushes with, which
	// the remote has to accept. Empty for a mirror that authenticates with a
	// username and password.
	PublicKey  string
	LastUpdate string
	LastError  string
}

// pushMirror is Forgejo's PushMirror, as far as it is read here.
type pushMirror struct {
	RemoteName    string `json:"remote_name"`
	RemoteAddress string `json:"remote_address"`
	Interval      string `json:"interval"`
	SyncOnCommit  bool   `json:"sync_on_commit"`
	BranchFilter  string `json:"branch_filter"`
	PublicKey     string `json:"public_key"`
	LastUpdate    string `json:"last_update"`
	LastError     string `json:"last_error"`
}

func (m pushMirror) state() PushMirrorState {
	return PushMirrorState{
		RemoteAddress: m.RemoteAddress,
		RemoteName:    m.RemoteName,
		Interval:      m.Interval,
		SyncOnCommit:  m.SyncOnCommit,
		BranchFilter:  m.BranchFilter,
		PublicKey:     m.PublicKey,
		LastUpdate:    m.LastUpdate,
		LastError:     m.LastError,
	}
}

// createPushMirrorOption is Forgejo's CreatePushMirrorOption.
type createPushMirrorOption struct {
	RemoteAddress  string `json:"remote_address"`
	RemoteUsername string `json:"remote_username,omitempty"`
	RemotePassword string `json:"remote_password,omitempty"`
	Interval       string `json:"interval,omitempty"`
	SyncOnCommit   bool   `json:"sync_on_commit"`
	BranchFilter   string `json:"branch_filter,omitempty"`
	UseSSH         bool   `json:"use_ssh,omitempty"`
}

func pushMirrorsPath(owner, repo string) string {
	return "/api/v1/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/push_mirrors"
}

// ListPushMirrors reports the mirrors configured on a repository.
func (g *GiteaClient) ListPushMirrors(ctx context.Context, owner, repo string) ([]PushMirrorState, error) {
	path := pushMirrorsPath(owner, repo) + "?limit=" + strconv.Itoa(pushMirrorPageSize)
	resp, err := g.doAdminRequest(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		return nil, fmt.Errorf("listing push mirrors on %s/%s: %w", owner, repo, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("listing push mirrors on %s/%s: HTTP %d: %s", owner, repo, resp.StatusCode, readError(resp.Body))
	}
	var mirrors []pushMirror
	if err := json.NewDecoder(resp.Body).Decode(&mirrors); err != nil {
		return nil, fmt.Errorf("listing push mirrors on %s/%s: decoding: %w", owner, repo, err)
	}
	out := make([]PushMirrorState, 0, len(mirrors))
	for _, m := range mirrors {
		out = append(out, m.state())
	}
	return out, nil
}

// CreatePushMirror adds one mirror and reports it as Forgejo named it — for an
// SSH mirror, with the public key Forgejo generated for it.
func (g *GiteaClient) CreatePushMirror(ctx context.Context, owner, repo string, spec PushMirrorSpec) (PushMirrorState, error) {
	opt := createPushMirrorOption{
		RemoteAddress: spec.RemoteAddress,
		Interval:      spec.Interval,
		SyncOnCommit:  spec.SyncOnCommit,
		BranchFilter:  spec.BranchFilter,
		UseSSH:        spec.UseSSH,
	}
	if !spec.UseSSH {
		opt.RemoteUsername = spec.Username
		opt.RemotePassword = spec.Password
	}
	body, err := json.Marshal(opt)
	if err != nil {
		return PushMirrorState{}, fmt.Errorf("creating push mirror to %s on %s/%s: %w", spec.RemoteAddress, owner, repo, err)
	}
	resp, err := g.doAdminRequest(ctx, http.MethodPost, pushMirrorsPath(owner, repo), "", bytes.NewReader(body))
	if err != nil {
		return PushMirrorState{}, fmt.Errorf("creating push mirror to %s on %s/%s: %w", spec.RemoteAddress, owner, repo, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return PushMirrorState{}, fmt.Errorf("creating push mirror to %s on %s/%s: HTTP %d: %s",
			spec.RemoteAddress, owner, repo, resp.StatusCode, readError(resp.Body))
	}
	var created pushMirror
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return PushMirrorState{}, fmt.Errorf("creating push mirror to %s on %s/%s: decoding: %w", spec.RemoteAddress, owner, repo, err)
	}
	return created.state(), nil
}

// DeletePushMirror removes one mirror by the name Forgejo gave it.
func (g *GiteaClient) DeletePushMirror(_ context.Context, owner, repo, remoteName string) error {
	if _, err := g.inner.DeletePushMirror(owner, repo, remoteName); err != nil {
		return fmt.Errorf("deleting push mirror %q on %s/%s: %w", remoteName, owner, repo, err)
	}
	return nil
}

const pushMirrorPageSize = 50

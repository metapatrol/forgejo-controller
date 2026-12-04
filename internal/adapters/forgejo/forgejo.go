/*
Copyright 2026 The forgejo-controller Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package forgejo provides an adapter for the Forgejo git hosting API.
package forgejo

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"time"

	gitea "code.gitea.io/sdk/gitea"
)

// adapterHTTPTimeout is the per-request budget for adapter HTTP calls.
// It is large enough for typical Forgejo operations but bounded so that a
// hung backend can't pin a reconcile worker indefinitely.
const adapterHTTPTimeout = 30 * time.Second

// Config holds the configuration for connecting to Forgejo.
// Exactly one of AdminToken or Username+Password must be set.
type Config struct {
	// URL is the base URL of the Forgejo instance (e.g. https://forgejo.example.com).
	URL string
	// AdminToken is a Forgejo admin API token.
	AdminToken string
	// Username for basic authentication.
	Username string
	// Password for basic authentication.
	Password string
	// Insecure skips TLS verification (development only).
	Insecure bool
}

// Client defines the operations the controller needs from Forgejo.
//
//go:generate mockgen -destination=mock/mock_client.go -package=mock . Client
type Client interface {
	// --- User management ---

	// EnsureUser creates the user if it does not exist.
	// Returns true if the user was created, false if it already existed.
	EnsureUser(ctx context.Context, spec UserSpec) (created bool, err error)

	// EnsureSSHKey registers the given SSH public key for the user (idempotent by title).
	EnsureSSHKey(ctx context.Context, username, keyTitle, publicKey string) error

	// CreateUserPAT issues a Personal Access Token for the named user. Forgejo
	// requires Basic Auth as the user themselves (no admin sudo), so the caller
	// must provide the user's password. The returned token value is only
	// available at creation time. Use the returned ID for later revocation.
	CreateUserPAT(ctx context.Context, username, password, tokenName string, scopes []string) (token string, id int64, err error)

	// RevokeUserPAT deletes a previously-created PAT by ID. Idempotent: returns
	// nil if the token or user is already gone.
	RevokeUserPAT(ctx context.Context, username, password string, id int64) error

	// ListUserPATs returns all PATs for the named user. Used to detect orphaned
	// controller-managed tokens after a status loss.
	ListUserPATs(ctx context.Context, username, password string) ([]UserPAT, error)

	// GetUser returns the current account state of a Forgejo user.
	GetUser(ctx context.Context, username string) (UserAccount, error)

	// SetUserAdmin promotes or demotes a Forgejo user, using the controller's own
	// admin credentials (unlike the PAT calls, this endpoint is a plain admin
	// operation and needs no Basic Auth as the target user).
	//
	// The account must be passed as read: Forgejo's user PATCH overwrites
	// login_name and source_id with whatever the request carries, so dropping
	// them clears the account's authentication source binding.
	SetUserAdmin(ctx context.Context, user UserAccount, admin bool) error

	// SetUserPassword sets a user's password with the controller's admin
	// credentials. The account must be passed as read, for the same reason as
	// in SetUserAdmin.
	SetUserPassword(ctx context.Context, user UserAccount, password string) error

	// SetUserPolicy applies the account-level policy fields. Only the ones the
	// caller declares are sent; the rest are left as they are.
	SetUserPolicy(ctx context.Context, user UserAccount, policy UserPolicy) error

	// CountAdmins returns the number of Forgejo administrators.
	CountAdmins(ctx context.Context) (int, error)

	// --- Organization management ---

	// EnsureOrg creates or updates a Forgejo organization to match the desired
	// spec and reports the visibility it actually has, which is not always the
	// one that was asked for.
	EnsureOrg(ctx context.Context, spec OrgSpec) (OrgResult, error)

	// EnsureTeam ensures a named team exists in the org with the given permission.
	// Returns the team ID.
	EnsureTeam(ctx context.Context, spec TeamSpec) (int64, error)

	// EnsureTeamMembership adds a user to the named team in the given org (idempotent).
	// Forgejo treats team membership as the authoritative grant of org membership.
	EnsureTeamMembership(ctx context.Context, orgName, teamName, username string) error

	// RemoveTeamMembership removes a user from the named team in the given org (idempotent).
	// If the team does not exist or the user is not a member, the call is a no-op.
	RemoveTeamMembership(ctx context.Context, orgName, teamName, username string) error

	// --- Repository management ---

	// EnsureRepo creates or updates a Forgejo repository to match the desired spec.
	EnsureRepo(ctx context.Context, spec RepoSpec) (RepoResult, error)

	// Push mirrors. There is no update endpoint, so changing one is a delete
	// and a create — see push_mirror.go for why.
	ListPushMirrors(ctx context.Context, owner, repo string) ([]PushMirrorState, error)
	CreatePushMirror(ctx context.Context, owner, repo string, spec PushMirrorSpec) (PushMirrorState, error)
	DeletePushMirror(ctx context.Context, owner, repo, remoteName string) error

	// Deploy keys. There is no update either — a changed key is deleted and
	// created, which is also the only honest way to rotate one.
	ListDeployKeys(ctx context.Context, owner, repo string) ([]DeployKeyState, error)
	CreateDeployKey(ctx context.Context, owner, repo string, spec DeployKeySpec) (DeployKeyState, error)
	DeleteDeployKey(ctx context.Context, owner, repo string, id int64) error

	// Branch protection. This one has a full CRUD, so a change is an edit —
	// deleting a rule to recreate it would leave the branch open in between.
	EnsureBranchProtection(ctx context.Context, owner, repo string, spec BranchProtectionSpec) error
	DeleteBranchProtection(ctx context.Context, owner, repo, ruleName string) error

	// --- Collaborator management ---

	// EnsureCollaborator adds or updates a collaborator on a repository.
	EnsureCollaborator(ctx context.Context, owner, repo, username, permission string) error

	// RemoveCollaborator removes a collaborator from a repository (idempotent).
	RemoveCollaborator(ctx context.Context, owner, repo, username string) error

	// ListCollaborators returns the usernames of all collaborators on a repository.
	ListCollaborators(ctx context.Context, owner, repo string) ([]string, error)

	// --- Team access to a repository ---

	// ListRepoTeams returns the teams that reach a repository.
	ListRepoTeams(ctx context.Context, owner, repo string) ([]RepoTeamState, error)

	// AddRepoTeam grants a team access to a repository. Idempotent.
	AddRepoTeam(ctx context.Context, owner, repo, team string) error

	// RemoveRepoTeam takes that access away again. Idempotent.
	RemoveRepoTeam(ctx context.Context, owner, repo, team string) error

	// --- Forgejo Actions secrets and variables ---

	// EnsureActionSecret creates or updates a Forgejo Actions secret in the given
	// scope. Values are write-only in Forgejo, so this always writes.
	EnsureActionSecret(ctx context.Context, scope ActionScope, name, value string) error

	// DeleteActionSecret removes an Actions secret from the given scope.
	// Idempotent: returns nil if the secret (or its scope) is already gone.
	DeleteActionSecret(ctx context.Context, scope ActionScope, name string) error

	// EnsureActionVariable creates or updates a Forgejo Actions variable in the
	// given scope. Variable values are readable, so the current value is compared
	// first; changed reports whether Forgejo was actually written to.
	EnsureActionVariable(ctx context.Context, scope ActionScope, name, value string) (changed bool, err error)

	// DeleteActionVariable removes an Actions variable from the given scope.
	// Idempotent: returns nil if the variable (or its scope) is already gone.
	DeleteActionVariable(ctx context.Context, scope ActionScope, name string) error

	// --- OAuth2 applications (Forgejo as an OIDC provider) ---

	// Every call takes the account that owns the application; an empty owner acts
	// on the controller's own account. Forgejo scopes these endpoints to one
	// account, so an application owned by anyone else is invisible.

	// FindOAuthApp returns the OAuth2 application with the given name, or nil if
	// the account owns no application by that name.
	FindOAuthApp(ctx context.Context, owner, name string) (*OAuthApp, error)

	// GetOAuthApp returns the OAuth2 application with the given ID, or nil if it
	// no longer exists or belongs to another account.
	GetOAuthApp(ctx context.Context, owner string, id int64) (*OAuthApp, error)

	// CreateOAuthApp registers a new OAuth2 application. The returned client
	// secret is the only copy Forgejo hands out.
	CreateOAuthApp(ctx context.Context, owner string, spec OAuthAppSpec) (OAuthApp, error)

	// UpdateOAuthApp rewrites an application's registration. Forgejo regenerates
	// the client secret as part of every update, invalidating the previous one.
	UpdateOAuthApp(ctx context.Context, owner string, id int64, spec OAuthAppSpec) (OAuthApp, error)

	// DeleteOAuthApp removes an OAuth2 application. Idempotent.
	DeleteOAuthApp(ctx context.Context, owner string, id int64) error

	// --- Webhook management ---

	EnsureRepoWebhook(ctx context.Context, owner, repo string, opts WebhookSpec) (int64, error)
	EnsureOrgWebhook(ctx context.Context, org string, opts WebhookSpec) (int64, error)
	DeleteRepoWebhook(ctx context.Context, owner, repo string, hookID int64) error
	DeleteOrgWebhook(ctx context.Context, org string, hookID int64) error
	// EnsureSystemWebhook creates or updates an instance-wide hook. It needs an
	// administrator's token.
	EnsureSystemWebhook(ctx context.Context, opts WebhookSpec) (int64, error)
	DeleteSystemWebhook(ctx context.Context, hookID int64) error

	// --- Deletion ---

	// DeleteUser deletes a Forgejo user by username (admin operation).
	DeleteUser(ctx context.Context, username string) error

	// DeleteOrg deletes a Forgejo organization by name.
	DeleteOrg(ctx context.Context, name string) error

	// DeleteTeam deletes a named team from a Forgejo organization.
	DeleteTeam(ctx context.Context, orgName, teamName string) error

	// DeleteRepo deletes a Forgejo repository from an organization.
	DeleteRepo(ctx context.Context, orgName, repoName string) error
}

// UserSpec holds the parameters for creating a Forgejo user.
type UserSpec struct {
	// LoginName is the username for login.
	LoginName string
	// Email is the user's email address.
	Email string
	// FullName is the display name.
	FullName string
	// Password is a generated initial password (user should reset on first login).
	Password string
}

// UserPAT describes a Personal Access Token entry as returned by Forgejo.
type UserPAT struct {
	ID     int64
	Name   string
	Scopes []string
}

// RepoSpec describes the desired state of a Forgejo repository.
type RepoSpec struct {
	Owner         string
	Name          string
	Description   string
	Private       bool
	DefaultBranch string
	// IsUserRepo indicates the owner is a user, not an organization.
	// Uses AdminCreateRepo instead of CreateOrgRepo.
	IsUserRepo bool
	AutoInit   bool
	Topics     []string
	// Website is the repository's link. Nil leaves it alone.
	Website *string
	// Archived makes the repository read-only. Nil leaves it alone.
	Archived *bool

	// Units. Nil leaves the unit as Forgejo has it, which is what keeps a
	// repository enabled by hand working after adoption.
	HasActions      *bool
	HasIssues       *bool
	HasWiki         *bool
	HasPullRequests *bool
	HasProjects     *bool
	HasReleases     *bool
	HasPackages     *bool

	// Merge behaviour. Same nil rule.
	AllowMerge                *bool
	AllowRebase               *bool
	AllowRebaseMerge          *bool
	AllowSquash               *bool
	AllowFastForwardOnly      *bool
	DefaultMergeStyle         string
	DeleteBranchAfterMerge    *bool
	IgnoreWhitespaceConflicts *bool

	// How a pull request's branch is updated. The SDK carries neither in an
	// edit, so they go in a request of their own; same nil rule.
	AllowRebaseUpdate  *bool
	DefaultUpdateStyle string
}

// RepoResult holds the observed state after reconciliation.
type RepoResult struct {
	ID      int64
	HTMLURL string
	Exists  bool
	// ActionsEnabled is the observed state of the Actions unit.
	ActionsEnabled bool
	// DefaultBranch is the observed default branch. Forgejo refuses to point it
	// at a branch that does not exist, and answers 200 while doing so, so the
	// caller has to compare rather than assume the edit took.
	DefaultBranch string
}

// GiteaClient implements Client using the Forgejo/Gitea SDK.
type GiteaClient struct {
	inner *gitea.Client
	// baseURL and insecure are retained for endpoints not covered by the SDK
	// (notably the per-user PAT endpoints that need Basic Auth as that user).
	baseURL  string
	insecure bool
	// admin credentials are retained for endpoints the SDK does not implement at
	// all (the Actions secret endpoints), which we call over plain HTTP with the
	// same authentication the SDK client uses.
	adminToken    string
	adminUsername string
	adminPassword string
}

// New creates a new GiteaClient from the given config.
func New(cfg Config) (*GiteaClient, error) {
	var opts []gitea.ClientOption
	switch {
	case cfg.AdminToken != "":
		opts = append(opts, gitea.SetToken(cfg.AdminToken))
	case cfg.Username != "" && cfg.Password != "":
		opts = append(opts, gitea.SetBasicAuth(cfg.Username, cfg.Password))
	default:
		return nil, fmt.Errorf("either AdminToken or Username+Password must be set")
	}
	// Always inject an http.Client with a per-request timeout. Without it, a
	// hung Forgejo backend would block the reconcile worker indefinitely
	// (the gitea SDK doesn't accept a context).
	httpClient := &http.Client{Timeout: adapterHTTPTimeout}
	if cfg.Insecure {
		httpClient.Transport = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // internal CA
		}
	}
	// Wrapped last, so it measures what actually goes out — including the
	// insecure transport above.
	httpClient.Transport = &meteredTransport{base: httpClient.Transport, host: hostOf(cfg.URL)}
	opts = append(opts, gitea.SetHTTPClient(httpClient))
	c, err := gitea.NewClient(cfg.URL, opts...)
	if err != nil {
		return nil, fmt.Errorf("creating forgejo client: %w", err)
	}
	return &GiteaClient{
		inner:         c,
		baseURL:       cfg.URL,
		insecure:      cfg.Insecure,
		adminToken:    cfg.AdminToken,
		adminUsername: cfg.Username,
		adminPassword: cfg.Password,
	}, nil
}

// EnsureUser creates the user if it does not exist.
func (g *GiteaClient) EnsureUser(_ context.Context, spec UserSpec) (bool, error) {
	_, resp, err := g.inner.GetUserInfo(spec.LoginName)
	if err == nil {
		return false, nil // user exists
	}
	if resp == nil || resp.StatusCode != 404 {
		return false, fmt.Errorf("checking user %q: %w", spec.LoginName, err)
	}

	mustChangePassword := false
	_, _, err = g.inner.AdminCreateUser(gitea.CreateUserOption{
		LoginName:          spec.LoginName,
		Username:           spec.LoginName,
		Email:              spec.Email,
		FullName:           spec.FullName,
		Password:           spec.Password,
		MustChangePassword: &mustChangePassword,
		SendNotify:         false,
	})
	if err != nil {
		return false, fmt.Errorf("creating user %q: %w", spec.LoginName, err)
	}
	return true, nil
}

// EnsureSSHKey registers the SSH public key for the user (idempotent by title).
func (g *GiteaClient) EnsureSSHKey(_ context.Context, username, keyTitle, publicKey string) error {
	keys, _, err := g.inner.ListPublicKeys(username, gitea.ListPublicKeysOptions{})
	if err != nil {
		return fmt.Errorf("listing SSH keys for %q: %w", username, err)
	}
	for _, k := range keys {
		if k.Title == keyTitle {
			return nil
		}
	}

	_, _, err = g.inner.AdminCreateUserPublicKey(username, gitea.CreateKeyOption{
		Title:    keyTitle,
		Key:      publicKey,
		ReadOnly: false,
	})
	if err != nil {
		return fmt.Errorf("adding SSH key %q for user %q: %w", keyTitle, username, err)
	}
	return nil
}

// EnsureRepo creates or updates a Forgejo repository to match the desired spec.
//
// A repository it has just created goes through the same edit as an existing
// one: the create endpoints take a name, a description and a branch and
// nothing else, so units, merge behaviour, website and the archived flag are
// all follow-up edits. Returning after the create left them at Forgejo's
// defaults until something else reconciled the resource again (#43).
func (g *GiteaClient) EnsureRepo(ctx context.Context, spec RepoSpec) (RepoResult, error) {
	repo, resp, err := g.inner.GetRepo(spec.Owner, spec.Name)
	if err != nil && (resp == nil || resp.StatusCode != http.StatusNotFound) {
		return RepoResult{}, fmt.Errorf("getting repo %s/%s: %w", spec.Owner, spec.Name, err)
	}
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		if repo, err = g.createRepo(spec); err != nil {
			return RepoResult{}, err
		}
	}

	edit := gitea.EditRepoOption{}
	needsEdit := false
	if repo.Description != spec.Description || repo.Private != spec.Private {
		edit.Description = &spec.Description
		edit.Private = &spec.Private
		needsEdit = true
	}
	// Only when asked for and actually different. An adopted repository keeps a
	// branch the spec does not name — but if it names one, it means it, and
	// leaving this to creation alone made spec.defaultBranch silently inert on
	// anything that already existed.
	if spec.DefaultBranch != "" && repo.DefaultBranch != spec.DefaultBranch {
		edit.DefaultBranch = &spec.DefaultBranch
		needsEdit = true
	}
	// Each of these is compared rather than sent unconditionally: Forgejo's edit
	// replaces what it carries, and an unconditional send would fight anyone who
	// set a unit by hand on a repository the manifest says nothing about.
	type boolField struct {
		want *bool
		have bool
		set  func(*bool)
	}
	for _, f := range []boolField{
		{spec.HasActions, repo.HasActions, func(v *bool) { edit.HasActions = v }},
		{spec.HasIssues, repo.HasIssues, func(v *bool) { edit.HasIssues = v }},
		{spec.HasWiki, repo.HasWiki, func(v *bool) { edit.HasWiki = v }},
		{spec.HasPullRequests, repo.HasPullRequests, func(v *bool) { edit.HasPullRequests = v }},
		{spec.HasProjects, repo.HasProjects, func(v *bool) { edit.HasProjects = v }},
		{spec.HasReleases, repo.HasReleases, func(v *bool) { edit.HasReleases = v }},
		{spec.HasPackages, repo.HasPackages, func(v *bool) { edit.HasPackages = v }},
		{spec.AllowMerge, repo.AllowMerge, func(v *bool) { edit.AllowMerge = v }},
		{spec.AllowRebase, repo.AllowRebase, func(v *bool) { edit.AllowRebase = v }},
		{spec.AllowRebaseMerge, repo.AllowRebaseMerge, func(v *bool) { edit.AllowRebaseMerge = v }},
		{spec.AllowSquash, repo.AllowSquash, func(v *bool) { edit.AllowSquash = v }},
		{spec.AllowFastForwardOnly, repo.AllowFastForwardOnlyMerge, func(v *bool) { edit.AllowFastForwardOnlyMerge = v }},
		{spec.DeleteBranchAfterMerge, repo.DefaultDeleteBranchAfterMerge, func(v *bool) { edit.DefaultDeleteBranchAfterMerge = v }},
		{spec.IgnoreWhitespaceConflicts, repo.IgnoreWhitespaceConflicts, func(v *bool) { edit.IgnoreWhitespaceConflicts = v }},
	} {
		if f.want != nil && f.have != *f.want {
			f.set(f.want)
			needsEdit = true
		}
	}
	if spec.Website != nil && repo.Website != *spec.Website {
		edit.Website = spec.Website
		needsEdit = true
	}
	if spec.DefaultMergeStyle != "" && string(repo.DefaultMergeStyle) != spec.DefaultMergeStyle {
		style := gitea.MergeStyle(spec.DefaultMergeStyle)
		edit.DefaultMergeStyle = &style
		needsEdit = true
	}
	// Forgejo rejects every other edit on an archived repository, so the flag
	// goes in a request of its own: unarchiving before the rest, archiving
	// after it. Archiving first would leave a repository created archived
	// without the settings it declares, for good.
	if spec.Archived != nil && !*spec.Archived && repo.Archived {
		if err := g.setArchived(spec, false); err != nil {
			return RepoResult{}, err
		}
		repo.Archived = false
	}
	if repo.Archived {
		// Nothing else can be changed while archived, and saying so beats a 403
		// from an edit nobody asked for.
		return repoResult(repo), nil
	}
	if needsEdit {
		updated, _, err := g.inner.EditRepo(spec.Owner, spec.Name, edit)
		if err != nil {
			return RepoResult{}, fmt.Errorf("updating repo %s/%s: %w", spec.Owner, spec.Name, err)
		}
		repo = updated
	}
	if err := g.ensureUpdateSettings(ctx, spec); err != nil {
		return RepoResult{}, err
	}

	// Sync topics if specified
	if len(spec.Topics) > 0 {
		if _, err := g.inner.SetRepoTopics(spec.Owner, spec.Name, spec.Topics); err != nil {
			return RepoResult{}, fmt.Errorf("setting topics for %s/%s: %w", spec.Owner, spec.Name, err)
		}
	}

	if spec.Archived != nil && *spec.Archived {
		if err := g.setArchived(spec, true); err != nil {
			return RepoResult{}, err
		}
		repo.Archived = true
	}
	return repoResult(repo), nil
}

// createRepo creates the repository with what the create endpoints accept.
func (g *GiteaClient) createRepo(spec RepoSpec) (*gitea.Repository, error) {
	defaultBranch := spec.DefaultBranch
	if defaultBranch == "" {
		defaultBranch = "main"
	}
	opt := gitea.CreateRepoOption{
		Name:          spec.Name,
		Description:   spec.Description,
		Private:       spec.Private,
		AutoInit:      spec.AutoInit,
		DefaultBranch: defaultBranch,
	}
	var created *gitea.Repository
	var err error
	if spec.IsUserRepo {
		created, _, err = g.inner.AdminCreateRepo(spec.Owner, opt)
	} else {
		created, _, err = g.inner.CreateOrgRepo(spec.Owner, opt)
	}
	if err != nil {
		return nil, fmt.Errorf("creating repo %s/%s: %w", spec.Owner, spec.Name, err)
	}
	return created, nil
}

func (g *GiteaClient) setArchived(spec RepoSpec, archived bool) error {
	if _, _, err := g.inner.EditRepo(spec.Owner, spec.Name, gitea.EditRepoOption{Archived: &archived}); err != nil {
		return fmt.Errorf("setting archived=%t on %s/%s: %w", archived, spec.Owner, spec.Name, err)
	}
	return nil
}

func repoResult(repo *gitea.Repository) RepoResult {
	return RepoResult{ID: repo.ID, HTMLURL: repo.HTMLURL, Exists: true,
		ActionsEnabled: repo.HasActions, DefaultBranch: repo.DefaultBranch}
}

// EnsureCollaborator adds or updates a collaborator on a repository.
func (g *GiteaClient) EnsureCollaborator(_ context.Context, owner, repo, username, permission string) error {
	perm := gitea.AccessMode(permission)
	_, err := g.inner.AddCollaborator(owner, repo, username, gitea.AddCollaboratorOption{
		Permission: &perm,
	})
	if err != nil {
		return fmt.Errorf("adding collaborator %q to %s/%s: %w", username, owner, repo, err)
	}
	return nil
}

// RemoveCollaborator removes a collaborator from a repository (idempotent).
func (g *GiteaClient) RemoveCollaborator(_ context.Context, owner, repo, username string) error {
	_, err := g.inner.DeleteCollaborator(owner, repo, username)
	if err != nil {
		return fmt.Errorf("removing collaborator %q from %s/%s: %w", username, owner, repo, err)
	}
	return nil
}

// ListCollaborators returns the usernames of all collaborators on a repository.
func (g *GiteaClient) ListCollaborators(_ context.Context, owner, repo string) ([]string, error) {
	users, _, err := g.inner.ListCollaborators(owner, repo, gitea.ListCollaboratorsOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing collaborators for %s/%s: %w", owner, repo, err)
	}
	names := make([]string, len(users))
	for i, u := range users {
		names[i] = u.UserName
	}
	return names, nil
}

// RepoTeamState is a team as Forgejo reports it on a repository.
type RepoTeamState struct {
	// Name is the team's name.
	Name string

	// IncludesAllRepositories is whether the team is here because it reaches
	// every repository in the organization. Forgejo will not let a single
	// repository opt out of that, so such a grant can be read but not revoked.
	IncludesAllRepositories bool
}

// ListRepoTeams returns the teams that reach a repository.
func (g *GiteaClient) ListRepoTeams(_ context.Context, owner, repo string) ([]RepoTeamState, error) {
	teams, _, err := g.inner.GetRepoTeams(owner, repo)
	if err != nil {
		return nil, fmt.Errorf("listing teams for %s/%s: %w", owner, repo, err)
	}
	out := make([]RepoTeamState, len(teams))
	for i, t := range teams {
		out[i] = RepoTeamState{Name: t.Name, IncludesAllRepositories: t.IncludesAllRepositories}
	}
	return out, nil
}

// AddRepoTeam grants a team access to a repository. Idempotent.
func (g *GiteaClient) AddRepoTeam(_ context.Context, owner, repo, team string) error {
	if _, err := g.inner.AddRepoTeam(owner, repo, team); err != nil {
		return fmt.Errorf("adding team %q to %s/%s: %w", team, owner, repo, err)
	}
	return nil
}

// RemoveRepoTeam takes that access away again. Idempotent.
func (g *GiteaClient) RemoveRepoTeam(_ context.Context, owner, repo, team string) error {
	if _, err := g.inner.RemoveRepoTeam(owner, repo, team); err != nil {
		return fmt.Errorf("removing team %q from %s/%s: %w", team, owner, repo, err)
	}
	return nil
}

// UserPolicy is the account-level policy a controller may enforce. Every field is
// a pointer: nil means the resource does not manage it.
//
// Forgejo exposes none of these on the ordinary user endpoint, so they cannot be
// compared before writing — the edit is made whenever one is declared, which is
// idempotent but not free. That is the reason they are opt-in rather than
// defaulted.
type UserPolicy struct {
	// Active is whether the account may be used at all.
	Active *bool
	// ProhibitLogin blocks sign-in while leaving the account and its content in
	// place — the offboarding step that is not deletion.
	ProhibitLogin *bool
	// Restricted limits the account to repositories it is explicitly given.
	Restricted *bool
	// AllowCreateOrganization permits the account to create organizations.
	AllowCreateOrganization *bool
	// MaxRepoCreation caps how many repositories the account may create.
	MaxRepoCreation *int
	// Visibility is the profile's visibility: public, limited or private.
	Visibility string
}

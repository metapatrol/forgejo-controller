package mocks

import (
	"context"
	"fmt"
	"net/url"

	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
)

// ForgejoCalled tracks which methods were called.
type ForgejoCalled struct {
	// WebhookSpecs records every webhook the controller asked for, so a test can
	// check that a credential resolved from a Secret actually reaches Forgejo —
	// Forgejo never reads one back, so nothing else can show it.
	WebhookSpecs []forgejo.WebhookSpec
	// SystemWebhooks counts the instance-wide hooks ensured, and
	// SystemWebhooksDeleted the IDs of those deleted.
	SystemWebhooks        int
	SystemWebhooksDeleted []int64

	EnsureOrgCalled bool
	EnsureOrgSpec   forgejo.OrgSpec
	// EnsureOrgResult is what EnsureOrg reports back. The zero value means "the
	// visibility the spec asked for", so tests that do not care are unaffected.
	EnsureOrgResult  forgejo.OrgResult
	EnsureTeamCalled bool
	EnsureTeamName   string
	// RepoSubresourceCalls records the owner/repo every push mirror, deploy
	// key, repository team and collaborator call addressed, so a test can
	// tell which Forgejo name those calls used.
	RepoSubresourceCalls       []string
	PushMirrors                []forgejo.PushMirrorState
	PushMirrorsCreated         []forgejo.PushMirrorSpec
	PushMirrorsDeleted         []string
	DeployKeys                 []forgejo.DeployKeyState
	DeployKeysCreated          []forgejo.DeployKeySpec
	DeployKeysDeleted          []int64
	RepoTeams                  []forgejo.RepoTeamState
	RepoTeamsAdded             []string
	RepoTeamsRemoved           []string
	BranchProtections          []forgejo.BranchProtectionSpec
	BranchProtectionsDeleted   []string
	SetUserPolicyCalled        bool
	SetUserPolicyArgs          forgejo.UserPolicy
	EnsureTeamSpec             forgejo.TeamSpec
	EnsureTeamMembershipCalled bool
	EnsureTeamMembershipArgs   struct{ Org, Team, Username string }
	RemoveTeamMembershipCalled []struct{ Org, Team, Username string }
	EnsureRepoCalled           bool
	EnsureRepoSpec             forgejo.RepoSpec
	EnsureRepoResult           forgejo.RepoResult
	EnsureUserCalled           bool
	EnsureUserCreated          bool
	SetUserPasswordCalled      []forgejo.UserAccount
	EnsureSSHKeyCalled         bool
	CreateUserPATCalled        bool
	CreateUserPATArgs          struct {
		Username, Password, TokenName string
		Scopes                        []string
	}
	CreateUserPATResult struct {
		Token string
		ID    int64
	}
	RevokeUserPATCalled []struct {
		Username string
		ID       int64
	}
	ListUserPATsResult         []forgejo.UserPAT
	GetUserResult              forgejo.UserAccount
	GetUserError               error
	SetUserAdminCalled         []SetUserAdminCall
	SetUserAdminError          error
	CountAdminsResult          int
	CountAdminsCalled          bool
	Error                      error
	DeleteOrgCalled            []string
	DeleteTeamCalled           []struct{ Org, Team string }
	DeleteRepoCalled           []struct{ Org, Repo string }
	EnsureActionSecretCalled   []ActionCall
	DeleteActionSecretCalled   []ActionCall
	EnsureActionVariableCalled []ActionCall
	DeleteActionVariableCalled []ActionCall
	// ActionVariableValues seeds what Forgejo already holds, keyed by
	// "<scope>/<name>" — the variable API is read-before-write, unlike secrets.
	ActionVariableValues map[string]string
	// ActionSecretError, when set, is returned by the Actions methods instead of
	// Error, so a test can fail those calls in isolation.
	ActionSecretError error

	// OAuthApps is the mock's in-memory Forgejo state for OAuth2 applications,
	// keyed by application ID. Seed it to model an application that already
	// exists; the mock mirrors Forgejo's behaviour of only returning the client
	// secret from writes.
	OAuthApps            map[int64]OwnedOAuthApp
	CreateOAuthAppCalled []OAuthAppCreate
	UpdateOAuthAppCalled []OAuthAppCall
	DeleteOAuthAppCalled []OAuthAppDelete
	// OAuthAppError, when set, is returned by the OAuth2 application methods
	// instead of Error, so a test can fail those calls in isolation.
	OAuthAppError error

	// PushMirrorError, when set, fails the push mirror methods alone, so a test
	// can check that a failing mirror does not take the rest of the reconcile
	// down with it.
	PushMirrorError error

	oauthAppSeq    int64
	oauthSecretSeq int64
}

// OAuthAppCall records one update against the mock's OAuth2 application store.
type OAuthAppCall struct {
	Owner string
	ID    int64
	Spec  forgejo.OAuthAppSpec
}

// OAuthAppCreate records one create, including the account it was made under.
type OAuthAppCreate struct {
	Owner string
	Spec  forgejo.OAuthAppSpec
}

// OAuthAppDelete records one delete, including the acting account.
type OAuthAppDelete struct {
	Owner string
	ID    int64
}

// OwnedOAuthApp is a stored application plus the account that owns it. The mock
// mirrors Forgejo's per-account scoping: a lookup by another owner does not see
// it.
type OwnedOAuthApp struct {
	Owner string
	App   forgejo.OAuthApp
}

// SetUserAdminCall records one admin flag change made against the mock.
type SetUserAdminCall struct {
	Account forgejo.UserAccount
	Admin   bool
}

// ActionCall records one Actions secret or variable call made against the mock.
type ActionCall struct {
	Scope forgejo.ActionScope
	Name  string
	Value string
}

// ForgejoMock implements forgejo.Client for testing.
type ForgejoMock struct {
	Called ForgejoCalled
}

var _ forgejo.Client = (*ForgejoMock)(nil)

func (m *ForgejoMock) EnsureUser(_ context.Context, _ forgejo.UserSpec) (bool, error) {
	m.Called.EnsureUserCalled = true
	return m.Called.EnsureUserCreated, m.Called.Error
}

func (m *ForgejoMock) EnsureSSHKey(_ context.Context, _, _, _ string) error {
	m.Called.EnsureSSHKeyCalled = true
	return m.Called.Error
}

func (m *ForgejoMock) CreateUserPAT(_ context.Context, username, password, tokenName string, scopes []string) (string, int64, error) {
	m.Called.CreateUserPATCalled = true
	m.Called.CreateUserPATArgs = struct {
		Username, Password, TokenName string
		Scopes                        []string
	}{username, password, tokenName, scopes}
	if m.Called.Error != nil {
		return "", 0, m.Called.Error
	}
	return m.Called.CreateUserPATResult.Token, m.Called.CreateUserPATResult.ID, nil
}

func (m *ForgejoMock) RevokeUserPAT(_ context.Context, username, _ string, id int64) error {
	m.Called.RevokeUserPATCalled = append(m.Called.RevokeUserPATCalled, struct {
		Username string
		ID       int64
	}{username, id})
	return m.Called.Error
}

func (m *ForgejoMock) ListUserPATs(_ context.Context, _, _ string) ([]forgejo.UserPAT, error) {
	return m.Called.ListUserPATsResult, m.Called.Error
}

func (m *ForgejoMock) GetUser(_ context.Context, username string) (forgejo.UserAccount, error) {
	if m.Called.GetUserError != nil {
		return forgejo.UserAccount{}, m.Called.GetUserError
	}
	account := m.Called.GetUserResult
	if account.Username == "" {
		account.Username = username
	}
	return account, nil
}

func (m *ForgejoMock) SetUserAdmin(_ context.Context, user forgejo.UserAccount, admin bool) error {
	m.Called.SetUserAdminCalled = append(m.Called.SetUserAdminCalled, SetUserAdminCall{Account: user, Admin: admin})
	return m.Called.SetUserAdminError
}

func (m *ForgejoMock) SetUserPassword(_ context.Context, user forgejo.UserAccount, _ string) error {
	m.Called.SetUserPasswordCalled = append(m.Called.SetUserPasswordCalled, user)
	return m.Called.Error
}

func (m *ForgejoMock) CountAdmins(_ context.Context) (int, error) {
	m.Called.CountAdminsCalled = true
	return m.Called.CountAdminsResult, m.Called.Error
}

func (m *ForgejoMock) EnsureOrg(_ context.Context, spec forgejo.OrgSpec) (forgejo.OrgResult, error) {
	m.Called.EnsureOrgCalled = true
	m.Called.EnsureOrgSpec = spec
	res := m.Called.EnsureOrgResult
	if res.Visibility == "" {
		res.Visibility = spec.Visibility
	}
	return res, m.Called.Error
}

func (m *ForgejoMock) EnsureTeam(_ context.Context, spec forgejo.TeamSpec) (int64, error) {
	m.Called.EnsureTeamCalled = true
	m.Called.EnsureTeamName = spec.Name
	m.Called.EnsureTeamSpec = spec
	return 1, m.Called.Error
}

func (m *ForgejoMock) EnsureTeamMembership(_ context.Context, org, team, username string) error {
	m.Called.EnsureTeamMembershipCalled = true
	m.Called.EnsureTeamMembershipArgs = struct{ Org, Team, Username string }{org, team, username}
	return m.Called.Error
}

func (m *ForgejoMock) RemoveTeamMembership(_ context.Context, org, team, username string) error {
	m.Called.RemoveTeamMembershipCalled = append(m.Called.RemoveTeamMembershipCalled, struct{ Org, Team, Username string }{org, team, username})
	return m.Called.Error
}

func (m *ForgejoMock) EnsureRepo(_ context.Context, spec forgejo.RepoSpec) (forgejo.RepoResult, error) {
	m.Called.EnsureRepoCalled = true
	m.Called.EnsureRepoSpec = spec
	return m.Called.EnsureRepoResult, m.Called.Error
}

func (m *ForgejoMock) EnsureActionSecret(_ context.Context, scope forgejo.ActionScope, name, value string) error {
	m.Called.EnsureActionSecretCalled = append(m.Called.EnsureActionSecretCalled,
		ActionCall{Scope: scope, Name: name, Value: value})
	return m.actionError()
}

func (m *ForgejoMock) DeleteActionSecret(_ context.Context, scope forgejo.ActionScope, name string) error {
	m.Called.DeleteActionSecretCalled = append(m.Called.DeleteActionSecretCalled,
		ActionCall{Scope: scope, Name: name})
	return m.actionError()
}

// EnsureActionVariable mimics the real read-before-write behaviour: it reports
// changed=false when the seeded value already matches.
func (m *ForgejoMock) EnsureActionVariable(_ context.Context, scope forgejo.ActionScope, name, value string) (bool, error) {
	m.Called.EnsureActionVariableCalled = append(m.Called.EnsureActionVariableCalled,
		ActionCall{Scope: scope, Name: name, Value: value})
	if err := m.actionError(); err != nil {
		return false, err
	}
	path, _ := scope.ScopePath()
	key := path + "/" + name
	if current, ok := m.Called.ActionVariableValues[key]; ok && current == value {
		return false, nil
	}
	if m.Called.ActionVariableValues == nil {
		m.Called.ActionVariableValues = map[string]string{}
	}
	m.Called.ActionVariableValues[key] = value
	return true, nil
}

func (m *ForgejoMock) DeleteActionVariable(_ context.Context, scope forgejo.ActionScope, name string) error {
	m.Called.DeleteActionVariableCalled = append(m.Called.DeleteActionVariableCalled,
		ActionCall{Scope: scope, Name: name})
	if err := m.actionError(); err != nil {
		return err
	}
	path, _ := scope.ScopePath()
	delete(m.Called.ActionVariableValues, path+"/"+name)
	return nil
}

// actionError returns the Actions-specific error if set, otherwise the generic one.
func (m *ForgejoMock) actionError() error {
	if m.Called.ActionSecretError != nil {
		return m.Called.ActionSecretError
	}
	return m.Called.Error
}

func (m *ForgejoMock) DeleteOrg(_ context.Context, name string) error {
	m.Called.DeleteOrgCalled = append(m.Called.DeleteOrgCalled, name)
	return m.Called.Error
}

func (m *ForgejoMock) DeleteTeam(_ context.Context, orgName, teamName string) error {
	m.Called.DeleteTeamCalled = append(m.Called.DeleteTeamCalled, struct{ Org, Team string }{orgName, teamName})
	return m.Called.Error
}

func (m *ForgejoMock) DeleteRepo(_ context.Context, orgName, repoName string) error {
	m.Called.DeleteRepoCalled = append(m.Called.DeleteRepoCalled, struct{ Org, Repo string }{orgName, repoName})
	return m.Called.Error
}

func (m *ForgejoMock) EnsureCollaborator(_ context.Context, owner, repo, _, _ string) error {
	m.Called.RepoSubresourceCalls = append(m.Called.RepoSubresourceCalls, owner+"/"+repo)
	return nil
}

func (m *ForgejoMock) RemoveCollaborator(_ context.Context, owner, repo, _ string) error {
	m.Called.RepoSubresourceCalls = append(m.Called.RepoSubresourceCalls, owner+"/"+repo)
	return nil
}

func (m *ForgejoMock) ListCollaborators(_ context.Context, owner, repo string) ([]string, error) {
	m.Called.RepoSubresourceCalls = append(m.Called.RepoSubresourceCalls, owner+"/"+repo)
	return nil, nil
}

func (m *ForgejoMock) DeleteUser(_ context.Context, _ string) error {
	return nil
}

func (m *ForgejoMock) EnsureRepoWebhook(_ context.Context, _, _ string, spec forgejo.WebhookSpec) (int64, error) {
	m.Called.WebhookSpecs = append(m.Called.WebhookSpecs, spec)
	return 1, nil
}

func (m *ForgejoMock) EnsureOrgWebhook(_ context.Context, _ string, spec forgejo.WebhookSpec) (int64, error) {
	m.Called.WebhookSpecs = append(m.Called.WebhookSpecs, spec)
	return 1, nil
}

func (m *ForgejoMock) DeleteRepoWebhook(_ context.Context, _, _ string, _ int64) error {
	return nil
}

func (m *ForgejoMock) DeleteOrgWebhook(_ context.Context, _ string, _ int64) error {
	return nil
}

func (m *ForgejoMock) EnsureSystemWebhook(_ context.Context, spec forgejo.WebhookSpec) (int64, error) {
	m.Called.WebhookSpecs = append(m.Called.WebhookSpecs, spec)
	m.Called.SystemWebhooks++
	return 7, nil
}

func (m *ForgejoMock) DeleteSystemWebhook(_ context.Context, hookID int64) error {
	m.Called.SystemWebhooksDeleted = append(m.Called.SystemWebhooksDeleted, hookID)
	return nil
}

// --- OAuth2 applications ---

// FindOAuthApp looks the application up by name within the owner's account. Like
// Forgejo, the returned copy carries no client secret.
func (m *ForgejoMock) FindOAuthApp(_ context.Context, owner, name string) (*forgejo.OAuthApp, error) {
	if err := m.oauthErr(); err != nil {
		return nil, err
	}
	for _, owned := range m.Called.OAuthApps {
		if owned.Owner == owner && owned.App.Name == name {
			return redactOAuthSecret(owned.App), nil
		}
	}
	return nil, nil
}

// GetOAuthApp looks the application up by ID, returning nil when it is gone or
// owned by a different account.
func (m *ForgejoMock) GetOAuthApp(_ context.Context, owner string, id int64) (*forgejo.OAuthApp, error) {
	if err := m.oauthErr(); err != nil {
		return nil, err
	}
	owned, ok := m.Called.OAuthApps[id]
	if !ok || owned.Owner != owner {
		return nil, nil
	}
	return redactOAuthSecret(owned.App), nil
}

// CreateOAuthApp registers a new application and returns it with a client secret.
func (m *ForgejoMock) CreateOAuthApp(_ context.Context, owner string, spec forgejo.OAuthAppSpec) (forgejo.OAuthApp, error) {
	if err := m.oauthErr(); err != nil {
		return forgejo.OAuthApp{}, err
	}
	m.Called.CreateOAuthAppCalled = append(m.Called.CreateOAuthAppCalled, OAuthAppCreate{Owner: owner, Spec: spec})
	m.Called.oauthAppSeq++
	id := m.Called.oauthAppSeq
	app := forgejo.OAuthApp{
		ID:                 id,
		Name:               spec.Name,
		ClientID:           fmt.Sprintf("client-%d", id),
		ClientSecret:       m.nextOAuthSecret(),
		RedirectURIs:       append([]string(nil), spec.RedirectURIs...),
		ConfidentialClient: spec.ConfidentialClient,
	}
	m.storeOAuthApp(owner, app)
	return app, nil
}

// UpdateOAuthApp rewrites the registration and regenerates the client secret,
// exactly as Forgejo's PATCH does.
func (m *ForgejoMock) UpdateOAuthApp(_ context.Context, owner string, id int64, spec forgejo.OAuthAppSpec) (forgejo.OAuthApp, error) {
	if err := m.oauthErr(); err != nil {
		return forgejo.OAuthApp{}, err
	}
	m.Called.UpdateOAuthAppCalled = append(m.Called.UpdateOAuthAppCalled, OAuthAppCall{Owner: owner, ID: id, Spec: spec})
	owned, ok := m.Called.OAuthApps[id]
	if !ok || owned.Owner != owner {
		return forgejo.OAuthApp{}, fmt.Errorf("oauth2 application %d not found", id)
	}
	owned.App.Name = spec.Name
	owned.App.RedirectURIs = append([]string(nil), spec.RedirectURIs...)
	owned.App.ConfidentialClient = spec.ConfidentialClient
	owned.App.ClientSecret = m.nextOAuthSecret()
	m.storeOAuthApp(owner, owned.App)
	return owned.App, nil
}

// DeleteOAuthApp removes the application; deleting a missing one, or one owned by
// another account, is not an error.
func (m *ForgejoMock) DeleteOAuthApp(_ context.Context, owner string, id int64) error {
	if err := m.oauthErr(); err != nil {
		return err
	}
	m.Called.DeleteOAuthAppCalled = append(m.Called.DeleteOAuthAppCalled, OAuthAppDelete{Owner: owner, ID: id})
	if owned, ok := m.Called.OAuthApps[id]; ok && owned.Owner == owner {
		delete(m.Called.OAuthApps, id)
	}
	return nil
}

func (m *ForgejoMock) oauthErr() error {
	if m.Called.OAuthAppError != nil {
		return m.Called.OAuthAppError
	}
	return m.Called.Error
}

func (m *ForgejoMock) nextOAuthSecret() string {
	m.Called.oauthSecretSeq++
	return fmt.Sprintf("secret-%d", m.Called.oauthSecretSeq)
}

func (m *ForgejoMock) storeOAuthApp(owner string, app forgejo.OAuthApp) {
	if m.Called.OAuthApps == nil {
		m.Called.OAuthApps = map[int64]OwnedOAuthApp{}
	}
	m.Called.OAuthApps[app.ID] = OwnedOAuthApp{Owner: owner, App: app}
}

// redactOAuthSecret models Forgejo returning an empty client_secret on reads.
func redactOAuthSecret(app forgejo.OAuthApp) *forgejo.OAuthApp {
	app.ClientSecret = ""
	return &app
}

func (m *ForgejoMock) SetUserPolicy(_ context.Context, user forgejo.UserAccount, policy forgejo.UserPolicy) error {
	m.Called.SetUserPolicyCalled = true
	m.Called.SetUserPolicyArgs = policy
	return m.Called.Error
}

func (m *ForgejoMock) ListPushMirrors(_ context.Context, owner, repo string) ([]forgejo.PushMirrorState, error) {
	m.Called.RepoSubresourceCalls = append(m.Called.RepoSubresourceCalls, owner+"/"+repo)
	return m.Called.PushMirrors, m.Called.Error
}

func (m *ForgejoMock) CreatePushMirror(_ context.Context, owner, repo string, spec forgejo.PushMirrorSpec) (forgejo.PushMirrorState, error) {
	m.Called.RepoSubresourceCalls = append(m.Called.RepoSubresourceCalls, owner+"/"+repo)
	m.Called.PushMirrorsCreated = append(m.Called.PushMirrorsCreated, spec)
	if m.Called.PushMirrorError != nil {
		return forgejo.PushMirrorState{}, m.Called.PushMirrorError
	}
	// Forgejo stores the address without its user part.
	address := spec.RemoteAddress
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		u.User = nil
		address = u.String()
	}
	state := forgejo.PushMirrorState{
		RemoteAddress: address,
		RemoteName:    "mirror-" + spec.RemoteAddress,
		Interval:      spec.Interval,
		SyncOnCommit:  spec.SyncOnCommit,
		BranchFilter:  spec.BranchFilter,
	}
	if spec.UseSSH {
		// Forgejo generates the key; each mirror gets its own.
		state.PublicKey = fmt.Sprintf("ssh-ed25519 AAAA-generated-%d", len(m.Called.PushMirrorsCreated))
	}
	return state, m.Called.Error
}

func (m *ForgejoMock) DeletePushMirror(_ context.Context, _, _, remoteName string) error {
	m.Called.PushMirrorsDeleted = append(m.Called.PushMirrorsDeleted, remoteName)
	return m.Called.Error
}

func (m *ForgejoMock) ListDeployKeys(_ context.Context, owner, repo string) ([]forgejo.DeployKeyState, error) {
	m.Called.RepoSubresourceCalls = append(m.Called.RepoSubresourceCalls, owner+"/"+repo)
	return m.Called.DeployKeys, m.Called.Error
}

func (m *ForgejoMock) CreateDeployKey(_ context.Context, owner, repo string, spec forgejo.DeployKeySpec) (forgejo.DeployKeyState, error) {
	m.Called.RepoSubresourceCalls = append(m.Called.RepoSubresourceCalls, owner+"/"+repo)
	m.Called.DeployKeysCreated = append(m.Called.DeployKeysCreated, spec)
	return forgejo.DeployKeyState{
		ID: int64(len(m.Called.DeployKeysCreated)), Title: spec.Title,
		PublicKey: spec.PublicKey, ReadOnly: spec.ReadOnly,
	}, m.Called.Error
}

func (m *ForgejoMock) DeleteDeployKey(_ context.Context, _, _ string, id int64) error {
	m.Called.DeployKeysDeleted = append(m.Called.DeployKeysDeleted, id)
	return m.Called.Error
}

func (m *ForgejoMock) ListRepoTeams(_ context.Context, owner, repo string) ([]forgejo.RepoTeamState, error) {
	m.Called.RepoSubresourceCalls = append(m.Called.RepoSubresourceCalls, owner+"/"+repo)
	return m.Called.RepoTeams, m.Called.Error
}

func (m *ForgejoMock) AddRepoTeam(_ context.Context, _, _, team string) error {
	m.Called.RepoTeamsAdded = append(m.Called.RepoTeamsAdded, team)
	return m.Called.Error
}

func (m *ForgejoMock) RemoveRepoTeam(_ context.Context, _, _, team string) error {
	m.Called.RepoTeamsRemoved = append(m.Called.RepoTeamsRemoved, team)
	return m.Called.Error
}

func (m *ForgejoMock) EnsureBranchProtection(_ context.Context, _, _ string, spec forgejo.BranchProtectionSpec) error {
	m.Called.BranchProtections = append(m.Called.BranchProtections, spec)
	return m.Called.Error
}

func (m *ForgejoMock) DeleteBranchProtection(_ context.Context, _, _, ruleName string) error {
	m.Called.BranchProtectionsDeleted = append(m.Called.BranchProtectionsDeleted, ruleName)
	return m.Called.Error
}

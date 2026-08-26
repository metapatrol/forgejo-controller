package mocks

import (
	"context"
	"fmt"

	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/woodpecker"
)

// ForgejoCalled tracks which methods were called.
type ForgejoCalled struct {
	EnsureOrgCalled            bool
	EnsureOrgSpec              forgejo.OrgSpec
	EnsureTeamCalled           bool
	EnsureTeamName             string
	EnsureTeamMembershipCalled bool
	EnsureTeamMembershipArgs   struct{ Org, Team, Username string }
	RemoveTeamMembershipCalled []struct{ Org, Team, Username string }
	EnsureRepoCalled           bool
	EnsureRepoSpec             forgejo.RepoSpec
	EnsureRepoResult           forgejo.RepoResult
	EnsureUserCalled           bool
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
	return false, m.Called.Error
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

func (m *ForgejoMock) CountAdmins(_ context.Context) (int, error) {
	m.Called.CountAdminsCalled = true
	return m.Called.CountAdminsResult, m.Called.Error
}

func (m *ForgejoMock) EnsureOrg(_ context.Context, spec forgejo.OrgSpec) error {
	m.Called.EnsureOrgCalled = true
	m.Called.EnsureOrgSpec = spec
	return m.Called.Error
}

func (m *ForgejoMock) EnsureTeam(_ context.Context, _, teamName, _ string, _ []string, _ *bool) (int64, error) {
	m.Called.EnsureTeamCalled = true
	m.Called.EnsureTeamName = teamName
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

func (m *ForgejoMock) ArchiveRepo(_ context.Context, _, _ string) error {
	return m.Called.Error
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

// WoodpeckerMock implements woodpecker.Interface for testing.
type WoodpeckerMock struct {
	EnsureActiveError        error
	EnsureActiveCalled       bool
	EnsureSecretCalled       bool
	EnsureSecretError        error
	SecretName               string
	SecretValue              string
	OrgID                    int64
	RepoID                   int64
	EnsureGlobalSecretCalled bool
	EnsureGlobalSecretError  error
	EnsureGlobalSecretEvents []string
	DeleteGlobalSecretCalled []string
	DeleteGlobalSecretError  error
	EnsureUserCalled         bool
	EnsureUserLogin          string
	EnsureUserCreated        bool
	EnsureUserError          error
	DeleteUserCalled         []string
	DeleteUserError          error
}

var _ woodpecker.Interface = (*WoodpeckerMock)(nil)

func (m *WoodpeckerMock) EnsureRepoActive(_ context.Context, _ string, _ int64) error {
	m.EnsureActiveCalled = true
	return m.EnsureActiveError
}

func (m *WoodpeckerMock) EnsureRepoInactive(_ context.Context, _, _ string) error {
	return nil
}

func (m *WoodpeckerMock) EnsureSecret(target woodpecker.SecretTarget, name, value string, events []string) error {
	m.EnsureSecretCalled = true
	m.SecretName = name
	m.SecretValue = value
	return m.EnsureSecretError
}

func (m *WoodpeckerMock) OrgIDByName(_ string) (int64, error) {
	return m.OrgID, nil
}

func (m *WoodpeckerMock) RepoIDByName(_ string) (int64, error) {
	return m.RepoID, nil
}

func (m *WoodpeckerMock) EnsureGlobalSecret(name, value string, events []string) error {
	m.EnsureGlobalSecretCalled = true
	m.SecretName = name
	m.SecretValue = value
	m.EnsureGlobalSecretEvents = events
	return m.EnsureGlobalSecretError
}

func (m *WoodpeckerMock) DeleteGlobalSecret(name string) error {
	m.DeleteGlobalSecretCalled = append(m.DeleteGlobalSecretCalled, name)
	return m.DeleteGlobalSecretError
}

func (m *ForgejoMock) EnsureCollaborator(_ context.Context, _, _, _, _ string) error {
	return nil
}

func (m *ForgejoMock) RemoveCollaborator(_ context.Context, _, _, _ string) error {
	return nil
}

func (m *ForgejoMock) ListCollaborators(_ context.Context, _, _ string) ([]string, error) {
	return nil, nil
}

func (m *ForgejoMock) DeleteUser(_ context.Context, _ string) error {
	return nil
}

func (m *WoodpeckerMock) EnsureCron(repoID int64, name, schedule, branch string) (int64, error) {
	return 1, nil
}

func (m *WoodpeckerMock) DeleteCron(repoID, cronID int64) error {
	return nil
}

func (m *WoodpeckerMock) EnsureUser(_ context.Context, login string) (bool, error) {
	m.EnsureUserCalled = true
	m.EnsureUserLogin = login
	return m.EnsureUserCreated, m.EnsureUserError
}

func (m *WoodpeckerMock) DeleteUser(_ context.Context, login string) error {
	m.DeleteUserCalled = append(m.DeleteUserCalled, login)
	return m.DeleteUserError
}

func (m *ForgejoMock) EnsureRepoWebhook(_ context.Context, _, _ string, _ forgejo.WebhookSpec) (int64, error) {
	return 1, nil
}

func (m *ForgejoMock) EnsureOrgWebhook(_ context.Context, _ string, _ forgejo.WebhookSpec) (int64, error) {
	return 1, nil
}

func (m *ForgejoMock) DeleteRepoWebhook(_ context.Context, _, _ string, _ int64) error {
	return nil
}

func (m *ForgejoMock) DeleteOrgWebhook(_ context.Context, _ string, _ int64) error {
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

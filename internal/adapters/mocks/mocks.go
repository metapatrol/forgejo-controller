package mocks

import (
	"context"

	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/woodpecker"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/zot"
)

// ForgejoCalled tracks which methods were called.
type ForgejoCalled struct {
	EnsureOrgCalled              bool
	EnsureOrgSpec                forgejo.OrgSpec
	EnsureTeamCalled             bool
	EnsureTeamName               string
	SyncNamedTeamMembersCalled   bool
	EnsureTeamMembershipCalled   bool
	EnsureRepoCalled             bool
	EnsureRepoSpec               forgejo.RepoSpec
	EnsureRepoResult             forgejo.RepoResult
	EnsureUserCalled             bool
	EnsureOrgMembershipCalled    bool
	EnsureSSHKeyCalled           bool
	Error                        error
	DeleteOrgCalled              []string
	DeleteTeamCalled             []struct{ Org, Team string }
	DeleteRepoCalled             []struct{ Org, Repo string }
	RemoveOrgMemberCalled        []struct{ Org, Username string }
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

func (m *ForgejoMock) EnsureOrgMembership(_ context.Context, _, _ string) error {
	m.Called.EnsureOrgMembershipCalled = true
	return m.Called.Error
}

func (m *ForgejoMock) EnsureSSHKey(_ context.Context, _, _, _ string) error {
	m.Called.EnsureSSHKeyCalled = true
	return m.Called.Error
}

func (m *ForgejoMock) RemoveOrgMember(_ context.Context, org, username string) error {
	m.Called.RemoveOrgMemberCalled = append(m.Called.RemoveOrgMemberCalled, struct{ Org, Username string }{org, username})
	return m.Called.Error
}

func (m *ForgejoMock) EnsureOrg(_ context.Context, spec forgejo.OrgSpec) error {
	m.Called.EnsureOrgCalled = true
	m.Called.EnsureOrgSpec = spec
	return m.Called.Error
}

func (m *ForgejoMock) SyncOrgMembers(_ context.Context, _ string, _ []forgejo.OrgMember) error {
	return m.Called.Error
}

func (m *ForgejoMock) EnsureTeam(_ context.Context, _, teamName, _ string, _ []string, _ *bool) (int64, error) {
	m.Called.EnsureTeamCalled = true
	m.Called.EnsureTeamName = teamName
	return 1, m.Called.Error
}

func (m *ForgejoMock) SyncNamedTeamMembers(_ context.Context, _, _ string, _ []string) error {
	m.Called.SyncNamedTeamMembersCalled = true
	return m.Called.Error
}

func (m *ForgejoMock) EnsureTeamMembership(_ context.Context, _, _, _ string) error {
	m.Called.EnsureTeamMembershipCalled = true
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
	DeleteGlobalSecretCalled []string
	DeleteGlobalSecretError  error
	EnsureUserCalled         bool
	EnsureUserLogin          string
	EnsureUserCreated        bool
	EnsureUserError          error
	DeleteUserCalled         []string
	DeleteUserError          error
	ObtainTokenResult        string
	ObtainTokenError         error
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
	return m.EnsureGlobalSecretError
}

func (m *WoodpeckerMock) DeleteGlobalSecret(name string) error {
	m.DeleteGlobalSecretCalled = append(m.DeleteGlobalSecretCalled, name)
	return m.DeleteGlobalSecretError
}

// ZotMock implements zot.Interface for testing.
type ZotMock struct {
	// CreateAPIKeyResult is returned by CreateAPIKey (apiKey, keyID).
	CreateAPIKeyResult struct {
		APIKey string
		KeyID  string
	}
	// CreateAPIKeyError is returned by CreateAPIKey if set.
	CreateAPIKeyError error
	// CreateAPIKeyCalled is set to true when CreateAPIKey is called.
	CreateAPIKeyCalled bool
	// LastLabel is the label passed to the last CreateAPIKey call.
	LastLabel string

	// ListAPIKeysResult is returned by ListAPIKeys.
	ListAPIKeysResult []zot.APIKey
	// ListAPIKeysError is returned by ListAPIKeys if set.
	ListAPIKeysError error

	// RevokeAPIKeyError is returned by RevokeAPIKey if set.
	RevokeAPIKeyError error
	// RevokeAPIKeyCalled is set to true when RevokeAPIKey is called.
	RevokeAPIKeyCalled bool
	// LastRevokedKeyID is the keyID passed to the last RevokeAPIKey call.
	LastRevokedKeyID string
}

var _ zot.Interface = (*ZotMock)(nil)

func (m *ZotMock) CreateAPIKey(_ context.Context, label string) (string, string, error) {
	m.CreateAPIKeyCalled = true
	m.LastLabel = label
	return m.CreateAPIKeyResult.APIKey, m.CreateAPIKeyResult.KeyID, m.CreateAPIKeyError
}

func (m *ZotMock) ListAPIKeys(_ context.Context) ([]zot.APIKey, error) {
	return m.ListAPIKeysResult, m.ListAPIKeysError
}

func (m *ZotMock) RevokeAPIKey(_ context.Context, keyID string) error {
	m.RevokeAPIKeyCalled = true
	m.LastRevokedKeyID = keyID
	return m.RevokeAPIKeyError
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

func (m *WoodpeckerMock) ObtainToken(_ context.Context, _, _ string) (string, error) {
	return m.ObtainTokenResult, m.ObtainTokenError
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

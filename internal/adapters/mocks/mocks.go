package mocks

import (
	"context"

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
	ListUserPATsResult []forgejo.UserPAT
	Error              error
	DeleteOrgCalled    []string
	DeleteTeamCalled   []struct{ Org, Team string }
	DeleteRepoCalled   []struct{ Org, Repo string }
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

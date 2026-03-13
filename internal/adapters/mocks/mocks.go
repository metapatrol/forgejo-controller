package mocks

import (
	"context"

	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mattermost"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/woodpecker"
)

// ForgejoCalled tracks which methods were called.
type ForgejoCalled struct {
	EnsureOrgCalled            bool
	EnsureOrgSpec              forgejo.OrgSpec
	EnsureTeamCalled           bool
	SyncNamedTeamMembersCalled bool
	EnsureRepoCalled           bool
	EnsureRepoSpec             forgejo.RepoSpec
	EnsureRepoResult           forgejo.RepoResult
	EnsureUserCalled           bool
	EnsureOrgMembershipCalled  bool
	EnsureSSHKeyCalled         bool
	Error                      error
	DeleteOrgCalled            []string
	DeleteTeamCalled           []struct{ Org, Team string }
	DeleteRepoCalled           []struct{ Org, Repo string }
	RemoveOrgMemberCalled      []struct{ Org, Username string }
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

func (m *ForgejoMock) EnsureTeam(_ context.Context, _, _, _ string) (int64, error) {
	m.Called.EnsureTeamCalled = true
	return 1, m.Called.Error
}

func (m *ForgejoMock) SyncNamedTeamMembers(_ context.Context, _, _ string, _ []string) error {
	m.Called.SyncNamedTeamMembersCalled = true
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
	EnsureActiveError    error
	EnsureActiveCalled   bool
	EnsureSecretCalled   bool
	EnsureSecretError    error
	SecretName           string
	SecretValue          string
	OrgID                int64
	RepoID               int64
}

var _ woodpecker.Interface = (*WoodpeckerMock)(nil)

func (m *WoodpeckerMock) EnsureRepoActive(_ context.Context, _ string, _ int64) error {
	m.EnsureActiveCalled = true
	return m.EnsureActiveError
}

func (m *WoodpeckerMock) EnsureRepoInactive(_ context.Context, _, _ string) error {
	return nil
}

func (m *WoodpeckerMock) EnsureSecret(target woodpecker.SecretTarget, name, value string) error {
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

// MattermostMock implements mattermost.Client for testing.
type MattermostMock struct {
	Error                      error
	UserID                     string
	EnsureUserCalled           bool
	EnsureTeamMembershipCalled bool
	DeactivateUserCalled       []string
}

var _ mattermost.Client = (*MattermostMock)(nil)

func (m *MattermostMock) EnsureUser(_ context.Context, _ mattermost.UserSpec) (string, error) {
	m.EnsureUserCalled = true
	return m.UserID, m.Error
}

func (m *MattermostMock) EnsureTeamMembership(_ context.Context, _, _ string) error {
	m.EnsureTeamMembershipCalled = true
	return m.Error
}

func (m *MattermostMock) EnsureChannelMembership(_ context.Context, _, _, _ string) error {
	return m.Error
}

func (m *MattermostMock) RemoveChannelMember(_ context.Context, _, _ string) error {
	return m.Error
}

func (m *MattermostMock) DeactivateUser(_ context.Context, userID string) error {
	m.DeactivateUserCalled = append(m.DeactivateUserCalled, userID)
	return m.Error
}

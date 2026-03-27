package forgejo

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"code.gitea.io/sdk/gitea"
)

// OrgSpec describes the desired state of a Forgejo organization.
type OrgSpec struct {
	Name        string
	DisplayName string
	Visibility  string // "public", "limited", "private"
}

// OrgMember describes a member and their desired role in the org.
type OrgMember struct {
	Username string
	Owner    bool // true = Owners team, false = regular member team
}

// EnsureOrg creates or updates a Forgejo organization to match the desired spec.
func (c *GiteaClient) EnsureOrg(_ context.Context, spec OrgSpec) error {
	_, resp, err := c.inner.GetOrg(spec.Name)
	if err != nil && (resp == nil || resp.StatusCode != http.StatusNotFound) {
		return fmt.Errorf("getting org %s: %w", spec.Name, err)
	}

	visibility := gitea.VisibleType(spec.Visibility)

	if resp != nil && resp.StatusCode == http.StatusNotFound {
		_, _, err := c.inner.CreateOrg(gitea.CreateOrgOption{
			Name:       spec.Name,
			FullName:   spec.DisplayName,
			Visibility: visibility,
		})
		if err != nil {
			return fmt.Errorf("creating org %s: %w", spec.Name, err)
		}
		return nil
	}

	// Org exists — sync display name and visibility
	if _, err := c.inner.EditOrg(spec.Name, gitea.EditOrgOption{
		FullName:   spec.DisplayName,
		Visibility: visibility,
	}); err != nil {
		return fmt.Errorf("updating org %s: %w", spec.Name, err)
	}
	return nil
}

// SyncOrgMembers ensures org membership matches the desired list via the Owners team.
// Members not in the desired list are removed; missing members are added.
func (c *GiteaClient) SyncOrgMembers(ctx context.Context, orgName string, desired []OrgMember) error {
	// Find the Owners team
	teams, _, err := c.inner.ListOrgTeams(orgName, gitea.ListTeamsOptions{})
	if err != nil {
		return fmt.Errorf("listing teams for org %s: %w", orgName, err)
	}

	var ownersTeamID int64
	var membersTeamID int64
	for _, t := range teams {
		switch t.Name {
		case "Owners":
			ownersTeamID = t.ID
		case "Members":
			membersTeamID = t.ID
		}
	}

	// Build desired sets
	desiredOwners := map[string]bool{}
	desiredMembers := map[string]bool{}
	for _, m := range desired {
		if m.Owner {
			desiredOwners[m.Username] = true
		} else {
			desiredMembers[m.Username] = true
		}
	}

	// Sync Owners team
	if ownersTeamID != 0 {
		if err := c.syncTeamMembers(ctx, ownersTeamID, desiredOwners); err != nil {
			return fmt.Errorf("syncing owners team: %w", err)
		}
	}

	// Sync Members team (if it exists)
	if membersTeamID != 0 {
		if err := c.syncTeamMembers(ctx, membersTeamID, desiredMembers); err != nil {
			return fmt.Errorf("syncing members team: %w", err)
		}
	}

	return nil
}

// permissionToAccessMode maps a ForgeTeam permission string to the Gitea AccessMode.
func permissionToAccessMode(perm string) gitea.AccessMode {
	switch perm {
	case "write":
		return gitea.AccessModeWrite
	case "admin":
		return gitea.AccessModeAdmin
	case "owner":
		return gitea.AccessModeOwner
	default:
		return gitea.AccessModeRead
	}
}

// EnsureTeam ensures a named team exists in the given org with the given permission.
// Returns the team ID.
func (c *GiteaClient) EnsureTeam(_ context.Context, orgName, teamName, permission string, units []string, includesAllRepos *bool) (int64, error) {
	teams, _, err := c.inner.ListOrgTeams(orgName, gitea.ListTeamsOptions{ListOptions: gitea.ListOptions{PageSize: 50}})
	if err != nil {
		return 0, fmt.Errorf("listing teams for org %s: %w", orgName, err)
	}

	access := permissionToAccessMode(permission)
	repoUnits := toRepoUnitTypes(units)

	for _, t := range teams {
		if t.Name == teamName {
			// Team exists — sync permission if changed
			if t.Permission != access {
				if _, err := c.inner.EditTeam(t.ID, gitea.EditTeamOption{
					Name:       teamName,
					Permission: access,
					Units:      repoUnits,
				}); err != nil {
					return 0, fmt.Errorf("updating team %s permission: %w", teamName, err)
				}
			}
			return t.ID, nil
		}
	}

	// Create team
	opt := gitea.CreateTeamOption{
		Name:       teamName,
		Permission: access,
		Units:      repoUnits,
	}
	if includesAllRepos != nil {
		opt.IncludesAllRepositories = *includesAllRepos
	} else {
		opt.IncludesAllRepositories = true // default
	}
	team, _, err := c.inner.CreateTeam(orgName, opt)
	if err != nil {
		// Handle "already exists" as idempotent — the team was created concurrently or already
		// existed before this reconcile loop ran. Try to retrieve the ID, but even if we can't,
		// return nil so the reconciler does not get stuck in an error loop.
		if strings.Contains(err.Error(), "already exists") {
			teams2, _, listErr := c.inner.ListOrgTeams(orgName, gitea.ListTeamsOptions{ListOptions: gitea.ListOptions{PageSize: 50}})
			if listErr == nil {
				for _, t := range teams2 {
					if t.Name == teamName {
						return t.ID, nil
					}
				}
			}
			// Team exists in Forgejo but we couldn't retrieve its ID — treat as success.
			// The caller (EnsureTeam) discards the ID; SyncNamedTeamMembers does its own lookup.
			return 0, nil
		}
		return 0, fmt.Errorf("creating team %s in org %s: %w", teamName, orgName, err)
	}
	return team.ID, nil
}

// SyncNamedTeamMembers ensures a named team in the given org has exactly the desired members.
func (c *GiteaClient) SyncNamedTeamMembers(ctx context.Context, orgName, teamName string, members []string) error {
	teams, _, err := c.inner.ListOrgTeams(orgName, gitea.ListTeamsOptions{})
	if err != nil {
		return fmt.Errorf("listing teams for org %s: %w", orgName, err)
	}

	var teamID int64
	for _, t := range teams {
		if t.Name == teamName {
			teamID = t.ID
			break
		}
	}
	if teamID == 0 {
		return fmt.Errorf("team %s not found in org %s", teamName, orgName)
	}

	desired := make(map[string]bool, len(members))
	for _, m := range members {
		desired[m] = true
	}
	return c.syncTeamMembers(ctx, teamID, desired)
}

// EnsureTeamMembership adds a single user to the named team in the given org (idempotent).
func (c *GiteaClient) EnsureTeamMembership(_ context.Context, orgName, teamName, username string) error {
	teams, _, err := c.inner.ListOrgTeams(orgName, gitea.ListTeamsOptions{})
	if err != nil {
		return fmt.Errorf("listing teams for org %s: %w", orgName, err)
	}

	var teamID int64
	for _, t := range teams {
		if t.Name == teamName {
			teamID = t.ID
			break
		}
	}
	if teamID == 0 {
		return fmt.Errorf("team %s not found in org %s", teamName, orgName)
	}

	if _, err := c.inner.AddTeamMember(teamID, username); err != nil {
		return fmt.Errorf("adding %s to team %s in org %s: %w", username, teamName, orgName, err)
	}
	return nil
}

// DeleteOrg deletes a Forgejo organization by name.
// DeleteUser deletes a Forgejo user by username (admin operation).
func (c *GiteaClient) DeleteUser(_ context.Context, username string) error {
	_, err := c.inner.AdminDeleteUser(username)
	if err != nil {
		return fmt.Errorf("deleting user %q: %w", username, err)
	}
	return nil
}

func (c *GiteaClient) DeleteOrg(_ context.Context, name string) error {
	_, err := c.inner.DeleteOrg(name)
	if err != nil {
		return fmt.Errorf("deleting org %s: %w", name, err)
	}
	return nil
}

// DeleteTeam finds a named team in the given org and deletes it.
func (c *GiteaClient) DeleteTeam(_ context.Context, orgName, teamName string) error {
	teams, _, err := c.inner.ListOrgTeams(orgName, gitea.ListTeamsOptions{})
	if err != nil {
		return fmt.Errorf("listing teams for org %s: %w", orgName, err)
	}

	for _, t := range teams {
		if t.Name == teamName {
			if _, err := c.inner.DeleteTeam(t.ID); err != nil {
				return fmt.Errorf("deleting team %s in org %s: %w", teamName, orgName, err)
			}
			return nil
		}
	}
	// Team not found — nothing to delete
	return nil
}

// DeleteRepo deletes a Forgejo repository from an organization.
func (c *GiteaClient) DeleteRepo(_ context.Context, orgName, repoName string) error {
	_, err := c.inner.DeleteRepo(orgName, repoName)
	if err != nil {
		return fmt.Errorf("deleting repo %s/%s: %w", orgName, repoName, err)
	}
	return nil
}

// syncTeamMembers ensures a specific team has exactly the desired members.
func (c *GiteaClient) syncTeamMembers(_ context.Context, teamID int64, desired map[string]bool) error {
	current, _, err := c.inner.ListTeamMembers(teamID, gitea.ListTeamMembersOptions{})
	if err != nil {
		return fmt.Errorf("listing team members for team %d: %w", teamID, err)
	}

	currentMap := make(map[string]bool, len(current))
	for _, u := range current {
		currentMap[u.UserName] = true
	}

	// Add missing members
	for username := range desired {
		if !currentMap[username] {
			if _, err := c.inner.AddTeamMember(teamID, username); err != nil {
				return fmt.Errorf("adding %s to team %d: %w", username, teamID, err)
			}
		}
	}

	// Remove members not in desired set
	for _, u := range current {
		if !desired[u.UserName] {
			if _, err := c.inner.RemoveTeamMember(teamID, u.UserName); err != nil {
				return fmt.Errorf("removing %s from team %d: %w", u.UserName, teamID, err)
			}
		}
	}

	return nil
}

// toRepoUnitTypes converts string unit names to Gitea RepoUnitType.
// Defaults to standard units if input is empty.
func toRepoUnitTypes(units []string) []gitea.RepoUnitType {
	if len(units) == 0 {
		return []gitea.RepoUnitType{
			gitea.RepoUnitCode,
			gitea.RepoUnitIssues,
			gitea.RepoUnitPulls,
			gitea.RepoUnitReleases,
			gitea.RepoUnitWiki,
		}
	}
	unitMap := map[string]gitea.RepoUnitType{
		"code":     gitea.RepoUnitCode,
		"issues":   gitea.RepoUnitIssues,
		"pulls":    gitea.RepoUnitPulls,
		"releases": gitea.RepoUnitReleases,
		"wiki":     gitea.RepoUnitWiki,
		"projects": gitea.RepoUnitProjects,
		"packages": gitea.RepoUnitPackages,
	}
	result := make([]gitea.RepoUnitType, 0, len(units))
	for _, u := range units {
		if t, ok := unitMap[u]; ok {
			result = append(result, t)
		}
	}
	return result
}

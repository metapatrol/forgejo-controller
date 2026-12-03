package forgejo

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"code.gitea.io/sdk/gitea"
)

// OrgSpec describes the desired state of a Forgejo organization.
// OrgResult reports what an organisation looks like after EnsureOrg.
type OrgResult struct {
	// Visibility as Forgejo has it, which may differ from the spec: Forgejo
	// accepts a visibility change on an existing organisation and does not make
	// it. The caller compares and reports rather than claiming success.
	Visibility string
}

type OrgSpec struct {
	Name        string
	DisplayName string
	Visibility  string // "public", "limited", "private"

	// The four fields Forgejo's edit clears when they are not sent. A nil
	// pointer means "leave whatever is there" — which is what adoption needs —
	// while a set one means the resource declares it.
	Description *string
	Website     *string
	Location    *string
	Email       *string
}

// EnsureOrg creates or updates a Forgejo organization to match the desired spec.
func (c *GiteaClient) EnsureOrg(_ context.Context, spec OrgSpec) (OrgResult, error) {
	current, resp, err := c.inner.GetOrg(spec.Name)
	if err != nil && (resp == nil || resp.StatusCode != http.StatusNotFound) {
		return OrgResult{}, fmt.Errorf("getting org %s: %w", spec.Name, err)
	}

	visibility := gitea.VisibleType(spec.Visibility)

	if resp != nil && resp.StatusCode == http.StatusNotFound {
		create := gitea.CreateOrgOption{
			Name:       spec.Name,
			FullName:   spec.DisplayName,
			Visibility: visibility,
		}
		if spec.Description != nil {
			create.Description = *spec.Description
		}
		if spec.Website != nil {
			create.Website = *spec.Website
		}
		if spec.Location != nil {
			create.Location = *spec.Location
		}
		if spec.Email != nil {
			create.Email = *spec.Email
		}
		created, _, err := c.inner.CreateOrg(create)
		if err != nil {
			return OrgResult{}, fmt.Errorf("creating org %s: %w", spec.Name, err)
		}
		if created != nil {
			return OrgResult{Visibility: created.Visibility}, nil
		}
		return OrgResult{Visibility: spec.Visibility}, nil
	}

	// The org exists, so this is an edit — and Forgejo's edit is a replace of
	// every field the option carries. EditOrgOption's Description, Email,
	// Website and Location are plain strings with no omitempty, so sending a
	// zero value wipes whatever was there. The controller does not manage those
	// four, so they are read back and carried through rather than cleared.
	//
	// It matters most when adopting an organisation that already existed: the
	// first reconcile would otherwise delete a description nobody asked it to
	// touch.
	//
	// Visibility is sent and Forgejo ignores it on edit — verified against the
	// API directly, not only through this client: a PATCH that changes it
	// answers 200 and leaves the organisation as it was. spec.visibility
	// therefore applies at creation and not after, so the result carries what
	// Forgejo actually has and the caller reports the difference instead of
	// reconciling for ever or, worse, claiming Ready.
	edit := gitea.EditOrgOption{
		FullName:   spec.DisplayName,
		Visibility: visibility,
	}
	if current != nil {
		edit.Description = current.Description
		edit.Website = current.Website
		edit.Location = current.Location
		edit.Email = current.Email
	}
	// A declared value replaces what is there; an undeclared one keeps it.
	if spec.Description != nil {
		edit.Description = *spec.Description
	}
	if spec.Website != nil {
		edit.Website = *spec.Website
	}
	if spec.Location != nil {
		edit.Location = *spec.Location
	}
	if spec.Email != nil {
		edit.Email = *spec.Email
	}
	if _, err := c.inner.EditOrg(spec.Name, edit); err != nil {
		return OrgResult{}, fmt.Errorf("updating org %s: %w", spec.Name, err)
	}
	if current != nil {
		return OrgResult{Visibility: current.Visibility}, nil
	}
	return OrgResult{}, nil
}

// permissionToAccessMode maps a Team permission string to the Gitea AccessMode.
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
func (c *GiteaClient) EnsureTeam(_ context.Context, spec TeamSpec) (int64, error) {
	orgName, teamName, permission, units, includesAllRepos := spec.Organization, spec.Name, spec.Permission, spec.Units, spec.IncludesAllRepositories
	teams, resp, err := c.inner.ListOrgTeams(orgName, gitea.ListTeamsOptions{ListOptions: gitea.ListOptions{PageSize: 50}})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return 0, fmt.Errorf("organization %q does not exist in Forgejo", orgName)
		}
		return 0, fmt.Errorf("listing teams for org %q: %w", orgName, err)
	}

	access := permissionToAccessMode(permission)
	repoUnits := toRepoUnitTypes(units)

	for _, t := range teams {
		if t.Name == teamName {
			// The edit used to fire only when the permission differed, so a
			// changed unit list or includesAllRepositories was never applied to
			// an existing team. Everything the spec declares is compared.
			edit := gitea.EditTeamOption{
				Name:                    teamName,
				Permission:              access,
				Units:                   repoUnits,
				Description:             &t.Description,
				IncludesAllRepositories: &t.IncludesAllRepositories,
				CanCreateOrgRepo:        &t.CanCreateOrgRepo,
			}
			changed := t.Permission != access || !sameUnits(t.Units, repoUnits)
			if spec.Description != nil && *spec.Description != t.Description {
				edit.Description = spec.Description
				changed = true
			}
			if includesAllRepos != nil && *includesAllRepos != t.IncludesAllRepositories {
				edit.IncludesAllRepositories = includesAllRepos
				changed = true
			}
			if spec.CanCreateOrgRepo != nil && *spec.CanCreateOrgRepo != t.CanCreateOrgRepo {
				edit.CanCreateOrgRepo = spec.CanCreateOrgRepo
				changed = true
			}
			if changed {
				if _, err := c.inner.EditTeam(t.ID, edit); err != nil {
					return 0, fmt.Errorf("updating team %s: %w", teamName, err)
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
	if spec.Description != nil {
		opt.Description = *spec.Description
	}
	if spec.CanCreateOrgRepo != nil {
		opt.CanCreateOrgRepo = *spec.CanCreateOrgRepo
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
			// The caller (EnsureTeam) discards the ID; SyncNamedMemberships does its own lookup.
			return 0, nil
		}
		return 0, fmt.Errorf("creating team %s in org %s: %w", teamName, orgName, err)
	}
	return team.ID, nil
}

// EnsureTeamMembership adds a single user to the named team in the given org (idempotent).
// Team membership in Forgejo is the authoritative grant of org membership.
func (c *GiteaClient) EnsureTeamMembership(_ context.Context, orgName, teamName, username string) error {
	teamID, err := c.findTeamID(orgName, teamName)
	if err != nil {
		return err
	}
	if _, err := c.inner.AddTeamMember(teamID, username); err != nil {
		return fmt.Errorf("adding %s to team %s in org %s: %w", username, teamName, orgName, err)
	}
	return nil
}

// RemoveTeamMembership removes a user from the named team (idempotent).
// If the team is gone or the user is not a member, returns nil.
func (c *GiteaClient) RemoveTeamMembership(_ context.Context, orgName, teamName, username string) error {
	teamID, err := c.findTeamID(orgName, teamName)
	if err != nil {
		// Team gone — nothing to remove.
		if strings.Contains(err.Error(), "not found in org") {
			return nil
		}
		return err
	}
	if _, err := c.inner.RemoveTeamMember(teamID, username); err != nil {
		// Forgejo returns 404 when the user is not currently a member — treat as success.
		if strings.Contains(err.Error(), "404") {
			return nil
		}
		return fmt.Errorf("removing %s from team %s in org %s: %w", username, teamName, orgName, err)
	}
	return nil
}

// findTeamID resolves the Forgejo team ID for a given org/team-name pair.
// Distinguishes "org does not exist" from "team does not exist in org" so that
// reconcilers can surface the actual root cause without leaking SDK internals.
func (c *GiteaClient) findTeamID(orgName, teamName string) (int64, error) {
	teams, resp, err := c.inner.ListOrgTeams(orgName, gitea.ListTeamsOptions{ListOptions: gitea.ListOptions{PageSize: 50}})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return 0, fmt.Errorf("organization %q does not exist in Forgejo", orgName)
		}
		return 0, fmt.Errorf("listing teams for org %q: %w", orgName, err)
	}
	for _, t := range teams {
		if t.Name == teamName {
			return t.ID, nil
		}
	}
	return 0, fmt.Errorf("team %q not found in org %q", teamName, orgName)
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

// TeamSpec is the desired state of a Forgejo team.
type TeamSpec struct {
	Organization            string
	Name                    string
	Permission              string
	Units                   []string
	IncludesAllRepositories *bool
	Description             *string
	CanCreateOrgRepo        *bool
}

// sameUnits compares two unit sets irrespective of order — Forgejo returns them
// in its own, so a plain slice comparison would report a change on every
// reconcile and edit the team forever.
func sameUnits(a, b []gitea.RepoUnitType) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[gitea.RepoUnitType]int, len(a))
	for _, x := range a {
		seen[x]++
	}
	for _, x := range b {
		seen[x]--
		if seen[x] < 0 {
			return false
		}
	}
	return true
}

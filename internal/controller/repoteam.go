package controller

import (
	"context"
	"errors"
	"fmt"
	"sort"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
)

// syncRepoTeams brings the organization teams that reach a repository in line
// with its spec.
//
// This is the one grant the controller could not express before: a team reached
// every repository in its organization or none, because spec.includesAllRepositories
// was the only lever. Naming a repository is the other half.
//
// Two kinds of access are deliberately left alone.
//
// A team with includesAllRepositories is here because it reaches every
// repository in the organization, and Forgejo will not let one repository opt
// out. Revoking it would be a request that either fails or fights the Team
// resource that asked for it, so it is recorded and not touched.
//
// A team this resource never granted is somebody else's — an older manifest, a
// hand in the web UI. Only what stands in status.teams is ever revoked. That
// makes adoption safe: a repository taken over by a CR keeps the access it
// arrived with until a spec actually names it, and from then on the manifest is
// the list.
func syncRepoTeams(
	ctx context.Context,
	c client.Client,
	forge fjAdapter.Client,
	repo *forgejov1alpha1.Repository,
	owner string,
	ownerIsUser bool,
) ([]forgejov1alpha1.RepositoryTeamStatus, error) {
	// Nothing asked for and nothing granted earlier: no reason to spend a call
	// on every reconcile of every repository that does not use this.
	if len(repo.Spec.Teams) == 0 && len(repo.Status.Teams) == 0 {
		return nil, nil
	}

	// Refused rather than ignored. A user's repository has no teams to grant,
	// and Forgejo answers the attempt with a 404 that reads like the repository
	// is missing — which sends the next person looking in the wrong place.
	if ownerIsUser {
		return repo.Status.Teams, fmt.Errorf(
			"spec.teams needs an organization: %q is a user, and a user's repository has no teams", owner)
	}

	// Collected, not returned at the first: one team that cannot be resolved is
	// no reason to leave the others ungranted.
	var problems []error

	// The previous status is handed back with the error rather than dropped. It
	// is the record of what this resource granted, and losing it to one failed
	// call would leave those grants unrevokable for good.
	current, err := forge.ListRepoTeams(ctx, owner, repo.ForgejoName())
	if err != nil {
		return repo.Status.Teams, err
	}
	have := make(map[string]fjAdapter.RepoTeamState, len(current))
	for _, t := range current {
		have[t.Name] = t
	}

	// desired maps the Forgejo team name to the Team resource it came from.
	desired := make(map[string]string, len(repo.Spec.Teams))

	// named is every teamRef the spec mentions, resolved or not. Revoking is
	// decided on this and not on desired: a team that is momentarily
	// unresolvable — not Ready yet, its resource briefly absent — must not cost
	// the repository the access it already has. Only taking it out of the
	// manifest does that.
	named := make(map[string]bool, len(repo.Spec.Teams))
	for _, want := range repo.Spec.Teams {
		named[want.TeamRef] = true
	}

	for _, want := range repo.Spec.Teams {
		var team forgejov1alpha1.Team
		key := client.ObjectKey{Namespace: repo.Namespace, Name: want.TeamRef}
		if err := c.Get(ctx, key, &team); err != nil {
			if apierrors.IsNotFound(err) {
				problems = append(problems, fmt.Errorf("team %q does not exist in this namespace", want.TeamRef))
				continue
			}
			problems = append(problems, fmt.Errorf("resolving team %q: %w", want.TeamRef, err))
			continue
		}
		if team.Spec.OrganizationRef != owner {
			problems = append(problems, fmt.Errorf(
				"team %q belongs to organization %q, and this repository is owned by %q",
				want.TeamRef, team.Spec.OrganizationRef, owner))
			continue
		}
		// A team that is not Ready does not exist in Forgejo yet, so granting it
		// would fail with a 404. This resolves by itself: the controller watches
		// Team, so the repository is reconciled again the moment it is created.
		if team.Status.Phase != phaseReady {
			problems = append(problems, fmt.Errorf(
				"team %q is not ready yet (%s)", want.TeamRef, team.Status.Phase))
			continue
		}
		desired[team.TeamName()] = want.TeamRef
	}

	out := make([]forgejov1alpha1.RepositoryTeamStatus, 0, len(desired))
	for name, ref := range desired {
		state, present := have[name]
		if !present {
			if err := forge.AddRepoTeam(ctx, owner, repo.ForgejoName(), name); err != nil {
				problems = append(problems, err)
				continue
			}
		}
		out = append(out, forgejov1alpha1.RepositoryTeamStatus{
			Name: name, TeamRef: ref, IncludesAllRepositories: state.IncludesAllRepositories,
		})
	}

	// Revoke what this resource granted and the spec no longer names.
	for _, granted := range repo.Status.Teams {
		if _, still := desired[granted.Name]; still {
			continue
		}
		if named[granted.TeamRef] {
			// Still asked for, just not resolvable right now. Keep it and let
			// the problem the resolution reported stand on its own.
			out = append(out, granted)
			continue
		}
		state, present := have[granted.Name]
		if !present {
			continue
		}
		if state.IncludesAllRepositories {
			continue
		}
		if err := forge.RemoveRepoTeam(ctx, owner, repo.ForgejoName(), granted.Name); err != nil {
			problems = append(problems, err)
		}
	}

	// Sorted, because the map above has no order and an unstable status.teams
	// would rewrite the resource on every reconcile.
	sortRepoTeamStatus(out)
	return out, errors.Join(problems...)
}

func sortRepoTeamStatus(in []forgejov1alpha1.RepositoryTeamStatus) {
	sort.Slice(in, func(i, j int) bool { return in[i].Name < in[j].Name })
}

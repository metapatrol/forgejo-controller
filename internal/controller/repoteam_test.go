package controller

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

// team is a Team resource in the state the repository needs to find it in.
func team(name, org string, ready bool) *forgejov1alpha1.Team {
	t := &forgejov1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name},
		Spec:       forgejov1alpha1.TeamSpec{OrganizationRef: org, Permission: "write"},
	}
	if ready {
		t.Status.Phase = phaseReady
	}
	return t
}

func repoWithTeams(refs ...string) *forgejov1alpha1.Repository {
	spec := forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef()}
	for _, r := range refs {
		spec.Teams = append(spec.Teams, forgejov1alpha1.RepositoryTeam{TeamRef: r})
	}
	return &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "payload"},
		Spec:       spec,
	}
}

// The grant this controller could not make before: a team on one repository
// rather than on all of them.
func TestRepoTeamIsGrantedAndOnlyOnce(t *testing.T) {
	ctx := context.Background()
	repo := repoWithTeams("reviewers")
	c := newOperatorFakeClient(repo, team("reviewers", "org", true))
	fg := &mocks.ForgejoMock{}

	got, err := syncRepoTeams(ctx, c, fg, repo, "org", false)
	require.NoError(t, err)
	assert.Equal(t, []string{"reviewers"}, fg.Called.RepoTeamsAdded)
	require.Len(t, got, 1)
	assert.Equal(t, "reviewers", got[0].Name)
	assert.Equal(t, "reviewers", got[0].TeamRef)

	// Second pass, Forgejo now reports it: nothing is asked for again.
	repo.Status.Teams = got
	fg.Called.RepoTeams = []forgejoAdapter.RepoTeamState{{Name: "reviewers"}}
	fg.Called.RepoTeamsAdded = nil
	_, err = syncRepoTeams(ctx, c, fg, repo, "org", false)
	require.NoError(t, err)
	assert.Empty(t, fg.Called.RepoTeamsAdded, "a grant that is already there is left alone")
	assert.Empty(t, fg.Called.RepoTeamsRemoved)
}

// Taking the team out of the manifest takes the access away.
func TestRepoTeamIsRevokedWhenTheSpecStopsNamingIt(t *testing.T) {
	repo := repoWithTeams()
	repo.Status.Teams = []forgejov1alpha1.RepositoryTeamStatus{{Name: "reviewers", TeamRef: "reviewers"}}
	c := newOperatorFakeClient(repo, team("reviewers", "org", true))
	fg := &mocks.ForgejoMock{}
	fg.Called.RepoTeams = []forgejoAdapter.RepoTeamState{{Name: "reviewers"}}

	got, err := syncRepoTeams(context.Background(), c, fg, repo, "org", false)
	require.NoError(t, err)
	assert.Equal(t, []string{"reviewers"}, fg.Called.RepoTeamsRemoved)
	assert.Empty(t, got)
}

// A team this resource never granted is somebody else's. Adoption must not
// strip the access a repository arrived with — the manifest is the list only
// for what the manifest has actually claimed.
func TestRepoTeamLeavesAForeignGrantAlone(t *testing.T) {
	repo := repoWithTeams("reviewers")
	c := newOperatorFakeClient(repo, team("reviewers", "org", true))
	fg := &mocks.ForgejoMock{}
	fg.Called.RepoTeams = []forgejoAdapter.RepoTeamState{{Name: "somebody-elses"}}

	got, err := syncRepoTeams(context.Background(), c, fg, repo, "org", false)
	require.NoError(t, err)
	assert.Empty(t, fg.Called.RepoTeamsRemoved)
	require.Len(t, got, 1)
	assert.Equal(t, "reviewers", got[0].Name, "and status records only what this resource granted")
}

// A team that reaches every repository in the organization is here by the
// team's own doing. Forgejo will not let one repository opt out, so it is
// recorded and not fought over.
func TestRepoTeamWithAllRepositoriesIsRecordedNotRevoked(t *testing.T) {
	repo := repoWithTeams()
	repo.Status.Teams = []forgejov1alpha1.RepositoryTeamStatus{{Name: "owners", TeamRef: "owners"}}
	c := newOperatorFakeClient(repo, team("owners", "org", true))
	fg := &mocks.ForgejoMock{}
	fg.Called.RepoTeams = []forgejoAdapter.RepoTeamState{{Name: "owners", IncludesAllRepositories: true}}

	_, err := syncRepoTeams(context.Background(), c, fg, repo, "org", false)
	require.NoError(t, err)
	assert.Empty(t, fg.Called.RepoTeamsRemoved, "an organization-wide grant cannot be revoked per repository")
}

// A team that cannot be resolved right now is reported — and the access it
// already has survives. Anything else would make a Team briefly leaving Ready
// cost every repository that names it.
func TestRepoTeamNotReadyReportsButKeepsTheGrant(t *testing.T) {
	repo := repoWithTeams("reviewers")
	repo.Status.Teams = []forgejov1alpha1.RepositoryTeamStatus{{Name: "reviewers", TeamRef: "reviewers"}}
	c := newOperatorFakeClient(repo, team("reviewers", "org", false))
	fg := &mocks.ForgejoMock{}
	fg.Called.RepoTeams = []forgejoAdapter.RepoTeamState{{Name: "reviewers"}}

	got, err := syncRepoTeams(context.Background(), c, fg, repo, "org", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not ready")
	assert.Empty(t, fg.Called.RepoTeamsRemoved, "the grant stands while the team is unresolvable")
	require.Len(t, got, 1)
	assert.Equal(t, "reviewers", got[0].Name)
}

// A team in another organization cannot reach this repository. Forgejo answers
// the attempt with a 404 that reads like the repository is missing, so the
// controller says what is actually wrong instead of making the call.
func TestRepoTeamFromAnotherOrganizationIsRefused(t *testing.T) {
	repo := repoWithTeams("outsiders")
	c := newOperatorFakeClient(repo, team("outsiders", "other-org", true))
	fg := &mocks.ForgejoMock{}

	_, err := syncRepoTeams(context.Background(), c, fg, repo, "org", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "belongs to organization")
	assert.Empty(t, fg.Called.RepoTeamsAdded)
}

// A missing Team resource is named, not silently skipped.
func TestRepoTeamMissingResourceIsReported(t *testing.T) {
	repo := repoWithTeams("ghost")
	c := newOperatorFakeClient(repo)
	fg := &mocks.ForgejoMock{}

	_, err := syncRepoTeams(context.Background(), c, fg, repo, "org", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not exist")
	assert.Empty(t, fg.Called.RepoTeamsAdded)
}

// A user's repository has no teams. Saying so beats a 404 from Forgejo that
// points at the repository.
func TestRepoTeamOnAUserRepositoryIsRefused(t *testing.T) {
	repo := repoWithTeams("reviewers")
	c := newOperatorFakeClient(repo, team("reviewers", "org", true))
	fg := &mocks.ForgejoMock{}

	_, err := syncRepoTeams(context.Background(), c, fg, repo, "alice", true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "needs an organization")
	assert.Empty(t, fg.Called.RepoTeamsAdded)
}

// A repository that uses none of this costs no API call at all.
func TestRepoTeamUnusedMakesNoCall(t *testing.T) {
	repo := repoWithTeams()
	c := newOperatorFakeClient(repo)
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{Error: assert.AnError}}

	got, err := syncRepoTeams(context.Background(), c, fg, repo, "org", false)
	require.NoError(t, err, "the erroring mock is never reached")
	assert.Empty(t, got)
}

// The wiring, not the function: a team named in the spec reaches Forgejo
// through a real reconcile and is recorded in status.
func TestReconcileGrantsRepositoryTeams(t *testing.T) {
	ctx := context.Background()
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "payload", Finalizers: []string{forgeFinalizerName},
		},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			OwnerRef:   forgejov1alpha1.OwnerRef{Kind: "Organization", Name: "test-org"},
			Teams:      []forgejov1alpha1.RepositoryTeam{{TeamRef: "reviewers"}},
		},
	}
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"},
		Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef()},
	}
	c := newOperatorFakeClient(repo, org, team("reviewers", "test-org", true))
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		EnsureRepoResult: forgejoAdapter.RepoResult{ID: 1, Exists: true},
	}}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &RepositoryReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "payload"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"reviewers"}, fg.Called.RepoTeamsAdded)

	var got forgejov1alpha1.Repository
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "payload"}, &got))
	require.Len(t, got.Status.Teams, 1)
	assert.Equal(t, phaseReady, got.Status.Phase)
}

// A Team that only now becomes Ready has to reach the repositories that name
// it. Without the watch the repository would sit at "not ready yet" until
// something else happened to it.
func TestFindReposForTeamMatchesOnlyItsOwnNamespace(t *testing.T) {
	here := repoWithTeams("reviewers")
	elsewhere := repoWithTeams("reviewers")
	elsewhere.Namespace = "other"
	unrelated := repoWithTeams("someone-else")
	unrelated.Name = "unrelated"

	c := newOperatorFakeClient(here, elsewhere, unrelated)
	r := &RepositoryReconciler{Client: c, Scheme: c.Scheme()}

	reqs := r.findReposForTeam(context.Background(), team("reviewers", "org", true))
	require.Len(t, reqs, 1)
	assert.Equal(t, testNamespace, reqs[0].Namespace)
	assert.Equal(t, "payload", reqs[0].Name)
}

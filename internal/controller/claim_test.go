package controller

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/mocks"
)

func orgClaiming(ns, name string, age time.Duration, uid string) *forgejov1alpha1.Organization {
	return &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         ns,
			Name:              name,
			UID:               types.UID(uid),
			CreationTimestamp: metav1.NewTime(time.Now().Add(-age).Truncate(time.Second)),
		},
		Spec: forgejov1alpha1.OrganizationSpec{ForgejoRef: &forgejov1alpha1.ForgejoRef{Name: "default", Namespace: testNamespace}},
	}
}

func TestTheOldestClaimWins(t *testing.T) {
	old := orgClaiming("games", "games", 2*time.Hour, "a")
	recent := orgClaiming("sandbox", "games", time.Hour, "b")

	owner, mine := claimIsOurs(recent, []*forgejov1alpha1.Organization{recent, old})
	assert.False(t, mine)
	assert.Equal(t, "games/games", owner.String())

	owner, mine = claimIsOurs(old, []*forgejov1alpha1.Organization{recent, old})
	assert.True(t, mine)
	assert.Equal(t, "games/games", owner.String())
}

// creationTimestamp has one-second resolution and Flux applies a whole
// kustomization within one, so equal ages have to break deterministically or the
// owner flickers between reconciles.
func TestEqualAgesBreakOnNamespaceThenName(t *testing.T) {
	a := orgClaiming("sandbox", "games", time.Hour, "a")
	b := orgClaiming("games", "games", time.Hour, "b")
	b.CreationTimestamp = a.CreationTimestamp

	for i := 0; i < 20; i++ {
		owner, _ := claimIsOurs(a, []*forgejov1alpha1.Organization{a, b})
		require.Equal(t, "games/games", owner.String(), "the winner must not depend on slice order")
		owner, _ = claimIsOurs(a, []*forgejov1alpha1.Organization{b, a})
		require.Equal(t, "games/games", owner.String())
	}
}

func TestADifferentForgejoIsADifferentClaim(t *testing.T) {
	here := orgClaiming("games", "games", 2*time.Hour, "a")
	elsewhere := orgClaiming("sandbox", "games", 3*time.Hour, "b")
	elsewhere.Spec.ForgejoRef = &forgejov1alpha1.ForgejoRef{Name: "default", Namespace: "forgejo-b"}

	// The older resource would win if the key ignored the instance.
	owner, mine := claimIsOurs(here, []*forgejov1alpha1.Organization{here, elsewhere})
	assert.True(t, mine, "the same organisation name on two instances is two objects")
	assert.Equal(t, "games/games", owner.String())
}

func TestASoleClaimantOwnsItsClaim(t *testing.T) {
	only := orgClaiming("games", "games", time.Hour, "a")
	_, mine := claimIsOurs(only, []*forgejov1alpha1.Organization{only})
	assert.True(t, mine)
}

// Ownership only ever transfers on deletion: the candidate set grows with newer
// timestamps, so a live owner cannot be displaced.
func TestOwnershipTransfersOnlyWhenTheOwnerGoes(t *testing.T) {
	old := orgClaiming("games", "games", 2*time.Hour, "a")
	runnerUp := orgClaiming("sandbox", "games", time.Hour, "b")

	_, mine := claimIsOurs(runnerUp, []*forgejov1alpha1.Organization{old, runnerUp})
	require.False(t, mine)

	_, mine = claimIsOurs(runnerUp, []*forgejov1alpha1.Organization{runnerUp})
	assert.True(t, mine, "with the owner gone the runner-up takes over")
}

func TestClaimKeysDistinguishWhatForgejoDistinguishes(t *testing.T) {
	team := &forgejov1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{Name: "maintainers"},
		Spec:       forgejov1alpha1.TeamSpec{OrganizationRef: "games"},
	}
	assert.Equal(t, "team/games/maintainers", team.ClaimKey(), "spec.name falls back to the resource name")
	team.Spec.Name = "Maintainers"
	assert.Equal(t, "team/games/Maintainers", team.ClaimKey())

	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Name: "github-profile"},
		Spec:       forgejov1alpha1.RepositorySpec{OwnerRef: forgejov1alpha1.OwnerRef{Name: "games"}},
	}
	assert.Equal(t, "repository/games/github-profile", repo.ClaimKey(), "spec.name falls back to the resource name")
	repo.Spec.Name = ".github"
	assert.Equal(t, "repository/games/.github", repo.ClaimKey())

	hook := &forgejov1alpha1.Webhook{Spec: forgejov1alpha1.WebhookSpec{
		RepositoryRef: "games/apex", URL: "https://ci.example.com/hook",
	}}
	assert.Equal(t, "webhook/games/apex/https://ci.example.com/hook", hook.ClaimKey())
	system := &forgejov1alpha1.Webhook{Spec: forgejov1alpha1.WebhookSpec{System: true, URL: "https://ci.example.com/hook"}}
	assert.Equal(t, "webhook//system/https://ci.example.com/hook", system.ClaimKey(), "the instance, which no owner can be named")

	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Name: "some-cr-name"},
		Spec:       forgejov1alpha1.UserSpec{Username: "automation"},
	}
	assert.Equal(t, "user/automation", user.ClaimKey(), "the Forgejo account, not the resource")
}

// The safety property the whole design turns on: a losing resource must never
// carry a finalizer, because a finalizer is what runs the deletion path — and
// that path deletes the real Forgejo object, which belongs to the winner. Tidying
// away a duplicate manifest must not delete the production organisation.
func TestALosingClaimantCarriesNoFinalizerAndDeletesNothing(t *testing.T) {
	ctx := context.Background()
	ref := forgejov1alpha1.ForgejoRef{Name: "default", Namespace: testNamespace}

	owner := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "games", UID: "owner",
			CreationTimestamp: metav1.NewTime(time.Now().Add(-2 * time.Hour)),
		},
		Spec: forgejov1alpha1.OrganizationSpec{ForgejoRef: &ref, DeletionPolicy: forgejov1alpha1.DeletionPolicyDelete},
	}
	// A second manifest for the same organisation, in another namespace.
	duplicate := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "sandbox", Name: "games", UID: "duplicate",
			CreationTimestamp: metav1.NewTime(time.Now().Add(-time.Hour)),
		},
		Spec: forgejov1alpha1.OrganizationSpec{ForgejoRef: &ref, DeletionPolicy: forgejov1alpha1.DeletionPolicyDelete},
	}

	c := newOperatorFakeClient(owner, duplicate)
	fj := &mocks.ForgejoMock{}
	r := &OrganizationReconciler{Client: c, Scheme: c.Scheme(), Clients: storeFor(fj)}

	// The duplicate reconciles first, so it cannot be helped by ordering.
	_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "sandbox", Name: "games"}})
	require.NoError(t, err)

	var loser forgejov1alpha1.Organization
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: "sandbox", Name: "games"}, &loser))
	assert.Empty(t, loser.Finalizers, "a loser must not hold a finalizer")
	assert.Equal(t, phaseError, loser.Status.Phase)
	assert.Contains(t, loser.Status.LastError, "already claimed by "+testNamespace+"/games")
	assert.False(t, fj.Called.EnsureOrgCalled, "a loser touches Forgejo not at all")

	// Deleting the duplicate must not reach through to the real organisation.
	require.NoError(t, c.Delete(ctx, &loser))
	_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "sandbox", Name: "games"}})
	require.NoError(t, err)
	assert.Empty(t, fj.Called.DeleteOrgCalled, "removing the duplicate manifest deletes no organisation")

	// And the owner still owns it.
	_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "games"}})
	require.NoError(t, err)
	var kept forgejov1alpha1.Organization
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "games"}, &kept))
	assert.Contains(t, kept.Finalizers, forgeFinalizerName)
}

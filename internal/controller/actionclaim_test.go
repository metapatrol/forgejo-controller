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

func pairs(ss ...string) map[actionPair]bool {
	m := map[actionPair]bool{}
	for _, s := range ss {
		m[actionPair{Scope: "orgs/games", Name: s}] = true
	}
	return m
}

// The whole point of doing this per pair: two resources that overlap in part
// keep the parts that are theirs, instead of one of them standing aside.
func TestOverlappingResourcesKeepTheEntriesTheyOwn(t *testing.T) {
	older := actionClaimant{Namespace: "a", Name: "one", Created: 100, Pairs: pairs("SHARED", "ONLY_A")}
	newer := actionClaimant{Namespace: "b", Name: "two", Created: 200, Pairs: pairs("SHARED", "ONLY_B")}
	all := []actionClaimant{older, newer}

	assert.Empty(t, pairOwners(older, all), "the older one loses nothing")

	lost := pairOwners(newer, all)
	require.Len(t, lost, 1, "only the shared entry is lost")
	assert.Equal(t, claimHolder{Namespace: "a", Name: "one"}, lost[actionPair{Scope: "orgs/games", Name: "SHARED"}])
	assert.NotContains(t, lost, actionPair{Scope: "orgs/games", Name: "ONLY_B"}, "its own entry stays its own")
}

// The same name in different scopes is a different Forgejo object, so it is a
// different claim.
func TestTheSameNameInAnotherScopeIsNotAConflict(t *testing.T) {
	a := actionClaimant{Namespace: "a", Name: "one", Created: 100,
		Pairs: map[actionPair]bool{{Scope: "orgs/games", Name: "TOKEN"}: true}}
	b := actionClaimant{Namespace: "b", Name: "two", Created: 200,
		Pairs: map[actionPair]bool{{Scope: "orgs/tools", Name: "TOKEN"}: true}}

	assert.Empty(t, pairOwners(b, []actionClaimant{a, b}))
}

func TestEqualAgesBreakDeterministicallyPerPair(t *testing.T) {
	a := actionClaimant{Namespace: "sandbox", Name: "x", Created: 100, Pairs: pairs("TOKEN")}
	b := actionClaimant{Namespace: "games", Name: "x", Created: 100, Pairs: pairs("TOKEN")}

	for i := 0; i < 20; i++ {
		lost := pairOwners(a, []actionClaimant{a, b})
		require.Len(t, lost, 1)
		require.Equal(t, "games/x", lost[actionPair{Scope: "orgs/games", Name: "TOKEN"}].String())
		require.Empty(t, pairOwners(b, []actionClaimant{b, a}))
	}
}

func TestTheConflictMessageNamesEachPairAndItsOwner(t *testing.T) {
	msg := actionConflictMessage(map[actionPair]claimHolder{
		{Scope: "orgs/games", Name: "B"}: {Namespace: "ns", Name: "second"},
		{Scope: "orgs/games", Name: "A"}: {Namespace: "ns", Name: "first"},
	})
	assert.Equal(t, "skipped, already claimed elsewhere: orgs/games/A (ns/first), orgs/games/B (ns/second)", msg,
		"sorted, so the same conflict reads the same way twice")
}

// End to end: the loser writes only what it owns, and says so.
func TestALaterActionSecretWritesOnlyTheEntriesItOwns(t *testing.T) {
	ctx := context.Background()
	ref := forgejov1alpha1.ForgejoRef{Name: "default", Namespace: testNamespace}
	scope := forgejov1alpha1.ActionScope{OrganizationRef: "games"}

	entry := func(n, v string) forgejov1alpha1.ActionSecretEntry {
		return forgejov1alpha1.ActionSecretEntry{Name: n, Value: v}
	}
	older := &forgejov1alpha1.ActionSecret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "first", UID: "a",
			Finalizers:        []string{forgeActionSecretFinalizer},
			CreationTimestamp: metav1.NewTime(time.Now().Add(-2 * time.Hour)),
		},
		Spec: forgejov1alpha1.ActionSecretSpec{ForgejoRef: &ref,
			Scopes:  []forgejov1alpha1.ActionScope{scope},
			Secrets: []forgejov1alpha1.ActionSecretEntry{entry("SHARED", "from-first")},
		},
		Status: forgejov1alpha1.ActionSecretStatus{ForgejoRef: &ref},
	}
	newer := &forgejov1alpha1.ActionSecret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "sandbox", Name: "second", UID: "b",
			Finalizers:        []string{forgeActionSecretFinalizer},
			CreationTimestamp: metav1.NewTime(time.Now().Add(-time.Hour)),
		},
		Spec: forgejov1alpha1.ActionSecretSpec{ForgejoRef: &ref,
			Scopes:  []forgejov1alpha1.ActionScope{scope},
			Secrets: []forgejov1alpha1.ActionSecretEntry{entry("SHARED", "from-second"), entry("MINE", "ok")},
		},
		Status: forgejov1alpha1.ActionSecretStatus{ForgejoRef: &ref},
	}

	c := newOperatorFakeClient(older, newer)
	fg := &mocks.ForgejoMock{}
	r := &ActionSecretReconciler{Client: c, Scheme: c.Scheme(), Clients: storeFor(fg)}

	_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "sandbox", Name: "second"}})
	require.NoError(t, err)

	written := map[string]bool{}
	for _, call := range fg.Called.EnsureActionSecretCalled {
		written[call.Name] = true
	}
	assert.True(t, written["MINE"], "its own entry is written")
	assert.False(t, written["SHARED"], "the contested entry belongs to the older resource")

	var got forgejov1alpha1.ActionSecret
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: "sandbox", Name: "second"}, &got))
	assert.Equal(t, phaseError, got.Status.Phase, "Ready would claim it wrote what it did not")
	assert.Contains(t, got.Status.LastError, "orgs/games/SHARED")
	assert.Contains(t, got.Status.LastError, testNamespace+"/first")
}

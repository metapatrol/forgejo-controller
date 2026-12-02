package controller

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/mocks"
)

func protection(name string, mutate func(*forgejov1alpha1.BranchProtection)) *forgejov1alpha1.BranchProtection {
	bp := &forgejov1alpha1.BranchProtection{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name},
		Spec: forgejov1alpha1.BranchProtectionSpec{
			ForgejoRef:    testForgejoRef(),
			RepositoryRef: "games/apex",
			RuleName:      "main",
		},
	}
	if mutate != nil {
		mutate(bp)
	}
	return bp
}

func reconcileBP(t *testing.T, r *BranchProtectionReconciler, name string) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name}}
	for i := 0; i < 2; i++ {
		_, err := r.Reconcile(context.Background(), req)
		require.NoError(t, err)
	}
}

// The three whitelists switch themselves on from their contents. Carrying both a
// list and a flag would let them disagree, and a populated whitelist that is off
// is a rule that silently does nothing.
func TestBranchProtectionDerivesWhitelistFlags(t *testing.T) {
	bp := protection("main", func(b *forgejov1alpha1.BranchProtection) {
		b.Spec.Push = &forgejov1alpha1.BranchProtectionPush{Enabled: ptr.To(false)}
		b.Spec.Merge = &forgejov1alpha1.BranchProtectionMerge{Teams: []string{"maintainers"}}
		b.Spec.Approvals = &forgejov1alpha1.BranchProtectionApprovals{Required: ptr.To(int64(2))}
		b.Spec.StatusChecks = &forgejov1alpha1.BranchProtectionStatusChecks{Contexts: []string{"ci/lint"}}
	})
	c := newOperatorFakeClient(bp)
	fg := &mocks.ForgejoMock{}
	r := &BranchProtectionReconciler{Client: c, Scheme: c.Scheme(), Clients: storeFor(fg)}
	reconcileBP(t, r, "main")

	require.Len(t, fg.Called.BranchProtections, 1)
	got := fg.Called.BranchProtections[0]
	assert.False(t, got.EnablePush, "push disabled means every change arrives through a pull request")
	assert.Equal(t, []string{"maintainers"}, got.MergeTeams)
	assert.Equal(t, int64(2), got.RequiredApprovals)
	assert.Equal(t, []string{"ci/lint"}, got.StatusCheckContexts)
	assert.Empty(t, got.PushUsers, "an unnamed whitelist stays empty rather than defaulting to everyone")
}

// Retain is the default, and deliberately: dropping a manifest must not quietly
// unprotect a branch.
func TestBranchProtectionIsRetainedOnDelete(t *testing.T) {
	bp := protection("main", func(b *forgejov1alpha1.BranchProtection) {
		b.Finalizers = []string{branchProtectionFinalizer}
		now := metav1.Now()
		b.DeletionTimestamp = &now
	})
	c := newOperatorFakeClient(bp)
	fg := &mocks.ForgejoMock{}
	r := &BranchProtectionReconciler{Client: c, Scheme: c.Scheme(), Clients: storeFor(fg)}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "main"}})
	require.NoError(t, err)
	assert.Empty(t, fg.Called.BranchProtectionsDeleted, "the branch stays protected")
}

func TestBranchProtectionIsDeletedWhenAsked(t *testing.T) {
	bp := protection("main", func(b *forgejov1alpha1.BranchProtection) {
		b.Spec.DeletionPolicy = forgejov1alpha1.DeletionPolicyDelete
		b.Finalizers = []string{branchProtectionFinalizer}
		now := metav1.Now()
		b.DeletionTimestamp = &now
	})
	c := newOperatorFakeClient(bp)
	fg := &mocks.ForgejoMock{}
	r := &BranchProtectionReconciler{Client: c, Scheme: c.Scheme(), Clients: storeFor(fg)}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "main"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"main"}, fg.Called.BranchProtectionsDeleted)
}

// Two resources protecting the same rule on the same repository is the claim
// case, and a loser must not hold a finalizer — removing the duplicate would
// otherwise unprotect the branch.
func TestTwoRulesForOneBranchConflict(t *testing.T) {
	// Both timestamps are set: the fake client does not stamp them, and a zero
	// one sorts as infinitely old — which would make whichever fixture forgot it
	// the winner.
	older := protection("owner", nil)
	older.CreationTimestamp = metav1.NewTime(time.Now().Add(-2 * time.Hour))
	newer := protection("duplicate", nil)
	newer.CreationTimestamp = metav1.NewTime(time.Now().Add(-time.Hour))
	newer.Namespace = "sandbox"
	// The ref has to name the namespace: without one it resolves in the
	// resource's own, and two resources in different namespaces would then point
	// at two different instances and not conflict at all.
	newer.Spec.ForgejoRef = &forgejov1alpha1.ForgejoRef{Name: "default", Namespace: testNamespace}

	c := newOperatorFakeClient(older, newer)
	fg := &mocks.ForgejoMock{}
	r := &BranchProtectionReconciler{Client: c, Scheme: c.Scheme(), Clients: storeFor(fg)}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: "sandbox", Name: "duplicate"}})
	require.NoError(t, err)

	var got forgejov1alpha1.BranchProtection
	require.NoError(t, c.Get(context.Background(), types.NamespacedName{Namespace: "sandbox", Name: "duplicate"}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "already claimed by")
	assert.Empty(t, got.Finalizers)
	assert.Empty(t, fg.Called.BranchProtections, "a loser writes nothing")
}

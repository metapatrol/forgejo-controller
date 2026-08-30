package controller

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/forge-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forge-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forge-operator/internal/clients"
)

// reconcileRepoTwice calls Reconcile twice: first to add the finalizer, then to do real work.
func reconcileRepoTwice(t *testing.T, r *RepositoryReconciler, name string) (ctrl.Result, error) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name}}
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	return r.Reconcile(context.Background(), req)
}

func TestRepositoryReconciler_NoCIHappy(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "my-repo"},
		Spec: forgev1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef:    forgev1alpha1.OwnerRef{Name: "test-org"},
			Description: "A test repo",
			Private:     false,
		},
	}
	fakeClient := newFakeClient(repo,
		&forgev1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, HTMLURL: "https://forgejo/test-org/my-repo"},
		},
	}
	store := newStore(fj)

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileRepoTwice(t, r, "my-repo")

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureRepoCalled)
	var updated forgev1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

func TestRepositoryReconciler_FinalizerAdded(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "my-repo"},
		Spec: forgev1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgev1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgev1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "my-repo"},
	})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{Requeue: true}, result)
	assert.False(t, fj.Called.EnsureRepoCalled, "EnsureRepo should not be called on first reconcile")

	var updated forgev1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

func TestRepositoryReconciler_DeletionPolicyDelete(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:  testNamespace,
			Name:       "my-repo",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: forgev1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef:       forgev1alpha1.OwnerRef{Name: "test-org"},
			DeletionPolicy: forgev1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newFakeClient(repo,
		&forgev1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "my-repo"},
	})
	require.NoError(t, err)

	require.Len(t, fj.Called.DeleteRepoCalled, 1)
	assert.Equal(t, "test-org", fj.Called.DeleteRepoCalled[0].Org)
	assert.Equal(t, "my-repo", fj.Called.DeleteRepoCalled[0].Repo)

	var updated forgev1alpha1.Repository
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestRepositoryReconciler_DeletionPolicyRetain(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:  testNamespace,
			Name:       "my-repo",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: forgev1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef:       forgev1alpha1.OwnerRef{Name: "test-org"},
			DeletionPolicy: forgev1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newFakeClient(repo,
		&forgev1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "my-repo"},
	})
	require.NoError(t, err)

	assert.Empty(t, fj.Called.DeleteRepoCalled, "DeleteRepo should not be called when DeletionPolicy=Retain")

	var updated forgev1alpha1.Repository
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestRepositoryReconciler_ForgejoError(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "err-repo"},
		Spec: forgev1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgev1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgev1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{Error: errors.New("forgejo error")},
	}
	store := newStore(fj)

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileRepoTwice(t, r, "err-repo")

	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated forgev1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "err-repo"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0, "RetryCount should be incremented on error")
	assert.NotEmpty(t, updated.Status.LastError, "LastError should be set on error")
}

func TestRepositoryReconciler_ClientsNotReady(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "pending-repo"},
		Spec: forgev1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgev1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgev1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	store := clients.NewStore()

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileRepoTwice(t, r, "pending-repo")

	assert.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

// spec.actions is opt-in: without it the operator must not touch the unit, so a
// repository switched on by hand in the web UI keeps working.
func TestRepositoryReconciler_ActionsUnsetLeavesUnitAlone(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "my-repo"},
		Spec: forgev1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgev1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgev1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			// Forgejo reports the unit as on; the operator only records it.
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, ActionsEnabled: true},
		},
	}
	store := newStore(fj)

	r := &RepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileRepoTwice(t, r, "my-repo")
	require.NoError(t, err)

	assert.Nil(t, fj.Called.EnsureRepoSpec.HasActions, "unmanaged unit must be passed as nil")

	var updated forgev1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated))
	assert.True(t, updated.Status.ActionsEnabled, "observed unit state is reported even when unmanaged")
}

func TestRepositoryReconciler_ActionsEnabled(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "my-repo"},
		Spec: forgev1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgev1alpha1.OwnerRef{Name: "test-org"},
			Units:    &forgev1alpha1.RepositoryUnits{Actions: ptr.To(true)},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgev1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, ActionsEnabled: true},
		},
	}
	store := newStore(fj)

	r := &RepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileRepoTwice(t, r, "my-repo")
	require.NoError(t, err)

	require.NotNil(t, fj.Called.EnsureRepoSpec.HasActions)
	assert.True(t, *fj.Called.EnsureRepoSpec.HasActions)

	var updated forgev1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated))
	assert.True(t, updated.Status.ActionsEnabled)
}

// Enabled: false is an instruction to switch the unit off, not to stop managing it.
func TestRepositoryReconciler_ActionsDisabled(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "my-repo"},
		Spec: forgev1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgev1alpha1.OwnerRef{Name: "test-org"},
			Units:    &forgev1alpha1.RepositoryUnits{Actions: ptr.To(false)},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgev1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, ActionsEnabled: false},
		},
	}
	store := newStore(fj)

	r := &RepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileRepoTwice(t, r, "my-repo")
	require.NoError(t, err)

	require.NotNil(t, fj.Called.EnsureRepoSpec.HasActions)
	assert.False(t, *fj.Called.EnsureRepoSpec.HasActions)

	var updated forgev1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated))
	assert.False(t, updated.Status.ActionsEnabled)
}

// Forgejo answers 200 to a default-branch change it will not make: pointing the
// default at a branch that does not exist is silently refused. Reporting Ready
// there would claim the spec was met.
func TestRepositoryReportsADefaultBranchThatDidNotTake(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "handmade",
			Finalizers: []string{forgeFinalizerName},
		},
		Spec: forgev1alpha1.RepositorySpec{
			ForgejoRef:    testForgejoRef(),
			OwnerRef:      forgev1alpha1.OwnerRef{Kind: "Organization", Name: "legacy"},
			DefaultBranch: "main",
		},
	}
	org := &forgev1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "legacy"},
		Spec:       forgev1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef()},
	}
	c := newOperatorFakeClient(repo, org)
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		EnsureRepoResult: forgejoAdapter.RepoResult{
			ID: 1, HTMLURL: "http://x/legacy/handmade", Exists: true, DefaultBranch: "trunk",
		},
	}}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &RepositoryReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "handmade"}})
	require.NoError(t, err)

	var got forgev1alpha1.Repository
	require.NoError(t, c.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "handmade"}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, `spec.defaultBranch is "main"`)
	assert.Contains(t, got.Status.LastError, `still uses "trunk"`)
}

// Every unit and merge setting is opt-in. A manifest that says nothing about the
// wiki must not switch it off — that is what makes adopting a repository safe.
func TestRepositoryLeavesUndeclaredUnitsAlone(t *testing.T) {
	repo := &forgev1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "quiet", Finalizers: []string{forgeFinalizerName},
		},
		Spec: forgev1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			OwnerRef:   forgev1alpha1.OwnerRef{Kind: "Organization", Name: "test-org"},
			Units:      &forgev1alpha1.RepositoryUnits{Issues: ptr.To(false)},
			Merge:      &forgev1alpha1.RepositoryMerge{AllowSquash: ptr.To(true), DefaultStyle: "squash"},
		},
	}
	org := &forgev1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"},
		Spec:       forgev1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef()},
	}
	c := newOperatorFakeClient(repo, org)
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		EnsureRepoResult: forgejoAdapter.RepoResult{ID: 1, Exists: true},
	}}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &RepositoryReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "quiet"}})
	require.NoError(t, err)

	got := fg.Called.EnsureRepoSpec
	require.NotNil(t, got.HasIssues)
	assert.False(t, *got.HasIssues, "what the manifest declares is passed on")
	assert.Nil(t, got.HasWiki, "what it does not declare stays nil, and nil means untouched")
	assert.Nil(t, got.HasActions)
	require.NotNil(t, got.AllowSquash)
	assert.True(t, *got.AllowSquash)
	assert.Equal(t, "squash", got.DefaultMergeStyle)
	assert.Nil(t, got.AllowMerge, "an undeclared merge style is not turned off")
	assert.Nil(t, got.Archived)
}

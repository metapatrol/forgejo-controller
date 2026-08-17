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
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

// reconcileRepoTwice calls Reconcile twice: first to add the finalizer, then to do real work.
func reconcileRepoTwice(t *testing.T, r *ForgeRepositoryReconciler, name string) (ctrl.Result, error) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: name}}
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	return r.Reconcile(context.Background(), req)
}

func TestForgeRepositoryReconciler_NoCIHappy(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "my-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "test-org"},
			Description:  "A test repo",
			Private:      false,
		},
	}
	fakeClient := newFakeClient(repo,
		&platformv1alpha1.ForgeOrganization{ObjectMeta: metav1.ObjectMeta{Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, HTMLURL: "https://forgejo/test-org/my-repo"},
		},
	}
	wp := &mocks.WoodpeckerMock{}
	store := newStore(fj, wp)

	r := &ForgeRepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileRepoTwice(t, r, "my-repo")

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureRepoCalled)
	// Woodpecker should NOT be called when CI is nil
	assert.False(t, wp.EnsureActiveCalled)

	var updated platformv1alpha1.ForgeRepository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "my-repo"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

func TestForgeRepositoryReconciler_WithCIHappy(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "ci-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "test-org"},
			CI:           &platformv1alpha1.ForgeRepositoryCISpec{Enabled: true},
		},
	}
	fakeClient := newFakeClient(repo,
		&platformv1alpha1.ForgeOrganization{ObjectMeta: metav1.ObjectMeta{Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 99, HTMLURL: "https://forgejo/test-org/ci-repo"},
		},
	}
	wp := &mocks.WoodpeckerMock{}
	store := newStore(fj, wp)

	r := &ForgeRepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileRepoTwice(t, r, "ci-repo")

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureRepoCalled)
	assert.True(t, wp.EnsureActiveCalled)

	var updated platformv1alpha1.ForgeRepository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "ci-repo"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
}

func TestForgeRepositoryReconciler_FinalizerAdded(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "my-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&platformv1alpha1.ForgeOrganization{ObjectMeta: metav1.ObjectMeta{Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeRepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "my-repo"},
	})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{Requeue: true}, result)
	assert.False(t, fj.Called.EnsureRepoCalled, "EnsureRepo should not be called on first reconcile")

	var updated platformv1alpha1.ForgeRepository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "my-repo"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

func TestForgeRepositoryReconciler_DeletionPolicyDelete(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "my-repo",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "test-org"},
			DeletionPolicy: platformv1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newFakeClient(repo,
		&platformv1alpha1.ForgeOrganization{ObjectMeta: metav1.ObjectMeta{Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeRepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "my-repo"},
	})
	require.NoError(t, err)

	require.Len(t, fj.Called.DeleteRepoCalled, 1)
	assert.Equal(t, "test-org", fj.Called.DeleteRepoCalled[0].Org)
	assert.Equal(t, "my-repo", fj.Called.DeleteRepoCalled[0].Repo)

	var updated platformv1alpha1.ForgeRepository
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "my-repo"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestForgeRepositoryReconciler_DeletionPolicyRetain(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "my-repo",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "test-org"},
			DeletionPolicy: platformv1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newFakeClient(repo,
		&platformv1alpha1.ForgeOrganization{ObjectMeta: metav1.ObjectMeta{Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeRepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "my-repo"},
	})
	require.NoError(t, err)

	assert.Empty(t, fj.Called.DeleteRepoCalled, "DeleteRepo should not be called when DeletionPolicy=Retain")

	var updated platformv1alpha1.ForgeRepository
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "my-repo"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestForgeRepositoryReconciler_ForgejoError(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "err-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&platformv1alpha1.ForgeOrganization{ObjectMeta: metav1.ObjectMeta{Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{Error: errors.New("forgejo error")},
	}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeRepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileRepoTwice(t, r, "err-repo")

	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated platformv1alpha1.ForgeRepository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "err-repo"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0, "RetryCount should be incremented on error")
	assert.NotEmpty(t, updated.Status.LastError, "LastError should be set on error")
}

func TestForgeRepositoryReconciler_ClientsNotReady(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "pending-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&platformv1alpha1.ForgeOrganization{ObjectMeta: metav1.ObjectMeta{Name: "test-org"}},
	)
	store := clients.NewStore()

	r := &ForgeRepositoryReconciler{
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
func TestForgeRepositoryReconciler_ActionsUnsetLeavesUnitAlone(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "my-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&platformv1alpha1.ForgeOrganization{ObjectMeta: metav1.ObjectMeta{Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			// Forgejo reports the unit as on; the operator only records it.
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, ActionsEnabled: true},
		},
	}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeRepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileRepoTwice(t, r, "my-repo")
	require.NoError(t, err)

	assert.Nil(t, fj.Called.EnsureRepoSpec.HasActions, "unmanaged unit must be passed as nil")

	var updated platformv1alpha1.ForgeRepository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "my-repo"}, &updated))
	assert.True(t, updated.Status.ActionsEnabled, "observed unit state is reported even when unmanaged")
}

func TestForgeRepositoryReconciler_ActionsEnabled(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "my-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "test-org"},
			Actions:  &platformv1alpha1.ForgeRepositoryActionsSpec{Enabled: true},
		},
	}
	fakeClient := newFakeClient(repo,
		&platformv1alpha1.ForgeOrganization{ObjectMeta: metav1.ObjectMeta{Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, ActionsEnabled: true},
		},
	}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeRepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileRepoTwice(t, r, "my-repo")
	require.NoError(t, err)

	require.NotNil(t, fj.Called.EnsureRepoSpec.HasActions)
	assert.True(t, *fj.Called.EnsureRepoSpec.HasActions)

	var updated platformv1alpha1.ForgeRepository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "my-repo"}, &updated))
	assert.True(t, updated.Status.ActionsEnabled)
}

// Enabled: false is an instruction to switch the unit off, not to stop managing it.
func TestForgeRepositoryReconciler_ActionsDisabled(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "my-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "test-org"},
			Actions:  &platformv1alpha1.ForgeRepositoryActionsSpec{Enabled: false},
		},
	}
	fakeClient := newFakeClient(repo,
		&platformv1alpha1.ForgeOrganization{ObjectMeta: metav1.ObjectMeta{Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, ActionsEnabled: false},
		},
	}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeRepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileRepoTwice(t, r, "my-repo")
	require.NoError(t, err)

	require.NotNil(t, fj.Called.EnsureRepoSpec.HasActions)
	assert.False(t, *fj.Called.EnsureRepoSpec.HasActions)

	var updated platformv1alpha1.ForgeRepository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "my-repo"}, &updated))
	assert.False(t, updated.Status.ActionsEnabled)
}

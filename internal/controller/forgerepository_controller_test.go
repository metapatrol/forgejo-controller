package controller

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

func TestForgeRepositoryReconciler_NoCIHappy(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "my-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			Organization: "test-org",
			Description:  "A test repo",
			Private:      false,
		},
	}
	fakeClient := newFakeClient(repo)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, HTMLURL: "https://forgejo/test-org/my-repo"},
		},
	}
	wp := &mocks.WoodpeckerMock{}
	store := newStore(fj, wp, &mocks.MattermostMock{})

	r := &ForgeRepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "my-repo"},
	})

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureRepoCalled)
	// Woodpecker should NOT be called when CI is nil
	assert.False(t, wp.EnsureActiveCalled)

	var updated platformv1alpha1.ForgeRepository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "my-repo"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
}

func TestForgeRepositoryReconciler_WithCIHappy(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "ci-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			Organization: "test-org",
			CI:           &platformv1alpha1.ForgeRepositoryCISpec{Enabled: true},
		},
	}
	fakeClient := newFakeClient(repo)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 99, HTMLURL: "https://forgejo/test-org/ci-repo"},
		},
	}
	wp := &mocks.WoodpeckerMock{}
	store := newStore(fj, wp, &mocks.MattermostMock{})

	r := &ForgeRepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "ci-repo"},
	})

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureRepoCalled)
	assert.True(t, wp.EnsureActiveCalled)

	var updated platformv1alpha1.ForgeRepository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "ci-repo"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
}

func TestForgeRepositoryReconciler_ForgejoError(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "err-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			Organization: "test-org",
		},
	}
	fakeClient := newFakeClient(repo)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{Error: errors.New("forgejo error")},
	}
	store := newStore(fj, &mocks.WoodpeckerMock{}, &mocks.MattermostMock{})

	r := &ForgeRepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "err-repo"},
	})

	assert.Error(t, err)

	var updated platformv1alpha1.ForgeRepository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "err-repo"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
}

func TestForgeRepositoryReconciler_ClientsNotReady(t *testing.T) {
	repo := &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "pending-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			Organization: "test-org",
		},
	}
	fakeClient := newFakeClient(repo)
	store := clients.NewStore()

	r := &ForgeRepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "pending-repo"},
	})

	assert.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

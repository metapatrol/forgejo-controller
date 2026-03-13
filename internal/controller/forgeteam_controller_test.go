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
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

func TestForgeTeamReconciler_Happy(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{Name: "test-team"},
		Spec: platformv1alpha1.ForgeTeamSpec{
			Organization: "test-org",
			Permission:   "write",
			Members:      []string{"alice", "bob"},
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{}, &mocks.MattermostMock{})

	r := &ForgeTeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "test-team"},
	})

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureTeamCalled)
	assert.True(t, fj.Called.SyncNamedTeamMembersCalled)

	var updated platformv1alpha1.ForgeTeam
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "test-team"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
}

func TestForgeTeamReconciler_EnsureTeamError(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{Name: "test-team"},
		Spec: platformv1alpha1.ForgeTeamSpec{
			Organization: "test-org",
			Permission:   "write",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{Error: errors.New("forgejo down")},
	}
	store := newStore(fj, &mocks.WoodpeckerMock{}, &mocks.MattermostMock{})

	r := &ForgeTeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "test-team"},
	})

	assert.Error(t, err)

	var updated platformv1alpha1.ForgeTeam
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "test-team"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
}

func TestForgeTeamReconciler_ClientsNotReady(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{Name: "test-team"},
		Spec:       platformv1alpha1.ForgeTeamSpec{Organization: "test-org"},
	}
	fakeClient := newFakeClient(team)
	store := clients.NewStore()

	r := &ForgeTeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "test-team"},
	})

	assert.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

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
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

// reconcileTeamTwice calls Reconcile twice: first to add the finalizer, then to do real work.
func reconcileTeamTwice(t *testing.T, r *ForgeTeamReconciler, name string) (ctrl.Result, error) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: name}}
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	return r.Reconcile(context.Background(), req)
}

func TestForgeTeamReconciler_Happy(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{Name: "test-team"},
		Spec: platformv1alpha1.ForgeTeamSpec{
			OrganizationRef: "test-org",
			Permission:      "write",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeTeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileTeamTwice(t, r, "test-team")

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureTeamCalled)

	var updated platformv1alpha1.ForgeTeam
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "test-team"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

// TestForgeTeamReconciler_DoesNotTouchMembers verifies the Bug 3 fix: ForgeTeam is
// declaration-only; it must NOT call any membership-related Forgejo API. Membership
// is authoritatively owned by TeamMember CRs.
func TestForgeTeamReconciler_DoesNotTouchMembers(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{Name: "test-team"},
		Spec: platformv1alpha1.ForgeTeamSpec{
			OrganizationRef: "test-org",
			Permission:      "write",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeTeamReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileTeamTwice(t, r, "test-team")
	require.NoError(t, err)

	assert.False(t, fj.Called.EnsureTeamMembershipCalled, "ForgeTeam must not add members")
	assert.Empty(t, fj.Called.RemoveTeamMembershipCalled, "ForgeTeam must not remove members")
}

func TestForgeTeamReconciler_FinalizerAdded(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{Name: "test-team"},
		Spec: platformv1alpha1.ForgeTeamSpec{
			OrganizationRef: "test-org",
			Permission:   "read",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeTeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "test-team"},
	})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{Requeue: true}, result)
	assert.False(t, fj.Called.EnsureTeamCalled, "EnsureTeam should not be called on first reconcile")

	var updated platformv1alpha1.ForgeTeam
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "test-team"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

func TestForgeTeamReconciler_DeletionPolicyDelete(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "test-team",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: platformv1alpha1.ForgeTeamSpec{
			OrganizationRef:   "test-org",
			Permission:     "read",
			DeletionPolicy: platformv1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeTeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "test-team"},
	})
	require.NoError(t, err)

	require.Len(t, fj.Called.DeleteTeamCalled, 1)
	assert.Equal(t, "test-org", fj.Called.DeleteTeamCalled[0].Org)
	assert.Equal(t, "test-team", fj.Called.DeleteTeamCalled[0].Team)

	var updated platformv1alpha1.ForgeTeam
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "test-team"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestForgeTeamReconciler_DeletionPolicyRetain(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "test-team",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: platformv1alpha1.ForgeTeamSpec{
			OrganizationRef:   "test-org",
			Permission:     "read",
			DeletionPolicy: platformv1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeTeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "test-team"},
	})
	require.NoError(t, err)

	assert.Empty(t, fj.Called.DeleteTeamCalled, "DeleteTeam should not be called when DeletionPolicy=Retain")

	var updated platformv1alpha1.ForgeTeam
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "test-team"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestForgeTeamReconciler_EnsureTeamError(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{Name: "test-team"},
		Spec: platformv1alpha1.ForgeTeamSpec{
			OrganizationRef: "test-org",
			Permission:   "write",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{Error: errors.New("forgejo down")},
	}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeTeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileTeamTwice(t, r, "test-team")

	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated platformv1alpha1.ForgeTeam
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "test-team"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0, "RetryCount should be incremented on error")
	assert.NotEmpty(t, updated.Status.LastError, "LastError should be set on error")
}

func TestForgeTeamReconciler_SpecNameOverridesMetadataName(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{Name: "bots"},
		Spec: platformv1alpha1.ForgeTeamSpec{
			Name:            "Bots",
			OrganizationRef: "bots",
			Permission:      "admin",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{})

	r := &ForgeTeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileTeamTwice(t, r, "bots")

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureTeamCalled)
	// EnsureTeam must be called with the spec.name value ("Bots"), not metadata.name ("bots")
	assert.Equal(t, "Bots", fj.Called.EnsureTeamName)
}

func TestForgeTeamReconciler_ClientsNotReady(t *testing.T) {
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{Name: "test-team"},
		Spec:       platformv1alpha1.ForgeTeamSpec{OrganizationRef: "test-org"},
	}
	fakeClient := newFakeClient(team)
	store := clients.NewStore()

	r := &ForgeTeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileTeamTwice(t, r, "test-team")

	assert.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

// TestForgeTeamReconciler_FindTeamsForOrg verifies the Watch on ForgeOrganization:
// applying or updating an Org enqueues only the ForgeTeams that reference it.
func TestForgeTeamReconciler_FindTeamsForOrg(t *testing.T) {
	teams := []client.Object{
		&platformv1alpha1.ForgeTeam{
			ObjectMeta: metav1.ObjectMeta{Name: "alpha-devs"},
			Spec:       platformv1alpha1.ForgeTeamSpec{OrganizationRef: "alpha", Permission: "write"},
		},
		&platformv1alpha1.ForgeTeam{
			ObjectMeta: metav1.ObjectMeta{Name: "alpha-qa"},
			Spec:       platformv1alpha1.ForgeTeamSpec{OrganizationRef: "alpha", Permission: "read"},
		},
		&platformv1alpha1.ForgeTeam{
			ObjectMeta: metav1.ObjectMeta{Name: "beta-devs"},
			Spec:       platformv1alpha1.ForgeTeamSpec{OrganizationRef: "beta", Permission: "write"},
		},
	}
	fakeClient := newFakeClient(teams...)
	r := &ForgeTeamReconciler{Client: fakeClient, Scheme: fakeClient.Scheme()}

	requests := r.findTeamsForOrg(context.Background(), &platformv1alpha1.ForgeOrganization{
		ObjectMeta: metav1.ObjectMeta{Name: "alpha"},
	})
	got := make([]string, len(requests))
	for i, req := range requests {
		got[i] = req.Name
	}
	assert.ElementsMatch(t, []string{"alpha-devs", "alpha-qa"}, got,
		"only ForgeTeams with organizationRef=alpha should be enqueued")
}

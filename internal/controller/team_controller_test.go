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

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

// reconcileTeamTwice calls Reconcile twice: first to add the finalizer, then to do real work.
func reconcileTeamTwice(t *testing.T, r *TeamReconciler, name string) (ctrl.Result, error) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name}}
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	return r.Reconcile(context.Background(), req)
}

func TestTeamReconciler_Happy(t *testing.T) {
	team := &forgejov1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-team"},
		Spec: forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(),
			OrganizationRef: "test-org",
			Permission:      "write",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &TeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileTeamTwice(t, r, "test-team")

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureTeamCalled)

	var updated forgejov1alpha1.Team
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "test-team"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

// TestTeamReconciler_DoesNotTouchMembers verifies the Bug 3 fix: Team is
// declaration-only; it must NOT call any membership-related Forgejo API. Membership
// is authoritatively owned by Membership CRs.
func TestTeamReconciler_DoesNotTouchMembers(t *testing.T) {
	team := &forgejov1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-team"},
		Spec: forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(),
			OrganizationRef: "test-org",
			Permission:      "write",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &TeamReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileTeamTwice(t, r, "test-team")
	require.NoError(t, err)

	assert.False(t, fj.Called.EnsureTeamMembershipCalled, "Team must not add members")
	assert.Empty(t, fj.Called.RemoveTeamMembershipCalled, "Team must not remove members")
}

func TestTeamReconciler_FinalizerAdded(t *testing.T) {
	team := &forgejov1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-team"},
		Spec: forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(),
			OrganizationRef: "test-org",
			Permission:      "read",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &TeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "test-team"},
	})
	require.NoError(t, err)
	assert.Equal(t, requeueNow, result)
	assert.False(t, fj.Called.EnsureTeamCalled, "EnsureTeam should not be called on first reconcile")

	var updated forgejov1alpha1.Team
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "test-team"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

func TestTeamReconciler_DeletionPolicyDelete(t *testing.T) {
	team := &forgejov1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:  testNamespace,
			Name:       "test-team",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(),
			OrganizationRef: "test-org",
			Permission:      "read",
			DeletionPolicy:  forgejov1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &TeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "test-team"},
	})
	require.NoError(t, err)

	require.Len(t, fj.Called.DeleteTeamCalled, 1)
	assert.Equal(t, "test-org", fj.Called.DeleteTeamCalled[0].Org)
	assert.Equal(t, "test-team", fj.Called.DeleteTeamCalled[0].Team)

	var updated forgejov1alpha1.Team
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "test-team"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestTeamReconciler_DeletionPolicyRetain(t *testing.T) {
	team := &forgejov1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:  testNamespace,
			Name:       "test-team",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(),
			OrganizationRef: "test-org",
			Permission:      "read",
			DeletionPolicy:  forgejov1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &TeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "test-team"},
	})
	require.NoError(t, err)

	assert.Empty(t, fj.Called.DeleteTeamCalled, "DeleteTeam should not be called when DeletionPolicy=Retain")

	var updated forgejov1alpha1.Team
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "test-team"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestTeamReconciler_EnsureTeamError(t *testing.T) {
	team := &forgejov1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-team"},
		Spec: forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(),
			OrganizationRef: "test-org",
			Permission:      "write",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{Error: errors.New("forgejo down")},
	}
	store := newStore(fj)

	r := &TeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileTeamTwice(t, r, "test-team")

	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated forgejov1alpha1.Team
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "test-team"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0, "RetryCount should be incremented on error")
	assert.NotEmpty(t, updated.Status.LastError, "LastError should be set on error")
}

func TestTeamReconciler_SpecNameOverridesMetadataName(t *testing.T) {
	team := &forgejov1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "bots"},
		Spec: forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(),
			Name:            "Bots",
			OrganizationRef: "bots",
			Permission:      "admin",
		},
	}
	fakeClient := newFakeClient(team)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &TeamReconciler{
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

func TestTeamReconciler_ClientsNotReady(t *testing.T) {
	team := &forgejov1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-team"},
		Spec:       forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(), OrganizationRef: "test-org"},
	}
	fakeClient := newFakeClient(team)
	store := clients.NewStore()

	r := &TeamReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileTeamTwice(t, r, "test-team")

	assert.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

// TestTeamReconciler_FindTeamsForOrg verifies the Watch on Organization:
// applying or updating an Org enqueues only the Teams that reference it.
func TestTeamReconciler_FindTeamsForOrg(t *testing.T) {
	teams := []client.Object{
		&forgejov1alpha1.Team{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "alpha-devs"},
			Spec:       forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(), OrganizationRef: "alpha", Permission: "write"},
		},
		&forgejov1alpha1.Team{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "alpha-qa"},
			Spec:       forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(), OrganizationRef: "alpha", Permission: "read"},
		},
		&forgejov1alpha1.Team{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "beta-devs"},
			Spec:       forgejov1alpha1.TeamSpec{ForgejoRef: testForgejoRef(), OrganizationRef: "beta", Permission: "write"},
		},
	}
	fakeClient := newFakeClient(teams...)
	r := &TeamReconciler{Client: fakeClient, Scheme: fakeClient.Scheme()}

	requests := r.findTeamsForOrg(context.Background(), &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "alpha"},
	})
	got := make([]string, len(requests))
	for i, req := range requests {
		got[i] = req.Name
	}
	assert.ElementsMatch(t, []string{"alpha-devs", "alpha-qa"}, got,
		"only Teams with organizationRef=alpha should be enqueued")
}

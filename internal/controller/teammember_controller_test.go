package controller

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"k8s.io/apimachinery/pkg/runtime"
)

func newTeamMemberFakeClient(objs ...client.Object) client.Client {
	scheme := runtime.NewScheme()
	_ = platformv1alpha1.AddToScheme(scheme)
	_ = clientgoscheme.AddToScheme(scheme)
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).WithStatusSubresource(objs...).Build()
}

func newTeamMemberStore(fg *mocks.ForgejoMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(fg, &mocks.WoodpeckerMock{})
	return s
}

// makeReadyPlatformUser creates a PlatformUser with Ready status for test fixtures.
func makeReadyPlatformUser(name, username, email string) *platformv1alpha1.PlatformUser {
	return &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: username,
			Email:    email,
		},
		Status: platformv1alpha1.PlatformUserStatus{
			Phase:            phaseReady,
			ForgeUserCreated: true,
		},
	}
}

// reconcileMemberTwice calls Reconcile twice: first to add the finalizer, then to do real work.
func reconcileMemberTwice(t *testing.T, r *TeamMemberReconciler, name string) (ctrl.Result, error) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: name}}
	// First call: adds finalizer
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	// Second call: actual reconciliation
	return r.Reconcile(context.Background(), req)
}

func TestTeamMemberReconciler_Happy(t *testing.T) {
	platformUser := makeReadyPlatformUser("alice", "alice", "alice@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "alice-platform"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:      "alice",
			OrganizationRef: "platform",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileMemberTwice(t, r, "alice-platform")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureOrgMembershipCalled)
	assert.False(t, fj.Called.EnsureUserCalled, "TeamMember should not call EnsureUser")

	// Status should be updated
	var updated platformv1alpha1.TeamMember
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "alice-platform"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	// Finalizer should be present
	assert.True(t, controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName))
}

func TestTeamMemberReconciler_WithTeam(t *testing.T) {
	platformUser := makeReadyPlatformUser("bob", "bob", "bob@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "bob-platform"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:      "bob",
			OrganizationRef: "platform",
			Team:         "dev-team",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileMemberTwice(t, r, "bob-platform")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureOrgMembershipCalled)
	assert.True(t, fj.Called.EnsureTeamMembershipCalled, "should call EnsureTeamMembership when spec.team is set")

	var updated platformv1alpha1.TeamMember
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "bob-platform"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
}

func TestTeamMemberReconciler_PlatformUserNotFound(t *testing.T) {
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "carol-platform"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:      "carol",
			OrganizationRef: "platform",
		},
	}
	fakeClient := newTeamMemberFakeClient(member) // no PlatformUser
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}

	// First reconcile adds finalizer
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "carol-platform"}})
	require.NoError(t, firstErr)

	// Second reconcile: PlatformUser not found → requeue
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "carol-platform"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
	assert.False(t, fj.Called.EnsureOrgMembershipCalled)
}

func TestTeamMemberReconciler_PlatformUserNotReady(t *testing.T) {
	platformUser := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "dave"},
		Spec:       platformv1alpha1.PlatformUserSpec{Username: "dave", Email: "dave@example.com"},
		Status:     platformv1alpha1.PlatformUserStatus{Phase: "Pending"},
	}
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "dave-platform"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:      "dave",
			OrganizationRef: "platform",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}

	// First reconcile adds finalizer
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "dave-platform"}})
	require.NoError(t, firstErr)

	// Second reconcile: PlatformUser not ready → requeue
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "dave-platform"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
	assert.False(t, fj.Called.EnsureOrgMembershipCalled)
}

func TestTeamMemberReconciler_ForgeError(t *testing.T) {
	platformUser := makeReadyPlatformUser("eve", "eve", "eve@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "eve-platform"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:      "eve",
			OrganizationRef: "platform",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{Error: assert.AnError}}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	// First reconcile adds finalizer (no error expected)
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "eve-platform"},
	})
	require.NoError(t, firstErr)

	// Second reconcile hits the error
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "eve-platform"},
	})
	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated platformv1alpha1.TeamMember
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "eve-platform"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0, "RetryCount should be incremented on error")
	assert.NotEmpty(t, updated.Status.LastError, "LastError should be set on error")
}

func TestTeamMemberReconciler_ClientsNotReady(t *testing.T) {
	platformUser := makeReadyPlatformUser("frank", "frank", "frank@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "frank-platform"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:      "frank",
			OrganizationRef: "platform",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	store := clients.NewStore() // not ready

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	// First reconcile adds finalizer (store not needed yet)
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "frank-platform"},
	})
	require.NoError(t, firstErr)

	// Second reconcile: clients not ready → requeue
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "frank-platform"},
	})

	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

func TestTeamMemberReconciler_FinalizerAdded(t *testing.T) {
	platformUser := makeReadyPlatformUser("grace", "grace", "grace@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "grace-platform"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:      "grace",
			OrganizationRef: "platform",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}

	// First call should add the finalizer and return early without calling any adapters
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "grace-platform"},
	})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{Requeue: true}, result)
	assert.False(t, fj.Called.EnsureOrgMembershipCalled, "EnsureOrgMembership should not be called on first reconcile")

	var updated platformv1alpha1.TeamMember
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "grace-platform"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName))
}

func TestTeamMemberReconciler_DeletionPolicyDelete(t *testing.T) {
	platformUser := makeReadyPlatformUser("henry", "henry", "henry@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "henry-platform",
			Finalizers: []string{teamMemberFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:        "henry",
			OrganizationRef: "platform",
			DeletionPolicy: platformv1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "henry-platform"},
	})
	require.NoError(t, err)

	// RemoveOrgMember should have been called
	require.Len(t, fj.Called.RemoveOrgMemberCalled, 1)
	assert.Equal(t, "platform", fj.Called.RemoveOrgMemberCalled[0].Org)
	assert.Equal(t, "henry", fj.Called.RemoveOrgMemberCalled[0].Username)

	// Object is deleted by the fake client once all finalizers are removed
	var updated platformv1alpha1.TeamMember
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "henry-platform"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName),
		"finalizer should be removed after deletion")
}

func TestTeamMemberReconciler_DeletionPolicyRetain(t *testing.T) {
	platformUser := makeReadyPlatformUser("iris", "iris", "iris@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "iris-platform",
			Finalizers: []string{teamMemberFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:        "iris",
			OrganizationRef: "platform",
			DeletionPolicy: platformv1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "iris-platform"},
	})
	require.NoError(t, err)

	// RemoveOrgMember should NOT have been called
	assert.Empty(t, fj.Called.RemoveOrgMemberCalled, "RemoveOrgMember should not be called when DeletionPolicy=Retain")

	// Object is deleted by the fake client once all finalizers are removed
	var updated platformv1alpha1.TeamMember
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "iris-platform"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName),
		"finalizer should be removed after deletion")
}

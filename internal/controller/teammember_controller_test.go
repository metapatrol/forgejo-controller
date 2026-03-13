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

func newTeamMemberStore(fg *mocks.ForgejoMock, mm *mocks.MattermostMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(fg, &mocks.WoodpeckerMock{}, mm)
	return s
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
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "alice"},
		Spec: platformv1alpha1.TeamMemberSpec{
			Username:          "alice",
			Email:             "alice@example.com",
			FullName:          "Alice Smith",
			ForgeOrganization: "platform",
			MattermostTeam:    "platform-team",
		},
	}
	fakeClient := newTeamMemberFakeClient(member)
	fj := &mocks.ForgejoMock{}
	mm := &mocks.MattermostMock{UserID: "mm-alice-123"}
	store := newTeamMemberStore(fj, mm)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileMemberTwice(t, r, "alice")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureUserCalled)
	assert.True(t, fj.Called.EnsureOrgMembershipCalled)
	assert.True(t, mm.EnsureUserCalled)
	assert.True(t, mm.EnsureTeamMembershipCalled)

	// Status should be updated
	var updated platformv1alpha1.TeamMember
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "alice"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.Equal(t, "mm-alice-123", updated.Status.MattermostUserID)
	// Finalizer should be present
	assert.True(t, controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName))
}

func TestTeamMemberReconciler_NoOptionalFields(t *testing.T) {
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "bob"},
		Spec: platformv1alpha1.TeamMemberSpec{
			Username: "bob",
			Email:    "bob@example.com",
			// No ForgeOrganization, no MattermostTeam, no SSHPublicKey
		},
	}
	fakeClient := newTeamMemberFakeClient(member)
	fj := &mocks.ForgejoMock{}
	mm := &mocks.MattermostMock{UserID: "mm-bob-456"}
	store := newTeamMemberStore(fj, mm)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileMemberTwice(t, r, "bob")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureUserCalled)
	assert.False(t, fj.Called.EnsureOrgMembershipCalled, "should not call EnsureOrgMembership without ForgeOrganization")
	assert.False(t, fj.Called.EnsureSSHKeyCalled, "should not call EnsureSSHKey without SSHPublicKey")
	assert.False(t, mm.EnsureTeamMembershipCalled, "should not call EnsureTeamMembership without MattermostTeam")
}

func TestTeamMemberReconciler_ForgeError(t *testing.T) {
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "carol"},
		Spec:       platformv1alpha1.TeamMemberSpec{Username: "carol", Email: "carol@example.com"},
	}
	fakeClient := newTeamMemberFakeClient(member)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{Error: assert.AnError}}
	store := newTeamMemberStore(fj, &mocks.MattermostMock{})

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	// First reconcile adds finalizer (no error expected)
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "carol"},
	})
	require.NoError(t, firstErr)

	// Second reconcile hits the error
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "carol"},
	})
	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated platformv1alpha1.TeamMember
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "carol"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0, "RetryCount should be incremented on error")
	assert.NotEmpty(t, updated.Status.LastError, "LastError should be set on error")
}

func TestTeamMemberReconciler_ClientsNotReady(t *testing.T) {
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "dave"},
		Spec:       platformv1alpha1.TeamMemberSpec{Username: "dave", Email: "dave@example.com"},
	}
	fakeClient := newTeamMemberFakeClient(member)
	store := clients.NewStore() // not ready

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	// First reconcile adds finalizer (store not needed yet)
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "dave"},
	})
	require.NoError(t, firstErr)

	// Second reconcile: clients not ready → requeue
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "dave"},
	})

	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

func TestTeamMemberReconciler_FinalizerAdded(t *testing.T) {
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "eve"},
		Spec: platformv1alpha1.TeamMemberSpec{
			Username: "eve",
			Email:    "eve@example.com",
		},
	}
	fakeClient := newTeamMemberFakeClient(member)
	fj := &mocks.ForgejoMock{}
	mm := &mocks.MattermostMock{UserID: "mm-eve-789"}
	store := newTeamMemberStore(fj, mm)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}

	// First call should add the finalizer and return early without calling any adapters
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "eve"},
	})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.False(t, fj.Called.EnsureUserCalled, "EnsureUser should not be called on first reconcile")
	assert.False(t, mm.EnsureUserCalled, "EnsureUser (mm) should not be called on first reconcile")

	var updated platformv1alpha1.TeamMember
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "eve"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName))
}

func TestTeamMemberReconciler_DeletionPolicyDelete(t *testing.T) {
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "frank",
			Finalizers: []string{teamMemberFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: platformv1alpha1.TeamMemberSpec{
			Username:          "frank",
			Email:             "frank@example.com",
			ForgeOrganization: "platform",
			DeletionPolicy:    platformv1alpha1.DeletionPolicyDelete,
		},
		Status: platformv1alpha1.TeamMemberStatus{
			MattermostUserID: "mm-frank-999",
		},
	}
	fakeClient := newTeamMemberFakeClient(member)
	fj := &mocks.ForgejoMock{}
	mm := &mocks.MattermostMock{}
	store := newTeamMemberStore(fj, mm)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "frank"},
	})
	require.NoError(t, err)

	// RemoveOrgMember should have been called
	require.Len(t, fj.Called.RemoveOrgMemberCalled, 1)
	assert.Equal(t, "platform", fj.Called.RemoveOrgMemberCalled[0].Org)
	assert.Equal(t, "frank", fj.Called.RemoveOrgMemberCalled[0].Username)

	// DeactivateUser should have been called
	require.Len(t, mm.DeactivateUserCalled, 1)
	assert.Equal(t, "mm-frank-999", mm.DeactivateUserCalled[0])

	// Object is deleted by the fake client once all finalizers are removed
	var updated platformv1alpha1.TeamMember
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "frank"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName),
		"finalizer should be removed after deletion")
}

func TestTeamMemberReconciler_DeletionPolicyRetain(t *testing.T) {
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "grace",
			Finalizers: []string{teamMemberFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: platformv1alpha1.TeamMemberSpec{
			Username:          "grace",
			Email:             "grace@example.com",
			ForgeOrganization: "platform",
			DeletionPolicy:    platformv1alpha1.DeletionPolicyRetain,
		},
		Status: platformv1alpha1.TeamMemberStatus{
			MattermostUserID: "mm-grace-111",
		},
	}
	fakeClient := newTeamMemberFakeClient(member)
	fj := &mocks.ForgejoMock{}
	mm := &mocks.MattermostMock{}
	store := newTeamMemberStore(fj, mm)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "grace"},
	})
	require.NoError(t, err)

	// RemoveOrgMember should NOT have been called
	assert.Empty(t, fj.Called.RemoveOrgMemberCalled, "RemoveOrgMember should not be called when DeletionPolicy=Retain")

	// DeactivateUser should NOT have been called
	assert.Empty(t, mm.DeactivateUserCalled, "DeactivateUser should not be called when DeletionPolicy=Retain")

	// Object is deleted by the fake client once all finalizers are removed
	var updated platformv1alpha1.TeamMember
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "grace"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName),
		"finalizer should be removed after deletion")
}

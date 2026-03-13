package controller

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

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
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "alice"},
	})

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
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "bob"},
	})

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
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "carol"},
	})

	assert.Error(t, err)
}

func TestTeamMemberReconciler_ClientsNotReady(t *testing.T) {
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "dave"},
		Spec:       platformv1alpha1.TeamMemberSpec{Username: "dave", Email: "dave@example.com"},
	}
	fakeClient := newTeamMemberFakeClient(member)
	store := clients.NewStore() // not ready

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "dave"},
	})

	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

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
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	return r.Reconcile(context.Background(), req)
}

// TestTeamMemberReconciler_AddsToNamedTeam verifies that TeamMember.spec.team is
// the authoritative target — the user is added to exactly that team, with the
// PlatformUser's Forgejo username resolved from the userRef.
func TestTeamMemberReconciler_AddsToNamedTeam(t *testing.T) {
	platformUser := makeReadyPlatformUser("alice", "alice-fj", "alice@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "alice-devs"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:         "alice",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileMemberTwice(t, r, "alice-devs")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureTeamMembershipCalled)
	assert.Equal(t, "platform", fj.Called.EnsureTeamMembershipArgs.Org)
	assert.Equal(t, "devs", fj.Called.EnsureTeamMembershipArgs.Team)
	assert.Equal(t, "alice-fj", fj.Called.EnsureTeamMembershipArgs.Username,
		"must use spec.username from the resolved PlatformUser, not CR name")

	var updated platformv1alpha1.TeamMember
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "alice-devs"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.True(t, controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName))
}

// TestTeamMemberReconciler_OwnersTeamRoute verifies that targeting the built-in
// "Owners" team (the way to grant org-admin) is just the same code path.
func TestTeamMemberReconciler_OwnersTeamRoute(t *testing.T) {
	platformUser := makeReadyPlatformUser("admin", "admin-fj", "admin@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "admin-owners"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:         "admin",
			OrganizationRef: "platform",
			Team:            "Owners",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileMemberTwice(t, r, "admin-owners")

	require.NoError(t, err)
	assert.True(t, fj.Called.EnsureTeamMembershipCalled)
	assert.Equal(t, "Owners", fj.Called.EnsureTeamMembershipArgs.Team)
}

func TestTeamMemberReconciler_PlatformUserNotFound(t *testing.T) {
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "carol-platform"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:         "carol",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newTeamMemberFakeClient(member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "carol-platform"}})
	require.NoError(t, firstErr)

	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "carol-platform"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
	assert.False(t, fj.Called.EnsureTeamMembershipCalled,
		"Forgejo must not be touched while waiting for the PlatformUser")
}

func TestTeamMemberReconciler_PlatformUserNotReady(t *testing.T) {
	platformUser := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "dave"},
		Spec:       platformv1alpha1.PlatformUserSpec{Username: "dave", Email: "dave@example.com"},
		Status:     platformv1alpha1.PlatformUserStatus{Phase: "Pending"},
	}
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "dave-devs"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:         "dave",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "dave-devs"}})
	require.NoError(t, firstErr)

	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "dave-devs"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
	assert.False(t, fj.Called.EnsureTeamMembershipCalled)
}

func TestTeamMemberReconciler_ForgeError(t *testing.T) {
	platformUser := makeReadyPlatformUser("eve", "eve", "eve@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "eve-devs"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:         "eve",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{Error: assert.AnError}}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "eve-devs"}})
	require.NoError(t, firstErr)

	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "eve-devs"}})
	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady)

	var updated platformv1alpha1.TeamMember
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "eve-devs"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0)
	assert.NotEmpty(t, updated.Status.LastError)
}

func TestTeamMemberReconciler_ClientsNotReady(t *testing.T) {
	platformUser := makeReadyPlatformUser("frank", "frank", "frank@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "frank-devs"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:         "frank",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	store := clients.NewStore()

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "frank-devs"}})
	require.NoError(t, firstErr)

	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "frank-devs"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

func TestTeamMemberReconciler_FinalizerAdded(t *testing.T) {
	platformUser := makeReadyPlatformUser("grace", "grace", "grace@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "grace-devs"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:         "grace",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "grace-devs"}})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{Requeue: true}, result)
	assert.False(t, fj.Called.EnsureTeamMembershipCalled,
		"adapter must not be touched on the finalizer-add reconcile")

	var updated platformv1alpha1.TeamMember
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "grace-devs"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName))
}

// TestTeamMemberReconciler_DeletionPolicyDelete verifies the deletion path: the user
// is removed from the *named team* (not from "the org") so that other TeamMember CRs
// referencing the same user but a different team remain intact.
func TestTeamMemberReconciler_DeletionPolicyDelete(t *testing.T) {
	platformUser := makeReadyPlatformUser("henry", "henry-fj", "henry@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "henry-devs",
			Finalizers:        []string{teamMemberFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:         "henry",
			OrganizationRef: "platform",
			Team:            "devs",
			DeletionPolicy:  platformv1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "henry-devs"}})
	require.NoError(t, err)

	require.Len(t, fj.Called.RemoveTeamMembershipCalled, 1)
	assert.Equal(t, "platform", fj.Called.RemoveTeamMembershipCalled[0].Org)
	assert.Equal(t, "devs", fj.Called.RemoveTeamMembershipCalled[0].Team)
	assert.Equal(t, "henry-fj", fj.Called.RemoveTeamMembershipCalled[0].Username)

	var updated platformv1alpha1.TeamMember
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "henry-devs"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName),
		"finalizer should be removed after deletion")
}

func TestTeamMemberReconciler_DeletionPolicyRetain(t *testing.T) {
	platformUser := makeReadyPlatformUser("iris", "iris", "iris@example.com")
	member := &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "iris-devs",
			Finalizers:        []string{teamMemberFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:         "iris",
			OrganizationRef: "platform",
			Team:            "devs",
			DeletionPolicy:  platformv1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newTeamMemberFakeClient(platformUser, member)
	fj := &mocks.ForgejoMock{}
	store := newTeamMemberStore(fj)

	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "iris-devs"}})
	require.NoError(t, err)

	assert.Empty(t, fj.Called.RemoveTeamMembershipCalled,
		"RemoveTeamMembership must not be called when DeletionPolicy=Retain")

	var updated platformv1alpha1.TeamMember
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "iris-devs"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName),
		"finalizer should be removed after deletion")
}

// TestTeamMemberReconciler_FindMembersForUser verifies that a watch event on a
// PlatformUser only enqueues TeamMembers that reference it by metadata.name —
// not by Forgejo username, not unrelated members.
func TestTeamMemberReconciler_FindMembersForUser(t *testing.T) {
	members := []client.Object{
		&platformv1alpha1.TeamMember{
			ObjectMeta: metav1.ObjectMeta{Name: "alice-devs"},
			Spec:       platformv1alpha1.TeamMemberSpec{UserRef: "alice", OrganizationRef: "org-a", Team: "devs"},
		},
		&platformv1alpha1.TeamMember{
			ObjectMeta: metav1.ObjectMeta{Name: "alice-qa"},
			Spec:       platformv1alpha1.TeamMemberSpec{UserRef: "alice", OrganizationRef: "org-a", Team: "qa"},
		},
		&platformv1alpha1.TeamMember{
			ObjectMeta: metav1.ObjectMeta{Name: "bob-devs"},
			Spec:       platformv1alpha1.TeamMemberSpec{UserRef: "bob", OrganizationRef: "org-a", Team: "devs"},
		},
	}
	fakeClient := newTeamMemberFakeClient(members...)
	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme()}

	requests := r.findMembersForUser(context.Background(), &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "alice"},
	})
	got := namesOf(requests)
	assert.ElementsMatch(t, []string{"alice-devs", "alice-qa"}, got,
		"only TeamMembers with userRef=alice should be enqueued")
}

// TestTeamMemberReconciler_FindMembersForTeam verifies that a watch event on a
// ForgeTeam enqueues TeamMembers matched on the effective Forgejo team name
// (spec.name overrides metadata.name) plus organizationRef.
func TestTeamMemberReconciler_FindMembersForTeam(t *testing.T) {
	// ForgeTeam with metadata.name=bots-team but spec.name="Bots" — TeamMembers
	// must reference the Forgejo-side name, not the CR name.
	team := &platformv1alpha1.ForgeTeam{
		ObjectMeta: metav1.ObjectMeta{Name: "bots-team"},
		Spec:       platformv1alpha1.ForgeTeamSpec{Name: "Bots", OrganizationRef: "bots", Permission: "admin"},
	}
	members := []client.Object{
		// Match: same org + same effective team name.
		&platformv1alpha1.TeamMember{
			ObjectMeta: metav1.ObjectMeta{Name: "ci-bots"},
			Spec:       platformv1alpha1.TeamMemberSpec{UserRef: "ci", OrganizationRef: "bots", Team: "Bots"},
		},
		// Same team name but different org → must NOT match.
		&platformv1alpha1.TeamMember{
			ObjectMeta: metav1.ObjectMeta{Name: "ci-other-bots"},
			Spec:       platformv1alpha1.TeamMemberSpec{UserRef: "ci", OrganizationRef: "other-org", Team: "Bots"},
		},
		// Same org but team name uses metadata.name → must NOT match.
		&platformv1alpha1.TeamMember{
			ObjectMeta: metav1.ObjectMeta{Name: "ci-bots-team"},
			Spec:       platformv1alpha1.TeamMemberSpec{UserRef: "ci", OrganizationRef: "bots", Team: "bots-team"},
		},
	}
	fakeClient := newTeamMemberFakeClient(members...)
	r := &TeamMemberReconciler{Client: fakeClient, Scheme: fakeClient.Scheme()}

	requests := r.findMembersForTeam(context.Background(), team)
	got := namesOf(requests)
	assert.Equal(t, []string{"ci-bots"}, got,
		"only the TeamMember with org=bots AND team=Bots (spec.name) should be enqueued")
}

func namesOf(reqs []ctrl.Request) []string {
	out := make([]string, len(reqs))
	for i, r := range reqs {
		out[i] = r.Name
	}
	return out
}

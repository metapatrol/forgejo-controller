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

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forge-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forge-operator/internal/clients"
	"k8s.io/apimachinery/pkg/runtime"
)

func newMembershipFakeClient(objs ...client.Object) client.Client {
	scheme := runtime.NewScheme()
	_ = forgev1alpha1.AddToScheme(scheme)
	_ = clientgoscheme.AddToScheme(scheme)
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).WithStatusSubresource(objs...).Build()
}

func newMembershipStore(fg *mocks.ForgejoMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(testForgejoKey, fg)
	return s
}

// makeReadyUser creates a User with Ready status for test fixtures.
func makeReadyUser(name, username, email string) *forgev1alpha1.User {
	return &forgev1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name},
		Spec: forgev1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username: username,
			Email:    email,
		},
		Status: forgev1alpha1.UserStatus{
			Phase:            phaseReady,
			ForgeUserCreated: true,
		},
	}
}

// reconcileMemberTwice calls Reconcile twice: first to add the finalizer, then to do real work.
func reconcileMemberTwice(t *testing.T, r *MembershipReconciler, name string) (ctrl.Result, error) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name}}
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	return r.Reconcile(context.Background(), req)
}

// TestMembershipReconciler_AddsToNamedTeam verifies that Membership.spec.team is
// the authoritative target — the user is added to exactly that team, with the
// User's Forgejo username resolved from the userRef.
func TestMembershipReconciler_AddsToNamedTeam(t *testing.T) {
	user := makeReadyUser("alice", "alice-fj", "alice@example.com")
	member := &forgev1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "alice-devs"},
		Spec: forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(),
			UserRef:         "alice",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newMembershipFakeClient(user, member)
	fj := &mocks.ForgejoMock{}
	store := newMembershipStore(fj)

	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileMemberTwice(t, r, "alice-devs")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureMembershipshipCalled)
	assert.Equal(t, "platform", fj.Called.EnsureMembershipshipArgs.Org)
	assert.Equal(t, "devs", fj.Called.EnsureMembershipshipArgs.Team)
	assert.Equal(t, "alice-fj", fj.Called.EnsureMembershipshipArgs.Username,
		"must use spec.username from the resolved User, not CR name")

	var updated forgev1alpha1.Membership
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "alice-devs"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.True(t, controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName))
}

// TestMembershipReconciler_OwnersTeamRoute verifies that targeting the built-in
// "Owners" team (the way to grant org-admin) is just the same code path.
func TestMembershipReconciler_OwnersTeamRoute(t *testing.T) {
	user := makeReadyUser("admin", "admin-fj", "admin@example.com")
	member := &forgev1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "admin-owners"},
		Spec: forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(),
			UserRef:         "admin",
			OrganizationRef: "platform",
			Team:            "Owners",
		},
	}
	fakeClient := newMembershipFakeClient(user, member)
	fj := &mocks.ForgejoMock{}
	store := newMembershipStore(fj)

	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileMemberTwice(t, r, "admin-owners")

	require.NoError(t, err)
	assert.True(t, fj.Called.EnsureMembershipshipCalled)
	assert.Equal(t, "Owners", fj.Called.EnsureMembershipshipArgs.Team)
}

func TestMembershipReconciler_UserNotFound(t *testing.T) {
	member := &forgev1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "carol-forgejo"},
		Spec: forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(),
			UserRef:         "carol",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newMembershipFakeClient(member)
	fj := &mocks.ForgejoMock{}
	store := newMembershipStore(fj)

	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "carol-forgejo"}})
	require.NoError(t, firstErr)

	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "carol-forgejo"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
	assert.False(t, fj.Called.EnsureMembershipshipCalled,
		"Forgejo must not be touched while waiting for the User")
}

func TestMembershipReconciler_UserNotReady(t *testing.T) {
	user := &forgev1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "dave"},
		Spec:       forgev1alpha1.UserSpec{ForgejoRef: testForgejoRef(), Username: "dave", Email: "dave@example.com"},
		Status:     forgev1alpha1.UserStatus{Phase: "Pending"},
	}
	member := &forgev1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "dave-devs"},
		Spec: forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(),
			UserRef:         "dave",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newMembershipFakeClient(user, member)
	fj := &mocks.ForgejoMock{}
	store := newMembershipStore(fj)

	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "dave-devs"}})
	require.NoError(t, firstErr)

	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "dave-devs"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
	assert.False(t, fj.Called.EnsureMembershipshipCalled)
}

func TestMembershipReconciler_ForgeError(t *testing.T) {
	user := makeReadyUser("eve", "eve", "eve@example.com")
	member := &forgev1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "eve-devs"},
		Spec: forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(),
			UserRef:         "eve",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newMembershipFakeClient(user, member)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{Error: assert.AnError}}
	store := newMembershipStore(fj)

	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "eve-devs"}})
	require.NoError(t, firstErr)

	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "eve-devs"}})
	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady)

	var updated forgev1alpha1.Membership
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "eve-devs"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0)
	assert.NotEmpty(t, updated.Status.LastError)
}

func TestMembershipReconciler_ClientsNotReady(t *testing.T) {
	user := makeReadyUser("frank", "frank", "frank@example.com")
	member := &forgev1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "frank-devs"},
		Spec: forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(),
			UserRef:         "frank",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newMembershipFakeClient(user, member)
	store := clients.NewStore()

	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "frank-devs"}})
	require.NoError(t, firstErr)

	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "frank-devs"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

func TestMembershipReconciler_FinalizerAdded(t *testing.T) {
	user := makeReadyUser("grace", "grace", "grace@example.com")
	member := &forgev1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "grace-devs"},
		Spec: forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(),
			UserRef:         "grace",
			OrganizationRef: "platform",
			Team:            "devs",
		},
	}
	fakeClient := newMembershipFakeClient(user, member)
	fj := &mocks.ForgejoMock{}
	store := newMembershipStore(fj)

	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "grace-devs"}})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{Requeue: true}, result)
	assert.False(t, fj.Called.EnsureMembershipshipCalled,
		"adapter must not be touched on the finalizer-add reconcile")

	var updated forgev1alpha1.Membership
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "grace-devs"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName))
}

// TestMembershipReconciler_DeletionPolicyDelete verifies the deletion path: the user
// is removed from the *named team* (not from "the org") so that other Membership CRs
// referencing the same user but a different team remain intact.
func TestMembershipReconciler_DeletionPolicyDelete(t *testing.T) {
	user := makeReadyUser("henry", "henry-fj", "henry@example.com")
	member := &forgev1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "henry-devs",
			Finalizers:        []string{teamMemberFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(),
			UserRef:         "henry",
			OrganizationRef: "platform",
			Team:            "devs",
			DeletionPolicy:  forgev1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newMembershipFakeClient(user, member)
	fj := &mocks.ForgejoMock{}
	store := newMembershipStore(fj)

	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "henry-devs"}})
	require.NoError(t, err)

	require.Len(t, fj.Called.RemoveMembershipshipCalled, 1)
	assert.Equal(t, "platform", fj.Called.RemoveMembershipshipCalled[0].Org)
	assert.Equal(t, "devs", fj.Called.RemoveMembershipshipCalled[0].Team)
	assert.Equal(t, "henry-fj", fj.Called.RemoveMembershipshipCalled[0].Username)

	var updated forgev1alpha1.Membership
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "henry-devs"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName),
		"finalizer should be removed after deletion")
}

func TestMembershipReconciler_DeletionPolicyRetain(t *testing.T) {
	user := makeReadyUser("iris", "iris", "iris@example.com")
	member := &forgev1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "iris-devs",
			Finalizers:        []string{teamMemberFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(),
			UserRef:         "iris",
			OrganizationRef: "platform",
			Team:            "devs",
			DeletionPolicy:  forgev1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newMembershipFakeClient(user, member)
	fj := &mocks.ForgejoMock{}
	store := newMembershipStore(fj)

	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "iris-devs"}})
	require.NoError(t, err)

	assert.Empty(t, fj.Called.RemoveMembershipshipCalled,
		"RemoveMembershipship must not be called when DeletionPolicy=Retain")

	var updated forgev1alpha1.Membership
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "iris-devs"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, teamMemberFinalizerName),
		"finalizer should be removed after deletion")
}

// TestMembershipReconciler_FindMembersForUser verifies that a watch event on a
// User only enqueues Memberships that reference it by metadata.name —
// not by Forgejo username, not unrelated members.
func TestMembershipReconciler_FindMembersForUser(t *testing.T) {
	members := []client.Object{
		&forgev1alpha1.Membership{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "alice-devs"},
			Spec:       forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(), UserRef: "alice", OrganizationRef: "org-a", Team: "devs"},
		},
		&forgev1alpha1.Membership{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "alice-qa"},
			Spec:       forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(), UserRef: "alice", OrganizationRef: "org-a", Team: "qa"},
		},
		&forgev1alpha1.Membership{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "bob-devs"},
			Spec:       forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(), UserRef: "bob", OrganizationRef: "org-a", Team: "devs"},
		},
	}
	fakeClient := newMembershipFakeClient(members...)
	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme()}

	requests := r.findMembersForUser(context.Background(), &forgev1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "alice"},
	})
	got := namesOf(requests)
	assert.ElementsMatch(t, []string{"alice-devs", "alice-qa"}, got,
		"only Memberships with userRef=alice should be enqueued")
}

// TestMembershipReconciler_FindMembersForTeam verifies that a watch event on a
// Team enqueues Memberships matched on the effective Forgejo team name
// (spec.name overrides metadata.name) plus organizationRef.
func TestMembershipReconciler_FindMembersForTeam(t *testing.T) {
	// Team with metadata.name=bots-team but spec.name="Bots" — Memberships
	// must reference the Forgejo-side name, not the CR name.
	team := &forgev1alpha1.Team{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "bots-team"},
		Spec:       forgev1alpha1.TeamSpec{ForgejoRef: testForgejoRef(), Name: "Bots", OrganizationRef: "bots", Permission: "admin"},
	}
	members := []client.Object{
		// Match: same org + same effective team name.
		&forgev1alpha1.Membership{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "ci-bots"},
			Spec:       forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(), UserRef: "ci", OrganizationRef: "bots", Team: "Bots"},
		},
		// Same team name but different org → must NOT match.
		&forgev1alpha1.Membership{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "ci-other-bots"},
			Spec:       forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(), UserRef: "ci", OrganizationRef: "other-org", Team: "Bots"},
		},
		// Same org but team name uses metadata.name → must NOT match.
		&forgev1alpha1.Membership{
			ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "ci-bots-team"},
			Spec:       forgev1alpha1.MembershipSpec{ForgejoRef: testForgejoRef(), UserRef: "ci", OrganizationRef: "bots", Team: "bots-team"},
		},
	}
	fakeClient := newMembershipFakeClient(members...)
	r := &MembershipReconciler{Client: fakeClient, Scheme: fakeClient.Scheme()}

	requests := r.findMembersForTeam(context.Background(), team)
	got := namesOf(requests)
	assert.Equal(t, []string{"ci-bots"}, got,
		"only the Membership with org=bots AND team=Bots (spec.name) should be enqueued")
}

func namesOf(reqs []ctrl.Request) []string {
	out := make([]string, len(reqs))
	for i, r := range reqs {
		out[i] = r.Name
	}
	return out
}

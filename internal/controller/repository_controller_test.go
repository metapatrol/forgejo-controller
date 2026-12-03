package controller

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

// reconcileRepoTwice calls Reconcile twice: first to add the finalizer, then to do real work.
func reconcileRepoTwice(t *testing.T, r *RepositoryReconciler, name string) (ctrl.Result, error) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name}}
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	return r.Reconcile(context.Background(), req)
}

func TestRepositoryReconciler_NoCIHappy(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "my-repo"},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef:    forgejov1alpha1.OwnerRef{Name: "test-org"},
			Description: "A test repo",
			Private:     false,
		},
	}
	fakeClient := newFakeClient(repo,
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, HTMLURL: "https://forgejo/test-org/my-repo"},
		},
	}
	store := newStore(fj)

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileRepoTwice(t, r, "my-repo")

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureRepoCalled)
	var updated forgejov1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

func TestRepositoryReconciler_FinalizerAdded(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "my-repo"},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgejov1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "my-repo"},
	})
	require.NoError(t, err)
	assert.Equal(t, requeueNow, result)
	assert.False(t, fj.Called.EnsureRepoCalled, "EnsureRepo should not be called on first reconcile")

	var updated forgejov1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

func TestRepositoryReconciler_DeletionPolicyDelete(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:  testNamespace,
			Name:       "my-repo",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef:       forgejov1alpha1.OwnerRef{Name: "test-org"},
			DeletionPolicy: forgejov1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newFakeClient(repo,
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "my-repo"},
	})
	require.NoError(t, err)

	require.Len(t, fj.Called.DeleteRepoCalled, 1)
	assert.Equal(t, "test-org", fj.Called.DeleteRepoCalled[0].Org)
	assert.Equal(t, "my-repo", fj.Called.DeleteRepoCalled[0].Repo)

	var updated forgejov1alpha1.Repository
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestRepositoryReconciler_DeletionPolicyRetain(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:  testNamespace,
			Name:       "my-repo",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef:       forgejov1alpha1.OwnerRef{Name: "test-org"},
			DeletionPolicy: forgejov1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newFakeClient(repo,
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "my-repo"},
	})
	require.NoError(t, err)

	assert.Empty(t, fj.Called.DeleteRepoCalled, "DeleteRepo should not be called when DeletionPolicy=Retain")

	var updated forgejov1alpha1.Repository
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestRepositoryReconciler_ForgejoError(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "err-repo"},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgejov1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{Error: errors.New("forgejo error")},
	}
	store := newStore(fj)

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileRepoTwice(t, r, "err-repo")

	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated forgejov1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "err-repo"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0, "RetryCount should be incremented on error")
	assert.NotEmpty(t, updated.Status.LastError, "LastError should be set on error")
}

func TestRepositoryReconciler_ClientsNotReady(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "pending-repo"},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgejov1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	store := clients.NewStore()

	r := &RepositoryReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileRepoTwice(t, r, "pending-repo")

	assert.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

// spec.actions is opt-in: without it the controller must not touch the unit, so a
// repository switched on by hand in the web UI keeps working.
func TestRepositoryReconciler_ActionsUnsetLeavesUnitAlone(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "my-repo"},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgejov1alpha1.OwnerRef{Name: "test-org"},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			// Forgejo reports the unit as on; the controller only records it.
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, ActionsEnabled: true},
		},
	}
	store := newStore(fj)

	r := &RepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileRepoTwice(t, r, "my-repo")
	require.NoError(t, err)

	assert.Nil(t, fj.Called.EnsureRepoSpec.HasActions, "unmanaged unit must be passed as nil")

	var updated forgejov1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated))
	assert.True(t, updated.Status.ActionsEnabled, "observed unit state is reported even when unmanaged")
}

func TestRepositoryReconciler_ActionsEnabled(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "my-repo"},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgejov1alpha1.OwnerRef{Name: "test-org"},
			Units:    &forgejov1alpha1.RepositoryUnits{Actions: ptr.To(true)},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, ActionsEnabled: true},
		},
	}
	store := newStore(fj)

	r := &RepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileRepoTwice(t, r, "my-repo")
	require.NoError(t, err)

	require.NotNil(t, fj.Called.EnsureRepoSpec.HasActions)
	assert.True(t, *fj.Called.EnsureRepoSpec.HasActions)

	var updated forgejov1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated))
	assert.True(t, updated.Status.ActionsEnabled)
}

// Enabled: false is an instruction to switch the unit off, not to stop managing it.
func TestRepositoryReconciler_ActionsDisabled(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "my-repo"},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef: forgejov1alpha1.OwnerRef{Name: "test-org"},
			Units:    &forgejov1alpha1.RepositoryUnits{Actions: ptr.To(false)},
		},
	}
	fakeClient := newFakeClient(repo,
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{
			EnsureRepoResult: forgejoAdapter.RepoResult{ID: 42, ActionsEnabled: false},
		},
	}
	store := newStore(fj)

	r := &RepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileRepoTwice(t, r, "my-repo")
	require.NoError(t, err)

	require.NotNil(t, fj.Called.EnsureRepoSpec.HasActions)
	assert.False(t, *fj.Called.EnsureRepoSpec.HasActions)

	var updated forgejov1alpha1.Repository
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "my-repo"}, &updated))
	assert.False(t, updated.Status.ActionsEnabled)
}

// Forgejo answers 200 to a default-branch change it will not make: pointing the
// default at a branch that does not exist is silently refused. Reporting Ready
// there would claim the spec was met.
func TestRepositoryReportsADefaultBranchThatDidNotTake(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "handmade",
			Finalizers: []string{forgeFinalizerName},
		},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef:    testForgejoRef(),
			OwnerRef:      forgejov1alpha1.OwnerRef{Kind: "Organization", Name: "legacy"},
			DefaultBranch: "main",
		},
	}
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "legacy"},
		Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef()},
	}
	c := newOperatorFakeClient(repo, org)
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		EnsureRepoResult: forgejoAdapter.RepoResult{
			ID: 1, HTMLURL: "http://x/legacy/handmade", Exists: true, DefaultBranch: "trunk",
		},
	}}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &RepositoryReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "handmade"}})
	require.NoError(t, err)

	var got forgejov1alpha1.Repository
	require.NoError(t, c.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "handmade"}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, `spec.defaultBranch is "main"`)
	assert.Contains(t, got.Status.LastError, `still uses "trunk"`)
}

// Every unit and merge setting is opt-in. A manifest that says nothing about the
// wiki must not switch it off — that is what makes adopting a repository safe.
func TestRepositoryLeavesUndeclaredUnitsAlone(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "quiet", Finalizers: []string{forgeFinalizerName},
		},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			OwnerRef:   forgejov1alpha1.OwnerRef{Kind: "Organization", Name: "test-org"},
			Units:      &forgejov1alpha1.RepositoryUnits{Issues: ptr.To(false)},
			Merge: &forgejov1alpha1.RepositoryMerge{AllowSquash: ptr.To(true), DefaultStyle: "squash",
				AllowRebaseUpdate: ptr.To(true), DefaultUpdateStyle: "rebase"},
		},
	}
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"},
		Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef()},
	}
	c := newOperatorFakeClient(repo, org)
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		EnsureRepoResult: forgejoAdapter.RepoResult{ID: 1, Exists: true},
	}}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &RepositoryReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "quiet"}})
	require.NoError(t, err)

	got := fg.Called.EnsureRepoSpec
	require.NotNil(t, got.HasIssues)
	assert.False(t, *got.HasIssues, "what the manifest declares is passed on")
	assert.Nil(t, got.HasWiki, "what it does not declare stays nil, and nil means untouched")
	assert.Nil(t, got.HasActions)
	require.NotNil(t, got.AllowSquash)
	assert.True(t, *got.AllowSquash)
	assert.Equal(t, "squash", got.DefaultMergeStyle)
	assert.Equal(t, "rebase", got.DefaultUpdateStyle)
	require.NotNil(t, got.AllowRebaseUpdate)
	assert.True(t, *got.AllowRebaseUpdate)
	assert.Nil(t, got.AllowMerge, "an undeclared merge style is not turned off")
	assert.Nil(t, got.Archived)
}

// The push mirror API has no update, so a changed one is deleted and recreated —
// and the credential cannot be read back, so a rotated Secret is noticed only by
// the hash the status keeps.
func TestPushMirrorsReplaceRatherThanEdit(t *testing.T) {
	ctx := context.Background()
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirror-token"},
		Data:       map[string][]byte{"token": []byte("first")},
	}
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirrored"},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			PushMirrors: []forgejov1alpha1.PushMirror{{
				RemoteAddress: "https://example.invalid/x.git",
				Interval:      "8h0m0s",
				Username:      "git",
				PasswordSecretRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "mirror-token"}, Key: "token",
				},
			}},
		},
	}
	c := newOperatorFakeClient(repo, secret)
	fg := &mocks.ForgejoMock{}

	// Nothing there yet: it is created, and the hash is recorded.
	got, err := syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	require.Len(t, fg.Called.PushMirrorsCreated, 1)
	require.Len(t, got, 1)
	assert.NotEmpty(t, got[0].CredentialHash)
	assert.Equal(t, "mirror-https://example.invalid/x.git", got[0].RemoteName)

	// Unchanged: Forgejo already has it, nothing happens.
	repo.Status.PushMirrors = got
	fg.Called.PushMirrors = []forgejoAdapter.PushMirrorState{{
		RemoteAddress: "https://example.invalid/x.git", RemoteName: "m1", Interval: "8h0m0s",
	}}
	fg.Called.PushMirrorsCreated = nil
	_, err = syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	assert.Empty(t, fg.Called.PushMirrorsCreated, "an unchanged mirror is left alone")
	assert.Empty(t, fg.Called.PushMirrorsDeleted)

	// The credential rotates. Forgejo cannot be asked, so the hash is the only
	// signal — and the mirror has to go and come back.
	secret.Data["token"] = []byte("second")
	require.NoError(t, c.Update(ctx, secret))
	_, err = syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	assert.Equal(t, []string{"m1"}, fg.Called.PushMirrorsDeleted)
	require.Len(t, fg.Called.PushMirrorsCreated, 1, "and is created again with the new credential")
	assert.Equal(t, "second", fg.Called.PushMirrorsCreated[0].Password)
}

// A mirror Forgejo has that the manifest does not name is removed. The manifest
// is the list, not a starting set.
func TestPushMirrorsRemoveWhatTheyRecordedAndNoLongerDeclare(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirrored"},
		Spec:       forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef()},
		Status: forgejov1alpha1.RepositoryStatus{PushMirrors: []forgejov1alpha1.PushMirrorStatus{
			{RemoteAddress: "https://stale.invalid/x.git", RemoteName: "stale"},
		}},
	}
	c := newOperatorFakeClient(repo)
	fg := &mocks.ForgejoMock{}
	fg.Called.PushMirrors = []forgejoAdapter.PushMirrorState{
		{RemoteAddress: "https://stale.invalid/x.git", RemoteName: "stale"},
	}
	got, err := syncPushMirrors(context.Background(), c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Equal(t, []string{"stale"}, fg.Called.PushMirrorsDeleted)
}

// A Repository declared for any other reason — its collaborators, its units —
// must not take a hand-made mirror with it (forgejo-controller#27, #32).
func TestPushMirrorsLeaveAMirrorTheyNeverRecorded(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirrored"},
		Spec:       forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef()},
	}
	c := newOperatorFakeClient(repo)
	fg := &mocks.ForgejoMock{}
	fg.Called.PushMirrors = []forgejoAdapter.PushMirrorState{
		{RemoteAddress: "ssh://git@github.com/example-org/x.git", RemoteName: "by-hand", PublicKey: "ssh-ed25519 AAAA-installed"},
	}
	got, err := syncPushMirrors(context.Background(), c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Empty(t, fg.Called.PushMirrorsDeleted)
}

// Declaring a mirror that exists adopts it as it is. Treating the missing
// record as a changed credential replaced it, and an SSH mirror replaced is one
// whose key the remote no longer accepts.
func TestPushMirrorsAdoptAnExistingSSHMirrorWithoutReplacingIt(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirrored"},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			PushMirrors: []forgejov1alpha1.PushMirror{{
				RemoteAddress: "ssh://git@github.com/example-org/x.git",
				Interval:      "8h",
				SyncOnCommit:  true,
				BranchFilter:  "main,develop",
				SSH:           true,
			}},
		},
	}
	c := newOperatorFakeClient(repo)
	fg := &mocks.ForgejoMock{}
	fg.Called.PushMirrors = []forgejoAdapter.PushMirrorState{{
		RemoteAddress: "ssh://git@github.com/example-org/x.git", RemoteName: "remote_mirror_abc",
		Interval: "8h0m0s", SyncOnCommit: true, BranchFilter: "main, develop",
		PublicKey: "ssh-ed25519 AAAA-installed",
	}}

	got, err := syncPushMirrors(context.Background(), c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	assert.Empty(t, fg.Called.PushMirrorsDeleted, "8h is 8h0m0s, and the filters differ only in spacing")
	assert.Empty(t, fg.Called.PushMirrorsCreated)
	require.Len(t, got, 1)
	assert.Equal(t, "remote_mirror_abc", got[0].RemoteName)
	assert.Equal(t, "ssh-ed25519 AAAA-installed", got[0].PublicKey)
}

// A password mirror adopted without a record keeps its credential; the record
// starts with the declared one, so the next rotation of the Secret is noticed.
func TestPushMirrorsAdoptAPasswordMirrorAndTrackItsCredentialFromThen(t *testing.T) {
	ctx := context.Background()
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirror-token"},
		Data:       map[string][]byte{"token": []byte("first")},
	}
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirrored"},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			PushMirrors: []forgejov1alpha1.PushMirror{{
				RemoteAddress: "https://example.invalid/x.git",
				Username:      "git",
				PasswordSecretRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "mirror-token"}, Key: "token",
				},
			}},
		},
	}
	c := newOperatorFakeClient(repo, secret)
	fg := &mocks.ForgejoMock{}
	fg.Called.PushMirrors = []forgejoAdapter.PushMirrorState{
		{RemoteAddress: "https://example.invalid/x.git", RemoteName: "existing", Interval: "8h0m0s"},
	}

	got, err := syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	assert.Empty(t, fg.Called.PushMirrorsDeleted, "adopted, not replaced")
	require.Len(t, got, 1)
	require.NotEmpty(t, got[0].CredentialHash)

	repo.Status.PushMirrors = got
	secret.Data["token"] = []byte("second")
	require.NoError(t, c.Update(ctx, secret))
	_, err = syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	assert.Equal(t, []string{"existing"}, fg.Called.PushMirrorsDeleted, "a rotated Secret replaces it")
	require.Len(t, fg.Called.PushMirrorsCreated, 1)
	assert.Equal(t, "second", fg.Called.PushMirrorsCreated[0].Password)
}

func TestPushMirrorsCreateAnSSHMirrorAndReportItsKey(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirrored"},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			PushMirrors: []forgejov1alpha1.PushMirror{{
				RemoteAddress: "ssh://git@github.com/example-org/x.git",
				BranchFilter:  "main, develop",
				SSH:           true,
			}},
		},
	}
	c := newOperatorFakeClient(repo)
	fg := &mocks.ForgejoMock{}

	got, err := syncPushMirrors(context.Background(), c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	require.Len(t, fg.Called.PushMirrorsCreated, 1)
	created := fg.Called.PushMirrorsCreated[0]
	assert.True(t, created.UseSSH)
	assert.Equal(t, "main, develop", created.BranchFilter)
	assert.Empty(t, created.Password)
	require.Len(t, got, 1)
	assert.NotEmpty(t, got[0].PublicKey, "the remote needs it to accept the pushes")
}

// Settings Forgejo reports are compared; a difference replaces the mirror.
func TestPushMirrorsReplaceOnAChangedBranchFilterOrKind(t *testing.T) {
	for name, have := range map[string]forgejoAdapter.PushMirrorState{
		"branch filter": {RemoteAddress: "ssh://git@github.com/example-org/x.git", RemoteName: "m",
			BranchFilter: "main", PublicKey: "ssh-ed25519 AAAA"},
		"password mirror where ssh is declared": {RemoteAddress: "ssh://git@github.com/example-org/x.git", RemoteName: "m",
			BranchFilter: "main,develop"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &forgejov1alpha1.Repository{
				ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirrored"},
				Spec: forgejov1alpha1.RepositorySpec{
					ForgejoRef: testForgejoRef(),
					PushMirrors: []forgejov1alpha1.PushMirror{{
						RemoteAddress: "ssh://git@github.com/example-org/x.git",
						BranchFilter:  "main,develop",
						SSH:           true,
					}},
				},
			}
			c := newOperatorFakeClient(repo)
			fg := &mocks.ForgejoMock{}
			fg.Called.PushMirrors = []forgejoAdapter.PushMirrorState{have}

			_, err := syncPushMirrors(context.Background(), c, c.Scheme(), fg, repo, "org")
			require.NoError(t, err)
			assert.Equal(t, []string{"m"}, fg.Called.PushMirrorsDeleted)
			assert.Len(t, fg.Called.PushMirrorsCreated, 1)
		})
	}
}

func TestSameInterval(t *testing.T) {
	assert.True(t, sameInterval("8h0m0s", "8h"))
	assert.True(t, sameInterval("8h0m0s", ""), "nothing declared accepts what is there")
	assert.True(t, sameInterval("30m0s", "30m"))
	assert.False(t, sameInterval("8h0m0s", "1h"))
}

// A generated deploy key's private half is owned by the Repository, so it goes
// when the resource does — leaving one behind for a repository that no longer
// exists is the orphan class a managed-by label alone allowed.
func TestGeneratedDeployKeyIsOwnedAndReused(t *testing.T) {
	ctx := context.Background()
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "payload"},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			DeployKeys: []forgejov1alpha1.DeployKey{{
				Title:    "flux",
				Generate: &forgejov1alpha1.DeployKeyGenerate{SecretName: "payload-deploy-key"},
				ReadOnly: ptr.To(true),
			}},
		},
	}
	c := newOperatorFakeClient(repo)
	fg := &mocks.ForgejoMock{}

	got, err := syncDeployKeys(ctx, c, c.Scheme(), fg, repo, "virt")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.NotEmpty(t, got[0].Fingerprint)
	require.Len(t, fg.Called.DeployKeysCreated, 1)
	assert.True(t, fg.Called.DeployKeysCreated[0].ReadOnly, "read-only unless asked otherwise")

	var secret corev1.Secret
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "payload-deploy-key"}, &secret))
	assert.Contains(t, secret.Data, defaultDeployKeyName)
	assert.Contains(t, secret.Data, defaultDeployKeyName+".pub")
	require.Len(t, secret.OwnerReferences, 1)
	assert.Equal(t, "Repository", secret.OwnerReferences[0].Kind)

	// A second pass reuses the key rather than rotating it.
	fg.Called.DeployKeys = []forgejoAdapter.DeployKeyState{{
		ID: 1, Title: "flux", PublicKey: string(secret.Data[defaultDeployKeyName+".pub"]), ReadOnly: true,
	}}
	fg.Called.DeployKeysCreated = nil
	_, err = syncDeployKeys(ctx, c, c.Scheme(), fg, repo, "virt")
	require.NoError(t, err)
	assert.Empty(t, fg.Called.DeployKeysCreated, "an unchanged key is left alone")
	assert.Empty(t, fg.Called.DeployKeysDeleted)
}

func TestDeployKeyNeedsExactlyOneSource(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "payload"},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			DeployKeys: []forgejov1alpha1.DeployKey{{Title: "neither"}},
		},
	}
	c := newOperatorFakeClient(repo)
	_, err := syncDeployKeys(context.Background(), c, c.Scheme(), &mocks.ForgejoMock{}, repo, "virt")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exactly one of publicKey or generate")
}

// Through Reconcile, not by calling the sync helpers directly. The unit tests
// for push mirrors and deploy keys called those helpers, so they passed while
// the reconciler never reached them: both blocks had landed inside
// `if len(spec.collaborators) > 0`, and a repository with no collaborators got
// neither. A live cluster found that; this test would have.
func TestReconcileReachesMirrorsAndKeysWithoutCollaborators(t *testing.T) {
	ctx := context.Background()
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "lonely", Finalizers: []string{forgeFinalizerName},
		},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			OwnerRef:   forgejov1alpha1.OwnerRef{Kind: "Organization", Name: "test-org"},
			// No collaborators at all.
			PushMirrors: []forgejov1alpha1.PushMirror{{RemoteAddress: "https://elsewhere.invalid/x.git"}},
			DeployKeys: []forgejov1alpha1.DeployKey{{
				Title:    "flux",
				Generate: &forgejov1alpha1.DeployKeyGenerate{SecretName: "lonely-deploy-key"},
			}},
		},
	}
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"},
		Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef()},
	}
	c := newOperatorFakeClient(repo, org)
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		EnsureRepoResult: forgejoAdapter.RepoResult{ID: 1, Exists: true},
	}}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &RepositoryReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "lonely"}})
	require.NoError(t, err)

	assert.Len(t, fg.Called.PushMirrorsCreated, 1, "the mirror is created")
	assert.Len(t, fg.Called.DeployKeysCreated, 1, "and so is the key")

	var got forgejov1alpha1.Repository
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "lonely"}, &got))
	assert.Len(t, got.Status.PushMirrors, 1, "and both are recorded in status")
	assert.Len(t, got.Status.DeployKeys, 1)
}

// A push mirror pointing at a remote that refuses the connection must not cost
// the repository its deploy keys or its collaborators. This is the failure the
// test cluster showed: one stand-in credential returned "Permission denied" and
// nothing after it in the reconcile ran.
func TestFailingPushMirrorDoesNotBlockDeployKeys(t *testing.T) {
	ctx := context.Background()
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "partial", Finalizers: []string{forgeFinalizerName},
		},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef:  testForgejoRef(),
			OwnerRef:    forgejov1alpha1.OwnerRef{Kind: "Organization", Name: "test-org"},
			PushMirrors: []forgejov1alpha1.PushMirror{{RemoteAddress: "https://refused.invalid/x.git"}},
			DeployKeys: []forgejov1alpha1.DeployKey{{
				Title:    "flux",
				Generate: &forgejov1alpha1.DeployKeyGenerate{SecretName: "partial-deploy-key"},
			}},
		},
	}
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"},
		Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef()},
	}
	c := newOperatorFakeClient(repo, org)
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		EnsureRepoResult: forgejoAdapter.RepoResult{ID: 1, Exists: true},
		PushMirrorError:  errors.New("Permission denied"),
	}}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &RepositoryReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "partial"}})
	require.NoError(t, err)

	assert.Len(t, fg.Called.DeployKeysCreated, 1, "the key is created even though the mirror failed")

	var got forgejov1alpha1.Repository
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "partial"}, &got))
	assert.Equal(t, phaseError, got.Status.Phase, "and the failure is still reported")
	assert.Contains(t, got.Status.LastError, "Permission denied")
	assert.Len(t, got.Status.DeployKeys, 1, "with the part that worked recorded")
	assert.Empty(t, got.Status.PushMirrors, "and the part that did not left out")

	var sec corev1.Secret
	require.NoError(t, c.Get(ctx, types.NamespacedName{
		Namespace: testNamespace, Name: "partial-deploy-key"}, &sec), "the key material still lands")
}

// Forgejo stores ssh://git@github.com/x as ssh://github.com/x. Matched on the
// address as written, a declared SSH mirror was never found: a second one was
// created beside it, and the next pass deleted both — every reconcile replaced
// the mirror and its key. Found against Forgejo 16.0.5.
func TestPushMirrorsMatchTheAddressForgejoStoresWithoutItsUser(t *testing.T) {
	ctx := context.Background()
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirrored"},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			PushMirrors: []forgejov1alpha1.PushMirror{{
				RemoteAddress: "ssh://git@github.com/example-org/x.git",
				Interval:      "8h",
				SSH:           true,
			}},
		},
	}
	c := newOperatorFakeClient(repo)
	fg := &mocks.ForgejoMock{}
	fg.Called.PushMirrors = []forgejoAdapter.PushMirrorState{{
		RemoteAddress: "ssh://github.com/example-org/x.git", RemoteName: "by-hand",
		Interval: "8h0m0s", PublicKey: "ssh-ed25519 AAAA-installed",
	}}

	for pass := 1; pass <= 2; pass++ {
		got, err := syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "by-hand", got[0].RemoteName, "pass %d", pass)
		repo.Status.PushMirrors = got
	}
	assert.Empty(t, fg.Called.PushMirrorsCreated)
	assert.Empty(t, fg.Called.PushMirrorsDeleted)
}

func TestMirrorKey(t *testing.T) {
	assert.Equal(t, "ssh://github.com/o/x.git", mirrorKey("ssh://git@github.com/o/x.git"))
	assert.Equal(t, "https://example.com/x.git", mirrorKey("https://user:pw@example.com/x.git"))
	assert.Equal(t, "git@github.com:o/x.git", mirrorKey("git@github.com:o/x.git"), "not a URL: left as written")
}

func sshMirrorRepo(shape *forgejov1alpha1.PushMirrorPublicKeySecret) *forgejov1alpha1.Repository {
	return &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirrored", UID: "repo-uid"},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef: testForgejoRef(),
			PushMirrors: []forgejov1alpha1.PushMirror{{
				RemoteAddress:   "ssh://git@github.com/example-org/x.git",
				SSH:             true,
				PublicKeySecret: shape,
			}},
		},
	}
}

func getSecret(t *testing.T, c client.Client, name string) *corev1.Secret {
	t.Helper()
	var s corev1.Secret
	require.NoError(t, c.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: name}, &s))
	return &s
}

// The key a remote has to accept is written to a Secret, not only to status,
// so that whatever installs it can read it like any other credential input.
func TestPushMirrorsWriteTheSSHPublicKeyToASecret(t *testing.T) {
	ctx := context.Background()
	repo := sshMirrorRepo(nil)
	c := newOperatorFakeClient(repo)
	fg := &mocks.ForgejoMock{}

	got, err := syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	require.Len(t, got, 1)
	name := got[0].PublicKeySecretName
	assert.Regexp(t, `^mirrored-push-mirror-[0-9a-f]{8}$`, name)

	secret := getSecret(t, c, name)
	assert.Equal(t, got[0].PublicKey, string(secret.Data["publicKey"]))
	assert.Equal(t, "ssh://github.com/example-org/x.git", string(secret.Data["remoteAddress"]))
	assert.Equal(t, "forgejo-controller", secret.Labels[labelManagedBy])
	assert.Equal(t, "mirrored", secret.Labels[pushMirrorKeyLabel])
	require.Len(t, secret.OwnerReferences, 1)
	assert.Equal(t, "Repository", secret.OwnerReferences[0].Kind)

	// Replaced — a new key — the Secret follows; removed, the Secret goes.
	repo.Status.PushMirrors = got
	fg.Called.PushMirrors = []forgejoAdapter.PushMirrorState{{
		RemoteAddress: "ssh://github.com/example-org/x.git", RemoteName: got[0].RemoteName,
		Interval: "8h0m0s", BranchFilter: "elsewhere", PublicKey: got[0].PublicKey,
	}}
	got, err = syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	assert.NotEqual(t, repo.Status.PushMirrors[0].PublicKey, got[0].PublicKey, "replaced, so a new key")
	assert.Equal(t, got[0].PublicKey, string(getSecret(t, c, name).Data["publicKey"]))

	repo.Status.PushMirrors = got
	repo.Spec.PushMirrors = nil
	fg.Called.PushMirrors = []forgejoAdapter.PushMirrorState{{RemoteAddress: "ssh://github.com/example-org/x.git", RemoteName: got[0].RemoteName}}
	_, err = syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	var gone corev1.Secret
	assert.True(t, apierrors.IsNotFound(c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, &gone)))
}

// The Secret is the controller's alone: labels and annotations are exactly the
// declared ones plus its own, and its own win a clash.
func TestPushMirrorsShapeTheKeySecretsLabelsAndAnnotations(t *testing.T) {
	ctx := context.Background()
	repo := sshMirrorRepo(&forgejov1alpha1.PushMirrorPublicKeySecret{
		Name:        "github-deploy-key",
		Labels:      map[string]string{"team": "platform", pushMirrorKeyLabel: "someone-else"},
		Annotations: map[string]string{"reflector/allowed": "true", "note": "x"},
	})
	c := newOperatorFakeClient(repo)
	fg := &mocks.ForgejoMock{}

	got, err := syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	assert.Equal(t, "github-deploy-key", got[0].PublicKeySecretName)
	secret := getSecret(t, c, "github-deploy-key")
	assert.Equal(t, "platform", secret.Labels["team"])
	assert.Equal(t, "mirrored", secret.Labels[pushMirrorKeyLabel], "the controller's label wins")
	assert.Equal(t, map[string]string{"reflector/allowed": "true", "note": "x"}, secret.Annotations)

	// One dropped from the spec, one added by hand: both end up as declared.
	secret.Annotations["added-by-hand"] = "y"
	require.NoError(t, c.Update(ctx, secret))
	repo.Status.PushMirrors = got
	repo.Spec.PushMirrors[0].PublicKeySecret.Annotations = map[string]string{"reflector/allowed": "true"}
	fg.Called.PushMirrors = []forgejoAdapter.PushMirrorState{{
		RemoteAddress: "ssh://github.com/example-org/x.git", RemoteName: got[0].RemoteName, PublicKey: got[0].PublicKey,
	}}
	_, err = syncPushMirrors(ctx, c, c.Scheme(), fg, repo, "org")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"reflector/allowed": "true"}, getSecret(t, c, "github-deploy-key").Annotations)
}

// The name is declarable and the controller writes with its own rights, so a
// Secret it did not write under that name is refused, not overwritten.
func TestPushMirrorsRefuseToOverwriteAForeignKeySecret(t *testing.T) {
	repo := sshMirrorRepo(&forgejov1alpha1.PushMirrorPublicKeySecret{Name: "ingress-tls"})
	foreign := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "ingress-tls"},
		Data:       map[string][]byte{"tls.key": []byte("do not touch")},
	}
	c := newOperatorFakeClient(repo, foreign)
	fg := &mocks.ForgejoMock{}

	got, err := syncPushMirrors(context.Background(), c, c.Scheme(), fg, repo, "org")
	require.ErrorContains(t, err, "was not written for this Repository's push mirrors")
	require.Len(t, got, 1, "the mirror itself is configured and recorded")
	assert.Empty(t, got[0].PublicKeySecretName)
	assert.Equal(t, map[string][]byte{"tls.key": []byte("do not touch")}, getSecret(t, c, "ingress-tls").Data)
}

func TestPushMirrorsWriteNoKeySecretForAPasswordMirror(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "mirrored"},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef:  testForgejoRef(),
			PushMirrors: []forgejov1alpha1.PushMirror{{RemoteAddress: "https://example.invalid/x.git"}},
		},
	}
	c := newOperatorFakeClient(repo)
	got, err := syncPushMirrors(context.Background(), c, c.Scheme(), &mocks.ForgejoMock{}, repo, "org")
	require.NoError(t, err)
	assert.Empty(t, got[0].PublicKeySecretName)
	var list corev1.SecretList
	require.NoError(t, c.List(context.Background(), &list))
	assert.Empty(t, list.Items)
}

// spec.name is the Forgejo name, for a repository Kubernetes cannot name —
// ".github" has a leading dot. Every Forgejo call uses it; the Kubernetes side,
// the Secret an ssh mirror's key goes to among it, keeps metadata.name.
func TestRepositoryUsesSpecNameOnTheForgejoSide(t *testing.T) {
	ctx := context.Background()
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "github-profile", Finalizers: []string{forgeFinalizerName},
		},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef:  testForgejoRef(),
			Name:        ".github",
			OwnerRef:    forgejov1alpha1.OwnerRef{Kind: "Organization", Name: "test-org"},
			PushMirrors: []forgejov1alpha1.PushMirror{{RemoteAddress: "ssh://git@github.com/test-org/.github.git", SSH: true}},
			DeployKeys: []forgejov1alpha1.DeployKey{{
				Title:    "flux",
				Generate: &forgejov1alpha1.DeployKeyGenerate{SecretName: "github-profile-deploy-key"},
			}},
		},
	}
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"},
		Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef()},
	}
	c := newOperatorFakeClient(repo, org)
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		EnsureRepoResult: forgejoAdapter.RepoResult{ID: 1, Exists: true},
	}}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &RepositoryReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "github-profile"}})
	require.NoError(t, err)

	assert.Equal(t, ".github", fg.Called.EnsureRepoSpec.Name, "the repository is created or adopted by spec.name")
	require.NotEmpty(t, fg.Called.RepoSubresourceCalls)
	for _, call := range fg.Called.RepoSubresourceCalls {
		assert.Equal(t, "test-org/.github", call, "every push mirror and deploy key call addresses spec.name")
	}

	var got forgejov1alpha1.Repository
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "github-profile"}, &got))
	require.Len(t, got.Status.PushMirrors, 1)
	assert.Regexp(t, `^github-profile-push-mirror-[0-9a-f]{8}$`, got.Status.PushMirrors[0].PublicKeySecretName,
		"the key Secret is named after the resource, not the Forgejo name")
	var secret corev1.Secret
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: got.Status.PushMirrors[0].PublicKeySecretName}, &secret))
	assert.Equal(t, "github-profile", secret.Labels[pushMirrorKeyLabel], "a label value cannot start with a dot")
}

func TestRepositoryDeletesBySpecName(t *testing.T) {
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "github-profile",
			Finalizers:        []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			Name:           ".github",
			OwnerRef:       forgejov1alpha1.OwnerRef{Name: "test-org"},
			DeletionPolicy: forgejov1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newFakeClient(repo,
		&forgejov1alpha1.Organization{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"}},
	)
	fj := &mocks.ForgejoMock{}
	r := &RepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newStore(fj)}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "github-profile"},
	})
	require.NoError(t, err)

	require.Len(t, fj.Called.DeleteRepoCalled, 1)
	assert.Equal(t, ".github", fj.Called.DeleteRepoCalled[0].Repo)
}

// A User's Forgejo name is spec.username, not the resource name. Everything
// addressed under the owner has to use the former — collaborators included,
// which used to go to "<resource name>/<repo>" — and status.owner records it
// for deletion.
func TestUserOwnedRepositoryUsesTheUsersForgejoName(t *testing.T) {
	ctx := context.Background()
	repo := &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "dotfiles", Finalizers: []string{forgeFinalizerName},
		},
		Spec: forgejov1alpha1.RepositorySpec{
			ForgejoRef:    testForgejoRef(),
			OwnerRef:      forgejov1alpha1.OwnerRef{Kind: "User", Name: "alice-account"},
			Collaborators: []forgejov1alpha1.RepositoryCollaborator{{UserRef: "bob-account", Permission: "write"}},
			PushMirrors:   []forgejov1alpha1.PushMirror{{RemoteAddress: "https://elsewhere.invalid/dotfiles.git"}},
		},
	}
	alice := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "alice-account"},
		Spec:       forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(), Username: "alice"},
	}
	bob := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "bob-account"},
		Spec:       forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(), Username: "bob"},
	}
	c := newOperatorFakeClient(repo, alice, bob)
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		EnsureRepoResult: forgejoAdapter.RepoResult{ID: 1, Exists: true},
	}}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &RepositoryReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "dotfiles"}})
	require.NoError(t, err)

	assert.Equal(t, "alice", fg.Called.EnsureRepoSpec.Owner)
	require.NotEmpty(t, fg.Called.RepoSubresourceCalls)
	for _, call := range fg.Called.RepoSubresourceCalls {
		assert.Equal(t, "alice/dotfiles", call, "mirrors and collaborators go to the user's Forgejo name")
	}

	var got forgejov1alpha1.Repository
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "dotfiles"}, &got))
	assert.Equal(t, "alice", got.Status.Owner)
}

func deletingUserRepo(status forgejov1alpha1.RepositoryStatus) *forgejov1alpha1.Repository {
	return &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "dotfiles",
			Finalizers:        []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgejov1alpha1.RepositorySpec{ForgejoRef: testForgejoRef(),
			OwnerRef:       forgejov1alpha1.OwnerRef{Kind: "User", Name: "alice-account"},
			DeletionPolicy: forgejov1alpha1.DeletionPolicyDelete,
		},
		Status: status,
	}
}

// Deletion goes by the recorded owner, so it still works once the owner
// resource is gone — and goes to the account, not to the resource name.
func TestRepositoryDeletesUnderTheRecordedOwner(t *testing.T) {
	repo := deletingUserRepo(forgejov1alpha1.RepositoryStatus{Owner: "alice"})
	fakeClient := newFakeClient(repo) // the User resource is already gone
	fj := &mocks.ForgejoMock{}
	r := &RepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newStore(fj)}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "dotfiles"}})
	require.NoError(t, err)

	require.Len(t, fj.Called.DeleteRepoCalled, 1)
	assert.Equal(t, "alice", fj.Called.DeleteRepoCalled[0].Org)
	assert.Equal(t, "dotfiles", fj.Called.DeleteRepoCalled[0].Repo)
}

// Without a recorded owner, deletion resolves the owner now — the User's
// spec.username — for a resource last synced before status.owner existed.
func TestRepositoryDeletionResolvesAnUnrecordedOwner(t *testing.T) {
	repo := deletingUserRepo(forgejov1alpha1.RepositoryStatus{})
	alice := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "alice-account"},
		Spec:       forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(), Username: "alice"},
	}
	fakeClient := newFakeClient(repo, alice)
	fj := &mocks.ForgejoMock{}
	r := &RepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newStore(fj)}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "dotfiles"}})
	require.NoError(t, err)

	require.Len(t, fj.Called.DeleteRepoCalled, 1)
	assert.Equal(t, "alice", fj.Called.DeleteRepoCalled[0].Org, "the account, not the resource name alice-account")
}

// With neither, the controller does not guess: spec.ownerRef.name could be some
// other account that has a repository of the same name. The repository is left
// in Forgejo, and the resource still goes.
func TestRepositoryDeletionDoesNotGuessAnUnknownOwner(t *testing.T) {
	repo := deletingUserRepo(forgejov1alpha1.RepositoryStatus{})
	fakeClient := newFakeClient(repo)
	fj := &mocks.ForgejoMock{}
	r := &RepositoryReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newStore(fj)}

	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "dotfiles"}})
	require.NoError(t, err)

	assert.Empty(t, fj.Called.DeleteRepoCalled, "nothing is deleted under a guessed owner")
	var updated forgejov1alpha1.Repository
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "dotfiles"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"the finalizer is still removed")
}

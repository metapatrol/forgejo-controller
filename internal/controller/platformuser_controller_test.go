package controller

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"k8s.io/apimachinery/pkg/runtime"
)

func newPlatformUserFakeClient(objs ...client.Object) client.Client {
	scheme := runtime.NewScheme()
	_ = platformv1alpha1.AddToScheme(scheme)
	_ = clientgoscheme.AddToScheme(scheme)
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).WithStatusSubresource(objs...).Build()
}

func newPlatformUserStore(fg *mocks.ForgejoMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(fg, &mocks.WoodpeckerMock{})
	return s
}

// reconcileUserTwice calls Reconcile twice: first to add the finalizer, then to do real work.
func reconcileUserTwice(t *testing.T, r *PlatformUserReconciler, name string) (ctrl.Result, error) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: name}}
	// First call: adds finalizer
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	// Second call: actual reconciliation
	return r.Reconcile(context.Background(), req)
}

func TestPlatformUserReconciler_Happy(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "alice"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: "alice",
			Email:    "alice@example.com",
			FullName: "Alice Smith",
		},
	}
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	store := newPlatformUserStore(fj)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileUserTwice(t, r, "alice")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureUserCalled)
	assert.False(t, fj.Called.EnsureSSHKeyCalled, "should not call EnsureSSHKey without SSHPublicKey")

	var updated platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "alice"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.True(t, controllerutil.ContainsFinalizer(&updated, platformUserFinalizerName))
}

func TestPlatformUserReconciler_WithSSHKey(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "bob"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:     "bob",
			Email:        "bob@example.com",
			SSHPublicKey: "ssh-ed25519 AAAA...",
		},
	}
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	store := newPlatformUserStore(fj)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileUserTwice(t, r, "bob")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureUserCalled)
	assert.True(t, fj.Called.EnsureSSHKeyCalled, "should call EnsureSSHKey when SSHPublicKey is set")

	var updated platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "bob"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
}

func TestPlatformUserReconciler_ForgeError(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "carol"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: "carol",
			Email:    "carol@example.com",
		},
	}
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{Error: assert.AnError}}
	store := newPlatformUserStore(fj)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	// First reconcile adds finalizer
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "carol"}})
	require.NoError(t, firstErr)

	// Second reconcile hits the error
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "carol"}})
	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "carol"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0)
	assert.NotEmpty(t, updated.Status.LastError)
}

func TestPlatformUserReconciler_ClientsNotReady(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "dave"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: "dave",
			Email:    "dave@example.com",
		},
	}
	fakeClient := newPlatformUserFakeClient(user)
	store := clients.NewStore() // not ready

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	// First reconcile adds finalizer
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "dave"}})
	require.NoError(t, firstErr)

	// Second reconcile: clients not ready → requeue
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "dave"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

func TestPlatformUserReconciler_FinalizerAdded(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "eve"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: "eve",
			Email:    "eve@example.com",
		},
	}
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	store := newPlatformUserStore(fj)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}

	// First call should add the finalizer and return early without calling any adapters
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "eve"}})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{Requeue: true}, result)
	assert.False(t, fj.Called.EnsureUserCalled, "EnsureUser should not be called on first reconcile")

	var updated platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "eve"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, platformUserFinalizerName))
}

func TestPlatformUserReconciler_DeletionPolicyDelete(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "frank",
			Finalizers:        []string{platformUserFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:       "frank",
			Email:          "frank@example.com",
			DeletionPolicy: platformv1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	store := newPlatformUserStore(fj)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "frank"}})
	require.NoError(t, err)

	// Object should have finalizer removed
	var updated platformv1alpha1.PlatformUser
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "frank"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, platformUserFinalizerName),
		"finalizer should be removed after deletion")
}

func TestPlatformUserReconciler_DeletionPolicyRetain(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "grace",
			Finalizers:        []string{platformUserFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:       "grace",
			Email:          "grace@example.com",
			DeletionPolicy: platformv1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	store := newPlatformUserStore(fj)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "grace"}})
	require.NoError(t, err)

	// Finalizer should be removed (no external cleanup)
	var updated platformv1alpha1.PlatformUser
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Name: "grace"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, platformUserFinalizerName),
		"finalizer should be removed after deletion")
}

func TestPlatformUserReconciler_ServiceAccountWoodpeckerProvisioned(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "bot"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:       "bot",
			Email:          "bot@example.com",
			ServiceAccount: true,
		},
	}
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	wp := &mocks.WoodpeckerMock{}
	s := clients.NewStore()
	s.SetForTest(fj, wp)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: s}
	result, err := reconcileUserTwice(t, r, "bot")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureUserCalled, "Forgejo EnsureUser should be called")
	assert.True(t, wp.EnsureUserCalled, "Woodpecker EnsureUser should be called for serviceAccount=true")
	assert.Equal(t, "bot", wp.EnsureUserLogin)
}

func TestPlatformUserReconciler_NonServiceAccountNoWoodpecker(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "alice"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:       "alice",
			Email:          "alice@example.com",
			ServiceAccount: false,
		},
	}
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	wp := &mocks.WoodpeckerMock{}
	s := clients.NewStore()
	s.SetForTest(fj, wp)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: s}
	_, err := reconcileUserTwice(t, r, "alice")

	require.NoError(t, err)
	assert.False(t, wp.EnsureUserCalled, "Woodpecker EnsureUser should NOT be called for regular users")
}

func TestPlatformUserReconciler_ServiceAccountWoodpeckerDeletedOnDeletion(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "bot",
			Finalizers:        []string{platformUserFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: metav1.Now().Time},
		},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:       "bot",
			Email:          "bot@example.com",
			ServiceAccount: true,
			DeletionPolicy: platformv1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	wp := &mocks.WoodpeckerMock{}
	s := clients.NewStore()
	s.SetForTest(fj, wp)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: s}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "bot"}})

	require.NoError(t, err)
	assert.Equal(t, []string{"bot"}, wp.DeleteUserCalled, "Woodpecker DeleteUser should be called on deletion")
}

// TestPlatformUserReconciler_DeletionCleansManagedSecrets verifies Bug 5 fix:
// operator-owned Secrets (credentials, SSH, Woodpecker token) marked with the
// "app.kubernetes.io/managed-by: platform-operator" label are deleted when the
// PlatformUser CR is removed.
func TestPlatformUserReconciler_DeletionCleansManagedSecrets(t *testing.T) {
	const ns = testOperatorNamespace
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "labs-bot",
			Finalizers:        []string{platformUserFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:       "labs-bot",
			Email:          "labs-bot@example.com",
			ServiceAccount: true,
			DeletionPolicy: platformv1alpha1.DeletionPolicyDelete,
			Credentials:    &platformv1alpha1.CredentialsSecretSpec{SecretRef: "labs-bot-credentials"},
		},
		Status: platformv1alpha1.PlatformUserStatus{
			WoodpeckerTokenSecretName: "labs-bot-woodpecker-token",
			SSHSecretName:             "labs-bot-ssh",
		},
	}
	managed := func(name string) *corev1.Secret {
		return &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: ns,
				Labels:    map[string]string{"app.kubernetes.io/managed-by": "platform-operator"},
			},
		}
	}
	fakeClient := newPlatformUserFakeClient(
		user,
		managed("labs-bot-credentials"),
		managed("labs-bot-ssh"),
		managed("labs-bot-woodpecker-token"),
	)
	fj := &mocks.ForgejoMock{}
	wp := &mocks.WoodpeckerMock{}
	s := clients.NewStore()
	s.SetForTest(fj, wp)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: s}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "labs-bot"}})
	require.NoError(t, err)

	for _, name := range []string{"labs-bot-credentials", "labs-bot-ssh", "labs-bot-woodpecker-token"} {
		var got corev1.Secret
		getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, &got)
		assert.True(t, apierrors.IsNotFound(getErr), "managed secret %q should have been deleted", name)
	}
}

// TestPlatformUserReconciler_DeletionLeavesUnmanagedSecrets verifies that Secrets
// without the managed-by label (e.g. a pre-created credentials Secret provided by
// the user) are never deleted by the operator, even with DeletionPolicy=Delete.
func TestPlatformUserReconciler_DeletionLeavesUnmanagedSecrets(t *testing.T) {
	const ns = testOperatorNamespace
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "byo-creds-bot",
			Finalizers:        []string{platformUserFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:       "byo-creds-bot",
			Email:          "byo-creds-bot@example.com",
			DeletionPolicy: platformv1alpha1.DeletionPolicyDelete,
			Credentials:    &platformv1alpha1.CredentialsSecretSpec{SecretRef: "byo-creds-bot-credentials"},
		},
	}
	// User-provided secret — no managed-by label.
	userOwned := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "byo-creds-bot-credentials",
			Namespace: ns,
		},
		Data: map[string][]byte{"password": []byte("hand-rolled")},
	}
	fakeClient := newPlatformUserFakeClient(user, userOwned)
	fj := &mocks.ForgejoMock{}
	s := clients.NewStore()
	s.SetForTest(fj, &mocks.WoodpeckerMock{})

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: s}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "byo-creds-bot"}})
	require.NoError(t, err)

	var got corev1.Secret
	require.NoError(t, fakeClient.Get(context.Background(),
		types.NamespacedName{Namespace: ns, Name: "byo-creds-bot-credentials"}, &got),
		"unmanaged secret must NOT be deleted by the operator")
	assert.Equal(t, "hand-rolled", string(got.Data["password"]))
}

// TestPlatformUserReconciler_ForgejoTokenProvisioned verifies that opting into
// spec.forgejoToken triggers PAT creation on Forgejo with the stored password,
// stores the value in the default Secret name <username>-forgejo-token, and
// records ID+secretName in status.
func TestPlatformUserReconciler_ForgejoTokenProvisioned(t *testing.T) {
	const ns = testOperatorNamespace
	// Pre-create the credentials Secret with a known password so the operator
	// can authenticate as the user (no password generation in this test).
	credSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "pat-bot-credentials", Namespace: ns},
		Data: map[string][]byte{
			"username": []byte("pat-bot"),
			"password": []byte("hunter2"),
		},
	}
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "pat-bot"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: "pat-bot",
			Email:    "pat-bot@example.com",
			Credentials: &platformv1alpha1.CredentialsSecretSpec{
				SecretRef: "pat-bot-credentials",
			},
			ForgejoToken: &platformv1alpha1.ForgejoTokenSpec{},
		},
	}
	fakeClient := newPlatformUserFakeClient(user, credSecret)
	fj := &mocks.ForgejoMock{}
	fj.Called.CreateUserPATResult.Token = "f82510abcdef"
	fj.Called.CreateUserPATResult.ID = 99
	store := newPlatformUserStore(fj)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileUserTwice(t, r, "pat-bot")
	require.NoError(t, err)

	assert.True(t, fj.Called.CreateUserPATCalled, "CreateUserPAT must be called")
	assert.Equal(t, "pat-bot", fj.Called.CreateUserPATArgs.Username)
	assert.Equal(t, "hunter2", fj.Called.CreateUserPATArgs.Password,
		"operator must use the stored password, not a generated one")
	assert.Equal(t, "operator-managed:pat-bot", fj.Called.CreateUserPATArgs.TokenName)
	assert.Equal(t, defaultForgejoTokenScopes, fj.Called.CreateUserPATArgs.Scopes,
		"empty spec.forgejoToken.scopes uses the operator default")

	// Token landed in the default-named Secret.
	var patSecret corev1.Secret
	require.NoError(t, fakeClient.Get(context.Background(),
		types.NamespacedName{Namespace: ns, Name: "pat-bot-forgejo-token"}, &patSecret))
	assert.Equal(t, "f82510abcdef", string(patSecret.Data["token"]))
	assert.Equal(t, "platform-operator", patSecret.Labels["app.kubernetes.io/managed-by"])

	// Status reflects the provisioning.
	var updatedUser platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "pat-bot"}, &updatedUser))
	assert.Equal(t, int64(99), updatedUser.Status.ForgejoTokenID)
	assert.Equal(t, "pat-bot-forgejo-token", updatedUser.Status.ForgejoTokenSecretName)
}

// TestPlatformUserReconciler_ForgejoTokenIdempotent confirms that a second
// reconcile pass does NOT issue another PAT when status + Secret are intact.
func TestPlatformUserReconciler_ForgejoTokenIdempotent(t *testing.T) {
	const ns = testOperatorNamespace
	credSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "pat-bot-credentials", Namespace: ns},
		Data:       map[string][]byte{"username": []byte("pat-bot"), "password": []byte("hunter2")},
	}
	patSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "pat-bot-forgejo-token",
			Namespace: ns,
			Labels:    map[string]string{"app.kubernetes.io/managed-by": "platform-operator"},
		},
		Data: map[string][]byte{"token": []byte("existing-pat")},
	}
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "pat-bot",
			Finalizers: []string{platformUserFinalizerName},
		},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:     "pat-bot",
			Email:        "pat-bot@example.com",
			Credentials:  &platformv1alpha1.CredentialsSecretSpec{SecretRef: "pat-bot-credentials"},
			ForgejoToken: &platformv1alpha1.ForgejoTokenSpec{},
		},
		Status: platformv1alpha1.PlatformUserStatus{
			ForgejoTokenID:         42,
			ForgejoTokenSecretName: "pat-bot-forgejo-token",
		},
	}
	fakeClient := newPlatformUserFakeClient(user, credSecret, patSecret)
	fj := &mocks.ForgejoMock{}
	store := newPlatformUserStore(fj)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "pat-bot"}})
	require.NoError(t, err)

	assert.False(t, fj.Called.CreateUserPATCalled,
		"operator must not issue a new PAT when status + Secret already exist")
}

// TestPlatformUserReconciler_ForgejoTokenRotatesOnSecretLoss verifies that a
// missing target Secret triggers a re-issue (after revoking the orphan).
func TestPlatformUserReconciler_ForgejoTokenRotatesOnSecretLoss(t *testing.T) {
	const ns = testOperatorNamespace
	credSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "pat-bot-credentials", Namespace: ns},
		Data:       map[string][]byte{"username": []byte("pat-bot"), "password": []byte("hunter2")},
	}
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "pat-bot", Finalizers: []string{platformUserFinalizerName}},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:     "pat-bot",
			Email:        "pat-bot@example.com",
			Credentials:  &platformv1alpha1.CredentialsSecretSpec{SecretRef: "pat-bot-credentials"},
			ForgejoToken: &platformv1alpha1.ForgejoTokenSpec{},
		},
		Status: platformv1alpha1.PlatformUserStatus{
			ForgejoTokenID:         42, // points to an old token
			ForgejoTokenSecretName: "pat-bot-forgejo-token",
			// note: NO patSecret in cluster → operator must revoke + re-issue
		},
	}
	fakeClient := newPlatformUserFakeClient(user, credSecret)
	fj := &mocks.ForgejoMock{}
	fj.Called.CreateUserPATResult.Token = "new-pat"
	fj.Called.CreateUserPATResult.ID = 100
	store := newPlatformUserStore(fj)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "pat-bot"}})
	require.NoError(t, err)

	require.Len(t, fj.Called.RevokeUserPATCalled, 1, "old PAT must be revoked")
	assert.Equal(t, int64(42), fj.Called.RevokeUserPATCalled[0].ID)
	assert.True(t, fj.Called.CreateUserPATCalled, "new PAT must be issued")

	var updated platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "pat-bot"}, &updated))
	assert.Equal(t, int64(100), updated.Status.ForgejoTokenID)
}

// TestPlatformUserReconciler_ForgejoTokenCustomScopes verifies that
// spec.forgejoToken.scopes overrides the default scope set.
func TestPlatformUserReconciler_ForgejoTokenCustomScopes(t *testing.T) {
	const ns = testOperatorNamespace
	credSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "narrow-credentials", Namespace: ns},
		Data:       map[string][]byte{"username": []byte("narrow"), "password": []byte("pw")},
	}
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "narrow"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:    "narrow",
			Email:       "narrow@example.com",
			Credentials: &platformv1alpha1.CredentialsSecretSpec{SecretRef: "narrow-credentials"},
			ForgejoToken: &platformv1alpha1.ForgejoTokenSpec{
				Scopes: []string{"read:repository", "read:user"},
			},
		},
	}
	fakeClient := newPlatformUserFakeClient(user, credSecret)
	fj := &mocks.ForgejoMock{}
	fj.Called.CreateUserPATResult.Token = "narrow-pat"
	fj.Called.CreateUserPATResult.ID = 7
	store := newPlatformUserStore(fj)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileUserTwice(t, r, "narrow")
	require.NoError(t, err)

	assert.Equal(t, []string{"read:repository", "read:user"}, fj.Called.CreateUserPATArgs.Scopes)
}

// --- Forgejo administrator flag (spec.admin) ---

func adminUserCR(name string, admin *bool) *platformv1alpha1.PlatformUser {
	return &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: name,
			Email:    name + "@example.com",
			Admin:    admin,
		},
	}
}

// Without spec.admin the operator must not even look at the flag — the field is
// opt-in, like ForgeRepository.spec.actions.
func TestPlatformUser_AdminUnsetIsNotManaged(t *testing.T) {
	user := adminUserCR("alice", nil)
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{}

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newPlatformUserStore(fj)}
	_, err := reconcileUserTwice(t, r, "alice")
	require.NoError(t, err)

	assert.Empty(t, fj.Called.SetUserAdminCalled)

	var updated platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "alice"}, &updated))
	assert.Nil(t, updated.Status.Admin, "unmanaged flag must stay nil, not false")
}

func TestPlatformUser_AdminPromotion(t *testing.T) {
	enabled := true
	user := adminUserCR("alice", &enabled)
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		// The account carries an auth-source binding that the edit must preserve.
		GetUserResult: forgejoAdapter.UserAccount{
			Username: "alice", LoginName: "alice", SourceID: 3, IsAdmin: false,
		},
	}}

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newPlatformUserStore(fj)}
	_, err := reconcileUserTwice(t, r, "alice")
	require.NoError(t, err)

	require.Len(t, fj.Called.SetUserAdminCalled, 1)
	call := fj.Called.SetUserAdminCalled[0]
	assert.True(t, call.Admin)
	assert.Equal(t, "alice", call.Account.LoginName, "login_name must travel back unchanged")
	assert.Equal(t, int64(3), call.Account.SourceID, "source_id must travel back unchanged")
	assert.False(t, fj.Called.CountAdminsCalled, "promotion needs no last-admin check")

	var updated platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "alice"}, &updated))
	require.NotNil(t, updated.Status.Admin)
	assert.True(t, *updated.Status.Admin)
}

func TestPlatformUser_AdminAlreadyMatchingIsNoWrite(t *testing.T) {
	enabled := true
	user := adminUserCR("alice", &enabled)
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		GetUserResult: forgejoAdapter.UserAccount{Username: "alice", IsAdmin: true},
	}}

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newPlatformUserStore(fj)}
	_, err := reconcileUserTwice(t, r, "alice")
	require.NoError(t, err)

	assert.Empty(t, fj.Called.SetUserAdminCalled, "steady state must not write")
}

func TestPlatformUser_AdminDemotion(t *testing.T) {
	disabled := false
	user := adminUserCR("alice", &disabled)
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		GetUserResult:     forgejoAdapter.UserAccount{Username: "alice", LoginName: "alice", IsAdmin: true},
		CountAdminsResult: 2,
	}}

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newPlatformUserStore(fj)}
	_, err := reconcileUserTwice(t, r, "alice")
	require.NoError(t, err)

	require.Len(t, fj.Called.SetUserAdminCalled, 1)
	assert.False(t, fj.Called.SetUserAdminCalled[0].Admin)
	assert.True(t, fj.Called.CountAdminsCalled)

	var updated platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "alice"}, &updated))
	require.NotNil(t, updated.Status.Admin)
	assert.False(t, *updated.Status.Admin)
}

// Demoting the last administrator locks the instance — and the operator — out of
// the admin API, with no way back through the API itself.
func TestPlatformUser_AdminDemotionOfLastAdminIsRefused(t *testing.T) {
	disabled := false
	user := adminUserCR("alice", &disabled)
	fakeClient := newPlatformUserFakeClient(user)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		GetUserResult:     forgejoAdapter.UserAccount{Username: "alice", IsAdmin: true},
		CountAdminsResult: 1,
	}}

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newPlatformUserStore(fj)}
	_, err := reconcileUserTwice(t, r, "alice")
	require.NoError(t, err)

	assert.Empty(t, fj.Called.SetUserAdminCalled, "the demotion must not be attempted")

	var updated platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "alice"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Contains(t, updated.Status.LastError, "last Forgejo administrator")
}

// patScopeFixture builds a user that already holds a PAT provisioned with the
// given recorded scopes.
func patScopeFixture(recorded []string, spec []string) (*platformv1alpha1.PlatformUser, *corev1.Secret, *corev1.Secret) {
	const ns = testOperatorNamespace
	credSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "scope-bot-credentials", Namespace: ns},
		Data:       map[string][]byte{"username": []byte("scope-bot"), "password": []byte("hunter2")},
	}
	patSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "scope-bot-forgejo-token",
			Namespace: ns,
			Labels:    map[string]string{"app.kubernetes.io/managed-by": "platform-operator"},
		},
		Data: map[string][]byte{"token": []byte("existing-pat")},
	}
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "scope-bot", Finalizers: []string{platformUserFinalizerName}},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:     "scope-bot",
			Email:        "scope-bot@example.com",
			Credentials:  &platformv1alpha1.CredentialsSecretSpec{SecretRef: "scope-bot-credentials"},
			ForgejoToken: &platformv1alpha1.ForgejoTokenSpec{Scopes: spec},
		},
		Status: platformv1alpha1.PlatformUserStatus{
			ForgejoTokenID:         42,
			ForgejoTokenSecretName: "scope-bot-forgejo-token",
			ForgejoTokenScopes:     recorded,
		},
	}
	return user, credSecret, patSecret
}

func reconcileScopeBot(t *testing.T, user *platformv1alpha1.PlatformUser, objs ...client.Object) (*PlatformUserReconciler, *mocks.ForgejoMock) {
	t.Helper()
	all := append([]client.Object{user}, objs...)
	fakeClient := newPlatformUserFakeClient(all...)
	fj := &mocks.ForgejoMock{}
	fj.Called.CreateUserPATResult.Token = "rotated-pat"
	fj.Called.CreateUserPATResult.ID = 99
	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newPlatformUserStore(fj)}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: user.Name}})
	require.NoError(t, err)
	return r, fj
}

// A token's scopes cannot be edited in place, so a changed spec has to rotate —
// before this the change was silently ignored and the token kept its old rights.
func TestPlatformUser_ForgejoTokenScopeChangeRotates(t *testing.T) {
	user, cred, pat := patScopeFixture(
		[]string{"write:repository", "read:user"},
		[]string{"write:repository", "read:user", "write:user"})
	r, fj := reconcileScopeBot(t, user, cred, pat)

	require.Len(t, fj.Called.RevokeUserPATCalled, 1, "the old token is revoked, not left dangling")
	assert.Equal(t, int64(42), fj.Called.RevokeUserPATCalled[0].ID)
	require.True(t, fj.Called.CreateUserPATCalled)
	assert.Equal(t, []string{"write:repository", "read:user", "write:user"}, fj.Called.CreateUserPATArgs.Scopes)

	var got platformv1alpha1.PlatformUser
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Name: "scope-bot"}, &got))
	assert.Equal(t, int64(99), got.Status.ForgejoTokenID)
	assert.Equal(t, []string{"write:repository", "read:user", "write:user"}, got.Status.ForgejoTokenScopes)

	var secret corev1.Secret
	require.NoError(t, r.Get(context.Background(),
		types.NamespacedName{Namespace: testOperatorNamespace, Name: "scope-bot-forgejo-token"}, &secret))
	assert.Equal(t, "rotated-pat", string(secret.Data["token"]))
}

func TestPlatformUser_ForgejoTokenReorderedScopesDoNotRotate(t *testing.T) {
	user, cred, pat := patScopeFixture(
		[]string{"write:repository", "read:user", "write:package"},
		[]string{"write:package", "write:repository", "read:user"})
	_, fj := reconcileScopeBot(t, user, cred, pat)

	assert.False(t, fj.Called.CreateUserPATCalled, "scope order carries no meaning")
	assert.Empty(t, fj.Called.RevokeUserPATCalled)
}

func TestPlatformUser_ForgejoTokenUnchangedScopesDoNotRotate(t *testing.T) {
	scopes := []string{"write:repository", "read:user"}
	user, cred, pat := patScopeFixture(scopes, scopes)
	_, fj := reconcileScopeBot(t, user, cred, pat)

	assert.False(t, fj.Called.CreateUserPATCalled)
	assert.Empty(t, fj.Called.RevokeUserPATCalled)
}

// A token issued before scopes were tracked adopts the current spec instead of
// rotating: upgrading the operator must not invalidate a live CI token.
func TestPlatformUser_ForgejoTokenAdoptsUntrackedScopes(t *testing.T) {
	user, cred, pat := patScopeFixture(nil, []string{"write:repository", "read:user"})
	r, fj := reconcileScopeBot(t, user, cred, pat)

	assert.False(t, fj.Called.CreateUserPATCalled, "an upgrade must not rotate a working token")
	assert.Empty(t, fj.Called.RevokeUserPATCalled)

	var got platformv1alpha1.PlatformUser
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Name: "scope-bot"}, &got))
	assert.Equal(t, []string{"write:repository", "read:user"}, got.Status.ForgejoTokenScopes,
		"the scopes are recorded so the next real change is detected")
}

func TestSameScopeSet(t *testing.T) {
	assert.True(t, sameScopeSet([]string{"a", "b"}, []string{"b", "a"}))
	assert.True(t, sameScopeSet(nil, nil))
	assert.False(t, sameScopeSet([]string{"a"}, []string{"a", "b"}))
	assert.False(t, sameScopeSet([]string{"a", "b"}, []string{"a", "c"}))
	assert.False(t, sameScopeSet([]string{"a", "a"}, []string{"a", "b"}))
}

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
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
	"k8s.io/apimachinery/pkg/runtime"
)

func newUserFakeClient(objs ...client.Object) client.Client {
	scheme := runtime.NewScheme()
	_ = forgejov1alpha1.AddToScheme(scheme)
	_ = clientgoscheme.AddToScheme(scheme)
	return newOperatorFakeClient(objs...)
}

func newUserStore(fg *mocks.ForgejoMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(testForgejoKey, fg)
	return s
}

// reconcileUserTwice calls Reconcile twice: first to add the finalizer, then to do real work.
func reconcileUserTwice(t *testing.T, r *UserReconciler, name string) (ctrl.Result, error) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name}}
	// First call: adds finalizer
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	// Second call: actual reconciliation
	return r.Reconcile(context.Background(), req)
}

func TestUserReconciler_Happy(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "alice"},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username: "alice",
			Email:    "alice@example.com",
			FullName: "Alice Smith",
		},
	}
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	store := newUserStore(fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileUserTwice(t, r, "alice")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureUserCalled)
	assert.False(t, fj.Called.EnsureSSHKeyCalled, "should not call EnsureSSHKey without SSHPublicKey")

	var updated forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "alice"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.True(t, controllerutil.ContainsFinalizer(&updated, userFinalizerName))
}

func TestUserReconciler_WithSSHKey(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "bob"},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:     "bob",
			Email:        "bob@example.com",
			SSHPublicKey: "ssh-ed25519 AAAA...",
		},
	}
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	store := newUserStore(fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileUserTwice(t, r, "bob")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureUserCalled)
	assert.True(t, fj.Called.EnsureSSHKeyCalled, "should call EnsureSSHKey when SSHPublicKey is set")

	var updated forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "bob"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
}

func TestUserReconciler_ForgeError(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "carol"},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username: "carol",
			Email:    "carol@example.com",
		},
	}
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{Error: assert.AnError}}
	store := newUserStore(fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	// First reconcile adds finalizer
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "carol"}})
	require.NoError(t, firstErr)

	// Second reconcile hits the error
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "carol"}})
	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "carol"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0)
	assert.NotEmpty(t, updated.Status.LastError)
}

func TestUserReconciler_ClientsNotReady(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "dave"},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username: "dave",
			Email:    "dave@example.com",
		},
	}
	fakeClient := newUserFakeClient(user)
	store := clients.NewStore() // not ready

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	// First reconcile adds finalizer
	_, firstErr := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "dave"}})
	require.NoError(t, firstErr)

	// Second reconcile: clients not ready → requeue
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "dave"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

func TestUserReconciler_FinalizerAdded(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "eve"},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username: "eve",
			Email:    "eve@example.com",
		},
	}
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	store := newUserStore(fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}

	// First call should add the finalizer and return early without calling any adapters
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "eve"}})
	require.NoError(t, err)
	assert.Equal(t, requeueNow, result)
	assert.False(t, fj.Called.EnsureUserCalled, "EnsureUser should not be called on first reconcile")

	var updated forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "eve"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, userFinalizerName))
}

func TestUserReconciler_DeletionPolicyDelete(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "frank",
			Finalizers:        []string{userFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:       "frank",
			Email:          "frank@example.com",
			DeletionPolicy: forgejov1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	store := newUserStore(fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "frank"}})
	require.NoError(t, err)

	// Object should have finalizer removed
	var updated forgejov1alpha1.User
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "frank"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, userFinalizerName),
		"finalizer should be removed after deletion")
}

func TestUserReconciler_DeletionPolicyRetain(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "grace",
			Finalizers:        []string{userFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:       "grace",
			Email:          "grace@example.com",
			DeletionPolicy: forgejov1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	store := newUserStore(fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "grace"}})
	require.NoError(t, err)

	// Finalizer should be removed (no external cleanup)
	var updated forgejov1alpha1.User
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "grace"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, userFinalizerName),
		"finalizer should be removed after deletion")
}

func TestUserReconciler_DeletionCleansManagedSecrets(t *testing.T) {
	const ns = testNamespace
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "labs-bot",
			Finalizers:        []string{userFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:       "labs-bot",
			Email:          "labs-bot@example.com",
			ServiceAccount: true,
			DeletionPolicy: forgejov1alpha1.DeletionPolicyDelete,
			Credentials:    &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "labs-bot-credentials"},
		},
		Status: forgejov1alpha1.UserStatus{
			SSHSecretName: "labs-bot-ssh",
		},
	}
	managed := func(name string) *corev1.Secret {
		return &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: ns,
				Labels:    map[string]string{"app.kubernetes.io/managed-by": "forgejo-controller"},
			},
		}
	}
	fakeClient := newUserFakeClient(
		user,
		managed("labs-bot-credentials"),
		managed("labs-bot-ssh"),
	)
	fj := &mocks.ForgejoMock{}
	s := clients.NewStore()
	s.SetForTest(testForgejoKey, fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: s}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "labs-bot"}})
	require.NoError(t, err)

	for _, name := range []string{"labs-bot-credentials", "labs-bot-ssh"} {
		var got corev1.Secret
		getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, &got)
		assert.True(t, apierrors.IsNotFound(getErr), "managed secret %q should have been deleted", name)
	}
}

// TestUserReconciler_DeletionLeavesUnmanagedSecrets verifies that Secrets
// without the managed-by label (e.g. a pre-created credentials Secret provided by
// the user) are never deleted by the controller, even with DeletionPolicy=Delete.
func TestUserReconciler_DeletionLeavesUnmanagedSecrets(t *testing.T) {
	const ns = testNamespace
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "byo-creds-bot",
			Finalizers:        []string{userFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:       "byo-creds-bot",
			Email:          "byo-creds-bot@example.com",
			DeletionPolicy: forgejov1alpha1.DeletionPolicyDelete,
			Credentials:    &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "byo-creds-bot-credentials"},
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
	fakeClient := newUserFakeClient(user, userOwned)
	fj := &mocks.ForgejoMock{}
	s := clients.NewStore()
	s.SetForTest(testForgejoKey, fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: s}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "byo-creds-bot"}})
	require.NoError(t, err)

	var got corev1.Secret
	require.NoError(t, fakeClient.Get(context.Background(),
		types.NamespacedName{Namespace: ns, Name: "byo-creds-bot-credentials"}, &got),
		"unmanaged secret must NOT be deleted by the controller")
	assert.Equal(t, "hand-rolled", string(got.Data["password"]))
}

// TestUserReconciler_ForgejoTokenProvisioned verifies that opting into
// spec.forgejoToken triggers PAT creation on Forgejo with the stored password,
// stores the value in the default Secret name <username>-forgejo-token, and
// records ID+secretName in status.
func TestUserReconciler_ForgejoTokenProvisioned(t *testing.T) {
	const ns = testNamespace
	// Pre-create the credentials Secret with a known password so the controller
	// can authenticate as the user (no password generation in this test).
	credSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "pat-bot-credentials", Namespace: ns},
		Data: map[string][]byte{
			"username": []byte("pat-bot"),
			"password": []byte("hunter2"),
		},
	}
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "pat-bot"},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username: "pat-bot",
			Email:    "pat-bot@example.com",
			Credentials: &forgejov1alpha1.CredentialsSecretSpec{
				SecretRef: "pat-bot-credentials",
			},
			ForgejoToken: &forgejov1alpha1.ForgejoTokenSpec{},
		},
	}
	fakeClient := newUserFakeClient(user, credSecret)
	fj := &mocks.ForgejoMock{}
	fj.Called.CreateUserPATResult.Token = "f82510abcdef"
	fj.Called.CreateUserPATResult.ID = 99
	store := newUserStore(fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileUserTwice(t, r, "pat-bot")
	require.NoError(t, err)

	assert.True(t, fj.Called.CreateUserPATCalled, "CreateUserPAT must be called")
	assert.Equal(t, "pat-bot", fj.Called.CreateUserPATArgs.Username)
	assert.Equal(t, "hunter2", fj.Called.CreateUserPATArgs.Password,
		"controller must use the stored password, not a generated one")
	assert.Equal(t, "operator-managed:pat-bot", fj.Called.CreateUserPATArgs.TokenName)
	assert.Equal(t, defaultForgejoTokenScopes, fj.Called.CreateUserPATArgs.Scopes,
		"empty spec.forgejoToken.scopes uses the controller default")

	// Token landed in the default-named Secret.
	var patSecret corev1.Secret
	require.NoError(t, fakeClient.Get(context.Background(),
		types.NamespacedName{Namespace: ns, Name: "pat-bot-forgejo-token"}, &patSecret))
	assert.Equal(t, "f82510abcdef", string(patSecret.Data["token"]))
	assert.Equal(t, "forgejo-controller", patSecret.Labels["app.kubernetes.io/managed-by"])

	// Status reflects the provisioning.
	var updatedUser forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "pat-bot"}, &updatedUser))
	assert.Equal(t, int64(99), updatedUser.Status.ForgejoTokenID)
	assert.Equal(t, "pat-bot-forgejo-token", updatedUser.Status.ForgejoTokenSecretName)
}

// TestUserReconciler_ForgejoTokenIdempotent confirms that a second
// reconcile pass does NOT issue another PAT when status + Secret are intact.
func TestUserReconciler_ForgejoTokenIdempotent(t *testing.T) {
	const ns = testNamespace
	credSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "pat-bot-credentials", Namespace: ns},
		Data:       map[string][]byte{"username": []byte("pat-bot"), "password": []byte("hunter2")},
	}
	patSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "pat-bot-forgejo-token",
			Namespace: ns,
			Labels:    map[string]string{"app.kubernetes.io/managed-by": "forgejo-controller"},
		},
		Data: map[string][]byte{"token": []byte("existing-pat")},
	}
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:  testNamespace,
			Name:       "pat-bot",
			Finalizers: []string{userFinalizerName},
		},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:     "pat-bot",
			Email:        "pat-bot@example.com",
			Credentials:  &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "pat-bot-credentials"},
			ForgejoToken: &forgejov1alpha1.ForgejoTokenSpec{},
		},
		Status: forgejov1alpha1.UserStatus{
			ForgejoTokenID:         42,
			ForgejoTokenSecretName: "pat-bot-forgejo-token",
		},
	}
	fakeClient := newUserFakeClient(user, credSecret, patSecret)
	fj := &mocks.ForgejoMock{}
	store := newUserStore(fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "pat-bot"}})
	require.NoError(t, err)

	assert.False(t, fj.Called.CreateUserPATCalled,
		"controller must not issue a new PAT when status + Secret already exist")
}

// TestUserReconciler_ForgejoTokenRotatesOnSecretLoss verifies that a
// missing target Secret triggers a re-issue (after revoking the orphan).
func TestUserReconciler_ForgejoTokenRotatesOnSecretLoss(t *testing.T) {
	const ns = testNamespace
	credSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "pat-bot-credentials", Namespace: ns},
		Data:       map[string][]byte{"username": []byte("pat-bot"), "password": []byte("hunter2")},
	}
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "pat-bot", Finalizers: []string{userFinalizerName}},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:     "pat-bot",
			Email:        "pat-bot@example.com",
			Credentials:  &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "pat-bot-credentials"},
			ForgejoToken: &forgejov1alpha1.ForgejoTokenSpec{},
		},
		Status: forgejov1alpha1.UserStatus{
			ForgejoTokenID:         42, // points to an old token
			ForgejoTokenSecretName: "pat-bot-forgejo-token",
			// note: NO patSecret in cluster → controller must revoke + re-issue
		},
	}
	fakeClient := newUserFakeClient(user, credSecret)
	fj := &mocks.ForgejoMock{}
	fj.Called.CreateUserPATResult.Token = "new-pat"
	fj.Called.CreateUserPATResult.ID = 100
	store := newUserStore(fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "pat-bot"}})
	require.NoError(t, err)

	require.Len(t, fj.Called.RevokeUserPATCalled, 1, "old PAT must be revoked")
	assert.Equal(t, int64(42), fj.Called.RevokeUserPATCalled[0].ID)
	assert.True(t, fj.Called.CreateUserPATCalled, "new PAT must be issued")

	var updated forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "pat-bot"}, &updated))
	assert.Equal(t, int64(100), updated.Status.ForgejoTokenID)
}

// TestUserReconciler_ForgejoTokenCustomScopes verifies that
// spec.forgejoToken.scopes overrides the default scope set.
func TestUserReconciler_ForgejoTokenCustomScopes(t *testing.T) {
	const ns = testNamespace
	credSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "narrow-credentials", Namespace: ns},
		Data:       map[string][]byte{"username": []byte("narrow"), "password": []byte("pw")},
	}
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "narrow"},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:    "narrow",
			Email:       "narrow@example.com",
			Credentials: &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "narrow-credentials"},
			ForgejoToken: &forgejov1alpha1.ForgejoTokenSpec{
				Scopes: []string{"read:repository", "read:user"},
			},
		},
	}
	fakeClient := newUserFakeClient(user, credSecret)
	fj := &mocks.ForgejoMock{}
	fj.Called.CreateUserPATResult.Token = "narrow-pat"
	fj.Called.CreateUserPATResult.ID = 7
	store := newUserStore(fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileUserTwice(t, r, "narrow")
	require.NoError(t, err)

	assert.Equal(t, []string{"read:repository", "read:user"}, fj.Called.CreateUserPATArgs.Scopes)
}

// --- Forgejo administrator flag (spec.admin) ---

func adminUserCR(name string, admin *bool) *forgejov1alpha1.User {
	return &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username: name,
			Email:    name + "@example.com",
			Admin:    admin,
		},
	}
}

// Without spec.admin the controller must not even look at the flag — the field is
// opt-in, like Repository.spec.units.
func TestUser_AdminUnsetIsNotManaged(t *testing.T) {
	user := adminUserCR("alice", nil)
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{}

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newUserStore(fj)}
	_, err := reconcileUserTwice(t, r, "alice")
	require.NoError(t, err)

	assert.Empty(t, fj.Called.SetUserAdminCalled)

	var updated forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "alice"}, &updated))
	assert.Nil(t, updated.Status.Admin, "unmanaged flag must stay nil, not false")
}

func TestUser_AdminPromotion(t *testing.T) {
	enabled := true
	user := adminUserCR("alice", &enabled)
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		// The account carries an auth-source binding that the edit must preserve.
		GetUserResult: forgejoAdapter.UserAccount{
			Username: "alice", LoginName: "alice", SourceID: 3, IsAdmin: false,
		},
	}}

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newUserStore(fj)}
	_, err := reconcileUserTwice(t, r, "alice")
	require.NoError(t, err)

	require.Len(t, fj.Called.SetUserAdminCalled, 1)
	call := fj.Called.SetUserAdminCalled[0]
	assert.True(t, call.Admin)
	assert.Equal(t, "alice", call.Account.LoginName, "login_name must travel back unchanged")
	assert.Equal(t, int64(3), call.Account.SourceID, "source_id must travel back unchanged")
	assert.False(t, fj.Called.CountAdminsCalled, "promotion needs no last-admin check")

	var updated forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "alice"}, &updated))
	require.NotNil(t, updated.Status.Admin)
	assert.True(t, *updated.Status.Admin)
}

func TestUser_AdminAlreadyMatchingIsNoWrite(t *testing.T) {
	enabled := true
	user := adminUserCR("alice", &enabled)
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		GetUserResult: forgejoAdapter.UserAccount{Username: "alice", IsAdmin: true},
	}}

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newUserStore(fj)}
	_, err := reconcileUserTwice(t, r, "alice")
	require.NoError(t, err)

	assert.Empty(t, fj.Called.SetUserAdminCalled, "steady state must not write")
}

func TestUser_AdminDemotion(t *testing.T) {
	disabled := false
	user := adminUserCR("alice", &disabled)
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		GetUserResult:     forgejoAdapter.UserAccount{Username: "alice", LoginName: "alice", IsAdmin: true},
		CountAdminsResult: 2,
	}}

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newUserStore(fj)}
	_, err := reconcileUserTwice(t, r, "alice")
	require.NoError(t, err)

	require.Len(t, fj.Called.SetUserAdminCalled, 1)
	assert.False(t, fj.Called.SetUserAdminCalled[0].Admin)
	assert.True(t, fj.Called.CountAdminsCalled)

	var updated forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "alice"}, &updated))
	require.NotNil(t, updated.Status.Admin)
	assert.False(t, *updated.Status.Admin)
}

// Demoting the last administrator locks the instance — and the controller — out of
// the admin API, with no way back through the API itself.
func TestUser_AdminDemotionOfLastAdminIsRefused(t *testing.T) {
	disabled := false
	user := adminUserCR("alice", &disabled)
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		GetUserResult:     forgejoAdapter.UserAccount{Username: "alice", IsAdmin: true},
		CountAdminsResult: 1,
	}}

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newUserStore(fj)}
	_, err := reconcileUserTwice(t, r, "alice")
	require.NoError(t, err)

	assert.Empty(t, fj.Called.SetUserAdminCalled, "the demotion must not be attempted")

	var updated forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "alice"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Contains(t, updated.Status.LastError, "last Forgejo administrator")
}

// patScopeFixture builds a user that already holds a PAT provisioned with the
// given recorded scopes.
func patScopeFixture(recorded []string, spec []string) (*forgejov1alpha1.User, *corev1.Secret, *corev1.Secret) {
	const ns = testNamespace
	credSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "scope-bot-credentials", Namespace: ns},
		Data:       map[string][]byte{"username": []byte("scope-bot"), "password": []byte("hunter2")},
	}
	patSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "scope-bot-forgejo-token",
			Namespace: ns,
			Labels:    map[string]string{"app.kubernetes.io/managed-by": "forgejo-controller"},
		},
		Data: map[string][]byte{"token": []byte("existing-pat")},
	}
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "scope-bot", Finalizers: []string{userFinalizerName}},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:     "scope-bot",
			Email:        "scope-bot@example.com",
			Credentials:  &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "scope-bot-credentials"},
			ForgejoToken: &forgejov1alpha1.ForgejoTokenSpec{Scopes: spec},
		},
		Status: forgejov1alpha1.UserStatus{
			ForgejoTokenID:         42,
			ForgejoTokenSecretName: "scope-bot-forgejo-token",
			ForgejoTokenScopes:     recorded,
		},
	}
	return user, credSecret, patSecret
}

func reconcileScopeBot(t *testing.T, user *forgejov1alpha1.User, objs ...client.Object) (*UserReconciler, *mocks.ForgejoMock) {
	t.Helper()
	all := append([]client.Object{user}, objs...)
	fakeClient := newUserFakeClient(all...)
	fj := &mocks.ForgejoMock{}
	fj.Called.CreateUserPATResult.Token = "rotated-pat"
	fj.Called.CreateUserPATResult.ID = 99
	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newUserStore(fj)}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: user.Name}})
	require.NoError(t, err)
	return r, fj
}

// A token's scopes cannot be edited in place, so a changed spec has to rotate —
// before this the change was silently ignored and the token kept its old rights.
func TestUser_ForgejoTokenScopeChangeRotates(t *testing.T) {
	user, cred, pat := patScopeFixture(
		[]string{"write:repository", "read:user"},
		[]string{"write:repository", "read:user", "write:user"})
	r, fj := reconcileScopeBot(t, user, cred, pat)

	require.Len(t, fj.Called.RevokeUserPATCalled, 1, "the old token is revoked, not left dangling")
	assert.Equal(t, int64(42), fj.Called.RevokeUserPATCalled[0].ID)
	require.True(t, fj.Called.CreateUserPATCalled)
	assert.Equal(t, []string{"write:repository", "read:user", "write:user"}, fj.Called.CreateUserPATArgs.Scopes)

	var got forgejov1alpha1.User
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "scope-bot"}, &got))
	assert.Equal(t, int64(99), got.Status.ForgejoTokenID)
	assert.Equal(t, []string{"write:repository", "read:user", "write:user"}, got.Status.ForgejoTokenScopes)

	var secret corev1.Secret
	require.NoError(t, r.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "scope-bot-forgejo-token"}, &secret))
	assert.Equal(t, "rotated-pat", string(secret.Data["token"]))
}

func TestUser_ForgejoTokenReorderedScopesDoNotRotate(t *testing.T) {
	user, cred, pat := patScopeFixture(
		[]string{"write:repository", "read:user", "write:package"},
		[]string{"write:package", "write:repository", "read:user"})
	_, fj := reconcileScopeBot(t, user, cred, pat)

	assert.False(t, fj.Called.CreateUserPATCalled, "scope order carries no meaning")
	assert.Empty(t, fj.Called.RevokeUserPATCalled)
}

func TestUser_ForgejoTokenUnchangedScopesDoNotRotate(t *testing.T) {
	scopes := []string{"write:repository", "read:user"}
	user, cred, pat := patScopeFixture(scopes, scopes)
	_, fj := reconcileScopeBot(t, user, cred, pat)

	assert.False(t, fj.Called.CreateUserPATCalled)
	assert.Empty(t, fj.Called.RevokeUserPATCalled)
}

// A token issued before scopes were tracked adopts the current spec instead of
// rotating: upgrading the controller must not invalidate a live CI token.
func TestUser_ForgejoTokenAdoptsUntrackedScopes(t *testing.T) {
	user, cred, pat := patScopeFixture(nil, []string{"write:repository", "read:user"})
	r, fj := reconcileScopeBot(t, user, cred, pat)

	assert.False(t, fj.Called.CreateUserPATCalled, "an upgrade must not rotate a working token")
	assert.Empty(t, fj.Called.RevokeUserPATCalled)

	var got forgejov1alpha1.User
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "scope-bot"}, &got))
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

// A generated Secret has to be owned, not merely labelled. A managed-by label
// describes and collects nothing, which is why <username>-woodpecker-token
// outlived by three months the integration that created it: the code that
// deleted it went with the adapter, and nothing else was responsible.
func TestGeneratedSecretsAreOwnedByTheUser(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "labs-bot"},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:       "labs-bot",
			Email:          "labs-bot@example.com",
			ServiceAccount: true,
			SSH: &forgejov1alpha1.SSHKeyGenSpec{
				AutoGenerate:        true,
				PrivateKeySecretRef: forgejov1alpha1.SSHPrivateKeySecretRef{Name: "labs-bot-ssh", Key: "id_ed25519"},
			},
			Credentials: &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "labs-bot-credentials"},
		},
	}
	fakeClient := newUserFakeClient(user)
	// A new account: the controller creates it, so it may write its password.
	fj := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{EnsureUserCreated: true}}
	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newUserStore(fj)}

	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "labs-bot"}}
	for i := 0; i < 3; i++ {
		if _, err := r.Reconcile(context.Background(), req); err != nil {
			require.NoError(t, err)
		}
	}

	var secrets corev1.SecretList
	require.NoError(t, fakeClient.List(context.Background(), &secrets, client.InNamespace(testNamespace)))

	generated := 0
	for _, s := range secrets.Items {
		if s.Labels["app.kubernetes.io/managed-by"] != "forgejo-controller" {
			continue
		}
		generated++
		require.Len(t, s.OwnerReferences, 1, "Secret %q carries no owner", s.Name)
		owner := s.OwnerReferences[0]
		assert.Equal(t, "User", owner.Kind)
		assert.Equal(t, "labs-bot", owner.Name)
		require.NotNil(t, owner.Controller)
		assert.True(t, *owner.Controller, "the User must be the controlling owner, so deletion cascades")
	}
	assert.Positive(t, generated, "the fixture is meant to generate Secrets")
}

// The policy edit carries login_name and source_id back unchanged. Omitting them
// detaches the account from its authentication source, which is the one way this
// edit can do real damage.
func TestUserPolicyIsOnlyWrittenWhenDeclared(t *testing.T) {
	withPolicy := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "leaver"},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username: "leaver", Email: "leaver@example.com",
			Policy: &forgejov1alpha1.UserPolicySpec{ProhibitLogin: ptr.To(true), Visibility: "private"},
		},
	}
	c := newUserFakeClient(withPolicy)
	fg := &mocks.ForgejoMock{}
	r := &UserReconciler{Client: c, Scheme: c.Scheme(), Clients: newUserStore(fg)}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "leaver"}}
	for i := 0; i < 2; i++ {
		_, _ = r.Reconcile(context.Background(), req)
	}
	require.True(t, fg.Called.SetUserPolicyCalled)
	require.NotNil(t, fg.Called.SetUserPolicyArgs.ProhibitLogin)
	assert.True(t, *fg.Called.SetUserPolicyArgs.ProhibitLogin)
	assert.Equal(t, "private", fg.Called.SetUserPolicyArgs.Visibility)
	assert.Nil(t, fg.Called.SetUserPolicyArgs.Restricted, "an undeclared field stays unmanaged")

	// And a user without a policy block never reaches the edit at all.
	plain := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "plain"},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username: "plain", Email: "plain@example.com"},
	}
	c2 := newUserFakeClient(plain)
	fg2 := &mocks.ForgejoMock{}
	r2 := &UserReconciler{Client: c2, Scheme: c2.Scheme(), Clients: newUserStore(fg2)}
	req2 := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "plain"}}
	for i := 0; i < 2; i++ {
		_, _ = r2.Reconcile(context.Background(), req2)
	}
	assert.False(t, fg2.Called.SetUserPolicyCalled, "no policy block, no admin edit")
}

// The token the controller issued goes back when the resource does, whatever the
// deletion policy says. Retain is about the account; a credential nobody holds
// and nobody can rotate is not something to leave running.
//
// This also pins the order. Revoking needs the password out of the credentials
// Secret, and that Secret is deleted in the same function — if the deletion ran
// first, storedPassword would come back empty and no revocation would happen at
// all. A recorded call is proof that it did not.
func TestUserReconciler_DeletionRevokesTheManagedPAT(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "labs-bot",
			Finalizers:        []string{userFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgejov1alpha1.UserSpec{
			ForgejoRef:     testForgejoRef(),
			Username:       "labs-bot",
			Email:          "labs-bot@example.com",
			ServiceAccount: true,
			DeletionPolicy: forgejov1alpha1.DeletionPolicyRetain,
			Credentials:    &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "labs-bot-credentials"},
		},
		Status: forgejov1alpha1.UserStatus{
			ForgejoTokenID:         7,
			ForgejoTokenSecretName: "labs-bot-token",
		},
	}
	creds := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "labs-bot-credentials",
			Labels: map[string]string{"app.kubernetes.io/managed-by": "forgejo-controller"},
		},
		Data: map[string][]byte{"password": []byte("s3cret")},
	}
	fakeClient := newUserFakeClient(user, creds)
	fj := &mocks.ForgejoMock{}
	s := clients.NewStore()
	s.SetForTest(testForgejoKey, fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: s}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "labs-bot"}})
	require.NoError(t, err)

	require.Len(t, fj.Called.RevokeUserPATCalled, 1, "the issued token has to be revoked")
	assert.Equal(t, "labs-bot", fj.Called.RevokeUserPATCalled[0].Username)
	assert.Equal(t, int64(7), fj.Called.RevokeUserPATCalled[0].ID)
	// The account itself is untouched: Retain is about the account, and
	// TestUserReconciler_DeletionPolicyRetain covers that side.
	var gone forgejov1alpha1.User
	getErr := fakeClient.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "labs-bot"}, &gone)
	assert.True(t, apierrors.IsNotFound(getErr), "and the finalizer comes off")
}

// Without a stored password there is nothing to authenticate the revocation
// with — Forgejo's token endpoint takes basic auth and nothing else. That must
// not wedge the finalizer: a resource stuck forever is worse than a token that
// outlives it, and the reason is logged.
func TestUserReconciler_DeletionWithoutAPasswordStillCompletes(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "orphan-bot",
			Finalizers:        []string{userFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgejov1alpha1.UserSpec{
			ForgejoRef: testForgejoRef(),
			Username:   "orphan-bot",
			Email:      "orphan-bot@example.com",
		},
		Status: forgejov1alpha1.UserStatus{ForgejoTokenID: 9},
	}
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	s := clients.NewStore()
	s.SetForTest(testForgejoKey, fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: s}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "orphan-bot"}})
	require.NoError(t, err)
	assert.Empty(t, fj.Called.RevokeUserPATCalled)

	var got forgejov1alpha1.User
	getErr := fakeClient.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "orphan-bot"}, &got)
	assert.True(t, apierrors.IsNotFound(getErr), "the finalizer has to come off regardless")
}

// A user that never had a token issued costs no call at all.
func TestUserReconciler_DeletionWithoutATokenRevokesNothing(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         testNamespace,
			Name:              "plain-bot",
			Finalizers:        []string{userFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: forgejov1alpha1.UserSpec{
			ForgejoRef:  testForgejoRef(),
			Username:    "plain-bot",
			Email:       "plain-bot@example.com",
			Credentials: &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "plain-bot-credentials"},
		},
	}
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	s := clients.NewStore()
	s.SetForTest(testForgejoKey, fj)

	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: s}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "plain-bot"}})
	require.NoError(t, err)
	assert.Empty(t, fj.Called.RevokeUserPATCalled)
}

// ownedBy reports whether the Secret carries a controller reference to the User.
func ownedBy(t *testing.T, c client.Client, ns, name, user string) bool {
	t.Helper()
	var s corev1.Secret
	require.NoError(t, c.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, &s))
	owner := metav1.GetControllerOf(&s)
	return owner != nil && owner.Kind == "User" && owner.Name == user
}

// A Secret the controller finds rather than makes gets the same owner reference
// the creation path sets. Without it the reference reaches only Secrets this
// controller created itself — and an adopted one is by definition not that.
func TestUserReconciler_AdoptsAnExistingCredentialsSecret(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "labs-bot"},
		Spec: forgejov1alpha1.UserSpec{
			ForgejoRef: testForgejoRef(), Username: "labs-bot", Email: "labs-bot@example.com",
			ServiceAccount: true,
			Credentials:    &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "labs-bot-credentials"},
		},
	}
	// From the previous controller: right data, right label, no owner.
	inherited := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "labs-bot-credentials",
			Labels: map[string]string{"app.kubernetes.io/managed-by": "platform-operator"},
		},
		Data: map[string][]byte{"username": []byte("labs-bot"), "password": []byte("kept")},
	}
	c := newUserFakeClient(user, inherited)
	fj := &mocks.ForgejoMock{}
	r := &UserReconciler{Client: c, Scheme: c.Scheme(), Clients: newUserStore(fj)}

	_, err := reconcileUserTwice(t, r, "labs-bot")
	require.NoError(t, err)
	assert.True(t, ownedBy(t, c, testNamespace, "labs-bot-credentials", "labs-bot"),
		"the inherited secret has to end up owned by the User")

	var got corev1.Secret
	require.NoError(t, c.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "labs-bot-credentials"}, &got))
	assert.Equal(t, "kept", string(got.Data["password"]), "and its password is not replaced")
}

// A Secret some other controller owns is left alone. Taking it would put two
// controllers on the same object and make its lifetime depend on whichever
// deleted first.
func TestUserReconciler_LeavesAForeignlyOwnedSecretAlone(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "labs-bot"},
		Spec: forgejov1alpha1.UserSpec{
			ForgejoRef: testForgejoRef(), Username: "labs-bot", Email: "labs-bot@example.com",
			ServiceAccount: true,
			Credentials:    &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "labs-bot-credentials"},
		},
	}
	foreign := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "labs-bot-credentials",
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "apps/v1", Kind: "Deployment", Name: "somebody-else",
				UID: "1234", Controller: ptr.To(true),
			}},
		},
		Data: map[string][]byte{"username": []byte("labs-bot"), "password": []byte("kept")},
	}
	c := newUserFakeClient(user, foreign)
	fj := &mocks.ForgejoMock{}
	r := &UserReconciler{Client: c, Scheme: c.Scheme(), Clients: newUserStore(fj)}

	_, err := reconcileUserTwice(t, r, "labs-bot")
	require.NoError(t, err)

	var got corev1.Secret
	require.NoError(t, c.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "labs-bot-credentials"}, &got))
	owner := metav1.GetControllerOf(&got)
	require.NotNil(t, owner)
	assert.Equal(t, "somebody-else", owner.Name, "the other controller keeps it")
}

// The site this was reported from: the PAT Secret's update branch copied labels
// and data onto the existing object and left its ownerReferences untouched, so
// a Secret inherited from a previous controller kept none.
func TestUserReconciler_AdoptsAnExistingPATSecret(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "labs-bot"},
		Spec: forgejov1alpha1.UserSpec{
			ForgejoRef: testForgejoRef(), Username: "labs-bot", Email: "labs-bot@example.com",
			ServiceAccount: true,
			Credentials:    &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "labs-bot-credentials"},
			ForgejoToken:   &forgejov1alpha1.ForgejoTokenSpec{Scopes: []string{"read:user"}},
		},
	}
	creds := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "labs-bot-credentials"},
		Data:       map[string][]byte{"username": []byte("labs-bot"), "password": []byte("pw")},
	}
	// The inherited PAT Secret: the controller will write the new token into it.
	inherited := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "labs-bot-forgejo-token"},
		Data:       map[string][]byte{"token": []byte("from-the-previous-controller")},
	}
	c := newUserFakeClient(user, creds, inherited)
	fj := &mocks.ForgejoMock{}
	fj.Called.CreateUserPATResult.Token = "fresh"
	fj.Called.CreateUserPATResult.ID = 24
	r := &UserReconciler{Client: c, Scheme: c.Scheme(), Clients: newUserStore(fj)}

	_, err := reconcileUserTwice(t, r, "labs-bot")
	require.NoError(t, err)

	assert.True(t, ownedBy(t, c, testNamespace, "labs-bot-forgejo-token", "labs-bot"),
		"the inherited PAT secret has to end up owned by the User")
	var got corev1.Secret
	require.NoError(t, c.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "labs-bot-forgejo-token"}, &got))
	assert.Equal(t, "fresh", string(got.Data["token"]), "and carry the token just issued")
}

// The path that writes nothing. A token that is current and in scope leaves
// ensureForgejoPAT without touching its Secret, so the ownership the other
// branches set never reached an adopted Secret that is never rotated — which is
// the normal case, and was the live one this was found on.
func TestUserReconciler_AdoptsThePATSecretWithoutRotating(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "labs-bot"},
		Spec: forgejov1alpha1.UserSpec{
			ForgejoRef: testForgejoRef(), Username: "labs-bot", Email: "labs-bot@example.com",
			ServiceAccount: true,
			Credentials:    &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "labs-bot-credentials"},
			ForgejoToken:   &forgejov1alpha1.ForgejoTokenSpec{Scopes: []string{"read:user"}},
		},
		Status: forgejov1alpha1.UserStatus{
			ForgejoTokenID:         24,
			ForgejoTokenSecretName: "labs-bot-forgejo-token",
			ForgejoTokenScopes:     []string{"read:user"},
		},
	}
	creds := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "labs-bot-credentials",
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: forgejov1alpha1.GroupVersion.String(), Kind: "User",
				Name: "labs-bot", UID: user.UID, Controller: ptr.To(true),
			}},
		},
		Data: map[string][]byte{"username": []byte("labs-bot"), "password": []byte("pw")},
	}
	// Adopted, current, and nobody's: the state the live account was in.
	adopted := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "labs-bot-forgejo-token"},
		Data:       map[string][]byte{"token": []byte("still-valid")},
	}
	c := newUserFakeClient(user, creds, adopted)
	fj := &mocks.ForgejoMock{}
	r := &UserReconciler{Client: c, Scheme: c.Scheme(), Clients: newUserStore(fj)}

	_, err := reconcileUserTwice(t, r, "labs-bot")
	require.NoError(t, err)

	assert.True(t, ownedBy(t, c, testNamespace, "labs-bot-forgejo-token", "labs-bot"),
		"the secret has to end up owned even though nothing was rotated")
	assert.False(t, fj.Called.CreateUserPATCalled, "and no token may be issued to achieve it")

	var got corev1.Secret
	require.NoError(t, c.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "labs-bot-forgejo-token"}, &got))
	assert.Equal(t, "still-valid", string(got.Data["token"]), "the live token stays untouched")
}

// #66: the credentials Secret of an existing account went missing.
func lostCredentialsUser(createdByController bool) *forgejov1alpha1.User {
	return &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Name: "ci-bot", Namespace: testNamespace, Finalizers: []string{userFinalizerName}},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:    "ci-bot",
			Email:       "ci-bot@example.com",
			Credentials: &forgejov1alpha1.CredentialsSecretSpec{SecretRef: "ci-bot-credentials"},
		},
		Status: forgejov1alpha1.UserStatus{ForgeUserCreated: createdByController},
	}
}

// An account the controller created gets the new password set in Forgejo
// before the Secret holding it is written, so the two agree again.
func TestLostCredentialsOfAnOwnAccountResetThePassword(t *testing.T) {
	user := lostCredentialsUser(true)
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newUserStore(fj)}

	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "ci-bot"}})
	require.NoError(t, err)

	require.Len(t, fj.Called.SetUserPasswordCalled, 1)
	assert.Equal(t, "ci-bot", fj.Called.SetUserPasswordCalled[0].Username)
	var secret corev1.Secret
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "ci-bot-credentials"}, &secret))
	assert.NotEmpty(t, secret.Data["password"])
}

// An adopted account keeps its password: the User fails with what to do, and
// no Secret with a password Forgejo does not know is written.
func TestLostCredentialsOfAnAdoptedAccountAreNotGuessed(t *testing.T) {
	user := lostCredentialsUser(false)
	fakeClient := newUserFakeClient(user)
	fj := &mocks.ForgejoMock{}
	r := &UserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: newUserStore(fj)}

	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "ci-bot"}})
	require.NoError(t, err)

	assert.Empty(t, fj.Called.SetUserPasswordCalled)
	var secret corev1.Secret
	err = fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "ci-bot-credentials"}, &secret)
	assert.True(t, apierrors.IsNotFound(err), "no Secret may be written for an adopted account")

	var got forgejov1alpha1.User
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "ci-bot"}, &got))
	assert.Equal(t, "Error", got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "was not created by the controller")
}

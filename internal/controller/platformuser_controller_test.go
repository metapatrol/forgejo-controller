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

func newPlatformUserStoreWithZot(fg *mocks.ForgejoMock, z *mocks.ZotMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(fg, &mocks.WoodpeckerMock{})
	s.SetZotForTest(z)
	return s
}

// newPlatformWithRegistry creates a Platform CR with a registry configured.
func newPlatformWithRegistry() *platformv1alpha1.Platform {
	return &platformv1alpha1.Platform{
		ObjectMeta: metav1.ObjectMeta{Name: "default"},
		Spec: platformv1alpha1.PlatformSpec{
			Forgejo: platformv1alpha1.ForgejoConfig{
				URL:            "https://forgejo.example.com",
				TokenSecretRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "fj-secret"}, Key: "token"},
			},
			Woodpecker: platformv1alpha1.WoodpeckerConfig{
				URL:            "https://ci.example.com",
				TokenSecretRef: corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "wp-secret"}, Key: "token"},
			},
			Registry: &platformv1alpha1.RegistryConfig{
				URL:           "https://registry.example.com",
				AdminUsername: "admin",
				AdminSecretRef: corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "zot-secret"},
					Key:                  "token",
				},
			},
		},
	}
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

func TestPlatformUserReconciler_RegistryKeyProvisioned(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "henry"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: "henry",
			Email:    "henry@example.com",
		},
	}
	platform := newPlatformWithRegistry()

	fakeClient := newPlatformUserFakeClient(user, platform)
	fj := &mocks.ForgejoMock{}
	zotMock := &mocks.ZotMock{
		CreateAPIKeyResult: struct {
			APIKey string
			KeyID  string
		}{APIKey: "the-api-key", KeyID: "uuid-henry"},
	}
	store := newPlatformUserStoreWithZot(fj, zotMock)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := reconcileUserTwice(t, r, "henry")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)

	// Verify Zot client was called with correct label.
	assert.True(t, zotMock.CreateAPIKeyCalled)
	assert.Equal(t, "platform-operator:henry", zotMock.LastLabel)

	// Verify registry secret was created.
	// OPERATOR_NAMESPACE is set to "platform-operator" by init() in cisecret_controller_test.go
	var secret corev1.Secret
	err = fakeClient.Get(context.Background(), types.NamespacedName{
		Namespace: testOperatorNamespace,
		Name:      "henry-registry-token",
	}, &secret)
	require.NoError(t, err)
	assert.Equal(t, "platform-operator", secret.Labels["metapatrol.local/managed-by"])
	assert.Equal(t, "henry", secret.Labels["metapatrol.local/platform-user"])
	assert.Equal(t, "https://registry.example.com", string(secret.Data["registry-url"]))
	assert.Equal(t, "admin", string(secret.Data["username"]))
	assert.Equal(t, "the-api-key", string(secret.Data["api-key"]))

	// Verify status was updated.
	var updatedUser platformv1alpha1.PlatformUser
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "henry"}, &updatedUser))
	assert.Equal(t, "uuid-henry", updatedUser.Status.RegistryKeyID)
	assert.Equal(t, "henry-registry-token", updatedUser.Status.RegistrySecretName)
}

func TestPlatformUserReconciler_RegistryKeyIdempotent(t *testing.T) {
	// User already has a RegistryKeyID — should NOT call CreateAPIKey again.
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "ivan"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: "ivan",
			Email:    "ivan@example.com",
		},
		Status: platformv1alpha1.PlatformUserStatus{
			RegistryKeyID:      "already-existing-uuid",
			RegistrySecretName: "ivan-registry-token",
		},
	}
	platform := newPlatformWithRegistry()

	fakeClient := newPlatformUserFakeClient(user, platform)
	// Add status subresource
	fakeClient = fake.NewClientBuilder().
		WithScheme(fakeClient.Scheme()).
		WithObjects(user, platform).
		WithStatusSubresource(user).
		Build()

	fj := &mocks.ForgejoMock{}
	zotMock := &mocks.ZotMock{}
	store := newPlatformUserStoreWithZot(fj, zotMock)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileUserTwice(t, r, "ivan")

	require.NoError(t, err)
	// Should NOT call CreateAPIKey since key already exists in status.
	assert.False(t, zotMock.CreateAPIKeyCalled, "should not create another API key if one already exists")
}

func TestPlatformUserReconciler_RegistrySkippedWhenNotConfigured(t *testing.T) {
	// Platform exists but no registry configured — no Zot calls.
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "judy"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: "judy",
			Email:    "judy@example.com",
		},
	}
	// Platform without registry
	platform := &platformv1alpha1.Platform{
		ObjectMeta: metav1.ObjectMeta{Name: "default"},
		Spec: platformv1alpha1.PlatformSpec{
			Forgejo: platformv1alpha1.ForgejoConfig{
				URL:            "https://forgejo.example.com",
				TokenSecretRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "fj"}, Key: "token"},
			},
			Woodpecker: platformv1alpha1.WoodpeckerConfig{
				URL:            "https://ci.example.com",
				TokenSecretRef: corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "wp"}, Key: "token"},
			},
		},
	}

	fakeClient := newPlatformUserFakeClient(user, platform)
	fj := &mocks.ForgejoMock{}
	zotMock := &mocks.ZotMock{}
	store := newPlatformUserStoreWithZot(fj, zotMock)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := reconcileUserTwice(t, r, "judy")

	require.NoError(t, err)
	assert.False(t, zotMock.CreateAPIKeyCalled, "should not call Zot when registry not configured")
}

func TestPlatformUserReconciler_RegistryKeyRevocationOnDeletion(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "karl",
			Finalizers:        []string{platformUserFinalizerName},
			DeletionTimestamp: &metav1.Time{Time: time.Now()},
		},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:       "karl",
			Email:          "karl@example.com",
			DeletionPolicy: platformv1alpha1.DeletionPolicyDelete,
		},
		Status: platformv1alpha1.PlatformUserStatus{
			RegistryKeyID:      "karl-key-uuid",
			RegistrySecretName: "karl-registry-token",
		},
	}

	// Create the registry secret that should be deleted.
	// OPERATOR_NAMESPACE is set to "platform-operator" by init() in cisecret_controller_test.go
	registrySecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "karl-registry-token",
			Namespace: testOperatorNamespace,
		},
	}

	fakeClient := newPlatformUserFakeClient(user, registrySecret)
	fj := &mocks.ForgejoMock{}
	zotMock := &mocks.ZotMock{}
	store := newPlatformUserStoreWithZot(fj, zotMock)

	r := &PlatformUserReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: "karl"}})
	require.NoError(t, err)

	// Zot key should have been revoked.
	assert.True(t, zotMock.RevokeAPIKeyCalled)
	assert.Equal(t, "karl-key-uuid", zotMock.LastRevokedKeyID)

	// Registry secret should be deleted.
	var secret corev1.Secret
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testOperatorNamespace, Name: "karl-registry-token"}, &secret)
	assert.True(t, apierrors.IsNotFound(getErr), "registry secret should be deleted")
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

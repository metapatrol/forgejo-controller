package controller

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

// newCIGlobalSecret creates a cluster-scoped CIGlobalSecret (no namespace).
func newCIGlobalSecret(name string, entries ...platformv1alpha1.SecretEntry) *platformv1alpha1.CIGlobalSecret {
	return &platformv1alpha1.CIGlobalSecret{
		ObjectMeta: metav1.ObjectMeta{Name: name}, // cluster-scoped: no Namespace
		Spec: platformv1alpha1.CIGlobalSecretSpec{
			Platform: "default",
			Secrets:  entries,
		},
	}
}

func newCGSFakeClient(objs ...client.Object) client.Client {
	return newCIFakeClient(objs...)
}

// reconcileCGS reconciles a cluster-scoped CIGlobalSecret (no namespace in request).
func reconcileCGS(t *testing.T, fakeClient client.Client, wp *mocks.WoodpeckerMock, name string) (ctrl.Result, error) {
	t.Helper()
	store := newCIStore(wp)
	r := &CIGlobalSecretReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	return r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: name}, // cluster-scoped: no Namespace
	})
}

// --- Tests ---

// TestCIGlobalSecretIsClusterScoped verifies that CIGlobalSecret resources are created
// and reconciled without a namespace, confirming cluster-scoped behaviour.
func TestCIGlobalSecretIsClusterScoped(t *testing.T) {
	cgs := newCIGlobalSecret("cluster-scoped-check",
		platformv1alpha1.SecretEntry{Name: "SCOPED_SECRET", Value: "scoped-value"},
	)
	// Resource must have no namespace set.
	assert.Empty(t, cgs.Namespace, "CIGlobalSecret must be cluster-scoped (no namespace)")

	fakeClient := newCGSFakeClient(cgs)
	wp := &mocks.WoodpeckerMock{}

	result, err := reconcileCGS(t, fakeClient, wp, "cluster-scoped-check")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, wp.EnsureGlobalSecretCalled)

	// Fetch by name only — no namespace.
	var updated platformv1alpha1.CIGlobalSecret
	require.NoError(t, fakeClient.Get(context.Background(),
		types.NamespacedName{Name: "cluster-scoped-check"}, &updated))
	assert.Empty(t, updated.Namespace, "fetched CIGlobalSecret must still have no namespace")
}

func TestCIGlobalSecretReconciler_InlineValue(t *testing.T) {
	cgs := newCIGlobalSecret("my-global",
		platformv1alpha1.SecretEntry{Name: "INLINE_SECRET", Value: "inline-value"},
	)
	fakeClient := newCGSFakeClient(cgs)
	wp := &mocks.WoodpeckerMock{}

	result, err := reconcileCGS(t, fakeClient, wp, "my-global")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, wp.EnsureGlobalSecretCalled, "EnsureGlobalSecret should be called")
	assert.Equal(t, "INLINE_SECRET", wp.SecretName)
	assert.Equal(t, "inline-value", wp.SecretValue)

	var updated platformv1alpha1.CIGlobalSecret
	require.NoError(t, fakeClient.Get(context.Background(),
		types.NamespacedName{Name: "my-global"}, &updated))
	assert.Equal(t, int32(0), updated.Status.RetryCount)
	assert.Empty(t, updated.Status.LastError)
}

func TestCIGlobalSecretReconciler_SecretRef(t *testing.T) {
	k8sSecret := testSecret("my-k8s-secret", "the-key", "resolved-value")
	cgs := newCIGlobalSecret("global-secretref",
		platformv1alpha1.SecretEntry{
			Name: "REF_SECRET",
			ValueFrom: &platformv1alpha1.ValueSource{
				SecretRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "my-k8s-secret"},
					Key:                  "the-key",
				},
			},
		},
	)
	fakeClient := newCGSFakeClient(cgs, k8sSecret)
	wp := &mocks.WoodpeckerMock{}

	result, err := reconcileCGS(t, fakeClient, wp, "global-secretref")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, wp.EnsureGlobalSecretCalled)
	assert.Equal(t, "REF_SECRET", wp.SecretName)
	assert.Equal(t, "resolved-value", wp.SecretValue)
}

func TestCIGlobalSecretReconciler_PlatformUserRef_Username(t *testing.T) {
	pu := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "alice"}, // cluster-scoped, no namespace
		Spec:       platformv1alpha1.PlatformUserSpec{Username: "alice-username"},
	}
	cgs := newCIGlobalSecret("global-pu-username",
		platformv1alpha1.SecretEntry{
			Name: "CI_USERNAME",
			ValueFrom: &platformv1alpha1.ValueSource{
				PlatformUserRef: &platformv1alpha1.PlatformUserField{
					Name:  "alice",
					Field: "username",
				},
			},
		},
	)
	fakeClient := newCGSFakeClient(cgs, pu)
	wp := &mocks.WoodpeckerMock{}

	result, err := reconcileCGS(t, fakeClient, wp, "global-pu-username")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, wp.EnsureGlobalSecretCalled)
	assert.Equal(t, "CI_USERNAME", wp.SecretName)
	assert.Equal(t, "alice-username", wp.SecretValue)
}

func TestCIGlobalSecretReconciler_PlatformUserRef_RegistryToken(t *testing.T) {
	const ns = testOperatorNamespace
	regSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "alice-registry-secret", Namespace: ns},
		Data:       map[string][]byte{"api-key": []byte("my-api-token")},
	}
	pu := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "alice"}, // cluster-scoped, no namespace
		Spec:       platformv1alpha1.PlatformUserSpec{Username: "alice"},
		Status:     platformv1alpha1.PlatformUserStatus{RegistrySecretName: "alice-registry-secret"},
	}
	cgs := newCIGlobalSecret("global-pu-token",
		platformv1alpha1.SecretEntry{
			Name: "REGISTRY_TOKEN",
			ValueFrom: &platformv1alpha1.ValueSource{
				PlatformUserRef: &platformv1alpha1.PlatformUserField{
					Name:  "alice",
					Field: "registryToken",
				},
			},
		},
	)
	fakeClient := newCGSFakeClient(cgs, pu, regSecret)
	wp := &mocks.WoodpeckerMock{}

	result, err := reconcileCGS(t, fakeClient, wp, "global-pu-token")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, wp.EnsureGlobalSecretCalled)
	assert.Equal(t, "REGISTRY_TOKEN", wp.SecretName)
	assert.Equal(t, "my-api-token", wp.SecretValue)
}

func TestCIGlobalSecretReconciler_Delete(t *testing.T) {
	now := metav1.Now()
	cgs := &platformv1alpha1.CIGlobalSecret{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "global-delete", // cluster-scoped: no Namespace
			DeletionTimestamp: &now,
			Finalizers:        []string{ciGlobalSecretFinalizer},
		},
		Spec: platformv1alpha1.CIGlobalSecretSpec{
			Platform: "default",
			Secrets: []platformv1alpha1.SecretEntry{
				{Name: "SECRET_A", Value: "a"},
				{Name: "SECRET_B", Value: "b"},
			},
		},
	}
	fakeClient := newCGSFakeClient(cgs)
	wp := &mocks.WoodpeckerMock{}

	result, err := reconcileCGS(t, fakeClient, wp, "global-delete")

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.ElementsMatch(t, []string{"SECRET_A", "SECRET_B"}, wp.DeleteGlobalSecretCalled)
}

func TestCIGlobalSecretReconciler_ClientsNotReady(t *testing.T) {
	cgs := newCIGlobalSecret("global-not-ready",
		platformv1alpha1.SecretEntry{Name: "FOO", Value: "bar"},
	)
	fakeClient := newCGSFakeClient(cgs)
	store := clients.NewStore() // not ready

	r := &CIGlobalSecretReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "global-not-ready"},
	})

	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

func TestCIGlobalSecretReconciler_MissingSecretRef(t *testing.T) {
	cgs := newCIGlobalSecret("global-missing-ref",
		platformv1alpha1.SecretEntry{
			Name: "MISSING",
			ValueFrom: &platformv1alpha1.ValueSource{
				SecretRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "nonexistent"},
					Key:                  "value",
				},
			},
		},
	)
	fakeClient := newCGSFakeClient(cgs)
	wp := &mocks.WoodpeckerMock{}

	result, err := reconcileCGS(t, fakeClient, wp, "global-missing-ref")

	require.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady)

	var updated platformv1alpha1.CIGlobalSecret
	require.NoError(t, fakeClient.Get(context.Background(),
		types.NamespacedName{Name: "global-missing-ref"}, &updated))
	assert.Greater(t, updated.Status.RetryCount, int32(0))
	assert.NotEmpty(t, updated.Status.LastError)
}

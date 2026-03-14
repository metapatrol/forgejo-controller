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

// helper: create a CIGlobalSecret with given spec entries.
func newCIGlobalSecret(name, namespace string, entries ...platformv1alpha1.SecretEntry) *platformv1alpha1.CIGlobalSecret {
	return &platformv1alpha1.CIGlobalSecret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: platformv1alpha1.CIGlobalSecretSpec{
			Platform: "default",
			Secrets:  entries,
		},
	}
}

func newCGSFakeClient(objs ...client.Object) client.Client {
	return newCIFakeClient(objs...)
}

func reconcileCGS(t *testing.T, fakeClient client.Client, wp *mocks.WoodpeckerMock, name, namespace string) (ctrl.Result, error) {
	t.Helper()
	store := newCIStore(wp)
	r := &CIGlobalSecretReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	return r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: name, Namespace: namespace},
	})
}

// --- Tests ---

func TestCIGlobalSecretReconciler_InlineValue(t *testing.T) {
	const ns = testOperatorNamespace
	cgs := newCIGlobalSecret("my-global", ns,
		platformv1alpha1.SecretEntry{Name: "INLINE_SECRET", Value: "inline-value"},
	)
	fakeClient := newCGSFakeClient(cgs)
	wp := &mocks.WoodpeckerMock{}

	result, err := reconcileCGS(t, fakeClient, wp, "my-global", ns)

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, wp.EnsureGlobalSecretCalled, "EnsureGlobalSecret should be called")
	assert.Equal(t, "INLINE_SECRET", wp.SecretName)
	assert.Equal(t, "inline-value", wp.SecretValue)

	var updated platformv1alpha1.CIGlobalSecret
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "my-global", Namespace: ns}, &updated))
	assert.Equal(t, int32(0), updated.Status.RetryCount)
	assert.Empty(t, updated.Status.LastError)
}

func TestCIGlobalSecretReconciler_SecretRef(t *testing.T) {
	const ns = testOperatorNamespace
	k8sSecret := testSecret("my-k8s-secret", "the-key", "resolved-value")
	cgs := newCIGlobalSecret("global-secretref", ns,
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

	result, err := reconcileCGS(t, fakeClient, wp, "global-secretref", ns)

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, wp.EnsureGlobalSecretCalled)
	assert.Equal(t, "REF_SECRET", wp.SecretName)
	assert.Equal(t, "resolved-value", wp.SecretValue)
}

func TestCIGlobalSecretReconciler_PlatformUserRef_Username(t *testing.T) {
	const ns = testOperatorNamespace
	pu := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "alice"},
		Spec:       platformv1alpha1.PlatformUserSpec{Username: "alice-username"},
	}
	cgs := newCIGlobalSecret("global-pu-username", ns,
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

	result, err := reconcileCGS(t, fakeClient, wp, "global-pu-username", ns)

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
		ObjectMeta: metav1.ObjectMeta{Name: "alice"},
		Spec:       platformv1alpha1.PlatformUserSpec{Username: "alice"},
		Status:     platformv1alpha1.PlatformUserStatus{RegistrySecretName: "alice-registry-secret"},
	}
	cgs := newCIGlobalSecret("global-pu-token", ns,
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

	result, err := reconcileCGS(t, fakeClient, wp, "global-pu-token", ns)

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, wp.EnsureGlobalSecretCalled)
	assert.Equal(t, "REGISTRY_TOKEN", wp.SecretName)
	assert.Equal(t, "my-api-token", wp.SecretValue)
}

func TestCIGlobalSecretReconciler_Delete(t *testing.T) {
	const ns = testOperatorNamespace
	now := metav1.Now()
	cgs := &platformv1alpha1.CIGlobalSecret{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "global-delete",
			Namespace:         ns,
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

	result, err := reconcileCGS(t, fakeClient, wp, "global-delete", ns)

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.ElementsMatch(t, []string{"SECRET_A", "SECRET_B"}, wp.DeleteGlobalSecretCalled)
}

func TestCIGlobalSecretReconciler_ClientsNotReady(t *testing.T) {
	const ns = testOperatorNamespace
	cgs := newCIGlobalSecret("global-not-ready", ns,
		platformv1alpha1.SecretEntry{Name: "FOO", Value: "bar"},
	)
	fakeClient := newCGSFakeClient(cgs)
	store := clients.NewStore() // not ready

	r := &CIGlobalSecretReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "global-not-ready", Namespace: ns},
	})

	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

func TestCIGlobalSecretReconciler_MissingSecretRef(t *testing.T) {
	const ns = testOperatorNamespace
	cgs := newCIGlobalSecret("global-missing-ref", ns,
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

	result, err := reconcileCGS(t, fakeClient, wp, "global-missing-ref", ns)

	require.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady)

	var updated platformv1alpha1.CIGlobalSecret
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "global-missing-ref", Namespace: ns}, &updated))
	assert.Greater(t, updated.Status.RetryCount, int32(0))
	assert.NotEmpty(t, updated.Status.LastError)
}

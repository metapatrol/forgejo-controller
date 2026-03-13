package controller

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

func newCIFakeClient(objs ...client.Object) client.Client {
	scheme := runtime.NewScheme()
	_ = platformv1alpha1.AddToScheme(scheme)
	_ = clientgoscheme.AddToScheme(scheme)
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).WithStatusSubresource(objs...).Build()
}

func newCIStore(wp *mocks.WoodpeckerMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(&mocks.ForgejoMock{}, wp, &mocks.MattermostMock{})
	return s
}

const testOperatorNamespace = "platform-operator"

func init() {
	// Simulate Downward API env var for tests
	_ = os.Setenv("OPERATOR_NAMESPACE", testOperatorNamespace)
}

func testSecret(name, key, value string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testOperatorNamespace},
		Data:       map[string][]byte{key: []byte(value)},
	}
}

// --- CIOrganizationSecret ---

func TestCIOrganizationSecretReconciler_Happy(t *testing.T) {
	k8sSecret := testSecret("my-token", "value", "s3cr3t")
	cis := &platformv1alpha1.CIOrganizationSecret{
		ObjectMeta: metav1.ObjectMeta{Name: "org-token"},
		Spec: platformv1alpha1.CIOrganizationSecretSpec{
			Organization: "platform",
			SecretRef:    corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "my-token"}, Key: "value"},
			Woodpecker:   platformv1alpha1.WoodpeckerSecretSpec{Name: "MY_TOKEN"},
		},
	}
	fakeClient := newCIFakeClient(cis, k8sSecret)
	wp := &mocks.WoodpeckerMock{OrgID: 42}
	store := newCIStore(wp)

	r := &CIOrganizationSecretReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "org-token"},
	})

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, wp.EnsureSecretCalled)
	assert.Equal(t, "MY_TOKEN", wp.SecretName)
	assert.Equal(t, "s3cr3t", wp.SecretValue)

	var updated platformv1alpha1.CIOrganizationSecret
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "org-token"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.NotEmpty(t, updated.Status.SecretHash)
}

func TestCIOrganizationSecretReconciler_SkipIfUnchanged(t *testing.T) {
	k8sSecret := testSecret("my-token", "value", "s3cr3t")
	expectedHash := secretHash("s3cr3t")
	cis := &platformv1alpha1.CIOrganizationSecret{
		ObjectMeta: metav1.ObjectMeta{Name: "org-token"},
		Spec: platformv1alpha1.CIOrganizationSecretSpec{
			Organization: "platform",
			SecretRef:    corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "my-token"}, Key: "value"},
			Woodpecker:   platformv1alpha1.WoodpeckerSecretSpec{Name: "MY_TOKEN"},
		},
		Status: platformv1alpha1.CIOrganizationSecretStatus{
			Phase:      phaseReady,
			SecretHash: expectedHash,
		},
	}
	fakeClient := newCIFakeClient(cis, k8sSecret)
	wp := &mocks.WoodpeckerMock{OrgID: 42}
	store := newCIStore(wp)

	r := &CIOrganizationSecretReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "org-token"},
	})

	require.NoError(t, err)
	assert.False(t, wp.EnsureSecretCalled, "should skip sync when hash unchanged")
}

func TestCIOrganizationSecretReconciler_MissingK8sSecret(t *testing.T) {
	cis := &platformv1alpha1.CIOrganizationSecret{
		ObjectMeta: metav1.ObjectMeta{Name: "org-token"},
		Spec: platformv1alpha1.CIOrganizationSecretSpec{
			Organization: "platform",
			SecretRef:    corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "nonexistent"}, Key: "value"},
			Woodpecker:   platformv1alpha1.WoodpeckerSecretSpec{Name: "MY_TOKEN"},
		},
	}
	fakeClient := newCIFakeClient(cis) // no k8s secret
	store := newCIStore(&mocks.WoodpeckerMock{OrgID: 42})

	r := &CIOrganizationSecretReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "org-token"},
	})

	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated platformv1alpha1.CIOrganizationSecret
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "org-token"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0, "RetryCount should be incremented on error")
	assert.NotEmpty(t, updated.Status.LastError, "LastError should be set on error")
}

func TestCIOrganizationSecretReconciler_ClientsNotReady(t *testing.T) {
	cis := &platformv1alpha1.CIOrganizationSecret{
		ObjectMeta: metav1.ObjectMeta{Name: "org-token"},
		Spec: platformv1alpha1.CIOrganizationSecretSpec{
			Organization: "platform",
			SecretRef:    corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "tok"}, Key: "v"},
			Woodpecker:   platformv1alpha1.WoodpeckerSecretSpec{Name: "MY_TOKEN"},
		},
	}
	fakeClient := newCIFakeClient(cis)
	store := clients.NewStore() // not ready

	r := &CIOrganizationSecretReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "org-token"},
	})

	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

// --- CIRepositorySecret ---

func TestCIRepositorySecretReconciler_Happy(t *testing.T) {
	k8sSecret := testSecret("repo-token", "value", "repo-s3cr3t")
	crs := &platformv1alpha1.CIRepositorySecret{
		ObjectMeta: metav1.ObjectMeta{Name: "repo-token"},
		Spec: platformv1alpha1.CIRepositorySecretSpec{
			Repository: "platform/myrepo",
			SecretRef:  corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "repo-token"}, Key: "value"},
			Woodpecker: platformv1alpha1.WoodpeckerSecretSpec{Name: "REPO_SECRET"},
		},
	}
	fakeClient := newCIFakeClient(crs, k8sSecret)
	wp := &mocks.WoodpeckerMock{RepoID: 99}
	store := newCIStore(wp)

	r := &CIRepositorySecretReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "repo-token"},
	})

	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, wp.EnsureSecretCalled)
	assert.Equal(t, "REPO_SECRET", wp.SecretName)
	assert.Equal(t, "repo-s3cr3t", wp.SecretValue)

	var updated platformv1alpha1.CIRepositorySecret
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "repo-token"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	assert.NotEmpty(t, updated.Status.SecretHash)
}

func TestCIRepositorySecretReconciler_ClientsNotReady(t *testing.T) {
	crs := &platformv1alpha1.CIRepositorySecret{
		ObjectMeta: metav1.ObjectMeta{Name: "repo-token"},
		Spec: platformv1alpha1.CIRepositorySecretSpec{
			Repository: "platform/myrepo",
			SecretRef:  corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "tok"}, Key: "v"},
			Woodpecker: platformv1alpha1.WoodpeckerSecretSpec{Name: "REPO_SECRET"},
		},
	}
	fakeClient := newCIFakeClient(crs)
	store := clients.NewStore() // not ready

	r := &CIRepositorySecretReconciler{Client: fakeClient, Scheme: fakeClient.Scheme(), Clients: store}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "repo-token"},
	})

	require.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

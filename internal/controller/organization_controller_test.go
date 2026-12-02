package controller

import (
	"context"
	"errors"
	"testing"
	"time"

	fjAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

func newFakeClient(objs ...client.Object) client.Client {
	scheme := runtime.NewScheme()
	_ = forgejov1alpha1.AddToScheme(scheme)
	_ = clientgoscheme.AddToScheme(scheme)
	return newOperatorFakeClient(objs...)
}

func newStore(fg *mocks.ForgejoMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(testForgejoKey, fg)
	return s
}

// reconcileTwice calls Reconcile twice: first to add the finalizer, then to do real work.
func reconcileOrgTwice(t *testing.T, r *OrganizationReconciler, name string) (ctrl.Result, error) {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name}}
	// First call: adds finalizer
	_, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err, "first reconcile (add finalizer) should not error")
	// Second call: actual reconciliation
	return r.Reconcile(context.Background(), req)
}

func TestOrganizationReconciler_Happy(t *testing.T) {
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"},
		Spec: forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef(),
			DisplayName: "Test Org",
			Visibility:  "public",
		},
	}
	fakeClient := newFakeClient(org)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &OrganizationReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileOrgTwice(t, r, "test-org")

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureOrgCalled)
	assert.Equal(t, "test-org", fj.Called.EnsureOrgSpec.Name)

	// Verify status was updated
	var updated forgejov1alpha1.Organization
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "test-org"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
	// Finalizer should be present
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

func TestOrganizationReconciler_FinalizerAdded(t *testing.T) {
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"},
		Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef(), DisplayName: "Test Org"},
	}
	fakeClient := newFakeClient(org)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &OrganizationReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}

	// First call should add the finalizer and return early
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "test-org"},
	})
	require.NoError(t, err)
	assert.Equal(t, requeueNow, result)
	assert.False(t, fj.Called.EnsureOrgCalled, "EnsureOrg should not be called on first reconcile")

	var updated forgejov1alpha1.Organization
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "test-org"}, &updated))
	assert.True(t, controllerutil.ContainsFinalizer(&updated, forgeFinalizerName))
}

func TestOrganizationReconciler_DeletionPolicyDelete(t *testing.T) {
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:  testNamespace,
			Name:       "test-org",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef(),
			DisplayName:    "Test Org",
			DeletionPolicy: forgejov1alpha1.DeletionPolicyDelete,
		},
	}
	fakeClient := newFakeClient(org)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &OrganizationReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "test-org"},
	})
	require.NoError(t, err)

	// DeleteOrg should have been called
	assert.Equal(t, []string{"test-org"}, fj.Called.DeleteOrgCalled)

	// Object is deleted by the fake client once all finalizers are removed
	var updated forgejov1alpha1.Organization
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "test-org"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestOrganizationReconciler_DeletionPolicyRetain(t *testing.T) {
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:  testNamespace,
			Name:       "test-org",
			Finalizers: []string{forgeFinalizerName},
			DeletionTimestamp: &metav1.Time{
				Time: time.Now(),
			},
		},
		Spec: forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef(),
			DisplayName:    "Test Org",
			DeletionPolicy: forgejov1alpha1.DeletionPolicyRetain,
		},
	}
	fakeClient := newFakeClient(org)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj)

	r := &OrganizationReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "test-org"},
	})
	require.NoError(t, err)

	// DeleteOrg should NOT have been called
	assert.Empty(t, fj.Called.DeleteOrgCalled, "DeleteOrg should not be called when DeletionPolicy=Retain")

	// Object is deleted by the fake client once all finalizers are removed
	var updated forgejov1alpha1.Organization
	getErr := fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "test-org"}, &updated)
	assert.True(t, apierrors.IsNotFound(getErr) || !controllerutil.ContainsFinalizer(&updated, forgeFinalizerName),
		"finalizer should be removed after deletion")
}

func TestOrganizationReconciler_ForgejoError(t *testing.T) {
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"},
		Spec: forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef(),
			DisplayName: "Test Org",
			Visibility:  "public",
		},
	}
	fakeClient := newFakeClient(org)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{Error: errors.New("forgejo unavailable")},
	}
	store := newStore(fj)

	r := &OrganizationReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileOrgTwice(t, r, "test-org")

	assert.NoError(t, err)
	assert.Greater(t, result.RequeueAfter, requeueNotReady, "backoff should be > requeueNotReady")

	var updated forgejov1alpha1.Organization
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "test-org"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
	assert.Greater(t, updated.Status.RetryCount, 0, "RetryCount should be incremented on error")
	assert.NotEmpty(t, updated.Status.LastError, "LastError should be set on error")
}

func TestOrganizationReconciler_ClientsNotReady(t *testing.T) {
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "test-org"},
		Spec:       forgejov1alpha1.OrganizationSpec{ForgejoRef: testForgejoRef(), DisplayName: "Test Org"},
	}
	fakeClient := newFakeClient(org)
	// empty store — not ready
	store := clients.NewStore()

	r := &OrganizationReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := reconcileOrgTwice(t, r, "test-org")

	assert.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

// Forgejo answers 200 to a visibility change on an organisation that already
// exists and then leaves it alone. Ready would claim the spec was met.
func TestVisibilityForgejoRefusedIsReported(t *testing.T) {
	ctx := context.Background()
	org := &forgejov1alpha1.Organization{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "adopted", Finalizers: []string{forgeFinalizerName},
		},
		Spec: forgejov1alpha1.OrganizationSpec{
			ForgejoRef: testForgejoRef(),
			Visibility: "public",
		},
	}
	c := newOperatorFakeClient(org)
	fg := &mocks.ForgejoMock{Called: mocks.ForgejoCalled{
		EnsureOrgResult: fjAdapter.OrgResult{Visibility: "private"},
	}}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &OrganizationReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "adopted"}})
	require.NoError(t, err)

	var got forgejov1alpha1.Organization
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "adopted"}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "spec.visibility")
	assert.Contains(t, got.Status.LastError, "ignores it afterwards")
}

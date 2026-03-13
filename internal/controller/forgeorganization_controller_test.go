package controller

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func newFakeClient(objs ...client.Object) client.Client {
	scheme := runtime.NewScheme()
	_ = platformv1alpha1.AddToScheme(scheme)
	_ = clientgoscheme.AddToScheme(scheme)
	return fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(objs...).
		WithStatusSubresource(objs...).
		Build()
}

func newStore(fg *mocks.ForgejoMock, wp *mocks.WoodpeckerMock, mm *mocks.MattermostMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(fg, wp, mm)
	return s
}

func TestForgeOrganizationReconciler_Happy(t *testing.T) {
	org := &platformv1alpha1.ForgeOrganization{
		ObjectMeta: metav1.ObjectMeta{Name: "test-org"},
		Spec: platformv1alpha1.ForgeOrganizationSpec{
			DisplayName: "Test Org",
			Visibility:  "public",
		},
	}
	fakeClient := newFakeClient(org)
	fj := &mocks.ForgejoMock{}
	store := newStore(fj, &mocks.WoodpeckerMock{}, &mocks.MattermostMock{})

	r := &ForgeOrganizationReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "test-org"},
	})

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.True(t, fj.Called.EnsureOrgCalled)
	assert.Equal(t, "test-org", fj.Called.EnsureOrgSpec.Name)

	// Verify status was updated
	var updated platformv1alpha1.ForgeOrganization
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "test-org"}, &updated))
	assert.Equal(t, phaseReady, updated.Status.Phase)
}

func TestForgeOrganizationReconciler_ForgejoError(t *testing.T) {
	org := &platformv1alpha1.ForgeOrganization{
		ObjectMeta: metav1.ObjectMeta{Name: "test-org"},
		Spec: platformv1alpha1.ForgeOrganizationSpec{
			DisplayName: "Test Org",
			Visibility:  "public",
		},
	}
	fakeClient := newFakeClient(org)
	fj := &mocks.ForgejoMock{
		Called: mocks.ForgejoCalled{Error: errors.New("forgejo unavailable")},
	}
	store := newStore(fj, &mocks.WoodpeckerMock{}, &mocks.MattermostMock{})

	r := &ForgeOrganizationReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "test-org"},
	})

	assert.Error(t, err)

	var updated platformv1alpha1.ForgeOrganization
	require.NoError(t, fakeClient.Get(context.Background(), types.NamespacedName{Name: "test-org"}, &updated))
	assert.Equal(t, phaseError, updated.Status.Phase)
}

func TestForgeOrganizationReconciler_ClientsNotReady(t *testing.T) {
	org := &platformv1alpha1.ForgeOrganization{
		ObjectMeta: metav1.ObjectMeta{Name: "test-org"},
		Spec:       platformv1alpha1.ForgeOrganizationSpec{DisplayName: "Test Org"},
	}
	fakeClient := newFakeClient(org)
	// empty store — not ready
	store := clients.NewStore()

	r := &ForgeOrganizationReconciler{
		Client:  fakeClient,
		Scheme:  fakeClient.Scheme(),
		Clients: store,
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Name: "test-org"},
	})

	assert.NoError(t, err)
	assert.Equal(t, requeueNotReady, result.RequeueAfter)
}

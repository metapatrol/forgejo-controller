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

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

// Forgejo never reads an Authorization header back — it is redacted from every
// response — so nothing on a live instance can show whether it arrived. What
// can be checked is that the controller resolves it from the Secret and passes it
// on, which is the half that is ours.
func TestWebhookCarriesTheAuthorizationHeader(t *testing.T) {
	ctx := context.Background()
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "hook-auth"},
		Data:       map[string][]byte{"header": []byte("Bearer from-the-secret")},
	}
	hook := &forgejov1alpha1.Webhook{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "hook", Finalizers: []string{forgeWebhookFinalizer},
		},
		Spec: forgejov1alpha1.WebhookSpec{
			ForgejoRef:    testForgejoRef(),
			RepositoryRef: "test-org/repo",
			URL:           "https://sink.invalid/hook",
			Type:          "forgejo",
			BranchFilter:  "main",
			Active:        true,
			AuthorizationHeaderRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "hook-auth"},
				Key:                  "header",
			},
		},
	}
	c := newOperatorFakeClient(hook, sec)
	fg := &mocks.ForgejoMock{}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &WebhookReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "hook"}})
	require.NoError(t, err)

	require.Len(t, fg.Called.WebhookSpecs, 1)
	got := fg.Called.WebhookSpecs[0]
	assert.Equal(t, "Bearer from-the-secret", got.AuthorizationHeader, "resolved from the Secret, not the manifest")
	assert.Equal(t, "main", got.BranchFilter)
	assert.Equal(t, "forgejo", got.Type)
}

// A missing Secret has to be reported rather than silently sending no header:
// the hook would be created and every delivery would be rejected by the far end.
func TestWebhookMissingAuthorizationSecretIsReported(t *testing.T) {
	ctx := context.Background()
	hook := &forgejov1alpha1.Webhook{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "hook", Finalizers: []string{forgeWebhookFinalizer},
		},
		Spec: forgejov1alpha1.WebhookSpec{
			ForgejoRef:    testForgejoRef(),
			RepositoryRef: "test-org/repo",
			URL:           "https://sink.invalid/hook",
			AuthorizationHeaderRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "absent"},
				Key:                  "header",
			},
		},
	}
	c := newOperatorFakeClient(hook)
	fg := &mocks.ForgejoMock{}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &WebhookReconciler{Client: c, Scheme: c.Scheme(), Clients: store}

	_, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "hook"}})
	require.NoError(t, err)

	assert.Empty(t, fg.Called.WebhookSpecs, "no hook is created without the credential it declared")
	var got forgejov1alpha1.Webhook
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "hook"}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
}

func reconcileSystemHook(t *testing.T, spec forgejov1alpha1.WebhookSpec, deleting bool) (*mocks.ForgejoMock, *forgejov1alpha1.Webhook, error) {
	t.Helper()
	spec.ForgejoRef = testForgejoRef()
	hook := &forgejov1alpha1.Webhook{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "atlas-all-events", Finalizers: []string{forgeWebhookFinalizer},
		},
		Spec: spec,
	}
	if deleting {
		now := metav1.Now()
		hook.DeletionTimestamp = &now
		hook.Status.HookID = 7
	}
	c := newOperatorFakeClient(hook)
	fg := &mocks.ForgejoMock{}
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	r := &WebhookReconciler{Client: c, Scheme: c.Scheme(), Clients: store}
	_, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "atlas-all-events"}})
	var got forgejov1alpha1.Webhook
	_ = c.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: "atlas-all-events"}, &got)
	return fg, &got, err
}

// A system hook goes to the instance, and "*" is spelled out: Forgejo would
// read it as no event at all.
func TestSystemWebhookIsInstanceWideWithEveryEvent(t *testing.T) {
	fg, got, err := reconcileSystemHook(t, forgejov1alpha1.WebhookSpec{
		System: true,
		URL:    "http://atlas.invalid/v1/hooks/forgejo",
		Type:   "forgejo",
		Events: []string{"*"},
		Active: true,
	}, false)
	require.NoError(t, err)

	assert.Equal(t, 1, fg.Called.SystemWebhooks)
	require.Len(t, fg.Called.WebhookSpecs, 1)
	assert.Equal(t, forgejoAdapter.AllWebhookEvents, fg.Called.WebhookSpecs[0].Events)
	assert.Equal(t, int64(7), got.Status.HookID)
	assert.Equal(t, phaseReady, got.Status.Phase)
}

func TestSystemWebhookIsDeletedFromTheInstance(t *testing.T) {
	fg, _, err := reconcileSystemHook(t, forgejov1alpha1.WebhookSpec{
		System: true, URL: "http://atlas.invalid/v1/hooks/forgejo", Active: true,
	}, true)
	require.NoError(t, err)
	assert.Equal(t, []int64{7}, fg.Called.SystemWebhooksDeleted)
}

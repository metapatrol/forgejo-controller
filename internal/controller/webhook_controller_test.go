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

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forge-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forge-operator/internal/clients"
)

// Forgejo never reads an Authorization header back — it is redacted from every
// response — so nothing on a live instance can show whether it arrived. What
// can be checked is that the operator resolves it from the Secret and passes it
// on, which is the half that is ours.
func TestWebhookCarriesTheAuthorizationHeader(t *testing.T) {
	ctx := context.Background()
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "hook-auth"},
		Data:       map[string][]byte{"header": []byte("Bearer from-the-secret")},
	}
	hook := &forgev1alpha1.Webhook{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "hook", Finalizers: []string{forgeWebhookFinalizer},
		},
		Spec: forgev1alpha1.WebhookSpec{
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
	hook := &forgev1alpha1.Webhook{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: testNamespace, Name: "hook", Finalizers: []string{forgeWebhookFinalizer},
		},
		Spec: forgev1alpha1.WebhookSpec{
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
	var got forgev1alpha1.Webhook
	require.NoError(t, c.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "hook"}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
}

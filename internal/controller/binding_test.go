package controller

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forge-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forge-operator/internal/clients"
)

func namespaceWithLabels(name string, labels map[string]string) *corev1.Namespace {
	return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}}
}

// forgejoAllowing builds an instance in testNamespace that only admits
// namespaces carrying the given label.
func forgejoAllowing(key, value string) *forgev1alpha1.Forgejo {
	f := testForgejo()
	f.Spec.AllowedFrom = &forgev1alpha1.AllowedFrom{
		NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{key: value}},
	}
	return f
}

func storeFor(fg *mocks.ForgejoMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(testForgejoKey, fg)
	return s
}

func TestAllowedFromAbsentAdmitsEveryNamespace(t *testing.T) {
	c := newOperatorFakeClient(namespaceWithLabels("games", nil))
	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), testForgejoRef().ResolveIn(testNamespace), "games")
	assert.NoError(t, err, "no selector means open, which is the documented default")
}

func TestAllowedFromRejectsANamespaceThatDoesNotMatch(t *testing.T) {
	c := newOperatorFakeClient(forgejoAllowing("forge/attach", "true"), namespaceWithLabels("games", nil))

	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), testForgejoRef().ResolveIn(testNamespace), "games")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "may not bind")
	assert.False(t, forgejoNotReady(err), "a policy refusal is configuration, not a slow start")
}

func TestAllowedFromAdmitsAMatchingNamespace(t *testing.T) {
	c := newOperatorFakeClient(
		forgejoAllowing("forge/attach", "true"),
		namespaceWithLabels("games", map[string]string{"forge/attach": "true"}),
	)
	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), testForgejoRef().ResolveIn(testNamespace), "games")
	assert.NoError(t, err)
}

// Someone who can edit the Forgejo can already point it anywhere, so locking out
// the resources beside it protects nothing and only surprises.
func TestAllowedFromAlwaysAdmitsTheInstancesOwnNamespace(t *testing.T) {
	c := newOperatorFakeClient(forgejoAllowing("forge/attach", "true"), namespaceWithLabels(testNamespace, nil))
	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), testForgejoRef(), testNamespace)
	assert.NoError(t, err)
}

func TestBindingToAMissingForgejoIsNotTransient(t *testing.T) {
	var c = newOperatorFakeClient()
	withoutForgejo(func() { c = newOperatorFakeClient() })

	_, err := forgeClientFor(context.Background(), c, storeFor(&mocks.ForgejoMock{}), testForgejoRef(), testNamespace)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reading Forgejo")
	assert.False(t, forgejoNotReady(err))
}

func TestAnInstanceThatHasNotReconciledIsTransient(t *testing.T) {
	c := newOperatorFakeClient()
	_, err := forgeClientFor(context.Background(), c, clients.NewStore(), testForgejoRef(), testNamespace)
	require.Error(t, err)
	assert.True(t, forgejoNotReady(err), "the instance exists and is permitted; only its client is missing")
}

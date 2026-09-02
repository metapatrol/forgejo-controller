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
	fjAdapter "forgejo.metapatrol.local/platform/forge-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forge-operator/internal/adapters/mocks"
)

func reconcileActionVariable(t *testing.T, r *ActionVariableReconciler, name string) ctrl.Result {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name}}
	res, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err)
	// The second pass only happens when the first asked for it — which is the
	// finalizer being added. Reconciling twice unconditionally is not the same
	// thing: it costs an extra write, and doubles a backoff a test is asserting
	// on. Result.Requeue is deprecated upstream and the controllers still
	// return it; the test follows them when they move.
	//nolint:staticcheck // SA1019: mirrors what the controllers return
	if res.Requeue {
		res, err = r.Reconcile(context.Background(), req)
		require.NoError(t, err)
	}
	return res
}

func actionVariableCR(name string, scopes []forgev1alpha1.ActionScope, entries ...forgev1alpha1.ActionVariableEntry) *forgev1alpha1.ActionVariable {
	return &forgev1alpha1.ActionVariable{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name},
		Spec: forgev1alpha1.ActionVariableSpec{ForgejoRef: testForgejoRef(),
			Scopes:    scopes,
			Variables: entries,
		},
	}
}

func testConfigMap(name, key, value string) *corev1.ConfigMap {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace},
		Data:       map[string]string{key: value},
	}
}

func TestActionVariable_SyncsInlineValue(t *testing.T) {
	fav := actionVariableCR("build-config",
		[]forgev1alpha1.ActionScope{{OrganizationRef: "platform"}},
		forgev1alpha1.ActionVariableEntry{Name: "region", Value: "eu-central"})

	fg := &mocks.ForgejoMock{}
	r := &ActionVariableReconciler{
		Client:  newOperatorFakeClient(fav),
		Clients: newActionSecretStore(fg),
	}

	res := reconcileActionVariable(t, r, fav.Name)
	assert.Equal(t, actionVariableResyncInterval, res.RequeueAfter)

	require.Len(t, fg.Called.EnsureActionVariableCalled, 1)
	call := fg.Called.EnsureActionVariableCalled[0]
	assert.Equal(t, fjAdapter.OrgScope("platform"), call.Scope)
	assert.Equal(t, "REGION", call.Name, "Forgejo upper-cases variable names too")
	assert.Equal(t, "eu-central", call.Value)

	var got forgev1alpha1.ActionVariable
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: fav.Name}, &got))
	assert.Equal(t, phaseReady, got.Status.Phase)
	require.Len(t, got.Status.SyncedScopes, 1)
	assert.Equal(t, "orgs/platform", got.Status.SyncedScopes[0].Scope)
	assert.Equal(t, []string{"REGION"}, got.Status.SyncedScopes[0].Variables)
	assert.Equal(t, "orgs/platform", got.Status.ScopeSummary)
}

func TestActionVariable_ResolvesConfigMapValue(t *testing.T) {
	cm := testConfigMap("build-settings", "region", "eu-central")
	fav := actionVariableCR("from-configmap",
		[]forgev1alpha1.ActionScope{{OrganizationRef: "platform"}},
		forgev1alpha1.ActionVariableEntry{
			Name: "REGION",
			ValueFrom: &forgev1alpha1.VariableValueSource{
				ConfigMapRef: &corev1.ConfigMapKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "build-settings"},
					Key:                  "region",
				},
			},
		})

	fg := &mocks.ForgejoMock{}
	r := &ActionVariableReconciler{
		Client:  newOperatorFakeClient(cm, fav),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionVariable(t, r, fav.Name)

	require.Len(t, fg.Called.EnsureActionVariableCalled, 1)
	assert.Equal(t, "eu-central", fg.Called.EnsureActionVariableCalled[0].Value)
}

func TestActionVariable_ResolvesUserField(t *testing.T) {
	user := &forgev1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "automation-user"},
		Spec:       forgev1alpha1.UserSpec{ForgejoRef: testForgejoRef(), Username: "automation", Email: "a@example.com"},
	}
	fav := actionVariableCR("bot-identity",
		[]forgev1alpha1.ActionScope{{OrganizationRef: "platform"}},
		forgev1alpha1.ActionVariableEntry{
			Name: "BOT_USERNAME",
			ValueFrom: &forgev1alpha1.VariableValueSource{
				UserRef: &forgev1alpha1.UserField{Name: "automation-user", Field: "username"},
			},
		})

	fg := &mocks.ForgejoMock{}
	r := &ActionVariableReconciler{
		Client:  newOperatorFakeClient(user, fav),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionVariable(t, r, fav.Name)

	require.Len(t, fg.Called.EnsureActionVariableCalled, 1)
	assert.Equal(t, "automation", fg.Called.EnsureActionVariableCalled[0].Value)
}

func TestActionVariable_FansOutAcrossScopes(t *testing.T) {
	fav := actionVariableCR("shared-config",
		[]forgev1alpha1.ActionScope{
			{OrganizationRef: "platform"},
			{OrganizationRef: "games"},
			{UserRef: "someone"},
		},
		forgev1alpha1.ActionVariableEntry{Name: "REGISTRY", Value: "zot.metapatrol.local"})

	fg := &mocks.ForgejoMock{}
	r := &ActionVariableReconciler{
		Client:  newOperatorFakeClient(fav),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionVariable(t, r, fav.Name)

	require.Len(t, fg.Called.EnsureActionVariableCalled, 3)
	scopes := make([]fjAdapter.ActionScope, 0, 3)
	for _, c := range fg.Called.EnsureActionVariableCalled {
		scopes = append(scopes, c.Scope)
	}
	assert.ElementsMatch(t, []fjAdapter.ActionScope{
		fjAdapter.OrgScope("platform"),
		fjAdapter.OrgScope("games"),
		fjAdapter.UserScope("someone"),
	}, scopes)
}

// The adapter decides whether a write is needed, so a repeated reconcile still
// calls Ensure — but reports no change and therefore writes nothing.
func TestActionVariable_UnchangedValueReportsNoWrite(t *testing.T) {
	fav := actionVariableCR("build-config",
		[]forgev1alpha1.ActionScope{{OrganizationRef: "platform"}},
		forgev1alpha1.ActionVariableEntry{Name: "REGION", Value: "eu-central"})

	fg := &mocks.ForgejoMock{}
	r := &ActionVariableReconciler{
		Client:  newOperatorFakeClient(fav),
		Clients: newActionSecretStore(fg),
	}

	reconcileActionVariable(t, r, fav.Name)
	reconcileActionVariable(t, r, fav.Name)

	require.Len(t, fg.Called.EnsureActionVariableCalled, 2)
	assert.Equal(t, "eu-central", fg.Called.ActionVariableValues["orgs/platform/REGION"])
}

func TestActionVariable_DeletesEntriesRemovedFromSpec(t *testing.T) {
	fav := actionVariableCR("build-config",
		[]forgev1alpha1.ActionScope{{OrganizationRef: "platform"}},
		forgev1alpha1.ActionVariableEntry{Name: "KEPT", Value: "v"})
	fav.Finalizers = []string{forgeActionVariableFinalizer}
	fav.Status.SyncedScopes = []forgev1alpha1.SyncedVariableScope{{
		Scope:     "orgs/platform",
		Variables: []string{"KEPT", "DROPPED"},
	}}

	fg := &mocks.ForgejoMock{}
	r := &ActionVariableReconciler{
		Client:  newOperatorFakeClient(fav),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionVariable(t, r, fav.Name)

	require.Len(t, fg.Called.DeleteActionVariableCalled, 1)
	assert.Equal(t, "DROPPED", fg.Called.DeleteActionVariableCalled[0].Name)

	var got forgev1alpha1.ActionVariable
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: fav.Name}, &got))
	assert.Equal(t, []string{"KEPT"}, got.Status.SyncedScopes[0].Variables)
}

func TestActionVariable_CleansUpRemovedScope(t *testing.T) {
	fav := actionVariableCR("shared-config",
		[]forgev1alpha1.ActionScope{{OrganizationRef: "platform"}},
		forgev1alpha1.ActionVariableEntry{Name: "REGION", Value: "v"})
	fav.Finalizers = []string{forgeActionVariableFinalizer}
	fav.Status.SyncedScopes = []forgev1alpha1.SyncedVariableScope{
		{Scope: "orgs/platform", Variables: []string{"REGION"}},
		{Scope: "orgs/games", Variables: []string{"REGION"}},
	}

	fg := &mocks.ForgejoMock{}
	r := &ActionVariableReconciler{
		Client:  newOperatorFakeClient(fav),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionVariable(t, r, fav.Name)

	require.Len(t, fg.Called.DeleteActionVariableCalled, 1)
	assert.Equal(t, fjAdapter.OrgScope("games"), fg.Called.DeleteActionVariableCalled[0].Scope)
}

func TestActionVariable_DeletionRemovesVariablesAndFinalizer(t *testing.T) {
	fav := actionVariableCR("build-config",
		[]forgev1alpha1.ActionScope{{OrganizationRef: "platform"}},
		forgev1alpha1.ActionVariableEntry{Name: "REGION", Value: "v"})
	fav.Finalizers = []string{forgeActionVariableFinalizer}
	fav.Status.SyncedScopes = []forgev1alpha1.SyncedVariableScope{{
		Scope:     "orgs/platform",
		Variables: []string{"REGION"},
	}}

	fg := &mocks.ForgejoMock{}
	c := newOperatorFakeClient(fav)
	r := &ActionVariableReconciler{Client: c, Clients: newActionSecretStore(fg)}

	require.NoError(t, c.Delete(context.Background(), fav))
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: fav.Name}})
	require.NoError(t, err)

	require.Len(t, fg.Called.DeleteActionVariableCalled, 1)
	assert.Equal(t, "REGION", fg.Called.DeleteActionVariableCalled[0].Name)

	var got forgev1alpha1.ActionVariable
	err = c.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: fav.Name}, &got)
	assert.Error(t, err, "CR must be gone once the finalizer is removed")
}

func TestActionVariable_MissingConfigMapKeyFails(t *testing.T) {
	cm := testConfigMap("build-settings", "region", "eu-central")
	fav := actionVariableCR("broken",
		[]forgev1alpha1.ActionScope{{OrganizationRef: "platform"}},
		forgev1alpha1.ActionVariableEntry{
			Name: "REGION",
			ValueFrom: &forgev1alpha1.VariableValueSource{
				ConfigMapRef: &corev1.ConfigMapKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "build-settings"},
					Key:                  "missing-key",
				},
			},
		})

	fg := &mocks.ForgejoMock{}
	r := &ActionVariableReconciler{
		Client:  newOperatorFakeClient(cm, fav),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionVariable(t, r, fav.Name)

	assert.Empty(t, fg.Called.EnsureActionVariableCalled)
	var got forgev1alpha1.ActionVariable
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: fav.Name}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "missing-key")
}

func TestActionVariable_ConfigMapWatchMapsToOwners(t *testing.T) {
	referencing := actionVariableCR("uses-configmap",
		[]forgev1alpha1.ActionScope{{OrganizationRef: "platform"}},
		forgev1alpha1.ActionVariableEntry{
			Name: "REGION",
			ValueFrom: &forgev1alpha1.VariableValueSource{
				ConfigMapRef: &corev1.ConfigMapKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "build-settings"},
					Key:                  "region",
				},
			},
		})
	unrelated := actionVariableCR("inline-only",
		[]forgev1alpha1.ActionScope{{OrganizationRef: "platform"}},
		forgev1alpha1.ActionVariableEntry{Name: "OTHER", Value: "v"})

	r := &ActionVariableReconciler{
		Client:  newOperatorFakeClient(referencing, unrelated),
		Clients: newActionSecretStore(&mocks.ForgejoMock{}),
	}

	requests := r.configMapToActionVariables(context.Background(), testConfigMap("build-settings", "region", "eu-west"))
	require.Len(t, requests, 1)
	assert.Equal(t, "uses-configmap", requests[0].Name)

	elsewhere := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "build-settings", Namespace: "other-namespace"}}
	assert.Empty(t, r.configMapToActionVariables(context.Background(), elsewhere))
}

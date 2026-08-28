package controller

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

func newActionSecretStore(fg *mocks.ForgejoMock) *clients.Store {
	s := clients.NewStore()
	s.SetForTest(fg)
	return s
}

// reconcileActionSecret runs the reconciler until past the finalizer-only pass,
// so tests assert on the sync itself.
func reconcileActionSecret(t *testing.T, r *ForgeActionSecretReconciler, name string) ctrl.Result {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: name}}
	res, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err)
	if res.Requeue {
		res, err = r.Reconcile(context.Background(), req)
		require.NoError(t, err)
	}
	return res
}

func actionSecretCR(name string, scopes []platformv1alpha1.ForgeActionScope, entries ...platformv1alpha1.ForgeActionSecretEntry) *platformv1alpha1.ForgeActionSecret {
	return &platformv1alpha1.ForgeActionSecret{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: platformv1alpha1.ForgeActionSecretSpec{
			Scopes:  scopes,
			Secrets: entries,
		},
	}
}

func secretRefEntry(name, secretName, key string) platformv1alpha1.ForgeActionSecretEntry {
	return platformv1alpha1.ForgeActionSecretEntry{
		Name: name,
		ValueFrom: &platformv1alpha1.ValueSource{
			SecretRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: secretName},
				Key:                  key,
			},
		},
	}
}

func TestForgeActionSecret_SyncsOrgScope(t *testing.T) {
	k8sSecret := testSecret("registry-credentials", "password", "s3cr3t")
	fas := actionSecretCR("bots-registry",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}},
		secretRefEntry("registry_password", "registry-credentials", "password"))

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(k8sSecret, fas),
		Clients: newActionSecretStore(fg),
	}

	res := reconcileActionSecret(t, r, fas.Name)
	assert.Equal(t, actionSecretResyncInterval, res.RequeueAfter)

	require.Len(t, fg.Called.EnsureActionSecretCalled, 1)
	call := fg.Called.EnsureActionSecretCalled[0]
	assert.Equal(t, fjAdapter.OrgScope("bots"), call.Scope)
	assert.Equal(t, "REGISTRY_PASSWORD", call.Name, "Forgejo upper-cases names; status and writes must match")
	assert.Equal(t, "s3cr3t", call.Value)

	var got platformv1alpha1.ForgeActionSecret
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Name: fas.Name}, &got))
	assert.Equal(t, phaseReady, got.Status.Phase)
	require.Len(t, got.Status.SyncedScopes, 1)
	assert.Equal(t, "orgs/bots", got.Status.SyncedScopes[0].Scope)
	assert.Equal(t, "orgs/bots", got.Status.ScopeSummary)
	require.Len(t, got.Status.SyncedScopes[0].Secrets, 1)
	assert.Equal(t, "REGISTRY_PASSWORD", got.Status.SyncedScopes[0].Secrets[0].Name)
	assert.NotEmpty(t, got.Status.SyncedScopes[0].Secrets[0].Hash)
}

// Forgejo has no instance-wide secrets, so a value every pipeline needs is
// fanned out across organizations from a single CR.
func TestForgeActionSecret_FansOutAcrossScopes(t *testing.T) {
	k8sSecret := testSecret("bot-token", "token", "t0ken")
	fas := actionSecretCR("shared-bot-token",
		[]platformv1alpha1.ForgeActionScope{
			{OrganizationRef: "platform"},
			{OrganizationRef: "games"},
			{RepositoryRef: "bots/build"},
		},
		secretRefEntry("BOT_TOKEN", "bot-token", "token"))

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(k8sSecret, fas),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionSecret(t, r, fas.Name)

	require.Len(t, fg.Called.EnsureActionSecretCalled, 3)
	scopes := make([]fjAdapter.ActionScope, 0, 3)
	for _, c := range fg.Called.EnsureActionSecretCalled {
		scopes = append(scopes, c.Scope)
		assert.Equal(t, "t0ken", c.Value)
	}
	assert.ElementsMatch(t, []fjAdapter.ActionScope{
		fjAdapter.OrgScope("platform"),
		fjAdapter.OrgScope("games"),
		fjAdapter.RepoScope("bots", "build"),
	}, scopes)

	var got platformv1alpha1.ForgeActionSecret
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Name: fas.Name}, &got))
	assert.Len(t, got.Status.SyncedScopes, 3)
}

func TestForgeActionSecret_ResolvesUserScopeViaPlatformUser(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "automation-user"},
		Spec:       platformv1alpha1.PlatformUserSpec{Username: "automation", Email: "a@example.com"},
	}
	fas := actionSecretCR("automation-secrets",
		[]platformv1alpha1.ForgeActionScope{{UserRef: "automation-user"}},
		platformv1alpha1.ForgeActionSecretEntry{Name: "TOKEN", Value: "inline"})

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(user, fas),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionSecret(t, r, fas.Name)

	require.Len(t, fg.Called.EnsureActionSecretCalled, 1)
	assert.Equal(t, fjAdapter.UserScope("automation"), fg.Called.EnsureActionSecretCalled[0].Scope)
}

// An unmanaged Forgejo user has no PlatformUser CR; the reference is then the
// username itself.
func TestForgeActionSecret_UserScopeFallsBackToLiteralName(t *testing.T) {
	fas := actionSecretCR("unmanaged",
		[]platformv1alpha1.ForgeActionScope{{UserRef: "someone"}},
		platformv1alpha1.ForgeActionSecretEntry{Name: "TOKEN", Value: "inline"})

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(fas),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionSecret(t, r, fas.Name)

	require.Len(t, fg.Called.EnsureActionSecretCalled, 1)
	assert.Equal(t, fjAdapter.UserScope("someone"), fg.Called.EnsureActionSecretCalled[0].Scope)
}

func TestForgeActionSecret_SkipsUnchangedValues(t *testing.T) {
	k8sSecret := testSecret("registry-credentials", "password", "s3cr3t")
	fas := actionSecretCR("bots-registry",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}},
		secretRefEntry("TOKEN", "registry-credentials", "password"))

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(k8sSecret, fas),
		Clients: newActionSecretStore(fg),
	}

	reconcileActionSecret(t, r, fas.Name)
	require.Len(t, fg.Called.EnsureActionSecretCalled, 1)

	// Nothing changed and the resync window has not elapsed.
	reconcileActionSecret(t, r, fas.Name)
	assert.Len(t, fg.Called.EnsureActionSecretCalled, 1, "unchanged values must not be rewritten")
}

// Forgejo never returns secret values, so a secret deleted in the UI is only
// repaired by rewriting on a schedule.
func TestForgeActionSecret_RewritesAfterResyncInterval(t *testing.T) {
	k8sSecret := testSecret("registry-credentials", "password", "s3cr3t")
	fas := actionSecretCR("bots-registry",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}},
		secretRefEntry("TOKEN", "registry-credentials", "password"))
	fas.Finalizers = []string{forgeActionSecretFinalizer}
	stale := metav1.NewTime(time.Now().Add(-2 * actionSecretResyncInterval))
	fas.Status = platformv1alpha1.ForgeActionSecretStatus{
		Phase:        phaseReady,
		LastSyncedAt: &stale,
		SyncedScopes: []platformv1alpha1.SyncedActionScope{{
			Scope:   "orgs/bots",
			Secrets: []platformv1alpha1.SyncedActionSecret{{Name: "TOKEN", Hash: secretHash("s3cr3t")}},
		}},
	}

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(k8sSecret, fas),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionSecret(t, r, fas.Name)

	require.Len(t, fg.Called.EnsureActionSecretCalled, 1)
	assert.Equal(t, "TOKEN", fg.Called.EnsureActionSecretCalled[0].Name)
}

func TestForgeActionSecret_DeletesEntriesRemovedFromSpec(t *testing.T) {
	k8sSecret := testSecret("registry-credentials", "password", "s3cr3t")
	fas := actionSecretCR("bots-registry",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}},
		secretRefEntry("KEPT", "registry-credentials", "password"))
	fas.Finalizers = []string{forgeActionSecretFinalizer}
	now := metav1.Now()
	fas.Status = platformv1alpha1.ForgeActionSecretStatus{
		Phase:        phaseReady,
		LastSyncedAt: &now,
		SyncedScopes: []platformv1alpha1.SyncedActionScope{{
			Scope: "orgs/bots",
			Secrets: []platformv1alpha1.SyncedActionSecret{
				{Name: "KEPT", Hash: secretHash("s3cr3t")},
				{Name: "DROPPED", Hash: "deadbeef"},
			},
		}},
	}

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(k8sSecret, fas),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionSecret(t, r, fas.Name)

	require.Len(t, fg.Called.DeleteActionSecretCalled, 1)
	assert.Equal(t, "DROPPED", fg.Called.DeleteActionSecretCalled[0].Name)
	assert.Equal(t, fjAdapter.OrgScope("bots"), fg.Called.DeleteActionSecretCalled[0].Scope)
	assert.Empty(t, fg.Called.EnsureActionSecretCalled, "unchanged entry must not be rewritten")

	var got platformv1alpha1.ForgeActionSecret
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Name: fas.Name}, &got))
	require.Len(t, got.Status.SyncedScopes, 1)
	require.Len(t, got.Status.SyncedScopes[0].Secrets, 1)
	assert.Equal(t, "KEPT", got.Status.SyncedScopes[0].Secrets[0].Name)
}

// Dropping a scope must clean up what was written there — otherwise the secret
// silently lingers in an organization nobody declares anymore.
func TestForgeActionSecret_CleansUpRemovedScope(t *testing.T) {
	fas := actionSecretCR("shared",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "platform"}},
		platformv1alpha1.ForgeActionSecretEntry{Name: "TOKEN", Value: "v"})
	fas.Finalizers = []string{forgeActionSecretFinalizer}
	now := metav1.Now()
	fas.Status = platformv1alpha1.ForgeActionSecretStatus{
		Phase:        phaseReady,
		LastSyncedAt: &now,
		SyncedScopes: []platformv1alpha1.SyncedActionScope{
			{Scope: "orgs/platform", Secrets: []platformv1alpha1.SyncedActionSecret{{Name: "TOKEN", Hash: secretHash("v")}}},
			{Scope: "orgs/games", Secrets: []platformv1alpha1.SyncedActionSecret{{Name: "TOKEN", Hash: secretHash("v")}}},
		},
	}

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(fas),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionSecret(t, r, fas.Name)

	require.Len(t, fg.Called.DeleteActionSecretCalled, 1)
	assert.Equal(t, fjAdapter.OrgScope("games"), fg.Called.DeleteActionSecretCalled[0].Scope)

	var got platformv1alpha1.ForgeActionSecret
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Name: fas.Name}, &got))
	require.Len(t, got.Status.SyncedScopes, 1)
	assert.Equal(t, "orgs/platform", got.Status.SyncedScopes[0].Scope)
}

func TestForgeActionSecret_DeletionRemovesSecretsAndFinalizer(t *testing.T) {
	fas := actionSecretCR("bots-registry",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}},
		platformv1alpha1.ForgeActionSecretEntry{Name: "TOKEN", Value: "v"})
	fas.Finalizers = []string{forgeActionSecretFinalizer}
	fas.Status.SyncedScopes = []platformv1alpha1.SyncedActionScope{{
		Scope:   "orgs/bots",
		Secrets: []platformv1alpha1.SyncedActionSecret{{Name: "TOKEN", Hash: "abc"}},
	}}

	fg := &mocks.ForgejoMock{}
	c := newOperatorFakeClient(fas)
	r := &ForgeActionSecretReconciler{Client: c, Clients: newActionSecretStore(fg)}

	require.NoError(t, c.Delete(context.Background(), fas))
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: fas.Name}})
	require.NoError(t, err)

	require.Len(t, fg.Called.DeleteActionSecretCalled, 1)
	assert.Equal(t, "TOKEN", fg.Called.DeleteActionSecretCalled[0].Name)
	assert.Equal(t, fjAdapter.OrgScope("bots"), fg.Called.DeleteActionSecretCalled[0].Scope)

	var got platformv1alpha1.ForgeActionSecret
	err = c.Get(context.Background(), types.NamespacedName{Name: fas.Name}, &got)
	assert.True(t, client.IgnoreNotFound(err) == nil && err != nil, "CR must be gone once the finalizer is removed")
}

func TestForgeActionSecret_DeletionPolicyRetainKeepsSecrets(t *testing.T) {
	fas := actionSecretCR("bots-registry",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}},
		platformv1alpha1.ForgeActionSecretEntry{Name: "TOKEN", Value: "v"})
	fas.Spec.DeletionPolicy = platformv1alpha1.DeletionPolicyRetain
	fas.Finalizers = []string{forgeActionSecretFinalizer}
	fas.Status.SyncedScopes = []platformv1alpha1.SyncedActionScope{{
		Scope:   "orgs/bots",
		Secrets: []platformv1alpha1.SyncedActionSecret{{Name: "TOKEN", Hash: "abc"}},
	}}

	fg := &mocks.ForgejoMock{}
	c := newOperatorFakeClient(fas)
	r := &ForgeActionSecretReconciler{Client: c, Clients: newActionSecretStore(fg)}

	require.NoError(t, c.Delete(context.Background(), fas))
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Name: fas.Name}})
	require.NoError(t, err)

	assert.Empty(t, fg.Called.DeleteActionSecretCalled)
}

func TestForgeActionSecret_MissingSecretKeyFails(t *testing.T) {
	k8sSecret := testSecret("registry-credentials", "password", "s3cr3t")
	fas := actionSecretCR("bots-registry",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}},
		secretRefEntry("TOKEN", "registry-credentials", "missing-key"))

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(k8sSecret, fas),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionSecret(t, r, fas.Name)

	assert.Empty(t, fg.Called.EnsureActionSecretCalled)
	var got platformv1alpha1.ForgeActionSecret
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Name: fas.Name}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "missing-key")
}

// Names collide after Forgejo's upper-casing, so "token" and "TOKEN" in one spec
// would silently overwrite each other.
func TestForgeActionSecret_RejectsDuplicateNames(t *testing.T) {
	fas := actionSecretCR("dupes",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}},
		platformv1alpha1.ForgeActionSecretEntry{Name: "token", Value: "a"},
		platformv1alpha1.ForgeActionSecretEntry{Name: "TOKEN", Value: "b"})

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(fas),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionSecret(t, r, fas.Name)

	assert.Empty(t, fg.Called.EnsureActionSecretCalled)
	var got platformv1alpha1.ForgeActionSecret
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Name: fas.Name}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "duplicate secret name")
}

func TestForgeActionSecret_RejectsDuplicateScopes(t *testing.T) {
	fas := actionSecretCR("dupe-scopes",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}, {OrganizationRef: "bots"}},
		platformv1alpha1.ForgeActionSecretEntry{Name: "TOKEN", Value: "v"})

	fg := &mocks.ForgejoMock{}
	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(fas),
		Clients: newActionSecretStore(fg),
	}
	reconcileActionSecret(t, r, fas.Name)

	assert.Empty(t, fg.Called.EnsureActionSecretCalled)
	var got platformv1alpha1.ForgeActionSecret
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Name: fas.Name}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "listed more than once")
}

// A rotated Kubernetes Secret does not bump the CR's generation, so the mapping
// is what gets the new value to Forgejo before the next resync.
func TestForgeActionSecret_SecretWatchMapsToOwners(t *testing.T) {
	referencing := actionSecretCR("uses-token",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}},
		secretRefEntry("TOKEN", "rotated", "token"))
	unrelated := actionSecretCR("inline-only",
		[]platformv1alpha1.ForgeActionScope{{OrganizationRef: "bots"}},
		platformv1alpha1.ForgeActionSecretEntry{Name: "OTHER", Value: "v"})

	r := &ForgeActionSecretReconciler{
		Client:  newOperatorFakeClient(referencing, unrelated),
		Clients: newActionSecretStore(&mocks.ForgejoMock{}),
	}

	rotated := testSecret("rotated", "token", "new")
	requests := r.secretToActionSecrets(context.Background(), rotated)
	require.Len(t, requests, 1)
	assert.Equal(t, "uses-token", requests[0].Name)

	elsewhere := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "rotated", Namespace: "other-namespace"}}
	assert.Empty(t, r.secretToActionSecrets(context.Background(), elsewhere),
		"secrets outside the operator namespace are not ours to watch")
}

func TestSummarizeScopes(t *testing.T) {
	assert.Equal(t, "", summarizeScopes(nil))
	assert.Equal(t, "orgs/bots", summarizeScopes([]string{"orgs/bots"}))
	assert.Equal(t, "orgs/a,orgs/b,orgs/c", summarizeScopes([]string{"orgs/a", "orgs/b", "orgs/c"}))
	assert.Equal(t, "orgs/a,orgs/b,orgs/c,+2 more",
		summarizeScopes([]string{"orgs/a", "orgs/b", "orgs/c", "orgs/d", "user/e"}))
}

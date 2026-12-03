package controller

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/mocks"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

func oauthTestForgejo() *forgejov1alpha1.Forgejo {
	return &forgejov1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "default"},
		Spec:       forgejov1alpha1.ForgejoSpec{URL: "https://forgejo.example.com/"},
	}
}

func oauthAppCR(name string, uris ...string) *forgejov1alpha1.OAuthApplication {
	return &forgejov1alpha1.OAuthApplication{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name},
		Spec: forgejov1alpha1.OAuthApplicationSpec{ForgejoRef: testForgejoRef(),
			RedirectURIs: uris,
		},
	}
}

func newOAuthAppReconciler(fg *mocks.ForgejoMock, objs ...client.Object) *OAuthApplicationReconciler {
	store := clients.NewStore()
	store.SetForTest(testForgejoKey, fg)
	c := newOperatorFakeClient(objs...)
	return &OAuthApplicationReconciler{
		Client:  c,
		Scheme:  c.Scheme(),
		Clients: store,
	}
}

func reconcileOAuthApp(t *testing.T, r *OAuthApplicationReconciler, name string) ctrl.Result {
	t.Helper()
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name}}
	res, err := r.Reconcile(context.Background(), req)
	require.NoError(t, err)
	// The second pass only happens when the first asked for it — which is the
	// finalizer being added. Reconciling twice unconditionally is not the same
	// thing: it costs an extra write, and doubles a backoff a test is asserting
	// on.
	if res == requeueNow {
		res, err = r.Reconcile(context.Background(), req)
		require.NoError(t, err)
	}
	return res
}

func getOAuthSecret(t *testing.T, r *OAuthApplicationReconciler, name string) *corev1.Secret {
	t.Helper()
	var secret corev1.Secret
	require.NoError(t, r.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: name}, &secret))
	return &secret
}

func TestOAuthApplication_CreatesApplicationAndSecret(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())

	res := reconcileOAuthApp(t, r, app.Name)
	assert.Equal(t, oauthAppResyncInterval, res.RequeueAfter)

	require.Len(t, fg.Called.CreateOAuthAppCalled, 1)
	created := fg.Called.CreateOAuthAppCalled[0].Spec
	assert.Equal(t, "grafana", created.Name, "spec.name defaults to metadata.name")
	assert.Equal(t, []string{"https://grafana.example.com/login/generic_oauth"}, created.RedirectURIs)
	assert.True(t, created.ConfidentialClient, "confidentialClient defaults to true")

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, phaseReady, got.Status.Phase)
	assert.Equal(t, "client-1", got.Status.ClientID)
	assert.Equal(t, "grafana-oauth", got.Status.SecretName)
	assert.NotZero(t, got.Status.ApplicationID)
	require.NotNil(t, got.Status.ClientSecretRotatedAt)

	secret := getOAuthSecret(t, r, "grafana-oauth")
	assert.Equal(t, "client-1", string(secret.Data[oauthKeyClientID]))
	assert.Equal(t, "secret-1", string(secret.Data[oauthKeyClientSecret]))
	assert.Equal(t, "https://forgejo.example.com", string(secret.Data[oauthKeyIssuer]),
		"trailing slash is trimmed off the Forgejo URL")
	assert.Equal(t, "https://forgejo.example.com/login/oauth/authorize", string(secret.Data[oauthKeyAuthorizationURL]))
	assert.Equal(t, "https://forgejo.example.com/login/oauth/access_token", string(secret.Data[oauthKeyTokenURL]))
	assert.Equal(t, "https://forgejo.example.com/login/oauth/userinfo", string(secret.Data[oauthKeyUserinfoURL]))
	assert.Equal(t, "https://forgejo.example.com/login/oauth/keys", string(secret.Data[oauthKeyJWKSURL]))
	assert.Equal(t, "https://forgejo.example.com/.well-known/openid-configuration", string(secret.Data[oauthKeyDiscoveryURL]))
	assert.Equal(t, "forgejo-controller", secret.Labels["app.kubernetes.io/managed-by"])
}

func TestOAuthApplication_SteadyStateDoesNotRotate(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())

	reconcileOAuthApp(t, r, app.Name)
	first := getOAuthSecret(t, r, "grafana-oauth")
	firstSecret := string(first.Data[oauthKeyClientSecret])

	var afterCreate forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &afterCreate))
	rotatedAt := afterCreate.Status.ClientSecretRotatedAt

	reconcileOAuthApp(t, r, app.Name)
	reconcileOAuthApp(t, r, app.Name)

	assert.Len(t, fg.Called.CreateOAuthAppCalled, 1, "the application is created once")
	assert.Empty(t, fg.Called.UpdateOAuthAppCalled, "an unchanged application must never be rewritten")

	after := getOAuthSecret(t, r, "grafana-oauth")
	assert.Equal(t, firstSecret, string(after.Data[oauthKeyClientSecret]), "client secret survives a resync")

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, rotatedAt, got.Status.ClientSecretRotatedAt, "rotation timestamp stays put")
}

func TestOAuthApplication_ReorderedRedirectURIsAreNotDrift(t *testing.T) {
	app := oauthAppCR("proxy",
		"https://a.example.com/callback",
		"https://b.example.com/callback")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)

	var stored forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &stored))
	stored.Spec.RedirectURIs = []string{"https://b.example.com/callback", "https://a.example.com/callback"}
	require.NoError(t, r.Update(context.Background(), &stored))

	reconcileOAuthApp(t, r, app.Name)
	assert.Empty(t, fg.Called.UpdateOAuthAppCalled, "redirect URI order carries no meaning")
}

func TestOAuthApplication_SpecChangeRotatesSecret(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)
	before := string(getOAuthSecret(t, r, "grafana-oauth").Data[oauthKeyClientSecret])

	var stored forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &stored))
	stored.Spec.RedirectURIs = append(stored.Spec.RedirectURIs, "https://grafana.example.com/other")
	require.NoError(t, r.Update(context.Background(), &stored))

	reconcileOAuthApp(t, r, app.Name)

	require.Len(t, fg.Called.UpdateOAuthAppCalled, 1)
	assert.Len(t, fg.Called.UpdateOAuthAppCalled[0].Spec.RedirectURIs, 2)

	after := getOAuthSecret(t, r, "grafana-oauth")
	assert.NotEqual(t, before, string(after.Data[oauthKeyClientSecret]),
		"Forgejo regenerates the client secret on every update")
	assert.Equal(t, "client-1", string(after.Data[oauthKeyClientID]), "the client ID is stable across updates")
}

func TestOAuthApplication_DeletedSecretTriggersRotation(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)

	secret := getOAuthSecret(t, r, "grafana-oauth")
	require.NoError(t, r.Delete(context.Background(), secret))

	reconcileOAuthApp(t, r, app.Name)

	require.Len(t, fg.Called.UpdateOAuthAppCalled, 1,
		"the stored secret is the only copy, so losing it forces a rotation")
	restored := getOAuthSecret(t, r, "grafana-oauth")
	assert.Equal(t, "secret-2", string(restored.Data[oauthKeyClientSecret]))
}

func TestOAuthApplication_AdoptsExistingApplicationByName(t *testing.T) {
	fg := &mocks.ForgejoMock{}
	fg.Called.OAuthApps = map[int64]mocks.OwnedOAuthApp{
		42: {App: fjAdapter.OAuthApp{
			ID:                 42,
			Name:               "oauth2-proxy",
			ClientID:           "pre-existing",
			RedirectURIs:       []string{"https://id.example.com/oauth2/callback"},
			ConfidentialClient: true,
		}},
	}
	app := oauthAppCR("oauth2-proxy", "https://id.example.com/oauth2/callback")
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())

	reconcileOAuthApp(t, r, app.Name)

	assert.Empty(t, fg.Called.CreateOAuthAppCalled, "an application of the same name is adopted, not duplicated")
	require.Len(t, fg.Called.UpdateOAuthAppCalled, 1,
		"adoption needs one rotation because Forgejo never hands the old secret out again")
	assert.Equal(t, int64(42), fg.Called.UpdateOAuthAppCalled[0].ID)

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, int64(42), got.Status.ApplicationID)
	assert.Equal(t, "pre-existing", got.Status.ClientID)
}

func TestOAuthApplication_RecreatesApplicationDeletedInForgejo(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)

	// Someone removes the application in the web UI.
	fg.Called.OAuthApps = map[int64]mocks.OwnedOAuthApp{}

	reconcileOAuthApp(t, r, app.Name)

	assert.Len(t, fg.Called.CreateOAuthAppCalled, 2, "a vanished application is recreated")
	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, "client-2", got.Status.ClientID)
	assert.Equal(t, "client-2", string(getOAuthSecret(t, r, "grafana-oauth").Data[oauthKeyClientID]))
}

func TestOAuthApplication_CustomSecretRefAndPublicClient(t *testing.T) {
	public := false
	app := oauthAppCR("cli", "http://127.0.0.1:8085/callback")
	app.Spec.Name = "Forgejo CLI"
	app.Spec.ConfidentialClient = &public
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{Name: "cli-oidc"}

	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)

	require.Len(t, fg.Called.CreateOAuthAppCalled, 1)
	assert.Equal(t, "Forgejo CLI", fg.Called.CreateOAuthAppCalled[0].Spec.Name)
	assert.False(t, fg.Called.CreateOAuthAppCalled[0].Spec.ConfidentialClient)

	secret := getOAuthSecret(t, r, "cli-oidc")
	assert.NotEmpty(t, secret.Data[oauthKeyClientSecret])
}

func TestOAuthApplication_RejectsInvalidRedirectURI(t *testing.T) {
	app := oauthAppCR("broken", "not-a-uri")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())

	res := reconcileOAuthApp(t, r, app.Name)
	assert.Equal(t, requeueBackoff(1), res.RequeueAfter)
	assert.Empty(t, fg.Called.CreateOAuthAppCalled)

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "absolute URI")
}

func TestOAuthApplication_DeleteRemovesApplicationAndSecret(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)

	var stored forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &stored))
	require.NoError(t, r.Delete(context.Background(), &stored))

	reconcileOAuthApp(t, r, app.Name)

	require.Len(t, fg.Called.DeleteOAuthAppCalled, 1, "Delete is the default policy for a credential")
	var secret corev1.Secret
	err := r.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "grafana-oauth"}, &secret)
	assert.True(t, apierrors.IsNotFound(err), "the credentials Secret goes with the application")

	var gone forgejov1alpha1.OAuthApplication
	err = r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &gone)
	assert.True(t, apierrors.IsNotFound(err), "the finalizer is released")
}

func TestOAuthApplication_RetainKeepsApplicationAndSecret(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	app.Spec.DeletionPolicy = forgejov1alpha1.DeletionPolicyRetain
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)

	var stored forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &stored))
	require.NoError(t, r.Delete(context.Background(), &stored))

	reconcileOAuthApp(t, r, app.Name)

	assert.Empty(t, fg.Called.DeleteOAuthAppCalled)
	getOAuthSecret(t, r, "grafana-oauth") // still readable: the client keeps working
}

func TestOAuthApplication_RequeuesWhenForgejoMissing(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	fg := &mocks.ForgejoMock{}
	var r *OAuthApplicationReconciler
	withoutForgejo(func() { r = newOAuthAppReconciler(fg, app) })

	res := reconcileOAuthApp(t, r, app.Name)
	assert.Equal(t, requeueBackoff(1), res.RequeueAfter)
	assert.Empty(t, fg.Called.CreateOAuthAppCalled, "no application without a known issuer URL")

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "reading Forgejo")
}

func TestOAuthAppDriftReason(t *testing.T) {
	current := fjAdapter.OAuthApp{
		Name:               "app",
		RedirectURIs:       []string{"https://a/cb", "https://b/cb"},
		ConfidentialClient: true,
	}
	same := fjAdapter.OAuthAppSpec{
		Name:               "app",
		RedirectURIs:       []string{"https://b/cb", "https://a/cb"},
		ConfidentialClient: true,
	}
	assert.Empty(t, oauthAppDriftReason(current, same))

	renamed := same
	renamed.Name = "other"
	assert.Contains(t, oauthAppDriftReason(current, renamed), "name")

	publicClient := same
	publicClient.ConfidentialClient = false
	assert.Contains(t, oauthAppDriftReason(current, publicClient), "confidentialClient")

	extraURI := same
	extraURI.RedirectURIs = []string{"https://a/cb"}
	assert.Contains(t, oauthAppDriftReason(current, extraURI), "redirect URIs")
}

func TestValidateRedirectURIs(t *testing.T) {
	out, err := validateRedirectURIs([]string{" https://a/cb ", "myapp://callback"})
	require.NoError(t, err)
	assert.Equal(t, []string{"https://a/cb", "myapp://callback"}, out,
		"surrounding whitespace is trimmed and custom schemes are allowed")

	_, err = validateRedirectURIs([]string{"https://a/cb", "https://a/cb"})
	assert.ErrorContains(t, err, "duplicate")

	_, err = validateRedirectURIs([]string{""})
	assert.ErrorContains(t, err, "empty entry")

	_, err = validateRedirectURIs(nil)
	assert.ErrorContains(t, err, "at least one URI")
}

func TestOAuthApplication_RejectsDuplicateApplicationName(t *testing.T) {
	first := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	second := oauthAppCR("grafana-copy", "https://grafana.example.com/login/generic_oauth")
	second.Spec.Name = "grafana" // same Forgejo application as the first CR

	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, first, second, oauthTestForgejo())

	reconcileOAuthApp(t, r, first.Name)
	reconcileOAuthApp(t, r, second.Name)

	// Both are refused, not just the loser of a race: which one reconciles first
	// is arbitrary, so letting either win would make the outcome depend on timing.
	assert.Empty(t, fg.Called.CreateOAuthAppCalled, "a contested name is never claimed")
	assert.Empty(t, fg.Called.UpdateOAuthAppCalled, "two CRs must never rotate each other's secret")

	for _, name := range []string{first.Name, second.Name} {
		var got forgejov1alpha1.OAuthApplication
		require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: name}, &got))
		assert.Equal(t, phaseError, got.Status.Phase, "%s", name)
		assert.Contains(t, got.Status.LastError, "already claimed", "%s", name)
	}
}

func TestOAuthApplication_RetargetedSecretRefCleansUpTheOldSecret(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)
	getOAuthSecret(t, r, "grafana-oauth")

	var stored forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &stored))
	stored.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{Name: "grafana-oidc"}
	require.NoError(t, r.Update(context.Background(), &stored))

	reconcileOAuthApp(t, r, app.Name)

	getOAuthSecret(t, r, "grafana-oidc")
	var old corev1.Secret
	err := r.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "grafana-oauth"}, &old)
	assert.True(t, apierrors.IsNotFound(err), "the previous Secret must not keep a live client secret")

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, "grafana-oidc", got.Status.SecretName)
	assert.NotEmpty(t, string(getOAuthSecret(t, r, "grafana-oidc").Data[oauthKeyClientSecret]))
}

func getOAuthSecretIn(t *testing.T, r *OAuthApplicationReconciler, ns, name string) *corev1.Secret {
	t.Helper()
	var secret corev1.Secret
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, &secret))
	return &secret
}

// Envoy Gateway's SecurityPolicy reads oidc.clientIDRef and oidc.clientSecret as
// bare SecretObjectReferences with no key field, so the keys have to be spelled
// its way: client-id and client-secret.
func TestOAuthApplication_RemapsSecretKeys(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{
		Name: "envoy-gateway-oidc",
		Keys: &forgejov1alpha1.OAuthApplicationSecretKeys{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
		},
	}

	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)

	secret := getOAuthSecret(t, r, "envoy-gateway-oidc")
	assert.Equal(t, "client-1", string(secret.Data["client-id"]))
	assert.Equal(t, "secret-1", string(secret.Data["client-secret"]))
	assert.NotContains(t, secret.Data, oauthKeyClientID, "the default key must not linger alongside")
	assert.NotContains(t, secret.Data, oauthKeyClientSecret)
	assert.Equal(t, "https://forgejo.example.com", string(secret.Data[oauthKeyIssuer]),
		"keys that were not remapped keep their default name")

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	require.NotNil(t, got.Status.SecretKeys)
	assert.Equal(t, "client-secret", got.Status.SecretKeys.ClientSecret)
}

func TestOAuthApplication_KeyRenameDoesNotRotate(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)
	original := string(getOAuthSecret(t, r, "envoy-gateway-oauth").Data[oauthKeyClientSecret])

	// Adopt the Envoy spelling on an application that is already live.
	var stored forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &stored))
	stored.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{
		Keys: &forgejov1alpha1.OAuthApplicationSecretKeys{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
		},
	}
	require.NoError(t, r.Update(context.Background(), &stored))

	reconcileOAuthApp(t, r, app.Name)

	assert.Empty(t, fg.Called.UpdateOAuthAppCalled,
		"renaming a key is a rename, not a lost secret — it must not rotate")
	secret := getOAuthSecret(t, r, "envoy-gateway-oauth")
	assert.Equal(t, original, string(secret.Data["client-secret"]), "the stored value moves to the new key")
	assert.NotContains(t, secret.Data, oauthKeyClientSecret, "and leaves no copy behind under the old one")
}

func TestOAuthApplication_WritesIntoTargetNamespace(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{
		Name:      "envoy-gateway-oidc",
		Namespace: "envoy-gateway-system",
	}

	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)

	secret := getOAuthSecretIn(t, r, "envoy-gateway-system", "envoy-gateway-oidc")
	assert.Equal(t, "secret-1", string(secret.Data[oauthKeyClientSecret]))

	var inOperatorNS corev1.Secret
	err := r.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "envoy-gateway-oidc"}, &inOperatorNS)
	assert.True(t, apierrors.IsNotFound(err), "nothing is left in the controller namespace")

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, "envoy-gateway-system", got.Status.SecretNamespace)
}

func TestOAuthApplication_RetargetedNamespaceCleansUpTheOldSecret(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)
	getOAuthSecret(t, r, "envoy-gateway-oauth")

	var stored forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &stored))
	stored.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{Namespace: "envoy-gateway-system"}
	require.NoError(t, r.Update(context.Background(), &stored))

	reconcileOAuthApp(t, r, app.Name)

	getOAuthSecretIn(t, r, "envoy-gateway-system", "envoy-gateway-oauth")
	var old corev1.Secret
	err := r.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "envoy-gateway-oauth"}, &old)
	assert.True(t, apierrors.IsNotFound(err),
		"a live client secret must not stay behind in the old namespace")
}

func TestOAuthApplication_DeleteRemovesSecretFromTargetNamespace(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{Namespace: "envoy-gateway-system"}
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())
	reconcileOAuthApp(t, r, app.Name)
	getOAuthSecretIn(t, r, "envoy-gateway-system", "envoy-gateway-oauth")

	var stored forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &stored))
	require.NoError(t, r.Delete(context.Background(), &stored))
	reconcileOAuthApp(t, r, app.Name)

	var secret corev1.Secret
	err := r.Get(context.Background(),
		types.NamespacedName{Namespace: "envoy-gateway-system", Name: "envoy-gateway-oauth"}, &secret)
	assert.True(t, apierrors.IsNotFound(err), "deletionPolicy Delete reaches into the target namespace")
}

func TestOAuthApplication_RejectsCollidingKeyMapping(t *testing.T) {
	app := oauthAppCR("broken", "https://id.example.com/oauth2/callback")
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{
		Keys: &forgejov1alpha1.OAuthApplicationSecretKeys{
			ClientID:     "shared",
			ClientSecret: "shared",
		},
	}
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())

	res := reconcileOAuthApp(t, r, app.Name)
	assert.Equal(t, requeueBackoff(1), res.RequeueAfter)
	assert.Empty(t, fg.Called.CreateOAuthAppCalled, "a mapping that would drop a value never reaches Forgejo")

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "more than one value to key")
}

func TestOAuthApplication_SecretWatchMapsAcrossNamespaces(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{
		Name:      "envoy-gateway-oidc",
		Namespace: "envoy-gateway-system",
	}
	r := newOAuthAppReconciler(&mocks.ForgejoMock{}, app, oauthTestForgejo())

	inTarget := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{
		Name: "envoy-gateway-oidc", Namespace: "envoy-gateway-system"}}
	reqs := r.secretToOAuthApplications(context.Background(), inTarget)
	require.Len(t, reqs, 1)
	assert.Equal(t, app.Name, reqs[0].Name)

	sameNameElsewhere := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{
		Name: "envoy-gateway-oidc", Namespace: testNamespace}}
	assert.Empty(t, r.secretToOAuthApplications(context.Background(), sameNameElsewhere),
		"a same-named Secret in another namespace is somebody else's")
}

func TestResolveOAuthSecretTarget_Defaults(t *testing.T) {
	target, err := resolveOAuthSecretTarget(oauthAppCR("grafana", "https://x/cb"))
	require.NoError(t, err)
	assert.Equal(t, testNamespace, target.namespace)
	assert.Equal(t, "grafana-oauth", target.name)
	assert.Equal(t, oauthKeyClientID, target.keys.clientID)
	assert.Equal(t, oauthKeyDiscoveryURL, target.keys.discoveryURL)
	assert.Equal(t, testNamespace+"/grafana-oauth", target.String())
}

func oauthUser(name, username string) *forgejov1alpha1.User {
	return &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name},
		Spec: forgejov1alpha1.UserSpec{ForgejoRef: testForgejoRef(),
			Username:       username,
			Email:          username + "@example.com",
			ServiceAccount: true,
		},
	}
}

func TestOAuthApplication_CreatesUnderReferencedOwner(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.OwnerRef = &forgejov1alpha1.OAuthApplicationOwnerRef{Name: "automation"}

	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo(), oauthUser("automation", "automation"))
	reconcileOAuthApp(t, r, app.Name)

	require.Len(t, fg.Called.CreateOAuthAppCalled, 1)
	assert.Equal(t, "automation", fg.Called.CreateOAuthAppCalled[0].Owner,
		"the application is created under the referenced account, not the controller's")

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, "automation", got.Status.Owner)
	assert.Equal(t, phaseReady, got.Status.Phase)
}

func TestOAuthApplication_OwnerChangeRecreatesUnderNewAccount(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo(), oauthUser("automation", "automation"))

	// First reconcile: owned by the controller's own account.
	reconcileOAuthApp(t, r, app.Name)
	require.Len(t, fg.Called.CreateOAuthAppCalled, 1)
	assert.Equal(t, "", fg.Called.CreateOAuthAppCalled[0].Owner)

	var stored forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &stored))
	previousID := stored.Status.ApplicationID
	previousSecret := string(getOAuthSecret(t, r, "envoy-gateway-oauth").Data[oauthKeyClientSecret])

	stored.Spec.OwnerRef = &forgejov1alpha1.OAuthApplicationOwnerRef{Name: "automation"}
	require.NoError(t, r.Update(context.Background(), &stored))
	reconcileOAuthApp(t, r, app.Name)

	// Forgejo cannot move an application, so the old one is removed under its old
	// owner and a fresh one is created under the new one.
	require.Len(t, fg.Called.DeleteOAuthAppCalled, 1)
	assert.Equal(t, "", fg.Called.DeleteOAuthAppCalled[0].Owner, "deleted as the previous owner")
	assert.Equal(t, previousID, fg.Called.DeleteOAuthAppCalled[0].ID)

	require.Len(t, fg.Called.CreateOAuthAppCalled, 2)
	assert.Equal(t, "automation", fg.Called.CreateOAuthAppCalled[1].Owner)
	assert.Empty(t, fg.Called.UpdateOAuthAppCalled, "a move is a recreate, never an update")

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, "automation", got.Status.Owner)
	assert.NotEqual(t, previousID, got.Status.ApplicationID)

	secret := getOAuthSecret(t, r, "envoy-gateway-oauth")
	assert.NotEqual(t, previousSecret, string(secret.Data[oauthKeyClientSecret]),
		"a new registration means new credentials")
	assert.Equal(t, got.Status.ClientID, string(secret.Data[oauthKeyClientID]))
}

func TestOAuthApplication_DoesNotAdoptAnotherAccountsApplication(t *testing.T) {
	fg := &mocks.ForgejoMock{}
	// Same name, owned by somebody else — Forgejo scopes the lookup per account,
	// so this must not be adopted (this is what hides the admin UI's global apps).
	fg.Called.OAuthApps = map[int64]mocks.OwnedOAuthApp{
		42: {Owner: "someone-else", App: fjAdapter.OAuthApp{
			ID: 42, Name: "envoy-gateway", ClientID: "foreign",
			RedirectURIs: []string{"https://id.example.com/oauth2/callback"},
		}},
	}
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.OwnerRef = &forgejov1alpha1.OAuthApplicationOwnerRef{Name: "automation"}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo(), oauthUser("automation", "automation"))

	reconcileOAuthApp(t, r, app.Name)

	require.Len(t, fg.Called.CreateOAuthAppCalled, 1, "a foreign application is invisible, so a new one is created")
	assert.Equal(t, "automation", fg.Called.CreateOAuthAppCalled[0].Owner)
	assert.Empty(t, fg.Called.UpdateOAuthAppCalled)

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.NotEqual(t, int64(42), got.Status.ApplicationID)
}

func TestOAuthApplication_DeletesUnderRecordedOwner(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.OwnerRef = &forgejov1alpha1.OAuthApplicationOwnerRef{Name: "automation"}
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo(), oauthUser("automation", "automation"))
	reconcileOAuthApp(t, r, app.Name)

	var stored forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &stored))
	require.NoError(t, r.Delete(context.Background(), &stored))
	reconcileOAuthApp(t, r, app.Name)

	require.Len(t, fg.Called.DeleteOAuthAppCalled, 1)
	assert.Equal(t, "automation", fg.Called.DeleteOAuthAppCalled[0].Owner,
		"deletion must act as the owner, or Forgejo answers 404")
}

func TestOAuthApplication_RejectsMissingOwnerUser(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.OwnerRef = &forgejov1alpha1.OAuthApplicationOwnerRef{Name: "ghost"}
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())

	res := reconcileOAuthApp(t, r, app.Name)
	assert.Equal(t, requeueBackoff(1), res.RequeueAfter)
	assert.Empty(t, fg.Called.CreateOAuthAppCalled)

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: app.Name}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "does not exist")
}

// An application that leaves spec.forgejoRef out and relies on a Forgejo marked
// spec.default has to reconcile like every other kind does.
//
// It did not: the endpoint lookup took the spec reference rather than the
// binding, and a nil reference becomes the zero key — so it failed with
// `Forgejo "" not found` while status.forgejoRef beside it held the right
// answer, which points the reader away from the cause.
func TestOAuthApplication_UsesTheDefaultInstanceWhenNoRefIsGiven(t *testing.T) {
	instance := &forgejov1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "default"},
		Spec: forgejov1alpha1.ForgejoSpec{
			URL:     "https://forgejo.example.com",
			Default: true,
		},
	}
	app := &forgejov1alpha1.OAuthApplication{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "grafana"},
		Spec: forgejov1alpha1.OAuthApplicationSpec{
			// No forgejoRef: the documented, recommended shape.
			RedirectURIs: []string{"https://grafana.example.com/login/generic_oauth"},
		},
	}
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, instance)

	reconcileOAuthApp(t, r, "grafana")

	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(),
		types.NamespacedName{Namespace: testNamespace, Name: "grafana"}, &got))
	assert.Equal(t, phaseReady, got.Status.Phase, "lastError: %s", got.Status.LastError)
	require.NotNil(t, got.Status.ForgejoRef)
	assert.Equal(t, "default", got.Status.ForgejoRef.Name)

	secret := getOAuthSecret(t, r, "grafana-oauth")
	assert.Equal(t, "https://forgejo.example.com", string(secret.Data["issuer"]),
		"the endpoints come off the instance the binding resolved to")
}

// The six OIDC values are followed by a browser, so they come from the
// browser-facing address — which is not the address the controller's own API
// traffic takes when the instance is reached in-cluster.
func TestOAuthApplication_EndpointsComeFromThePublicURL(t *testing.T) {
	instance := &forgejov1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "default"},
		Spec: forgejov1alpha1.ForgejoSpec{
			URL:       "http://forgejo-http.forgejo.svc.cluster.local:3000",
			PublicURL: "https://forgejo.example.com/",
		},
	}
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, instance)

	reconcileOAuthApp(t, r, "grafana")

	secret := getOAuthSecret(t, r, "grafana-oauth")
	assert.Equal(t, "https://forgejo.example.com", string(secret.Data["issuer"]),
		"the trailing slash is trimmed, and the Service address is nowhere in it")
	assert.Equal(t, "https://forgejo.example.com/login/oauth/authorize", string(secret.Data["authorizationURL"]))
	assert.Equal(t, "https://forgejo.example.com/.well-known/openid-configuration", string(secret.Data["discoveryURL"]))
	for _, key := range []string{"issuer", "authorizationURL", "tokenURL", "userinfoURL", "jwksURL", "discoveryURL"} {
		assert.NotContains(t, string(secret.Data[key]), "svc.cluster.local", "key %s", key)
	}
}

// Unset means the two addresses are the same, which is the ordinary case and
// what every existing manifest relies on.
func TestOAuthApplication_EndpointsFallBackToTheAPIURL(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo())

	reconcileOAuthApp(t, r, "grafana")

	secret := getOAuthSecret(t, r, "grafana-oauth")
	assert.Equal(t, "https://forgejo.example.com", string(secret.Data["issuer"]))
}

// foreignSecret is a Secret the application under test did not write.
func foreignSecret(ns, name string, labels map[string]string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Labels: labels},
		Data:       map[string][]byte{"tls.key": []byte("do not touch")},
	}
}

// assertSecretUntouched fails unless the Secret still holds exactly what
// foreignSecret put there.
func assertSecretUntouched(t *testing.T, r *OAuthApplicationReconciler, ns, name string) {
	t.Helper()
	secret := getOAuthSecretIn(t, r, ns, name)
	assert.Equal(t, map[string][]byte{"tls.key": []byte("do not touch")}, secret.Data)
}

// assertRefusedForeignSecret checks the application went to Error over the
// target, and that Forgejo was not asked for anything: a refused target must
// not cost a client secret rotation.
func assertRefusedForeignSecret(t *testing.T, r *OAuthApplicationReconciler, fg *mocks.ForgejoMock, name string) {
	t.Helper()
	var got forgejov1alpha1.OAuthApplication
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: testNamespace, Name: name}, &got))
	assert.Equal(t, phaseError, got.Status.Phase)
	assert.Contains(t, got.Status.LastError, "was not written for this OAuthApplication")
	assert.Empty(t, fg.Called.CreateOAuthAppCalled)
	assert.Empty(t, fg.Called.UpdateOAuthAppCalled)
}

// spec.secretRef.namespace may name any namespace, and the controller writes
// there with its own rights. A Secret it finds there that it did not write for
// this application is not its to overwrite.
func TestOAuthApplication_RefusesToOverwriteAForeignSecret(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{Name: "ingress-tls", Namespace: "kube-system"}

	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo(), foreignSecret("kube-system", "ingress-tls", nil))
	reconcileOAuthApp(t, r, app.Name)

	assertRefusedForeignSecret(t, r, fg, app.Name)
	assertSecretUntouched(t, r, "kube-system", "ingress-tls")
}

// The managed-by label is on every Secret the controller writes — a User's
// token as much as an application's credentials — so it proves nothing about
// which resource the Secret belongs to.
func TestOAuthApplication_RefusesAnotherResourcesManagedSecret(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{Name: "automation-forgejo-token", Namespace: "platform"}

	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo(), foreignSecret("platform", "automation-forgejo-token",
		map[string]string{labelManagedBy: "forgejo-controller"}))
	reconcileOAuthApp(t, r, app.Name)

	assertRefusedForeignSecret(t, r, fg, app.Name)
	assertSecretUntouched(t, r, "platform", "automation-forgejo-token")
}

// An application of the same name in another namespace is another
// application, and its Secret is not this one's.
func TestOAuthApplication_RefusesTheSecretOfASameNamedApplicationElsewhere(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{Name: "envoy-gateway-oidc", Namespace: "envoy-gateway-system"}

	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo(), foreignSecret("envoy-gateway-system", "envoy-gateway-oidc",
		map[string]string{
			labelManagedBy:         "forgejo-controller",
			labelOAuthApp:          "envoy-gateway",
			labelOAuthAppNamespace: "platform",
		}))
	reconcileOAuthApp(t, r, app.Name)

	assertRefusedForeignSecret(t, r, fg, app.Name)
	assertSecretUntouched(t, r, "envoy-gateway-system", "envoy-gateway-oidc")
}

// Secrets written before the namespace label existed carry only the
// application's name. The application's own status vouches for them, and the
// next write adds the label.
func TestOAuthApplication_AdoptsItsOwnSecretFromBeforeTheNamespaceLabel(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{Name: "envoy-gateway-oidc", Namespace: "envoy-gateway-system"}
	app.Status.SecretName = "envoy-gateway-oidc"
	app.Status.SecretNamespace = "envoy-gateway-system"

	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo(), foreignSecret("envoy-gateway-system", "envoy-gateway-oidc",
		map[string]string{labelManagedBy: "forgejo-controller", labelOAuthApp: "envoy-gateway"}))
	reconcileOAuthApp(t, r, app.Name)

	secret := getOAuthSecretIn(t, r, "envoy-gateway-system", "envoy-gateway-oidc")
	assert.Equal(t, "secret-1", string(secret.Data[oauthKeyClientSecret]))
	assert.Equal(t, testNamespace, secret.Labels[labelOAuthAppNamespace])
}

// Without that record a name label is only a claim, and anyone can make a
// Secret carry it — or name their application after someone else's.
func TestOAuthApplication_RefusesALegacyLabelledSecretItDidNotRecord(t *testing.T) {
	app := oauthAppCR("envoy-gateway", "https://id.example.com/oauth2/callback")
	app.Spec.SecretRef = &forgejov1alpha1.OAuthApplicationSecretRef{Name: "envoy-gateway-oidc", Namespace: "envoy-gateway-system"}

	fg := &mocks.ForgejoMock{}
	r := newOAuthAppReconciler(fg, app, oauthTestForgejo(), foreignSecret("envoy-gateway-system", "envoy-gateway-oidc",
		map[string]string{labelManagedBy: "forgejo-controller", labelOAuthApp: "envoy-gateway"}))
	reconcileOAuthApp(t, r, app.Name)

	assertRefusedForeignSecret(t, r, fg, app.Name)
	assertSecretUntouched(t, r, "envoy-gateway-system", "envoy-gateway-oidc")
}

// Deleting goes by the same rule as writing: a status pointing at a Secret
// the application did not write does not let it remove that Secret.
func TestOAuthApplication_DeletionLeavesAForeignSecret(t *testing.T) {
	app := oauthAppCR("grafana", "https://grafana.example.com/login/generic_oauth")
	r := newOAuthAppReconciler(&mocks.ForgejoMock{}, app, oauthTestForgejo(),
		foreignSecret("kube-system", "ingress-tls", map[string]string{labelManagedBy: "forgejo-controller"}))

	r.deleteCredentialsSecret(context.Background(), app, "kube-system", "ingress-tls")

	assertSecretUntouched(t, r, "kube-system", "ingress-tls")
}

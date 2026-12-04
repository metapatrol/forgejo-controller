package cmd

import (
	"testing"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// envoyApp is the shape the Envoy Gateway integration needs: credentials in the
// consumer's namespace, under the key names Envoy insists on.
func envoyApp() *forgejov1alpha1.OAuthApplication {
	return &forgejov1alpha1.OAuthApplication{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "envoy-gateway"},
		Spec: forgejov1alpha1.OAuthApplicationSpec{
			RedirectURIs: []string{"https://id.example.com/oauth2/callback"},
			SecretRef: &forgejov1alpha1.OAuthApplicationSecretRef{
				Name:      "envoy-gateway-oidc",
				Namespace: "envoy-gateway-system",
				Keys: &forgejov1alpha1.OAuthApplicationSecretKeys{
					ClientID:     "client-id",
					ClientSecret: "client-secret",
				},
			},
		},
		Status: forgejov1alpha1.OAuthApplicationStatus{
			Phase:           "Ready",
			Owner:           "automation",
			ClientID:        "8f0c-client",
			SecretName:      "envoy-gateway-oidc",
			SecretNamespace: "envoy-gateway-system",
			SecretKeys: &forgejov1alpha1.ObservedOAuthSecretKeys{
				ClientID:     "client-id",
				ClientSecret: "client-secret",
			},
		},
	}
}

func envoySecret() *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "envoy-gateway-oidc",
			Namespace: "envoy-gateway-system",
			Labels:    map[string]string{managedByLabel: managedByValue},
		},
		Data: map[string][]byte{
			"client-id":        []byte("8f0c-client"),
			"client-secret":    []byte("s3cr3t-value"),
			"issuer":           []byte("https://forgejo.example.com"),
			"authorizationURL": []byte("https://forgejo.example.com/login/oauth/authorize"),
			"tokenURL":         []byte("https://forgejo.example.com/login/oauth/access_token"),
		},
	}
}

func TestResolveSecretTargetAppliesTheControllersDefaults(t *testing.T) {
	bare := &forgejov1alpha1.OAuthApplication{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "grafana"}}
	ns, name, keys := resolveSecretTarget(bare, testNamespace)
	assert.Equal(t, testNamespace, ns)
	assert.Equal(t, "grafana-oauth", name)
	assert.Equal(t, "clientID", keys["clientID"])
	assert.Equal(t, "discoveryURL", keys["discoveryURL"])

	ns, name, keys = resolveSecretTarget(envoyApp(), testNamespace)
	assert.Equal(t, "envoy-gateway-system", ns)
	assert.Equal(t, "envoy-gateway-oidc", name)
	assert.Equal(t, "client-id", keys["clientID"])
	assert.Equal(t, "client-secret", keys["clientSecret"])
	assert.Equal(t, "issuer", keys["issuer"], "keys left unmapped keep their defaults")
}

// A key rename only takes effect on the next reconcile, so until then the
// Secret still holds the old names — status is what actually got written.
func TestResolveSecretTargetPrefersTheKeysTheOperatorRecorded(t *testing.T) {
	app := envoyApp()
	app.Spec.SecretRef.Keys.ClientID = "renamed-id"

	_, _, keys := resolveSecretTarget(app, testNamespace)
	assert.Equal(t, "client-id", keys["clientID"],
		"status.secretKeys reflects the Secret as it exists right now")
}

func TestOIDCRedactsTheClientSecretByDefault(t *testing.T) {
	o, _ := newTestOptions(envoyApp(), envoySecret())

	out, _, err := run(t, newOIDCCommand(o), "envoy-gateway")
	require.NoError(t, err)

	assert.Contains(t, out, "8f0c-client")
	assert.Contains(t, out, "https://forgejo.example.com/login/oauth/authorize")
	assert.Contains(t, out, "<redacted — pass --show-secret>")
	assert.NotContains(t, out, "s3cr3t-value")
}

func TestOIDCShowSecretPrintsTheValue(t *testing.T) {
	o, _ := newTestOptions(envoyApp(), envoySecret())

	out, _, err := run(t, newOIDCCommand(o), "envoy-gateway", "--show-secret")
	require.NoError(t, err)
	assert.Contains(t, out, "s3cr3t-value")
}

func TestOIDCEnvOutputQuotesValuesAndOmitsTheSecret(t *testing.T) {
	o, _ := newTestOptions(envoyApp(), envoySecret())

	out, _, err := run(t, newOIDCCommand(o), "envoy-gateway", "-o", "env")
	require.NoError(t, err)

	assert.Contains(t, out, "OIDC_CLIENT_ID='8f0c-client'")
	assert.Contains(t, out, "# OIDC_CLIENT_SECRET omitted — pass --show-secret")
	assert.NotContains(t, out, "s3cr3t-value")
}

func TestOIDCSecurityPolicyReferencesTheSecretAndKeepsQuiet(t *testing.T) {
	o, _ := newTestOptions(envoyApp(), envoySecret())

	out, errOut, err := run(t, newOIDCCommand(o), "envoy-gateway", "-o", "securitypolicy")
	require.NoError(t, err)

	assert.Contains(t, out, "kind: SecurityPolicy")
	assert.Contains(t, out, "namespace: envoy-gateway-system")
	assert.Contains(t, out, "clientIDRef:\n      name: envoy-gateway-oidc")
	assert.Contains(t, out, "redirectURL: https://id.example.com/oauth2/callback")
	assert.Empty(t, errOut, "keys already match what Envoy Gateway reads")
}

// Envoy Gateway reads the credentials from fixed key names with no override, so
// a mismatch is a policy that silently never authenticates. Say so.
func TestOIDCSecurityPolicyWarnsWhenKeysDoNotMatchEnvoy(t *testing.T) {
	app := envoyApp()
	app.Spec.SecretRef.Keys = nil
	app.Status.SecretKeys = &forgejov1alpha1.ObservedOAuthSecretKeys{
		ClientID: "clientID", ClientSecret: "clientSecret",
	}
	secret := envoySecret()
	secret.Data["clientID"] = secret.Data["client-id"]
	secret.Data["clientSecret"] = secret.Data["client-secret"]

	o, _ := newTestOptions(app, secret)
	_, errOut, err := run(t, newOIDCCommand(o), "envoy-gateway", "-o", "securitypolicy")
	require.NoError(t, err)

	assert.Contains(t, errOut, `Envoy Gateway reads the client ID from key "client-id"`)
	assert.Contains(t, errOut, `spec.secretRef.keys.clientSecret`)
}

func TestOIDCExplainsAMissingSecretInsteadOfAnAPIError(t *testing.T) {
	o, _ := newTestOptions(envoyApp())

	_, _, err := run(t, newOIDCCommand(o), "envoy-gateway")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "envoy-gateway-system/envoy-gateway-oidc does not exist yet")
	assert.Contains(t, err.Error(), "Ready", "the application's phase says why")
}

func TestOIDCReportsAnUnknownApplication(t *testing.T) {
	o, _ := newTestOptions()

	_, _, err := run(t, newOIDCCommand(o), "nope")
	assert.EqualError(t, err, "OAuthApplication/nope not found in namespace forge-system")
}

func TestOIDCJSONOmitsTheSecretUnlessAsked(t *testing.T) {
	o, _ := newTestOptions(envoyApp(), envoySecret())

	out, _, err := run(t, newOIDCCommand(o), "envoy-gateway", "-o", "json")
	require.NoError(t, err)
	assert.NotContains(t, out, "s3cr3t-value")
	assert.Contains(t, out, `"clientID": "8f0c-client"`)

	out, _, err = run(t, newOIDCCommand(o), "envoy-gateway", "-o", "json", "--show-secret")
	require.NoError(t, err)
	assert.Contains(t, out, `"clientSecret": "s3cr3t-value"`)
}

package cmd

import (
	"testing"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

func toUnstructured(t *testing.T, obj runtime.Object) map[string]any {
	t.Helper()
	u, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	require.NoError(t, err)
	return u
}

// The CRDs spell Secret references three ways — a bare name, a name/key object
// and the secretName/secretNamespace pair written into status — so one walk has
// to recognise all of them or describe would quietly miss references.
func TestCollectSecretRefsFindsEveryShape(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "automation"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username:    "automation",
			Credentials: &platformv1alpha1.CredentialsSecretSpec{SecretRef: "automation-credentials"},
			ForgejoToken: &platformv1alpha1.ForgejoTokenSpec{
				SecretRef: &platformv1alpha1.ForgejoTokenSecretRef{Name: "automation-pat", Key: "token"},
			},
			SSH: &platformv1alpha1.SSHKeyGenSpec{
				AutoGenerate:        true,
				PrivateKeySecretRef: platformv1alpha1.SSHPrivateKeySecretRef{Name: "automation-ssh"},
			},
		},
	}

	refs := collectSecretRefs(toUnstructured(t, user), testNamespace)
	got := map[string]secretReference{}
	for _, r := range refs {
		got[r.Name] = r
	}

	require.Len(t, refs, 3)
	assert.Equal(t, secretReference{Namespace: testNamespace, Name: "automation-credentials"}, got["automation-credentials"])
	assert.Equal(t, secretReference{Namespace: testNamespace, Name: "automation-pat", Key: "token"}, got["automation-pat"])
	assert.Equal(t, secretReference{Namespace: testNamespace, Name: "automation-ssh"}, got["automation-ssh"])
}

func TestCollectSecretRefsHonoursAnExplicitNamespace(t *testing.T) {
	refs := collectSecretRefs(toUnstructured(t, envoyApp()), testNamespace)
	require.Len(t, refs, 1, "spec.secretRef and status.secretName name the same Secret")
	assert.Equal(t, secretReference{Namespace: "envoy-gateway-system", Name: "envoy-gateway-oidc"}, refs[0])
}

func TestDescribeShowsConditionsSecretKeysAndRelatives(t *testing.T) {
	app := envoyApp()
	app.Spec.OwnerRef = &platformv1alpha1.OAuthApplicationOwnerRef{Name: "automation"}
	app.Status.Conditions = []metav1.Condition{{
		Type: "Synced", Status: metav1.ConditionTrue, Reason: "Synced",
		Message: "application in sync", LastTransitionTime: metav1.Now(),
	}}
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "automation"},
		Spec:       platformv1alpha1.PlatformUserSpec{Username: "automation", ServiceAccount: true},
		Status:     platformv1alpha1.PlatformUserStatus{Phase: "Ready"},
	}

	o, _ := newTestOptions(app, user, envoySecret())
	out, _, err := run(t, newDescribeCommand(o), "forgeoauthapplication/envoy-gateway")
	require.NoError(t, err)

	assert.Contains(t, out, "Kind:     ForgeOAuthApplication")
	assert.Contains(t, out, "Phase:    Ready")
	assert.Contains(t, out, "redirectURIs:")
	assert.Contains(t, out, "Synced")

	// Key names, never values.
	assert.Contains(t, out, "envoy-gateway-system/envoy-gateway-oidc")
	assert.Contains(t, out, "client-id, client-secret")
	assert.NotContains(t, out, "s3cr3t-value")

	assert.Contains(t, out, "belongs to")
	assert.Contains(t, out, "PlatformUser/automation")
}

func TestDescribeFlagsAMissingSecret(t *testing.T) {
	o, _ := newTestOptions(envoyApp())

	out, _, err := run(t, newDescribeCommand(o), "oauthapp", "envoy-gateway")
	require.NoError(t, err)
	assert.Contains(t, out, "MISSING")
}

func TestDescribeReportsAnUnknownResource(t *testing.T) {
	o, _ := newTestOptions()

	_, _, err := run(t, newDescribeCommand(o), "orgs/nope")
	assert.ErrorContains(t, err, "ForgeOrganization/nope not found")
}

func TestDescribeSecretRefsNeverReadsValues(t *testing.T) {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "automation-pat", Namespace: testNamespace},
		Data:       map[string][]byte{"token": []byte("never-print-me")},
	}
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "automation"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: "automation",
			ForgejoToken: &platformv1alpha1.ForgejoTokenSpec{
				SecretRef: &platformv1alpha1.ForgejoTokenSecretRef{Name: "automation-pat", Key: "token"},
			},
		},
	}

	o, _ := newTestOptions(user, secret)
	out, _, err := run(t, newDescribeCommand(o), "platformuser/automation")
	require.NoError(t, err)

	assert.Contains(t, out, "platform-system/automation-pat")
	assert.Contains(t, out, "token")
	assert.NotContains(t, out, "never-print-me")
	assert.Contains(t, out, "this plugin never prints Secret values")
}

// PlatformUser records its generated Secrets as forgejoTokenSecretName and
// woodpeckerTokenSecretName, so the walk has to recognise the suffix, not just
// the exact field name.
func TestCollectSecretRefsPicksUpGeneratedSecretNames(t *testing.T) {
	user := &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "automation"},
		Spec:       platformv1alpha1.PlatformUserSpec{Username: "automation"},
		Status: platformv1alpha1.PlatformUserStatus{
			ForgejoTokenSecretName:    "automation-forgejo-token",
			WoodpeckerTokenSecretName: "automation-woodpecker-token",
		},
	}

	refs := collectSecretRefs(toUnstructured(t, user), testNamespace)
	names := []string{}
	for _, r := range refs {
		names = append(names, r.Name)
	}
	assert.ElementsMatch(t, []string{"automation-forgejo-token", "automation-woodpecker-token"}, names)
}

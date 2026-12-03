package cmd

import (
	"context"
	"strings"
	"testing"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func secretExists(t *testing.T, o *options, namespace, name string) bool {
	t.Helper()
	c, err := o.clientFn()
	require.NoError(t, err)
	err = c.Get(context.Background(), types.NamespacedName{Namespace: namespace, Name: name}, &corev1.Secret{})
	if apierrors.IsNotFound(err) {
		return false
	}
	require.NoError(t, err)
	return true
}

func TestRotateOAuthDeletesTheCredentialsSecret(t *testing.T) {
	o, _ := newTestOptions(envoyApp(), envoySecret())

	out, _, err := run(t, newRotateCommand(o), "oauth", "envoy-gateway", "--yes")
	require.NoError(t, err)

	assert.Contains(t, out, "the current one stops working immediately")
	assert.Contains(t, out, "Deleted Secret envoy-gateway-system/envoy-gateway-oidc")
	assert.False(t, secretExists(t, o, "envoy-gateway-system", "envoy-gateway-oidc"))
}

func TestRotateAbortsWhenTheAnswerIsNo(t *testing.T) {
	o, _ := newTestOptions(envoyApp(), envoySecret())

	cmd := newRotateCommand(o)
	cmd.SetIn(strings.NewReader("n\n"))
	out, _, err := run(t, cmd, "oauth", "envoy-gateway")
	require.NoError(t, err)

	assert.Contains(t, out, "Rotate now? [y/N]:")
	assert.Contains(t, out, "Aborted; nothing was deleted.")
	assert.True(t, secretExists(t, o, "envoy-gateway-system", "envoy-gateway-oidc"))
}

func TestRotateProceedsWhenConfirmed(t *testing.T) {
	o, _ := newTestOptions(envoyApp(), envoySecret())

	cmd := newRotateCommand(o)
	cmd.SetIn(strings.NewReader("y\n"))
	_, _, err := run(t, cmd, "oauth", "envoy-gateway")
	require.NoError(t, err)

	assert.False(t, secretExists(t, o, "envoy-gateway-system", "envoy-gateway-oidc"))
}

// A typo must not be able to destroy a Secret somebody wrote by hand, so the
// controller's own label is the licence to delete.
func TestRotateRefusesASecretTheOperatorDoesNotOwn(t *testing.T) {
	secret := envoySecret()
	secret.Labels = nil

	o, _ := newTestOptions(envoyApp(), secret)
	_, _, err := run(t, newRotateCommand(o), "oauth", "envoy-gateway", "--yes")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "not controller-managed")
	assert.True(t, secretExists(t, o, "envoy-gateway-system", "envoy-gateway-oidc"))
}

func TestRotateExplainsAnAlreadyMissingSecret(t *testing.T) {
	o, _ := newTestOptions(envoyApp())

	_, _, err := run(t, newRotateCommand(o), "oauth", "envoy-gateway", "--yes")
	assert.ErrorContains(t, err, "no Secret envoy-gateway-system/envoy-gateway-oidc to rotate")
}

func TestRotateForgejoTokenNeedsATokenToRotate(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "jdoe"},
		Spec:       forgejov1alpha1.UserSpec{Username: "jdoe"},
	}

	o, _ := newTestOptions(user)
	_, _, err := run(t, newRotateCommand(o), "forgejo-token", "jdoe", "--yes")
	assert.ErrorContains(t, err, "spec.forgejoToken is unset")
}

func TestRotateForgejoTokenUsesTheOperatorsNamingConvention(t *testing.T) {
	user := &forgejov1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "automation"},
		Spec: forgejov1alpha1.UserSpec{
			Username:       "automation",
			ServiceAccount: true,
			ForgejoToken:   &forgejov1alpha1.ForgejoTokenSpec{},
		},
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "automation-forgejo-token",
			Namespace: testNamespace,
			Labels:    map[string]string{managedByLabel: managedByValue},
		},
		Data: map[string][]byte{"token": []byte("pat")},
	}

	o, _ := newTestOptions(user, secret)
	out, _, err := run(t, newRotateCommand(o), "forgejo-token", "automation", "--yes")
	require.NoError(t, err)

	assert.Contains(t, out, "Deleted Secret forge-system/automation-forgejo-token")
	assert.False(t, secretExists(t, o, testNamespace, "automation-forgejo-token"))
}

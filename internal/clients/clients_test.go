package clients

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
)

func credentialsSecret(data map[string][]byte) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: "forgejo", Name: "creds"},
		Data:       data,
	}
}

func fakeClientWith(objs ...*corev1.Secret) client.Client {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = forgejov1alpha1.AddToScheme(scheme)
	b := fake.NewClientBuilder().WithScheme(scheme)
	for _, o := range objs {
		b = b.WithObjects(o)
	}
	return b.Build()
}

// The point of the change: a Secret that stores the two halves under its own
// names is read under those names. Before this, the reader looked for
// "username" and "password" whatever the manifest said.
func TestResolveCredentialsHonoursTheDeclaredKeys(t *testing.T) {
	c := fakeClientWith(credentialsSecret(map[string][]byte{
		"admin-user": []byte("forgejo-controller"),
		"admin-pass": []byte("s3cret"),
	}))

	got, err := resolveCredentials(context.Background(), c, "forgejo",
		forgejov1alpha1.CredentialsSecretRef{Name: "creds", UsernameKey: "admin-user", PasswordKey: "admin-pass"})
	require.NoError(t, err)
	assert.Equal(t, "forgejo-controller", got.username)
	assert.Equal(t, "s3cret", got.password)
}

// An object stored before the keys existed carries empty strings. The schema
// default reaches what the API server serves; this covers the other path.
func TestResolveCredentialsFallsBackToTheDefaultKeys(t *testing.T) {
	c := fakeClientWith(credentialsSecret(map[string][]byte{
		"username": []byte("jdoe"),
		"password": []byte("hunter2"),
	}))

	got, err := resolveCredentials(context.Background(), c, "forgejo",
		forgejov1alpha1.CredentialsSecretRef{Name: "creds"})
	require.NoError(t, err)
	assert.Equal(t, "jdoe", got.username)
	assert.Equal(t, "hunter2", got.password)
}

// The error names the key that was actually asked for. Naming a hardcoded one
// instead is what sent the last person looking at a manifest that was right.
func TestResolveCredentialsNamesTheKeyItLookedFor(t *testing.T) {
	c := fakeClientWith(credentialsSecret(map[string][]byte{"admin-user": []byte("x")}))

	_, err := resolveCredentials(context.Background(), c, "forgejo",
		forgejov1alpha1.CredentialsSecretRef{Name: "creds", UsernameKey: "admin-user", PasswordKey: "admin-pass"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"admin-pass"`)
	assert.NotContains(t, err.Error(), `"password"`)
}

func TestResolveCredentialsReportsAMissingSecret(t *testing.T) {
	_, err := resolveCredentials(context.Background(), fakeClientWith(), "forgejo",
		forgejov1alpha1.CredentialsSecretRef{Name: "creds"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "forgejo/creds")
}

// The old field name still applies, and now means what it looked like it meant.
// Dropping it outright is refused by the API server rather than pruned — both
// kubectl and Flux's server-side apply reject an undeclared field — so every
// manifest written against the SecretKeySelector shape would stop applying.
func TestResolveCredentialsAcceptsTheOldKeyField(t *testing.T) {
	c := fakeClientWith(credentialsSecret(map[string][]byte{
		"username":   []byte("jdoe"),
		"admin-pass": []byte("hunter2"),
	}))

	got, err := resolveCredentials(context.Background(), c, "forgejo",
		forgejov1alpha1.CredentialsSecretRef{Name: "creds", Key: "admin-pass"})
	require.NoError(t, err)
	assert.Equal(t, "hunter2", got.password)
}

// A manifest carrying both is not ambiguous: the field that is not deprecated
// decides.
func TestResolveCredentialsPrefersPasswordKeyOverKey(t *testing.T) {
	c := fakeClientWith(credentialsSecret(map[string][]byte{
		"username": []byte("jdoe"),
		"right":    []byte("correct"),
		"wrong":    []byte("stale"),
	}))

	got, err := resolveCredentials(context.Background(), c, "forgejo",
		forgejov1alpha1.CredentialsSecretRef{Name: "creds", PasswordKey: "right", Key: "wrong"})
	require.NoError(t, err)
	assert.Equal(t, "correct", got.password)
}

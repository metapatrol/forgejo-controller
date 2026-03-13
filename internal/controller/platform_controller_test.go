package controller

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
)

// newPlatformWithSecrets returns a Platform CR referencing the given secret names.
func newPlatformWithSecrets(forgejoSecret, woodpeckerSecret, mattermostSecret string) *platformv1alpha1.Platform {
	return &platformv1alpha1.Platform{
		ObjectMeta: metav1.ObjectMeta{Name: "default"},
		Spec: platformv1alpha1.PlatformSpec{
			Forgejo: platformv1alpha1.ForgejoConfig{
				URL: "https://forgejo.example.com",
				TokenSecretRef: corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: forgejoSecret},
					Key:                  "token",
				},
			},
			Woodpecker: platformv1alpha1.WoodpeckerConfig{
				URL: "https://woodpecker.example.com",
				TokenSecretRef: corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: woodpeckerSecret},
					Key:                  "token",
				},
			},
			Mattermost: platformv1alpha1.MattermostConfig{
				URL: "https://mattermost.example.com",
				TokenSecretRef: corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: mattermostSecret},
					Key:                  "token",
				},
			},
		},
	}
}

// newPlatformReconciler creates a PlatformReconciler backed by a fake client
// pre-populated with the provided objects.
func newPlatformReconciler(objs ...client.Object) *PlatformReconciler {
	// newFakeClient is defined in forgeorganization_controller_test.go (same package).
	fakeC := newFakeClient(objs...)
	return &PlatformReconciler{
		Client: fakeC,
		Scheme: fakeC.Scheme(),
	}
}

// TestFindPlatformsForSecret_Match verifies that a secret referenced by a Platform
// triggers a reconcile request for that Platform.
func TestFindPlatformsForSecret_Match(t *testing.T) {
	platform := newPlatformWithSecrets("forgejo-token", "woodpecker-token", "mattermost-token")
	r := newPlatformReconciler(platform)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "forgejo-token",
			Namespace: testOperatorNamespace,
		},
	}

	requests := r.findPlatformsForSecret(context.Background(), secret)

	assert.Len(t, requests, 1)
	assert.Equal(t, "default", requests[0].Name)
}

// TestFindPlatformsForSecret_NoMatch verifies that an unreferenced secret
// does not produce any reconcile requests.
func TestFindPlatformsForSecret_NoMatch(t *testing.T) {
	platform := newPlatformWithSecrets("forgejo-token", "woodpecker-token", "mattermost-token")
	r := newPlatformReconciler(platform)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "unrelated-secret",
			Namespace: testOperatorNamespace,
		},
	}

	requests := r.findPlatformsForSecret(context.Background(), secret)

	assert.Empty(t, requests)
}

// TestFindPlatformsForSecret_WrongNamespace verifies that secrets from namespaces
// other than the operator namespace are ignored, even when the name matches.
func TestFindPlatformsForSecret_WrongNamespace(t *testing.T) {
	platform := newPlatformWithSecrets("forgejo-token", "woodpecker-token", "mattermost-token")
	r := newPlatformReconciler(platform)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "forgejo-token",
			Namespace: "some-other-namespace",
		},
	}

	requests := r.findPlatformsForSecret(context.Background(), secret)

	assert.Empty(t, requests)
}

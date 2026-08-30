package controller

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
)

// newForgejoWithSecrets returns a Forgejo CR referencing the given secret names.
func newForgejoWithSecrets(forgejoSecret string) *forgev1alpha1.Forgejo {
	return &forgev1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Name: "default"},
		Spec: forgev1alpha1.ForgejoSpec{
			Forgejo: forgev1alpha1.ForgejoConfig{
				URL: "https://instance.example.com",
				TokenSecretRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: forgejoSecret},
					Key:                  "token",
				},
			},
		},
	}
}

// newForgejoReconciler creates a ForgejoReconciler backed by a fake client
// pre-populated with the provided objects.
func newForgejoReconciler(objs ...client.Object) *ForgejoReconciler {
	// newFakeClient is defined in organization_controller_test.go (same package).
	fakeC := newFakeClient(objs...)
	return &ForgejoReconciler{
		Client: fakeC,
		Scheme: fakeC.Scheme(),
	}
}

// TestFindForgejosForSecret_Match verifies that a secret referenced by a Forgejo
// triggers a reconcile request for that Forgejo.
func TestFindForgejosForSecret_Match(t *testing.T) {
	instance := newForgejoWithSecrets("instance-token")
	r := newForgejoReconciler(instance)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "instance-token",
			Namespace: testOperatorNamespace,
		},
	}

	requests := r.findForgejosForSecret(context.Background(), secret)

	assert.Len(t, requests, 1)
	assert.Equal(t, "default", requests[0].Name)
}

// TestFindForgejosForSecret_NoMatch verifies that an unreferenced secret
// does not produce any reconcile requests.
func TestFindForgejosForSecret_NoMatch(t *testing.T) {
	instance := newForgejoWithSecrets("instance-token")
	r := newForgejoReconciler(instance)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "unrelated-secret",
			Namespace: testOperatorNamespace,
		},
	}

	requests := r.findForgejosForSecret(context.Background(), secret)

	assert.Empty(t, requests)
}

// TestFindForgejosForSecret_WrongNamespace verifies that secrets from namespaces
// other than the operator namespace are ignored, even when the name matches.
func TestFindForgejosForSecret_WrongNamespace(t *testing.T) {
	instance := newForgejoWithSecrets("instance-token")
	r := newForgejoReconciler(instance)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "instance-token",
			Namespace: "some-other-namespace",
		},
	}

	requests := r.findForgejosForSecret(context.Background(), secret)

	assert.Empty(t, requests)
}

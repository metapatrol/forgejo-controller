package webhook_test

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/webhook"
)

func validPlatform() *platformv1alpha1.Platform {
	return &platformv1alpha1.Platform{
		ObjectMeta: metav1.ObjectMeta{Name: "default"},
		Spec: platformv1alpha1.PlatformSpec{
			Forgejo: platformv1alpha1.ForgejoConfig{
				URL: "https://forgejo.example.com",
				TokenSecretRef: corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "forgejo-token"},
					Key:                  "token",
				},
			},
			Woodpecker: platformv1alpha1.WoodpeckerConfig{
				URL: "https://woodpecker.example.com",
				TokenSecretRef: corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "woodpecker-token"},
					Key:                  "token",
				},
			},
			Mattermost: platformv1alpha1.MattermostConfig{
				URL: "https://mattermost.example.com",
				TokenSecretRef: corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "mattermost-token"},
					Key:                  "token",
				},
			},
		},
	}
}

func TestPlatformValidator_ValidateCreate_Valid(t *testing.T) {
	v := &webhook.PlatformValidator{}
	_, err := v.ValidateCreate(context.Background(), validPlatform())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestPlatformValidator_ValidateCreate_MissingURL(t *testing.T) {
	v := &webhook.PlatformValidator{}
	p := validPlatform()
	p.Spec.Forgejo.URL = ""
	_, err := v.ValidateCreate(context.Background(), p)
	if err == nil {
		t.Fatal("expected error for missing forgejo url, got nil")
	}
	if err.Error() != "spec.forgejo.url must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestPlatformValidator_ValidateCreate_MissingTokenSecretRef(t *testing.T) {
	v := &webhook.PlatformValidator{}
	p := validPlatform()
	p.Spec.Forgejo.TokenSecretRef.Name = ""
	_, err := v.ValidateCreate(context.Background(), p)
	if err == nil {
		t.Fatal("expected error for missing tokenSecretRef.name, got nil")
	}
	if err.Error() != "spec.forgejo.tokenSecretRef.name must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestPlatformValidator_ValidateUpdate_Valid(t *testing.T) {
	v := &webhook.PlatformValidator{}
	_, err := v.ValidateUpdate(context.Background(), validPlatform(), validPlatform())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestPlatformValidator_ValidateUpdate_Invalid(t *testing.T) {
	v := &webhook.PlatformValidator{}
	newP := validPlatform()
	newP.Spec.Forgejo.URL = ""
	_, err := v.ValidateUpdate(context.Background(), validPlatform(), newP)
	if err == nil {
		t.Fatal("expected error for missing forgejo url, got nil")
	}
}

func TestPlatformValidator_ValidateDelete_AlwaysNil(t *testing.T) {
	v := &webhook.PlatformValidator{}
	_, err := v.ValidateDelete(context.Background(), validPlatform())
	if err != nil {
		t.Fatalf("expected nil error on delete, got: %v", err)
	}
}

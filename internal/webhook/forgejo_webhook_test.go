package webhook_test

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/webhook"
)

func validForgejo() *forgejov1alpha1.Forgejo {
	return &forgejov1alpha1.Forgejo{
		ObjectMeta: metav1.ObjectMeta{Name: "default"},
		Spec: forgejov1alpha1.ForgejoSpec{
			URL: "https://forgejo.example.com",
			TokenSecretRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "forgejo-token"},
				Key:                  "token",
			},
		},
	}
}

func TestForgejoValidator_ValidateCreate_Valid(t *testing.T) {
	v := &webhook.ForgejoValidator{}
	_, err := v.ValidateCreate(context.Background(), validForgejo())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestForgejoValidator_ValidateCreate_MissingURL(t *testing.T) {
	v := &webhook.ForgejoValidator{}
	p := validForgejo()
	p.Spec.URL = ""
	_, err := v.ValidateCreate(context.Background(), p)
	if err == nil {
		t.Fatal("expected error for missing forgejo url, got nil")
	}
	if err.Error() != "spec.url must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestForgejoValidator_ValidateCreate_MissingAuth(t *testing.T) {
	v := &webhook.ForgejoValidator{}
	p := validForgejo()
	p.Spec.TokenSecretRef = nil
	_, err := v.ValidateCreate(context.Background(), p)
	if err == nil {
		t.Fatal("expected error for missing auth, got nil")
	}
	if err.Error() != "either spec.tokenSecretRef or spec.credentialsSecretRef must be set" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestForgejoValidator_ValidateUpdate_Valid(t *testing.T) {
	v := &webhook.ForgejoValidator{}
	_, err := v.ValidateUpdate(context.Background(), validForgejo(), validForgejo())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestForgejoValidator_ValidateUpdate_Invalid(t *testing.T) {
	v := &webhook.ForgejoValidator{}
	newP := validForgejo()
	newP.Spec.URL = ""
	_, err := v.ValidateUpdate(context.Background(), validForgejo(), newP)
	if err == nil {
		t.Fatal("expected error for missing forgejo url, got nil")
	}
}

func TestForgejoValidator_ValidateDelete_AlwaysNil(t *testing.T) {
	v := &webhook.ForgejoValidator{}
	_, err := v.ValidateDelete(context.Background(), validForgejo())
	if err != nil {
		t.Fatalf("expected nil error on delete, got: %v", err)
	}
}

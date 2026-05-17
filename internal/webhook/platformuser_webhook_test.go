package webhook_test

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/webhook"
)

func validPlatformUser() *platformv1alpha1.PlatformUser {
	return &platformv1alpha1.PlatformUser{
		ObjectMeta: metav1.ObjectMeta{Name: "alice"},
		Spec: platformv1alpha1.PlatformUserSpec{
			Username: "alice",
			Email:    "alice@example.com",
		},
	}
}

func TestPlatformUserValidator_ValidateCreate_Valid(t *testing.T) {
	v := &webhook.PlatformUserValidator{}
	_, err := v.ValidateCreate(context.Background(), validPlatformUser())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestPlatformUserValidator_ValidateCreate_MissingUsername(t *testing.T) {
	v := &webhook.PlatformUserValidator{}
	u := validPlatformUser()
	u.Spec.Username = ""
	_, err := v.ValidateCreate(context.Background(), u)
	if err == nil {
		t.Fatal("expected error for missing username, got nil")
	}
	if err.Error() != "spec.username must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestPlatformUserValidator_ValidateCreate_MissingEmail(t *testing.T) {
	v := &webhook.PlatformUserValidator{}
	u := validPlatformUser()
	u.Spec.Email = ""
	_, err := v.ValidateCreate(context.Background(), u)
	if err == nil {
		t.Fatal("expected error for missing email, got nil")
	}
	if err.Error() != "spec.email must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestPlatformUserValidator_ValidateUpdate_Valid(t *testing.T) {
	v := &webhook.PlatformUserValidator{}
	_, err := v.ValidateUpdate(context.Background(), validPlatformUser(), validPlatformUser())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestPlatformUserValidator_ValidateUpdate_Invalid(t *testing.T) {
	v := &webhook.PlatformUserValidator{}
	newU := validPlatformUser()
	newU.Spec.Email = ""
	_, err := v.ValidateUpdate(context.Background(), validPlatformUser(), newU)
	if err == nil {
		t.Fatal("expected error for missing email, got nil")
	}
}

func TestPlatformUserValidator_ValidateDelete_AlwaysNil(t *testing.T) {
	v := &webhook.PlatformUserValidator{}
	_, err := v.ValidateDelete(context.Background(), validPlatformUser())
	if err != nil {
		t.Fatalf("expected nil error on delete, got: %v", err)
	}
}

// TestPlatformUserValidator_ForgejoTokenRequiresCredentials ensures the
// webhook rejects spec.forgejoToken when spec.credentials.secretRef is not
// set — the operator needs a persistent password to authenticate against
// Forgejo's per-user token endpoint (no admin sudo available).
func TestPlatformUserValidator_ForgejoTokenRequiresCredentials(t *testing.T) {
	v := &webhook.PlatformUserValidator{}
	u := validPlatformUser()
	u.Spec.ForgejoToken = &platformv1alpha1.ForgejoTokenSpec{}
	_, err := v.ValidateCreate(context.Background(), u)
	if err == nil {
		t.Fatal("expected validation error when forgejoToken is set without credentials")
	}
	if !contains(err.Error(), "spec.credentials.secretRef") {
		t.Fatalf("error should mention the missing field, got: %v", err)
	}
}

func TestPlatformUserValidator_ForgejoTokenWithCredentials_OK(t *testing.T) {
	v := &webhook.PlatformUserValidator{}
	u := validPlatformUser()
	u.Spec.Credentials = &platformv1alpha1.CredentialsSecretSpec{SecretRef: "alice-credentials"}
	u.Spec.ForgejoToken = &platformv1alpha1.ForgejoTokenSpec{}
	if _, err := v.ValidateCreate(context.Background(), u); err != nil {
		t.Fatalf("expected forgejoToken+credentials combo to validate, got: %v", err)
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (haystack == needle ||
		len(needle) == 0 ||
		(func() bool {
			for i := 0; i+len(needle) <= len(haystack); i++ {
				if haystack[i:i+len(needle)] == needle {
					return true
				}
			}
			return false
		})())
}

package webhook_test

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/webhook"
)

func validForgeRepository() *platformv1alpha1.ForgeRepository {
	return &platformv1alpha1.ForgeRepository{
		ObjectMeta: metav1.ObjectMeta{Name: "my-repo"},
		Spec: platformv1alpha1.ForgeRepositorySpec{
			OwnerRef: platformv1alpha1.OwnerRef{Name: "my-org"},
		},
	}
}

func TestForgeRepositoryValidator_ValidateCreate_Valid(t *testing.T) {
	v := &webhook.ForgeRepositoryValidator{}
	_, err := v.ValidateCreate(context.Background(), validForgeRepository())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestForgeRepositoryValidator_ValidateCreate_MissingOrganization(t *testing.T) {
	v := &webhook.ForgeRepositoryValidator{}
	r := validForgeRepository()
	r.Spec.OwnerRef.Name = ""
	_, err := v.ValidateCreate(context.Background(), r)
	if err == nil {
		t.Fatal("expected error for missing organization, got nil")
	}
	if err.Error() != "spec.organization must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestForgeRepositoryValidator_ValidateUpdate_Valid(t *testing.T) {
	v := &webhook.ForgeRepositoryValidator{}
	_, err := v.ValidateUpdate(context.Background(), validForgeRepository(), validForgeRepository())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestForgeRepositoryValidator_ValidateUpdate_Invalid(t *testing.T) {
	v := &webhook.ForgeRepositoryValidator{}
	newR := validForgeRepository()
	newR.Spec.OwnerRef.Name = ""
	_, err := v.ValidateUpdate(context.Background(), validForgeRepository(), newR)
	if err == nil {
		t.Fatal("expected error for missing organization, got nil")
	}
}

func TestForgeRepositoryValidator_ValidateDelete_AlwaysNil(t *testing.T) {
	v := &webhook.ForgeRepositoryValidator{}
	_, err := v.ValidateDelete(context.Background(), validForgeRepository())
	if err != nil {
		t.Fatalf("expected nil error on delete, got: %v", err)
	}
}

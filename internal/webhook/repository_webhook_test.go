package webhook_test

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/webhook"
)

func validRepository() *forgejov1alpha1.Repository {
	return &forgejov1alpha1.Repository{
		ObjectMeta: metav1.ObjectMeta{Name: "my-repo"},
		Spec: forgejov1alpha1.RepositorySpec{
			OwnerRef: forgejov1alpha1.OwnerRef{Name: "my-org"},
		},
	}
}

func TestRepositoryValidator_ValidateCreate_Valid(t *testing.T) {
	v := &webhook.RepositoryValidator{}
	_, err := v.ValidateCreate(context.Background(), validRepository())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestRepositoryValidator_ValidateCreate_MissingOrganization(t *testing.T) {
	v := &webhook.RepositoryValidator{}
	r := validRepository()
	r.Spec.OwnerRef.Name = ""
	_, err := v.ValidateCreate(context.Background(), r)
	if err == nil {
		t.Fatal("expected error for missing organization, got nil")
	}
	if err.Error() != "spec.ownerRef.name must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestRepositoryValidator_ValidateUpdate_Valid(t *testing.T) {
	v := &webhook.RepositoryValidator{}
	_, err := v.ValidateUpdate(context.Background(), validRepository(), validRepository())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestRepositoryValidator_ValidateUpdate_Invalid(t *testing.T) {
	v := &webhook.RepositoryValidator{}
	newR := validRepository()
	newR.Spec.OwnerRef.Name = ""
	_, err := v.ValidateUpdate(context.Background(), validRepository(), newR)
	if err == nil {
		t.Fatal("expected error for missing organization, got nil")
	}
}

func TestRepositoryValidator_ValidateDelete_AlwaysNil(t *testing.T) {
	v := &webhook.RepositoryValidator{}
	_, err := v.ValidateDelete(context.Background(), validRepository())
	if err != nil {
		t.Fatalf("expected nil error on delete, got: %v", err)
	}
}

func TestRepositoryValidator_SpecName(t *testing.T) {
	v := &webhook.RepositoryValidator{}
	for name, wantErr := range map[string]bool{
		".github":      false,
		"Mixed_Case":   false,
		".":            true,
		"..":           true,
		"-":            true,
		"profile.git":  true,
		"docs.WIKI":    true,
		"feed.rss":     true,
		"feed.atom":    true,
		"not.a.suffix": false,
	} {
		t.Run(name, func(t *testing.T) {
			r := validRepository()
			r.Spec.Name = name
			_, err := v.ValidateCreate(context.Background(), r)
			if wantErr && err == nil {
				t.Fatalf("expected %q to be refused", name)
			}
			if !wantErr && err != nil {
				t.Fatalf("expected %q to be accepted, got: %v", name, err)
			}
		})
	}
}

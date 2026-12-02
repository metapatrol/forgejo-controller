package webhook_test

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/webhook"
)

func validMembership() *forgejov1alpha1.Membership {
	return &forgejov1alpha1.Membership{
		ObjectMeta: metav1.ObjectMeta{Name: "alice-forgejo"},
		Spec: forgejov1alpha1.MembershipSpec{
			UserRef:         "alice",
			OrganizationRef: "my-org",
		},
	}
}

func TestMembershipValidator_ValidateCreate_Valid(t *testing.T) {
	v := &webhook.MembershipValidator{}
	_, err := v.ValidateCreate(context.Background(), validMembership())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestMembershipValidator_ValidateCreate_MissingUserRef(t *testing.T) {
	v := &webhook.MembershipValidator{}
	m := validMembership()
	m.Spec.UserRef = ""
	_, err := v.ValidateCreate(context.Background(), m)
	if err == nil {
		t.Fatal("expected error for missing userRef, got nil")
	}
	if err.Error() != "spec.userRef must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestMembershipValidator_ValidateCreate_MissingOrganization(t *testing.T) {
	v := &webhook.MembershipValidator{}
	m := validMembership()
	m.Spec.OrganizationRef = ""
	_, err := v.ValidateCreate(context.Background(), m)
	if err == nil {
		t.Fatal("expected error for missing organization, got nil")
	}
	if err.Error() != "spec.organizationRef must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestMembershipValidator_ValidateUpdate_Valid(t *testing.T) {
	v := &webhook.MembershipValidator{}
	_, err := v.ValidateUpdate(context.Background(), validMembership(), validMembership())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestMembershipValidator_ValidateUpdate_Invalid(t *testing.T) {
	v := &webhook.MembershipValidator{}
	newM := validMembership()
	newM.Spec.UserRef = ""
	_, err := v.ValidateUpdate(context.Background(), validMembership(), newM)
	if err == nil {
		t.Fatal("expected error for missing userRef, got nil")
	}
}

func TestMembershipValidator_ValidateDelete_AlwaysNil(t *testing.T) {
	v := &webhook.MembershipValidator{}
	_, err := v.ValidateDelete(context.Background(), validMembership())
	if err != nil {
		t.Fatalf("expected nil error on delete, got: %v", err)
	}
}

package webhook_test

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/webhook"
)

func validTeamMember() *platformv1alpha1.TeamMember {
	return &platformv1alpha1.TeamMember{
		ObjectMeta: metav1.ObjectMeta{Name: "alice-platform"},
		Spec: platformv1alpha1.TeamMemberSpec{
			UserRef:         "alice",
			OrganizationRef: "my-org",
		},
	}
}

func TestTeamMemberValidator_ValidateCreate_Valid(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	_, err := v.ValidateCreate(context.Background(), validTeamMember())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestTeamMemberValidator_ValidateCreate_MissingUserRef(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	m := validTeamMember()
	m.Spec.UserRef = ""
	_, err := v.ValidateCreate(context.Background(), m)
	if err == nil {
		t.Fatal("expected error for missing userRef, got nil")
	}
	if err.Error() != "spec.userRef must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestTeamMemberValidator_ValidateCreate_MissingOrganization(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	m := validTeamMember()
	m.Spec.OrganizationRef = ""
	_, err := v.ValidateCreate(context.Background(), m)
	if err == nil {
		t.Fatal("expected error for missing organization, got nil")
	}
	if err.Error() != "spec.organization must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestTeamMemberValidator_ValidateUpdate_Valid(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	_, err := v.ValidateUpdate(context.Background(), validTeamMember(), validTeamMember())
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestTeamMemberValidator_ValidateUpdate_Invalid(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	newM := validTeamMember()
	newM.Spec.UserRef = ""
	_, err := v.ValidateUpdate(context.Background(), validTeamMember(), newM)
	if err == nil {
		t.Fatal("expected error for missing userRef, got nil")
	}
}

func TestTeamMemberValidator_ValidateDelete_AlwaysNil(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	_, err := v.ValidateDelete(context.Background(), validTeamMember())
	if err != nil {
		t.Fatalf("expected nil error on delete, got: %v", err)
	}
}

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
		ObjectMeta: metav1.ObjectMeta{Name: "alice"},
		Spec: platformv1alpha1.TeamMemberSpec{
			Username:          "alice",
			Email:             "alice@example.com",
			ForgeOrganization: "my-org",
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

func TestTeamMemberValidator_ValidateCreate_ValidWithMattermostTeam(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	m := validTeamMember()
	m.Spec.ForgeOrganization = ""
	m.Spec.MattermostTeam = "platform-team"
	_, err := v.ValidateCreate(context.Background(), m)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestTeamMemberValidator_ValidateCreate_MissingUsername(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	m := validTeamMember()
	m.Spec.Username = ""
	_, err := v.ValidateCreate(context.Background(), m)
	if err == nil {
		t.Fatal("expected error for missing username, got nil")
	}
	if err.Error() != "spec.username must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestTeamMemberValidator_ValidateCreate_MissingEmail(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	m := validTeamMember()
	m.Spec.Email = ""
	_, err := v.ValidateCreate(context.Background(), m)
	if err == nil {
		t.Fatal("expected error for missing email, got nil")
	}
	if err.Error() != "spec.email must not be empty" {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestTeamMemberValidator_ValidateCreate_MissingBothOrganizations(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	m := validTeamMember()
	m.Spec.ForgeOrganization = ""
	m.Spec.MattermostTeam = ""
	_, err := v.ValidateCreate(context.Background(), m)
	if err == nil {
		t.Fatal("expected error for missing forgeOrganization and mattermostTeam, got nil")
	}
	if err.Error() != "at least one of spec.forgeOrganization or spec.mattermostTeam must be set" {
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
	newM.Spec.Username = ""
	_, err := v.ValidateUpdate(context.Background(), validTeamMember(), newM)
	if err == nil {
		t.Fatal("expected error for missing username, got nil")
	}
}

func TestTeamMemberValidator_ValidateDelete_AlwaysNil(t *testing.T) {
	v := &webhook.TeamMemberValidator{}
	_, err := v.ValidateDelete(context.Background(), validTeamMember())
	if err != nil {
		t.Fatalf("expected nil error on delete, got: %v", err)
	}
}

package webhook

import (
	"context"
	"fmt"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	ctrl "sigs.k8s.io/controller-runtime"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// TeamMemberValidator validates TeamMember resources.
type TeamMemberValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *TeamMemberValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr).
		For(&platformv1alpha1.TeamMember{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created TeamMember.
func (v *TeamMemberValidator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	m, ok := obj.(*platformv1alpha1.TeamMember)
	if !ok {
		return nil, fmt.Errorf("expected a TeamMember object, got %T", obj)
	}
	return nil, v.validate(m)
}

// ValidateUpdate validates an updated TeamMember.
func (v *TeamMemberValidator) ValidateUpdate(_ context.Context, _ runtime.Object, newObj runtime.Object) (admission.Warnings, error) {
	m, ok := newObj.(*platformv1alpha1.TeamMember)
	if !ok {
		return nil, fmt.Errorf("expected a TeamMember object, got %T", newObj)
	}
	return nil, v.validate(m)
}

// ValidateDelete allows all deletions.
func (v *TeamMemberValidator) ValidateDelete(_ context.Context, _ runtime.Object) (admission.Warnings, error) {
	return nil, nil
}

func (v *TeamMemberValidator) validate(m *platformv1alpha1.TeamMember) error {
	if m.Spec.Username == "" {
		return fmt.Errorf("spec.username must not be empty")
	}
	if m.Spec.Email == "" {
		return fmt.Errorf("spec.email must not be empty")
	}
	if m.Spec.ForgeOrganization == "" && m.Spec.MattermostTeam == "" {
		return fmt.Errorf("at least one of spec.forgeOrganization or spec.mattermostTeam must be set")
	}
	return nil
}

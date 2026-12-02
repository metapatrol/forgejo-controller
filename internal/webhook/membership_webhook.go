package webhook

import (
	"context"
	"fmt"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
)

// MembershipValidator validates Membership resources.
type MembershipValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *MembershipValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return builder.WebhookManagedBy(mgr, &forgejov1alpha1.Membership{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created Membership.
func (v *MembershipValidator) ValidateCreate(_ context.Context, m *forgejov1alpha1.Membership) (admission.Warnings, error) {
	return nil, v.validate(m)
}

// ValidateUpdate validates an updated Membership.
func (v *MembershipValidator) ValidateUpdate(_ context.Context, _, m *forgejov1alpha1.Membership) (admission.Warnings, error) {
	return nil, v.validate(m)
}

// ValidateDelete allows all deletions.
func (v *MembershipValidator) ValidateDelete(_ context.Context, _ *forgejov1alpha1.Membership) (admission.Warnings, error) {
	return nil, nil
}

func (v *MembershipValidator) validate(m *forgejov1alpha1.Membership) error {
	if m.Spec.UserRef == "" {
		return fmt.Errorf("spec.userRef must not be empty")
	}
	if m.Spec.OrganizationRef == "" {
		return fmt.Errorf("spec.organizationRef must not be empty")
	}
	return nil
}

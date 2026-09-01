package webhook

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
)

// MembershipValidator validates Membership resources.
type MembershipValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *MembershipValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr).
		For(&forgev1alpha1.Membership{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created Membership.
func (v *MembershipValidator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	m, ok := obj.(*forgev1alpha1.Membership)
	if !ok {
		return nil, fmt.Errorf("expected a Membership object, got %T", obj)
	}
	return nil, v.validate(m)
}

// ValidateUpdate validates an updated Membership.
func (v *MembershipValidator) ValidateUpdate(_ context.Context, _ runtime.Object, newObj runtime.Object) (admission.Warnings, error) {
	m, ok := newObj.(*forgev1alpha1.Membership)
	if !ok {
		return nil, fmt.Errorf("expected a Membership object, got %T", newObj)
	}
	return nil, v.validate(m)
}

// ValidateDelete allows all deletions.
func (v *MembershipValidator) ValidateDelete(_ context.Context, _ runtime.Object) (admission.Warnings, error) {
	return nil, nil
}

func (v *MembershipValidator) validate(m *forgev1alpha1.Membership) error {
	if m.Spec.UserRef == "" {
		return fmt.Errorf("spec.userRef must not be empty")
	}
	if m.Spec.OrganizationRef == "" {
		return fmt.Errorf("spec.organizationRef must not be empty")
	}
	return nil
}

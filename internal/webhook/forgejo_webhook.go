package webhook

import (
	"context"
	"fmt"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// ForgejoValidator validates Forgejo resources.
type ForgejoValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *ForgejoValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr).
		For(&forgev1alpha1.Forgejo{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created Forgejo.
func (v *ForgejoValidator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	p, ok := obj.(*forgev1alpha1.Forgejo)
	if !ok {
		return nil, fmt.Errorf("expected a Forgejo object, got %T", obj)
	}
	return nil, v.validate(p)
}

// ValidateUpdate validates an updated Forgejo.
func (v *ForgejoValidator) ValidateUpdate(_ context.Context, _ runtime.Object, newObj runtime.Object) (admission.Warnings, error) {
	p, ok := newObj.(*forgev1alpha1.Forgejo)
	if !ok {
		return nil, fmt.Errorf("expected a Forgejo object, got %T", newObj)
	}
	return nil, v.validate(p)
}

// ValidateDelete allows all deletions.
func (v *ForgejoValidator) ValidateDelete(_ context.Context, _ runtime.Object) (admission.Warnings, error) {
	return nil, nil
}

func (v *ForgejoValidator) validate(p *forgev1alpha1.Forgejo) error {
	if p.Spec.URL == "" {
		return fmt.Errorf("spec.forgejo.url must not be empty")
	}
	hasToken := p.Spec.TokenSecretRef != nil && p.Spec.TokenSecretRef.Name != ""
	hasCreds := p.Spec.CredentialsSecretRef != nil && p.Spec.CredentialsSecretRef.Name != ""
	if !hasToken && !hasCreds {
		return fmt.Errorf("spec.forgejo: either tokenSecretRef or credentialsSecretRef must be set")
	}
	if hasToken && hasCreds {
		return fmt.Errorf("spec.forgejo: only one of tokenSecretRef or credentialsSecretRef may be set")
	}
	return nil
}

package webhook

import (
	"context"
	"fmt"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// ForgejoValidator validates Forgejo resources.
type ForgejoValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *ForgejoValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return builder.WebhookManagedBy(mgr, &forgejov1alpha1.Forgejo{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created Forgejo.
func (v *ForgejoValidator) ValidateCreate(_ context.Context, p *forgejov1alpha1.Forgejo) (admission.Warnings, error) {
	return nil, v.validate(p)
}

// ValidateUpdate validates an updated Forgejo.
func (v *ForgejoValidator) ValidateUpdate(_ context.Context, _, p *forgejov1alpha1.Forgejo) (admission.Warnings, error) {
	return nil, v.validate(p)
}

// ValidateDelete allows all deletions.
func (v *ForgejoValidator) ValidateDelete(_ context.Context, _ *forgejov1alpha1.Forgejo) (admission.Warnings, error) {
	return nil, nil
}

func (v *ForgejoValidator) validate(p *forgejov1alpha1.Forgejo) error {
	if p.Spec.URL == "" {
		return fmt.Errorf("spec.url must not be empty")
	}
	hasToken := p.Spec.TokenSecretRef != nil && p.Spec.TokenSecretRef.Name != ""
	hasCreds := p.Spec.CredentialsSecretRef != nil && p.Spec.CredentialsSecretRef.Name != ""
	if !hasToken && !hasCreds {
		return fmt.Errorf("either spec.tokenSecretRef or spec.credentialsSecretRef must be set")
	}
	if hasToken && hasCreds {
		return fmt.Errorf("only one of spec.tokenSecretRef or spec.credentialsSecretRef may be set")
	}
	return nil
}

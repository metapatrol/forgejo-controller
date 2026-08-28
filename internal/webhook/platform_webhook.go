package webhook

import (
	"context"
	"fmt"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// PlatformValidator validates Platform resources.
type PlatformValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *PlatformValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr).
		For(&platformv1alpha1.Platform{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created Platform.
func (v *PlatformValidator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	p, ok := obj.(*platformv1alpha1.Platform)
	if !ok {
		return nil, fmt.Errorf("expected a Platform object, got %T", obj)
	}
	return nil, v.validate(p)
}

// ValidateUpdate validates an updated Platform.
func (v *PlatformValidator) ValidateUpdate(_ context.Context, _ runtime.Object, newObj runtime.Object) (admission.Warnings, error) {
	p, ok := newObj.(*platformv1alpha1.Platform)
	if !ok {
		return nil, fmt.Errorf("expected a Platform object, got %T", newObj)
	}
	return nil, v.validate(p)
}

// ValidateDelete allows all deletions.
func (v *PlatformValidator) ValidateDelete(_ context.Context, _ runtime.Object) (admission.Warnings, error) {
	return nil, nil
}

func (v *PlatformValidator) validate(p *platformv1alpha1.Platform) error {
	if p.Spec.Forgejo.URL == "" {
		return fmt.Errorf("spec.forgejo.url must not be empty")
	}
	hasToken := p.Spec.Forgejo.TokenSecretRef != nil && p.Spec.Forgejo.TokenSecretRef.Name != ""
	hasCreds := p.Spec.Forgejo.CredentialsSecretRef != nil && p.Spec.Forgejo.CredentialsSecretRef.Name != ""
	if !hasToken && !hasCreds {
		return fmt.Errorf("spec.forgejo: either tokenSecretRef or credentialsSecretRef must be set")
	}
	if hasToken && hasCreds {
		return fmt.Errorf("spec.forgejo: only one of tokenSecretRef or credentialsSecretRef may be set")
	}
	return nil
}

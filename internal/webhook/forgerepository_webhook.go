package webhook

import (
	"context"
	"fmt"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	ctrl "sigs.k8s.io/controller-runtime"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// ForgeRepositoryValidator validates ForgeRepository resources.
type ForgeRepositoryValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *ForgeRepositoryValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr).
		For(&platformv1alpha1.ForgeRepository{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created ForgeRepository.
func (v *ForgeRepositoryValidator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	r, ok := obj.(*platformv1alpha1.ForgeRepository)
	if !ok {
		return nil, fmt.Errorf("expected a ForgeRepository object, got %T", obj)
	}
	return nil, v.validate(r)
}

// ValidateUpdate validates an updated ForgeRepository.
func (v *ForgeRepositoryValidator) ValidateUpdate(_ context.Context, _ runtime.Object, newObj runtime.Object) (admission.Warnings, error) {
	r, ok := newObj.(*platformv1alpha1.ForgeRepository)
	if !ok {
		return nil, fmt.Errorf("expected a ForgeRepository object, got %T", newObj)
	}
	return nil, v.validate(r)
}

// ValidateDelete allows all deletions.
func (v *ForgeRepositoryValidator) ValidateDelete(_ context.Context, _ runtime.Object) (admission.Warnings, error) {
	return nil, nil
}

func (v *ForgeRepositoryValidator) validate(r *platformv1alpha1.ForgeRepository) error {
	if r.Spec.OrganizationRef == "" {
		return fmt.Errorf("spec.organization must not be empty")
	}
	// Repository name is derived from metadata.name; validate it is set.
	if r.Name == "" {
		return fmt.Errorf("metadata.name must not be empty")
	}
	return nil
}

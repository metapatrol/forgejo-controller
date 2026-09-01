package webhook

import (
	"context"
	"fmt"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// RepositoryValidator validates Repository resources.
type RepositoryValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *RepositoryValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr).
		For(&forgev1alpha1.Repository{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created Repository.
func (v *RepositoryValidator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	r, ok := obj.(*forgev1alpha1.Repository)
	if !ok {
		return nil, fmt.Errorf("expected a Repository object, got %T", obj)
	}
	return nil, v.validate(r)
}

// ValidateUpdate validates an updated Repository.
func (v *RepositoryValidator) ValidateUpdate(_ context.Context, _ runtime.Object, newObj runtime.Object) (admission.Warnings, error) {
	r, ok := newObj.(*forgev1alpha1.Repository)
	if !ok {
		return nil, fmt.Errorf("expected a Repository object, got %T", newObj)
	}
	return nil, v.validate(r)
}

// ValidateDelete allows all deletions.
func (v *RepositoryValidator) ValidateDelete(_ context.Context, _ runtime.Object) (admission.Warnings, error) {
	return nil, nil
}

func (v *RepositoryValidator) validate(r *forgev1alpha1.Repository) error {
	if r.Spec.OwnerRef.Name == "" {
		return fmt.Errorf("spec.ownerRef.name must not be empty")
	}
	// Repository name is derived from metadata.name; validate it is set.
	if r.Name == "" {
		return fmt.Errorf("metadata.name must not be empty")
	}
	return nil
}

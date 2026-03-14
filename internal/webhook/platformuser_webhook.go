package webhook

import (
	"context"
	"fmt"

	ctrl "sigs.k8s.io/controller-runtime"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
)

// PlatformUserValidator validates PlatformUser resources.
type PlatformUserValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *PlatformUserValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr).
		For(&platformv1alpha1.PlatformUser{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created PlatformUser.
func (v *PlatformUserValidator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	u, ok := obj.(*platformv1alpha1.PlatformUser)
	if !ok {
		return nil, fmt.Errorf("expected a PlatformUser object, got %T", obj)
	}
	return nil, v.validate(u)
}

// ValidateUpdate validates an updated PlatformUser.
func (v *PlatformUserValidator) ValidateUpdate(_ context.Context, _ runtime.Object, newObj runtime.Object) (admission.Warnings, error) {
	u, ok := newObj.(*platformv1alpha1.PlatformUser)
	if !ok {
		return nil, fmt.Errorf("expected a PlatformUser object, got %T", newObj)
	}
	return nil, v.validate(u)
}

// ValidateDelete allows all deletions.
func (v *PlatformUserValidator) ValidateDelete(_ context.Context, _ runtime.Object) (admission.Warnings, error) {
	return nil, nil
}

func (v *PlatformUserValidator) validate(u *platformv1alpha1.PlatformUser) error {
	if u.Spec.Username == "" {
		return fmt.Errorf("spec.username must not be empty")
	}
	if u.Spec.Email == "" {
		return fmt.Errorf("spec.email must not be empty")
	}
	return nil
}

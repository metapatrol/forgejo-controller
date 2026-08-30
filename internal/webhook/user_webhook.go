package webhook

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
)

// UserValidator validates User resources.
type UserValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *UserValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr).
		For(&forgev1alpha1.User{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created User.
func (v *UserValidator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	u, ok := obj.(*forgev1alpha1.User)
	if !ok {
		return nil, fmt.Errorf("expected a User object, got %T", obj)
	}
	return nil, v.validate(u)
}

// ValidateUpdate validates an updated User.
func (v *UserValidator) ValidateUpdate(_ context.Context, _ runtime.Object, newObj runtime.Object) (admission.Warnings, error) {
	u, ok := newObj.(*forgev1alpha1.User)
	if !ok {
		return nil, fmt.Errorf("expected a User object, got %T", newObj)
	}
	return nil, v.validate(u)
}

// ValidateDelete allows all deletions.
func (v *UserValidator) ValidateDelete(_ context.Context, _ runtime.Object) (admission.Warnings, error) {
	return nil, nil
}

func (v *UserValidator) validate(u *forgev1alpha1.User) error {
	if u.Spec.Username == "" {
		return fmt.Errorf("spec.username must not be empty")
	}
	if u.Spec.Email == "" {
		return fmt.Errorf("spec.email must not be empty")
	}
	// Forgejo's token API (POST /api/v1/users/{user}/tokens) only accepts Basic
	// Auth as the target user. The operator therefore needs a persistent
	// password — which only exists when spec.credentials.secretRef is set.
	if u.Spec.ForgejoToken != nil {
		if u.Spec.Credentials == nil || u.Spec.Credentials.SecretRef == "" {
			return fmt.Errorf("spec.forgejoToken requires spec.credentials.secretRef (operator needs the user's password to authenticate against Forgejo's per-user token endpoint)")
		}
	}
	return nil
}

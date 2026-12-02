package webhook

import (
	"context"
	"fmt"
	"strings"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// RepositoryValidator validates Repository resources.
type RepositoryValidator struct{}

// SetupWebhookWithManager registers the webhook with the controller manager.
func (v *RepositoryValidator) SetupWebhookWithManager(mgr ctrl.Manager) error {
	return builder.WebhookManagedBy(mgr, &forgejov1alpha1.Repository{}).
		WithValidator(v).
		Complete()
}

// ValidateCreate validates a newly created Repository.
func (v *RepositoryValidator) ValidateCreate(_ context.Context, r *forgejov1alpha1.Repository) (admission.Warnings, error) {
	return nil, v.validate(r)
}

// ValidateUpdate validates an updated Repository.
func (v *RepositoryValidator) ValidateUpdate(_ context.Context, _, r *forgejov1alpha1.Repository) (admission.Warnings, error) {
	return nil, v.validate(r)
}

// ValidateDelete allows all deletions.
func (v *RepositoryValidator) ValidateDelete(_ context.Context, _ *forgejov1alpha1.Repository) (admission.Warnings, error) {
	return nil, nil
}

func (v *RepositoryValidator) validate(r *forgejov1alpha1.Repository) error {
	if r.Spec.OwnerRef.Name == "" {
		return fmt.Errorf("spec.ownerRef.name must not be empty")
	}
	// The Forgejo name defaults to metadata.name; validate it is set.
	if r.Name == "" {
		return fmt.Errorf("metadata.name must not be empty")
	}
	if r.Spec.Name != "" {
		if err := validateForgejoRepoName(r.Spec.Name); err != nil {
			return fmt.Errorf("spec.name: %w", err)
		}
	}
	return nil
}

// validateForgejoRepoName refuses the names Forgejo reserves, which the CRD's
// character pattern lets through: Forgejo would refuse them on create, and the
// resource would sit in Error instead of being turned away here.
func validateForgejoRepoName(name string) error {
	switch name {
	case ".", "..", "-":
		return fmt.Errorf("%q is reserved by Forgejo", name)
	}
	for _, suffix := range []string{".git", ".wiki", ".rss", ".atom"} {
		if strings.HasSuffix(strings.ToLower(name), suffix) {
			return fmt.Errorf("%q ends in %q, which Forgejo reserves", name, suffix)
		}
	}
	return nil
}

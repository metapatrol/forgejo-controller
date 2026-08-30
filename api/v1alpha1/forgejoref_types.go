package v1alpha1

// ForgejoRef names the Forgejo instance a resource belongs to.
//
// Every kind except Forgejo itself carries one, and it is required: a resource
// that does not say which instance it belongs to has no meaning once more than
// one exists, and guessing is worse than asking. Namespace defaults to the
// referring resource's own, which covers the common case of an instance and its
// resources living together.
type ForgejoRef struct {
	// Name of the Forgejo resource.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Namespace the Forgejo lives in. Defaults to the referring resource's own
	// namespace.
	// +optional
	Namespace string `json:"namespace,omitempty"`
}

// ResolveIn returns the ref with its namespace filled in from the referring
// resource when it was left out.
func (r ForgejoRef) ResolveIn(namespace string) ForgejoRef {
	if r.Namespace == "" {
		r.Namespace = namespace
	}
	return r
}

// GetForgejoRef returns the instance User is bound to.
func (o *User) GetForgejoRef() ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance Organization is bound to.
func (o *Organization) GetForgejoRef() ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance Team is bound to.
func (o *Team) GetForgejoRef() ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance Membership is bound to.
func (o *Membership) GetForgejoRef() ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance Repository is bound to.
func (o *Repository) GetForgejoRef() ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance Webhook is bound to.
func (o *Webhook) GetForgejoRef() ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance ActionSecret is bound to.
func (o *ActionSecret) GetForgejoRef() ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance ActionVariable is bound to.
func (o *ActionVariable) GetForgejoRef() ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance OAuthApplication is bound to.
func (o *OAuthApplication) GetForgejoRef() ForgejoRef { return o.Spec.ForgejoRef }

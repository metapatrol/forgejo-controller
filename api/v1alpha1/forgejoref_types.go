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
func (o *User) GetForgejoRef() *ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance Organization is bound to.
func (o *Organization) GetForgejoRef() *ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance Team is bound to.
func (o *Team) GetForgejoRef() *ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance Membership is bound to.
func (o *Membership) GetForgejoRef() *ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance Repository is bound to.
func (o *Repository) GetForgejoRef() *ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance Webhook is bound to.
func (o *Webhook) GetForgejoRef() *ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance ActionSecret is bound to.
func (o *ActionSecret) GetForgejoRef() *ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance ActionVariable is bound to.
func (o *ActionVariable) GetForgejoRef() *ForgejoRef { return o.Spec.ForgejoRef }

// GetForgejoRef returns the instance OAuthApplication is bound to.
func (o *OAuthApplication) GetForgejoRef() *ForgejoRef { return o.Spec.ForgejoRef }

// GetStatusForgejoRef returns the binding recorded on User, if any.
func (o *User) GetStatusForgejoRef() *ForgejoRef { return o.Status.ForgejoRef }

// SetStatusForgejoRef records the binding on User.
func (o *User) SetStatusForgejoRef(ref *ForgejoRef) { o.Status.ForgejoRef = ref }

// GetStatusForgejoRef returns the binding recorded on Organization, if any.
func (o *Organization) GetStatusForgejoRef() *ForgejoRef { return o.Status.ForgejoRef }

// SetStatusForgejoRef records the binding on Organization.
func (o *Organization) SetStatusForgejoRef(ref *ForgejoRef) { o.Status.ForgejoRef = ref }

// GetStatusForgejoRef returns the binding recorded on Team, if any.
func (o *Team) GetStatusForgejoRef() *ForgejoRef { return o.Status.ForgejoRef }

// SetStatusForgejoRef records the binding on Team.
func (o *Team) SetStatusForgejoRef(ref *ForgejoRef) { o.Status.ForgejoRef = ref }

// GetStatusForgejoRef returns the binding recorded on Membership, if any.
func (o *Membership) GetStatusForgejoRef() *ForgejoRef { return o.Status.ForgejoRef }

// SetStatusForgejoRef records the binding on Membership.
func (o *Membership) SetStatusForgejoRef(ref *ForgejoRef) { o.Status.ForgejoRef = ref }

// GetStatusForgejoRef returns the binding recorded on Repository, if any.
func (o *Repository) GetStatusForgejoRef() *ForgejoRef { return o.Status.ForgejoRef }

// SetStatusForgejoRef records the binding on Repository.
func (o *Repository) SetStatusForgejoRef(ref *ForgejoRef) { o.Status.ForgejoRef = ref }

// GetStatusForgejoRef returns the binding recorded on Webhook, if any.
func (o *Webhook) GetStatusForgejoRef() *ForgejoRef { return o.Status.ForgejoRef }

// SetStatusForgejoRef records the binding on Webhook.
func (o *Webhook) SetStatusForgejoRef(ref *ForgejoRef) { o.Status.ForgejoRef = ref }

// GetStatusForgejoRef returns the binding recorded on ActionSecret, if any.
func (o *ActionSecret) GetStatusForgejoRef() *ForgejoRef { return o.Status.ForgejoRef }

// SetStatusForgejoRef records the binding on ActionSecret.
func (o *ActionSecret) SetStatusForgejoRef(ref *ForgejoRef) { o.Status.ForgejoRef = ref }

// GetStatusForgejoRef returns the binding recorded on ActionVariable, if any.
func (o *ActionVariable) GetStatusForgejoRef() *ForgejoRef { return o.Status.ForgejoRef }

// SetStatusForgejoRef records the binding on ActionVariable.
func (o *ActionVariable) SetStatusForgejoRef(ref *ForgejoRef) { o.Status.ForgejoRef = ref }

// GetStatusForgejoRef returns the binding recorded on OAuthApplication, if any.
func (o *OAuthApplication) GetStatusForgejoRef() *ForgejoRef { return o.Status.ForgejoRef }

// SetStatusForgejoRef records the binding on OAuthApplication.
func (o *OAuthApplication) SetStatusForgejoRef(ref *ForgejoRef) { o.Status.ForgejoRef = ref }

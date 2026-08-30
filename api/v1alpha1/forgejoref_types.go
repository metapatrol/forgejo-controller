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

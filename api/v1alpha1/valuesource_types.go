package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
)

// ValueSource specifies an external source for a secret or variable value.
//
// It lives here rather than beside a single CRD because ActionSecret and
// ActionVariable both resolve values through it.
type ValueSource struct {
	// SecretRef resolves the value from a Kubernetes Secret.
	// +optional
	SecretRef *corev1.SecretKeySelector `json:"secretRef,omitempty"`

	// UserRef resolves the value from a field of a User CR.
	// +optional
	UserRef *UserField `json:"userRef,omitempty"`
}

// UserField identifies a field from a User CR to use as a value.
type UserField struct {
	// Name is the name of the User CR.
	Name string `json:"name"`

	// Field is the field to extract from the User.
	// Supported values: "username".
	// +kubebuilder:validation:Enum=username
	Field string `json:"field"`
}

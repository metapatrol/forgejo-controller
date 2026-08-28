package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
)

// ValueSource specifies an external source for a secret or variable value.
//
// It lives here rather than beside a single CRD because ForgeActionSecret and
// ForgeActionVariable both resolve values through it.
type ValueSource struct {
	// SecretRef resolves the value from a Kubernetes Secret.
	// +optional
	SecretRef *corev1.SecretKeySelector `json:"secretRef,omitempty"`

	// PlatformUserRef resolves the value from a field of a PlatformUser CR.
	// +optional
	PlatformUserRef *PlatformUserField `json:"platformUserRef,omitempty"`
}

// PlatformUserField identifies a field from a PlatformUser CR to use as a value.
type PlatformUserField struct {
	// Name is the name of the PlatformUser CR.
	Name string `json:"name"`

	// Field is the field to extract from the PlatformUser.
	// Supported values: "username".
	// +kubebuilder:validation:Enum=username
	Field string `json:"field"`
}

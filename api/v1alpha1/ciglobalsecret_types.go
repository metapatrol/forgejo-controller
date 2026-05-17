package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// CIGlobalSecretSpec defines the desired state of a Woodpecker instance-level global secret.
type CIGlobalSecretSpec struct {
	// Platform references the Platform CR that configures the Woodpecker instance.
	Platform string `json:"platform"`

	// Secrets is the list of global secrets to sync to Woodpecker.
	// +kubebuilder:validation:MinItems=1
	Secrets []SecretEntry `json:"secrets"`
}

// SecretEntry defines a single global secret to be synced to Woodpecker.
type SecretEntry struct {
	// Name is the name of the secret as it appears in Woodpecker pipelines.
	Name string `json:"name"`

	// Value is an inline plaintext secret value.
	// +optional
	Value string `json:"value,omitempty"`

	// ValueFrom references an external source to resolve the secret value from.
	// +optional
	ValueFrom *ValueSource `json:"valueFrom,omitempty"`

	// Events restricts the secret to specific Woodpecker pipeline events.
	// If empty, the operator's default set (push, tag, pull_request, deployment,
	// manual, cron) is used.
	// +optional
	Events []string `json:"events,omitempty"`
}

// ValueSource specifies an external source for a secret value.
type ValueSource struct {
	// SecretRef resolves the value from a Kubernetes Secret.
	// +optional
	SecretRef *corev1.SecretKeySelector `json:"secretRef,omitempty"`

	// PlatformUserRef resolves the value from a field of a PlatformUser CR.
	// +optional
	PlatformUserRef *PlatformUserField `json:"platformUserRef,omitempty"`
}

// PlatformUserField identifies a field from a PlatformUser CR to use as secret value.
type PlatformUserField struct {
	// Name is the name of the PlatformUser CR.
	Name string `json:"name"`

	// Field is the field to extract from the PlatformUser.
	// Supported values: "username".
	// +kubebuilder:validation:Enum=username
	Field string `json:"field"`
}

// CIGlobalSecretStatus defines the observed state of CIGlobalSecret.
type CIGlobalSecretStatus struct {
	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastError holds the most recent error message from a failed reconciliation.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// RetryCount tracks consecutive failed reconciliation attempts.
	// +optional
	RetryCount int32 `json:"retryCount,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Platform",type=string,JSONPath=`.spec.platform`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// CIGlobalSecret is the Schema for the ciglobalsecrets API.
// It manages Woodpecker CI instance-level (global) secrets.
type CIGlobalSecret struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   CIGlobalSecretSpec   `json:"spec,omitempty"`
	Status CIGlobalSecretStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// CIGlobalSecretList contains a list of CIGlobalSecret.
type CIGlobalSecretList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CIGlobalSecret `json:"items"`
}

func init() {
	SchemeBuilder.Register(&CIGlobalSecret{}, &CIGlobalSecretList{})
}

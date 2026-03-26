package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// CIOrganizationSecretSpec defines the desired state of a Woodpecker org-level secret.
type CIOrganizationSecretSpec struct {
	// Organization is the Woodpecker organization to sync this secret to.
	OrganizationRef string `json:"organizationRef"`

	// SecretRef references a Kubernetes Secret containing the secret value.
	SecretRef corev1.SecretKeySelector `json:"secretRef"`

	// Woodpecker holds the Woodpecker-specific configuration for this secret.
	Woodpecker WoodpeckerSecretSpec `json:"woodpecker"`
}

// WoodpeckerSecretSpec configures how a secret is registered in Woodpecker.
type WoodpeckerSecretSpec struct {
	// Name is the name of the secret as it appears in Woodpecker pipelines.
	Name string `json:"name"`

	// Events restricts the secret to specific pipeline events.
	// If empty, the secret is available for all events.
	// +optional
	// +kubebuilder:validation:Items:Enum=push;tag;pull_request;deployment;manual;cron
	Events []string `json:"events,omitempty"`
}

// CIOrganizationSecretStatus defines the observed state of CIOrganizationSecret.
type CIOrganizationSecretStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync to Woodpecker.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// SecretHash is a hash of the synced secret value, used to detect changes.
	// +optional
	SecretHash string `json:"secretHash,omitempty"`

	// SyncedTo is the Woodpecker URL this secret was last synced to.
	// Used to detect Platform URL changes.
	// +optional
	SyncedTo string `json:"syncedTo,omitempty"`

	// LastError holds the most recent error message from a failed reconciliation.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// RetryCount tracks consecutive failed reconciliation attempts.
	// +optional
	RetryCount int `json:"retryCount,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.organization`
// +kubebuilder:printcolumn:name="Secret",type=string,JSONPath=`.spec.woodpecker.name`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// CIOrganizationSecret is the Schema for the ciorganizationsecrets API.
type CIOrganizationSecret struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   CIOrganizationSecretSpec   `json:"spec,omitempty"`
	Status CIOrganizationSecretStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// CIOrganizationSecretList contains a list of CIOrganizationSecret.
type CIOrganizationSecretList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CIOrganizationSecret `json:"items"`
}

func init() {
	SchemeBuilder.Register(&CIOrganizationSecret{}, &CIOrganizationSecretList{})
}

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// DeletionPolicy defines what happens to the external resource when the CR is deleted.
// +kubebuilder:validation:Enum=Retain;Delete
// +kubebuilder:default=Retain
type DeletionPolicy string

const (
	// DeletionPolicyRetain keeps the external resource after the CR is deleted.
	DeletionPolicyRetain DeletionPolicy = "Retain"
	// DeletionPolicyDelete removes the external resource when the CR is deleted.
	DeletionPolicyDelete DeletionPolicy = "Delete"
)

// ForgeOrganizationSpec defines the desired state of a Forgejo organization.
type ForgeOrganizationSpec struct {
	// DisplayName is the human-readable name of the organization.
	// +optional
	DisplayName string `json:"displayName,omitempty"`

	// Visibility controls who can see the organization.
	// +kubebuilder:validation:Enum=public;limited;private
	// +kubebuilder:default=public
	Visibility string `json:"visibility,omitempty"`

	// DeletionPolicy controls whether the external resource is deleted when the CR is deleted.
	// Defaults to Retain.
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// ForgeOrganizationStatus defines the observed state of ForgeOrganization.
type ForgeOrganizationStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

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
// +kubebuilder:printcolumn:name="Visibility",type=string,JSONPath=`.spec.visibility`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ForgeOrganization is the Schema for the forgeorganizations API.
type ForgeOrganization struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgeOrganizationSpec   `json:"spec,omitempty"`
	Status ForgeOrganizationStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgeOrganizationList contains a list of ForgeOrganization.
type ForgeOrganizationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ForgeOrganization `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ForgeOrganization{}, &ForgeOrganizationList{})
}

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

// OrganizationSpec defines the desired state of a Forgejo organization.
type OrganizationSpec struct {
	// ForgejoRef names the instance this resource belongs to. Leave it out and
	// the Forgejo marked spec.default is used — but only when exactly one is,
	// and the choice is then recorded in status.forgejoRef and never re-made.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// DisplayName is the human-readable name of the organization.
	// +optional
	DisplayName string `json:"displayName,omitempty"`

	// Visibility controls who can see the organization.
	// +kubebuilder:validation:Enum=public;limited;private
	// +kubebuilder:default=public
	Visibility string `json:"visibility,omitempty"`

	// Description is the organization's description.
	//
	// Leaving it out keeps whatever Forgejo already has, which is what lets an
	// organization be adopted without losing a description nobody declared.
	// Setting it makes the controller own the field.
	// +optional
	// +kubebuilder:validation:MaxLength=255
	Description *string `json:"description,omitempty"`

	// Website is the organization's website. Same rule as description: absent
	// means untouched.
	// +optional
	Website *string `json:"website,omitempty"`

	// Location is the organization's location. Absent means untouched.
	// +optional
	Location *string `json:"location,omitempty"`

	// Email is the organization's contact address. Absent means untouched.
	// +optional
	Email *string `json:"email,omitempty"`

	// DeletionPolicy controls whether the external resource is deleted when the CR is deleted.
	// Defaults to Retain.
	// +optional
	// +kubebuilder:default=Retain
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// OrganizationStatus defines the observed state of Organization.
type OrganizationStatus struct {
	// ForgejoRef is the instance this resource is bound to, resolved once and
	// then authoritative. It is not re-derived: a default that changes later
	// must not silently move a bound resource to another instance.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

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
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Visibility",type=string,JSONPath=`.spec.visibility`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Forgejo",type=string,JSONPath=`.status.forgejoRef.name`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Organization is the Schema for the organizations API.
type Organization struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   OrganizationSpec   `json:"spec,omitempty"`
	Status OrganizationStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// OrganizationList contains a list of Organization.
type OrganizationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Organization `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Organization{}, &OrganizationList{})
}

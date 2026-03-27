package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TeamMemberSpec defines the desired state of a platform team member (junction table).
type TeamMemberSpec struct {
	// UserRef references a PlatformUser resource by metadata.name.
	UserRef string `json:"userRef"`

	// Organization is the Forgejo organization this user should be a member of.
	// Must match the name of a ForgeOrganization resource.
	OrganizationRef string `json:"organizationRef"`

	// Team is the Forgejo team name within the organization to add the user to.
	// This must match the actual Forgejo team name — i.e. spec.name if set on the
	// ForgeTeam CR, otherwise the ForgeTeam's metadata.name.
	// +optional
	Team string `json:"team,omitempty"`

	// Role is the membership role within the organization.
	// Defaults to "member".
	// +kubebuilder:validation:Enum=member;admin
	// +kubebuilder:default=member
	// +optional
	Role string `json:"role,omitempty"`

	// DeletionPolicy controls whether the external resources (e.g. org membership)
	// are cleaned up when the CR is deleted. Defaults to Retain.
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// TeamMemberStatus defines the observed state of TeamMember.
type TeamMemberStatus struct {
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
// +kubebuilder:printcolumn:name="UserRef",type=string,JSONPath=`.spec.userRef`
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.organization`
// +kubebuilder:printcolumn:name="Team",type=string,JSONPath=`.spec.team`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// TeamMember is the Schema for the teammembers API.
type TeamMember struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TeamMemberSpec   `json:"spec,omitempty"`
	Status TeamMemberStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TeamMemberList contains a list of TeamMember.
type TeamMemberList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TeamMember `json:"items"`
}

func init() {
	SchemeBuilder.Register(&TeamMember{}, &TeamMemberList{})
}

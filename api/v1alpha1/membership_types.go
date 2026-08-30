package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MembershipSpec defines the desired state of a forgejo team member (junction table).
type MembershipSpec struct {
	// ForgejoRef names the instance this resource belongs to. Leave it out and
	// the Forgejo marked spec.default is used — but only when exactly one is,
	// and the choice is then recorded in status.forgejoRef and never re-made.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// UserRef references a User resource by metadata.name.
	UserRef string `json:"userRef"`

	// Organization is the Forgejo organization this user should be a member of.
	// Must match the name of a Organization resource.
	OrganizationRef string `json:"organizationRef"`

	// Team is the Forgejo team name within the organization to add the user to.
	// This must match the actual Forgejo team name — i.e. spec.name if set on the
	// Team CR, otherwise the Team's metadata.name. The built-in "Owners"
	// team can be referenced directly to grant org-admin permissions.
	Team string `json:"team"`

	// Public makes the membership visible on the user's profile and the
	// organization's member list. Forgejo keeps memberships private unless asked,
	// so leaving this out means private — and setting it to false makes that
	// explicit rather than merely unstated.
	// +optional
	Public *bool `json:"public,omitempty"`

	// DeletionPolicy controls whether the team membership is removed when the CR is deleted.
	// Defaults to Retain.
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MembershipStatus defines the observed state of Membership.
type MembershipStatus struct {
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
// +kubebuilder:printcolumn:name="UserRef",type=string,JSONPath=`.spec.userRef`
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.organizationRef`
// +kubebuilder:printcolumn:name="Team",type=string,JSONPath=`.spec.team`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Forgejo",type=string,JSONPath=`.status.forgejoRef.name`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Membership is the Schema for the memberships API.
type Membership struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MembershipSpec   `json:"spec,omitempty"`
	Status MembershipStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MembershipList contains a list of Membership.
type MembershipList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Membership `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Membership{}, &MembershipList{})
}

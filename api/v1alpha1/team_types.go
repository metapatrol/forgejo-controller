package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TeamSpec defines the desired state of a Forgejo organization team.
type TeamSpec struct {
	// ForgejoRef names the instance this resource belongs to. Leave it out and
	// the Forgejo marked spec.default is used — but only when exactly one is,
	// and the choice is then recorded in status.forgejoRef and never re-made.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// Name is the Forgejo team name. If omitted, defaults to metadata.name.
	// Use this when the Forgejo team name contains uppercase or special characters
	// that are not valid in Kubernetes resource names (which must be lowercase RFC 1123).
	// +optional
	Name string `json:"name,omitempty"`

	// Organization is the Forgejo organization this team belongs to.
	// Must match the name of a Organization resource.
	OrganizationRef string `json:"organizationRef"`

	// Permission is the access level granted to team members.
	// +kubebuilder:validation:Enum=read;write;admin;owner
	// +kubebuilder:default=read
	Permission string `json:"permission"`

	// Units defines which repository unit types the team has access to.
	// Valid values: code, issues, pulls, releases, wiki, projects, packages.
	// +optional
	// +kubebuilder:default={"code","issues","pulls","releases","wiki"}
	Units []string `json:"units,omitempty"`

	// IncludesAllRepositories grants the team access to all repositories in the
	// organization, including repositories created in the future.
	// +optional
	// +kubebuilder:default=true
	IncludesAllRepositories *bool `json:"includesAllRepositories,omitempty"`

	// Description is the team's description in Forgejo.
	// +optional
	// +kubebuilder:validation:MaxLength=255
	Description *string `json:"description,omitempty"`

	// CanCreateOrgRepo lets members of this team create repositories in the
	// organization.
	// +optional
	CanCreateOrgRepo *bool `json:"canCreateOrgRepo,omitempty"`

	// DeletionPolicy controls whether the external resource is deleted when the CR is deleted.
	// Defaults to Retain.
	// +optional
	// +kubebuilder:default=Retain
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// TeamStatus defines the observed state of Team.
type TeamStatus struct {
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
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.organizationRef`
// +kubebuilder:printcolumn:name="Permission",type=string,JSONPath=`.spec.permission`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Forgejo",type=string,JSONPath=`.status.forgejoRef.name`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Team is the Schema for the teams API.
type Team struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TeamSpec   `json:"spec,omitempty"`
	Status TeamStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TeamList contains a list of Team.
type TeamList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Team `json:"items"`
}

// TeamName returns the Forgejo team name to use: spec.name if set, otherwise metadata.name.
func (t *Team) TeamName() string {
	if t.Spec.Name != "" {
		return t.Spec.Name
	}
	return t.Name
}

func init() {
	SchemeBuilder.Register(&Team{}, &TeamList{})
}

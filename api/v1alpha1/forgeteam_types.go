package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ForgeTeamSpec defines the desired state of a Forgejo organization team.
type ForgeTeamSpec struct {
	// Name is the Forgejo team name. If omitted, defaults to metadata.name.
	// Use this when the Forgejo team name contains uppercase or special characters
	// that are not valid in Kubernetes resource names (which must be lowercase RFC 1123).
	// +optional
	Name string `json:"name,omitempty"`

	// Organization is the Forgejo organization this team belongs to.
	// Must match the name of a ForgeOrganization resource.
	OrganizationRef string `json:"organizationRef"`

	// Permission is the access level granted to team members.
	// +kubebuilder:validation:Enum=read;write;admin;owner
	// +kubebuilder:default=read
	Permission string `json:"permission"`

	// Members is the list of Forgejo usernames that should be in this team.
	// +optional
	Members []string `json:"members,omitempty"`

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

	// DeletionPolicy controls whether the external resource is deleted when the CR is deleted.
	// Defaults to Retain.
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// ForgeTeamStatus defines the observed state of ForgeTeam.
type ForgeTeamStatus struct {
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
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.organization`
// +kubebuilder:printcolumn:name="Permission",type=string,JSONPath=`.spec.permission`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ForgeTeam is the Schema for the forgeteams API.
type ForgeTeam struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgeTeamSpec   `json:"spec,omitempty"`
	Status ForgeTeamStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgeTeamList contains a list of ForgeTeam.
type ForgeTeamList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ForgeTeam `json:"items"`
}

// TeamName returns the Forgejo team name to use: spec.name if set, otherwise metadata.name.
func (t *ForgeTeam) TeamName() string {
	if t.Spec.Name != "" {
		return t.Spec.Name
	}
	return t.Name
}

func init() {
	SchemeBuilder.Register(&ForgeTeam{}, &ForgeTeamList{})
}

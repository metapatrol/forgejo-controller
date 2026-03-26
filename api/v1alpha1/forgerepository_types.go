package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ForgeRepositorySpec defines the desired state of a Forgejo repository.
type ForgeRepositorySpec struct {
	// Organization is the Forgejo organization that owns this repository.
	// Must match the name of a ForgeOrganization resource.
	OrganizationRef string `json:"organizationRef"`

	// Description is an optional short description of the repository.
	// +optional
	Description string `json:"description,omitempty"`

	// Private controls whether the repository is private.
	// +optional
	Private bool `json:"private,omitempty"`

	// DefaultBranch is the default branch name for the repository.
	// +optional
	// +kubebuilder:default=main
	DefaultBranch string `json:"defaultBranch,omitempty"`

	// AutoInit initializes the repository with a README on creation.
	// +optional
	AutoInit bool `json:"autoInit,omitempty"`

	// Topics are labels/tags for the repository.
	// +optional
	Topics []string `json:"topics,omitempty"`

	// CI controls whether Woodpecker CI is activated for this repository.
	// +optional
	CI *ForgeRepositoryCISpec `json:"ci,omitempty"`

	// Collaborators defines users with direct access to this repository.
	// Each entry references a PlatformUser by name and grants a permission level.
	// +optional
	Collaborators []RepositoryCollaborator `json:"collaborators,omitempty"`

	// DeletionPolicy controls whether the external resource is deleted when the CR is deleted.
	// Defaults to Retain.
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// RepositoryCollaborator grants a PlatformUser access to this repository.
type RepositoryCollaborator struct {
	// UserRef references a PlatformUser resource by name.
	UserRef string `json:"userRef"`

	// Permission is the access level granted to the user.
	// +kubebuilder:validation:Enum=read;write;admin
	Permission string `json:"permission"`
}

// ForgeRepositoryCISpec configures Woodpecker CI activation for the repository.
type ForgeRepositoryCISpec struct {
	// Enabled activates the repository in Woodpecker CI.
	// +kubebuilder:default=true
	Enabled bool `json:"enabled"`
}

// ForgeRepositoryStatus defines the observed state of ForgeRepository.
type ForgeRepositoryStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// ForgeRepoID is the numeric Forgejo repository ID, used for Woodpecker activation.
	// +optional
	ForgeRepoID int64 `json:"forgeRepoID,omitempty"`

	// HTMLURL is the web URL of the Forgejo repository.
	// +optional
	HTMLURL string `json:"htmlURL,omitempty"`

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
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.organizationRef`
// +kubebuilder:printcolumn:name="Private",type=boolean,JSONPath=`.spec.private`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ForgeRepository is the Schema for the forgerepositories API.
type ForgeRepository struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgeRepositorySpec   `json:"spec,omitempty"`
	Status ForgeRepositoryStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgeRepositoryList contains a list of ForgeRepository.
type ForgeRepositoryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ForgeRepository `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ForgeRepository{}, &ForgeRepositoryList{})
}

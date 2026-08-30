package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// RepositorySpec defines the desired state of a Forgejo repository.
type RepositorySpec struct {
	// ForgejoRef names the instance this resource belongs to. Leave it out and
	// the Forgejo marked spec.default is used — but only when exactly one is,
	// and the choice is then recorded in status.forgejoRef and never re-made.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// OwnerRef identifies the owner of this repository — either a Organization or User.
	// If Kind is omitted, the controller looks up Organization first, then User.
	OwnerRef OwnerRef `json:"ownerRef"`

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

	// Actions controls the repository's Forgejo Actions unit. Omitting the field
	// leaves the unit untouched, so repositories switched on by hand keep working;
	// setting it makes the operator enforce the value.
	//
	// Forgejo answers 404 on a repository's Actions endpoints while the unit is
	// disabled, so a ActionSecret or ActionVariable scoped to this
	// repository needs this enabled first.
	// +optional
	Actions *RepositoryActionsSpec `json:"actions,omitempty"`

	// Collaborators defines users with direct access to this repository.
	// Each entry references a User by name and grants a permission level.
	// +optional
	Collaborators []RepositoryCollaborator `json:"collaborators,omitempty"`

	// DeletionPolicy controls whether the external resource is deleted when the CR is deleted.
	// Defaults to Retain.
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// RepositoryCollaborator grants a User access to this repository.
type RepositoryCollaborator struct {
	// UserRef references a User resource by name.
	UserRef string `json:"userRef"`

	// Permission is the access level granted to the user.
	// +kubebuilder:validation:Enum=read;write;admin
	Permission string `json:"permission"`
}

// OwnerRef identifies the owner of a repository — either a Organization or User.
type OwnerRef struct {
	// Name of the Organization or User resource.
	Name string `json:"name"`

	// Kind is optional. If set, must be Organization or User.
	// If omitted, the controller looks up Organization first, then User.
	// +optional
	// +kubebuilder:validation:Enum=Organization;User
	Kind string `json:"kind,omitempty"`
}

// RepositoryActionsSpec configures the repository's Forgejo Actions unit.
type RepositoryActionsSpec struct {
	// Enabled turns the Actions unit on or off. Setting it to false disables
	// Actions for the repository — it does not merely stop managing the unit;
	// omit spec.actions entirely for that.
	// +kubebuilder:default=true
	Enabled bool `json:"enabled"`
}

// RepositoryStatus defines the observed state of Repository.
type RepositoryStatus struct {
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

	// ForgeRepoID is the numeric Forgejo repository ID.
	// +optional
	ForgeRepoID int64 `json:"forgeRepoID,omitempty"`

	// HTMLURL is the web URL of the Forgejo repository.
	// +optional
	HTMLURL string `json:"htmlURL,omitempty"`

	// ActionsEnabled reflects the state of the repository's Forgejo Actions unit
	// as last observed in Forgejo.
	// +optional
	ActionsEnabled bool `json:"actionsEnabled,omitempty"`

	// LastError holds the most recent error message from a failed reconciliation.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// RetryCount tracks consecutive failed reconciliation attempts.
	// +optional
	RetryCount int `json:"retryCount,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.ownerRef.name`
// +kubebuilder:printcolumn:name="Private",type=boolean,JSONPath=`.spec.private`
// +kubebuilder:printcolumn:name="Actions",type=boolean,JSONPath=`.status.actionsEnabled`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Forgejo",type=string,JSONPath=`.status.forgejoRef.name`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Repository is the Schema for the repositories API.
type Repository struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   RepositorySpec   `json:"spec,omitempty"`
	Status RepositoryStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// RepositoryList contains a list of Repository.
type RepositoryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Repository `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Repository{}, &RepositoryList{})
}

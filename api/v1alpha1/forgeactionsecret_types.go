package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ForgeActionSecretSpec defines a set of Forgejo Actions secrets and the scopes
// they are written to.
//
// Forgejo Actions secrets are write-only: the API never returns a value, so the
// operator tracks a hash per entry to detect changes and re-writes on a slow
// cadence to repair out-of-band deletions.
type ForgeActionSecretSpec struct {
	// Scopes selects where in Forgejo the secrets are created. The same set of
	// secrets is written to every listed scope.
	//
	// Forgejo has no instance-wide Actions secrets — user, organization and
	// repository are the only scopes it offers — so a value that every pipeline
	// needs is expressed by listing each organization here.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	Scopes []ForgeActionScope `json:"scopes"`

	// Secrets is the list of Actions secrets to sync into every listed scope.
	// Removing an entry deletes that secret in Forgejo.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	Secrets []ForgeActionSecretEntry `json:"secrets"`

	// DeletionPolicy controls whether the secrets are removed from Forgejo when the
	// CR is deleted. Defaults to Delete — unlike organizations or repositories, a
	// credential should not outlive the declaration that created it.
	// +optional
	// +kubebuilder:default=Delete
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// ForgeActionScope identifies the Forgejo scope that owns a set of Actions
// secrets or variables. Exactly one of the three references must be set.
// +kubebuilder:validation:XValidation:rule="[has(self.organizationRef), has(self.repositoryRef), has(self.userRef)].exists_one(x, x)",message="exactly one of organizationRef, repositoryRef or userRef must be set"
type ForgeActionScope struct {
	// OrganizationRef is the Forgejo organization that owns the entries.
	// Must match the name of a ForgeOrganization resource, or the name of an
	// organization that already exists in Forgejo.
	// +optional
	// +kubebuilder:validation:MaxLength=40
	OrganizationRef string `json:"organizationRef,omitempty"`

	// RepositoryRef is the full name of the repository (owner/name) that owns the
	// entries. The repository must have the Actions unit enabled — Forgejo answers
	// 404 on its Actions endpoints otherwise.
	// +optional
	// +kubebuilder:validation:MaxLength=141
	// +kubebuilder:validation:Pattern=`^[^/]+/[^/]+$`
	RepositoryRef string `json:"repositoryRef,omitempty"`

	// UserRef references a PlatformUser by metadata.name; the entries are created
	// in that user's personal scope. Falls back to using the value as a literal
	// Forgejo username when no such PlatformUser exists.
	// +optional
	// +kubebuilder:validation:MaxLength=40
	UserRef string `json:"userRef,omitempty"`
}

// ForgeActionSecretEntry is a single Actions secret. Exactly one of value or
// valueFrom must be set.
// +kubebuilder:validation:XValidation:rule="has(self.value) != has(self.valueFrom)",message="exactly one of value or valueFrom must be set"
type ForgeActionSecretEntry struct {
	// Name of the secret as referenced by ${{ secrets.NAME }} in a workflow.
	// Forgejo normalises names to upper case, so "my_token" becomes "MY_TOKEN".
	// +kubebuilder:validation:MaxLength=100
	// +kubebuilder:validation:Pattern=`^[A-Za-z_][A-Za-z0-9_]*$`
	Name string `json:"name"`

	// Value is an inline plaintext secret value. Prefer valueFrom — an inline
	// value is readable by anyone with read access to this CR.
	// +optional
	Value string `json:"value,omitempty"`

	// ValueFrom resolves the value from a Kubernetes Secret in the operator
	// namespace, or from a field of a PlatformUser.
	// +optional
	ValueFrom *ValueSource `json:"valueFrom,omitempty"`
}

// ForgeActionSecretStatus defines the observed state of ForgeActionSecret.
type ForgeActionSecretStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync to Forgejo.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// ScopeSummary is a short, human-readable rendering of the synced scopes for
	// the kubectl print column — the API server renders only the first match of a
	// JSONPath, so a list cannot be shown directly.
	// +optional
	ScopeSummary string `json:"scopeSummary,omitempty"`

	// SyncedScopes records what this resource currently owns in Forgejo, per scope.
	// It is the operator's only memory of what it wrote: scopes and entries that
	// disappear from the spec are deleted in Forgejo and dropped from this list.
	// +optional
	SyncedScopes []SyncedActionScope `json:"syncedScopes,omitempty"`

	// LastError holds the most recent error message from a failed reconciliation.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// RetryCount tracks consecutive failed reconciliation attempts.
	// +optional
	RetryCount int `json:"retryCount,omitempty"`
}

// SyncedActionScope records the secrets written to one Forgejo scope.
type SyncedActionScope struct {
	// Scope is the Forgejo API scope path written to ("orgs/bots",
	// "repos/bots/build", "user/automation").
	Scope string `json:"scope"`

	// Secrets are the secrets currently owned by this resource in that scope.
	// +optional
	Secrets []SyncedActionSecret `json:"secrets,omitempty"`
}

// SyncedActionSecret records one secret written to Forgejo.
type SyncedActionSecret struct {
	// Name of the secret in Forgejo.
	Name string `json:"name"`

	// Hash is a short digest of the value last written. Forgejo never returns
	// secret values, so this is the only way to detect a changed value.
	Hash string `json:"hash"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Scopes",type=string,JSONPath=`.status.scopeSummary`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ForgeActionSecret is the Schema for the forgeactionsecrets API.
type ForgeActionSecret struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgeActionSecretSpec   `json:"spec,omitempty"`
	Status ForgeActionSecretStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgeActionSecretList contains a list of ForgeActionSecret.
type ForgeActionSecretList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ForgeActionSecret `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ForgeActionSecret{}, &ForgeActionSecretList{})
}

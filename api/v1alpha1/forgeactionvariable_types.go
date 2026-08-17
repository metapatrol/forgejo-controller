package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ForgeActionVariableSpec defines a set of Forgejo Actions variables and the
// scopes they are written to.
//
// Variables are the non-secret half of Forgejo Actions configuration
// (`${{ vars.NAME }}`): their values are readable through the API and shown in
// plain text in job logs. Anything sensitive belongs in a ForgeActionSecret.
type ForgeActionVariableSpec struct {
	// Scopes selects where in Forgejo the variables are created. The same set of
	// variables is written to every listed scope.
	//
	// Forgejo has no instance-wide Actions variables — user, organization and
	// repository are the only scopes it offers.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	Scopes []ForgeActionScope `json:"scopes"`

	// Variables is the list of Actions variables to sync into every listed scope.
	// Removing an entry deletes that variable in Forgejo.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	Variables []ForgeActionVariableEntry `json:"variables"`

	// DeletionPolicy controls whether the variables are removed from Forgejo when
	// the CR is deleted. Defaults to Delete.
	// +optional
	// +kubebuilder:default=Delete
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// ForgeActionVariableEntry is a single Actions variable. Exactly one of value or
// valueFrom must be set.
// +kubebuilder:validation:XValidation:rule="has(self.value) != has(self.valueFrom)",message="exactly one of value or valueFrom must be set"
type ForgeActionVariableEntry struct {
	// Name of the variable as referenced by ${{ vars.NAME }} in a workflow.
	// Forgejo normalises names to upper case, so "region" becomes "REGION".
	// +kubebuilder:validation:MaxLength=100
	// +kubebuilder:validation:Pattern=`^[A-Za-z_][A-Za-z0-9_]*$`
	Name string `json:"name"`

	// Value is an inline value. This is the common case: variables are not
	// sensitive, so keeping them next to the declaration is a feature.
	// +optional
	// +kubebuilder:validation:MaxLength=4096
	Value string `json:"value,omitempty"`

	// ValueFrom resolves the value from a ConfigMap in the operator namespace or
	// from a field of a PlatformUser. There is deliberately no secretRef — a value
	// that must not be readable belongs in a ForgeActionSecret.
	// +optional
	ValueFrom *VariableValueSource `json:"valueFrom,omitempty"`
}

// VariableValueSource specifies a non-secret source for a variable value.
// +kubebuilder:validation:XValidation:rule="has(self.configMapRef) != has(self.platformUserRef)",message="exactly one of configMapRef or platformUserRef must be set"
type VariableValueSource struct {
	// ConfigMapRef resolves the value from a ConfigMap in the operator namespace.
	// +optional
	ConfigMapRef *corev1.ConfigMapKeySelector `json:"configMapRef,omitempty"`

	// PlatformUserRef resolves the value from a field of a PlatformUser CR.
	// +optional
	PlatformUserRef *PlatformUserField `json:"platformUserRef,omitempty"`
}

// ForgeActionVariableStatus defines the observed state of ForgeActionVariable.
type ForgeActionVariableStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync to Forgejo.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// ScopeSummary is a short rendering of the synced scopes for the kubectl print
	// column — the API server renders only the first match of a JSONPath, so a
	// list cannot be shown directly.
	// +optional
	ScopeSummary string `json:"scopeSummary,omitempty"`

	// SyncedScopes records what this resource currently owns in Forgejo, per
	// scope. Variables that disappear from the spec are deleted in Forgejo and
	// dropped from this list.
	// +optional
	SyncedScopes []SyncedVariableScope `json:"syncedScopes,omitempty"`

	// LastError holds the most recent error message from a failed reconciliation.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// RetryCount tracks consecutive failed reconciliation attempts.
	// +optional
	RetryCount int `json:"retryCount,omitempty"`
}

// SyncedVariableScope records the variables written to one Forgejo scope.
// Unlike secrets, no value hash is needed: Forgejo returns variable values, so
// the controller compares against the real thing on every sync.
type SyncedVariableScope struct {
	// Scope is the Forgejo API scope path written to ("orgs/bots",
	// "repos/bots/build", "user/automation").
	Scope string `json:"scope"`

	// Variables are the variable names currently owned by this resource in that
	// scope.
	// +optional
	Variables []string `json:"variables,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Scopes",type=string,JSONPath=`.status.scopeSummary`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ForgeActionVariable is the Schema for the forgeactionvariables API.
type ForgeActionVariable struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgeActionVariableSpec   `json:"spec,omitempty"`
	Status ForgeActionVariableStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgeActionVariableList contains a list of ForgeActionVariable.
type ForgeActionVariableList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ForgeActionVariable `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ForgeActionVariable{}, &ForgeActionVariableList{})
}

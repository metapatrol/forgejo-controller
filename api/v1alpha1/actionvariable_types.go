package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ActionVariableSpec defines a set of Forgejo Actions variables and the
// scopes they are written to.
//
// Variables are the non-secret half of Forgejo Actions configuration
// (`${{ vars.NAME }}`): their values are readable through the API and shown in
// plain text in job logs. Anything sensitive belongs in a ActionSecret.
type ActionVariableSpec struct {
	// ForgejoRef names the instance this resource belongs to. Leave it out and
	// the Forgejo marked spec.default is used — but only when exactly one is,
	// and the choice is then recorded in status.forgejoRef and never re-made.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// Scopes selects where in Forgejo the variables are created. The same set of
	// variables is written to every listed scope.
	//
	// Forgejo has no instance-wide Actions variables — user, organization and
	// repository are the only scopes it offers.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	Scopes []ActionScope `json:"scopes"`

	// Variables is the list of Actions variables to sync into every listed scope.
	// Removing an entry deletes that variable in Forgejo.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	Variables []ActionVariableEntry `json:"variables"`

	// DeletionPolicy controls whether the variables are removed from Forgejo when
	// the CR is deleted. Defaults to Delete.
	// +optional
	// +kubebuilder:default=Delete
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// ActionVariableEntry is a single Actions variable. Exactly one of value or
// valueFrom must be set.
// +kubebuilder:validation:XValidation:rule="has(self.value) != has(self.valueFrom)",message="exactly one of value or valueFrom must be set"
type ActionVariableEntry struct {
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

	// ValueFrom resolves the value from a ConfigMap in the controller namespace or
	// from a field of a User. There is deliberately no secretRef — a value
	// that must not be readable belongs in a ActionSecret.
	// +optional
	ValueFrom *VariableValueSource `json:"valueFrom,omitempty"`
}

// VariableValueSource specifies a non-secret source for a variable value.
// +kubebuilder:validation:XValidation:rule="has(self.configMapRef) != has(self.userRef)",message="exactly one of configMapRef or userRef must be set"
type VariableValueSource struct {
	// ConfigMapRef resolves the value from a ConfigMap in the controller namespace.
	// +optional
	ConfigMapRef *corev1.ConfigMapKeySelector `json:"configMapRef,omitempty"`

	// UserRef resolves the value from a field of a User CR.
	// +optional
	UserRef *UserField `json:"userRef,omitempty"`
}

// ActionVariableStatus defines the observed state of ActionVariable.
type ActionVariableStatus struct {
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
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Scopes",type=string,JSONPath=`.status.scopeSummary`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Forgejo",type=string,JSONPath=`.status.forgejoRef.name`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ActionVariable is the Schema for the actionvariables API.
type ActionVariable struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ActionVariableSpec   `json:"spec,omitempty"`
	Status ActionVariableStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ActionVariableList contains a list of ActionVariable.
type ActionVariableList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ActionVariable `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ActionVariable{}, &ActionVariableList{})
}

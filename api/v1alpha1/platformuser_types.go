package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PlatformUserSpec defines the desired state of a platform user identity.
type PlatformUserSpec struct {
	// Username is the login name used across all integrated services.
	Username string `json:"username"`

	// Email is the user's email address.
	// +kubebuilder:validation:Format=email
	Email string `json:"email"`

	// FullName is the display name of the user.
	// +optional
	FullName string `json:"fullName,omitempty"`

	// SSHPublicKey is an optional SSH public key to register for the user in Forgejo.
	// +optional
	SSHPublicKey string `json:"sshPublicKey,omitempty"`

	// ServiceAccount indicates whether this user is a service/bot account.
	// +optional
	ServiceAccount bool `json:"serviceAccount,omitempty"`

	// DeletionPolicy controls whether the external resources (e.g. Forgejo user)
	// are cleaned up when the CR is deleted. Defaults to Retain.
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// PlatformUserStatus defines the observed state of PlatformUser.
type PlatformUserStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// ForgeUserCreated indicates whether the Forgejo user was created by this operator.
	// +optional
	ForgeUserCreated bool `json:"forgeUserCreated,omitempty"`

	// LastError holds the most recent error message from a failed reconciliation.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// RegistryKeyID is the UUID of the Zot API key created for this user.
	// Used to revoke the key on deletion.
	// +optional
	RegistryKeyID string `json:"registryKeyID,omitempty"`

	// RegistrySecretName is the name of the Kubernetes Secret holding the registry credentials.
	// +optional
	RegistrySecretName string `json:"registrySecretName,omitempty"`

	// RetryCount tracks consecutive failed reconciliation attempts.
	// +optional
	RetryCount int `json:"retryCount,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Username",type=string,JSONPath=`.spec.username`
// +kubebuilder:printcolumn:name="Email",type=string,JSONPath=`.spec.email`
// +kubebuilder:printcolumn:name="ServiceAccount",type=boolean,JSONPath=`.spec.serviceAccount`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// PlatformUser is the Schema for the platformusers API.
type PlatformUser struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   PlatformUserSpec   `json:"spec,omitempty"`
	Status PlatformUserStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// PlatformUserList contains a list of PlatformUser.
type PlatformUserList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []PlatformUser `json:"items"`
}

func init() {
	SchemeBuilder.Register(&PlatformUser{}, &PlatformUserList{})
}

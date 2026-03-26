package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PlatformSpec defines the desired state of Platform.
// Platform is a cluster-scoped singleton (name: "default") that holds
// connection details for all integrated services.
type PlatformSpec struct {
	// Forgejo holds connection details for the Forgejo git hosting instance.
	Forgejo ForgejoConfig `json:"forgejo"`

	// Woodpecker holds connection details for the Woodpecker CI instance.
	Woodpecker WoodpeckerConfig `json:"woodpecker"`

	// Registry holds connection details for the Zot OCI registry instance.
	// When configured, the operator provisions registry API keys for each PlatformUser
	// and sets Woodpecker global secrets for CI pipeline access.
	// +optional
	Registry *RegistryConfig `json:"registry,omitempty"`
}

// ForgejoConfig holds connection details for a Forgejo instance.
// Exactly one of tokenSecretRef or credentialsSecretRef must be set.
type ForgejoConfig struct {
	// URL is the base URL of the Forgejo instance (e.g. https://forgejo.example.com).
	// +kubebuilder:validation:Format=uri
	URL string `json:"url"`

	// TokenSecretRef references a Kubernetes Secret containing the admin API token.
	// +optional
	TokenSecretRef *corev1.SecretKeySelector `json:"tokenSecretRef,omitempty"`

	// CredentialsSecretRef references a Kubernetes Secret containing username and password
	// for basic authentication. The secret must have "username" and "password" keys.
	// +optional
	CredentialsSecretRef *corev1.SecretKeySelector `json:"credentialsSecretRef,omitempty"`

	// Insecure skips TLS verification. Only for internal CAs.
	// +optional
	Insecure bool `json:"insecure,omitempty"`
}

// WoodpeckerConfig holds connection details for a Woodpecker CI instance.
type WoodpeckerConfig struct {
	// URL is the base URL of the Woodpecker instance (e.g. https://woodpecker.example.com).
	// +kubebuilder:validation:Format=uri
	URL string `json:"url"`

	// TokenSecretRef references a Kubernetes Secret containing the admin API token.
	TokenSecretRef corev1.SecretKeySelector `json:"tokenSecretRef"`

	// Insecure skips TLS verification. Only for internal CAs.
	// +optional
	Insecure bool `json:"insecure,omitempty"`
}

// RegistryConfig holds connection details for a Zot OCI registry instance.
type RegistryConfig struct {
	// URL is the base URL of the Zot registry (e.g. https://registry.example.com).
	// +kubebuilder:validation:Format=uri
	URL string `json:"url"`

	// AdminUsername is the username of the Zot admin account used to manage API keys.
	// Defaults to "admin" if not specified.
	// +optional
	// +kubebuilder:default=admin
	AdminUsername string `json:"adminUsername,omitempty"`

	// AdminSecretRef references a Kubernetes Secret containing the Zot admin API key.
	AdminSecretRef corev1.SecretKeySelector `json:"adminSecretRef"`

	// Insecure skips TLS verification. Only for internal CAs.
	// +optional
	Insecure bool `json:"insecure,omitempty"`
}

// PlatformStatus defines the observed state of Platform.
type PlatformStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the Platform's state.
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
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Platform is the Schema for the platforms API.
// It is a cluster-scoped singleton (use name "default").
type Platform struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   PlatformSpec   `json:"spec,omitempty"`
	Status PlatformStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// PlatformList contains a list of Platform.
type PlatformList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Platform `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Platform{}, &PlatformList{})
}

package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ForgeWebhookSpec defines the desired state of a Forgejo webhook.
type ForgeWebhookSpec struct {
	// OwnerRef identifies the org that owns this webhook (for org-level webhooks).
	// Mutually exclusive with RepositoryRef.
	// +optional
	OwnerRef *OwnerRef `json:"ownerRef,omitempty"`

	// RepositoryRef is the full name (owner/repo) for repo-level webhooks.
	// Mutually exclusive with OwnerRef.
	// +optional
	RepositoryRef string `json:"repositoryRef,omitempty"`

	// URL is the webhook target URL.
	URL string `json:"url"`

	// ContentType is the payload format: json or form.
	// +optional
	// +kubebuilder:default=json
	// +kubebuilder:validation:Enum=json;form
	ContentType string `json:"contentType,omitempty"`

	// Events is the list of Forgejo events that trigger this webhook.
	// If empty, defaults to push.
	// +optional
	Events []string `json:"events,omitempty"`

	// Active controls whether the webhook is enabled.
	// +optional
	// +kubebuilder:default=true
	Active bool `json:"active,omitempty"`

	// SecretRef references a K8s Secret containing the webhook secret token.
	// +optional
	SecretRef *corev1.SecretKeySelector `json:"secretRef,omitempty"`
}

// ForgeWebhookStatus defines the observed state of ForgeWebhook.
type ForgeWebhookStatus struct {
	// Phase is the current lifecycle phase.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// HookID is the Forgejo webhook ID.
	// +optional
	HookID int64 `json:"hookID,omitempty"`

	// LastError holds the most recent error message.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// RetryCount tracks consecutive failed reconciliation attempts.
	// +optional
	RetryCount int `json:"retryCount,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="URL",type=string,JSONPath=`.spec.url`
// +kubebuilder:printcolumn:name="Active",type=boolean,JSONPath=`.spec.active`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ForgeWebhook is the Schema for the forgewebhooks API.
type ForgeWebhook struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgeWebhookSpec   `json:"spec,omitempty"`
	Status ForgeWebhookStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgeWebhookList contains a list of ForgeWebhook.
type ForgeWebhookList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ForgeWebhook `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ForgeWebhook{}, &ForgeWebhookList{})
}

package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// WebhookSpec defines the desired state of a Forgejo webhook.
// +kubebuilder:validation:XValidation:rule="!has(self.system) || !self.system || (!has(self.ownerRef) && (!has(self.repositoryRef) || size(self.repositoryRef) == 0))",message="system excludes ownerRef and repositoryRef"
// +kubebuilder:validation:XValidation:rule="!has(self.events) || !self.events.exists(e, e == '*') || size(self.events) == 1",message="\"*\" stands for every event and cannot be combined with others"
type WebhookSpec struct {
	// ForgejoRef names the instance this resource belongs to. Leave it out and
	// the Forgejo marked spec.default is used — but only when exactly one is,
	// and the choice is then recorded in status.forgejoRef and never re-made.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// OwnerRef identifies the org that owns this webhook (for org-level webhooks).
	// Mutually exclusive with RepositoryRef.
	// +optional
	OwnerRef *OwnerRef `json:"ownerRef,omitempty"`

	// RepositoryRef is the full name (owner/repo) for repo-level webhooks.
	// Mutually exclusive with OwnerRef.
	// +optional
	RepositoryRef string `json:"repositoryRef,omitempty"`

	// System makes this an instance-wide hook: it fires for every repository
	// on the Forgejo, those owned by users included, and for repositories
	// created later. It excludes ownerRef and repositoryRef, and needs the
	// controller's token to be an administrator's.
	//
	// Forgejo also has "default" hooks, which are copied into each repository
	// created after them and never reach the existing ones. This is not one of
	// those.
	// +optional
	System bool `json:"system,omitempty"`

	// URL is the webhook target URL.
	URL string `json:"url"`

	// ContentType is the payload format: json or form.
	// +optional
	// +kubebuilder:default=json
	// +kubebuilder:validation:Enum=json;form
	ContentType string `json:"contentType,omitempty"`

	// Events is the list of Forgejo events that trigger this webhook.
	// If empty, defaults to push. ["*"] is every event the controller knows,
	// listed out for Forgejo — which itself has no "all" through its API and
	// would read "*" as no event at all.
	// +optional
	Events []string `json:"events,omitempty"`

	// Active controls whether the webhook is enabled.
	// +optional
	// +kubebuilder:default=true
	Active bool `json:"active,omitempty"`

	// Type is the hook flavour. "forgejo" and "gitea" post Forgejo's own payload;
	// the others post what that service expects. Defaults to gitea, which is what
	// every hook was before this field existed.
	// +optional
	// +kubebuilder:validation:Enum=gitea;forgejo;slack;discord;dingtalk;telegram;msteams;feishu;matrix;wechatwork;packagist
	Type string `json:"type,omitempty"`

	// BranchFilter limits which branches fire the hook — a glob, such as "main"
	// or "release/*". Empty means every branch.
	// +optional
	BranchFilter string `json:"branchFilter,omitempty"`

	// AuthorizationHeaderRef resolves the value sent verbatim as the hook's
	// Authorization header. It is a credential, so it comes from a Secret in this
	// resource's own namespace rather than from the manifest.
	// +optional
	AuthorizationHeaderRef *corev1.SecretKeySelector `json:"authorizationHeaderRef,omitempty"`

	// SecretRef references a K8s Secret containing the webhook secret token.
	// +optional
	SecretRef *corev1.SecretKeySelector `json:"secretRef,omitempty"`
}

// WebhookStatus defines the observed state of Webhook.
type WebhookStatus struct {
	// ForgejoRef is the instance this resource is bound to, resolved once and
	// then authoritative. It is not re-derived: a default that changes later
	// must not silently move a bound resource to another instance.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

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
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="URL",type=string,JSONPath=`.spec.url`
// +kubebuilder:printcolumn:name="Active",type=boolean,JSONPath=`.spec.active`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Forgejo",type=string,JSONPath=`.status.forgejoRef.name`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Webhook is the Schema for the webhooks API.
type Webhook struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   WebhookSpec   `json:"spec,omitempty"`
	Status WebhookStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// WebhookList contains a list of Webhook.
type WebhookList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Webhook `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Webhook{}, &WebhookList{})
}

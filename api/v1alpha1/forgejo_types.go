package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ForgejoSpec is the connection to one Forgejo instance.
// Exactly one of tokenSecretRef or credentialsSecretRef must be set.
type ForgejoSpec struct {
	// URL is the base URL of the Forgejo instance (e.g. https://forgejo.example.com).
	// +kubebuilder:validation:Format=uri
	URL string `json:"url"`

	// PublicURL is the address a browser reaches this instance at, when that is
	// not spec.url.
	//
	// It governs one thing: the OIDC endpoints an OAuthApplication writes into
	// its Secret — issuer, authorization, token, userinfo, jwks and discovery.
	// A user agent follows those, so they have to be resolvable outside the
	// cluster, while spec.url is the address the controller's own API traffic
	// takes and is better off staying internal: no ingress hairpin, no gateway
	// route timeout, no private CA to trust in the controller's namespace.
	//
	// Unset means the two are the same address, which is the ordinary case.
	// +optional
	// +kubebuilder:validation:Format=uri
	PublicURL string `json:"publicURL,omitempty"`

	// TokenSecretRef references a Kubernetes Secret containing the admin API token.
	// +optional
	TokenSecretRef *corev1.SecretKeySelector `json:"tokenSecretRef,omitempty"`

	// CredentialsSecretRef names the Secret holding the account this controller
	// authenticates as, and the keys the two halves live under.
	// +optional
	CredentialsSecretRef *CredentialsSecretRef `json:"credentialsSecretRef,omitempty"`

	// Insecure skips TLS verification. Only for internal CAs.
	// +optional
	Insecure bool `json:"insecure,omitempty"`

	// Default marks this instance as the one resources bind to when they name
	// none. At most one Forgejo in the cluster may set it; with more than one,
	// none of them serves as the default and all are marked in conflict.
	// +optional
	Default bool `json:"default,omitempty"`

	// AllowedFrom restricts which namespaces may bind to this instance.
	// Absent means every namespace may.
	// +optional
	AllowedFrom *AllowedFrom `json:"allowedFrom,omitempty"`
}

// AllowedFrom restricts which namespaces may bind to a Forgejo.
//
// Absent means open, which deliberately inverts the Gateway API's default of
// permitting only the Gateway's own namespace. The assumption being encoded is
// that whoever administers the cluster also administers the forge — true for a
// self-hosted instance, and false the moment it is not. Anyone tightening this
// is changing that assumption, not just a default.
type AllowedFrom struct {
	// NamespaceSelector selects the namespaces allowed to bind. An empty
	// selector matches every namespace; leaving the field out does the same.
	// +optional
	NamespaceSelector *metav1.LabelSelector `json:"namespaceSelector,omitempty"`
}

// ForgejoStatus defines the observed state of Forgejo.
type ForgejoStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the Forgejo's state.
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

	// Attached counts the resources bound to this instance, the way a Gateway
	// reports attachedRoutes. It answers "is anything using this?" without
	// listing nine kinds by hand, which is the question asked before deleting a
	// Forgejo and the one hardest to answer otherwise.
	// +optional
	Attached int `json:"attached,omitempty"`
}

// +kubebuilder:object:root=true
// The plural has to be spelled out: the default pluraliser turns Forgejo into
// "forgejoes".
// +kubebuilder:resource:path=forgejos
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Attached",type=integer,JSONPath=`.status.attached`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Forgejo is the Schema for the forgejos API.
// It is a cluster-scoped singleton (use name "default").
type Forgejo struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgejoSpec   `json:"spec,omitempty"`
	Status ForgejoStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgejoList contains a list of Forgejo.
type ForgejoList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Forgejo `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Forgejo{}, &ForgejoList{})
}

// CredentialsSecretRef points at a Secret holding a username and a password.
//
// It is not a SecretKeySelector, which this field used to be. That type names
// exactly one key, and credentials are two — so its required `key` had to be
// filled in and was then ignored, while the reader looked for "username" and
// "password" regardless. A Secret that named them otherwise produced an error
// about a key nobody had written.
type CredentialsSecretRef struct {
	// Name of the Secret, resolved in this resource's own namespace.
	Name string `json:"name"`

	// UsernameKey is the data key holding the account name.
	// +optional
	// +kubebuilder:default=username
	UsernameKey string `json:"usernameKey,omitempty"`

	// PasswordKey is the data key holding the password.
	// +optional
	// +kubebuilder:default=password
	PasswordKey string `json:"passwordKey,omitempty"`

	// Key is what this field was called while it was a SecretKeySelector, kept
	// because dropping it is not a quiet change: an unknown field is refused
	// outright, both by kubectl and by the server-side apply Flux uses
	// (".spec.credentialsSecretRef.key: field not declared in schema"), so every
	// manifest written against the old shape would stop applying at once.
	//
	// It names the password key, which is what it always looked like it did and
	// never actually did. PasswordKey wins when both are set. Prefer that one;
	// this exists to keep existing manifests applying, not to be written.
	// +optional
	Key string `json:"key,omitempty"`
}

// Keys returns the two data keys to read, filling in the defaults for an object
// stored before they existed — a schema default reaches objects the API server
// serves, not a struct some test built by hand.
func (r *CredentialsSecretRef) Keys() (username, password string) {
	username, password = r.UsernameKey, r.PasswordKey
	if password == "" {
		password = r.Key
	}
	if username == "" {
		username = "username"
	}
	if password == "" {
		password = "password"
	}
	return username, password
}

// BrowserURL is the address to hand to a user agent: spec.publicURL when it is
// set, spec.url otherwise.
func (f *Forgejo) BrowserURL() string {
	if f.Spec.PublicURL != "" {
		return f.Spec.PublicURL
	}
	return f.Spec.URL
}

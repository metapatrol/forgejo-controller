package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ForgeOAuthApplicationSpec defines a Forgejo OAuth2 application — the client
// registration that lets another service authenticate its users against Forgejo
// via OAuth2/OIDC (Grafana, oauth2-proxy, Woodpecker, …).
//
// Forgejo hands out the client secret exactly once, in the response to the
// create and update calls; reads return it empty. The operator therefore stores
// the credentials in a Kubernetes Secret and treats that Secret as the only copy.
// Because Forgejo regenerates the secret on every update, the operator only
// updates the application when the spec actually drifts from what Forgejo holds,
// or when the Secret has gone missing — a steady-state reconcile never rotates.
type ForgeOAuthApplicationSpec struct {
	// Name is the application name as shown in Forgejo. Defaults to metadata.name.
	//
	// Forgejo does not enforce unique application names, but the operator adopts
	// an existing application by matching on this name, so it must be unique
	// within the account the operator authenticates as.
	// +optional
	// +kubebuilder:validation:MaxLength=255
	Name string `json:"name,omitempty"`

	// RedirectURIs is the set of allowed OAuth2 callback URLs. Forgejo rejects an
	// authorization request whose redirect_uri is not listed here.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	RedirectURIs []string `json:"redirectURIs"`

	// ConfidentialClient marks the client as able to keep a secret, which is the
	// case for anything running server-side. Set it to false for public clients
	// (single-page apps, CLIs, mobile apps) that authenticate with PKCE instead —
	// Forgejo then skips the client secret check.
	// +optional
	// +kubebuilder:default=true
	ConfidentialClient *bool `json:"confidentialClient,omitempty"`

	// SecretRef configures where the operator stores the client credentials.
	// Defaults to a Secret named "<metadata.name>-oauth" in the operator namespace.
	//
	// The Secret always carries the same keys: clientID, clientSecret, issuer,
	// authorizationURL, tokenURL, userinfoURL, jwksURL and discoveryURL. Deleting
	// it makes the operator rotate the client secret and write a fresh one.
	// +optional
	SecretRef *OAuthApplicationSecretRef `json:"secretRef,omitempty"`

	// DeletionPolicy controls whether the application is removed from Forgejo when
	// the CR is deleted. Defaults to Delete — a client registration is a
	// credential and should not outlive the declaration that created it.
	// +optional
	// +kubebuilder:default=Delete
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// OAuthApplicationSecretRef names the Kubernetes Secret that receives the
// client credentials.
type OAuthApplicationSecretRef struct {
	// Name of the Secret in the operator's namespace. The operator creates and
	// owns it; an existing Secret of the same name is overwritten.
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name"`
}

// ForgeOAuthApplicationStatus defines the observed state of ForgeOAuthApplication.
type ForgeOAuthApplicationStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync to Forgejo.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// ApplicationID is the numeric Forgejo application ID. It is the operator's
	// handle for updates and deletion; losing it falls back to a lookup by name.
	// +optional
	ApplicationID int64 `json:"applicationID,omitempty"`

	// ClientID is the public OAuth2 client identifier. It is not a secret and is
	// mirrored here so consumers can read it without opening the Secret.
	// +optional
	ClientID string `json:"clientID,omitempty"`

	// SecretName is the Secret holding the client credentials.
	// +optional
	SecretName string `json:"secretName,omitempty"`

	// ClientSecretRotatedAt records when the client secret was last regenerated.
	// Every rotation invalidates the previous secret in Forgejo immediately, so
	// consumers must be restarted or reloaded after this timestamp changes.
	// +optional
	ClientSecretRotatedAt *metav1.Time `json:"clientSecretRotatedAt,omitempty"`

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
// +kubebuilder:printcolumn:name="ClientID",type=string,JSONPath=`.status.clientID`
// +kubebuilder:printcolumn:name="Secret",type=string,JSONPath=`.status.secretName`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ForgeOAuthApplication is the Schema for the forgeoauthapplications API.
type ForgeOAuthApplication struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgeOAuthApplicationSpec   `json:"spec,omitempty"`
	Status ForgeOAuthApplicationStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgeOAuthApplicationList contains a list of ForgeOAuthApplication.
type ForgeOAuthApplicationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ForgeOAuthApplication `json:"items"`
}

// ApplicationName returns the Forgejo-facing application name, defaulting to the
// resource name when spec.name is omitted.
func (a *ForgeOAuthApplication) ApplicationName() string {
	if a.Spec.Name != "" {
		return a.Spec.Name
	}
	return a.Name
}

// IsConfidentialClient reports the desired confidential-client flag, defaulting
// to true for resources created before the field carried a CRD default.
func (a *ForgeOAuthApplication) IsConfidentialClient() bool {
	return a.Spec.ConfidentialClient == nil || *a.Spec.ConfidentialClient
}

func init() {
	SchemeBuilder.Register(&ForgeOAuthApplication{}, &ForgeOAuthApplicationList{})
}

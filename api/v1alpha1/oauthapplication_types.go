package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// OAuthApplicationSpec defines a Forgejo OAuth2 application — the client
// registration that lets another service authenticate its users against Forgejo
// via OAuth2/OIDC (Grafana, oauth2-proxy, Envoy Gateway, …).
//
// Forgejo hands out the client secret exactly once, in the response to the
// create and update calls; reads return it empty. The controller therefore stores
// the credentials in a Kubernetes Secret and treats that Secret as the only copy.
// Because Forgejo regenerates the secret on every update, the controller only
// updates the application when the spec actually drifts from what Forgejo holds,
// or when the Secret has gone missing — a steady-state reconcile never rotates.
type OAuthApplicationSpec struct {
	// ForgejoRef names the instance this resource belongs to. Leave it out and
	// the Forgejo marked spec.default is used — but only when exactly one is,
	// and the choice is then recorded in status.forgejoRef and never re-made.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// Name is the application name as shown in Forgejo. Defaults to metadata.name.
	//
	// Forgejo does not enforce unique application names, but the controller adopts
	// an existing application by matching on this name, so it must be unique
	// within the account the controller authenticates as.
	// +optional
	// +kubebuilder:validation:MaxLength=255
	Name string `json:"name,omitempty"`

	// OwnerRef binds the application to a User instead of the account the
	// controller authenticates as. Without it the owner is whichever account
	// Forgejo.spec.forgejo happens to name, which makes ownership an accident of
	// the controller's credentials: point them at a different admin and the
	// controller stops seeing its own applications and creates duplicates.
	//
	// Forgejo has no instance-wide application API — the global applications of
	// the admin UI carry uid 0 and are neither listed nor writable through the
	// API — so a dedicated service account is as close to "not owned by a person"
	// as the API allows. The controller reaches the account through the Sudo
	// header with its own admin credentials; the referenced user needs no stored
	// password.
	// +optional
	OwnerRef *OAuthApplicationOwnerRef `json:"ownerRef,omitempty"`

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

	// SecretRef configures where the controller stores the client credentials and
	// under which data keys. Defaults to a Secret named "<metadata.name>-oauth"
	// in the controller namespace, carrying the keys clientID, clientSecret,
	// issuer, authorizationURL, tokenURL, userinfoURL, jwksURL and discoveryURL.
	//
	// Deleting the Secret makes the controller rotate the client secret and write a
	// fresh one.
	// +optional
	SecretRef *OAuthApplicationSecretRef `json:"secretRef,omitempty"`

	// DeletionPolicy controls whether the application is removed from Forgejo when
	// the CR is deleted. Defaults to Delete — a client registration is a
	// credential and should not outlive the declaration that created it.
	// +optional
	// +kubebuilder:default=Delete
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// OAuthApplicationOwnerRef selects the Forgejo account that owns the application.
type OAuthApplicationOwnerRef struct {
	// Name of a User resource. Its spec.username is the Forgejo account
	// the application is created under.
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name"`
}

// OAuthApplicationSecretRef names the Kubernetes Secret that receives the
// client credentials and, optionally, remaps its data keys.
type OAuthApplicationSecretRef struct {
	// Name of the Secret. The controller creates and owns it. An existing Secret
	// of that name is only rewritten when it was written for this application;
	// any other is refused, and the application goes to Error. Defaults to
	// "<metadata.name>-oauth".
	// +optional
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name,omitempty"`

	// Namespace the Secret is written to. Defaults to the OAuthApplication's
	// own namespace. Point it at the consumer's namespace to save a
	// ReferenceGrant.
	//
	// The Secret carries an owner label rather than an ownerReference, so
	// deletionPolicy keeps deciding its fate in any namespace: Delete removes it
	// with the application, Retain leaves it behind for the client that still
	// uses it.
	// +optional
	// +kubebuilder:validation:MaxLength=63
	Namespace string `json:"namespace,omitempty"`

	// Keys overrides individual data keys in the generated Secret. Each entry
	// that is left out keeps its default name.
	//
	// Consumers that read a Secret through a bare reference — Envoy Gateway's
	// SecurityPolicy oidc.clientIDRef and oidc.clientSecret are SecretObjectRefs
	// with no key field, and expect client-id and client-secret — cannot adapt to
	// the controller's spelling, so the controller adapts to theirs.
	// +optional
	Keys *OAuthApplicationSecretKeys `json:"keys,omitempty"`
}

// OAuthApplicationSecretKeys remaps the data keys of the generated Secret. An
// empty field keeps the default key name; every configured name must be a valid
// Secret data key and the resulting names must not collide.
type OAuthApplicationSecretKeys struct {
	// ClientID overrides the key holding the OAuth2 client ID. Default "clientID".
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[-._a-zA-Z0-9]+$`
	ClientID string `json:"clientID,omitempty"`

	// ClientSecret overrides the key holding the OAuth2 client secret.
	// Default "clientSecret".
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[-._a-zA-Z0-9]+$`
	ClientSecret string `json:"clientSecret,omitempty"`

	// Issuer overrides the key holding the Forgejo base URL. Default "issuer".
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[-._a-zA-Z0-9]+$`
	Issuer string `json:"issuer,omitempty"`

	// AuthorizationURL overrides the authorization endpoint key.
	// Default "authorizationURL".
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[-._a-zA-Z0-9]+$`
	AuthorizationURL string `json:"authorizationURL,omitempty"`

	// TokenURL overrides the token endpoint key. Default "tokenURL".
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[-._a-zA-Z0-9]+$`
	TokenURL string `json:"tokenURL,omitempty"`

	// UserinfoURL overrides the userinfo endpoint key. Default "userinfoURL".
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[-._a-zA-Z0-9]+$`
	UserinfoURL string `json:"userinfoURL,omitempty"`

	// JWKSURL overrides the JWKS endpoint key. Default "jwksURL".
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[-._a-zA-Z0-9]+$`
	JWKSURL string `json:"jwksURL,omitempty"`

	// DiscoveryURL overrides the discovery document key. Default "discoveryURL".
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[-._a-zA-Z0-9]+$`
	DiscoveryURL string `json:"discoveryURL,omitempty"`
}

// OAuthApplicationStatus defines the observed state of OAuthApplication.
type OAuthApplicationStatus struct {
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

	// Owner is the Forgejo account the application currently belongs to; empty
	// means the account the controller authenticates as. Retargeting spec.ownerRef
	// is not an update Forgejo supports, so the controller recreates the
	// application under the new owner and removes the old one.
	// +optional
	Owner string `json:"owner,omitempty"`

	// ApplicationID is the numeric Forgejo application ID. It is the controller's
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

	// SecretNamespace is the namespace that Secret lives in.
	// +optional
	SecretNamespace string `json:"secretNamespace,omitempty"`

	// SecretKeys records the credential key names last written. Renaming a key in
	// the spec then carries the stored client secret over to the new name instead
	// of reading as a loss and rotating.
	// +optional
	SecretKeys *ObservedOAuthSecretKeys `json:"secretKeys,omitempty"`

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
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Owner",type=string,JSONPath=`.status.owner`
// +kubebuilder:printcolumn:name="ClientID",type=string,JSONPath=`.status.clientID`
// +kubebuilder:printcolumn:name="Secret",type=string,JSONPath=`.status.secretName`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Forgejo",type=string,JSONPath=`.status.forgejoRef.name`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// OAuthApplication is the Schema for the oauthapplications API.
type OAuthApplication struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   OAuthApplicationSpec   `json:"spec,omitempty"`
	Status OAuthApplicationStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// OAuthApplicationList contains a list of OAuthApplication.
type OAuthApplicationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []OAuthApplication `json:"items"`
}

// ObservedOAuthSecretKeys records the credential key names the controller wrote in
// its last successful reconcile.
type ObservedOAuthSecretKeys struct {
	// ClientID is the key the client ID was written under.
	// +optional
	ClientID string `json:"clientID,omitempty"`

	// ClientSecret is the key the client secret was written under.
	// +optional
	ClientSecret string `json:"clientSecret,omitempty"`
}

// ApplicationName returns the Forgejo-facing application name, defaulting to the
// resource name when spec.name is omitted.
func (a *OAuthApplication) ApplicationName() string {
	if a.Spec.Name != "" {
		return a.Spec.Name
	}
	return a.Name
}

// IsConfidentialClient reports the desired confidential-client flag, defaulting
// to true for resources created before the field carried a CRD default.
func (a *OAuthApplication) IsConfidentialClient() bool {
	return a.Spec.ConfidentialClient == nil || *a.Spec.ConfidentialClient
}

func init() {
	SchemeBuilder.Register(&OAuthApplication{}, &OAuthApplicationList{})
}

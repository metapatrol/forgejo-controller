package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// UserSpec defines the desired state of a forgejo user identity.
type UserSpec struct {
	// ForgejoRef names the instance this resource belongs to. Leave it out and
	// the Forgejo marked spec.default is used — but only when exactly one is,
	// and the choice is then recorded in status.forgejoRef and never re-made.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// Username is the login name used across all integrated services.
	Username string `json:"username"`

	// Email is the user's email address.
	//
	// Applied when the account is created. An account that already exists is
	// adopted as it is: the controller does not rewrite the email or the full name
	// of an account it did not make, because an admin edit there also carries
	// login_name and source_id and getting those wrong detaches the account from
	// its authentication source.
	// +kubebuilder:validation:Format=email
	Email string `json:"email"`

	// FullName is the display name of the user.
	// +optional
	FullName string `json:"fullName,omitempty"`

	// SSHPublicKey is an optional SSH public key to register for the user in Forgejo.
	// Mutually exclusive with SSH.AutoGenerate.
	// +optional
	SSHPublicKey string `json:"sshPublicKey,omitempty"`

	// SSH configures automatic SSH keypair generation for service accounts.
	// Mutually exclusive with SSHPublicKey.
	// +optional
	SSH *SSHKeyGenSpec `json:"ssh,omitempty"`

	// ServiceAccount indicates whether this user is a service/bot account.
	// +optional
	ServiceAccount bool `json:"serviceAccount,omitempty"`

	// Admin controls whether the user is a Forgejo administrator.
	// Omitting the field leaves the current state untouched; setting it enforces
	// the value in both directions.
	//
	// Forgejo checks the admin flag and the token scope independently: a token
	// with read:admin only reaches the admin API if its owner also carries this
	// flag. spec.forgejoToken.scopes covers the one half, this field the other.
	// +optional
	Admin *bool `json:"admin,omitempty"`

	// Credentials configures where to store the generated Forgejo password.
	// If set, the controller stores username + password in the referenced Secret.
	// If the Secret already contains a "password" key, that password is used instead of generating one.
	// +optional
	Credentials *CredentialsSecretSpec `json:"credentials,omitempty"`

	// ForgejoToken configures automatic Forgejo Personal Access Token (PAT)
	// provisioning for the user. Requires spec.credentials.secretRef to be set:
	// Forgejo's token API (POST /api/v1/users/{user}/tokens) only accepts Basic
	// Auth as the target user — there is no admin sudo — so the controller needs
	// a stored password to authenticate. Intended for service accounts.
	// +optional
	ForgejoToken *ForgejoTokenSpec `json:"forgejoToken,omitempty"`

	// Policy is the account-level policy the controller enforces. Every field in it
	// is optional and unset means unmanaged — Forgejo does not report these on
	// the ordinary user endpoint, so they cannot be compared before writing.
	// +optional
	Policy *UserPolicySpec `json:"policy,omitempty"`

	// DeletionPolicy controls whether the external resources (e.g. Forgejo user)
	// are cleaned up when the CR is deleted. Defaults to Retain.
	// +optional
	// +kubebuilder:default=Retain
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// ForgejoTokenSpec configures automatic provisioning of a Forgejo Personal
// Access Token for a User.
type ForgejoTokenSpec struct {
	// Scopes is the list of Forgejo OAuth2 scope strings to grant the token.
	// If empty, the controller uses a CI-oriented default set:
	// write:repository, write:issue, write:package, read:user, read:organization.
	// +optional
	Scopes []string `json:"scopes,omitempty"`

	// SecretRef configures where the controller stores the generated token.
	// If unset, defaults to a Secret named "<username>-forgejo-token" with key "token".
	// +optional
	SecretRef *ForgejoTokenSecretRef `json:"secretRef,omitempty"`
}

// ForgejoTokenSecretRef points to the K8s Secret used to store a Forgejo PAT.
type ForgejoTokenSecretRef struct {
	// Name of the K8s Secret in the controller's namespace.
	Name string `json:"name"`

	// Key inside the Secret. Defaults to "token".
	// +optional
	// +kubebuilder:default=token
	Key string `json:"key,omitempty"`
}

// SSHKeyGenSpec configures automatic SSH keypair generation.
type SSHKeyGenSpec struct {
	// AutoGenerate enables automatic ed25519 keypair generation.
	// The public key is registered in Forgejo, the private key is stored in a K8s Secret.
	// Only allowed for serviceAccount users.
	AutoGenerate bool `json:"autoGenerate"`

	// PrivateKeySecretRef specifies where to store the generated private key.
	// The Secret is created/owned by the controller and garbage collected on CR deletion.
	PrivateKeySecretRef SSHPrivateKeySecretRef `json:"privateKeySecretRef"`
}

// SSHPrivateKeySecretRef references a Secret for storing the generated private key.
type SSHPrivateKeySecretRef struct {
	// Name is the Secret name.
	Name string `json:"name"`

	// Key is the data key within the Secret. Defaults to "id_ed25519".
	// +optional
	// +kubebuilder:default=id_ed25519
	Key string `json:"key,omitempty"`
}

// CredentialsSecretSpec configures where to store the user's Forgejo credentials.
type CredentialsSecretSpec struct {
	// SecretRef is the name of the Secret to store credentials in.
	// The Secret will contain "username" and "password" keys.
	SecretRef string `json:"secretRef"`
}

// UserStatus defines the observed state of User.
type UserStatus struct {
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

	// LastSyncedAt is the timestamp of the last successful sync.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// ForgeUserCreated indicates whether the Forgejo user was created by this controller.
	// +optional
	ForgeUserCreated bool `json:"forgeUserCreated,omitempty"`

	// Admin reflects the observed Forgejo administrator flag. It is only
	// maintained while spec.admin is set — nil means the controller does not manage
	// the flag and has not looked at it.
	// +optional
	Admin *bool `json:"admin,omitempty"`

	// LastError holds the most recent error message from a failed reconciliation.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// SSHKeyFingerprint is the fingerprint of the auto-generated SSH key.
	// +optional
	SSHKeyFingerprint string `json:"sshKeyFingerprint,omitempty"`

	// SSHSecretName is the name of the K8s Secret holding the generated private key.
	// +optional
	SSHSecretName string `json:"sshSecretName,omitempty"`

	// ForgejoTokenID is the numeric ID of the Forgejo Personal Access Token created
	// for this user. Used for revocation on rotation or user deletion.
	// +optional
	ForgejoTokenID int64 `json:"forgejoTokenID,omitempty"`

	// ForgejoTokenSecretName is the name of the K8s Secret holding the Forgejo PAT.
	// +optional
	ForgejoTokenSecretName string `json:"forgejoTokenSecretName,omitempty"`

	// ForgejoTokenScopes records the scopes the current PAT was requested with.
	// Comparing spec.forgejoToken.scopes against this rather than against what
	// Forgejo reports keeps the check deterministic: Forgejo normalises a scope
	// set on creation (dropping entries implied by others), so comparing against
	// the live token could differ forever and rotate on every reconcile.
	// +optional
	ForgejoTokenScopes []string `json:"forgejoTokenScopes,omitempty"`

	// RetryCount tracks consecutive failed reconciliation attempts.
	// +optional
	RetryCount int `json:"retryCount,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Username",type=string,JSONPath=`.spec.username`
// +kubebuilder:printcolumn:name="Email",type=string,JSONPath=`.spec.email`
// +kubebuilder:printcolumn:name="ServiceAccount",type=boolean,JSONPath=`.spec.serviceAccount`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Forgejo",type=string,JSONPath=`.status.forgejoRef.name`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// User is the Schema for the users API.
type User struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   UserSpec   `json:"spec,omitempty"`
	Status UserStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// UserList contains a list of User.
type UserList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []User `json:"items"`
}

func init() {
	SchemeBuilder.Register(&User{}, &UserList{})
}

// UserPolicySpec is the account-level policy for a User.
type UserPolicySpec struct {
	// Active is whether the account may be used at all.
	// +optional
	Active *bool `json:"active,omitempty"`

	// ProhibitLogin blocks sign-in while leaving the account and everything it
	// owns in place. It is offboarding without deletion, and the reason
	// deletionPolicy alone is not enough for a person who leaves.
	// +optional
	ProhibitLogin *bool `json:"prohibitLogin,omitempty"`

	// Restricted limits the account to the repositories it is explicitly given.
	// +optional
	Restricted *bool `json:"restricted,omitempty"`

	// AllowCreateOrganization permits the account to create organizations.
	// +optional
	AllowCreateOrganization *bool `json:"allowCreateOrganization,omitempty"`

	// MaxRepoCreation caps how many repositories the account may create.
	// +optional
	// +kubebuilder:validation:Minimum=-1
	MaxRepoCreation *int `json:"maxRepoCreation,omitempty"`

	// Visibility is the profile's visibility.
	// +optional
	// +kubebuilder:validation:Enum=public;limited;private
	Visibility string `json:"visibility,omitempty"`
}

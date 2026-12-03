package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// RepositorySpec defines the desired state of a Forgejo repository.
type RepositorySpec struct {
	// ForgejoRef names the instance this resource belongs to. Leave it out and
	// the Forgejo marked spec.default is used — but only when exactly one is,
	// and the choice is then recorded in status.forgejoRef and never re-made.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// Name is the repository's name in Forgejo. Defaults to metadata.name.
	//
	// Set it when the Forgejo name is not a valid Kubernetes name — one with a
	// leading dot such as ".github", or with uppercase letters or underscores.
	// The name is what an existing repository is adopted by, and it cannot be
	// changed afterwards: a different name is a different repository, and the
	// controller does not rename. Setting it later to the name already in effect
	// is allowed.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=100
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9_.-]+$`
	Name string `json:"name,omitempty"`

	// OwnerRef identifies the owner of this repository — either a Organization or User.
	// If Kind is omitted, the controller looks up Organization first, then User.
	OwnerRef OwnerRef `json:"ownerRef"`

	// Description is an optional short description of the repository.
	// +optional
	Description string `json:"description,omitempty"`

	// Private controls whether the repository is private.
	// +optional
	Private bool `json:"private,omitempty"`

	// DefaultBranch is the default branch name for the repository.
	// +optional
	// +kubebuilder:default=main
	DefaultBranch string `json:"defaultBranch,omitempty"`

	// AutoInit initializes the repository with a README on creation.
	// +optional
	AutoInit bool `json:"autoInit,omitempty"`

	// Topics are labels/tags for the repository.
	// +optional
	Topics []string `json:"topics,omitempty"`

	// Units toggles the repository's feature units, Actions among them.
	// +optional
	Units *RepositoryUnits `json:"units,omitempty"`

	// Merge is how pull requests may be merged.
	// +optional
	Merge *RepositoryMerge `json:"merge,omitempty"`

	// Website is the repository's website link. Absent means untouched.
	// +optional
	Website *string `json:"website,omitempty"`

	// Archived makes the repository read-only in Forgejo without deleting it —
	// the step between "in use" and "gone" that deletionPolicy has no room for.
	// Absent means untouched.
	// +optional
	Archived *bool `json:"archived,omitempty"`

	// Collaborators defines users with direct access to this repository.
	// Each entry references a User by name and grants a permission level.
	// +optional
	Collaborators []RepositoryCollaborator `json:"collaborators,omitempty"`

	// PushMirrors are the remotes Forgejo pushes this repository to.
	//
	// A mirror that already exists at a declared address is adopted as it is,
	// credential and key included, unless its settings differ. Removing an entry
	// removes the mirror; a mirror this resource never declared — one made by
	// hand, say — is left alone.
	// +optional
	PushMirrors []PushMirror `json:"pushMirrors,omitempty"`

	// DeployKeys are SSH keys that reach this repository and nothing else.
	// +optional
	DeployKeys []DeployKey `json:"deployKeys,omitempty"`

	// Teams are the organization teams that reach this repository.
	//
	// The access a team gets is the team's own — Forgejo takes a team name and
	// nothing else here — so this grants and revokes, it does not configure.
	// Set the level on the Team resource.
	//
	// Only an organization has teams: on a repository owned by a User this is
	// refused rather than quietly ignored.
	// +optional
	Teams []RepositoryTeam `json:"teams,omitempty"`

	// DeletionPolicy controls whether the external resource is deleted when the CR is deleted.
	// Defaults to Retain.
	// +optional
	// +kubebuilder:default=Retain
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// RepositoryCollaborator grants a User access to this repository.
type RepositoryCollaborator struct {
	// UserRef references a User resource by name.
	UserRef string `json:"userRef"`

	// Permission is the access level granted to the user.
	// +kubebuilder:validation:Enum=read;write;admin
	Permission string `json:"permission"`
}

// OwnerRef identifies the owner of a repository — either a Organization or User.
type OwnerRef struct {
	// Name of the Organization or User resource.
	Name string `json:"name"`

	// Kind is optional. If set, must be Organization or User.
	// If omitted, the controller looks up Organization first, then User.
	// +optional
	// +kubebuilder:validation:Enum=Organization;User
	Kind string `json:"kind,omitempty"`
}

// RepositoryUnits toggles the repository's feature units.
//
// Every field follows the same rule: a nil pointer leaves the unit as Forgejo
// has it, which is what lets a repository be adopted without its wiki or issues
// being switched off by a manifest that never mentioned them. Setting one makes
// the controller enforce it.
type RepositoryUnits struct {
	// Actions is the CI unit. Forgejo answers 404 on a repository's Actions
	// endpoints while it is off, so a repository-scoped ActionSecret or
	// ActionVariable needs this enabled first.
	// +optional
	Actions *bool `json:"actions,omitempty"`

	// Issues is the issue tracker.
	// +optional
	Issues *bool `json:"issues,omitempty"`

	// Wiki is the repository wiki.
	// +optional
	Wiki *bool `json:"wiki,omitempty"`

	// PullRequests is the pull request unit. Turning it off on a repository that
	// has open pull requests hides them rather than closing them.
	// +optional
	PullRequests *bool `json:"pullRequests,omitempty"`

	// Projects is the project board unit.
	// +optional
	Projects *bool `json:"projects,omitempty"`

	// Releases is the releases unit.
	// +optional
	Releases *bool `json:"releases,omitempty"`

	// Packages is the package registry unit.
	// +optional
	Packages *bool `json:"packages,omitempty"`
}

// RepositoryMerge is how pull requests may be merged.
//
// These are the settings a team standardises across every repository and
// otherwise sets by hand in each one. Same nil rule as the units.
type RepositoryMerge struct {
	// AllowMerge permits a merge commit.
	// +optional
	AllowMerge *bool `json:"allowMerge,omitempty"`

	// AllowRebase permits rebasing without a merge commit.
	// +optional
	AllowRebase *bool `json:"allowRebase,omitempty"`

	// AllowRebaseMerge permits rebasing with a merge commit.
	// +optional
	AllowRebaseMerge *bool `json:"allowRebaseMerge,omitempty"`

	// AllowSquash permits squashing.
	// +optional
	AllowSquash *bool `json:"allowSquash,omitempty"`

	// AllowFastForwardOnly permits a fast-forward-only merge.
	// +optional
	AllowFastForwardOnly *bool `json:"allowFastForwardOnly,omitempty"`

	// DefaultStyle is the merge style offered first.
	// +optional
	// +kubebuilder:validation:Enum=merge;rebase;rebase-merge;squash;fast-forward-only
	DefaultStyle string `json:"defaultStyle,omitempty"`

	// AllowRebaseUpdate permits bringing a pull request's branch up to date by
	// rebasing it onto its base, besides merging the base in.
	// +optional
	AllowRebaseUpdate *bool `json:"allowRebaseUpdate,omitempty"`

	// DefaultUpdateStyle is the update offered first when a pull request's
	// branch is behind its base.
	// +optional
	// +kubebuilder:validation:Enum=merge;rebase
	DefaultUpdateStyle string `json:"defaultUpdateStyle,omitempty"`

	// DeleteBranchAfterMerge deletes the source branch once a pull request is
	// merged.
	// +optional
	DeleteBranchAfterMerge *bool `json:"deleteBranchAfterMerge,omitempty"`

	// IgnoreWhitespaceConflicts treats whitespace-only conflicts as resolvable.
	// +optional
	IgnoreWhitespaceConflicts *bool `json:"ignoreWhitespaceConflicts,omitempty"`
}

// RepositoryStatus defines the observed state of Repository.
type RepositoryStatus struct {
	// DeployKeys is the observed state of each key.
	// +optional
	DeployKeys []DeployKeyStatus `json:"deployKeys,omitempty"`

	// PushMirrors is the observed state of each mirror.
	// +optional
	PushMirrors []PushMirrorStatus `json:"pushMirrors,omitempty"`

	// Teams is what this resource has granted, and it is what makes revoking
	// safe: only a team named here is ever taken off the repository again.
	// +optional
	Teams []RepositoryTeamStatus `json:"teams,omitempty"`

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

	// Owner is the Forgejo account the repository lives under, as resolved from
	// spec.ownerRef — for a User that is its spec.username, not the resource
	// name. It is recorded once the repository exists, so deleting it does not
	// depend on the owner resource still being there.
	// +optional
	Owner string `json:"owner,omitempty"`

	// ForgeRepoID is the numeric Forgejo repository ID.
	// +optional
	ForgeRepoID int64 `json:"forgeRepoID,omitempty"`

	// HTMLURL is the web URL of the Forgejo repository.
	// +optional
	HTMLURL string `json:"htmlURL,omitempty"`

	// ActionsEnabled reflects the state of the repository's Forgejo Actions unit
	// as last observed in Forgejo.
	// +optional
	ActionsEnabled bool `json:"actionsEnabled,omitempty"`

	// LastError holds the most recent error message from a failed reconciliation.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// RetryCount tracks consecutive failed reconciliation attempts.
	// +optional
	RetryCount int `json:"retryCount,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.ownerRef.name`
// +kubebuilder:printcolumn:name="Private",type=boolean,JSONPath=`.spec.private`
// +kubebuilder:printcolumn:name="Actions",type=boolean,JSONPath=`.status.actionsEnabled`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Forgejo",type=string,JSONPath=`.status.forgejoRef.name`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Repository is the Schema for the repositories API.
// +kubebuilder:validation:XValidation:rule="(has(self.spec.name) ? self.spec.name : self.metadata.name) == (has(oldSelf.spec.name) ? oldSelf.spec.name : oldSelf.metadata.name)",message="spec.name is immutable: the repository's Forgejo name cannot change"
type Repository struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   RepositorySpec   `json:"spec,omitempty"`
	Status RepositoryStatus `json:"status,omitempty"`
}

// ForgejoName is the repository's name in Forgejo: spec.name, or metadata.name
// when that is not set. Everything addressed on the Forgejo side uses it;
// everything on the Kubernetes side — Secret names, label values — keeps
// metadata.name, which a Forgejo name like ".github" would not be valid as.
func (r *Repository) ForgejoName() string {
	if r.Spec.Name != "" {
		return r.Spec.Name
	}
	return r.Name
}

// +kubebuilder:object:root=true

// RepositoryList contains a list of Repository.
type RepositoryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Repository `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Repository{}, &RepositoryList{})
}

// PushMirror is one remote Forgejo pushes this repository to.
// +kubebuilder:validation:XValidation:rule="!has(self.ssh) || !self.ssh || (!has(self.username) && !has(self.passwordSecretRef))",message="an ssh mirror authenticates with the key Forgejo generates; username and passwordSecretRef must be empty"
// +kubebuilder:validation:XValidation:rule="!has(self.publicKeySecret) || (has(self.ssh) && self.ssh)",message="publicKeySecret is only for an ssh mirror"
type PushMirror struct {
	// RemoteAddress is the URL pushed to, and the field a mirror is matched on.
	// Forgejo names mirrors itself and offers no way to name one, so the address
	// is what identifies it in a manifest.
	// +kubebuilder:validation:MinLength=1
	RemoteAddress string `json:"remoteAddress"`

	// Interval between pushes, as Go parses it — "8h", "30m". Empty leaves
	// Forgejo's default.
	// +optional
	Interval string `json:"interval,omitempty"`

	// BranchFilter limits which branches are pushed: a comma-separated list of
	// branch names or glob patterns, "main, develop". Empty pushes every
	// branch — which for a mirror to a public remote includes every internal
	// one.
	// +optional
	// +kubebuilder:validation:MaxLength=1024
	BranchFilter string `json:"branchFilter,omitempty"`

	// SSH has Forgejo push over SSH, with a key pair it generates for this
	// mirror. The public half is reported in status.pushMirrors[].publicKey and
	// has to be accepted by the remote — on GitHub, as a deploy key with write
	// access. No credential is copied anywhere. remoteAddress is then an SSH
	// URL, ssh://git@github.com/owner/repo.git, and username and
	// passwordSecretRef stay empty.
	//
	// The API has no update, so changing any setting of an SSH mirror replaces
	// it, and the replacement comes with a new key.
	// +optional
	SSH bool `json:"ssh,omitempty"`

	// PublicKeySecret shapes the Secret an ssh mirror's public key is written
	// to. Every ssh mirror gets one, in this resource's own namespace, holding
	// "publicKey" and "remoteAddress" — for whatever installs the key on the
	// remote as a deploy key. Leave it out for the defaults.
	// +optional
	PublicKeySecret *PushMirrorPublicKeySecret `json:"publicKeySecret,omitempty"`

	// SyncOnCommit pushes on every commit rather than only on the interval.
	// +optional
	SyncOnCommit bool `json:"syncOnCommit,omitempty"`

	// Username for the remote.
	// +optional
	Username string `json:"username,omitempty"`

	// PasswordSecretRef resolves the remote's password or token from a Secret in
	// this resource's own namespace.
	//
	// Forgejo never returns it, so the controller cannot tell whether the
	// credential it holds still matches. It records a hash instead and replaces
	// the mirror when that changes — which is a delete and a create, because the
	// API has no update.
	// +optional
	PasswordSecretRef *corev1.SecretKeySelector `json:"passwordSecretRef,omitempty"`
}

// PushMirrorPublicKeySecret is the Secret an ssh mirror's public key is kept in.
//
// The controller manages it entirely: it is owned by the Repository, follows the
// key when the mirror is replaced, and goes when the mirror does. Its labels
// and annotations are exactly the declared ones plus the controller's own, which
// win on a clash — one removed here is removed from the Secret.
type PushMirrorPublicKeySecret struct {
	// Name of the Secret. Defaults to
	// "<metadata.name>-push-mirror-<8 hex characters of the remote address>".
	// +optional
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name,omitempty"`

	// Labels to set on the Secret, e.g. for a tool that selects Secrets by
	// label to distribute or install them.
	// +optional
	Labels map[string]string `json:"labels,omitempty"`

	// Annotations to set on the Secret.
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`
}

// PushMirrorStatus is one mirror as Forgejo reports it.
type PushMirrorStatus struct {
	// RemoteAddress the mirror pushes to.
	RemoteAddress string `json:"remoteAddress"`

	// RemoteName is the name Forgejo gave it, and the only way to delete it.
	RemoteName string `json:"remoteName,omitempty"`

	// CredentialHash identifies the credential last written, so a rotated Secret
	// is noticed even though the password cannot be read back.
	// +optional
	CredentialHash string `json:"credentialHash,omitempty"`

	// PublicKey is the public half of the key an SSH mirror pushes with — what
	// the remote has to accept.
	// +optional
	PublicKey string `json:"publicKey,omitempty"`

	// PublicKeySecretName is the Secret that public key was written to.
	// +optional
	PublicKeySecretName string `json:"publicKeySecretName,omitempty"`

	// LastUpdate is when Forgejo last pushed.
	// +optional
	LastUpdate string `json:"lastUpdate,omitempty"`

	// LastError is what went wrong on that push. A mirror that has been failing
	// for days is otherwise invisible.
	// +optional
	LastError string `json:"lastError,omitempty"`
}

// DeployKey is an SSH key scoped to one repository.
//
// It is less capability than a service account, not more: a machine that needs
// one repository gets one repository, and revoking it touches nothing else. That
// is the whole reason to prefer one over a shared account credential.
type DeployKey struct {
	// Title identifies the key on the repository, and is what a manifest matches
	// on — Forgejo rejects two keys with the same title.
	// +kubebuilder:validation:MinLength=1
	Title string `json:"title"`

	// PublicKey in authorized_keys form. Give this when the private half lives
	// somewhere the controller should not know about.
	// +optional
	PublicKey string `json:"publicKey,omitempty"`

	// Generate has the controller make an ed25519 keypair and keep the private
	// half in a Secret, the same way User.spec.ssh.autoGenerate does. Use this
	// when the consumer is in the cluster — a Flux GitRepository, a CI job — and
	// exactly one of the two is set.
	// +optional
	Generate *DeployKeyGenerate `json:"generate,omitempty"`

	// ReadOnly denies push. Defaults to true: a key that can write is a key that
	// can rewrite history, and most consumers only ever clone.
	// +optional
	// +kubebuilder:default=true
	ReadOnly *bool `json:"readOnly,omitempty"`
}

// DeployKeyGenerate is where a generated private key is kept.
type DeployKeyGenerate struct {
	// SecretRef names the Secret in this resource's own namespace. It is created
	// and owned by the Repository, so it goes when the repository resource does.
	// +kubebuilder:validation:MinLength=1
	SecretName string `json:"secretName"`

	// Key is the data key the private half is stored under. The public half is
	// stored beside it under the same name with ".pub" appended.
	// +optional
	// +kubebuilder:default=id_ed25519
	Key string `json:"key,omitempty"`
}

// DeployKeyStatus is one key as Forgejo reports it.
type DeployKeyStatus struct {
	// Title of the key.
	Title string `json:"title"`
	// ID Forgejo assigned, and the only way to delete it.
	ID int64 `json:"id,omitempty"`
	// Fingerprint of the public key, so a rotation is visible.
	// +optional
	Fingerprint string `json:"fingerprint,omitempty"`
	// ReadOnly as Forgejo has it.
	// +optional
	ReadOnly bool `json:"readOnly,omitempty"`
	// SecretName holds the generated private key, when the controller made one.
	// +optional
	SecretName string `json:"secretName,omitempty"`
}

// RepositoryTeam grants an organization team access to this repository.
type RepositoryTeam struct {
	// TeamRef is the name of a Team resource in this namespace. The team has to
	// belong to the organization that owns this repository — a team cannot
	// reach across organizations, and Forgejo answers a request that tries with
	// a 404 that says nothing about why.
	TeamRef string `json:"teamRef"`
}

// RepositoryTeamStatus is one team grant as this resource left it.
type RepositoryTeamStatus struct {
	// Name is the team's name in Forgejo.
	Name string `json:"name"`
	// TeamRef is the Team resource the grant came from.
	// +optional
	TeamRef string `json:"teamRef,omitempty"`
	// IncludesAllRepositories records that the team reaches this repository
	// because it reaches every repository in the organization. Such a grant is
	// the team's, not the repository's, and removing it here is not possible.
	// +optional
	IncludesAllRepositories bool `json:"includesAllRepositories,omitempty"`
}

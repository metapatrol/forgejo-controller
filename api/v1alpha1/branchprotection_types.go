package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// BranchProtectionSpec is a rule about what may reach a branch.
//
// It is a kind rather than a field on Repository for two reasons. A rule about
// who may push is a policy, and the person who owns the policy is not always the
// person who declares the repository — a separate resource can live in a
// different namespace with different RBAC. And Forgejo gives branch protection a
// full CRUD, unlike push mirrors and deploy keys, so it has an identity of its
// own to model.
type BranchProtectionSpec struct {
	// ForgejoRef names the instance this resource belongs to.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// RepositoryRef is the repository the rule applies to, as owner/name.
	// +kubebuilder:validation:Pattern=`^[^/]+/[^/]+$`
	RepositoryRef string `json:"repositoryRef"`

	// RuleName is what the rule matches. A plain branch name protects that
	// branch; a glob such as "release/*" protects everything under it. It is
	// also the rule's identity in Forgejo, so changing it makes a different rule
	// rather than editing this one.
	// +kubebuilder:validation:MinLength=1
	RuleName string `json:"ruleName"`

	// Push controls who may push directly, bypassing a pull request.
	// +optional
	Push *BranchProtectionPush `json:"push,omitempty"`

	// Merge controls who may merge a pull request.
	// +optional
	Merge *BranchProtectionMerge `json:"merge,omitempty"`

	// StatusChecks requires named checks to pass before merging.
	// +optional
	StatusChecks *BranchProtectionStatusChecks `json:"statusChecks,omitempty"`

	// Approvals is how many reviews a pull request needs, and whose count.
	// +optional
	Approvals *BranchProtectionApprovals `json:"approvals,omitempty"`

	// BlockOnOutdatedBranch refuses a merge while the branch is behind its base.
	// +optional
	BlockOnOutdatedBranch *bool `json:"blockOnOutdatedBranch,omitempty"`

	// RequireSignedCommits refuses unsigned commits.
	// +optional
	RequireSignedCommits *bool `json:"requireSignedCommits,omitempty"`

	// ProtectedFilePatterns are globs nobody may change, even with push rights.
	// +optional
	ProtectedFilePatterns string `json:"protectedFilePatterns,omitempty"`

	// UnprotectedFilePatterns are globs anyone with push rights may change even
	// when the rest of the branch is protected.
	// +optional
	UnprotectedFilePatterns string `json:"unprotectedFilePatterns,omitempty"`

	// DeletionPolicy controls whether the rule is removed from Forgejo when this
	// resource is deleted. Defaults to Retain — dropping a manifest should not
	// quietly unprotect a branch.
	// +optional
	// +kubebuilder:default=Retain
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// BranchProtectionPush controls direct pushes.
type BranchProtectionPush struct {
	// Enabled permits pushing at all. False means every change arrives through a
	// pull request.
	// +optional
	Enabled *bool `json:"enabled,omitempty"`

	// Users who may push regardless. Naming anyone turns the whitelist on.
	// +optional
	Users []string `json:"users,omitempty"`

	// Teams who may push regardless.
	// +optional
	Teams []string `json:"teams,omitempty"`

	// DeployKeys permits pushes made with a deploy key.
	// +optional
	DeployKeys *bool `json:"deployKeys,omitempty"`
}

// BranchProtectionMerge controls who may merge.
type BranchProtectionMerge struct {
	// Users who may merge. Naming anyone turns the whitelist on.
	// +optional
	Users []string `json:"users,omitempty"`

	// Teams who may merge.
	// +optional
	Teams []string `json:"teams,omitempty"`
}

// BranchProtectionStatusChecks requires checks to pass.
type BranchProtectionStatusChecks struct {
	// Contexts are the check names that must pass. Naming any turns the
	// requirement on.
	// +optional
	Contexts []string `json:"contexts,omitempty"`
}

// BranchProtectionApprovals is the review requirement.
type BranchProtectionApprovals struct {
	// Required is how many approving reviews a pull request needs.
	// +optional
	// +kubebuilder:validation:Minimum=0
	Required *int64 `json:"required,omitempty"`

	// Users whose approval counts. Naming anyone turns the whitelist on, which
	// means approvals from everyone else stop counting.
	// +optional
	Users []string `json:"users,omitempty"`

	// Teams whose approval counts.
	// +optional
	Teams []string `json:"teams,omitempty"`

	// BlockOnRejectedReviews refuses a merge while a review requests changes.
	// +optional
	BlockOnRejectedReviews *bool `json:"blockOnRejectedReviews,omitempty"`

	// BlockOnOfficialReviewRequests refuses a merge while a requested review is
	// outstanding.
	// +optional
	BlockOnOfficialReviewRequests *bool `json:"blockOnOfficialReviewRequests,omitempty"`

	// DismissStale drops approvals when new commits arrive.
	// +optional
	DismissStale *bool `json:"dismissStale,omitempty"`
}

// BranchProtectionStatus is the observed state.
type BranchProtectionStatus struct {
	// ForgejoRef is the instance this resource is bound to, resolved once.
	// +optional
	ForgejoRef *ForgejoRef `json:"forgejoRef,omitempty"`

	// Phase is the current lifecycle phase.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions are the latest observations of state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is when the rule was last written.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// LastError is the most recent failure.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// RetryCount tracks consecutive failures.
	// +optional
	RetryCount int `json:"retryCount,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:shortName=bp
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Repository",type=string,JSONPath=`.spec.repositoryRef`
// +kubebuilder:printcolumn:name="Rule",type=string,JSONPath=`.spec.ruleName`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Forgejo",type=string,JSONPath=`.status.forgejoRef.name`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// BranchProtection is a rule about what may reach a branch.
type BranchProtection struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   BranchProtectionSpec   `json:"spec,omitempty"`
	Status BranchProtectionStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// BranchProtectionList contains a list of BranchProtection.
type BranchProtectionList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []BranchProtection `json:"items"`
}

func init() {
	SchemeBuilder.Register(&BranchProtection{}, &BranchProtectionList{})
}

// GetForgejoRef returns the instance BranchProtection is bound to.
func (o *BranchProtection) GetForgejoRef() *ForgejoRef { return o.Spec.ForgejoRef }

// GetStatusForgejoRef returns the binding recorded on BranchProtection.
func (o *BranchProtection) GetStatusForgejoRef() *ForgejoRef { return o.Status.ForgejoRef }

// SetStatusForgejoRef records the binding on BranchProtection.
func (o *BranchProtection) SetStatusForgejoRef(ref *ForgejoRef) { o.Status.ForgejoRef = ref }

// ClaimKey is the rule as Forgejo identifies it: a rule name on a repository.
func (o *BranchProtection) ClaimKey() string {
	return "branchprotection/" + o.Spec.RepositoryRef + "/" + o.Spec.RuleName
}

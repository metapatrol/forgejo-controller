package forgejo

import (
	"context"
	"fmt"
	"net/http"

	"code.gitea.io/sdk/gitea"
)

// BranchProtectionSpec is one desired rule.
//
// Unlike push mirrors and deploy keys this has a full CRUD, so a changed rule is
// edited rather than replaced — which matters, because deleting a protection
// rule to recreate it leaves the branch unprotected in between.
type BranchProtectionSpec struct {
	RuleName string

	EnablePush              bool
	PushUsers               []string
	PushTeams               []string
	PushDeployKeys          bool
	MergeUsers              []string
	MergeTeams              []string
	StatusCheckContexts     []string
	RequiredApprovals       int64
	ApprovalUsers           []string
	ApprovalTeams           []string
	BlockOnRejectedReviews  bool
	BlockOnOfficialRequests bool
	BlockOnOutdatedBranch   bool
	DismissStaleApprovals   bool
	RequireSignedCommits    bool
	ProtectedFilePatterns   string
	UnprotectedFilePatterns string
}

// EnsureBranchProtection creates or updates a rule.
//
// The three whitelists switch themselves on: naming anyone enables the list,
// naming nobody disables it. Carrying both a list and a flag in the CRD would
// let them disagree, and a whitelist that is populated but off is a rule that
// silently does nothing.
func (g *GiteaClient) EnsureBranchProtection(_ context.Context, owner, repo string, spec BranchProtectionSpec) error {
	_, resp, err := g.inner.GetBranchProtection(owner, repo, spec.RuleName)
	if err != nil && (resp == nil || resp.StatusCode != http.StatusNotFound) {
		return fmt.Errorf("getting branch protection %q on %s/%s: %w", spec.RuleName, owner, repo, err)
	}

	pushWhitelist := len(spec.PushUsers) > 0 || len(spec.PushTeams) > 0
	mergeWhitelist := len(spec.MergeUsers) > 0 || len(spec.MergeTeams) > 0
	approvalsWhitelist := len(spec.ApprovalUsers) > 0 || len(spec.ApprovalTeams) > 0

	if resp != nil && resp.StatusCode == http.StatusNotFound {
		_, _, err := g.inner.CreateBranchProtection(owner, repo, gitea.CreateBranchProtectionOption{
			RuleName:                      spec.RuleName,
			EnablePush:                    spec.EnablePush,
			EnablePushWhitelist:           pushWhitelist,
			PushWhitelistUsernames:        spec.PushUsers,
			PushWhitelistTeams:            spec.PushTeams,
			PushWhitelistDeployKeys:       spec.PushDeployKeys,
			EnableMergeWhitelist:          mergeWhitelist,
			MergeWhitelistUsernames:       spec.MergeUsers,
			MergeWhitelistTeams:           spec.MergeTeams,
			EnableStatusCheck:             len(spec.StatusCheckContexts) > 0,
			StatusCheckContexts:           spec.StatusCheckContexts,
			RequiredApprovals:             spec.RequiredApprovals,
			EnableApprovalsWhitelist:      approvalsWhitelist,
			ApprovalsWhitelistUsernames:   spec.ApprovalUsers,
			ApprovalsWhitelistTeams:       spec.ApprovalTeams,
			BlockOnRejectedReviews:        spec.BlockOnRejectedReviews,
			BlockOnOfficialReviewRequests: spec.BlockOnOfficialRequests,
			BlockOnOutdatedBranch:         spec.BlockOnOutdatedBranch,
			DismissStaleApprovals:         spec.DismissStaleApprovals,
			RequireSignedCommits:          spec.RequireSignedCommits,
			ProtectedFilePatterns:         spec.ProtectedFilePatterns,
			UnprotectedFilePatterns:       spec.UnprotectedFilePatterns,
		})
		if err != nil {
			return fmt.Errorf("creating branch protection %q on %s/%s: %w", spec.RuleName, owner, repo, err)
		}
		return nil
	}

	edit := gitea.EditBranchProtectionOption{
		EnablePush:                    &spec.EnablePush,
		EnablePushWhitelist:           &pushWhitelist,
		PushWhitelistUsernames:        spec.PushUsers,
		PushWhitelistTeams:            spec.PushTeams,
		PushWhitelistDeployKeys:       &spec.PushDeployKeys,
		EnableMergeWhitelist:          &mergeWhitelist,
		MergeWhitelistUsernames:       spec.MergeUsers,
		MergeWhitelistTeams:           spec.MergeTeams,
		EnableStatusCheck:             ptrBool(len(spec.StatusCheckContexts) > 0),
		StatusCheckContexts:           spec.StatusCheckContexts,
		RequiredApprovals:             &spec.RequiredApprovals,
		EnableApprovalsWhitelist:      &approvalsWhitelist,
		ApprovalsWhitelistUsernames:   spec.ApprovalUsers,
		ApprovalsWhitelistTeams:       spec.ApprovalTeams,
		BlockOnRejectedReviews:        &spec.BlockOnRejectedReviews,
		BlockOnOfficialReviewRequests: &spec.BlockOnOfficialRequests,
		BlockOnOutdatedBranch:         &spec.BlockOnOutdatedBranch,
		DismissStaleApprovals:         &spec.DismissStaleApprovals,
		RequireSignedCommits:          &spec.RequireSignedCommits,
		ProtectedFilePatterns:         &spec.ProtectedFilePatterns,
		UnprotectedFilePatterns:       &spec.UnprotectedFilePatterns,
	}
	if _, _, err := g.inner.EditBranchProtection(owner, repo, spec.RuleName, edit); err != nil {
		return fmt.Errorf("updating branch protection %q on %s/%s: %w", spec.RuleName, owner, repo, err)
	}
	return nil
}

// DeleteBranchProtection removes a rule. A rule that is already gone is not an
// error: the desired state is that it does not exist.
func (g *GiteaClient) DeleteBranchProtection(_ context.Context, owner, repo, ruleName string) error {
	resp, err := g.inner.DeleteBranchProtection(owner, repo, ruleName)
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return nil
		}
		return fmt.Errorf("deleting branch protection %q on %s/%s: %w", ruleName, owner, repo, err)
	}
	return nil
}

func ptrBool(b bool) *bool { return &b }

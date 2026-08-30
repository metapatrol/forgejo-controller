package controller

import (
	"context"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forge-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forge-operator/internal/clients"
	"forgejo.metapatrol.local/platform/forge-operator/internal/operator"
)

const branchProtectionFinalizer = "branchprotection.forge.metapatrol.com/finalizer"

// BranchProtectionReconciler keeps a Forgejo branch protection rule in line with
// its resource.
type BranchProtectionReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=branchprotections,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=branchprotections/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forge.metapatrol.com,resources=branchprotections/finalizers,verbs=update

func (r *BranchProtectionReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var bp forgev1alpha1.BranchProtection
	if err := r.Get(ctx, req.NamespacedName, &bp); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !bp.DeletionTimestamp.IsZero() {
		return r.handleDeletion(ctx, &bp)
	}

	// The claim comes before the finalizer: a loser must not carry one, or
	// removing a duplicate manifest would unprotect a branch that belongs to the
	// winner.
	var contenders forgev1alpha1.BranchProtectionList
	if err := r.List(ctx, &contenders); err != nil {
		return ctrl.Result{}, err
	}
	if owner, mine := claimIsOurs(&bp, itemPtrs(contenders.Items)); !mine {
		bp.Status.LastError = claimConflictMessage(owner)
		if controllerutil.RemoveFinalizer(&bp, branchProtectionFinalizer) {
			if err := r.Update(ctx, &bp); err != nil {
				return ctrl.Result{}, err
			}
		}
		bp.Status.RetryCount++
		if statusErr := r.setStatus(ctx, &bp, phaseError, claimConflictMessage(owner)); statusErr != nil {
			logger.Error(statusErr, "failed to update BranchProtection status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(bp.Status.RetryCount)}, nil
	}

	if !controllerutil.ContainsFinalizer(&bp, branchProtectionFinalizer) {
		controllerutil.AddFinalizer(&bp, branchProtectionFinalizer)
		if err := r.Update(ctx, &bp); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, &bp)
	if err != nil {
		if forgejoNotReady(err) {
			logger.Info("the bound Forgejo has not reconciled yet, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		bp.Status.RetryCount++
		bp.Status.LastError = fmt.Sprintf("resolving the bound Forgejo: %v", err)
		if statusErr := r.setStatus(ctx, &bp, phaseError, bp.Status.LastError); statusErr != nil {
			logger.Error(statusErr, "failed to update BranchProtection status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(bp.Status.RetryCount)}, nil
	}

	owner, repo, ok := strings.Cut(bp.Spec.RepositoryRef, "/")
	if !ok {
		bp.Status.LastError = "spec.repositoryRef must be owner/name"
		return ctrl.Result{}, r.setStatus(ctx, &bp, phaseError, bp.Status.LastError)
	}

	if err := forgeClient.EnsureBranchProtection(ctx, owner, repo, specFor(&bp)); err != nil {
		bp.Status.RetryCount++
		bp.Status.LastError = err.Error()
		if statusErr := r.setStatus(ctx, &bp, phaseError, err.Error()); statusErr != nil {
			logger.Error(statusErr, "failed to update BranchProtection status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(bp.Status.RetryCount)}, nil
	}

	logger.Info("BranchProtection synced", "repository", bp.Spec.RepositoryRef, "rule", bp.Spec.RuleName)
	bp.Status.RetryCount = 0
	bp.Status.LastError = ""
	if err := r.setStatus(ctx, &bp, phaseReady, "Branch protection synced"); err != nil {
		return ctrl.Result{}, err
	}

	var list forgev1alpha1.BranchProtectionList
	if err := r.List(ctx, &list); err == nil {
		operator.SetManagedObjects("BranchProtection", len(list.Items))
	}
	return ctrl.Result{}, nil
}

// specFor flattens the resource into what the adapter takes.
func specFor(bp *forgev1alpha1.BranchProtection) fjAdapter.BranchProtectionSpec {
	out := fjAdapter.BranchProtectionSpec{
		RuleName:                bp.Spec.RuleName,
		ProtectedFilePatterns:   bp.Spec.ProtectedFilePatterns,
		UnprotectedFilePatterns: bp.Spec.UnprotectedFilePatterns,
	}
	if p := bp.Spec.Push; p != nil {
		out.EnablePush = p.Enabled == nil || *p.Enabled
		out.PushUsers, out.PushTeams = p.Users, p.Teams
		out.PushDeployKeys = p.DeployKeys != nil && *p.DeployKeys
	}
	if m := bp.Spec.Merge; m != nil {
		out.MergeUsers, out.MergeTeams = m.Users, m.Teams
	}
	if s := bp.Spec.StatusChecks; s != nil {
		out.StatusCheckContexts = s.Contexts
	}
	if a := bp.Spec.Approvals; a != nil {
		if a.Required != nil {
			out.RequiredApprovals = *a.Required
		}
		out.ApprovalUsers, out.ApprovalTeams = a.Users, a.Teams
		out.BlockOnRejectedReviews = a.BlockOnRejectedReviews != nil && *a.BlockOnRejectedReviews
		out.BlockOnOfficialRequests = a.BlockOnOfficialReviewRequests != nil && *a.BlockOnOfficialReviewRequests
		out.DismissStaleApprovals = a.DismissStale != nil && *a.DismissStale
	}
	out.BlockOnOutdatedBranch = bp.Spec.BlockOnOutdatedBranch != nil && *bp.Spec.BlockOnOutdatedBranch
	out.RequireSignedCommits = bp.Spec.RequireSignedCommits != nil && *bp.Spec.RequireSignedCommits
	return out
}

// handleDeletion removes the rule when the policy says so.
//
// Retain is the default here and deliberately: dropping a manifest should not
// quietly unprotect a branch, which is the one outcome nobody would notice until
// something reached main that should not have.
func (r *BranchProtectionReconciler) handleDeletion(ctx context.Context, bp *forgev1alpha1.BranchProtection) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	if !controllerutil.ContainsFinalizer(bp, branchProtectionFinalizer) {
		return ctrl.Result{}, nil
	}
	if bp.Spec.DeletionPolicy == forgev1alpha1.DeletionPolicyDelete {
		forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, bp)
		if err != nil {
			logger.Error(err, "cannot reach Forgejo during deletion, removing the finalizer anyway",
				"rule", bp.Spec.RuleName)
		} else if owner, repo, ok := strings.Cut(bp.Spec.RepositoryRef, "/"); ok {
			if delErr := forgeClient.DeleteBranchProtection(ctx, owner, repo, bp.Spec.RuleName); delErr != nil {
				logger.Error(delErr, "failed to delete branch protection", "rule", bp.Spec.RuleName)
			}
		}
	}
	controllerutil.RemoveFinalizer(bp, branchProtectionFinalizer)
	return ctrl.Result{}, r.Update(ctx, bp)
}

func (r *BranchProtectionReconciler) setStatus(ctx context.Context, bp *forgev1alpha1.BranchProtection, phase, message string) error {
	now := metav1.Now()
	bp.Status.Phase = phase
	bp.Status.LastSyncedAt = &now

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: bp.Generation,
		LastTransitionTime: now,
	}
	if phase == phaseReady {
		condition.Status = metav1.ConditionTrue
		condition.Reason = "Synced"
	} else {
		condition.Status = metav1.ConditionFalse
		condition.Reason = "SyncFailed"
	}
	condition.Message = message
	meta.SetStatusCondition(&bp.Status.Conditions, condition)

	var latest forgev1alpha1.BranchProtection
	if err := r.Get(ctx, client.ObjectKeyFromObject(bp), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = bp.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *BranchProtectionReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgev1alpha1.BranchProtection{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(
			&forgev1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.branchProtectionsForForgejo),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("branchprotection").
		Complete(r)
}

// branchProtectionsForForgejo enqueues the rules bound to a changed Forgejo.
func (r *BranchProtectionReconciler) branchProtectionsForForgejo(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgev1alpha1.BranchProtectionList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	return boundToForgejo(itemPtrs(list.Items), client.ObjectKeyFromObject(obj))
}

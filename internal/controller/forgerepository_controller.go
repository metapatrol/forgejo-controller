package controller

import (
	"context"
	"fmt"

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

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
)

// ForgeRepositoryReconciler reconciles a ForgeRepository object.
type ForgeRepositoryReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=forgerepositories,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgerepositories/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=forgerepositories/finalizers,verbs=update

func (r *ForgeRepositoryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var repo platformv1alpha1.ForgeRepository
	if err := r.Get(ctx, req.NamespacedName, &repo); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Handle deletion
	if !repo.DeletionTimestamp.IsZero() {
		return r.handleRepoDeletion(ctx, &repo)
	}

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&repo, forgeFinalizerName) {
		controllerutil.AddFinalizer(&repo, forgeFinalizerName)
		if err := r.Update(ctx, &repo); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	forgeClient, err := r.Clients.Forgejo()
	if err != nil {
		logger.Info("Forgejo client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	// Resolve ownerRef to the Forgejo username/org name
	ownerName, isUserRepo, err := r.resolveOwnerRef(ctx, &repo)
	if err != nil {
		if apierrors.IsNotFound(err) {
			logger.Info("owner not found, waiting", "ownerRef", repo.Spec.OwnerRef.Name)
			if statusErr := r.setRepoStatus(ctx, &repo, phaseWaiting, fmt.Sprintf("waiting for owner %q", repo.Spec.OwnerRef.Name), 0, ""); statusErr != nil {
				logger.Error(statusErr, "failed to update status")
			}
			return ctrl.Result{RequeueAfter: requeueBackoff(repo.Status.RetryCount)}, nil
		}
		repo.Status.RetryCount++
		repo.Status.LastError = err.Error()
		if statusErr := r.setRepoStatus(ctx, &repo, phaseError, fmt.Sprintf("resolving ownerRef: %v", err), 0, ""); statusErr != nil {
			logger.Error(statusErr, "failed to update status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(repo.Status.RetryCount)}, nil
	}

	// spec.actions is opt-in: leaving it unset keeps the unit as it is in Forgejo.
	var hasActions *bool
	if repo.Spec.Actions != nil {
		hasActions = &repo.Spec.Actions.Enabled
	}

	// Ensure the repository exists in Forgejo.
	result, err := forgeClient.EnsureRepo(ctx, forgejoAdapter.RepoSpec{
		Owner:         ownerName,
		Name:          repo.Name,
		Description:   repo.Spec.Description,
		Private:       repo.Spec.Private,
		DefaultBranch: repo.Spec.DefaultBranch,
		AutoInit:      repo.Spec.AutoInit,
		Topics:        repo.Spec.Topics,
		IsUserRepo:    isUserRepo,
		HasActions:    hasActions,
	})
	if err != nil {
		logger.Error(err, "failed to ensure ForgeRepository", "repo", repo.Name, "org", ownerName)
		repo.Status.RetryCount++
		repo.Status.LastError = err.Error()
		if statusErr := r.setRepoStatus(ctx, &repo, phaseError, fmt.Sprintf("EnsureRepo failed: %v", err), 0, ""); statusErr != nil {
			logger.Error(statusErr, "failed to update ForgeRepository status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(repo.Status.RetryCount)}, nil
	}

	// Record the observed state of the Actions unit, whether or not this CR
	// manages it — it decides whether repository-scoped Actions secrets and
	// variables can work at all.
	repo.Status.ActionsEnabled = result.ActionsEnabled

	// Handle Woodpecker CI activation if requested.
	if repo.Spec.CI != nil && repo.Spec.CI.Enabled {
		wpClient, err := r.Clients.Woodpecker()
		if err != nil {
			logger.Info("Woodpecker client not ready, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}

		fullName := fmt.Sprintf("%s/%s", ownerName, repo.Name)
		if err := wpClient.EnsureRepoActive(ctx, fullName, result.ID); err != nil {
			logger.Error(err, "failed to activate repo in Woodpecker", "repo", fullName)
			repo.Status.RetryCount++
			repo.Status.LastError = err.Error()
			if statusErr := r.setRepoStatus(ctx, &repo, phaseError, fmt.Sprintf("Woodpecker activation failed: %v", err), result.ID, result.HTMLURL); statusErr != nil {
				logger.Error(statusErr, "failed to update ForgeRepository status")
			}
			return ctrl.Result{RequeueAfter: requeueBackoff(repo.Status.RetryCount)}, nil
		}
		logger.Info("Woodpecker CI activated", "repo", fullName)
	}

	// Sync collaborators
	if len(repo.Spec.Collaborators) > 0 {
		if err := r.syncCollaborators(ctx, &repo, forgeClient); err != nil {
			logger.Error(err, "failed to sync collaborators", "repo", repo.Name)
			repo.Status.RetryCount++
			repo.Status.LastError = err.Error()
			if statusErr := r.setRepoStatus(ctx, &repo, phaseError, fmt.Sprintf("collaborator sync failed: %v", err), result.ID, result.HTMLURL); statusErr != nil {
				logger.Error(statusErr, "failed to update ForgeRepository status")
			}
			return ctrl.Result{RequeueAfter: requeueBackoff(repo.Status.RetryCount)}, nil
		}
	}

	logger.Info("ForgeRepository synced", "name", repo.Name, "org", ownerName, "htmlURL", result.HTMLURL)

	// Single status update at the end — avoids intermediate "Syncing" update
	// that would change resourceVersion and cause conflict loops.
	repo.Status.RetryCount = 0
	repo.Status.LastError = ""
	if err := r.setRepoStatus(ctx, &repo, phaseReady, "Repository synced successfully", result.ID, result.HTMLURL); err != nil {
		return ctrl.Result{}, err
	}

	var repoList platformv1alpha1.ForgeRepositoryList
	if err := r.List(ctx, &repoList); err == nil {
		operator.SetManagedObjects("ForgeRepository", len(repoList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *ForgeRepositoryReconciler) handleRepoDeletion(ctx context.Context, repo *platformv1alpha1.ForgeRepository) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(repo, forgeFinalizerName) {
		if repo.Spec.DeletionPolicy == platformv1alpha1.DeletionPolicyDelete {
			fc, err := r.Clients.Forgejo()
			if err == nil {
				if delErr := fc.DeleteRepo(ctx, repo.Spec.OwnerRef.Name, repo.Name); delErr != nil {
					logger.Error(delErr, "failed to delete Forgejo repository, continuing with finalizer removal", "repo", repo.Name, "org", repo.Spec.OwnerRef.Name)
				}
			} else {
				logger.Error(err, "Forgejo client not ready during deletion, continuing with finalizer removal", "repo", repo.Name)
			}
		}
		controllerutil.RemoveFinalizer(repo, forgeFinalizerName)
		if err := r.Update(ctx, repo); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (r *ForgeRepositoryReconciler) setRepoStatus(
	ctx context.Context,
	repo *platformv1alpha1.ForgeRepository,
	phase, message string,
	forgeRepoID int64,
	htmlURL string,
) error {
	now := metav1.Now()
	repo.Status.Phase = phase
	repo.Status.LastSyncedAt = &now
	if forgeRepoID != 0 {
		repo.Status.ForgeRepoID = forgeRepoID
	}
	if htmlURL != "" {
		repo.Status.HTMLURL = htmlURL
	}

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: repo.Generation,
		LastTransitionTime: now,
	}
	if phase == phaseReady {
		condition.Status = metav1.ConditionTrue
		condition.Reason = "Synced"
		condition.Message = message
	} else {
		condition.Status = metav1.ConditionFalse
		condition.Reason = "SyncFailed"
		condition.Message = message
	}
	meta.SetStatusCondition(&repo.Status.Conditions, condition)

	var latest platformv1alpha1.ForgeRepository
	if err := r.Get(ctx, client.ObjectKeyFromObject(repo), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = repo.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

// syncCollaborators ensures the desired collaborators are set on the Forgejo repo,
// removing any that are no longer listed.
// If kind is specified, looks up that specific resource type.
// If kind is omitted, tries ForgeOrganization first, then PlatformUser.
// resolveOwnerRef resolves the ownerRef to a Forgejo owner name and whether it's a user.
func (r *ForgeRepositoryReconciler) resolveOwnerRef(ctx context.Context, repo *platformv1alpha1.ForgeRepository) (name string, isUser bool, err error) {
	ref := repo.Spec.OwnerRef

	if ref.Kind == "PlatformUser" {
		var user platformv1alpha1.PlatformUser
		if err := r.Get(ctx, client.ObjectKey{Name: ref.Name}, &user); err != nil {
			return "", false, err
		}
		return user.Spec.Username, true, nil
	}

	if ref.Kind == "ForgeOrganization" {
		var org platformv1alpha1.ForgeOrganization
		if err := r.Get(ctx, client.ObjectKey{Name: ref.Name}, &org); err != nil {
			return "", false, err
		}
		return org.Name, false, nil
	}

	// Auto-lookup: ForgeOrganization first, then PlatformUser
	var org platformv1alpha1.ForgeOrganization
	if err := r.Get(ctx, client.ObjectKey{Name: ref.Name}, &org); err == nil {
		return org.Name, false, nil
	}

	var user platformv1alpha1.PlatformUser
	if err := r.Get(ctx, client.ObjectKey{Name: ref.Name}, &user); err != nil {
		return "", false, err
	}
	return user.Spec.Username, true, nil
}

func (r *ForgeRepositoryReconciler) syncCollaborators(ctx context.Context, repo *platformv1alpha1.ForgeRepository, forgeClient forgejoAdapter.Client) error {
	logger := log.FromContext(ctx)
	owner := repo.Spec.OwnerRef.Name

	// Build desired map
	desired := make(map[string]string, len(repo.Spec.Collaborators))
	for _, c := range repo.Spec.Collaborators {
		// Resolve PlatformUser to get the Forgejo username
		var user platformv1alpha1.PlatformUser
		if err := r.Get(ctx, client.ObjectKey{Name: c.UserRef}, &user); err != nil {
			if apierrors.IsNotFound(err) {
				logger.Info("PlatformUser not found, skipping collaborator", "userRef", c.UserRef)
				continue
			}
			return fmt.Errorf("resolving PlatformUser %q: %w", c.UserRef, err)
		}
		if user.Status.Phase != phaseReady {
			logger.Info("PlatformUser not ready, skipping collaborator", "userRef", c.UserRef, "phase", user.Status.Phase)
			continue
		}
		desired[user.Spec.Username] = c.Permission
	}

	// Ensure desired collaborators
	for username, permission := range desired {
		if err := forgeClient.EnsureCollaborator(ctx, owner, repo.Name, username, permission); err != nil {
			return fmt.Errorf("ensuring collaborator %q: %w", username, err)
		}
		logger.Info("collaborator synced", "repo", repo.Name, "user", username, "permission", permission)
	}

	// Remove stale collaborators
	current, err := forgeClient.ListCollaborators(ctx, owner, repo.Name)
	if err != nil {
		return fmt.Errorf("listing collaborators: %w", err)
	}
	for _, username := range current {
		if _, ok := desired[username]; !ok {
			if err := forgeClient.RemoveCollaborator(ctx, owner, repo.Name, username); err != nil {
				logger.Error(err, "failed to remove stale collaborator", "user", username)
			}
		}
	}

	return nil
}

func (r *ForgeRepositoryReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.ForgeRepository{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(
			&platformv1alpha1.PlatformUser{},
			handler.EnqueueRequestsFromMapFunc(r.findReposForUser),
		).
		Watches(
			&platformv1alpha1.ForgeOrganization{},
			handler.EnqueueRequestsFromMapFunc(r.findReposForOwner),
		).
		Named("forgerepository").
		Complete(r)
}

// findReposForOwner returns reconcile requests for ForgeRepositories owned by the given org.
func (r *ForgeRepositoryReconciler) findReposForOwner(ctx context.Context, obj client.Object) []ctrl.Request {
	var repos platformv1alpha1.ForgeRepositoryList
	if err := r.List(ctx, &repos); err != nil {
		return nil
	}
	var requests []ctrl.Request
	for _, repo := range repos.Items {
		if repo.Spec.OwnerRef.Name == obj.GetName() {
			requests = append(requests, ctrl.Request{
				NamespacedName: client.ObjectKeyFromObject(&repo),
			})
		}
	}
	return requests
}

// findReposForUser returns reconcile requests for all ForgeRepositories that reference the given PlatformUser.
func (r *ForgeRepositoryReconciler) findReposForUser(ctx context.Context, obj client.Object) []ctrl.Request {
	var repos platformv1alpha1.ForgeRepositoryList
	if err := r.List(ctx, &repos); err != nil {
		return nil
	}
	var requests []ctrl.Request
	for _, repo := range repos.Items {
		// Match ownerRef
		if repo.Spec.OwnerRef.Name == obj.GetName() {
			requests = append(requests, ctrl.Request{
				NamespacedName: client.ObjectKeyFromObject(&repo),
			})
			continue
		}
		// Match collaborators
		for _, c := range repo.Spec.Collaborators {
			if c.UserRef == obj.GetName() {
				requests = append(requests, ctrl.Request{
					NamespacedName: client.ObjectKeyFromObject(&repo),
				})
				break
			}
		}
	}
	return requests
}

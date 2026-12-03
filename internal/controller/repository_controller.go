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

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

// RepositoryReconciler reconciles a Repository object.
type RepositoryReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=repositories,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=repositories/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=repositories/finalizers,verbs=update

func (r *RepositoryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var repo forgejov1alpha1.Repository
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

	// The claim comes before the finalizer, and that order is the whole safety
	// of this: a resource that loses must not carry one. If it did, removing the
	// duplicate manifest would run its deletion path and delete the real Forgejo
	// object — which belongs to the winner, not to it.
	var contenders forgejov1alpha1.RepositoryList
	if err := r.List(ctx, &contenders); err != nil {
		return ctrl.Result{}, err
	}
	if owner, mine := claimIsOurs(&repo, itemPtrs(contenders.Items)); !mine {
		repo.Status.LastError = claimConflictMessage(owner)
		if controllerutil.RemoveFinalizer(&repo, forgeFinalizerName) {
			if err := r.Update(ctx, &repo); err != nil {
				return ctrl.Result{}, err
			}
		}
		if statusErr := r.setRepoStatus(ctx, &repo, phaseError, claimConflictMessage(owner), 0, ""); statusErr != nil {
			logger.Error(statusErr, "failed to update Repository status")
		}
		repo.Status.RetryCount++
		return ctrl.Result{RequeueAfter: requeueBackoff(repo.Status.RetryCount)}, nil
	}

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&repo, forgeFinalizerName) {
		controllerutil.AddFinalizer(&repo, forgeFinalizerName)
		if err := r.Update(ctx, &repo); err != nil {
			return ctrl.Result{}, err
		}
		return requeueNow, nil
	}

	forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, &repo)
	if err != nil {
		if forgejoNotReady(err) {
			logger.Info("the bound Forgejo has not reconciled yet, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		// What is left is configuration: the instance does not exist, or this
		// namespace may not bind to it. Requeuing quietly would leave that
		// invisible in `kubectl get`.
		repo.Status.RetryCount++
		repo.Status.LastError = fmt.Sprintf("resolving the bound Forgejo: %v", err)
		if statusErr := r.setRepoStatus(ctx, &repo, phaseError, fmt.Sprintf("resolving the bound Forgejo: %v", err), 0, ""); statusErr != nil {
			logger.Error(statusErr, "failed to update Repository status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(repo.Status.RetryCount)}, nil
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

	// Every unit and merge setting is opt-in: leaving one unset keeps it as it is
	// in Forgejo, which is what makes adoption non-destructive.
	spec := forgejoAdapter.RepoSpec{
		Owner:         ownerName,
		Name:          repo.ForgejoName(),
		Description:   repo.Spec.Description,
		Private:       repo.Spec.Private,
		DefaultBranch: repo.Spec.DefaultBranch,
		AutoInit:      repo.Spec.AutoInit,
		Topics:        repo.Spec.Topics,
		IsUserRepo:    isUserRepo,
		Website:       repo.Spec.Website,
		Archived:      repo.Spec.Archived,
	}
	if u := repo.Spec.Units; u != nil {
		spec.HasActions, spec.HasIssues, spec.HasWiki = u.Actions, u.Issues, u.Wiki
		spec.HasPullRequests, spec.HasProjects = u.PullRequests, u.Projects
		spec.HasReleases, spec.HasPackages = u.Releases, u.Packages
	}
	if m := repo.Spec.Merge; m != nil {
		spec.AllowMerge, spec.AllowRebase = m.AllowMerge, m.AllowRebase
		spec.AllowRebaseMerge, spec.AllowSquash = m.AllowRebaseMerge, m.AllowSquash
		spec.AllowFastForwardOnly = m.AllowFastForwardOnly
		spec.DefaultMergeStyle = m.DefaultStyle
		spec.AllowRebaseUpdate, spec.DefaultUpdateStyle = m.AllowRebaseUpdate, m.DefaultUpdateStyle
		spec.DeleteBranchAfterMerge = m.DeleteBranchAfterMerge
		spec.IgnoreWhitespaceConflicts = m.IgnoreWhitespaceConflicts
	}

	// Ensure the repository exists in Forgejo.
	result, err := forgeClient.EnsureRepo(ctx, spec)
	if err != nil {
		logger.Error(err, "failed to ensure Repository", "repo", repo.ForgejoName(), "org", ownerName)
		repo.Status.RetryCount++
		repo.Status.LastError = err.Error()
		if statusErr := r.setRepoStatus(ctx, &repo, phaseError, fmt.Sprintf("EnsureRepo failed: %v", err), 0, ""); statusErr != nil {
			logger.Error(statusErr, "failed to update Repository status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(repo.Status.RetryCount)}, nil
	}

	// The repository now exists under this owner. Deletion goes by what is
	// recorded here rather than by spec.ownerRef.name, which is the owner's
	// resource name and, for a User, not its Forgejo name.
	repo.Status.Owner = ownerName

	// Record the observed state of the Actions unit, whether or not this CR
	// manages it — it decides whether repository-scoped Actions secrets and
	// variables can work at all.
	repo.Status.ActionsEnabled = result.ActionsEnabled

	// What follows is independent of one another, so each part runs regardless
	// of how the ones before it fared and the failures are reported together.
	// Stopping at the first would let a single unreachable mirror remote leave a
	// repository without its deploy keys and its collaborators — the same shape
	// of bug as putting them behind the collaborator guard.
	var problems []string

	// Forgejo answers 200 to a default-branch change it will not make — pointing
	// it at a branch that does not exist is silently refused. Reporting Ready
	// there would claim the spec was met when it was not. It resolves by itself
	// the moment the branch appears.
	if repo.Spec.DefaultBranch != "" && result.DefaultBranch != "" && result.DefaultBranch != repo.Spec.DefaultBranch {
		problems = append(problems, fmt.Sprintf(
			"spec.defaultBranch is %q but the repository still uses %q: Forgejo will not point the default at a branch that does not exist",
			repo.Spec.DefaultBranch, result.DefaultBranch))
	}

	// Push mirrors and deploy keys, both outside the collaborator guard: they have
	// nothing to do with collaborators, and putting them inside it means a
	// repository with none of those silently gets neither. Each returns what it
	// did manage alongside its error, so a partial result still reaches status.
	mirrors, err := syncPushMirrors(ctx, r.Client, r.Scheme, forgeClient, &repo, ownerName)
	if err != nil {
		logger.Error(err, "failed to sync push mirrors", "repo", repo.ForgejoName())
		problems = append(problems, fmt.Sprintf("push mirrors: %v", err))
	}
	repo.Status.PushMirrors = mirrors

	keys, err := syncDeployKeys(ctx, r.Client, r.Scheme, forgeClient, &repo, ownerName)
	if err != nil {
		logger.Error(err, "failed to sync deploy keys", "repo", repo.ForgejoName())
		problems = append(problems, fmt.Sprintf("deploy keys: %v", err))
	}
	repo.Status.DeployKeys = keys

	teams, err := syncRepoTeams(ctx, r.Client, forgeClient, &repo, ownerName, isUserRepo)
	if err != nil {
		logger.Error(err, "failed to sync repository teams", "repo", repo.ForgejoName())
		problems = append(problems, fmt.Sprintf("teams: %v", err))
	}
	repo.Status.Teams = teams

	if len(repo.Spec.Collaborators) > 0 {
		if err := r.syncCollaborators(ctx, &repo, forgeClient, ownerName); err != nil {
			logger.Error(err, "failed to sync collaborators", "repo", repo.ForgejoName())
			problems = append(problems, fmt.Sprintf("collaborators: %v", err))
		}
	}

	if len(problems) > 0 {
		msg := strings.Join(problems, "; ")
		repo.Status.RetryCount++
		repo.Status.LastError = msg
		if statusErr := r.setRepoStatus(ctx, &repo, phaseError, msg, result.ID, result.HTMLURL); statusErr != nil {
			logger.Error(statusErr, "failed to update Repository status")
		}
		return ctrl.Result{RequeueAfter: requeueBackoff(repo.Status.RetryCount)}, nil
	}

	logger.Info("Repository synced", "name", repo.ForgejoName(), "org", ownerName, "htmlURL", result.HTMLURL)

	// Single status update at the end — avoids intermediate "Syncing" update
	// that would change resourceVersion and cause conflict loops.
	repo.Status.RetryCount = 0
	repo.Status.LastError = ""
	if err := r.setRepoStatus(ctx, &repo, phaseReady, "Repository synced successfully", result.ID, result.HTMLURL); err != nil {
		return ctrl.Result{}, err
	}

	var repoList forgejov1alpha1.RepositoryList
	if err := r.List(ctx, &repoList); err == nil {
		recordResources("Repository", itemPtrs(repoList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *RepositoryReconciler) handleRepoDeletion(ctx context.Context, repo *forgejov1alpha1.Repository) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(repo, forgeFinalizerName) {
		if repo.Spec.DeletionPolicy == forgejov1alpha1.DeletionPolicyDelete {
			fc, err := forgeClientFor(ctx, r.Client, r.Clients, repo)
			switch owner, ownerErr := r.forgejoOwnerForDeletion(ctx, repo); {
			case err != nil:
				logger.Error(err, "Forgejo client not ready during deletion, continuing with finalizer removal", "repo", repo.ForgejoName())
			case ownerErr != nil:
				// Guessing the owner from spec.ownerRef.name could name a
				// different account's repository, and the controller's token is
				// an admin's. Leaving the repository behind is the safe miss.
				logger.Error(ownerErr, "not deleting the Forgejo repository: its owner is not known, continuing with finalizer removal", "repo", repo.ForgejoName(), "ownerRef", repo.Spec.OwnerRef.Name)
			default:
				if delErr := fc.DeleteRepo(ctx, owner, repo.ForgejoName()); delErr != nil {
					logger.Error(delErr, "failed to delete Forgejo repository, continuing with finalizer removal", "repo", repo.ForgejoName(), "owner", owner)
				}
			}
		}
		controllerutil.RemoveFinalizer(repo, forgeFinalizerName)
		if err := r.Update(ctx, repo); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

// forgejoOwnerForDeletion is the Forgejo owner to delete the repository under:
// the one recorded when it was synced, or — for a resource synced before that
// was recorded — the owner resolved now. It never falls back to
// spec.ownerRef.name, which for a User is a resource name, not an account.
func (r *RepositoryReconciler) forgejoOwnerForDeletion(ctx context.Context, repo *forgejov1alpha1.Repository) (string, error) {
	if repo.Status.Owner != "" {
		return repo.Status.Owner, nil
	}
	owner, _, err := r.resolveOwnerRef(ctx, repo)
	if err != nil {
		return "", fmt.Errorf("no status.owner recorded and spec.ownerRef %q does not resolve: %w", repo.Spec.OwnerRef.Name, err)
	}
	return owner, nil
}

func (r *RepositoryReconciler) setRepoStatus(
	ctx context.Context,
	repo *forgejov1alpha1.Repository,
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

	var latest forgejov1alpha1.Repository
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
// If kind is omitted, tries Organization first, then User.
// resolveOwnerRef resolves the ownerRef to a Forgejo owner name and whether it's a user.
func (r *RepositoryReconciler) resolveOwnerRef(ctx context.Context, repo *forgejov1alpha1.Repository) (name string, isUser bool, err error) {
	ref := repo.Spec.OwnerRef

	if ref.Kind == "User" {
		var user forgejov1alpha1.User
		if err := r.Get(ctx, client.ObjectKey{Namespace: repo.Namespace, Name: ref.Name}, &user); err != nil {
			return "", false, err
		}
		return user.Spec.Username, true, nil
	}

	if ref.Kind == "Organization" {
		var org forgejov1alpha1.Organization
		if err := r.Get(ctx, client.ObjectKey{Namespace: repo.Namespace, Name: ref.Name}, &org); err != nil {
			return "", false, err
		}
		return org.Name, false, nil
	}

	// Auto-lookup: Organization first, then User
	var org forgejov1alpha1.Organization
	if err := r.Get(ctx, client.ObjectKey{Namespace: repo.Namespace, Name: ref.Name}, &org); err == nil {
		return org.Name, false, nil
	}

	var user forgejov1alpha1.User
	if err := r.Get(ctx, client.ObjectKey{Namespace: repo.Namespace, Name: ref.Name}, &user); err != nil {
		return "", false, err
	}
	return user.Spec.Username, true, nil
}

// owner is the resolved Forgejo owner, not spec.ownerRef.name.
func (r *RepositoryReconciler) syncCollaborators(ctx context.Context, repo *forgejov1alpha1.Repository, forgeClient forgejoAdapter.Client, owner string) error {
	logger := log.FromContext(ctx)

	// Build desired map
	desired := make(map[string]string, len(repo.Spec.Collaborators))
	for _, c := range repo.Spec.Collaborators {
		// Resolve User to get the Forgejo username
		var user forgejov1alpha1.User
		if err := r.Get(ctx, client.ObjectKey{Namespace: repo.Namespace, Name: c.UserRef}, &user); err != nil {
			if apierrors.IsNotFound(err) {
				logger.Info("User not found, skipping collaborator", "userRef", c.UserRef)
				continue
			}
			return fmt.Errorf("resolving User %q: %w", c.UserRef, err)
		}
		if user.Status.Phase != phaseReady {
			logger.Info("User not ready, skipping collaborator", "userRef", c.UserRef, "phase", user.Status.Phase)
			continue
		}
		desired[user.Spec.Username] = c.Permission
	}

	// Ensure desired collaborators
	for username, permission := range desired {
		if err := forgeClient.EnsureCollaborator(ctx, owner, repo.ForgejoName(), username, permission); err != nil {
			return fmt.Errorf("ensuring collaborator %q: %w", username, err)
		}
		logger.Info("collaborator synced", "repo", repo.ForgejoName(), "user", username, "permission", permission)
	}

	// Remove stale collaborators
	current, err := forgeClient.ListCollaborators(ctx, owner, repo.ForgejoName())
	if err != nil {
		return fmt.Errorf("listing collaborators: %w", err)
	}
	for _, username := range current {
		if _, ok := desired[username]; !ok {
			if err := forgeClient.RemoveCollaborator(ctx, owner, repo.ForgejoName(), username); err != nil {
				logger.Error(err, "failed to remove stale collaborator", "user", username)
			}
		}
	}

	return nil
}

func (r *RepositoryReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgejov1alpha1.Repository{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(
			&forgejov1alpha1.User{},
			handler.EnqueueRequestsFromMapFunc(r.findReposForUser),
		).
		Watches(
			&forgejov1alpha1.Organization{},
			handler.EnqueueRequestsFromMapFunc(r.findReposForOwner),
		).
		// A Team that is only now created or has only now become Ready has to
		// reach the repositories that name it. Without this a repository whose
		// team was applied in the same breath reports "team is not ready yet"
		// and stays that way until something else happens to it.
		Watches(
			&forgejov1alpha1.Team{},
			handler.EnqueueRequestsFromMapFunc(r.findReposForTeam),
		).
		// A change to the instance has to reach what is bound to it. Without this
		// a tightened spec.allowedFrom, a rotated credential or a moved URL
		// takes effect only on resources that happen to change afterwards.
		// Filtered on generation, so the instance's own status writes — one per
		// reconcile — do not wake everything.
		Watches(
			&forgejov1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.repositorysForForgejo),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("repository").
		Complete(r)
}

// findReposForOwner returns reconcile requests for ForgeRepositories owned by the given org.
func (r *RepositoryReconciler) findReposForOwner(ctx context.Context, obj client.Object) []ctrl.Request {
	var repos forgejov1alpha1.RepositoryList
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

// findReposForUser returns reconcile requests for all ForgeRepositories that reference the given User.
func (r *RepositoryReconciler) findReposForUser(ctx context.Context, obj client.Object) []ctrl.Request {
	var repos forgejov1alpha1.RepositoryList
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

// findReposForTeam returns reconcile requests for the Repositories that name the
// given Team. Namespace-scoped, because a teamRef only ever means a Team beside
// the Repository that names it.
func (r *RepositoryReconciler) findReposForTeam(ctx context.Context, obj client.Object) []ctrl.Request {
	var repos forgejov1alpha1.RepositoryList
	if err := r.List(ctx, &repos, client.InNamespace(obj.GetNamespace())); err != nil {
		return nil
	}
	var requests []ctrl.Request
	for i := range repos.Items {
		for _, t := range repos.Items[i].Spec.Teams {
			if t.TeamRef == obj.GetName() {
				requests = append(requests, ctrl.Request{
					NamespacedName: client.ObjectKeyFromObject(&repos.Items[i]),
				})
				break
			}
		}
	}
	return requests
}

// repositorysForForgejo enqueues the Repositorys bound to a changed Forgejo.
func (r *RepositoryReconciler) repositorysForForgejo(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgejov1alpha1.RepositoryList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	return boundToForgejo(itemPtrs(list.Items), client.ObjectKeyFromObject(obj))
}

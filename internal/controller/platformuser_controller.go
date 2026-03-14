package controller

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
	"forgejo.metapatrol.local/platform/platform-operator/internal/operator"
)

const platformUserFinalizerName = "metapatrol.local/platformuser-cleanup"

// PlatformUserReconciler reconciles a PlatformUser object.
type PlatformUserReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=metapatrol.local,resources=platformusers,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metapatrol.local,resources=platformusers/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metapatrol.local,resources=platformusers/finalizers,verbs=update

func (r *PlatformUserReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var user platformv1alpha1.PlatformUser
	if err := r.Get(ctx, req.NamespacedName, &user); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Handle deletion
	if !user.DeletionTimestamp.IsZero() {
		return r.handleUserDeletion(ctx, &user)
	}

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&user, platformUserFinalizerName) {
		controllerutil.AddFinalizer(&user, platformUserFinalizerName)
		if err := r.Update(ctx, &user); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	forgeClient, err := r.Clients.Forgejo()
	if err != nil {
		logger.Info("Forgejo client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	// --- Forgejo: ensure user exists ---
	created, err := forgeClient.EnsureUser(ctx, forgejoAdapter.UserSpec{
		LoginName: user.Spec.Username,
		Email:     user.Spec.Email,
		FullName:  user.Spec.FullName,
		Password:  generateUserInitialPassword(user.Spec.Username),
	})
	if err != nil {
		return r.fail(ctx, &user, fmt.Sprintf("EnsureUser failed: %v", err))
	}

	// --- Forgejo: SSH key ---
	if user.Spec.SSHPublicKey != "" {
		keyTitle := fmt.Sprintf("%s-operator-managed", user.Spec.Username)
		if err := forgeClient.EnsureSSHKey(ctx, user.Spec.Username, keyTitle, user.Spec.SSHPublicKey); err != nil {
			return r.fail(ctx, &user, fmt.Sprintf("EnsureSSHKey failed: %v", err))
		}
	}

	logger.Info("PlatformUser synced", "username", user.Spec.Username)

	user.Status.RetryCount = 0
	user.Status.LastError = ""
	if err := r.setStatus(ctx, &user, phaseReady, "User synced successfully", created || user.Status.ForgeUserCreated); err != nil {
		return ctrl.Result{}, err
	}

	var userList platformv1alpha1.PlatformUserList
	if err := r.List(ctx, &userList); err == nil {
		operator.SetManagedObjects("PlatformUser", len(userList.Items))
	}
	return ctrl.Result{}, nil
}

func (r *PlatformUserReconciler) fail(ctx context.Context, user *platformv1alpha1.PlatformUser, message string) (ctrl.Result, error) {
	user.Status.RetryCount++
	user.Status.LastError = message
	_ = r.setStatus(ctx, user, phaseError, message, user.Status.ForgeUserCreated)
	return ctrl.Result{RequeueAfter: requeueBackoff(user.Status.RetryCount)}, nil
}

func (r *PlatformUserReconciler) setStatus(
	ctx context.Context,
	user *platformv1alpha1.PlatformUser,
	phase, message string,
	forgeUserCreated bool,
) error {
	now := metav1.Now()
	user.Status.Phase = phase
	user.Status.LastSyncedAt = &now
	user.Status.ForgeUserCreated = forgeUserCreated

	condition := metav1.Condition{
		Type:               conditionTypeSynced,
		ObservedGeneration: user.Generation,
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
	meta.SetStatusCondition(&user.Status.Conditions, condition)

	return r.Status().Update(ctx, user)
}

func (r *PlatformUserReconciler) handleUserDeletion(ctx context.Context, user *platformv1alpha1.PlatformUser) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(user, platformUserFinalizerName) {
		if user.Spec.DeletionPolicy == platformv1alpha1.DeletionPolicyDelete {
			// Non-blocking: log errors but always proceed with finalizer removal
			logger.Info("DeletionPolicy=Delete set but Forgejo user deletion not implemented; skipping",
				"username", user.Spec.Username)
		}

		controllerutil.RemoveFinalizer(user, platformUserFinalizerName)
		if err := r.Update(ctx, user); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (r *PlatformUserReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.PlatformUser{}).
		Named("platformuser").
		Complete(r)
}

// generateUserInitialPassword generates a deterministic initial password.
// The user must change it on first login.
func generateUserInitialPassword(username string) string {
	return fmt.Sprintf("Change-Me-%s-1!", username)
}

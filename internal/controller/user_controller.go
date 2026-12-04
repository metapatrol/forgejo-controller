package controller

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	forgejoAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/clients"
)

const userFinalizerName = "forgejo.metapatrol.com/user-cleanup"

// UserReconciler reconciles a User object.
type UserReconciler struct {
	client.Client
	Scheme  *runtime.Scheme
	Clients *clients.Store
}

// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=users,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=users/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=forgejo.metapatrol.com,resources=users/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;patch;delete

func (r *UserReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var user forgejov1alpha1.User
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

	// The claim comes before the finalizer, and that order is the whole safety
	// of this: a resource that loses must not carry one. If it did, removing the
	// duplicate manifest would run its deletion path and delete the real Forgejo
	// object — which belongs to the winner, not to it.
	var contenders forgejov1alpha1.UserList
	if err := r.List(ctx, &contenders); err != nil {
		return ctrl.Result{}, err
	}
	if owner, mine := claimIsOurs(&user, itemPtrs(contenders.Items)); !mine {
		user.Status.LastError = claimConflictMessage(owner)
		if controllerutil.RemoveFinalizer(&user, userFinalizerName) {
			if err := r.Update(ctx, &user); err != nil {
				return ctrl.Result{}, err
			}
		}
		if statusErr := r.setStatus(ctx, &user, phaseError, claimConflictMessage(owner), user.Status.ForgeUserCreated); statusErr != nil {
			logger.Error(statusErr, "failed to update User status")
		}
		user.Status.RetryCount++
		return ctrl.Result{RequeueAfter: requeueBackoff(user.Status.RetryCount)}, nil
	}

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&user, userFinalizerName) {
		controllerutil.AddFinalizer(&user, userFinalizerName)
		if err := r.Update(ctx, &user); err != nil {
			return ctrl.Result{}, err
		}
		return requeueNow, nil
	}

	forgeClient, err := forgeClientFor(ctx, r.Client, r.Clients, &user)
	if err != nil {
		if forgejoNotReady(err) {
			logger.Info("the bound Forgejo has not reconciled yet, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		// What is left is configuration: the instance does not exist, or this
		// namespace may not bind to it. Requeuing quietly would leave that
		// invisible in `kubectl get`.
		return r.fail(ctx, &user, fmt.Sprintf("resolving the bound Forgejo: %v", err))
	}

	// --- Resolve or generate password ---
	password, missing, err := r.resolvePassword(ctx, &user)
	if err != nil {
		return r.fail(ctx, &user, fmt.Sprintf("resolving password: %v", err))
	}

	// --- Forgejo: ensure user exists ---
	created, err := forgeClient.EnsureUser(ctx, forgejoAdapter.UserSpec{
		LoginName: user.Spec.Username,
		Email:     user.Spec.Email,
		FullName:  user.Spec.FullName,
		Password:  password,
	})
	if err != nil {
		return r.fail(ctx, &user, fmt.Sprintf("EnsureUser failed: %v", err))
	}
	if created {
		// Recorded at once rather than with the final status: should storing
		// the password fail below, the next reconcile still knows the account
		// is the controller's own and may have its password set.
		user.Status.ForgeUserCreated = true
	}
	if missing {
		if created {
			err = r.storeCredentials(ctx, &user, password)
		} else {
			err = r.settleLostCredentials(ctx, &user, password, forgeClient)
		}
		if err != nil {
			return r.fail(ctx, &user, fmt.Sprintf("credentials: %v", err))
		}
	}

	// --- Forgejo: SSH key ---
	if user.Spec.SSHPublicKey != "" {
		keyTitle := fmt.Sprintf("%s-operator-managed", user.Spec.Username)
		if err := forgeClient.EnsureSSHKey(ctx, user.Spec.Username, keyTitle, user.Spec.SSHPublicKey); err != nil {
			return r.fail(ctx, &user, fmt.Sprintf("EnsureSSHKey failed: %v", err))
		}
	} else if user.Spec.SSH != nil && user.Spec.SSH.AutoGenerate {
		pubKey, err := r.ensureSSHKeypair(ctx, &user)
		if err != nil {
			return r.fail(ctx, &user, fmt.Sprintf("SSH keygen failed: %v", err))
		}
		keyTitle := fmt.Sprintf("%s-operator-managed", user.Spec.Username)
		if err := forgeClient.EnsureSSHKey(ctx, user.Spec.Username, keyTitle, pubKey); err != nil {
			return r.fail(ctx, &user, fmt.Sprintf("EnsureSSHKey failed: %v", err))
		}
	}

	// --- Forgejo: administrator flag ---
	if user.Spec.Admin != nil {
		if err := r.ensureAdminFlag(ctx, &user, forgeClient); err != nil {
			return r.fail(ctx, &user, err.Error())
		}
	}

	// --- Forgejo: account policy, when the resource declares any of it ---
	if user.Spec.Policy != nil {
		if err := r.applyUserPolicy(ctx, &user, forgeClient); err != nil {
			return r.fail(ctx, &user, fmt.Sprintf("applying account policy failed: %v", err))
		}
	}

	// --- Forgejo: provision per-user PAT if requested ---
	if user.Spec.ForgejoToken != nil {
		if err := r.ensureForgejoPAT(ctx, &user, password, forgeClient); err != nil {
			return r.fail(ctx, &user, fmt.Sprintf("forgejo PAT provisioning failed: %v", err))
		}
	}

	logger.Info("User synced", "username", user.Spec.Username)

	user.Status.RetryCount = 0
	user.Status.LastError = ""
	if err := r.setStatus(ctx, &user, phaseReady, "User synced successfully", created || user.Status.ForgeUserCreated); err != nil {
		return ctrl.Result{}, err
	}

	var userList forgejov1alpha1.UserList
	if err := r.List(ctx, &userList); err == nil {
		recordResources("User", itemPtrs(userList.Items))
	}
	return ctrl.Result{}, nil
}

// ensureAdminFlag brings the Forgejo administrator flag in line with
// spec.admin. It reads the current state first, both to avoid writing on every
// reconcile and because the edit has to carry the account's login_name and
// source_id back unchanged.
func (r *UserReconciler) ensureAdminFlag(
	ctx context.Context,
	user *forgejov1alpha1.User,
	forgeClient forgejoAdapter.Client,
) error {
	logger := log.FromContext(ctx)
	desired := *user.Spec.Admin

	account, err := forgeClient.GetUser(ctx, user.Spec.Username)
	if err != nil {
		return fmt.Errorf("reading admin flag: %w", err)
	}

	if account.IsAdmin == desired {
		user.Status.Admin = &account.IsAdmin
		return nil
	}

	// Demoting the last administrator would lock the instance out of its own
	// admin API — including the controller, which could then no longer undo it.
	if !desired {
		admins, err := forgeClient.CountAdmins(ctx)
		if err != nil {
			return fmt.Errorf("counting administrators: %w", err)
		}
		if admins <= 1 {
			return fmt.Errorf("refusing to demote %q: it is the last Forgejo administrator, "+
				"promote another user first", user.Spec.Username)
		}
	}

	if err := forgeClient.SetUserAdmin(ctx, account, desired); err != nil {
		return fmt.Errorf("setting admin flag: %w", err)
	}
	logger.Info("Forgejo admin flag changed", "username", user.Spec.Username, "admin", desired)

	user.Status.Admin = &desired
	return nil
}

func (r *UserReconciler) fail(ctx context.Context, user *forgejov1alpha1.User, message string) (ctrl.Result, error) {
	user.Status.RetryCount++
	user.Status.LastError = message
	_ = r.setStatus(ctx, user, phaseError, message, user.Status.ForgeUserCreated)
	return ctrl.Result{RequeueAfter: requeueBackoff(user.Status.RetryCount)}, nil
}

func (r *UserReconciler) setStatus(
	ctx context.Context,
	user *forgejov1alpha1.User,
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

	var latest forgejov1alpha1.User
	if err := r.Get(ctx, client.ObjectKeyFromObject(user), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = user.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *UserReconciler) handleUserDeletion(ctx context.Context, user *forgejov1alpha1.User) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(user, userFinalizerName) {
		fc, clientErr := forgeClientFor(ctx, r.Client, r.Clients, user)
		if clientErr != nil {
			logger.Error(clientErr, "Forgejo client not ready during deletion, continuing with finalizer removal")
		}

		// The PAT goes back whatever the deletion policy says, and before
		// anything else does.
		//
		// spec.deletionPolicy is about the Forgejo account. A token is not the
		// account: the controller issued it, the Secret holding it is removed a
		// few lines below either way, and what would be left is a credential
		// nobody holds and nobody can rotate — usable by whoever kept a copy,
		// invisible to everyone else. Rotation already revokes the token it
		// replaces; this was the one path that left one behind.
		//
		// It has to come first because revoking needs the account's password —
		// Forgejo's token endpoint takes basic auth and nothing else — and that
		// password lives in a Secret this function is about to delete.
		if clientErr == nil && user.Status.ForgejoTokenID != 0 {
			r.revokeManagedPAT(ctx, fc, user)
		}

		if clientErr == nil && user.Spec.DeletionPolicy == forgejov1alpha1.DeletionPolicyDelete {
			if delErr := fc.DeleteUser(ctx, user.Spec.Username); delErr != nil {
				logger.Error(delErr, "failed to delete Forgejo user, continuing with finalizer removal",
					"username", user.Spec.Username)
			} else {
				logger.Info("Forgejo user deleted", "username", user.Spec.Username)
			}
		}

		// Clean up controller-owned Secrets (SSH private key, credentials, Forgejo PAT).
		// We only delete Secrets that carry our managed-by label so user-provided
		// Secrets (e.g. a pre-created credentials Secret) are never touched.
		if user.Status.SSHSecretName != "" {
			r.deleteManagedSecret(ctx, user.Namespace, user.Status.SSHSecretName, "ssh keypair")
		}
		if user.Status.ForgejoTokenSecretName != "" {
			r.deleteManagedSecret(ctx, user.Namespace, user.Status.ForgejoTokenSecretName, "forgejo PAT")
		}
		if user.Spec.Credentials != nil && user.Spec.Credentials.SecretRef != "" {
			r.deleteManagedSecret(ctx, user.Namespace, user.Spec.Credentials.SecretRef, "credentials")
		}

		controllerutil.RemoveFinalizer(user, userFinalizerName)
		if err := r.Update(ctx, user); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

// revokeManagedPAT takes back the personal access token the controller issued for
// this user. Failure is logged and never fatal: a finalizer that cannot be
// removed because a token would not die leaves the resource stuck forever,
// which is worse than the token outliving it.
func (r *UserReconciler) revokeManagedPAT(ctx context.Context, fc forgejoAdapter.Client, user *forgejov1alpha1.User) {
	logger := log.FromContext(ctx)

	password := r.storedPassword(ctx, user)
	if password == "" {
		logger.Info("cannot revoke the Forgejo PAT: no stored password to authenticate with",
			"username", user.Spec.Username, "tokenID", user.Status.ForgejoTokenID)
		return
	}
	if err := fc.RevokeUserPAT(ctx, user.Spec.Username, password, user.Status.ForgejoTokenID); err != nil {
		logger.Error(err, "revoking the Forgejo PAT failed, continuing with finalizer removal",
			"username", user.Spec.Username, "tokenID", user.Status.ForgejoTokenID)
		return
	}
	logger.Info("Forgejo PAT revoked", "username", user.Spec.Username, "tokenID", user.Status.ForgejoTokenID)
}

// storedPassword reads the account password out of the Secret the spec names,
// and makes nothing.
//
// resolvePassword is the wrong tool on the way out: it creates a Secret when it
// finds none, which would leave a credential behind for a resource that is being
// deleted — and generate a password that was never the account's anyway.
func (r *UserReconciler) storedPassword(ctx context.Context, user *forgejov1alpha1.User) string {
	if user.Spec.Credentials == nil || user.Spec.Credentials.SecretRef == "" {
		return ""
	}
	var secret corev1.Secret
	key := types.NamespacedName{Namespace: user.Namespace, Name: user.Spec.Credentials.SecretRef}
	if err := r.Get(ctx, key, &secret); err != nil {
		return ""
	}
	return string(secret.Data["password"])
}

// ownSecretInPlace puts this User's controller reference on a Secret that is
// about to be written, and reports whether that changed anything.
//
// The reference is what actually collects the Secret when the User goes. The
// finalizer removes it too, but only while there is a controller left to run
// the finalizer — a controller that has been uninstalled, or a finalizer
// stripped by hand, leaves the Secret behind holding a live credential. That is
// not a hypothetical: it is how the resources this controller adopts arrive.
//
// A Secret another controller owns is left as it is. Ownership is housekeeping,
// and none of it is worth failing a reconcile over, so every outcome here is
// logged and no outcome is an error.
func (r *UserReconciler) ownSecretInPlace(ctx context.Context, user *forgejov1alpha1.User, secret *corev1.Secret) bool {
	logger := log.FromContext(ctx)

	if owner := metav1.GetControllerOf(secret); owner != nil {
		if owner.UID == user.UID {
			return false
		}
		logger.Info("secret already has a controller, leaving its ownership alone",
			"secret", secret.Name, "owner", owner.Kind+"/"+owner.Name)
		return false
	}
	if err := controllerutil.SetControllerReference(user, secret, r.Scheme); err != nil {
		logger.Error(err, "could not take ownership of secret", "secret", secret.Name)
		return false
	}
	return true
}

// adoptSecret takes ownership of a Secret the controller found rather than made.
//
// The three places that need it all reached the same end: a Secret from a
// previous controller kept its data and its label and never got an owner, so the
// promise made where it is created held only for Secrets this controller created
// itself.
func (r *UserReconciler) adoptSecret(ctx context.Context, user *forgejov1alpha1.User, name string) {
	logger := log.FromContext(ctx)

	var secret corev1.Secret
	if err := r.Get(ctx, types.NamespacedName{Namespace: user.Namespace, Name: name}, &secret); err != nil {
		if !apierrors.IsNotFound(err) {
			logger.Error(err, "could not read secret to take ownership of it", "secret", name)
		}
		return
	}
	if !r.ownSecretInPlace(ctx, user, &secret) {
		return
	}
	if err := r.Update(ctx, &secret); err != nil {
		logger.Error(err, "could not record ownership of secret", "secret", name)
		return
	}
	logger.Info("adopted an existing secret", "secret", name)
}

// deleteManagedSecret deletes a K8s Secret in the User's own namespace, but only
// if it carries the "app.kubernetes.io/managed-by: forgejo-controller" label.
// User-provided Secrets that happen to share a name are never touched. Errors are
// logged but non-fatal.
func (r *UserReconciler) deleteManagedSecret(ctx context.Context, ns, name, kind string) {
	logger := log.FromContext(ctx)
	secret := &corev1.Secret{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, secret); err != nil {
		if apierrors.IsNotFound(err) {
			return
		}
		logger.Error(err, "failed to get secret for deletion (continuing)", "kind", kind, "secret", name)
		return
	}
	if secret.Labels["app.kubernetes.io/managed-by"] != "forgejo-controller" &&
		secret.Labels["forgejo.metapatrol.com/managed-by"] != "forgejo-controller" {
		logger.Info("skipping deletion of unmanaged secret", "kind", kind, "secret", name)
		return
	}
	if err := r.Delete(ctx, secret); err != nil && !apierrors.IsNotFound(err) {
		logger.Error(err, "failed to delete secret (continuing)", "kind", kind, "secret", name)
		return
	}
	logger.Info("Secret deleted", "kind", kind, "secret", name)
}

func (r *UserReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&forgejov1alpha1.User{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		// Deleting a generated Secret is the documented way to rotate what it
		// holds, and "kubectl forgejo rotate forgejo-token" does exactly that.
		// Nothing else wakes a Ready User, so without this watch the token stayed
		// missing until the next resync, hours later. Deletes only: every
		// reconcile writes these Secrets, and an update watch would answer each
		// write with another reconcile.
		Owns(&corev1.Secret{}, builder.WithPredicates(secretDeleted())).
		// A change to the instance has to reach what is bound to it. Without this
		// a tightened spec.allowedFrom, a rotated credential or a moved URL
		// takes effect only on resources that happen to change afterwards.
		// Filtered on generation, so the instance's own status writes — one per
		// reconcile — do not wake everything.
		Watches(
			&forgejov1alpha1.Forgejo{},
			handler.EnqueueRequestsFromMapFunc(r.usersForForgejo),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		Named("user").
		Complete(r)
}

// secretDeleted passes only the deletion of a Secret.
func secretDeleted() predicate.Funcs {
	return predicate.Funcs{
		CreateFunc:  func(event.CreateEvent) bool { return false },
		UpdateFunc:  func(event.UpdateEvent) bool { return false },
		DeleteFunc:  func(event.DeleteEvent) bool { return true },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}

// ensureSSHKeypair generates an ed25519 keypair if not already present,
// stores the private key in a K8s Secret, and returns the public key.
func (r *UserReconciler) ensureSSHKeypair(ctx context.Context, user *forgejov1alpha1.User) (string, error) {
	logger := log.FromContext(ctx)
	ref := user.Spec.SSH.PrivateKeySecretRef
	secretKey := ref.Key
	if secretKey == "" {
		secretKey = "id_ed25519"
	}

	// Check if secret already exists with a private key
	var existing corev1.Secret
	err := r.Get(ctx, client.ObjectKey{Namespace: user.Namespace, Name: ref.Name}, &existing)
	if err == nil {
		// Secret exists — derive public key from stored private key
		privPEM, ok := existing.Data[secretKey]
		if ok && len(privPEM) > 0 {
			pubKey, fingerprint, err := derivePublicKey(privPEM)
			if err != nil {
				return "", fmt.Errorf("deriving public key from existing secret: %w", err)
			}
			user.Status.SSHKeyFingerprint = fingerprint
			user.Status.SSHSecretName = ref.Name
			// Returning here skips the creation path below, and with it the
			// owner reference it sets.
			r.adoptSecret(ctx, user, ref.Name)
			logger.Info("using existing SSH keypair", "secret", ref.Name, "fingerprint", fingerprint)
			return pubKey, nil
		}
	}
	if err != nil && !apierrors.IsNotFound(err) {
		return "", fmt.Errorf("checking existing SSH secret: %w", err)
	}

	// Generate new ed25519 keypair
	pubKeyStr, privPEM, fingerprint, err := generateEd25519Keypair(user.Spec.Username)
	if err != nil {
		return "", fmt.Errorf("generating ed25519 keypair: %w", err)
	}

	// Create Secret with private key
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      ref.Name,
			Namespace: user.Namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "forgejo-controller",
				"forgejo.metapatrol.com/user":  user.Spec.Username,
			},
		},
		Data: map[string][]byte{
			secretKey:          privPEM,
			secretKey + ".pub": []byte(pubKeyStr),
		},
	}
	// The Secret dies with the User. A managed-by label describes but collects
	// nothing — that is why <username>-woodpecker-token outlived by three months
	// the integration that made it.
	if err := controllerutil.SetControllerReference(user, secret, r.Scheme); err != nil {
		return "", err
	}
	if err := r.Create(ctx, secret); err != nil {
		return "", fmt.Errorf("creating SSH secret %s: %w", ref.Name, err)
	}

	user.Status.SSHKeyFingerprint = fingerprint
	user.Status.SSHSecretName = ref.Name
	logger.Info("generated SSH keypair", "secret", ref.Name, "fingerprint", fingerprint)
	return pubKeyStr, nil
}

// resolvePassword gets or generates a password for the user.
// If credentials.secretRef is set and the Secret has a "password" key, use it.
// Otherwise generate a secure random password and store it in the Secret.
func (r *UserReconciler) resolvePassword(ctx context.Context, user *forgejov1alpha1.User) (password string, missing bool, err error) {
	if user.Spec.Credentials == nil {
		// No credentials spec — use a generated password (not stored anywhere)
		password, err = generateSecurePassword()
		return password, false, err
	}

	secretName := user.Spec.Credentials.SecretRef
	var existing corev1.Secret
	err = r.Get(ctx, client.ObjectKey{Namespace: user.Namespace, Name: secretName}, &existing)
	if err == nil {
		if pw, ok := existing.Data["password"]; ok && len(pw) > 0 {
			// This is the adopted case, and it returns before the creation
			// path in storeCredentials that sets the owner reference.
			r.adoptSecret(ctx, user, secretName)
			return string(pw), false, nil
		}
	}
	if err != nil && !apierrors.IsNotFound(err) {
		return "", false, fmt.Errorf("checking credentials secret: %w", err)
	}

	// Not stored yet: the caller decides, once it knows whether the account
	// exists, whether this password may be written down.
	password, err = generateSecurePassword()
	return password, true, err
}

// storeCredentials writes a generated password to the credentials Secret.
func (r *UserReconciler) storeCredentials(ctx context.Context, user *forgejov1alpha1.User, password string) error {
	secretName := user.Spec.Credentials.SecretRef
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: user.Namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "forgejo-controller",
				"forgejo.metapatrol.com/user":  user.Spec.Username,
			},
		},
		Data: map[string][]byte{
			"username": []byte(user.Spec.Username),
			"password": []byte(password),
		},
	}
	// The Secret dies with the User. A managed-by label describes but collects
	// nothing — that is why <username>-woodpecker-token outlived by three months
	// the integration that made it.
	if err := controllerutil.SetControllerReference(user, secret, r.Scheme); err != nil {
		return err
	}
	if err := r.Create(ctx, secret); err != nil {
		if !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("creating credentials secret %s: %w", secretName, err)
		}
		// It was already here, so the reference above went nowhere.
		r.adoptSecret(ctx, user, secretName)
	}
	return nil
}

// settleLostCredentials handles a credentials Secret that was missing while the
// account already exists in Forgejo (#66). Writing a fresh password to a new
// Secret, as the controller used to, left a Secret holding a password Forgejo
// never heard of, and every call made as the user failed with 401 from then on.
//
// An account the controller created is its own to manage, so its password is
// set to the new one and the Secret written: the two agree again. An account it
// adopted is left alone, because resetting a password someone may be using is
// not something adoption does silently; the User fails and says what to do.
func (r *UserReconciler) settleLostCredentials(
	ctx context.Context,
	user *forgejov1alpha1.User,
	password string,
	fc forgejoAdapter.Client,
) error {
	ref := user.Namespace + "/" + user.Spec.Credentials.SecretRef
	if !user.Status.ForgeUserCreated {
		return fmt.Errorf("credentials Secret %s is missing and Forgejo account %q was not created by the controller, "+
			"so its password is unknown and is not reset; restore the Secret with the account's password", ref, user.Spec.Username)
	}
	account, err := fc.GetUser(ctx, user.Spec.Username)
	if err != nil {
		return err
	}
	if err := fc.SetUserPassword(ctx, account, password); err != nil {
		return err
	}
	log.FromContext(ctx).Info("credentials Secret was missing; set a new password for the account",
		"username", user.Spec.Username, "secret", ref)
	return r.storeCredentials(ctx, user, password)
}

// generateSecurePassword creates a random 32-char password.
func generateSecurePassword() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating random password: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// defaultForgejoTokenScopes is the CI-oriented scope set used when the user
// doesn't specify spec.forgejoToken.scopes explicitly.
var defaultForgejoTokenScopes = []string{
	"write:repository",
	"write:issue",
	"write:package",
	"read:user",
	"read:organization",
}

// ensureForgejoPAT provisions a Personal Access Token in Forgejo for the user
// and stores it in a K8s Secret. Idempotent: if status.ForgejoTokenID is set,
// the Secret exists and the requested scopes still match, it returns
// immediately. If the Secret was deleted or the scopes changed, the token is
// rotated (old PAT revoked, new one created).
//
// A token's scopes cannot be edited in place — Forgejo offers no update for
// them — so a scope change is necessarily a rotation, and every consumer of the
// Secret picks up the new value on its own schedule.
//
// Requires spec.credentials.secretRef to be set so the controller can
// authenticate as the user (Forgejo's token API has no admin sudo).
func (r *UserReconciler) ensureForgejoPAT(
	ctx context.Context,
	user *forgejov1alpha1.User,
	password string,
	fc forgejoAdapter.Client,
) error {
	logger := log.FromContext(ctx)

	if user.Spec.Credentials == nil || user.Spec.Credentials.SecretRef == "" {
		return fmt.Errorf("spec.forgejoToken requires spec.credentials.secretRef to be set")
	}

	secretName, secretKey := resolveForgejoTokenTarget(user)
	ns := user.Namespace

	scopes := user.Spec.ForgejoToken.Scopes
	if len(scopes) == 0 {
		scopes = defaultForgejoTokenScopes
	}

	// Idempotency check: if we already provisioned a PAT, the Secret still exists
	// and the requested scopes are unchanged, there's nothing to do.
	if user.Status.ForgejoTokenID != 0 && user.Status.ForgejoTokenSecretName == secretName {
		reason := ""
		existing := &corev1.Secret{}
		err := r.Get(ctx, types.NamespacedName{Namespace: ns, Name: secretName}, existing)
		switch {
		case apierrors.IsNotFound(err):
			reason = "stored token is gone"
		case err != nil:
			return fmt.Errorf("reading existing PAT secret: %w", err)
		default:
			if _, ok := existing.Data[secretKey]; !ok {
				reason = "stored token is gone"
			} else if r.ownSecretInPlace(ctx, user, existing) {
				// The one path that writes nothing. A token that is still
				// current and still in scope leaves this function without
				// touching its Secret, so an adopted Secret would keep no owner
				// for as long as it is never rotated — which is the normal case
				// and, for the account this was found on, the permanent one.
				if err := r.Update(ctx, existing); err != nil {
					logger.Error(err, "could not record ownership of PAT secret", "secret", secretName)
				}
			}
		}
		// A pre-existing token from before scopes were tracked adopts the current
		// spec instead of rotating: an upgrade must not invalidate a live token.
		if reason == "" && user.Status.ForgejoTokenScopes == nil {
			user.Status.ForgejoTokenScopes = append([]string(nil), scopes...)
			return nil
		}
		if reason == "" && !sameScopeSet(user.Status.ForgejoTokenScopes, scopes) {
			reason = fmt.Sprintf("scopes changed from %v to %v", user.Status.ForgejoTokenScopes, scopes)
		}
		if reason == "" {
			return nil
		}

		logger.Info("rotating Forgejo PAT", "username", user.Spec.Username, "reason", reason)
		if revokeErr := fc.RevokeUserPAT(ctx, user.Spec.Username, password, user.Status.ForgejoTokenID); revokeErr != nil {
			logger.Info("revoking previous Forgejo PAT failed (continuing)",
				"username", user.Spec.Username, "tokenID", user.Status.ForgejoTokenID, "error", revokeErr.Error())
		}
		user.Status.ForgejoTokenID = 0
		user.Status.ForgejoTokenSecretName = ""
		user.Status.ForgejoTokenScopes = nil
	}

	tokenName := fmt.Sprintf("operator-managed:%s", user.Spec.Username)
	pat, patID, err := fc.CreateUserPAT(ctx, user.Spec.Username, password, tokenName, scopes)
	if err != nil {
		return fmt.Errorf("creating PAT: %w", err)
	}

	// Persist the PAT in the K8s Secret. On any failure, revoke the token so
	// it doesn't dangle in Forgejo.
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: ns,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "forgejo-controller",
				"forgejo.metapatrol.com/user":  user.Spec.Username,
			},
		},
		Data: map[string][]byte{secretKey: []byte(pat)},
	}
	// The Secret dies with the User. A managed-by label describes but collects
	// nothing — that is why <username>-woodpecker-token outlived by three months
	// the integration that made it.
	if err := controllerutil.SetControllerReference(user, secret, r.Scheme); err != nil {
		return err
	}

	existing := &corev1.Secret{}
	if getErr := r.Get(ctx, types.NamespacedName{Namespace: ns, Name: secretName}, existing); getErr != nil {
		if !apierrors.IsNotFound(getErr) {
			_ = fc.RevokeUserPAT(ctx, user.Spec.Username, password, patID)
			return fmt.Errorf("checking PAT secret: %w", getErr)
		}
		if createErr := r.Create(ctx, secret); createErr != nil {
			_ = fc.RevokeUserPAT(ctx, user.Spec.Username, password, patID)
			return fmt.Errorf("creating PAT secret: %w", createErr)
		}
	} else {
		existing.Labels = secret.Labels
		existing.Data = secret.Data
		// Also for a Secret that was already here. Without this the reference
		// set above reaches only Secrets this controller created itself, which is
		// exactly not the adopted case.
		r.ownSecretInPlace(ctx, user, existing)
		if updateErr := r.Update(ctx, existing); updateErr != nil {
			_ = fc.RevokeUserPAT(ctx, user.Spec.Username, password, patID)
			return fmt.Errorf("updating PAT secret: %w", updateErr)
		}
	}

	user.Status.ForgejoTokenID = patID
	user.Status.ForgejoTokenSecretName = secretName
	user.Status.ForgejoTokenScopes = append([]string(nil), scopes...)
	logger.Info("Forgejo PAT provisioned",
		"username", user.Spec.Username, "tokenID", patID, "secret", secretName, "scopes", scopes)
	return nil
}

// sameScopeSet compares two scope lists as sets: order carries no meaning, and
// re-ordering the spec must not cost a token rotation.
func sameScopeSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]int, len(a))
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		seen[s]--
		if seen[s] < 0 {
			return false
		}
	}
	return true
}

// resolveForgejoTokenTarget returns the Secret name + data key where the
// Forgejo PAT should live, applying defaults.
func resolveForgejoTokenTarget(user *forgejov1alpha1.User) (name, key string) {
	name = fmt.Sprintf("%s-forgejo-token", user.Spec.Username)
	key = "token"
	if ref := user.Spec.ForgejoToken.SecretRef; ref != nil {
		if ref.Name != "" {
			name = ref.Name
		}
		if ref.Key != "" {
			key = ref.Key
		}
	}
	return name, key
}

// usersForForgejo enqueues the Users bound to a changed Forgejo.
func (r *UserReconciler) usersForForgejo(ctx context.Context, obj client.Object) []reconcile.Request {
	var list forgejov1alpha1.UserList
	if err := r.List(ctx, &list); err != nil {
		return nil
	}
	return boundToForgejo(itemPtrs(list.Items), client.ObjectKeyFromObject(obj))
}

// applyUserPolicy writes the declared account policy.
//
// Unlike the admin flag it cannot read the current state first — Forgejo does
// not report these on the user endpoint — so the edit is made whenever the
// resource declares any of them. The account is read only to carry its
// login_name and source_id through, which is what keeps the edit from detaching
// it from its authentication source.
func (r *UserReconciler) applyUserPolicy(
	ctx context.Context,
	user *forgejov1alpha1.User,
	forgeClient forgejoAdapter.Client,
) error {
	account, err := forgeClient.GetUser(ctx, user.Spec.Username)
	if err != nil {
		return fmt.Errorf("reading account %q: %w", user.Spec.Username, err)
	}
	p := user.Spec.Policy
	return forgeClient.SetUserPolicy(ctx, account, forgejoAdapter.UserPolicy{
		Active:                  p.Active,
		ProhibitLogin:           p.ProhibitLogin,
		Restricted:              p.Restricted,
		AllowCreateOrganization: p.AllowCreateOrganization,
		MaxRepoCreation:         p.MaxRepoCreation,
		Visibility:              p.Visibility,
	})
}

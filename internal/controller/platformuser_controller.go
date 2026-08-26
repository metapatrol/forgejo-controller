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
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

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
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;patch;delete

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
		return ctrl.Result{Requeue: true}, nil
	}

	forgeClient, err := r.Clients.Forgejo()
	if err != nil {
		logger.Info("Forgejo client not ready, requeuing", "reason", err.Error())
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}

	// --- Resolve or generate password ---
	password, err := r.resolvePassword(ctx, &user)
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

	// --- Woodpecker: provision service account if flagged ---
	if user.Spec.ServiceAccount {
		wpClient, err := r.Clients.Woodpecker()
		if err != nil {
			logger.Info("Woodpecker client not ready, requeuing", "reason", err.Error())
			return ctrl.Result{RequeueAfter: requeueNotReady}, nil
		}
		if _, err := wpClient.EnsureUser(ctx, user.Spec.Username); err != nil {
			return r.fail(ctx, &user, fmt.Sprintf("EnsureUser (Woodpecker) failed: %v", err))
		}

		// Provision Woodpecker token (copy admin token to per-user secret).
		if user.Status.WoodpeckerTokenSecretName == "" {
			if err := r.ensureWoodpeckerToken(ctx, &user); err != nil {
				logger.Info("Woodpecker token provisioning failed (non-fatal)", "error", err.Error(), "username", user.Spec.Username)
			}
		}
	}

	// --- Forgejo: provision per-user PAT if requested ---
	if user.Spec.ForgejoToken != nil {
		if err := r.ensureForgejoPAT(ctx, &user, password, forgeClient); err != nil {
			return r.fail(ctx, &user, fmt.Sprintf("forgejo PAT provisioning failed: %v", err))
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

// ensureAdminFlag brings the Forgejo administrator flag in line with
// spec.admin. It reads the current state first, both to avoid writing on every
// reconcile and because the edit has to carry the account's login_name and
// source_id back unchanged.
func (r *PlatformUserReconciler) ensureAdminFlag(
	ctx context.Context,
	user *platformv1alpha1.PlatformUser,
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
	// admin API — including the operator, which could then no longer undo it.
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

	var latest platformv1alpha1.PlatformUser
	if err := r.Get(ctx, client.ObjectKeyFromObject(user), &latest); err != nil {
		return client.IgnoreNotFound(err)
	}
	base := latest.DeepCopy()
	latest.Status = user.Status
	return r.Status().Patch(ctx, &latest, client.MergeFrom(base))
}

func (r *PlatformUserReconciler) handleUserDeletion(ctx context.Context, user *platformv1alpha1.PlatformUser) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	if controllerutil.ContainsFinalizer(user, platformUserFinalizerName) {
		if user.Spec.DeletionPolicy == platformv1alpha1.DeletionPolicyDelete {
			fc, err := r.Clients.Forgejo()
			if err == nil {
				if delErr := fc.DeleteUser(ctx, user.Spec.Username); delErr != nil {
					logger.Error(delErr, "failed to delete Forgejo user, continuing with finalizer removal",
						"username", user.Spec.Username)
				} else {
					logger.Info("Forgejo user deleted", "username", user.Spec.Username)
				}
			} else {
				logger.Error(err, "Forgejo client not ready during deletion, continuing with finalizer removal")
			}

			// Also remove from Woodpecker if this was a service account.
			if user.Spec.ServiceAccount {
				if wpc, wpErr := r.Clients.Woodpecker(); wpErr == nil {
					if delErr := wpc.DeleteUser(ctx, user.Spec.Username); delErr != nil {
						logger.Error(delErr, "failed to delete Woodpecker user, continuing with finalizer removal",
							"username", user.Spec.Username)
					} else {
						logger.Info("Woodpecker user deleted", "username", user.Spec.Username)
					}
				} else {
					logger.Error(wpErr, "Woodpecker client not ready during deletion, continuing")
				}
			}
		}

		// Clean up operator-owned Secrets (Woodpecker token, SSH private key, credentials, Forgejo PAT).
		// We only delete Secrets that carry our managed-by label so user-provided
		// Secrets (e.g. a pre-created credentials Secret) are never touched.
		if user.Status.WoodpeckerTokenSecretName != "" {
			r.deleteManagedSecret(ctx, user.Status.WoodpeckerTokenSecretName, "woodpecker token")
		}
		if user.Status.SSHSecretName != "" {
			r.deleteManagedSecret(ctx, user.Status.SSHSecretName, "ssh keypair")
		}
		if user.Status.ForgejoTokenSecretName != "" {
			r.deleteManagedSecret(ctx, user.Status.ForgejoTokenSecretName, "forgejo PAT")
		}
		if user.Spec.Credentials != nil && user.Spec.Credentials.SecretRef != "" {
			r.deleteManagedSecret(ctx, user.Spec.Credentials.SecretRef, "credentials")
		}

		controllerutil.RemoveFinalizer(user, platformUserFinalizerName)
		if err := r.Update(ctx, user); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

// deleteManagedSecret deletes a K8s Secret in the operator namespace, but only if it
// carries the "app.kubernetes.io/managed-by: platform-operator" label. User-provided
// Secrets that happen to share a name are never touched. Errors are logged but non-fatal.
func (r *PlatformUserReconciler) deleteManagedSecret(ctx context.Context, name, kind string) {
	logger := log.FromContext(ctx)
	ns := clients.OperatorNamespace()
	secret := &corev1.Secret{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, secret); err != nil {
		if apierrors.IsNotFound(err) {
			return
		}
		logger.Error(err, "failed to get secret for deletion (continuing)", "kind", kind, "secret", name)
		return
	}
	if secret.Labels["app.kubernetes.io/managed-by"] != "platform-operator" &&
		secret.Labels["metapatrol.local/managed-by"] != "platform-operator" {
		logger.Info("skipping deletion of unmanaged secret", "kind", kind, "secret", name)
		return
	}
	if err := r.Delete(ctx, secret); err != nil && !apierrors.IsNotFound(err) {
		logger.Error(err, "failed to delete secret (continuing)", "kind", kind, "secret", name)
		return
	}
	logger.Info("Secret deleted", "kind", kind, "secret", name)
}

// getPlatform fetches the singleton Platform CR named "default".
// Returns nil, nil if not found.
func (r *PlatformUserReconciler) getPlatform(ctx context.Context) (*platformv1alpha1.Platform, error) {
	var platform platformv1alpha1.Platform
	if err := r.Get(ctx, types.NamespacedName{Name: "default"}, &platform); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &platform, nil
}

func (r *PlatformUserReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1alpha1.PlatformUser{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("platformuser").
		Complete(r)
}



// ensureSSHKeypair generates an ed25519 keypair if not already present,
// stores the private key in a K8s Secret, and returns the public key.
func (r *PlatformUserReconciler) ensureSSHKeypair(ctx context.Context, user *platformv1alpha1.PlatformUser) (string, error) {
	logger := log.FromContext(ctx)
	ref := user.Spec.SSH.PrivateKeySecretRef
	secretKey := ref.Key
	if secretKey == "" {
		secretKey = "id_ed25519"
	}

	// Check if secret already exists with a private key
	var existing corev1.Secret
	err := r.Get(ctx, client.ObjectKey{Namespace: clients.OperatorNamespace(), Name: ref.Name}, &existing)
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
			Namespace: clients.OperatorNamespace(),
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "platform-operator",
				"platform.metapatrol.local/user": user.Spec.Username,
			},
		},
		Data: map[string][]byte{
			secretKey:        privPEM,
			secretKey + ".pub": []byte(pubKeyStr),
		},
	}
	if err := r.Create(ctx, secret); err != nil {
		return "", fmt.Errorf("creating SSH secret %s: %w", ref.Name, err)
	}

	user.Status.SSHKeyFingerprint = fingerprint
	user.Status.SSHSecretName = ref.Name
	logger.Info("generated SSH keypair", "secret", ref.Name, "fingerprint", fingerprint)
	return pubKeyStr, nil
}

// ensureWoodpeckerToken copies the Woodpecker admin token from the Platform CR's
// tokenSecretRef into a per-user Secret (<username>-woodpecker-token).
//
// ⚠️  SECURITY WARNING: All service account Secrets share the SAME admin token.
// This means every service account effectively has full Woodpecker admin privileges.
// This is a workaround because Woodpecker does not expose an API to generate
// per-user tokens (user.Hash is json:"-" and not accessible via API).
// If Woodpecker adds POST /api/users/{login}/token in the future, this should
// be replaced with per-user token generation.
// See: https://forgejo.metapatrol.local/platform/platform-operator/issues/166
func (r *PlatformUserReconciler) ensureWoodpeckerToken(ctx context.Context, user *platformv1alpha1.PlatformUser) error {
	logger := log.FromContext(ctx)

	// Read the admin token from the Platform CR's Woodpecker config.
	platform, err := r.getPlatform(ctx)
	if err != nil || platform == nil {
		return fmt.Errorf("getting platform CR: %w", err)
	}

	ns := clients.OperatorNamespace()
	tokenRef := platform.Spec.Woodpecker.TokenSecretRef

	adminSecret := &corev1.Secret{}
	if err := r.Get(ctx, types.NamespacedName{
		Namespace: ns,
		Name:      tokenRef.Name,
	}, adminSecret); err != nil {
		return fmt.Errorf("reading woodpecker admin token secret %s: %w", tokenRef.Name, err)
	}

	adminToken := string(adminSecret.Data[tokenRef.Key])
	if adminToken == "" {
		return fmt.Errorf("woodpecker admin token secret %s has no key %s", tokenRef.Name, tokenRef.Key)
	}

	// Create or update the per-user token secret.
	secretName := fmt.Sprintf("%s-woodpecker-token", user.Spec.Username)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: ns,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by":   "platform-operator",
				"platform.metapatrol.local/user": user.Name,
			},
		},
		StringData: map[string]string{
			"token": adminToken,
		},
	}

	existing := &corev1.Secret{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: ns, Name: secretName}, existing); err != nil {
		if !apierrors.IsNotFound(err) {
			return fmt.Errorf("checking existing woodpecker token secret: %w", err)
		}
		if err := r.Create(ctx, secret); err != nil {
			return fmt.Errorf("creating woodpecker token secret: %w", err)
		}
	} else {
		existing.StringData = map[string]string{"token": adminToken}
		if err := r.Update(ctx, existing); err != nil {
			return fmt.Errorf("updating woodpecker token secret: %w", err)
		}
	}

	user.Status.WoodpeckerTokenSecretName = secretName
	logger.Info("Woodpecker token provisioned", "username", user.Spec.Username, "secret", secretName)
	return nil
}

// resolvePassword gets or generates a password for the user.
// If credentials.secretRef is set and the Secret has a "password" key, use it.
// Otherwise generate a secure random password and store it in the Secret.
func (r *PlatformUserReconciler) resolvePassword(ctx context.Context, user *platformv1alpha1.PlatformUser) (string, error) {
	if user.Spec.Credentials == nil {
		// No credentials spec — use a generated password (not stored anywhere)
		return generateSecurePassword()
	}

	secretName := user.Spec.Credentials.SecretRef
	ns := clients.OperatorNamespace()

	// Check if Secret already exists
	var existing corev1.Secret
	err := r.Get(ctx, client.ObjectKey{Namespace: ns, Name: secretName}, &existing)
	if err == nil {
		// Secret exists — use the password if present
		if pw, ok := existing.Data["password"]; ok && len(pw) > 0 {
			return string(pw), nil
		}
	}
	if err != nil && !apierrors.IsNotFound(err) {
		return "", fmt.Errorf("checking credentials secret: %w", err)
	}

	// Generate new password and store in Secret
	password, err := generateSecurePassword()
	if err != nil {
		return "", err
	}

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: ns,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by":   "platform-operator",
				"platform.metapatrol.local/user": user.Spec.Username,
			},
		},
		Data: map[string][]byte{
			"username": []byte(user.Spec.Username),
			"password": []byte(password),
		},
	}
	if err := r.Create(ctx, secret); err != nil && !apierrors.IsAlreadyExists(err) {
		return "", fmt.Errorf("creating credentials secret %s: %w", secretName, err)
	}

	return password, nil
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
// Requires spec.credentials.secretRef to be set so the operator can
// authenticate as the user (Forgejo's token API has no admin sudo).
func (r *PlatformUserReconciler) ensureForgejoPAT(
	ctx context.Context,
	user *platformv1alpha1.PlatformUser,
	password string,
	fc forgejoAdapter.Client,
) error {
	logger := log.FromContext(ctx)

	if user.Spec.Credentials == nil || user.Spec.Credentials.SecretRef == "" {
		return fmt.Errorf("spec.forgejoToken requires spec.credentials.secretRef to be set")
	}

	secretName, secretKey := resolveForgejoTokenTarget(user)
	ns := clients.OperatorNamespace()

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
				"app.kubernetes.io/managed-by":   "platform-operator",
				"platform.metapatrol.local/user": user.Spec.Username,
			},
		},
		Data: map[string][]byte{secretKey: []byte(pat)},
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
func resolveForgejoTokenTarget(user *platformv1alpha1.PlatformUser) (name, key string) {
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

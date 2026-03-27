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

	// --- Registry: provision API key if configured ---
	platform, err := r.getPlatform(ctx)
	if err != nil {
		return r.fail(ctx, &user, fmt.Sprintf("getting Platform: %v", err))
	}
	if platform != nil && platform.Spec.Registry != nil {
		if err := r.ensureRegistryKey(ctx, &user, platform); err != nil {
			// Treat registry provisioning as non-fatal — log warning and continue.
			// This handles cases like Zot running without auth (405) or being unreachable.
			logger.Info("registry provisioning failed (non-fatal, continuing)", "error", err.Error(), "username", user.Spec.Username)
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
	// RegistryKeyID and RegistrySecretName are set directly on user.Status
	// by ensureRegistryKey before this call, so they are preserved here.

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

		// Revoke registry API key if one was provisioned.
		if user.Status.RegistryKeyID != "" {
			r.revokeRegistryKey(ctx, user)
		}
		// Delete the registry Secret if it was created.
		if user.Status.RegistrySecretName != "" {
			r.deleteRegistrySecret(ctx, user)
		}
		// Delete the Woodpecker token Secret if one was created.
		if user.Status.WoodpeckerTokenSecretName != "" {
			r.deleteWoodpeckerTokenSecret(ctx, user)
		}

		controllerutil.RemoveFinalizer(user, platformUserFinalizerName)
		if err := r.Update(ctx, user); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

// revokeRegistryKey revokes the Zot API key for a user. Errors are logged but not fatal.
func (r *PlatformUserReconciler) revokeRegistryKey(ctx context.Context, user *platformv1alpha1.PlatformUser) {
	logger := log.FromContext(ctx)
	zotClient, err := r.Clients.Zot()
	if err != nil || zotClient == nil {
		logger.Info("Zot client not available, skipping registry key revocation",
			"username", user.Spec.Username)
		return
	}
	if err := zotClient.RevokeAPIKey(ctx, user.Status.RegistryKeyID); err != nil {
		logger.Error(err, "failed to revoke registry API key (continuing)",
			"username", user.Spec.Username, "keyID", user.Status.RegistryKeyID)
	} else {
		logger.Info("Registry API key revoked", "username", user.Spec.Username)
	}
}

// deleteRegistrySecret deletes the K8s Secret holding registry credentials. Errors are logged but not fatal.
func (r *PlatformUserReconciler) deleteRegistrySecret(ctx context.Context, user *platformv1alpha1.PlatformUser) {
	logger := log.FromContext(ctx)
	ns := clients.OperatorNamespace()
	secret := &corev1.Secret{}
	err := r.Get(ctx, types.NamespacedName{Namespace: ns, Name: user.Status.RegistrySecretName}, secret)
	if apierrors.IsNotFound(err) {
		return // already gone
	}
	if err != nil {
		logger.Error(err, "failed to get registry secret for deletion (continuing)",
			"secret", user.Status.RegistrySecretName)
		return
	}
	if err := r.Delete(ctx, secret); err != nil && !apierrors.IsNotFound(err) {
		logger.Error(err, "failed to delete registry secret (continuing)",
			"secret", user.Status.RegistrySecretName)
	} else {
		logger.Info("Registry secret deleted", "secret", user.Status.RegistrySecretName)
	}
}

// deleteWoodpeckerTokenSecret deletes the K8s Secret holding the Woodpecker token. Non-fatal.
func (r *PlatformUserReconciler) deleteWoodpeckerTokenSecret(ctx context.Context, user *platformv1alpha1.PlatformUser) {
	logger := log.FromContext(ctx)
	ns := clients.OperatorNamespace()
	secret := &corev1.Secret{}
	err := r.Get(ctx, types.NamespacedName{Namespace: ns, Name: user.Status.WoodpeckerTokenSecretName}, secret)
	if apierrors.IsNotFound(err) {
		return
	}
	if err != nil {
		logger.Error(err, "failed to get woodpecker token secret for deletion (continuing)",
			"secret", user.Status.WoodpeckerTokenSecretName)
		return
	}
	if err := r.Delete(ctx, secret); err != nil && !apierrors.IsNotFound(err) {
		logger.Error(err, "failed to delete woodpecker token secret (continuing)",
			"secret", user.Status.WoodpeckerTokenSecretName)
	} else {
		logger.Info("Woodpecker token secret deleted", "secret", user.Status.WoodpeckerTokenSecretName)
	}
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

// ensureRegistryKey creates a Zot API key for the user and stores it in a K8s Secret.
// It is idempotent: if a keyID is already in status, the key already exists.
func (r *PlatformUserReconciler) ensureRegistryKey(
	ctx context.Context,
	user *platformv1alpha1.PlatformUser,
	platform *platformv1alpha1.Platform,
) error {
	logger := log.FromContext(ctx)

	// If we already provisioned a key, nothing to do.
	if user.Status.RegistryKeyID != "" {
		return nil
	}

	zotClient, err := r.Clients.Zot()
	if err != nil {
		return fmt.Errorf("getting zot client: %w", err)
	}
	if zotClient == nil {
		return fmt.Errorf("zot client is nil despite registry being configured")
	}

	label := fmt.Sprintf("platform-operator:%s", user.Spec.Username)
	apiKey, keyID, err := zotClient.CreateAPIKey(ctx, label)
	if err != nil {
		return fmt.Errorf("creating zot API key: %w", err)
	}

	adminUsername := platform.Spec.Registry.AdminUsername
	if adminUsername == "" {
		adminUsername = "admin"
	}

	secretName := fmt.Sprintf("%s-registry-token", user.Spec.Username)
	ns := clients.OperatorNamespace()

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: ns,
			Labels: map[string]string{
				"metapatrol.local/managed-by":    "platform-operator",
				"metapatrol.local/platform-user": user.Spec.Username,
			},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"registry-url": []byte(platform.Spec.Registry.URL),
			"username":     []byte(adminUsername),
			"api-key":      []byte(apiKey),
		},
	}

	// Try to create; if it already exists, update it.
	if err := r.Create(ctx, secret); err != nil {
		if !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("creating registry secret: %w", err)
		}
		// Secret already exists — update it.
		existing := &corev1.Secret{}
		if err := r.Get(ctx, types.NamespacedName{Namespace: ns, Name: secretName}, existing); err != nil {
			return fmt.Errorf("getting existing registry secret: %w", err)
		}
		existing.Data = secret.Data
		existing.Labels = secret.Labels
		if err := r.Update(ctx, existing); err != nil {
			return fmt.Errorf("updating registry secret: %w", err)
		}
	}

	// Persist key metadata in status.
	user.Status.RegistryKeyID = keyID
	user.Status.RegistrySecretName = secretName
	logger.Info("Registry API key provisioned", "username", user.Spec.Username, "keyID", keyID, "secret", secretName)
	return nil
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

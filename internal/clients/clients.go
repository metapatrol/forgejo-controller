// Package clients provides shared adapter clients built from the Platform CRD.
package clients

import (
	"context"
	"fmt"
	"os"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/forgejo"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/woodpecker"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/zot"
)

// Store holds the shared adapter clients built from the Platform singleton.
// It is safe for concurrent use.
type Store struct {
	mu         sync.RWMutex
	forgejo    forgejo.Client
	woodpecker woodpecker.Interface
	zot        zot.Interface
	ready      bool
}

// NewStore creates an empty Store. Call Refresh to populate it.
func NewStore() *Store {
	return &Store{}
}

// Ready reports whether the store has been populated from a valid Platform.
func (s *Store) Ready() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ready
}

// Forgejo returns the Forgejo adapter client.
// Returns an error if the store is not ready.
func (s *Store) Forgejo() (forgejo.Client, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.ready {
		return nil, fmt.Errorf("platform not ready: clients not initialized")
	}
	return s.forgejo, nil
}

// Woodpecker returns the Woodpecker adapter client.
// Returns an error if the store is not ready.
func (s *Store) Woodpecker() (woodpecker.Interface, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.ready {
		return nil, fmt.Errorf("platform not ready: clients not initialized")
	}
	return s.woodpecker, nil
}

// Zot returns the Zot registry adapter client.
// Returns nil, nil if no registry is configured in the Platform CR.
// Returns an error if the store is not ready.
func (s *Store) Zot() (zot.Interface, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.ready {
		return nil, fmt.Errorf("platform not ready: clients not initialized")
	}
	return s.zot, nil // may be nil if registry not configured
}

// SetForTest injects mock clients directly (for use in unit tests only).
func (s *Store) SetForTest(fg forgejo.Client, wp woodpecker.Interface) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgejo = fg
	s.woodpecker = wp
	s.ready = true
}

// SetZotForTest injects a mock Zot client (for use in unit tests only).
func (s *Store) SetZotForTest(z zot.Interface) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.zot = z
}

// Refresh rebuilds all adapter clients from the current Platform spec.
// It resolves token secrets from the operator's own namespace (OPERATOR_NAMESPACE env var).
func (s *Store) Refresh(ctx context.Context, k8s client.Client, platform *platformv1alpha1.Platform) error {
	ns := OperatorNamespace()

	// Build Forgejo config — either token or basic auth.
	forgejoCfg := forgejo.Config{
		URL:      platform.Spec.Forgejo.URL,
		Insecure: platform.Spec.Forgejo.Insecure,
	}
	switch {
	case platform.Spec.Forgejo.TokenSecretRef != nil:
		token, err := resolveSecret(ctx, k8s, ns, *platform.Spec.Forgejo.TokenSecretRef)
		if err != nil {
			return fmt.Errorf("resolving forgejo token: %w", err)
		}
		forgejoCfg.AdminToken = token
	case platform.Spec.Forgejo.CredentialsSecretRef != nil:
		creds, err := resolveCredentials(ctx, k8s, ns, *platform.Spec.Forgejo.CredentialsSecretRef)
		if err != nil {
			return fmt.Errorf("resolving forgejo credentials: %w", err)
		}
		forgejoCfg.Username = creds.username
		forgejoCfg.Password = creds.password
	default:
		return fmt.Errorf("forgejo: either tokenSecretRef or credentialsSecretRef must be set")
	}

	woodpeckerToken, err := resolveSecret(ctx, k8s, ns, platform.Spec.Woodpecker.TokenSecretRef)
	if err != nil {
		return fmt.Errorf("resolving woodpecker token: %w", err)
	}

	forgejoClient, err := forgejo.New(forgejoCfg)
	if err != nil {
		return fmt.Errorf("building forgejo client: %w", err)
	}

	wpClient := woodpecker.NewClient(platform.Spec.Woodpecker.URL, woodpeckerToken)

	// Build Zot client if registry is configured.
	var zotClient zot.Interface
	if platform.Spec.Registry != nil {
		registryToken, err := resolveSecret(ctx, k8s, ns, platform.Spec.Registry.AdminSecretRef)
		if err != nil {
			return fmt.Errorf("resolving zot admin token: %w", err)
		}
		zotClient = zot.New(platform.Spec.Registry.URL, registryToken, platform.Spec.Registry.Insecure)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgejo = forgejoClient
	s.woodpecker = wpClient
	s.zot = zotClient
	s.ready = true
	return nil
}

// OperatorNamespace returns the namespace the operator is running in,
// read from the OPERATOR_NAMESPACE environment variable (injected via Downward API).
func OperatorNamespace() string {
	if ns := os.Getenv("OPERATOR_NAMESPACE"); ns != "" {
		return ns
	}
	return "default" // fallback for local development without Downward API
}

type credentials struct {
	username string
	password string
}

// resolveCredentials reads username and password from a Kubernetes Secret.
// The secret must contain "username" and "password" keys.
func resolveCredentials(ctx context.Context, k8s client.Client, namespace string, ref corev1.SecretKeySelector) (credentials, error) {
	var secret corev1.Secret
	if err := k8s.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, &secret); err != nil {
		return credentials{}, fmt.Errorf("getting secret %s/%s: %w", namespace, ref.Name, err)
	}
	username, ok := secret.Data["username"]
	if !ok {
		return credentials{}, fmt.Errorf("key \"username\" not found in secret %s/%s", namespace, ref.Name)
	}
	password, ok := secret.Data["password"]
	if !ok {
		return credentials{}, fmt.Errorf("key \"password\" not found in secret %s/%s", namespace, ref.Name)
	}
	return credentials{username: string(username), password: string(password)}, nil
}

// resolveSecret reads a secret value from a Kubernetes Secret in the given namespace.
func resolveSecret(ctx context.Context, k8s client.Client, namespace string, ref corev1.SecretKeySelector) (string, error) {
	if ref.Name == "" {
		return "", fmt.Errorf("secretRef.name is required")
	}
	var secret corev1.Secret
	if err := k8s.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, &secret); err != nil {
		return "", fmt.Errorf("getting secret %s/%s: %w", namespace, ref.Name, err)
	}
	val, ok := secret.Data[ref.Key]
	if !ok {
		return "", fmt.Errorf("key %q not found in secret %s/%s", ref.Key, namespace, ref.Name)
	}
	return string(val), nil
}

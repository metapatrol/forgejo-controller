// Package clients provides the shared adapter client built from the Forgejo CRD.
package clients

import (
	"context"
	"fmt"
	"os"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forge-operator/internal/adapters/forgejo"
)

// Store holds the shared adapter clients built from the Forgejo singleton.
// It is safe for concurrent use.
type Store struct {
	mu      sync.RWMutex
	forgejo forgejo.Client
	ready   bool
}

// NewStore creates an empty Store. Call Refresh to populate it.
func NewStore() *Store {
	return &Store{}
}

// Ready reports whether the store has been populated from a valid Forgejo.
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
		return nil, fmt.Errorf("no Forgejo has reconciled yet: clients not initialized")
	}
	return s.forgejo, nil
}

// SetForTest injects a mock client directly (for use in unit tests only).
func (s *Store) SetForTest(fg forgejo.Client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgejo = fg
	s.ready = true
}

// Refresh rebuilds all adapter clients from the current Forgejo spec.
// It resolves token secrets from the operator's own namespace (OPERATOR_NAMESPACE env var).
func (s *Store) Refresh(ctx context.Context, k8s client.Client, instance *forgev1alpha1.Forgejo) error {
	ns := OperatorNamespace()

	// Build Forgejo config — either token or basic auth.
	forgejoCfg := forgejo.Config{
		URL:      instance.Spec.Forgejo.URL,
		Insecure: instance.Spec.Forgejo.Insecure,
	}
	switch {
	case instance.Spec.Forgejo.TokenSecretRef != nil:
		token, err := resolveSecret(ctx, k8s, ns, *instance.Spec.Forgejo.TokenSecretRef)
		if err != nil {
			return fmt.Errorf("resolving forgejo token: %w", err)
		}
		forgejoCfg.AdminToken = token
	case instance.Spec.Forgejo.CredentialsSecretRef != nil:
		creds, err := resolveCredentials(ctx, k8s, ns, *instance.Spec.Forgejo.CredentialsSecretRef)
		if err != nil {
			return fmt.Errorf("resolving forgejo credentials: %w", err)
		}
		forgejoCfg.Username = creds.username
		forgejoCfg.Password = creds.password
	default:
		return fmt.Errorf("forgejo: either tokenSecretRef or credentialsSecretRef must be set")
	}

	forgejoClient, err := forgejo.New(forgejoCfg)
	if err != nil {
		return fmt.Errorf("building forgejo client: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgejo = forgejoClient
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

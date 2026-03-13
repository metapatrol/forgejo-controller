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
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/mattermost"
	"forgejo.metapatrol.local/platform/platform-operator/internal/adapters/woodpecker"
)

// Store holds the shared adapter clients built from the Platform singleton.
// It is safe for concurrent use.
type Store struct {
	mu         sync.RWMutex
	forgejo    forgejo.Client
	woodpecker woodpecker.Interface
	mattermost mattermost.Client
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

// SetForTest injects mock clients directly (for use in unit tests only).
func (s *Store) SetForTest(fg forgejo.Client, wp woodpecker.Interface, mm mattermost.Client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgejo = fg
	s.woodpecker = wp
	s.mattermost = mm
	s.ready = true
}

// Mattermost returns the Mattermost adapter client.
// Returns an error if the store is not ready.
func (s *Store) Mattermost() (mattermost.Client, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.ready {
		return nil, fmt.Errorf("platform not ready: clients not initialized")
	}
	return s.mattermost, nil
}

// Refresh rebuilds all adapter clients from the current Platform spec.
// It resolves token secrets from the operator's own namespace (OPERATOR_NAMESPACE env var).
func (s *Store) Refresh(ctx context.Context, k8s client.Client, platform *platformv1alpha1.Platform) error {
	ns := OperatorNamespace()
	forgejoToken, err := resolveSecret(ctx, k8s, ns, platform.Spec.Forgejo.TokenSecretRef)
	if err != nil {
		return fmt.Errorf("resolving forgejo token: %w", err)
	}
	woodpeckerToken, err := resolveSecret(ctx, k8s, ns, platform.Spec.Woodpecker.TokenSecretRef)
	if err != nil {
		return fmt.Errorf("resolving woodpecker token: %w", err)
	}
	mattermostToken, err := resolveSecret(ctx, k8s, ns, platform.Spec.Mattermost.TokenSecretRef)
	if err != nil {
		return fmt.Errorf("resolving mattermost token: %w", err)
	}

	forgejoClient, err := forgejo.New(forgejo.Config{
		URL:        platform.Spec.Forgejo.URL,
		AdminToken: forgejoToken,
		Insecure:   platform.Spec.Forgejo.Insecure,
	})
	if err != nil {
		return fmt.Errorf("building forgejo client: %w", err)
	}

	wpClient := woodpecker.NewClient(platform.Spec.Woodpecker.URL, woodpeckerToken)

	mmClient := mattermost.New(mattermost.Config{
		URL:        platform.Spec.Mattermost.URL,
		AdminToken: mattermostToken,
		Insecure:   platform.Spec.Mattermost.Insecure,
	})

	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgejo = forgejoClient
	s.woodpecker = wpClient
	s.mattermost = mmClient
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

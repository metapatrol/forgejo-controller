// Package clients provides the shared adapter client built from the Forgejo CRD.
package clients

import (
	"context"
	"fmt"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	"forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
)

// Store holds one adapter client per Forgejo resource, keyed by its namespace
// and name. There is no singleton: a cluster may run several instances, and a
// resource says which one it belongs to through its forgejoRef.
//
// It is safe for concurrent use.
type Store struct {
	mu      sync.RWMutex
	clients map[types.NamespacedName]forgejo.Client
}

// NewStore creates an empty Store. Call Refresh to populate it.
func NewStore() *Store {
	return &Store{clients: map[types.NamespacedName]forgejo.Client{}}
}

// Ready reports whether the named Forgejo has a client.
func (s *Store) Ready(key types.NamespacedName) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.clients[key]
	return ok
}

// Forgejo returns the adapter client for one Forgejo.
// It errors while that Forgejo has not reconciled yet.
func (s *Store) Forgejo(key types.NamespacedName) (forgejo.Client, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.clients[key]
	if !ok {
		return nil, fmt.Errorf("no client for Forgejo %s: it has not reconciled yet", key)
	}
	return c, nil
}

// Forget drops the client for a Forgejo that is going away.
func (s *Store) Forget(key types.NamespacedName) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.clients, key)
}

// SetForTest injects a mock client directly (for use in unit tests only).
func (s *Store) SetForTest(key types.NamespacedName, fg forgejo.Client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clients[key] = fg
}

// Refresh rebuilds all adapter clients from the current Forgejo spec.
//
// Credentials resolve in the Forgejo's own namespace. That is the whole point of
// the CR living beside the instance it describes: the reference carries a name
// and no namespace, so creating a Forgejo grants no read on Secrets anywhere
// else.
func (s *Store) Refresh(ctx context.Context, k8s client.Client, instance *forgejov1alpha1.Forgejo) error {
	ns := instance.Namespace

	// Build Forgejo config — either token or basic auth.
	forgejoCfg := forgejo.Config{
		URL:      instance.Spec.URL,
		Insecure: instance.Spec.Insecure,
	}
	switch {
	case instance.Spec.TokenSecretRef != nil:
		token, err := resolveSecret(ctx, k8s, ns, *instance.Spec.TokenSecretRef)
		if err != nil {
			return fmt.Errorf("resolving forgejo token: %w", err)
		}
		forgejoCfg.AdminToken = token
	case instance.Spec.CredentialsSecretRef != nil:
		creds, err := resolveCredentials(ctx, k8s, ns, *instance.Spec.CredentialsSecretRef)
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
	s.clients[types.NamespacedName{Namespace: instance.Namespace, Name: instance.Name}] = forgejoClient
	return nil
}

type credentials struct {
	username string
	password string
}

// resolveCredentials reads the username and password named by the reference.
//
// The key names come from the reference now. They used to be hardcoded while
// the type carried a required key field that nothing read, so a Secret storing
// the two halves under other names failed with an error naming a key the
// manifest never mentioned.
func resolveCredentials(ctx context.Context, k8s client.Client, namespace string, ref forgejov1alpha1.CredentialsSecretRef) (credentials, error) {
	var secret corev1.Secret
	if err := k8s.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, &secret); err != nil {
		return credentials{}, fmt.Errorf("getting secret %s/%s: %w", namespace, ref.Name, err)
	}
	usernameKey, passwordKey := ref.Keys()
	username, ok := secret.Data[usernameKey]
	if !ok {
		return credentials{}, fmt.Errorf("key %q not found in secret %s/%s", usernameKey, namespace, ref.Name)
	}
	password, ok := secret.Data[passwordKey]
	if !ok {
		return credentials{}, fmt.Errorf("key %q not found in secret %s/%s", passwordKey, namespace, ref.Name)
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

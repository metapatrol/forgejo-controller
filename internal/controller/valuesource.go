package controller

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
	"forgejo.metapatrol.local/platform/platform-operator/internal/clients"
)

// resolveValue returns the effective value for a secret entry: either the inline
// value, or the one referenced by valueFrom. Exactly one of the two must be set.
// entryName only appears in error messages, to say which entry failed.
//
// Shared by every controller that syncs secret entries to an external system
// (CIGlobalSecret, ForgeActionSecret).
func resolveValue(ctx context.Context, c client.Client, entryName, value string, from *platformv1alpha1.ValueSource) (string, error) {
	if value != "" {
		if from != nil {
			return "", fmt.Errorf("entry %q has both value and valueFrom", entryName)
		}
		return value, nil
	}

	if from == nil {
		return "", fmt.Errorf("entry %q has neither value nor valueFrom", entryName)
	}

	// From a Kubernetes Secret in the operator namespace.
	if from.SecretRef != nil {
		ns := clients.OperatorNamespace()
		var secret corev1.Secret
		if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: from.SecretRef.Name}, &secret); err != nil {
			return "", fmt.Errorf("getting secret %s/%s: %w", ns, from.SecretRef.Name, err)
		}
		val, ok := secret.Data[from.SecretRef.Key]
		if !ok {
			return "", fmt.Errorf("key %q not found in secret %s/%s", from.SecretRef.Key, ns, from.SecretRef.Name)
		}
		return string(val), nil
	}

	// From a field of a PlatformUser CR.
	if from.PlatformUserRef != nil {
		var pu platformv1alpha1.PlatformUser
		if err := c.Get(ctx, types.NamespacedName{Name: from.PlatformUserRef.Name}, &pu); err != nil {
			return "", fmt.Errorf("getting PlatformUser %q: %w", from.PlatformUserRef.Name, err)
		}
		switch from.PlatformUserRef.Field {
		case "username":
			return pu.Spec.Username, nil
		default:
			return "", fmt.Errorf("unknown PlatformUser field %q (supported: username)", from.PlatformUserRef.Field)
		}
	}

	return "", fmt.Errorf("entry %q: valueFrom has neither secretRef nor platformUserRef", entryName)
}

// resolveVariableValue returns the effective value for a variable entry. It
// mirrors resolveValue but reads from ConfigMaps instead of Secrets: a Forgejo
// Actions variable is plaintext by definition, so sourcing it from a Secret
// would only disguise the exposure.
func resolveVariableValue(ctx context.Context, c client.Client, entryName, value string, from *platformv1alpha1.VariableValueSource) (string, error) {
	if value != "" {
		if from != nil {
			return "", fmt.Errorf("entry %q has both value and valueFrom", entryName)
		}
		return value, nil
	}

	if from == nil {
		return "", fmt.Errorf("entry %q has neither value nor valueFrom", entryName)
	}

	// From a ConfigMap in the operator namespace.
	if from.ConfigMapRef != nil {
		ns := clients.OperatorNamespace()
		var cm corev1.ConfigMap
		if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: from.ConfigMapRef.Name}, &cm); err != nil {
			return "", fmt.Errorf("getting configmap %s/%s: %w", ns, from.ConfigMapRef.Name, err)
		}
		val, ok := cm.Data[from.ConfigMapRef.Key]
		if !ok {
			return "", fmt.Errorf("key %q not found in configmap %s/%s", from.ConfigMapRef.Key, ns, from.ConfigMapRef.Name)
		}
		return val, nil
	}

	// From a field of a PlatformUser CR.
	if from.PlatformUserRef != nil {
		var pu platformv1alpha1.PlatformUser
		if err := c.Get(ctx, types.NamespacedName{Name: from.PlatformUserRef.Name}, &pu); err != nil {
			return "", fmt.Errorf("getting PlatformUser %q: %w", from.PlatformUserRef.Name, err)
		}
		switch from.PlatformUserRef.Field {
		case "username":
			return pu.Spec.Username, nil
		default:
			return "", fmt.Errorf("unknown PlatformUser field %q (supported: username)", from.PlatformUserRef.Field)
		}
	}

	return "", fmt.Errorf("entry %q: valueFrom has neither configMapRef nor platformUserRef", entryName)
}

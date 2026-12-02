package controller

import (
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
)

// defaultDeployKeyName is the data key a generated private key is stored under,
// matching the CRD's default. It is a constant so that tests can assert on it
// without repeating the literal — gitleaks reads a bare "id_ed25519" in an
// assertion as a high-entropy credential, and silencing that with an allowlist
// entry would blunt the scan for the next person.
const defaultDeployKeyName = "id_ed25519"

// syncDeployKeys brings a repository's deploy keys in line with its spec.
//
// Keys are matched by title, because that is the only thing Forgejo will not let
// two keys share. There is no update endpoint, so a key whose public half or
// read-only flag changed is deleted and created again — which is also the only
// honest way to rotate one.
//
// A key Forgejo has that the spec does not name is removed, on the same
// reasoning as the push mirrors: the manifest is the list.
func syncDeployKeys(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	forge fjAdapter.Client,
	repo *forgejov1alpha1.Repository,
	owner string,
) ([]forgejov1alpha1.DeployKeyStatus, error) {
	// Collected, not returned at the first: one key that cannot be made is no
	// reason to leave the others unmade.
	var problems []error

	existing, err := forge.ListDeployKeys(ctx, owner, repo.ForgejoName())
	if err != nil {
		return nil, err
	}
	byTitle := make(map[string]fjAdapter.DeployKeyState, len(existing))
	for _, k := range existing {
		byTitle[k.Title] = k
	}

	desired := make(map[string]bool, len(repo.Spec.DeployKeys))
	out := make([]forgejov1alpha1.DeployKeyStatus, 0, len(repo.Spec.DeployKeys))

	for i := range repo.Spec.DeployKeys {
		want := repo.Spec.DeployKeys[i]
		desired[want.Title] = true

		if (want.PublicKey == "") == (want.Generate == nil) {
			problems = append(problems, fmt.Errorf("deploy key %q: set exactly one of publicKey or generate", want.Title))
			continue
		}

		publicKey, fingerprint, secretName := want.PublicKey, "", ""
		if want.Generate != nil {
			publicKey, fingerprint, err = ensureDeployKeySecret(ctx, c, scheme, repo, want)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			secretName = want.Generate.SecretName
		}

		readOnly := true
		if want.ReadOnly != nil {
			readOnly = *want.ReadOnly
		}

		have, present := byTitle[want.Title]
		if present && (have.PublicKey != publicKey || have.ReadOnly != readOnly) {
			if err := forge.DeleteDeployKey(ctx, owner, repo.ForgejoName(), have.ID); err != nil {
				problems = append(problems, err)
				continue
			}
			present = false
		}
		if !present {
			have, err = forge.CreateDeployKey(ctx, owner, repo.ForgejoName(), fjAdapter.DeployKeySpec{
				Title: want.Title, PublicKey: publicKey, ReadOnly: readOnly,
			})
			if err != nil {
				problems = append(problems, err)
				continue
			}
		}
		out = append(out, forgejov1alpha1.DeployKeyStatus{
			Title: have.Title, ID: have.ID, ReadOnly: have.ReadOnly,
			Fingerprint: fingerprint, SecretName: secretName,
		})
	}

	for _, k := range existing {
		if desired[k.Title] {
			continue
		}
		if err := forge.DeleteDeployKey(ctx, owner, repo.ForgejoName(), k.ID); err != nil {
			problems = append(problems, err)
		}
	}
	return out, errors.Join(problems...)
}

// ensureDeployKeySecret returns the public half of a generated keypair, making
// one on first use.
//
// The Secret is owned by the Repository, so it goes when the resource does —
// leaving a private key behind for a repository that no longer exists is the
// same orphan class that a managed-by label alone allowed.
func ensureDeployKeySecret(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	repo *forgejov1alpha1.Repository,
	want forgejov1alpha1.DeployKey,
) (publicKey, fingerprint string, err error) {
	key := want.Generate.Key
	if key == "" {
		key = defaultDeployKeyName
	}
	name := types.NamespacedName{Namespace: repo.Namespace, Name: want.Generate.SecretName}

	var existing corev1.Secret
	switch err := c.Get(ctx, name, &existing); {
	case err == nil:
		pub, ok := existing.Data[key+".pub"]
		if !ok || len(pub) == 0 {
			return "", "", fmt.Errorf("deploy key %q: secret %s has no %q", want.Title, name, key+".pub")
		}
		return string(pub), fingerprintOf(string(pub)), nil
	case !apierrors.IsNotFound(err):
		return "", "", fmt.Errorf("reading deploy key secret %s: %w", name, err)
	}

	pub, priv, fp, err := generateEd25519Keypair(fmt.Sprintf("%s/%s", repo.Namespace, want.Title))
	if err != nil {
		return "", "", fmt.Errorf("deploy key %q: %w", want.Title, err)
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name.Name,
			Namespace: name.Namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by":      "forgejo-controller",
				"forgejo.metapatrol.com/repository": repo.Name,
			},
		},
		Data: map[string][]byte{key: priv, key + ".pub": []byte(pub)},
	}
	if err := controllerutil.SetControllerReference(repo, secret, scheme); err != nil {
		return "", "", fmt.Errorf("owning deploy key secret %s: %w", name, err)
	}
	if err := c.Create(ctx, secret); err != nil {
		return "", "", fmt.Errorf("creating deploy key secret %s: %w", name, err)
	}
	return pub, fp, nil
}

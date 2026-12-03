package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forgejo-controller/internal/adapters/forgejo"
)

// syncPushMirrors brings a repository's push mirrors in line with its spec.
//
// The API has no update, so a mirror whose settings or credential changed is
// deleted and recreated. Everything hinges on being able to tell "changed" from
// "the same": the interval, sync flag and branch filter come back from Forgejo
// and can be compared, the credential never does. A hash of the credential is
// kept in status for exactly that comparison — the same trick the Actions
// secrets use, and for the same reason.
//
// Two rules keep adoption from destroying what it cannot see:
//
//   - A mirror at a declared address that this resource has no record of is
//     adopted with the credential it has. Without a record there is nothing to
//     compare the credential to, and treating that as a change replaced every
//     existing mirror on first sight — fatal for an SSH mirror, whose key is
//     installed on the far end and comes back new.
//   - Only mirrors this resource recorded are removed when the spec stops
//     naming them. One made by hand, or by anything else, is not this
//     resource's to delete, even though the manifest does not name it.
func syncPushMirrors(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	forge fjAdapter.Client,
	repo *forgejov1alpha1.Repository,
	owner string,
) ([]forgejov1alpha1.PushMirrorStatus, error) {
	// Errors are collected rather than returned at the first one. A remote that
	// refuses a connection must not stop the mirror beside it from being
	// configured: they are independent, and failing all of them because one
	// failed loses work for no reason.
	var problems []error
	existing, err := forge.ListPushMirrors(ctx, owner, repo.ForgejoName())
	if err != nil {
		return nil, err
	}
	// Everything is matched by mirrorKey, never by the address as written:
	// Forgejo stores ssh://git@host/x as ssh://host/x, so the spec, the status
	// and Forgejo each spell the same mirror differently.
	byAddress := make(map[string]fjAdapter.PushMirrorState, len(existing))
	for _, m := range existing {
		byAddress[mirrorKey(m.RemoteAddress)] = m
	}
	// The record is per address, because that is what a manifest names.
	recorded := make(map[string]forgejov1alpha1.PushMirrorStatus, len(repo.Status.PushMirrors))
	for _, m := range repo.Status.PushMirrors {
		recorded[mirrorKey(m.RemoteAddress)] = m
	}

	desired := make(map[string]bool, len(repo.Spec.PushMirrors))
	out := make([]forgejov1alpha1.PushMirrorStatus, 0, len(repo.Spec.PushMirrors))

	for i := range repo.Spec.PushMirrors {
		want := repo.Spec.PushMirrors[i]
		key := mirrorKey(want.RemoteAddress)
		desired[key] = true

		var password, hash string
		if want.SSH {
			// The key is Forgejo's and never leaves it; there is no credential of
			// ours to track. The marker still differs from every password hash,
			// so switching a mirror between the two kinds replaces it.
			hash = "ssh"
		} else {
			password, err = resolveMirrorPassword(ctx, c, repo.Namespace, want.PasswordSecretRef)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			hash = secretHash(want.Username + "\x00" + password)
		}

		have, present := byAddress[key]
		if present {
			rec, known := recorded[key]
			if reason := pushMirrorChange(have, want, rec, known, hash); reason != "" {
				log.FromContext(ctx).Info("replacing push mirror", "remote", want.RemoteAddress, "reason", reason)
				// Changed, and there is no edit — so it goes and comes back.
				if err := forge.DeletePushMirror(ctx, owner, repo.ForgejoName(), have.RemoteName); err != nil {
					problems = append(problems, err)
					continue
				}
				present = false
			}
		}

		state := have
		if !present {
			state, err = forge.CreatePushMirror(ctx, owner, repo.ForgejoName(), fjAdapter.PushMirrorSpec{
				RemoteAddress:  want.RemoteAddress,
				Interval:       want.Interval,
				SyncOnCommit:   want.SyncOnCommit,
				BranchFilter:   want.BranchFilter,
				UseSSH:         want.SSH,
				Username:       want.Username,
				Password:       password,
				CredentialHash: hash,
			})
			if err != nil {
				problems = append(problems, err)
				continue
			}
		}
		st := forgejov1alpha1.PushMirrorStatus{
			RemoteAddress:  state.RemoteAddress,
			RemoteName:     state.RemoteName,
			CredentialHash: hash,
			PublicKey:      state.PublicKey,
			LastUpdate:     state.LastUpdate,
			LastError:      state.LastError,
		}
		if want.SSH && state.PublicKey != "" {
			secretName := publicKeySecretName(repo, want)
			if err := ensurePublicKeySecret(ctx, c, scheme, repo, secretName, want.PublicKeySecret, state); err != nil {
				// The mirror exists and is recorded; only the copy of its key is
				// missing, which the next reconcile retries.
				problems = append(problems, err)
			} else {
				st.PublicKeySecretName = secretName
			}
		}
		out = append(out, st)
	}

	// Public key Secrets of mirrors that went, or moved to another name.
	kept := make(map[string]bool, len(out))
	for _, m := range out {
		kept[m.PublicKeySecretName] = true
	}
	for _, m := range repo.Status.PushMirrors {
		if m.PublicKeySecretName != "" && !kept[m.PublicKeySecretName] {
			if err := deletePublicKeySecret(ctx, c, repo, m.PublicKeySecretName); err != nil {
				problems = append(problems, err)
			}
		}
	}

	// What this resource put there, or adopted, and no longer names.
	for _, m := range existing {
		if desired[mirrorKey(m.RemoteAddress)] {
			continue
		}
		if _, ours := recorded[mirrorKey(m.RemoteAddress)]; !ours {
			continue
		}
		if err := forge.DeletePushMirror(ctx, owner, repo.ForgejoName(), m.RemoteName); err != nil {
			problems = append(problems, err)
		}
	}
	return out, errors.Join(problems...)
}

// pushMirrorChange names what differs between a mirror Forgejo has and the one
// declared at its address, or returns "" when it can stay.
//
// The credential is compared only against a record: a mirror adopted without
// one keeps what it has, and its record starts with the declared credential, so
// the next rotation of the Secret is noticed.
func pushMirrorChange(
	have fjAdapter.PushMirrorState,
	want forgejov1alpha1.PushMirror,
	rec forgejov1alpha1.PushMirrorStatus,
	known bool,
	hash string,
) string {
	switch {
	case !sameInterval(have.Interval, want.Interval):
		return "interval"
	case have.SyncOnCommit != want.SyncOnCommit:
		return "syncOnCommit"
	case normalizeBranchFilter(have.BranchFilter) != normalizeBranchFilter(want.BranchFilter):
		return "branchFilter"
	case want.SSH != (have.PublicKey != ""):
		// Forgejo reports a public key for exactly the mirrors that push over
		// SSH, which is the one way to tell the two kinds apart.
		return "ssh"
	case known && rec.CredentialHash != hash:
		return "credential"
	}
	return ""
}

// publicKeySecretName is where an ssh mirror's public key is written: the
// declared name, or one derived from the repository and the address — stable
// across reconciles and replacements, so a consumer can be pointed at it once.
func publicKeySecretName(repo *forgejov1alpha1.Repository, want forgejov1alpha1.PushMirror) string {
	if want.PublicKeySecret != nil && want.PublicKeySecret.Name != "" {
		return want.PublicKeySecret.Name
	}
	sum := sha256.Sum256([]byte(mirrorKey(want.RemoteAddress)))
	return fmt.Sprintf("%s-push-mirror-%s", repo.Name, hex.EncodeToString(sum[:])[:8])
}

// pushMirrorKeyLabel marks a Secret as holding the public key of one of this
// Repository's mirrors. The Secret lives in the Repository's namespace, so
// the name is enough to tie it to the resource.
const pushMirrorKeyLabel = "forgejo.metapatrol.com/push-mirror-of"

// ensurePublicKeySecret writes the mirror's public key. A Secret of that name
// that this Repository did not write is refused rather than overwritten: the
// name is declarable, and the controller writes with its own rights.
//
// Labels and annotations are authoritative, like the data: the Secret is the
// controller's alone, so whatever the spec no longer declares is taken off.
func ensurePublicKeySecret(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	repo *forgejov1alpha1.Repository,
	name string,
	shape *forgejov1alpha1.PushMirrorPublicKeySecret,
	state fjAdapter.PushMirrorState,
) error {
	data := map[string][]byte{
		"publicKey":     []byte(state.PublicKey),
		"remoteAddress": []byte(state.RemoteAddress),
	}
	labels := map[string]string{}
	var annotations map[string]string
	if shape != nil {
		maps.Copy(labels, shape.Labels)
		if len(shape.Annotations) > 0 {
			annotations = maps.Clone(shape.Annotations)
		}
	}
	// The controller's own last, so they win: they are how it recognises the
	// Secret as its own, and a declared label overriding them would lose it.
	labels[labelManagedBy] = "forgejo-controller"
	labels[pushMirrorKeyLabel] = repo.Name

	key := types.NamespacedName{Namespace: repo.Namespace, Name: name}
	var existing corev1.Secret
	switch err := c.Get(ctx, key, &existing); {
	case apierrors.IsNotFound(err):
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:        name,
				Namespace:   repo.Namespace,
				Labels:      labels,
				Annotations: annotations,
			},
			Data: data,
		}
		if err := controllerutil.SetControllerReference(repo, secret, scheme); err != nil {
			return fmt.Errorf("owning push mirror key secret %s: %w", key, err)
		}
		if err := c.Create(ctx, secret); err != nil {
			return fmt.Errorf("creating push mirror key secret %s: %w", key, err)
		}
		return nil
	case err != nil:
		return fmt.Errorf("reading push mirror key secret %s: %w", key, err)
	}
	if !ownsPublicKeySecret(&existing, repo) {
		return fmt.Errorf("secret %s already exists and was not written for this Repository's push mirrors; "+
			"choose another publicKeySecretName", key)
	}
	if string(existing.Data["publicKey"]) == state.PublicKey &&
		string(existing.Data["remoteAddress"]) == state.RemoteAddress &&
		maps.Equal(existing.Labels, labels) &&
		maps.Equal(existing.Annotations, annotations) {
		return nil
	}
	existing.Data = data
	existing.Labels = labels
	existing.Annotations = annotations
	if err := c.Update(ctx, &existing); err != nil {
		return fmt.Errorf("updating push mirror key secret %s: %w", key, err)
	}
	return nil
}

// deletePublicKeySecret removes a key Secret this Repository wrote, and only
// such a one.
func deletePublicKeySecret(ctx context.Context, c client.Client, repo *forgejov1alpha1.Repository, name string) error {
	var existing corev1.Secret
	switch err := c.Get(ctx, types.NamespacedName{Namespace: repo.Namespace, Name: name}, &existing); {
	case apierrors.IsNotFound(err):
		return nil
	case err != nil:
		return fmt.Errorf("reading push mirror key secret %s/%s: %w", repo.Namespace, name, err)
	}
	if !ownsPublicKeySecret(&existing, repo) {
		return nil
	}
	if err := c.Delete(ctx, &existing); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("deleting push mirror key secret %s/%s: %w", repo.Namespace, name, err)
	}
	return nil
}

func ownsPublicKeySecret(secret *corev1.Secret, repo *forgejov1alpha1.Repository) bool {
	return secret.Labels[labelManagedBy] == "forgejo-controller" && secret.Labels[pushMirrorKeyLabel] == repo.Name
}

// mirrorKey is what identifies a mirror: its address without the user part.
// Forgejo keeps the user out of the stored address — it goes with the
// credential — and reports ssh://git@github.com/x as ssh://github.com/x.
// Matching on the address as written found no existing mirror for a declared
// SSH address, created a second one beside it, and on the next pass deleted
// both as unnamed: every reconcile replaced the mirror, and with it its key.
func mirrorKey(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return address
	}
	u.User = nil
	return u.String()
}

// sameInterval compares two intervals as durations: Forgejo reports "8h0m0s"
// for a mirror created with "8h", and comparing the strings replaced such a
// mirror on every reconcile. An empty declaration accepts whatever Forgejo has.
func sameInterval(have, want string) bool {
	if want == "" {
		return true
	}
	h, herr := time.ParseDuration(have)
	w, werr := time.ParseDuration(want)
	if herr != nil || werr != nil {
		return have == want
	}
	return h == w
}

// normalizeBranchFilter makes "main, develop" and "main,develop" the same filter.
func normalizeBranchFilter(filter string) string {
	parts := strings.Split(filter, ",")
	kept := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, ",")
}

// resolveMirrorPassword reads the remote's credential from the referring
// resource's own namespace, like every other secret reference here.
func resolveMirrorPassword(ctx context.Context, c client.Client, ns string, ref *corev1.SecretKeySelector) (string, error) {
	if ref == nil {
		return "", nil
	}
	var secret corev1.Secret
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: ref.Name}, &secret); err != nil {
		return "", fmt.Errorf("reading push mirror password from %s/%s: %w", ns, ref.Name, err)
	}
	val, ok := secret.Data[ref.Key]
	if !ok {
		return "", fmt.Errorf("key %q not found in secret %s/%s", ref.Key, ns, ref.Name)
	}
	return string(val), nil
}

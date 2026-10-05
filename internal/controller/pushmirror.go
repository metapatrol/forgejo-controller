package controller

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forge-operator/internal/adapters/forgejo"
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
	forge fjAdapter.Client,
	repo *forgev1alpha1.Repository,
	owner string,
) ([]forgev1alpha1.PushMirrorStatus, error) {
	// Errors are collected rather than returned at the first one. A remote that
	// refuses a connection must not stop the mirror beside it from being
	// configured: they are independent, and failing all of them because one
	// failed loses work for no reason.
	var problems []error
	existing, err := forge.ListPushMirrors(ctx, owner, repo.Name)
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
	recorded := make(map[string]forgev1alpha1.PushMirrorStatus, len(repo.Status.PushMirrors))
	for _, m := range repo.Status.PushMirrors {
		recorded[mirrorKey(m.RemoteAddress)] = m
	}

	desired := make(map[string]bool, len(repo.Spec.PushMirrors))
	out := make([]forgev1alpha1.PushMirrorStatus, 0, len(repo.Spec.PushMirrors))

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
				if err := forge.DeletePushMirror(ctx, owner, repo.Name, have.RemoteName); err != nil {
					problems = append(problems, err)
					continue
				}
				present = false
			}
		}

		state := have
		if !present {
			state, err = forge.CreatePushMirror(ctx, owner, repo.Name, fjAdapter.PushMirrorSpec{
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
		out = append(out, forgev1alpha1.PushMirrorStatus{
			RemoteAddress:  state.RemoteAddress,
			RemoteName:     state.RemoteName,
			CredentialHash: hash,
			PublicKey:      state.PublicKey,
			LastUpdate:     state.LastUpdate,
			LastError:      state.LastError,
		})
	}

	// What this resource put there, or adopted, and no longer names.
	for _, m := range existing {
		if desired[mirrorKey(m.RemoteAddress)] {
			continue
		}
		if _, ours := recorded[mirrorKey(m.RemoteAddress)]; !ours {
			continue
		}
		if err := forge.DeletePushMirror(ctx, owner, repo.Name, m.RemoteName); err != nil {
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
	want forgev1alpha1.PushMirror,
	rec forgev1alpha1.PushMirrorStatus,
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

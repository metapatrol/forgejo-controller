package controller

import (
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
	fjAdapter "forgejo.metapatrol.local/platform/forge-operator/internal/adapters/forgejo"
)

// syncPushMirrors brings a repository's push mirrors in line with its spec.
//
// The API has no update, so a mirror whose settings or credential changed is
// deleted and recreated. Everything hinges on being able to tell "changed" from
// "the same": the interval and sync flag come back from Forgejo and can be
// compared, the credential never does. A hash of the credential is kept in
// status for exactly that comparison — the same trick the Actions secrets use,
// and for the same reason.
//
// A mirror Forgejo has that the spec does not name is removed. That is the point
// of declaring them: the manifest is the list, not a starting set.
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
	byAddress := make(map[string]fjAdapter.PushMirrorState, len(existing))
	for _, m := range existing {
		byAddress[m.RemoteAddress] = m
	}
	// The recorded hash is per address, because that is what a manifest names.
	recordedHash := make(map[string]string, len(repo.Status.PushMirrors))
	for _, m := range repo.Status.PushMirrors {
		recordedHash[m.RemoteAddress] = m.CredentialHash
	}

	desired := make(map[string]bool, len(repo.Spec.PushMirrors))
	out := make([]forgev1alpha1.PushMirrorStatus, 0, len(repo.Spec.PushMirrors))

	for i := range repo.Spec.PushMirrors {
		want := repo.Spec.PushMirrors[i]
		desired[want.RemoteAddress] = true

		password, err := resolveMirrorPassword(ctx, c, repo.Namespace, want.PasswordSecretRef)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		hash := secretHash(want.Username + "\x00" + password)

		have, present := byAddress[want.RemoteAddress]
		switch {
		case !present:
			// nothing there yet
		case have.Interval != want.Interval && want.Interval != "",
			have.SyncOnCommit != want.SyncOnCommit,
			recordedHash[want.RemoteAddress] != hash:
			// Changed, and there is no edit — so it goes and comes back.
			if err := forge.DeletePushMirror(ctx, owner, repo.Name, have.RemoteName); err != nil {
				problems = append(problems, err)
				continue
			}
			present = false
		}

		state := fjAdapter.PushMirrorState(have)
		if !present {
			state, err = forge.CreatePushMirror(ctx, owner, repo.Name, fjAdapter.PushMirrorSpec{
				RemoteAddress:  want.RemoteAddress,
				Interval:       want.Interval,
				SyncOnCommit:   want.SyncOnCommit,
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
			LastUpdate:     state.LastUpdate,
			LastError:      state.LastError,
		})
	}

	// Anything Forgejo has and the spec does not name.
	for _, m := range existing {
		if desired[m.RemoteAddress] {
			continue
		}
		if err := forge.DeletePushMirror(ctx, owner, repo.Name, m.RemoteName); err != nil {
			problems = append(problems, err)
		}
	}
	return out, errors.Join(problems...)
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

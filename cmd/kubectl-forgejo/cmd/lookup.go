package cmd

import (
	"context"
	"fmt"
	"sort"
	"strings"

	forgejov1alpha1 "forgejo.metapatrol.local/platform/forgejo-controller/api/v1alpha1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// getOne finds the one resource of a kind that a command argument names, with
// the rules describe follows, so that every command resolves a name alike:
//
//   - The argument is a bare name or "<kind>/<name>"; the kind must be the one
//     the command works on.
//   - An explicit -n is binding.
//   - Otherwise the kubeconfig's namespace is tried first, then the whole
//     cluster: a name that exists in exactly one namespace is found from
//     anywhere, and a name in several asks for -n instead of guessing.
//
// obj is filled in on success.
func (o *options) getOne(ctx context.Context, c client.Client, kind, arg string, obj client.Object) error {
	name, err := nameArg(kind, arg)
	if err != nil {
		return err
	}

	if !o.allNamespaces {
		ns := o.namespaceOrDefault()
		err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, obj)
		switch {
		case err == nil:
			return nil
		case !apierrors.IsNotFound(err):
			return err
		case o.namespace != "":
			return notFound(kind, name, ns)
		}
	}

	list := &metav1.PartialObjectMetadataList{}
	list.SetGroupVersionKind(forgejov1alpha1.GroupVersion.WithKind(kind + "List"))
	if err := c.List(ctx, list); err != nil {
		if apierrors.IsForbidden(err) && !o.allNamespaces {
			// Not allowed to look further; the namespace tried is the answer.
			return notFound(kind, name, o.namespaceOrDefault())
		}
		return err
	}
	var namespaces []string
	for _, item := range list.Items {
		if item.Name == name {
			namespaces = append(namespaces, item.Namespace)
		}
	}
	switch len(namespaces) {
	case 0:
		return notFound(kind, name, "")
	case 1:
		return c.Get(ctx, types.NamespacedName{Namespace: namespaces[0], Name: name}, obj)
	default:
		sort.Strings(namespaces)
		return fmt.Errorf("%s/%s exists in several namespaces (%s); pick one with -n",
			kind, name, strings.Join(namespaces, ", "))
	}
}

// nameArg accepts "name" or "<kind>/name" for a command that works on one kind.
func nameArg(kind, arg string) (string, error) {
	rawKind, name, ok := strings.Cut(arg, "/")
	if !ok {
		return arg, nil
	}
	if got, known := resolveKind(rawKind); !known || got != kind {
		return "", fmt.Errorf("expected the name of %s %s, got %q", article(kind), kind, arg)
	}
	if name == "" {
		return "", fmt.Errorf("missing resource name after %q", rawKind+"/")
	}
	return name, nil
}

// article is "an" before a vowel sound, which every kind here starting with a
// vowel letter has.
func article(word string) string {
	if word != "" && strings.ContainsRune("AEIOUaeiou", rune(word[0])) {
		return "an"
	}
	return "a"
}

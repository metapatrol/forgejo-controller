package controller

import (
	"k8s.io/apimachinery/pkg/types"

	forgev1alpha1 "forgejo.metapatrol.local/platform/forge-operator/api/v1alpha1"
)

// boundTo resolves the Forgejo a resource belongs to.
//
// The ref is required by the schema, so there is nothing to guess here: the only
// work is filling in the namespace, which defaults to the resource's own. That
// default is what makes the common shape — an instance and its resources in one
// namespace — free of boilerplate, without making the binding implicit when they
// are apart.
func boundTo(ref forgev1alpha1.ForgejoRef, namespace string) types.NamespacedName {
	r := ref.ResolveIn(namespace)
	return types.NamespacedName{Namespace: r.Namespace, Name: r.Name}
}

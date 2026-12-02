// Package v1alpha1 contains API Schema definitions for the forgejo.metapatrol.com API group.
// +kubebuilder:object:generate=true
// +groupName=forgejo.metapatrol.com
package v1alpha1

import (
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/scheme"
)

var (
	// GroupVersion is group version used to register these objects.
	GroupVersion = schema.GroupVersion{Group: "forgejo.metapatrol.com", Version: "v1alpha1"}

	// SchemeBuilder is used to add functions to this group's scheme.
	//
	// Deprecated upstream in favour of building the scheme with apimachinery
	// alone, so that an api package stays cheap to import. Moving to it means
	// changing the init() in all eleven types files from SchemeBuilder.Register
	// to a runtime.SchemeBuilder append — worth doing, and not as a side effect
	// of a dependency bump.
	//nolint:staticcheck // SA1019: migration tracked separately
	SchemeBuilder = &scheme.Builder{GroupVersion: GroupVersion}

	// AddToScheme adds the types in this group-version to the given scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)

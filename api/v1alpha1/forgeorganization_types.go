/*
Copyright 2026 homelab.metapatrol.io.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ForgeOrganizationSpec defines the desired state of a Forgejo organization.
type ForgeOrganizationSpec struct {
	// DisplayName is the human-readable name of the organization.
	// +optional
	DisplayName string `json:"displayName,omitempty"`

	// Visibility controls who can see the organization.
	// +kubebuilder:validation:Enum=public;limited;private
	// +kubebuilder:default=public
	Visibility string `json:"visibility,omitempty"`
}

// ForgeOrganizationStatus defines the observed state of ForgeOrganization.
type ForgeOrganizationStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Visibility",type=string,JSONPath=`.spec.visibility`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ForgeOrganization is the Schema for the forgeorganizations API.
type ForgeOrganization struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgeOrganizationSpec   `json:"spec,omitempty"`
	Status ForgeOrganizationStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgeOrganizationList contains a list of ForgeOrganization.
type ForgeOrganizationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ForgeOrganization `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ForgeOrganization{}, &ForgeOrganizationList{})
}

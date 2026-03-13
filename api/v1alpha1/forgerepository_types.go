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

// ForgeRepositorySpec defines the desired state of a Forgejo repository.
type ForgeRepositorySpec struct {
	// Organization is the Forgejo organization that owns this repository.
	// Must match the name of a ForgeOrganization resource.
	Organization string `json:"organization"`

	// Description is an optional short description of the repository.
	// +optional
	Description string `json:"description,omitempty"`

	// Private controls whether the repository is private.
	// +optional
	Private bool `json:"private,omitempty"`

	// CI controls whether Woodpecker CI is activated for this repository.
	// +optional
	CI *ForgeRepositoryCISpec `json:"ci,omitempty"`
}

// ForgeRepositoryCISpec configures Woodpecker CI activation for the repository.
type ForgeRepositoryCISpec struct {
	// Enabled activates the repository in Woodpecker CI.
	// +kubebuilder:default=true
	Enabled bool `json:"enabled"`
}

// ForgeRepositoryStatus defines the observed state of ForgeRepository.
type ForgeRepositoryStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// ForgeRepoID is the numeric Forgejo repository ID, used for Woodpecker activation.
	// +optional
	ForgeRepoID int64 `json:"forgeRepoID,omitempty"`

	// HTMLURL is the web URL of the Forgejo repository.
	// +optional
	HTMLURL string `json:"htmlURL,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.organization`
// +kubebuilder:printcolumn:name="Private",type=boolean,JSONPath=`.spec.private`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ForgeRepository is the Schema for the forgerepositories API.
type ForgeRepository struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgeRepositorySpec   `json:"spec,omitempty"`
	Status ForgeRepositoryStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgeRepositoryList contains a list of ForgeRepository.
type ForgeRepositoryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ForgeRepository `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ForgeRepository{}, &ForgeRepositoryList{})
}

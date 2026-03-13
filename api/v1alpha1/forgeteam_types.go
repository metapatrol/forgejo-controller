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

// ForgeTeamSpec defines the desired state of a Forgejo organization team.
type ForgeTeamSpec struct {
	// Organization is the Forgejo organization this team belongs to.
	// Must match the name of a ForgeOrganization resource.
	Organization string `json:"organization"`

	// Permission is the access level granted to team members.
	// +kubebuilder:validation:Enum=read;write;admin;owner
	// +kubebuilder:default=read
	Permission string `json:"permission"`

	// Members is the list of Forgejo usernames that should be in this team.
	// +optional
	Members []string `json:"members,omitempty"`
}

// ForgeTeamStatus defines the observed state of ForgeTeam.
type ForgeTeamStatus struct {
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
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.organization`
// +kubebuilder:printcolumn:name="Permission",type=string,JSONPath=`.spec.permission`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ForgeTeam is the Schema for the forgeteams API.
type ForgeTeam struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ForgeTeamSpec   `json:"spec,omitempty"`
	Status ForgeTeamStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ForgeTeamList contains a list of ForgeTeam.
type ForgeTeamList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ForgeTeam `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ForgeTeam{}, &ForgeTeamList{})
}

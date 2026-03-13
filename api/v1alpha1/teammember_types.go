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

// TeamMemberSpec defines the desired state of a platform team member.
type TeamMemberSpec struct {
	// Username is the login name used across all integrated services.
	Username string `json:"username"`

	// Email is the user's email address.
	// +kubebuilder:validation:Format=email
	Email string `json:"email"`

	// FullName is the display name of the user.
	// +optional
	FullName string `json:"fullName,omitempty"`

	// ForgeOrganization is the Forgejo organization this user should be a member of.
	// +optional
	ForgeOrganization string `json:"forgeOrganization,omitempty"`

	// MattermostTeam is the Mattermost team this user should be added to.
	// +optional
	MattermostTeam string `json:"mattermostTeam,omitempty"`

	// SSHPublicKey is an optional SSH public key to register for the user in Forgejo.
	// +optional
	SSHPublicKey string `json:"sshPublicKey,omitempty"`
}

// TeamMemberStatus defines the observed state of TeamMember.
type TeamMemberStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// ForgeUserCreated indicates whether the Forgejo user was created by this operator.
	// +optional
	ForgeUserCreated bool `json:"forgeUserCreated,omitempty"`

	// MattermostUserID is the Mattermost user ID, set after successful provisioning.
	// +optional
	MattermostUserID string `json:"mattermostUserID,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Username",type=string,JSONPath=`.spec.username`
// +kubebuilder:printcolumn:name="Email",type=string,JSONPath=`.spec.email`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// TeamMember is the Schema for the teammembers API.
type TeamMember struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TeamMemberSpec   `json:"spec,omitempty"`
	Status TeamMemberStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TeamMemberList contains a list of TeamMember.
type TeamMemberList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TeamMember `json:"items"`
}

func init() {
	SchemeBuilder.Register(&TeamMember{}, &TeamMemberList{})
}

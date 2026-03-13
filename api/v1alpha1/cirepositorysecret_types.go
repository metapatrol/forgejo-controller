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
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// CIRepositorySecretSpec defines the desired state of a Woodpecker repo-level secret.
type CIRepositorySecretSpec struct {
	// Repository is the full name of the Woodpecker repository (owner/name).
	// Must match the name of a ForgeRepository resource.
	Repository string `json:"repository"`

	// SecretRef references a Kubernetes Secret containing the secret value.
	SecretRef corev1.SecretKeySelector `json:"secretRef"`

	// Woodpecker holds the Woodpecker-specific configuration for this secret.
	Woodpecker WoodpeckerSecretSpec `json:"woodpecker"`
}

// CIRepositorySecretStatus defines the observed state of CIRepositorySecret.
type CIRepositorySecretStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the resource's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync to Woodpecker.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// SecretHash is a hash of the synced secret value, used to detect changes.
	// +optional
	SecretHash string `json:"secretHash,omitempty"`

	// SyncedTo is the Woodpecker URL this secret was last synced to.
	// Used to detect Platform URL changes.
	// +optional
	SyncedTo string `json:"syncedTo,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Repository",type=string,JSONPath=`.spec.repository`
// +kubebuilder:printcolumn:name="Secret",type=string,JSONPath=`.spec.woodpecker.name`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// CIRepositorySecret is the Schema for the cirepositorysecrets API.
type CIRepositorySecret struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   CIRepositorySecretSpec   `json:"spec,omitempty"`
	Status CIRepositorySecretStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// CIRepositorySecretList contains a list of CIRepositorySecret.
type CIRepositorySecretList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CIRepositorySecret `json:"items"`
}

func init() {
	SchemeBuilder.Register(&CIRepositorySecret{}, &CIRepositorySecretList{})
}

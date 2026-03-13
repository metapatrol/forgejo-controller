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

// PlatformSpec defines the desired state of Platform.
// Platform is a cluster-scoped singleton (name: "default") that holds
// connection details for all integrated services.
type PlatformSpec struct {
	// Forgejo holds connection details for the Forgejo git hosting instance.
	Forgejo ForgejoConfig `json:"forgejo"`

	// Woodpecker holds connection details for the Woodpecker CI instance.
	Woodpecker WoodpeckerConfig `json:"woodpecker"`

	// Mattermost holds connection details for the Mattermost instance.
	Mattermost MattermostConfig `json:"mattermost"`
}

// ForgejoConfig holds connection details for a Forgejo instance.
type ForgejoConfig struct {
	// URL is the base URL of the Forgejo instance (e.g. https://forgejo.example.com).
	// +kubebuilder:validation:Format=uri
	URL string `json:"url"`

	// TokenSecretRef references a Kubernetes Secret containing the admin API token.
	TokenSecretRef corev1.SecretKeySelector `json:"tokenSecretRef"`

	// Insecure skips TLS verification. Only for internal CAs.
	// +optional
	Insecure bool `json:"insecure,omitempty"`
}

// WoodpeckerConfig holds connection details for a Woodpecker CI instance.
type WoodpeckerConfig struct {
	// URL is the base URL of the Woodpecker instance (e.g. https://woodpecker.example.com).
	// +kubebuilder:validation:Format=uri
	URL string `json:"url"`

	// TokenSecretRef references a Kubernetes Secret containing the admin API token.
	TokenSecretRef corev1.SecretKeySelector `json:"tokenSecretRef"`

	// Insecure skips TLS verification. Only for internal CAs.
	// +optional
	Insecure bool `json:"insecure,omitempty"`
}

// MattermostConfig holds connection details for a Mattermost instance.
type MattermostConfig struct {
	// URL is the base URL of the Mattermost instance (e.g. https://mattermost.example.com).
	// +kubebuilder:validation:Format=uri
	URL string `json:"url"`

	// TokenSecretRef references a Kubernetes Secret containing the admin bot token.
	TokenSecretRef corev1.SecretKeySelector `json:"tokenSecretRef"`

	// Insecure skips TLS verification. Only for internal CAs.
	// +optional
	Insecure bool `json:"insecure,omitempty"`
}

// PlatformStatus defines the observed state of Platform.
type PlatformStatus struct {
	// Phase is the current lifecycle phase of the resource.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations of the Platform's state.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Platform is the Schema for the platforms API.
// It is a cluster-scoped singleton (use name "default").
type Platform struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   PlatformSpec   `json:"spec,omitempty"`
	Status PlatformStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// PlatformList contains a list of Platform.
type PlatformList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Platform `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Platform{}, &PlatformList{})
}

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// CICronJobSpec defines the desired state of a Woodpecker cron job.
type CICronJobSpec struct {
	// RepositoryRef is the full name of the repository (owner/name) in Woodpecker.
	RepositoryRef string `json:"repositoryRef"`

	// Name is the cron job name as displayed in Woodpecker.
	Name string `json:"name"`

	// Schedule is a cron expression (e.g. "0 2 * * *" for daily at 2am).
	Schedule string `json:"schedule"`

	// Branch is the branch to run the cron job on.
	// +optional
	// +kubebuilder:default=main
	Branch string `json:"branch,omitempty"`
}

// CICronJobStatus defines the observed state of CICronJob.
type CICronJobStatus struct {
	// Phase is the current lifecycle phase.
	// +optional
	Phase string `json:"phase,omitempty"`

	// Conditions represent the latest available observations.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LastSyncedAt is the timestamp of the last successful sync.
	// +optional
	LastSyncedAt *metav1.Time `json:"lastSyncedAt,omitempty"`

	// CronID is the Woodpecker cron job ID.
	// +optional
	CronID int64 `json:"cronID,omitempty"`

	// LastError holds the most recent error message.
	// +optional
	LastError string `json:"lastError,omitempty"`

	// RetryCount tracks consecutive failed reconciliation attempts.
	// +optional
	RetryCount int `json:"retryCount,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Repository",type=string,JSONPath=`.spec.repositoryRef`
// +kubebuilder:printcolumn:name="Schedule",type=string,JSONPath=`.spec.schedule`
// +kubebuilder:printcolumn:name="Branch",type=string,JSONPath=`.spec.branch`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// CICronJob is the Schema for the cicronjobs API.
type CICronJob struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   CICronJobSpec   `json:"spec,omitempty"`
	Status CICronJobStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// CICronJobList contains a list of CICronJob.
type CICronJobList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CICronJob `json:"items"`
}

func init() {
	SchemeBuilder.Register(&CICronJob{}, &CICronJobList{})
}

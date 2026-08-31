package v1alpha1

// Phase accessors, so that a caller can tally the state of a list of resources
// without knowing which kind it holds. The shape follows the ForgejoRef
// accessors beside them: one line per kind, no reflection.

// GetStatusPhase returns the lifecycle phase recorded on Forgejo.
func (o *Forgejo) GetStatusPhase() string { return o.Status.Phase }

// GetStatusPhase returns the lifecycle phase recorded on User.
func (o *User) GetStatusPhase() string { return o.Status.Phase }

// GetStatusPhase returns the lifecycle phase recorded on Organization.
func (o *Organization) GetStatusPhase() string { return o.Status.Phase }

// GetStatusPhase returns the lifecycle phase recorded on Team.
func (o *Team) GetStatusPhase() string { return o.Status.Phase }

// GetStatusPhase returns the lifecycle phase recorded on Repository.
func (o *Repository) GetStatusPhase() string { return o.Status.Phase }

// GetStatusPhase returns the lifecycle phase recorded on Membership.
func (o *Membership) GetStatusPhase() string { return o.Status.Phase }

// GetStatusPhase returns the lifecycle phase recorded on Webhook.
func (o *Webhook) GetStatusPhase() string { return o.Status.Phase }

// GetStatusPhase returns the lifecycle phase recorded on ActionSecret.
func (o *ActionSecret) GetStatusPhase() string { return o.Status.Phase }

// GetStatusPhase returns the lifecycle phase recorded on ActionVariable.
func (o *ActionVariable) GetStatusPhase() string { return o.Status.Phase }

// GetStatusPhase returns the lifecycle phase recorded on OAuthApplication.
func (o *OAuthApplication) GetStatusPhase() string { return o.Status.Phase }

// GetStatusPhase returns the lifecycle phase recorded on BranchProtection.
func (o *BranchProtection) GetStatusPhase() string { return o.Status.Phase }

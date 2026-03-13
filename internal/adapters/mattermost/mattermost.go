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

// Package mattermost provides an adapter for the Mattermost API
// using the official Mattermost Go client (Client4).
package mattermost

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"

	mm "github.com/mattermost/mattermost/server/public/model"
)

// UserSpec holds the parameters for creating a Mattermost user.
type UserSpec struct {
	// Username is the Mattermost username (no spaces, lowercase).
	Username string
	// Email is the user's email address.
	Email string
	// FirstName is the display first name.
	FirstName string
	// Password is a generated initial password.
	Password string
}

// Client defines the operations the operator needs from Mattermost.
//
//go:generate mockgen -destination=mock/mock_client.go -package=mock . Client
type Client interface {
	// EnsureUser creates the user if it does not exist.
	// Returns the user ID (existing or newly created).
	EnsureUser(ctx context.Context, spec UserSpec) (userID string, err error)

	// EnsureTeamMembership adds the user to the given team by team name.
	EnsureTeamMembership(ctx context.Context, teamName, userID string) error

	// EnsureChannelMembership adds the user to the given channel within a team.
	EnsureChannelMembership(ctx context.Context, teamName, channelName, userID string) error

	// RemoveChannelMember removes the user from the given channel.
	// Returns nil if the user is not a member (idempotent).
	RemoveChannelMember(ctx context.Context, channelName, username string) error

	// DeactivateUser deactivates (soft-deletes) the Mattermost user with the given ID.
	DeactivateUser(ctx context.Context, userID string) error
}

// Config holds the configuration for connecting to Mattermost.
type Config struct {
	// URL is the base URL of the Mattermost instance (e.g. https://mattermost.example.com).
	URL string
	// AdminToken is a Mattermost admin personal access token.
	AdminToken string
	// Insecure skips TLS verification (development only).
	Insecure bool
}

// OfficialClient implements Client using the official Mattermost Client4.
type OfficialClient struct {
	c4 *mm.Client4
}

// New creates a new OfficialClient from the given config.
func New(cfg Config) *OfficialClient {
	c4 := mm.NewAPIv4Client(cfg.URL)
	c4.SetToken(cfg.AdminToken)
	if cfg.Insecure {
		c4.HTTPClient = &http.Client{
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // dev only
			},
		}
	}
	return &OfficialClient{c4: c4}
}

// EnsureUser creates the user if it does not exist.
func (o *OfficialClient) EnsureUser(ctx context.Context, spec UserSpec) (string, error) {
	// Check if user exists.
	existing, resp, err := o.c4.GetUserByUsername(ctx, spec.Username, "")
	if err == nil && resp.StatusCode == http.StatusOK {
		return existing.Id, nil
	}
	if resp != nil && resp.StatusCode != http.StatusNotFound {
		return "", fmt.Errorf("looking up user %q: status %d", spec.Username, resp.StatusCode)
	}

	created, _, err := o.c4.CreateUser(ctx, &mm.User{
		Username:  spec.Username,
		Email:     spec.Email,
		FirstName: spec.FirstName,
		Password:  spec.Password,
	})
	if err != nil {
		return "", fmt.Errorf("creating Mattermost user %q: %w", spec.Username, err)
	}
	return created.Id, nil
}

// EnsureTeamMembership adds the user to the team identified by teamName.
func (o *OfficialClient) EnsureTeamMembership(ctx context.Context, teamName, userID string) error {
	team, _, err := o.c4.GetTeamByName(ctx, teamName, "")
	if err != nil {
		return fmt.Errorf("looking up team %q: %w", teamName, err)
	}

	// Check existing membership.
	_, resp, err := o.c4.GetTeamMember(ctx, team.Id, userID, "")
	if err == nil && resp.StatusCode == http.StatusOK {
		return nil // already a member
	}

	_, _, err = o.c4.AddTeamMember(ctx, team.Id, userID)
	if err != nil {
		return fmt.Errorf("adding user %q to team %q: %w", userID, teamName, err)
	}
	return nil
}

// EnsureChannelMembership adds the user to the channel within the given team.
func (o *OfficialClient) EnsureChannelMembership(ctx context.Context, teamName, channelName, userID string) error {
	team, _, err := o.c4.GetTeamByName(ctx, teamName, "")
	if err != nil {
		return fmt.Errorf("looking up team %q: %w", teamName, err)
	}

	channel, _, err := o.c4.GetChannelByName(ctx, channelName, team.Id, "")
	if err != nil {
		return fmt.Errorf("looking up channel %q in team %q: %w", channelName, teamName, err)
	}

	_, _, err = o.c4.AddChannelMember(ctx, channel.Id, userID)
	if err != nil {
		return fmt.Errorf("adding user %q to channel %q: %w", userID, channelName, err)
	}
	return nil
}

// DeactivateUser deactivates (soft-deletes) the Mattermost user with the given ID.
func (o *OfficialClient) DeactivateUser(ctx context.Context, userID string) error {
	_, err := o.c4.DeleteUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("deactivating Mattermost user %q: %w", userID, err)
	}
	return nil
}

// RemoveChannelMember removes the user from the given channel by username.
func (o *OfficialClient) RemoveChannelMember(ctx context.Context, channelName, username string) error {
	user, _, err := o.c4.GetUserByUsername(ctx, username, "")
	if err != nil {
		return nil // user doesn't exist — nothing to remove
	}

	// Search all teams for the channel (simple approach: use direct channel lookup).
	// In practice, channelName should be unique enough or the controller passes
	// teamName:channelName format. For now, we look across all teams.
	teams, _, err := o.c4.GetTeamsForUser(ctx, user.Id, "")
	if err != nil {
		return fmt.Errorf("listing teams for user %q: %w", username, err)
	}
	for _, team := range teams {
		channel, _, err := o.c4.GetChannelByName(ctx, channelName, team.Id, "")
		if err != nil {
			continue // channel not in this team
		}
		_, err = o.c4.RemoveUserFromChannel(ctx, channel.Id, user.Id)
		if err != nil {
			return fmt.Errorf("removing user %q from channel %q: %w", username, channelName, err)
		}
		return nil
	}
	return nil // channel not found anywhere — idempotent
}

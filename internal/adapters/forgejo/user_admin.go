// Forgejo administrator flag management.
//
// The flag lives on the user account and is set through
// PATCH /api/v1/admin/users/{username}. Two behaviours of that endpoint,
// verified against Forgejo 15.0.6, shape the code:
//
//   - The PATCH overwrites login_name and source_id with whatever the request
//     carries. It does not reject a request that omits them — it accepts it and
//     silently clears the stored values. The gitea SDK serialises both fields
//     without omitempty, so every call must carry the account's current values
//     back, which is why SetUserAdmin takes the account rather than a name.
//   - The admin flag and a token's scopes are checked independently: a token
//     with read:admin only reaches the admin API when its owner carries the
//     flag as well.
package forgejo

import (
	"context"
	"fmt"

	gitea "code.gitea.io/sdk/gitea"
)

// adminListPageSize is the page size used when counting administrators.
const adminListPageSize = 50

// UserAccount describes the account state of a Forgejo user that matters for
// administrator management.
type UserAccount struct {
	// Username is the account name (the path segment of the admin endpoint).
	Username string
	// LoginName and SourceID belong to the authentication source binding. They
	// are carried along on every edit so an admin flag change does not clear them.
	LoginName string
	SourceID  int64
	// IsAdmin is the current administrator flag.
	IsAdmin bool
}

// GetUser returns the current account state of a Forgejo user.
func (g *GiteaClient) GetUser(_ context.Context, username string) (UserAccount, error) {
	u, _, err := g.inner.GetUserInfo(username)
	if err != nil {
		return UserAccount{}, fmt.Errorf("forgejo: getting user %q: %w", username, err)
	}
	return UserAccount{
		Username:  u.UserName,
		LoginName: u.LoginName,
		SourceID:  u.SourceID,
		IsAdmin:   u.IsAdmin,
	}, nil
}

// SetUserAdmin promotes or demotes a Forgejo user. See the Client interface for
// the contract; the account is passed in full so that login_name and source_id
// survive the edit.
func (g *GiteaClient) SetUserAdmin(_ context.Context, user UserAccount, admin bool) error {
	if user.Username == "" {
		return fmt.Errorf("forgejo: SetUserAdmin needs a username")
	}
	_, err := g.inner.AdminEditUser(user.Username, gitea.EditUserOption{
		LoginName: user.LoginName,
		SourceID:  user.SourceID,
		Admin:     &admin,
	})
	if err != nil {
		return fmt.Errorf("forgejo: setting admin=%t for user %q: %w", admin, user.Username, err)
	}
	return nil
}

// SetUserPassword sets a Forgejo user's password. See the Client interface for
// the contract. must_change_password is sent as false: the password belongs to
// a Secret that something reads, and no person is going to log in to change it.
func (g *GiteaClient) SetUserPassword(_ context.Context, user UserAccount, password string) error {
	if user.Username == "" {
		return fmt.Errorf("forgejo: SetUserPassword needs a username")
	}
	mustChange := false
	_, err := g.inner.AdminEditUser(user.Username, gitea.EditUserOption{
		LoginName:          user.LoginName,
		SourceID:           user.SourceID,
		Password:           password,
		MustChangePassword: &mustChange,
	})
	if err != nil {
		return fmt.Errorf("forgejo: setting the password of user %q: %w", user.Username, err)
	}
	return nil
}

// CountAdmins returns how many Forgejo administrators exist. It backs the guard
// against demoting the last one, which would lock the instance — and the
// controller itself — out of the admin API.
func (g *GiteaClient) CountAdmins(_ context.Context) (int, error) {
	count := 0
	for page := 1; ; page++ {
		users, _, err := g.inner.AdminListUsers(gitea.AdminListUsersOptions{
			ListOptions: gitea.ListOptions{Page: page, PageSize: adminListPageSize},
		})
		if err != nil {
			return 0, fmt.Errorf("forgejo: listing users: %w", err)
		}
		for _, u := range users {
			if u.IsAdmin {
				count++
			}
		}
		if len(users) < adminListPageSize {
			return count, nil
		}
	}
}

// SetUserPolicy applies the declared account policy.
//
// LoginName and SourceID are carried through for the same reason SetUserAdmin
// carries them: they bind the account to its authentication source, and an edit
// that omits them detaches it.
func (g *GiteaClient) SetUserPolicy(_ context.Context, user UserAccount, policy UserPolicy) error {
	if user.Username == "" {
		return fmt.Errorf("forgejo: SetUserPolicy needs a username")
	}
	opt := gitea.EditUserOption{
		LoginName:               user.LoginName,
		SourceID:                user.SourceID,
		Active:                  policy.Active,
		ProhibitLogin:           policy.ProhibitLogin,
		Restricted:              policy.Restricted,
		AllowCreateOrganization: policy.AllowCreateOrganization,
		MaxRepoCreation:         policy.MaxRepoCreation,
	}
	if policy.Visibility != "" {
		v := gitea.VisibleType(policy.Visibility)
		opt.Visibility = &v
	}
	if _, err := g.inner.AdminEditUser(user.Username, opt); err != nil {
		return fmt.Errorf("forgejo: setting policy for user %q: %w", user.Username, err)
	}
	return nil
}

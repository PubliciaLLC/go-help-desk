package server

import (
	"net/http"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// GET /api/v1/admin/post-upgrade
//
// The numbers the post-upgrade wizard cannot get from the settings dump.
//
// old_password_accounts: how many accounts are still on a password hash made
// below the current bcrypt cost and would have to reset their password when
// the grace period ends (#453). Administrators are exempt and not counted.
// Whether email is set up, which decides if those reset links can be mailed,
// is already in /admin/security-warnings.
//
// factor_holders: how many accounts hold an authenticator app or a passkey, by
// role. Information for the settings page, not a warning. All three roles are
// present, zero included.
func (s *Server) handlePostUpgrade(w http.ResponseWriter, r *http.Request) {
	n, err := s.users.AccountsOnOldPasswordHash(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	holders, err := s.users.FactorHoldersByRole(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{
		"old_password_accounts": n,
		"factor_holders": map[string]int{
			string(user.RoleAdmin): holders[user.RoleAdmin],
			string(user.RoleStaff): holders[user.RoleStaff],
			string(user.RoleUser):  holders[user.RoleUser],
		},
	})
}

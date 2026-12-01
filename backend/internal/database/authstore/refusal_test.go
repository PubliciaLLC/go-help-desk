package authstore

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// refusal explains an insert that wrote no row, from the owner as read back
// afterwards. The point of the table is the last two rows: a refusal whose
// cause is gone by the time the owner is read (disabled for the insert, enabled
// again before the read) must not be told as "too many keys" unless the count
// says so.
func TestRefusal_SaysWhyTheInsertWasRefused(t *testing.T) {
	deleted := sql.NullTime{Time: time.Now(), Valid: true}
	cases := []struct {
		name    string
		owner   dbgen.User
		held    int64
		checked user.Role
		want    error
	}{
		{"deleted", dbgen.User{Role: "staff", DeletedAt: deleted}, 0, user.RoleStaff, user.ErrNotFound},
		{"disabled", dbgen.User{Role: "staff", Disabled: true}, 0, user.RoleStaff, user.ErrUserDisabled},
		{"disabled and at the cap: the owner is why", dbgen.User{Role: "staff", Disabled: true}, 25, user.RoleStaff, user.ErrUserDisabled},
		{"a service user", dbgen.User{Role: "staff", ServiceAccount: true}, 0, user.RoleStaff, user.ErrServiceAccount},
		{"a requester", dbgen.User{Role: "user"}, 0, user.RoleStaff, auth.ErrRequesterCannotOwnKey},
		{"another role than the scopes were checked against", dbgen.User{Role: "staff"}, 0, user.RoleAdmin, user.ErrRoleChanged},
		{"at the cap", dbgen.User{Role: "staff"}, auth.MaxKeysPerAccount, user.RoleStaff, auth.ErrTooManyKeys},
		{"over the cap (an account that held more before the cap)", dbgen.User{Role: "admin"}, 31, user.RoleAdmin, auth.ErrTooManyKeys},
		{"nothing explains it any more: the account changed under the request", dbgen.User{Role: "staff"}, 3, user.RoleStaff, user.ErrRoleChanged},
		{"one under the cap is not the cap", dbgen.User{Role: "staff"}, auth.MaxKeysPerAccount - 1, user.RoleStaff, user.ErrRoleChanged},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorIs(t, refusal(tc.owner, tc.held, tc.checked), tc.want)
		})
	}
}

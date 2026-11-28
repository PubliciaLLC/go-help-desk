package auth_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// KeyCeiling is the table user.NewService is given, because package user
// cannot import auth. It must be ScopesForRole, as strings, and nothing else:
// a ceiling that differs from what a key may be issued with would delete keys
// the role may hold (or keep ones it may not) at every role change.
func TestKeyCeiling_IsScopesForRoleAsStrings(t *testing.T) {
	var ceiling user.KeyCeiling = auth.KeyCeiling // assignable: the type the service takes
	for _, role := range []user.Role{user.RoleAdmin, user.RoleStaff, user.RoleUser, user.Role("nonsense")} {
		t.Run(string(role), func(t *testing.T) {
			want := []string{}
			for _, s := range auth.ScopesForRole(string(role)) {
				want = append(want, s.String())
			}
			require.Equal(t, want, ceiling(role))
		})
	}
	require.Empty(t, auth.KeyCeiling(user.RoleUser), "a requester may hold no key, so nothing survives")
	require.NotEmpty(t, auth.KeyCeiling(user.RoleStaff))
	require.Contains(t, auth.KeyCeiling(user.RoleStaff), "tickets:read")
	require.NotContains(t, auth.KeyCeiling(user.RoleStaff), "settings:write")
}

func TestErrTooManyKeys_IsItsOwnError(t *testing.T) {
	require.Error(t, auth.ErrTooManyKeys)
	require.NotErrorIs(t, auth.ErrTooManyKeys, auth.ErrNotFound)
	require.Contains(t, auth.ErrTooManyKeys.Error(), "25")
}

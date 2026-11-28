package auth_test

import (
	"errors"
	"fmt"
	"strconv"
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

// The three refusals of a key insert are told apart by errors.Is however they
// are wrapped (the store wraps them with the owner's id), and none of them is
// mistaken for another or for "not found", which the handlers answer as 404.
// The cap's message names the cap the code enforces.
func TestKeyInsertRefusals_AreToldApartThroughWrapping(t *testing.T) {
	refusals := []error{auth.ErrTooManyKeys, auth.ErrRequesterCannotOwnKey, user.ErrUserDisabled, user.ErrRoleChanged}
	for i, a := range refusals {
		wrapped := fmt.Errorf("creating API key for x: %w", a)
		for j, b := range refusals {
			require.Equal(t, i == j, errors.Is(wrapped, b), "%v vs %v", a, b)
		}
		require.NotErrorIs(t, wrapped, auth.ErrNotFound)
		require.NotErrorIs(t, wrapped, user.ErrNotFound)
	}
	require.Contains(t, auth.ErrTooManyKeys.Error(), strconv.Itoa(auth.MaxKeysPerAccount))
}

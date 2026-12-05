package user_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// testCeiling stands in for auth.KeyCeiling, which this package's tests could
// import (they are an external test package) but should not need: what is under
// test is that the service hands the ceiling of the NEW role to the store, not
// what the table says. The three rows differ so a wrong role is visible.
func testCeiling(role user.Role) []string {
	switch role {
	case user.RoleAdmin:
		return []string{"tickets:read", "tickets:write", "settings:write"}
	case user.RoleStaff:
		return []string{"tickets:read", "tickets:write"}
	}
	return nil
}

// C-03 / F5: a service built with no ceiling is a wiring mistake, and the
// alternative to refusing it is a service that revokes every key at every role
// change. It fails where the wiring is, which every test meets at once.
func TestNewService_RefusesNilCeiling(t *testing.T) {
	require.PanicsWithValue(t, "user.NewService: a key ceiling is required", func() {
		user.NewService(newFakeUserStore(), nil)
	})
	require.NotPanics(t, func() { user.NewService(newFakeUserStore(), testCeiling) })
}

func TestSetRole_HandsTheStoreTheCeilingOfTheNewRole(t *testing.T) {
	cases := []struct {
		name       string
		from, to   user.Role
		wantKeep   []string
		wantRevoke int64
	}{
		{"admin to staff keeps what staff may hold", user.RoleAdmin, user.RoleStaff, []string{"tickets:read", "tickets:write"}, 2},
		{"staff to admin", user.RoleStaff, user.RoleAdmin, []string{"tickets:read", "tickets:write", "settings:write"}, 0},
		{"staff to user keeps nothing", user.RoleStaff, user.RoleUser, []string{}, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeUserStore()
			other := user.User{ID: uuid.New(), Email: "other@example.com", Role: user.RoleAdmin}
			store.seed(other) // so the one being demoted is never the last administrator
			target := user.User{ID: uuid.New(), Email: "t@example.com", Role: tc.from}
			store.seed(target)
			store.keysRevoked = tc.wantRevoke

			require.NoError(t, user.NewService(store, testCeiling).SetRole(context.Background(), target.ID, tc.to, nil))
			require.Equal(t, [][]string{tc.wantKeep}, store.keepScopes)
		})
	}
}

// An unknown role is refused before the store is asked, so nothing is deleted
// on the strength of a ceiling for a role that does not exist.
func TestSetRole_InvalidRoleTouchesNothing(t *testing.T) {
	store := newFakeUserStore()
	target := user.User{ID: uuid.New(), Email: "t@example.com", Role: user.RoleStaff}
	store.seed(target)
	err := user.NewService(store, testCeiling).SetRole(context.Background(), target.ID, user.Role("root"), nil)
	require.ErrorIs(t, err, user.ErrValidation)
	require.Empty(t, store.keepScopes)
}

// TestSetRole_LastAdminRefusalRevokesNothing: the statement reports no row and
// the service says why. (That the statement deletes nothing and writes no entry
// on a refusal is pinned against Postgres in userstore.)
func TestSetRole_LastAdminRefusalRevokesNothing(t *testing.T) {
	store := newFakeUserStore()
	sole := user.User{ID: uuid.New(), Email: "sole@example.com", Role: user.RoleAdmin}
	store.seed(sole)
	store.keysRevoked = 4

	svc := user.NewService(store, testCeiling)
	require.ErrorIs(t, svc.SetRole(context.Background(), sole.ID, user.RoleStaff, nil), user.ErrLastAdmin)
	require.ErrorIs(t, svc.Disable(context.Background(), sole.ID, nil), user.ErrLastAdmin)
	require.ErrorIs(t, svc.SoftDelete(context.Background(), sole.ID, nil), user.ErrLastAdmin)
}

// The revocation entry is the store's, written in the transaction that deletes
// the keys (userstore.TestKeyRevocation_AuditIsInTheSameTransaction pins that
// against Postgres). What the service owes it is who asked: the actor goes to
// the store on all three paths, and a service built with no audit store writes
// no entry of its own.
func TestKeyRevocation_TheServiceHandsTheStoreTheActor(t *testing.T) {
	actor := uuid.New()
	cases := []struct {
		name string
		act  func(*user.Service, uuid.UUID, *uuid.UUID) error
	}{
		{"role change", func(s *user.Service, id uuid.UUID, a *uuid.UUID) error {
			return s.SetRole(context.Background(), id, user.RoleUser, a)
		}},
		{"disable", func(s *user.Service, id uuid.UUID, a *uuid.UUID) error {
			return s.Disable(context.Background(), id, a)
		}},
		{"delete", func(s *user.Service, id uuid.UUID, a *uuid.UUID) error {
			return s.SoftDelete(context.Background(), id, a)
		}},
	}
	for _, tc := range cases {
		for _, given := range []*uuid.UUID{&actor, nil} {
			name := tc.name + ", no actor"
			if given != nil {
				name = tc.name + ", an actor"
			}
			t.Run(name, func(t *testing.T) {
				store := newFakeUserStore()
				target := user.User{ID: uuid.New(), Email: "t@example.com", Role: user.RoleStaff}
				store.seed(target)
				au := &fakeAuditStore{}
				svc := user.NewService(store, testCeiling, user.WithAuditStore(au))

				require.NoError(t, tc.act(svc, target.ID, given))
				require.Equal(t, []*uuid.UUID{given}, store.actors)
				require.Empty(t, au.entries, "the entry is the store's, in its transaction; the service writes none")
			})
		}
	}
}

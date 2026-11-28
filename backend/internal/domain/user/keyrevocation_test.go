package user_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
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

// TestSetRole_LastAdminRefusalRevokesNothing: the statement reports no row, the
// service says why, and writes no entry for keys that were not touched. (That
// the statement deletes nothing on a refusal is pinned against Postgres in
// userstore.)
func TestSetRole_LastAdminRefusalRevokesNothing(t *testing.T) {
	store := newFakeUserStore()
	sole := user.User{ID: uuid.New(), Email: "sole@example.com", Role: user.RoleAdmin}
	store.seed(sole)
	store.keysRevoked = 4
	au := &fakeAuditStore{}

	svc := user.NewService(store, testCeiling, user.WithAuditStore(au))
	require.ErrorIs(t, svc.SetRole(context.Background(), sole.ID, user.RoleStaff, nil), user.ErrLastAdmin)
	require.ErrorIs(t, svc.Disable(context.Background(), sole.ID, nil), user.ErrLastAdmin)
	require.ErrorIs(t, svc.SoftDelete(context.Background(), sole.ID, nil), user.ErrLastAdmin)
	require.Empty(t, au.entries, "a refusal deleted nothing, so there is nothing to record")
}

// TestKeyRevocation_IsAudited: one api_keys_revoked entry on the account, with
// the count and why, who did it, and only when something went.
func TestKeyRevocation_IsAudited(t *testing.T) {
	actor := uuid.New()
	cases := []struct {
		name   string
		act    func(*user.Service, uuid.UUID, *uuid.UUID) error
		reason string
	}{
		{"role change", func(s *user.Service, id uuid.UUID, a *uuid.UUID) error {
			return s.SetRole(context.Background(), id, user.RoleUser, a)
		}, "role_change"},
		{"disable", func(s *user.Service, id uuid.UUID, a *uuid.UUID) error {
			return s.Disable(context.Background(), id, a)
		}, "disabled"},
		{"delete", func(s *user.Service, id uuid.UUID, a *uuid.UUID) error {
			return s.SoftDelete(context.Background(), id, a)
		}, "deleted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeUserStore()
			target := user.User{ID: uuid.New(), Email: "t@example.com", Role: user.RoleStaff}
			store.seed(target)
			store.keysRevoked = 3
			au := &fakeAuditStore{}
			svc := user.NewService(store, testCeiling, user.WithAuditStore(au))

			require.NoError(t, tc.act(svc, target.ID, &actor))
			require.Len(t, au.entries, 1)
			e := au.entries[0]
			require.Equal(t, "user", e.EntityType)
			require.Equal(t, target.ID, e.EntityID, "the entry is on the account whose keys went")
			require.Equal(t, "api_keys_revoked", e.Action)
			require.Equal(t, &actor, e.ActorID)
			require.Equal(t, map[string]any{"keys_revoked": int64(3), "key_revocation_reason": tc.reason}, e.After)

			// And the allow-list shows exactly those two.
			_, shown := audit.Redact(nil, e.After)
			require.Equal(t, e.After, shown, "audit.Redact must show both keys of an api_keys_revoked entry")
		})
	}

	t.Run("no actor is allowed (a script or the scheduler)", func(t *testing.T) {
		store := newFakeUserStore()
		target := user.User{ID: uuid.New(), Email: "t@example.com", Role: user.RoleStaff}
		store.seed(target)
		store.keysRevoked = 1
		au := &fakeAuditStore{}
		require.NoError(t, user.NewService(store, testCeiling, user.WithAuditStore(au)).Disable(context.Background(), target.ID, nil))
		require.Len(t, au.entries, 1)
		require.Nil(t, au.entries[0].ActorID)
	})

	t.Run("nothing revoked, nothing written", func(t *testing.T) {
		store := newFakeUserStore()
		target := user.User{ID: uuid.New(), Email: "t@example.com", Role: user.RoleStaff}
		store.seed(target)
		store.keysRevoked = 0
		store.seed(user.User{ID: uuid.New(), Email: "other-admin@example.com", Role: user.RoleAdmin})
		au := &fakeAuditStore{}
		svc := user.NewService(store, testCeiling, user.WithAuditStore(au))
		require.NoError(t, svc.SetRole(context.Background(), target.ID, user.RoleAdmin, &actor))
		require.NoError(t, svc.Disable(context.Background(), target.ID, &actor))
		require.Empty(t, au.entries)
	})

	t.Run("a failing audit store does not undo the revocation", func(t *testing.T) {
		store := newFakeUserStore()
		target := user.User{ID: uuid.New(), Email: "t@example.com", Role: user.RoleStaff}
		store.seed(target)
		store.keysRevoked = 2
		au := &fakeAuditStore{err: context.DeadlineExceeded}
		require.NoError(t, user.NewService(store, testCeiling, user.WithAuditStore(au)).Disable(context.Background(), target.ID, &actor))
	})

	t.Run("a hung-up request still leaves the entry", func(t *testing.T) {
		store := newFakeUserStore()
		target := user.User{ID: uuid.New(), Email: "t@example.com", Role: user.RoleStaff}
		store.seed(target)
		store.keysRevoked = 2
		au := &ctxCheckingAudit{}
		ctx, cancel := context.WithCancel(context.Background())
		svc := user.NewService(&cancelOnDisable{fakeUserStore: store, cancel: cancel}, testCeiling, user.WithAuditStore(au))
		require.NoError(t, svc.Disable(ctx, target.ID, &actor))
		require.Len(t, au.entries, 1)
		require.NoError(t, au.ctxErr, "the entry is written on a context the request cannot cancel")
	})
}

// ctxCheckingAudit records the context error each Create saw.
type ctxCheckingAudit struct {
	fakeAuditStore
	ctxErr error
}

func (a *ctxCheckingAudit) Create(ctx context.Context, e audit.Entry) error {
	a.ctxErr = ctx.Err()
	return a.fakeAuditStore.Create(ctx, e)
}

// cancelOnDisable cancels the request's context as the statement commits, the
// moment a client hanging up could suppress the entry.
type cancelOnDisable struct {
	*fakeUserStore
	cancel context.CancelFunc
}

func (c *cancelOnDisable) DisableUnlessLastAdmin(ctx context.Context, id uuid.UUID) (bool, int64, error) {
	applied, n, err := c.fakeUserStore.DisableUnlessLastAdmin(ctx, id)
	c.cancel()
	return applied, n, err
}

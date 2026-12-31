package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The only administrator cannot be disabled, demoted or deleted.
//
// All three answered success and the next request answered 401. Setup does
// not reopen — that is deliberate, and it is exactly what makes this
// unrecoverable: the instance is left with no administrator and no way to
// make one, short of editing the database by hand.
//
// One request, by somebody who is allowed to make it, and the help desk can
// no longer be administered.
func TestLastAdministrator_CannotBeRemoved(t *testing.T) {
	cases := []struct {
		name   string
		method string
		body   any
	}{
		{"disabled", http.MethodPatch, map[string]any{"disabled": true}},
		{"demoted", http.MethodPatch, map[string]any{"role": "staff"}},
		{"deleted", http.MethodDelete, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newSoleAdminHarness(t, true)
			defer cleanup()
			requireSoleAdministrator(t, h)

			// A signed-in session, not the API key: acting on an
			// administrator is deliberately refused to machine credentials.
			admin := loggedInAdmin(t, h)
			res, body := admin.send(t, tc.method, "/api/v1/admin/users/"+h.adminID.String(), tc.body)
			require.Equal(t, http.StatusBadRequest, res.StatusCode,
				"the only administrator was %s, so nobody can administer this instance now: %s",
				tc.name, body)
		})
	}
}

// And with a second administrator there, the first can be removed. Without
// this the guard could be "never allow it", which is a different bug.
func TestAdministrator_CanBeRemovedWhenAnotherRemains(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	_, err := h.userSvc.Create(ctx, user.CreateUserInput{
		Email: "second-admin@test.local", DisplayName: "Second Admin",
		Role: user.RoleAdmin, Password: "a-real-passphrase",
	})
	require.NoError(t, err)

	admin := loggedInAdmin(t, h)
	res, body := admin.send(t, http.MethodPatch, "/api/v1/admin/users/"+h.adminID.String(),
		map[string]any{"role": "staff"})
	require.Equal(t, http.StatusOK, res.StatusCode,
		"an administrator with a colleague should still be demotable: %s", body)
}

// loggedInAdmin is a signed-in session for the seeded administrator.
//
// Acting on an administrator is refused to machine credentials, so the API
// key the rest of the suite uses cannot reach these routes at all.
func loggedInAdmin(t *testing.T, h *harness) *session {
	t.Helper()
	s := &session{h: h}
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": "admin@test.local", "password": "password"})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	return s
}

// requireSoleAdministrator is a precondition of the tests that run on
// newSoleAdminHarness, a database of their own. It fails when seeding has left
// another staff or administrator account behind: the test would then be about
// an instance other than the one it set up, and a skip would hide that.
func requireSoleAdministrator(t *testing.T, h *harness) {
	t.Helper()
	staff, err := h.userSvc.ListStaffNames(context.Background())
	require.NoError(t, err)

	others := 0
	for _, s := range staff {
		if s.ID != h.adminID && s.ID != h.staffID && s.ID != h.userID {
			others++
		}
	}
	if others > 0 {
		t.Fatalf("the harness's own database holds %d account(s) it did not seed, so the "+
			"seeded administrator is not the last one", others)
	}
}

// A second administrator nobody can sign in as does not make the first one
// removable: the refusal comes before anything is written, and giving that
// administrator a password lifts it.
func TestLastAdministrator_ASecondOneWhoCannotSignInDoesNotCount(t *testing.T) {
	for _, tc := range []struct {
		name   string
		method string
		body   any
	}{
		{"disabled", http.MethodPatch, map[string]any{"disabled": true, "display_name": "Renamed"}},
		{"demoted", http.MethodPatch, map[string]any{"role": "staff", "display_name": "Renamed"}},
		{"deleted", http.MethodDelete, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newSoleAdminHarness(t, true)
			defer cleanup()
			ctx := context.Background()
			requireSoleAdministrator(t, h)
			second, err := h.userSvc.Create(ctx, user.CreateUserInput{
				Email: "second-admin@test.local", DisplayName: "Second Admin", Role: user.RoleAdmin,
			})
			require.NoError(t, err)
			admin := loggedInAdmin(t, h)
			path := "/api/v1/admin/users/" + h.adminID.String()

			res, body := admin.send(t, tc.method, path, tc.body)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Contains(t, string(body), "no other administrator can sign in")
			after, err := h.userSvc.GetByIDAdmin(ctx, h.adminID)
			require.NoError(t, err)
			require.Equal(t, user.RoleAdmin, after.Role)
			require.False(t, after.Disabled)
			require.Nil(t, after.DeletedAt)
			require.NotEqual(t, "Renamed", after.DisplayName, "a refused save changed the name")

			require.NoError(t, h.userSvc.AdminSetPassword(ctx, second.ID, "a-real-passphrase", nil))
			res, body = admin.send(t, tc.method, path, tc.body)
			require.Less(t, res.StatusCode, 300, "another administrator can sign in now: %s", body)
		})
	}
}

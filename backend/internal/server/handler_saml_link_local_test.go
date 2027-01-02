package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Under Require SAML a local staff member's password is refused, and their
// first SAML sign-in used to be refused as well (email_taken): they were
// locked out. It now links their account. An administrator is never linked,
// and keeps the password.

func TestSAMLSignIn_RequireSAML_LocalStaffIsLinkedAtFirstSignIn(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := samlIdPFor(t, h)
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySAMLEnabled, true))
	staff, err := h.userSvc.Create(ctx, user.CreateUserInput{
		Email: "staff-link@test.local", DisplayName: "Staff Link", Role: user.RoleStaff, Password: "password",
	})
	require.NoError(t, err)
	s := &session{h: h}
	login := func() int {
		res, _ := s.send(t, http.MethodPost, "/api/v1/auth/local/login",
			map[string]any{"email": "staff-link@test.local", "password": "password"})
		return res.StatusCode
	}

	require.Equal(t, http.StatusUnauthorized, login(), "Require SAML refuses the password")

	res := samlComplete(t, h, idp, "staff-link@test.local", nil)
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/", res.Header.Get("Location"))
	cookies := appCookies(res)
	require.Equal(t, staff.ID, sessionFrom(t, h, cookies).UserID, "signed in as the account that was already there")
	require.Equal(t, http.StatusOK, meStatus(t, h, cookies))

	require.Equal(t, http.StatusUnauthorized, login(), "Require SAML still refuses the password")
	got, err := h.userSvc.GetByEmail(ctx, "staff-link@test.local")
	require.NoError(t, err)
	require.Equal(t, staff.ID, got.ID)
	require.NotEmpty(t, got.SAMLSubject)
	var n int
	require.NoError(t, h.tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE lower(email) = $1`, "staff-link@test.local").Scan(&n))
	require.Equal(t, 1, n, "exactly one account holds the address")
}

// A local account that cannot be linked is refused with the reason that fits
// it, and nothing is written.
func TestSAMLSignIn_LocalAccountsThatCannotBeLinkedAreRefusedByReason(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, h *harness, u user.User)
		want  string
	}{
		{"disabled", func(t *testing.T, h *harness, u user.User) {
			require.NoError(t, h.userSvc.Disable(context.Background(), u.ID, nil))
		}, "/login?error=account_disabled"},
		{"domain not allowed", func(t *testing.T, h *harness, u user.User) {
			require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyAllowedEmailDomains, []byte(`["elsewhere.example"]`)))
		}, "/login?error=domain_not_allowed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			idp := samlIdPFor(t, h)
			staff, err := h.userSvc.Create(ctx, user.CreateUserInput{
				Email: "staff-nolink@test.local", DisplayName: "Staff", Role: user.RoleStaff, Password: "password",
			})
			require.NoError(t, err)
			tc.setup(t, h, staff)

			res := samlComplete(t, h, idp, "staff-nolink@test.local", nil)
			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			require.Equal(t, tc.want, res.Header.Get("Location"))
			require.Empty(t, appCookies(res))

			got, err := h.userSvc.GetByIDAdmin(ctx, staff.ID)
			require.NoError(t, err)
			require.Empty(t, got.SAMLSubject, "nothing is written")
		})
	}
}

func TestSAMLSignIn_RequireSAML_AdministratorIsNotLinkedAndKeepsPassword(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := samlIdPFor(t, h)
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySAMLEnabled, true))

	res := samlComplete(t, h, idp, "admin@test.local", nil)
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/login?error=account_link_refused", res.Header.Get("Location"))
	require.Empty(t, appCookies(res))

	got, err := h.userSvc.GetByEmail(ctx, "admin@test.local")
	require.NoError(t, err)
	require.Empty(t, got.SAMLSubject, "an administrator is never linked")

	s := &session{h: h}
	lres, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": "admin@test.local", "password": "password"})
	require.Equal(t, http.StatusOK, lres.StatusCode, "the administrator keeps the password: %s", body)
}

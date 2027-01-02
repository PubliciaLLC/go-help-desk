package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Email addresses ignore case (owner ruling, 2026-12; migration 000090): every
// door that takes an address answers for Boss@Example.com as it does for
// boss@example.com. The store-level table is TestUserEmailDoors_*; these are the
// HTTP contract of the doors that sit on top of it. Filing on someone's behalf
// by address is pinned in handler_create_on_behalf_test.go and the MCP door in
// mcp_reporter_email_test.go; forgot password in
// TestForgotPassword_MatchesTheAddressInAnyCase.

func TestEmailCase_PasswordSignInInAnyCapitals(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	for _, typed := range []string{"STAFF@TEST.LOCAL", "  Staff@Test.Local "} {
		res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login",
			map[string]any{"email": typed, "password": "password"})
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode, typed)
	}
}

// A signup for an address in other capitals than a live account holds is the
// same as one for the address itself: it makes no account and mails nothing.
func TestEmailCase_SignupForAnExistingAddressInOtherCapitalsMailsNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySelfSignupEnabled, true))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyOpenRegistrationEnabled, true))

	for _, typed := range []string{"staff@test.local", "Staff@Test.LOCAL"} {
		res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/signup", map[string]any{"email": typed})
		res.Body.Close()
		require.Equal(t, http.StatusAccepted, res.StatusCode, "the answer does not say whether the address has an account")
	}
	require.Empty(t, h.verifyMail.tokens, "nothing was mailed")
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM users WHERE lower(email) = 'staff@test.local'`).Scan(&n))
	require.Equal(t, 1, n, "no second account")
}

func TestEmailCase_AdminCreateInOtherCapitalsIsEmailTaken(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email": "STAFF@Test.Local", "display_name": "Twin", "role": "user", "password": "a-real-passphrase",
	})
	body, _ := readAllBody(res)
	res.Body.Close()
	require.Equal(t, http.StatusConflict, res.StatusCode, body)
	require.Contains(t, body, "email_taken")
}

func TestEmailCase_AdminRenameOntoAnotherAccountsAddressInOtherCapitalsIsEmailTaken(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	other, err := h.userSvc.Create(ctx, userInput("someone@test.local", "Someone"))
	require.NoError(t, err)

	res := h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/users/"+other.ID.String(),
		map[string]any{"email": "STAFF@test.local"})
	body, _ := readAllBody(res)
	res.Body.Close()
	require.Equal(t, http.StatusConflict, res.StatusCode, body)
	require.Contains(t, body, "email_taken")
}

// Renaming an account to its own address in other capitals is no change.
func TestEmailCase_AdminRenameToOwnAddressInOtherCapitalsIsOK(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/users/"+h.staffID.String(),
		map[string]any{"email": "STAFF@test.local", "display_name": "Renamed"})
	body, _ := readAllBody(res)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, body)
	u, err := h.userSvc.GetByID(context.Background(), h.staffID)
	require.NoError(t, err)
	require.Equal(t, "staff@test.local", u.Email)
	require.Equal(t, "Renamed", u.DisplayName)
}

// A copy typed in other capitals is the account that holds the address, not an
// email-only row beside it.
func TestEmailCase_CopyAddInOtherCapitalsLinksTheAccount(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)
	staffUser, err := h.userSvc.GetByID(context.Background(), h.staffID)
	require.NoError(t, err)

	res, b := staff.send(t, http.MethodPost, ccsPathOf(tk.ID), map[string]any{"emails": []string{strings.ToUpper(staffUser.Email)}})
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var v map[string]any
	require.NoError(t, json.Unmarshal(b, &v))
	rows := ccRowList(t, v)
	require.Len(t, rows, 1)
	require.Equal(t, staffUser.Email, rows[0]["email"])
	_, linked := rows[0]["account"].(map[string]any)
	require.True(t, linked, "the row is the account, not an email-only copy: %v", rows[0])
}

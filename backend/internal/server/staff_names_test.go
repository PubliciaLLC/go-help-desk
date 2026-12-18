package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

type staffName struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Assignable  bool      `json:"assignable"`
}

func (h *harness) staffNames(t *testing.T, do func(path string) *http.Response) map[uuid.UUID]staffName {
	t.Helper()
	res := do("/api/v1/staff")
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", b)
	var list []staffName
	require.NoError(t, json.Unmarshal(b, &list))
	out := map[uuid.UUID]staffName{}
	for _, s := range list {
		out[s.ID] = s
	}
	return out
}

// GET /staff names the people work can be given to and the people it already
// has been: staff and administrators (disabled ones too, so a suspended
// colleague keeps their name), and anyone who currently holds a ticket, such as a
// former colleague now in the user role. It does not name a requester, which it
// did for every tickets:read credential until 1.3.0 (a directory #290 had taken
// away from keys), and not a service account.
func TestStaffList_NamesNoRequesterUnlessAssignee(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	mk := func(email, name string, role user.Role) user.User {
		u, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: email, DisplayName: name, Role: role, Password: "a-real-passphrase"})
		require.NoError(t, err)
		return u
	}
	suspended := mk("suspended@test.local", "Suspended Colleague", user.RoleStaff)
	err := h.userSvc.Disable(ctx, suspended.ID, &h.adminID)
	require.NoError(t, err)
	former := mk("former@test.local", "Former Colleague", user.RoleUser)
	bystander := mk("bystander@test.local", "A Requester", user.RoleUser)
	reporter := mk("reporter2@test.local", "Reports Things", user.RoleUser)
	svc := h.newServiceClient(t, "Nagios", "tickets:read")

	// The former colleague holds a ticket; the other requester only reported one.
	held := newStaffTicket(t, h)
	_, err = h.tx.ExecContext(ctx, `UPDATE tickets SET assignee_user_id = $1 WHERE id = $2`, former.ID, held.ID)
	require.NoError(t, err)
	_, err = h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Mine", Description: "x", CategoryID: h.catID, ReporterUserID: &reporter.ID})
	require.NoError(t, err)

	for _, who := range []struct {
		name string
		do   func(path string) *http.Response
	}{
		{"staff session", func(p string) *http.Response { return h.doSession(t, h.session(t, asStaff), http.MethodGet, p, nil) }},
		{"admin session", func(p string) *http.Response { return h.doSession(t, h.session(t, asAdmin), http.MethodGet, p, nil) }},
		{"staff key", func(p string) *http.Response { return h.do(t, http.MethodGet, p, nil) }},
	} {
		t.Run(who.name, func(t *testing.T) {
			got := h.staffNames(t, who.do)
			require.Contains(t, got, h.staffID)
			require.Contains(t, got, h.adminID)
			require.True(t, got[h.staffID].Assignable)

			require.Contains(t, got, suspended.ID, "a disabled colleague keeps their name")
			require.False(t, got[suspended.ID].Assignable)

			require.Contains(t, got, former.ID, "somebody who holds a ticket is named, so the ticket's assignee resolves")
			require.Equal(t, "Former Colleague", got[former.ID].DisplayName)
			require.False(t, got[former.ID].Assignable, "a user-role account cannot be given more work")

			require.NotContains(t, got, h.userID, "a requester is not a name in the staff directory")
			require.NotContains(t, got, bystander.ID)
			require.NotContains(t, got, reporter.ID, "filing a ticket is not holding one")
			require.NotContains(t, got, svc.UserID, "a service account is not a colleague")
		})
	}
}

// DE-3, pinned as decided: a key that cannot search for requesters still filters
// by reporter_id, because it can only name an account from a ticket it can
// already see, now that /staff lists no requesters. The id comes from the ticket;
// the name comes from the ticket's own requester. Nothing about the filter
// needed the directory.
func TestReporterIDFilter_KeyNeedsNoRequesterSearch(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.allowStaffKeys(t)
	tk := newStaffTicket(t, h) // reported by h.userID
	key := h.mintMine(t, h.session(t, asStaff), "tickets:read")

	names := h.staffNames(t, func(p string) *http.Response {
		return withKey(t, h, key.Token, http.MethodGet, p, nil)
	})
	require.NotContains(t, names, h.userID, "the key cannot read the requester's name from the directory")

	res := withKey(t, h, key.Token, http.MethodGet, "/api/v1/tickets?requester=Reporting", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "nor search for it: %s", readAll(t, res))

	got := readList(t, withKey(t, h, key.Token, http.MethodGet, "/api/v1/tickets?reporter_id="+h.userID.String(), nil))
	require.Equal(t, http.StatusOK, got.status, "body: %s", got.raw)
	require.Contains(t, got.subjects(), tk.Subject)
}

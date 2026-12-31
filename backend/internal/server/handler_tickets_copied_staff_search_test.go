package server_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// A staff member copied on a ticket outside their scope opens it, and reads its
// internal notes when staff added them, but no list or search returns it: the
// staff scope has no arm for a copy. An internal note is found and excerpted
// only for somebody who may read it, so a demotion ends that at once.
func TestListTickets_CopiedStaffOutOfScope(t *testing.T) {
	testutil.EnsureReplySearchReady(t)

	for _, tc := range []struct {
		name       string
		staffGrant bool
	}{{"added by staff: may read the notes", true}, {"added by the requester: may not", false}} {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()

			tk := ticketFor(t, h, "The "+restWordSubject+" laptop", h.userID)
			for i, r := range []struct {
				body     string
				internal bool
			}{{"public " + mcpWordPublic, false}, {"decoy " + restWordSubject + " " + mcpWordInternal, true}} {
				require.NoError(t, h.ticketStore.CreateReply(ctx, ticket.Reply{
					ID: uuid.New(), TicketID: tk.ID, AuthorID: &h.adminID, Body: r.body, BodyFormat: ticket.TextFormatPlain,
					Internal: r.internal, NotifyCustomer: !r.internal, CreatedAt: time.Now().UTC().Add(time.Duration(i) * time.Second),
				}))
			}
			staff := func(t *testing.T, method, path string, body any) *http.Response {
				return h.doSession(t, h.session(t, asStaff), method, path, body)
			}
			words := []string{mcpWordInternal, mcpWordPublic, restWordSubject}

			// Control: with scope enforcement off the same searches find it.
			for _, q := range words {
				got, _ := restSearch(t, h, staff, q, nil)
				require.Contains(t, restIDs(got), tk.ID, "control: %s", q)
			}

			enableScope(t, h)
			require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
			setGuestPosition(t, h, posCopyOnly)
			addedBy := "requester"
			if tc.staffGrant {
				addedBy = "staff"
			}
			_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{
				ID: uuid.New(), TicketID: tk.ID, Email: "copied-staff@example.test",
				UserID:  uuid.NullUUID{UUID: h.staffID, Valid: true},
				AddedBy: addedBy, CanReply: true, StaffGrant: tc.staffGrant,
			})
			require.NoError(t, err)

			// It opens, and the notes follow the copy's tier.
			replies := func(cookie string) string {
				res := h.doSession(t, cookie, http.MethodGet, "/api/v1/tickets/"+tk.ID.String()+"/replies", nil)
				body := readBody(t, res)
				require.Equal(t, http.StatusOK, res.StatusCode, body)
				require.Contains(t, body, mcpWordPublic)
				return body
			}
			for _, id := range []string{tk.ID.String(), string(tk.TrackingNumber)} {
				res := staff(t, http.MethodGet, "/api/v1/tickets/"+id, nil)
				require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))
			}
			if tc.staffGrant {
				require.Contains(t, replies(h.session(t, asStaff)), mcpWordInternal)
			} else {
				require.NotContains(t, replies(h.session(t, asStaff)), mcpWordInternal)
			}

			// No list holds it, whichever text matches: the note, a public reply or
			// the subject. So no excerpt of it is sent either.
			for _, as := range []func(*testing.T, string, string, any) *http.Response{staff, h.do} {
				for _, q := range words {
					got, body := restSearch(t, h, as, q, nil)
					require.NotContains(t, restIDs(got), tk.ID, "search %s", q)
					require.NotContains(t, body, "decoy")
				}
				res := as(t, http.MethodGet, "/api/v1/tickets?scope=visible", nil)
				body := readBody(t, res)
				require.Equal(t, http.StatusOK, res.StatusCode, body)
				require.NotContains(t, body, tk.ID.String(), "the plain list")
			}

			// Demoted, the person is an ordinary copy: Copied to me lists the ticket,
			// and the note neither finds it nor is excerpted, nor is read.
			require.NoError(t, h.userSvc.SetRole(ctx, h.staffID, user.RoleUser, &h.adminID))
			former, err := h.userSvc.GetByID(ctx, h.staffID)
			require.NoError(t, err)
			cookie := h.sessionOf(t, former)
			demoted := func(t *testing.T, method, path string, body any) *http.Response {
				return h.doSession(t, cookie, method, path, body)
			}
			copied := url.Values{"relation": {"cc"}}
			require.NotContains(t, replies(cookie), mcpWordInternal, "a demotion ends the notes")

			got, _ := restSearch(t, h, demoted, mcpWordInternal, copied)
			require.Empty(t, got, "found through a note they may not read")

			got, _ = restSearch(t, h, demoted, mcpWordPublic, copied)
			require.Contains(t, restIDs(got), tk.ID)
			require.NotNil(t, restIDs(got)[tk.ID].ReplyMatch)
			require.False(t, restIDs(got)[tk.ID].ReplyMatch.Internal)

			got, body := restSearch(t, h, demoted, restWordSubject, copied)
			require.Contains(t, restIDs(got), tk.ID, "found by its subject")
			require.Nil(t, restIDs(got)[tk.ID].ReplyMatch, "its only matching reply is a note")
			require.NotContains(t, body, "decoy")
		})
	}
}

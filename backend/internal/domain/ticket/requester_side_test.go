package ticket_test

import (
	"context"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The requester side is a fact about the actor and the ticket, read from one
// method (P2). A copy recipient, whatever role the account holds, is on the
// requester side; staff who filed a ticket are the requester for FromRequester
// but not for the side that stops SLA or reopens.

// copyActor is a copy recipient as the ticket service sees it: a user-role
// actor carrying the copy row it reaches the ticket by.
func copyActor(account uuid.UUID, row uuid.UUID, tier ticket.CCTier) ticket.Actor {
	id := account
	r := row
	return ticket.Actor{UserID: &id, Role: user.RoleUser, CCID: &r, CCTier: tier}
}

func TestRequesterSide_EverySiteReadsTheActorNotTheRole(t *testing.T) {
	reporter := uuid.New()
	account := uuid.New()
	row := uuid.New()
	tk := ticket.Ticket{ReporterUserID: &reporter}

	cases := []struct {
		name  string
		actor ticket.Actor
		want  bool
	}{
		{"the reporter, signed in as a user", ticket.Actor{UserID: &reporter, Role: user.RoleUser}, true},
		{"a guest, with no account", ticket.Actor{Role: user.RoleUser}, true},
		{"a user-role copy", copyActor(account, row, ticket.CCReply), true},
		{"a staff member in the copy persona", copyActor(account, row, ticket.CCReplyNotes), true},
		{"a copy whose role is staff", ticket.Actor{UserID: &account, Role: user.RoleStaff, CCID: &row, CCTier: ticket.CCReplyNotes}, true},
		{"a staff member who filed it", ticket.Actor{UserID: &reporter, Role: user.RoleStaff}, false},
		{"a staff member on someone else's ticket", ticket.Actor{UserID: &account, Role: user.RoleStaff}, false},
		{"an administrator", ticket.Actor{UserID: &account, Role: user.RoleAdmin}, false},
		{"a user who is neither the reporter nor a copy", ticket.Actor{UserID: &account, Role: user.RoleUser}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.actor.RequesterSide(tk))
		})
	}
}

// Every site that decided the side by role now reads the actor. Each row drives
// AddReply with one kind of actor and reads what the write did: the first
// response for SLA, and FromRequester on the event.
func TestRequesterSide_ReplySitesFollowTheActor(t *testing.T) {
	account := uuid.New()
	row := uuid.New()
	cases := []struct {
		name          string
		actor         func(h *harness, tk ticket.Ticket) ticket.Actor
		wantSLA       int
		wantRequester bool
	}{
		{"the reporter", func(_ *harness, tk ticket.Ticket) ticket.Actor {
			return ticket.Actor{UserID: tk.ReporterUserID, Role: user.RoleUser}
		}, 0, true},
		{"a user-role copy", func(*harness, ticket.Ticket) ticket.Actor {
			return copyActor(account, row, ticket.CCReply)
		}, 0, true},
		{"a staff member in the copy persona", func(*harness, ticket.Ticket) ticket.Actor {
			return ticket.Actor{UserID: &account, Role: user.RoleUser, CCID: &row, CCTier: ticket.CCReplyNotes}
		}, 0, true},
		{"a staff member who filed the ticket", func(_ *harness, tk ticket.Ticket) ticket.Actor {
			return ticket.Actor{UserID: tk.ReporterUserID, Role: user.RoleStaff}
		}, 1, true},
		{"a staff member on someone else's ticket", func(*harness, ticket.Ticket) ticket.Actor {
			return ticket.Actor{UserID: &account, Role: user.RoleStaff}
		}, 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			tk := h.seedOpen()
			actor := tc.actor(h, tk)

			_, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
				TicketID:             tk.ID,
				Body:                 "hello",
				Format:               ticket.TextFormatPlain,
				NotifyCustomer:       true,
				Actor:                actor,
				ReopenWindowDays:     7,
				ReopenTargetStatusID: h.inProgressStatus.ID,
			})
			require.NoError(t, err)

			require.Equal(t, tc.wantSLA, h.sla.firstResponses, "first response for SLA")
			require.NotEmpty(t, h.dispatcher.events)
			ev := h.dispatcher.events[len(h.dispatcher.events)-1]
			require.Equal(t, tc.wantRequester, ev.FromRequester, "FromRequester")
		})
	}
}

// A user-role copy's reply is from the requester: the staff mail says so.
func TestReply_UserCCIsFromRequester(t *testing.T) {
	h := newHarness(t)
	tk := h.seedOpen()
	row := uuid.New()

	_, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "me too",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                copyActor(uuid.New(), row, ticket.CCReply),
		ReopenWindowDays:     7,
		ReopenTargetStatusID: h.inProgressStatus.ID,
	})
	require.NoError(t, err)

	ev := h.dispatcher.events[len(h.dispatcher.events)-1]
	require.True(t, ev.FromRequester)
	require.Equal(t, h.store.replies[tk.ID][0].CCID, &row, "the reply names the copy row it was written with")
	require.True(t, h.store.replies[tk.ID][0].ByCC, "the reply's side is fixed at write")
}

// A staff member copied on a ticket is not the first responder: their reply
// stops neither the SLA clock nor the awaiting-reply mark they leave to staff.
func TestReply_StaffCCDoesNotStopSLAOrClearAwaiting(t *testing.T) {
	h := newHarness(t)
	tk := h.seedOpen()
	staffCC := ticket.Actor{UserID: ptrTo(uuid.New()), Role: user.RoleUser, CCID: ptrTo(uuid.New()), CCTier: ticket.CCReplyNotes}

	_, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "from a copy",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                staffCC,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: h.inProgressStatus.ID,
	})
	require.NoError(t, err)

	require.Zero(t, h.sla.firstResponses, "a copy's reply is not a first staff response")
	require.True(t, h.store.replies[tk.ID][0].ByCC)
}

// A copy's reply on a Resolved ticket inside the window reopens it, as the
// requester's own reply does.
func TestReply_CCReopensUnderRequesterRule(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	tk := h.seedResolved(reporter)

	_, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "still broken",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                copyActor(uuid.New(), uuid.New(), ticket.CCReply),
		ReopenWindowDays:     7,
		ReopenTargetStatusID: h.inProgressStatus.ID,
	})
	require.NoError(t, err)

	got, err := h.store.GetByID(context.Background(), tk.ID)
	require.NoError(t, err)
	require.Equal(t, h.inProgressStatus.ID, got.StatusID, "the copy's reply reopens the ticket")
}

// A read-only copy cannot reply, and nothing is written.
func TestReply_ReadOnlyCCRefusedByTheService(t *testing.T) {
	h := newHarness(t)
	tk := h.seedOpen()

	_, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "let me in",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                copyActor(uuid.New(), uuid.New(), ticket.CCRead),
		ReopenWindowDays:     7,
		ReopenTargetStatusID: h.inProgressStatus.ID,
	})
	require.ErrorIs(t, err, ticket.ErrForbidden)
	require.Empty(t, h.store.replies[tk.ID])
}

// CanAccessUpdate is the one rule for when a persona may write on a ticket. It
// is the reply door's one rule.
func TestCanAccessUpdate_Table(t *testing.T) {
	open := ticket.Ticket{}
	resolvedOld := time.Now().Add(-30 * 24 * time.Hour)
	resolvedRecent := ticket.Ticket{ResolvedAt: ptrTo(time.Now().Add(-time.Hour))}
	resolvedLong := ticket.Ticket{ResolvedAt: &resolvedOld}
	statusOpen := ticket.Status{Name: ticket.StatusNameNew}
	statusResolved := ticket.Status{Name: ticket.StatusNameResolved}
	statusClosed := ticket.Status{Name: ticket.StatusNameClosed}

	cases := []struct {
		name   string
		t      ticket.Ticket
		a      ticket.Access
		status ticket.Status
		want   error
	}{
		{"staff are not asked", open, ticket.Access{Open: true, Persona: capability.Staff}, statusClosed, nil},
		{"an administrator is not asked", open, ticket.Access{Open: true, Persona: capability.Admin}, statusClosed, nil},
		{"the requester on an open ticket", open, ticket.Access{Open: true, Persona: capability.Requester}, statusOpen, nil},
		{"the requester on a closed ticket", open, ticket.Access{Open: true, Persona: capability.Requester}, statusClosed, ticket.ErrClosed},
		{"the requester, resolved inside the window", resolvedRecent, ticket.Access{Open: true, Persona: capability.Requester}, statusResolved, nil},
		{"the requester, resolved past the window", resolvedLong, ticket.Access{Open: true, Persona: capability.Requester}, statusResolved, ticket.ErrReopenWindowClosed},
		{"the requester, resolved with no timestamp", open, ticket.Access{Open: true, Persona: capability.Requester}, statusResolved, ticket.ErrReopenWindowClosed},
		{"a copy that may reply, open", open, ticket.Access{Open: true, Persona: capability.CC, CCAccess: ticket.CCReply}, statusOpen, nil},
		{"a copy that may reply, resolved inside the window", resolvedRecent, ticket.Access{Open: true, Persona: capability.CC, CCAccess: ticket.CCReply}, statusResolved, nil},
		{"a copy that may reply, resolved past the window", resolvedLong, ticket.Access{Open: true, Persona: capability.CC, CCAccess: ticket.CCReply}, statusResolved, ticket.ErrReopenWindowClosed},
		{"a copy that may reply, closed", open, ticket.Access{Open: true, Persona: capability.CC, CCAccess: ticket.CCReplyNotes}, statusClosed, ticket.ErrClosed},
		{"a read-only copy", open, ticket.Access{Open: true, Persona: capability.CC, CCAccess: ticket.CCRead}, statusOpen, ticket.ErrForbidden},
		{"out of reach", open, ticket.Access{}, statusOpen, ticket.ErrForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ticket.CanAccessUpdate(tc.t, tc.a, tc.status, 7)
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.want)
		})
	}
}

// The service never compares a role to user.RoleUser: the requester side is
// Actor.RequesterSide, so a copy is never a special case that a site forgot.
func TestTicketService_NoRoleUserComparisons(t *testing.T) {
	// Both orders of the comparison, and a switch case: each is a role test.
	re := regexp.MustCompile(`Role\s*[!=]=\s*user\.RoleUser|user\.RoleUser\s*[!=]=|case\s+user\.RoleUser\b`)
	// Every file that holds a part of Service's lifecycle.
	for _, f := range []string{"service.go", "create.go", "reply.go", "status.go", "assignment.go",
		"links.go", "statuses.go", "attachments.go", "update.go"} {
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		require.Empty(t, re.FindAllIndex(src, -1),
			"%s compares a role to user.RoleUser; ask Actor.RequesterSide, or the helper beside it, instead", f)
	}
}

package server_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/txrunner"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// The send-time step for a copy's mail (S1, S2, S3). PrepareCCMail decides,
// against the real store, whether a copy is mailed now, and with which link. The
// table is one case per decision: the switch, the guest position for an
// email-only copy on each kind of ticket, a linked account's state, a removed
// row, the requester's address and a staff member the change mails.

const ccPrepCopy = "copy@test.local"

type ccPrepCase struct {
	name     string
	ticketCC bool   // ticket_cc_enabled
	position string // the guest position
	guest    bool   // a guest's ticket, else an account's
	linked   bool   // the copy row names an account at ccPrepCopy
	account  string // a linked row's account: "active", "disabled", "deleted" or "service"
	removed  bool   // the row was removed before the send
	// toRequester copies the requester's own address (email-only).
	toRequester bool
	// staffMailed is true when the change mails the copy's account to staff.
	staffMailed bool
	mail        bool // whether the copy is mailed now
	own         bool // an email-only copy, mailed its own link
}

func TestPrepareCCMail_DecidesWhoIsMailedAndHow(t *testing.T) {
	cases := []ccPrepCase{
		{name: "switch off, email-only, account ticket", ticketCC: false, position: posSubmission, mail: false},
		{name: "position off, email-only, account ticket", ticketCC: true, position: posOff, mail: false},
		{name: "copy only, email-only, account ticket", ticketCC: true, position: posCopyOnly, mail: true, own: true},
		{name: "submission, email-only, account ticket", ticketCC: true, position: posSubmission, mail: true, own: true},
		{name: "position off, email-only, guest ticket", ticketCC: true, position: posOff, guest: true, mail: false},
		{name: "copy only, email-only, guest ticket", ticketCC: true, position: posCopyOnly, guest: true, mail: false},
		{name: "submission, email-only, guest ticket", ticketCC: true, position: posSubmission, guest: true, mail: true, own: true},
		{name: "active account, account ticket", ticketCC: true, position: posCopyOnly, linked: true, account: "active", mail: true},
		{name: "active account, guest ticket, position off", ticketCC: true, position: posOff, guest: true, linked: true, account: "active", mail: false},
		{name: "active account, account ticket, position off", ticketCC: true, position: posOff, linked: true, account: "active", mail: false},
		{name: "active account, account ticket, submission", ticketCC: true, position: posSubmission, linked: true, account: "active", mail: true},
		{name: "active account, guest ticket, copy only", ticketCC: true, position: posCopyOnly, guest: true, linked: true, account: "active", mail: false},
		{name: "active account, guest ticket, submission", ticketCC: true, position: posSubmission, guest: true, linked: true, account: "active", mail: true},
		{name: "active account, account ticket, switch off", ticketCC: false, position: posSubmission, linked: true, account: "active", mail: false},
		{name: "disabled account", ticketCC: true, position: posSubmission, linked: true, account: "disabled", mail: false},
		{name: "deleted account", ticketCC: true, position: posSubmission, linked: true, account: "deleted", mail: false},
		{name: "service account", ticketCC: true, position: posSubmission, linked: true, account: "service", mail: false},
		{name: "removed row", ticketCC: true, position: posSubmission, linked: true, account: "active", removed: true, mail: false},
		{name: "removed email-only row", ticketCC: true, position: posSubmission, removed: true, mail: false},
		{name: "email-only copy at the requester's address", ticketCC: true, position: posSubmission, guest: true, toRequester: true, mail: false},
		{name: "account copy the change mails to staff", ticketCC: true, position: posCopyOnly, linked: true, account: "active", staffMailed: true, mail: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			setTicketCC(t, h, c.ticketCC)
			setGuestPosition(t, h, c.position)

			var tk ticket.Ticket
			requester := ""
			if c.guest {
				tk, _ = guestOwnedTicket(t, h)
				requester = "guest@test.local"
			} else {
				tk = ticketFor(t, h, "Account ticket", h.userID)
				me, err := h.userSvc.GetByID(ctx, h.userID)
				require.NoError(t, err)
				requester = me.Email
			}

			addr := ccPrepCopy
			if c.toRequester {
				addr = requester
			}
			id := uuid.New()
			row := ticketstore.CC{ID: id, TicketID: tk.ID, Email: addr, AddedBy: "requester", CanReply: true}
			var account *user.User
			if c.linked {
				account = makeCopyAccount(t, h, c.account)
				row.UserID = uuid.NullUUID{UUID: account.ID, Valid: true}
			}
			_, err := h.ticketStore.InsertCC(ctx, row)
			require.NoError(t, err)
			if c.removed {
				_, err := h.ticketStore.DeleteCC(ctx, tk.ID, id)
				require.NoError(t, err)
			}

			ev := notification.Event{Type: notification.EventTicketReplied, TicketID: tk.ID,
				TrackingNumber: string(tk.TrackingNumber), Recipient: requester,
				Kinds: []notification.EventType{notification.EventTicketReplied}, CCMail: []uuid.UUID{id}}
			if c.staffMailed {
				require.NotNil(t, account, "the staff case names an account")
				ev.CCStaff = []uuid.UUID{account.ID}
			}

			sent, ok, err := h.srv.PrepareCCMail(ctx, ev)
			require.NoError(t, err)
			require.Equal(t, c.mail, ok, "mailed")
			if !c.mail {
				require.Empty(t, sent.GuestToken)
				return
			}
			if c.own {
				require.NotEmpty(t, sent.GuestToken, "an email-only copy is mailed its own link")
				require.Equal(t, strings.ToLower(addr), sent.Recipient)
				link, err := h.ticketSvc.GuestLinkForToken(ctx, sent.GuestToken)
				require.NoError(t, err, "the copy's own link resolves")
				require.Equal(t, id, link.CCID, "the link is the copy's row")
				return
			}
			require.Empty(t, sent.GuestToken, "a linked copy signs in, and carries no link")
			require.Equal(t, account.Email, sent.Recipient, "a linked copy is mailed the account's address")
		})
	}
}

// makeCopyAccount is an account for a linked copy at ccPrepCopy, in the state
// the case names. A service account is written as the OAuth client's account is
// (the flag is not writable through the user service).
func makeCopyAccount(t *testing.T, h *harness, state string) *user.User {
	t.Helper()
	ctx := context.Background()
	if state == "service" {
		id := uuid.New()
		_, err := h.tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, service_account)
			VALUES ($1, $2, 'Copy bot', 'user', TRUE)`, id, ccPrepCopy)
		require.NoError(t, err)
		return &user.User{ID: id, Email: ccPrepCopy, ServiceAccount: true}
	}
	u, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: ccPrepCopy, DisplayName: "Copy", Role: user.RoleUser})
	require.NoError(t, err)
	switch state {
	case "active":
	case "disabled":
		require.NoError(t, h.userSvc.Disable(ctx, u.ID, nil))
	case "deleted":
		require.NoError(t, h.userSvc.SoftDelete(ctx, u.ID, nil))
	default:
		t.Fatalf("unknown account state %q", state)
	}
	return &u
}

// Several sends of one copy's link at once leave one working link: each send
// rotates the copy's token, so the last one committed is the only one that
// reads (S5). Against the committed store, so the sends really overlap.
func TestIssueCCLink_ConcurrentSendsLeaveOneWorkingLinkPerCC(t *testing.T) {
	h, cleanup := newCommittedHarness(t)
	defer cleanup()
	ctx := context.Background()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	tk := ticketFor(t, h, "Concurrent sends", h.userID)
	ccID := uuid.New()
	_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: ccID, TicketID: tk.ID, Email: "race@test.local", AddedBy: "requester", CanReply: true})
	require.NoError(t, err)

	// The harness's ticket service joins a transaction, and on the committed
	// harness that is the pool, so a row lock is released at once and the sends
	// do not serialise. The production runner is what serialises them.
	q := dbgen.New(h.sqlDB)
	svc := ticket.NewService(ticketstore.New(q), ticketstore.New(q), notification.Noop{}, h.auditStore,
		txrunner.New(h.sqlDB, nil, nil), h.slaSvc)
	require.NoError(t, svc.LoadSystemStatuses(ctx))

	const sends = 8
	tokens := make([]string, sends)
	errs := make([]error, sends)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < sends; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			ev := notification.Event{TicketID: tk.ID, CCMail: []uuid.UUID{ccID}}
			sent, ok, err := svc.IssueCCLink(ctx, ev, ccID)
			if err == nil && !ok {
				err = errors.New("no link minted for a live copy")
			}
			tokens[i], errs[i] = sent.GuestToken, err
		}(i)
	}
	close(start)
	wg.Wait()

	working := 0
	for i := range tokens {
		require.NoError(t, errs[i])
		if _, err := svc.GuestLinkForToken(ctx, tokens[i]); err == nil {
			working++
		}
	}
	require.Equal(t, 1, working, "one working link per copy after overlapping sends")
}

// The email channel's send side, as the worker runs it, mails a copy only through
// its prepare step: the copy's address and its own link come from the step, not
// from the change (S1, the wiring in cmd/server).
func TestEmailChannel_CopyMailGoesThroughItsPrepareStep(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	tk := ticketFor(t, h, "Email channel", h.userID)
	id, _ := ccLinkOn(t, h, tk.ID, "copied@test.local")

	rec := &recordingChannel{}
	chain := notify.NewEmailChannel(func() bool { return true }, rec, h.userSvc, h.srv, h.srv.PrepareGuestLink, h.srv.PrepareCCMail)
	ev := notification.Event{Type: notification.EventTicketReplied, TicketID: tk.ID,
		TrackingNumber: string(tk.TrackingNumber), CCMail: []uuid.UUID{id}}
	require.NoError(t, chain.Dispatch(ctx, ev))

	require.Len(t, rec.got, 1, "the copy's mail was sent")
	require.Equal(t, "copied@test.local", rec.got[0].Recipient, "the address is the copy's, read at send")
	require.NotEmpty(t, rec.got[0].GuestToken, "the copy is mailed its own link")
}

// The notice names who added a copy (S5): the requester's row says so, staff's
// row says the help desk did. PrepareCCMail reads it from the row, which is
// never changed after it is made.
func TestPrepareCCMail_NoticeNamesWhoAddedTheCopy(t *testing.T) {
	for _, by := range []ticket.CCAddedBy{ticket.AddedByRequester, ticket.AddedByStaff} {
		t.Run(string(by), func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			setTicketCC(t, h, true)
			setGuestPosition(t, h, posSubmission)
			tk := ticketFor(t, h, "Account ticket", h.userID)
			id := uuid.New()
			row := ticketstore.CC{ID: id, TicketID: tk.ID, Email: ccPrepCopy, AddedBy: string(by), CanReply: true}
			if by == ticket.AddedByStaff {
				row.AddedByUserID = uuid.NullUUID{UUID: h.adminID, Valid: true}
				row.StaffGrant = true
			}
			_, err := h.ticketStore.InsertCC(ctx, row)
			require.NoError(t, err)

			ev := notification.Event{Type: notification.EventTicketReplied, TicketID: tk.ID,
				TrackingNumber: string(tk.TrackingNumber), Recipient: "requester@test.local",
				Kinds: []notification.EventType{notification.EventTicketReplied}, CCMail: []uuid.UUID{id}}
			sent, ok, err := h.srv.PrepareCCMail(ctx, ev)
			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, by == ticket.AddedByRequester, sent.CCAddedByRequester)
		})
	}
}

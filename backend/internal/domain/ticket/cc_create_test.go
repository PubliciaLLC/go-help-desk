package ticket_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Creating a ticket with copies (1.3.0, design §2.5). The copies are written in
// the create's transaction, all or nothing (O2). A create that refuses a copy
// costs no tracking number, and one that does not commit gives back the day
// units its copies took.

const ccBotAddress = "bot@integration.example"

// createWithCopies files a ticket on the env's ticket store for the env's
// requester. When staff is true, a member of staff files it on the requester's
// behalf instead, so the copies are added on the staff side.
func createWithCopies(t *testing.T, env *ccEnv, staff bool, in ticket.CreateInput) (ticket.Ticket, error) {
	t.Helper()
	rid := env.reporter
	in.DescriptionFormat = ticket.TextFormatPlain
	in.SourceChannel = ticket.ChannelWeb
	in.Subject, in.Description = "Printer broken", "d"
	in.CategoryID = uuid.New()
	in.ReporterUserID = &rid
	if staff {
		filer := uuid.New()
		in.FiledBy = &filer
		in.CCStaff = true
	} else {
		in.Requester = true
	}
	return env.h.svc.Create(context.Background(), in)
}

// copyRowCount is the number of copy rows the store holds, on any ticket.
func copyRowCount(env *ccEnv) int {
	n := 0
	for _, rows := range env.h.store.ccs {
		n += len(rows)
	}
	return n
}

// entityActionCount counts the audit entries of one action on one ticket.
func entityActionCount(env *ccEnv, id uuid.UUID, action string) int {
	n := 0
	for _, en := range env.h.auditStore.entries {
		if en.EntityID == id && en.Action == action {
			n++
		}
	}
	return n
}

func TestCreate_CCAllOrNothing(t *testing.T) {
	bot := ccAccount(user.RoleUser, ccService, func(u *user.User) { u.Email = ccBotAddress })
	cases := []struct {
		name  string
		staff bool
	}{
		{"requester: one refused address refuses the whole create", false},
		{"staff: one refused address refuses the whole create", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newCCEnv(t, bot)
			tickets := len(env.h.store.tickets)
			creates := env.h.store.creates
			seq := env.h.store.seq
			events := len(env.h.dispatcher.events)
			audits := len(env.h.auditStore.entries)

			_, err := createWithCopies(t, env, tc.staff, ticket.CreateInput{
				CCs: []string{"ok@external.example", ccBotAddress},
			})

			// The neutral answer for the requester side, and the same error for staff
			// here, since a service account is never a copy. The index names the
			// address at fault (field "cc[1]").
			require.ErrorIs(t, err, ticket.ErrCCAddressUnavailable)
			var fe *ticket.CCFieldError
			require.ErrorAs(t, err, &fe)
			assert.Equal(t, 1, fe.Index)

			assert.Len(t, env.h.store.tickets, tickets, "a refused create wrote a ticket")
			assert.Equal(t, creates, env.h.store.creates, "a refused create counted a ticket")
			assert.Equal(t, seq, env.h.store.seq, "a refused create took a tracking number")
			assert.Len(t, env.h.dispatcher.events, events, "a refused create announced an event")
			assert.Len(t, env.h.auditStore.entries, audits, "a refused create audited")
			assert.Zero(t, copyRowCount(env), "a refused create wrote a copy row")
			if !tc.staff {
				// The address that reached a holder lookup, and the one refused, both
				// keep their hourly unit: a refused create is not refunded.
				assert.Equal(t, 2, env.hourlySpent(t, env.reporter))
			}
		})
	}
}

func TestCreate_DeletedAccountAddressBecomesEmailOnly(t *testing.T) {
	gone := ccAccount(user.RoleUser, ccDeleted, func(u *user.User) { u.Email = "gone@external.example" })
	for _, staff := range []bool{false, true} {
		name := "requester"
		if staff {
			name = "staff"
		}
		t.Run(name, func(t *testing.T) {
			env := newCCEnv(t, gone)
			tk, err := createWithCopies(t, env, staff, ticket.CreateInput{CCs: []string{gone.Email}})
			require.NoError(t, err)

			rows, err := env.h.store.ListCCs(context.Background(), tk.ID)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Equal(t, gone.Email, rows[0].Email)
			assert.False(t, rows[0].UserID.Valid, "a deleted account's address is an email-only copy (O2)")
		})
	}
}

func TestCreate_OneEvent(t *testing.T) {
	live := ccAccount(user.RoleUser, func(u *user.User) { u.Email = "live@external.example" })
	env := newCCEnv(t, live)
	commits := env.h.atomic.commits

	tk, err := createWithCopies(t, env, true, ticket.CreateInput{
		CCs: []string{"guest@external.example", live.Email},
	})
	require.NoError(t, err)

	// One transaction, one committed change, one event: the ticket's own.
	assert.Equal(t, 1, env.h.atomic.commits-commits, "the create and its copies committed in more than one transaction")
	require.Len(t, env.h.dispatcher.events, 1, "a create with copies announced more than one event")
	assert.Equal(t, notification.EventTicketCreated, env.h.dispatcher.events[0].Type)
	assert.Equal(t, 1, entityActionCount(env, tk.ID, "created"))
	assert.Equal(t, 2, entityActionCount(env, tk.ID, ticket.AuditActionCCAdded), "each copy is audited in the create's transaction")
}

func TestCreate_StaffCanReplyBox(t *testing.T) {
	live := ccAccount(user.RoleUser, func(u *user.User) { u.Email = "acct@external.example" })
	cases := []struct {
		name     string
		addr     string
		box      bool
		wantTier bool
	}{
		{"a guest with the box ticked can reply", "guest@external.example", true, true},
		{"a guest with the box unticked is read only", "guest@external.example", false, false},
		{"an account ignores the box and can reply", live.Email, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newCCEnv(t, live)
			tk, err := createWithCopies(t, env, true, ticket.CreateInput{CCs: []string{tc.addr}, CCCanReply: tc.box})
			require.NoError(t, err)

			rows, err := env.h.store.ListCCs(context.Background(), tk.ID)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Equal(t, tc.wantTier, rows[0].CanReply)
			assert.True(t, rows[0].StaffGrant, "a staff create is a staff grant")
			assert.Equal(t, string(ticket.AddedByStaff), rows[0].AddedBy)
		})
	}
}

func TestCreate_MalformedCopySpendsNothing(t *testing.T) {
	env := newCCEnv(t)
	seq := env.h.store.seq
	_, err := createWithCopies(t, env, false, ticket.CreateInput{CCs: []string{"not-an-address"}})
	require.ErrorIs(t, err, ticket.ErrCCInvalidAddress)
	assert.Equal(t, seq, env.h.store.seq, "a malformed copy took a tracking number")
	assert.Equal(t, 0, env.hourlySpent(t, env.reporter), "a malformed copy spent an hourly unit")
}

// A deadlock retry of the create runs it again. The first attempt's day unit is
// given back at the start of the retry, so the address is charged once.
func TestCreate_RetriedAttemptChargesTheDayOnce(t *testing.T) {
	const addr = "retried-create@external.example"
	env := newCCEnv(t)
	env.h.atomic.retryFirst = errRetryable

	tk, err := createWithCopies(t, env, false, ticket.CreateInput{CCs: []string{addr}})
	require.NoError(t, err)
	assert.Len(t, env.h.store.ccs[tk.ID], 1, "the retried create wrote its copy once")
	assert.Equal(t, 1, env.dailySpent(t, addr), "the retried attempt's day unit was not given back")
}

func TestCreate_UncommittedCreateGivesBackTheDay(t *testing.T) {
	const addr = "new@external.example"
	env := newCCEnv(t)
	// The copies are planned before the tracking number is drawn, so a create that
	// fails at the number has already taken the address's day unit. The rollback
	// gives it back. The hourly unit reached a lookup, so it stays spent.
	env.h.store.errNextSeq = errors.New("sequence is down")
	_, err := createWithCopies(t, env, false, ticket.CreateInput{CCs: []string{addr}})
	require.Error(t, err)
	assert.Equal(t, 0, env.dailySpent(t, addr), "a create that did not commit used up the address's day")
	assert.Equal(t, 1, env.hourlySpent(t, env.reporter), "a copy that reached a lookup gave back its hourly unit")
}

// The create path keeps the day too when its commit outcome is unknown (see
// TestAddCCs_UnknownCommitKeepsTheDaySpent).
func TestCreate_UnknownCommitKeepsTheDaySpent(t *testing.T) {
	const addr = "unknown-create@external.example"
	env := newCCEnv(t)
	env.h.atomic.commitUnknown = errors.New("connection reset during COMMIT")
	_, err := createWithCopies(t, env, false, ticket.CreateInput{CCs: []string{addr}})
	require.ErrorIs(t, err, ticket.ErrCommitUnknown)
	assert.Equal(t, 1, env.dailySpent(t, addr), "a create whose commit outcome is unknown gave the address's day back")
}

// A create that does not say its copies are staff's puts them on the requester
// side: the zero value of CCStaff must not grant the staff side (its opt-out
// bypass, its verdicts and its budget). The requester side's day and hour units
// are the ones spent.
func TestCreate_UnsetCCSideIsTheRequesterSide(t *testing.T) {
	const addr = "new@external.example"
	env := newCCEnv(t)
	rid := env.reporter
	_, err := env.h.svc.Create(context.Background(), ticket.CreateInput{
		DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Printer broken", Description: "d", CategoryID: uuid.New(), ReporterUserID: &rid,
		CCs: []string{addr},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, env.hourlySpent(t, env.reporter), "the requester side's hourly unit")
	assert.Equal(t, 1, env.dailySpent(t, addr), "the requester side's day unit")
}

// The copy budgets are charged to an account. A create with no account behind it
// may name no copies: it is refused, and neither the ticket nor a copy is kept.
func TestCreate_AGuestMayNotNameCopies(t *testing.T) {
	env := newCCEnv(t)
	before := len(env.h.store.tickets)
	guest := "guest@example.test"
	_, err := env.h.svc.Create(context.Background(), ticket.CreateInput{
		DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Printer broken", Description: "d", CategoryID: uuid.New(), GuestEmail: &guest,
		CCs: []string{"copied@external.example"},
	})
	require.ErrorIs(t, err, ticket.ErrForbidden)
	assert.Len(t, env.h.store.tickets, before)
	assert.Zero(t, copyRowCount(env))
}

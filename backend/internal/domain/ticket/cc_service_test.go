package ticket_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// memLimitStore is an in-memory ratelimit.Store. Every key has one window, so a
// test reads the count a key has spent with Spent, and a refund shows as one
// less. Take counts a refused attempt too, as the database store does.
type memLimitStore struct {
	n map[string]int
	// takes counts every Take on a key, refused or not, so a test can see that
	// an attempt was never charged at all (not merely refunded).
	takes map[string]int
}

func newMemLimitStore() *memLimitStore {
	return &memLimitStore{n: map[string]int{}, takes: map[string]int{}}
}

func (m *memLimitStore) Take(_ context.Context, key string, window time.Duration, now time.Time) (ratelimit.Count, error) {
	m.takes[key]++
	m.n[key]++
	return ratelimit.Count{N: m.n[key], WindowStart: time.Unix(0, 0), WindowEnd: now.Add(window)}, nil
}

func (m *memLimitStore) Refund(_ context.Context, key string, _ time.Time) error {
	if m.n[key] > 0 {
		m.n[key]--
	}
	return nil
}

func (m *memLimitStore) Spent(_ context.Context, key string, _ time.Time) (int, error) {
	return m.n[key], nil
}

func (m *memLimitStore) Reset(_ context.Context, key string) error {
	delete(m.n, key)
	return nil
}

// ccEnv is one ticket on a harness with copy budgets wired and account holders
// the lookup can find by address.
type ccEnv struct {
	h        *harness
	mem      *memLimitStore
	tk       ticket.Ticket
	reporter uuid.UUID
	holders  map[string]*user.User
	// outside is which staff accounts the ticket is outside the scope of.
	outside map[uuid.UUID]bool
	limits  ticket.CCLimits
	// noEmailOnly closes the guest position's email-only copies for the ticket
	// (EmailOnlyOK false). Off by default, so the other tests keep the position on.
	noEmailOnly bool
	// emailOnlyErr is what the position read answers when it fails (a fault).
	emailOnlyErr error
	// lookups counts the holder lookups the copy writes ran: an address that
	// reached one has spent its units.
	lookups int
	// sender, when set, is what the sending address read answers (default: ccSender).
	sender func(context.Context) (string, error)
}

// senderAddress is the copy-sender read the service makes at each add.
func (e *ccEnv) senderAddress(ctx context.Context) (string, error) {
	if e.sender != nil {
		return e.sender(ctx)
	}
	return ccSender, nil
}

// TestAddCC_SenderAddressIsReadPerAdd: the help desk's own address is read at
// each add, so a change in the settings applies to the next add.
func TestAddCC_SenderAddressIsReadPerAdd(t *testing.T) {
	env := newCCEnv(t)
	env.sender = func(context.Context) (string, error) { return "desk@help.example", nil }
	_, err := env.add(env.staff(), true, "desk@help.example")
	require.ErrorContains(t, err, "not an address that can be copied", "the desk's own address was copied")
	require.Empty(t, env.rows(t))

	env.sender = func(context.Context) (string, error) { return "newdesk@help.example", nil }
	outs, err := env.add(env.staff(), true, "desk@help.example")
	require.NoError(t, err, "the new sender was not read on the next add")
	require.True(t, outs[0].Changed)
}

// TestAddCC_ReadFailureAddsNothing: a sender that cannot be read fails the add,
// and nothing is copied.
func TestAddCC_ReadFailureAddsNothing(t *testing.T) {
	env := newCCEnv(t)
	env.sender = func(context.Context) (string, error) { return "", errors.New("settings unreadable") }
	before := len(env.rows(t))
	_, err := env.add(env.staff(), true, "copy@customer.example")
	require.Error(t, err)
	require.Len(t, env.rows(t), before)
}

func newCCEnv(t *testing.T, holders ...*user.User) *ccEnv {
	t.Helper()
	h := newHarness(t)
	reporter := uuid.New()
	env := &ccEnv{
		h:        h,
		mem:      newMemLimitStore(),
		tk:       h.seedOpenTicket(reporter),
		reporter: reporter,
		holders:  map[string]*user.User{},
		outside:  map[uuid.UUID]bool{},
		limits:   ticket.CCLimits{MaxPerTicket: 10, AddsPerHour: 10, NewPerAddressPerDay: 3, GuestAddsPerDay: 100},
	}
	for _, u := range holders {
		env.holders[u.Email] = u
	}
	h.svc.SetUserEmailLookup(func(context.Context, uuid.UUID) (string, error) { return ccRequester, nil })
	env.wire(env.mem)
	return env
}

// wire gives the service the copy budgets, all on one limiter store.
func (e *ccEnv) wire(store ratelimit.Store) {
	e.h.svc.SetCCDeps(ticket.CCDeps{
		Limits:   func(context.Context) ticket.CCLimits { return e.limits },
		Hourly:   ratelimit.New(store, "cc-add", 1, time.Hour),
		Daily:    ratelimit.New(store, "cc-target", 1, 24*time.Hour),
		Staff:    ratelimit.New(store, "cc-add-staff", 1, time.Hour),
		GuestDay: ratelimit.New(store, "cc-add-guest", 1, 24*time.Hour),
		LookupHolder: func(_ context.Context, email string) (*user.User, error) {
			e.lookups++
			return e.holders[email], nil
		},
		EmailOnlyOK: func(context.Context, ticket.Ticket) (bool, error) { return !e.noEmailOnly, e.emailOnlyErr },
		OutsideScope: func(_ context.Context, _ ticket.Ticket, id uuid.UUID) (bool, error) {
			return e.outside[id], nil
		},
		SenderAddress: e.senderAddress,
	})
}

func (e *ccEnv) requester() ticket.Actor {
	id := e.reporter
	return ticket.Actor{UserID: &id, Role: user.RoleUser}
}

func (e *ccEnv) staff() ticket.Actor {
	id := uuid.New()
	return ticket.Actor{UserID: &id, Role: user.RoleStaff}
}

func (e *ccEnv) add(actor ticket.Actor, canReply bool, emails ...string) ([]ticket.CCAddOutcome, error) {
	return e.h.svc.AddCCs(context.Background(), e.tk.ID, emails, canReply, actor)
}

func (e *ccEnv) rows(t *testing.T) []ticket.CCRecord {
	t.Helper()
	rows, err := e.h.store.ListCCs(context.Background(), e.tk.ID)
	require.NoError(t, err)
	return rows
}

func (e *ccEnv) rowFor(t *testing.T, email string) ticket.CCRecord {
	t.Helper()
	for _, r := range e.rows(t) {
		if r.Email == email {
			return r
		}
	}
	t.Fatalf("no copy row for %s", email)
	return ticket.CCRecord{}
}

// actionCount counts the audit entries with the given action on this ticket.
func (e *ccEnv) actionCount(action string) int {
	n := 0
	for _, en := range e.h.auditStore.entries {
		if en.EntityID == e.tk.ID && en.Action == action {
			n++
		}
	}
	return n
}

func (e *ccEnv) lastEntry(t *testing.T, action string) audit.Entry {
	t.Helper()
	for i := len(e.h.auditStore.entries) - 1; i >= 0; i-- {
		en := e.h.auditStore.entries[i]
		if en.EntityID == e.tk.ID && en.Action == action {
			return en
		}
	}
	t.Fatalf("no %s entry", action)
	return audit.Entry{}
}

// hourlySpent is the requester's hourly units spent on copy adds.
func (e *ccEnv) hourlySpent(t *testing.T, reporter uuid.UUID) int {
	t.Helper()
	n, err := e.mem.Spent(context.Background(), "cc-add:"+reporter.String(), time.Now())
	require.NoError(t, err)
	return n
}

// dailySpent is the address's day count on the requester side (the Daily
// limiter stores it as cc-target:<sha256 of the address>).
func (e *ccEnv) dailySpent(t *testing.T, email string) int {
	t.Helper()
	sum := sha256.Sum256([]byte(email))
	n, err := e.mem.Spent(context.Background(), "cc-target:"+hex.EncodeToString(sum[:]), time.Now())
	require.NoError(t, err)
	return n
}

func copyRowActor(row ticket.CCRecord) ticket.Actor {
	id := row.ID
	return ticket.Actor{Role: user.RoleUser, CCID: &id, CCTier: ticket.CCRead}
}

func TestAddCCs_RequesterSideEveryWriteAsCCRefused(t *testing.T) {
	env := newCCEnv(t)
	_, err := env.add(env.staff(), true, "copy@customer.example")
	require.NoError(t, err)
	other := env.rowFor(t, "copy@customer.example")
	env.h.store.ccs[env.tk.ID] = append(env.h.store.ccs[env.tk.ID], ticket.CCRecord{
		ID: uuid.New(), TicketID: env.tk.ID, Email: "other@customer.example", AddedBy: "requester", CanReply: true,
	})
	mine := env.rowFor(t, "other@customer.example")
	before := len(env.rows(t))
	entries := len(env.h.auditStore.entries)

	byAccount := copyRowActor(other)
	account := uuid.New()
	byAccount.UserID = &account
	cases := []struct {
		name  string
		actor ticket.Actor
	}{
		{"copy by a link", copyRowActor(other)},
		{"copy by an account", byAccount},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := env.add(tc.actor, true, "new-by-copy@customer.example")
			assert.ErrorIs(t, err, ticket.ErrForbidden)
			assert.ErrorIs(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, mine.ID, tc.actor), ticket.ErrForbidden)
		})
	}
	assert.Len(t, env.rows(t), before, "a copy wrote a row")
	assert.Len(t, env.h.auditStore.entries, entries, "a copy wrote an audit entry")
}

// A user-role actor who is not the reporter is neither staff nor the requester
// side, so AddCCs refuses it before any syntax, lookup or budget is touched
// (the guard has no caller that reaches it today; this pins it).
func TestAddCCs_UserRoleNotReporterIsForbidden(t *testing.T) {
	env := newCCEnv(t)
	other := uuid.New()
	actor := ticket.Actor{UserID: &other, Role: user.RoleUser}
	_, err := env.add(actor, false, "copy@external.example")
	require.ErrorIs(t, err, ticket.ErrForbidden)
	assert.Empty(t, env.rows(t), "a refused add wrote a row")
	assert.Zero(t, env.lookups, "a refused add ran a holder lookup")
	assert.Zero(t, env.hourlySpent(t, other), "a refused add spent the actor's unit")
}

func TestAddCCs_StaffReAddUpgradesNeverDowngrades(t *testing.T) {
	env := newCCEnv(t)
	staff := env.staff()

	out, err := env.add(staff, false, "guest@external.example")
	require.NoError(t, err)
	require.True(t, out[0].Changed)
	row := env.rowFor(t, "guest@external.example")
	assert.False(t, row.CanReply)
	assert.True(t, row.StaffGrant)

	out, err = env.add(staff, true, "guest@external.example")
	require.NoError(t, err)
	assert.True(t, out[0].Changed, "the box raised can_reply, so the add changed the row")
	assert.True(t, env.rowFor(t, "guest@external.example").CanReply)
	assert.Equal(t, 1, env.actionCount("cc_access_changed"))

	out, err = env.add(staff, false, "guest@external.example")
	require.NoError(t, err)
	assert.False(t, out[0].Changed, "a re-add without the box changes nothing")
	assert.True(t, env.rowFor(t, "guest@external.example").CanReply, "the box never lowers can_reply")
	assert.Equal(t, 1, env.actionCount("cc_access_changed"), "a no-op re-add is not audited")
}

func TestAddCCs_RequesterReAddChangesNothing(t *testing.T) {
	env := newCCEnv(t)
	req := env.requester()

	out, err := env.add(req, false, "friend@customer.example")
	require.NoError(t, err)
	require.True(t, out[0].Changed)
	added := env.actionCount("cc_added")

	out, err = env.add(req, false, "friend@customer.example")
	require.NoError(t, err)
	assert.False(t, out[0].Changed)
	assert.Equal(t, added, env.actionCount("cc_added"))

	// A staff row is not the requester's to change: the requester re-adding
	// the address leaves can_reply and staff_grant as staff set them.
	_, err = env.add(env.staff(), false, "guest@external.example")
	require.NoError(t, err)
	out, err = env.add(req, false, "guest@external.example")
	require.NoError(t, err)
	assert.False(t, out[0].Changed)
	row := env.rowFor(t, "guest@external.example")
	assert.False(t, row.CanReply)
	assert.True(t, row.StaffGrant)
}

func TestAddCCs_NeutralRefusalSpendsTheUnit(t *testing.T) {
	svc := ccAccount(user.RoleUser, ccService, func(u *user.User) { u.Email = "svc@customer.example" })
	env := newCCEnv(t, svc)
	req := env.requester()
	key := "cc-add:" + env.reporter.String()

	_, err := env.add(req, false, "svc@customer.example")
	assert.ErrorIs(t, err, ticket.ErrCCAddressUnavailable)
	spent, _ := env.mem.Spent(context.Background(), key, time.Now())
	assert.Equal(t, 1, spent, "a neutral refusal keeps its unit")

	// The sender's address is a syntactically valid address, so it reaches a
	// holder lookup, and a refusal after that keeps the unit.
	_, err = env.add(req, false, ccSender)
	assert.ErrorIs(t, err, ticket.ErrCCInvalidAddress)
	spent, _ = env.mem.Spent(context.Background(), key, time.Now())
	assert.Equal(t, 2, spent, "a refusal after the holder lookup keeps its unit")
}

// The requester side's neutral answer for an address no account holds (the
// guest position's email-only copies closed) is the same 422 as every other
// requester-side refusal: a requester must not learn that no account holds it.
func TestAddCCs_NoAccountAddressIsNeutralForTheRequester(t *testing.T) {
	env := newCCEnv(t)
	env.noEmailOnly = true

	_, err := env.add(env.requester(), false, "nobody@external.example")
	require.ErrorIs(t, err, ticket.ErrCCAddressUnavailable)
	require.NotErrorIs(t, err, ticket.ErrCCNeedsAccount, "a requester is not told no account holds it")

	_, err = env.add(env.staff(), false, "nobody@external.example")
	require.ErrorIs(t, err, ticket.ErrCCNeedsAccount, "staff are told why")
}

// A position that cannot be read is a fault of the add, not a copy the position
// refused: nothing is stored, and the answer is not one of the refusals a
// requester is shown.
func TestAddCCs_AnEmailOnlyFaultFailsTheAdd(t *testing.T) {
	env := newCCEnv(t)
	boom := errors.New("reading the guest position: the database is down")
	env.emailOnlyErr = boom

	_, err := env.add(env.requester(), false, "nobody@external.example")
	require.ErrorIs(t, err, boom)
	require.NotErrorIs(t, err, ticket.ErrCCAddressUnavailable)
	require.NotErrorIs(t, err, ticket.ErrCCNeedsAccount)

	rows, err := env.h.svc.CopiesOf(context.Background(), env.tk.ID)
	require.NoError(t, err)
	require.Empty(t, rows, "nothing is stored")
}

func TestAddCCs_PerAddressDayIsTheNeutral422(t *testing.T) {
	env := newCCEnv(t)
	env.limits.NewPerAddressPerDay = 1
	req := env.requester()

	_, err := env.add(req, false, "same@external.example")
	require.NoError(t, err)

	second := env.h.seedOpenTicket(env.reporter)
	_, err = env.h.svc.AddCCs(context.Background(), second.ID, []string{"same@external.example"}, false, req)
	assert.ErrorIs(t, err, ticket.ErrCCAddressUnavailable, "the day's cap is the neutral 422, not a 429")
	var limited *ticket.CCRateLimited
	assert.False(t, errors.As(err, &limited))
	assert.Equal(t, 1, env.dailySpent(t, "same@external.example"), "the refused attempt does not spend the day")

	// Staff are not under the address cap.
	_, err = env.h.svc.AddCCs(context.Background(), second.ID, []string{"same@external.example"}, false, env.staff())
	assert.NoError(t, err)
}

func TestAddCCs_OptOutStickyForRequesterClearedByStaff(t *testing.T) {
	env := newCCEnv(t)
	_, err := env.add(env.staff(), true, "gone@external.example")
	require.NoError(t, err)
	row := env.rowFor(t, "gone@external.example")

	require.NoError(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, row.ID, copyRowActor(row)))
	optedOut, _ := env.h.store.IsCCOptedOut(context.Background(), env.tk.ID, "gone@external.example")
	require.True(t, optedOut, "a copy's own removal records the opt-out")

	_, err = env.add(env.requester(), false, "gone@external.example")
	assert.ErrorIs(t, err, ticket.ErrCCAddressUnavailable, "the requester may not add it back")

	out, err := env.add(env.staff(), false, "gone@external.example")
	require.NoError(t, err)
	assert.True(t, out[0].Changed)
	optedOut, _ = env.h.store.IsCCOptedOut(context.Background(), env.tk.ID, "gone@external.example")
	assert.False(t, optedOut, "a staff add clears the opt-out")
}

func TestAddCCs_OptOutSurvivesDeletion(t *testing.T) {
	env := newCCEnv(t)
	_, err := env.add(env.staff(), true, "left@external.example")
	require.NoError(t, err)
	row := env.rowFor(t, "left@external.example")
	require.NoError(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, row.ID, copyRowActor(row)))

	// An account now holds the address, then is deleted. The opt-out is keyed
	// by address, so the deletion does not lift it.
	gone := ccAccount(user.RoleUser, ccDeleted, func(u *user.User) { u.Email = "left@external.example" })
	env.holders[gone.Email] = gone

	_, err = env.add(env.requester(), false, "left@external.example")
	assert.ErrorIs(t, err, ticket.ErrCCAddressUnavailable)
}

func TestAddCCs_LinkedAccountUnderNewAddressIsAlreadyThere(t *testing.T) {
	holder := ccAccount(user.RoleUser, func(u *user.User) { u.Email = "now@external.example" })
	env := newCCEnv(t, holder)
	hid := uuid.NullUUID{UUID: holder.ID, Valid: true}
	env.h.store.ccs[env.tk.ID] = []ticket.CCRecord{{
		ID: uuid.New(), TicketID: env.tk.ID, Email: "then@external.example", UserID: hid,
		AddedBy: "requester", CanReply: true,
	}}

	// Staff adding the account under its new address reach the row it already
	// has: no second row, and the staff grant goes onto that row.
	out, err := env.add(env.staff(), false, "now@external.example")
	require.NoError(t, err)
	assert.True(t, out[0].Changed, "the staff grant is new on the existing row")
	out, err = env.add(env.requester(), false, "now@external.example")
	require.NoError(t, err)
	assert.False(t, out[0].Changed, "the requester side changes nothing")

	rows := env.rows(t)
	require.Len(t, rows, 1, "no second row for the same account")
	assert.Equal(t, "then@external.example", rows[0].Email)
	assert.True(t, rows[0].StaffGrant)
}

// An account taking an address does not make a staff re-add raise can_reply:
// the box decides it, as T1 and T2 say. Only the stored row and the box count.
func TestAddCCs_StaffReAddDoesNotRaiseCanReplyForAnAccountThatTookTheAddress(t *testing.T) {
	env := newCCEnv(t)
	staff := env.staff()

	out, err := env.add(staff, false, "later@external.example")
	require.NoError(t, err)
	require.True(t, out[0].Changed)
	require.False(t, env.rowFor(t, "later@external.example").CanReply)

	// An account now holds the address. The row is still email-only.
	holder := ccAccount(user.RoleUser, func(u *user.User) { u.Email = "later@external.example" })
	env.holders[holder.Email] = holder

	out, err = env.add(staff, false, "later@external.example")
	require.NoError(t, err)
	assert.False(t, out[0].Changed, "the box was unticked: nothing changes")
	row := env.rowFor(t, "later@external.example")
	assert.False(t, row.CanReply, "a read-only copy stays read-only once an account takes the address")
	assert.True(t, row.StaffGrant)
	assert.Equal(t, 0, env.actionCount("cc_access_changed"))
}

func TestAddCCs_StaffReAddKeepsAConvertedReadOnlyRowReadOnly(t *testing.T) {
	holder := ccAccount(user.RoleUser, func(u *user.User) { u.Email = "converted@external.example" })
	env := newCCEnv(t, holder)
	env.h.store.ccs[env.tk.ID] = []ticket.CCRecord{{
		ID: uuid.New(), TicketID: env.tk.ID, Email: holder.Email,
		UserID:  uuid.NullUUID{UUID: holder.ID, Valid: true},
		AddedBy: "staff", StaffGrant: true, CanReply: false,
	}}

	out, err := env.add(env.staff(), false, holder.Email)
	require.NoError(t, err)
	assert.False(t, out[0].Changed)
	row := env.rowFor(t, holder.Email)
	assert.False(t, row.CanReply, "conversion changed nothing, so the row stays read-only")
	assert.Equal(t, 0, env.actionCount("cc_access_changed"))
}

// The outside-scope fact belongs to the row's own account. When the address now
// belongs to another account, the entry leaves cc_outside_scope out rather than
// stating the other account's scope as this row's.
func TestRemoveCC_OutsideScopeIsNotReadFromAnotherAccountHoldingTheAddress(t *testing.T) {
	old := ccAccount(user.RoleStaff, func(u *user.User) { u.Email = "old@help.example" })
	newHolder := ccAccount(user.RoleStaff, func(u *user.User) { u.Email = "new@help.example" })
	env := newCCEnv(t, old)
	env.outside[old.ID] = true
	env.outside[newHolder.ID] = false
	row := ticket.CCRecord{
		ID: uuid.New(), TicketID: env.tk.ID, Email: "shared@external.example",
		UserID: uuid.NullUUID{UUID: old.ID, Valid: true}, AddedBy: "staff", StaffGrant: true, CanReply: true,
	}
	env.h.store.ccs[env.tk.ID] = []ticket.CCRecord{row}
	env.holders[row.Email] = newHolder

	require.NoError(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, row.ID, env.staff()))
	before := env.lastEntry(t, "cc_removed").Before
	_, has := before["cc_outside_scope"]
	assert.False(t, has, "the scope of another account is not this row's fact")
	assert.Equal(t, old.ID.String(), before["cc_user_id"])
}

func TestAddCCs_CapCountsNewRows(t *testing.T) {
	env := newCCEnv(t)
	env.limits.MaxPerTicket = 1
	_, err := env.add(env.staff(), false, "a@external.example")
	require.NoError(t, err)
	_, err = env.add(env.staff(), false, "b@external.example")
	assert.ErrorIs(t, err, ticket.ErrCCLimit)
	assert.Len(t, env.rows(t), 1)
}

func TestRemoveCC_RequesterRemovesOnlyRowsTheyAdded(t *testing.T) {
	env := newCCEnv(t)
	req := env.requester()
	_, err := env.add(req, false, "mine@external.example")
	require.NoError(t, err)
	_, err = env.add(env.staff(), false, "theirs@external.example")
	require.NoError(t, err)

	theirs := env.rowFor(t, "theirs@external.example")
	assert.ErrorIs(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, theirs.ID, req), ticket.ErrForbidden)

	mine := env.rowFor(t, "mine@external.example")
	require.NoError(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, mine.ID, req))
	assert.Len(t, env.rows(t), 1)
}

// A copy's tier in an audit entry is the tier the copy has: its own row, read
// with its account's current role (T4), never the viewer's. A staff member who
// copies a customer's account shows reply, because the customer cannot read
// notes, and a staff account removing its own staff-granted row shows the
// reply_notes it had.
func TestAudit_CCAccessIsTheCopysOwnTier(t *testing.T) {
	customer := ccAccount(user.RoleUser, func(u *user.User) { u.Email = "customer@customer.example" })
	colleague := ccAccount(user.RoleStaff, func(u *user.User) { u.Email = "colleague@help.example" })
	env := newCCEnv(t, customer, colleague)

	cases := []struct {
		name      string
		email     string
		canReply  bool
		wantAdded string
	}{
		{"a staff-added customer account reads as a user", customer.Email, false, "reply"},
		{"a staff-added staff account reads notes", colleague.Email, false, "reply_notes"},
		{"a staff-added guest with the box unticked is read only", "guest@external.example", false, "read"},
		{"a staff-added guest with the box ticked can reply", "reply@external.example", true, "reply"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := env.add(env.staff(), tc.canReply, tc.email)
			require.NoError(t, err)
			en := env.lastEntry(t, "cc_added")
			assert.Equal(t, tc.wantAdded, en.After["cc_access"])
		})
	}

	self := env.rowFor(t, colleague.Email)
	require.NoError(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, self.ID, copyRowActor(self)))
	en := env.lastEntry(t, "cc_removed")
	assert.Equal(t, "reply_notes", en.Before["cc_access"], "Remove me shows the tier the row had")
}

// cc_outside_scope on a removal is true when the staff account is outside the
// ticket's scope at the removal, and false when it is inside: it is computed,
// never fixed.
func TestRemoveCC_OutsideScopeIsComputed(t *testing.T) {
	outsider := ccAccount(user.RoleStaff, func(u *user.User) { u.Email = "outsider@help.example" })
	insider := ccAccount(user.RoleStaff, func(u *user.User) { u.Email = "insider@help.example" })
	env := newCCEnv(t, outsider, insider)
	env.outside[outsider.ID] = true
	_, err := env.add(env.staff(), false, outsider.Email, insider.Email)
	require.NoError(t, err)

	for _, tc := range []struct {
		email string
		want  bool
	}{{outsider.Email, true}, {insider.Email, false}} {
		row := env.rowFor(t, tc.email)
		require.NoError(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, row.ID, env.staff()))
		assert.Equal(t, tc.want, env.lastEntry(t, "cc_removed").Before["cc_outside_scope"], tc.email)
	}
}

// The cap is checked before any address's day unit is taken, so an add the cap
// refuses never charges the day of an address it would have copied. Counting
// the Take calls pins the order; a refund would hide it in the net count.
func TestAddCCs_CapIsCheckedBeforeTheDayUnit(t *testing.T) {
	env := newCCEnv(t)
	env.limits.MaxPerTicket = 1
	_, err := env.add(env.requester(), false, "first@external.example")
	require.NoError(t, err)

	const addr = "second@external.example"
	_, err = env.add(env.requester(), false, addr)
	require.ErrorIs(t, err, ticket.ErrCCLimit)
	sum := sha256.Sum256([]byte(addr))
	key := "cc-target:" + hex.EncodeToString(sum[:])
	assert.Zero(t, env.mem.takes[key], "a refused add took the address's day unit")
}

func TestAudit_CCFieldsHoldNoAddress(t *testing.T) {
	env := newCCEnv(t)
	const address = "private@external.example"
	_, err := env.add(env.staff(), true, address)
	require.NoError(t, err)
	row := env.rowFor(t, address)
	require.NoError(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, row.ID, env.staff()))

	for _, action := range []string{"cc_added", "cc_removed"} {
		en := env.lastEntry(t, action)
		before, after := audit.Redact(en.Before, en.After)
		assert.NotContains(t, fmt.Sprint(before, after), "@", "%s shows an address", action)
		assert.NotContains(t, fmt.Sprint(en.Before, en.After), "private@", "%s holds the address", action)
	}
	before, after := audit.Redact(env.lastEntry(t, "cc_added").Before, env.lastEntry(t, "cc_added").After)
	assert.Nil(t, before)
	for _, k := range []string{"cc_id", "cc_added_by", "cc_can_reply", "cc_staff_grant", "cc_access"} {
		assert.Contains(t, after, k, "cc_added does not show %s", k)
	}
}

// A malformed address is refused before any address in the add is looked up or
// charged, so a requester cannot mix a malformed address with probes and have
// the probes priced, then refunded.
func TestAddCCs_MalformedAddressSpendsNothing(t *testing.T) {
	cases := []struct {
		name   string
		emails []string
	}{
		{"malformed after two probes", []string{"probe1@external.example", "probe2@external.example", "not an address"}},
		{"malformed before a probe", []string{"not an address", "probe1@external.example"}},
		{"display name", []string{"probe1@external.example", "Bob <bob@external.example>"}},
		{"retired address", []string{"probe1@external.example", "deleted-x@invalid"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newCCEnv(t)
			req := env.requester()

			_, err := env.add(req, false, tc.emails...)
			assert.ErrorIs(t, err, ticket.ErrCCInvalidAddress)
			assert.Zero(t, env.lookups, "no address is looked up")
			spent, _ := env.mem.Spent(context.Background(), "cc-add:"+env.reporter.String(), time.Now())
			assert.Zero(t, spent, "no unit is spent")
			assert.Empty(t, env.rows(t))
		})
	}
}

// The units of addresses that reached a holder lookup stay spent when the add
// then fails: a cap, a refusal after the lookup, or the requester's own hourly
// budget running out on a later address. Nothing is refunded once a lookup ran.
func TestAddCCs_UnitsOfAddressesThatReachALookupStaySpent(t *testing.T) {
	cases := []struct {
		name            string
		limits          func(*ticket.CCLimits)
		emails          []string
		wantErr         error
		wantRateLimited bool
		wantSpent       int
		wantLookups     int
	}{
		{
			name:        "ticket cap after probes",
			limits:      func(l *ticket.CCLimits) { l.MaxPerTicket = 1 },
			emails:      []string{"probe1@external.example", "probe2@external.example"},
			wantErr:     ticket.ErrCCLimit,
			wantSpent:   2,
			wantLookups: 2,
		},
		{
			name:        "refusal after a probe",
			emails:      []string{"probe1@external.example", ccSender},
			wantErr:     ticket.ErrCCInvalidAddress,
			wantSpent:   2,
			wantLookups: 2,
		},
		{
			name:            "hourly budget runs out on the third address",
			limits:          func(l *ticket.CCLimits) { l.AddsPerHour = 2 },
			emails:          []string{"probe1@external.example", "probe2@external.example", "probe3@external.example"},
			wantRateLimited: true,
			wantSpent:       2,
			wantLookups:     2,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newCCEnv(t)
			if tc.limits != nil {
				tc.limits(&env.limits)
			}
			req := env.requester()

			_, err := env.add(req, false, tc.emails...)
			if tc.wantRateLimited {
				var limited *ticket.CCRateLimited
				assert.True(t, errors.As(err, &limited), "want a budget refusal, got %v", err)
			} else {
				assert.ErrorIs(t, err, tc.wantErr)
			}
			assert.Equal(t, tc.wantLookups, env.lookups)
			spent, _ := env.mem.Spent(context.Background(), "cc-add:"+env.reporter.String(), time.Now())
			assert.Equal(t, tc.wantSpent, spent, "the units of looked-up addresses are kept")
		})
	}
}

// The address's day is charged only when the add commits. A ticket cap refuses
// the add after the address reached its holder lookup: the requester's hourly
// unit stays spent, and the day is not.
func TestAddCCs_CapRefusalSpendsHourlyNotDaily(t *testing.T) {
	env := newCCEnv(t)
	env.limits.MaxPerTicket = 1
	_, err := env.add(env.staff(), false, "first@external.example")
	require.NoError(t, err)

	_, err = env.add(env.requester(), false, "probe@external.example")
	assert.ErrorIs(t, err, ticket.ErrCCLimit)
	assert.Equal(t, 1, env.hourlySpent(t, env.reporter))
	assert.Zero(t, env.dailySpent(t, "probe@external.example"))
}

// An add that committed charges its address's day once.
func TestAddCCs_CommittedAddChargesTheDayOnce(t *testing.T) {
	env := newCCEnv(t)
	_, err := env.add(env.requester(), false, "once@external.example")
	require.NoError(t, err)
	assert.Equal(t, 1, env.dailySpent(t, "once@external.example"))
	assert.Equal(t, 1, env.hourlySpent(t, env.reporter))
}

// A write that fails rolls the add back, and the day is given back with it. The
// hourly unit stays spent: the address reached its lookup.
func TestAddCCs_RolledBackAddRefundsTheDay(t *testing.T) {
	env := newCCEnv(t)
	env.h.auditStore.failOnCall = env.h.auditStore.calls + 1

	_, err := env.add(env.requester(), false, "lost@external.example")
	require.Error(t, err)
	assert.Empty(t, env.rows(t), "the rolled-back add left no row")
	assert.Equal(t, 1, env.hourlySpent(t, env.reporter))
	assert.Zero(t, env.dailySpent(t, "lost@external.example"))
}

// A commit whose outcome is unknown may have gone through: the add's row can be
// on the server while the client is told it failed. The address's day stays
// spent, because refunding it would let the same day be spent twice. Only an error
// from inside the transaction, or a rollback, gives the day back.
func TestAddCCs_UnknownCommitKeepsTheDaySpent(t *testing.T) {
	env := newCCEnv(t)
	const addr = "unknown-commit@external.example"
	env.h.atomic.commitUnknown = errors.New("connection reset during COMMIT")

	_, err := env.add(env.requester(), false, addr)
	require.ErrorIs(t, err, ticket.ErrCommitUnknown)
	assert.Equal(t, 1, env.dailySpent(t, addr), "an add whose commit outcome is unknown gave the address's day back")
	assert.Equal(t, 1, env.hourlySpent(t, env.reporter))
}

// A deadlock retry runs the add again. The first attempt's day unit is given
// back at the start of the retry, so the address is charged once for the add.
func TestAddCCs_RetriedAttemptChargesTheDayOnce(t *testing.T) {
	env := newCCEnv(t)
	const addr = "retried@external.example"
	env.h.atomic.retryFirst = errRetryable

	out, err := env.add(env.requester(), false, addr)
	require.NoError(t, err)
	require.Len(t, out, 1)
	assert.Len(t, env.rows(t), 1, "the retried add wrote its row once")
	assert.Equal(t, 1, env.dailySpent(t, addr), "the retried attempt's day unit was not given back")
}

// refundFailsAt is a limit store whose n-th Refund fails.
type refundFailsAt struct {
	*memLimitStore
	n, failAt int
}

func (r *refundFailsAt) Refund(ctx context.Context, key string, w time.Time) error {
	r.n++
	if r.n == r.failAt {
		return errors.New("store down")
	}
	return r.memLimitStore.Refund(ctx, key, w)
}

// A retried attempt's refund fails on its second day unit, after the first was
// given back. The caller must not give that first unit back again: the other add's
// unit on the first address stays spent.
func TestAddCCs_APartlyFailedRefundGivesEachDayUnitBackOnce(t *testing.T) {
	env := newCCEnv(t)
	const first, second = "first@external.example", "second@external.example"
	env.wire(&refundFailsAt{memLimitStore: env.mem, failAt: 2})
	env.h.atomic.retryFirst = errRetryable

	// Another, committed add spent the first address's day.
	sum := sha256.Sum256([]byte(first))
	_, err := env.mem.Take(context.Background(), "cc-target:"+hex.EncodeToString(sum[:]), 24*time.Hour, time.Now())
	require.NoError(t, err)

	_, err = env.add(env.requester(), false, first, second)
	require.Error(t, err)
	assert.Equal(t, 1, env.dailySpent(t, first), "a refund given back twice used up the other add's unit")
	assert.Zero(t, env.dailySpent(t, second), "the failed add's unit on the second address was not given back")
}

// One requester failing again and again against an address does not use up the
// address's day for another requester.
func TestAddCCs_OneRequestersFailuresDoNotSpendTheDayForAnother(t *testing.T) {
	env := newCCEnv(t)
	env.limits.MaxPerTicket = 1
	env.limits.NewPerAddressPerDay = 1
	const target = "target@external.example"
	_, err := env.add(env.staff(), false, "full@external.example")
	require.NoError(t, err)

	for i := 0; i < 5; i++ {
		_, err = env.add(env.requester(), false, target)
		assert.ErrorIs(t, err, ticket.ErrCCLimit)
	}
	assert.Zero(t, env.dailySpent(t, target))

	other := uuid.New()
	second := env.h.seedOpenTicket(other)
	_, err = env.h.svc.AddCCs(context.Background(), second.ID, []string{target}, false,
		ticket.Actor{UserID: &other, Role: user.RoleUser})
	assert.NoError(t, err, "another requester can still copy the address for the day")
}

// A later malformed request keeps what the earlier failed add spent, and spends
// nothing more.
func TestAddCCs_MalformedAfterAFailedAddKeepsWhatItSpent(t *testing.T) {
	env := newCCEnv(t)
	env.limits.MaxPerTicket = 1
	_, err := env.add(env.staff(), false, "full@external.example")
	require.NoError(t, err)
	req := env.requester()

	_, err = env.add(req, false, "probe1@external.example", "probe2@external.example")
	assert.ErrorIs(t, err, ticket.ErrCCLimit)
	assert.Equal(t, 2, env.hourlySpent(t, env.reporter))
	lookups := env.lookups

	_, err = env.add(req, false, "probe3@external.example", "not an address")
	assert.ErrorIs(t, err, ticket.ErrCCInvalidAddress)
	assert.Equal(t, 2, env.hourlySpent(t, env.reporter), "the malformed request spent nothing")
	assert.Equal(t, lookups, env.lookups, "the malformed request looked nothing up")
}

// A guest's own link is the requester side of a guest's ticket (route 5, WP-11):
// it has no account, so it adds read-and-reply copies that the requester made,
// and removes the rows it added, and no others.
func TestAddCCs_GuestActorAddsReadAndReplyCopies(t *testing.T) {
	env := newCCEnv(t)
	guest := ticket.GuestActor(uuid.Nil)
	out, err := env.add(guest, false, "guest-copy@customer.example")
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.True(t, out[0].Changed)
	row := env.rowFor(t, "guest-copy@customer.example")
	require.Equal(t, "requester", row.AddedBy)
	require.True(t, row.CanReply)
	require.False(t, row.StaffGrant)
	require.False(t, row.UserID.Valid, "an address with no account is an email-only copy")
	require.False(t, row.AddedByUserID.Valid, "a guest has no account to name")
}

func TestRemoveCC_GuestActorRemovesOnlyRowsItAdded(t *testing.T) {
	env := newCCEnv(t)
	guest := ticket.GuestActor(uuid.Nil)
	_, err := env.add(guest, false, "mine@customer.example")
	require.NoError(t, err)
	_, err = env.add(env.staff(), true, "staffs@customer.example")
	require.NoError(t, err)
	mine := env.rowFor(t, "mine@customer.example")
	theirs := env.rowFor(t, "staffs@customer.example")

	require.ErrorIs(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, theirs.ID, guest), ticket.ErrForbidden)
	require.NoError(t, env.h.svc.RemoveCC(context.Background(), env.tk.ID, mine.ID, guest))
	require.Len(t, env.rows(t), 1, "only the guest's own row went")
}

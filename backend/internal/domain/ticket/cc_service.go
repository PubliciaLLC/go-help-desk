package ticket

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/attempt"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// Adding and removing copy recipients (1.3.0, design §3.3 to §3.5). The rules
// that need no database are in cc.go; this file makes the writes, in one
// ticket transaction each, and spends the budgets they are bound by.

// Audit actions for copy recipients. Their fields are on the audit allow-list
// (audit.Redact), and no address is ever written into one.
const (
	AuditActionCCAdded         = "cc_added"
	AuditActionCCRemoved       = "cc_removed"
	AuditActionCCAccessChanged = "cc_access_changed"
)

// CCStaffAddsPerHour is the budget for a staff member's adds, per hour (§3.3).
// Only the staff member's own adds spend it.
const CCStaffAddsPerHour = 60

// Neutral refusals. An address the requester side may not copy gets the same
// answer whatever the reason, so the answer does not reveal who else is copied.
var (
	// ErrCCAddressUnavailable is the neutral 422. The requester side's
	// refusals of an address, and every staff refusal of an address that is
	// not a live account, answer it. The budget unit it spent is not refunded.
	ErrCCAddressUnavailable = errors.New("that address cannot be copied")
	// ErrCCInvalidAddress is a malformed address, a display name, a retired
	// .invalid address or the help desk's own sending address.
	ErrCCInvalidAddress = errors.New("that is not an address that can be copied")
	// ErrCCIsRequester is the requester's own address (409 cc_is_requester).
	ErrCCIsRequester = errors.New("the requester cannot be copied on their own ticket")
	// ErrCCNeedsAccount is the staff answer when the guest position is off and
	// no live account holds the address (422 cc_needs_account).
	ErrCCNeedsAccount = errors.New("no account holds that address and copies to addresses without one are off")
	// ErrCCLimit is the ticket's cap on copies (409 cc_limit).
	ErrCCLimit = errors.New("the ticket has the most copies it can have")
)

// CCRateLimited is a copy budget that ran out (429). RetryAfter is when the
// budget's window ends.
type CCRateLimited struct {
	RetryAfter time.Duration
}

func (e *CCRateLimited) Error() string { return "copy budget used up; try again later" }

// CCRecord is one ticket_ccs row as the domain reads and writes it. UserID is
// null for an email-only row. AddedBy is "requester" or "staff".
type CCRecord struct {
	ID            uuid.UUID
	TicketID      uuid.UUID
	Email         string
	UserID        uuid.NullUUID
	AddedBy       string
	CanReply      bool
	StaffGrant    bool
	AddedByUserID uuid.NullUUID
	CreatedAt     time.Time
}

// CCAddOutcome says what one address of an add did. Changed is false when the
// add wrote nothing: the address was already a copy and nothing was raised.
type CCAddOutcome struct {
	ID      uuid.UUID
	Changed bool
}

// CCLimits are the instance's copy limits. A zero field means no limit, which
// is how the budgets read it (a limit of zero or less allows everything).
type CCLimits struct {
	MaxPerTicket        int
	AddsPerHour         int
	NewPerAddressPerDay int
	// GuestAddsPerDay is the guest side's whole budget for a day, the setting
	// ticket_cc_guest_adds_per_day. One client gets a quarter of it (guestClientShare).
	GuestAddsPerDay int
}

// CCDeps is what the copy writes read and spend. The server wires it once.
//
// The limiters are constructed with a positive nominal limit, because
// ratelimit's Refund reads it: a limiter built with zero refunds nothing. The
// limit each add is held to is the one in Limits, read at the add. Leave a
// budget unset, never a nil limiter: a nil *ratelimit.Limiter in a CCBudget
// field is not a nil interface.
type CCDeps struct {
	// Limits is read at each add, so an administrator's change applies at once.
	// Nil means no limits.
	Limits func(context.Context) CCLimits
	// Hourly is the requester's per-address budget, keyed "cc-add:<user id>".
	Hourly CCBudget
	// Daily is the per-address budget for new copies on the requester side,
	// keyed by the sha256 of the address (stored as "cc-target:<sha256>").
	Daily CCBudget
	// Staff is the staff member's budget, keyed "cc-add-staff:<user id>",
	// CCStaffAddsPerHour an hour.
	Staff CCBudget
	// GuestDay is the guest side's day budget, a day long: the key "all" for
	// the whole guest side and "client:<digest>" for one client's share. A new
	// copy by a guest spends it only when the add commits (copyDays).
	GuestDay CCBudget
	// LookupHolder finds the account holding an address, in any state, or nil
	// when none does. A deleted holder counts as none (O2). Nil means none.
	LookupHolder func(context.Context, string) (*user.User, error)
	// EmailOnlyOK reports whether the guest position allows copies to addresses
	// without an account, for this ticket. Nil means it does not.
	EmailOnlyOK func(context.Context, Ticket) (bool, error)
	// OutsideScope reports whether a staff account copied on the ticket could
	// not see it by scope when it was added (cc_outside_scope). Nil means it
	// is never outside.
	OutsideScope func(context.Context, Ticket, uuid.UUID) (bool, error)
	// SenderAddress is the help desk's own sending address, which may not be a
	// copy. It is read at each add, so a change in the outgoing-mail settings
	// applies at once. Nil means none. A read that fails fails the add.
	SenderAddress func(context.Context) (string, error)
	// AllowedDomains reads allowed_email_domains for the conversion of copies
	// on proof (§2.3). Nil, or an empty list, means unrestricted. A read that
	// fails is an error: the conversion stops, and no copy converts unchecked.
	AllowedDomains func(context.Context) ([]string, error)
}

// CCBudget is one copy budget: what the copy writes spend and give back. The server wires
// a *ratelimit.Limiter; the domain names only the two calls it makes, so it does not import
// the limiter (.claude/CLAUDE.md, "Dependencies point inward").
type CCBudget interface {
	TakeWithLimit(ctx context.Context, key string, limit int) (attempt.Taken, error)
	Refund(ctx context.Context, key string, window time.Time) error
}

// SetCCDeps wires the copy writes. Called once at start-up, before the service
// takes requests.
func (s *Service) SetCCDeps(d CCDeps) { s.cc = d }

// ccRowOf is the tier facts of a stored row.
func ccRowOf(r CCRecord) CCRow {
	return CCRow{Linked: r.UserID.Valid, AddedBy: CCAddedBy(r.AddedBy), CanReply: r.CanReply, StaffGrant: r.StaffGrant}
}

// kindOfRole is the viewer kind an account of the given role acts as.
func kindOfRole(role user.Role) viewer.Kind {
	switch role {
	case user.RoleAdmin:
		return viewer.Admin
	case user.RoleStaff:
		return viewer.Staff
	default:
		return viewer.Requester
	}
}

// ccAccessName is the tier a copy row shows in an audit entry: the tier the row
// has now, which is the tier its own account's current role gives (T4), not the
// tier the acting viewer would get. holder is the account the row names, when
// the caller has it. A linked row whose account is not holder has no tier this
// entry can state, so ok is false and the entry leaves the key out.
func ccAccessName(r CCRecord, holder *user.User) (name string, ok bool) {
	if !r.UserID.Valid {
		return accessName(EffectiveCCAccess(ccRowOf(r), viewer.Requester)), true
	}
	if holder == nil || holder.ID != r.UserID.UUID {
		return "", false
	}
	return accessName(EffectiveCCAccess(ccRowOf(r), kindOfRole(holder.Role))), true
}

// accessName is the audit's name for a tier.
func accessName(t CCTier) string {
	switch t {
	case CCReplyNotes:
		return "reply_notes"
	case CCReply:
		return "reply"
	default:
		return "read"
	}
}

// ccAuditFields is what a copy row shows in an audit entry: its id, its
// account, who added it and its tier. No address.
func ccAuditFields(r CCRecord, holder *user.User, outside bool) map[string]any {
	m := map[string]any{
		"cc_id":          r.ID.String(),
		"cc_added_by":    r.AddedBy,
		"cc_can_reply":   r.CanReply,
		"cc_staff_grant": r.StaffGrant,
	}
	if name, ok := ccAccessName(r, holder); ok {
		m["cc_access"] = name
	}
	if r.UserID.Valid {
		m["cc_user_id"] = r.UserID.UUID.String()
		if holder != nil && holder.ID == r.UserID.UUID {
			m["cc_user_role"] = string(holder.Role)
			m["cc_outside_scope"] = outside
		}
	}
	return m
}

// takeCCUnit spends one unit of a copy budget. A nil limiter allows everything.
// The unit is charged even when the attempt is refused: the store counts a
// refused attempt too, and refundCCUnit gives back a refusal only.
func takeCCUnit(ctx context.Context, l CCBudget, key string, limit int) (attempt.Taken, error) {
	if l == nil {
		return attempt.Taken{Allowed: true}, nil
	}
	t, err := l.TakeWithLimit(ctx, key, limit)
	if err != nil {
		return attempt.Taken{}, fmt.Errorf("counting a copy attempt: %w", err)
	}
	return t, nil
}

// ccUnit is one budget an attempt spends: its limiter, the key it counts under
// and the limit it is held to.
type ccUnit struct {
	budget CCBudget
	key    string
	limit  int
}

// takeCCUnits spends the units an attempt needs, in order. A unit refused stops
// the attempt, and the units this call already spent are given back with it: a
// refused attempt is not charged, as one refused at its first unit never was.
// The units it spent are returned, for a caller that gives them back if the
// add does not commit.
func takeCCUnits(ctx context.Context, units []ccUnit) ([]ccDayUnit, error) {
	var spent []ccDayUnit
	for _, u := range units {
		taken, err := takeCCUnit(ctx, u.budget, u.key, u.limit)
		if err != nil {
			return nil, err
		}
		spent = append(spent, ccDayUnit{budget: u.budget, key: u.key, taken: taken})
		if taken.Allowed {
			continue
		}
		for _, sp := range spent {
			if err := refundCCUnit(ctx, sp.budget, sp.key, sp.taken); err != nil {
				return nil, err
			}
		}
		return nil, &CCRateLimited{RetryAfter: taken.RetryAfter}
	}
	return spent, nil
}

// refundCCUnit gives back a unit the budget refused, or a day unit of an add
// that did not commit (copyDays). No hourly unit is refunded after a lookup:
// one whose address reached a holder lookup stays spent, whatever the add does
// after it, so a probe cannot be priced and then undone.
func refundCCUnit(ctx context.Context, l CCBudget, key string, t attempt.Taken) error {
	if l == nil {
		return nil
	}
	if err := l.Refund(ctx, key, t.Window); err != nil {
		return fmt.Errorf("refunding a refused copy attempt: %w", err)
	}
	return nil
}

// ccPlan is one address of an add, decided and ready to write.
type ccPlan struct {
	row     CCRecord // the row to write; its ID is the new one for a new row
	isNew   bool     // no row for the address or the account existed
	prev    CCRecord // the row as it was, when it existed
	clear   bool     // a staff add that clears the address's opt-out
	day     bool     // a requester's new row: spends the address's day when the add commits
	holder  *user.User
	outside bool
}

// ccDayUnit is one budget unit that an add has taken and not yet seen commit:
// the limiter, the key and the take. It is given back if the add does not commit.
type ccDayUnit struct {
	budget CCBudget
	key    string
	taken  attempt.Taken
}

// AddCCs adds addresses as copy recipients of a ticket, all or nothing (O2). The
// actor must be a person on the requester side or on the staff side, not a copy
// (a copy never adds). Scope is the caller's question: the door has checked
// that the actor may see the ticket. canReply is staff's "Can reply" box; the
// requester side always adds read-and-reply copies.
//
// Every address is checked for syntax before any is looked up or charged, so a
// malformed address refuses the add with nothing spent. Each other address
// spends its hourly unit and then looks up its holder; from that point its hourly
// unit is kept, whatever the add does after it (a cap, a refusal, a later
// address), so the failed add still counts against the requester's budget.
//
// A deadlock retry of the transaction runs planCopies again, so each attempt
// charges the hourly units again. That over-charges, which is the safe direction.
//
// The per-address day is different: a requester's new row takes its day unit
// only after the whole-add checks have passed, inside the transaction, and the
// unit is given back whenever the transaction does not commit. So a failed or
// rolled-back add never uses up an address's day for anyone else.
//
// An address that already has a row changes nothing for the requester. For
// staff it upgrades the row in place and never downgrades it (T3), and the
// outcome says so. Every outcome is in the order of emails.
func (s *Service) AddCCs(ctx context.Context, ticketID uuid.UUID, emails []string, canReply bool, actor Actor) ([]CCAddOutcome, error) {
	if actor.CCID != nil || (actor.UserID == nil && !actor.isGuest()) {
		// A copy never adds. A guest's own link adds as the requester side.
		return nil, ErrForbidden
	}
	if len(emails) == 0 {
		return nil, fmt.Errorf("adding copies: no address given: %w", ErrValidation)
	}
	staff := actor.staffSide()
	var (
		out  []CCAddOutcome
		days = &copyDays{s: s}
	)
	err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		// An earlier attempt that the transaction retried did not commit.
		if err := days.refund(ctx); err != nil {
			return err
		}
		out = nil
		t, err := st.GetByIDForUpdate(ctx, ticketID)
		if err != nil {
			return fmt.Errorf("reading the ticket: %w", err)
		}
		if !staff && !actor.RequesterSide(t) {
			return ErrForbidden
		}
		if s.IsClosed(t) {
			return ErrClosed
		}
		plans, err := s.planCopies(ctx, st, t, emails, canReply, actor, staff, days)
		if err != nil {
			return err
		}
		var added []uuid.UUID
		out, added, err = s.writeCopies(ctx, st, au, t, plans, actor, staff)
		if err != nil {
			return err
		}
		return s.raiseCopiesAdded(ctx, ch, t, actor, added)
	})
	if err != nil {
		// An unknown commit outcome keeps the days spent (fail closed).
		if errors.Is(err, ErrCommitUnknown) {
			return nil, fmt.Errorf("adding copies: %w", err)
		}
		if rerr := days.refund(ctx); rerr != nil {
			return nil, errors.Join(fmt.Errorf("adding copies: %w", err), rerr)
		}
		return nil, fmt.Errorf("adding copies: %w", err)
	}
	return out, nil
}

// CCFieldError says which address of a copy request refused it. Index is the
// address's place in the request's list: the field "cc[n]" on a create, and the
// position in emails on an add. It unwraps to the refusal, so errors.Is still
// names the reason.
type CCFieldError struct {
	Index int
	Err   error
	// Field names the address in the request: "emails[n]" on an add, and
	// "cc[n]" on a create (set by the create).
	Field string
}

func (e *CCFieldError) Error() string { return e.Err.Error() }
func (e *CCFieldError) Unwrap() error { return e.Err }

// ccFieldErr names the address at index i when err is one of its refusals. A
// budget or a database error is returned as it is: it is not the address's fault.
func ccFieldErr(i int, err error) error {
	for _, refusal := range []error{ErrCCInvalidAddress, ErrCCIsRequester, ErrCCAddressUnavailable, ErrCCNeedsAccount} {
		if errors.Is(err, refusal) {
			return &CCFieldError{Index: i, Err: err, Field: fmt.Sprintf("emails[%d]", i)}
		}
	}
	return err
}

// copyDays holds the day units one attempt has taken, one per new requester-side
// copy. They are given back unless the attempt commits, so a create or an add that
// does not commit never uses up an address's day for anyone else.
type copyDays struct {
	s     *Service
	units []ccDayUnit
}

// refund gives back every unit taken so far, forgetting each as it goes, so a second
// call after a failure gives back only what is still owed. It runs even when ctx is
// cancelled (the client hung up): the attempt it gives back for did not commit, and a
// refund that fails on a dead request keeps the address's day spent.
func (d *copyDays) refund(ctx context.Context) error {
	ctx = context.WithoutCancel(ctx)
	for len(d.units) > 0 {
		u := d.units[0]
		if err := refundCCUnit(ctx, u.budget, u.key, u.taken); err != nil {
			return err
		}
		d.units = d.units[1:]
	}
	return nil
}

// planCopies decides every address of one request, in order, and takes the day
// units of its new requester-side copies into days. The syntax of every address
// is checked before any is looked up or charged, so a malformed address refuses
// the request with nothing spent. Nothing is written: writeCopies does that once
// the whole request has passed.
func (s *Service) planCopies(ctx context.Context, st Store, t Ticket, emails []string, canReply bool,
	actor Actor, staff bool, days *copyDays) ([]ccPlan, error) {
	addrs := make([]string, 0, len(emails))
	for i, raw := range emails {
		email, err := normaliseCCAddress(raw)
		if err != nil {
			return nil, &CCFieldError{Index: i, Err: ErrCCInvalidAddress, Field: fmt.Sprintf("emails[%d]", i)}
		}
		addrs = append(addrs, email)
	}
	rows, err := st.ListCCs(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("listing copies: %w", err)
	}
	lim := s.ccLimits(ctx)
	plans := make([]ccPlan, 0, len(addrs))
	for i, email := range addrs {
		p, err := s.planCopy(ctx, st, t, email, rows, canReply, actor, staff, lim)
		if err != nil {
			return nil, ccFieldErr(i, err)
		}
		plans = append(plans, p)
		if p.isNew {
			rows = append(rows, p.row)
		}
	}
	if lim.MaxPerTicket > 0 {
		n, err := st.CountCCs(ctx, t.ID)
		if err != nil {
			return nil, fmt.Errorf("counting copies: %w", err)
		}
		newRows := 0
		for _, p := range plans {
			if p.isNew {
				newRows++
			}
		}
		if n+newRows > lim.MaxPerTicket {
			return nil, ErrCCLimit
		}
	}
	// The whole request has passed its checks: now the addresses' days are taken.
	// A guest's new copy also takes the guest side's day, once the add is known
	// to commit or not (copyDays): a refused attempt never spends it.
	for i, p := range plans {
		if !p.day {
			continue
		}
		key := addressDigest(p.row.Email)
		taken, err := takeCCUnit(ctx, s.cc.Daily, key, lim.NewPerAddressPerDay)
		if err != nil {
			return nil, err
		}
		if !taken.Allowed {
			// Neutral, not a 429: a 429 would say others copy this address. The
			// neutral answer hides the day from a single-address add only; an add that
			// names a second address refused before the days shows that this one passed
			// its own checks (DESIGN, Residuals). The refused unit is not spent.
			if err := refundCCUnit(ctx, s.cc.Daily, key, taken); err != nil {
				return nil, err
			}
			return nil, &CCFieldError{Index: i, Err: ErrCCAddressUnavailable, Field: fmt.Sprintf("emails[%d]", i)}
		}
		days.units = append(days.units, ccDayUnit{budget: s.cc.Daily, key: key, taken: taken})
		if actor.isGuest() {
			spent, err := takeCCUnits(ctx, guestDayUnits(s.cc.GuestDay, actor, lim))
			if err != nil {
				return nil, err
			}
			days.units = append(days.units, spent...)
		}
	}
	return plans, nil
}

// guestDayUnits are the guest side's day units for one new copy: the whole
// guest side's, and the client's share of it.
func guestDayUnits(budget CCBudget, actor Actor, lim CCLimits) []ccUnit {
	return []ccUnit{
		{budget, "all", lim.GuestAddsPerDay},
		// A key-less guest actor shares the one "client:" share (fails closed).
		{budget, "client:" + actor.ClientKey, guestClientShare(lim.GuestAddsPerDay)},
	}
}

// guestClientShare is one client's part of the guest side's day: a quarter of
// it, never less than one. It is smaller than the whole whenever the whole is at
// least two, so one client cannot take the guest side's day alone. A limit of
// zero or less means no limit, as everywhere else.
func guestClientShare(global int) int {
	if global <= 0 {
		return 0
	}
	if share := global / 4; share > 0 {
		return share
	}
	return 1
}

// writeCopies writes the planned addresses in order, and returns what each did
// and the ids of the rows it created. An upgrade in place creates none.
func (s *Service) writeCopies(ctx context.Context, st Store, au audit.Store, t Ticket, plans []ccPlan,
	actor Actor, staff bool) ([]CCAddOutcome, []uuid.UUID, error) {
	out := make([]CCAddOutcome, 0, len(plans))
	var added []uuid.UUID
	for _, p := range plans {
		changed, err := s.writeCopy(ctx, st, au, t, p, actor, staff)
		if err != nil {
			return nil, nil, err
		}
		id := p.row.ID
		if !p.isNew {
			id = p.prev.ID
		} else if changed {
			added = append(added, p.row.ID)
		}
		out = append(out, CCAddOutcome{ID: id, Changed: changed})
	}
	return out, added, nil
}

// raiseCopiesAdded announces the copies one change created (B1, design §3.4): one
// ticket.cc_added event on the ticket, carrying the new rows, and nothing when
// it created none. The requester is told unless the copy was added from their
// own signed-in session; a guest's link tells them, since a leaked link is the
// case the notice is for (D13). The notice carries no guest link of its own: a
// mail that minted one would rotate the guest's live link, the one that made the
// add (the notice is a notice, and a guest asks for a fresh link when they want
// one).
func (s *Service) raiseCopiesAdded(ctx context.Context, ch *notification.Changes, t Ticket, actor Actor, added []uuid.UUID) error {
	if len(added) == 0 {
		return nil
	}
	ev := raiseOn(t, actor, time.Now())
	ev.Kinds = []notification.EventType{notification.EventTicketCCAdded}
	ev.CCAdded = added
	if notify, guest := requesterCopyNotice(t, actor); notify {
		addr, err := s.requesterAddress(ctx, t)
		if err != nil {
			return err
		}
		ev.Recipient = addr
		ev.CCNotifyRequester, ev.CCRequesterGuest = true, guest
	}
	ch.Raise(ev)
	return nil
}

// requesterCopyNotice is the notice an add of copies sends the requester, at
// creation or later: whether they are told, and whether as a guest, who is sent
// the request page rather than a sign-in link.
func requesterCopyNotice(t Ticket, actor Actor) (notify, guest bool) {
	notify = copyAddNotifiesRequester(t, actor)
	return notify, notify && hasGuestRecipient(t)
}

// copyAddNotifiesRequester is whether an add of copies tells the requester: every
// add except one the requester makes from their own signed-in session.
func copyAddNotifiesRequester(t Ticket, actor Actor) bool {
	return actor.UserID == nil || t.ReporterUserID == nil || *t.ReporterUserID != *actor.UserID
}

// planCopy decides one normalised address. It spends the requester's or staff's
// hourly unit, then the holder lookup runs, and any later budget spent is kept.
// A refusal is the error it names: the neutral 422 for an address the requester
// side may not copy, and a budget refusal is CCRateLimited.
func (s *Service) planCopy(ctx context.Context, st Store, t Ticket, email string, rows []CCRecord, canReply bool,
	actor Actor, staff bool, lim CCLimits) (ccPlan, error) {
	units := []ccUnit{{s.cc.Hourly, actor.budgetKey(t), lim.AddsPerHour}}
	if staff {
		units = []ccUnit{{s.cc.Staff, actor.budgetKey(t), CCStaffAddsPerHour}}
	}
	if actor.isGuest() {
		// A guest is also counted under the client address, since the guest
		// address is free to mint (WP-11b addendum 2). A guest with no client key
		// shares the one "ip:" bucket: it fails closed, never unlimited (addendum 5(b)).
		units = append(units, ccUnit{s.cc.Hourly, "ip:" + actor.ClientKey, lim.AddsPerHour})
	}
	if _, err := takeCCUnits(ctx, units); err != nil {
		return ccPlan{}, err
	}

	holder, err := s.lookupHolder(ctx, email)
	if err != nil {
		return ccPlan{}, err
	}
	var linkedID uuid.NullUUID
	if holder != nil && holder.DeletedAt == nil {
		linkedID = uuid.NullUUID{UUID: holder.ID, Valid: true}
	}

	// A row for the address, or for the account under another address (its
	// address changed after it was copied), is already there: nothing new.
	if prev, ok := findCopy(rows, email, linkedID); ok {
		p := ccPlan{row: prev, prev: prev, holder: holder}
		if staff {
			p.row.StaffGrant = true
			// A new account's row is stored with can_reply true and the box is
			// ignored for it (§2.7a). On a re-add the stored row decides, and the
			// box can only upgrade it: an unticked box leaves a read-only row
			// (a converted T2 copy, or an email-only row that took the address)
			// read-only, and a re-add never downgrades a row (S1, r2).
			p.row.CanReply = prev.CanReply || canReply
		}
		return p, nil
	}

	optedOut, err := st.IsCCOptedOut(ctx, t.ID, email)
	if err != nil {
		return ccPlan{}, fmt.Errorf("reading copy opt-out: %w", err)
	}
	requesterAddr, err := s.requesterAddress(ctx, t)
	if err != nil {
		return ccPlan{}, err
	}
	emailOnly := false
	if s.cc.EmailOnlyOK != nil {
		// A position that cannot be read fails the add: it is not "no copy".
		emailOnly, err = s.cc.EmailOnlyOK(ctx, t)
		if err != nil {
			return ccPlan{}, fmt.Errorf("reading whether email-only copies are allowed: %w", err)
		}
	}
	sender := ""
	if s.cc.SenderAddress != nil {
		sender, err = s.cc.SenderAddress(ctx)
		if err != nil {
			return ccPlan{}, fmt.Errorf("reading the sending address: %w", err)
		}
	}
	verdict := CheckCCAdd(CCAddInput{
		Address:        email,
		Holder:         holder,
		RequesterEmail: requesterAddr,
		SenderAddress:  sender,
		OptedOut:       optedOut,
		StaffSide:      staff,
		EmailOnlyOK:    emailOnly,
	})
	switch verdict.Refusal {
	case CCAccepted:
	case CCRefusedInvalid:
		return ccPlan{}, ErrCCInvalidAddress
	case CCRefusedIsRequester:
		return ccPlan{}, ErrCCIsRequester
	case CCRefusedOptedOut, CCRefusedService:
		return ccPlan{}, ErrCCAddressUnavailable
	case CCRefusedNoAccount:
		if staff {
			return ccPlan{}, ErrCCNeedsAccount
		}
		return ccPlan{}, ErrCCAddressUnavailable
	default:
		return ccPlan{}, fmt.Errorf("deciding a copy: unknown refusal %d", verdict.Refusal)
	}

	p := ccPlan{isNew: true, clear: verdict.ClearOptOut, holder: holder, day: !staff}
	p.row = CCRecord{
		ID:            uuid.New(),
		TicketID:      t.ID,
		Email:         email,
		UserID:        verdict.userIDNull(),
		AddedByUserID: actorAccount(actor),
		CreatedAt:     time.Now(),
	}
	if staff {
		p.row.AddedBy = string(AddedByStaff)
		p.row.StaffGrant = true
		p.row.CanReply = canReply || p.row.UserID.Valid
	} else {
		p.row.AddedBy = string(AddedByRequester)
		p.row.CanReply = true
	}
	return p, nil
}

// writeCopy writes one planned address and audits what it changed. It returns
// whether anything was written. The scope a new linked copy is audited with is
// read here, not while planning: a create plans before its ticket exists.
func (s *Service) writeCopy(ctx context.Context, st Store, au audit.Store, t Ticket, p ccPlan, actor Actor, staff bool) (bool, error) {
	if p.isNew && p.row.UserID.Valid && p.holder != nil {
		outside, err := s.outsideScope(ctx, t, p.holder)
		if err != nil {
			return false, err
		}
		p.outside = outside
	}
	if !staff {
		if !p.isNew {
			return false, nil
		}
		inserted, err := st.InsertCC(ctx, p.row)
		if err != nil {
			return false, fmt.Errorf("adding a copy: %w", err)
		}
		if !inserted {
			return false, nil
		}
		return true, s.auditCC(ctx, au, t, actor, AuditActionCCAdded, nil,
			ccAuditFields(p.row, p.holder, p.outside))
	}
	changed, err := st.UpsertCC(ctx, p.row)
	if err != nil {
		return false, fmt.Errorf("adding a copy: %w", err)
	}
	if p.clear {
		if _, err := st.ClearCCOptOut(ctx, t.ID, p.row.Email); err != nil {
			return false, fmt.Errorf("clearing copy opt-out: %w", err)
		}
	}
	if !changed {
		return false, nil
	}
	if p.isNew {
		return true, s.auditCC(ctx, au, t, actor, AuditActionCCAdded, nil,
			ccAuditFields(p.row, p.holder, p.outside))
	}
	before := map[string]any{
		"cc_id":          p.prev.ID.String(),
		"cc_can_reply":   p.prev.CanReply,
		"cc_staff_grant": p.prev.StaffGrant,
	}
	if name, ok := ccAccessName(p.prev, p.holder); ok {
		before["cc_access"] = name
	}
	after := map[string]any{
		"cc_id":          p.row.ID.String(),
		"cc_can_reply":   p.row.CanReply,
		"cc_staff_grant": p.row.StaffGrant,
	}
	if name, ok := ccAccessName(p.row, p.holder); ok {
		after["cc_access"] = name
	}
	return true, s.auditCC(ctx, au, t, actor, AuditActionCCAccessChanged, before, after)
}

// RemoveCC removes one copy row. The requester side removes the rows it added,
// staff in scope remove any, and a copy removes only itself (Remove me). A copy
// that removes itself also records an opt-out for its address: the requester
// side may not add the address back, and staff may.
func (s *Service) RemoveCC(ctx context.Context, ticketID, ccID uuid.UUID, actor Actor) error {
	return s.atomic.InTx(ctx, func(st Store, au audit.Store, _ *notification.Changes) error {
		t, err := st.GetByIDForUpdate(ctx, ticketID)
		if err != nil {
			return fmt.Errorf("reading the ticket: %w", err)
		}
		rows, err := st.ListCCs(ctx, ticketID)
		if err != nil {
			return fmt.Errorf("listing copies: %w", err)
		}
		var row *CCRecord
		for i := range rows {
			if rows[i].ID == ccID {
				row = &rows[i]
				break
			}
		}
		if row == nil {
			return ErrNotFound
		}
		self := actor.CCID != nil && *actor.CCID == ccID
		var (
			by     CCRemover
			byName string
		)
		switch {
		case actor.CCID != nil:
			by, byName = RemoveByCopy, "copy"
		case actor.staffSide():
			by, byName = RemoveByStaff, "staff"
		case actor.RequesterSide(t):
			by, byName = RemoveByRequester, "requester"
		default:
			return ErrForbidden
		}
		if !CCMayRemove(by, ccRowOf(*row), self) {
			return ErrForbidden
		}
		ok, err := st.DeleteCC(ctx, ticketID, ccID)
		if err != nil {
			return fmt.Errorf("removing a copy: %w", err)
		}
		if !ok {
			return ErrNotFound
		}
		if by == RemoveByCopy {
			if err := st.AddCCOptOut(ctx, ticketID, row.Email); err != nil {
				return fmt.Errorf("recording copy opt-out: %w", err)
			}
		}
		var holder *user.User
		if row.UserID.Valid {
			if holder, err = s.lookupHolder(ctx, row.Email); err != nil {
				return err
			}
			// The address may belong to another account now. Only the row's own
			// account is read for scope (N2).
			if holder != nil && holder.ID != row.UserID.UUID {
				holder = nil
			}
		}
		outside := false
		if holder != nil {
			if outside, err = s.outsideScope(ctx, t, holder); err != nil {
				return err
			}
		}
		before := ccAuditFields(*row, holder, outside)
		return s.auditCC(ctx, au, t, actor, AuditActionCCRemoved, before, map[string]any{"cc_removed_by": byName})
	})
}

// auditCC writes one copy entry on the ticket, as the actor.
func (s *Service) auditCC(ctx context.Context, au audit.Store, t Ticket, actor Actor, action string, before, after map[string]any) error {
	if err := au.Create(ctx, auditEntry(actor.UserID, "ticket", t.ID, action, before, after)); err != nil {
		return fmt.Errorf("auditing %s: %w", action, err)
	}
	return nil
}

// ccLimits reads the copy limits, or none when they are not wired.
func (s *Service) ccLimits(ctx context.Context) CCLimits {
	if s.cc.Limits == nil {
		return CCLimits{}
	}
	return s.cc.Limits(ctx)
}

func (s *Service) lookupHolder(ctx context.Context, email string) (*user.User, error) {
	if s.cc.LookupHolder == nil {
		return nil, nil
	}
	h, err := s.cc.LookupHolder(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("finding the account for a copy: %w", err)
	}
	return h, nil
}

// requesterAddress is the requester's own address, which may not be a copy.
func (s *Service) requesterAddress(ctx context.Context, t Ticket) (string, error) {
	if t.GuestEmail != nil {
		return *t.GuestEmail, nil
	}
	if t.ReporterUserID == nil || s.userEmail == nil {
		return "", nil
	}
	email, err := s.userEmail(ctx, *t.ReporterUserID)
	if errors.Is(err, user.ErrNotFound) {
		// A requester account that was deleted has no address to mail. The copy
		// add still goes on, and no notice is sent to it.
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the requester's address: %w", err)
	}
	return email, nil
}

func (s *Service) outsideScope(ctx context.Context, t Ticket, holder *user.User) (bool, error) {
	if s.cc.OutsideScope == nil || (holder.Role != user.RoleStaff && holder.Role != user.RoleAdmin) {
		return false, nil
	}
	out, err := s.cc.OutsideScope(ctx, t, holder.ID)
	if err != nil {
		return false, fmt.Errorf("deciding a copy's scope: %w", err)
	}
	return out, nil
}

// findCopy finds the row for an address, or the row of the account when it
// has one under another address.
func findCopy(rows []CCRecord, email string, account uuid.NullUUID) (CCRecord, bool) {
	for _, r := range rows {
		if r.Email == email || (account.Valid && r.UserID == account) {
			return r, true
		}
	}
	return CCRecord{}, false
}

// addressDigest is the rate-limit key's form of an address: a hash, so the
// counter table never holds an address.
func addressDigest(email string) string {
	h := sha256.Sum256([]byte(email))
	return hex.EncodeToString(h[:])
}

// actorAccount is the account an actor acts as, null for a guest's link.
func actorAccount(a Actor) uuid.NullUUID {
	if a.UserID == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *a.UserID, Valid: true}
}

// CopiesOf lists the copy rows of a ticket, as the store gives them. What of
// them a viewer may see is the caller's decision.
func (s *Service) CopiesOf(ctx context.Context, ticketID uuid.UUID) ([]CCRecord, error) {
	rows, err := s.store.ListCCs(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("listing copies: %w", err)
	}
	return rows, nil
}

// CopyAccessName is the tier a copy row gives on its ticket, as an audit entry and
// a copy list name it: "read", "reply" or "reply_notes". holder is the account
// the row names, when the caller has it; ok is false for a linked row whose
// account is not holder, which has no tier this can state.
func CopyAccessName(r CCRecord, holder *user.User) (name string, ok bool) {
	return ccAccessName(r, holder)
}

// CopyTierName is the name of a tier a viewer holds on a ticket (the CC access
// of the viewer's own row).
func CopyTierName(t CCTier) string { return accessName(t) }

// CopyRemovableByRequester is whether the requester side may remove the row: the
// rows it added.
func CopyRemovableByRequester(r CCRecord) bool {
	return CCMayRemove(RemoveByRequester, ccRowOf(r), false)
}

// userIDNull is the linked account of a verdict, null for an email-only copy.
func (v CCAddVerdict) userIDNull() uuid.NullUUID {
	if v.UserID == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *v.UserID, Valid: true}
}

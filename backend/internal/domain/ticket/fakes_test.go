package ticket_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// In-memory doubles for the four interfaces ticket.Service depends on.
//
// The service talks only to interfaces, so none of this needs a database — the
// package had 7.4% coverage not because it was hard to test but because nothing
// had been written. Every double carries an error-injection field so a test can
// make one specific call fail and assert what the service does about it, which
// is the only way to reach the error paths that matter.

// errStoreDown stands in for a transient infrastructure failure.
var errStoreDown = errors.New("connection reset by peer")

// errNotFound is what the doubles return for a miss.
var errNotFound = errors.New("not found")

// ── ticket store ─────────────────────────────────────────────────────────────

type fakeStore struct {
	forUpdateReads    int
	sweepCutoffs      []time.Time // cutoffs passed to DeleteExpiredIdempotencyKeys
	ctiUpdates        int         // UpdateCTI calls that wrote
	lockOrder         []uuid.UUID // ids passed to GetByIDForUpdate, in order
	attachmentCreates int

	countedFilters   []ticket.Filter // filters passed to CountFiltered
	countFiltered    int64
	errCountFiltered error

	volumeCalls []volumeCall // calls to VolumeByDay
	volumeDays  []ticket.DayVolume
	errVolume   error

	guestTokens       map[string]guestTokenRow
	errGuestToken     error
	guestTokenCreates int // total CreateGuestToken calls, across rotations

	// onRead rewrites what a read returns, so a test can tell a value that came
	// back from the store apart from the identical-looking one the caller
	// already had in hand.
	onRead func(ticket.Ticket) ticket.Ticket

	// followers[ticket][user]; notPeople are accounts IsAssignableUser refuses
	// (a service account, a requester). See followers_test.go.
	followers map[uuid.UUID]map[uuid.UUID]time.Time
	notPeople map[uuid.UUID]bool
	// archivedGroups are groups IsAssignableGroup refuses (archived, S-4).
	archivedGroups map[uuid.UUID]bool
	// notRequesters are accounts IsRequesterUser refuses (#857): the same
	// rule as LookupRequesterByID.
	notRequesters map[uuid.UUID]bool
	// requesterWrites counts UpdateRequester calls, so a test can see a no-op
	// wrote nothing.
	requesterWrites int
	// vanishedCCs are copy rows DeleteCC reports already gone, as a concurrent
	// merge leaves them; errDeleteCC makes DeleteCC fail.
	vanishedCCs map[uuid.UUID]bool
	errDeleteCC error

	tickets map[uuid.UUID]ticket.Ticket
	// attachments are the rows GetAttachmentByID finds.
	attachments map[uuid.UUID]ticket.Attachment
	replies     map[uuid.UUID][]ticket.Reply
	history     []ticket.StatusHistoryEntry
	links       map[uuid.UUID][]ticket.TicketLink
	seq         int64

	// Call counters, so a test can assert an operation did not write.
	creates        int
	updates        int
	replyCreates   int
	historyCreates int

	// SLA records, in insertion order, and the policy each priority matches.
	// The unique-current rule of the real table is enforced in StartSLARecord.
	// slaPolicies maps a priority to the policy MatchSLAPolicy returns for it;
	// a priority with no entry matches none.
	slaRecords  []fakeSLARecord
	slaPolicies map[ticket.Priority]uuid.UUID
	// matchSLA, when set, decides the match instead (a test that needs the
	// category to matter); slaPolicies ignores it.
	matchSLA func(p ticket.Priority, categoryID uuid.UUID) *uuid.UUID

	// Injectable failures.
	errUpdate        error
	errCreate        error
	errCreateReply   error
	errGetByID       error
	errNextSeq       error
	errCreateHistory error
	errCreateLink    error

	errCreateAttachment error

	// deletedUsers are accounts UserExists reports gone.
	deletedUsers map[uuid.UUID]bool

	// ccLinks are the copy rows LinkedCCFor finds, by ticket and account.
	ccLinks     map[ccLinkKey]ticket.LinkedCC
	ccLinkCalls int
	errLinkedCC error

	// ccs are the copy rows per ticket, in insertion order, and optOuts the
	// addresses that removed themselves from a ticket, keyed by ticket.
	ccs     map[uuid.UUID][]ticket.CCRecord
	optOuts map[uuid.UUID]map[string]bool

	// idem are the Idempotency-Key claims, by account, door and key.
	idem map[idemKey]ticket.IdempotencyRecord
}

type idemKey struct {
	user       uuid.UUID
	scope, key string
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		tickets: make(map[uuid.UUID]ticket.Ticket),
		replies: make(map[uuid.UUID][]ticket.Reply),
		links:   make(map[uuid.UUID][]ticket.TicketLink),
		ccLinks: make(map[ccLinkKey]ticket.LinkedCC),
		ccs:     make(map[uuid.UUID][]ticket.CCRecord),
		optOuts: make(map[uuid.UUID]map[string]bool),
		idem:    make(map[idemKey]ticket.IdempotencyRecord),
	}
}

// ClaimIdempotencyKey is the real store's ON CONFLICT DO NOTHING: false when the
// key is already there.
func (f *fakeStore) ClaimIdempotencyKey(_ context.Context, c ticket.IdempotencyClaim, ticketID uuid.UUID, replyID *uuid.UUID) (bool, error) {
	if f.idem == nil {
		f.idem = map[idemKey]ticket.IdempotencyRecord{}
	}
	k := idemKey{c.UserID, c.Scope, c.Key}
	if _, taken := f.idem[k]; taken {
		return false, nil
	}
	f.idem[k] = ticket.IdempotencyRecord{Hash: c.Hash, TicketID: ticketID, ReplyID: replyID}
	return true, nil
}

func (f *fakeStore) GetIdempotencyKey(_ context.Context, userID uuid.UUID, scope, key string) (ticket.IdempotencyRecord, bool, error) {
	rec, ok := f.idem[idemKey{userID, scope, key}]
	return rec, ok, nil
}

func (f *fakeStore) GetReplyByID(_ context.Context, id uuid.UUID) (ticket.Reply, error) {
	for _, rs := range f.replies {
		for _, r := range rs {
			if r.ID == id {
				return r, nil
			}
		}
	}
	return ticket.Reply{}, errNotFound
}

func (f *fakeStore) DeleteExpiredIdempotencyKeys(_ context.Context, cutoff time.Time) (int64, error) {
	f.sweepCutoffs = append(f.sweepCutoffs, cutoff)
	return 0, nil
}

func (f *fakeStore) seed(t ticket.Ticket) { f.tickets[t.ID] = t }

// ccLinkKey names one account's copy row on one ticket.
type ccLinkKey struct{ ticketID, userID uuid.UUID }

// LinkedCCFor answers from ccLinks and counts the call, so a test can assert
// that Access did not ask for a copy row it had no need of.
func (f *fakeStore) LinkedCCFor(_ context.Context, ticketID, userID uuid.UUID) (ticket.LinkedCC, bool, error) {
	f.ccLinkCalls++
	if f.errLinkedCC != nil {
		return ticket.LinkedCC{}, false, f.errLinkedCC
	}
	l, ok := f.ccLinks[ccLinkKey{ticketID, userID}]
	return l, ok, nil
}

// ── copy recipients (ticket_ccs and ticket_cc_optouts) ────────────────────────

// InsertCC adds a copy row unless the ticket already has one for the address or
// for the account: the requester's add, which can never change a row.
func (f *fakeStore) InsertCC(_ context.Context, c ticket.CCRecord) (bool, error) {
	for _, r := range f.ccs[c.TicketID] {
		if r.Email == c.Email || (c.UserID.Valid && r.UserID == c.UserID) {
			return false, nil
		}
	}
	f.ccs[c.TicketID] = append(f.ccs[c.TicketID], c)
	return true, nil
}

// UpsertCC adds a copy row, or raises the flags of the row the address already
// has. It never lowers a flag and never changes the row's account or added_by,
// and it reports whether a flag went up.
func (f *fakeStore) UpsertCC(_ context.Context, c ticket.CCRecord) (bool, error) {
	rows := f.ccs[c.TicketID]
	for i, r := range rows {
		if r.Email != c.Email {
			continue
		}
		changed := (c.CanReply && !r.CanReply) || (c.StaffGrant && !r.StaffGrant)
		rows[i].CanReply = r.CanReply || c.CanReply
		rows[i].StaffGrant = r.StaffGrant || c.StaffGrant
		return changed, nil
	}
	for _, r := range rows {
		if c.UserID.Valid && r.UserID == c.UserID {
			return false, errors.New("ticket_ccs_ticket_user: an account is already on this ticket")
		}
	}
	f.ccs[c.TicketID] = append(rows, c)
	return true, nil
}

func (f *fakeStore) ListCCs(_ context.Context, ticketID uuid.UUID) ([]ticket.CCRecord, error) {
	return append([]ticket.CCRecord(nil), f.ccs[ticketID]...), nil
}

func (f *fakeStore) CountCCs(_ context.Context, ticketID uuid.UUID) (int, error) {
	return len(f.ccs[ticketID]), nil
}

func (f *fakeStore) DeleteCC(_ context.Context, ticketID, ccID uuid.UUID) (bool, error) {
	if f.errDeleteCC != nil {
		return false, f.errDeleteCC
	}
	if f.vanishedCCs[ccID] {
		return false, nil
	}
	rows := f.ccs[ticketID]
	for i, r := range rows {
		if r.ID == ccID {
			f.ccs[ticketID] = append(rows[:i:i], rows[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeStore) AddCCOptOut(_ context.Context, ticketID uuid.UUID, email string) error {
	if f.optOuts[ticketID] == nil {
		f.optOuts[ticketID] = map[string]bool{}
	}
	f.optOuts[ticketID][email] = true
	return nil
}

func (f *fakeStore) IsCCOptedOut(_ context.Context, ticketID uuid.UUID, email string) (bool, error) {
	return f.optOuts[ticketID][email], nil
}

func (f *fakeStore) ClearCCOptOut(_ context.Context, ticketID uuid.UUID, email string) (bool, error) {
	had := f.optOuts[ticketID][email]
	delete(f.optOuts[ticketID], email)
	return had, nil
}

// ── SLA records (the re-match's four store methods) ──────────────────────────

// fakeSLARecord is one sla_records row as far as the re-match can see it.
type fakeSLARecord struct {
	id, ticketID, policyID uuid.UUID
	startedAt              *time.Time
	pausedBase             int64
	facts                  ticket.SLAFacts
	supersededAt           *time.Time
}

// errSecondCurrentSLARecord stands in for the sla_records_current_idx violation.
var errSecondCurrentSLARecord = errors.New("duplicate key value violates unique constraint \"sla_records_current_idx\"")

// seedSLARecord adds a current record for a ticket and returns its id.
func (f *fakeStore) seedSLARecord(ticketID, policyID uuid.UUID, startedAt *time.Time, pausedBase int64, facts ticket.SLAFacts) uuid.UUID {
	r := fakeSLARecord{id: uuid.New(), ticketID: ticketID, policyID: policyID, startedAt: startedAt, pausedBase: pausedBase, facts: facts}
	f.slaRecords = append(f.slaRecords, r)
	return r.id
}

// slaRows returns every record a ticket has had, oldest first.
func (f *fakeStore) slaRows(ticketID uuid.UUID) []fakeSLARecord {
	var out []fakeSLARecord
	for _, r := range f.slaRecords {
		if r.ticketID == ticketID {
			out = append(out, r)
		}
	}
	return out
}

func (f *fakeStore) CurrentSLARecordForUpdate(_ context.Context, ticketID uuid.UUID) (*ticket.SLARecordState, error) {
	for _, r := range f.slaRecords {
		if r.ticketID == ticketID && r.supersededAt == nil {
			return &ticket.SLARecordState{
				ID: r.id, PolicyID: r.policyID, StartedAt: r.startedAt,
				PausedSecondsAtStart: r.pausedBase, Facts: r.facts,
			}, nil
		}
	}
	return nil, nil
}

func (f *fakeStore) LatestSupersededSLARecord(_ context.Context, ticketID uuid.UUID) (*ticket.SLARecordState, error) {
	var best *fakeSLARecord
	for i, r := range f.slaRecords {
		if r.ticketID != ticketID || r.supersededAt == nil {
			continue
		}
		if best == nil || !r.supersededAt.Before(*best.supersededAt) {
			best = &f.slaRecords[i]
		}
	}
	if best == nil {
		return nil, nil
	}
	return &ticket.SLARecordState{
		ID: best.id, PolicyID: best.policyID, StartedAt: best.startedAt,
		PausedSecondsAtStart: best.pausedBase, Facts: best.facts,
	}, nil
}

func (f *fakeStore) MatchSLAPolicy(_ context.Context, p ticket.Priority, categoryID uuid.UUID) (*uuid.UUID, error) {
	if f.matchSLA != nil {
		return f.matchSLA(p, categoryID), nil
	}
	if id, ok := f.slaPolicies[p]; ok {
		return &id, nil
	}
	return nil, nil
}

func (f *fakeStore) SupersedeSLARecord(_ context.Context, id uuid.UUID, at time.Time) error {
	for i, r := range f.slaRecords {
		if r.id == id && r.supersededAt == nil {
			r.supersededAt = &at
			f.slaRecords[i] = r
			return nil
		}
	}
	return errNotFound
}

// The three writes a staff reply and a resolution make. The harness's SLA
// service is a fake, so only the targets and the calls matter.
func (f *fakeStore) SLAPolicyTargets(context.Context, uuid.UUID) (int, int, error) {
	return 60, 120, nil
}
func (f *fakeStore) SetSLAFirstResponse(context.Context, uuid.UUID, time.Time, int64, int64) error {
	return nil
}
func (f *fakeStore) SetSLAResolvedAndFirstResponse(context.Context, uuid.UUID, time.Time, int64, int64, int64) error {
	return nil
}

func (f *fakeStore) StartSLARecord(_ context.Context, r ticket.SLARecordStart) error {
	for _, existing := range f.slaRecords {
		if existing.ticketID == r.TicketID && existing.supersededAt == nil {
			return errSecondCurrentSLARecord
		}
	}
	f.slaRecords = append(f.slaRecords, fakeSLARecord{
		id: r.ID, ticketID: r.TicketID, policyID: r.PolicyID,
		startedAt: r.StartedAt, pausedBase: r.PausedSecondsAtStart, facts: r.Facts,
	})
	return nil
}

// StampSLACrossings applies the real statement's rules to the fake's records:
// a column is set only while it is nil and its target is outstanding, and an
// at-risk stamp only for a target that is not breached, this call included.
func (f *fakeStore) StampSLACrossings(_ context.Context, id uuid.UUID, s ticket.SLAStampRequest) (ticket.SLAStamped, error) {
	for i := range f.slaRecords {
		r := &f.slaRecords[i]
		if r.id != id || r.supersededAt != nil {
			continue
		}
		var got ticket.SLAStamped
		fact := &r.facts
		at := s.At
		set := func(col **time.Time, want, ok bool) bool {
			if !want || !ok || *col != nil {
				return false
			}
			*col = &at
			return true
		}
		respOpen := fact.FirstResponseAt == nil && fact.ResponseBreachedAt == nil
		resOpen := fact.ResolvedAt == nil && fact.ResolutionBreachedAt == nil
		got.ResponseAtRisk = set(&fact.ResponseAtRiskAt, s.ResponseAtRisk, respOpen && !s.ResponseBreach)
		got.ResolutionAtRisk = set(&fact.ResolutionAtRiskAt, s.ResolutionAtRisk, resOpen && !s.ResolutionBreach)
		got.ResponseBreach = set(&fact.ResponseBreachedAt, s.ResponseBreach, respOpen)
		got.ResolutionBreach = set(&fact.ResolutionBreachedAt, s.ResolutionBreach, resOpen)
		return got, nil
	}
	return ticket.SLAStamped{}, ticket.ErrSLARecordSuperseded
}

func (f *fakeStore) Create(_ context.Context, t ticket.Ticket) error {
	if f.errCreate != nil {
		return f.errCreate
	}
	f.creates++
	f.tickets[t.ID] = t
	return nil
}

// GetByIDForUpdate is the same read; there is no locking to simulate in a map,
// and the property the lock provides — that lifecycle writes recompute from the
// row they are about to overwrite — is exercised against real Postgres in
// internal/database, where a fake would only assert that a reimplementation
// agrees with itself.
func (f *fakeStore) GetByIDForUpdate(ctx context.Context, id uuid.UUID) (ticket.Ticket, error) {
	f.forUpdateReads++
	f.lockOrder = append(f.lockOrder, id)
	return f.GetByID(ctx, id)
}

func (f *fakeStore) GetByID(_ context.Context, id uuid.UUID) (ticket.Ticket, error) {
	if f.errGetByID != nil {
		return ticket.Ticket{}, f.errGetByID
	}
	t, ok := f.tickets[id]
	if !ok {
		return ticket.Ticket{}, errNotFound
	}
	if f.onRead != nil {
		t = f.onRead(t)
	}
	return t, nil
}

func (f *fakeStore) GetByTrackingNumber(_ context.Context, tn ticket.TrackingNumber) (ticket.Ticket, error) {
	for _, t := range f.tickets {
		if t.TrackingNumber == tn {
			return t, nil
		}
	}
	return ticket.Ticket{}, errNotFound
}

func (f *fakeStore) Update(_ context.Context, t ticket.Ticket) error {
	if f.errUpdate != nil {
		return f.errUpdate
	}
	f.updates++
	f.tickets[t.ID] = t
	return nil
}

func (f *fakeStore) UpdateCTI(_ context.Context, id, categoryID uuid.UUID, typeID, itemID *uuid.UUID) error {
	t, ok := f.tickets[id]
	if !ok {
		return errNotFound
	}
	t.CategoryID, t.TypeID, t.ItemID = categoryID, typeID, itemID
	f.tickets[id] = t
	f.ctiUpdates++
	return nil
}

func (f *fakeStore) NextSeq(_ context.Context) (int64, error) {
	if f.errNextSeq != nil {
		return 0, f.errNextSeq
	}
	f.seq++
	return f.seq, nil
}

func (f *fakeStore) CreateReply(_ context.Context, r ticket.Reply) error {
	if f.errCreateReply != nil {
		return f.errCreateReply
	}
	f.replyCreates++
	f.replies[r.TicketID] = append(f.replies[r.TicketID], r)
	return nil
}

func (f *fakeStore) ListReplies(_ context.Context, ticketID uuid.UUID) ([]ticket.Reply, error) {
	return f.replies[ticketID], nil
}

func (f *fakeStore) CreateStatusHistoryEntry(_ context.Context, e ticket.StatusHistoryEntry) error {
	if f.errCreateHistory != nil {
		return f.errCreateHistory
	}
	f.historyCreates++
	f.history = append(f.history, e)
	return nil
}

func (f *fakeStore) ListStatusHistory(_ context.Context, ticketID uuid.UUID) ([]ticket.StatusHistoryEntry, error) {
	var out []ticket.StatusHistoryEntry
	for _, e := range f.history {
		if e.TicketID == ticketID {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeStore) CreateLink(_ context.Context, link ticket.TicketLink) error {
	if f.errCreateLink != nil {
		return f.errCreateLink
	}
	// Simulate unique constraint: check if link already exists
	for _, existing := range f.links[link.SourceTicketID] {
		if existing.TargetTicketID == link.TargetTicketID && existing.LinkType == link.LinkType {
			return ticket.ErrLinkAlreadyExists
		}
	}
	f.links[link.SourceTicketID] = append(f.links[link.SourceTicketID], link)
	return nil
}

func (f *fakeStore) DeleteLink(_ context.Context, source, target uuid.UUID, lt ticket.LinkType) (bool, error) {
	for i, l := range f.links[source] {
		if l.TargetTicketID == target && l.LinkType == lt {
			f.links[source] = append(f.links[source][:i:i], f.links[source][i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeStore) ListLinks(_ context.Context, ticketID uuid.UUID) ([]ticket.TicketLink, error) {
	return f.links[ticketID], nil
}

// IsAssignableUser and IsAssignableGroup: this fake has no user table, so
// everything it is asked about is assignable. The real rule lives in SQL and
// is exercised against a real database.
func (f *fakeStore) IsAssignableUser(_ context.Context, id uuid.UUID) (bool, error) {
	return !f.notPeople[id], nil
}

func (f *fakeStore) CTIIsCoherent(context.Context, uuid.UUID, *uuid.UUID, *uuid.UUID) (bool, error) {
	return true, nil
}

// PlacementNames: this fake has no catalogue, so no level has a name. The real
// read is SQL and is exercised against a real database.
func (f *fakeStore) PlacementNames(context.Context, notification.TicketState) (notification.Placement, error) {
	return notification.Placement{}, nil
}

// ArchivedCTINode: this fake has no catalogue, so nothing is archived. The real
// rule lives in SQL and is exercised against a real database.
func (f *fakeStore) ArchivedCTINode(context.Context, *uuid.UUID, *uuid.UUID, *uuid.UUID) (string, error) {
	return "", nil
}

func (f *fakeStore) CategoryExists(context.Context, uuid.UUID) (bool, error) {
	return true, nil
}

func (f *fakeStore) UserExists(_ context.Context, id uuid.UUID) (bool, error) {
	return !f.deletedUsers[id], nil
}

// IsRequesterUser is the store's rule for an account that may be a requester.
func (f *fakeStore) IsRequesterUser(_ context.Context, id uuid.UUID) (bool, error) {
	return !f.deletedUsers[id] && !f.notRequesters[id], nil
}

// UpdateRequester writes the four requester columns of the ticket.
func (f *fakeStore) UpdateRequester(_ context.Context, id uuid.UUID, r ticket.Requester, at time.Time) error {
	t, ok := f.tickets[id]
	if !ok {
		return errNotFound
	}
	f.requesterWrites++
	t.ReporterUserID, t.GuestEmail = r.UserID, r.GuestEmail
	t.GuestName, t.GuestPhone = r.GuestName, r.GuestPhone
	t.UpdatedAt = at
	f.tickets[id] = t
	return nil
}

func (f *fakeStore) IsAssignableGroup(_ context.Context, id uuid.UUID) (bool, error) {
	return !f.archivedGroups[id], nil
}

// UnassignForUser clears the assignee on every open ticket held by a user.
func (f *fakeStore) UnassignForUser(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	var moved []uuid.UUID
	for id, t := range f.tickets {
		if t.AssigneeUserID == nil || *t.AssigneeUserID != userID {
			continue
		}
		if t.ResolvedAt != nil || t.ClosedAt != nil {
			continue
		}
		t.AssigneeUserID = nil
		f.tickets[id] = t
		moved = append(moved, id)
	}
	return moved, nil
}

func (f *fakeStore) ListResolvedBefore(_ context.Context, before time.Time, resolvedStatusID uuid.UUID, after ticket.ResolvedCursor, limit int) ([]ticket.Ticket, error) {
	// Filter: ResolvedAt != nil && ResolvedAt < before && StatusID == resolvedStatusID && ClosedAt == nil,
	// and after the cursor in (ResolvedAt, ID) order.
	// Sort by ResolvedAt ascending, then ID, apply limit.
	//
	// StatusID is checked here to mirror the real query's `status_id = $2`
	// (#191): a row with a stale resolved_at that has since moved to a
	// different status must not be listed, or the sweep would relock and skip
	// it forever instead of it simply falling out of the candidate set.
	var candidates []ticket.Ticket
	for _, t := range f.tickets {
		if t.ResolvedAt != nil && t.ResolvedAt.Before(before) && t.StatusID == resolvedStatusID && t.ClosedAt == nil &&
			resolvedAfter(t, after) {
			candidates = append(candidates, t)
		}
	}
	// Sort by ResolvedAt ascending (earliest first), ties by ID.
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if !a.ResolvedAt.Equal(*b.ResolvedAt) {
			return a.ResolvedAt.Before(*b.ResolvedAt)
		}
		return bytes.Compare(a.ID[:], b.ID[:]) < 0
	})
	if limit > 0 && len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates, nil
}

// resolvedAfter is the real query's (resolved_at, id) > (cursor) comparison.
func resolvedAfter(t ticket.Ticket, c ticket.ResolvedCursor) bool {
	if t.ResolvedAt.After(c.ResolvedAt) {
		return true
	}
	return t.ResolvedAt.Equal(c.ResolvedAt) && bytes.Compare(t.ID[:], c.ID[:]) > 0
}

// Scope-aware listing is exercised against real Postgres in the server suite,
// where the SQL predicate is the thing under test. A Go reimplementation here
// would assert that the fake matches itself.
func (f *fakeStore) ListFiltered(context.Context, ticket.Filter) ([]ticket.Ticket, error) {
	return nil, nil
}

func (f *fakeStore) ListFilteredWithMeta(context.Context, ticket.Filter) (ticket.ListResult, error) {
	return ticket.ListResult{}, nil
}

func (f *fakeStore) CountFiltered(_ context.Context, fl ticket.Filter) (int64, error) {
	f.countedFilters = append(f.countedFilters, fl)
	return f.countFiltered, f.errCountFiltered
}

type volumeCall struct {
	f   ticket.Filter
	tz  string
	now time.Time
}

func (f *fakeStore) VolumeByDay(_ context.Context, fl ticket.Filter, tz string, now time.Time) ([]ticket.DayVolume, error) {
	f.volumeCalls = append(f.volumeCalls, volumeCall{fl, tz, now})
	return f.volumeDays, f.errVolume
}

func (f *fakeStore) ReplyMatches(context.Context, ticket.Filter, []uuid.UUID) (map[uuid.UUID]ticket.ReplyMatch, error) {
	return nil, nil
}

func (f *fakeStore) CreateAttachment(context.Context, ticket.Attachment) error {
	if f.errCreateAttachment != nil {
		return f.errCreateAttachment
	}
	f.attachmentCreates++
	return nil
}
func (f *fakeStore) GetAttachmentByID(_ context.Context, id uuid.UUID) (ticket.Attachment, error) {
	if a, ok := f.attachments[id]; ok {
		return a, nil
	}
	// The words the real store gives a miss (ticketstore.wrapNotFound).
	return ticket.Attachment{}, fmt.Errorf("%w: attachment %s", ticket.ErrNotFound, id)
}
func (f *fakeStore) CountGuestAttachments(context.Context, uuid.UUID) (int, error) { return 0, nil }

func (f *fakeStore) ListAttachments(context.Context, uuid.UUID) ([]ticket.Attachment, error) {
	return nil, nil
}
func (f *fakeStore) QuarantinedTicketIDs(context.Context, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}
func (f *fakeStore) AnyAttachmentExists(context.Context) (bool, error) { return false, nil }

// ── status store ─────────────────────────────────────────────────────────────

type fakeStatusStore struct {
	historyByStatus map[uuid.UUID]int64
	byName          map[string]ticket.Status

	// counts[statusID] is how many tickets sit on that status, so a test can
	// make RemoveStatus see a status that is in use.
	counts map[uuid.UUID]int64

	// perStatus is what the grouped counts answer; countAsks is how each was asked.
	perStatus map[uuid.UUID]int64
	countAsks []string

	deletes int
	updates int
}

func (f *fakeStatusStore) GetStatusByName(_ context.Context, name string) (ticket.Status, error) {
	s, ok := f.byName[name]
	if !ok {
		return ticket.Status{}, errNotFound
	}
	return s, nil
}

func (f *fakeStatusStore) ListStatuses(context.Context) ([]ticket.Status, error) {
	out := make([]ticket.Status, 0, len(f.byName))
	for _, s := range f.byName {
		out = append(out, s)
	}
	return out, nil
}

func (f *fakeStatusStore) CreateStatus(context.Context, ticket.Status) error { return nil }
func (f *fakeStatusStore) UpdateStatus(context.Context, ticket.Status) error {
	f.updates++
	return nil
}
func (f *fakeStatusStore) DeleteStatus(context.Context, uuid.UUID) error {
	f.deletes++
	return nil
}

// historyByStatus lets a test say a status is referenced by past transitions.
func (f *fakeStatusStore) CountStatusHistoryByStatus(_ context.Context, id uuid.UUID) (int64, error) {
	return f.historyByStatus[id], nil
}

func (f *fakeStatusStore) CountByStatus(_ context.Context, id uuid.UUID) (int64, error) {
	return f.counts[id], nil
}

// The grouped counts a caller's status list is made of. Each records how it was
// asked, so a test can say which question the service put for which kind of
// caller; the numbers come from perStatus, whatever the question.
func (f *fakeStatusStore) CountPerStatus(context.Context) (map[uuid.UUID]int64, error) {
	f.countAsks = append(f.countAsks, "all")
	return f.perStatus, nil
}
func (f *fakeStatusStore) CountPerStatusForReporter(_ context.Context, userID uuid.UUID) (map[uuid.UUID]int64, error) {
	f.countAsks = append(f.countAsks, "reporter:"+userID.String())
	return f.perStatus, nil
}
func (f *fakeStatusStore) CountPerStatusForAssignee(_ context.Context, userID uuid.UUID) (map[uuid.UUID]int64, error) {
	f.countAsks = append(f.countAsks, "assignee:"+userID.String())
	return f.perStatus, nil
}

// ── dispatcher, audit, SLA ───────────────────────────────────────────────────

type fakeDispatcher struct {
	events []notification.Event
	err    error
	// sendTime stands in for the outbox worker's send-time step (#164): the
	// harness sets it to Service.IssueGuestLink, so an event marked GuestLink
	// is recorded as it would be sent — carrying the token the send created,
	// or none if nobody is left to send it to. Rotation tests keep asserting
	// on GuestToken, now created at send rather than at the change.
	sendTime func(context.Context, notification.Event) (notification.Event, bool, error)
}

func (f *fakeDispatcher) Dispatch(ctx context.Context, e notification.Event) error {
	if f.err != nil {
		return f.err
	}
	if e.GuestLink && f.sendTime != nil {
		// A send-time failure does not undo the queueing, which succeeded;
		// the worker retries it. Record the event as queued.
		if sent, ok, err := f.sendTime(ctx, e); err == nil && ok {
			e = sent
		}
	}
	f.events = append(f.events, e)
	return nil
}

// types reports the event types dispatched, in order, so a test can assert that
// no notification was sent for a state change that failed to persist.
func (f *fakeDispatcher) types() []notification.EventType {
	out := make([]notification.EventType, 0, len(f.events))
	for _, e := range f.events {
		out = append(out, e.Type)
	}
	return out
}

type fakeAuditStore struct {
	entries []audit.Entry
	err     error

	// failOnCall, when non-zero, fails the Nth call to Create (1-based) and no
	// other, so a test can let a first audit write succeed and fail the second.
	failOnCall int
	calls      int
}

func (f *fakeAuditStore) Create(_ context.Context, e audit.Entry) error {
	f.calls++
	if f.failOnCall != 0 && f.calls == f.failOnCall {
		return errStoreDown
	}
	if f.err != nil {
		return f.err
	}
	f.entries = append(f.entries, e)
	return nil
}

// ListByEntity mirrors the real store's query closely enough to be a
// meaningful double: filtered to the (entityType, entityID) pair, newest
// first, limit/offset applied — not a stub that always returns nothing.
func (f *fakeAuditStore) ListByEntity(_ context.Context, entityType string, entityID uuid.UUID, limit, offset int) ([]audit.Entry, error) {
	var matched []audit.Entry
	for _, e := range f.entries {
		if e.EntityType == entityType && e.EntityID == entityID {
			matched = append(matched, e)
		}
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].CreatedAt.After(matched[j].CreatedAt) })
	if offset >= len(matched) {
		return nil, nil
	}
	matched = matched[offset:]
	if limit > 0 && limit < len(matched) {
		matched = matched[:limit]
	}
	return matched, nil
}

// Search mirrors the real store's filter semantics closely enough to be a
// meaningful double: every Filter field is optional and narrows the result,
// newest first, with the total count taken before limit/offset is applied.
func (f *fakeAuditStore) Search(_ context.Context, filter audit.Filter, limit, offset int) (audit.Page, error) {
	if f.err != nil {
		return audit.Page{}, f.err
	}
	var matched []audit.Entry
	for _, e := range f.entries {
		if filter.EntityType != "" && e.EntityType != filter.EntityType {
			continue
		}
		if filter.Action != "" && e.Action != filter.Action {
			continue
		}
		if filter.ActorID != nil && (e.ActorID == nil || *e.ActorID != *filter.ActorID) {
			continue
		}
		if filter.From != nil && e.CreatedAt.Before(*filter.From) {
			continue
		}
		if filter.To != nil && e.CreatedAt.After(*filter.To) {
			continue
		}
		if filter.Q != "" && !strings.Contains(e.EntityType, filter.Q) && !strings.Contains(e.Action, filter.Q) {
			continue
		}
		matched = append(matched, e)
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].CreatedAt.After(matched[j].CreatedAt) })
	total := len(matched)
	if offset >= len(matched) {
		return audit.Page{Total: total}, nil
	}
	matched = matched[offset:]
	hasMore := false
	if limit > 0 && limit < len(matched) {
		matched, hasMore = matched[:limit], true
	}
	return audit.Page{Entries: matched, Total: total, HasMore: hasMore}, nil
}

func (f *fakeAuditStore) DeleteOlderThan(_ context.Context, cutoff time.Time) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	var kept []audit.Entry
	var deleted int64
	for _, e := range f.entries {
		if e.CreatedAt.Before(cutoff) {
			deleted++
			continue
		}
		kept = append(kept, e)
	}
	f.entries = kept
	return deleted, nil
}

type fakeSLA struct {
	firstResponses int
	resolutions    int
	err            error

	// lastResolvedAt is the `at` argument RecordResolved was last called
	// with, so a test can assert WHICH instant close()/UpdateStatus recorded
	// a resolution against — the real ticket's own ResolvedAt, not a bare
	// close-time now(). See #227.
	lastResolvedAt time.Time
}

func (f *fakeSLA) AttachPolicy(context.Context, ticket.SLATx, ticket.Ticket) error { return f.err }

func (f *fakeSLA) RecordResolved(_ context.Context, _ ticket.SLATx, _ ticket.Ticket, at time.Time) error {
	if f.err != nil {
		return f.err
	}
	f.resolutions++
	f.lastResolvedAt = at
	return nil
}

func (f *fakeSLA) RecordFirstResponse(_ context.Context, _ ticket.SLATx, _ ticket.Ticket, _ time.Time) error {
	if f.err != nil {
		return f.err
	}
	f.firstResponses++
	return nil
}

// ── transactions ─────────────────────────────────────────────────────────────

// fakeAtomic implements ticket.Atomic with real rollback semantics: it
// snapshots the stores before running fn and restores them if fn fails.
//
// A double that simply called fn would test nothing about atomicity — every
// assertion that a failure leaves no trace would pass whether the production
// code used a transaction or not. Undoing the writes is what makes those
// assertions mean something.
type fakeAtomic struct {
	store *fakeStore
	audit *fakeAuditStore

	// sink stands in for the outbox the production runner writes in the
	// transaction (#506): the merged events of a change that committed are
	// delivered here, and those of one that rolled back never are.
	sink notification.Dispatcher

	commits    int
	rollbacks  int
	errBeginTx error
	// retryFirst, when set, makes the next InTx behave as the production runner
	// does on a retryable failure (dbretry around the transaction): its first
	// attempt runs fn, rolls it back with this error, and fn runs again. Its
	// writes outside the store (the rate-limit counters) are not rolled back, so
	// a body that does not give back what its first attempt took is seen to.
	retryFirst error
	// commitUnknown, when set, is the next InTx's commit failing after fn
	// succeeded: the writes stay (the commit went through on the server) and the
	// error is the runner's commit-outcome-unknown error, as production wraps it.
	commitUnknown error
}

// errRetryable stands in for a deadlock the runner retries.
var errRetryable = errors.New("retryable: deadlock detected")

func (a *fakeAtomic) InTx(ctx context.Context, fn func(ticket.Store, audit.Store, *notification.Changes) error) error {
	if a.errBeginTx != nil {
		return a.errBeginTx
	}
	if first := a.retryFirst; first != nil {
		a.retryFirst = nil
		err := a.attempt(ctx, func(st ticket.Store, au audit.Store, ch *notification.Changes) error {
			if err := fn(st, au, ch); err != nil {
				return err
			}
			return first
		})
		if !errors.Is(err, first) {
			return err
		}
	}
	return a.attempt(ctx, fn)
}

func (a *fakeAtomic) attempt(ctx context.Context, fn func(ticket.Store, audit.Store, *notification.Changes) error) error {
	// Snapshot. The maps are shallow-copied and the slices cloned, which is
	// enough because the service replaces whole records rather than mutating
	// them in place.
	tickets := make(map[uuid.UUID]ticket.Ticket, len(a.store.tickets))
	for k, v := range a.store.tickets {
		tickets[k] = v
	}
	replies := make(map[uuid.UUID][]ticket.Reply, len(a.store.replies))
	for k, v := range a.store.replies {
		replies[k] = append([]ticket.Reply(nil), v...)
	}
	history := append([]ticket.StatusHistoryEntry(nil), a.store.history...)
	entries := append([]audit.Entry(nil), a.audit.entries...)
	links := make(map[uuid.UUID][]ticket.TicketLink, len(a.store.links))
	for k, v := range a.store.links {
		links[k] = append([]ticket.TicketLink(nil), v...)
	}
	counters := [4]int{a.store.creates, a.store.updates, a.store.replyCreates, a.store.historyCreates}
	slaRecords := append([]fakeSLARecord(nil), a.store.slaRecords...)
	ccs := make(map[uuid.UUID][]ticket.CCRecord, len(a.store.ccs))
	for k, v := range a.store.ccs {
		ccs[k] = append([]ticket.CCRecord(nil), v...)
	}
	guestTokens := make(map[string]guestTokenRow, len(a.store.guestTokens))
	for k, v := range a.store.guestTokens {
		guestTokens[k] = v
	}
	requesterWrites := a.store.requesterWrites
	optOuts := make(map[uuid.UUID]map[string]bool, len(a.store.optOuts))
	for k, v := range a.store.optOuts {
		optOuts[k] = map[string]bool{}
		for e := range v {
			optOuts[k][e] = true
		}
	}

	idem := make(map[idemKey]ticket.IdempotencyRecord, len(a.store.idem))
	for k, v := range a.store.idem {
		idem[k] = v
	}

	changes := &notification.Changes{}
	if err := fn(a.store, a.audit, changes); err != nil {
		a.store.idem = idem
		a.store.slaRecords = slaRecords
		a.store.tickets = tickets
		a.store.replies = replies
		a.store.history = history
		a.audit.entries = entries
		a.store.links = links
		a.store.ccs = ccs
		a.store.optOuts = optOuts
		a.store.guestTokens = guestTokens
		a.store.requesterWrites = requesterWrites
		a.store.creates, a.store.updates, a.store.replyCreates, a.store.historyCreates =
			counters[0], counters[1], counters[2], counters[3]
		a.rollbacks++
		return err
	}

	if cerr := a.commitUnknown; cerr != nil {
		a.commitUnknown = nil
		return fmt.Errorf("committing transaction: %w: %w", ticket.ErrCommitUnknown, cerr)
	}

	a.commits++
	if a.sink != nil {
		for _, ev := range changes.Events() {
			_ = a.sink.Dispatch(ctx, ev)
		}
	}
	return nil
}

// ── guest access tokens ──────────────────────────────────────────────────────
//
// Keyed by hash, exactly as the real store is: a test that could look a token
// up by its raw value would not notice the day the hashing stopped happening.

type guestTokenRow struct {
	ticketID  uuid.UUID
	ccID      uuid.NullUUID // the CC row a CC's own link belongs to; invalid for the guest's
	expiresAt time.Time
	usedAt    *time.Time
	createdAt time.Time
}

func (f *fakeStore) CreateGuestToken(_ context.Context, _, ticketID uuid.UUID, hash string, expiresAt time.Time) error {
	if f.errGuestToken != nil {
		return f.errGuestToken
	}
	if f.guestTokens == nil {
		f.guestTokens = map[string]guestTokenRow{}
	}
	f.guestTokens[hash] = guestTokenRow{ticketID: ticketID, expiresAt: expiresAt, createdAt: time.Now()}
	f.guestTokenCreates++
	return nil
}

// CreateCCGuestToken stores a CC's own link, which rotates per CC (M5).
func (f *fakeStore) CreateCCGuestToken(_ context.Context, _, ticketID, ccID uuid.UUID, hash string, expiresAt time.Time) error {
	if f.guestTokens == nil {
		f.guestTokens = map[string]guestTokenRow{}
	}
	f.guestTokens[hash] = guestTokenRow{ticketID: ticketID, ccID: uuid.NullUUID{UUID: ccID, Valid: true}, expiresAt: expiresAt, createdAt: time.Now()}
	f.guestTokenCreates++
	return nil
}

// DeleteCCGuestTokens rotates one CC's link and nothing else.
func (f *fakeStore) DeleteCCGuestTokens(_ context.Context, ccID uuid.UUID, before time.Time) error {
	for h, row := range f.guestTokens {
		if row.ccID.Valid && row.ccID.UUID == ccID && (before.IsZero() || !row.createdAt.After(before)) {
			delete(f.guestTokens, h)
		}
	}
	return nil
}

// GuestLinkByToken is the principal-aware lookup: the ticket, and the copy row
// when the token is a CC's own link.
func (f *fakeStore) GuestLinkByToken(ctx context.Context, hash string) (ticket.Ticket, uuid.NullUUID, error) {
	row, ok := f.guestTokens[hash]
	// Expiry decided here, as the query decides it, so a test cannot pass
	// against a fake that is more permissive than the database. Closure is
	// NOT decided here (#349): a closed ticket resolves, and the service
	// refuses it for writes.
	if !ok || !row.expiresAt.After(time.Now()) {
		return ticket.Ticket{}, uuid.NullUUID{}, ticket.ErrGuestTokenNotFound
	}
	t, err := f.GetByID(ctx, row.ticketID)
	if err != nil {
		return ticket.Ticket{}, uuid.NullUUID{}, ticket.ErrGuestTokenNotFound
	}
	return t, row.ccID, nil
}

func (f *fakeStore) TouchGuestToken(_ context.Context, hash string) error {
	row, ok := f.guestTokens[hash]
	if !ok || row.usedAt != nil {
		return nil
	}
	now := time.Now()
	row.usedAt = &now
	f.guestTokens[hash] = row
	return nil
}

func (f *fakeStore) DeleteGuestTokensForTicket(_ context.Context, ticketID uuid.UUID, before time.Time) error {
	for h, row := range f.guestTokens {
		// The guest's own link only: a CC's link rotates per CC (M5).
		if row.ticketID == ticketID && !row.ccID.Valid && (before.IsZero() || !row.createdAt.After(before)) {
			delete(f.guestTokens, h)
		}
	}
	return nil
}

func (f *fakeStore) TicketIDByTrackingAndGuestEmail(_ context.Context, tn ticket.TrackingNumber, email string) (uuid.UUID, error) {
	for _, t := range f.tickets {
		if t.TrackingNumber == tn && t.GuestEmail != nil &&
			strings.EqualFold(*t.GuestEmail, email) {
			return t.ID, nil
		}
	}
	return uuid.Nil, ticket.ErrGuestTokenNotFound
}

func (f *fakeStore) DeleteExpiredGuestTokens(context.Context) (int64, error) {
	var n int64
	for h, row := range f.guestTokens {
		if !row.expiresAt.After(time.Now()) {
			delete(f.guestTokens, h)
			n++
		}
	}
	return n, nil
}

// expireGuestTokens backdates every token a ticket holds, as thirty days
// passing would.
func (f *fakeStore) expireGuestTokens(ticketID uuid.UUID) {
	for h, row := range f.guestTokens {
		if row.ticketID == ticketID {
			row.expiresAt = time.Now().Add(-time.Minute)
			f.guestTokens[h] = row
		}
	}
}

// latestGuestTokenExpiry is the furthest expiry among a ticket's tokens.
func (f *fakeStore) latestGuestTokenExpiry(ticketID uuid.UUID) time.Time {
	var latest time.Time
	for _, row := range f.guestTokens {
		if row.ticketID == ticketID && row.expiresAt.After(latest) {
			latest = row.expiresAt
		}
	}
	return latest
}

// guestTokenCount reports how many tokens a ticket holds, so a test can assert
// that rotation replaced rather than accumulated.
func (f *fakeStore) guestTokenCount(ticketID uuid.UUID) int {
	n := 0
	for _, row := range f.guestTokens {
		if row.ticketID == ticketID {
			n++
		}
	}
	return n
}

// kinds is every kind the recorded events announce, in order. An event is one
// change (#506), so what a test used to ask of "the events dispatched" it asks
// of the kinds they carry.
func (f *fakeDispatcher) kinds() []notification.EventType {
	var out []notification.EventType
	for _, e := range f.events {
		out = append(out, e.AllKinds()...)
	}
	return out
}

// ── conversion of email-only copies on proof (cc_convert.go) ──────────────────
//
// The conversion is tested against the database in internal/database
// (cc_convert_test.go), where the lock, the merge and the tokens are real. The
// fake answers no account and refuses every write, so a domain test that
// reaches conversion fails loudly rather than passing on a stub.

var errConvertNotFaked = errors.New("conversion is tested against the database, not the fake store")

func (f *fakeStore) CCAccount(context.Context, uuid.UUID) (user.User, bool, error) {
	return user.User{}, false, nil
}

func (f *fakeStore) EmailOnlyCCsForUpdate(context.Context, string) ([]ticket.EmailOnlyCC, error) {
	return nil, errConvertNotFaked
}

// LockCCRow reads the fake's rows; the fake has no concurrent transactions.
func (f *fakeStore) LockCCRow(_ context.Context, ticketID, ccID uuid.UUID) (bool, bool, error) {
	for _, r := range f.ccs[ticketID] {
		if r.ID == ccID {
			return true, r.UserID.Valid, nil
		}
	}
	return false, false, nil
}

func (f *fakeStore) LinkCC(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, errConvertNotFaked
}

func (f *fakeStore) RevokeCCTokens(context.Context, uuid.UUID) error { return errConvertNotFaked }

func (f *fakeStore) RepointCCTokens(context.Context, uuid.UUID, uuid.UUID) error {
	return errConvertNotFaked
}

// RevokedCCLinkByToken is not faked: this fake keeps no revocation, so it
// answers no link. The revoked lookup is held by the server tests, against
// Postgres (handler_me_cc_link_test.go).
func (f *fakeStore) RevokedCCLinkByToken(context.Context, string) (ticket.CCLink, error) {
	return ticket.CCLink{}, ticket.ErrCCLinkNotFound
}

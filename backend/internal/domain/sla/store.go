package sla

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// ErrNoRecord reports that a ticket has no SLA record.
//
// It exists so the service can tell "this ticket is not under an SLA" from
// "the database is unreachable". Without it both arrived as an opaque error,
// the service treated every failure as the former, and a transient outage
// silently became a permanently missing first-response timestamp — which later
// reads as a genuine breach.
var ErrNoRecord = errors.New("no SLA record for ticket")

// ErrPolicyInUse reports that an SLA policy cannot be deleted because at least
// one ticket's SLA record is measured against it. sla_records.policy_id is
// ON DELETE RESTRICT, and it has to be: a record's targets and breach stamps
// only mean something against the policy that set them. Before this the
// violation reached the API as a bare 500 (#261).
var ErrPolicyInUse = errors.New("SLA policy is in use and cannot be deleted")

// ErrPolicyExists reports that another policy already covers the same priority
// and category. Two would match the same tickets, and which one applied would be
// arbitrary.
var ErrPolicyExists = errors.New("another SLA policy already covers this priority and category")

// ErrUnknownCategory reports a policy whose category_id names no category —
// most often one deleted in another tab. It is the store's mapping of the
// sla_policies_category_id_fkey violation, which reached the client as raw
// Postgres text under a 400 (#276).
var ErrUnknownCategory = errors.New("SLA policy category does not exist")

// ErrRecordSuperseded reports that a write addressed an SLA record that is no
// longer the ticket's current one: a re-match (priority change, reopen restart)
// replaced it after the caller read it. The caller's reading was computed from
// that record's clock and policy, so it must not be applied to the record that
// replaced it; it reads the current record again and starts over (#623).
//
// It is ticket.ErrSLARecordSuperseded (#670): the sweep's stamp runs on a
// ticket.Store, which cannot name this package, and the two must be one error
// so the sweep and the record writes treat a lost race alike.
var ErrRecordSuperseded = ticket.ErrSLARecordSuperseded

// ErrNotFound is returned when an SLA policy is not found.
var ErrNotFound = errors.New("not found")

// Store is the persistence interface for SLA policies and records.
type Store interface {
	// Policies
	CreatePolicy(ctx context.Context, p Policy) error
	GetPolicy(ctx context.Context, id uuid.UUID) (Policy, error)
	UpdatePolicy(ctx context.Context, p Policy) error
	DeletePolicy(ctx context.Context, id uuid.UUID) error
	ListPolicies(ctx context.Context) ([]Policy, error)

	// FindPolicy returns the most specific policy matching a ticket's priority
	// and category, in the order DESIGN.md documents: priority+category, then
	// priority only, then category only, then the catch-all. A policy field
	// left nil matches any value. nil, nil means no policy applies.
	FindPolicy(ctx context.Context, priority ticket.Priority, categoryID uuid.UUID) (*Policy, error)

	// Records
	CreateRecord(ctx context.Context, r Record) error
	GetRecord(ctx context.Context, ticketID uuid.UUID) (Record, error)
	// UpdateRecord is a full-row read-modify-write. RecordFirstResponse and
	// RecordResolved do not use it (see SetFirstResponse / SetResolved below);
	// nothing in this codebase calls it any more, and nothing should start:
	// see the comment on StampBreaches for why a full-row write is unsafe
	// against a concurrent breach stamp.
	//
	// Deprecated: every SLA write is keyed by record id since #623 (the Set*
	// writes and StampBreaches); this one is keyed by ticket, so it can land on
	// a record that replaced the one the caller read. Kept, not removed.
	UpdateRecord(ctx context.Context, r Record) error

	// The three Set* writes below are addressed by RECORD id (the id the caller
	// read from GetRecord), not by ticket (#623). The reading each carries --
	// elapsed time from the record's clock, targets from its policy -- is only
	// true of that record. If a re-match has superseded it since, the write
	// changes nothing and returns ErrRecordSuperseded, and the caller reads the
	// current record and computes again. A record that is still current but
	// already holds the fact is not an error: the write is a no-op.

	// SetFirstResponse marks recordID's first response, freezes its
	// elapsed-toward-target reading as of that same moment, AND stamps a
	// response breach if it is already late — all in one statement that only
	// ever writes first_response_at / response_elapsed_at_met_seconds /
	// response_breached_at, and only while each is still NULL (first writer
	// wins). Folding the breach decision into the same write as the fact
	// (#228) means it is made from THIS call's own elapsed reading landing
	// atomically with the fact, never from a separately-read, possibly-stale
	// record — a losing call (one that finds first_response_at already set)
	// touches nothing, including the breach column, so it can never stamp a
	// breach the winning call did not itself decide.
	SetFirstResponse(ctx context.Context, recordID uuid.UUID, at time.Time, elapsedSeconds, responseTargetSeconds int64) error

	// SetResolved is SetFirstResponse's resolution-side twin.
	//
	// Not called by Service.RecordResolved any more (#233): see
	// SetResolvedAndFirstResponse below for why that door needs both writes
	// folded into one statement. Kept as its own primitive because it is
	// still exercised directly (and independently regression-tested) at the
	// store level; nothing stops a future caller that only ever needs the
	// resolution fact alone from using it.
	SetResolved(ctx context.Context, recordID uuid.UUID, at time.Time, elapsedSeconds, resolutionTargetSeconds int64) error

	// SetResolvedAndFirstResponse is what Service.RecordResolved actually
	// calls: SetResolved and SetFirstResponse's own writes (the #219 "a
	// resolution is a response too" backfill), folded into ONE statement.
	//
	// #233: RecordResolved used to call SetResolved then SetFirstResponse as
	// two separate statements. A failure between them left resolved_at set
	// and first_response_at permanently NULL — RecordResolved's own fast
	// no-op guard (resolved_at already set) means nothing ever retries the
	// second write, and the sweep's response branch (first_response_at IS
	// NULL) keeps selecting the ticket and eventually stamps a PERMANENT
	// false response breach. One statement removes the gap entirely: both
	// facts, and both of their own independently-decided breach stamps,
	// commit together or not at all. Each pair's breach CASE reads only its
	// own pre-image column, so a ticket that already has a genuine EARLIER
	// first_response_at is left with that fact — and whatever breach
	// decision was already made for it — completely untouched; only the
	// resolution pair is written.
	SetResolvedAndFirstResponse(ctx context.Context, recordID uuid.UUID, at time.Time, elapsedSeconds, resolutionTargetSeconds, responseTargetSeconds int64) error

	// ListRecordsByTicketIDs returns the SLA records for whichever of the
	// given ticket ids have one. A ticket with no record is simply absent
	// from the result — that is "not under an SLA", the same thing GetRecord
	// reports as ErrNoRecord for one ticket at a time. Order is unspecified;
	// callers index by TicketID. Used to attach live SLA status to a page of
	// tickets in one query instead of one GetRecord per row (see
	// Service.StatusesFor).
	ListRecordsByTicketIDs(ctx context.Context, ticketIDs []uuid.UUID) ([]Record, error)

	// ListRecordsForTicket returns every record a ticket has had, current and
	// superseded, newest clock first, the current one ahead of any it replaced
	// that started at the same moment. It is the one reader that sees history;
	// every other query here reads the current record only.
	ListRecordsForTicket(ctx context.Context, ticketID uuid.UUID) ([]Record, error)

	// ListBreachCandidates returns the ids of tickets the breach sweep must
	// evaluate: open, under a policy, with at least one target that is
	// neither met nor already stamped, or (#670) one that has reached 80% while
	// outstanding, unbreached and not yet stamped at risk. The prefilter uses the same
	// pause-aware elapsed time as sla.ElapsedFrom, so a ticket parked in Pending
	// whose frozen elapsed time is still under target is never selected. It
	// still returns a superset, not an exact answer: Go makes the final call
	// at the equality instant, from a fresh read of the row.
	ListBreachCandidates(ctx context.Context, now time.Time) ([]uuid.UUID, error)

	// StampBreaches sets response and/or resolution as the breach timestamps
	// of record recordID, but never overwrites a column that is already set
	// (first writer wins) and never touches any other column — unlike
	// UpdateRecord, which is a full-row read-modify-write and so is not safe
	// to use for a stamp decided from a possibly-stale read. A nil argument
	// leaves that column untouched.
	//
	// Addressed by record id like the Set* writes above (#623): the breach was
	// decided from that record's clock and policy, so a record a re-match has
	// superseded since is ErrRecordSuperseded and nothing is written.
	StampBreaches(ctx context.Context, recordID uuid.UUID, response, resolution *time.Time) error
}

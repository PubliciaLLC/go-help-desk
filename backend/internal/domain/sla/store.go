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

	// Records
	GetRecord(ctx context.Context, ticketID uuid.UUID) (Record, error)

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
}

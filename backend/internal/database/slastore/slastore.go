// Package slastore implements domain/sla.Store against PostgreSQL.
package slastore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// Store implements sla.Store.
type Store struct{ q *dbgen.Queries }

// New returns a Store backed by the given Queries.
func New(q *dbgen.Queries) *Store { return &Store{q: q} }

func (s *Store) CreatePolicy(ctx context.Context, p sla.Policy) error {
	err := s.q.CreateSLAPolicy(ctx, dbgen.CreateSLAPolicyParams{
		ID:                  p.ID,
		Name:                p.Name,
		Priority:            nullPriority(p.Priority),
		CategoryID:          database.NullUUID(p.CategoryID),
		ResponseTargetMin:   int32(p.ResponseTargetMin),
		ResolutionTargetMin: int32(p.ResolutionTargetMin),
	})
	if err != nil && isUnknownCategoryViolation(err) {
		return sla.ErrUnknownCategory
	}
	return err
}

func (s *Store) GetPolicy(ctx context.Context, id uuid.UUID) (sla.Policy, error) {
	r, err := s.q.GetSLAPolicy(ctx, id)
	if err != nil {
		return sla.Policy{}, fmt.Errorf("getting SLA policy %s: %w", id, err)
	}
	return policyFromRow(r), nil
}

func (s *Store) UpdatePolicy(ctx context.Context, p sla.Policy) error {
	err := s.q.UpdateSLAPolicy(ctx, dbgen.UpdateSLAPolicyParams{
		ID:                  p.ID,
		Name:                p.Name,
		Priority:            nullPriority(p.Priority),
		CategoryID:          database.NullUUID(p.CategoryID),
		ResponseTargetMin:   int32(p.ResponseTargetMin),
		ResolutionTargetMin: int32(p.ResolutionTargetMin),
	})
	if err != nil && isUnknownCategoryViolation(err) {
		return sla.ErrUnknownCategory
	}
	return err
}

// DeletePolicy removes a policy that no ticket's SLA record references.
//
// Counted first so the refusal can say how many tickets depend on the policy,
// and so the ordinary refusal never issues a failing statement (which would
// abort an enclosing transaction). The count and the delete are separate
// statements, so a ticket created between them can still attach a record;
// the foreign key then refuses the delete, and that violation is mapped to
// the same sentinel rather than surfacing as a 500 (#261).
func (s *Store) DeletePolicy(ctx context.Context, id uuid.UUID) error {
	n, err := s.q.CountSLARecordsByPolicy(ctx, id)
	if err != nil {
		return fmt.Errorf("counting SLA records for policy %s: %w", id, err)
	}
	if n > 0 {
		return fmt.Errorf("%w: it is attached to %d ticket(s), whose SLA history is measured against it", sla.ErrPolicyInUse, n)
	}
	deleted, err := s.q.DeleteSLAPolicy(ctx, id)
	if err != nil {
		if isPolicyInUseViolation(err) {
			return fmt.Errorf("%w: a ticket was attached to it while it was being deleted", sla.ErrPolicyInUse)
		}
		return fmt.Errorf("deleting SLA policy %s: %w", id, err)
	}
	if deleted == 0 {
		return fmt.Errorf("SLA policy %s: %w", id, sla.ErrNotFound)
	}
	return nil
}

// isPolicyInUseViolation reports whether err is sla_records' foreign key to
// sla_policies refusing a delete -- detected off the typed Postgres error,
// never err.Error()'s text, for the reason isDuplicateLinkViolation gives (#195).
func isPolicyInUseViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "sla_records_policy_id_fkey"
}

// isUnknownCategoryViolation reports whether err is sla_policies' foreign key
// to categories refusing an insert/update -- detected off the typed Postgres
// error, never err.Error()'s text, for the reason isDuplicateLinkViolation
// gives (#195).
func isUnknownCategoryViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "sla_policies_category_id_fkey"
}

func (s *Store) ListPolicies(ctx context.Context) ([]sla.Policy, error) {
	rows, err := s.q.ListSLAPolicies(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing SLA policies: %w", err)
	}
	out := make([]sla.Policy, len(rows))
	for i, r := range rows {
		out[i] = policyFromRow(r)
	}
	return out, nil
}

func (s *Store) FindPolicy(ctx context.Context, priority ticket.Priority, categoryID uuid.UUID) (*sla.Policy, error) {
	r, err := s.q.FindSLAPolicy(ctx, dbgen.FindSLAPolicyParams{
		Priority:   string(priority),
		CategoryID: categoryID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("finding SLA policy: %w", err)
	}
	p := policyFromRow(r)
	return &p, nil
}

func (s *Store) CreateRecord(ctx context.Context, r sla.Record) error {
	return s.q.CreateSLARecord(ctx, dbgen.CreateSLARecordParams{
		TicketID:             r.TicketID,
		PolicyID:             r.PolicyID,
		FirstResponseAt:      database.NullTime(r.FirstResponseAt),
		ResolvedAt:           database.NullTime(r.ResolvedAt),
		ResponseBreachedAt:   database.NullTime(r.ResponseBreachedAt),
		ResolutionBreachedAt: database.NullTime(r.ResolutionBreachedAt),
	})
}

func (s *Store) GetRecord(ctx context.Context, ticketID uuid.UUID) (sla.Record, error) {
	r, err := s.q.GetSLARecord(ctx, ticketID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return sla.Record{}, fmt.Errorf("%w: %s", sla.ErrNoRecord, ticketID)
		}
		return sla.Record{}, fmt.Errorf("getting SLA record %s: %w", ticketID, err)
	}
	return recordFromRow(r), nil
}

func (s *Store) UpdateRecord(ctx context.Context, r sla.Record) error {
	return s.q.UpdateSLARecord(ctx, dbgen.UpdateSLARecordParams{
		TicketID:             r.TicketID,
		FirstResponseAt:      database.NullTime(r.FirstResponseAt),
		ResolvedAt:           database.NullTime(r.ResolvedAt),
		ResponseBreachedAt:   database.NullTime(r.ResponseBreachedAt),
		ResolutionBreachedAt: database.NullTime(r.ResolutionBreachedAt),
	})
}

// The three Set* writes and StampBreaches are addressed by record id and report a record that
// is no longer current as sla.ErrRecordSuperseded (#623). A record that is
// current but already holds the fact is not that error: the statement matches
// it and changes nothing.

func (s *Store) SetFirstResponse(ctx context.Context, recordID uuid.UUID, at time.Time, elapsedSeconds, responseTargetSeconds int64) error {
	n, err := s.q.SetSLAFirstResponse(ctx, dbgen.SetSLAFirstResponseParams{
		ID:                    recordID,
		At:                    at,
		ElapsedSeconds:        elapsedSeconds,
		ResponseTargetSeconds: responseTargetSeconds,
	})
	return recordWrite(n, err, "setting SLA first response", recordID)
}

func (s *Store) SetResolved(ctx context.Context, recordID uuid.UUID, at time.Time, elapsedSeconds, resolutionTargetSeconds int64) error {
	n, err := s.q.SetSLAResolved(ctx, dbgen.SetSLAResolvedParams{
		ID:                      recordID,
		At:                      at,
		ElapsedSeconds:          elapsedSeconds,
		ResolutionTargetSeconds: resolutionTargetSeconds,
	})
	return recordWrite(n, err, "setting SLA resolution", recordID)
}

func (s *Store) SetResolvedAndFirstResponse(ctx context.Context, recordID uuid.UUID, at time.Time, elapsedSeconds, resolutionTargetSeconds, responseTargetSeconds int64) error {
	n, err := s.q.SetSLAResolvedAndFirstResponse(ctx, dbgen.SetSLAResolvedAndFirstResponseParams{
		ID:                      recordID,
		At:                      at,
		ElapsedSeconds:          elapsedSeconds,
		ResolutionTargetSeconds: resolutionTargetSeconds,
		ResponseTargetSeconds:   responseTargetSeconds,
	})
	return recordWrite(n, err, "recording SLA resolution and first response", recordID)
}

// recordWrite turns the outcome of a record-addressed write into its error.
// Zero rows means the record is not the ticket's current one (or is gone with
// its ticket); either way the caller's reading is stale.
func recordWrite(rows int64, err error, what string, recordID uuid.UUID) error {
	if err != nil {
		return fmt.Errorf("%s for record %s: %w", what, recordID, err)
	}
	if rows == 0 {
		return fmt.Errorf("%s for record %s: %w", what, recordID, sla.ErrRecordSuperseded)
	}
	return nil
}

func (s *Store) ListRecordsByTicketIDs(ctx context.Context, ticketIDs []uuid.UUID) ([]sla.Record, error) {
	rows, err := s.q.ListSLARecordsByTicketIDs(ctx, ticketIDs)
	if err != nil {
		return nil, fmt.Errorf("listing SLA records for tickets: %w", err)
	}
	out := make([]sla.Record, len(rows))
	for i, r := range rows {
		out[i] = recordFromRow(r)
	}
	return out, nil
}

func (s *Store) ListRecordsForTicket(ctx context.Context, ticketID uuid.UUID) ([]sla.Record, error) {
	rows, err := s.q.ListSLARecordsForTicket(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("listing SLA records for ticket %s: %w", ticketID, err)
	}
	out := make([]sla.Record, len(rows))
	for i, r := range rows {
		out[i] = recordFromRow(r)
	}
	return out, nil
}

func recordFromRow(r dbgen.SlaRecord) sla.Record {
	return sla.Record{
		ID:                            r.ID,
		TicketID:                      r.TicketID,
		PolicyID:                      r.PolicyID,
		FirstResponseAt:               database.TimePtr(r.FirstResponseAt),
		ResolvedAt:                    database.TimePtr(r.ResolvedAt),
		ResponseBreachedAt:            database.TimePtr(r.ResponseBreachedAt),
		ResolutionBreachedAt:          database.TimePtr(r.ResolutionBreachedAt),
		ResponseAtRiskAt:              database.TimePtr(r.ResponseAtRiskAt),
		ResolutionAtRiskAt:            database.TimePtr(r.ResolutionAtRiskAt),
		ResponseElapsedAtMetSeconds:   database.Int64Ptr(r.ResponseElapsedAtMetSeconds),
		ResolutionElapsedAtMetSeconds: database.Int64Ptr(r.ResolutionElapsedAtMetSeconds),
		StartedAt:                     database.TimePtr(r.StartedAt),
		PausedSecondsAtStart:          r.PausedSecondsAtStart,
		SupersededAt:                  database.TimePtr(r.SupersededAt),
	}
}

func (s *Store) ListBreachCandidates(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	ids, err := s.q.ListSLABreachCandidates(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("listing SLA breach candidates: %w", err)
	}
	return ids, nil
}

func (s *Store) StampBreaches(ctx context.Context, recordID uuid.UUID, response, resolution *time.Time) error {
	n, err := s.q.StampSLABreaches(ctx, dbgen.StampSLABreachesParams{
		ID:                   recordID,
		ResponseBreachedAt:   database.NullTime(response),
		ResolutionBreachedAt: database.NullTime(resolution),
	})
	return recordWrite(n, err, "stamping SLA breaches", recordID)
}

func policyFromRow(r dbgen.SlaPolicy) sla.Policy {
	return sla.Policy{
		ID:                  r.ID,
		Name:                r.Name,
		Priority:            priorityPtr(r.Priority),
		CategoryID:          database.UUIDPtr(r.CategoryID),
		ResponseTargetMin:   int(r.ResponseTargetMin),
		ResolutionTargetMin: int(r.ResolutionTargetMin),
	}
}

// ticket.Priority is a named string type, so it cannot travel through the
// shared *string helpers in package database without a conversion here.
// A NULL priority is the "any priority" tier.
func nullPriority(p *ticket.Priority) sql.NullString {
	if p == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: string(*p), Valid: true}
}

func priorityPtr(n sql.NullString) *ticket.Priority {
	if !n.Valid {
		return nil
	}
	v := ticket.Priority(n.String)
	return &v
}

package ticket

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// EnsureSLARecord is the retry of the write that follows a new ticket (#1054).
// create attaches the SLA record after the ticket commits and keeps the ticket
// if that fails, so the outbox runs this a minute later, and again until it
// succeeds or the worker gives up. A ticket that has its record keeps it, so
// running it for every new ticket, any number of times, is safe.
//
// It also writes what a late record missed: the first public staff reply and
// the resolution. Both SLA calls leave a recorded value alone. Any failure is
// returned, so the whole run is tried again. The caller checks that SLA
// tracking is on.
func (s *Service) EnsureSLARecord(ctx context.Context, ticketID uuid.UUID) error {
	if s.sla == nil {
		return nil
	}
	var t Ticket
	// When the current record's clock started. Zero: the ticket has no record,
	// so there is nothing to write on one.
	var since time.Time
	err := s.atomic.InTx(ctx, func(st Store, _ audit.Store, _ *notification.Changes) error {
		since = time.Time{} // the transaction may be run again
		var err error
		// The row lock keeps a priority change or a reopen from starting a
		// second record between the read and the write.
		t, err = st.GetByIDForUpdate(ctx, ticketID)
		if errors.Is(err, ErrNotFound) {
			return nil // the ticket is gone
		}
		if err != nil {
			return err
		}
		cur, err := st.CurrentSLARecordForUpdate(ctx, ticketID)
		if err != nil {
			return fmt.Errorf("reading SLA record: %w", err)
		}
		var startedAt *time.Time
		if cur != nil {
			startedAt = cur.StartedAt
		} else {
			_, outcome, start, err := s.rematchSLA(ctx, st, t, false, time.Now())
			if err != nil {
				return err
			}
			// The caller saw the switch on. Reading it as off here is a failed
			// read, or a switch turned off since: try again, and the caller
			// decides.
			if outcome == SLAOff {
				return errors.New("SLA tracking reads as off")
			}
			if start == nil {
				return nil // no policy matches
			}
			startedAt = start.StartedAt
		}
		since = t.CreatedAt // a record with no start counts from creation
		if startedAt != nil {
			since = *startedAt
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("ensuring the SLA record of ticket %s: %w", ticketID, err)
	}
	if since.IsZero() {
		return nil
	}

	// From the record's start: a reopen starts a new record, and an older reply
	// must not count on it.
	replied, err := s.store.FirstStaffReplyAt(ctx, ticketID, since)
	if err != nil {
		return fmt.Errorf("finding the first staff reply on ticket %s: %w", ticketID, err)
	}
	if replied != nil {
		if err := s.sla.RecordFirstResponse(ctx, t, *replied); err != nil {
			return err
		}
	}
	if !s.isFinished(t.StatusID) {
		return nil
	}
	// A ticket closed without ever being resolved has no resolved_at.
	at := time.Now()
	if t.ClosedAt != nil {
		at = *t.ClosedAt
	}
	return s.sla.RecordResolved(ctx, t, resolutionInstant(t, at))
}

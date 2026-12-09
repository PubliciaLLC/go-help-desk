package ticketstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The writes behind conversion of email-only copies on proof (§2.3). The rules
// are in the ticket domain; these only read and write the rows it names.

// CCAccount reads the account a proof names, deleted or not, so the domain can
// apply its own rule. It reports false when there is no such account. It takes
// no lock.
func (s *Store) CCAccount(ctx context.Context, userID uuid.UUID) (user.User, bool, error) {
	r, err := s.q.GetUserByIDAdmin(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return user.User{}, false, nil
	}
	if err != nil {
		return user.User{}, false, fmt.Errorf("reading the account: %w", err)
	}
	u := user.User{
		ID:             r.ID,
		Email:          r.Email,
		Role:           user.Role(r.Role),
		Disabled:       r.Disabled,
		ServiceAccount: r.ServiceAccount,
	}
	if r.DeletedAt.Valid {
		t := r.DeletedAt.Time
		u.DeletedAt = &t
	}
	return u, true, nil
}

// EmailOnlyCCsForUpdate locks the email-only copy rows for one address, on every
// ticket, and returns them. Only those rows are locked.
func (s *Store) EmailOnlyCCsForUpdate(ctx context.Context, email string) ([]ticket.EmailOnlyCC, error) {
	rows, err := s.q.EmailOnlyCCsForUpdate(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("locking email-only copies: %w", err)
	}
	out := make([]ticket.EmailOnlyCC, len(rows))
	for i, r := range rows {
		out[i] = ticket.EmailOnlyCC{ID: r.ID, TicketID: r.TicketID, Requester: r.ReporterUserID}
	}
	return out, nil
}

// LockCCRow locks one copy row on a ticket until the transaction ends, and
// reports whether it exists and whether it names an account.
func (s *Store) LockCCRow(ctx context.Context, ticketID, ccID uuid.UUID) (bool, bool, error) {
	uid, err := s.q.LockCCUserID(ctx, dbgen.LockCCUserIDParams{ID: ccID, TicketID: ticketID})
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("locking copy row: %w", err)
	}
	return true, uid.Valid, nil
}

// LinkCC gives an email-only copy row its account. It reports false when the
// row already had one.
func (s *Store) LinkCC(ctx context.Context, ccID, userID uuid.UUID) (bool, error) {
	n, err := s.q.LinkTicketCC(ctx, dbgen.LinkTicketCCParams{
		ID:     ccID,
		UserID: uuid.NullUUID{UUID: userID, Valid: true},
	})
	if err != nil {
		return false, fmt.Errorf("linking copy: %w", err)
	}
	return n > 0, nil
}

// RevokeCCTokens revokes the links of one copy row. The row keeps them, so they
// stay on the row, but no longer open the ticket as a guest.
func (s *Store) RevokeCCTokens(ctx context.Context, ccID uuid.UUID) error {
	if err := s.q.RevokeCCGuestTokens(ctx, uuid.NullUUID{UUID: ccID, Valid: true}); err != nil {
		return fmt.Errorf("revoking copy links: %w", err)
	}
	return nil
}

// RepointCCTokens moves the links of a merged copy row to the surviving row, and
// revokes them.
func (s *Store) RepointCCTokens(ctx context.Context, from, to uuid.UUID) error {
	if err := s.q.RepointCCGuestTokens(ctx, dbgen.RepointCCGuestTokensParams{
		CcID:   uuid.NullUUID{UUID: from, Valid: true},
		CcID_2: uuid.NullUUID{UUID: to, Valid: true},
	}); err != nil {
		return fmt.Errorf("re-pointing copy links: %w", err)
	}
	return nil
}

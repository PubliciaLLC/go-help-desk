package ticketstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// CC is one row of ticket_ccs: an address copied on a ticket (1.3.0). It is the
// domain's CCRecord, so the store and the domain cannot disagree on its shape.
//
// The two flags are facts about the row, not the tier. The tier is computed
// from them and the linked account's current role (§2.7a), so it is not stored.
type CC = ticket.CCRecord

// InsertCC is the requester's add. It inserts the address when the ticket has
// no row for it, and otherwise changes nothing: a requester can never raise a
// row's can_reply or staff_grant. An account already linked on the ticket under
// another address is also already there: the add changes nothing and does not
// fail. The result says whether a row was inserted.
func (s *Store) InsertCC(ctx context.Context, c CC) (bool, error) {
	n, err := s.q.InsertTicketCC(ctx, dbgen.InsertTicketCCParams{
		ID:            c.ID,
		TicketID:      c.TicketID,
		Email:         c.Email,
		UserID:        c.UserID,
		AddedBy:       c.AddedBy,
		CanReply:      c.CanReply,
		StaffGrant:    c.StaffGrant,
		AddedByUserID: c.AddedByUserID,
	})
	if err != nil {
		return false, fmt.Errorf("adding ticket CC: %w", err)
	}
	return n > 0, nil
}

// UpsertCC is the staff add. It adds an address to a ticket, or raises the
// flags of the row it already has. The flags only ever go up: an add never
// clears can_reply or staff_grant, and the store enforces that in SQL, not in
// the caller. c.ID and the other insert-only fields apply only when the row is
// new, and a re-add never links the row to an account or rewrites who added it.
// The result says whether anything changed, so the caller knows whether to
// audit the change. A requester's add goes through InsertCC, not here.
//
// Precondition: the caller, under the ticket lock, must resolve an account that
// is already linked on the ticket to that account's existing row (by user_id)
// and pass that row's address. Upserting a new address for a linked account
// fails with a unique violation on ticket_ccs_ticket_user.
func (s *Store) UpsertCC(ctx context.Context, c CC) (bool, error) {
	n, err := s.q.UpsertTicketCC(ctx, dbgen.UpsertTicketCCParams{
		ID:            c.ID,
		TicketID:      c.TicketID,
		Email:         c.Email,
		UserID:        c.UserID,
		AddedBy:       c.AddedBy,
		CanReply:      c.CanReply,
		StaffGrant:    c.StaffGrant,
		AddedByUserID: c.AddedByUserID,
	})
	if err != nil {
		return false, fmt.Errorf("adding ticket CC: %w", err)
	}
	return n > 0, nil
}

// ListCCs returns a ticket's CC rows, oldest first.
func (s *Store) ListCCs(ctx context.Context, ticketID uuid.UUID) ([]CC, error) {
	rows, err := s.q.ListTicketCCs(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("listing ticket CCs: %w", err)
	}
	out := make([]CC, len(rows))
	for i, r := range rows {
		out[i] = CC{
			ID: r.ID, TicketID: r.TicketID, Email: r.Email, UserID: r.UserID,
			AddedBy: r.AddedBy, CanReply: r.CanReply, StaffGrant: r.StaffGrant,
			AddedByUserID: r.AddedByUserID, CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

// CountCCs counts a ticket's CC rows. The caller must hold the ticket row lock
// (GetByIDForUpdate in the same transaction): the cap is checked against this
// count, and only the lock stops two adds at the last slot both passing it.
func (s *Store) CountCCs(ctx context.Context, ticketID uuid.UUID) (int, error) {
	n, err := s.q.CountTicketCCs(ctx, ticketID)
	if err != nil {
		return 0, fmt.Errorf("counting ticket CCs: %w", err)
	}
	return int(n), nil
}

// DeleteCC removes one CC row and, by cascade, its guest tokens. It reports
// whether a row was there to remove.
func (s *Store) DeleteCC(ctx context.Context, ticketID, ccID uuid.UUID) (bool, error) {
	n, err := s.q.DeleteTicketCC(ctx, dbgen.DeleteTicketCCParams{TicketID: ticketID, ID: ccID})
	if err != nil {
		return false, fmt.Errorf("deleting ticket CC: %w", err)
	}
	return n > 0, nil
}

// ClearCCOptOut removes an address's opt-out on a ticket, reporting whether one
// was there. A staff add does it, and the domain decides when.
func (s *Store) ClearCCOptOut(ctx context.Context, ticketID uuid.UUID, email string) (bool, error) {
	n, err := s.q.DeleteTicketCCOptOut(ctx, dbgen.DeleteTicketCCOptOutParams{TicketID: ticketID, Email: email})
	if err != nil {
		return false, fmt.Errorf("clearing CC opt-out: %w", err)
	}
	return n > 0, nil
}

// AddCCOptOut records that an address removed itself from a ticket. It is
// keyed by address, so it survives the account's deletion. Adding it twice is
// a no-op.
func (s *Store) AddCCOptOut(ctx context.Context, ticketID uuid.UUID, email string) error {
	if err := s.q.AddTicketCCOptOut(ctx, dbgen.AddTicketCCOptOutParams{TicketID: ticketID, Email: email}); err != nil {
		return fmt.Errorf("recording CC opt-out: %w", err)
	}
	return nil
}

// IsCCOptedOut reports whether an address has removed itself from a ticket.
func (s *Store) IsCCOptedOut(ctx context.Context, ticketID uuid.UUID, email string) (bool, error) {
	out, err := s.q.TicketCCOptedOut(ctx, dbgen.TicketCCOptedOutParams{TicketID: ticketID, Email: email})
	if err != nil {
		return false, fmt.Errorf("reading CC opt-out: %w", err)
	}
	return out, nil
}

// LinkedCCFor is the copy row on a ticket that names the account userID, when
// the account is live, enabled and not a service account. It reports false for
// no such row, which is not an error.
func (s *Store) LinkedCCFor(ctx context.Context, ticketID, userID uuid.UUID) (ticket.LinkedCC, bool, error) {
	r, err := s.q.GetLinkedTicketCC(ctx, dbgen.GetLinkedTicketCCParams{
		TicketID: ticketID,
		UserID:   uuid.NullUUID{UUID: userID, Valid: true},
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ticket.LinkedCC{}, false, nil
	}
	if err != nil {
		return ticket.LinkedCC{}, false, fmt.Errorf("reading the linked ticket CC: %w", err)
	}
	return ticket.LinkedCC{
		ID: r.ID,
		Row: ticket.CCRow{
			Linked:     true,
			AddedBy:    ticket.CCAddedBy(r.AddedBy),
			CanReply:   r.CanReply,
			StaffGrant: r.StaffGrant,
		},
	}, true, nil
}

// CreateCCGuestToken stores the hash of a CC's own link. The raw token is
// never stored, as for the guest's link.
func (s *Store) CreateCCGuestToken(ctx context.Context, id, ticketID, ccID uuid.UUID, hash string, expiresAt time.Time) error {
	if err := s.q.CreateCCGuestAccessToken(ctx, dbgen.CreateCCGuestAccessTokenParams{
		ID:        id,
		TicketID:  ticketID,
		CcID:      uuid.NullUUID{UUID: ccID, Valid: true},
		TokenHash: hash,
		ExpiresAt: expiresAt,
	}); err != nil {
		return fmt.Errorf("creating CC guest token: %w", err)
	}
	return nil
}

// DeleteCCGuestTokens rotates one CC's link: it removes that CC's tokens and
// nothing else. The guest's link and the other CCs' links are untouched.
func (s *Store) DeleteCCGuestTokens(ctx context.Context, ccID uuid.UUID, before time.Time) error {
	err := s.q.DeleteCCGuestAccessTokens(ctx, dbgen.DeleteCCGuestAccessTokensParams{
		CcID: uuid.NullUUID{UUID: ccID, Valid: true}, Before: sql.NullTime{Time: before, Valid: !before.IsZero()},
	})
	if err != nil {
		return fmt.Errorf("deleting CC guest tokens: %w", err)
	}
	return nil
}

// TicketAndCCByGuestToken resolves a token to its ticket and to the CC row it
// belongs to. cc is invalid for the guest's own link. A revoked or expired
// token returns ticket.ErrGuestTokenNotFound, the same as an unknown one.
func (s *Store) TicketAndCCByGuestToken(ctx context.Context, hash string) (ticket.Ticket, uuid.NullUUID, error) {
	row, err := s.q.GetTicketByGuestToken(ctx, hash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ticket.Ticket{}, uuid.NullUUID{}, ticket.ErrGuestTokenNotFound
		}
		return ticket.Ticket{}, uuid.NullUUID{}, fmt.Errorf("resolving guest token: %w", err)
	}
	return fromRow(guestTicketRow(row)), row.CcID, nil
}

// guestTicketRow is the ticket columns of a guest token lookup. The lookup adds
// cc_id, so the generated row no longer has ticketRow's exact fields and cannot
// be converted to it in one step; this copies them.
func guestTicketRow(r dbgen.GetTicketByGuestTokenRow) ticketRow {
	return ticketRow{
		ID: r.ID, TrackingNumber: r.TrackingNumber, Subject: r.Subject,
		Description: r.Description, CategoryID: r.CategoryID, TypeID: r.TypeID,
		ItemID: r.ItemID, Priority: r.Priority, StatusID: r.StatusID,
		AssigneeUserID: r.AssigneeUserID, AssigneeGroupID: r.AssigneeGroupID,
		ReporterUserID: r.ReporterUserID, GuestEmail: r.GuestEmail,
		ResolutionNotes: r.ResolutionNotes, ResolvedAt: r.ResolvedAt,
		ClosedAt: r.ClosedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		GuestName: r.GuestName, GuestPhone: r.GuestPhone, PendingSince: r.PendingSince,
		SlaPausedSeconds: r.SlaPausedSeconds, ReopenCount: r.ReopenCount,
		LastReopenedAt: r.LastReopenedAt, PausedSecondsAtLastReopen: r.PausedSecondsAtLastReopen,
		DescriptionFormat: r.DescriptionFormat, SourceChannel: r.SourceChannel,
	}
}

// RevokedCCLinkByToken resolves a copy's own link once it is revoked and not
// expired: the ticket, the copy row and the row's account. Any other token,
// live or expired or unknown, is ticket.ErrCCLinkNotFound.
func (s *Store) RevokedCCLinkByToken(ctx context.Context, hash string) (ticket.CCLink, error) {
	r, err := s.q.GetRevokedCCLinkByTokenHash(ctx, hash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ticket.CCLink{}, ticket.ErrCCLinkNotFound
		}
		return ticket.CCLink{}, fmt.Errorf("reading the revoked copy link: %w", err)
	}
	return ticket.CCLink{TicketID: r.TicketID, CCID: r.CcID.UUID, UserID: r.UserID}, nil
}

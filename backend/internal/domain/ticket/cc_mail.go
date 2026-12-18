package ticket

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// CopyMail is the send step's decision for one copy row, taken when its mail is
// sent: the address it goes to, whether it carries the copy's own link, and
// whether the copy is read-only (its mail then ends with the read-only notice).
type CopyMail struct {
	// Email is the address mailed now. For a linked row it is the account's
	// current address (N6, mail is read at send).
	Email string
	// Own is true for an email-only copy, which is mailed its own link. A linked
	// copy signs in instead.
	Own bool
	// ReadOnly is true when the copy's effective tier is read.
	ReadOnly bool
}

// DecideCopyMail decides whether copy row r is mailed at send time, and how.
//
// account is the linked account as it is now, nil when none was found. A
// linked row whose account is disabled, deleted, a service account or has no
// address is not mailed (the mail is inert, as the row is at use). reaches says
// the copy reaches this ticket, whether linked or email-only: the switch, the
// guest position and the ticket's kind, which the caller computes. A copy that
// does not reach it is a stranger to it and is mailed nothing. taken are the
// addresses already mailed about this change, "" ignored: a copy at one of them
// is not mailed again. They are the requester's address and each staff member's
// the change mails, since staff mail wins, then the requester's, then the copy's
// (design §3.4).
//
// The tier is computed from the account's current role, as EffectiveCCAccess
// does everywhere else, so a promotion or demotion changes the notice at once.
func DecideCopyMail(r CCRecord, account *user.User, reaches bool, taken ...string) (CopyMail, bool) {
	if !reaches {
		return CopyMail{}, false
	}
	row := CCRow{Linked: r.UserID.Valid, AddedBy: CCAddedBy(r.AddedBy), CanReply: r.CanReply, StaffGrant: r.StaffGrant}
	acting := viewer.Requester
	var m CopyMail
	if row.Linked {
		if account == nil || !account.IsActive() || account.ServiceAccount || account.Email == "" {
			return CopyMail{}, false
		}
		m.Email = strings.ToLower(account.Email)
		switch account.Role {
		case user.RoleStaff:
			acting = viewer.Staff
		case user.RoleAdmin:
			acting = viewer.Admin
		}
	} else {
		m.Email, m.Own = strings.ToLower(r.Email), true
	}
	for _, addr := range taken {
		if addr != "" && strings.EqualFold(m.Email, addr) {
			return CopyMail{}, false
		}
	}
	m.ReadOnly = EffectiveCCAccess(row, acting) == CCRead
	return m, true
}

// CopyRecord is the copy row id on ticketID, as it is now. ok is false when the
// row is not on that ticket (removed, or never there).
func (s *Service) CopyRecord(ctx context.Context, ticketID, ccID uuid.UUID) (CCRecord, bool, error) {
	rows, err := s.store.ListCCs(ctx, ticketID)
	if err != nil {
		return CCRecord{}, false, fmt.Errorf("reading copy recipients: %w", err)
	}
	r, ok := findCC(rows, ccID)
	return r, ok, nil
}

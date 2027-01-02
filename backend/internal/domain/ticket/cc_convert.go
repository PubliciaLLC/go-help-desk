package ticket

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Conversion of email-only copy rows on proof (1.3.0, design §2.3). A copy
// added for an address with no account is linked to that account when the
// account proves the address: signup, password reset, OIDC or SAML. The proofs
// call ConvertEmailOnlyCCs in their own transaction.

// AuditActionCCLinked is written once for each row that converts.
const AuditActionCCLinked = "cc_linked"

// CCLinkedVia names the proof that converted copy rows. It is the audit's
// cc_linked_via, one of these four and no other.
type CCLinkedVia string

const (
	ConvertedBySignup        CCLinkedVia = "signup"
	ConvertedByPasswordReset CCLinkedVia = "password_reset"
	ConvertedByOIDC          CCLinkedVia = "oidc"
	ConvertedBySAML          CCLinkedVia = "saml"
)

func (v CCLinkedVia) valid() bool {
	switch v {
	case ConvertedBySignup, ConvertedByPasswordReset, ConvertedByOIDC, ConvertedBySAML:
		return true
	}
	return false
}

// EmailOnlyCC is an email-only copy row that a proof may convert: the row, the
// ticket it is on, and that ticket's requester when the requester is an account.
type EmailOnlyCC struct {
	ID        uuid.UUID
	TicketID  uuid.UUID
	Requester uuid.NullUUID
}

// ccConvertible is the one rule every proof shares (§2.3). The account must hold
// the proven address now, be live, not a service account, and have the role
// user. Staff and admin accounts never take a copy row. When the list of allowed
// email domains is set, the address must be on it.
func ccConvertible(address string, acct user.User, domains []string) bool {
	if acct.Role != user.RoleUser || !acct.IsActive() || acct.ServiceAccount {
		return false
	}
	if !strings.EqualFold(address, acct.Email) {
		return false
	}
	return user.IsEmailDomainAllowed(address, domains)
}

// ConvertEmailOnlyCCs links the email-only copy rows for address to the account
// userID, after the account proved the address. It reports how many rows
// converted. When the account may not convert (ccConvertible says no), nothing
// converts and the answer is 0 with no error, so a proof is never refused
// because of a copy. Everything it writes commits in one transaction, with one
// cc_linked entry per row.
func (s *Service) ConvertEmailOnlyCCs(ctx context.Context, userID uuid.UUID, address string, via CCLinkedVia) (int, error) {
	if !via.valid() {
		return 0, fmt.Errorf("converting copies: unknown proof %q", via)
	}
	addr := strings.ToLower(strings.TrimSpace(address))
	converted := 0
	err := s.atomic.InTx(ctx, func(st Store, au audit.Store, _ *notification.Changes) error {
		acct, ok, err := st.CCAccount(ctx, userID)
		if err != nil {
			return fmt.Errorf("reading the account: %w", err)
		}
		domains, err := s.ccDomains(ctx)
		if err != nil {
			return fmt.Errorf("reading the allowed domains: %w", err)
		}
		if !ok || !ccConvertible(addr, acct, domains) {
			return nil
		}
		rows, err := st.EmailOnlyCCsForUpdate(ctx, addr)
		if err != nil {
			return fmt.Errorf("locking copies: %w", err)
		}
		for _, r := range rows {
			merged, err := convertCC(ctx, st, r, userID)
			if err != nil {
				return err
			}
			after := map[string]any{
				"cc_id":         r.ID.String(),
				"cc_user_id":    userID.String(),
				"merged":        merged,
				"cc_linked_via": string(via),
			}
			if err := au.Create(ctx, auditEntry(&userID, "ticket", r.TicketID, AuditActionCCLinked, nil, after)); err != nil {
				return fmt.Errorf("auditing %s: %w", AuditActionCCLinked, err)
			}
			converted++
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("converting copies: %w", err)
	}
	return converted, nil
}

// convertCC converts one email-only row, or merges it away, and reports which.
// A requester's own row is deleted with its links: the requester reaches the
// ticket without a copy. A row whose account is already a copy on the ticket
// is deleted too, and its links move to that surviving row. Otherwise the row
// is linked and its links are revoked.
func convertCC(ctx context.Context, st Store, r EmailOnlyCC, userID uuid.UUID) (bool, error) {
	if r.Requester.Valid && r.Requester.UUID == userID {
		return true, deleteConvertedCC(ctx, st, r.TicketID, r.ID)
	}
	surviving, linked, err := st.LinkedCCFor(ctx, r.TicketID, userID)
	if err != nil {
		return false, fmt.Errorf("reading the account's copy: %w", err)
	}
	if linked {
		if err := st.RepointCCTokens(ctx, r.ID, surviving.ID); err != nil {
			return false, fmt.Errorf("re-pointing copy links: %w", err)
		}
		return true, deleteConvertedCC(ctx, st, r.TicketID, r.ID)
	}
	ok, err := st.LinkCC(ctx, r.ID, userID)
	if err != nil {
		return false, fmt.Errorf("linking copy: %w", err)
	}
	if !ok {
		return false, errors.New("linking copy: the row is no longer email-only")
	}
	if err := st.RevokeCCTokens(ctx, r.ID); err != nil {
		return false, fmt.Errorf("revoking copy links: %w", err)
	}
	return false, nil
}

func deleteConvertedCC(ctx context.Context, st Store, ticketID, ccID uuid.UUID) error {
	ok, err := st.DeleteCC(ctx, ticketID, ccID)
	if err != nil {
		return fmt.Errorf("merging copy: %w", err)
	}
	if !ok {
		return errors.New("merging copy: the row is gone")
	}
	return nil
}

// ccDomains reads the allowed email domains, or none when they are not wired.
func (s *Service) ccDomains(ctx context.Context) ([]string, error) {
	if s.cc.AllowedDomains == nil {
		return nil, nil
	}
	return s.cc.AllowedDomains(ctx)
}

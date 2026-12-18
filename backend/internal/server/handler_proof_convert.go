package server

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// convertCopies links the copy rows for address to the account userID, after
// the account proved the address by signup, a password reset, OIDC or SAML
// (design §2.3). It runs after the proof has committed and never fails the
// proof: a failure is logged with ids only, and the rows convert at the next
// proof. Nothing is sent to the caller, so the proof's answer is the same
// whether or not a copy converts.
func (s *Server) convertCopies(ctx context.Context, userID uuid.UUID, address string, via ticket.CCLinkedVia) {
	if s.tickets == nil || address == "" {
		return
	}
	if _, err := s.tickets.ConvertEmailOnlyCCs(ctx, userID, address, via); err != nil {
		slog.ErrorContext(ctx, "copy conversion failed", "user_id", userID, "via", string(via), "error", err)
	}
}

package ticket_test

import (
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// The server wires *ratelimit.Limiter into CCDeps; this stops the two drifting apart.
var _ ticket.CCBudget = (*ratelimit.Limiter)(nil)

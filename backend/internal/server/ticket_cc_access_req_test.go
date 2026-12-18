package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// TestRequesterFor_NilForACC: the Requester line goes to staff and administrators
// only. A copy's actor is the request's actor with its role set to user (see
// requireTicketAccess), so it gets no line.
func TestRequesterFor_NilForACC(t *testing.T) {
	var s Server
	got := s.requesterFor(context.Background(), &authmw.Actor{Role: user.RoleUser}, ticket.Ticket{})
	require.Nil(t, got)
}

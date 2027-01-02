package ticket_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A new ticket needs a description, whoever files it. ValidateCreate says so
// too: a filing on someone's behalf asks it before it looks the address up.
func TestCreate_ADescriptionIsRequired(t *testing.T) {
	ctx := context.Background()
	guest := "guest@example.test"
	for name, in := range map[string]ticket.CreateInput{
		"an account": {SourceChannel: ticket.ChannelWeb, ReporterUserID: ptr(uuid.New())},
		"a guest":    {SourceChannel: ticket.ChannelGuest, GuestEmail: &guest},
		"MCP":        {SourceChannel: ticket.ChannelMCP, ReporterUserID: ptr(uuid.New())},
	} {
		for _, blank := range []string{"", " \n\t"} {
			t.Run(name, func(t *testing.T) {
				h := newHarness(t)
				in.Subject, in.CategoryID, in.DescriptionFormat = "s", uuid.New(), ticket.TextFormatPlain
				in.Description = blank
				_, err := h.svc.Create(ctx, in)
				require.ErrorIs(t, err, ticket.ErrValidation)
				require.ErrorContains(t, err, "description is required")
				require.ErrorContains(t, h.svc.ValidateCreate(ctx, in), "description is required")
				require.Zero(t, h.store.creates)
			})
		}
	}
}

// A ticket from before the rule may have no description. It can still be worked,
// resolved, closed and followed up.
func TestATicketWithNoDescription_StillWorks(t *testing.T) {
	ctx := context.Background()
	admin := ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleAdmin}
	closedTicket := func(h *prioHarness) ticket.Ticket {
		tk := h.seedMedium()
		tk.Description = ""
		h.store.seed(tk)
		high := ticket.PriorityHigh
		_, err := h.svc.Update(ctx, tk.ID, ticket.Patch{Priority: &high}, admin)
		require.NoError(t, err)
		_, err = h.svc.Resolve(ctx, tk.ID, "done", admin)
		require.NoError(t, err)
		require.NoError(t, h.svc.CloseAs(ctx, tk.ID, admin))
		return tk
	}
	t.Run("staff follow-up", func(t *testing.T) {
		h := newPrioHarness(t)
		_, err := h.svc.CreateFollowUp(ctx, closedTicket(h).ID, "GHD", ticket.ChannelWeb, admin)
		require.NoError(t, err)
	})
	t.Run("requester follow-up", func(t *testing.T) {
		h := newPrioHarness(t)
		tk := closedTicket(h)
		_, err := h.svc.CreateRequesterFollowUpKeeping(ctx, tk.ID, "GHD", ticket.ChannelWeb,
			ticket.Actor{UserID: tk.ReporterUserID, Role: user.RoleUser}, catalogue.Levels{}, nil)
		require.NoError(t, err)
	})
}

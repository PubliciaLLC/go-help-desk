package server_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A requester's follow-up asks whether the closed ticket's classification is
// still open. When that question cannot be answered (the database is down) the
// answer is a fault, not "your request is invalid": a 500 on REST, the generic
// "failed" over MCP, and the raw text of the failure reaches neither.
func TestRequesterFollowUp_ALookupFaultIsAFaultNotARefusal(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	closed := reporterClosedTicket(t, h)
	h.srv.FailCategoryListForTest(categorystore.New(h.q))

	t.Run("REST", func(t *testing.T) {
		res := h.doAsUser(t, http.MethodPost, "/api/v1/tickets/"+closed.ID.String()+"/follow-up", nil)
		body := readBody(t, res)
		require.Equal(t, http.StatusInternalServerError, res.StatusCode, body)
		require.NotContains(t, body, "injected")
		require.NotContains(t, body, "SQLSTATE")
	})

	t.Run("MCP", func(t *testing.T) {
		c := mcpTransports[0].open(t, h, h.asRequester)
		got := mcpRefused(t, c, "create_follow_up", map[string]any{"ticket_id": closed.ID.String()})
		require.Equal(t, "create follow-up failed", got)
	})

	links, err := h.ticketSvc.ListLinks(t.Context(), closed.ID)
	require.NoError(t, err)
	require.Empty(t, links, "nothing was created")
}

// The same for the two reads after the category list: the type and the item the
// follow-up carries over. The follow-up looks at them once to decide what to
// carry (TestFollowUp_AFaultWhileDecidingWhatToKeepFilesNothing); the requester's
// creation rule asks again, and that failing is a fault, not "type_id does not belong to
// category_id" (a refusal that would blame the caller). Without the two branches
// in requesterClassificationOpen it would be exactly that.
func TestRequesterFollowUp_ATypeOrItemReadFaultIsAFaultNotARefusal(t *testing.T) {
	for name, fail := range map[string]func(*harness){
		"the type read": func(h *harness) { h.srv.FailSecondTypeReadForTest(categorystore.New(h.q)) },
		"the item read": func(h *harness) { h.srv.FailSecondItemReadForTest(categorystore.New(h.q)) },
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			setChoice(t, h, usersItemKey, true)
			ty, err := h.categorySvc.CreateTypeWithDescription(ctx, h.catID, "Hardware", "d", 1)
			require.NoError(t, err)
			it, err := h.categorySvc.CreateItemWithDescription(ctx, ty.ID, "Laptop", "d", 1)
			require.NoError(t, err)
			tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
				Subject: "Laptop will not boot", Description: "black screen", CategoryID: h.catID, TypeID: &ty.ID, ItemID: &it.ID,
				ReporterUserID: &h.userID})
			require.NoError(t, err)
			require.NoError(t, h.ticketSvc.Close(ctx, tk.ID, ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}))

			// Each surface starts the count again: the first look is the one that
			// passes.
			t.Run("REST", func(t *testing.T) {
				fail(h)
				res := h.doAsUser(t, http.MethodPost, "/api/v1/tickets/"+tk.ID.String()+"/follow-up", nil)
				body := readBody(t, res)
				require.Equal(t, http.StatusInternalServerError, res.StatusCode, body)
				require.NotContains(t, body, "injected")
				require.NotContains(t, body, "SQLSTATE")
				require.NotContains(t, body, "does not belong")
			})
			t.Run("MCP", func(t *testing.T) {
				fail(h)
				c := mcpTransports[0].open(t, h, h.asRequester)
				require.Equal(t, "create follow-up failed", mcpRefused(t, c, "create_follow_up", map[string]any{"ticket_id": tk.ID.String()}))
			})
			links, err := h.ticketSvc.ListLinks(ctx, tk.ID)
			require.NoError(t, err)
			require.Empty(t, links, "nothing was created")
		})
	}
}

// A staff follow-up is routed too. A group lookup that fails is a 500, and the
// follow-up is not filed: the ticket count does not move.
func TestStaffFollowUp_ARoutingFaultIs500AndFilesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	closed := reporterClosedTicket(t, h)
	before := ticketCount(t, h)

	f := failStatement(h, "name: ListGroupsInScope :many")
	res := h.doSession(t, h.session(t, asStaff), http.MethodPost, "/api/v1/tickets/"+closed.ID.String()+"/follow-up", nil)
	requireInternal(t, res.StatusCode, readBody(t, res))
	require.Positive(t, f.hits)
	require.Equal(t, before, ticketCount(t, h), "nothing was filed")
}

// The first look, which decides what a requester's or a guest's follow-up keeps.
// A read that fails is not an archived level: filed without its type, the
// follow-up would go to the wrong queue and nobody would know.
func TestFollowUp_AFaultWhileDecidingWhatToKeepFilesNothing(t *testing.T) {
	for _, query := range []string{"name: GetType :one", "name: GetItem :one"} {
		for _, guest := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s guest=%v", query, guest), func(t *testing.T) {
				h, cleanup := newHarness(t)
				defer cleanup()
				tree := buildChoiceTree(t, h)
				setChoice(t, h, admin.KeyGuestSubmissionEnabled, true)
				orig, token := closedFor(t, h, tree, guest)
				before := ticketCount(t, h)

				f := failStatement(h, query)
				var res *http.Response
				if guest {
					res = h.doGuest(t, http.MethodPost, "/api/v1/guest/follow-up", token, nil)
				} else {
					res = h.doAsUser(t, http.MethodPost, "/api/v1/tickets/"+orig.ID.String()+"/follow-up", nil)
				}
				requireInternal(t, res.StatusCode, readBody(t, res))
				require.Positive(t, f.hits)
				require.Equal(t, before, ticketCount(t, h), "nothing was filed")
			})
		}
	}
}

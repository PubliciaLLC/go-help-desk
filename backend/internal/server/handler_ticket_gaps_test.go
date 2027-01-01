package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// Ticket create, reply, classification and routing behaviours that had no test
// (#1037).

// A replay spends no unit of the requester's own reply budget (20 an hour per
// ticket, #558).
func TestIdempotencyKey_ReplaySpendsNoRequesterReplyUnit(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	as := h.asKey(h.asRequester)
	tk := answerOf(t, h.keyed(t, as, http.MethodPost, idemCreatePath, nil, h.newTicketBody(nil)))
	require.Equal(t, http.StatusCreated, tk.status, tk.body)
	path := replyPath(tk.id)
	reply := func(keys []string, words string) *http.Response {
		return h.keyed(t, as, http.MethodPost, path, keys, bodyJSON(t, map[string]any{"body": words}))
	}

	first := reply([]string{"k"}, "any news?")
	require.Equal(t, http.StatusCreated, first.StatusCode, readBody(t, first))
	for i := 0; i < 25; i++ {
		res := reply([]string{"k"}, "any news?")
		require.Equal(t, http.StatusCreated, res.StatusCode, "replay %d: %s", i, readBody(t, res))
		require.Equal(t, "true", res.Header.Get(idemReplayed))
	}
	// One unit is spent: 19 more replies are allowed, then 429.
	for i := 0; i < 19; i++ {
		res := reply(nil, fmt.Sprintf("more %d", i))
		require.Equal(t, http.StatusCreated, res.StatusCode, "reply %d: %s", i, readBody(t, res))
		res.Body.Close()
	}
	res := reply(nil, "one too many")
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
	res.Body.Close()
}

// A replay does not hand back a reply the caller may no longer read. Nothing in
// the product turns a public reply internal, so the row is changed underneath to
// reach the check: a caller who has lost the whole ticket is stopped earlier, by
// the ticket gate, and never gets this far.
func TestIdempotencyKey_ReplayOfAReplyTheCallerCanNoLongerReadIs404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	as := h.asKey(h.asRequester)
	tk := answerOf(t, h.keyed(t, as, http.MethodPost, idemCreatePath, nil, h.newTicketBody(nil)))
	require.Equal(t, http.StatusCreated, tk.status, tk.body)
	body := bodyJSON(t, map[string]any{"body": "any news?"})
	first := answerOf(t, h.keyed(t, as, http.MethodPost, replyPath(tk.id), []string{"k"}, body))
	require.Equal(t, http.StatusCreated, first.status, first.body)

	_, err := h.tx.ExecContext(context.Background(), `UPDATE ticket_replies SET internal = TRUE WHERE id = $1`, first.id)
	require.NoError(t, err)

	res := h.keyed(t, as, http.MethodPost, replyPath(tk.id), []string{"k"}, body)
	require.Equal(t, http.StatusNotFound, res.StatusCode)
	require.Empty(t, res.Header.Get(idemReplayed))
	code, _ := envelopeOf(t, res)
	require.Equal(t, "not_found", code)
}

// sweptKeyStore is a claim that finds the key taken while no row can be read:
// the other request's row was swept between the refused claim and the lookup.
type sweptKeyStore struct{ ticket.Store }

func (sweptKeyStore) ClaimIdempotencyKey(context.Context, ticket.IdempotencyClaim, uuid.UUID, *uuid.UUID) (bool, error) {
	return false, nil
}

type sweptKeyAtomic struct {
	ticket.Atomic
	armed *atomic.Bool
}

func (a sweptKeyAtomic) InTx(ctx context.Context, fn func(ticket.Store, audit.Store, *notification.Changes) error) error {
	return a.Atomic.InTx(ctx, func(st ticket.Store, au audit.Store, ch *notification.Changes) error {
		if a.armed.Load() {
			st = sweptKeyStore{st}
		}
		return fn(st, au, ch)
	})
}

// Today's answer, recorded rather than endorsed: both doors say 500 and write
// nothing.
func TestIdempotencyKey_TakenKeyWithNoRowIs500(t *testing.T) {
	armed := &atomic.Bool{}
	h, cleanup := newHarnessWrapped(t, func(next ticket.Atomic) ticket.Atomic {
		return sweptKeyAtomic{Atomic: next, armed: armed}
	})
	defer cleanup()
	tid := createTicketIDAsAdmin(t, h)
	tickets := ticketCount(t, h)
	armed.Store(true)

	for door, req := range map[string]struct{ path, body string }{
		"create": {idemCreatePath, h.newTicketBody(nil)},
		"reply":  {replyPath(tid), bodyJSON(t, map[string]any{"body": "hello"})},
	} {
		res := h.keyed(t, h.asKey(h.adminKey), http.MethodPost, req.path, []string{"swept-" + door}, req.body)
		require.Equal(t, http.StatusInternalServerError, res.StatusCode, door)
		code, _ := envelopeOf(t, res)
		require.Equal(t, "internal_error", code, door)
	}
	require.Equal(t, tickets, ticketCount(t, h))
	require.Zero(t, h.replyCount(t, tid))
}

// Category, type and item names are not unique, and a node may be added under
// an archived parent.
func TestCatalogue_DuplicateNamesAndAddingUnderAnArchivedParent(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	create := func(path, name string) string {
		t.Helper()
		res := h.doAsAdmin(t, http.MethodPost, path, map[string]any{"name": name})
		a := answerOf(t, res)
		require.Equal(t, http.StatusCreated, a.status, "%s %q: %s", path, name, a.body)
		require.NotEmpty(t, a.id)
		return a.id
	}
	archive := func(path string) {
		t.Helper()
		res := h.doAsAdmin(t, http.MethodPatch, path, map[string]any{"active": false})
		defer res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode, "%s: %s", path, readBody(t, res))
	}
	const cats = "/api/v1/admin/categories"

	cat := create(cats, "Twin")
	require.NotEqual(t, cat, create(cats, "Twin"))
	types := cats + "/" + cat + "/types"
	tp := create(types, "Twin")
	require.NotEqual(t, tp, create(types, "Twin"))
	items := types + "/" + tp + "/items"
	require.NotEqual(t, create(items, "Twin"), create(items, "Twin"))

	archive(types + "/" + tp)
	create(items, "Under an archived type")
	archive(cats + "/" + cat)
	create(types, "Under an archived category")
}

func TestPatchTicket_ChangingOnlyTheCategoryClearsTypeAndItem(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tp, err := h.categorySvc.CreateType(ctx, h.catID, "Laptop", "", 1)
	require.NoError(t, err)
	item, err := h.categorySvc.CreateItem(ctx, tp.ID, "Dock", "", 1)
	require.NoError(t, err)
	other, err := h.categorySvc.CreateCategory(ctx, "Other", "", 2)
	require.NoError(t, err)

	made := answerOf(t, h.keyed(t, h.asKey(h.adminKey), http.MethodPost, idemCreatePath, nil,
		h.newTicketBody(map[string]any{"type_id": tp.ID.String(), "item_id": item.ID.String()})))
	require.Equal(t, http.StatusCreated, made.status, made.body)
	id := uuid.MustParse(made.id)
	before, err := h.ticketSvc.GetByID(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, before.TypeID, "positive control")
	require.NotNil(t, before.ItemID, "positive control")

	res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+made.id, map[string]any{"category_id": other.ID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))

	after, err := h.ticketSvc.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, other.ID, after.CategoryID)
	require.Nil(t, after.TypeID)
	require.Nil(t, after.ItemID)
}

// When several linked groups match, the first by name gets the ticket. The ids
// and the order of insertion both put that group last, so neither can pick it
// by accident.
func TestRouting_TheFirstMatchingGroupByNameGetsTheTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	groups := []struct{ id, name string }{
		{"00000000-0000-4000-8000-000000000001", "Zulu"},
		{"00000000-0000-4000-8000-000000000002", "Mike"},
		{"ffffffff-ffff-4fff-bfff-ffffffffffff", "Alpha"},
	}
	for _, g := range groups {
		_, err := h.tx.ExecContext(ctx, `INSERT INTO groups (id, name) VALUES ($1, $2)`, g.id, g.name)
		require.NoError(t, err)
		res := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/groups/"+g.id+"/scopes", map[string]any{"category_id": h.catID})
		require.Equal(t, http.StatusNoContent, res.StatusCode, readBody(t, res))
	}

	made := answerOf(t, h.keyed(t, h.asKey(h.adminKey), http.MethodPost, idemCreatePath, nil, h.newTicketBody(nil)))
	require.Equal(t, http.StatusCreated, made.status, made.body)
	got, err := h.ticketSvc.GetByID(ctx, uuid.MustParse(made.id))
	require.NoError(t, err)
	require.NotNil(t, got.AssigneeGroupID)
	require.Equal(t, groups[2].id, got.AssigneeGroupID.String(), "Alpha")
}

// sendTwice posts the same body to a group twice, both of which must be
// accepted, and returns how many rows the group's list then holds.
func sendTwice(t *testing.T, h *harness, list string, body map[string]any) int {
	t.Helper()
	g, err := h.groupSvc.Create(context.Background(), "Desk", "")
	require.NoError(t, err)
	path := "/api/v1/admin/groups/" + g.ID.String() + list
	for i := 0; i < 2; i++ {
		res := h.doAsAdminSession(t, http.MethodPost, path, body)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "#%d: %s", i, readBody(t, res))
	}
	res := h.doAsAdmin(t, http.MethodGet, path, nil)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	var rows []json.RawMessage
	require.NoError(t, json.NewDecoder(res.Body).Decode(&rows))
	return len(rows)
}

func TestAdminGroups_LinkingTheSameGroupTwiceChangesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.Equal(t, 1, sendTwice(t, h, "/scopes", map[string]any{"category_id": h.catID}))
}

func TestAdminGroups_AddingTheSameMemberTwiceChangesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.Equal(t, 1, sendTwice(t, h, "/members", map[string]any{"user_id": h.staffID}))
}

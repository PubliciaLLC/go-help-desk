package server_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// H3.10, WP-D3: PATCH, reopen, close and the list are parse + the service or the
// door + respond. The refusals that used to be written in the handlers are what
// these pin, on the real router, with the words they always had.

// ── the list door ───────────────────────────────────────────────────────────

// A scope that names none of the six is a mistake, said so: it used to be read
// as mine, which answered a typo with a list that looked right. An absent or
// empty one is the surface's default and is not a mistake.
func TestListTickets_UnknownScopeIs400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	fx := newListFixture(t, h)
	_ = fx

	for _, as := range []string{"admin", "staff", "user"} {
		for _, bad := range []string{"everything", "Mine", "my%20groups", "mine%20x", "1"} {
			t.Run(as+"/"+bad, func(t *testing.T) {
				got := h.listAs(t, as, "?scope="+bad)
				require.Equal(t, http.StatusBadRequest, got.status, string(got.raw))
				require.Equal(t, "bad_request", got.code)
				require.Equal(t, "unknown scope", got.message)
			})
		}
		for _, ok := range []string{"", "?scope=", "?scope=%20%20", "?scope=mine"} {
			t.Run(as+"/default "+ok, func(t *testing.T) {
				got := h.listAs(t, as, ok)
				require.Equal(t, http.StatusOK, got.status, string(got.raw))
			})
		}
	}

	t.Run("the door reads an absent scope as the surface's default", func(t *testing.T) {
		ctx := context.Background()
		staff := h.viewerOfRole(viewer.Staff, viewer.ViaWeb)
		mine, err := h.srv.ListTickets(ctx, staff, url.Values{}, ticket.ScopeMine)
		require.NoError(t, err)
		visible, err := h.srv.ListTickets(ctx, staff, url.Values{}, ticket.ScopeVisible)
		require.NoError(t, err)
		require.Equal(t, ticket.QueueMine, mine.Filter.Queue)
		require.Equal(t, ticket.QueueAny, visible.Filter.Queue)
		_, err = h.srv.ListTickets(ctx, staff, url.Values{"scope": {"everything"}}, ticket.ScopeVisible)
		require.ErrorIs(t, err, ticket.ErrValidation, "the same refusal on every surface")
	})
}

// The SLA setting is read in one place, the door, and says one thing: an empty
// list would read as "nothing is breached". It is read after the viewer is
// checked (a requester asking for sla is told it is not theirs), and only when
// the request uses SLA.
func TestListDoor_SLAOffOnce(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySLAEnabled, false))

	for _, q := range []string{"?sla=breached", "?sort=sla"} {
		for _, as := range []string{"admin", "staff"} {
			got := h.listAs(t, as, q)
			require.Equal(t, http.StatusBadRequest, got.status, as+q+" "+string(got.raw))
			require.Equal(t, "SLA tracking is off", got.message)
		}
		got := h.listAs(t, "user", q)
		require.Equal(t, http.StatusForbidden, got.status, "a requester is told it is not theirs, not that it is off: "+string(got.raw))
		require.Contains(t, got.message, "not available to requesters")
	}
	require.Equal(t, http.StatusOK, h.listAs(t, "staff", "").status, "a listing that does not use SLA does not care")

	// The door answers the same for a surface that is not REST.
	_, err := h.srv.ListTickets(ctx, h.viewerOfRole(viewer.Staff, viewer.ViaMCP), url.Values{"sla": {"breached"}}, ticket.ScopeVisible)
	require.ErrorIs(t, err, ticket.ErrValidation)
	require.EqualError(t, err, "SLA tracking is off")

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySLAEnabled, true))
	require.Equal(t, http.StatusOK, h.listAs(t, "staff", "?sla=breached").status)

	// Once: no handler of this package says it again.
	var holders []string
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		if strings.Contains(string(b), `"SLA tracking is off"`) {
			holders = append(holders, f)
		}
	}
	require.Equal(t, []string{"doors.go"}, holders, "the check is the list door's, and nobody else's")
}

// Both surfaces refuse the same limits and offsets, in REST's words, by one
// parser; only the default and the maximum differ.
func TestListDoor_PagingIsOneParserWithPerSurfaceLimits(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	for _, via := range []viewer.Via{viewer.ViaWeb, viewer.ViaMCP} {
		v := h.viewerOfRole(viewer.Staff, via)
		for q, want := range map[string]string{
			"limit=0": "limit must be a whole number from 1", "limit=abc": "limit must be a whole number from 1",
			"offset=-1": "offset must be a whole number from 0", "offset=1.5": "offset must be a whole number from 0",
		} {
			vals, err := url.ParseQuery(q)
			require.NoError(t, err)
			_, err = h.srv.ListTickets(ctx, v, vals, ticket.ScopeVisible)
			require.ErrorIs(t, err, ticket.ErrValidation, string(via)+" "+q)
			require.EqualError(t, err, want, string(via)+" "+q)
		}
	}
	limit := func(via viewer.Via, q string) int {
		vals, err := url.ParseQuery(q)
		require.NoError(t, err)
		got, err := h.srv.ListTickets(ctx, h.viewerOfRole(viewer.Staff, via), vals, ticket.ScopeVisible)
		require.NoError(t, err)
		return got.Filter.Limit
	}
	require.Equal(t, 100, limit(viewer.ViaWeb, ""))
	require.Equal(t, 200, limit(viewer.ViaWeb, "limit=5000"))
	require.Equal(t, 20, limit(viewer.ViaMCP, ""))
	require.Equal(t, 100, limit(viewer.ViaMCP, "limit=5000"))
}

// A group a scoped staff member is not in is refused by the door, so it is the
// same answer wherever the list is asked for.
func TestListDoor_GroupNotMemberRefusedOnEverySurface(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	fx := newListFixture(t, h)
	enableScope(t, h)
	ctx := context.Background()

	staff, err := h.srv.ViewerOf(ctx, actorOf(user.RoleStaff, h.staffID))
	require.NoError(t, err)
	for _, via := range []viewer.Via{viewer.ViaWeb, viewer.ViaMCP} {
		v := staff
		v.Via = via
		_, err := h.srv.ListTickets(ctx, v, url.Values{"assignee_group_id": {fx.other.String()}}, ticket.ScopeVisible)
		var fe *ticket.FilterError
		require.ErrorAs(t, err, &fe, string(via))
		require.Equal(t, ticket.FilterForbidden, fe.Kind)
		require.Equal(t, "you are not a member of that group", fe.Msg)
		_, err = h.srv.ListTickets(ctx, v, url.Values{"assignee_group_id": {fx.mine.String()}}, ticket.ScopeVisible)
		require.NoError(t, err, string(via)+": their own group")
	}
}

// The wording that changed: a requester naming a group is refused by the one
// filter check every requester filter goes through.
func TestListTickets_RequesterGroupFilterWording(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	fx := newListFixture(t, h)
	got := h.listAs(t, "user", "?assignee_group_id="+fx.mine.String())
	require.Equal(t, http.StatusForbidden, got.status)
	require.Equal(t, "forbidden", got.code)
	require.Equal(t, "assignee_group_id is not available to requesters", got.message)
}

// ── PATCH ───────────────────────────────────────────────────────────────────

// Who may change what is asked first, for every part of the request: a requester
// is refused as a requester whatever they sent, never told a value is wrong.
func TestPatch_RequesterIsRefusedBeforeAnythingIsValidated(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := openTicketOf(t, h)
	path := "/api/v1/tickets/" + tk.ID.String()

	cases := []struct {
		name    string
		body    map[string]any
		message string
	}{
		{"an invalid priority", map[string]any{"priority": "urgent"}, "you do not have permission to perform this action"},
		{"a valid priority", map[string]any{"priority": "high"}, "you do not have permission to perform this action"},
		{"a category that is not there", map[string]any{"category_id": uuid.NewString()}, "only staff can reclassify tickets"},
		{"an assignee that is not there", map[string]any{"assignee_user_id": uuid.NewString()}, "you do not have permission to perform this action"},
		{"clearing the assignee", map[string]any{"clear_assignee": true}, "you do not have permission to perform this action"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := h.doAsUser(t, http.MethodPatch, path, tc.body)
			b := readAll(t, res)
			require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
			require.Equal(t, "forbidden", errCode(t, b))
			require.Equal(t, tc.message, messageOf(t, b))
		})
	}

	// And staff are validated, with the words they always had.
	res := h.do(t, http.MethodPatch, path, map[string]any{"priority": "urgent"})
	b := readAll(t, res)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
	require.Equal(t, "priority must be one of critical, high, medium, low", messageOf(t, b))
}

// An account a ticket cannot be given to is refused in one answer, however it
// came to be one: not there, deleted, disabled, a service account, or a
// requester. The refusal used to say which, to anyone who held a staff
// credential.
func TestAssign_OneAnswerForEveryUnassignableAccount(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := openTicketOf(t, h)
	path := "/api/v1/tickets/" + tk.ID.String()

	accounts := unfileable(t, h)
	accounts["a requester"] = h.userID

	var answers = map[string]string{}
	for name, id := range accounts {
		res := h.do(t, http.MethodPatch, path, map[string]any{"assignee_user_id": id.String()})
		b := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, name+": "+string(b))
		require.Equal(t, "bad_request", errCode(t, b), name)
		answers[name] = messageOf(t, b)
	}
	require.Len(t, answers, 5)
	for name, a := range answers {
		require.Equal(t, answers["a requester"], a, name+" is answered as every other account is")
	}
	require.Contains(t, answers["a requester"], "that account cannot be given a ticket")

	// The same text over MCP, which has always asked the service.
	c := openMCP(t, h, h.apiKey)
	defer c.closeBody()
	out := c.call(t, "assign_ticket", map[string]any{"ticket_id": tk.ID.String(), "assignee_user_id": accounts["disabled"].String()})
	require.Contains(t, out, "that account cannot be given a ticket")

	after, err := h.ticketSvc.GetByID(context.Background(), tk.ID)
	require.NoError(t, err)
	require.Nil(t, after.AssigneeUserID, "nothing was assigned")
}

// ── reopen and close ────────────────────────────────────────────────────────

// The capability table's words are the words these routes always had.
func TestReopen_KeepsWords(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := reporterClosedTicket(t, h)
	path := "/api/v1/tickets/" + tk.ID.String() + "/reopen"

	res := h.doAsUser(t, http.MethodPost, path, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
	require.Equal(t, "forbidden", errCode(t, b))
	require.Equal(t, "users cannot directly reopen tickets", messageOf(t, b))
	require.Equal(t, ticket.StatusNameClosed, statusOf(t, h, tk.ID))

	// Staff are the policy's: off by default, 409 with its reason.
	res = h.do(t, http.MethodPost, path, nil)
	b = readAll(t, res)
	require.Equal(t, http.StatusConflict, res.StatusCode, string(b))
	require.Equal(t, "ticket_closed", errCode(t, b))
	setReopenPolicy(t, h, ticket.ReopenPolicyStaffAdmin)
	res = h.do(t, http.MethodPost, path, nil)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
}

func TestClose_KeepsWords(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := openTicketOf(t, h)
	path := "/api/v1/tickets/" + tk.ID.String() + "/close"

	for name, do := range map[string]func(*testing.T, string, string, any) *http.Response{"staff": h.do, "requester": h.doAsUser} {
		res := do(t, http.MethodPost, path, nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, name+": "+string(b))
		require.Equal(t, "forbidden", errCode(t, b), name)
		require.Equal(t, "only admins can close tickets", messageOf(t, b), name)
	}
	res := h.doAsAdmin(t, http.MethodPost, path, nil)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, ticket.StatusNameClosed, statusOf(t, h, tk.ID))
}

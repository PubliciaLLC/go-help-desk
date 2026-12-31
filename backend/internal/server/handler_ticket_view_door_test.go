package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// More of the view door (Server.TicketView) than the shape test covers: what it
// does with scope, with a fault, with the held custom field values and with a
// closed ticket's follow-up. The door takes the ticket as the caller authorised
// it, so the viewers here are handed tickets they could not have opened to see
// what the door itself decides.

// actorOfViewer is the adapter the view helpers take until they take the viewer
// themselves (D3 deletes it): nil for anybody who is not staff or an
// administrator, which is what keeps the SLA status, can_reopen and the
// quarantine marker away from a requester. FilterForViewer would not strip the
// first two (they are wrapper keys), so this is the only thing that does.
func TestActorOfViewer_UntilTheViewHelpersTakeTheViewer(t *testing.T) {
	id := uuid.New()
	cases := []struct {
		name string
		v    viewer.Viewer
		want *user.Role
	}{
		{"requester", viewer.Viewer{Kind: viewer.Requester, UserID: id}, nil},
		{"staff", viewer.Viewer{Kind: viewer.Staff, UserID: id}, rolePtr(user.RoleStaff)},
		{"admin", viewer.Viewer{Kind: viewer.Admin, UserID: id}, rolePtr(user.RoleAdmin)},
		{"guest", viewer.Viewer{Kind: viewer.Guest, GuestTicketID: id}, nil},
		{"anonymous", viewer.Viewer{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := server.ActorOfViewerForTest(tc.v)
			if tc.want == nil {
				require.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			require.Equal(t, *tc.want, got.Role)
			require.Equal(t, id, got.UserID)
		})
	}
}

func rolePtr(r user.Role) *user.Role { return &r }

// viewOf is what the door answers v for t, as the keys of the object.
func viewOf(t *testing.T, h *harness, v viewer.Viewer, tk ticket.Ticket, thread bool) map[string]json.RawMessage {
	t.Helper()
	out, err := h.srv.TicketView(context.Background(), v, tk, thread)
	require.NoError(t, err)
	b, err := json.Marshal(out)
	require.NoError(t, err)
	return keysOfBody(t, b)
}

// A staff member whose scope is enforced is shown a link only when the other end
// is one they may open, and a fault in reading an end is an error and not an
// empty panel. The ticket itself is the caller's word: the door does not ask
// again whether the viewer may open it.
func TestTicketView_DoorShapesForTheViewer_ScopedLinks(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	staff := ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}
	cat2, err := h.categorySvc.CreateCategoryWithDescription(ctx, "Elsewhere", "", 82)
	require.NoError(t, err)
	mk := func(cat uuid.UUID) ticket.Ticket {
		tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
			Subject: "Linked", Description: "x", CategoryID: cat, ReporterUserID: &h.userID})
		require.NoError(t, err)
		return tk
	}
	here, sameCat, elsewhere := mk(h.catID), mk(h.catID), mk(cat2.ID)
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, here.ID, sameCat.ID, ticket.LinkRelatedTo, staff))
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, here.ID, elsewhere.ID, ticket.LinkRelatedTo, staff))

	scopedTo := func(cat uuid.UUID) viewer.Viewer {
		v := h.viewerOfRole(viewer.Staff, viewer.ViaMCP)
		v.Scope = viewer.Scope{Enforced: true, Scopes: []viewer.ScopeRule{{CategoryID: cat}}}
		return v
	}
	linkedIDs := func(m map[string]json.RawMessage) []uuid.UUID {
		var ls []ticket.TicketLink
		if raw, ok := m["links"]; ok {
			require.NoError(t, json.Unmarshal(raw, &ls))
		}
		var ids []uuid.UUID
		for _, l := range ls {
			if l.SourceTicketID == here.ID {
				ids = append(ids, l.TargetTicketID)
			} else {
				ids = append(ids, l.SourceTicketID)
			}
		}
		return ids
	}

	// the scope covers this ticket's category: the same-category end is shown and
	// the other category's is not
	require.Equal(t, []uuid.UUID{sameCat.ID}, linkedIDs(viewOf(t, h, scopedTo(h.catID), here, true)))
	// the scope covers only the other end: the door still takes the ticket as the
	// caller's word, so the end it can open is shown and the ticket itself is not
	// asked about again
	require.Equal(t, []uuid.UUID{elsewhere.ID}, linkedIDs(viewOf(t, h, scopedTo(cat2.ID), here, true)))
	// no scope enforced: every link
	require.ElementsMatch(t, []uuid.UUID{sameCat.ID, elsewhere.ID},
		linkedIDs(viewOf(t, h, h.viewerOfRole(viewer.Staff, viewer.ViaMCP), here, true)))

	// a fault reading an end is an error, not "not visible"
	t.Run("a fault reading a link end", func(t *testing.T) {
		inner := h.rec.DBTX
		h.rec.DBTX = faultDB{DBTX: inner, fail: func(q string, args []any) bool {
			return strings.Contains(q, "GetTicketByID") && !strings.Contains(q, "ForUpdate") && hasArg(args, sameCat.ID)
		}}
		defer func() { h.rec.DBTX = inner }()
		_, err := h.srv.TicketView(ctx, scopedTo(h.catID), here, true)
		require.Error(t, err)
		require.NotErrorIs(t, err, ticket.ErrNotFound)
	})
}

// A link whose other end cannot be found is not one the viewer can open: it is
// left out, and the view is still answered. (The two ends of a stored link
// cannot be made to disagree with the tickets table, so the read of one end is
// pointed at an id that is nobody's.)
func TestTicketView_DoorShapesForTheViewer_ALinkEndThatIsNotThere(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	staff := ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}
	mk := func() ticket.Ticket {
		tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
			Subject: "Linked", Description: "x", CategoryID: h.catID, ReporterUserID: &h.userID})
		require.NoError(t, err)
		return tk
	}
	here, gone := mk(), mk()
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, here.ID, gone.ID, ticket.LinkRelatedTo, staff))
	scoped := h.viewerOfRole(viewer.Staff, viewer.ViaMCP)
	scoped.Scope = viewer.Scope{Enforced: true, Scopes: []viewer.ScopeRule{{CategoryID: h.catID}}}

	_, present := viewOf(t, h, scoped, here, true)["links"]
	require.True(t, present, "with the end there, the link is shown")

	inner := h.rec.DBTX
	h.rec.DBTX = redirectDB{DBTX: inner, from: gone.ID, to: uuid.New()}
	defer func() { h.rec.DBTX = inner }()
	_, present = viewOf(t, h, scoped, here, true)["links"]
	require.False(t, present, "an end that is not there is not one they can open, and is not an error")
}

// redirectDB points a one-row read at a different id.
type redirectDB struct {
	dbgen.DBTX
	from, to uuid.UUID
}

func (r redirectDB) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	b := make([]any, len(a))
	for i, x := range a {
		b[i] = x
		if u, ok := x.(uuid.UUID); ok && u == r.from && strings.Contains(q, "GetTicketByID") {
			b[i] = r.to
		}
	}
	return r.DBTX.QueryRowContext(ctx, q, b...)
}

// faultDB fails a read the test names, the way a lost connection would, and
// forwards everything else. The failure is a cancelled context, which database/sql
// refuses client-side: it does not reach the transaction, so it is not aborted.
type faultDB struct {
	dbgen.DBTX
	fail func(query string, args []any) bool
}

func (f faultDB) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	if f.fail(q, a) {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		return f.DBTX.QueryRowContext(cancelled, q, a...)
	}
	return f.DBTX.QueryRowContext(ctx, q, a...)
}

func hasArg(args []any, id uuid.UUID) bool {
	for _, a := range args {
		if u, ok := a.(uuid.UUID); ok && u == id {
			return true
		}
	}
	return false
}

// The held custom field values are shaped for the viewer: a requester is given
// the four keys of a value and nothing a field's definition carries, staff are
// given the rest.
func TestTicketView_DoorShapesForTheViewer_CustomFields(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tk := openTicketOf(t, h)
	def := h.mkField(t, "Asset tag", customfield.FieldTypeText, nil, 1)
	h.attach(t, def, customfield.CategoryScope, h.catID, 1)
	require.NoError(t, h.customFieldSvc.WriteValues(ctx, tk.ID, map[uuid.UUID]string{def.ID: "A-17"}))

	fieldsOf := func(v viewer.Viewer) []map[string]json.RawMessage {
		var rows []map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(viewOf(t, h, v, tk, true)["custom_fields"], &rows))
		return rows
	}
	rv, err := h.srv.ViewerOf(ctx, actorOf(user.RoleUser, h.userID))
	require.NoError(t, err)
	rows := fieldsOf(rv)
	require.Len(t, rows, 1)
	require.ElementsMatch(t, []string{"field_def_id", "field_name", "field_type", "value"}, rawKeys(rows[0]))
	require.JSONEq(t, `"A-17"`, string(rows[0]["value"]))

	srows := fieldsOf(h.viewerOfRole(viewer.Staff, viewer.ViaMCP))
	require.Len(t, srows, 1)
	require.Contains(t, srows[0], "ticket_id", "staff get the whole value")
	require.Greater(t, len(srows[0]), 4)

	// no thread: no custom fields either, for anybody
	require.NotContains(t, viewOf(t, h, rv, tk, false), "custom_fields")
}

// A closed ticket carries the follow-up already opened from it, judged by what the
// viewer may open (#625): its tracking number is not given to a viewer who could
// not open it. And an open ticket's SLA record a restart replaced is reported to
// staff on the thread path as on the plain one.
func TestTicketView_DoorShapesForTheViewer_FollowUpAndEarlier(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	staff := ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}

	t.Run("the follow-up of a closed ticket", func(t *testing.T) {
		closed := reporterClosedTicket(t, h)
		fu, err := h.ticketSvc.CreateFollowUp(ctx, closed.ID, "GHD", ticket.ChannelWeb, staff)
		require.NoError(t, err)
		closed, err = h.ticketSvc.GetByID(ctx, closed.ID)
		require.NoError(t, err)

		followUpOf := func(v viewer.Viewer) *ticket.FollowUpRef {
			m := viewOf(t, h, v, closed, true)
			raw, ok := m["follow_up"]
			if !ok {
				return nil
			}
			var ref ticket.FollowUpRef
			require.NoError(t, json.Unmarshal(raw, &ref))
			return &ref
		}
		rv, err := h.srv.ViewerOf(ctx, actorOf(user.RoleUser, h.userID))
		require.NoError(t, err)
		for name, v := range map[string]viewer.Viewer{
			"staff": h.viewerOfRole(viewer.Staff, viewer.ViaMCP), "the requester": rv,
		} {
			ref := followUpOf(v)
			require.NotNil(t, ref, name)
			require.Equal(t, fu.TrackingNumber, ref.TrackingNumber, name)
		}
		// a scope that does not cover the follow-up: not given its tracking number
		scoped := h.viewerOfRole(viewer.Staff, viewer.ViaMCP)
		scoped.Scope = viewer.Scope{Enforced: true}
		require.Nil(t, followUpOf(scoped), "the follow-up is not one this viewer may open")
		// and no thread asked for: the plain read gives it all the same
		require.Contains(t, viewOf(t, h, h.viewerOfRole(viewer.Staff, viewer.ViaWeb), closed, false), "follow_up")
	})

	t.Run("the earlier SLA record, on the thread path", func(t *testing.T) {
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySLAEnabled, true))
		h.ticketSvc.SetSLAEnabled(func(context.Context) bool { return true })
		createCatchAllSLAPolicy(t, h, 60, 480)
		id := uuid.MustParse(createTicketForSLA(t, h, "Reopened once"))
		// a met response, so the record the restart replaces has something to report
		_, err := h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
			TicketID:             id,
			Body:                 "On it.",
			Format:               ticket.TextFormatPlain,
			Actor:                staff,
			ReopenWindowDays:     7,
			ReopenTargetStatusID: statusIDNamed(t, h, ticket.StatusNameNew),
		})
		require.NoError(t, err)
		cur, err := h.ticketStore.CurrentSLARecordForUpdate(ctx, id)
		require.NoError(t, err)
		require.NotNil(t, cur)
		now := time.Now()
		require.NoError(t, h.ticketStore.SupersedeSLARecord(ctx, cur.ID, now))
		require.NoError(t, h.ticketStore.StartSLARecord(ctx, ticket.SLARecordStart{
			ID: uuid.New(), TicketID: id, PolicyID: cur.PolicyID, StartedAt: &now,
		}))
		tk, err := h.ticketSvc.GetByID(ctx, id)
		require.NoError(t, err)

		for _, thread := range []bool{true, false} {
			m := viewOf(t, h, h.viewerOfRole(viewer.Staff, viewer.ViaMCP), tk, thread)
			var s map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(m["sla"], &s))
			require.Contains(t, s, "earlier", "thread=%v", thread)
		}
		// a requester's sla is null, whatever the ticket's record holds
		rv, err := h.srv.ViewerOf(ctx, actorOf(user.RoleUser, h.userID))
		require.NoError(t, err)
		require.JSONEq(t, `null`, string(viewOf(t, h, rv, tk, true)["sla"]))
	})
}

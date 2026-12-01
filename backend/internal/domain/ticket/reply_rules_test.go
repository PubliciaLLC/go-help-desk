package ticket_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// ShapeReply is what a reply may say and whom it tells, decided once for REST
// and MCP (H3.10). The order is the contract's: the capability, then the
// internal note, then the silent reply, then the blank body.

func TestShapeReply(t *testing.T) {
	none := catalogue.Levels{}
	staff := shapeViewer(viewer.Staff, none, false, viewer.ViaWeb)
	admin := shapeViewer(viewer.Admin, none, true, viewer.ViaAPI)
	staffMCP := shapeViewer(viewer.Staff, none, true, viewer.ViaMCP)
	req := shapeViewer(viewer.Requester, none, false, viewer.ViaWeb)
	reqMCP := shapeViewer(viewer.Requester, none, true, viewer.ViaMCP)
	guest := shapeViewer(viewer.Guest, none, false, viewer.ViaGuest)
	anon := shapeViewer(viewer.Anonymous, none, false, "")

	yes, no := true, false
	const internalWords = "only staff can post internal notes"
	silentWarning := []ticket.Warning{{Field: "notify_customer", Reason: ticket.ReasonNotOffered}}

	cases := []struct {
		name       string
		v          viewer.Viewer
		req        ticket.ReplyRequest
		wantErr    error          // errors.Is
		wantMsg    string         // Refusal.Msg, or err.Error() for any other error
		wantCap    capability.Cap // the capability a Refusal names, when it is one
		wantNotify bool
		warnings   []ticket.Warning
	}{
		// ---- 1. the capability is first of all
		{name: "anonymous has no reply, whatever else is wrong", v: anon,
			req: ticket.ReplyRequest{Internal: true}, wantErr: capability.ErrForbidden, wantCap: capability.TicketReplyPublic},
		{name: "anonymous has no public reply either", v: anon,
			req: ticket.ReplyRequest{Body: "x"}, wantErr: capability.ErrForbidden, wantCap: capability.TicketReplyPublic},

		// ---- public replies
		{name: "staff public reply notifies by default", v: staff,
			req: ticket.ReplyRequest{Body: "On it."}, wantNotify: true},
		{name: "staff public reply with notify_customer true", v: staff,
			req: ticket.ReplyRequest{Body: "On it.", NotifyCustomer: &yes}, wantNotify: true},
		{name: "admin over a key notifies by default", v: admin,
			req: ticket.ReplyRequest{Body: "On it."}, wantNotify: true},
		{name: "staff over MCP notifies by default", v: staffMCP,
			req: ticket.ReplyRequest{Body: "On it."}, wantNotify: true},
		{name: "requester public reply notifies", v: req,
			req: ticket.ReplyRequest{Body: "Still broken."}, wantNotify: true},
		{name: "requester over MCP notifies", v: reqMCP,
			req: ticket.ReplyRequest{Body: "Still broken."}, wantNotify: true},
		{name: "requester sending notify_customer true is told nothing", v: req,
			req: ticket.ReplyRequest{Body: "x", NotifyCustomer: &yes}, wantNotify: true},
		{name: "a guest viewer replies publicly", v: guest,
			req: ticket.ReplyRequest{Body: "x"}, wantNotify: true},

		// ---- 2. an internal note is staff's
		{name: "requester internal note: 403 with the words", v: req,
			req: ticket.ReplyRequest{Body: "x", Internal: true}, wantErr: capability.ErrForbidden, wantMsg: internalWords, wantCap: capability.TicketReplyInternal},
		{name: "requester over MCP: the same", v: reqMCP,
			req: ticket.ReplyRequest{Body: "x", Internal: true}, wantErr: capability.ErrForbidden, wantMsg: internalWords, wantCap: capability.TicketReplyInternal},
		{name: "a guest may not post an internal note", v: guest,
			req: ticket.ReplyRequest{Body: "x", Internal: true}, wantErr: capability.ErrForbidden, wantMsg: internalWords, wantCap: capability.TicketReplyInternal},
		{name: "internal is refused before a blank body is looked at", v: req,
			req: ticket.ReplyRequest{Body: "  ", Internal: true}, wantErr: capability.ErrForbidden, wantMsg: internalWords, wantCap: capability.TicketReplyInternal},
		{name: "internal is refused before the silent reply is said", v: req,
			req: ticket.ReplyRequest{Body: "x", Internal: true, NotifyCustomer: &no}, wantErr: capability.ErrForbidden, wantMsg: internalWords, wantCap: capability.TicketReplyInternal},
		{name: "staff internal note never notifies, and is not a warning", v: staff,
			req: ticket.ReplyRequest{Body: "note", Internal: true}, wantNotify: false},
		{name: "staff internal note with notify_customer true still never notifies", v: staff,
			req: ticket.ReplyRequest{Body: "note", Internal: true, NotifyCustomer: &yes}, wantNotify: false},

		// ---- 3. a silent reply is staff's; anyone else's is sent and said
		{name: "staff may reply silently", v: staff,
			req: ticket.ReplyRequest{Body: "x", NotifyCustomer: &no}, wantNotify: false},
		{name: "admin may reply silently", v: admin,
			req: ticket.ReplyRequest{Body: "x", NotifyCustomer: &no}, wantNotify: false},
		{name: "requester silent reply: sent with true, with a warning", v: req,
			req: ticket.ReplyRequest{Body: "x", NotifyCustomer: &no}, wantNotify: true, warnings: silentWarning},
		{name: "requester over MCP: the same warning", v: reqMCP,
			req: ticket.ReplyRequest{Body: "x", NotifyCustomer: &no}, wantNotify: true, warnings: silentWarning},

		// ---- 4. a blank body
		{name: "staff blank body", v: staff,
			req: ticket.ReplyRequest{}, wantErr: ticket.ErrValidation, wantMsg: "body is required"},
		{name: "a body of whitespace is blank", v: staff,
			req: ticket.ReplyRequest{Body: " \t\n"}, wantErr: ticket.ErrValidation, wantMsg: "body is required"},
		{name: "requester blank body", v: req,
			req: ticket.ReplyRequest{Body: ""}, wantErr: ticket.ErrValidation, wantMsg: "body is required"},
		{name: "a blank silent reply is the blank refusal, not a warning", v: req,
			req: ticket.ReplyRequest{Body: "", NotifyCustomer: &no}, wantErr: ticket.ErrValidation, wantMsg: "body is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ticket.ShapeReply(tc.v, tc.req)
			if tc.wantErr != nil {
				require.Error(t, err)
				require.True(t, errors.Is(err, tc.wantErr), "got %v", err)
				var r capability.Refusal
				if errors.As(err, &r) {
					// the step that refused, and the words it said it in: the
					// anonymous caller is stopped by the capability to reply at
					// all (no words of ReplyRequest's own), even with an internal
					// note asked for
					require.Equal(t, tc.wantCap, r.Cap)
					require.Equal(t, tc.wantMsg, r.Msg)
				} else {
					require.Empty(t, tc.wantCap, "a refusal that is not a capability's")
					if tc.wantMsg != "" {
						require.Equal(t, tc.wantMsg, err.Error(), "the words a client reads")
					}
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantNotify, got.Notify)
			require.Equal(t, tc.warnings, got.Warnings)
			require.Equal(t, tc.req.Body, got.Request.Body, "the body is carried as it came")
			require.Equal(t, tc.req.Internal, got.Request.Internal)
		})
	}
}

// ShapeReply is pure: it does not write through the request's pointer.
func TestShapeReply_DoesNotTouchTheCallersRequest(t *testing.T) {
	no := false
	req := ticket.ReplyRequest{Body: "x", NotifyCustomer: &no}
	v := shapeViewer(viewer.Requester, catalogue.Levels{}, false, viewer.ViaWeb)
	_, err := ticket.ShapeReply(v, req)
	require.NoError(t, err)
	require.False(t, *req.NotifyCustomer)
}

// The reply's answer carries "warnings" among the reply's own keys, and the key
// is absent when nothing was left out, so an answer with nothing to say is what
// it always was.
func TestReplyResult_WarningsAreAKeyOfTheReply(t *testing.T) {
	reply := map[string]any{"id": uuid.New().String(), "body": "x"}
	b, err := json.Marshal(ticket.ReplyResult{Reply: reply})
	require.NoError(t, err)
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(b, &m))
	require.NotContains(t, m, "warnings")
	require.Contains(t, m, "body")

	b, err = json.Marshal(ticket.ReplyResult{Reply: reply, Warnings: []ticket.Warning{{Field: "notify_customer", Reason: ticket.ReasonNotOffered}}})
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(b, &m))
	require.JSONEq(t, `[{"field":"notify_customer","reason":"not_offered"}]`, string(m["warnings"]))
	require.Contains(t, m, "body")
}

// A reply the viewer cannot hold (an internal note shaped for somebody who is not
// staff) is a nil Reply. The door refuses that before it writes anything, so it
// is not reached; if it ever is, the answer is the warnings alone, never an
// error that a handler would turn into a 500 after the write.
func TestReplyResult_ANilReplyIsTheWarningsAlone(t *testing.T) {
	ws := []ticket.Warning{{Field: "notify_customer", Reason: ticket.ReasonNotOffered}}
	b, err := json.Marshal(ticket.ReplyResult{Reply: nil, Warnings: ws})
	require.NoError(t, err)
	require.JSONEq(t, `{"warnings":[{"field":"notify_customer","reason":"not_offered"}]}`, string(b))

	b, err = json.Marshal(ticket.ReplyResult{})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(b), "an object, never null")
}

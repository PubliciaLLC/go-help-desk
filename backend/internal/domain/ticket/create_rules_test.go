package ticket_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// ShapeCreate is what a create may set, decided once for REST and MCP (H3.10).
// The table is DESIGN.md's "Refuse or warn, never drop" rows for a create, plus
// the capability, channel and required-field rules in the order the contract
// fixes: authorisation first, then the channel, then what is missing, then what
// is cut and said.

func shapeViewer(k viewer.Kind, lv catalogue.Levels, machine bool, via viewer.Via) viewer.Viewer {
	v := viewer.Viewer{Kind: k, Levels: lv, Machine: machine, Via: via}
	if k != viewer.Anonymous && k != viewer.Guest {
		v.UserID = uuid.New()
	}
	return v
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func TestShapeCreate(t *testing.T) {
	typ, item, other := uuid.New(), uuid.New(), uuid.New()
	cat := uuid.New()
	base := ticket.CreateRequest{Subject: "Printer", CategoryID: cat}
	with := func(f func(*ticket.CreateRequest)) ticket.CreateRequest {
		r := base
		f(&r)
		return r
	}
	withTree := func(f func(*ticket.CreateRequest)) ticket.CreateRequest {
		return with(func(r *ticket.CreateRequest) {
			r.TypeID, r.ItemID = &typ, &item
			f(r)
		})
	}
	typesOnly := catalogue.Levels{Types: true}
	all := catalogue.Levels{Types: true, Items: true}
	none := catalogue.Levels{}

	staffWeb := shapeViewer(viewer.Staff, all, false, viewer.ViaWeb)
	staffKey := shapeViewer(viewer.Staff, all, true, viewer.ViaAPI)
	adminWeb := shapeViewer(viewer.Admin, all, false, viewer.ViaWeb)
	reqWeb := shapeViewer(viewer.Requester, typesOnly, false, viewer.ViaWeb)
	reqItems := shapeViewer(viewer.Requester, all, false, viewer.ViaWeb)
	reqToken := shapeViewer(viewer.Requester, typesOnly, true, viewer.ViaAPI)
	reqMCP := shapeViewer(viewer.Requester, typesOnly, true, viewer.ViaMCP)
	staffMCP := shapeViewer(viewer.Staff, all, true, viewer.ViaMCP)
	reqNoTypes := shapeViewer(viewer.Requester, none, false, viewer.ViaWeb)
	guest := shapeViewer(viewer.Guest, none, false, viewer.ViaGuest)

	const (
		onBehalfWords = "only staff can file a ticket for someone else"
		machineWords  = "source_channel cannot be set through the API: it is recorded from how the request arrives"
		mcpWords      = "source_channel cannot be set: it is recorded from how the ticket arrived"
		phoneOnly     = `source_channel can only be "phone", chosen by staff filing for someone else in the web app`
		phoneNeedsOB  = `source_channel "phone" is for filing a ticket on someone's behalf (reporter_user_id or reporter_email)`
	)
	someone := uuid.New()
	addr := "someone@example.com"

	cases := []struct {
		name     string
		v        viewer.Viewer
		req      ticket.CreateRequest
		wantErr  error  // errors.Is
		wantMsg  string // exact err.Error() or Refusal.Msg
		channel  ticket.SourceChannel
		warnings []ticket.Warning
		// what the shaped request must hold afterwards
		priority string
		typeID   *uuid.UUID
		itemID   *uuid.UUID
	}{
		// ---- 1. capability.Require("ticket.create") is first of all
		{name: "anonymous has no create, whatever else is wrong", v: shapeViewer(viewer.Anonymous, none, false, ""),
			req: ticket.CreateRequest{}, wantErr: capability.ErrForbidden},
		{name: "anonymous with an on-behalf member is the capability refusal, not the on-behalf one", v: shapeViewer(viewer.Anonymous, none, false, ""),
			req: with(func(r *ticket.CreateRequest) { r.ReporterUserID = &someone }), wantErr: capability.ErrForbidden},

		// ---- 2. on-behalf from a non-staff caller
		{name: "requester on behalf by id: 403 with the words", v: reqWeb,
			req: with(func(r *ticket.CreateRequest) { r.ReporterUserID = &someone }), wantErr: capability.ErrForbidden, wantMsg: onBehalfWords},
		{name: "requester on behalf by email: 403 with the words", v: reqWeb,
			req: with(func(r *ticket.CreateRequest) { r.ReporterEmail = &addr }), wantErr: capability.ErrForbidden, wantMsg: onBehalfWords},
		{name: "on-behalf is refused before a blank subject is looked at", v: reqWeb,
			req: ticket.CreateRequest{ReporterUserID: &someone}, wantErr: capability.ErrForbidden, wantMsg: onBehalfWords},
		{name: "on-behalf is refused before the channel is read", v: reqWeb,
			req:     with(func(r *ticket.CreateRequest) { r.ReporterUserID = &someone; r.SourceChannel = raw(`"phone"`) }),
			wantErr: capability.ErrForbidden, wantMsg: onBehalfWords},
		{name: "a guest viewer may not file on behalf", v: guest,
			req: with(func(r *ticket.CreateRequest) { r.ReporterEmail = &addr }), wantErr: capability.ErrForbidden, wantMsg: onBehalfWords},
		{name: "staff files on behalf by id", v: staffWeb,
			req: with(func(r *ticket.CreateRequest) { r.ReporterUserID = &someone }), channel: ticket.ChannelWeb, priority: ""},
		{name: "admin files on behalf by email", v: adminWeb,
			req: with(func(r *ticket.CreateRequest) { r.ReporterEmail = &addr }), channel: ticket.ChannelWeb},

		// ---- 3. the channel, from the credential and never the body
		{name: "staff session records web", v: staffWeb, req: base, channel: ticket.ChannelWeb},
		{name: "requester session records web", v: reqWeb, req: base, channel: ticket.ChannelWeb},
		{name: "a key records api", v: staffKey, req: base, channel: ticket.ChannelAPI},
		{name: "a requester token records api", v: reqToken, req: base, channel: ticket.ChannelAPI},
		{name: "an MCP caller records mcp (staff)", v: staffMCP, req: base, channel: ticket.ChannelMCP},
		{name: "an MCP caller records mcp (requester)", v: reqMCP, req: base, channel: ticket.ChannelMCP},
		{name: "a guest viewer records guest", v: guest, req: base, channel: ticket.ChannelGuest},
		{name: "staff in a browser may choose phone when filing for someone", v: staffWeb,
			req:     with(func(r *ticket.CreateRequest) { r.ReporterUserID = &someone; r.SourceChannel = raw(`"phone"`) }),
			channel: ticket.ChannelPhone},
		{name: "phone for yourself is refused", v: staffWeb,
			req:     with(func(r *ticket.CreateRequest) { r.SourceChannel = raw(`"phone"`) }),
			wantErr: ticket.ErrValidation, wantMsg: phoneNeedsOB},
		{name: "any other channel is refused", v: staffWeb,
			req:     with(func(r *ticket.CreateRequest) { r.ReporterUserID = &someone; r.SourceChannel = raw(`"api"`) }),
			wantErr: ticket.ErrValidation, wantMsg: phoneOnly},
		{name: "a channel that is not a string is refused with the same words", v: staffWeb,
			req:     with(func(r *ticket.CreateRequest) { r.ReporterUserID = &someone; r.SourceChannel = raw(`5`) }),
			wantErr: ticket.ErrValidation, wantMsg: phoneOnly},
		{name: "null is not a channel either", v: staffWeb,
			req:     with(func(r *ticket.CreateRequest) { r.SourceChannel = raw(`null`) }),
			wantErr: ticket.ErrValidation, wantMsg: phoneOnly},
		{name: "a machine credential cannot name a channel: 400, the machine words", v: staffKey,
			req:     with(func(r *ticket.CreateRequest) { r.ReporterUserID = &someone; r.SourceChannel = raw(`"phone"`) }),
			wantErr: ticket.ErrValidation, wantMsg: machineWords},
		{name: "a requester token cannot name a channel either", v: reqToken,
			req:     with(func(r *ticket.CreateRequest) { r.SourceChannel = raw(`"web"`) }),
			wantErr: ticket.ErrValidation, wantMsg: machineWords},
		// No tool sends a channel today (an undeclared argument is refused first), so
		// this is not reachable over MCP: the rule stays so that "MCP never chooses a
		// channel" does not rest on a missing schema property.
		{name: "over MCP a channel is refused in MCP's words", v: staffMCP,
			req:     with(func(r *ticket.CreateRequest) { r.SourceChannel = raw(`"phone"`) }),
			wantErr: ticket.ErrValidation, wantMsg: mcpWords},
		{name: "a requester session naming a channel is refused", v: reqWeb,
			req:     with(func(r *ticket.CreateRequest) { r.SourceChannel = raw(`"phone"`) }),
			wantErr: ticket.ErrValidation, wantMsg: phoneNeedsOB},

		// ---- 4. subject and category are required
		{name: "subject is required", v: staffWeb, req: ticket.CreateRequest{CategoryID: cat},
			wantErr: ticket.ErrValidation, wantMsg: "subject is required"},
		{name: "a subject of spaces is no subject", v: staffWeb, req: ticket.CreateRequest{Subject: "  \t", CategoryID: cat},
			wantErr: ticket.ErrValidation, wantMsg: "subject is required"},
		{name: "category is required", v: staffWeb, req: ticket.CreateRequest{Subject: "x"},
			wantErr: ticket.ErrValidation, wantMsg: "category_id is required"},
		{name: "the channel refusal comes before the required ones", v: staffKey,
			req:     ticket.CreateRequest{SourceChannel: raw(`"x"`)},
			wantErr: ticket.ErrValidation, wantMsg: machineWords},

		// ---- 5. priority: a requester's is filed medium and said
		{name: "requester priority high is a warning, filed at the default", v: reqWeb,
			req:      with(func(r *ticket.CreateRequest) { r.Priority = "high" }),
			channel:  ticket.ChannelWeb,
			warnings: []ticket.Warning{{Field: "priority", Reason: ticket.ReasonNotOffered}}},
		{name: "requester priority that is not a priority at all is the same warning", v: reqWeb,
			req:      with(func(r *ticket.CreateRequest) { r.Priority = "banana" }),
			channel:  ticket.ChannelWeb,
			warnings: []ticket.Warning{{Field: "priority", Reason: ticket.ReasonNotOffered}}},
		{name: "requester priority medium is what is applied: no warning", v: reqWeb,
			req: with(func(r *ticket.CreateRequest) { r.Priority = "medium" }), channel: ticket.ChannelWeb},
		{name: "requester priority absent: no warning", v: reqWeb, req: base, channel: ticket.ChannelWeb},
		{name: "staff keep the priority they chose", v: staffWeb,
			req:     with(func(r *ticket.CreateRequest) { r.Priority = "critical" }),
			channel: ticket.ChannelWeb, priority: "critical"},
		{name: "a requester over MCP is warned the same", v: reqMCP,
			req:      with(func(r *ticket.CreateRequest) { r.Priority = "critical" }),
			channel:  ticket.ChannelMCP,
			warnings: []ticket.Warning{{Field: "priority", Reason: ticket.ReasonNotOffered}}},
		{name: "a guest is never warned: a guest's priority is ignored", v: guest,
			req:     with(func(r *ticket.CreateRequest) { r.Priority = "critical" }),
			channel: ticket.ChannelGuest},

		// ---- 5. levels: a level the viewer may not see is not written, and said
		{name: "requester whose Items is off: item cut, warned", v: reqWeb,
			req:     withTree(func(r *ticket.CreateRequest) {}),
			channel: ticket.ChannelWeb, typeID: &typ,
			warnings: []ticket.Warning{{Field: "item_id", Reason: ticket.ReasonNotOffered}}},
		{name: "requester whose Items is on keeps the item", v: reqItems,
			req:     withTree(func(r *ticket.CreateRequest) {}),
			channel: ticket.ChannelWeb, typeID: &typ, itemID: &item},
		{name: "requester with no Types: type and item both cut, both said", v: reqNoTypes,
			req:     withTree(func(r *ticket.CreateRequest) {}),
			channel: ticket.ChannelWeb,
			warnings: []ticket.Warning{
				{Field: "type_id", Reason: ticket.ReasonNotOffered},
				{Field: "item_id", Reason: ticket.ReasonNotOffered}}},
		{name: "requester with no Types, only a type sent: one warning", v: reqNoTypes,
			req:      with(func(r *ticket.CreateRequest) { r.TypeID = &other }),
			channel:  ticket.ChannelWeb,
			warnings: []ticket.Warning{{Field: "type_id", Reason: ticket.ReasonNotOffered}}},
		{name: "nothing sent below the category: nothing to say", v: reqWeb, req: base, channel: ticket.ChannelWeb},
		{name: "staff take any level whatever their viewer carries", v: shapeViewer(viewer.Staff, none, false, viewer.ViaWeb),
			req:     withTree(func(r *ticket.CreateRequest) {}),
			channel: ticket.ChannelWeb, typeID: &typ, itemID: &item},
		{name: "a guest's levels are cut without a word", v: guest,
			req:     withTree(func(r *ticket.CreateRequest) {}),
			channel: ticket.ChannelGuest},
		{name: "item and priority warnings come in the order of the request", v: reqWeb,
			req:     withTree(func(r *ticket.CreateRequest) { r.Priority = "high" }),
			channel: ticket.ChannelWeb, typeID: &typ,
			warnings: []ticket.Warning{
				{Field: "priority", Reason: ticket.ReasonNotOffered},
				{Field: "item_id", Reason: ticket.ReasonNotOffered}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ticket.ShapeCreate(tc.v, tc.req)
			if tc.wantErr != nil {
				require.Error(t, err)
				require.True(t, errors.Is(err, tc.wantErr), "got %v", err)
				if tc.wantMsg != "" {
					var r capability.Refusal
					if errors.As(err, &r) {
						require.Equal(t, tc.wantMsg, r.Msg)
					} else {
						require.Equal(t, tc.wantMsg, err.Error(), "the words a client reads")
					}
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.channel, got.Channel)
			require.Equal(t, tc.warnings, got.Warnings)
			require.Equal(t, tc.priority, got.Request.Priority)
			require.Equal(t, tc.typeID, got.Request.TypeID)
			require.Equal(t, tc.itemID, got.Request.ItemID)
			require.Equal(t, tc.req.Subject, got.Request.Subject, "the rest of the request is carried as it came")
			require.Equal(t, cat, got.Request.CategoryID)
		})
	}
}

// ShapeCreate is pure: it reads nothing but the viewer and the request, and it
// does not write through the request's pointers.
func TestShapeCreate_DoesNotTouchTheCallersRequest(t *testing.T) {
	typ, item := uuid.New(), uuid.New()
	req := ticket.CreateRequest{Subject: "s", CategoryID: uuid.New(), TypeID: &typ, ItemID: &item, Priority: "high"}
	v := shapeViewer(viewer.Requester, catalogue.Levels{Types: true}, false, viewer.ViaWeb)
	_, err := ticket.ShapeCreate(v, req)
	require.NoError(t, err)
	require.Equal(t, "high", req.Priority)
	require.Equal(t, &item, req.ItemID)
	require.Equal(t, &typ, req.TypeID)
}

// The guest form's checks use the same channel rule through ChannelFor, with the
// same words (handler_guest.go).
func TestChannelFor_GuestWords(t *testing.T) {
	ch, err := ticket.ChannelFor(true, false, viewer.ViaGuest, nil, false)
	require.NoError(t, err)
	require.Equal(t, ticket.ChannelGuest, ch)
	_, err = ticket.ChannelFor(true, false, viewer.ViaGuest, raw(`"phone"`), false)
	require.ErrorIs(t, err, ticket.ErrValidation)
	require.Equal(t, `source_channel can only be "phone", chosen by staff filing for someone else in the web app`, err.Error())
}

// CreatedTicket splices "warnings" into the encoded ticket by hand, so the
// bytes are pinned: the key is absent when there is nothing to say, the ticket's
// own keys come first and are untouched, and a ticket that is not an object, or
// that already holds a warnings key, is refused and not written twice.
func TestCreatedTicket_MarshalJSON(t *testing.T) {
	prio := ticket.Warning{Field: "priority", Reason: "not_offered"}
	cf := ticket.Warning{Field: "custom_fields", FieldID: "abc", Reason: "inactive"}
	tk := ticket.Ticket{ID: uuid.New(), Subject: "Printer", Priority: ticket.PriorityMedium}
	plain, err := json.Marshal(tk)
	require.NoError(t, err)

	t.Run("no warnings: the ticket's own bytes", func(t *testing.T) {
		for name, c := range map[string]ticket.CreatedTicket{
			"nil":   {Ticket: tk},
			"empty": {Ticket: tk, Warnings: []ticket.Warning{}},
		} {
			got, err := json.Marshal(c)
			require.NoError(t, err, name)
			require.Equal(t, string(plain), string(got), name)
		}
	})

	t.Run("a ticket's keys stay, warnings is added last", func(t *testing.T) {
		got, err := json.Marshal(ticket.CreatedTicket{Ticket: tk, Warnings: []ticket.Warning{prio, cf}})
		require.NoError(t, err)
		require.Equal(t, string(plain[:len(plain)-1])+`,"warnings":[{"field":"priority","reason":"not_offered"},{"field":"custom_fields","field_id":"abc","reason":"inactive"}]}`, string(got))
	})

	cases := []struct {
		name     string
		in       ticket.CreatedTicket
		want     string // the exact bytes; empty means an error
		wantText string // part of the error
	}{
		{"an object", ticket.CreatedTicket{Ticket: map[string]any{"a": 1}, Warnings: []ticket.Warning{prio}},
			`{"a":1,"warnings":[{"field":"priority","reason":"not_offered"}]}`, ""},
		{"an empty object has no comma", ticket.CreatedTicket{Ticket: map[string]any{}, Warnings: []ticket.Warning{prio}},
			`{"warnings":[{"field":"priority","reason":"not_offered"}]}`, ""},
		{"an array is not a ticket", ticket.CreatedTicket{Ticket: []int{1}, Warnings: []ticket.Warning{prio}}, "", "an object"},
		{"a string is not a ticket", ticket.CreatedTicket{Ticket: "x", Warnings: []ticket.Warning{prio}}, "", "an object"},
		{"nil is not a ticket", ticket.CreatedTicket{Warnings: []ticket.Warning{prio}}, "", "an object"},
		{"a ticket already holding warnings is refused, not duplicated",
			ticket.CreatedTicket{Ticket: map[string]any{"warnings": []string{"mine"}}, Warnings: []ticket.Warning{prio}}, "", "warnings"},
		{"a key that only contains the word is not a collision",
			ticket.CreatedTicket{Ticket: map[string]any{"no_warnings": "x"}, Warnings: []ticket.Warning{prio}},
			`{"no_warnings":"x","warnings":[{"field":"priority","reason":"not_offered"}]}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(tc.in)
			if tc.want == "" {
				require.Error(t, err)
				require.ErrorContains(t, err, tc.wantText)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))
			require.True(t, json.Valid(got))
		})
	}
}

// Copies on a create (design §2.5, T1): cc_can_reply is staff's "Can reply" box.
// A requester who sends it is refused with 400 whatever value it carries, and
// the requester's copies always reply.
func TestCreate_RequesterCCCanReplyIs400(t *testing.T) {
	cases := []struct {
		name string
		box  bool
	}{
		{"ticked", true},
		{"unticked", false},
	}
	all := catalogue.Levels{Types: true, Items: true}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			box := tc.box
			req := ticket.CreateRequest{Subject: "Printer", CategoryID: uuid.New(),
				CCs: []string{"copy@external.example"}, CCCanReply: &box}

			_, err := ticket.ShapeCreate(shapeViewer(viewer.Requester, catalogue.Levels{Types: true}, false, viewer.ViaWeb), req)
			require.ErrorIs(t, err, ticket.ErrValidation)

			out, err := ticket.ShapeCreate(shapeViewer(viewer.Staff, all, false, viewer.ViaWeb), req)
			require.NoError(t, err)
			require.NotNil(t, out.Request.CCCanReply)
			assert.Equal(t, tc.box, *out.Request.CCCanReply)
			assert.Equal(t, req.CCs, out.Request.CCs)
		})
	}
}

// Copies on a create are a session act (ticket.create.cc): a machine credential
// is refused cc and cc_can_reply with session_required, whatever its role, and
// the refusal comes before the box's own input refusal and before the subject
// is read. A session may still send both.
func TestCreate_MachineCopiesAreSessionRequired(t *testing.T) {
	all := catalogue.Levels{Types: true, Items: true}
	typesOnly := catalogue.Levels{Types: true}
	box := true
	cases := []struct {
		name string
		req  ticket.CreateRequest
	}{
		{"cc", ticket.CreateRequest{Subject: "Printer", CategoryID: uuid.New(), CCs: []string{"copy@external.example"}}},
		{"cc_can_reply", ticket.CreateRequest{Subject: "Printer", CategoryID: uuid.New(), CCCanReply: &box}},
	}
	machines := []struct {
		name string
		v    viewer.Viewer
	}{
		{"requester key", shapeViewer(viewer.Requester, typesOnly, true, viewer.ViaAPI)},
		{"requester MCP", shapeViewer(viewer.Requester, typesOnly, true, viewer.ViaMCP)},
		{"staff key", shapeViewer(viewer.Staff, all, true, viewer.ViaAPI)},
		{"admin key", shapeViewer(viewer.Admin, all, true, viewer.ViaAPI)},
	}
	for _, tc := range cases {
		for _, m := range machines {
			t.Run(tc.name+" by "+m.name, func(t *testing.T) {
				_, err := ticket.ShapeCreate(m.v, tc.req)
				require.ErrorIs(t, err, capability.ErrSessionRequired)
			})
		}
		t.Run(tc.name+" by a session requester", func(t *testing.T) {
			_, err := ticket.ShapeCreate(shapeViewer(viewer.Requester, typesOnly, false, viewer.ViaWeb), tc.req)
			if tc.name == "cc_can_reply" {
				require.ErrorIs(t, err, ticket.ErrValidation) // the box is staff's, not a session's
				return
			}
			require.NoError(t, err)
		})
	}
	t.Run("a machine with no copies is not refused for copies", func(t *testing.T) {
		req := ticket.CreateRequest{Subject: "Printer", CategoryID: uuid.New()}
		_, err := ticket.ShapeCreate(shapeViewer(viewer.Staff, all, true, viewer.ViaAPI), req)
		require.NoError(t, err)
	})
}

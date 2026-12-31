package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// H3.10, WP-D1: POST /tickets is parse + the create door + respond. What the
// caller may set is ticket.ShapeCreate's; what it could not set is said, never
// dropped.

type wireWarning struct {
	Field   string `json:"field"`
	FieldID string `json:"field_id"`
	Reason  string `json:"reason"`
}

func warningsOf(t *testing.T, body []byte) []wireWarning {
	t.Helper()
	var out struct {
		Warnings []wireWarning `json:"warnings"`
	}
	require.NoError(t, json.Unmarshal(body, &out), string(body))
	return out.Warnings
}

func keysOfBody(t *testing.T, body []byte) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &m), string(body))
	return m
}

func messageOf(t *testing.T, body []byte) string {
	t.Helper()
	var e struct{ Error struct{ Message string } }
	require.NoError(t, json.Unmarshal(body, &e), string(body))
	return e.Error.Message
}

// A requester's priority is not theirs to set. It used to be dropped without a
// word, so an assistant reported success for a ticket that was never critical.
func TestCreate_RequesterPriorityWarning(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	for _, sent := range []string{"critical", "high", "low", "banana"} {
		code, body := requesterCreate(t, h, map[string]any{"category_id": h.catID.String(), "priority": sent})
		require.Equal(t, http.StatusCreated, code, sent+": "+string(body))
		require.Equal(t, []wireWarning{{Field: "priority", Reason: "not_offered"}}, warningsOf(t, body), sent)
		var got struct {
			ID       uuid.UUID `json:"id"`
			Priority string    `json:"priority"`
		}
		require.NoError(t, json.Unmarshal(body, &got))
		require.Equal(t, "medium", got.Priority, sent+": filed at the default")
		stored, err := h.ticketSvc.GetByID(context.Background(), got.ID)
		require.NoError(t, err)
		require.Equal(t, ticket.PriorityMedium, stored.Priority)
	}
}

// A value equal to what is applied is not a warning: asking for medium is not a
// request that went unmet.
func TestCreate_RequesterPriorityMediumNoWarning(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	for name, fields := range map[string]map[string]any{
		"medium":       {"priority": "medium"},
		"MEDIUM":       {"priority": "MEDIUM"},
		"not sent":     {},
		"sent as null": {"priority": nil},
	} {
		fields["category_id"] = h.catID.String()
		code, body := requesterCreate(t, h, fields)
		require.Equal(t, http.StatusCreated, code, name+": "+string(body))
		require.NotContains(t, keysOfBody(t, body), "warnings", name+": nothing to say, so no key")
	}
}

// Staff are not told anything about a priority: it is theirs.
func TestCreate_StaffPriorityIsKeptAndSilent(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.do(t, http.MethodPost, "/api/v1/tickets", h.createBody(map[string]any{"priority": "critical"}))
	body := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(body))
	require.Contains(t, string(body), `"priority":"critical"`)
	require.NotContains(t, keysOfBody(t, body), "warnings")
}

// An item while Items is not shown to the requester is filed without it, and the
// answer says so. The type is the type rules' as ever.
func TestCreate_RequesterItemWarningWhileItemsOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tree := buildChoiceTree(t, h)

	// off
	code, body := requesterCreate(t, h, map[string]any{
		"category_id": tree.cat.String(), "type_id": tree.typ.String(), "item_id": tree.item.String()})
	require.Equal(t, http.StatusCreated, code, string(body))
	got := parseCreated(t, body)
	require.NotNil(t, got.TypeID)
	require.Equal(t, tree.typ.String(), *got.TypeID)
	require.Nil(t, got.ItemID)
	require.Equal(t, []wireWarning{{Field: "item_id", Reason: "not_offered"}}, warningsOf(t, body))
	// The answer hides item_id from a requester whatever was stored, so the row
	// is what says the item was not filed.
	requireNoStoredItem(t, h, got.ID)

	// a made-up item id is not looked at: it is warned, as it was dropped
	code, body = requesterCreate(t, h, map[string]any{
		"category_id": tree.cat.String(), "type_id": tree.typ.String(), "item_id": uuid.NewString()})
	require.Equal(t, http.StatusCreated, code, string(body))
	require.Equal(t, []wireWarning{{Field: "item_id", Reason: "not_offered"}}, warningsOf(t, body))
	requireNoStoredItem(t, h, parseCreated(t, body).ID)

	// no item sent: nothing to say
	code, body = requesterCreate(t, h, map[string]any{"category_id": tree.cat.String(), "type_id": tree.typ.String()})
	require.Equal(t, http.StatusCreated, code, string(body))
	require.NotContains(t, keysOfBody(t, body), "warnings")

	// on: stored, no warning
	setChoice(t, h, usersItemKey, true)
	code, body = requesterCreate(t, h, map[string]any{
		"category_id": tree.cat.String(), "type_id": tree.typ.String(), "item_id": tree.item.String()})
	require.Equal(t, http.StatusCreated, code, string(body))
	require.NotNil(t, parseCreated(t, body).ItemID)
	require.NotContains(t, keysOfBody(t, body), "warnings")
}

func requireNoStoredItem(t *testing.T, h *harness, id string) {
	t.Helper()
	tid, err := uuid.Parse(id)
	require.NoError(t, err)
	stored, err := h.ticketSvc.GetByID(context.Background(), tid)
	require.NoError(t, err)
	require.Nil(t, stored.ItemID, "the item was warned about and not filed")
}

// Staff take any level, so an item is never a warning for them.
func TestCreate_StaffItemIsNeverWarned(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tree := buildChoiceTree(t, h)
	res := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": "s", "description": "x", "category_id": tree.cat.String(), "type_id": tree.typ.String(), "item_id": tree.item.String()})
	body := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(body))
	require.NotNil(t, parseCreated(t, body).ItemID)
	require.NotContains(t, keysOfBody(t, body), "warnings")
}

// Custom-field entries keep field_id and reason exactly and gain "field": a
// client that reads only field_id sees what it always saw.
func TestWarnings_CustomFieldEntriesKeepFieldID(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newWarnFixture(t, h)
	// a custom field warning and a request-member warning in one answer
	code, body := requesterCreateIn(t, h, h.catID, map[string]any{
		"priority":      "high",
		"custom_fields": map[string]string{"not-a-uuid": "x", f.inactive.ID.String(): "x", f.good.ID.String(): "SN-1"},
	})
	require.Equal(t, http.StatusCreated, code, string(body))
	got := warningsOf(t, body)
	require.Contains(t, got, wireWarning{Field: "priority", Reason: "not_offered"})
	require.Contains(t, got, wireWarning{Field: "custom_fields", FieldID: "not-a-uuid", Reason: string(customfield.ReasonInvalidFieldID)})
	require.Contains(t, got, wireWarning{Field: "custom_fields", FieldID: f.inactive.ID.String(), Reason: string(customfield.ReasonInactive)})
	require.Len(t, got, 3)

	// and the raw keys, so a rename of field_id or reason cannot pass
	var raw struct {
		Warnings []map[string]any `json:"warnings"`
	}
	require.NoError(t, json.Unmarshal(body, &raw))
	for _, w := range raw.Warnings {
		if w["field"] == "custom_fields" {
			require.Contains(t, w, "field_id")
			require.Contains(t, w, "reason")
		}
	}

	// staff, the same entries
	res := h.do(t, http.MethodPost, "/api/v1/tickets", h.createBody(map[string]any{
		"custom_fields": map[string]string{"not-a-uuid": "x"}}))
	sb := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(sb))
	require.Equal(t, []wireWarning{{Field: "custom_fields", FieldID: "not-a-uuid", Reason: string(customfield.ReasonInvalidFieldID)}}, warningsOf(t, sb))
}

func requesterCreateIn(t *testing.T, h *harness, cat uuid.UUID, fields map[string]any) (int, []byte) {
	t.Helper()
	fields["category_id"] = cat.String()
	return requesterCreate(t, h, fields)
}

// The classification is judged before the custom fields are looked at, for
// every caller, as it was before the door existed. Run the other way round, a
// requester who sent the id of an archived category or type was told which
// required field it holds ("custom field X is required"), and a made-up id was
// told the classification was wrong: an existence oracle for retired nodes.
func TestCreate_ClassificationRefusedBeforeRequiredFields(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tree := buildChoiceTree(t, h)

	retired, err := h.categorySvc.CreateCategoryWithDescription(ctx, "Retired", "", 80)
	require.NoError(t, err)
	retired.Active = false
	require.NoError(t, h.categorySvc.UpdateCategory(ctx, retired, nil))
	serial := h.mkField(t, "Serial", customfield.FieldTypeText, nil, 1)
	attachRequired := func(scope customfield.ScopeType, id uuid.UUID) {
		_, err := h.customFieldSvc.Attach(ctx, customfield.Assignment{
			FieldDefID: serial.ID, ScopeType: scope, ScopeID: id, VisibleOnNew: true, RequiredOnNew: true,
		}, nil)
		require.NoError(t, err)
	}
	attachRequired(customfield.CategoryScope, retired.ID)
	attachRequired(customfield.TypeScope, tree.archTyp)
	attachRequired(customfield.TypeScope, tree.foreignTyp)

	type call func(fields map[string]any) (int, []byte)
	requester := call(func(f map[string]any) (int, []byte) { return requesterCreate(t, h, f) })
	staff := call(func(f map[string]any) (int, []byte) {
		f["subject"], f["description"] = "s", "x"
		res := h.do(t, http.MethodPost, "/api/v1/tickets", f)
		return res.StatusCode, readAll(t, res)
	})
	for who, do := range map[string]call{"requester": requester, "staff": staff} {
		for name, tc := range map[string]struct {
			fields map[string]any
			want   string
		}{
			"an archived category":       {map[string]any{"category_id": retired.ID.String()}, "not an active category"},
			"an archived type":           {map[string]any{"category_id": tree.cat.String(), "type_id": tree.archTyp.String()}, "type_id is not an active type"},
			"a type of another category": {map[string]any{"category_id": tree.cat.String(), "type_id": tree.foreignTyp.String()}, "type_id does not belong to category_id"},
		} {
			code, body := do(tc.fields)
			require.Equal(t, http.StatusBadRequest, code, who+" "+name+": "+string(body))
			require.Contains(t, messageOf(t, body), tc.want, who+" "+name)
			require.NotContains(t, messageOf(t, body), "Serial", who+" "+name+": no field is named for a node that is refused")
		}
	}

	// A valid classification with a required field missing is still that 400.
	req := h.mkField(t, "Asset tag", customfield.FieldTypeText, nil, 2)
	_, err = h.customFieldSvc.Attach(ctx, customfield.Assignment{
		FieldDefID: req.ID, ScopeType: customfield.CategoryScope, ScopeID: tree.cat, VisibleOnNew: true, RequiredOnNew: true,
	}, nil)
	require.NoError(t, err)
	for who, do := range map[string]call{"requester": requester, "staff": staff} {
		code, body := do(map[string]any{"category_id": tree.cat.String()})
		require.Equal(t, http.StatusBadRequest, code, who+": "+string(body))
		require.Contains(t, messageOf(t, body), "Asset tag", who)
	}
}

// The classification words, kept as the handler wrote them, for every caller:
// "type_id does not belong to category_id" was said to staff, administrators and
// keys as well as to requesters; the active-only words were the requester's, and
// staff were refused an archived node by the ticket service.
func TestCreate_ClassificationWordsAreKept(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tree := buildChoiceTree(t, h)

	for name, tc := range map[string]struct {
		fields map[string]any
		want   string
	}{
		"an unknown category":        {map[string]any{"category_id": uuid.NewString()}, "category_id is not an active category"},
		"a type of another category": {map[string]any{"category_id": tree.cat.String(), "type_id": tree.foreignTyp.String()}, "type_id does not belong to category_id"},
		"an unknown type":            {map[string]any{"category_id": tree.cat.String(), "type_id": uuid.NewString()}, "type_id does not belong to category_id"},
		"an archived type":           {map[string]any{"category_id": tree.cat.String(), "type_id": tree.archTyp.String()}, "type_id is not an active type"},
	} {
		code, body := requesterCreate(t, h, tc.fields)
		require.Equal(t, http.StatusBadRequest, code, name+": "+string(body))
		require.Equal(t, tc.want, messageOf(t, body), name)
	}

	// Staff, an administrator and a staff key: the type words are the same.
	staffWords := map[string]struct {
		fields map[string]any
		want   string
	}{
		"a type of another category": {map[string]any{"category_id": tree.cat.String(), "type_id": tree.foreignTyp.String()}, "type_id does not belong to category_id"},
		"an unknown type":            {map[string]any{"category_id": tree.cat.String(), "type_id": uuid.NewString()}, "type_id does not belong to category_id"},
	}
	for name, tc := range staffWords {
		tc.fields["subject"], tc.fields["description"] = "s", "x"
		for who, do := range map[string]func() *http.Response{
			"staff": func() *http.Response { return h.do(t, http.MethodPost, "/api/v1/tickets", tc.fields) },
			"admin": func() *http.Response {
				return h.doSession(t, h.session(t, asAdmin), http.MethodPost, "/api/v1/tickets", tc.fields)
			},
			"a key": func() *http.Response {
				return h.postBearer(t, h.newOverScopedServiceClient(t, "words-"+name, allScopes()...).Token, "/api/v1/tickets", tc.fields)
			},
		} {
			res := do()
			body := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, who+" "+name+": "+string(body))
			require.Equal(t, "bad_request", errCode(t, body), who+" "+name)
			require.Equal(t, tc.want, messageOf(t, body), who+" "+name)
		}
	}
}

// MCP-PARITY F11: the answer to a create is the ticket as the routing left it,
// from the door itself, so every surface that files through it carries the
// assignee. This pins the outcome and not a statement: tickets.Create returns
// the routed ticket already, so the door does not read it back, and nothing
// here fails if somebody adds a read; it fails if the answer stops carrying
// the assignee.
func TestCreate_ReadBackCarriesRoutedAssignee(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	g, err := h.groupSvc.Create(ctx, "Routing target", "")
	require.NoError(t, err)
	require.NoError(t, h.adminSvc.SetString(ctx, admin.KeyAutoAssignGroupID, g.ID.String()))

	v, err := h.srv.ViewerOf(ctx, actorOf(user.RoleStaff, h.staffID))
	require.NoError(t, err)
	require.Equal(t, viewer.Staff, v.Kind)

	var door ticket.CreateDoor = h.srv.CreateTicket
	out, err := door(ctx, v, ticket.CreateRequest{
		Subject: "routed", Description: "x", DescriptionFormat: ticket.TextFormatPlain, CategoryID: h.catID,
	})
	require.NoError(t, err)
	got, ok := out.Ticket.(ticket.Ticket)
	require.True(t, ok, "a staff viewer's ticket is the whole ticket")
	require.NotNil(t, got.AssigneeGroupID, "the answer shows the group routing assigned")
	require.Equal(t, g.ID, *got.AssigneeGroupID)
	require.Equal(t, ticket.ChannelWeb, got.SourceChannel)

	// and a requester through the same door gets the requester's keys only
	rv, err := h.srv.ViewerOf(ctx, actorOf(user.RoleUser, h.userID))
	require.NoError(t, err)
	out, err = door(ctx, rv, ticket.CreateRequest{
		Subject: "mine", Description: "x", DescriptionFormat: ticket.TextFormatPlain, CategoryID: h.catID, Priority: "critical",
	})
	require.NoError(t, err)
	b, err := json.Marshal(out)
	require.NoError(t, err)
	m := keysOfBody(t, b)
	require.NotContains(t, m, "assignee_group_id")
	require.NotContains(t, m, "reporter_user_id")
	require.Contains(t, m, "warnings")
}

// The door's order: ShapeCreate first, then who is asking, then the
// classification and the custom fields. A viewer with no person behind it is
// refused after the shape (the shape's refusals are the same for everyone) and
// before any lookup.
func TestCreate_DoorRefusesInOrder(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	req := ticket.CreateRequest{Subject: "s", DescriptionFormat: ticket.TextFormatPlain, CategoryID: h.catID}
	noPerson := viewer.Viewer{Kind: viewer.Staff, Machine: true, Via: viewer.ViaAPI}

	// no capability: the capability refusal, though there is no identity either
	_, err := h.srv.CreateTicket(ctx, viewer.Viewer{}, req)
	require.ErrorIs(t, err, capability.ErrForbidden)
	require.NotErrorIs(t, err, server.ErrNoUserIdentity)

	// a staff viewer with no user: the identity refusal, with its own code
	_, err = h.srv.CreateTicket(ctx, noPerson, req)
	require.ErrorIs(t, err, server.ErrNoUserIdentity)

	// the shape comes before the identity: a blank subject is the answer
	blank := req
	blank.Subject = " "
	_, err = h.srv.CreateTicket(ctx, noPerson, blank)
	require.ErrorIs(t, err, ticket.ErrValidation)
	require.ErrorContains(t, err, "subject is required")
	require.NotErrorIs(t, err, server.ErrNoUserIdentity)

	// and the identity comes before the custom fields: a category with a
	// required field, nothing sent, is the identity refusal
	cat, err := h.categorySvc.CreateCategoryWithDescription(ctx, "Needs a serial", "", 81)
	require.NoError(t, err)
	serial := h.mkField(t, "Serial", customfield.FieldTypeText, nil, 1)
	_, err = h.customFieldSvc.Attach(ctx, customfield.Assignment{
		FieldDefID: serial.ID, ScopeType: customfield.CategoryScope, ScopeID: cat.ID, VisibleOnNew: true, RequiredOnNew: true,
	}, nil)
	require.NoError(t, err)
	needs := req
	needs.CategoryID = cat.ID
	_, err = h.srv.CreateTicket(ctx, noPerson, needs)
	require.ErrorIs(t, err, server.ErrNoUserIdentity)
	// with a person, the same request is the required-field refusal
	sv, err := h.srv.ViewerOf(ctx, actorOf(user.RoleStaff, h.staffID))
	require.NoError(t, err)
	_, err = h.srv.CreateTicket(ctx, sv, needs)
	require.ErrorIs(t, err, customfield.ErrValidation)
}

// The door's own refusals carry their words (the Refusal contract MCP reads),
// so a surface that is not REST says them as they are.
func TestCreate_DoorRefusalsCarryTheirWords(t *testing.T) {
	for name, err := range map[string]error{
		"no identity":      server.ErrNoUserIdentity,
		"filed incomplete": &server.FiledIncompleteError{Tracking: "GHD-2026-000007"},
	} {
		var r interface{ Refusal() string }
		require.True(t, errors.As(err, &r), name)
		require.Equal(t, err.Error(), r.Refusal(), name)
	}
	require.Contains(t, (&server.FiledIncompleteError{Tracking: "GHD-2026-000007"}).Refusal(), "GHD-2026-000007",
		"the words name the ticket so that nobody files it twice")
	require.Contains(t, server.ErrNoUserIdentity.Error(), "no user identity")
}

// A machine credential cannot name a channel: 400, in its own words (DC5). A
// "session only" cell would have said 403; this is an input refusal and stays
// 400.
func TestCreate_MachinePhoneStays400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	const words = "source_channel cannot be set through the API: it is recorded from how the request arrives"

	for name, sent := range map[string]any{"phone": "phone", "web": "web", "a number": 5} {
		res := h.do(t, http.MethodPost, "/api/v1/tickets", h.createBody(map[string]any{
			"reporter_user_id": h.userID.String(), "source_channel": sent}))
		body := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, name+": "+string(body))
		require.Equal(t, "bad_request", errCode(t, body), name)
		require.Equal(t, words, messageOf(t, body), name)
	}
	// An OAuth client is a machine too.
	client := h.newOverScopedServiceClient(t, "phoner", allScopes()...)
	res := h.postBearer(t, client.Token, "/api/v1/tickets", h.createBody(map[string]any{"source_channel": "phone"}))
	body := readAll(t, res)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, string(body))
	require.Equal(t, words, messageOf(t, body))

	// The browser session of staff, filing for someone, is the one place "phone" is taken.
	res = h.doSession(t, h.session(t, asStaff), http.MethodPost, "/api/v1/tickets", h.createBody(map[string]any{
		"reporter_user_id": h.userID.String(), "source_channel": "phone"}))
	require.Equal(t, http.StatusCreated, res.StatusCode, string(readAll(t, res)))
}

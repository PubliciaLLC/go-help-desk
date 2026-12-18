package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// Message layouts on the admin API (#697): a field picker per event for Slack,
// Teams and Discord hooks, stored on the hook and returned with it.

const layoutHookURL = "https://8.8.8.8/hook"

func slackLayouts() map[string]any {
	return map[string]any{
		"ticket.created": map[string]any{"subject": false, "lines": []string{"priority", "holder", "classification"}},
		"ticket.replied": map[string]any{"subject": true, "lines": []string{"reply"}},
	}
}

func wantSlackLayouts() notification.MessageLayouts {
	return notification.MessageLayouts{
		notification.EventTicketCreated: {Subject: false, Lines: []notification.MessageField{
			notification.FieldPriority, notification.FieldHolder, notification.FieldClassification}},
		notification.EventTicketReplied: {Subject: true, Lines: []notification.MessageField{notification.FieldReply}},
	}
}

func layoutsOf(t *testing.T, b []byte) json.RawMessage {
	t.Helper()
	var out struct {
		Layouts json.RawMessage `json:"message_layouts"`
	}
	require.NoError(t, json.Unmarshal(b, &out))
	return out.Layouts
}

func TestAdminWebhook_CreateWithMessageLayouts(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := h.doAsAdminSession(t, http.MethodPost, hooksPath, map[string]any{
		"url": layoutHookURL, "events": []string{"*"}, "payload_format": "slack", "message_layouts": slackLayouts(),
	})
	b := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	require.JSONEq(t, `{
		"ticket.created": {"subject": false, "lines": ["priority", "holder", "classification"]},
		"ticket.replied": {"subject": true, "lines": ["reply"]}
	}`, string(layoutsOf(t, b)))

	var created struct{ ID uuid.UUID }
	require.NoError(t, json.Unmarshal(b, &created))
	stored, err := h.authStore.GetWebhook(context.Background(), created.ID)
	require.NoError(t, err)
	require.Equal(t, wantSlackLayouts(), stored.MessageLayouts)
}

// A layout is stored whatever the format, and does nothing for raw and JIRA:
// switching a hook back to Slack finds it again.
func TestAdminWebhook_CreateKeepsLayoutsOnARawHook(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := h.doAsAdminSession(t, http.MethodPost, hooksPath, map[string]any{
		"url": layoutHookURL, "events": []string{"*"}, "message_layouts": slackLayouts(),
	})
	b := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	var created struct{ ID uuid.UUID }
	require.NoError(t, json.Unmarshal(b, &created))
	stored, err := h.authStore.GetWebhook(context.Background(), created.ID)
	require.NoError(t, err)
	require.Equal(t, "raw", stored.PayloadFormat)
	require.Equal(t, wantSlackLayouts(), stored.MessageLayouts)
}

func TestAdminWebhook_PatchMessageLayouts_AbsentKeepsNullClearsObjectReplaces(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	id := seedWebhook(t, h)
	stored, err := h.authStore.GetWebhook(ctx, id)
	require.NoError(t, err)
	stored.MessageLayouts = wantSlackLayouts()
	require.NoError(t, h.authStore.UpdateWebhook(ctx, stored))
	patch := func(body map[string]any) []byte {
		t.Helper()
		res := h.doAsAdminSession(t, http.MethodPatch, hooksPath+"/"+id.String(), body)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		return b
	}
	current := func() notification.MessageLayouts {
		t.Helper()
		got, err := h.authStore.GetWebhook(ctx, id)
		require.NoError(t, err)
		return got.MessageLayouts
	}

	t.Run("absent keeps", func(t *testing.T) {
		b := patch(map[string]any{"enabled": true})
		require.Equal(t, wantSlackLayouts(), current())
		require.NotEqual(t, `{}`, string(layoutsOf(t, b)))
	})
	t.Run("an object replaces the whole map", func(t *testing.T) {
		patch(map[string]any{"message_layouts": map[string]any{
			"ticket.assigned": map[string]any{"subject": true, "lines": []string{"holder"}},
		}})
		require.Equal(t, notification.MessageLayouts{
			notification.EventTicketAssigned: {Subject: true, Lines: []notification.MessageField{notification.FieldHolder}},
		}, current(), "an event missing from the object returns to its default")
	})
	t.Run("null clears", func(t *testing.T) {
		patch(map[string]any{"message_layouts": wantSlackLayouts()})
		b := patch(map[string]any{"message_layouts": nil})
		require.Empty(t, current())
		require.JSONEq(t, `{}`, string(layoutsOf(t, b)))
	})
	t.Run("an empty object clears", func(t *testing.T) {
		patch(map[string]any{"message_layouts": wantSlackLayouts()})
		b := patch(map[string]any{"message_layouts": map[string]any{}})
		require.Empty(t, current())
		require.JSONEq(t, `{}`, string(layoutsOf(t, b)))
	})
	t.Run("a layout for an event the hook does not list is accepted", func(t *testing.T) {
		// seedWebhook lists only ticket.created.
		patch(map[string]any{"message_layouts": map[string]any{"ticket.closed": map[string]any{"subject": true, "lines": []string{"status"}}}})
		require.Contains(t, current(), notification.EventTicketClosed)
	})
}

func badLayoutCases() []struct {
	name   string
	layout any
} {
	return []struct {
		name   string
		layout any
	}{
		{"not an object", "priority"},
		{"an array", []string{"priority"}},
		{"unknown event", map[string]any{"ticket.exploded": map[string]any{"subject": true, "lines": []string{}}}},
		{"mail-only event", map[string]any{"guest.link_resent": map[string]any{"subject": true, "lines": []string{}}}},
		{"a layout that is null", map[string]any{"ticket.created": nil}},
		{"event is not an object", map[string]any{"ticket.created": []string{"priority"}}},
		{"unknown key in a layout", map[string]any{"ticket.created": map[string]any{"subject": true, "lines": []string{}, "color": "red"}}},
		{"subject is not a boolean", map[string]any{"ticket.created": map[string]any{"subject": "yes", "lines": []string{}}}},
		{"lines is not an array", map[string]any{"ticket.created": map[string]any{"subject": true, "lines": "priority"}}},
		{"a line is not text", map[string]any{"ticket.created": map[string]any{"subject": true, "lines": []int{1}}}},
		{"unknown field", map[string]any{"ticket.created": map[string]any{"subject": true, "lines": []string{"requester_email"}}}},
		{"reply is not offered on a creation", map[string]any{"ticket.created": map[string]any{"subject": true, "lines": []string{"reply"}}}},
		{"status is not offered on an assignment", map[string]any{"ticket.assigned": map[string]any{"subject": true, "lines": []string{"status"}}}},
		{"a line twice", map[string]any{"ticket.created": map[string]any{"subject": true, "lines": []string{"holder", "holder"}}}},
	}
}

func TestAdminWebhook_InvalidMessageLayout400(t *testing.T) {
	for _, tc := range badLayoutCases() {
		t.Run("create/"+tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			res := h.doAsAdminSession(t, http.MethodPost, hooksPath, map[string]any{
				"url": layoutHookURL, "events": []string{"*"}, "payload_format": "slack", "message_layouts": tc.layout,
			})
			b := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
			require.Equal(t, "invalid_message_layout", errCode(t, b))
			hooks, err := h.authStore.ListWebhooks(context.Background())
			require.NoError(t, err)
			require.Empty(t, hooks, "a refused create stores nothing")
		})
		t.Run("patch/"+tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			id := seedWebhook(t, h)
			res := h.doAsAdminSession(t, http.MethodPatch, hooksPath+"/"+id.String(), map[string]any{"message_layouts": tc.layout})
			b := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
			require.Equal(t, "invalid_message_layout", errCode(t, b))
			got, err := h.authStore.GetWebhook(context.Background(), id)
			require.NoError(t, err)
			require.Empty(t, got.MessageLayouts)
		})
	}
}

// The refusal names the event and the field, so an administrator can fix it.
func TestAdminWebhook_InvalidMessageLayoutNamesTheEventAndField(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := seedWebhook(t, h)
	res := h.doAsAdminSession(t, http.MethodPatch, hooksPath+"/"+id.String(), map[string]any{
		"message_layouts": map[string]any{"ticket.created": map[string]any{"subject": true, "lines": []string{"reply"}}},
	})
	b := readAll(t, res)
	var out struct{ Error struct{ Message string } }
	require.NoError(t, json.Unmarshal(b, &out))
	require.Contains(t, out.Error.Message, "ticket.created")
	require.Contains(t, out.Error.Message, `"reply"`)
}

// Every webhook response carries the layouts, `{}` when there are none.
func TestAdminWebhook_ResponseAlwaysCarriesMessageLayouts(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := h.doAsAdminSession(t, http.MethodPost, hooksPath, map[string]any{"url": layoutHookURL, "events": []string{"*"}})
	b := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	require.JSONEq(t, `{}`, string(layoutsOf(t, b)), "create")
	var created struct{ ID uuid.UUID }
	require.NoError(t, json.Unmarshal(b, &created))

	res = h.doAsAdminSession(t, http.MethodPatch, hooksPath+"/"+created.ID.String(), map[string]any{"enabled": false})
	require.JSONEq(t, `{}`, string(layoutsOf(t, readAll(t, res))), "patch")

	// A hook stored before layouts existed has the column's default.
	old := seedWebhook(t, h)
	for name, res := range map[string]*http.Response{
		"list (session)": h.doAsAdminSession(t, http.MethodGet, hooksPath, nil),
		"list (key)":     h.doAsAdmin(t, http.MethodGet, hooksPath, nil),
	} {
		var list []struct {
			ID      uuid.UUID       `json:"id"`
			Layouts json.RawMessage `json:"message_layouts"`
		}
		require.NoError(t, json.Unmarshal(readAll(t, res), &list), name)
		require.Len(t, list, 2, name)
		for _, w := range list {
			require.JSONEq(t, `{}`, string(w.Layouts), "%s %s", name, w.ID)
		}
		_ = old
	}
}

// Changing a layout opens no new destination, so it asks for no fresh proof:
// the same as widening events or clearing the filter.
func TestAdminWebhook_MessageLayoutChangeNeedsNoProof(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := seedWebhook(t, h)

	res, b := h.staleAdmin(t).send(t, http.MethodPatch, hooksPath+"/"+id.String(), map[string]any{"message_layouts": slackLayouts()})
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	got, err := h.authStore.GetWebhook(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, wantSlackLayouts(), got.MessageLayouts)

	res, b = h.staleAdmin(t).send(t, http.MethodPatch, hooksPath+"/"+id.String(), map[string]any{"message_layouts": nil})
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
}

// A key cannot make or edit a hook, so it cannot set a layout either.
func TestAdminWebhook_MachineCannotSetMessageLayouts(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	writer, _ := h.mintAdminKey(t, "webhooks:write", "webhooks:read")
	id := h.seedHookWithURL(t, layoutHookURL, nil)

	for name, do := range map[string]func(method, path string, body any) *http.Response{
		"the harness's administrator key": func(m, p string, b any) *http.Response { return h.doAsAdmin(t, m, p, b) },
		"a key with webhooks:write":       func(m, p string, b any) *http.Response { return keyDo(t, h, writer, m, p, b) },
	} {
		t.Run(name, func(t *testing.T) {
			res := do(http.MethodPatch, hooksPath+"/"+id.String(), map[string]any{"message_layouts": slackLayouts()})
			b := readAll(t, res)
			require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
			require.Equal(t, "session_required", errCode(t, b))
			res = do(http.MethodPost, hooksPath, map[string]any{"url": layoutHookURL, "events": []string{"*"}, "message_layouts": slackLayouts()})
			b = readAll(t, res)
			require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
			require.Equal(t, "session_required", errCode(t, b))
		})
	}
	got, err := h.authStore.GetWebhook(context.Background(), id)
	require.NoError(t, err)
	require.Empty(t, got.MessageLayouts)
}

// The audit entry names events and fields only, one flat text, and says so when
// a layout is removed. A hook with none writes no such key, so every entry an
// ordinary hook wrote before layouts existed reads as it did.
func TestAdminWebhook_MessageLayoutChangeAudited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	do := h.asSession(t)

	plain := h.createHook(t, do, map[string]any{"url": layoutHookURL, "events": []string{"*"}})
	require.NotContains(t, h.entriesFor(t, "webhook", plain)[0].After, "message_layouts")

	id := h.createHook(t, do, map[string]any{
		"url": layoutHookURL, "events": []string{"*"}, "payload_format": "slack", "message_layouts": slackLayouts(),
	})
	es := h.entriesFor(t, "webhook", id)
	require.Len(t, es, 1)
	require.Equal(t, "ticket.created=|priority,holder,classification;ticket.replied=subject|reply", es[0].After["message_layouts"])

	patch := func(body map[string]any) {
		t.Helper()
		res := do(http.MethodPatch, hooksPath+"/"+id.String(), body)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	}
	patch(map[string]any{"message_layouts": map[string]any{
		"ticket.closed": map[string]any{"subject": true, "lines": []string{}},
	}})
	es = h.entriesFor(t, "webhook", id)
	require.Len(t, es, 2)
	require.Equal(t, "webhook_updated", es[0].Action)
	require.Equal(t, "ticket.created=|priority,holder,classification;ticket.replied=subject|reply", es[0].Before["message_layouts"])
	require.Equal(t, "ticket.closed=subject|", es[0].After["message_layouts"])

	t.Run("the same layout again writes nothing", func(t *testing.T) {
		patch(map[string]any{"message_layouts": map[string]any{"ticket.closed": map[string]any{"subject": true, "lines": []string{}}}})
		require.Len(t, h.entriesFor(t, "webhook", id), 2)
	})
	t.Run("clearing shows the layout going", func(t *testing.T) {
		patch(map[string]any{"message_layouts": nil})
		es := h.entriesFor(t, "webhook", id)
		require.Len(t, es, 3)
		require.Equal(t, "ticket.closed=subject|", es[0].Before["message_layouts"])
		require.Equal(t, "", es[0].After["message_layouts"])
	})
}

// The page reads what a layout may hold from the server: no second copy.
func TestMessageFieldsCatalogue_ShapeAndCapability(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	path := hooksPath + "/message-fields"

	res := h.doAsAdminSession(t, http.MethodGet, path, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var cat struct {
		Fields []struct {
			Key   string `json:"key"`
			Label string `json:"label"`
		} `json:"fields"`
		Events map[string]struct {
			Offered  []string                              `json:"offered"`
			Defaults map[string]notification.MessageLayout `json:"defaults"`
		} `json:"events"`
	}
	require.NoError(t, json.Unmarshal(b, &cat))

	var keys []string
	for _, f := range cat.Fields {
		require.NotEmpty(t, f.Label, f.Key)
		keys = append(keys, f.Key)
	}
	require.Equal(t, []string{"classification", "holder", "priority", "status", "changes", "reply"}, keys)

	var events []string
	for e := range cat.Events {
		events = append(events, e)
	}
	sort.Strings(events)
	var want []string
	for _, e := range notification.WebhookEvents {
		want = append(want, string(e))
	}
	sort.Strings(want)
	require.Equal(t, want, events, "every webhook event, and only those")

	for _, e := range notification.WebhookEvents {
		got := cat.Events[string(e)]
		var offered []string
		for _, f := range notification.OfferedFields(e) {
			offered = append(offered, string(f))
		}
		require.Equal(t, offered, got.Offered, string(e))
		require.Len(t, got.Defaults, 3, string(e))
		for _, f := range []notify.Format{notify.FormatSlack, notify.FormatTeams, notify.FormatDiscord} {
			require.Equal(t, notify.DefaultLayout(f, e), got.Defaults[string(f)], "%s %s", e, f)
		}
	}

	t.Run("a key with webhooks:read may read it", func(t *testing.T) {
		reader, _ := h.mintAdminKey(t, "webhooks:read")
		res := keyDo(t, h, reader, http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
	})
	t.Run("a key without it may not", func(t *testing.T) {
		other, _ := h.mintAdminKey(t, "tickets:read")
		res := keyDo(t, h, other, http.MethodGet, path, nil)
		require.Equal(t, http.StatusForbidden, res.StatusCode, string(readAll(t, res)))
	})
	t.Run("staff who are not administrators may not", func(t *testing.T) {
		res := h.doAsUser(t, http.MethodGet, path, nil)
		res.Body.Close()
		require.Equal(t, http.StatusForbidden, res.StatusCode)
	})
}

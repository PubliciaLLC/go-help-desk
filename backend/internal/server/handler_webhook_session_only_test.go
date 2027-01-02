package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// C-08 / DE-7 / B2 at the handler: a webhook is made and re-pointed by a
// person, and a key reads it masked. The routes (WP-R) say the same in their
// table; these tests hold the handlers to it with or without them, so the rule
// does not depend on one file being right.

// publicHookURL is an address the handlers accept without a name lookup: a
// literal public IP is not resolved, so a test that does not care about the
// host does not need the network. A test that needs a name seeds the hook
// through the store, which does not validate.
const publicHookURL = "https://8.8.8.8/hook"

// staleAdmin is an administrator whose last proof is outside the window.
func (h *harness) staleAdmin(t *testing.T) *session {
	t.Helper()
	s, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})
	return s
}

// seedHookWithURL stores a hook the way a pre-1.3.0 one was, bypassing the
// handlers, and returns it. link ties it to an API key.
func (h *harness) seedHookWithURL(t *testing.T, url string, link *uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	require.NoError(t, h.authStore.CreateWebhook(context.Background(), authstore.WebhookConfig{
		ID: id, URL: url, Events: []string{"ticket.created"}, Enabled: true, CreatedAt: time.Now(), APIKeyID: link,
	}))
	return id
}

func TestWebhook_KeyCannotCreateOrEdit(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	writer, _ := h.mintAdminKey(t, "webhooks:write", "webhooks:read")
	id := h.seedHookWithURL(t, "https://8.8.8.8/hook", nil)

	for name, do := range map[string]func(method, path string, body any) *http.Response{
		"the harness's administrator key": func(m, p string, b any) *http.Response { return h.doAsAdmin(t, m, p, b) },
		"a key with webhooks:write":       func(m, p string, b any) *http.Response { return keyDo(t, h, writer, m, p, b) },
	} {
		t.Run(name, func(t *testing.T) {
			res := do(http.MethodPost, hooksPath, map[string]any{"url": "https://example.com:22/hook?token=SECRET", "events": []string{"*"}})
			b := readAll(t, res)
			require.Equal(t, http.StatusForbidden, res.StatusCode, "create: %s", b)
			require.Equal(t, "session_required", errCode(t, b))

			// Any edit, not only a new address: the route is closed to keys.
			for _, patch := range []map[string]any{
				{"url": "https://8.8.8.8/elsewhere"},
				{"events": []string{"ticket.created"}},
				{"enabled": false},
			} {
				res = do(http.MethodPatch, hooksPath+"/"+id.String(), patch)
				b = readAll(t, res)
				require.Equal(t, http.StatusForbidden, res.StatusCode, "patch %v: %s", patch, b)
				require.Equal(t, "session_required", errCode(t, b))
			}
		})
	}

	hooks, err := h.authStore.ListWebhooks(context.Background())
	require.NoError(t, err)
	require.Len(t, hooks, 1, "nothing was created")
	require.Equal(t, "https://8.8.8.8/hook", hooks[0].URL, "and nothing was changed")
	require.True(t, hooks[0].Enabled)
	require.Nil(t, hooks[0].APIKeyID, "and no key owns it now")

	// An OAuth client's service user is staff, so the administrator role check
	// refuses it before the handler is reached (openapi: the admin routes are
	// closed to a client). This pins that answer, not the handler's; the
	// handler's own refusal is pinned in TestWebhookHandlers_RefuseAMachineWithoutTheRouter.
	t.Run("an OAuth client is turned away by the role check", func(t *testing.T) {
		client := h.newOverScopedServiceClient(t, "hooker", allScopes()...)
		res := h.doBearer(t, client.Token, http.MethodPost, hooksPath, map[string]any{"url": publicHookURL, "events": []string{"*"}})
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
		require.Equal(t, "forbidden", errCode(t, b))
	})
}

// The refusal for a machine credential says the same thing, in the same words,
// whichever layer writes it: a client that matches on the message or shows it to
// a person sees one text (the router's, from the step-up rule).
func TestWebhook_MachineRefusalIsOneText(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := h.seedHookWithURL(t, publicHookURL, nil)
	message := func(res *http.Response) string {
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
		require.Equal(t, "session_required", errCode(t, b))
		var out struct{ Error struct{ Message string } }
		require.NoError(t, json.Unmarshal(b, &out))
		return out.Error.Message
	}
	create := message(h.doAsAdmin(t, http.MethodPost, hooksPath, map[string]any{"url": publicHookURL, "events": []string{"*"}}))
	patch := message(h.doAsAdmin(t, http.MethodPatch, hooksPath+"/"+id.String(), map[string]any{"enabled": false}))
	reapprove := message(h.doAsAdmin(t, http.MethodPost, hooksPath+"/"+id.String()+"/reapprove", nil))
	require.NotEmpty(t, create)
	require.Equal(t, create, patch)
	require.Equal(t, create, reapprove)
}

func TestWebhook_KeyListsAndDeletes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := h.seedHookWithURL(t, "https://8.8.8.8/hook", nil)

	res := h.doAsAdmin(t, http.MethodGet, hooksPath, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	require.Contains(t, string(b), id.String())

	res = h.doAsAdmin(t, http.MethodGet, hooksPath+"/"+id.String()+"/deliveries", nil)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)

	res = h.doAsAdmin(t, http.MethodDelete, hooksPath+"/"+id.String(), nil)
	res.Body.Close()
	require.Equal(t, http.StatusNoContent, res.StatusCode)
}

func TestWebhook_KeyReadsMaskedURL(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.seedHookWithURL(t, "https://example.com:22/hook?token=SECRET", nil)

	res := h.doAsAdmin(t, http.MethodGet, hooksPath, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	require.NotContains(t, string(b), "SECRET", "the address is the credential for a chat webhook")
	var list []map[string]any
	require.NoError(t, json.Unmarshal(b, &list))
	require.Len(t, list, 1)
	require.NotContains(t, list[0], "url")
	require.Equal(t, "https://example.com:22/…", list[0]["url_masked"])
}

func TestWebhook_SessionReadsFullURL(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	const full = "https://example.com:22/hook?token=SECRET"
	id := h.seedHookWithURL(t, full, nil)

	res := h.doAsAdminSession(t, http.MethodGet, hooksPath, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var list []map[string]any
	require.NoError(t, json.Unmarshal(b, &list))
	require.Len(t, list, 1)
	require.Equal(t, full, list[0]["url"])
	require.Equal(t, "https://example.com:22/…", list[0]["url_masked"])

	// Every response that carries a hook carries both.
	res = h.doAsAdminSession(t, http.MethodPatch, hooksPath+"/"+id.String(), map[string]any{"enabled": false})
	b = readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var one map[string]any
	require.NoError(t, json.Unmarshal(b, &one))
	require.Equal(t, full, one["url"])
	require.Equal(t, "https://example.com:22/…", one["url_masked"])

	res = h.doAsAdminSession(t, http.MethodPost, hooksPath, map[string]any{"url": "https://8.8.8.8/new?k=v", "events": []string{"*"}})
	b = readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	one = nil
	require.NoError(t, json.Unmarshal(b, &one))
	require.Equal(t, "https://8.8.8.8/new?k=v", one["url"])
	require.Equal(t, "https://8.8.8.8/…", one["url_masked"])
}

func TestWebhook_CreateAsksForFreshProof(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	body := map[string]any{"url": "https://8.8.8.8/hook", "events": []string{"*"}}

	res, b := h.staleAdmin(t).send(t, http.MethodPost, hooksPath, body)
	require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
	require.Equal(t, "reauth_required", errCode(t, b))
	hooks, err := h.authStore.ListWebhooks(context.Background())
	require.NoError(t, err)
	require.Empty(t, hooks, "a refused create stores nothing")

	res = h.doAsAdminSession(t, http.MethodPost, hooksPath, body)
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode, "a fresh session is not asked")
}

func TestWebhook_URLChangeAsksForFreshProof(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	const stored = "https://8.8.8.8/hook"
	id := h.seedHookWithURL(t, stored, nil)
	path := hooksPath + "/" + id.String()
	stale := h.staleAdmin(t)

	res, b := stale.send(t, http.MethodPatch, path, map[string]any{"url": "https://8.8.8.8/elsewhere"})
	require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
	require.Equal(t, "reauth_required", errCode(t, b))
	require.Equal(t, stored, h.hook(t, id).URL, "a refused re-point changes nothing")

	for name, body := range map[string]map[string]any{
		"events only":            {"events": []string{"ticket.closed"}},
		"enabled only":           {"enabled": false},
		"the address, unchanged": {"url": stored, "enabled": false},
	} {
		res, b = stale.send(t, http.MethodPatch, path, body)
		require.Equal(t, http.StatusOK, res.StatusCode, "%s: %s", name, b)
	}

	res = h.doAsAdminSession(t, http.MethodPatch, path, map[string]any{"url": "https://8.8.8.8/elsewhere"})
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "a fresh session may re-point it")
	require.Equal(t, "https://8.8.8.8/elsewhere", h.hook(t, id).URL)
}

// Turning a hook that a person switched off back on re-opens a channel the way
// reapprove does, so it asks too; switching one off never does.
func TestWebhook_EnablingADisabledHookAsksForFreshProof(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := h.seedHookWithURL(t, "https://8.8.8.8/hook", nil)
	path := hooksPath + "/" + id.String()
	stale := h.staleAdmin(t)

	res, b := stale.send(t, http.MethodPatch, path, map[string]any{"enabled": false})
	require.Equal(t, http.StatusOK, res.StatusCode, "a stale session may switch a hook off: %s", b)
	require.False(t, h.hook(t, id).Enabled)

	res, b = stale.send(t, http.MethodPatch, path, map[string]any{"enabled": true, "events": []string{"ticket.closed"}})
	require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
	require.Equal(t, "reauth_required", errCode(t, b))
	got := h.hook(t, id)
	require.False(t, got.Enabled, "a refused edit changes nothing")
	require.Equal(t, []string{"ticket.created"}, got.Events, "nor does the rest of the body")

	res = h.doAsAdminSession(t, http.MethodPatch, path, map[string]any{"enabled": true})
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "a fresh session may turn it on")
	require.True(t, h.hook(t, id).Enabled)

	res, b = stale.send(t, http.MethodPatch, path, map[string]any{"enabled": true})
	require.Equal(t, http.StatusOK, res.StatusCode, "enabled:true on a hook that is on asks nothing: %s", b)
}

func TestWebhook_SecretMinimum(t *testing.T) {
	short15 := strings.Repeat("a", 15)
	ok16 := strings.Repeat("é", 16) // 32 bytes, 16 characters
	short15multi := strings.Repeat("é", 15)

	t.Run("create", func(t *testing.T) {
		for _, tc := range []struct {
			name, secret string
			ok           bool
		}{
			{"15 characters", short15, false},
			{"15 multi-byte characters (30 bytes)", short15multi, false},
			{"16 multi-byte characters", ok16, true},
			{"16 ASCII characters", strings.Repeat("a", 16), true},
			{"blank is unsigned", "", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h, cleanup := newHarness(t)
				defer cleanup()
				res := h.doAsAdminSession(t, http.MethodPost, hooksPath,
					map[string]any{"url": "https://8.8.8.8/hook", "events": []string{"*"}, "secret": tc.secret})
				b := readAll(t, res)
				if tc.ok {
					require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
					return
				}
				require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
				require.Equal(t, "secret_too_short", errCode(t, b))
				hooks, err := h.authStore.ListWebhooks(context.Background())
				require.NoError(t, err)
				require.Empty(t, hooks)
			})
		}
	})

	t.Run("update", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		id := h.seedHookWithURL(t, "https://8.8.8.8/hook", nil)
		path := hooksPath + "/" + id.String()

		res := h.doAsAdminSession(t, http.MethodPatch, path, map[string]any{"secret": short15})
		b := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
		require.Equal(t, "secret_too_short", errCode(t, b))
		require.Empty(t, h.hook(t, id).Secret)

		res = h.doAsAdminSession(t, http.MethodPatch, path, map[string]any{"secret": ok16})
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		require.Equal(t, ok16, h.hook(t, id).Secret)

		// Another field does not re-judge a secret stored before the floor.
		res = h.doAsAdminSession(t, http.MethodPatch, path, map[string]any{"enabled": false})
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		require.Equal(t, ok16, h.hook(t, id).Secret, "absent keeps it")

		res = h.doAsAdminSession(t, http.MethodPatch, path, map[string]any{"secret": ""})
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		require.Empty(t, h.hook(t, id).Secret, "a blank secret still clears it")
	})

	t.Run("a short secret stored before keeps working", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		id := uuid.New()
		require.NoError(t, h.authStore.CreateWebhook(context.Background(), authstore.WebhookConfig{
			ID: id, URL: "https://8.8.8.8/hook", Events: []string{"*"}, Secret: "old-short", Enabled: true, CreatedAt: time.Now(),
		}))
		res := h.doAsAdminSession(t, http.MethodPatch, hooksPath+"/"+id.String(), map[string]any{"events": []string{"ticket.created"}})
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		require.Equal(t, "old-short", h.hook(t, id).Secret)
	})
}

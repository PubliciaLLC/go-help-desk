package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// nulCall sends one request in the admin session and returns its status and body.
func nulCall(t *testing.T, h *harness, cookie, method, path string, body any) (int, string) {
	t.Helper()
	res := h.doSession(t, cookie, method, path, body)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res.StatusCode, string(raw)
}

// nulWrite is one administrator write with a NUL in one of its free-text
// fields. setup makes whatever the write needs, with good values, before the
// log is captured; the write itself is then the only request in the row.
type nulWrite struct {
	name  string
	setup func(t *testing.T, h *harness, cookie string) (method, path string, body any)
}

// A NUL in a free-text field an administrator writes is a 400 that names no
// SQL and logs nothing: the row never reaches Postgres (SQLSTATE 22021 used to
// answer a 500 with an ERROR line). Each row has its own harness.
func runNULWrites(t *testing.T, rows []nulWrite) {
	t.Helper()
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			cookie := h.session(t, asAdmin)
			method, path, body := row.setup(t, h, cookie)
			logs := captureSignInLog(t)

			code, raw := nulCall(t, h, cookie, method, path, body)

			require.Equal(t, http.StatusBadRequest, code, "body: %s", raw)
			require.Contains(t, raw, `"bad_request"`)
			require.NotContains(t, raw, "SQLSTATE")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}

// nulMake creates an object with good values and returns its id; a failure is a
// broken setup, not the row under test.
func nulMake(t *testing.T, h *harness, cookie, path string, body any) string {
	t.Helper()
	code, raw := nulCall(t, h, cookie, http.MethodPost, path, body)
	require.True(t, code == http.StatusCreated || code == http.StatusOK, "setup %s: %d %s", path, code, raw)
	var v struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &v))
	return v.ID
}

const nulBase = "/api/v1/admin"

// J3: the catalogue (categories, types, items) and groups.
func TestAdminWrites_ANULIsABadRequest(t *testing.T) {
	nul := "a\x00b"
	runNULWrites(t, []nulWrite{
		{"create category name", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/categories", map[string]any{"name": nul}
		}},
		{"patch category name", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/categories", map[string]any{"name": "Cat"})
			return http.MethodPatch, nulBase + "/categories/" + id, map[string]any{"name": nul}
		}},
		{"create type name", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/categories", map[string]any{"name": "Cat"})
			return http.MethodPost, nulBase + "/categories/" + id + "/types", map[string]any{"name": nul}
		}},
		{"patch type name", func(t *testing.T, h *harness, c string) (string, string, any) {
			cat := nulMake(t, h, c, nulBase+"/categories", map[string]any{"name": "Cat"})
			ty := nulMake(t, h, c, nulBase+"/categories/"+cat+"/types", map[string]any{"name": "Ty"})
			return http.MethodPatch, nulBase + "/categories/" + cat + "/types/" + ty, map[string]any{"name": nul}
		}},
		{"create item name", func(t *testing.T, h *harness, c string) (string, string, any) {
			cat := nulMake(t, h, c, nulBase+"/categories", map[string]any{"name": "Cat"})
			ty := nulMake(t, h, c, nulBase+"/categories/"+cat+"/types", map[string]any{"name": "Ty"})
			return http.MethodPost, nulBase + "/categories/" + cat + "/types/" + ty + "/items", map[string]any{"name": nul}
		}},
		{"patch item name", func(t *testing.T, h *harness, c string) (string, string, any) {
			cat := nulMake(t, h, c, nulBase+"/categories", map[string]any{"name": "Cat"})
			ty := nulMake(t, h, c, nulBase+"/categories/"+cat+"/types", map[string]any{"name": "Ty"})
			it := nulMake(t, h, c, nulBase+"/categories/"+cat+"/types/"+ty+"/items", map[string]any{"name": "It"})
			return http.MethodPatch, nulBase + "/categories/" + cat + "/types/" + ty + "/items/" + it, map[string]any{"name": nul}
		}},
		{"create group name", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/groups", map[string]any{"name": nul}
		}},
		{"create group description", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/groups", map[string]any{"name": "Ops", "description": nul}
		}},
		{"patch group name", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/groups", map[string]any{"name": "Ops"})
			return http.MethodPatch, nulBase + "/groups/" + id, map[string]any{"name": nul}
		}},
		{"patch group description", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/groups", map[string]any{"name": "Ops"})
			return http.MethodPatch, nulBase + "/groups/" + id, map[string]any{"name": "Ops", "description": nul}
		}},
		{"create custom field name", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/custom-fields", map[string]any{"name": nul, "field_type": "text"}
		}},
		{"create select option", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/custom-fields", map[string]any{"name": "Pick", "field_type": "select", "options": []string{nul}}
		}},
		{"create text option", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/custom-fields", map[string]any{"name": "Note", "field_type": "text", "options": []string{nul}}
		}},
		{"patch custom field name", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/custom-fields", map[string]any{"name": "Serial", "field_type": "text"})
			return http.MethodPatch, nulBase + "/custom-fields/" + id, map[string]any{"name": nul}
		}},
		{"patch select options", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/custom-fields", map[string]any{"name": "Pick", "field_type": "select", "options": []string{"a"}})
			return http.MethodPatch, nulBase + "/custom-fields/" + id, map[string]any{"options": []string{nul}}
		}},
		{"patch text options", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/custom-fields", map[string]any{"name": "Note", "field_type": "text"})
			return http.MethodPatch, nulBase + "/custom-fields/" + id, map[string]any{"options": []string{nul}}
		}},
	})
	runNULWrites(t, []nulWrite{
		{"create SLA policy name", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/sla/policies", slaBody(nul)
		}},
		{"patch SLA policy name", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/sla/policies", slaBody("Gold"))
			return http.MethodPatch, nulBase + "/sla/policies/" + id, slaBody(nul)
		}},
		{"create status name", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/statuses", map[string]any{"name": nul, "color": "#ff0000"}
		}},
		{"create status colour", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/statuses", map[string]any{"name": "Escalated", "color": nul}
		}},
		{"patch status name", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/statuses", map[string]any{"name": "Escalated", "color": "#ff0000"})
			return http.MethodPatch, nulBase + "/statuses/" + id, map[string]any{"name": nul, "color": "#ff0000"}
		}},
		{"patch status colour", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/statuses", map[string]any{"name": "Escalated", "color": "#ff0000"})
			return http.MethodPatch, nulBase + "/statuses/" + id, map[string]any{"name": "Escalated", "color": nul}
		}},
		{"create canned response name", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/canned-responses", map[string]any{"name": nul, "body": "b"}
		}},
		{"create canned response body", func(t *testing.T, h *harness, c string) (string, string, any) {
			return http.MethodPost, nulBase + "/canned-responses", map[string]any{"name": "C1", "body": nul}
		}},
		{"patch canned response name", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/canned-responses", map[string]any{"name": "C1", "body": "b"})
			return http.MethodPatch, nulBase + "/canned-responses/" + id, map[string]any{"name": nul, "body": "b"}
		}},
		{"patch canned response body", func(t *testing.T, h *harness, c string) (string, string, any) {
			id := nulMake(t, h, c, nulBase+"/canned-responses", map[string]any{"name": "C1", "body": "b"})
			return http.MethodPatch, nulBase + "/canned-responses/" + id, map[string]any{"name": "C1", "body": nul}
		}},
	})
}

// slaBody is a valid SLA policy body with the given name.
func slaBody(name string) map[string]any {
	return map[string]any{"name": name, "response_target_min": 60, "resolution_target_min": 480}
}

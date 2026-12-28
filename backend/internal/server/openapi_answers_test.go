package server_test

// openapi_spec_test.go checks the routes the spec describes. These check real
// answers against its schemas: every required key is sent and every key sent is
// declared. Top level only, and types are not checked.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
)

type specDoc map[string]any

func loadSpec(t *testing.T) specDoc {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "api", "openapi.yaml"))
	require.NoError(t, err)
	// Not into a specDoc: yaml gives nested mappings the outer map's type.
	var doc map[string]any
	require.NoError(t, yaml.Unmarshal(raw, &doc))
	return doc
}

// at walks nested mappings and fails on a missing key.
func at(t *testing.T, node map[string]any, keys ...string) map[string]any {
	t.Helper()
	for _, k := range keys {
		next, ok := node[k].(map[string]any)
		require.True(t, ok, "the spec has no %q under %v", k, keys)
		node = next
	}
	return node
}

func (d specDoc) component(t *testing.T, name string) map[string]any {
	t.Helper()
	return at(t, d, "components", "schemas", name)
}

// members collects a schema's required and declared keys, following $ref and
// allOf.
func (d specDoc) members(t *testing.T, schema map[string]any, required, declared map[string]bool) {
	t.Helper()
	if ref, ok := schema["$ref"].(string); ok {
		d.members(t, d.component(t, strings.TrimPrefix(ref, "#/components/schemas/")), required, declared)
	}
	all, _ := schema["allOf"].([]any)
	for _, part := range all {
		d.members(t, part.(map[string]any), required, declared)
	}
	names, _ := schema["required"].([]any)
	for _, n := range names {
		required[n.(string)] = true
	}
	props, _ := schema["properties"].(map[string]any)
	for n := range props {
		declared[n] = true
	}
}

func (d specDoc) requireFits(t *testing.T, schema, answer map[string]any) {
	t.Helper()
	required, declared := map[string]bool{}, map[string]bool{}
	d.members(t, schema, required, declared)
	require.NotEmpty(t, declared)
	for k := range required {
		require.Contains(t, answer, k, "the spec requires a key the server did not send")
	}
	for k := range answer {
		require.Contains(t, declared, k, "the server sent a key the spec does not declare")
	}
}

func jsonList(t *testing.T, res *http.Response) []map[string]any {
	t.Helper()
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	var out []map[string]any
	decodeJSON(t, res, &out)
	require.NotEmpty(t, out, "an empty list checks nothing")
	return out
}

func TestOpenAPIAnswers_CustomFieldsAndMe(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	spec := loadSpec(t)

	field := h.mkField(t, "Serial", customfield.FieldTypeText, nil, 1)
	h.attach(t, field, customfield.CategoryScope, h.catID, 1)
	tk := reporterOpenTicket(t, h)
	require.NoError(t, h.customFieldSvc.WriteValues(t.Context(), tk.ID, map[uuid.UUID]string{field.ID: "A1"}))

	for _, caller := range []struct {
		name  string
		send  func(*testing.T, string, string, any) *http.Response
		staff bool
	}{
		{"requester", h.doAsUser, false},
		{"staff", h.do, true},
	} {
		t.Run(caller.name, func(t *testing.T) {
			values := jsonList(t, caller.send(t, http.MethodGet, "/api/v1/tickets/"+tk.ID.String()+"/custom-fields", nil))
			fields := jsonList(t, caller.send(t, http.MethodGet, "/api/v1/tickets/fields?category_id="+h.catID.String(), nil))
			for _, v := range values {
				spec.requireFits(t, spec.component(t, "TicketsFieldValue"), v)
			}
			for _, f := range fields {
				spec.requireFits(t, spec.component(t, "FieldAssignment"), f)
			}
			// The two answers differ by caller, which is what the optional keys
			// are for.
			_, sent := fields[0]["sort_order"]
			require.Equal(t, caller.staff, sent)

			res := caller.send(t, http.MethodGet, "/api/v1/me", nil)
			defer res.Body.Close()
			require.Equal(t, http.StatusOK, res.StatusCode)
			var me map[string]any
			decodeJSON(t, res, &me)
			spec.requireFits(t, spec.component(t, "MeUser"), me)
		})
	}
}

// The two keys sent only when true need a field that has them set.
func TestOpenAPIAnswers_StaffOnlyLockedValue(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	spec := loadSpec(t)

	code, body := h.cfKey(t, http.MethodPost, cfAdmin, map[string]any{
		"name": "Internal", "field_type": "text", "staff_only": true, "locked_once_resolved": true,
	})
	require.Equal(t, http.StatusCreated, code, string(body))
	var field customfield.FieldDef
	require.NoError(t, json.Unmarshal(body, &field))
	tk := h.holds(t, field, "x")

	values := jsonList(t, h.do(t, http.MethodGet, "/api/v1/tickets/"+tk.ID.String()+"/custom-fields", nil))
	require.Equal(t, true, values[0]["staff_only"])
	require.Equal(t, true, values[0]["locked_once_resolved"])
	spec.requireFits(t, spec.component(t, "TicketsFieldValue"), values[0])
}

func TestOpenAPIAnswers_StatusWarning(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	spec := loadSpec(t)
	id := retiredReopenTarget(t, h, true)

	res := h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/statuses/"+id, map[string]any{"active": false})
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	var answer map[string]any
	decodeJSON(t, res, &answer)
	require.Contains(t, answer, "warning")
	spec.requireFits(t, at(t, spec, "paths", "/api/v1/admin/statuses/{id}", "patch",
		"responses", "200", "content", "application/json", "schema"), answer)
}

func TestOpenAPIAnswers_TemplateRefusal(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	spec := loadSpec(t)
	def := h.getTemplate(t, "ticket_created")

	code, body := h.putTemplateHTML(t, "ticket_created", def.DefaultSubject, def.DefaultBody, "{{.TicketURL}}\n<script>x</script>")
	require.Equal(t, http.StatusBadRequest, code, string(body))
	var answer map[string]any
	require.NoError(t, json.Unmarshal(body, &answer))
	refusal := at(t, answer, "error")
	require.Contains(t, refusal, "line")
	spec.requireFits(t, at(t, spec.component(t, "Error"), "properties", "error"), refusal)
}

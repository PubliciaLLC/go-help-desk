package server

import (
	"slices"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// The audit operations name the door and the credential (WP-G): the admin
// view takes both as filters and sends both ids, the per-ticket feed sends the
// door and the kind and never the id. The via values are audit.Vias, not a
// second list.
func TestOpenAPISpec_AuditProvenanceDocumented(t *testing.T) {
	doc := loadSpec(t)
	comps, _ := doc.root["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	props := func(name string) map[string]any {
		s, _ := schemas[name].(map[string]any)
		p, _ := s["properties"].(map[string]any)
		return p
	}
	enumOf := func(m any) []string {
		sm, _ := m.(map[string]any)
		var out []string
		for _, v := range sm["enum"].([]any) {
			out = append(out, v.(string))
		}
		return out
	}

	op, ok := doc.ops["GET /api/v1/admin/audit"]
	if !ok {
		t.Fatal("GET /api/v1/admin/audit is not in the spec")
	}
	params, _ := op.op["parameters"].([]any)
	got := map[string]map[string]any{}
	for _, p := range params {
		pm, _ := p.(map[string]any)
		if n, _ := pm["name"].(string); n != "" {
			got[n] = pm
		}
	}
	if via, ok := got["via"]; !ok {
		t.Error("the admin audit operation has no via parameter")
	} else if e := enumOf(via["schema"]); !slices.Equal(e, audit.Vias()) {
		t.Errorf("via enum = %v, want audit.Vias() = %v", e, audit.Vias())
	}
	if _, ok := got["credential_id"]; !ok {
		t.Error("the admin audit operation has no credential_id parameter")
	}

	for _, k := range []string{"via", "credential_kind", "credential_id"} {
		if _, ok := props("AdminAuditEntry")[k]; !ok {
			t.Errorf("AdminAuditEntry has no %s", k)
		}
	}
	for _, k := range []string{"via", "credential_kind"} {
		if _, ok := props("TicketAuditEntry")[k]; !ok {
			t.Errorf("TicketAuditEntry has no %s", k)
		}
	}
	if _, ok := props("TicketAuditEntry")["credential_id"]; ok {
		t.Error("TicketAuditEntry documents credential_id: the ticket feed never sends it")
	}
	// The two entry shapes carry the same two lists: the ticket feed's are not
	// a second copy that can drift.
	for _, schema := range []string{"AdminAuditEntry", "TicketAuditEntry"} {
		if e := enumOf(props(schema)["via"]); !slices.Equal(e, audit.Vias()) {
			t.Errorf("%s.via enum = %v, want %v", schema, e, audit.Vias())
		}
		if e := enumOf(props(schema)["credential_kind"]); !slices.Equal(e, audit.CredentialKinds()) {
			t.Errorf("%s.credential_kind enum = %v, want %v", schema, e, audit.CredentialKinds())
		}
	}
}

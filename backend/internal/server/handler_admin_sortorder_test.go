package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A sort order the int32 column cannot hold is a 400 on every admin route that
// takes one, not a value stored wrapped round to a different number (#581).

const (
	sortOver  = 2147483648  // MaxInt32 + 1
	sortUnder = -2147483649 // MinInt32 - 1
)

func mkSortFieldDef(t *testing.T, h *harness) customfield.FieldDef {
	t.Helper()
	def, err := h.customFieldSvc.CreateFieldDef(context.Background(), "F-"+uuid.NewString()[:8], customfield.FieldTypeText, nil, 1, nil)
	require.NoError(t, err)
	return def
}

func mkSortAssignment(t *testing.T, h *harness, def customfield.FieldDef, scope customfield.ScopeType, scopeID uuid.UUID) customfield.Assignment {
	t.Helper()
	a, err := h.customFieldSvc.CreateAssignment(context.Background(), def.ID, scope, scopeID, 1, true, false, nil)
	require.NoError(t, err)
	return a
}

func mkSortStatus(t *testing.T, h *harness) ticket.Status {
	t.Helper()
	st, err := h.ticketSvc.AddStatus(context.Background(), ticket.Status{
		ID: uuid.New(), Name: "S-" + uuid.NewString()[:8], Kind: ticket.StatusKindCustom, SortOrder: 50,
	})
	require.NoError(t, err)
	return st
}

func TestAdminSortOrder_OutOfRangeIs400(t *testing.T) {
	so := map[string]any{"sort_order": sortOver}
	runClientErrorCases(t, []clientErrorCase{
		{"post category", http.MethodPost, func(t *testing.T, h *harness) (string, any) {
			return ctiBase, map[string]any{"name": "C", "sort_order": sortOver}
		}, 400, "bad_request"},
		{"patch category", http.MethodPatch, func(t *testing.T, h *harness) (string, any) {
			c, _, _ := mkCTI(t, h)
			return ctiBase + "/" + c.ID.String(), so
		}, 400, "bad_request"},
		{"patch category below the range", http.MethodPatch, func(t *testing.T, h *harness) (string, any) {
			c, _, _ := mkCTI(t, h)
			return ctiBase + "/" + c.ID.String(), map[string]any{"sort_order": sortUnder}
		}, 400, "bad_request"},
		{"post type", http.MethodPost, func(t *testing.T, h *harness) (string, any) {
			c, _, _ := mkCTI(t, h)
			return ctiBase + "/" + c.ID.String() + "/types", map[string]any{"name": "T", "sort_order": sortOver}
		}, 400, "bad_request"},
		{"patch type", http.MethodPatch, func(t *testing.T, h *harness) (string, any) {
			c, tp, _ := mkCTI(t, h)
			return ctiBase + "/" + c.ID.String() + "/types/" + tp.ID.String(), so
		}, 400, "bad_request"},
		{"post item", http.MethodPost, func(t *testing.T, h *harness) (string, any) {
			c, tp, _ := mkCTI(t, h)
			return ctiBase + "/" + c.ID.String() + "/types/" + tp.ID.String() + "/items", map[string]any{"name": "I", "sort_order": sortOver}
		}, 400, "bad_request"},
		{"patch item", http.MethodPatch, func(t *testing.T, h *harness) (string, any) {
			c, tp, it := mkCTI(t, h)
			return ctiBase + "/" + c.ID.String() + "/types/" + tp.ID.String() + "/items/" + it.ID.String(), so
		}, 400, "bad_request"},
		{"post custom field", http.MethodPost, func(t *testing.T, h *harness) (string, any) {
			return "/api/v1/admin/custom-fields", map[string]any{"name": "F", "field_type": "text", "sort_order": sortOver}
		}, 400, "bad_request"},
		{"patch custom field", http.MethodPatch, func(t *testing.T, h *harness) (string, any) {
			return "/api/v1/admin/custom-fields/" + mkSortFieldDef(t, h).ID.String(), so
		}, 400, "bad_request"},
		{"post category field", http.MethodPost, func(t *testing.T, h *harness) (string, any) {
			c, _, _ := mkCTI(t, h)
			return ctiBase + "/" + c.ID.String() + "/fields", map[string]any{"field_def_id": mkSortFieldDef(t, h).ID, "sort_order": sortOver}
		}, 400, "bad_request"},
		{"patch category field", http.MethodPatch, func(t *testing.T, h *harness) (string, any) {
			c, _, _ := mkCTI(t, h)
			a := mkSortAssignment(t, h, mkSortFieldDef(t, h), customfield.CategoryScope, c.ID)
			return ctiBase + "/" + c.ID.String() + "/fields/" + a.ID.String(), so
		}, 400, "bad_request"},
		{"post type field", http.MethodPost, func(t *testing.T, h *harness) (string, any) {
			c, tp, _ := mkCTI(t, h)
			return ctiBase + "/" + c.ID.String() + "/types/" + tp.ID.String() + "/fields",
				map[string]any{"field_def_id": mkSortFieldDef(t, h).ID, "sort_order": sortOver}
		}, 400, "bad_request"},
		{"post item field", http.MethodPost, func(t *testing.T, h *harness) (string, any) {
			c, tp, it := mkCTI(t, h)
			return ctiBase + "/" + c.ID.String() + "/types/" + tp.ID.String() + "/items/" + it.ID.String() + "/fields",
				map[string]any{"field_def_id": mkSortFieldDef(t, h).ID, "sort_order": sortOver}
		}, 400, "bad_request"},
		{"post status", http.MethodPost, func(t *testing.T, h *harness) (string, any) {
			return "/api/v1/admin/statuses", map[string]any{"name": "S-" + uuid.NewString()[:8], "sort_order": sortOver}
		}, 400, "bad_request"},
		{"patch status", http.MethodPatch, func(t *testing.T, h *harness) (string, any) {
			return "/api/v1/admin/statuses/" + mkSortStatus(t, h).ID.String(), so
		}, 400, "bad_request"},
	})
}

// The bound itself is accepted and comes back unchanged from the real column.
func TestAdminSortOrder_Int32MaxRoundTrips(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := h.doAsAdminSession(t, http.MethodPost, ctiBase, map[string]any{"name": "Max-" + uuid.NewString()[:8], "sort_order": 2147483647})
	var created struct {
		ID        uuid.UUID `json:"id"`
		SortOrder int       `json:"sort_order"`
	}
	require.Equal(t, http.StatusCreated, res.StatusCode)
	decode(t, res, &created)
	require.Equal(t, 2147483647, created.SortOrder)

	res = h.doAsAdminSession(t, http.MethodGet, ctiBase+"/"+created.ID.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var got struct {
		SortOrder int `json:"sort_order"`
	}
	decode(t, res, &got)
	require.Equal(t, 2147483647, got.SortOrder)
}

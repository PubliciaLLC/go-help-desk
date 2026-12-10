package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// A create whose group rule cannot be read is a 500 and files nothing. Filed with
// the fallback routing, the ticket would go to whoever the fallback names, which
// is the misrouting the rule exists to prevent.
func TestRouting_AGroupLookupFaultFailsTheCreate(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	body := map[string]any{"subject": "Printer", "description": "jammed", "category_id": h.catID.String()}

	res := h.do(t, http.MethodPost, "/api/v1/tickets", body)
	require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res), "healthy first")
	res.Body.Close()

	f := failStatement(h, "name: ListGroupsInScope :many")
	res = h.do(t, http.MethodPost, "/api/v1/tickets", body)
	requireInternal(t, res.StatusCode, readBody(t, res))
	require.Positive(t, f.hits)
}

func TestRouting_AGuestCreateWithAGroupFaultIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setChoice(t, h, admin.KeyGuestSubmissionEnabled, true)
	code, body := guestPost(t, h, map[string]any{"category_id": h.catID.String()})
	require.Equal(t, http.StatusCreated, code, string(body), "healthy first")

	failStatement(h, "name: ListGroupsInScope :many")
	code, body = guestPost(t, h, map[string]any{"category_id": h.catID.String()})
	requireInternal(t, code, string(body))
}

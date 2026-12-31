package server_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/tag"
)

// addTag puts a tag named name on the ticket, creating the tag.
func addTag(t *testing.T, h *harness, ticketID, name string) tag.Tag {
	t.Helper()
	res := h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets/"+ticketID+"/tags", map[string]string{"name": name})
	defer res.Body.Close()
	require.Less(t, res.StatusCode, 300, name)
	res2 := h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets/"+ticketID+"/tags", nil)
	var on []tag.Tag
	decode(t, res2, &on)
	for _, tg := range on {
		if tg.Name == name {
			return tg
		}
	}
	t.Fatalf("tag %q is not on the ticket", name)
	return tag.Tag{}
}

func suggest(t *testing.T, h *harness, q string) []string {
	t.Helper()
	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/tags?q="+url.QueryEscape(q), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "q=%q", q)
	var tags []tag.Tag
	decode(t, res, &tags)
	names := make([]string, len(tags))
	for i, tg := range tags {
		names[i] = tg.Name
	}
	return names
}

// Suggestions are the active tags that start with what was typed, with every
// character taken as itself, and never more than 20.
func TestTagSuggestions(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID := createTicketAsAdmin(t, h, "tag suggestions")
	// A prefix of its own, so tags already in the database do not show up.
	p := "sg" + uuid.NewString()[:8] + "-"
	for _, name := range []string{"a_b", "axb", "c%d", "cxd", `e\f`, "ef"} {
		addTag(t, h, ticketID, p+name)
	}

	cases := []struct {
		q    string
		want []string
	}{
		{p + "a_", []string{p + "a_b"}},
		{p + "c%", []string{p + "c%d"}},
		{p + `e\`, []string{p + `e\f`}},
		{p + "_", []string{}},
		{p + "%", []string{}},
		{p + "ax", []string{p + "axb"}},
		{p + "b", []string{}}, // a prefix, not a substring
	}
	for _, tc := range cases {
		require.ElementsMatch(t, tc.want, suggest(t, h, tc.q), "q=%q", tc.q)
	}

	for i := range 25 {
		addTag(t, h, ticketID, fmt.Sprintf("%smany%02d", p, i))
	}
	got := suggest(t, h, p+"many")
	require.Len(t, got, 20)
	require.Equal(t, p+"many00", got[0], "in name order")
	require.Equal(t, p+"many19", got[19])
}

// A deactivated tag is no longer suggested, and stays on the tickets that
// already carry it.
func TestTagSuggestions_DeactivatedTag(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID := createTicketAsAdmin(t, h, "deactivated tag")
	name := "off-" + uuid.NewString()[:8]
	tg := addTag(t, h, ticketID, name)
	require.Equal(t, []string{name}, suggest(t, h, name))

	res := h.doAsAdmin(t, http.MethodDelete, "/api/v1/admin/tags/"+tg.ID.String(), nil)
	res.Body.Close()
	require.Equal(t, http.StatusNoContent, res.StatusCode)

	require.Empty(t, suggest(t, h, name))
	res = h.doAsAdmin(t, http.MethodGet, "/api/v1/tags", nil)
	var all []tag.Tag
	decode(t, res, &all)
	for _, a := range all {
		require.NotEqual(t, tg.ID, a.ID, "the unfiltered list leaves it out too")
	}
	res = h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets/"+ticketID+"/tags", nil)
	var on []tag.Tag
	decode(t, res, &on)
	require.Len(t, on, 1)
	require.Equal(t, tg.ID, on[0].ID)
}

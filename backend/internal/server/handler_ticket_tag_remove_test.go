package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// Removing a tag takes that tag off that ticket and nothing else: not the
// ticket's other tag, not the same tag on another ticket, and not the tag itself.
// A requester who asks is refused and changes nothing.
func TestTicketTags_RemoveTakesOneTagOffOneTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	newTicket := func() string {
		res := h.doAsUser(t, http.MethodPost, "/api/v1/tickets", map[string]any{
			"subject": "my ticket", "description": "x", "category_id": h.catID.String(),
		})
		require.Equal(t, http.StatusCreated, res.StatusCode)
		var created struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal([]byte(readBody(t, res)), &created))
		return "/api/v1/tickets/" + created.ID + "/tags"
	}
	addTag := func(tags, name string) string {
		res := h.do(t, http.MethodPost, tags, map[string]any{"name": name})
		require.Equal(t, http.StatusCreated, res.StatusCode)
		var tag struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal([]byte(readBody(t, res)), &tag))
		return tag.ID
	}
	names := func(path string) []string {
		res := h.do(t, http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		var tags []struct {
			Name string `json:"name"`
		}
		require.NoError(t, json.Unmarshal([]byte(readBody(t, res)), &tags))
		out := []string{}
		for _, tag := range tags {
			out = append(out, tag.Name)
		}
		return out
	}

	mine, other := newTicket(), newTicket()
	vpn := addTag(mine, "vpn")
	addTag(mine, "urgent")
	addTag(other, "vpn")

	require.Equal(t, http.StatusForbidden, h.doAsUser(t, http.MethodDelete, mine+"/"+vpn, nil).StatusCode)
	require.ElementsMatch(t, []string{"vpn", "urgent"}, names(mine), "a refused remove changed the ticket")

	require.Equal(t, http.StatusNoContent, h.do(t, http.MethodDelete, mine+"/"+vpn, nil).StatusCode)
	require.Equal(t, []string{"urgent"}, names(mine))
	require.Equal(t, []string{"vpn"}, names(other), "the tag came off another ticket")
	require.ElementsMatch(t, []string{"vpn", "urgent"}, names("/api/v1/tags"), "removing a tag from a ticket deleted the tag")
}

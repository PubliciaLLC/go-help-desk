package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// A spent refresh token that comes back after the grace has leaked, whichever app
// presents it: the connection ends. TestRefresh_ReuseAfterGraceRevokes is the same
// app; TestRefresh_OtherClientRefused is a token not yet spent, which must live.
func TestRefresh_ReuseAfterGraceByAnotherAppRevokes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude", "https://app.example/cb")
	other := h.newApp(t, "Other", "https://other.example/cb")
	_, rt := h.issue(t, c)
	first := h.refresh(t, c, rt)
	require.Equal(t, http.StatusOK, first.Code)
	access := jsonOf(t, first)["access_token"].(string)

	requireInvalidGrant(t, h.refresh(t, other, rt))
	require.Len(t, h.grants(t), 1, "within the grace nothing ends")

	execSQL(t, h, `UPDATE oauth_tokens SET used_at = clock_timestamp() - interval '11 seconds' WHERE kind = 'refresh' AND used_at IS NOT NULL`)
	requireInvalidGrant(t, h.refresh(t, other, rt))
	require.Empty(t, h.grants(t), "reuse after the grace deletes the connection")
	require.False(t, h.accessWorks(t, access))
}

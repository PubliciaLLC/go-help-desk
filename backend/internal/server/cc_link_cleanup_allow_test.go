package server

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// POST /me/cc-link is a session route behind RequireMFA and is not on the
// cleanup allow-list: a restricted session is refused with mfa_cleanup_required
// before the handler reads the token (WP-19, design §2.4 and S12). Widening the
// list changes TestCleanupOnlyAllow_IsPinned; this pins the one route that
// must never join it.
func TestCleanupOnlyAllow_CCLinkAbsent(t *testing.T) {
	require.NotContains(t, cleanupOnlyAllow(), "POST /api/v1/me/cc-link")
}

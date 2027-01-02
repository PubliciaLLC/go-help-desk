package server_test

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// The Users page's "Show disabled users" toggle is server-side (#877): in paged
// mode a client-side filter would leave short pages and wrong totals.
// ?disabled=false is only enabled accounts, true only disabled ones, absent (or
// empty) everyone; the total counts the filter. Unpaged mode ignores it.

// seedDisabledFixture: three bulk users, bulk1 disabled, bulk2 deleted (so it
// is listed by nothing). Returns the ids of bulk1.
func seedDisabledFixture(t *testing.T, h *harness) string {
	t.Helper()
	seedBulkUsers(t, h, 3)
	_, err := h.tx.Exec(`UPDATE users SET disabled = TRUE WHERE email = 'bulk1@bulk.local'`)
	require.NoError(t, err)
	_, err = h.tx.Exec(`UPDATE users SET disabled = TRUE, deleted_at = now() WHERE email = 'bulk2@bulk.local'`)
	require.NoError(t, err)
	var id string
	require.NoError(t, h.tx.QueryRow(`SELECT id::text FROM users WHERE email = 'bulk1@bulk.local'`).Scan(&id))
	return id
}

func TestAdminUsers_DisabledFilter(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	disabledID := seedDisabledFixture(t, h)
	base := listUsersAt(t, h, "?page=1")
	require.Equal(t, http.StatusOK, base.status, base.raw)

	t.Run("false is only enabled accounts", func(t *testing.T) {
		got := listUsersAt(t, h, "?page=1&disabled=false")
		require.Equal(t, http.StatusOK, got.status, got.raw)
		require.Equal(t, strconv.Itoa(len(base.users)-1), got.total, "the total counts the filter, not the page")
		require.Len(t, got.users, len(base.users)-1)
		for _, u := range got.users {
			require.Equal(t, false, u["disabled"])
		}
		require.False(t, userIDSet(got.users)[disabledID])
	})

	t.Run("true is only disabled accounts", func(t *testing.T) {
		got := listUsersAt(t, h, "?page=1&disabled=true")
		require.Equal(t, http.StatusOK, got.status, got.raw)
		require.Equal(t, "1", got.total)
		require.Len(t, got.users, 1)
		require.Equal(t, disabledID, got.users[0]["id"])
		require.Equal(t, true, got.users[0]["disabled"])
	})

	t.Run("absent is everyone, and empty is the same as absent", func(t *testing.T) {
		require.Equal(t, base.total, listUsersAt(t, h, "?page=1").total)
		require.Equal(t, base.raw, listUsersAt(t, h, "?page=1&disabled=").raw)
		require.Equal(t, strconv.Itoa(len(base.users)), listUsersAt(t, h, "?page=1&disabled=").total)
	})

	t.Run("a deleted account is never listed", func(t *testing.T) {
		for _, q := range []string{"?page=1", "?page=1&disabled=true", "?page=1&disabled=false"} {
			got := listUsersAt(t, h, q+"&q=bulk2")
			require.Equal(t, "0", got.total, q)
			require.Empty(t, got.users, q)
		}
	})

	t.Run("combined with q, role and service_account", func(t *testing.T) {
		got := listUsersAt(t, h, "?page=1&disabled=true&q=bulk1")
		require.Equal(t, "1", got.total)
		require.Equal(t, disabledID, got.users[0]["id"])
		require.Empty(t, listUsersAt(t, h, "?page=1&disabled=false&q=bulk1").users)
		require.Empty(t, listUsersAt(t, h, "?page=1&disabled=true&role=staff").users)
		require.Len(t, listUsersAt(t, h, "?page=1&disabled=true&role=user").users, 1)
		require.Empty(t, listUsersAt(t, h, "?page=1&disabled=true&service_account=true").users)
		require.Len(t, listUsersAt(t, h, "?page=1&disabled=true&service_account=false").users, 1)
	})

	t.Run("without page the filter does nothing", func(t *testing.T) {
		for _, q := range []string{"?disabled=true", "?disabled=false", "?disabled=garbage"} {
			got := listUsersAt(t, h, q)
			require.Equal(t, base.raw, got.raw, q)
			require.Equal(t, base.total, got.total, q)
		}
	})
}

func TestAdminUsers_DisabledFilterRefusesBadValues(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	for _, v := range []string{"yes", "1", "0", "TRUE", "False", "maybe", "null"} {
		got := listUsersAt(t, h, "?page=1&disabled="+v)
		require.Equal(t, http.StatusBadRequest, got.status, "%s: %s", v, got.raw)
		require.Equal(t, "bad_request", rawErrCode(t, got.raw))
		require.Contains(t, got.raw, "disabled must be true or false")
	}
}

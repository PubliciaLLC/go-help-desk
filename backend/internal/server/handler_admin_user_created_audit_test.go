package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Creating an account on the New user form leaves exactly one user_created
// entry (#878): the administrator as actor, the role and kind of sign-in, and
// no address, name or password.
func TestAdminCreateUser_IsAuditedOnce(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	const (
		email    = "audited.person@example.com"
		name     = "Audited Person Name"
		password = "a-long-marker-password-878"
	)
	res := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email": email, "display_name": name, "role": "staff", "password": password,
	})
	body := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", body)
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &out))

	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'user_created'`).Scan(&n))
	require.Equal(t, 1, n)

	entries := h.entriesFor(t, "user", out.ID)
	require.Len(t, entries, 1)
	e := entries[0]
	require.Equal(t, "user_created", e.Action)
	require.NotNil(t, e.ActorID)
	require.Equal(t, h.adminID, *e.ActorID)
	require.Nil(t, e.Before)
	require.Equal(t, map[string]any{"role": "staff", "auth": "local"}, e.After)

	stored := h.rawAudit(t, out.ID)
	for _, secret := range []string{email, "audited.person", name, password} {
		require.NotContains(t, stored, secret)
	}
}

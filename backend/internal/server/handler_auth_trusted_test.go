package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// With every sign-in turn taken, only a client whose own address is listed still
// has its password checked. Each refusal waits user.CheckWait first.
func TestTrustedNetworks_ExemptAtSignIn(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{admin.KeyTrustedNetworks: []string{"192.0.2.0/24"}})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "%s", readAll(t, res))

	login := func(from, forwardedFor string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/local/login",
			strings.NewReader(`{"email":"staff@test.local","password":"wrong-password"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = from
		if forwardedFor != "" {
			req.Header.Set("X-Forwarded-For", forwardedFor)
		}
		rec := httptest.NewRecorder()
		h.srv.ServeHTTP(rec, req)
		return rec.Code
	}

	defer h.userSvc.HoldSignInTurns()()
	require.Equal(t, http.StatusUnauthorized, login("192.0.2.1:1234", ""), "listed: the password is checked")
	require.Equal(t, http.StatusServiceUnavailable, login("192.0.2.1:1234", "192.0.2.9"), "forwards for others without being a listed proxy")
	require.Equal(t, http.StatusServiceUnavailable, login("203.0.113.9:1234", ""), "not listed")
}

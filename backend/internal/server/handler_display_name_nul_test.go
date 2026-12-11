package server_test

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// A display name holding a NUL (or bytes that are not UTF-8) is a bad request:
// Postgres cannot store it, and the write used to fault (SQLSTATE 22021) with
// an ERROR line. The signup link is not spent by the refusal.
func TestVerifyEmail_ANULInTheNameIs400AndTheLinkStillWorks(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := t.Context()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySelfSignupEnabled, true))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyOpenRegistrationEnabled, true))

	res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/signup",
		map[string]any{"email": "new@example.test", "display_name": "New"})
	res.Body.Close()
	require.Equal(t, http.StatusAccepted, res.StatusCode)
	link := h.verifyMail.latest(t)
	logs := captureSignInLog(t)

	s := &session{h: h}
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/verify-email",
		map[string]any{"token": link, "display_name": "A\x00", "password": "new-chooses-this"})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, string(body))
	require.Contains(t, string(body), `"bad_request"`)
	// The message names the field and not the layer that refused it.
	require.Contains(t, string(body), "display name must be valid UTF-8")
	require.NotContains(t, string(body), "creating user")
	require.NotContains(t, logs.String(), "level=ERROR")

	res, body = s.send(t, http.MethodPost, "/api/v1/auth/verify-email",
		map[string]any{"token": link, "display_name": "A", "password": "new-chooses-this"})
	require.Equal(t, http.StatusOK, res.StatusCode, string(body))
}

// Setup refuses a display name with a NUL before it writes anything, and a
// valid setup then succeeds on the same open install.
func TestSetup_ANULInTheNameIs400(t *testing.T) {
	for _, name := range []string{"Ad\x00min"} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newBareHarness(t)
			defer cleanup()
			logs := captureSignInLog(t)

			res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
				"email": "admin@example.com", "display_name": name, "password": "correct-horse-battery",
			})
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()
			require.Equal(t, http.StatusBadRequest, res.StatusCode, string(body))
			require.NotContains(t, logs.String(), "level=ERROR")

			res = h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
				"email": "admin@example.com", "display_name": "Admin", "password": "correct-horse-battery",
			})
			res.Body.Close()
			require.Equal(t, http.StatusCreated, res.StatusCode)
		})
	}
}

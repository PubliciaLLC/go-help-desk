package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// C-06: the category, type and item lists are served to a signed-in caller, a
// guest when the instance takes guests, and a key or client only with
// tickets:read. A key that holds no ticket scope used to read the whole
// catalogue because the group asked for no scope at all.
func TestCatalogue_NeedsTicketsReadFromAMachine(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	paths := []string{
		"/api/v1/categories",
		fmt.Sprintf("/api/v1/categories/%s/types", h.catID),
		fmt.Sprintf("/api/v1/categories/%s/types/%s/items", h.catID, uuid.New()),
	}
	other := h.keyWithScopes(t, h.staffID, "webhooks:read")
	reader := h.keyWithScopes(t, h.staffID, "tickets:read")

	for _, p := range paths {
		t.Run(p, func(t *testing.T) {
			for name, key := range map[string]string{"a key with other scopes": other} {
				res := requestWithKey(t, h, key, p)
				body := readAll(t, res)
				require.Equal(t, http.StatusForbidden, res.StatusCode, "%s: %s", name, body)
				require.Equal(t, "insufficient_scope", errCodeOf(t, body), name)
			}
			require.Equal(t, http.StatusOK, requestWithKey(t, h, reader, p).StatusCode, "tickets:read")

			// A session is not narrowed by scope.
			res := h.doSession(t, h.session(t, asReporter), http.MethodGet, p, nil)
			require.Equal(t, http.StatusOK, res.StatusCode, "a session")
			res = h.doSession(t, h.session(t, asAdmin), http.MethodGet, p, nil)
			require.Equal(t, http.StatusOK, res.StatusCode, "an administrator session")
		})
	}
}

func TestCatalogue_AnonymousFollowsTheGuestSetting(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := t.Context()
	anon := func() int {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/categories", nil)
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		return rr.Code
	}
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, true))
	require.Equal(t, http.StatusOK, anon(), "guests on: the public form needs it")
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, false))
	require.Equal(t, http.StatusUnauthorized, anon(), "guests off: not published")
}

// A signed-in session that has not finished signing in is still refused.
func TestCatalogue_HalfSignedInIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	half := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: false, PendingUntil: time.Now().Add(time.Hour),
	}))}
	res, _ := half.send(t, http.MethodGet, "/api/v1/categories", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode)
}

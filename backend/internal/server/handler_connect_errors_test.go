package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// connectError is the one place the connection service's refusals become
// answers. The routes' own tests reach most of them; ErrUserNotEligible (a
// person disabled or deleted between the session and the lock) cannot be reached
// through a session, so the mapping is held here.
func TestConnectError_MapsEveryRefusalOfTheService(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		cookieSent bool
		status     int
		code       string
	}{
		{"not found", connection.ErrRequestNotFound, true, http.StatusNotFound, "request_not_found"},
		{"another browser", connection.ErrOtherBrowser, false, http.StatusForbidden, "request_other_browser"},
		{"replaced in this browser", connection.ErrOtherBrowser, true, http.StatusForbidden, "request_replaced"},
		{"role changed", connection.ErrRoleChanged, true, http.StatusBadRequest, "role_changed"},
		{"too many", connection.ErrTooManyConnections, true, http.StatusBadRequest, "too_many_connections"},
		{"scope", fmt.Errorf("%w: more than the app asked for", connection.ErrInvalidScope), true, http.StatusBadRequest, "invalid_scope"},
		{"redirect", connection.ErrRedirectNotAllowed, true, http.StatusForbidden, "redirect_not_allowed"},
		{"person not eligible", connection.ErrUserNotEligible, true, http.StatusForbidden, "forbidden"},
		{"the approving session ended", connection.ErrSessionEnded, true, http.StatusUnauthorized, "session_ended"},
		{"a fault says nothing of its cause", errors.New("connection refused to 10.0.0.5:5432"), true, http.StatusInternalServerError, "internal_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			connectError(rr, fmt.Errorf("approving: %w", tc.err), tc.cookieSent)
			if rr.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", rr.Code, tc.status, rr.Body.String())
			}
			var got errResponse
			if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Error.Code != tc.code {
				t.Errorf("code %q, want %q", got.Error.Code, tc.code)
			}
			if strings.Contains(rr.Body.String(), "10.0.0.5") {
				t.Errorf("the cause reached the caller: %s", rr.Body.String())
			}
		})
	}
}

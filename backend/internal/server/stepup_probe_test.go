package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// The router probe knows the step-up middleware: a fresh probe session is
// admitted, a stale one is refused, and the difference is measured rather than
// read from the spec (C-02).
func TestProbeRoute_MeasuresStepUp(t *testing.T) {
	asks := walkedRoute{method: http.MethodPost, path: "/x", handler: "h", mws: []func(http.Handler) http.Handler{
		authmw.SessionAuth(probeSessionStore{}),
		authmw.RequireRole(user.RoleAdmin),
		authmw.DenyMachineCredentials,
		authmw.RequireRecentAuth(time.Now),
	}}
	plain := walkedRoute{method: http.MethodPost, path: "/y", handler: "h", mws: []func(http.Handler) http.Handler{
		authmw.SessionAuth(probeSessionStore{}),
		authmw.RequireRole(user.RoleAdmin),
		authmw.DenyMachineCredentials,
	}}
	keys := map[string]probeKey{}

	got := probeRoute(t, asks, keys)
	if !got.stepUp {
		t.Error("a route behind RequireRecentAuth was not measured as step-up")
	}
	if len(got.roles) != 1 || got.roles[0] != "admin" {
		t.Errorf("a fresh probe session is admitted like any other: roles = %v", got.roles)
	}
	if probeRoute(t, plain, keys).stepUp {
		t.Error("a route with no recency rule was measured as step-up")
	}
}

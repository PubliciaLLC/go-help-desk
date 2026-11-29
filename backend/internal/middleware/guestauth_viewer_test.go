package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// A guest token's viewer is a Guest bound to the one ticket the token names.
func TestGuestAuth_BuildsAGuestViewer(t *testing.T) {
	tid := uuid.New()
	var seen viewer.Viewer
	h := authmw.GuestAuth(alwaysResolves(tid.String()))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = authmw.GetViewer(r)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Guest abc123")
	h.ServeHTTP(httptest.NewRecorder(), req)

	require.Equal(t, viewer.Guest, seen.Kind)
	require.Equal(t, tid, seen.GuestTicketID)
	require.Equal(t, uuid.Nil, seen.UserID, "a guest is not an account")
	require.Equal(t, viewer.ViaGuest, seen.Via)
	require.False(t, seen.IsStaff())
}

// A refused token builds nothing: the handler is never reached.
func TestGuestAuth_RefusedTokenBuildsNoViewer(t *testing.T) {
	ran := false
	h := authmw.GuestAuth(func(context.Context, string) (string, error) { return "", errNope })(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Guest abc123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.False(t, ran)
	require.Equal(t, http.StatusNotFound, rec.Code)
}

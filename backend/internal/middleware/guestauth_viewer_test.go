package middleware_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// A guest token's viewer is a Guest bound to the one ticket the token names.
func TestGuestAuth_BuildsAGuestViewer(t *testing.T) {
	tid := uuid.New()
	var seen viewer.Viewer
	h := authmw.GuestAuth(alwaysResolves(tid.String()), nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	h := authmw.GuestAuth(func(context.Context, string) (string, uuid.UUID, bool, error) { return "", uuid.Nil, false, nil }, nil)(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Guest abc123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.False(t, ran)
	require.Equal(t, http.StatusNotFound, rec.Code)
}

// A ticket id that is not a UUID is refused exactly as a refused token is: the
// same 404 and the same bytes, the handler never runs, and nothing says why.
// Without it a guest viewer would carry GuestTicketID == uuid.Nil, which a zero
// ticket (a not-found path whose error somebody ignored) would match.
func TestGuestAuth_ANonUUIDTicketIsRefusedLikeABadToken(t *testing.T) {
	serve := func(resolve authmw.GuestTokenResolver) (*httptest.ResponseRecorder, bool) {
		ran := false
		h := authmw.GuestAuth(resolve, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Guest abc123")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec, ran
	}
	bad, _ := serve(func(context.Context, string) (string, uuid.UUID, bool, error) { return "", uuid.Nil, false, nil })
	badBody, _ := io.ReadAll(bad.Result().Body)

	for _, id := range []string{"the-ticket", "", "not-a-uuid", uuid.Nil.String()[:35], "5b0f3c2e-8d41-4c6a-9f27-0a1b2c3d4e5fXX"} {
		rec, ran := serve(alwaysResolves(id))
		require.False(t, ran, "id %q: the handler runs for no one", id)
		require.Equal(t, http.StatusNotFound, rec.Code, "id %q", id)
		b, _ := io.ReadAll(rec.Result().Body)
		require.Equal(t, string(badBody), string(b), "id %q: byte-identical to a refused token", id)
		require.False(t, strings.Contains(string(b), id) && id != "", "id %q is not echoed", id)
	}

	// The nil UUID is a UUID that names no ticket and would match a zero ticket:
	// refused too.
	rec, ran := serve(alwaysResolves(uuid.Nil.String()))
	require.False(t, ran)
	require.Equal(t, http.StatusNotFound, rec.Code)
}

// The guest viewer's Levels are what a guest sees of the catalogue now, read
// once per request, so the guest views that move onto the viewer keep their
// type and item levels.
func TestGuestAuth_TheViewerCarriesTheGuestLevels(t *testing.T) {
	want := catalogue.Levels{Types: true, Items: true}
	reads := 0
	levels := func(context.Context) (catalogue.Levels, error) { reads++; return want, nil }

	var seen viewer.Viewer
	h := authmw.GuestAuth(alwaysResolves(guestTicket), levels)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = authmw.GetViewer(r)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Guest abc123")
	h.ServeHTTP(httptest.NewRecorder(), req)

	require.Equal(t, want, seen.Levels)
	require.Equal(t, 1, reads, "one read of the settings per request")
	require.Equal(t, viewer.Guest, seen.Kind)
}

// A token that does not resolve costs no settings read, and a fault reading the
// settings is a 500, not a guest who sees less.
func TestGuestAuth_LevelsAreReadOnlyForAGoodTokenAndAFaultIs500(t *testing.T) {
	reads := 0
	levels := func(context.Context) (catalogue.Levels, error) {
		reads++
		return catalogue.Levels{}, errors.New("db down")
	}

	refused := authmw.GuestAuth(func(context.Context, string) (string, uuid.UUID, bool, error) { return "", uuid.Nil, false, nil }, levels)(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("must not run") }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Guest abc123")
	rec := httptest.NewRecorder()
	refused.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Zero(t, reads, "a refused token reads nothing")

	ran := false
	faulty := authmw.GuestAuth(alwaysResolves(guestTicket), levels)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
	rec = httptest.NewRecorder()
	faulty.ServeHTTP(rec, req)
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.False(t, ran, "the handler is not run with a viewer that sees less than the guest should")
	require.NotContains(t, rec.Body.String(), "db down")
}

// A CC's link builds the same Guest viewer, bound to the ticket, and names the
// copy row it reaches the ticket by. The guest's own link names none.
func TestGuestAuth_CCLinkNamesItsCopyRow(t *testing.T) {
	tid, cc := uuid.New(), uuid.New()
	cases := []struct {
		name   string
		cc     uuid.UUID
		wantCC uuid.UUID
	}{
		{"a CC's link", cc, cc},
		{"the guest's own link", uuid.Nil, uuid.Nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var seen viewer.Viewer
			resolve := func(context.Context, string) (string, uuid.UUID, bool, error) { return tid.String(), tc.cc, true, nil }
			h := authmw.GuestAuth(resolve, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen = authmw.GetViewer(r)
			}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "Guest abc123")
			h.ServeHTTP(httptest.NewRecorder(), req)

			require.Equal(t, viewer.Guest, seen.Kind)
			require.Equal(t, tid, seen.GuestTicketID, "both links reach the one ticket")
			require.Equal(t, tc.wantCC, seen.GuestCCID)
		})
	}
}

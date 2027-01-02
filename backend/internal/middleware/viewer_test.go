package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// withActor is the auth layers' part: it puts an actor on the request.
func withActor(a *Actor) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, setActor(r, a))
		})
	}
}

// A request nobody built a viewer for is Anonymous: the least a caller can be.
// A forgotten wiring fails closed, never open.
func TestGetViewer_AbsentIsAnonymous(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	v := GetViewer(r)
	require.Equal(t, viewer.Viewer{}, v)
	require.Equal(t, viewer.Anonymous, v.Kind)

	_, ok := ViewerFrom(r.Context())
	require.False(t, ok, "ViewerFrom says whether one was built; GetViewer does not")
}

func TestBuildViewer_StoresWhatTheBuilderReturns(t *testing.T) {
	uid := uuid.New()
	var gotActor *Actor
	build := func(_ context.Context, a *Actor) (viewer.Viewer, error) {
		gotActor = a
		return viewer.Viewer{Kind: viewer.Staff, UserID: a.UserID, Levels: catalogue.Levels{Types: true, Items: true}}, nil
	}

	var seen viewer.Viewer
	h := BuildViewer(build)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = GetViewer(r)
	}))
	// The actor the auth layers attached is what the builder is handed.
	inner := withActor(&Actor{UserID: uid, Role: user.RoleStaff, MFAPassed: true})(h)
	inner.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	require.NotNil(t, gotActor)
	require.Equal(t, uid, gotActor.UserID)
	require.Equal(t, viewer.Staff, seen.Kind)
	require.Equal(t, uid, seen.UserID)
}

// With no actor on the request the builder is still called, with nil: whether a
// nil actor is Anonymous or the guest form is the builder's decision, which is
// why the catalogue group installs a different one.
func TestBuildViewer_NilActorReachesTheBuilder(t *testing.T) {
	called := false
	build := func(_ context.Context, a *Actor) (viewer.Viewer, error) {
		called = true
		require.Nil(t, a)
		return viewer.Viewer{Kind: viewer.Guest}, nil
	}
	var seen viewer.Viewer
	h := BuildViewer(build)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = GetViewer(r)
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	require.True(t, called)
	require.Equal(t, viewer.Guest, seen.Kind)
}

// A viewer that could not be built is a server fault in the API's envelope, and
// the handler is not run: carrying on with the zero viewer would answer a
// request as the least-privileged caller, which looks like a permissions
// problem and hides the outage.
func TestBuildViewer_ErrorIs500InternalError(t *testing.T) {
	build := func(context.Context, *Actor) (viewer.Viewer, error) {
		return viewer.Viewer{Kind: viewer.Admin}, errors.New("settings are unreadable: secret detail")
	}
	ran := false
	h := BuildViewer(build)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	require.False(t, ran)
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "application/json")
	var body struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "internal_error", body.Error.Code)
	require.Equal(t, "an internal error occurred", body.Error.Message)
	require.NotContains(t, rec.Body.String(), "secret detail", "the cause stays in the log")
}

func TestWithViewer_RoundTrips(t *testing.T) {
	v := viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New(), Via: viewer.ViaMCP}
	ctx := WithViewer(context.Background(), v)
	got, ok := ViewerFrom(ctx)
	require.True(t, ok)
	require.Equal(t, v, got)
}

// The words a machine credential is told on a session-only route are one
// constant, which the server's capability mapping reuses.
func TestSessionRequiredMessage_IsWhatTheRouterSays(t *testing.T) {
	h := DenyMachineCredentials(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	rec := httptest.NewRecorder()
	withActor(&Actor{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: true, Machine: true})(h).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	require.Equal(t, http.StatusForbidden, rec.Code)
	var body struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "session_required", body.Error.Code)
	require.Equal(t, SessionRequiredMessage, body.Error.Message)
}

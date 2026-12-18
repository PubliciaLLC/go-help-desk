package middleware

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// viewerCtxKey carries the request's viewer.Viewer.
type viewerCtxKey struct{}

// WithViewer returns ctx carrying v. BuildViewer and GuestAuth are the request
// builders; the MCP transport copies the request's viewer onto the context its
// tools read.
func WithViewer(ctx context.Context, v viewer.Viewer) context.Context {
	return context.WithValue(ctx, viewerCtxKey{}, v)
}

// ViewerFrom reports the viewer ctx carries, and whether one was built.
func ViewerFrom(ctx context.Context) (viewer.Viewer, bool) {
	v, ok := ctx.Value(viewerCtxKey{}).(viewer.Viewer)
	return v, ok
}

// GetViewer is the caller of this request. A request nobody built a viewer for
// gets the zero value, Anonymous, which sees the least: a route that forgot its
// BuildViewer fails closed.
func GetViewer(r *http.Request) viewer.Viewer {
	v, _ := ViewerFrom(r.Context())
	return v
}

// BuildViewer builds the request's Viewer once, from the actor the auth layers
// attached (nil when there is none), and stores it for GetViewer. Install it
// after the credentials and after the group's own role and scope checks, so a
// refused request does not pay for it.
//
// The build is the server's (it reads settings and group membership); this
// package only places the result. A build that fails is a server fault, answered
// 500 in the API's envelope with the cause in the log and not in the body. The
// handler is not run with a zero viewer: that would answer an outage as if the
// caller had no permission.
func BuildViewer(build func(context.Context, *Actor) (viewer.Viewer, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			v, err := build(r.Context(), GetActor(r))
			if err != nil {
				slog.ErrorContext(r.Context(), "building the request viewer failed; refusing", "error", err)
				apierr.Write(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithViewer(r.Context(), v)))
		})
	}
}

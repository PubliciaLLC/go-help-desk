package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// guestTicketKey carries the ticket a guest token resolved to.
//
// Its own context key, deliberately not the actor key: a guest is not an
// actor. Nothing that reads GetActor can be fooled into treating a guest as a
// signed-in user, because a guest request never sets one.
type guestTicketCtxKey struct{}

// GuestTicketID returns the ticket a guest token named, and false when the
// request carries no guest authority. Handlers outside the guest router always
// get false.
func GuestTicketID(r *http.Request) (string, bool) {
	v, ok := r.Context().Value(guestTicketCtxKey{}).(string)
	return v, ok
}

// GuestTokenResolver turns a raw token into the one ticket it names, and the
// copy row it belongs to when it is a CC's own link (ccID is uuid.Nil for the
// guest's own link). found is false for every reason a token does not resolve
// (unknown, rotated away, revoked, expired, a closed ticket on a write); the
// caller cannot tell them apart. err is a fault looking the token up, and says
// nothing about whether the token is real.
type GuestTokenResolver func(ctx context.Context, raw string) (ticketID string, ccID uuid.UUID, found bool, err error)

// GuestLevels is what a guest sees of the catalogue now: the settings read once,
// for the viewer GuestAuth builds. The server provides it (it owns the settings).
type GuestLevels func(ctx context.Context) (catalogue.Levels, error)

// GuestAuth admits a request carrying a valid per-ticket guest token.
//
// The scheme is "Guest", not "Bearer": a guest token is not an OAuth token and
// must not be accepted by anything that takes one. Sending it under Bearer
// would put it in front of BearerAuth, which decodes JWTs — and a credential
// that two middlewares both feel entitled to read is a credential whose rules
// nobody owns.
//
// Every refusal is 404 with an identical body. Not 401, which would invite a
// retry, and not 403, which would confirm the token was real and only lacked
// permission. Expired, rotated away, never issued, and naming a closed ticket
// are one answer, because distinguishing them tells whoever is guessing that
// they guessed something that once existed. So is a token that resolves to an id
// that is not a ticket id (a UUID, and not the nil one): no resolver returns one,
// and a guest viewer must always carry a real ticket id for the doors to compare.
//
// A fault looking the token up is a 500 internal_error, logged, and the handler
// does not run. It does not depend on whether the token is real, so it is no
// oracle, and answering it 404 would tell a guest to ask for a new link, which
// rotates the one they hold.
//
// A guest request that passes gets a Guest viewer bound to that ticket, with the
// catalogue levels a guest has right now (levels, one read of the settings; nil
// leaves them zero, which sees the least). A fault reading them is a 500 and the
// handler does not run: it would otherwise answer an outage as a guest who may see
// less. The public guest routes with no token (POST /guest/tickets, GET
// /guest/fields) have no GuestAuth and no viewer here; see the contract.
func GuestAuth(resolve GuestTokenResolver, levels GuestLevels) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			const prefix = "Guest "
			h := r.Header.Get("Authorization")
			if !strings.HasPrefix(h, prefix) {
				guestNotFound(w)
				return
			}
			raw := strings.TrimSpace(strings.TrimPrefix(h, prefix))
			if raw == "" {
				guestNotFound(w)
				return
			}
			ticketID, ccID, found, err := resolve(r.Context(), raw)
			if err != nil {
				slog.ErrorContext(r.Context(), "looking up a guest token failed; refusing", "error", err)
				apierr.Write(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
				return
			}
			if !found {
				guestNotFound(w)
				return
			}
			tid, perr := uuid.Parse(ticketID)
			if perr != nil || tid == uuid.Nil {
				// Not logged: the id is what a guest token opens, and the answer is the
				// refused token's.
				guestNotFound(w)
				return
			}
			v := viewer.Viewer{Kind: viewer.Guest, GuestTicketID: tid, GuestCCID: ccID, Via: viewer.ViaGuest}
			if levels != nil {
				lv, err := levels(r.Context())
				if err != nil {
					slog.ErrorContext(r.Context(), "reading the guest catalogue levels failed; refusing", "error", err)
					apierr.Write(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
					return
				}
				v.Levels = lv
			}
			ctx := context.WithValue(r.Context(), guestTicketCtxKey{}, ticketID)
			ctx = WithViewer(ctx, v)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// guestNotFound is the single refusal. Byte-identical for every cause, so the
// response cannot be read as an oracle.
func guestNotFound(w http.ResponseWriter) {
	// apierr.Write ends the body with a newline, as the handlers' own 404
	// does. Without it two refusals meant to be indistinguishable would
	// differ by a byte.
	apierr.Write(w, http.StatusNotFound, "not_found", "not found")
}

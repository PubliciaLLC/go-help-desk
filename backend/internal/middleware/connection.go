package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// ConnectionToken is what an MCP connection's access token resolves to: the
// connection, what the token may do, the audience it was issued for and its
// owner as the owner is now. The lookup has already refused a token that is
// expired, of an expired connection, or of an owner who is disabled, deleted or
// a service account.
type ConnectionToken struct {
	GrantID    uuid.UUID
	UserID     uuid.UUID
	Role       user.Role // the owner's role now, not the role at consent
	Scopes     []string  // the token's
	Resource   string    // the audience the connection was approved for
	LastUsedAt *time.Time
}

// ConnectionLookupFunc resolves a raw access token. found is false for a token
// that is not live (unknown, expired, revoked, a refresh token, or an owner who
// may not act); err is a fault of the store and nothing else.
type ConnectionLookupFunc func(ctx context.Context, raw string) (tok ConnectionToken, found bool, err error)

// ConnectionMarkUsedFunc records that a connection was just used.
type ConnectionMarkUsedFunc func(ctx context.Context, grantID uuid.UUID, at time.Time) error

// connectionUsedGranularity is how stale a connection's last_used_at may get
// before a request writes it again, as for API keys.
const connectionUsedGranularity = 5 * time.Minute

type tokenRejectedKey struct{}
type effectiveKey struct{}

// ConnectionsEffectiveFrom reports the answer ConnectionAuth read to "are
// connections effective right now", and whether it read one (it does so only for
// a request that carries a connection token). A later layer that needs the same
// answer (the challenge) uses it instead of asking again.
func ConnectionsEffectiveFrom(r *http.Request) (effective, read bool) {
	v, ok := r.Context().Value(effectiveKey{}).(bool)
	return v, ok
}

// TokenRejected reports whether ConnectionAuth refused a connection token on
// this request, so the 401 that follows can say invalid_token. It is false for a
// request that carried no connection token.
func TokenRejected(r *http.Request) bool {
	v, _ := r.Context().Value(tokenRejectedKey{}).(bool)
	return v
}

// ConnectionAuth reads "Authorization: Bearer ghd_at_..." and attaches the
// person who approved the connection as a machine actor: their role now, the
// token's scopes, and the connection's id (Actor.ConnectionGrantID).
//
// It is on ProtectMCP and on nothing else. A connection token is an MCP-only
// credential: it must never authenticate a REST route, where it could act at an
// administrator's role with no scope ceiling. Nothing else needs to refuse it,
// because no other authenticator can accept it: SessionAuth steps aside for a
// Bearer header, APIKeyAuth wants "ApiKey ", and BearerAuth verifies a JWT,
// which an opaque ghd_at_ string is not. Joining this to any other chain is a
// security change, not a wiring one.
//
// effective says whether connections are on right now; it is asked once, for a
// request that carries a connection token, and its answer goes on the request
// (ConnectionsEffectiveFrom). A fault in it is a 500, like a fault in the lookup.
//
// It accepts the token only when connections are effective, the token's stored
// audience is exactly audience, and the owner's role is a real one. Every other
// case is a refusal that sets no actor, marks the request (TokenRejected) and
// passes on, so the answer is the 401 of RequireRole whatever the cause: a
// caller cannot tell an unknown token from a revoked, expired or foreign one. A
// token that is not ours (no ghd_ prefix) is left untouched for the other
// authenticators.
//
// A fault in the store, in the lookup or in reading the connections switch, is a
// 500, never a refusal: "the help desk could not check" must not read as "your
// token is bad", and must not be a way in.
//
// markUsed, when set, records the use at most every connectionUsedGranularity,
// detached from the request's cancellation; a failure is logged and the request
// goes on.
func ConnectionAuth(lookup ConnectionLookupFunc, effective func(context.Context) (bool, error), audience string, markUsed ConnectionMarkUsedFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if GetActor(r) != nil {
				next.ServeHTTP(w, r)
				return
			}
			h := r.Header.Get("Authorization")
			if !strings.HasPrefix(h, bearerScheme) {
				next.ServeHTTP(w, r)
				return
			}
			raw := h[len(bearerScheme):]
			if !strings.HasPrefix(raw, connection.AccessPrefix) && !strings.HasPrefix(raw, connection.RefreshPrefix) {
				next.ServeHTTP(w, r)
				return
			}
			on, err := effective(r.Context())
			if err != nil {
				slog.ErrorContext(r.Context(), "reading whether connections are on failed", "error", err)
				apierr.Write(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), effectiveKey{}, on))
			refuse := func() {
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tokenRejectedKey{}, true)))
			}
			if lookup == nil || audience == "" || !on {
				refuse()
				return
			}
			tok, found, err := lookup(r.Context(), raw)
			if err != nil {
				slog.ErrorContext(r.Context(), "looking up a connection token failed", "error", err)
				apierr.Write(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
				return
			}
			if !found || tok.Resource != audience || !tok.Role.Valid() ||
				tok.UserID == uuid.Nil || tok.GrantID == uuid.Nil {
				refuse()
				return
			}
			if now := time.Now(); markUsed != nil &&
				(tok.LastUsedAt == nil || now.Sub(*tok.LastUsedAt) >= connectionUsedGranularity) {
				if err := markUsed(context.WithoutCancel(r.Context()), tok.GrantID, now); err != nil {
					slog.WarnContext(r.Context(), "recording connection use failed", "connection", tok.GrantID, "error", err)
				}
			}
			next.ServeHTTP(w, setActor(r, &Actor{
				UserID:            tok.UserID,
				Role:              tok.Role,
				MFAPassed:         true,
				Scopes:            tok.Scopes,
				Machine:           true,
				ConnectionGrantID: tok.GrantID,
			}))
		})
	}
}

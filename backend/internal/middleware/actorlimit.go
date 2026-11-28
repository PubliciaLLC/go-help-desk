package middleware

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"

	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// ActorLimit counts every write by a fully signed-in caller against one budget
// per account, key "user:<id>": a session, any of the account's API keys and
// any OAuth connection acting as it spend the same budget, and so do REST and
// MCP. Twenty-five keys are not twenty-five budgets.
//
// Not counted: GET, HEAD and OPTIONS; a request with no actor (the credential
// refusals belong to the layers that make them); and an actor that is not yet
// fully signed in, a session that has passed the password and owes a second
// factor or a password change. The last is the point of putting this after the
// authentication layers: someone holding only a person's password must not be
// able to spend that person's budget and lock them out of their own writes.
//
// A limiter with a limit of zero allows everything and touches no store, which
// is how ACTOR_RATE_LIMIT_PER_MINUTE=0 turns this off. A count that cannot be
// taken refuses with 500, as every limiter here does.
func ActorLimit(l *ratelimit.Limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a := GetActor(r)
			if a == nil || !a.MFAPassed || a.MustChangePassword || isRead(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			t, err := l.Take(r.Context(), "user:"+a.UserID.String())
			if err != nil {
				slog.ErrorContext(r.Context(), "per-account rate limit could not be checked; refusing", "error", err)
				apierr.Write(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
				return
			}
			if !t.Allowed {
				// Whole seconds, rounded up and never 0, which a client reads as
				// "retry now". The same figure the other limits send.
				w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(t.RetryAfter.Seconds())))))
				apierr.Write(w, http.StatusTooManyRequests, "rate_limited", "too many attempts; please wait and try again")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isRead(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

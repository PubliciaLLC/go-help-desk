package middleware

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"

	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// ActorLimit counts every write by a fully signed-in caller against one of two
// budgets per account: "user:<id>:session" for a browser session and
// "user:<id>:machine" for every machine credential together (all the account's
// API keys and OAuth connections, REST and MCP alike). Twenty-five keys are not
// twenty-five budgets. The split is so that a leaked key, which can burn the
// machine budget as fast as it likes, cannot also stop the person from
// revoking it or signing out: those are session requests, and they draw on a
// budget no key can touch.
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
			t, err := l.Take(r.Context(), actorBucket(a))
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

// actorBucket is the budget a request is counted against: the account and the
// kind of credential that authenticated it.
func actorBucket(a *Actor) string {
	if a.Machine {
		return "user:" + a.UserID.String() + ":machine"
	}
	return "user:" + a.UserID.String() + ":session"
}

func isRead(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

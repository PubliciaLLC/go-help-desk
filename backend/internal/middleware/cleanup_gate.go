package middleware

import (
	"net/http"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
)

// CleanupRequiredMessage is the words of an mfa_cleanup_required refusal.
const CleanupRequiredMessage = "The account's second step has changed, and this session has not proved it. Verify with a factor the account has now, or end this session."

// CleanupOnlyGate refuses a restricted session (Actor.CleanupOnly) every route
// whose "METHOD path" is not in allow, with 403 mfa_cleanup_required. Any other
// request passes unchanged, including one with no actor and a machine
// credential, which never carries the flag.
//
// Each entry is "METHOD path": an exact path, or, for a prefix, "METHOD prefix/*"
// (which admits the prefix and anything below it, and nothing else). The path
// compared is the one chi routes on, so a request cannot name one path to the
// gate and reach another route.
//
// It is mounted after the authenticators, so the actor is set, and before the
// role and MFA checks: a restricted session is refused here, not at RequireMFA,
// which it would pass (it proved its password).
func CleanupOnlyGate(allow []string) func(http.Handler) http.Handler {
	exact := map[string]bool{}
	var prefixes []string
	for _, e := range allow {
		method, path, ok := strings.Cut(e, " ")
		if !ok {
			continue
		}
		if p, isPrefix := strings.CutSuffix(path, "/*"); isPrefix {
			prefixes = append(prefixes, method+" "+p+"/")
			continue
		}
		exact[method+" "+path] = true
	}
	permitted := func(r *http.Request) bool {
		key := r.Method + " " + routingPath(r)
		if exact[key] {
			return true
		}
		for _, p := range prefixes {
			if strings.HasPrefix(key, p) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a := GetActor(r)
			if a == nil || !a.CleanupOnly || permitted(r) {
				next.ServeHTTP(w, r)
				return
			}
			apierr.Write(w, http.StatusForbidden, "mfa_cleanup_required", CleanupRequiredMessage)
		})
	}
}

// routingPath is the path chi routes on: RawPath when the request has one (an
// encoded %2F stays one segment), else Path.
func routingPath(r *http.Request) string {
	if r.URL.RawPath != "" {
		return r.URL.RawPath
	}
	return r.URL.Path
}

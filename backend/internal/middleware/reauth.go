package middleware

import (
	"net/http"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// RecentAuth reports whether the actor's session proved who it is within
// auth.RecentAuthWindow of now (C-02).
//
// A machine credential never has: a key or OAuth client is not the person, and
// has no proof to be recent. A session saved before ProvedAt existed has a zero
// value and fails closed.
//
// A ProvedAt ahead of now (a server clock stepped back, or a replica running
// fast) counts as now, never as more: it cannot stretch the window. More than
// auth.ProofClockSkew ahead is not a proof at all.
func RecentAuth(a *Actor, now time.Time) bool {
	if a == nil || a.Machine || a.ProvedAt.IsZero() {
		return false
	}
	age := now.Sub(a.ProvedAt)
	if age < -auth.ProofClockSkew {
		return false
	}
	return age <= auth.RecentAuthWindow
}

// RecentAuthOrRefuse is the step-up rule for a handler that asks only for some
// bodies (a role change but not a rename). It answers the refusal itself and
// returns false, so the caller just returns; it is the same function
// RequireRecentAuth runs, never a copy of it.
//
//	nil actor        401 unauthorized
//	machine          403 session_required (a route wrongly opened to keys fails closed)
//	stale or never   403 reauth_required
func RecentAuthOrRefuse(w http.ResponseWriter, r *http.Request, now func() time.Time) bool {
	a := GetActor(r)
	switch {
	case a == nil:
		apierr.Write(w, http.StatusUnauthorized, "unauthorized", "authentication required")
	case a.Machine:
		writeSessionRequired(w)
	case !RecentAuth(a, now()):
		apierr.Write(w, http.StatusForbidden, "reauth_required", "Confirm it's you to continue.")
	default:
		return true
	}
	return false
}

// RequireRecentAuth refuses a session whose proof of identity is older than
// auth.RecentAuthWindow. It implies DenyMachineCredentials.
//
// It reads only the actor, so it works on a half-signed-in session too: the
// enrolment routes sit outside RequireMFA, and someone compelled to enrol at
// sign-in has just proved their password, which set ProvedAt.
//
// Routes pass time.Now; a test passes a clock it controls.
func RequireRecentAuth(now func() time.Time) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if RecentAuthOrRefuse(w, r, now) {
				next.ServeHTTP(w, r)
			}
		})
	}
}

// ProofHeader marks a reauth_required that only a local proof answers.
const ProofHeader = "X-Reauth-Proof"

// LocalProofOrRefuse is for an action that asks every time: the session must
// have proved who it is with a password, a passkey or an authenticator code,
// here, in the last auth.LocalProofWindow. An identity provider's word is not
// enough, for an action on the identity providers' links. It implies
// RecentAuthOrRefuse (so a machine credential is refused) and answers as it
// does, so the page asks and sends the request again. A handler that asks only
// for some bodies calls it; a route that always asks takes RequireLocalProof.
func LocalProofOrRefuse(w http.ResponseWriter, r *http.Request, now func() time.Time) bool {
	if !RecentAuthOrRefuse(w, r, now) {
		return false
	}
	if a := GetActor(r); a.ProvedBySSO || now().Sub(a.ProvedAt) > auth.LocalProofWindow {
		// Tells the page not to offer single sign-on, which would be refused again.
		w.Header().Set(ProofHeader, "local")
		apierr.Write(w, http.StatusForbidden, "reauth_required", "Confirm with your password, a passkey or your authenticator app to continue.")
		return false
	}
	return true
}

// RequireLocalProof is LocalProofOrRefuse for a whole route.
func RequireLocalProof(now func() time.Time) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if LocalProofOrRefuse(w, r, now) {
				next.ServeHTTP(w, r)
			}
		})
	}
}

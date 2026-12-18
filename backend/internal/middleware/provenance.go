package middleware

import (
	"net/http"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// Provenance stamps the request's context with where its writes come from, for
// the audit trail: the door, and the credential that opened it. A machine
// credential is "api" and names the key or the OAuth client; a session is
// "web" and names no credential; so is a request nobody signed in for.
//
// It reads only the actor an earlier layer attached and touches no database, so
// install it after the credential layers (and ActorLimit) and it costs nothing.
// The MCP transport and the guest router set their own door afterwards: the
// innermost stamp wins.
func Provenance() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(audit.WithProvenance(r.Context(), provenanceOf(GetActor(r)))))
		})
	}
}

// WithProvenanceVia fixes the door for a whole group of routes, with no
// credential: the guest router, whose callers hold a ticket token and nothing
// else.
func WithProvenanceVia(via string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(audit.WithProvenance(r.Context(), audit.Provenance{Via: via})))
		})
	}
}

func provenanceOf(a *Actor) audit.Provenance {
	if a == nil || !a.Machine {
		return audit.Provenance{Via: audit.ViaWeb}
	}
	p := audit.Provenance{Via: audit.ViaAPI}
	// A machine's credential is the one CredentialOf names; the audit column
	// holds the same spelling.
	if kind, id := CredentialOf(a); kind != viewer.CredentialNone && kind != viewer.CredentialSession {
		p.CredentialKind, p.CredentialID = string(kind), id
	}
	return p
}

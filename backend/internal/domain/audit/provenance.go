package audit

import (
	"context"
	"slices"

	"github.com/google/uuid"
)

// The doors an entry can have come through (audit_log.via). A closed set: the
// column's CHECK admits these and nothing else.
const (
	ViaWeb    = "web"    // a person's session
	ViaAPI    = "api"    // an API key or an OAuth client
	ViaMCP    = "mcp"    // the MCP surface, whatever credential opened it
	ViaGuest  = "guest"  // a guest, by a per-ticket token or the public form
	ViaSystem = "system" // the server's own scheduled work
	ViaCLI    = "cli"    // a command run on the server
)

// The credential kinds an entry can name (audit_log.credential_kind). A session
// is not one: a session's entries carry no credential.
const (
	CredentialAPIKey      = "api_key"
	CredentialOAuthClient = "oauth_client"
	CredentialOAuthToken  = "oauth_token" // an MCP connection's token
)

// Vias is the closed set of doors, as audit_log_via_check lists them. A test
// holds it equal to migration 000075.
func Vias() []string {
	return []string{ViaWeb, ViaAPI, ViaMCP, ViaGuest, ViaSystem, ViaCLI}
}

// ValidVia reports whether s names a door: the one test for a value that came
// from outside (a filter, a caller's override) before it is stored or searched.
func ValidVia(s string) bool { return slices.Contains(Vias(), s) }

// CredentialKinds is the closed set of credential kinds, as
// audit_log_credential_kind_check lists them.
func CredentialKinds() []string {
	return []string{CredentialAPIKey, CredentialOAuthClient, CredentialOAuthToken}
}

// ValidCredentialKind reports whether s is a kind an entry can name.
func ValidCredentialKind(s string) bool { return slices.Contains(CredentialKinds(), s) }

// Provenance is where a write came from: the door, and the credential that
// opened it. CredentialKind is "" and CredentialID the zero UUID when there is
// none (a session, a guest, the scheduler).
type Provenance struct {
	Via            string
	CredentialKind string
	CredentialID   uuid.UUID
}

type provenanceKey struct{}

// WithProvenance returns ctx carrying p. It is set explicitly at every root (a
// request, a scheduled job, a command) and filled in by the store, never
// guessed: a write whose context carries none is stored as NULL, because
// "system" would be a claim nobody made. context.WithoutCancel keeps values, so
// a write detached from its request keeps its provenance.
func WithProvenance(ctx context.Context, p Provenance) context.Context {
	return context.WithValue(ctx, provenanceKey{}, p)
}

// ProvenanceFrom reports the provenance ctx carries, and whether it carries any.
func ProvenanceFrom(ctx context.Context) (Provenance, bool) {
	p, ok := ctx.Value(provenanceKey{}).(Provenance)
	return p, ok
}

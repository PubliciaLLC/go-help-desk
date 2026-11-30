package audit

import (
	"context"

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

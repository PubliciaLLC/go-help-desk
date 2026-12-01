package middleware

import (
	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// CredentialOf is what the actor proved who it is with: an API key, an OAuth
// client or an MCP connection by its row id, a session, or (a machine the code cannot name, or no
// actor at all) none. It is the one place an actor is mapped to a credential:
// the request viewer (server.buildViewer) and the audit provenance (Provenance)
// both read it, so a new kind of credential is a case here.
func CredentialOf(a *Actor) (viewer.CredentialKind, uuid.UUID) {
	switch {
	case a == nil:
		return viewer.CredentialNone, uuid.Nil
	case a.ConnectionGrantID != uuid.Nil:
		return viewer.CredentialOAuthToken, a.ConnectionGrantID
	case a.APIKeyID != uuid.Nil:
		return viewer.CredentialAPIKey, a.APIKeyID
	case a.OAuthClientRowID != uuid.Nil:
		return viewer.CredentialOAuthClient, a.OAuthClientRowID
	case !a.Machine:
		return viewer.CredentialSession, uuid.Nil
	}
	return viewer.CredentialNone, uuid.Nil
}

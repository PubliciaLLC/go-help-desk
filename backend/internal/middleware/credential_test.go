package middleware

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// CredentialOf is the one place an actor is mapped to the credential it
// presented. The request viewer and the audit provenance both read it, so a new
// credential (an MCP connection's token) is one case here and both follow.
func TestCredentialOf(t *testing.T) {
	key, client, grant := uuid.New(), uuid.New(), uuid.New()
	cases := []struct {
		name     string
		actor    *Actor
		wantKind viewer.CredentialKind
		wantID   uuid.UUID
	}{
		{"nobody", nil, viewer.CredentialNone, uuid.Nil},
		{"a session", &Actor{UserID: uuid.New(), Role: user.RoleStaff}, viewer.CredentialSession, uuid.Nil},
		{"an API key", &Actor{Machine: true, APIKeyID: key}, viewer.CredentialAPIKey, key},
		{"an OAuth client, by its row", &Actor{Machine: true, ClientID: "public", OAuthClientRowID: client}, viewer.CredentialOAuthClient, client},
		{"a machine nobody can name", &Actor{Machine: true}, viewer.CredentialNone, uuid.Nil},
		{"an MCP connection token, by its connection", &Actor{UserID: uuid.New(), Machine: true, ConnectionGrantID: grant}, viewer.CredentialOAuthToken, grant},
		{"a connection id wins over a stray key id", &Actor{Machine: true, ConnectionGrantID: grant, APIKeyID: key}, viewer.CredentialOAuthToken, grant},
		{"a key id wins over a stray client row", &Actor{Machine: true, APIKeyID: key, OAuthClientRowID: client}, viewer.CredentialAPIKey, key},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kind, id := CredentialOf(tc.actor)
			require.Equal(t, tc.wantKind, kind)
			require.Equal(t, tc.wantID, id)
		})
	}
}

// Provenance is CredentialOf: for every actor the audit entry names the same
// credential the viewer does, except that a session is a door with no credential.
func TestProvenance_NamesTheCredentialTheViewerDoes(t *testing.T) {
	key, client, grant := uuid.New(), uuid.New(), uuid.New()
	for _, a := range []*Actor{
		nil,
		{UserID: uuid.New(), Role: user.RoleAdmin},
		{Machine: true, APIKeyID: key},
		{Machine: true, OAuthClientRowID: client},
		{Machine: true, ConnectionGrantID: grant},
		{Machine: true},
	} {
		kind, id := CredentialOf(a)
		p := provenanceOf(a)
		if kind == viewer.CredentialSession || kind == viewer.CredentialNone {
			require.Empty(t, p.CredentialKind)
			require.Equal(t, uuid.Nil, p.CredentialID)
			continue
		}
		require.Equal(t, string(kind), p.CredentialKind)
		require.Equal(t, id, p.CredentialID)
	}
	// The string forms are the audit column's and the viewer's, by one spelling.
	require.Equal(t, audit.CredentialAPIKey, string(viewer.CredentialAPIKey))
	require.Equal(t, audit.CredentialOAuthClient, string(viewer.CredentialOAuthClient))
}

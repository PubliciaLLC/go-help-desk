package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// run sends one request through mw with the actor an earlier layer would have
// attached, and returns the provenance the handler's context carries.
func provenanceSeen(t *testing.T, mw func(http.Handler) http.Handler, a *Actor) (audit.Provenance, bool) {
	t.Helper()
	var got audit.Provenance
	var ok bool
	h := mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, ok = audit.ProvenanceFrom(r.Context())
	}))
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	if a != nil {
		req = setActor(req, a)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got, ok
}

func TestProvenance_ByCredential(t *testing.T) {
	key, client := uuid.New(), uuid.New()
	cases := []struct {
		name  string
		actor *Actor
		want  audit.Provenance
	}{
		{"an API key", &Actor{UserID: uuid.New(), Role: user.RoleStaff, Machine: true, APIKeyID: key},
			audit.Provenance{Via: audit.ViaAPI, CredentialKind: audit.CredentialAPIKey, CredentialID: key}},
		{"an OAuth client, by its row and not its public id", &Actor{UserID: uuid.New(), Role: user.RoleStaff, Machine: true, ClientID: "public-id", OAuthClientRowID: client},
			audit.Provenance{Via: audit.ViaAPI, CredentialKind: audit.CredentialOAuthClient, CredentialID: client}},
		{"a session has a door and no credential", &Actor{UserID: uuid.New(), Role: user.RoleAdmin},
			audit.Provenance{Via: audit.ViaWeb}},
		{"nobody signed in is the web", nil, audit.Provenance{Via: audit.ViaWeb}},
		{"a machine with no known credential is still the API", &Actor{UserID: uuid.New(), Role: user.RoleStaff, Machine: true},
			audit.Provenance{Via: audit.ViaAPI}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := provenanceSeen(t, Provenance(), tc.actor)
			require.True(t, ok)
			require.Equal(t, tc.want, got)
		})
	}
}

// The guest router fixes the door, whatever an outer layer decided.
func TestWithProvenanceVia_FixesTheDoor(t *testing.T) {
	var got audit.Provenance
	h := Provenance()(WithProvenanceVia(audit.ViaGuest)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = audit.ProvenanceFrom(r.Context())
	})))
	req := setActor(httptest.NewRequest(http.MethodPost, "/", nil), &Actor{UserID: uuid.New(), Machine: true, APIKeyID: uuid.New()})
	h.ServeHTTP(httptest.NewRecorder(), req)
	require.Equal(t, audit.Provenance{Via: audit.ViaGuest}, got, "a guest route has no credential, even if a header names one")
}

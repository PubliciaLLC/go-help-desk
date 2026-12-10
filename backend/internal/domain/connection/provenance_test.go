package connection

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

type provenance struct {
	via, kind string
	id        *uuid.UUID
	actor     *uuid.UUID
}

func entryProvenance(e audit.Entry) provenance {
	return provenance{via: e.Via, kind: e.CredentialKind, id: e.CredentialID, actor: e.ActorID}
}

// The three entries written on the root mux (an app revoking its connection, a
// replayed code, a reused refresh token) have no session and no actor, so
// nothing in the request context says where they came from: each names its own
// provenance. They are written by the app, not by MCP: the door is the API, the
// credential is the connection's oauth_token, and the id is the connection.
func TestAuditProvenance_RootMuxEntriesAreExplicit(t *testing.T) {
	grantID := uuid.New()
	g := Grant{ID: grantID, UserID: uuid.New(), Client: Client{ID: uuid.New()}, Scopes: []string{"tickets:read"}}
	at := time.Now()

	for name, e := range map[string]provenance{
		"client revoked": entryProvenance(clientRevokedEntry(at, g)),
		"refresh reused": entryProvenance(refreshReusedEntry(at, g)),
		"code replayed":  entryProvenance(codeReplayedEntry(at, g)),
	} {
		t.Run(name, func(t *testing.T) {
			if e.via != "api" || e.kind != "oauth_token" || e.id == nil || *e.id != grantID || e.actor != nil {
				t.Errorf("via=%q kind=%q id=%v actor=%v", e.via, e.kind, e.id, e.actor)
			}
		})
	}

	// The entries a person's action writes carry none of their own: the request
	// they were made in says where they came from (the web), and an entry that
	// named the API here would be a lie.
	actor := uuid.New()
	for name, e := range map[string]provenance{
		"revoked by a person":      entryProvenance(revokedEntry(at, actor, grantID, map[string]any{}, ReasonOwner)),
		"all of a person's gone":   entryProvenance(UserRevokedEntry(at, &actor, uuid.New(), 2, ReasonOwner)),
		"every connection is gone": entryProvenance(allRevokedEntry(at, actor, 2)),
	} {
		t.Run(name, func(t *testing.T) {
			if e.via != "" || e.kind != "" || e.id != nil {
				t.Errorf("via=%q kind=%q id=%v: a person's action leaves provenance to the request", e.via, e.kind, e.id)
			}
		})
	}
}

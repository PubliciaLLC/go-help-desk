package connection

import (
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// Entity types and actions of the connection audit entries (DESIGN, Audit).
// None of them carries a token, code, verifier, handle or hash: the keys are
// ids, a name, a host, a kind, scopes and a reason, all on audit.Redact's
// allow-list.
const (
	EntityGrant       = "oauth_grant"
	EntityConnections = "oauth_connections"
	EntityUser        = "user"

	ActionApproved    = "connection_approved"
	ActionRevoked     = "connection_revoked"
	ActionUserRevoked = "connections_revoked"
	ActionAllRevoked  = "all_connections_revoked"

	// Reasons on a revocation.
	ReasonOwner          = "owner"
	ReasonOwnerSignOut   = "owner_sign_out"  // the person signed out everywhere
	ReasonPasskeySuspect = "passkey_suspect" // a key's counter did not advance: it may have been copied
	// Deprecated: no production caller since the S1 change, which ends no
	// connection when a first factor is added. Kept so that older entries still
	// read back with their reason. Remove in a separate commit.
	ReasonFactorEnrolled = "factor_enrolled" // pre-S1 entries only
	ReasonAdmin          = "admin"
	ReasonAdminApp       = "admin_app"
	ReasonClient         = "client"
	ReasonRefreshReused  = "refresh_reused"
	ReasonCodeReplayed   = "code_replayed"
	ReasonReplaced       = "replaced"
)

// grantState is what a connection's entries say about it.
func grantState(c Client, red Redirect, scopes []string, owner uuid.UUID) map[string]any {
	m := map[string]any{
		"redirect_host": red.Host,
		"redirect_kind": string(red.Kind),
		"scopes":        scopeText(scopes),
		"owner_user_id": owner.String(),
	}
	if c.Name != nil {
		m["client_name"] = *c.Name
	}
	return m
}

// stateOf is grantState for a stored connection: the redirect is the one it
// was approved for.
func stateOf(g Grant) map[string]any {
	return grantState(g.Client, g.Redirect(), g.Scopes, g.UserID)
}

func approvedEntry(at time.Time, actor, grantID uuid.UUID, state map[string]any) audit.Entry {
	return audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: EntityGrant, EntityID: grantID,
		Action: ActionApproved, After: state, CreatedAt: at,
	}
}

// revokedEntry is a revocation by a person: the owner, an administrator, or the
// owner replacing an older connection of the same app. The entry is the
// connection as it was, in Before, and the reason beside it.
func revokedEntry(at time.Time, actor, grantID uuid.UUID, state map[string]any, reason string) audit.Entry {
	state["connection_reason"] = reason
	return audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: EntityGrant, EntityID: grantID,
		Action: ActionRevoked, Before: state, CreatedAt: at,
	}
}

// The three entries below have no actor: the root mux has no session, and the
// caller is the app (revoke) or nobody (reuse, replay). The request's context
// carries no provenance either, so each names its own: the API door, the
// connection's credential (kind oauth_token, id the connection). They are
// separate literals so that one helper cannot give a person's action the same.

// clientRevokedEntry: the app revoked its own connection at /oauth/revoke.
func clientRevokedEntry(at time.Time, g Grant) audit.Entry {
	state := stateOf(g)
	state["connection_reason"] = ReasonClient
	return audit.Entry{
		ID: uuid.New(), EntityType: EntityGrant, EntityID: g.ID,
		Action: ActionRevoked, Before: state, CreatedAt: at,
		Via: audit.ViaAPI, CredentialKind: audit.CredentialOAuthToken, CredentialID: &g.ID,
	}
}

// refreshReusedEntry: a refresh token was presented again after its grace.
func refreshReusedEntry(at time.Time, g Grant) audit.Entry {
	state := stateOf(g)
	state["connection_reason"] = ReasonRefreshReused
	return audit.Entry{
		ID: uuid.New(), EntityType: EntityGrant, EntityID: g.ID,
		Action: ActionRevoked, Before: state, CreatedAt: at,
		Via: audit.ViaAPI, CredentialKind: audit.CredentialOAuthToken, CredentialID: &g.ID,
	}
}

// codeReplayedEntry: an authorization code was presented a second time.
func codeReplayedEntry(at time.Time, g Grant) audit.Entry {
	state := stateOf(g)
	state["connection_reason"] = ReasonCodeReplayed
	return audit.Entry{
		ID: uuid.New(), EntityType: EntityGrant, EntityID: g.ID,
		Action: ActionRevoked, Before: state, CreatedAt: at,
		Via: audit.ViaAPI, CredentialKind: audit.CredentialOAuthToken, CredentialID: &g.ID,
	}
}

// UserRevokedEntry: all of one person's connections went at once (Disconnect
// all on the Account page, or an administrator's on a person's page, with the
// person's sessions, or with a change to the account). actor is nil when the
// server decided it alone. The one builder of this entry: the account changes
// in userstore write it too.
func UserRevokedEntry(at time.Time, actor *uuid.UUID, owner uuid.UUID, n int64, reason string) audit.Entry {
	return audit.Entry{
		ID: uuid.New(), ActorID: actor, EntityType: EntityUser, EntityID: owner,
		Action: ActionUserRevoked, After: map[string]any{"connections_revoked": n, "connection_reason": reason},
		CreatedAt: at,
	}
}

// allRevokedEntry: every connection of every person went.
func allRevokedEntry(at time.Time, actor uuid.UUID, n int64) audit.Entry {
	return audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: EntityConnections, EntityID: uuid.Nil,
		Action: ActionAllRevoked, After: map[string]any{"connections_revoked": n},
		CreatedAt: at,
	}
}

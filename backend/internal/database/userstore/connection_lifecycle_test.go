package userstore_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/passwordresetstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/webauthnstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// MCP connections: what a person approved to an AI assistant was "exactly
// your access", so the changes that alter that access, or how the account
// proves itself, end every connection of the account in the SAME statement
// as the change, and every session it holds with them. The statements are role
// change, disable, delete, the administrator's password reset and MFA reset
// (ClearFactors), the console's unlock, the owner's own
// password change (connections when they ask for it), the emailed-link reset,
// and an administrator removing a passkey.
//
// These run the real statements over a rolled-back transaction. Rows are
// written with SQL of the tests' own: the connection domain's Service is not
// needed to know which rows a statement removes.

// hex64 is a 64-character lower-case hex string made from s, which is what the
// tables' hash CHECKs want.
func hex64(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// execer is what both a rolled-back transaction and a committed pool can run.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// seeded is a connection with its secrets, so a test can spend them.
type seeded struct {
	grant              uuid.UUID
	clientID           string // the app's public client id
	access, refresh    string
	code               string // an approved authorization request's code, unspent
	verifier, redirect string
}

// seedApp registers one public client, shared by the connections a test makes.
func seedApp(t *testing.T, ctx context.Context, ex execer) (row uuid.UUID, clientID string) {
	t.Helper()
	row = uuid.New()
	clientID = "ghd_pc_" + hex.EncodeToString(row[:])
	_, err := ex.ExecContext(ctx, `INSERT INTO oauth_public_clients (id, client_id, metadata_hash, client_name, redirect_uris)
		VALUES ($1, $2, $3, 'Test app', ARRAY['https://app.example/cb'])`, row, clientID, hex64("meta-"+row.String()))
	require.NoError(t, err)
	return row, clientID
}

// seedConnection is a connection of owner's with an access token, a refresh
// token, and an approved authorization request that has not been redeemed yet
// (the pending code the statements also delete).
func seedConnection(t *testing.T, ctx context.Context, ex execer, owner, app uuid.UUID, clientID string) seeded {
	t.Helper()
	c := seeded{grant: uuid.New(), clientID: clientID, verifier: strings.Repeat("v", 43), redirect: "https://app.example/cb"}
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := ex.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO oauth_grants (id, user_id, client_id, scopes, resource, redirect_uri, expires_at)
		VALUES ($1, $2, $3, ARRAY['tickets:read'], 'https://help.example/mcp', 'https://app.example/cb', now() + interval '90 days')`, c.grant, owner, app)
	for _, kind := range []string{connection.AccessPrefix, connection.RefreshPrefix} {
		raw, hash, err := connection.NewSecret(kind)
		require.NoError(t, err)
		tokenKind := "access"
		if kind == connection.RefreshPrefix {
			tokenKind, c.refresh = "refresh", raw
		} else {
			c.access = raw
		}
		exec(`INSERT INTO oauth_tokens (token_hash, grant_id, kind, scopes, expires_at)
			VALUES ($1, $2, $3, ARRAY['tickets:read'], now() + interval '1 hour')`, hash, c.grant, tokenKind)
	}
	c.code = uuid.NewString()
	challenge := sha256.Sum256([]byte(c.verifier))
	exec(`INSERT INTO oauth_authorization_requests
			(handle_hash, binding_hash, origin_key, client_id, redirect_uri, redirect_sent, code_challenge, scopes, resource,
			 expires_at, user_id, grant_id, code_hash, code_expires_at)
		VALUES ($1, $2, '', $3, $4, true, $5, ARRAY['tickets:read'], 'https://help.example/mcp',
			now() + interval '10 minutes', $6, $7, $8, now() + interval '60 seconds')`,
		hex64("handle"+c.grant.String()), hex64("binding"+c.grant.String()), app, c.redirect,
		base64.RawURLEncoding.EncodeToString(challenge[:]), owner, c.grant, connection.HashSecret(c.code))
	return c
}

// seedPasskey gives the account one passkey and returns its id.
func seedPasskey(t *testing.T, q *dbgen.Queries, owner uuid.UUID) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	st := webauthnstore.New(q)
	require.NoError(t, st.Create(ctx, webauthn.Credential{
		UserID: owner, CredentialID: []byte("key-" + uuid.NewString()), PublicKey: []byte("pk"), Transports: []string{"usb"}, Name: "Key",
	}))
	creds, err := st.ListByUser(ctx, owner)
	require.NoError(t, err)
	require.NotEmpty(t, creds)
	return creds[len(creds)-1].ID
}

// redeemLink issues the account a "forgot password" link and spends it, through
// the store the server uses, on the fixture's transaction.
func (f *keyFixture) redeemLink(id uuid.UUID) (uuid.UUID, error) {
	_, hash, err := auth.GenerateToken()
	require.NoError(f.t, err)
	// A link only works for an account that has a password to replace.
	var email string
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `UPDATE users SET password_hash = '$2a$04$seededpasswordhashseededpasswordhashseededpasswordha' WHERE id = $1 RETURNING email`, id).Scan(&email))
	st := passwordresetstore.New(dbgen.New(f.tx))
	require.NoError(f.t, st.Issue(f.ctx, id, hash, email, time.Hour))
	spent, err := st.Redeem(f.ctx, hash, "$2a$04$redeemedpasswordhashredeemedpasswordhashredeemedpas")
	return spent.UserID, err
}

func (f *keyFixture) app() (uuid.UUID, string) {
	f.t.Helper()
	return seedApp(f.t, f.ctx, f.tx)
}

func (f *keyFixture) connection(owner user.User, app uuid.UUID, clientID string) seeded {
	f.t.Helper()
	return seedConnection(f.t, f.ctx, f.tx, owner.ID, app, clientID)
}

func (f *keyFixture) sessionsOf(owner user.User) (n int) {
	f.t.Helper()
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `SELECT count(*) FROM sessions WHERE user_id = $1`, owner.ID).Scan(&n))
	return n
}

// held is what the account still has: connections, tokens and approved requests.
type held struct{ grants, tokens, requests int }

func (f *keyFixture) heldBy(owner user.User) held {
	f.t.Helper()
	var h held
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `SELECT
		(SELECT count(*) FROM oauth_grants WHERE user_id = $1),
		(SELECT count(*) FROM oauth_tokens t JOIN oauth_grants g ON g.id = t.grant_id WHERE g.user_id = $1),
		(SELECT count(*) FROM oauth_authorization_requests WHERE user_id = $1)`, owner.ID).Scan(&h.grants, &h.tokens, &h.requests))
	return h
}

// connectionEntries is the connections_revoked audit entries on the account:
// connections_revoked and connection_reason of each, and whether it names an actor.
func (f *keyFixture) connectionEntries(owner user.User) []map[string]any {
	f.t.Helper()
	rows, err := f.tx.QueryContext(f.ctx, `SELECT actor_id, after FROM audit_log
		WHERE entity_type = 'user' AND entity_id = $1 AND action = 'connections_revoked' ORDER BY created_at`, owner.ID)
	require.NoError(f.t, err)
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var actor uuid.NullUUID
		var raw []byte
		require.NoError(f.t, rows.Scan(&actor, &raw))
		var after map[string]any
		require.NoError(f.t, json.Unmarshal(raw, &after))
		after["actor"] = actor.Valid
		out = append(out, after)
	}
	require.NoError(f.t, rows.Err())
	return out
}

var (
	two  = held{grants: 2, tokens: 4, requests: 2}
	none = held{}
)

// Each of the changes deletes every connection of the account, its
// tokens and its unredeemed approvals, and nobody else's, and says so in the
// audit log with the reason.
func TestLifecycle_DeletesConnectionsAndPendingCodes(t *testing.T) {
	cases := []struct {
		name   string
		reason string
		actor  bool // whether the entry names the administrator who asked
		do     func(f *keyFixture, target user.User) error
	}{
		{"role change", "role_change", true, func(f *keyFixture, u user.User) error {
			return f.svc.SetRole(f.ctx, u.ID, user.RoleUser, &f.admin.ID)
		}},
		{"role change that is a promotion", "role_change", true, func(f *keyFixture, u user.User) error {
			return f.svc.SetRole(f.ctx, u.ID, user.RoleAdmin, &f.admin.ID)
		}},
		{"disable", "disabled", true, func(f *keyFixture, u user.User) error {
			return f.svc.Disable(f.ctx, u.ID, &f.admin.ID)
		}},
		{"delete", "deleted", true, func(f *keyFixture, u user.User) error {
			return f.svc.SoftDelete(f.ctx, u.ID, &f.admin.ID)
		}},
		{"administrator's password reset", "password_reset", true, func(f *keyFixture, u user.User) error {
			return f.svc.AdminSetPassword(f.ctx, u.ID, "a-new-long-passphrase", &f.admin.ID)
		}},
		{"administrator's MFA reset", "mfa_reset", true, func(f *keyFixture, u user.User) error {
			return f.svc.ResetMFA(f.ctx, u.ID, &f.admin.ID)
		}},
		{"console unlock", "unlocked", false, func(f *keyFixture, u user.User) error {
			return f.store.Unlock(f.ctx, u.ID, "$2a$04$unlockedpasswordhashunlockedpasswordhashunlockedpassw")
		}},
		{"console reset-factors", "mfa_reset", false, func(f *keyFixture, u user.User) error {
			_, err := f.store.ClearFactors(f.ctx, u.ID, nil, user.ConnReasonMFAReset)
			return err
		}},
		{"administrator removes a passkey", "passkey_removed_by_admin", true, func(f *keyFixture, u user.User) error {
			return f.svc.AdminRemovePasskey(f.ctx, u.ID, seedPasskey(f.t, dbgen.New(f.tx), u.ID), &f.admin.ID)
		}},
		{"emailed-link password reset", "password_reset", false, func(f *keyFixture, u user.User) error {
			_, err := f.redeemLink(u.ID)
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeyFixture(t)
			target := f.person(user.RoleStaff)
			bystander := f.person(user.RoleStaff)
			app, clientID := f.app()
			f.connection(target, app, clientID)
			f.connection(target, app, clientID) // two devices
			f.connection(bystander, app, clientID)
			require.Equal(t, two, f.heldBy(target))

			require.NoError(t, tc.do(f, target))

			require.Equal(t, none, f.heldBy(target), "every connection, token and pending code of the account is gone")
			require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, f.heldBy(bystander), "somebody else's connection is nobody's business here")
			require.Equal(t, []map[string]any{{
				"connections_revoked": float64(2), "connection_reason": tc.reason, "actor": tc.actor,
			}}, f.connectionEntries(target), "one audit entry for the lot, with the reason")
		})
	}
}

// A change that deletes nothing writes no entry: there is nothing to report.
func TestLifecycle_NoConnectionsNoEntry(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)
	require.NoError(t, f.svc.SetRole(f.ctx, target.ID, user.RoleUser, &f.admin.ID))
	require.NoError(t, f.svc.AdminSetPassword(f.ctx, target.ID, "a-new-long-passphrase", &f.admin.ID))
	require.Empty(t, f.connectionEntries(target))
}

// The guard and the deletion are one statement, so a refusal deletes nothing.
func TestLifecycle_LastAdminRefusalDeletesNothing(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	t.Cleanup(rollback)
	_, err := tx.ExecContext(context.Background(), `UPDATE users SET disabled = TRUE WHERE role = 'admin'`)
	require.NoError(t, err)
	f := &keyFixture{t: t, ctx: context.Background(), tx: tx, store: userstore.New(q).WithKey(testAtRestKey())}
	f.svc = user.NewService(f.store, auth.KeyCeiling, user.WithAuditStore(auditstore.New(q)), user.WithBcryptCost(4))
	sole := f.person(user.RoleAdmin)
	app, clientID := f.app()
	f.connection(sole, app, clientID)

	require.ErrorIs(t, f.svc.SetRole(f.ctx, sole.ID, user.RoleStaff, nil), user.ErrLastAdmin)
	require.ErrorIs(t, f.svc.Disable(f.ctx, sole.ID, nil), user.ErrLastAdmin)
	require.ErrorIs(t, f.svc.SoftDelete(f.ctx, sole.ID, nil), user.ErrLastAdmin)

	require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, f.heldBy(sole), "nothing was deleted")
	require.Empty(t, f.connectionEntries(sole))
}

// Switching an account back on restores nothing: the person approved the
// access they had then.
func TestLifecycle_ReenableRestoresNothing(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)
	app, clientID := f.app()
	f.connection(target, app, clientID)
	require.NoError(t, f.svc.Disable(f.ctx, target.ID, &f.admin.ID))
	require.NoError(t, f.svc.Enable(f.ctx, target.ID))
	require.Equal(t, none, f.heldBy(target))
}

// The audit entry names who asked and carries nothing else of the connections:
// no id, token, handle or hash.
func TestLifecycle_ConnectionRevocationAudited(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)
	app, clientID := f.app()
	c := f.connection(target, app, clientID)
	require.NoError(t, f.svc.Disable(f.ctx, target.ID, &f.admin.ID))

	var raw []byte
	var actor uuid.UUID
	require.NoError(t, f.tx.QueryRowContext(f.ctx, `SELECT actor_id, after FROM audit_log
		WHERE entity_type = 'user' AND entity_id = $1 AND action = 'connections_revoked'`, target.ID).Scan(&actor, &raw))
	require.Equal(t, f.admin.ID, actor)
	var after map[string]any
	require.NoError(t, json.Unmarshal(raw, &after))
	require.Len(t, after, 2, "the count and the reason, nothing else: %v", after)
	require.NotContains(t, string(raw), c.grant.String())
	require.NotContains(t, string(raw), c.access)
	require.NotContains(t, string(raw), connection.HashSecret(c.access))
}

// The owner's own password change deletes the connections only when asked.
func TestOwnPasswordChange_DisconnectAppsBox(t *testing.T) {
	for _, disconnect := range []bool{true, false} {
		t.Run(fmt.Sprintf("disconnect_apps=%v", disconnect), func(t *testing.T) {
			f := newKeyFixture(t)
			owner := f.person(user.RoleStaff)
			app, clientID := f.app()
			f.connection(owner, app, clientID)

			_, err := f.svc.SetPassword(f.ctx, owner.ID, "an-owner-chosen-passphrase", proofFrom(t, f.tx, owner), disconnect)
			require.NoError(t, err)

			if !disconnect {
				require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, f.heldBy(owner), "left alone: older scripts and the box unticked")
				require.Empty(t, f.connectionEntries(owner))
				return
			}
			require.Equal(t, none, f.heldBy(owner))
			require.Equal(t, []map[string]any{{
				"connections_revoked": float64(1), "connection_reason": "owner_password", "actor": true,
			}}, f.connectionEntries(owner), "the owner is the actor")
			u, err := f.store.GetByID(f.ctx, owner.ID)
			require.NoError(t, err)
			require.NoError(t, bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("an-owner-chosen-passphrase")), "the new password is stored")
		})
	}
}

// The deletion is IN the statement, not only in the sweep that follows it in
// the store's transaction: run on its own, each statement removes the
// connections and reports how many, so a caller that forgets the sweep still
// cannot leave a connection beside the change.
func TestStatements_DeleteConnectionsInTheSameStatement(t *testing.T) {
	const seededHash = "$2a$04$seededpasswordhashseededpasswordhashseededpasswordha"
	ctx := context.Background()
	cases := []struct {
		name string
		do   func(q *dbgen.Queries, id uuid.UUID) (int64, error)
	}{
		{"SetUserRoleUnlessLastAdmin", func(q *dbgen.Queries, id uuid.UUID) (int64, error) {
			r, err := q.SetUserRoleUnlessLastAdmin(ctx, dbgen.SetUserRoleUnlessLastAdminParams{ID: id, CanSignIn: []uuid.UUID{}, Role: "user", KeepScopes: []string{}})
			return r.ConnectionsRevoked, err
		}},
		{"DisableUserUnlessLastAdmin", func(q *dbgen.Queries, id uuid.UUID) (int64, error) {
			r, err := q.DisableUserUnlessLastAdmin(ctx, dbgen.DisableUserUnlessLastAdminParams{ID: id, CanSignIn: []uuid.UUID{}})
			return r.ConnectionsRevoked, err
		}},
		{"SoftDeleteUserUnlessLastAdmin", func(q *dbgen.Queries, id uuid.UUID) (int64, error) {
			r, err := q.SoftDeleteUserUnlessLastAdmin(ctx, dbgen.SoftDeleteUserUnlessLastAdminParams{ID: id, CanSignIn: []uuid.UUID{}})
			return r.ConnectionsRevoked, err
		}},
		{"AdminSetPassword", func(q *dbgen.Queries, id uuid.UUID) (int64, error) {
			r, err := q.AdminSetPassword(ctx, dbgen.AdminSetPasswordParams{ID: id, PasswordHash: "$2a$04$x"})
			return r.ConnectionsRevoked, err
		}},
		{"ClearMFA", func(q *dbgen.Queries, id uuid.UUID) (int64, error) {
			r, err := q.ClearMFA(ctx, id)
			return r.ConnectionsRevoked, err
		}},
		{"UnlockUser", func(q *dbgen.Queries, id uuid.UUID) (int64, error) {
			r, err := q.UnlockUser(ctx, dbgen.UnlockUserParams{ID: id, PasswordHash: "$2a$04$x"})
			return r.ConnectionsRevoked, err
		}},
		{"ClearFactors", func(q *dbgen.Queries, id uuid.UUID) (int64, error) {
			r, err := q.ClearFactors(ctx, id)
			return r.ConnectionsRevoked, err
		}},
		{"RedeemPasswordResetToken", func(q *dbgen.Queries, id uuid.UUID) (int64, error) {
			_, hash, err := auth.GenerateToken()
			require.NoError(t, err)
			u, err := q.GetUserByID(ctx, id)
			require.NoError(t, err)
			require.NoError(t, q.IssuePasswordResetToken(ctx, dbgen.IssuePasswordResetTokenParams{UserID: id, TokenHash: hash, TtlSeconds: 3600, SentTo: u.Email}))
			r, err := q.RedeemPasswordResetToken(ctx, dbgen.RedeemPasswordResetTokenParams{TokenHash: hash, PasswordHash: "$2a$04$x"})
			return r.ConnectionsRevoked, err
		}},
		{"RemoveUserPasskey for an administrator", func(q *dbgen.Queries, id uuid.UUID) (int64, error) {
			r, err := q.RemoveUserPasskey(ctx, dbgen.RemoveUserPasskeyParams{ID: seedPasskey(t, q, id), UserID: id, EndSessions: true, EndConnections: true})
			return r.ConnectionsRevoked, err
		}},
		{"SetUserPasswordHash with the box ticked", func(q *dbgen.Queries, id uuid.UUID) (int64, error) {
			r, err := q.SetUserPasswordHash(ctx, dbgen.SetUserPasswordHashParams{ID: id, PasswordHash: "$2a$04$x", DisconnectApps: true,
				VerifiedHash: seededHash})
			return r.ConnectionsRevoked, err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeyFixture(t)
			target := f.person(user.RoleStaff)
			// A reset link only works for an account that has a password to replace.
			_, err := f.tx.ExecContext(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, target.ID, seededHash)
			require.NoError(t, err)
			app, clientID := f.app()
			f.connection(target, app, clientID)
			f.connection(target, app, clientID)
			seedSession(t, ctx, f.tx, target.ID)
			seedSession(t, ctx, f.tx, target.ID)
			bystander := f.person(user.RoleStaff)
			seedSession(t, ctx, f.tx, bystander.ID)
			before := f.epochOf(target)

			n, err := tc.do(dbgen.New(f.tx), target.ID)

			require.NoError(t, err)
			require.EqualValues(t, 2, n, "the statement says how many connections it ended")
			// And the account's security epoch, in the same statement: a
			// session it could not see, or one minted afterwards from an older
			// one, is dead too.
			require.Equal(t, before+1, f.epochOf(target), "the statement did not move the account's epoch")
			require.Equal(t, int64(0), f.epochOf(bystander))
			require.Equal(t, none, f.heldBy(target))
			// And every session of the account, in the same statement: an
			// approval queued behind it finds the session it came from gone.
			require.Zero(t, f.sessionsOf(target), "a session outlived the change that ended the connections")
			require.Equal(t, 1, f.sessionsOf(bystander))
		})
	}
	t.Run("SetUserPasswordHash with the box unticked", func(t *testing.T) {
		f := newKeyFixture(t)
		target := f.person(user.RoleStaff)
		app, clientID := f.app()
		f.connection(target, app, clientID)
		r, err := dbgen.New(f.tx).SetUserPasswordHash(ctx, dbgen.SetUserPasswordHashParams{ID: target.ID, PasswordHash: "$2a$04$x",
			VerifiedHash: target.PasswordHash})
		require.NoError(t, err)
		require.Equal(t, int64(1), f.epochOf(target), "the own change ends every session, box or not")
		require.Zero(t, r.ConnectionsRevoked)
		require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, f.heldBy(target))
	})
}

// The owner removing their OWN passkey is not a recovery: their other sessions
// end (the key is presumed lost), but the apps they connected stay, and so does
// the raw statement's answer when the caller does not ask for connections to go.
func TestOwnPasskeyRemoval_DoesNotEndConnections(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	app, clientID := f.app()
	f.connection(owner, app, clientID)

	caller := f.sessionOf(owner, verified(owner, "sso"))
	_, err := f.svc.RemoveOwnPasskey(f.ctx, owner.ID, seedPasskey(f.t, dbgen.New(f.tx), owner.ID), caller, f.epochOf(owner), false, false, user.FactorChangeEnds{})
	require.NoError(t, err)

	require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, f.heldBy(owner))
	require.Empty(t, f.connectionEntries(owner))
}

// A credential that is not the account's removes nothing, so it ends nothing:
// naming another person's key under this account's path cannot be used to
// disconnect them.
func TestAdminPasskeyRemoval_ForeignKeyEndsNoConnections(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)
	other := f.person(user.RoleStaff)
	app, clientID := f.app()
	f.connection(target, app, clientID)

	err := f.svc.AdminRemovePasskey(f.ctx, target.ID, seedPasskey(f.t, dbgen.New(f.tx), other.ID), &f.admin.ID)

	require.ErrorIs(t, err, webauthn.ErrNotFound)
	require.Equal(t, held{grants: 1, tokens: 2, requests: 1}, f.heldBy(target))
	require.Empty(t, f.connectionEntries(target))
}

// epochOf is the account's security epoch.
func (f *keyFixture) epochOf(u user.User) int64 {
	f.t.Helper()
	var epoch int64
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `SELECT session_epoch FROM users WHERE id = $1`, u.ID).Scan(&epoch))
	return epoch
}

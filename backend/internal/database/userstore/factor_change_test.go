package userstore_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/gob"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/sessionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/webauthnstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
)

// S1: a change to the owner's own factors ends or restricts sessions by what
// each session proved. These run the store methods over the rolled-back
// fixture transaction; the races (two removals of the last-but-one key, a
// factor write queued behind the lock) run on a real pool.

const oldSecret = "OLD-TOTP-SECRET"

// seedAccount gives owner a TOTP secret (when totp is set) and returns the
// fingerprint a "totp:" ProvedWith would carry.
func (f *keyFixture) seedAccount(owner user.User, totp bool) string {
	f.t.Helper()
	if !totp {
		return ""
	}
	_, err := f.tx.ExecContext(f.ctx, `UPDATE users SET mfa_enabled = true, mfa_secret = $2, mfa_fp = $3 WHERE id = $1`, owner.ID, oldSecret, auth.TOTPFingerprint(oldSecret))
	require.NoError(f.t, err)
	return auth.TOTPFingerprint(oldSecret)
}

// addKey gives owner a passkey and returns its row id.
func (f *keyFixture) addKey(owner user.User) uuid.UUID {
	f.t.Helper()
	cred := []byte("key-" + uuid.NewString())
	require.NoError(f.t, webauthnstore.New(dbgen.New(f.tx)).Create(f.ctx, webauthn.Credential{
		UserID: owner.ID, CredentialID: cred, PublicKey: []byte("pk"), Transports: []string{"usb"}, Name: "Key",
	}))
	var id uuid.UUID
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `SELECT id FROM webauthn_credentials WHERE credential_id = $1`, cred).Scan(&id))
	return id
}

// sessionOf is a session of owner that carries sd. Its epoch is the account's
// now, as a sign-in would write it.
func (f *keyFixture) sessionOf(owner user.User, sd auth.SessionData) string {
	f.t.Helper()
	return insertSessionRow(f.t, f.tx, owner.ID, sd)
}

// insertSessionRow stores a session of the account carrying sd, under the
// account's current epoch, as a sign-in would, and returns its id.
func insertSessionRow(t *testing.T, ex execer, userID uuid.UUID, sd auth.SessionData) string {
	t.Helper()
	gob.Register(auth.SessionData{})
	var buf bytes.Buffer
	require.NoError(t, gob.NewEncoder(&buf).Encode(map[any]any{auth.SessionDataKey: sd}))
	id := "sess-" + uuid.NewString()
	_, err := ex.ExecContext(context.Background(), `INSERT INTO sessions (id, user_id, data, expires_at, account_epoch)
		SELECT $1, id, $3, now() + interval '1 hour', session_epoch FROM users WHERE id = $2`, id, userID, buf.Bytes())
	require.NoError(t, err)
	return id
}

// verified is what a session that passed MFA and proved a factor carries,
// before ProvedWith is chosen.
func verified(owner user.User, proved string) auth.SessionData {
	return auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, FactorVerified: true, ProvedWith: proved}
}

func (f *keyFixture) exists(id string) bool {
	f.t.Helper()
	var n int
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `SELECT count(*) FROM sessions WHERE id = $1`, id).Scan(&n))
	return n == 1
}

func (f *keyFixture) passkeys(owner user.User) int {
	f.t.Helper()
	var n int
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `SELECT count(*) FROM webauthn_credentials WHERE user_id = $1`, owner.ID).Scan(&n))
	return n
}

func (f *keyFixture) totpSecret(owner user.User) string {
	f.t.Helper()
	var s string
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `SELECT mfa_secret FROM users WHERE id = $1`, owner.ID).Scan(&s))
	plain, err := atrest.Reveal(testAtRestKey(), "users.mfa_secret/"+owner.ID.String(), s)
	require.NoError(f.t, err)
	return plain
}

// auditAfter is the after-state of the newest audit entry of action on owner.
func (f *keyFixture) auditAfter(owner user.User, action string) map[string]any {
	f.t.Helper()
	var raw []byte
	err := f.tx.QueryRowContext(f.ctx, `SELECT after FROM audit_log
		WHERE entity_type = 'user' AND entity_id = $1 AND action = $2 ORDER BY created_at DESC LIMIT 1`, owner.ID, action).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	require.NoError(f.t, err)
	var out map[string]any
	require.NoError(f.t, json.Unmarshal(raw, &out))
	return out
}

// --- removing the owner's own passkey (cases 3, 4, 4b, 5, row 7) -----------

// Case 3: the caller proved the key being removed and another factor remains.
// The caller is restricted (it may verify the remaining factor to carry on).
// The sessions tied to the key no longer prove anything the account holds, so
// they are deleted in the removal's transaction, not kept restricted.
func TestRemoveOwnPasskey_Case3_TiedSessionsAreDeletedCallerRestricted(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, true)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	tied := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	other := f.sessionOf(owner, verified(owner, "totp:"+auth.TOTPFingerprint(oldSecret)))
	epoch := f.epochOf(owner)

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, epoch, false, false, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, res.CallerRestricted, "the caller proved the key that went and another factor remains")
	require.Equal(t, 1, res.SessionsEnded, "the session tied to the removed key is deleted")
	require.Equal(t, epoch, res.Epoch, "no box ticked: the epoch does not move")
	require.Zero(t, f.passkeys(owner))
	require.False(t, f.exists(caller), "the caller's row is replaced by a fresh session, not kept")
	require.False(t, f.exists(tied))
	require.True(t, f.exists(other))
	require.Equal(t, epoch, f.epochOf(owner))
	after := f.auditAfter(owner, "passkey_removed")
	require.NotNil(t, after)
	require.Equal(t, true, after["caller_restricted"])
}

// A removal ends only what no longer proves a factor the account holds. The
// session that proved the remaining TOTP and the one that proved the other
// key stay; the one that proved the removed key and the unproven one go.
func TestRemoveOwnPasskey_KeepsSessionsThatProvedARemainingFactor(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	keyA := f.addKey(owner)
	keyB := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
	onRemaining := f.sessionOf(owner, verified(owner, "passkey:"+keyB.String()))
	onTOTP := f.sessionOf(owner, verified(owner, "totp:"+fp))
	onRemoved := f.sessionOf(owner, verified(owner, "passkey:"+keyA.String()))
	unproven := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	sso := f.sessionOf(owner, verified(owner, "sso"))

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, keyA, caller, f.epochOf(owner), false, false, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.Equal(t, 2, res.SessionsEnded, "the session on the removed key and the unproven one")
	require.True(t, f.exists(caller))
	require.True(t, f.exists(onRemaining))
	require.True(t, f.exists(onTOTP))
	require.True(t, f.exists(sso))
	require.False(t, f.exists(onRemoved))
	require.False(t, f.exists(unproven))
}

// The last factor goes (the role does not require one): the account is
// password-only, so nothing that proves no factor it holds survives. Only SSO,
// the caller and an undecodable row stay.
func TestRemoveOwnPasskey_LastFactor_EndsEveryOtherNonSSOSession(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	tied := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	stale := f.sessionOf(owner, verified(owner, "passkey:"+uuid.NewString()))
	none := f.sessionOf(owner, verified(owner, "none"))
	legacy := f.sessionOf(owner, verified(owner, ""))
	password := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	sso := f.sessionOf(owner, verified(owner, "sso"))
	undecodable := f.undecodableSession(owner)

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), false, false, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.Equal(t, 5, res.SessionsEnded, "tied, stale, none, legacy and password")
	require.False(t, f.exists(tied))
	require.False(t, f.exists(stale))
	require.False(t, f.exists(none))
	require.False(t, f.exists(legacy))
	require.False(t, f.exists(password))
	require.True(t, f.exists(caller))
	require.True(t, f.exists(sso))
	require.True(t, f.exists(undecodable))
}

// undecodableSession is a session row of owner whose payload does not decode.
func (f *keyFixture) undecodableSession(owner user.User) string {
	f.t.Helper()
	id := "sess-" + uuid.NewString()
	_, err := f.tx.ExecContext(f.ctx, `INSERT INTO sessions (id, user_id, data, expires_at, account_epoch)
		SELECT $1, id, '\x00', now() + interval '1 hour', session_epoch FROM users WHERE id = $2`, id, owner.ID)
	require.NoError(f.t, err)
	return id
}

// Case 5: the caller proved TOTP; the tied sessions are deleted now and the
// caller keeps access.
func TestRemoveOwnPasskey_Case5_CallerProvedOtherFactorTiedSessionsAreDeleted(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	keyA := f.addKey(owner)
	keyB := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
	tied := f.sessionOf(owner, verified(owner, "passkey:"+keyA.String()))
	untied := f.sessionOf(owner, verified(owner, "passkey:"+keyB.String()))

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, keyA, caller, f.epochOf(owner), false, false, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.False(t, res.CallerRestricted)
	require.Equal(t, 1, res.SessionsEnded)
	require.True(t, f.exists(caller))
	require.False(t, f.exists(tied), "the session that proved the removed key is deleted")
	require.True(t, f.exists(untied))
}

// Case 4, allowed: the last factor goes and the role does not require one. The
// tied session is deleted; nothing is restricted, the account has no factor.
func TestRemoveOwnPasskey_LastFactorAllowedWhenRoleDoesNotRequireMFA(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	tied := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), false, false, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.False(t, res.CallerRestricted)
	require.Equal(t, 1, res.SessionsEnded)
	require.Zero(t, f.passkeys(owner))
	require.True(t, f.exists(caller))
	require.False(t, f.exists(tied))
}

// Case 4, enrol now: the last factor goes under a role that requires one. The
// key is removed, the caller's own row is replaced (the handler re-mints it
// owing an enrolment), and every other session that proves nothing the account
// holds is deleted. SSO stays. Nothing is refused.
func TestRemoveOwnPasskey_LastFactorUnderARequiredRole_IsRemovedAndOwesEnrolment(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	tied := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	password := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	sso := f.sessionOf(owner, verified(owner, "sso"))

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), true, false, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, res.EnrolRequired)
	require.False(t, res.CallerRestricted)
	require.Equal(t, 2, res.SessionsEnded, "the tied session and the unproven one")
	require.Zero(t, f.passkeys(owner))
	require.False(t, f.exists(caller), "the caller's row is replaced by the handler's new session")
	require.False(t, f.exists(tied))
	require.False(t, f.exists(password))
	require.True(t, f.exists(sso))
	after := f.auditAfter(owner, "passkey_removed")
	require.NotNil(t, after)
	require.Equal(t, true, after["enrolment_required"])
}

// Case 4, enrol now, from an SSO sign-in: SSO owes no local factor, so the
// caller is not re-minted and keeps its session. The others still end.
func TestRemoveOwnPasskey_LastFactorUnderARequiredRole_SSOCallerIsNotReissued(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "sso"))
	tied := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	sso := f.sessionOf(owner, verified(owner, "sso"))

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), true, false, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.False(t, res.EnrolRequired)
	require.Equal(t, 1, res.SessionsEnded)
	require.Zero(t, f.passkeys(owner))
	require.True(t, f.exists(caller))
	require.False(t, f.exists(tied))
	require.True(t, f.exists(sso))
}

// Case 4b, refused: the role requires a passkey, TOTP remains, and the key is
// the account's last passkey.
func TestRemoveOwnPasskey_LastPasskeyUnderAPasskeyRole_TOTPRemains_Is409(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
	epoch := f.epochOf(owner)

	_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, epoch, true, true, user.FactorChangeEnds{})

	require.ErrorIs(t, err, user.ErrLastPasskeyRequired)
	require.Equal(t, 1, f.passkeys(owner))
	require.True(t, f.exists(caller))
	require.Equal(t, epoch, f.epochOf(owner))
}

// Case 4b with no TOTP: the passkey role's last passkey goes and the account
// owes a passkey enrolment (the removal is not refused, because TOTP is not
// there to keep the account protected).
func TestRemoveOwnPasskey_LastPasskeyUnderAPasskeyRole_NoTOTP_OwesAPasskeyEnrolment(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), true, true, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, res.EnrolRequired)
	require.Zero(t, f.passkeys(owner))
	require.False(t, f.exists(caller))
}

// Case 3: the replaced row is the caller's; the handler re-mints the session as
// "none" in its place, so the old row must not survive the removal.
func TestRemoveOwnPasskey_Case3_CallerRowIsReplacedNotKept(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, true)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	epoch := f.epochOf(owner)

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, epoch, false, false, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, res.CallerRestricted)
	require.False(t, res.EnrolRequired)
	require.Zero(t, res.SessionsEnded, "the caller's replacement is not counted as an ended session")
	require.False(t, f.exists(caller))
}

// Case 4b allowed: another passkey remains, so the removal goes through.
func TestRemoveOwnPasskey_LastPasskeyAllowedWhenAnotherRemains(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	keyA := f.addKey(owner)
	f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))

	_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, keyA, caller, f.epochOf(owner), true, true, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.Equal(t, 1, f.passkeys(owner))
}

// The role does not require a passkey: removing the only one is allowed while
// TOTP remains (case 5 shape).
func TestRemoveOwnPasskey_LastPasskeyAllowedWhenRoleDoesNotRequireOne(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))

	_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), true, false, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.Zero(t, f.passkeys(owner))
}

// A key that is not the account's removes nothing and ends nothing.
func TestRemoveOwnPasskey_ForeignKeyChangesNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	other := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	mine := f.addKey(owner)
	theirs := f.addKey(other)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
	epoch := f.epochOf(owner)

	_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, theirs, caller, epoch, false, false, user.FactorChangeEnds{})

	require.ErrorIs(t, err, webauthn.ErrNotFound)
	require.Equal(t, 1, f.passkeys(owner))
	require.Equal(t, 1, f.passkeys(other))
	require.True(t, f.exists(caller))
	require.Equal(t, epoch, f.epochOf(owner))
	require.NotNil(t, mine)
}

// A session the account has moved past (a recovery) may not remove a factor.
func TestRemoveOwnPasskey_StaleEpochChangesNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))

	_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner)-1, false, false, user.FactorChangeEnds{})

	require.ErrorIs(t, err, user.ErrSessionStale)
	require.Equal(t, 1, f.passkeys(owner))
	require.True(t, f.exists(caller))
}

// Row 7: a session saved before the upgrade ("") is trusted at load. Its
// first own removal deletes every other "" session, and the caller, which is
// re-minted as "none" by the handler, is restricted.
func TestRemoveOwnPasskey_LegacySessionsEndOnFirstOwnRemoval(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, true)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, ""))
	legacy := f.sessionOf(owner, verified(owner, ""))
	sso := f.sessionOf(owner, verified(owner, "sso"))
	require.NotEmpty(t, sso)
	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), false, false, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, res.CallerRestricted, "re-minted as none, with a factor still on the account")
	require.Equal(t, 1, res.SessionsEnded)
	require.False(t, f.exists(legacy))
	require.False(t, f.exists(caller), "the caller's row is replaced by the handler's re-minted session")
	require.True(t, f.exists(sso))
}

// The sign-out-everywhere box: every other session ends by the epoch, the
// caller's row is kept for the handler to re-mint under the new epoch.
func TestRemoveOwnPasskey_OtherSessionsBoxBumpsEpochAndEndsOthers(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
	a := f.sessionOf(owner, verified(owner, "totp:"+fp))
	b := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	before := f.epochOf(owner)

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, before, false, false, user.FactorChangeEnds{OtherSessions: true})

	require.NoError(t, err)
	require.Equal(t, before+1, res.Epoch)
	require.Equal(t, before+1, f.epochOf(owner))
	require.Equal(t, 2, res.SessionsEnded)
	require.True(t, f.exists(caller), "the handler re-mints the caller under the new epoch")
	require.False(t, f.exists(a))
	require.False(t, f.exists(b))
	after := f.auditAfter(owner, "sessions_revoked_by_owner")
	require.NotNil(t, after)
	require.Equal(t, "other", after["scope"])
	require.EqualValues(t, 2, after["count"])
	require.Equal(t, false, after["caller_ended"])
}

// The disconnect-apps box: the account's connections go in the same
// transaction, audited with the owner_factor_change reason and the owner as
// the actor.
func TestRemoveOwnPasskey_AppsBoxDisconnectsWithReason(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	key := f.addKey(owner)
	app, clientID := f.app()
	f.connection(owner, app, clientID)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))

	res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), false, false, user.FactorChangeEnds{Apps: true})

	require.NoError(t, err)
	require.EqualValues(t, 1, res.ConnectionsRevoked)
	require.Equal(t, none, f.heldBy(owner))
	entries := f.connectionEntries(owner)
	require.Len(t, entries, 1)
	require.Equal(t, "owner_factor_change", entries[0]["connection_reason"])
	require.Equal(t, true, entries[0]["actor"])
}

// Two removals of the account's two passkeys, concurrently, under a role that
// requires one: the users row decides, so exactly one goes through. TOTP is
// there, so the loser is refused (4b); with no TOTP the last key would owe an
// enrolment instead of being refused.
func TestRemoveOwnPasskey_ConcurrentLastTwoPasskeysExactlyOneGoes(t *testing.T) {
	r := newFactorRig(t)
	ctx := context.Background()
	_, err := r.db.SQL.ExecContext(ctx, `UPDATE users SET mfa_enabled = true, mfa_secret = 'CONCURRENT-SECRET', mfa_fp = left(encode(sha256(convert_to('CONCURRENT-SECRET','UTF8')),'hex'),16) WHERE id = $1`, r.userID)
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, r.keys.Create(ctx, r.newPasskey()))
	}
	creds, err := r.keys.ListByUser(ctx, r.userID)
	require.NoError(t, err)
	require.Len(t, creds, 2)
	u, err := r.users.GetByIDAdmin(ctx, r.userID)
	require.NoError(t, err)
	// An SSO sign-in is trusted at load, so it stays a live caller whichever
	// of the two keys goes first.
	caller := insertSessionRow(t, r.db.SQL, r.userID, auth.SessionData{UserID: r.userID, Role: u.Role, MFAPassed: true, FactorVerified: true, ProvedWith: "sso"})

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, c := range creds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = r.users.RemoveOwnPasskey(ctx, r.userID, c.ID, caller, u.SessionEpoch, false, true, user.FactorChangeEnds{})
		}()
	}
	wg.Wait()

	ok, refused := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, user.ErrLastPasskeyRequired):
			refused++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	require.Equal(t, 1, ok)
	require.Equal(t, 1, refused)
	require.EqualValues(t, 1, r.passkeyCount())
}

// --- replacing TOTP (cases 1, 2, row 7, first factor, F) ---------------------

// Replacement: the sessions that proved the TOTP being replaced, and the unproven
// ones, end in the write's transaction. The caller and the session that proved
// the passkey (a factor the account keeps) stay, and so does SSO.
func TestSetSessionMFA_Replace_EndsTiedAndUnprovenKeepsPasskeyProved(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
	tied := f.sessionOf(owner, verified(owner, "totp:"+fp))
	onKey := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	unproven := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	sso := f.sessionOf(owner, verified(owner, "sso"))
	epoch := f.epochOf(owner)

	adopted, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-TOTP-SECRET", 0, epoch, true, caller, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, adopted)
	require.Equal(t, "NEW-TOTP-SECRET", f.totpSecret(owner))
	require.Equal(t, 2, res.SessionsEnded, "the tied session and the unproven one")
	require.True(t, f.exists(caller))
	require.False(t, f.exists(tied))
	require.True(t, f.exists(onKey))
	require.False(t, f.exists(unproven))
	require.True(t, f.exists(sso))
	after := f.auditAfter(owner, "mfa_replaced")
	require.NotNil(t, after)
	require.EqualValues(t, 2, after["sessions_ended"])
}

// SF-1: a half-signed-in session that verified the TOTP being replaced proves
// a factor the account no longer holds, so the replacement deletes it. Its
// row is gone, not left to a later refusal.
func TestSetSessionMFA_Replace_EndsAHalfSignedInSessionTiedToTheOldTOTP(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
	halfSigned := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, FactorVerified: true, ProvedWith: "totp:" + fp})

	adopted, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-TOTP-SECRET", 0, f.epochOf(owner), true, caller, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, adopted)
	require.Equal(t, 1, res.SessionsEnded)
	require.False(t, f.exists(halfSigned), "a session proving the replaced TOTP must not survive the replacement")
	require.True(t, f.exists(caller))
}

// Case 2: the caller proved a passkey (or SSO with MFA). The sessions that
// proved the old TOTP are deleted now.
func TestSetSessionMFA_Replace_Case2_TiedSessionsDeleted(t *testing.T) {
	cases := []struct {
		name   string
		proved func(key uuid.UUID) string
	}{
		{"passkey", func(key uuid.UUID) string { return "passkey:" + key.String() }},
		{"sso", func(uuid.UUID) string { return "sso" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeyFixture(t)
			owner := f.person(user.RoleStaff)
			fp := f.seedAccount(owner, true)
			key := f.addKey(owner)
			caller := f.sessionOf(owner, verified(owner, tc.proved(key)))
			tied := f.sessionOf(owner, verified(owner, "totp:"+fp))
			onKey := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))

			adopted, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-TOTP-SECRET", 0, f.epochOf(owner), true, caller, user.FactorChangeEnds{})

			require.NoError(t, err)
			require.True(t, adopted)
			require.Equal(t, 1, res.SessionsEnded)
			require.False(t, f.exists(tied))
			require.True(t, f.exists(caller))
			require.True(t, f.exists(onKey))
		})
	}
}

// Row 7 on a replacement: every other legacy session is deleted, once, at the
// person's first own replacement.
func TestSetSessionMFA_Replace_LegacySessionsDeleted(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, true)
	caller := f.sessionOf(owner, verified(owner, ""))
	legacy := f.sessionOf(owner, verified(owner, ""))

	_, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-TOTP-SECRET", 0, f.epochOf(owner), true, caller, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.Equal(t, 1, res.SessionsEnded)
	require.False(t, f.exists(legacy))
	require.True(t, f.exists(caller))
}

// Replacing with the other-sessions box: the epoch moves and every other
// session ends.
func TestSetSessionMFA_Replace_OtherSessionsBox(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
	other := f.sessionOf(owner, verified(owner, "totp:"+fp))
	before := f.epochOf(owner)

	_, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-TOTP-SECRET", 0, before, true, caller, user.FactorChangeEnds{OtherSessions: true})

	require.NoError(t, err)
	require.Equal(t, before+1, res.Epoch)
	require.Equal(t, 1, res.SessionsEnded)
	require.False(t, f.exists(other))
	require.True(t, f.exists(caller))
}

// First factor (F) with the setting on: every other session that did not prove
// a factor the account holds ends, in the same transaction. SSO stays, and so
// does the caller. The unproven rows are password-only, half-signed-in, legacy
// ("") and "none"; the undecodable row is not decided, so it stays.
func TestSetSessionMFA_FirstFactor_EndsEveryOtherUnprovenSessionKeepsSSO(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	passwordOnly := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	halfSigned := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, ProvedWith: "password"})
	legacy := f.sessionOf(owner, verified(owner, ""))
	none := f.sessionOf(owner, verified(owner, "none"))
	sso := f.sessionOf(owner, verified(owner, "sso"))
	undecodable := f.undecodableSession(owner)
	epoch := f.epochOf(owner)

	adopted, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "FIRST-SECRET", 0, epoch, false, caller, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, adopted)
	require.Equal(t, 4, res.SessionsEnded, "password-only, half-signed-in, legacy and none")
	require.True(t, f.exists(caller))
	require.False(t, f.exists(passwordOnly))
	require.False(t, f.exists(halfSigned))
	require.False(t, f.exists(legacy))
	require.False(t, f.exists(none))
	require.True(t, f.exists(sso))
	require.True(t, f.exists(undecodable))
	require.Equal(t, epoch, f.epochOf(owner), "the first factor moves no epoch")
}

// The instance's MFA setting is off: a first factor still ends the unproven
// sessions. The setting plays no part in which sessions a change ends (World B).
func TestSetSessionMFA_FirstFactor_SettingOff_StillEndsUnproven(t *testing.T) {
	f := newKeyFixture(t)
	turnMFAOff(t, f.tx)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	passwordOnly := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})

	adopted, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "FIRST-SECRET", 0, f.epochOf(owner), false, caller, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, adopted)
	require.Equal(t, 1, res.SessionsEnded)
	require.True(t, f.exists(caller))
	require.False(t, f.exists(passwordOnly))
}

// A factor-verified caller on an account that has lost every factor (its TOTP
// is gone) sets the first factor again: it is live, and it ends the unproven
// other session.
func TestSetSessionMFA_FirstFactor_FromAFactorVerifiedCallerOnAnEmptyAccount(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	gone := auth.TOTPFingerprint(oldSecret)
	caller := f.sessionOf(owner, verified(owner, "totp:"+gone))
	passwordOnly := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})

	adopted, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "FIRST-SECRET", 0, f.epochOf(owner), true, caller, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, adopted)
	require.Equal(t, 1, res.SessionsEnded)
	require.True(t, f.exists(caller))
	require.False(t, f.exists(passwordOnly))
}

// A later add (the account has a passkey and no TOTP; the caller adds the
// TOTP) ends and restricts nothing.
func TestSetSessionMFA_LaterAdd_EndsNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	key := f.addKey(owner)
	caller := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
	passwordOnly := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})

	adopted, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "ADDED-SECRET", 0, f.epochOf(owner), true, caller, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.True(t, adopted)
	require.Zero(t, res.SessionsEnded)
	require.True(t, f.exists(caller))
	require.True(t, f.exists(passwordOnly))
}

// First factor with the apps box ticked: the connections go, with the reason.
func TestSetSessionMFA_FirstFactor_AppsBox(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	app, clientID := f.app()
	f.connection(owner, app, clientID)
	caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})

	adopted, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "FIRST-SECRET", 0, f.epochOf(owner), false, caller, user.FactorChangeEnds{Apps: true})

	require.NoError(t, err)
	require.True(t, adopted)
	require.EqualValues(t, 1, res.ConnectionsRevoked)
	require.Equal(t, none, f.heldBy(owner))
	require.True(t, f.exists(caller))
}

// A write from a stale epoch changes nothing and deletes nothing.
func TestSetSessionMFA_StaleEpochChangesNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	caller := f.sessionOf(owner, verified(owner, "passkey:"+f.addKey(owner).String()))
	tied := f.sessionOf(owner, verified(owner, "totp:"+fp))

	_, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-TOTP-SECRET", 0, f.epochOf(owner)-1, true, caller, user.FactorChangeEnds{})

	require.ErrorIs(t, err, user.ErrSessionStale)
	require.Equal(t, oldSecret, f.totpSecret(owner))
	require.True(t, f.exists(tied))
}

// --- end-unverified (the store method WP4 uses) ------------------------------

// Restricted sessions end; verified, legacy and SSO sessions stay; a row that
// does not decode counts as restricted. The caller is ended when it is
// restricted, and the apps box disconnects with the owner as the actor.
func TestEndRestrictedSessions_EndsWhatIsRestrictedOnly(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	gone := uuid.New() // a passkey the account no longer holds
	caller := f.sessionOf(owner, verified(owner, "passkey:"+gone.String()))
	verifiedOK := f.sessionOf(owner, verified(owner, "totp:"+fp))
	legacy := f.sessionOf(owner, verified(owner, ""))
	sso := f.sessionOf(owner, verified(owner, "sso"))
	require.NotEmpty(t, sso)
	restricted := f.sessionOf(owner, verified(owner, "totp:"+"0000000000000000"))
	undecodable := "sess-" + uuid.NewString()
	_, err := f.tx.ExecContext(f.ctx, `INSERT INTO sessions (id, user_id, data, expires_at, account_epoch)
		SELECT $1, id, '\x00', now() + interval '1 hour', session_epoch FROM users WHERE id = $2`, undecodable, owner.ID)
	require.NoError(t, err)
	app, clientID := f.app()
	f.connection(owner, app, clientID)

	// The caller is restricted, so the apps box is refused for it (WP1); this
	// test pins the ending rule, so the box is unticked.
	res, err := f.store.EndRestrictedSessions(f.ctx, owner.ID, caller, false)

	require.NoError(t, err)
	require.Equal(t, 3, res.SessionsEnded, "the caller, the stale TOTP session and the undecodable row")
	require.True(t, res.CallerEnded)
	require.EqualValues(t, 0, res.ConnectionsRevoked, "the box was not ticked")
	require.Equal(t, 1, f.heldBy(owner).grants, "the connection went without the box")
	require.False(t, f.exists(caller))
	require.False(t, f.exists(restricted))
	require.False(t, f.exists(undecodable))
	require.True(t, f.exists(verifiedOK))
	require.True(t, f.exists(legacy))
	require.True(t, f.exists(sso))
}

// The invariant of the ending rule: after an owner's first factor, replacement
// or removal commits, no other session of the account is restricted against
// the factors the account holds then. Setting on throughout.
func TestOwnFactorWrite_LeavesNoOtherSessionRestricted(t *testing.T) {
	cases := []struct {
		name string
		// setup seeds the account and its sessions, and returns the caller's id
		// and the write, which it runs.
		setup func(f *keyFixture, owner user.User) (caller string, write func() error)
	}{
		{"first TOTP", func(f *keyFixture, owner user.User) (string, func() error) {
			f.seedAccount(owner, false)
			caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
			f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
			f.sessionOf(owner, verified(owner, ""))
			return caller, func() error {
				_, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "FIRST-SECRET", 0, f.epochOf(owner), false, caller, user.FactorChangeEnds{})
				return err
			}
		}},
		{"replace, caller proved the TOTP", func(f *keyFixture, owner user.User) (string, func() error) {
			fp := f.seedAccount(owner, true)
			key := f.addKey(owner)
			caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
			f.sessionOf(owner, verified(owner, "totp:"+fp))
			f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
			f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
			return caller, func() error {
				_, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-TOTP-SECRET", 0, f.epochOf(owner), true, caller, user.FactorChangeEnds{})
				return err
			}
		}},
		{"replace, caller proved a passkey", func(f *keyFixture, owner user.User) (string, func() error) {
			fp := f.seedAccount(owner, true)
			key := f.addKey(owner)
			caller := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
			f.sessionOf(owner, verified(owner, "totp:"+fp))
			f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
			return caller, func() error {
				_, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-TOTP-SECRET", 0, f.epochOf(owner), true, caller, user.FactorChangeEnds{})
				return err
			}
		}},
		{"remove, case 3", func(f *keyFixture, owner user.User) (string, func() error) {
			f.seedAccount(owner, true)
			key := f.addKey(owner)
			caller := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
			f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
			f.sessionOf(owner, verified(owner, "totp:"+auth.TOTPFingerprint(oldSecret)))
			f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
			return caller, func() error {
				_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), false, false, user.FactorChangeEnds{})
				return err
			}
		}},
		{"remove, case 4 (not required)", func(f *keyFixture, owner user.User) (string, func() error) {
			f.seedAccount(owner, false)
			key := f.addKey(owner)
			caller := f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
			f.sessionOf(owner, verified(owner, "passkey:"+key.String()))
			f.sessionOf(owner, verified(owner, "none"))
			f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
			return caller, func() error {
				_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), false, false, user.FactorChangeEnds{})
				return err
			}
		}},
		{"remove, case 5", func(f *keyFixture, owner user.User) (string, func() error) {
			fp := f.seedAccount(owner, true)
			keyA := f.addKey(owner)
			keyB := f.addKey(owner)
			caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
			f.sessionOf(owner, verified(owner, "passkey:"+keyA.String()))
			f.sessionOf(owner, verified(owner, "passkey:"+keyB.String()))
			f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
			return caller, func() error {
				_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, keyA, caller, f.epochOf(owner), false, false, user.FactorChangeEnds{})
				return err
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeyFixture(t)
			owner := f.person(user.RoleStaff)
			caller, write := tc.setup(f, owner)
			require.NoError(t, write())

			u, err := dbgen.New(f.tx).GetUserByID(f.ctx, owner.ID)
			require.NoError(t, err)
			creds, err := dbgen.New(f.tx).ListWebAuthnCredentialsByUser(f.ctx, owner.ID)
			require.NoError(t, err)
			after := auth.AccountFactors{TOTP: u.MfaEnabled}
			if u.MfaEnabled {
				after.TOTPFingerprint = auth.TOTPFingerprint(u.MfaSecret)
			}
			for _, c := range creds {
				after.Passkeys = append(after.Passkeys, c.ID)
			}

			rows, err := dbgen.New(f.tx).ListSessionsOfUserForUpdate(f.ctx, database.NullUUID(&owner.ID))
			require.NoError(t, err)
			require.NotEmpty(t, rows)
			for _, r := range rows {
				if r.ID == caller {
					continue
				}
				sd, err := sessionstore.DecodeData(r.Data)
				require.NoError(t, err)
				require.False(t, auth.Restricted(sd, after), "session %s is restricted after the write", r.ID)
			}
		})
	}
}

// --- the queries -------------------------------------------------------------

// The lock-and-read the store decides under, and the delete it ends with.
func TestQueries_ListSessionsOfUserForUpdateAndDeleteByID(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	other := f.person(user.RoleStaff)
	mine := f.sessionOf(owner, verified(owner, "sso"))
	mine2 := f.sessionOf(owner, verified(owner, "sso"))
	theirs := f.sessionOf(other, verified(other, "sso"))

	rows, err := dbgen.New(f.tx).ListSessionsOfUserForUpdate(f.ctx, database.NullUUID(&owner.ID))
	require.NoError(t, err)
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ID)
		_, err := sessionstore.DecodeData(r.Data)
		require.NoError(t, err)
	}
	require.ElementsMatch(t, []string{mine, mine2}, ids)

	n, err := dbgen.New(f.tx).DeleteSessionsByID(f.ctx, []string{mine, "no-such-session"})
	require.NoError(t, err)
	require.EqualValues(t, 1, n, "only the ids listed that exist go")
	require.False(t, f.exists(mine))
	require.True(t, f.exists(mine2))
	require.True(t, f.exists(theirs))
}

// The admin path is unchanged; the owner path's flags gate every effect.
func TestQueries_RemoveUserPasskeyFlagsGateEachEffect(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	kept := f.sessionOf(owner, verified(owner, "sso"))
	key := f.addKey(owner)
	before := f.epochOf(owner)

	row, err := dbgen.New(f.tx).RemoveUserPasskey(f.ctx, dbgen.RemoveUserPasskeyParams{ID: key, UserID: owner.ID})
	require.NoError(t, err)
	require.EqualValues(t, 1, row.PasskeysRemoved)
	require.Zero(t, row.SessionsEnded)
	require.EqualValues(t, before, row.SessionEpoch, "no flag: the epoch does not move")
	require.True(t, f.exists(kept))

	key2 := f.addKey(owner)
	row, err = dbgen.New(f.tx).RemoveUserPasskey(f.ctx, dbgen.RemoveUserPasskeyParams{ID: key2, UserID: owner.ID, EndSessions: true})
	require.NoError(t, err)
	require.EqualValues(t, 1, row.PasskeysRemoved)
	require.EqualValues(t, 1, row.SessionsEnded)
	require.EqualValues(t, before+1, row.SessionEpoch)
	require.False(t, f.exists(kept))
}

// A later passkey (the account already holds a factor) ends nothing, whatever
// sessions there are.
func TestCreateFromSession_LaterPasskey_EndsNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	s1 := f.sessionOf(owner, verified(owner, "totp:"+fp))
	s2 := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	epoch := f.epochOf(owner)

	_, err := webauthnstore.New(dbgen.New(f.tx)).CreateFromSession(f.ctx, webauthn.Credential{
		UserID: owner.ID, CredentialID: []byte("late-" + uuid.NewString()), PublicKey: []byte("pk"), Transports: []string{}, AAGUID: []byte{}, Name: "late",
	}, epoch, s1, false)
	require.NoError(t, err)

	require.True(t, f.exists(s1))
	require.True(t, f.exists(s2))
	require.Equal(t, epoch, f.epochOf(owner))
	require.Equal(t, 1, f.passkeys(owner))
}

// The first passkey ends every other session that did not prove a second
// factor the account holds, in the same transaction, as the first TOTP does.
// SSO stays, the caller stays, the undecodable row is not decided, and the
// epoch does not move.
func TestCreateFromSession_FirstPasskey_EndsEveryOtherUnprovenSessionKeepsSSO(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	passwordOnly := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	halfSigned := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, ProvedWith: "password"})
	legacy := f.sessionOf(owner, verified(owner, ""))
	none := f.sessionOf(owner, verified(owner, "none"))
	sso := f.sessionOf(owner, verified(owner, "sso"))
	undecodable := f.undecodableSession(owner)
	epoch := f.epochOf(owner)

	n, err := webauthnstore.New(dbgen.New(f.tx)).CreateFromSession(f.ctx, f.newCredential(owner), epoch, caller, true)

	require.NoError(t, err)
	require.Equal(t, 4, n, "password-only, half-signed-in, legacy and none")
	require.True(t, f.exists(caller))
	require.False(t, f.exists(passwordOnly))
	require.False(t, f.exists(halfSigned))
	require.False(t, f.exists(legacy))
	require.False(t, f.exists(none))
	require.True(t, f.exists(sso))
	require.True(t, f.exists(undecodable))
	require.Equal(t, 1, f.passkeys(owner))
	require.Equal(t, epoch, f.epochOf(owner), "the first factor moves no epoch")
}

// The instance's MFA setting is off: a first passkey still ends the unproven
// sessions. The setting plays no part in which sessions a change ends (World B).
func TestCreateFromSession_FirstPasskey_SettingOff_StillEndsUnproven(t *testing.T) {
	f := newKeyFixture(t)
	turnMFAOff(t, f.tx)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	passwordOnly := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})

	n, err := webauthnstore.New(dbgen.New(f.tx)).CreateFromSession(f.ctx, f.newCredential(owner), f.epochOf(owner), caller, true)

	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.True(t, f.exists(caller))
	require.False(t, f.exists(passwordOnly))
	require.Equal(t, 1, f.passkeys(owner))
}

// A caller that proved a factor the account has since lost, on an account with
// no factor, is the account's first factor, whatever firstOnly says: the
// password-only session other than it ends.
func TestCreateFromSession_FirstPasskeyFromAFactorVerifiedCallerIsFirst(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	gone := "passkey:" + uuid.NewString()
	caller := f.sessionOf(owner, verified(owner, gone))
	passwordOnly := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})

	n, err := webauthnstore.New(dbgen.New(f.tx)).CreateFromSession(f.ctx, f.newCredential(owner), f.epochOf(owner), caller, false)

	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.True(t, f.exists(caller))
	require.False(t, f.exists(passwordOnly))
	require.Equal(t, 1, f.passkeys(owner))
}

// B1: a session that ended, or was restricted, after its request loaded the
// epoch cannot finish that request's factor write. The epoch does not move on
// a deletion by id or on a restriction, so only the caller's own row can say.

// The owner removes key X, which ends the attacker's session that proved it.
// The attacker's confirm, authenticated before that, must not replace the TOTP
// and must not hand the attacker a session that then removes the owner's keys.
func TestSetSessionMFA_CallerEndedInFlightWritesNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	keyX := f.addKey(owner)
	f.addKey(owner)
	ownerSess := f.sessionOf(owner, verified(owner, "totp:"+fp))
	attacker := f.sessionOf(owner, verified(owner, "passkey:"+keyX.String()))
	epoch := f.epochOf(owner)

	_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, keyX, ownerSess, epoch, false, false, user.FactorChangeEnds{})
	require.NoError(t, err)
	require.False(t, f.exists(attacker), "precondition: the owner's removal ended the attacker's session")
	require.Equal(t, epoch, f.epochOf(owner), "precondition: no box, the epoch is unchanged")

	adopted, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "ATTACKER-SECRET", 0, epoch, true, attacker, user.FactorChangeEnds{})
	require.ErrorIs(t, err, user.ErrSessionStale)
	require.False(t, adopted)
	require.Equal(t, oldSecret, f.totpSecret(owner))
	require.True(t, f.exists(ownerSess))
}

// The same for a removal: the attacker's session ended under the lock.
func TestRemoveOwnPasskey_CallerEndedInFlightWritesNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	keyX := f.addKey(owner)
	keyY := f.addKey(owner)
	ownerSess := f.sessionOf(owner, verified(owner, "totp:"+fp))
	attacker := f.sessionOf(owner, verified(owner, "passkey:"+keyX.String()))
	epoch := f.epochOf(owner)

	_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, keyX, ownerSess, epoch, false, false, user.FactorChangeEnds{})
	require.NoError(t, err)
	require.False(t, f.exists(attacker))

	_, err = f.store.RemoveOwnPasskey(f.ctx, owner.ID, keyY, attacker, epoch, false, false, user.FactorChangeEnds{})
	require.ErrorIs(t, err, user.ErrSessionStale)
	require.Equal(t, 1, f.passkeys(owner), "the owner's other key stays")
}

// A session that an earlier change ended (the owner replaced the TOTP it
// proved) cannot remove a passkey from its in-flight request.
func TestRemoveOwnPasskey_RestrictedCallerRemovesNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	key := f.addKey(owner)
	ownerSess := f.sessionOf(owner, verified(owner, "totp:"+fp))
	attacker := f.sessionOf(owner, verified(owner, "totp:"+fp))
	epoch := f.epochOf(owner)

	_, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-OWNER-SECRET", 0, epoch, true, ownerSess, user.FactorChangeEnds{})
	require.NoError(t, err)
	require.False(t, f.exists(attacker), "precondition: the replacement ended the tied session")

	_, err = f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, attacker, epoch, false, false, user.FactorChangeEnds{})
	require.ErrorIs(t, err, user.ErrSessionStale, "a session restricted under the lock must not remove a factor")
	require.Equal(t, 1, f.passkeys(owner))
}

// A restricted session cannot replace the TOTP either.
func TestSetSessionMFA_RestrictedCallerReplacesNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	ownerSess := f.sessionOf(owner, verified(owner, "totp:"+fp))
	attacker := f.sessionOf(owner, verified(owner, "totp:"+fp))
	epoch := f.epochOf(owner)

	_, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-OWNER-SECRET", 0, epoch, true, ownerSess, user.FactorChangeEnds{})
	require.NoError(t, err)

	_, _, err = f.store.SetSessionMFA(f.ctx, owner.ID, "ATTACKER-SECRET", 0, epoch, true, attacker, user.FactorChangeEnds{})
	require.ErrorIs(t, err, user.ErrSessionStale)
	require.Equal(t, "NEW-OWNER-SECRET", f.totpSecret(owner))
}

// newCredential is a passkey for owner, not yet written.
func (f *keyFixture) newCredential(owner user.User) webauthn.Credential {
	return webauthn.Credential{UserID: owner.ID, CredentialID: []byte("late-" + uuid.NewString()), PublicKey: []byte("pk"), Transports: []string{}, AAGUID: []byte{}, Name: "late"}
}

// B1, the passkey write: a session whose request loaded before the owner ended
// it, or restricted it, cannot add a passkey from that request. The epoch does
// not move on either, so the caller's own row under the lock is what refuses it.
func TestCreateFromSession_CallerEndedInFlightWritesNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	keyX := f.addKey(owner)
	f.addKey(owner)
	ownerSess := f.sessionOf(owner, verified(owner, "totp:"+fp))
	attacker := f.sessionOf(owner, verified(owner, "passkey:"+keyX.String()))
	epoch := f.epochOf(owner)

	_, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, keyX, ownerSess, epoch, false, false, user.FactorChangeEnds{})
	require.NoError(t, err)
	require.False(t, f.exists(attacker), "precondition: the owner's removal ended the attacker's session")
	require.Equal(t, 1, f.passkeys(owner), "precondition: only the owner's other key is left")

	_, err = webauthnstore.New(dbgen.New(f.tx)).CreateFromSession(f.ctx, f.newCredential(owner), epoch, attacker, false)
	require.ErrorIs(t, err, webauthn.ErrSessionStale)
	require.Equal(t, 1, f.passkeys(owner), "a key was added by an ended session")
}

func TestCreateFromSession_RestrictedCallerWritesNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	fp := f.seedAccount(owner, true)
	ownerSess := f.sessionOf(owner, verified(owner, "totp:"+fp))
	attacker := f.sessionOf(owner, verified(owner, "totp:"+fp))
	epoch := f.epochOf(owner)

	// The owner replaces the TOTP the attacker proved. The attacker's session is
	// ended, and its in-flight passkey add must fail.
	_, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-OWNER-SECRET", 0, epoch, true, ownerSess, user.FactorChangeEnds{})
	require.NoError(t, err)
	require.False(t, f.exists(attacker), "precondition: the replacement ended the tied session")

	_, err = webauthnstore.New(dbgen.New(f.tx)).CreateFromSession(f.ctx, f.newCredential(owner), epoch, attacker, false)
	require.ErrorIs(t, err, webauthn.ErrSessionStale, "a restricted session added a passkey")
	require.Equal(t, 0, f.passkeys(owner))
}

// A session whose row is gone without the epoch moving (ended by id, as the
// case 2 and row 7 deletions do) is refused the same way.
func TestCreateFromSession_DeletedCallerRowWritesNothing(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	pw := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	epoch := f.epochOf(owner)
	_, err := f.tx.ExecContext(f.ctx, `DELETE FROM sessions WHERE id = $1`, pw)
	require.NoError(t, err)

	_, err = webauthnstore.New(dbgen.New(f.tx)).CreateFromSession(f.ctx, f.newCredential(owner), epoch, pw, true)
	require.ErrorIs(t, err, webauthn.ErrSessionStale)
	require.Equal(t, 0, f.passkeys(owner))
}

// The writes that must still go in: the first factor from a session that owes
// one (pre-factor, password or pending), and a later add from a session that
// proved a factor the account still holds.
func TestCreateFromSession_LegitimateAddsGoIn(t *testing.T) {
	cases := []struct {
		name      string
		totp      bool
		sd        func(owner user.User, fp string) auth.SessionData
		firstOnly bool
	}{
		{"first factor from a password session", false, func(o user.User, _ string) auth.SessionData {
			return auth.SessionData{UserID: o.ID, Role: o.Role, MFAPassed: true, ProvedWith: "password"}
		}, true},
		{"first factor from a pending session that owes enrolment", false, func(o user.User, _ string) auth.SessionData {
			return auth.SessionData{UserID: o.ID, Role: o.Role, PendingUntil: time.Now().Add(time.Hour)}
		}, true},
		{"later add from a session that proved the TOTP", true, func(o user.User, fp string) auth.SessionData {
			return verified(o, "totp:"+fp)
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeyFixture(t)
			owner := f.person(user.RoleStaff)
			fp := f.seedAccount(owner, tc.totp)
			caller := f.sessionOf(owner, tc.sd(owner, fp))
			epoch := f.epochOf(owner)

			_, err := webauthnstore.New(dbgen.New(f.tx)).CreateFromSession(f.ctx, f.newCredential(owner), epoch, caller, tc.firstOnly)
			require.NoError(t, err)
			require.Equal(t, 1, f.passkeys(owner))
			require.True(t, f.exists(caller))
		})
	}
}

// --- the instance setting off (World B: the setting changes no session) -------

// turnMFAOff sets the instance's mfa_enabled setting off. The setting changes
// nothing about which sessions a factor change ends: the tests that use it pin
// that.
func turnMFAOff(t *testing.T, ex execer) {
	t.Helper()
	_, err := ex.ExecContext(context.Background(), `UPDATE settings SET value = 'false'::jsonb WHERE key = 'mfa_enabled'`)
	require.NoError(t, err)
}

// S-1: the owner's own password change is a write from a session, so the session
// it is made from is checked under the account's lock, as a passkey add is
// (CreateFromSession). A session the owner ended, or restricted, while the
// request was in flight writes nothing, though the password and epoch it proved
// still match: the first factor moves no epoch, so only this check refuses it.
func TestSetPassword_CallerEndedOrRestrictedInFlightWritesNothing(t *testing.T) {
	cases := []struct {
		name   string
		caller func(f *keyFixture, owner user.User) string
	}{
		{"ended", func(f *keyFixture, owner user.User) string {
			id := f.sessionOf(owner, verified(owner, "totp:"+auth.TOTPFingerprint(oldSecret)))
			_, err := f.tx.ExecContext(f.ctx, `DELETE FROM sessions WHERE id = $1`, id)
			require.NoError(f.t, err)
			return id
		}},
		{"restricted", func(f *keyFixture, owner user.User) string {
			// Passed MFA owing no factor: restricted now that the account holds one.
			return f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeyFixture(t)
			owner := f.person(user.RoleStaff)
			f.seedAccount(owner, true)
			caller := tc.caller(f, owner)
			u, err := f.store.GetByID(f.ctx, owner.ID)
			require.NoError(t, err)
			proof := user.PasswordProof{VerifiedHash: u.PasswordHash, SessionEpoch: u.SessionEpoch, CallerSession: caller}

			_, err = f.svc.SetPassword(f.ctx, owner.ID, "an-attacker-chosen-passphrase", proof, true)

			require.ErrorIs(t, err, user.ErrSessionStale)
			after, err := f.store.GetByID(f.ctx, owner.ID)
			require.NoError(t, err)
			require.Equal(t, u.PasswordHash, after.PasswordHash, "the password was changed from an ended session")
			require.Equal(t, u.SessionEpoch, after.SessionEpoch, "the epoch moved for a refused change")
		})
	}
}

// The caller's live session, under the lock, is what lets the change through.
func TestSetPassword_CallerLiveSessionChangesThePassword(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, true)
	caller := f.sessionOf(owner, verified(owner, "totp:"+auth.TOTPFingerprint(oldSecret)))
	u, err := f.store.GetByID(f.ctx, owner.ID)
	require.NoError(t, err)
	proof := user.PasswordProof{VerifiedHash: u.PasswordHash, SessionEpoch: u.SessionEpoch, CallerSession: caller}

	_, err = f.svc.SetPassword(f.ctx, owner.ID, "an-owner-chosen-passphrase", proof, false)

	require.NoError(t, err)
	after, err := f.store.GetByID(f.ctx, owner.ID)
	require.NoError(t, err)
	require.NotEqual(t, u.PasswordHash, after.PasswordHash)
	require.False(t, f.exists(caller), "the change ends every session, the caller's included")
}

// --- the first-factor audit entry (S1 design, section 8) ----------------------

// The first TOTP that ends sessions writes sessions_revoked_by_owner with the
// scope first_factor, the count, and caller_ended false: the caller survives.
func TestSetSessionMFA_FirstFactor_WritesSessionsRevokedByOwnerFirstFactor(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})

	_, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "FIRST-SECRET", 0, f.epochOf(owner), false, caller, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.Equal(t, 1, res.SessionsEnded)
	after := f.auditAfter(owner, "sessions_revoked_by_owner")
	require.NotNil(t, after, "a first factor that ended a session wrote no sessions_revoked_by_owner entry")
	require.Equal(t, "first_factor", after["scope"])
	require.EqualValues(t, 1, after["count"])
	require.Equal(t, false, after["caller_ended"])
}

// A first factor that ends nothing writes no sessions_revoked_by_owner entry.
func TestSetSessionMFA_FirstFactor_NoEntryWhenNothingEnded(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	f.sessionOf(owner, verified(owner, "sso"))

	_, res, err := f.store.SetSessionMFA(f.ctx, owner.ID, "FIRST-SECRET", 0, f.epochOf(owner), false, caller, user.FactorChangeEnds{})

	require.NoError(t, err)
	require.Zero(t, res.SessionsEnded)
	require.Nil(t, f.auditAfter(owner, "sessions_revoked_by_owner"), "a first factor that ended nothing wrote an entry")
}

// The first passkey writes the same entry, scope first_factor, in its transaction.
func TestCreateFromSession_FirstPasskey_WritesSessionsRevokedByOwnerFirstFactor(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})

	n, err := webauthnstore.New(dbgen.New(f.tx)).CreateFromSession(f.ctx, f.newCredential(owner), f.epochOf(owner), caller, true)

	require.NoError(t, err)
	require.Equal(t, 1, n)
	after := f.auditAfter(owner, "sessions_revoked_by_owner")
	require.NotNil(t, after, "a first passkey that ended a session wrote no sessions_revoked_by_owner entry")
	require.Equal(t, "first_factor", after["scope"])
	require.EqualValues(t, 1, after["count"])
	require.Equal(t, false, after["caller_ended"])
}

// A first passkey that ends nothing writes no entry.
func TestCreateFromSession_FirstPasskey_NoEntryWhenNothingEnded(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, false)
	caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
	f.sessionOf(owner, verified(owner, "sso"))

	n, err := webauthnstore.New(dbgen.New(f.tx)).CreateFromSession(f.ctx, f.newCredential(owner), f.epochOf(owner), caller, true)

	require.NoError(t, err)
	require.Zero(t, n)
	require.Nil(t, f.auditAfter(owner, "sessions_revoked_by_owner"), "a first passkey that ended nothing wrote an entry")
}

// N-2: a half-signed-in caller (its second step not finished) whose proof is
// already lost must be refused by liveCaller. It is not restricted by the load
// rule (MFAPassed is false), and the ending rule never lists the caller's own
// row, so nothing else stops it. Here it proved a TOTP the account no longer
// holds, so the write it asks for must not go through.
func TestLiveCaller_HalfSignedInWithLostProofIsStale(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, true)
	retired := auth.TOTPFingerprint("RETIRED-TOTP-SECRET")
	halfSigned := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, FactorVerified: true, ProvedWith: "totp:" + retired})

	_, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-TOTP-SECRET", 0, f.epochOf(owner), true, halfSigned, user.FactorChangeEnds{})

	require.ErrorIs(t, err, user.ErrSessionStale, "a half-signed-in session whose proof is lost must not write")
	require.Equal(t, oldSecret, f.totpSecret(owner), "the refused replacement writes nothing")
	require.True(t, f.exists(halfSigned), "the ending rule never lists the caller, so its row is still there")
}

// SF-4: the last factor goes under a role that requires one. A single sign-on
// caller keeps its session and owes no enrolment now, but its next password
// sign-in will ask for one, and the answer must say so. A password caller owes
// the enrolment instead, so the fact is not set for it. The fact is set only
// when the role requires a second step, and only when no factor is left.
func TestRemoveOwnPasskey_LastFactor_SSOCallerOwesASecondStepAtNextSignIn(t *testing.T) {
	sso := func(uuid.UUID) string { return "sso" }
	passkey := func(key uuid.UUID) string { return "passkey:" + key.String() }
	cases := []struct {
		name            string
		roleRequiresMFA bool
		totpLeft        bool
		proved          func(key uuid.UUID) string
		wantEnrol       bool
		wantSecond      bool
	}{
		{"sso caller under a requiring role is told of the next sign-in", true, false, sso, false, true},
		{"sso caller under a role that does not require one owes nothing", false, false, sso, false, false},
		{"sso caller with an authenticator app left owes nothing", true, true, sso, false, false},
		{"passkey caller under a requiring role owes an enrolment now", true, false, passkey, true, false},
		{"passkey caller under a role that does not require one owes nothing", false, false, passkey, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeyFixture(t)
			owner := f.person(user.RoleStaff)
			f.seedAccount(owner, tc.totpLeft)
			key := f.addKey(owner)
			caller := f.sessionOf(owner, verified(owner, tc.proved(key)))

			res, err := f.store.RemoveOwnPasskey(f.ctx, owner.ID, key, caller, f.epochOf(owner), tc.roleRequiresMFA, false, user.FactorChangeEnds{})

			require.NoError(t, err)
			require.Equal(t, tc.wantEnrol, res.EnrolRequired)
			require.Equal(t, tc.wantSecond, res.SecondStepAtNextSignIn)
		})
	}
}

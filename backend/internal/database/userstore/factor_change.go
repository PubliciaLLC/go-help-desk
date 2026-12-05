package userstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/sessionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
)

// The owner's own factor changes, and what each does to the account's sessions.
//
// Each change is one transaction. Its order is the one every writer of an
// account's sessions takes: the users row first (LockForFactorWrite, which also
// checks the caller's epoch), then the session rows (ListSessionsOfUserForUpdate),
// then the credentials. What the change ends is decided from the rows it has
// locked, by what each session proved (auth.Restricted and the ProvedWith
// rules in the S1 design), not from a list the caller brought.
//
// A refusal returns its error inside the transaction, so nothing is written.

// ownSession is one of the account's session rows, read under the lock.
type ownSession struct {
	id string
	sd auth.SessionData
	ok bool // false: the payload did not decode
}

// readSessions locks and decodes every session row the account holds.
func readSessions(ctx context.Context, q *dbgen.Queries, id uuid.UUID) ([]ownSession, error) {
	rows, err := q.ListSessionsOfUserForUpdate(ctx, database.NullUUID(&id))
	if err != nil {
		return nil, fmt.Errorf("locking sessions: %w", err)
	}
	out := make([]ownSession, 0, len(rows))
	for _, r := range rows {
		sd, err := sessionstore.DecodeData(r.Data)
		out = append(out, ownSession{id: r.ID, sd: sd, ok: err == nil})
	}
	return out, nil
}

// instanceMFAOn reads the instance's mfa_enabled setting the way the session
// load does: no row, or a value that is not JSON true, is off. A read that
// fails is an error, not off: the change is refused rather than decided on a
// guess about which rule applies.
//
// Deprecated: World B (commit 2) deletes this read, with the setting-off branch
// of endOnFactorChange. The setting no longer decides which sessions a change ends.
func instanceMFAOn(ctx context.Context, q *dbgen.Queries) (bool, error) {
	raw, err := q.GetSetting(ctx, admin.KeyMFAEnabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading the MFA setting: %w", err)
	}
	var on bool
	if err := json.Unmarshal(raw, &on); err != nil {
		return false, nil
	}
	return on, nil
}

// accountFactors is what the account holds now: whether it has TOTP and the
// fingerprint of its secret, the ids of its passkeys, and whether the instance
// has MFA on. Read after the account's row is locked, so it is the state a
// write made after it will see.
func accountFactors(ctx context.Context, q *dbgen.Queries, id uuid.UUID) (auth.AccountFactors, error) {
	u, err := q.GetUserByID(ctx, id)
	if err != nil {
		return auth.AccountFactors{}, fmt.Errorf("reading account factors: %w", err)
	}
	creds, err := q.ListWebAuthnCredentialsByUser(ctx, id)
	if err != nil {
		return auth.AccountFactors{}, fmt.Errorf("reading passkeys: %w", err)
	}
	on, err := instanceMFAOn(ctx, q)
	if err != nil {
		return auth.AccountFactors{}, err
	}
	a := auth.AccountFactors{TOTP: u.MfaEnabled, InstanceMFA: on}
	if u.MfaEnabled {
		a.TOTPFingerprint = auth.TOTPFingerprint(u.MfaSecret)
	}
	for _, c := range creds {
		a.Passkeys = append(a.Passkeys, c.ID)
	}
	return a, nil
}

// liveCaller is the asking session's row when that session may still make this
// change: the account holds it, it decodes, it is not restricted against the
// factors the account holds before the change, and the factor it verified is
// still one the account holds (auth.ProofLost, which applies even to a session
// that has not finished its second step). Anything else is
// user.ErrSessionStale: the session ended, or was restricted, after the request
// that asks was authenticated, and a write made for it must not go through. The
// epoch cannot say so: ending a session by id and restricting one move nothing.
func liveCaller(rows []ownSession, id string, before auth.AccountFactors) (ownSession, error) {
	r, ok := ownOf(rows, id)
	if !ok || !r.ok || auth.Restricted(r.sd, before) || auth.ProofLost(r.sd, before) {
		return ownSession{}, user.ErrSessionStale
	}
	return r, nil
}

// CallerMayAddPasskey is the check a passkey write from a session makes under
// the account's row lock, before it writes (webauthnstore.CreateFromSession):
// the asking session may still make a change to the account's factors, judged
// against the factors the account holds now. It returns user.ErrSessionStale
// for a session that has ended or been restricted since its request loaded.
// The caller holds the users row; this locks nothing.
func CallerMayAddPasskey(ctx context.Context, q *dbgen.Queries, userID uuid.UUID, callerSession string) error {
	rows, err := readSessions(ctx, q, userID)
	if err != nil {
		return err
	}
	before, err := accountFactors(ctx, q, userID)
	if err != nil {
		return err
	}
	_, err = liveCaller(rows, callerSession, before)
	return err
}

// ownOf is the row for the session id given, if the account holds it.
func ownOf(rows []ownSession, id string) (ownSession, bool) {
	for _, r := range rows {
		if id != "" && r.id == id {
			return r, true
		}
	}
	return ownSession{}, false
}

// endOnFactorChange lists the sessions a first factor, a replacement or a
// removal ends, decided from the rows locked under the account's lock. The
// caller's own row is never listed, and a row that does not decode is not
// decided (it stays).
//
// With the instance's MFA on, this is the ending rule of the S1 design: a
// session ends unless it is SSO or proves a factor the account holds after the
// write (auth.ProvesFactor). Nothing is restricted, so nothing is left behind.
//
// With the setting off, the rule is the one that predates World B: sessions
// saved before the upgrade ("") and sessions tied to the factor that went
// (tied) end, and the rest stay. Deprecated: removed by World B (commit 2),
// with the setting's own branch; nothing is restricted while the setting is off.
func endOnFactorChange(rows []ownSession, caller string, after auth.AccountFactors, tied func(proved string) bool) []string {
	var doomed []string
	for _, r := range rows {
		if r.id == caller || !r.ok {
			continue
		}
		var end bool
		if after.InstanceMFA {
			end = r.sd.ProvedWith != "sso" && !auth.ProvesFactor(r.sd, after)
		} else {
			end = r.sd.ProvedWith == "" || tied(r.sd.ProvedWith)
		}
		if end {
			doomed = append(doomed, r.id)
		}
	}
	return doomed
}

// EndOthersOnFirstFactor applies the ending rule to an account's first passkey,
// under the users-row lock the caller holds, after the key is written: every
// other session that does not prove a factor the account holds now is deleted,
// SSO and the caller's own session excepted (endOnFactorChange). The account's
// factors are read after the write, so the new key is among them. With the
// instance's MFA setting off it ends nothing (commit 1, World A).
func EndOthersOnFirstFactor(ctx context.Context, q *dbgen.Queries, userID uuid.UUID, callerSession string) (int, error) {
	after, err := accountFactors(ctx, q, userID)
	if err != nil {
		return 0, err
	}
	if !after.InstanceMFA {
		return 0, nil
	}
	rows, err := readSessions(ctx, q, userID)
	if err != nil {
		return 0, err
	}
	// A passkey never proves a factor tied to the TOTP, so no tied predicate.
	n, err := deleteSessions(ctx, q, endOnFactorChange(rows, callerSession, after, func(string) bool { return false }))
	if err != nil {
		return 0, err
	}
	if n > 0 {
		if err := writeAudit(ctx, q, &userID, userID, "sessions_revoked_by_owner", map[string]any{
			"scope": "first_factor", "count": n, "caller_ended": false,
		}); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// deleteSessions deletes the listed sessions and reports how many went.
func deleteSessions(ctx context.Context, q *dbgen.Queries, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	n, err := q.DeleteSessionsByID(ctx, ids)
	if err != nil {
		return 0, fmt.Errorf("ending sessions: %w", err)
	}
	return int(n), nil
}

// disconnectApps is the owner's "Also disconnect connected apps" box: the
// account's MCP connections and unspent approvals go, with the
// connections_revoked entry naming the owner as the actor, in this transaction.
func disconnectApps(ctx context.Context, q *dbgen.Queries, id uuid.UUID) (int64, error) {
	n, err := q.DeleteUserConnections(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("disconnecting apps: %w", err)
	}
	if n > 0 {
		if err := auditstore.New(q).Create(ctx, connection.UserRevokedEntry(time.Now(), &id, id, n, user.ConnReasonOwnerFactorChange)); err != nil {
			return 0, fmt.Errorf("writing the connection revocation entry: %w", err)
		}
	}
	return n, nil
}

// signOutOthers is the "Sign out my other sessions" box: the epoch moves on,
// and every session but the caller's is deleted. The caller's row stays for
// the handler to re-mint under the returned epoch. The caller writes the
// sessions_revoked_by_owner entry for it.
func signOutOthers(ctx context.Context, q *dbgen.Queries, id uuid.UUID, rows []ownSession, caller string) (int64, []string, error) {
	epoch, err := q.BumpSessionEpoch(ctx, id)
	if err != nil {
		return 0, nil, fmt.Errorf("moving the account epoch: %w", err)
	}
	var ids []string
	for _, r := range rows {
		if r.id != caller {
			ids = append(ids, r.id)
		}
	}
	return epoch, ids, nil
}

func writeAudit(ctx context.Context, q *dbgen.Queries, actor *uuid.UUID, id uuid.UUID, action string, after map[string]any) error {
	if err := auditstore.New(q).Create(ctx, audit.Entry{
		ID: uuid.New(), ActorID: actor, EntityType: "user", EntityID: id, Action: action, After: after,
	}); err != nil {
		return fmt.Errorf("writing the %s entry: %w", action, err)
	}
	return nil
}

// RemovePasskey removes one of the user's passkeys for an administrator, and
// ends every session and every MCP connection the person holds, with the
// account's security epoch moved on: a recovery (see the RemoveUserPasskey
// query). A key that is not the user's removes nothing and ends nothing.
func (s *Store) RemovePasskey(ctx context.Context, userID, passkeyID uuid.UUID, actorID *uuid.UUID) error {
	applied, _, err := s.lifecycleWrite(ctx, userID, actorID, user.ConnReasonPasskeyRemoved,
		func(q *dbgen.Queries) (int64, int64, error) {
			if err := q.LockUserForConnectionEnd(ctx, userID); err != nil {
				return 0, 0, fmt.Errorf("locking the account: %w", err)
			}
			row, err := q.RemoveUserPasskey(ctx, dbgen.RemoveUserPasskeyParams{
				ID: passkeyID, UserID: userID, EndSessions: true, EndConnections: true,
			})
			if err == nil && row.PasskeysRemoved == 0 {
				err = sql.ErrNoRows // not this user's key: nothing changed
			}
			return 0, row.ConnectionsRevoked, err
		}, nil, s.sweepConnections(ctx, userID))
	if err != nil {
		return fmt.Errorf("removing passkey %s of user %s: %w", passkeyID, userID, err)
	}
	if !applied {
		return webauthn.ErrNotFound
	}
	return nil
}

// RemoveOwnPasskey removes one of the owner's own passkeys and decides, under
// the account's lock, which sessions and connections go with it. The rules
// (S1 design, cases 3, 4, 4b, 5 and row 7):
//
//   - the removal is refused with ErrLastPasskeyRequired when roleRequiresPasskey,
//     it would leave no passkey, and TOTP remains to keep the account protected.
//   - when roleRequiresMFA and it would leave no factor at all, the removal goes
//     through and the caller (unless SSO) owes an enrolment (EnrolRequired): its
//     own row is replaced by the handler's new session (S1 design, section 4).
//   - the sessions that no longer prove a factor the account holds are deleted
//     (endOnFactorChange): the sessions tied to this key, unproven sessions,
//     and, when the account keeps no factor, every session but SSO's. Nothing
//     is restricted. When the caller proved this key (or is saved before the
//     upgrade) and another factor remains, the caller is re-minted as "none":
//     callerRestricted tells the handler, and the caller must verify.
//   - the boxes: signOutOthers ends every other session by the epoch;
//     disconnectApps ends the connections.
//
// callerSession is the asking session's id, and epoch its epoch: when the
// account no longer has that epoch the session has ended and nothing changes
// (user.ErrSessionStale). A key that is not the user's is webauthn.ErrNotFound.
//
// The audit entry passkey_removed is written here, in the same transaction.
func (s *Store) RemoveOwnPasskey(ctx context.Context, userID, passkeyID uuid.UUID, callerSession string, epoch int64,
	roleRequiresMFA, roleRequiresPasskey bool, ends user.FactorChangeEnds) (user.FactorChangeResult, error) {
	res := user.FactorChangeResult{Epoch: epoch}
	err := database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		res = user.FactorChangeResult{Epoch: epoch}
		current, err := database.LockForFactorWrite(ctx, q, userID, epoch)
		if err != nil {
			return err
		}
		if !current {
			return user.ErrSessionStale
		}
		rows, err := readSessions(ctx, q, userID)
		if err != nil {
			return err
		}
		before, err := accountFactors(ctx, q, userID)
		if err != nil {
			return err
		}
		caller, err := liveCaller(rows, callerSession, before)
		if err != nil {
			return err
		}
		if !slices.Contains(before.Passkeys, passkeyID) {
			return webauthn.ErrNotFound
		}
		after := before
		after.Passkeys = slices.DeleteFunc(slices.Clone(before.Passkeys), func(k uuid.UUID) bool { return k == passkeyID })
		if roleRequiresPasskey && len(after.Passkeys) == 0 && after.TOTP {
			return user.ErrLastPasskeyRequired
		}
		// The account is left with no factor under a role that requires one:
		// the caller owes an enrolment, unless it signed in with SSO, which owes
		// no local factor.
		enrol := roleRequiresMFA && !after.Any() && caller.sd.ProvedWith != "sso"
		res.EnrolRequired = enrol
		if _, err := q.DeleteWebAuthnCredential(ctx, dbgen.DeleteWebAuthnCredentialParams{ID: passkeyID, UserID: userID}); err != nil {
			return fmt.Errorf("deleting passkey: %w", err)
		}

		tied := "passkey:" + passkeyID.String()
		var doomed []string
		if ends.OtherSessions {
			epoch, others, err := signOutOthers(ctx, q, userID, rows, callerSession)
			if err != nil {
				return err
			}
			res.Epoch = epoch
			doomed = others
		} else {
			doomed = endOnFactorChange(rows, callerSession, after, func(p string) bool { return p == tied })
		}
		n, err := deleteSessions(ctx, q, doomed)
		if err != nil {
			return err
		}
		res.SessionsEnded = n
		// Case 3: the caller proved the key that went and another factor
		// remains, so the caller is re-minted as "none" and must verify.
		callerProved := caller.sd.ProvedWith
		if after.Any() && (callerProved == tied || callerProved == "") {
			asNone := caller.sd
			asNone.ProvedWith = "none"
			res.CallerRestricted = auth.Restricted(asNone, after)
		}
		// A caller that is re-minted (as "none", or owing an enrolment) has its
		// row replaced: the handler mints the new session, so the old row goes.
		// It is not an ended session and is not counted.
		if enrol || res.CallerRestricted {
			if _, err := deleteSessions(ctx, q, []string{caller.id}); err != nil {
				return err
			}
		}

		if ends.Apps {
			if res.ConnectionsRevoked, err = disconnectApps(ctx, q, userID); err != nil {
				return err
			}
		}
		if ends.OtherSessions {
			if err := writeAudit(ctx, q, &userID, userID, "sessions_revoked_by_owner", map[string]any{
				"scope": "other", "count": n, "caller_ended": false,
			}); err != nil {
				return err
			}
		}
		return writeAudit(ctx, q, &userID, userID, "passkey_removed", map[string]any{
			"passkey_id":         passkeyID.String(),
			"sessions_ended":     res.SessionsEnded,
			"caller_restricted":  res.CallerRestricted,
			"enrolment_required": res.EnrolRequired,
		})
	})
	if errors.Is(err, user.ErrSessionStale) || errors.Is(err, webauthn.ErrNotFound) ||
		errors.Is(err, user.ErrLastPasskeyRequired) {
		return user.FactorChangeResult{}, err
	}
	if err != nil {
		return user.FactorChangeResult{}, fmt.Errorf("removing passkey %s of user %s: %w", passkeyID, userID, err)
	}
	return res, nil
}

// SetSessionMFA writes secret as the account's TOTP for a session of the
// security epoch given, under the account's lock, and reports whether it was
// written (adopted). ErrSessionStale, nothing written, when the epoch moved.
//
// replace is a session replacing the account's TOTP (the account had one), and
// the write ends every session that no longer proves a factor the account
// holds (endOnFactorChange): the ones tied to the old TOTP and the unproven
// ones. The caller keeps access. The ends.OtherSessions box ends every other
// session by the epoch instead.
//
// A write to an account with no factor is the first factor: with the setting
// on, the same rule ends the unproven sessions; with it off, nothing is ended.
// A later add (the account had a factor) ends nothing. The ends.OtherSessions
// box is honoured only for a replacement: an add is refused by the handler.
//
// ends.Apps disconnects the connections in both cases, when the write happened.
// The replacement's audit entry mfa_replaced is written here.
func (s *Store) SetSessionMFA(ctx context.Context, id uuid.UUID, secret string, epoch int64, replace bool,
	callerSession string, ends user.FactorChangeEnds) (bool, user.FactorChangeResult, error) {
	var adopted bool
	var res user.FactorChangeResult
	err := database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		adopted = false
		res = user.FactorChangeResult{Epoch: epoch}
		current, err := database.LockForFactorWrite(ctx, q, id, epoch)
		if err != nil {
			return err
		}
		if !current {
			return user.ErrSessionStale
		}
		rows, err := readSessions(ctx, q, id)
		if err != nil {
			return err
		}
		before, err := accountFactors(ctx, q, id)
		if err != nil {
			return err
		}
		if !replace && before.Any() {
			return nil // a first factor the account already has: nothing is written
		}
		if _, err := liveCaller(rows, callerSession, before); err != nil {
			return err
		}
		after := auth.AccountFactors{TOTP: true, TOTPFingerprint: auth.TOTPFingerprint(secret), Passkeys: before.Passkeys, InstanceMFA: before.InstanceMFA}

		if replace {
			if err := q.SetUserMFA(ctx, dbgen.SetUserMFAParams{ID: id, MfaSecret: secret, MfaEnabled: true}); err != nil {
				return err
			}
			adopted = true
		} else {
			n, err := q.SetFirstUserMFA(ctx, dbgen.SetFirstUserMFAParams{ID: id, MfaSecret: secret})
			if err != nil {
				return err
			}
			adopted = n == 1
			if !adopted {
				return nil
			}
		}

		// A replacement is a write over a TOTP the account already had. A later
		// add (a passkey-verified caller adding the first TOTP) is not one. The
		// first factor (the account had no factor) ends the unproven sessions
		// when the setting is on; with it off nothing is ended.
		replacing := replace && before.TOTP
		first := !before.Any()
		res.Replaced = replacing
		var doomed []string
		switch {
		case replacing && ends.OtherSessions:
			epoch, others, err := signOutOthers(ctx, q, id, rows, callerSession)
			if err != nil {
				return err
			}
			res.Epoch = epoch
			doomed = others
		case replacing || (first && before.InstanceMFA):
			doomed = endOnFactorChange(rows, callerSession, after, func(p string) bool { return strings.HasPrefix(p, "totp:") })
		}
		n, err := deleteSessions(ctx, q, doomed)
		if err != nil {
			return err
		}
		res.SessionsEnded = n
		if first && n > 0 {
			if err := writeAudit(ctx, q, &id, id, "sessions_revoked_by_owner", map[string]any{
				"scope": "first_factor", "count": n, "caller_ended": false,
			}); err != nil {
				return err
			}
		}

		if ends.Apps {
			if res.ConnectionsRevoked, err = disconnectApps(ctx, q, id); err != nil {
				return err
			}
		}
		if replacing && ends.OtherSessions {
			if err := writeAudit(ctx, q, &id, id, "sessions_revoked_by_owner", map[string]any{
				"scope": "other", "count": n, "caller_ended": false,
			}); err != nil {
				return err
			}
		}
		if replacing {
			return writeAudit(ctx, q, &id, id, "mfa_replaced", map[string]any{
				"sessions_ended": res.SessionsEnded,
			})
		}
		return nil
	})
	if errors.Is(err, user.ErrSessionStale) {
		return false, user.FactorChangeResult{}, err
	}
	if err != nil {
		return false, user.FactorChangeResult{}, fmt.Errorf("setting MFA: %w", inertViolation(err))
	}
	return adopted, res, nil
}

// EndRestrictedSessions ends every session of the account that is restricted
// now: a session whose proof the account no longer has, or that passed MFA
// without proving a factor. A session whose payload does not decode counts as
// restricted. Verified, legacy ("") and SSO sessions stay. The caller's own
// session is ended too when it is restricted (CallerEnded).
//
// disconnectApps is the owner's box: the connections go in the same
// transaction. The sessions_revoked_by_owner entry is written here when any
// session went.
func (s *Store) EndRestrictedSessions(ctx context.Context, userID uuid.UUID, callerSession string, apps bool) (user.EndUnverifiedResult, error) {
	var res user.EndUnverifiedResult
	err := database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		res = user.EndUnverifiedResult{}
		if err := q.LockUserForConnectionEnd(ctx, userID); err != nil {
			return fmt.Errorf("locking the account: %w", err)
		}
		rows, err := readSessions(ctx, q, userID)
		if err != nil {
			return err
		}
		// The caller must still be the account's session, as for the other S1
		// writes; it may be restricted, since ending the restricted sessions is
		// what a restricted caller is here to do, so the restriction test is not
		// applied to it.
		if _, ok := ownOf(rows, callerSession); !ok {
			return user.ErrSessionStale
		}
		factors, err := accountFactors(ctx, q, userID)
		if err != nil {
			return err
		}
		if !factors.Any() {
			return user.ErrNoSecondFactor // nothing to be restricted against: nothing ends
		}
		var doomed []string
		for _, r := range rows {
			if !r.ok || auth.Restricted(r.sd, factors) {
				doomed = append(doomed, r.id)
				if r.id == callerSession {
					res.CallerEnded = true
				}
			}
		}
		n, err := deleteSessions(ctx, q, doomed)
		if err != nil {
			return err
		}
		res.SessionsEnded = n
		if apps {
			if res.ConnectionsRevoked, err = disconnectApps(ctx, q, userID); err != nil {
				return err
			}
		}
		if n > 0 {
			return writeAudit(ctx, q, &userID, userID, "sessions_revoked_by_owner", map[string]any{
				"scope": "restricted", "count": n, "caller_ended": res.CallerEnded,
			})
		}
		return nil
	})
	if errors.Is(err, user.ErrNoSecondFactor) || errors.Is(err, user.ErrSessionStale) {
		return user.EndUnverifiedResult{}, err
	}
	if err != nil {
		return user.EndUnverifiedResult{}, fmt.Errorf("ending restricted sessions: %w", err)
	}
	return res, nil
}

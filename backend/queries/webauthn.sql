-- name: CreateWebAuthnCredential :exec
-- Records a credential after its registration ceremony has been verified.
--
-- Nothing calls this until the attestation has been checked: the design's rule
-- is that a staged challenge never reaches the account until the person has
-- proved they hold the key, which is why TOTP stages a secret with
-- GenerateMFASecret and adopts it only through ConfirmMFAEnrollmentChange.
INSERT INTO webauthn_credentials (
    user_id, credential_id, public_key, sign_count, transports,
    aaguid, backup_eligible, backup_state, name
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListWebAuthnCredentialsByUser :many
-- Everything this person has registered, newest last so the list reads in the
-- order they added them.
SELECT * FROM webauthn_credentials
WHERE user_id = $1
ORDER BY created_at;

-- name: GetWebAuthnCredentialByCredentialID :one
-- The assertion arrives carrying a credential id and nothing else, so this is
-- the lookup sign-in depends on. The unique index on credential_id serves it.
SELECT * FROM webauthn_credentials WHERE credential_id = $1;

-- name: CountWebAuthnCredentialsForUser :one
-- Whether this account has a passkey at all.
--
-- This is what makes MFARequiredFor satisfiable by a passkey rather than only
-- by TOTP, and it is a count rather than an EXISTS because the same question
-- is asked when deciding whether removing one leaves the account with none.
SELECT count(*) FROM webauthn_credentials WHERE user_id = $1;

-- name: TouchWebAuthnCredential :exec
-- Records a successful assertion: the counter the authenticator reported, and
-- when it was last used.
--
-- Written off the authentication path, so a sign-in never waits on it and
-- never fails because of it. That also means two sign-ins can land out of
-- order, so the counter only ever goes up: a late write of a lower value would
-- put the stored counter back below one a cloned key has already used, and the
-- clone check (#616b) compares against what is stored here.
UPDATE webauthn_credentials
SET sign_count = GREATEST(sign_count, $2), last_used_at = now()
WHERE id = $1;

-- name: DeleteWebAuthnCredential :one
-- Removes one credential, and reports whether it was this user's to remove.
--
-- Scoped by user_id as well as id, in the statement rather than by a check in
-- Go: an id is not an authorisation, and the caller having read the row a
-- moment ago is the read-then-write shape the rest of this codebase has spent
-- several rounds removing.
DELETE FROM webauthn_credentials
WHERE id = $1 AND user_id = $2
RETURNING id;

-- name: RemoveUserPasskey :one
-- Removes ONE credential of a user, and, when end_sessions is set, ends the
-- user's sessions and bumps the account's security epoch, as one statement
-- (#615, D1: the key is presumed lost or compromised).
--
-- The owner's own removal does not call this query. It goes through
-- userstore.RemoveOwnPasskey, which decides under the account's lock which
-- sessions go, by what each one proved, and deletes the credential with
-- DeleteWebAuthnCredential; a statement that ended all of them could not keep
-- the caller's session or leave the sessions that proved another factor alone.
-- So in production end_sessions is always true: the administrator's removal
-- (userstore.RemovePasskey) ends every session of the person, as it always has.
-- The false case is exercised only by TestQueries_RemoveUserPasskeyFlagsGateEachEffect.
--
-- The credential is matched on its owner as well as its id, in the statement:
-- an id is not an authorisation, and a credential that is not this user's is
-- reported as nothing removed. Sessions end only when a credential went, so
-- naming somebody else's key under this user's path cannot be used to sign the
-- user out.
--
-- One statement, like ClearFactors, so that a failure between the two cannot
-- leave the key gone and its sessions alive, or the other way round.
--
-- end_connections: an ADMINISTRATOR removing another person's key is a
-- recovery, like the MFA reset, so the person's MCP connections and unspent
-- approvals go in the same statement (only when a credential went: a key that
-- is not theirs ends nothing). The owner removing their own passes false and
-- keeps their connections: that is not recovery. The store locks the account's
-- row first and sweeps after (RemovePasskey in userstore).
--
-- session_epoch is the account's epoch after the statement: the new one when
-- end_sessions bumped it, otherwise the current one.
WITH gone AS (
    DELETE FROM webauthn_credentials
    WHERE webauthn_credentials.id = $1 AND webauthn_credentials.user_id = sqlc.arg(user_id)::uuid
    RETURNING webauthn_credentials.id
), ended AS (
    DELETE FROM sessions
    WHERE sessions.user_id = sqlc.arg(user_id)::uuid
      AND sqlc.arg(end_sessions)::bool
      AND EXISTS (SELECT 1 FROM gone)
    RETURNING sessions.id
), bumped AS (
    -- The account's security epoch: a session a request in flight mints after
    -- this commits is dead on arrival (see users.sql, the session_epoch column).
    UPDATE users SET session_epoch = session_epoch + 1
    WHERE users.id = sqlc.arg(user_id)::uuid AND sqlc.arg(end_sessions)::bool AND EXISTS (SELECT 1 FROM gone)
    RETURNING users.id, users.session_epoch
), connections AS (
    DELETE FROM oauth_grants g
    WHERE g.user_id = sqlc.arg(user_id)::uuid AND sqlc.arg(end_connections)::bool AND EXISTS (SELECT 1 FROM gone)
    RETURNING g.id
), pending AS (
    DELETE FROM oauth_authorization_requests r
    WHERE r.user_id = sqlc.arg(user_id)::uuid AND sqlc.arg(end_connections)::bool AND EXISTS (SELECT 1 FROM gone)
    RETURNING r.id
)
SELECT
    (SELECT count(*) FROM gone)::int  AS passkeys_removed,
    (SELECT count(*) FROM ended)::int AS sessions_ended,
    (SELECT count(*) FROM connections)::bigint AS connections_revoked,
    COALESCE(
        (SELECT bumped.session_epoch FROM bumped),
        (SELECT users.session_epoch FROM users WHERE users.id = sqlc.arg(user_id)::uuid)
    )::bigint AS session_epoch;

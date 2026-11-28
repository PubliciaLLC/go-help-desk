-- name: IssuePasswordResetToken :exec
-- Makes the hash the account's one live token, replacing any earlier. Only the
-- hash is stored (#451).
--
-- The lifetime is a duration in seconds, and the deadline is computed by the
-- database from clock_timestamp(), for the reason UpsertSession spells out: one
-- clock decides the lifetime, and now() would be the start of the transaction.
INSERT INTO password_reset_tokens (user_id, token_hash, expires_at)
VALUES ($1, $2, clock_timestamp() + make_interval(secs => sqlc.arg(ttl_seconds)::int))
ON CONFLICT (user_id) DO UPDATE
SET token_hash = EXCLUDED.token_hash,
    expires_at = EXCLUDED.expires_at,
    created_at = now();

-- name: RedeemPasswordResetToken :one
-- Spends a reset link and applies it, as one statement (#451).
--
-- Three things must happen together or not at all: the link is used up, the
-- password changes, and every session the account holds ends. Done as three
-- statements, a failure between them leaves a spent link and an old password,
-- or a new password with the old sessions still signed in. A data-modifying CTE
-- commits or rolls back as a whole (see ClearFactors for the same shape).
--
-- The link is deleted whether or not the account can take the change, so a
-- link for an account that was disabled or deleted after the mail went out is
-- spent and does nothing. No row back means the link did not work for any
-- reason: unknown, used, replaced, expired, or an account that cannot have its
-- password set. The caller does not tell those apart.
--
-- An account with an empty password_hash has no password to replace and is not
-- given one: it signs in through an identity provider, or was created without a
-- password. A link made before it lost its password, or for one that never had
-- it, spends itself and changes nothing.
--
-- Also clears must_change_password: this is the account holder choosing a
-- password, which is what that flag is waiting for (#497).
WITH spent AS (
    DELETE FROM password_reset_tokens
    WHERE password_reset_tokens.token_hash = $1
      AND password_reset_tokens.expires_at > clock_timestamp()
    RETURNING password_reset_tokens.user_id
), changed AS (
    UPDATE users
    SET password_hash = $2, must_change_password = false, updated_at = now()
    FROM spent
    WHERE users.id = spent.user_id
      AND users.deleted_at IS NULL
      AND NOT users.disabled
      AND NOT users.service_account
      AND users.password_hash <> ''
    RETURNING users.id
), ended AS (
    DELETE FROM sessions WHERE sessions.user_id IN (SELECT id FROM changed) RETURNING sessions.id
)
SELECT id FROM changed;

-- name: PasswordResetTokenIsLive :one
-- Whether RedeemPasswordResetToken would find a link for this hash, without
-- spending it: the check Reset makes before it pays for a bcrypt hash, so an
-- anonymous caller with a made-up link costs one indexed read (C-05). The
-- conditions are Redeem's, copied: the hash and the deadline on the link, and
-- an account that can take the change. Redeem still decides, atomically; this
-- only lets a link that cannot work stop early.
SELECT EXISTS (
    SELECT 1
    FROM password_reset_tokens
    JOIN users ON users.id = password_reset_tokens.user_id
    WHERE password_reset_tokens.token_hash = $1
      AND password_reset_tokens.expires_at > clock_timestamp()
      AND users.deleted_at IS NULL
      AND NOT users.disabled
      AND NOT users.service_account
      AND users.password_hash <> ''
) AS live;

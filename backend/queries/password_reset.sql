-- name: IssuePasswordResetToken :exec
-- Makes the hash the account's one live token, replacing any earlier. Only the
-- hash is stored (#451).
--
-- The lifetime is a duration in seconds, and the deadline is computed by the
-- database from clock_timestamp(), for the reason UpsertSession spells out: one
-- clock decides the lifetime, and now() would be the start of the transaction.
--
-- sent_to is the address the link was mailed to (design §2.3). An empty value
-- stores NULL, and such a link is refused.
--
-- account_epoch is the account's security epoch as the link is made. Redeem
-- refuses the link once the epoch has moved.
INSERT INTO password_reset_tokens (user_id, token_hash, expires_at, sent_to, account_epoch)
SELECT u.id, sqlc.arg(token_hash)::text, clock_timestamp() + make_interval(secs => sqlc.arg(ttl_seconds)::int),
       NULLIF(sqlc.arg(sent_to)::text, ''), u.session_epoch
FROM users u WHERE u.id = sqlc.arg(user_id)
ON CONFLICT (user_id) DO UPDATE
SET token_hash = EXCLUDED.token_hash,
    expires_at = EXCLUDED.expires_at,
    sent_to = EXCLUDED.sent_to,
    account_epoch = EXCLUDED.account_epoch,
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
-- spent and does nothing. That holds through Reset too: its IsLive check
-- (PasswordResetTokenIsLive) looks at the link alone, so such a link reaches
-- this statement and is spent here. No row back means the link did not work for any
-- reason: unknown, used, replaced, expired, or an account that cannot have its
-- password set. The caller does not tell those apart.
--
-- An account with an empty password_hash is given a password only when it is
-- allowed to choose a first one (first_password_allowed, set by the CSV import).
-- Otherwise it signs in through an identity provider, or was created without a
-- password: a link made before it lost its password, or for one that never had
-- it, spends itself and changes nothing. Both conditions are judged at the
-- write, so an SSO link made after the mail went out, which clears the flag,
-- wins.
--
-- The same goes for a link made before the account's security epoch last moved
-- (a password set or changed, sign out everywhere): a mailed link must not
-- undo the recovery that came after it. And for a link mailed to an address the
-- account no longer has: the reset proves that mailbox, not the current one. A
-- link with no recorded address (NULL) matches nothing and is refused.
--
-- Also clears must_change_password: this is the account holder choosing a
-- password, which is what that flag is waiting for (#497).
WITH spent AS (
    DELETE FROM password_reset_tokens
    WHERE password_reset_tokens.token_hash = $1
      AND password_reset_tokens.expires_at > clock_timestamp()
    RETURNING password_reset_tokens.user_id, password_reset_tokens.sent_to,
              password_reset_tokens.account_epoch
), changed AS (
    UPDATE users
    SET password_hash = $2, first_password_allowed = false, must_change_password = false, temporary_password_expires_at = NULL, session_epoch = users.session_epoch + 1, updated_at = now()
    FROM spent
    WHERE users.id = spent.user_id
      AND users.deleted_at IS NULL
      AND NOT users.disabled
      AND NOT users.service_account
      AND (users.password_hash <> '' OR users.first_password_allowed)
      AND users.session_epoch = spent.account_epoch
      AND lower(users.email) = lower(spent.sent_to)
    RETURNING users.id, users.email
), ended AS (
    DELETE FROM sessions WHERE sessions.user_id IN (SELECT id FROM changed) RETURNING sessions.id
), connections AS (
    -- MCP connections: a reset by emailed link is a recovery, so whoever
    -- held the account must not keep an assistant connected through it. See
    -- DisableUserUnlessLastAdmin in users.sql.
    DELETE FROM oauth_grants g USING changed WHERE g.user_id = changed.id RETURNING g.id
), pending AS (
    DELETE FROM oauth_authorization_requests r USING changed WHERE r.user_id = changed.id RETURNING r.id
)
-- The address the link was sent to, and the account's address as it is now.
SELECT changed.id, changed.email, spent.sent_to,
       (SELECT count(*) FROM connections)::bigint AS connections_revoked
FROM changed
JOIN spent ON spent.user_id = changed.id;

-- name: PasswordResetTokenIsLive :one
-- Whether there is an unexpired link for this hash, without spending it: the
-- check Reset makes before it pays for a bcrypt hash, so an anonymous caller
-- with a made-up link costs one indexed read (C-05).
--
-- It speaks for the LINK and only the link: the hash and the deadline, the two
-- conditions RedeemPasswordResetToken's first CTE puts on it. Not the account.
-- A link for an account that was disabled, deleted or left without a password
-- must still reach Redeem, which spends it whether or not the account can take
-- the change; judging the account here would leave that link in the table, to
-- work again if the account came back inside its 30 minutes. Redeem still
-- decides, atomically; this only lets a link that cannot work at all stop
-- early.
SELECT EXISTS (
    SELECT 1
    FROM password_reset_tokens
    WHERE token_hash = $1
      AND expires_at > clock_timestamp()
) AS live;

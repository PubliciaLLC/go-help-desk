-- name: GetSession :one
-- Only unexpired rows: an expired session must behave exactly like a missing
-- one, so a stale row cannot authenticate anybody between sweeps.
--
-- The join makes a disabled or deleted user's session behave the same way.
-- Disabling already deletes a user's sessions, but that is a write racing the
-- login it is meant to stop: a disable landing between the password check and
-- the session INSERT deleted nothing and left a live session behind. Deciding
-- it here instead means there is no window to lose — the row simply does not
-- load. This costs no extra round trip, since the session lookup already
-- queries the database on every authenticated request.
--
-- A service user (an OAuth client's identity, #420) never signs in, so no
-- session for one loads either. Nothing writes such a session; this keeps the
-- guarantee from depending on that.
--
-- LEFT JOIN, and user_id IS NULL passes: the OIDC flow writes state (nonce,
-- PKCE verifier) into a session before anybody has authenticated, and an inner
-- join would drop those and break the login it is protecting.
-- The role comes back with it, and it is the one in the database rather than
-- the one in the cookie.
--
-- The session payload carries a role, written when the session was minted.
-- That made the cookie the authority on what somebody may do, and it went
-- stale exactly when it mattered: demoting an administrator revokes their
-- sessions, but a request already in flight — a password change, which the
-- account holder can time and which spends 50-odd milliseconds hashing —
-- finished afterwards and minted a NEW session carrying the role it had read
-- on the way in. The demotion was in the database and the attacker was an
-- administrator again. Measured: the demotion landed 52ms into a 93ms
-- request, and the re-issued cookie read /admin/users afterwards.
--
-- Disabling and deleting were never vulnerable to this, because the join
-- below already drops those rows on every request. Role was the one piece of
-- authority left being carried rather than looked up.
--
-- The epoch is the same idea for everything else a recovery ends. A change
-- that ends the account's sessions deletes only the rows that exist when its
-- delete runs; a row written while it waited for the account, or minted after
-- it by a request authenticated before it, escapes the delete. Every such
-- change adds one to users.session_epoch in its own statement, and a session
-- carries the epoch it was minted under, so those rows do not load: a stale
-- session is exactly a missing one. One more column compared in a join this
-- read already makes.
-- The factors come back with the row, for the session store to compute
-- Restricted at load. Read from the account the join found; a session with no
-- user (the pre-login case) gets FALSE, an empty fingerprint and no passkeys.
-- COALESCE keeps every column non-null, so a scan never fails on NULL.
SELECT sqlc.embed(s), u.role AS user_role,
       COALESCE(u.mfa_enabled, FALSE) AS mfa_enabled,
       CAST(COALESCE(CASE WHEN u.mfa_enabled THEN u.mfa_fp END, '') AS text) AS totp_fp,
       ARRAY(SELECT c.id FROM webauthn_credentials c WHERE c.user_id = u.id)::uuid[] AS passkey_ids
FROM sessions s
LEFT JOIN users u ON u.id = s.user_id
WHERE s.id = $1
  AND s.expires_at > clock_timestamp()
  AND (s.user_id IS NULL OR (u.disabled = FALSE AND u.deleted_at IS NULL AND u.service_account = FALSE
                             AND s.account_epoch = u.session_epoch));

-- name: UpsertSession :exec
-- The lifetime is a duration in seconds, not a timestamp, so that expires_at is
-- computed by the database — from clock_timestamp(), not now().
--
-- It used to arrive as an absolute time from Go's clock while GetSession and
-- DeleteExpiredSessions compared it against Postgres now(). Two clocks decided
-- one lifetime: any skew between the application host and the database shortened
-- every session by the offset, and skew larger than the session lifetime made
-- every session expire the moment it was written — a login that appears to
-- succeed and then does not, with nothing in the logs to say why. Nothing here
-- needs the application's clock, so it no longer uses it.
--
-- clock_timestamp() rather than now(), because now() is transaction-scoped: it
-- returns the transaction's START time, so saving a session inside a
-- transaction that has been open a while silently shortens it. Measured: a
-- 3-second lifetime written 2 seconds into a transaction comes out as 0.99
-- seconds, and a transaction older than the lifetime would write a row that is
-- already expired — a login that reports success and then does not work.
-- clock_timestamp() is the real time at statement execution and does not care
-- how old the transaction is. The read and the sweep below use it for the same
-- reason inverted: a frozen, earlier now() would keep an expired session
-- loading.
--
-- account_epoch is the account's security epoch the session was minted under
-- (see GetSession): read with the credential at sign-in, copied from the
-- session being replaced on every re-mint, never read from the account here.
--
-- ends_at is the session's absolute end, set when its sign-in made it and
-- carried unchanged by every re-mint, so no re-mint can move it. NULL (a session
-- nobody has signed in to) is ignored by LEAST.
INSERT INTO sessions (id, user_id, data, expires_at, account_epoch)
VALUES ($1, $2, $3,
        LEAST(clock_timestamp() + make_interval(secs => sqlc.arg(lifetime_seconds)::int), sqlc.narg(ends_at)::timestamptz),
        sqlc.arg(account_epoch))
ON CONFLICT (id) DO UPDATE
SET user_id       = EXCLUDED.user_id,
    data          = EXCLUDED.data,
    expires_at    = EXCLUDED.expires_at,
    account_epoch = EXCLUDED.account_epoch,
    updated_at    = now();

-- name: DeleteSession :execrows
-- Reports how many rows went: a re-mint that finds its own row already gone
-- (ended while the request was in flight) must refuse rather than mint. An
-- expired row counts as gone, as it does for GetSession; the sweep removes it.
DELETE FROM sessions WHERE id = $1 AND expires_at > clock_timestamp();

-- name: ListSessionsOfUserForUpdate :many
-- Every session row a user holds, locked, with its payload, so the store can
-- decide which of them a factor change ends or restricts by what each one
-- proved. Taken after the account's row (the lock order is users, then session
-- rows, then credentials): a session minted by a request that committed
-- before the lock is in the list, and one minted after waits for the lock and
-- is refused by its epoch.
SELECT id, data FROM sessions WHERE user_id = $1 FOR UPDATE;

-- name: DeleteSessionsByID :execrows
-- Deletes the listed sessions and reports how many went. The store passes only
-- ids it read for the account under the lock.
DELETE FROM sessions WHERE id = ANY(sqlc.arg(ids)::text[]);

-- name: DeleteSessionsForUser :exec
-- Every session a user holds. Used for disable, role change, password change
-- and MFA reset — the events after which a cookie minted under the old state
-- must stop working.
DELETE FROM sessions WHERE user_id = $1;

-- name: DeleteExpiredSessions :execrows
-- Up to batch rows, called in a loop, as DeleteExpiredRateLimits is and for the
-- same reasons, the repeated expiry test included: a session saved again while
-- this statement waits for its row is live and must stay.
DELETE FROM sessions
WHERE expires_at <= clock_timestamp()
  AND id IN (
    SELECT id FROM sessions
    WHERE expires_at <= clock_timestamp()
    ORDER BY expires_at
    LIMIT sqlc.arg(batch)::int
);

-- name: SpendSAMLHandover :execrows
-- One row affected: this is the cookie's first use. Zero: it was spent before.
-- ON CONFLICT rather than SELECT-then-INSERT, so that two concurrent requests
-- carrying the same cookie cannot both see "not spent" (#337).
INSERT INTO spent_saml_handovers (token_hash) VALUES ($1)
ON CONFLICT (token_hash) DO NOTHING;

-- name: DeleteStaleSAMLHandovers :exec
-- A row only has to outlive the cookie it records. The cookie lives 5 minutes
-- (auth.SAMLHandoverMaxAge). A day leaves a wide margin for clock differences
-- between the replica that minted the cookie (whose clock sets its expiry) and
-- this database (whose clock sets spent_at).
DELETE FROM spent_saml_handovers WHERE spent_at < clock_timestamp() - interval '1 day';

-- name: LockUserForKeyShare :one
-- Takes the account's row FOR KEY SHARE for a session rotation. It conflicts
-- with the FOR UPDATE a factor write holds, so a rotation queued behind such a
-- write runs after it, and finds its own row gone if the write ended it
-- (sessionstore.Rotate). A rotation that finds no account returns no row.
SELECT id FROM users WHERE id = $1 FOR KEY SHARE;

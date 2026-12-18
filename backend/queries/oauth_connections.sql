-- name: GetPublicClientByMetadataHash :one
SELECT * FROM oauth_public_clients WHERE metadata_hash = $1;

-- name: GetPublicClientByClientID :one
SELECT * FROM oauth_public_clients WHERE client_id = $1;

-- name: EvictUnusedClients :execrows
-- Makes room: deletes the oldest never-used clients (never approved, no
-- connection, no live request) until fewer than max_unused remain, so the cap
-- is a row bound and not a lock-out. A client someone is authorizing is kept.
DELETE FROM oauth_public_clients
WHERE id IN (
    SELECT c.id FROM oauth_public_clients c
    WHERE c.last_used_at IS NULL
      AND NOT EXISTS (SELECT 1 FROM oauth_grants g WHERE g.client_id = c.id)
      AND NOT EXISTS (SELECT 1 FROM oauth_authorization_requests r
                      WHERE r.client_id = c.id AND r.expires_at > now())
    ORDER BY c.created_at, c.id
    LIMIT greatest(0, (SELECT count(*) FROM oauth_public_clients WHERE last_used_at IS NULL)
                      - (sqlc.arg(max_unused)::int - 1))
);

-- name: InsertPublicClient :exec
-- A unique violation on metadata_hash: a concurrent identical registration
-- won; re-read by hash.
INSERT INTO oauth_public_clients (id, client_id, metadata_hash, client_name, redirect_uris, software_id, software_version)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: MarkClientUsed :exec
-- Throttled: an app's one shared row is written on every approval and exchange
-- in the organisation, so a use within the hour of the last one changes nothing.
-- "Never used" (NULL) still becomes used at once.
UPDATE oauth_public_clients SET last_used_at = now()
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 hour');

-- name: InsertAuthorizationRequestUnderCaps :execrows
-- Pending and error requests alike. 0 rows (the rate_limited page): this
-- origin holds max_per_origin_client live unapproved requests for this client,
-- or max_per_origin in all, or max_total rows are live in all (a last-resort
-- bound, far above anything honest). An approved request no longer counts
-- against its origin: it took a session, and a shared address (an office) must
-- not run out of room by people connecting successfully. Every expiry is written here, from the
-- database's clock and a lifetime: the application's clock never meets it.
INSERT INTO oauth_authorization_requests
    (id, handle_hash, binding_hash, client_id, origin_key, redirect_uri, redirect_sent, state, error_code,
     code_challenge, scopes, resource, expires_at)
SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, now() + make_interval(secs => sqlc.arg(ttl_seconds)::float8)
WHERE (SELECT count(*) FROM oauth_authorization_requests
       WHERE origin_key = $5 AND client_id = $4 AND user_id IS NULL AND expires_at > now()) < sqlc.arg(max_per_origin_client)::int
  AND (SELECT count(*) FROM oauth_authorization_requests
       WHERE origin_key = $5 AND user_id IS NULL AND expires_at > now()) < sqlc.arg(max_per_origin)::int
  AND (SELECT count(*) FROM oauth_authorization_requests
       WHERE expires_at > now()) < sqlc.arg(max_total)::int;

-- name: GetConnectRequest :one
-- The consent page's read: a live request (pending or error), by handle and binding.
SELECT r.*, c.client_id AS public_client_id, c.client_name, c.redirect_uris
FROM oauth_authorization_requests r
JOIN oauth_public_clients c ON c.id = r.client_id
WHERE r.handle_hash = $1 AND r.binding_hash = $2 AND r.user_id IS NULL AND r.expires_at > now();

-- name: RequestHandleExists :one
-- Tells "other browser" (handle live, binding wrong) from "not found".
SELECT EXISTS (SELECT 1 FROM oauth_authorization_requests
               WHERE handle_hash = $1 AND user_id IS NULL AND expires_at > now());

-- name: ClientFirstSeen :one
SELECT NOT EXISTS (SELECT 1 FROM oauth_grants WHERE client_id = $1);

-- name: CountGrantsForUserClient :one
SELECT count(*) FROM oauth_grants WHERE user_id = $1 AND client_id = $2;

-- name: LockUserForGrant :one
-- First statement of the approval transaction. NO KEY UPDATE is enough to
-- serialise one person's approvals, and unlike FOR UPDATE it does not block
-- every other transaction's foreign-key insert naming this person
-- (audit_log.actor_id among others) until the approval commits.
SELECT id, role FROM users
WHERE id = $1 AND deleted_at IS NULL AND NOT disabled AND NOT service_account
FOR NO KEY UPDATE;

-- name: ApprovingSessionLive :one
-- Second statement of the approval transaction, after LockUserForGrant: the
-- session the approval was made from still exists and is this person's. The
-- middleware checked it before the handler ran, but a change that ends the
-- account's connections may have committed while the approval waited for the
-- row: every such change ends the account's sessions in its own transaction,
-- so a session gone here is a recovery or a sign-out that came first, and the
-- approval must make nothing. A plain read: the row lock above orders this
-- against every such change.
--
-- And the session's epoch is the account's (see GetSession in sessions.sql):
-- a session written while such a change waited, or minted after it by a
-- request in flight across it, still exists but is stale, and approves nothing.
SELECT EXISTS (SELECT 1 FROM sessions s JOIN users u ON u.id = s.user_id
               WHERE s.id = sqlc.arg(session_id) AND s.user_id = sqlc.arg(user_id)
                 AND s.expires_at > clock_timestamp() AND s.account_epoch = u.session_epoch);

-- name: DeleteGrantsForUserClient :many
-- "Also disconnect my older connections to this app".
DELETE FROM oauth_grants WHERE user_id = $1 AND client_id = $2 RETURNING id, scopes, redirect_uri;

-- name: InsertGrantUnderCap :execrows
-- After LockUserForGrant (and any DeleteGrantsForUserClient) in the same
-- transaction. 0 rows: the person holds max_grants connections.
INSERT INTO oauth_grants (id, user_id, client_id, scopes, resource, redirect_uri, expires_at)
SELECT $1, $2, $3, $4, $5, sqlc.arg(redirect_uri), now() + make_interval(secs => sqlc.arg(ttl_seconds)::float8)
WHERE (SELECT count(*) FROM oauth_grants g WHERE g.user_id = $2) < sqlc.arg(max_grants)::int;

-- name: ApproveAuthorizationRequest :execrows
UPDATE oauth_authorization_requests
SET user_id = $3, grant_id = $4, scopes = $5, code_hash = $6,
    code_expires_at = now() + make_interval(secs => sqlc.arg(code_ttl_seconds)::float8)
WHERE handle_hash = $1 AND binding_hash = $2 AND user_id IS NULL AND error_code IS NULL AND expires_at > now();

-- name: DeleteConnectRequest :one
-- Deny: a pending request only (an error request is dismissed by following its
-- link, and is left to expire). Returns what the redirect needs.
DELETE FROM oauth_authorization_requests
WHERE handle_hash = $1 AND binding_hash = $2 AND user_id IS NULL AND error_code IS NULL AND expires_at > now()
RETURNING redirect_uri, state;

-- name: LockGrantOfCode :one
-- Lock order: the connection's row first, then the code's row. A delete of the
-- connection takes the connection and then reaches for the request row its
-- cascade clears; a spend that took the request row first and then needed the
-- connection (the token insert's foreign key) would close a cycle. NO KEY UPDATE
-- is enough: it excludes a delete and another spend, not the key-share lock the
-- token insert takes. No row: the code is unknown, or its connection is gone.
SELECT g.id FROM oauth_authorization_requests r
JOIN oauth_grants g ON g.id = r.grant_id
WHERE r.code_hash = $1
FOR NO KEY UPDATE OF g;

-- name: SpendAuthorizationCode :one
UPDATE oauth_authorization_requests r
SET code_used_at = now()
FROM oauth_grants g, oauth_public_clients c, users u
WHERE r.code_hash = $1 AND r.code_used_at IS NULL AND r.code_expires_at > now()
  AND g.id = r.grant_id AND c.id = r.client_id AND u.id = r.user_id
RETURNING r.grant_id, r.user_id, r.redirect_uri, r.redirect_sent, r.code_challenge, r.resource, r.scopes,
          c.client_id AS public_client_id, c.id AS client_row_id,
          u.disabled, u.deleted_at, u.service_account;

-- name: ReplayedCodeGrant :one
SELECT grant_id FROM oauth_authorization_requests WHERE code_hash = $1 AND code_used_at IS NOT NULL;

-- name: InsertToken :one
-- The token lives ttl_seconds, or until its connection ends if that is sooner.
-- Returns the seconds it has left, the token response's expires_in.
INSERT INTO oauth_tokens (token_hash, grant_id, kind, scopes, expires_at)
VALUES ($1, $2, $3, $4,
        LEAST(now() + make_interval(secs => sqlc.arg(ttl_seconds)::float8),
              (SELECT g.expires_at FROM oauth_grants g WHERE g.id = $2)))
RETURNING floor(extract(epoch FROM expires_at - now()))::int AS expires_in;

-- name: LockGrantOfRefreshToken :one
-- The same lock order as LockGrantOfCode, for a refresh token: the connection
-- first, then the token's row. It also serialises two parallel refreshes of one
-- connection, which is what lets the second find the first's spend and land in
-- the grace window.
SELECT g.id FROM oauth_tokens t
JOIN oauth_grants g ON g.id = t.grant_id
WHERE t.token_hash = $1
FOR NO KEY UPDATE OF g;

-- name: SpendRefreshToken :one
-- used_at is clock_timestamp(), the moment of the spend, and SpentRefreshToken
-- reads the same clock: the grace window is decided by one clock.
UPDATE oauth_tokens t
SET used_at = clock_timestamp()
FROM oauth_grants g, oauth_public_clients c, users u
WHERE t.token_hash = $1 AND t.kind = 'refresh' AND t.used_at IS NULL AND t.expires_at > now()
  AND g.id = t.grant_id AND g.expires_at > now()
  AND c.id = g.client_id AND c.client_id = sqlc.arg(public_client_id)
  AND u.id = g.user_id
RETURNING g.id AS grant_id, g.user_id, g.scopes, g.resource,
          u.disabled, u.deleted_at, u.service_account;

-- name: SpentRefreshToken :one
-- After SpendRefreshToken found nothing: a rotated token presented again.
-- in_grace decides between the grace window and reuse, by the database's clock.
SELECT grant_id,
       (clock_timestamp() - used_at) <= make_interval(secs => sqlc.arg(grace_seconds)::float8) AS in_grace
FROM oauth_tokens
WHERE token_hash = $1 AND kind = 'refresh' AND used_at IS NOT NULL;

-- name: LookupConnectionToken :one
SELECT g.id AS grant_id, t.scopes, g.resource, g.last_used_at,
       u.id AS user_id, u.role, u.disabled, u.deleted_at, u.service_account
FROM oauth_tokens t
JOIN oauth_grants g ON g.id = t.grant_id
JOIN users u ON u.id = g.user_id
WHERE t.token_hash = $1 AND t.kind = 'access' AND t.expires_at > now() AND g.expires_at > now();

-- name: TouchGrant :exec
UPDATE oauth_grants SET last_used_at = now() WHERE id = $1;

-- name: GrantByTokenAndClient :one
SELECT g.id FROM oauth_tokens t
JOIN oauth_grants g ON g.id = t.grant_id
JOIN oauth_public_clients c ON c.id = g.client_id
WHERE t.token_hash = $1 AND c.client_id = $2;

-- name: GetGrantWithClient :one
SELECT g.*, c.client_name, c.redirect_uris, c.software_id, c.software_version
FROM oauth_grants g JOIN oauth_public_clients c ON c.id = g.client_id WHERE g.id = $1;

-- name: DeleteGrant :one
DELETE FROM oauth_grants WHERE id = $1 RETURNING id, user_id, client_id, scopes, redirect_uri;

-- name: DeleteGrantForUser :one
DELETE FROM oauth_grants WHERE id = $1 AND user_id = $2 RETURNING id, client_id, scopes, redirect_uri;

-- name: DeleteGrantsForUser :many
-- Every connection of one person and every request they approved, spent or not.
-- Only after LockUserForConnectionEnd in the same transaction (the store runs
-- both): an approval holding the account's row has an insert this statement
-- cannot see, so it waits for the row first, and its snapshot then has it.
WITH pending AS (
    DELETE FROM oauth_authorization_requests r WHERE r.user_id = $1 RETURNING r.id
)
DELETE FROM oauth_grants g WHERE g.user_id = $1 RETURNING g.id, g.client_id, g.scopes, g.redirect_uri;

-- name: EndSessionsOfUser :one
-- Ends every session of one person, in the transaction that ends their
-- connections (sign out everywhere with the box ticked; a suspected cloned key;
-- the first second factor): adds one to the account's security epoch and
-- deletes the session rows, so a session minted afterwards by a request that
-- was already in flight is dead too (see GetSession in sessions.sql).
--
-- from_epoch, when given, is the epoch of the session asking (the first second
-- factor, whose caller is handed a new session under the new epoch): the
-- account changes only while it still has that epoch. Returns the new epoch;
-- no row when from_epoch is stale (a recovery came first: the asking session
-- is itself ended) or the account does not exist.
WITH bumped AS (
    UPDATE users SET session_epoch = session_epoch + 1
    WHERE users.id = sqlc.arg(user_id)
      AND (sqlc.narg(from_epoch)::bigint IS NULL OR users.session_epoch = sqlc.narg(from_epoch)::bigint)
    RETURNING users.id, users.session_epoch
), ended AS (
    DELETE FROM sessions s USING bumped WHERE s.user_id = bumped.id RETURNING s.id
)
SELECT bumped.session_epoch FROM bumped;

-- name: DeleteGrantsForClient :many
DELETE FROM oauth_grants WHERE client_id = $1 RETURNING id, user_id, scopes, redirect_uri;

-- name: LockAllUsersForConnectionEnd :exec
-- First statement of an org-wide disconnect (DELETE /admin/connections, with or
-- without an app). Takes EVERY account's row FOR NO KEY UPDATE, the lock an
-- approval holds (LockUserForGrant), in id order: an approval in flight on any
-- account is waited for, so the delete that follows sees its connection, and
-- one that comes after is the person's own. Every account, not only those with
-- a connection: a first approval is the case this exists for. Ordered by id so
-- two of these cannot deadlock with each other.
SELECT id FROM users ORDER BY id FOR NO KEY UPDATE;

-- name: DeleteAllGrants :execrows
DELETE FROM oauth_grants;

-- name: ListGrantsForUser :many
SELECT g.id, g.scopes, g.redirect_uri, g.created_at, g.expires_at, g.last_used_at,
       c.id AS client_row_id, c.client_name, c.redirect_uris, c.software_id, c.software_version
FROM oauth_grants g JOIN oauth_public_clients c ON c.id = g.client_id
WHERE g.user_id = $1 ORDER BY g.created_at DESC, g.id;

-- name: ListGrants :many
-- Admin org view; client NULL lists all.
SELECT g.id, g.scopes, g.redirect_uri, g.created_at, g.expires_at, g.last_used_at,
       c.id AS client_row_id, c.client_name, c.redirect_uris, c.software_id, c.software_version,
       u.id AS owner_user_id, u.display_name, u.email, u.role,
       count(*) OVER () AS total
FROM oauth_grants g
JOIN oauth_public_clients c ON c.id = g.client_id
JOIN users u ON u.id = g.user_id
WHERE (sqlc.narg(client_row_id)::uuid IS NULL OR g.client_id = sqlc.narg(client_row_id))
ORDER BY c.client_name NULLS LAST, g.created_at DESC, g.id
LIMIT $1 OFFSET $2;

-- name: CleanupAuthorizationRequests :execrows
-- Anything over a day old (an approved request keeps its row that long: a code
-- presented again is how a replay is told from an unknown code), and a request
-- nobody approved once it has expired.
DELETE FROM oauth_authorization_requests
WHERE created_at < now() - interval '1 day'
   OR (user_id IS NULL AND expires_at < now());

-- name: CleanupTokens :execrows
DELETE FROM oauth_tokens WHERE expires_at < now();

-- name: CleanupGrants :execrows
DELETE FROM oauth_grants g
WHERE g.expires_at < now()
   OR (g.created_at < now() - interval '1 hour'
       AND NOT EXISTS (SELECT 1 FROM oauth_tokens t
                       WHERE t.grant_id = g.id AND t.kind = 'refresh'
                         AND t.used_at IS NULL AND t.expires_at > now()));

-- name: CleanupPublicClients :execrows
DELETE FROM oauth_public_clients c
WHERE NOT EXISTS (SELECT 1 FROM oauth_grants g WHERE g.client_id = c.id)
  AND NOT EXISTS (SELECT 1 FROM oauth_authorization_requests r WHERE r.client_id = c.id AND r.expires_at > now())
  AND ((c.last_used_at IS NULL AND c.created_at < now() - interval '24 hours')
       OR COALESCE(c.last_used_at, c.created_at) < now() - interval '30 days');

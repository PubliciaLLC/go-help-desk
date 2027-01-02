-- name: CreateAPIKey :execrows
-- The owner must still be able to hold a key, and still be who the caller
-- checked the scopes against, when the key is written: the owner's row is read
-- FOR SHARE, which waits for a concurrent disable, delete or role change (each
-- an UPDATE of that row) and then sees its result, so a key cannot slip in
-- beside the statement that deleted the others.
--
--   * role = $9 is the role the scopes were checked against (WithinRole). A
--     demotion that lands between that check and this insert leaves a key the
--     new role could not have been issued; the caller is told the role changed
--     and asks again.
--   * NOT service_account: a service user (an OAuth client's identity) has its
--     own credential and never holds a key.
--   * At most 25 keys per account (C-13), expired ones included; the count can
--     be passed by creates at the same instant, accepted as a tidiness cap.
--
--   * creator_epoch, when given, is the security epoch of the session the key
--     is made from, and the creator's row (created_by) must still have it,
--     read FOR SHARE like the owner's: a recovery of the creator's account
--     (each an UPDATE of that row, bumping the epoch) that lands while the
--     request is in flight refuses the key, which would otherwise outlive the
--     recovery its session did not. NULL: no session made it (a test's seed).
--
-- Lock order: the creator's row, then the owner's. The creator's EXISTS does
-- not refer to the owner, so the planner makes it the statement's one-time
-- filter, run before the owner is scanned (EXPLAIN shows it). With the owner a
-- staff member, or the creator themself, that is the lifecycle statements'
-- order (every administrator by id, then the target): they queue, and never
-- cycle. An owner who is another administrator can sort below the creator and
-- cross them; no route issues that key (cannot_issue_for_administrator), and
-- the store runs the statement again if one is ever killed (dbretry), as it
-- would after a change of plan. Do not lock the two rows in id order: a staff
-- owner whose id sorts below the creator's would then cycle with a disable.
--
-- 0 rows: refused (the caller re-reads the owner and the creator to say why).
--
-- The other order, a disable, delete or role change that STARTS while this
-- statement is mid-flight, is not covered by this lock: that statement took its
-- snapshot before this key committed, so its own DELETE does not see it. It is
-- covered by the lifecycle statements (users.sql), which delete again, in a
-- second statement of the same transaction, once they hold the owner's row.
WITH owner AS (
    SELECT u.id FROM users u
    WHERE u.id = sqlc.arg(user_id) AND NOT u.disabled AND u.deleted_at IS NULL AND NOT u.service_account
      AND u.role <> 'user' AND u.role = sqlc.arg(role)
    FOR SHARE
), creator AS (
    SELECT c.id FROM users c
    WHERE c.id = sqlc.narg(created_by) AND c.session_epoch = sqlc.narg(creator_epoch)::bigint
    FOR SHARE
)
INSERT INTO api_keys (id, name, hashed_token, user_id, scopes, expires_at, created_at, created_by)
SELECT sqlc.arg(id), sqlc.arg(name), sqlc.arg(hashed_token), owner.id, sqlc.arg(scopes), sqlc.narg(expires_at), sqlc.arg(created_at), sqlc.narg(created_by) FROM owner
WHERE (sqlc.narg(creator_epoch)::bigint IS NULL OR EXISTS (SELECT 1 FROM creator))
  AND (SELECT count(*) FROM api_keys held WHERE held.user_id = sqlc.arg(user_id)) < 25;

-- name: CountAPIKeysByUser :one
-- Every key the account holds, expired ones included: what the cap counts.
SELECT count(*) FROM api_keys WHERE user_id = $1;

-- name: GetAPIKeyByHash :one
SELECT * FROM api_keys WHERE hashed_token = $1;

-- name: UpdateAPIKeyLastUsed :exec
UPDATE api_keys SET last_used_at = $2 WHERE id = $1;

-- name: DeleteAPIKey :execrows
DELETE FROM api_keys WHERE id = $1;

-- name: DeleteAPIKeyForUser :execrows
-- The self-service revoke (#450): the owner is part of the statement, so a key
-- that is somebody else's deletes nothing and is indistinguishable from one
-- that does not exist.
DELETE FROM api_keys WHERE id = $1 AND user_id = $2;

-- name: DeleteAllAPIKeysForUser :execrows
-- Every key a user owns, for an administrator's password reset that asks to
-- revoke them too (#450). Returns how many, which the audit entry records.
DELETE FROM api_keys WHERE user_id = $1;

-- name: ListAPIKeysByUser :many
SELECT * FROM api_keys WHERE user_id = $1 ORDER BY created_at DESC;

-- name: ListAPIKeysWithOwner :many
-- key_id NULL lists every key; a value lists that one key. The owner comes
-- from the same row set so the admin page can show whose each key is.
SELECT k.*, u.email AS owner_email, u.display_name AS owner_name
FROM api_keys k
JOIN users u ON u.id = k.user_id
WHERE (sqlc.narg(key_id)::uuid IS NULL OR k.id = sqlc.narg(key_id)::uuid)
ORDER BY k.created_at DESC;

-- name: CreateOAuthClient :exec
-- Creates the client AND its service user (#420) as one statement, so a
-- failure on either leaves neither: a client with no user cannot act, and a
-- user with no client is an orphan nobody can see the reason for.
--
-- The user is named after the client, staff, with no password, no factor and
-- no SSO identity (the users_service_account_inert constraint insists). Its
-- address is made from the client's id: it only has to be unique, and
-- ".invalid" (RFC 2606) can never receive mail. The oauth_clients foreign key
-- is checked at the end of the statement, so inserting both here is fine.
WITH u AS (
    INSERT INTO users (id, email, display_name, role, service_account, created_at, updated_at)
    VALUES (sqlc.arg(user_id), 'oauth-' || sqlc.arg(id)::uuid || '@service-account.invalid',
            sqlc.arg(name), 'staff', TRUE, sqlc.arg(created_at), sqlc.arg(created_at))
)
INSERT INTO oauth_clients (id, client_id, hashed_secret, name, scopes, created_at, user_id)
VALUES (sqlc.arg(id), sqlc.arg(client_id), sqlc.arg(hashed_secret), sqlc.arg(name), sqlc.arg(scopes),
        sqlc.arg(created_at), sqlc.arg(user_id));

-- name: TouchOAuthClient :exec
-- Stamps a client's use: a token was issued to it. Best effort at the caller; the
-- column is only there so an administrator can find an integration nobody uses.
--
-- clock_timestamp(), not now(): now() is the start of the transaction, and one
-- clock decides (see IssuePasswordResetToken). Throttled to once a minute, so a
-- client that polls for tokens is not a row lock a second; a minute is far
-- finer than anyone reading "last used" needs. The first use always writes.
UPDATE oauth_clients
SET last_used_at = clock_timestamp()
WHERE id = $1
  AND (last_used_at IS NULL OR last_used_at < clock_timestamp() - interval '1 minute');

-- name: GetOAuthClientWithUser :one
-- The client and the service user it acts as, in one round trip: BearerAuth
-- runs this on every request. A deleted client matches nothing, which is what
-- revokes its outstanding tokens; the user's own state (disabled, deleted)
-- comes back for the caller to judge.
SELECT sqlc.embed(oauth_clients), sqlc.embed(users)
FROM oauth_clients
JOIN users ON users.id = oauth_clients.user_id
WHERE oauth_clients.client_id = $1;

-- name: DeleteOAuthClient :execrows
-- Deletes the client and soft-deletes its service user in one statement, still
-- reporting rows affected so an unknown id stays a 404 (#431). The user is
-- kept, not removed: tickets and replies it wrote keep their author's name.
WITH soft AS (
    UPDATE users SET deleted_at = now(), updated_at = now()
    WHERE users.id = (SELECT user_id FROM oauth_clients WHERE oauth_clients.id = $1)
      AND deleted_at IS NULL
)
DELETE FROM oauth_clients WHERE oauth_clients.id = $1;

-- name: ListOAuthClients :many
SELECT * FROM oauth_clients ORDER BY name;

-- name: GetOAuthClientNameByUser :one
-- The client a service user belongs to, for the message that says to delete
-- the client instead.
SELECT name FROM oauth_clients WHERE user_id = $1;

-- name: ListOAuthClientGroups :many
-- Every client's groups in one query, for the client list: a client's groups
-- are its service user's, and asking per row would be a query per client.
SELECT c.id AS client_row_id, g.id AS group_id, g.name AS group_name
FROM oauth_clients c
JOIN group_members gm ON gm.user_id = c.user_id
JOIN groups g ON g.id = gm.group_id
ORDER BY g.name;

-- name: ListOAuthClientsWithoutGroups :many
-- The clients that will act and see nothing once ticket scope is enforced: a
-- staff member's scope is their groups', so a client whose user is in none
-- sees no ticket. A switched-off client is not one of them (it acts as
-- nobody), which is what lets the warning clear by disabling it.
SELECT c.name
FROM oauth_clients c
JOIN users u ON u.id = c.user_id
WHERE u.deleted_at IS NULL
  AND u.disabled = FALSE
  AND NOT EXISTS (SELECT 1 FROM group_members gm WHERE gm.user_id = u.id)
ORDER BY c.name;

-- name: CreateWebhookConfig :exec
INSERT INTO webhook_configs (id, url, events, secret, enabled, created_at, payload_format, ticket_filter, api_key_id, message_layouts)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: GetWebhookConfig :one
SELECT * FROM webhook_configs WHERE id = $1;

-- name: UpdateWebhookConfig :exec
-- A new URL clears the last delivery result: it described a different target.
-- (On the right-hand side of SET, "url" is the OLD value.)
UPDATE webhook_configs
SET url = $2, events = $3, secret = $4, enabled = $5, payload_format = $6, ticket_filter = $7,
    api_key_id = $8, message_layouts = $9,
    last_delivery_at     = CASE WHEN url = $2 THEN last_delivery_at END,
    last_delivery_status = CASE WHEN url = $2 THEN last_delivery_status ELSE 0 END,
    last_delivery_error  = CASE WHEN url = $2 THEN last_delivery_error ELSE '' END
WHERE id = $1;

-- name: ReapproveWebhookConfig :execrows
-- A signed-in administrator vouching for a hook a key made: clears the link.
UPDATE webhook_configs SET api_key_id = NULL WHERE id = $1;

-- name: ListPausedWebhookIDs :many
-- Hooks tied to an API key that is no longer a working credential: its row is
-- gone (revoked, or deleted with its owner), it has expired, or its owner is
-- disabled or deleted (APIKeyAuth refuses such a key on every request). Judged
-- from the live rows on every call, so an expiry pauses a hook without any job
-- having run, and a missing key counts the same as a revoked one: this fails
-- CLOSED. webhook_configs.api_key_id is deliberately not a foreign key, or
-- deleting the key would null the link and the hook would look session-made.
-- The instant is passed in, not read from the database: APIKeyAuth judges a
-- key's expiry by the application's clock (auth.APIKey.Expired), and a second
-- clock here would let a dead key's hooks keep firing for as long as the two
-- disagree (#523). One clock, one rule.
SELECT w.id FROM webhook_configs w
WHERE w.api_key_id IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM api_keys k
      JOIN users u ON u.id = k.user_id
      WHERE k.id = w.api_key_id
        AND (k.expires_at IS NULL OR k.expires_at > sqlc.arg(now)::timestamptz)
        AND u.deleted_at IS NULL
        AND u.disabled = FALSE
  );

-- name: DeleteWebhookConfig :execrows
DELETE FROM webhook_configs WHERE id = $1;

-- name: ListEnabledWebhookConfigs :many
SELECT * FROM webhook_configs WHERE enabled = TRUE ORDER BY created_at;

-- name: ListWebhookConfigs :many
-- The admin view: every subscription, enabled or not. The dispatcher keeps
-- using ListEnabledWebhookConfigs.
SELECT * FROM webhook_configs ORDER BY created_at;

-- name: RecordWebhookDelivery :exec
-- Deliveries to one hook run concurrently, across goroutines and replicas.
-- The attempt that STARTED latest wins, so a slow timeout cannot overwrite a
-- newer success. Matching on url drops a result for a URL the hook no longer
-- has. A deleted hook matches nothing, which is fine.
UPDATE webhook_configs
SET last_delivery_at     = sqlc.arg(at)::timestamptz,
    last_delivery_status = sqlc.arg(status),
    last_delivery_error  = sqlc.arg(error_class)
WHERE id = sqlc.arg(id)
  AND url = sqlc.arg(url)
  AND (last_delivery_at IS NULL OR last_delivery_at <= sqlc.arg(at)::timestamptz);

-- name: GetOAuthClientForUpdate :one
-- The client as it is while its delete is written, for the audit entry that
-- says what was removed. FOR UPDATE so a concurrent delete waits, and the entry
-- cannot describe a client the other delete already took.
SELECT * FROM oauth_clients WHERE id = $1 FOR UPDATE;

-- name: SetOAuthClientSecret :execrows
-- Replaces the client's secret hash (#622). The caller holds the row's lock
-- (GetOAuthClientForUpdate), so the entry it writes describes this write.
UPDATE oauth_clients SET hashed_secret = $2 WHERE id = $1;

-- name: GetWebhookConfigForUpdate :one
-- The hook as it is while its change is written, for the audit entry's
-- "before". FOR UPDATE so two edits cannot both claim the same before.
SELECT * FROM webhook_configs WHERE id = $1 FOR UPDATE;

-- name: GetWebhookSecretsForUpdate :many
-- The start-time seal (atreststore) reads the stored webhook secrets under a row
-- lock, so no write lands between the read and the sealed value. A hook with no
-- secret has nothing to seal and is left out.
SELECT id, secret FROM webhook_configs WHERE secret <> '' ORDER BY id FOR UPDATE;

-- name: GetWebhookSecretsPeek :many
-- The verdict of the start guard reads the stored webhook secrets without a row
-- lock (atreststore.Check runs read-only).
SELECT id, secret FROM webhook_configs WHERE secret <> '' ORDER BY id;

-- name: SetWebhookSecret :execrows
-- Stores the sealed secret of one hook. Only atreststore writes it, under the
-- hook's row lock.
UPDATE webhook_configs SET secret = $2 WHERE id = $1;

-- name: DisableUnreadableWebhook :execrows
-- Adoption, for a hook whose signing secret cannot be opened. The secret is
-- cleared and the hook disabled, so it is never sent unsigned.
UPDATE webhook_configs SET secret = '', enabled = false WHERE id = $1 AND secret <> '';

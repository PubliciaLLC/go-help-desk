-- name: CreateGuestAccessToken :exec
INSERT INTO guest_access_tokens (id, ticket_id, token_hash, expires_at, created_at)
VALUES ($1, $2, $3, $4, now());

-- name: GetTicketByGuestToken :one
-- Resolves a raw token's hash to the ticket it names, in one round trip.
--
-- Expiry is decided here rather than in Go so that an expired token behaves
-- exactly like a missing one — the row simply does not load, and there is no
-- branch in the caller that could answer 403 and confirm the token was real.
-- clock_timestamp() rather than now() for the same reason as sessions: now()
-- is the transaction's start time, so two clocks were deciding one lifetime.
--
-- Closed tickets are NOT excluded (#349): closing stops rotating the link
-- instead of revoking it, so the last link sent keeps reading the archive until
-- it expires. Whether a link may WRITE is decided by the caller from the
-- ticket's status (ticket.Service.TicketForGuestWrite), so the one query serves
-- both and the write refusal is the same "not found" as any bad link.
-- A revoked token (its CC was converted to an account) resolves to nothing,
-- the same as a missing one.
--
-- cc_id is NULL for the guest's link and names the CC row for a CC's link. It
-- is returned so the caller can tell the principals apart; the ticket columns
-- are the same list GetTicketByID selects.
-- The explicit column list, not sqlc.embed: tickets carries a search_vector
-- that no caller wants and that has no Go type worth naming.
SELECT t.id, t.tracking_number, t.subject, t.description, t.category_id, t.type_id,
       t.item_id, t.priority, t.status_id, t.assignee_user_id, t.assignee_group_id,
       t.reporter_user_id, t.guest_email, t.resolution_notes, t.resolved_at,
       t.closed_at, t.created_at, t.updated_at, t.guest_name, t.guest_phone,
       t.pending_since, t.sla_paused_seconds, t.reopen_count, t.last_reopened_at, t.paused_seconds_at_last_reopen,
       t.description_format, t.source_channel, g.cc_id
FROM guest_access_tokens g
JOIN tickets t ON t.id = g.ticket_id
WHERE g.token_hash = $1
  AND g.expires_at > clock_timestamp()
  AND g.revoked_at IS NULL;

-- name: CreateCCGuestAccessToken :exec
-- A CC's own link: the same token table, with the row it belongs to.
INSERT INTO guest_access_tokens (id, ticket_id, cc_id, token_hash, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, now());

-- name: TouchGuestAccessToken :exec
-- First use stamps the row. Separate from the lookup so a read of the ticket
-- is not also a write on the hot path when the column is already set.
UPDATE guest_access_tokens SET last_used_at = now()
WHERE token_hash = $1 AND last_used_at IS NULL;

-- name: DeleteGuestAccessTokensForTicket :exec
-- Rotation of the GUEST's link: remove the guest's tokens on the ticket, then
-- insert a replacement in the same transaction. The cc_id IS NULL term keeps
-- the CC links, which rotate per principal (M5). Used only for a ticket that
-- is not Closed: closing no longer revokes (#349), and a Closed ticket's links
-- are added to, never replaced.
-- Second caller (#857): a change of requester away from a guest address revokes
-- the old guest's links whatever the status, so a Closed ticket's guest links
-- are removed there too. The CC links stay.
-- before, when set, spares links made after it: a mail retried for a day must
-- not remove a newer mail's link.
DELETE FROM guest_access_tokens WHERE ticket_id = sqlc.arg(ticket_id) AND cc_id IS NULL
  AND (sqlc.narg(before)::timestamptz IS NULL OR created_at <= sqlc.narg(before));

-- name: DeleteCCGuestAccessTokens :exec
-- Rotation of ONE CC's link. Other CCs and the guest keep theirs.
DELETE FROM guest_access_tokens WHERE cc_id = sqlc.arg(cc_id)
  AND (sqlc.narg(before)::timestamptz IS NULL OR created_at <= sqlc.narg(before));

-- name: GetTicketIDByTrackingAndGuestEmail :one
-- Backs the re-request flow. Matching on both the tracking number and the
-- address means possession of one alone proves nothing, and the caller
-- answers 202 either way so this cannot be used to test whether either
-- exists.
--
-- Closed tickets match (#349): closing no longer revokes access, so a guest may
-- still ask for a link to read their archived ticket. The send-time step adds
-- a read-only link beside the existing ones rather than rotating them.
SELECT id FROM tickets
WHERE tracking_number = $1
  AND guest_email IS NOT NULL
  AND lower(guest_email) = lower($2);

-- name: DeleteExpiredGuestAccessTokens :execrows
-- Housekeeping, not a security control: an expired token already resolves to
-- nothing (GetTicketByGuestToken filters on expiry), so this only stops the
-- table growing, by one row per mail sent on a closed ticket among others.
-- clock_timestamp() for the same reason as the lookup: one clock decides a
-- token's lifetime. One batch, oldest first so idx_guest_access_tokens_expires_at
-- serves it; SKIP LOCKED so a row someone else holds is left for the next sweep
-- and not waited on.
--
-- The batch is a MATERIALIZED CTE, not `id IN (SELECT ... LIMIT n)`: with the
-- subquery inline a nested-loop semi join re-runs it per row of the table, and
-- each re-run skips the rows already deleted and takes the next n, so one batch
-- can delete every expired token. The CTE is evaluated once, whatever the plan.
-- The bad plan is chosen when the table is estimated at about one row (measured
-- at default planner settings).
WITH batch AS MATERIALIZED (
  SELECT old.id FROM guest_access_tokens AS old
  WHERE old.expires_at <= clock_timestamp()
  ORDER BY old.expires_at
  LIMIT sqlc.arg(batch_size)
  FOR UPDATE SKIP LOCKED
)
DELETE FROM guest_access_tokens USING batch WHERE guest_access_tokens.id = batch.id;

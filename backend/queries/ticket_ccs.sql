-- name: InsertTicketCC :execrows
-- The requester's add (§2.7a). An address already on the ticket changes
-- nothing, so a requester can never raise can_reply or staff_grant. Returns 1
-- when the row was inserted, 0 when it was already there. The conflict has no
-- target on purpose: an account already linked on the ticket under another
-- address hits ticket_ccs_ticket_user, not (ticket_id, email), and that is also
-- "already there", not an error.
INSERT INTO ticket_ccs (id, ticket_id, email, user_id, added_by, can_reply, staff_grant, added_by_user_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
ON CONFLICT DO NOTHING;

-- name: UpsertTicketCC :execrows
-- The staff add only (§2.7a, T3). Adds an address to a ticket, or raises the
-- flags of the row it already has. Monotone: can_reply and staff_grant only
-- ever go up. added_by, user_id and created_at are fixed by the first insert and
-- never changed here. Returns 1 when the row was inserted or a flag went up, 0
-- when nothing changed, so the caller knows whether to audit (cc_access_changed)
-- and answer with a write.
-- Precondition, for the caller and not enforced here: the conflict target is
-- (ticket_id, email) only, so an insert for an account already linked on the
-- ticket under another address raises ticket_ccs_ticket_user (23505). The
-- caller, under the ticket lock, first resolves an account's existing row by
-- user_id and upserts by that row's address. Pinned by the WP-8 test
-- TestAddCCs_LinkedAccountUnderNewAddressIsAlreadyThere.
INSERT INTO ticket_ccs (id, ticket_id, email, user_id, added_by, can_reply, staff_grant, added_by_user_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
ON CONFLICT (ticket_id, email) DO UPDATE
SET can_reply   = ticket_ccs.can_reply OR EXCLUDED.can_reply,
    staff_grant = ticket_ccs.staff_grant OR EXCLUDED.staff_grant
WHERE (ticket_ccs.can_reply OR EXCLUDED.can_reply) <> ticket_ccs.can_reply
   OR (ticket_ccs.staff_grant OR EXCLUDED.staff_grant) <> ticket_ccs.staff_grant;

-- name: ListTicketCCs :many
SELECT id, ticket_id, email, user_id, added_by, can_reply, staff_grant, added_by_user_id, created_at
FROM ticket_ccs
WHERE ticket_id = $1
ORDER BY created_at, id;

-- name: CountTicketCCs :one
-- Read under the ticket row lock (GetTicketByIDForUpdate in the same
-- transaction). Without the lock two adds at the last slot both count one
-- fewer than the cap and both insert.
SELECT count(*) FROM ticket_ccs WHERE ticket_id = $1;

-- name: DeleteTicketCC :execrows
-- The row's guest tokens go with it (cascade on the composite foreign key).
DELETE FROM ticket_ccs WHERE ticket_id = $1 AND id = $2;

-- name: AddTicketCCOptOut :exec
INSERT INTO ticket_cc_optouts (ticket_id, email)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: DeleteTicketCCOptOut :execrows
-- A staff add clears the opt-out of the address it adds (§2.2). Returns 1 when
-- one was there.
DELETE FROM ticket_cc_optouts WHERE ticket_id = $1 AND email = $2;

-- name: TicketCCOptedOut :one
SELECT EXISTS (SELECT 1 FROM ticket_cc_optouts WHERE ticket_id = $1 AND email = $2);

-- name: GetLinkedTicketCC :one
-- The copy row on a ticket that names an account, for Access. The account must
-- be live, enabled and not a service account: a deleted or disabled account's
-- row is inert and copies nobody (S16). No row is sql.ErrNoRows.
SELECT c.id, c.added_by, c.can_reply, c.staff_grant
FROM ticket_ccs c
JOIN users u ON u.id = c.user_id
WHERE c.ticket_id = $1
  AND c.user_id = $2
  AND u.deleted_at IS NULL
  AND NOT u.disabled
  AND NOT u.service_account;

-- name: ListCopiedTicketIDs :many
-- The tickets a signed-in account is linked to as a copy recipient: the picker's
-- copied arm (relation=cc, design 2.8). Linked rows only: an email-only row is
-- not the account's, and a deleted or disabled account signs in no more. The
-- visibility rule of the list still applies to each ticket. guest_tickets false
-- leaves out a guest's tickets: in Copy recipients only a copy does not reach
-- them (DESIGN, Ticket CC recipients).
SELECT c.ticket_id FROM ticket_ccs c
JOIN tickets t ON t.id = c.ticket_id
WHERE c.user_id = sqlc.arg(user_id)::uuid
  AND (sqlc.arg(guest_tickets)::bool OR t.guest_email IS NULL)
ORDER BY c.ticket_id;

-- name: EmailOnlyCCsForUpdate :many
-- The email-only rows for one address, on every ticket, for the conversion
-- (§2.3). Only the copy rows are locked (FOR UPDATE OF c). The ticket row is read
-- for its requester and is not locked, so a proof never queues behind a ticket.
SELECT c.id, c.ticket_id, t.reporter_user_id
FROM ticket_ccs c
JOIN tickets t ON t.id = c.ticket_id
WHERE c.email = $1
  AND c.user_id IS NULL
ORDER BY c.created_at, c.id
FOR UPDATE OF c;

-- name: LockCCUserID :one
-- The copy row's account, read under the row's lock for the rest of the
-- transaction. A send takes this lock before it rotates a link, so a conversion
-- of the same row (EmailOnlyCCsForUpdate) either commits first, and the send
-- sees the row linked, or waits for the send and its revoke covers the new link.
SELECT user_id FROM ticket_ccs WHERE id = $1 AND ticket_id = $2 FOR UPDATE;

-- name: LinkTicketCC :execrows
-- Converts an email-only row to an account. Returns 0 when the row is no longer
-- email-only, so a second conversion of the same row changes nothing.
UPDATE ticket_ccs SET user_id = $2 WHERE id = $1 AND user_id IS NULL;

-- name: RevokeCCGuestTokens :exec
-- A converted row's own links die: the account reads the ticket by its session.
UPDATE guest_access_tokens
SET revoked_at = now()
WHERE cc_id = $1
  AND revoked_at IS NULL;

-- name: RepointCCGuestTokens :exec
-- A merged row's links move to the surviving row for the same account on the
-- same ticket, revoked, so the old link leads to the ticket through
-- /me/cc-link and no longer opens it as a guest.
UPDATE guest_access_tokens
SET cc_id = $2,
    revoked_at = COALESCE(revoked_at, now())
WHERE cc_id = $1;

-- name: GetRevokedCCLinkByTokenHash :one
-- A copy's own link once it is revoked (its row converted to an account): the
-- ticket, the copy row and the row's account. Only a revoked link that has not
-- expired answers, so POST /me/cc-link works until the old link would have
-- expired (design O4). A live link, an unknown one and an expired one are all
-- no row.
SELECT g.ticket_id, g.cc_id, c.user_id
FROM guest_access_tokens g
JOIN ticket_ccs c ON c.id = g.cc_id
WHERE g.token_hash = $1
  AND g.revoked_at IS NOT NULL
  AND g.expires_at > clock_timestamp();

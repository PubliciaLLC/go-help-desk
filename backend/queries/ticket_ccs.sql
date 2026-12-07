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
-- visibility rule of the list still applies to each ticket.
SELECT ticket_id FROM ticket_ccs WHERE user_id = $1::uuid ORDER BY ticket_id;

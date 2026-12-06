-- name: CreateStatus :exec
INSERT INTO statuses (id, name, kind, sort_order, color) VALUES ($1, $2, $3, $4, $5);

-- name: GetStatus :one
SELECT * FROM statuses WHERE id = $1;

-- name: GetStatusByName :one
SELECT * FROM statuses WHERE name = $1;

-- name: UpdateStatus :exec
UPDATE statuses SET name = $2, sort_order = $3, color = $4, active = $5 WHERE id = $1;

-- name: DeleteStatus :exec
DELETE FROM statuses WHERE id = $1 AND kind = 'custom';

-- name: ListStatuses :many
SELECT * FROM statuses ORDER BY sort_order, name;

-- name: CountTicketsByStatus :one
SELECT COUNT(*) FROM tickets WHERE status_id = $1;

-- name: CountTicketsPerStatus :many
-- The counts a caller's status list is made of, one grouped statement each
-- (ticket.Service.StatusesWithCounts). A status nobody holds has no row.
SELECT status_id, COUNT(*)::bigint AS n FROM tickets GROUP BY status_id;

-- name: CountTicketsPerStatusForReporter :many
SELECT status_id, COUNT(*)::bigint AS n FROM tickets
WHERE reporter_user_id = $1
GROUP BY status_id;

-- name: CountTicketsPerStatusForAssignee :many
-- By ASSIGNMENT, not by what the caller may see: a staff member is counted the
-- tickets assigned to them or to a group they belong to, which under scope
-- enforcement can be fewer than they may open. That is the rule (DESIGN,
-- Statuses). The groups are read here, from group_members, so the count is one
-- statement and the service needs no group lookup.
SELECT status_id, COUNT(*)::bigint AS n FROM tickets
WHERE assignee_user_id = sqlc.arg('user_id')::uuid
   OR assignee_group_id IN (SELECT group_id FROM group_members WHERE user_id = sqlc.arg('user_id')::uuid)
GROUP BY status_id;

-- name: CountStatusHistoryByStatus :one
-- Rows in ticket_status_history that reference a status, in either direction.
-- ticket_status_history has foreign keys to statuses with no ON DELETE action,
-- so a status with zero CURRENT tickets can still be undeletable because a past
-- transition mentions it. Counting first turns a raw foreign-key 500 into an
-- explanation the administrator can act on.
SELECT COUNT(*) FROM ticket_status_history
WHERE to_status_id = $1 OR from_status_id = $1;

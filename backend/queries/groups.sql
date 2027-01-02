-- name: CreateGroup :exec
INSERT INTO groups (id, name, description) VALUES ($1, $2, $3);

-- name: GetGroup :one
SELECT * FROM groups WHERE id = $1;

-- name: GetGroupForUpdate :one
-- Locks the row for an archive or restore and its audit entry (groupstore).
SELECT * FROM groups WHERE id = $1 FOR UPDATE;

-- name: UpdateGroup :exec
UPDATE groups SET name = $2, description = $3, active = $4 WHERE id = $1;

-- name: DeleteGroup :execrows
DELETE FROM groups WHERE id = $1;

-- name: ListGroups :many
SELECT * FROM groups ORDER BY name;

-- name: GetGroupNamesByIDs :many
-- The audit view's name lookup (#598): one statement for every group id on a
-- page. Archived groups included (no filter on active); an id with no row (a
-- group deleted when no ticket held it) is absent from the result.
SELECT id, name FROM groups WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: AddGroupMember :exec
INSERT INTO group_members (group_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: RemoveGroupMember :execrows
DELETE FROM group_members WHERE group_id = $1 AND user_id = $2;

-- name: ListGroupMembers :many
SELECT user_id FROM group_members WHERE group_id = $1;

-- name: ListMailableGroupMembers :many
-- The members of a group that staff email can go to (#441): active staff and
-- administrators, never a service account (#490), a disabled or deleted
-- account, or somebody moved to a requester role. The mail path checks each
-- person again in Go (User.CanReceiveStaffMail); this keeps them from being
-- offered as candidates in the first place.
SELECT gm.user_id
FROM group_members gm
JOIN users u ON u.id = gm.user_id
WHERE gm.group_id = $1
  AND u.deleted_at IS NULL
  AND NOT u.disabled
  AND NOT u.service_account
  AND u.role IN ('staff', 'admin')
ORDER BY gm.user_id;

-- name: ListGroupsForUser :many
SELECT g.* FROM groups g
JOIN group_members gm ON g.id = gm.group_id
WHERE gm.user_id = $1
ORDER BY g.name;

-- name: AddGroupScope :exec
INSERT INTO group_scopes (group_id, category_id, type_id) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: RemoveGroupScope :execrows
DELETE FROM group_scopes
WHERE group_id = $1 AND category_id = $2
AND (type_id = $3 OR (type_id IS NULL AND $3::uuid IS NULL));

-- name: ListGroupScopes :many
SELECT * FROM group_scopes WHERE group_id = $1;

-- name: ListGroupsInScope :many
SELECT DISTINCT g.* FROM groups g
JOIN group_scopes gs ON g.id = gs.group_id
WHERE gs.category_id = $1
AND (gs.type_id IS NULL OR gs.type_id = $2)
AND g.active
ORDER BY g.name;

-- name: ListGroupsForExactScope :many
-- Returns only groups with exactly this scope (null type = category-level, non-null = type-specific).
SELECT DISTINCT g.* FROM groups g
JOIN group_scopes gs ON g.id = gs.group_id
WHERE gs.category_id = $1
AND (gs.type_id = $2 OR (gs.type_id IS NULL AND $2::uuid IS NULL))
ORDER BY g.name;

-- name: StaffScopeForUser :many
-- Everything the request viewer needs of a staff member's scope in one
-- statement: every group they belong to, each joined to the Category/Type pairs
-- that group covers. A group with no scope is one row whose category_id is NULL,
-- so membership is not lost.
SELECT gm.group_id, gs.category_id, gs.type_id
FROM group_members gm LEFT JOIN group_scopes gs ON gs.group_id = gm.group_id
WHERE gm.user_id = $1 ORDER BY gm.group_id;

-- name: CountTicketsByGroup :one
-- Every ticket that holds the group, of any status: a group any of them holds is
-- archived, not deleted (groupstore.Delete).
SELECT count(*) FROM tickets WHERE assignee_group_id = $1;

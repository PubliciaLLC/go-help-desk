-- name: GetSecretKeyCheck :one
SELECT key_id, canary, created_at, rotated_at
FROM secret_key_check
WHERE id = true;

-- name: GetSecretKeyCheckForUpdate :one
-- The check row, locked until the transaction ends. Open, rotation, adoption and
-- unseal take it before any stored secret, so a save in flight finishes first.
SELECT key_id, canary, created_at, rotated_at
FROM secret_key_check
WHERE id = true
FOR UPDATE;

-- name: LockSecretKeyCheck :one
-- The key id the check row names, share-locked until the transaction ends, so
-- the key cannot change between a sealed write's check and its commit. A
-- rotation or unseal (FOR UPDATE) waits for it. FOR SHARE, not FOR KEY SHARE: a
-- key change updates key_id, which KEY SHARE does not wait for.
SELECT key_id
FROM secret_key_check
WHERE id = true
FOR SHARE;

-- name: InsertSecretKeyCheck :exec
INSERT INTO secret_key_check (key_id, canary)
VALUES ($1, $2);

-- name: RekeySecretKeyCheck :exec
UPDATE secret_key_check
SET key_id = $1, canary = $2
WHERE id = true;

-- name: RotateSecretKeyCheck :exec
-- The canary under the new key, and the time of the rotation. Only a rotation
-- sets rotated_at; an adoption rekeys with RekeySecretKeyCheck.
UPDATE secret_key_check
SET key_id = $1, canary = $2, rotated_at = clock_timestamp()
WHERE id = true;

-- name: MarkSecretsUnsealed :exec
-- The unseal marker: no key, no canary. It replaces the row, so a start sees
-- that the values were unsealed on purpose and waits instead of sealing them.
INSERT INTO secret_key_check (id, key_id, canary)
VALUES (true, '', '')
ON CONFLICT (id) DO UPDATE SET key_id = '', canary = '';

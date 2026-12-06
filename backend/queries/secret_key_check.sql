-- name: GetSecretKeyCheck :one
SELECT key_id, canary, created_at, rotated_at
FROM secret_key_check
WHERE id = true;

-- name: InsertSecretKeyCheck :exec
INSERT INTO secret_key_check (key_id, canary)
VALUES ($1, $2);

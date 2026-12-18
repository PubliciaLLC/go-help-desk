-- name: GetSetting :one
SELECT value FROM settings WHERE key = $1;

-- name: SetSetting :exec
INSERT INTO settings (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value;

-- name: SetSettingIfEmpty :execrows
-- Writes the value only when the setting is an empty string or not there yet.
-- The row lock on the conflicting row is the gate: a second writer waits for
-- the first to commit and then finds the value filled, so it affects no row.
INSERT INTO settings (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value
WHERE settings.value = '""'::jsonb;

-- name: ListSettings :many
SELECT key, value FROM settings ORDER BY key;

-- name: GetSettingsByKeys :many
-- The request viewer reads the few settings it needs in one statement
-- (admin.Service.Snapshot). Keys with no row are simply absent from the result.
SELECT key, value FROM settings WHERE key = ANY(sqlc.arg('keys')::text[]);

-- name: GetSecretSettingsForUpdate :many
-- The start-time seal (atreststore) reads the stored secret settings under a
-- row lock, so no write lands between the read and the sealed value.
SELECT key, value FROM settings WHERE key = ANY(sqlc.arg('keys')::text[]) ORDER BY key FOR UPDATE;

-- name: GetSecretSettingsPeek :many
-- The verdict of the start guard (atreststore.Check) reads the stored secret
-- settings without a row lock: it runs read-only and must not wait on a writer.
SELECT key, value FROM settings WHERE key = ANY(sqlc.arg('keys')::text[]) ORDER BY key;

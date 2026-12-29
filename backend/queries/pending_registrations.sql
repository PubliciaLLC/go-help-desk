-- name: UpsertPendingRegistration :one
-- No password (#360) and no display name (#374): both are chosen at
-- verification, so a second signup for the same address can only re-issue
-- the link, never choose anything the account will get.
--
-- No token either (C-17): the link's token is made when the mail is sent
-- (SetPendingRegistrationTokenHash). A repeat signup clears both columns, so
-- the older link, legacy or hashed, stops working at once.
INSERT INTO pending_registrations (id, email, token, token_hash, expires_at, created_at)
VALUES ($1, $2, NULL, NULL, $3, $4)
ON CONFLICT (lower(email)) DO UPDATE
    SET token         = NULL,
        token_hash    = NULL,
        expires_at    = EXCLUDED.expires_at,
        created_at    = EXCLUDED.created_at
RETURNING *;

-- name: SetPendingRegistrationTokenHash :execrows
-- Makes the hash the registration's one live link, at the moment the mail is
-- about to be sent. No row back: the registration is gone or expired, and
-- nothing is mailed.
UPDATE pending_registrations SET token_hash = $2
WHERE id = $1 AND expires_at > now();

-- name: GetPendingRegistrationByTokenHash :one
SELECT * FROM pending_registrations WHERE token_hash = $1;

-- name: GetPendingRegistrationByToken :one
-- The legacy lookup, for a link mailed before 1.3.0 (its UUID). Only a row with
-- no hash: a hashed row's link is the hash.
-- DELETE AFTER 2027-01-31 with the token column.
SELECT * FROM pending_registrations WHERE token = $1 AND token_hash IS NULL;

-- name: DeletePendingRegistration :exec
DELETE FROM pending_registrations WHERE id = $1;

-- name: DeleteExpiredPendingRegistrations :execrows
-- A week after the link ran out, not at once, so an old link is still answered
-- "expired" rather than "invalid" while somebody may plausibly click it.
DELETE FROM pending_registrations WHERE expires_at < now() - interval '7 days';

-- name: GetPendingRegistrationByID :one
-- The send-time read for a queued verification email (#348): the row is read
-- when the mail goes out, so the address is the current one and no token is
-- ever copied into the outbox.
SELECT * FROM pending_registrations WHERE id = $1;

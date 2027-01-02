-- name: ClaimIdempotencyKey :execrows
-- Writes the claim of a key, as the first statement of the change's own
-- transaction. ON CONFLICT DO NOTHING, not a unique violation: a duplicate does
-- not abort the transaction, and the caller reads zero rows as "taken". When the
-- conflicting row belongs to a transaction that has not ended, Postgres waits
-- for it to end and then inserts (it rolled back) or does nothing (it
-- committed): that wait is how a duplicate that arrives while the first is
-- still running comes to replay it.
INSERT INTO idempotency_keys (user_id, scope, key, request_hash, ticket_id, reply_id)
VALUES (sqlc.arg(user_id), sqlc.arg(scope), sqlc.arg(key), sqlc.arg(request_hash), sqlc.arg(ticket_id), sqlc.narg(reply_id))
ON CONFLICT (user_id, scope, key) DO NOTHING;

-- name: GetIdempotencyKey :one
-- No filter on age: a key is remembered at least 24 hours, and the sweep
-- removes it after. That keeps the claim above free of an expired-row case.
SELECT request_hash, ticket_id, reply_id FROM idempotency_keys
WHERE user_id = $1 AND scope = $2 AND key = $3;

-- name: DeleteExpiredIdempotencyKeys :execrows
-- Removes up to batch keys older than the cutoff, oldest first, called in a
-- loop. SKIP LOCKED: a key that a transaction is still reading or claiming is
-- left for the next sweep, which is what makes the sweep need no lock between
-- replicas. The outer WHERE is the subquery's test repeated, for the reason
-- DeleteExpiredRateLimits gives.
DELETE FROM idempotency_keys
WHERE ctid IN (
    SELECT i.ctid FROM idempotency_keys i
    WHERE i.created_at < sqlc.arg(cutoff)::timestamptz
    ORDER BY i.created_at
    LIMIT sqlc.arg(batch)::int
    FOR UPDATE SKIP LOCKED
)
AND created_at < sqlc.arg(cutoff)::timestamptz;

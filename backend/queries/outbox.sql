-- name: EnqueueNotification :exec
-- A repeat of an id is ignored, so the webhook fan-out, whose row ids derive
-- from the fan-out row, can be re-run after a crash without queueing a hook
-- twice (#448).
INSERT INTO notification_outbox (id, channel, event, available_at)
VALUES (sqlc.arg(id), sqlc.arg(channel), sqlc.arg(event), now() + make_interval(secs => sqlc.arg(delay_seconds)::int))
ON CONFLICT (id) DO NOTHING;

-- name: ClaimNotifications :many
-- Takes up to page_limit due rows of one channel for this worker. SKIP LOCKED lets several
-- replicas claim at once without two taking the same row; the lease
-- (claimed_until) returns a row to the pool if its worker dies mid-send.
-- attempts counts the claim, so a row that crashes its worker every time
-- still runs out of attempts.
--
-- The page is a MATERIALIZED CTE, not `id IN (SELECT ... LIMIT n)`: with the
-- subquery inline a nested-loop semi join re-runs it per row of the table, and
-- each re-run skips the rows already updated and takes the next n, so one claim
-- can lease every due row and count an attempt against each. The bad plan is
-- chosen when the table is estimated at about one row, which is the outbox's
-- usual state (measured at default planner settings).
WITH page AS MATERIALIZED (
    SELECT id FROM notification_outbox
    WHERE notification_outbox.channel = sqlc.arg(channel)
      AND failed_at IS NULL
      AND available_at <= now()
      AND (claimed_until IS NULL OR claimed_until < now())
    ORDER BY available_at
    LIMIT sqlc.arg(page_limit)
    FOR UPDATE SKIP LOCKED
)
UPDATE notification_outbox
SET claimed_until = now() + make_interval(secs => sqlc.arg(lease_seconds)::int),
    attempts = notification_outbox.attempts + 1
FROM page
WHERE notification_outbox.id = page.id
RETURNING notification_outbox.id, notification_outbox.channel, notification_outbox.event, notification_outbox.attempts, notification_outbox.created_at;

-- name: DeleteNotification :exec
DELETE FROM notification_outbox WHERE id = $1;

-- name: TakeNotification :execrows
-- Deletes a row and says whether this call was the one that did. Split uses it
-- to take the parent before queueing its children: zero rows means another
-- worker already split or settled it (#513).
DELETE FROM notification_outbox WHERE id = $1;

-- name: RetryNotification :exec
UPDATE notification_outbox
SET available_at = $2, last_error = $3, claimed_until = NULL
WHERE id = $1;

-- name: FailNotification :exec
UPDATE notification_outbox
SET failed_at = now(), last_error = $2, claimed_until = NULL
WHERE id = $1;

-- name: RewriteNotificationEvent :exec
-- Replaces a row's event. The webhook dispatcher clears the content of a row
-- whose delivery has finally failed, so it does not sit for the 30 days failed
-- rows are kept (#448).
UPDATE notification_outbox SET event = $2 WHERE id = $1;

-- name: DeleteFailedNotificationsBefore :execrows
DELETE FROM notification_outbox WHERE failed_at < $1;

-- name: EmailOutboxHealth :one
-- What the admin email warning reads (#456): email, welcome (#876) and signup-verification rows that are retrying after
-- an error, or gave up in the last day, and the newest of their error texts.
-- Delivered rows are deleted, so a healthy mailer leaves nothing to count, and
-- a failed row older than a day no longer says anything about now.
SELECT count(*)::bigint AS failing,
       COALESCE((array_agg(last_error ORDER BY COALESCE(failed_at, created_at) DESC))[1], '')::text AS last_error
FROM notification_outbox
WHERE channel IN ('email', 'welcome', 'verification')
  AND last_error IS NOT NULL
  AND (failed_at IS NULL OR failed_at > now() - interval '24 hours');

-- name: CountFailedEmail :one
-- Ticket and welcome mail the worker gave up on and RequeueFailedEmail would send again.
SELECT count(*) FROM notification_outbox WHERE channel IN ('email', 'welcome') AND failed_at IS NOT NULL;

-- name: RequeueFailedEmail :execrows
-- attempts starts again, so the mail gets its full day of retries. created_at
-- stays: a send removes only guest links older than it, so a mail sent days
-- late leaves the links of newer mails working. Only ticket and welcome mail
-- (a welcome row holds a user id, and the account is read again): a
-- verification row is an old request for a link, and a webhook has Redeliver.
UPDATE notification_outbox
SET failed_at = NULL, attempts = 0, available_at = now(), claimed_until = NULL, last_error = NULL
WHERE channel IN ('email', 'welcome') AND failed_at IS NOT NULL;

-- name: EnqueueNotifications :exec
-- EnqueueNotification for many rows of one channel at once; the arrays are
-- parallel.
INSERT INTO notification_outbox (id, channel, event, available_at)
SELECT unnest(sqlc.arg(ids)::uuid[]), sqlc.arg(channel)::text, unnest(sqlc.arg(events)::text[])::jsonb,
       now() + make_interval(secs => sqlc.arg(delay_seconds)::int)
ON CONFLICT (id) DO NOTHING;

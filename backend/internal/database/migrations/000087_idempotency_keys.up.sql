-- The Idempotency-Key of a ticket create or a reply (1.3.0): a retry with the
-- same key from the same account is answered with what the first request made.
--
-- The row is written in the change's own transaction, first, so it exists
-- exactly when the ticket or the reply does, and a commit whose outcome is
-- unknown leaves both or neither.
--
-- No foreign keys, on purpose. A foreign key to users takes a share lock on the
-- account row at insert, and the last-administrator guards lock every
-- administrator row FOR UPDATE: that is the lock cycle the transaction runner
-- retries on. A foreign key to tickets could not be satisfied either, because
-- the key is written before the ticket row. The rows live a day and the hourly
-- housekeeping removes them, so nothing needs cascading.
--
-- scope is the door (tickets.create, tickets.reply, mcp.create_ticket,
-- mcp.add_reply): REST and MCP hash different shapes, so a key is not shared
-- between them. request_hash is a SHA-256 of the door, the ticket in the path
-- (replies) and the decoded request.
CREATE TABLE idempotency_keys (
    user_id      uuid        NOT NULL,
    scope        text        NOT NULL,
    key          text        NOT NULL CHECK (char_length(key) BETWEEN 1 AND 128),
    request_hash bytea       NOT NULL CHECK (octet_length(request_hash) = 32),
    ticket_id    uuid        NOT NULL,
    reply_id     uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, scope, key)
);

-- The hourly sweep deletes by age.
CREATE INDEX idempotency_keys_created_at ON idempotency_keys (created_at);

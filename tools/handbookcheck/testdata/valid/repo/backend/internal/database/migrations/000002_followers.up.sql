CREATE TABLE IF NOT EXISTS ticket_followers (
    ticket_id BIGINT NOT NULL REFERENCES tickets (id) ON DELETE CASCADE
);

-- Copied recipients (CC) on a ticket (1.3.0). See DESIGN.md, CC recipients.

-- One row per address copied on a ticket. A linked row (user_id set) belongs
-- to an account; an email-only row has no account yet.
CREATE TABLE ticket_ccs (
    id               UUID PRIMARY KEY,
    ticket_id        UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    email            TEXT NOT NULL CHECK (email = lower(email) AND octet_length(email) <= 254),
    user_id          UUID NULL REFERENCES users(id) ON DELETE CASCADE,
    added_by         TEXT NOT NULL CHECK (added_by IN ('requester', 'staff')),
    -- True except a staff-added guest without "Can reply". Never lowered.
    can_reply        BOOLEAN NOT NULL,
    -- A staff or administrator add touched this row. Never cleared.
    staff_grant      BOOLEAN NOT NULL,
    CHECK (added_by <> 'staff' OR staff_grant),
    CHECK (can_reply OR staff_grant),
    added_by_user_id UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (ticket_id, email),
    -- Lets a guest token refer to its row on the same ticket only.
    UNIQUE (id, ticket_id)
);
CREATE UNIQUE INDEX ticket_ccs_ticket_user ON ticket_ccs(ticket_id, user_id) WHERE user_id IS NOT NULL;
CREATE INDEX ticket_ccs_user       ON ticket_ccs(user_id) WHERE user_id IS NOT NULL;
CREATE INDEX ticket_ccs_email_only ON ticket_ccs(email)   WHERE user_id IS NULL;

-- "Remove me" by an address. Keyed by address, not by account, so it survives
-- the account's deletion.
CREATE TABLE ticket_cc_optouts (
    ticket_id  UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    email      TEXT NOT NULL CHECK (email = lower(email)),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (ticket_id, email)
);

-- A CC's link is a guest token with cc_id set. Rotation and revocation are per
-- principal: a guest's token has cc_id NULL, and only a revoked CC token has
-- revoked_at set.
ALTER TABLE guest_access_tokens
    ADD COLUMN cc_id UUID NULL,
    ADD COLUMN revoked_at TIMESTAMPTZ NULL,
    ADD CONSTRAINT guest_access_tokens_cc_fk FOREIGN KEY (cc_id, ticket_id)
        REFERENCES ticket_ccs(id, ticket_id) ON DELETE CASCADE,
    ADD CONSTRAINT guest_access_tokens_revoked_is_cc CHECK (revoked_at IS NULL OR cc_id IS NOT NULL);
CREATE INDEX idx_guest_access_tokens_cc ON guest_access_tokens(cc_id) WHERE cc_id IS NOT NULL;

-- The side of a reply is by_cc, set at write and never changed. cc_id only
-- links to the row for display; it is cleared when the row is removed.
ALTER TABLE ticket_replies ADD COLUMN cc_id UUID NULL REFERENCES ticket_ccs(id) ON DELETE SET NULL,
                           ADD COLUMN cc_email TEXT NULL,
                           ADD COLUMN by_cc BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE attachments    ADD COLUMN cc_id UUID NULL REFERENCES ticket_ccs(id) ON DELETE SET NULL,
                           ADD COLUMN cc_email TEXT NULL;
-- Removing a CC row looks up both columns. Partial indexes keep that lookup
-- off a full scan of either table.
CREATE INDEX ticket_replies_cc_id ON ticket_replies(cc_id) WHERE cc_id IS NOT NULL;
CREATE INDEX attachments_cc_id    ON attachments(cc_id)    WHERE cc_id IS NOT NULL;
-- NULL for links sent before this migration: they convert nothing.
ALTER TABLE password_reset_tokens ADD COLUMN sent_to TEXT NULL;

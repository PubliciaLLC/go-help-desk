-- 1.3.0 hardening (C-17): the link's token was the row's `token` UUID, stored
-- as sent. It is now 32 random bytes made when the mail is sent, stored as its
-- SHA-256. Rows already mailed keep their UUID for their 24 hours; nothing
-- writes `token` any more. Drop it in the release after 1.3.0.
ALTER TABLE pending_registrations ADD COLUMN token_hash TEXT;
CREATE UNIQUE INDEX pending_registrations_token_hash_idx
    ON pending_registrations (token_hash) WHERE token_hash IS NOT NULL;
ALTER TABLE pending_registrations ALTER COLUMN token DROP NOT NULL;
ALTER TABLE pending_registrations ALTER COLUMN token DROP DEFAULT;

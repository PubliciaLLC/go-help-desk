-- Reverses 000073. A pending row with no UUID token (every one made since the
-- upgrade) cannot be kept: the old column is NOT NULL. Its link is lost and the
-- person signs up again.
DELETE FROM pending_registrations WHERE token IS NULL;
ALTER TABLE pending_registrations ALTER COLUMN token SET DEFAULT gen_random_uuid();
ALTER TABLE pending_registrations ALTER COLUMN token SET NOT NULL;
DROP INDEX IF EXISTS pending_registrations_token_hash_idx;
ALTER TABLE pending_registrations DROP COLUMN IF EXISTS token_hash;

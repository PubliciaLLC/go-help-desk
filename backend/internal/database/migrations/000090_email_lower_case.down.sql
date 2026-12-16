-- Drops the rule only. Addresses stay lower case: every release before this one
-- lower-cases its input at every door, so a lower-case row is what it expects,
-- and the original spellings are not kept anywhere. Deleted rows that gave up
-- their address stay retired (their email_released entries say so). Restoring
-- the pre-upgrade backup is the only way to get the old spellings back.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_email_lower;

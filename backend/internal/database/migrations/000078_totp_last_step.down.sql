-- Reverses 000078. The recorded steps are lost: a code accepted just before the
-- rollback can be used once more inside its window. IF EXISTS so a repeat is
-- harmless.
ALTER TABLE users DROP COLUMN IF EXISTS totp_last_step;

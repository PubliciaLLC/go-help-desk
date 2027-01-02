-- The release before has no expiry: a temporary password not yet changed keeps
-- working, and still has to be changed at the next sign-in.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_temporary_password_check;
ALTER TABLE users DROP COLUMN IF EXISTS temporary_password_expires_at;

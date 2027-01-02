-- Accounts that had not yet chosen a password keep an empty one, so after this
-- they read as single sign-on accounts and get no reset link.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_first_password_allowed_check;
ALTER TABLE users DROP COLUMN IF EXISTS first_password_allowed;

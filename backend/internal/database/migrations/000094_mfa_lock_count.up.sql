-- How many times the account's codes have been locked since a correct code, an
-- administrator's reset or an unlock. Each lock lasts twice as long as the one
-- before it, up to a limit (user.MFALockDuration, user.MFAMaxLockDuration).
ALTER TABLE users ADD COLUMN mfa_lock_count INT NOT NULL DEFAULT 0;

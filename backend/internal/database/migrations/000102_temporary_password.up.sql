-- A password the server generated and emailed (CSV import, #876) stops working
-- at this time. NULL for every other password and for every existing account.
--
-- The CHECK keeps it to what it describes: a password that is still there and
-- still has to be changed. So every statement that replaces or removes such a
-- password clears this in the same write, or the database refuses the write.
ALTER TABLE users ADD COLUMN IF NOT EXISTS temporary_password_expires_at TIMESTAMPTZ;

ALTER TABLE users
    DROP CONSTRAINT IF EXISTS users_temporary_password_check,
    ADD CONSTRAINT users_temporary_password_check CHECK (
        temporary_password_expires_at IS NULL
        OR (password_hash <> '' AND must_change_password));

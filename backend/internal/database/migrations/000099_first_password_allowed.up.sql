-- An account with no password can be one of two things: it signs in through
-- single sign-on, and "forgot password" must never give it a password, or it was
-- imported from a CSV file and its holder has not chosen one yet (#876). This
-- column tells them apart. Only the import sets it, and no existing account is
-- given it.
--
-- The CHECK makes it impossible beside any other way in: a password, a SAML or
-- OIDC link, or a service account. Every write of one of those clears the flag
-- in the same statement, or the database refuses the write.
ALTER TABLE users ADD COLUMN IF NOT EXISTS first_password_allowed BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE users
    DROP CONSTRAINT IF EXISTS users_first_password_allowed_check,
    ADD CONSTRAINT users_first_password_allowed_check CHECK (
        NOT first_password_allowed
        OR (password_hash = '' AND saml_subject = '' AND oidc_subject = '' AND NOT service_account));

-- 1.3.0 hardening (S-21): the time step of the last TOTP code this account
-- had accepted, so a code is accepted once. A code is refused when its step
-- is at or before this one. NULL: no code accepted for the current secret
-- (every account before this migration, and after an MFA reset). Written
-- in the statement that accepts a code, so two requests with one code
-- cannot both pass. Nullable with no default: a catalogue change only.
ALTER TABLE users ADD COLUMN totp_last_step BIGINT;

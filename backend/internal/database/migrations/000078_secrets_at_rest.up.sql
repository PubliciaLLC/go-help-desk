-- 1.3.0 secrets at rest: stored secrets are sealed under a key derived from SESSION_SECRET.
-- The check row records which SESSION_SECRET sealed the stored secrets: the
-- key id (16 lower-case hex, public) and a canary sealed under that key. At
-- start the server compares it with its own key and refuses to run on a
-- mismatch. Sealing itself happens at start, not here: a migration has no key.
CREATE TABLE secret_key_check (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    key_id     text NOT NULL CHECK (key_id ~ '^[0-9a-f]{16}$'),
    canary     text NOT NULL CHECK (canary LIKE 'enc:v1:%'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    rotated_at timestamptz
);

-- The TOTP fingerprint is over the plaintext secret, so it still matches the
-- session check once the secret is sealed. Backfilled over plaintext rows with
-- the expression sessions.sql has always used; the backfill leaves updated_at
-- alone. Writers keep it in step from the sealing change onwards.
ALTER TABLE users ADD COLUMN mfa_fp text NOT NULL DEFAULT '';
UPDATE users SET mfa_fp = left(encode(sha256(convert_to(mfa_secret,'UTF8')),'hex'),16)
WHERE mfa_secret <> '';
-- A clear that forgets the fingerprint, or a secret written without one, fails
-- here rather than leaving a session to compare against a stale value.
ALTER TABLE users ADD CONSTRAINT users_mfa_fp_matches_secret CHECK ((mfa_secret = '') = (mfa_fp = ''));

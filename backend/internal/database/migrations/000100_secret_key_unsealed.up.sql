-- The check row may carry the unseal marker: no key id and no canary, left by
-- `server unseal-secrets`. No key matches it, so every sealed write is refused
-- and a start waits and seals nothing. Only `server adopt-secrets-key` clears
-- it; a start never does. The IF EXISTS drops make the up safe to run again
-- after the down, which keeps the constraint.
ALTER TABLE secret_key_check
    DROP CONSTRAINT IF EXISTS secret_key_check_key_id_check,
    DROP CONSTRAINT IF EXISTS secret_key_check_canary_check,
    DROP CONSTRAINT IF EXISTS secret_key_check_key_or_unsealed;
ALTER TABLE secret_key_check
    ADD CONSTRAINT secret_key_check_key_or_unsealed CHECK (
        (key_id ~ '^[0-9a-f]{16}$' AND canary LIKE 'enc:v1:%') OR (key_id = '' AND canary = ''));

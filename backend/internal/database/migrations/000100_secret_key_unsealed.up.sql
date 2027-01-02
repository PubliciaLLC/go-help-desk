-- An empty key_id is the marker that the stored secrets were unsealed for a
-- rollback (server unseal-secrets). No key matches it, so every sealed write is
-- refused until adopt-secrets-key or a start clears it. The canary is empty with
-- it. A row naming a key must still carry a canary under that key.
ALTER TABLE secret_key_check
    DROP CONSTRAINT secret_key_check_key_id_check,
    DROP CONSTRAINT secret_key_check_canary_check,
    ADD CONSTRAINT secret_key_check_key_or_unsealed CHECK (
        (key_id ~ '^[0-9a-f]{16}$' AND canary LIKE 'enc:v1:%') OR (key_id = '' AND canary = ''));

-- The unsealed marker is not a key: remove it, then restore the constraints
-- that only a named key satisfies.
DELETE FROM secret_key_check WHERE key_id = '';
ALTER TABLE secret_key_check
    DROP CONSTRAINT secret_key_check_key_or_unsealed,
    ADD CONSTRAINT secret_key_check_key_id_check CHECK (key_id ~ '^[0-9a-f]{16}$'),
    ADD CONSTRAINT secret_key_check_canary_check CHECK (canary LIKE 'enc:v1:%');

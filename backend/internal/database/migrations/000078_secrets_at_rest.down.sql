-- Refuses while anything is sealed: without SESSION_SECRET the sealed values
-- cannot be opened, and dropping the check row would lose the record of which
-- key sealed them. Run `server unseal-secrets --confirm` with this release
-- first.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM settings WHERE value #>> '{}' LIKE 'enc:v1:%')
     OR EXISTS (SELECT 1 FROM webhook_configs WHERE secret LIKE 'enc:v1:%')
     OR EXISTS (SELECT 1 FROM users WHERE mfa_secret LIKE 'enc:v1:%') THEN
    RAISE EXCEPTION 'stored secrets are sealed: run `server unseal-secrets --confirm` with this release first';
  END IF;
END $$;
ALTER TABLE users DROP COLUMN IF EXISTS mfa_fp;
DROP TABLE IF EXISTS secret_key_check;

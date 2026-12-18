DROP INDEX IF EXISTS audit_log_credential_idx;
ALTER TABLE audit_log
    DROP CONSTRAINT IF EXISTS audit_log_credential_pair_check,
    DROP CONSTRAINT IF EXISTS audit_log_credential_kind_check,
    DROP CONSTRAINT IF EXISTS audit_log_via_check,
    DROP COLUMN IF EXISTS credential_id,
    DROP COLUMN IF EXISTS credential_kind,
    DROP COLUMN IF EXISTS via;

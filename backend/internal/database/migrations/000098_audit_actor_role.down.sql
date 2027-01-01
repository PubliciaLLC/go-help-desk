-- Removes the stamps. They are lost: a later up stamps again from the roles
-- held at that time. See the upgrade notes.
DROP TRIGGER IF EXISTS audit_log_stamp_roles_trg ON audit_log;
DROP TRIGGER IF EXISTS ticket_status_history_stamp_role_trg ON ticket_status_history;

ALTER TABLE audit_log
    DROP CONSTRAINT IF EXISTS audit_log_actor_role_present,
    DROP CONSTRAINT IF EXISTS audit_log_actor_role_check,
    DROP COLUMN IF EXISTS named_roles,
    DROP COLUMN IF EXISTS actor_role;
ALTER TABLE ticket_status_history
    DROP CONSTRAINT IF EXISTS ticket_status_history_changed_by_role_present,
    DROP CONSTRAINT IF EXISTS ticket_status_history_changed_by_role_check,
    DROP COLUMN IF EXISTS changed_by_role;

-- The four functions stay. Nothing calls them once the triggers are gone, and
-- up replaces them with CREATE OR REPLACE. Dropping them is refused while any
-- trigger on a table still uses them, which a test that runs down against a
-- stand-in table hits (the real table keeps its trigger there).

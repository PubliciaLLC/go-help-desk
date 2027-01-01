-- Removes what up added, and the stamps with it. They are lost: a later up stamps
-- again, from a new snapshot of the roles held at that time. See the upgrade notes.
--
-- Dropped here: the two insert triggers, the four CHECKs, the three audit_log
-- columns and changed_by_role, and the tables audit_role_fill and
-- audit_role_snapshot (which the fill normally drops itself when it is done).
--
-- Kept, and not dropped: the four functions audit_named_user_ids,
-- audit_named_roles, audit_log_stamp_roles and ticket_status_history_stamp_role.
-- Nothing calls them once the triggers are gone, and up replaces them with
-- CREATE OR REPLACE. PostgreSQL refuses to drop a function while a trigger on
-- any table still uses it, and a test runs down against a stand-in table while
-- the real one keeps its trigger.
DROP TRIGGER IF EXISTS audit_log_stamp_roles_trg ON audit_log;
DROP TRIGGER IF EXISTS ticket_status_history_stamp_role_trg ON ticket_status_history;

ALTER TABLE audit_log
    DROP CONSTRAINT IF EXISTS audit_log_actor_role_present,
    DROP CONSTRAINT IF EXISTS audit_log_actor_role_check,
    DROP COLUMN IF EXISTS roles_filled,
    DROP COLUMN IF EXISTS named_roles,
    DROP COLUMN IF EXISTS actor_role;
ALTER TABLE ticket_status_history
    DROP CONSTRAINT IF EXISTS ticket_status_history_changed_by_role_present,
    DROP CONSTRAINT IF EXISTS ticket_status_history_changed_by_role_check,
    DROP COLUMN IF EXISTS changed_by_role;

DROP TABLE IF EXISTS audit_role_fill;
DROP TABLE IF EXISTS audit_role_snapshot;

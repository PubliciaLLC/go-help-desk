-- Puts ON DELETE SET NULL back (000001) and drops the archive state: every
-- archived group is active again and can be routed to. Group audit entries
-- already written stay in audit_log.
ALTER TABLE tickets DROP CONSTRAINT tickets_assignee_group_id_fkey;
ALTER TABLE tickets ADD CONSTRAINT tickets_assignee_group_id_fkey
    FOREIGN KEY (assignee_group_id) REFERENCES groups (id) ON DELETE SET NULL;
ALTER TABLE groups DROP COLUMN active;

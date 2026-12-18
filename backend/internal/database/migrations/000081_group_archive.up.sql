-- Groups are archived, not deleted, once tickets use them (S-4), the rule
-- categories, types and items already follow (#421, #446).
ALTER TABLE groups ADD COLUMN active BOOLEAN NOT NULL DEFAULT TRUE;

-- A group a ticket points at can no longer be deleted: the database refuses it,
-- as it refuses a category in use. Was ON DELETE SET NULL (000001). This scans
-- tickets once under lock at start-up.
ALTER TABLE tickets DROP CONSTRAINT tickets_assignee_group_id_fkey;
ALTER TABLE tickets ADD CONSTRAINT tickets_assignee_group_id_fkey
    FOREIGN KEY (assignee_group_id) REFERENCES groups (id) ON DELETE RESTRICT;

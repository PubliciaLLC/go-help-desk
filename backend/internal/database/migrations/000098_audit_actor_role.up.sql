-- Every audit entry and status-history row says which role its actor held when
-- it was written (#888). The masked views read that stamp. A row written before
-- this migration has no stamp, and the views read the snapshot taken here
-- instead (audit_role_read below). Nothing is backfilled.
--
-- This migration adds columns, functions, triggers and a snapshot of every
-- account's role. It changes no existing row, and it is instant at any size.
--
--   * A new row is stamped by the database at insert (BEFORE INSERT triggers),
--     inside the writer's transaction, and role_stamped is true from the start.
--   * role_stamped is false only on a row written before this migration. It is
--     the one marker that tells an unstamped old row from a new one. The presence
--     CHECKs need it, so that old rows stay legal and a new row without a stamp
--     is refused.
--   * audit_role_snapshot holds each account's role as it was when this migration
--     ran. It is kept permanently and never changed. A role change made after the
--     upgrade never reaches it, so an old row shows the role its actor held at
--     the upgrade. A role change touches no audit row at all: there is no trigger
--     on users.
--   * audit_role_read is the one reading rule: the stamp when there is one, else
--     the snapshot.
--
-- The first statement takes ACCESS EXCLUSIVE locks on both tables, in the order
-- the application takes its own: ticket_status_history, then audit_log. In one
-- transaction, internal/domain/ticket/status.go and create.go write the history
-- row before the audit entry. Taking them in one statement in that order is what
-- keeps this migration from deadlocking with a ticket change; a deadlock here
-- would leave the database dirty. The lock waits for any transaction that holds
-- either table (a backup, a long report). No other migration sets a lock timeout,
-- so this one does not. Apart from that lock, the migration is instant.

LOCK TABLE ticket_status_history, audit_log IN ACCESS EXCLUSIVE MODE;

-- named_roles holds the role of each person the diff names under
-- audit.UserIDKeys (assignee, follower, reporter), keyed by user id.
ALTER TABLE audit_log
    ADD COLUMN IF NOT EXISTS actor_role  TEXT NULL,
    ADD COLUMN IF NOT EXISTS named_roles JSONB NULL,
    ADD COLUMN IF NOT EXISTS role_stamped BOOLEAN NOT NULL DEFAULT false;
-- The default is false only for the rows that exist now (PostgreSQL stores it as
-- a missing value for them). A new row is filled from the start, so a writer that
-- skips the trigger still meets the CHECK below.
ALTER TABLE audit_log ALTER COLUMN role_stamped SET DEFAULT true;

ALTER TABLE ticket_status_history
    ADD COLUMN IF NOT EXISTS changed_by_role TEXT NULL,
    ADD COLUMN IF NOT EXISTS role_stamped BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE ticket_status_history ALTER COLUMN role_stamped SET DEFAULT true;

-- Each account's role when this migration ran. Rerunning keeps the rows it has.
-- No foreign key: a deleted account keeps its row here.
CREATE TABLE IF NOT EXISTS audit_role_snapshot (
    id   UUID PRIMARY KEY,
    role TEXT NOT NULL
);
INSERT INTO audit_role_snapshot (id, role) SELECT id, role FROM users
ON CONFLICT DO NOTHING;

-- The reading rule. stamp is the role stored on the row (actor_role, named_roles
-- entry, or changed_by_role); user_id is the person it belongs to. NULL when the
-- row has no stamp and the person is not in the snapshot (no actor, or an account
-- that did not exist at the upgrade). A reader treats NULL as requester.
-- For a WHERE over many rows, the same rule as a join is
-- LEFT JOIN audit_role_snapshot s ON s.id = user_id, with coalesce(stamp, s.role).
CREATE OR REPLACE FUNCTION audit_role_read(stamp TEXT, user_id UUID) RETURNS TEXT
LANGUAGE sql STABLE PARALLEL SAFE AS $$
    SELECT coalesce(stamp, (SELECT s.role FROM audit_role_snapshot s WHERE s.id = user_id))
$$;

-- The diff keys that name a person. Must match audit.UserIDKeys (Go); a test
-- pins the two together.
-- PARALLEL SAFE: the page queries call it in their output list, and an unsafe
-- function there makes the whole query serial (measured: 2.7x on a text search).
CREATE OR REPLACE FUNCTION audit_named_user_ids(b jsonb, a jsonb) RETURNS uuid[]
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT coalesce(array_agg(DISTINCT s.v::uuid), ARRAY[]::uuid[])
    FROM (
        SELECT x.j ->> k AS v
        FROM unnest(ARRAY['assignee_user_id', 'follower_user_id', 'reporter_user_id']) AS k,
             (VALUES (b), (a)) AS x(j)
    ) s
    WHERE s.v ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
$$;

-- The current role of each person audit_named_user_ids names, NULL when it names
-- nobody who has an account. Deleted accounts keep their role.
-- Start from the named ids, never from users. This runs for every audit row.
-- Written as "users WHERE id = ANY(audit_named_user_ids(b, a))", a plan that
-- scans users calls the function once for each account, even to name nobody
-- (#876). OFFSET 0 keeps the lookup driven by the ids: none, and users is not
-- read.
CREATE OR REPLACE FUNCTION audit_named_roles(b jsonb, a jsonb) RETURNS jsonb
LANGUAGE sql STABLE AS $$
    SELECT jsonb_object_agg(n.id::text, r.role)
    FROM unnest(audit_named_user_ids(b, a)) AS n(id)
    CROSS JOIN LATERAL (SELECT u.role FROM users u WHERE u.id = n.id OFFSET 0) r
$$;

CREATE OR REPLACE FUNCTION audit_log_stamp_roles() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.actor_role IS NULL AND NEW.actor_id IS NOT NULL THEN
        NEW.actor_role := (SELECT u.role FROM users u WHERE u.id = NEW.actor_id);
    END IF;
    NEW.named_roles := audit_named_roles(NEW.before, NEW.after);
    NEW.role_stamped := true;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION ticket_status_history_stamp_role() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.changed_by_role IS NULL AND NEW.changed_by_user_id IS NOT NULL THEN
        NEW.changed_by_role := (SELECT u.role FROM users u WHERE u.id = NEW.changed_by_user_id);
    END IF;
    NEW.role_stamped := true;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS audit_log_stamp_roles_trg ON audit_log;
CREATE TRIGGER audit_log_stamp_roles_trg
    BEFORE INSERT ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_log_stamp_roles();

DROP TRIGGER IF EXISTS ticket_status_history_stamp_role_trg ON ticket_status_history;
CREATE TRIGGER ticket_status_history_stamp_role_trg
    BEFORE INSERT ON ticket_status_history
    FOR EACH ROW EXECUTE FUNCTION ticket_status_history_stamp_role();

-- Dropped first so a rerun is a no-op rather than an error (the test runs up twice).
-- NOT VALID: the CHECKs are not scanned against the existing rows, which keeps
-- this migration instant. They apply to every new row and every changed row. An
-- old row passes both anyway: its actor_role is NULL, and role_stamped is false,
-- so the presence test is not needed for it.
ALTER TABLE audit_log
    DROP CONSTRAINT IF EXISTS audit_log_actor_role_check,
    DROP CONSTRAINT IF EXISTS audit_log_actor_role_present,
    ADD CONSTRAINT audit_log_actor_role_check CHECK (actor_role IS NULL OR actor_role IN ('admin', 'staff', 'user')) NOT VALID,
    ADD CONSTRAINT audit_log_actor_role_present CHECK (actor_id IS NULL OR actor_role IS NOT NULL OR NOT role_stamped) NOT VALID;
ALTER TABLE ticket_status_history
    DROP CONSTRAINT IF EXISTS ticket_status_history_changed_by_role_check,
    DROP CONSTRAINT IF EXISTS ticket_status_history_changed_by_role_present,
    ADD CONSTRAINT ticket_status_history_changed_by_role_check CHECK (changed_by_role IS NULL OR changed_by_role IN ('admin', 'staff', 'user')) NOT VALID,
    ADD CONSTRAINT ticket_status_history_changed_by_role_present CHECK (changed_by_user_id IS NULL OR changed_by_role IS NOT NULL OR NOT role_stamped) NOT VALID;

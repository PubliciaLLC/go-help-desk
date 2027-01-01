-- Every audit entry and status-history row says which role its actor held when
-- it was written (#888). The masked views read that stamp, so a requester
-- later made staff stays hidden on what they did as a requester, and a staff
-- member later made a requester stays named on what they did as staff.
--
-- This migration adds columns, functions, triggers and a snapshot of every
-- account's role. It changes no existing row, and it is instant at any size.
-- The rows written before it are stamped by the background fill
-- (internal/database/rolefill), in small batches, while the server runs. A
-- row's stamp is NULL until the fill reaches it; a reader that needs one must
-- read the snapshot, not users.role (see the design note on the fallback).
--
--   * A new row is stamped by the database at insert (BEFORE INSERT triggers),
--     inside the writer's transaction, and roles_filled is true from the start.
--   * The snapshot audit_role_snapshot holds each account's role as it was when
--     this migration ran. The fill stamps the older rows from the snapshot, so a
--     role change made after the upgrade never reaches them. A role change
--     touches no audit row at all: there is no trigger on users.
--   * The presence CHECKs are added NOT VALID: they apply to every new row at
--     once, and the fill validates them for the old rows when it finishes.
--   * The fill drops the snapshot when it is done.
--
-- Lock timeout: a lock this migration cannot get within five seconds makes it
-- fail and roll back. golang-migrate does not retry a failed migration, so the
-- server does not start until it is run again (a restart).
SET LOCAL lock_timeout = '5s';

-- named_roles holds the role of each person the diff names under
-- audit.UserIDKeys (assignee, follower, reporter), keyed by user id.
ALTER TABLE audit_log
    ADD COLUMN IF NOT EXISTS actor_role  TEXT NULL,
    ADD COLUMN IF NOT EXISTS named_roles JSONB NULL,
    ADD COLUMN IF NOT EXISTS roles_filled BOOLEAN NOT NULL DEFAULT false;
-- The default is false only for the rows that exist now (PostgreSQL stores it as
-- a missing value for them). A new row is filled from the start, so a writer that
-- skips the trigger still meets the CHECK below.
ALTER TABLE audit_log ALTER COLUMN roles_filled SET DEFAULT true;
ALTER TABLE ticket_status_history
    ADD COLUMN IF NOT EXISTS changed_by_role TEXT NULL;

-- Each account's role when this migration ran. Rerunning keeps the rows it has.
CREATE TABLE IF NOT EXISTS audit_role_snapshot (
    id   UUID PRIMARY KEY,
    role TEXT NOT NULL
);
INSERT INTO audit_role_snapshot (id, role) SELECT id, role FROM users
ON CONFLICT DO NOTHING;

-- The fill's progress: one row per table. cursor_id is the last id it has
-- finished (the all-zero uuid at the start). done is set when the table has no
-- unfilled row left.
CREATE TABLE IF NOT EXISTS audit_role_fill (
    name      TEXT PRIMARY KEY CHECK (name IN ('audit_log', 'ticket_status_history')),
    cursor_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    done      BOOLEAN NOT NULL DEFAULT false
);
INSERT INTO audit_role_fill (name) VALUES ('audit_log'), ('ticket_status_history')
ON CONFLICT DO NOTHING;

-- The diff keys that name a person. Must match audit.UserIDKeys (Go); a test
-- pins the two together.
CREATE OR REPLACE FUNCTION audit_named_user_ids(b jsonb, a jsonb) RETURNS uuid[]
LANGUAGE sql IMMUTABLE AS $$
    SELECT coalesce(array_agg(DISTINCT s.v::uuid), ARRAY[]::uuid[])
    FROM (
        SELECT x.j ->> k AS v
        FROM unnest(ARRAY['assignee_user_id', 'follower_user_id', 'reporter_user_id']) AS k,
             (VALUES (b), (a)) AS x(j)
    ) s
    WHERE s.v ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
$$;

-- The current role of each person audit_named_user_ids names, NULL when it names
-- nobody who has an account. Deleted accounts keep their role. Used at insert
-- only; the fill reads the snapshot.
CREATE OR REPLACE FUNCTION audit_named_roles(b jsonb, a jsonb) RETURNS jsonb
LANGUAGE sql STABLE AS $$
    SELECT jsonb_object_agg(u.id::text, u.role)
    FROM users u
    WHERE u.id = ANY(audit_named_user_ids(b, a))
$$;

CREATE OR REPLACE FUNCTION audit_log_stamp_roles() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.actor_role IS NULL AND NEW.actor_id IS NOT NULL THEN
        NEW.actor_role := (SELECT u.role FROM users u WHERE u.id = NEW.actor_id);
    END IF;
    NEW.named_roles := audit_named_roles(NEW.before, NEW.after);
    NEW.roles_filled := true;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION ticket_status_history_stamp_role() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.changed_by_role IS NULL AND NEW.changed_by_user_id IS NOT NULL THEN
        NEW.changed_by_role := (SELECT u.role FROM users u WHERE u.id = NEW.changed_by_user_id);
    END IF;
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
-- NOT VALID: checked on every new and changed row, not on the rows the fill has
-- yet to reach. An unfilled row may lack its actor's role; a filled one may not.
-- The fill validates them when it finishes.
ALTER TABLE audit_log
    DROP CONSTRAINT IF EXISTS audit_log_actor_role_check,
    DROP CONSTRAINT IF EXISTS audit_log_actor_role_present,
    ADD CONSTRAINT audit_log_actor_role_check CHECK (actor_role IS NULL OR actor_role IN ('admin', 'staff', 'user')) NOT VALID,
    ADD CONSTRAINT audit_log_actor_role_present CHECK (actor_id IS NULL OR actor_role IS NOT NULL OR NOT roles_filled) NOT VALID;
ALTER TABLE ticket_status_history
    DROP CONSTRAINT IF EXISTS ticket_status_history_changed_by_role_check,
    DROP CONSTRAINT IF EXISTS ticket_status_history_changed_by_role_present,
    ADD CONSTRAINT ticket_status_history_changed_by_role_check CHECK (changed_by_role IS NULL OR changed_by_role IN ('admin', 'staff', 'user')) NOT VALID,
    ADD CONSTRAINT ticket_status_history_changed_by_role_present CHECK (changed_by_user_id IS NULL OR changed_by_role IS NOT NULL) NOT VALID;

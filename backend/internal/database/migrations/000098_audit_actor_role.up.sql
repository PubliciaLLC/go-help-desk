-- Every audit entry and status-history row says which role its actor held when
-- it was written (#888). The masked views read that stamp, so a requester
-- later made staff stays hidden on what they did as a requester, and a staff
-- member later made a requester stays named on what they did as staff.
--
-- This migration only adds the columns, the functions and the triggers. It
-- touches no existing row, so it takes a few milliseconds at any size. The rows
-- written before it are stamped by the background fill (internal/database/
-- rolefill), in small batches, while the server runs. Until a row is filled its
-- stamp is NULL, and a reader falls back to the role the person holds now.
--
--   * A new row is stamped by the database at insert (BEFORE INSERT triggers),
--     inside the writer's transaction, and roles_filled is set true.
--   * A role change stamps the unfilled rows of that person first, in the same
--     transaction (users_role_change_stamp_trg), with the role they held before.
--     This covers every path that changes a role: it is the one table, not a
--     query list. The trigger does nothing once the fill has finished.
--   * The presence CHECKs are added NOT VALID: they apply to every new row at
--     once, and the fill validates them for the old rows when it is done.
--
-- named_roles holds the role of each person the diff names under
-- audit.UserIDKeys (assignee, follower, reporter), keyed by user id. A key that
-- a role change stamped is kept; the fill adds the rest.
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

-- The fill's progress: one row per table. cursor_id is the last id it has
-- finished (the all-zero uuid at the start). done is set when the table has no
-- unfilled row left and its CHECKs are validated.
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
-- nobody who has an account. Deleted accounts keep their role.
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

-- A role change, in the same transaction, before the fill reaches the rows. The
-- rows it stamps get the role the person held before the change (OLD.role). It
-- does nothing once the fill has finished, so it costs nothing after that.
CREATE OR REPLACE FUNCTION users_role_change_stamp() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM audit_role_fill WHERE NOT done) THEN
        RETURN NEW;
    END IF;
    UPDATE audit_log SET actor_role = OLD.role
    WHERE actor_id = NEW.id AND actor_role IS NULL;
    UPDATE audit_log SET named_roles = coalesce(named_roles, '{}'::jsonb) || jsonb_build_object(NEW.id::text, OLD.role)
    WHERE NOT roles_filled
      AND audit_named_user_ids(before, after) @> ARRAY[NEW.id]
      AND NOT (coalesce(named_roles, '{}'::jsonb) ? NEW.id::text);
    UPDATE ticket_status_history SET changed_by_role = OLD.role
    WHERE changed_by_user_id = NEW.id AND changed_by_role IS NULL;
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

DROP TRIGGER IF EXISTS users_role_change_stamp_trg ON users;
CREATE TRIGGER users_role_change_stamp_trg
    AFTER UPDATE OF role ON users
    FOR EACH ROW WHEN (OLD.role IS DISTINCT FROM NEW.role)
    EXECUTE FUNCTION users_role_change_stamp();

-- Dropped first so a rerun is a no-op rather than an error (the test runs up twice).
-- NOT VALID: checked on every new and changed row, not on the rows the fill has
-- yet to reach. An unfilled row may lack its actor's role (a role change may
-- still stamp its named ids first); a filled one may not. The fill validates
-- them when it finishes.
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

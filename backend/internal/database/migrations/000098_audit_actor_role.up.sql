-- Every audit entry and status-history row says which role its actor held when
-- it was written (#888). The masked views read that stamp, so a requester
-- later made staff stays hidden on what they did as a requester, and a staff
-- member later made a requester stays named on what they did as staff.
--
-- The database writes the stamp, not the callers: a BEFORE INSERT trigger reads
-- the actor's role inside the writer's own transaction. A writer that
-- forgets is refused by the CHECK below, because an entry with an actor and
-- no stamp is not allowed to exist.
--
-- named_roles holds the role of each person an entry's diff names under
-- audit.UserIDKeys (assignee, follower, reporter), keyed by user id. It is always
-- computed by the trigger, never supplied, so a row cannot carry a forged one.
--
-- Migration 000098 was 000091 in the design; the number moved when other
-- migrations landed first.
ALTER TABLE audit_log
    ADD COLUMN IF NOT EXISTS actor_role  TEXT NULL,
    ADD COLUMN IF NOT EXISTS named_roles JSONB NULL;
ALTER TABLE ticket_status_history
    ADD COLUMN IF NOT EXISTS changed_by_role TEXT NULL;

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

-- The role of each person audit_named_user_ids names, NULL when it names nobody
-- who has an account. Deleted accounts keep their role.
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

-- Backfill: stamp every existing row from the role each person holds now, the
-- moment this migration runs. The server keeps no role history to do better
-- (see the upgrade notes). Only rows that name someone or have an actor are
-- rewritten. The triggers are on INSERT only, so this UPDATE fires neither.
-- Re-running changes nothing: every row it touches already has its stamp.
UPDATE audit_log a
SET actor_role  = (SELECT u.role FROM users u WHERE u.id = a.actor_id),
    named_roles = audit_named_roles(a.before, a.after)
WHERE a.actor_role IS NULL
  AND (a.actor_id IS NOT NULL
       OR a.before ?| ARRAY['assignee_user_id', 'follower_user_id', 'reporter_user_id']
       OR a.after ?| ARRAY['assignee_user_id', 'follower_user_id', 'reporter_user_id']);

UPDATE ticket_status_history h
SET changed_by_role = (SELECT u.role FROM users u WHERE u.id = h.changed_by_user_id)
WHERE h.changed_by_role IS NULL AND h.changed_by_user_id IS NOT NULL;

-- Dropped first so a rerun is a no-op rather than an error (the test runs up twice).
ALTER TABLE audit_log
    DROP CONSTRAINT IF EXISTS audit_log_actor_role_check,
    DROP CONSTRAINT IF EXISTS audit_log_actor_role_present,
    ADD CONSTRAINT audit_log_actor_role_check CHECK (actor_role IS NULL OR actor_role IN ('admin', 'staff', 'user')),
    ADD CONSTRAINT audit_log_actor_role_present CHECK (actor_id IS NULL OR actor_role IS NOT NULL);
ALTER TABLE ticket_status_history
    DROP CONSTRAINT IF EXISTS ticket_status_history_changed_by_role_check,
    DROP CONSTRAINT IF EXISTS ticket_status_history_changed_by_role_present,
    ADD CONSTRAINT ticket_status_history_changed_by_role_check CHECK (changed_by_role IS NULL OR changed_by_role IN ('admin', 'staff', 'user')),
    ADD CONSTRAINT ticket_status_history_changed_by_role_present CHECK (changed_by_user_id IS NULL OR changed_by_role IS NOT NULL);

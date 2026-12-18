-- 1.3.0 hardening (C-03): a key outlives nothing its owner lost. Before this,
-- a demoted, disabled or deleted owner's keys stayed; the role check or the
-- active check refused most of them, and re-enabling an account revived them.
-- From here on a role change, a disable and a delete delete the keys in the
-- same statement (queries/users.sql); this deletes the ones the old rules left.
--
-- Staff keys holding a scope staff are no longer offered (users:read from
-- before #290) are NOT touched: they work today within the role check, and
-- deleting a working integration at upgrade is not this release's call. They go
-- at the next role change, or by hand.
--
-- One audit entry per affected account, in the same statement: a key that
-- disappears at upgrade is explained in the account's own history. No actor,
-- because no person is behind a migration. The reason is stored under
-- key_revocation_reason, the name the audit view's allow-list shows (a bare
-- "reason" would be shown for every entity type).
--
-- Re-running it finds nothing left to delete and so writes nothing.
WITH gone AS (
    DELETE FROM api_keys k
    USING users u
    WHERE k.user_id = u.id
      AND (u.deleted_at IS NOT NULL OR u.disabled OR u.role = 'user')
    RETURNING k.user_id
)
INSERT INTO audit_log (entity_type, entity_id, action, after)
SELECT 'user', user_id, 'api_keys_revoked',
       jsonb_build_object('keys_revoked', count(*), 'key_revocation_reason', 'upgrade')
FROM gone
GROUP BY user_id;

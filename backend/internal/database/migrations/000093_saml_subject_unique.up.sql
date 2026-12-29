-- One SAML identity belongs to one live account. The index from 000001 was not
-- unique, so two concurrent links could bind one NameID to two accounts.
--
-- 1. Among LIVE accounts (disabled counts as live) sharing a NameID, one keeps
--    it: an enabled account before a disabled one (which could not sign in with
--    it), then an administrator, then the oldest, then the lower id. The others
--    lose it and get one audit entry each: no actor, ids and a flag only (the
--    pattern of 000090). Such a person links again at their next SAML sign-in,
--    under the usual rules for linking a local account.
-- 2. The index becomes unique. Deleted rows may keep a subject.
WITH ranked AS (
  SELECT id,
         first_value(id) OVER w AS holder,
         row_number()    OVER w AS rn
  FROM users
  WHERE deleted_at IS NULL AND saml_subject <> ''
  WINDOW w AS (PARTITION BY saml_subject
               ORDER BY disabled, (role = 'admin') DESC, created_at, id)
), cleared AS (
  UPDATE users u
  SET saml_subject = '', updated_at = now()
  FROM ranked r
  WHERE u.id = r.id AND r.rn > 1
  RETURNING u.id, r.holder
)
INSERT INTO audit_log (entity_type, entity_id, action, after)
SELECT 'user', id, 'saml_subject_cleared',
       jsonb_build_object('replaced_by_user_id', holder::text,
                          'saml_subject_changed', true)
FROM cleared;

DROP INDEX users_saml_subject_idx;
CREATE UNIQUE INDEX users_saml_subject_idx ON users (saml_subject)
  WHERE saml_subject <> '' AND deleted_at IS NULL;

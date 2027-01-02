-- Email addresses ignore case (owner ruling, 2026-12): an address has one
-- spelling, lower case, and the schema refuses any other. The unique index on
-- users.email then makes an address unique ignoring case, over every row.
--
-- 1. Two LIVE accounts (disabled counts as live) on one address in other
--    capitals stop the migration. Nothing is merged, deleted or renamed: the
--    operator chooses which account survives (server email-twins lists
--    them). The same check runs in Go before golang-migrate marks anything
--    (database.migrateReport), so the usual refusal leaves the schema at the
--    version it was at, and not dirty; this one is the belt for a runner that skips it.
-- 2. A deleted row that shares an address with another row gives it up, as a
--    create over a deleted address already does (ReleaseDeletedUserEmail): the
--    address becomes 'deleted-<id>@invalid' and both subjects are cleared. The
--    row keeps its id, so its tickets and history stay on it. The row that
--    keeps the address is the one GetUserByEmailAnyState chose until now: live
--    first, then the exactly lower-case spelling, then a row SAML did not
--    create, then the oldest, then the lower id. One audit entry per retired
--    row: no actor, ids and the reason only (the pattern of 000072).
-- 3. Every other address is lower-cased. updated_at is not touched and nothing
--    is audited: nobody changed the account.
-- 4. The rule itself.
DO $$
DECLARE n int;
BEGIN
  SELECT count(*) INTO n FROM (
    SELECT 1 FROM users WHERE deleted_at IS NULL
    GROUP BY lower(email) HAVING count(*) > 1) g;
  IF n > 0 THEN
    RAISE EXCEPTION 'migration 000090: % email address(es) are held by more than one live account, differing only in capitals. Run "server email-twins" to list them, and see "Email addresses ignore case" in the 1.3.0 upgrade notes. Nothing was changed.', n;
  END IF;
END $$;

WITH ranked AS (
  SELECT id,
         first_value(id) OVER w AS holder,
         row_number()    OVER w AS rn
  FROM users
  WINDOW w AS (PARTITION BY lower(email)
               ORDER BY (deleted_at IS NULL) DESC, (email = lower(email)) DESC,
                        (saml_subject = '') DESC, created_at, id)
), retired AS (
  UPDATE users u
  SET email = 'deleted-' || u.id::text || '@invalid', saml_subject = '', oidc_subject = '',
      updated_at = now()
  FROM ranked r
  WHERE u.id = r.id AND r.rn > 1 AND u.deleted_at IS NOT NULL
  RETURNING u.id, r.holder
)
INSERT INTO audit_log (entity_type, entity_id, action, after)
SELECT 'user', id, 'email_released',
       jsonb_build_object('replaced_by_user_id', holder::text,
                          'email_release_reason', 'upgrade_case_twin')
FROM retired;

UPDATE users SET email = lower(email) WHERE email <> lower(email);

ALTER TABLE users ADD CONSTRAINT users_email_lower CHECK (email = lower(email));

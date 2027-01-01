-- The older schema knows one provider of each kind, and its indexes are on the
-- subject alone. Where two rows hold one subject at two providers, the row changed
-- last keeps it (a live one first); the others lose it and link again at their
-- next sign-in, under the usual rules.
UPDATE users u SET oidc_subject = '' FROM (
    SELECT id, row_number() OVER (PARTITION BY oidc_subject
        ORDER BY (deleted_at IS NULL) DESC, updated_at DESC, id) AS rn
    FROM users WHERE oidc_subject <> '') r
WHERE u.id = r.id AND r.rn > 1;
UPDATE users u SET saml_subject = '' FROM (
    SELECT id, row_number() OVER (PARTITION BY saml_subject ORDER BY updated_at DESC, id) AS rn
    FROM users WHERE saml_subject <> '' AND deleted_at IS NULL) r
WHERE u.id = r.id AND r.rn > 1;

DROP INDEX users_oidc_subject_idx;
DROP INDEX users_saml_subject_idx;
ALTER TABLE users DROP COLUMN saml_provider, DROP COLUMN oidc_provider;
CREATE UNIQUE INDEX users_oidc_subject_idx ON users (oidc_subject) WHERE oidc_subject != '';
CREATE UNIQUE INDEX users_saml_subject_idx ON users (saml_subject)
    WHERE saml_subject <> '' AND deleted_at IS NULL;

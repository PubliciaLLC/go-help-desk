-- A single sign-on link always says which identity provider it belongs to
-- (migration 000095), and the database now holds every writer to it.
--
-- 000095 left no link without a provider. One written since without it gets the
-- same name 000095 gave a link nobody could place, so it shows in the links list
-- and can be cleared. Where a SAML or OIDC link at that name already has the
-- subject, the row's own id keeps the unique index satisfied.
UPDATE users u SET saml_provider = CASE
    WHEN EXISTS (SELECT 1 FROM users o WHERE o.saml_provider = 'unrecorded' AND o.saml_subject = u.saml_subject)
    THEN 'unrecorded:' || u.id::text ELSE 'unrecorded' END
WHERE u.saml_subject <> '' AND u.saml_provider = '';
UPDATE users u SET oidc_provider = CASE
    WHEN EXISTS (SELECT 1 FROM users o WHERE o.oidc_provider = 'unrecorded' AND o.oidc_subject = u.oidc_subject)
    THEN 'unrecorded:' || u.id::text ELSE 'unrecorded' END
WHERE u.oidc_subject <> '' AND u.oidc_provider = '';

ALTER TABLE users
    ADD CONSTRAINT users_saml_subject_has_provider CHECK (saml_subject = '' OR saml_provider <> ''),
    ADD CONSTRAINT users_oidc_subject_has_provider CHECK (oidc_subject = '' OR oidc_provider <> '');

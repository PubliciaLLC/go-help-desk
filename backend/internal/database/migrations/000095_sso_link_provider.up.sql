-- Which identity provider each single sign-on link belongs to: the OIDC issuer,
-- or the SAML provider's entity ID. A subject is unique only within its provider,
-- so a link is used only for a sign-in from the provider it was made with.
--
-- Existing links belong to the provider configured now.
--   OIDC: the issuer is the setting itself.
--   SAML: the entity ID is inside the metadata, which may have to be fetched, so
--   the link gets the name of the metadata's source, and the server replaces it
--   with the entity ID when it loads that same source
--   (user.SAMLMetadataSource, NameSAMLProvider).
-- 'unrecorded': links exist but no provider is configured.
ALTER TABLE users
    ADD COLUMN saml_provider TEXT NOT NULL DEFAULT '',
    ADD COLUMN oidc_provider TEXT NOT NULL DEFAULT '';

UPDATE users SET oidc_provider = COALESCE(
    (SELECT NULLIF(value #>> '{}', '') FROM settings WHERE key = 'oidc_issuer_url'), 'unrecorded')
WHERE oidc_subject <> '';

UPDATE users SET saml_provider = COALESCE(
    (SELECT 'metadata-xml:' || md5(NULLIF(value #>> '{}', '')) FROM settings WHERE key = 'saml_metadata_xml'),
    (SELECT 'metadata-url:' || NULLIF(value #>> '{}', '') FROM settings WHERE key = 'saml_metadata_url'),
    'unrecorded')
WHERE saml_subject <> '';

DROP INDEX users_oidc_subject_idx;
CREATE UNIQUE INDEX users_oidc_subject_idx ON users (oidc_provider, oidc_subject)
    WHERE oidc_subject <> '';
DROP INDEX users_saml_subject_idx;
CREATE UNIQUE INDEX users_saml_subject_idx ON users (saml_provider, saml_subject)
    WHERE saml_subject <> '' AND deleted_at IS NULL;

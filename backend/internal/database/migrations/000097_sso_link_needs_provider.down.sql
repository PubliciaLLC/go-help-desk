-- Drops the checks only. A link the up file named 'unrecorded' keeps the name.
ALTER TABLE users
    DROP CONSTRAINT users_saml_subject_has_provider,
    DROP CONSTRAINT users_oidc_subject_has_provider;

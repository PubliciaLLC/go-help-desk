-- Restores the plain index of 000001. Subjects the up file cleared do not come
-- back; their saml_subject_cleared audit entries say which accounts lost one.
DROP INDEX users_saml_subject_idx;
CREATE INDEX users_saml_subject_idx ON users (saml_subject) WHERE saml_subject != '';

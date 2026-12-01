ALTER TABLE sessions DROP COLUMN IF EXISTS account_epoch;
ALTER TABLE users DROP COLUMN IF EXISTS session_epoch;
DROP TABLE IF EXISTS oauth_tokens;
DROP TABLE IF EXISTS oauth_authorization_requests;
DROP TABLE IF EXISTS oauth_grants;
DROP TABLE IF EXISTS oauth_public_clients;
-- Settings rows are left, as 000052 and 000067 leave theirs.

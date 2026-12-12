-- A session whose epoch is not its account's was ended by a recovery (a
-- password or MFA reset, a disable, sign out everywhere) that could not delete
-- it: a request in flight minted it afterwards. Only the epoch keeps it dead,
-- so it goes before the epoch does; otherwise 1.2.0, or 1.3.0 after down and
-- up (both sides 0 again), would load it.
-- The guard resolves the tables the way the DELETE and ALTERs below do, through
-- the whole search_path (to_regclass), not current_schema(): a role's schema
-- ahead of public would otherwise hide the columns and skip the delete.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_attribute
               WHERE attrelid = to_regclass('sessions') AND attname = 'account_epoch' AND NOT attisdropped)
       AND EXISTS (SELECT 1 FROM pg_attribute
               WHERE attrelid = to_regclass('users') AND attname = 'session_epoch' AND NOT attisdropped) THEN
        DELETE FROM sessions s USING users u WHERE s.user_id = u.id AND s.account_epoch <> u.session_epoch;
    END IF;
END $$;
ALTER TABLE sessions DROP COLUMN IF EXISTS account_epoch;
ALTER TABLE users DROP COLUMN IF EXISTS session_epoch;
DROP TABLE IF EXISTS oauth_tokens;
DROP TABLE IF EXISTS oauth_authorization_requests;
DROP TABLE IF EXISTS oauth_grants;
DROP TABLE IF EXISTS oauth_public_clients;
-- Settings rows are left, as 000052 and 000067 leave theirs.

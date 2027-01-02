-- 1.3.0 hardening: when a client last asked for a token, so an administrator can
-- find an integration nobody uses before revoking it. NULL: never seen (every
-- client that existed before the column). Nullable with no default: a catalogue
-- change only, no table rewrite.
ALTER TABLE oauth_clients ADD COLUMN last_used_at TIMESTAMPTZ;

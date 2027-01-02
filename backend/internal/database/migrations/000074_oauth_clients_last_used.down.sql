-- Reverses 000074. The recorded times are lost. IF EXISTS so a repeat is harmless.
ALTER TABLE oauth_clients DROP COLUMN IF EXISTS last_used_at;

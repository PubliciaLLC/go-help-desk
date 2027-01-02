-- 1.3.0 (beta only): four settings keys were added and retired inside this
-- release, so they never shipped. A beta database may still hold a row for one
-- of them, plaintext or sealed. Nothing reads these rows: the settings allow-list
-- refuses them and the secret machinery acts only on known keys. Deleting them
-- removes the stored value, which no release can read anyway.
DELETE FROM settings
WHERE key IN (
    'attachment_vt_lookup',
    'attachment_vt_api_key',
    'attachment_reputation_provider',
    'attachment_reputation_api_key'
);

-- Removes the smtp_* rows that v1.2.0's generic settings write could store (#872).
--
-- v1.2.0's PATCH /admin/settings stored any key, with no check, and no release
-- has read these keys until now. The outgoing-mail reader reads them from this
-- release on, so a stale row would change what is sent:
--   smtp_enabled = false   would switch an environment install off, silently;
--   smtp_port = "587"      (a string) would fail every send;
--   smtp_host              would become the sending server, unvalidated.
-- No writer of these keys exists in this release, so the rows can only be
-- stale. Run once, at the upgrade; running it again finds nothing to remove.
DELETE FROM settings WHERE key IN (
    'smtp_host', 'smtp_port', 'smtp_user', 'smtp_from',
    'smtp_security', 'smtp_password', 'smtp_enabled'
);

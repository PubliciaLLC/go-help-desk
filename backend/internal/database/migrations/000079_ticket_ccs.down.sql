-- Removes CC recipients. A CC's link token is deleted, not kept: once cc_id
-- goes, the token would be a working guest link to the ticket. Replies and
-- attachments written by a CC keep their text and lose only the link to the row.
DELETE FROM guest_access_tokens WHERE cc_id IS NOT NULL;

ALTER TABLE guest_access_tokens DROP CONSTRAINT IF EXISTS guest_access_tokens_revoked_is_cc;
ALTER TABLE guest_access_tokens DROP CONSTRAINT IF EXISTS guest_access_tokens_cc_fk;
DROP INDEX IF EXISTS idx_guest_access_tokens_cc;
ALTER TABLE guest_access_tokens DROP COLUMN IF EXISTS revoked_at;
ALTER TABLE guest_access_tokens DROP COLUMN IF EXISTS cc_id;

DROP INDEX IF EXISTS attachments_cc_id;
DROP INDEX IF EXISTS ticket_replies_cc_id;
ALTER TABLE password_reset_tokens DROP COLUMN IF EXISTS sent_to;
ALTER TABLE attachments DROP COLUMN IF EXISTS cc_email;
ALTER TABLE attachments DROP COLUMN IF EXISTS cc_id;
ALTER TABLE ticket_replies DROP COLUMN IF EXISTS by_cc;
ALTER TABLE ticket_replies DROP COLUMN IF EXISTS cc_email;
ALTER TABLE ticket_replies DROP COLUMN IF EXISTS cc_id;

DROP TABLE IF EXISTS ticket_cc_optouts;
DROP TABLE IF EXISTS ticket_ccs;

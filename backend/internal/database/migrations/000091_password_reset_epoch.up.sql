-- A reset link remembers the account's security epoch when it was mailed, so a
-- recovery (which adds one to users.session_epoch) also ends the link. Links
-- already mailed get the epoch as it is now and stay good for their 30 minutes.
ALTER TABLE password_reset_tokens ADD COLUMN account_epoch BIGINT NOT NULL DEFAULT 0;
UPDATE password_reset_tokens t SET account_epoch = u.session_epoch FROM users u WHERE u.id = t.user_id;

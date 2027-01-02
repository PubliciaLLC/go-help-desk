-- No inverse. The up migration deleted credentials, and a deleted credential
-- cannot be restored: the token was only ever stored hashed. The audit entries
-- it wrote stay, because they record what happened (action api_keys_revoked,
-- key_revocation_reason upgrade, with how many keys each account lost).
SELECT 1;

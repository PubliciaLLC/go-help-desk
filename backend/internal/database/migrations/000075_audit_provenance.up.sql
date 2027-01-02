-- Where an audit entry came from (H3, 1.3.0): the door it came through, and the
-- credential that opened it. The actor says WHO; this says HOW, so "the key
-- that edited this" and "the same person at the keyboard" stop looking alike.
--
-- Every column is NULL for a row written before this migration and for a write
-- that carried no provenance (a test, a migration): there is none to invent,
-- and "system" would be a claim.
ALTER TABLE audit_log
    ADD COLUMN via             TEXT NULL,
    ADD COLUMN credential_kind TEXT NULL,
    -- api_keys.id, oauth_clients.id, or the id of an MCP connection; no foreign
    -- key, because an entry must outlive the credential it names.
    ADD COLUMN credential_id   UUID NULL,
    ADD CONSTRAINT audit_log_via_check
        CHECK (via IS NULL OR via IN ('web', 'api', 'mcp', 'guest', 'system', 'cli')),
    -- Admits oauth_token now, so the migration that adds MCP connections need
    -- not touch it. A session is not a credential kind: its entries leave both
    -- columns NULL.
    ADD CONSTRAINT audit_log_credential_kind_check
        CHECK (credential_kind IS NULL OR credential_kind IN ('api_key', 'oauth_client', 'oauth_token')),
    ADD CONSTRAINT audit_log_credential_pair_check
        CHECK ((credential_kind IS NULL) = (credential_id IS NULL));

-- "Everything this key did", newest first.
--
-- Built inside the migration, not concurrently, as 000021 and 000068 built
-- theirs (and a concurrent build cannot share a file with the ALTER above). The
-- index is partial and every credential_id is NULL when it is built, so it finds
-- nothing to index; the cost is one read of the table, before the server answers.
CREATE INDEX audit_log_credential_idx ON audit_log (credential_id, created_at DESC)
    WHERE credential_id IS NOT NULL;

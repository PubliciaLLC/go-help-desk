-- MCP connections (1.3.0): a person approves an AI assistant in the browser
-- and the assistant gets its own short-lived, refreshable, revocable token,
-- acting as that person on /mcp only. See DESIGN.md, MCP connections.

-- Apps that registered themselves (RFC 7591). Public clients: no secret.
-- Identical registrations (loopback ports ignored) share one row.
CREATE TABLE oauth_public_clients (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id        TEXT NOT NULL UNIQUE CHECK (client_id ~ '^ghd_pc_[0-9a-f]{32}$'),
    metadata_hash    TEXT NOT NULL UNIQUE CHECK (metadata_hash ~ '^[0-9a-f]{64}$'),
    client_name      TEXT NULL CHECK (client_name IS NULL OR char_length(client_name) BETWEEN 1 AND 100),
    redirect_uris    TEXT[] NOT NULL CHECK (cardinality(redirect_uris) BETWEEN 1 AND 10),
    software_id      TEXT NULL CHECK (software_id IS NULL OR octet_length(software_id) <= 200),
    software_version TEXT NULL CHECK (software_version IS NULL OR octet_length(software_version) <= 200),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Set by an approval or a code exchange, never by /oauth/authorize. NULL:
    -- never used, which the 24-hour expiry and the 1,000 cap count. It grants
    -- nothing: no client is trusted for having been used, because anyone can
    -- register a client and approve it with their own account.
    last_used_at     TIMESTAMPTZ NULL
);
CREATE INDEX oauth_public_clients_unused_idx ON oauth_public_clients (created_at) WHERE last_used_at IS NULL;

-- Connections. Several per person and app are allowed (one per device).
CREATE TABLE oauth_grants (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    client_id    UUID NOT NULL REFERENCES oauth_public_clients(id) ON DELETE CASCADE,
    scopes       TEXT[] NOT NULL CHECK (cardinality(scopes) >= 1
                                        AND scopes <@ ARRAY['tickets:read', 'tickets:write']::text[]),
    resource     TEXT NOT NULL,
    -- Where this connection's code was sent: the request's redirect URI at
    -- approval. The lists and the audit entries show this, not the app's
    -- first registered address, which may be a different host entirely. The
    -- authority starts with a host character: not empty, not just a port.
    redirect_uri TEXT NOT NULL CHECK (octet_length(redirect_uri) <= 2000
                                      AND redirect_uri ~* '^https?://[^/?#@:[:space:]][^/?#@[:space:]]*([/?]|$)'),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at   TIMESTAMPTZ NOT NULL,
    last_used_at TIMESTAMPTZ NULL
);
CREATE INDEX oauth_grants_user_idx ON oauth_grants (user_id, client_id);
CREATE INDEX oauth_grants_client_idx ON oauth_grants (client_id);
CREATE INDEX oauth_grants_expires_idx ON oauth_grants (expires_at);

-- Pending and error authorization requests, the approval and the code.
CREATE TABLE oauth_authorization_requests (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    handle_hash     TEXT NOT NULL UNIQUE CHECK (handle_hash ~ '^[0-9a-f]{64}$'),
    binding_hash    TEXT NOT NULL CHECK (binding_hash ~ '^[0-9a-f]{64}$'),
    client_id       UUID NOT NULL REFERENCES oauth_public_clients(id) ON DELETE CASCADE,
    -- Who asked: the rate limiter's key (the address, or the /64 of an IPv6
    -- one). The pending caps are per origin, so one address cannot fill the
    -- table for everybody else. Empty: the handler sent none, one shared bucket.
    origin_key      TEXT NOT NULL CHECK (char_length(origin_key) <= 100),
    redirect_uri    TEXT NOT NULL,
    redirect_sent   BOOLEAN NOT NULL,           -- the request named redirect_uri (token request must repeat it)
    state           TEXT NULL CHECK (state IS NULL OR octet_length(state) <= 1024),
    -- An error request: the app's error, shown on the consent page as a link.
    error_code      TEXT NULL CHECK (error_code IS NULL OR error_code IN
                        ('unsupported_response_type', 'invalid_request', 'invalid_scope', 'invalid_target')),
    code_challenge  TEXT NULL CHECK (code_challenge IS NULL OR code_challenge ~ '^[A-Za-z0-9_-]{43}$'),
    scopes          TEXT[] NULL,
    resource        TEXT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at      TIMESTAMPTZ NOT NULL,
    user_id         UUID NULL REFERENCES users(id) ON DELETE CASCADE,
    grant_id        UUID NULL REFERENCES oauth_grants(id) ON DELETE SET NULL,
    code_hash       TEXT NULL UNIQUE CHECK (code_hash IS NULL OR code_hash ~ '^[0-9a-f]{64}$'),
    code_expires_at TIMESTAMPTZ NULL,
    code_used_at    TIMESTAMPTZ NULL,
    CONSTRAINT oauth_requests_pending_or_error CHECK (
        (error_code IS NULL AND code_challenge IS NOT NULL AND scopes IS NOT NULL AND resource IS NOT NULL)
     OR (error_code IS NOT NULL AND user_id IS NULL)),
    CONSTRAINT oauth_requests_code_set_together
        CHECK ((code_hash IS NULL) = (code_expires_at IS NULL) AND (code_hash IS NULL) = (user_id IS NULL)),
    CONSTRAINT oauth_requests_used_needs_code CHECK (code_used_at IS NULL OR code_hash IS NOT NULL)
);
CREATE INDEX oauth_requests_created_idx ON oauth_authorization_requests (created_at);
CREATE INDEX oauth_requests_live_idx ON oauth_authorization_requests (client_id, expires_at);
CREATE INDEX oauth_requests_origin_idx ON oauth_authorization_requests (origin_key, client_id, expires_at);
CREATE INDEX oauth_requests_expires_idx ON oauth_authorization_requests (expires_at);
CREATE INDEX oauth_requests_user_idx ON oauth_authorization_requests (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX oauth_requests_grant_idx ON oauth_authorization_requests (grant_id) WHERE grant_id IS NOT NULL;

-- Access and refresh tokens. A rotated refresh token keeps its row (used_at
-- set) until its own expiry: that is how reuse is detected.
CREATE TABLE oauth_tokens (
    token_hash TEXT PRIMARY KEY CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    grant_id   UUID NOT NULL REFERENCES oauth_grants(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('access', 'refresh')),
    scopes     TEXT[] NOT NULL CHECK (cardinality(scopes) >= 1
                                      AND scopes <@ ARRAY['tickets:read', 'tickets:write']::text[]),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ NULL,
    CONSTRAINT oauth_tokens_only_refresh_is_spent CHECK (kind = 'refresh' OR used_at IS NULL)
);
CREATE INDEX oauth_tokens_grant_idx ON oauth_tokens (grant_id);
-- The cleanup asks "has this connection an unspent refresh token?"; a connection
-- holds about 720 spent ones in steady state, which this index leaves out.
CREATE INDEX oauth_tokens_live_refresh_idx ON oauth_tokens (grant_id) WHERE kind = 'refresh' AND used_at IS NULL;
CREATE INDEX oauth_tokens_expires_idx ON oauth_tokens (expires_at);

-- The account's security epoch. Every change that ends an account's sessions
-- for a recovery or a lifecycle reason (role, disable, delete, a password set
-- by anyone, the second factors cleared, unlock, an administrator removing a
-- passkey, sign out everywhere with the box, a suspected cloned key, the first
-- second factor) adds one to it in the same statement. A session carries the
-- epoch of the credential check that minted it, and loads, or approves a
-- connection, only while the two are equal. So a session the change could not
-- see (written while it waited for the row) and one minted afterwards by a
-- request that was already in flight are both dead: deleting rows alone can
-- only end the sessions that exist when the delete runs. Internal: never shown.
ALTER TABLE users ADD COLUMN session_epoch BIGINT NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN account_epoch BIGINT NOT NULL DEFAULT 0;

---
title: "ADR-0008: Issued bearer secrets are random and stored as a hash, with three exceptions"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/auth/apikey.go
  - backend/internal/domain/connection/rules.go
  - backend/internal/domain/connection/tokens.go
  - backend/internal/domain/connection/service.go
  - backend/internal/domain/ticket/guesttoken.go
  - backend/internal/domain/passwordreset/service.go
  - backend/internal/domain/registration/service.go
  - backend/internal/server/handler_admin_credentials.go
design_sections:
  - Forgot password (#451)
  - First-run setup and signup links (C-16, C-17)
  - "MCP connections: OAuth authorization code with PKCE (1.3.0)"
  - Guest Submission (Optional, Off by Default)
migrations: ["000001", "000022", "000049", "000073", "000079", "000087"]
openapi_tags: []
aliases: [ADR-0008, secrets stored as hashes]
---
# ADR-0008: Issued bearer secrets are random and stored as a hash, with three exceptions

- **Decision status:** Proposed
- **Date:** 2026-04-10 for API keys, which are hashed from the initial commit (bd4dc33b, "Initial commit: open-help-desk project scaffold"). The rule as a whole is set by the later changes: the hashed reset link (74098736, 2026-10-16), the hashed signup link (b1c5194c, 2026-11-28) and the MCP connection secrets (5938fb05, 2026-11-27). The date the decision was taken is not recorded.
- **Decided by:** not recorded. DESIGN gives the reasons for each secret and names no owner ruling.

## Context

Several secrets let a bearer act without a password: API keys, guest links and copy recipients' links, password-reset links, signup links, MCP connection codes and tokens, and OAuth consent handles. A copy of the database must not be enough to act as anyone. DESIGN states this for the reset link: a copy of the database holds nothing that can be turned into a reset. (spec: DESIGN.md, section "Forgot password (#451)")

Before the signup change, the signup link was a UUID stored as sent, so anyone who could read the table could complete someone's signup. The link is now 32 random bytes, and only the hash is kept. (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)")

## Decision

Each secret listed below is a random value of 256 bits, and the database keeps only its SHA-256. The raw value is shown once, or mailed once. A lookup hashes what the caller presents and reads one indexed row. No bcrypt runs on a lookup.

Three bearer credentials the server issues are outside this rule. The browser session id is random and is the primary key of its `sessions` row, not a hash, so a copy of that table holds usable session ids (ADR-0006). The OAuth client-credentials access token is a signed JWT and is not stored at all (ADR-0012). The SAML hand-over cookie is a short-lived signed JWT that is not stored; only the hash of a spent one is kept, so it can be used once (src: backend/internal/database/sessionstore/sessionstore.go#Store.SpendSAMLHandover).

The two helpers differ in what is hashed:

- `GenerateToken` makes 32 random bytes and hex-encodes them. The raw token is the 64-character hex string. The stored value is the SHA-256 of that hex text. It is used as it is for OAuth client secrets, guest links, reset links and signup links, and with a prefix for API keys (below). (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken)
- `NewSecret(prefix)` makes 32 random bytes, encodes them as unpadded base64url and prefixes the result. The stored value is the SHA-256 of the whole string, prefix included. The MCP access and refresh tokens use the prefixes `ghd_at_` and `ghd_rt_`. (src: backend/internal/domain/connection/rules.go#NewSecret) (src: backend/internal/domain/connection/rules.go#HashSecret)

Per secret:

- API keys: the raw key is `GHD_` followed by the 64 hex characters of `GenerateToken`. `issueAPIKey` calls `GenerateToken`, discards the hash it returns, adds the `GHD_` prefix, and stores `HashToken` of the prefixed string. So the stored value is the SHA-256 of the 68-character key, prefix included. On every request the bearer value, prefix included, is hashed and the key row is looked up. (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey) (src: backend/internal/middleware/auth.go#APIKeyAuth)
- OAuth client secrets: `GenerateToken` at creation, and the hash is stored in the client row. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateOAuthClient)
- Guest links: `GenerateToken` in the guest-token issue (`issueGuestToken`), and `HashToken` on lookup (`GuestLinkForToken`, which `TicketForGuestToken` and the write lookup go through). (src: backend/internal/domain/ticket/guesttoken.go#Service.issueGuestToken) (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestLinkForToken) (src: backend/internal/domain/ticket/guesttoken.go#Service.TicketForGuestToken)
- Copy recipients' own links (1.3.0, migration 000079): an email-only copy recipient's link is made at send time by `IssueCCLink` with `GenerateToken`, and only the hash is stored (`CreateCCGuestToken`), in the same guest-token table with the copy row's id beside it. `GuestLinkForToken` hashes the presented value and returns the copy row's id when the token is a copy's. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink) (src: backend/internal/domain/ticket/store.go#Store.CreateCCGuestToken)
- Password-reset links: the token is made when the mail is sent, so the outbox row holds no token. Only the hash is stored. `Reset` hashes the presented link before it reads the row. (src: backend/internal/domain/passwordreset/service.go#Service.Send) (src: backend/internal/domain/passwordreset/service.go#Service.Reset)
- Signup links: the token is made when the verification mail is sent, and only its hash is stored. `Lookup` resolves the presented token through `find`. A token that parses as a UUID is a link mailed before 1.3.0: it is looked up as sent, in the old `token` column, and only on a row that has no hash (the query's comment says it is deleted after 2027-01-31 with that column). Any other token is lower-cased and looked up by the SHA-256 of that text. (src: backend/internal/domain/registration/service.go#Service.SendVerification) (src: backend/internal/domain/registration/service.go#Service.find) (src: backend/internal/domain/registration/service.go#Service.Lookup)
- MCP connection access and refresh tokens, authorisation codes, consent handles and bindings: `NewSecret`. The access and refresh tokens are made in `Service.Exchange` and again, rotated, in `Service.Refresh`; the authorisation code is made in `Service.Approve`; the handle and binding are made in `Service.Authorize`. The token is opaque and stored as its hash, because a stored hash makes revocation immediate. A self-contained JWT would stay valid after its owner lost authority. (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0)") (src: backend/internal/domain/connection/tokens.go#Service.Exchange) (src: backend/internal/domain/connection/tokens.go#Service.Refresh) (src: backend/internal/domain/connection/service.go#Service.Approve) (src: backend/internal/domain/connection/service.go#Service.Authorize)

An `Idempotency-Key` (1.3.0) is not a bearer secret and is outside this rule. The client chooses it (1 to 128 visible ASCII characters), it carries no authority, and the server stores it as sent in `idempotency_keys.key`, in the primary key `(user_id, scope, key)`, beside a SHA-256 of the request (`request_hash`). A row is kept at least 24 hours (`IdempotencyKeyTTL`) and the hourly housekeeping deletes older ones. A reader of the table learns which keys an account used, and cannot act on them: a repeat of a key by the same account only replays what the first request made. (src: backend/internal/domain/ticket/idempotency.go#ValidIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#NewRequestKey) (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:19) (test: backend/internal/domain/ticket/idempotency_test.go#TestNewRequestKey_HashCoversDoorTicketAndRequest)

The guest link is the whole credential. It is stored as a hash. (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")

## Consequences

- Reading the database does not yield a usable secret. A raw secret cannot be recovered from the row, so a lost secret is replaced, not shown again.
- The code returns the raw value once, at creation, and stores only the hash. A later read cannot return it.
- A reset row holds no token. A signup row holds no token, except one mailed before 1.3.0, which keeps its UUID in the `token` column for its 24 hours (migration 000073). An outbox row for a reset mail holds the requested address (as `user.ValidateEmail` returns it) and no token. An outbox row for a signup mail holds the pending registration's id (`pending_id`) and no token. Reading the outbox does not give a link. (src: backend/internal/domain/passwordreset/service.go#Service.Request) (src: backend/internal/domain/registration/service.go#Service.Register)
- The hash is an unsalted SHA-256. The code does not add a salt, so the protection rests on the 256 random bits of each secret. See the Do not "fix" section for what that rules out.

## Since then

The webhook signing secret is not in the list above, and it is not hashed. The server must send it, so it cannot be one-way. Since the secrets-at-rest change (#729), it is stored sealed under a key derived from `SESSION_SECRET` (AES-GCM, bound to its row through the location string `webhook_configs.secret/<id>`). A sealed value that does not open reads as unset, and the hook is paused until an administrator sets a new secret. The TOTP secret is sealed the same way, and it is not hashed either. The sealing rule is set out in [[adr-0031-secrets-sealed-under-session-secret]]. (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow)

## Alternatives rejected

1. Storing the token as sent. This was the old signup link. Rejected because reading the table completed anybody's signup. (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)")
2. Self-contained JWT connection tokens. Rejected because a JWT cannot die when its owner loses authority. (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0)") This is inferred from DESIGN's reason: DESIGN says why the token is opaque and that "A connection token is not a JWT", and does not record a JWT proposal.

## Code that enforces it

- `GenerateToken` and `HashToken`: the 32-byte token and its SHA-256. (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken)
- `NewSecret` and `HashSecret`: the prefixed connection secret and its hash. (src: backend/internal/domain/connection/rules.go#NewSecret) (src: backend/internal/domain/connection/rules.go#HashSecret)
- `Service.Reset` (password reset) and `Service.find` (registration): the hash-before-read path. (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (src: backend/internal/domain/registration/service.go#Service.find)
- `Service.GuestLinkForToken`: the guest and copy-link lookup by hash. (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestLinkForToken)
- Migration 000073 adds the signup token hash column and its unique index. (src: backend/internal/database/migrations/000073_pending_registration_token_hash.up.sql:5)
- The other stored hashes: `api_keys.hashed_token` (migration 000001), `guest_access_tokens.token_hash` (000022) and `password_reset_tokens.token_hash` (000049).
- `Service.find` and `GetPendingRegistrationByToken` (src: backend/queries/pending_registrations.sql:28): the legacy UUID lookup, which only matches a row with no hash.

## Tests that pin it

- (test: backend/internal/domain/connection/rules_test.go#TestNewSecret): 32 bytes of unpadded base64url after the prefix, a 64-character hex hash, and a hash that covers the prefix.
- (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_IsStoredHashedNotRaw): the raw guest token is not a key in the store.
- (test: backend/internal/database/migration_000073_pending_registration_token_hash_test.go#TestMigration073_TokenHash): the migration adds `token_hash` and its unique index, leaves a link already mailed with its UUID and no hash, and lets a new row be written with no token.
- (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ValidKey_SetsActor): a key is found by its hash and sets the actor.
- (test: backend/internal/database/passwordresetstore_test.go#TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent): a link for an account that cannot take it is spent. The test makes its token with `auth.GenerateToken`.

No test in this list checks that an API key row holds only the hash. That is stated from `GenerateToken` and `HashToken`.

> [!question] No test was found that asserts an `api_keys` row holds only a hash, or that an issued key begins `GHD_`. Seven test files in `backend/internal/server` build a `GHD_` key by hand, at eight sites (`raw = "GHD_" + raw`, two of them in `handler_scope_enforcement_test.go`). None reads the prefix off a key that an issue route returned.

## Do not "fix"

- Do not store a raw token, even for convenience of re-display. That is the signup-link bug DESIGN records.
- Do not swap the SHA-256 for bcrypt on lookup. DESIGN says a lookup reads one indexed row with no bcrypt. (spec: DESIGN.md, section "Forgot password (#451)")
- Do not add a short or human-typed secret under this rule. An unsalted fast hash is only safe for 256 random bits, and a guessable value stored this way could be recovered from a copy of the table.
- Do not switch the connection secret to a JWT. Revocation depends on the stored hash.

## What would reverse it

A decision that a bearer secret may be recoverable, for example to show a key again in the admin screen. That would be a new ADR that reopens the signup and reset cases in DESIGN.

## Sources

- (spec: DESIGN.md, section "Forgot password (#451)")
- (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)")
- (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0)")
- (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
- (src: backend/internal/domain/auth/apikey.go#GenerateToken)
- (src: backend/internal/domain/connection/rules.go#NewSecret)
- (test: backend/internal/domain/connection/rules_test.go#TestNewSecret)
- Introducing commits bd4dc33b (2026-04-10, API keys), 74098736 (2026-10-16, reset link), b1c5194c (2026-11-28, signup link), cited for the dates only.

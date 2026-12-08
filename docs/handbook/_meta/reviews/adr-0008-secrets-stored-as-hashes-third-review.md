---
title: "Review: adr-0008-secrets-stored-as-hashes (third pass)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0008-secrets-stored-as-hashes (third pass)

Third-pass accuracy review of [[adr-0008-secrets-stored-as-hashes]] at the pinned sha, after the note failed [[adr-0008-secrets-stored-as-hashes-review]] and [[adr-0008-secrets-stored-as-hashes-recheck-review]] and was rewritten. Reviewer: Fable. Zero-tolerance note (security, credentials). The two changed passages (the count in the question callout and the outbox bullet) were recounted and traced, and a further sample was drawn from the rest.

## Verdict

**PASS.** 27 claims checked: 0 wrong, 0 imprecise, 0 unverifiable. All three recheck fixes are made and each is true.

## Recheck findings

| Recheck item | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|
| Claim 20 (wrong): "Two server tests build a `GHD_` key by hand" | Yes | Yes | Now "Seven test files ... at eight sites ... two of them in `handler_scope_enforcement_test.go`". Recounted below: seven files, eight sites |
| Claim 14 (imprecise): "An outbox row for a mail holds the address and not the link" | Yes | Yes | The bullet now separates the reset mail (the address) from the signup mail (`pending_id`). See claims 3 to 6 |
| Claim 22 (imprecise): "the accepted-risk note on database copies" | Yes | Yes | The reference is removed; the sentence now ends at the signup and reset cases in DESIGN |

## Claims

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Seven test files in `backend/internal/server` build a `GHD_` key by hand, at eight sites, two in `handler_scope_enforcement_test.go` (question callout) | TRUE | Search for `"GHD_"` in test files: `apikey_expiry_test.go`, `handler_admin_audit_adminonly_test.go`, `handler_apikey_lifetime_test.go`, `handler_scope_enforcement_test.go` (lines 50 and 381), `handler_webhook_key_pause_test.go`, `mcp_envelope_test.go`, `protect_mcp_switch_test.go`. Each is `raw = "GHD_" + raw` |
| 2 | None reads the prefix off a key an issue route returned (question callout) | TRUE | Every other `GHD_` in a test file is a fixed string (`ApiKey GHD_anything`, `GHD_AT_abc`, `GHD_PC_...`) or an environment variable name. No test asserts a prefix on an issued key |
| 3 | An outbox row for a reset mail holds the requested address, as `user.ValidateEmail` returns it, and no token (Consequences) | TRUE | `passwordreset.Service.Request`: `addr, err := user.ValidateEmail(email)`, then `Dispatch(... Recipient: addr ...)`. The token is made later, in `Send` |
| 4 | An outbox row for a signup mail holds the pending registration's id (`pending_id`) and no token (Consequences) | TRUE | `registration.Service.Register`: `Payload: map[string]any{"pending_id": stored.ID.String()}` |
| 5 | The reset token is made when the mail is sent; only the hash is stored (Decision) | TRUE | `Service.Send`: `raw, hashed, err := auth.GenerateToken()`, `s.store.Issue(ctx, u.ID, hashed, TokenTTL)` |
| 6 | The signup token is made when the verification mail is sent; only its hash is stored (Decision) | TRUE | `SendVerification`: `auth.GenerateToken()`, `s.store.SetTokenHash(ctx, pr.ID, hashed)` |
| 7 | `find`: a token that parses as a UUID is looked up as sent; any other is lower-cased and looked up by its SHA-256 (Decision) | TRUE | `registration.Service.find` |
| 8 | The legacy lookup matches only a row with no hash; the query's comment gives 2027-01-31 (Decision; Code that enforces it) | TRUE | `backend/queries/pending_registrations.sql` line 28, `GetPendingRegistrationByToken`: `AND token_hash IS NULL`; "DELETE AFTER 2027-01-31 with the token column" |
| 9 | `GenerateToken` makes 32 random bytes, hex-encodes them, and hashes the hex text (Decision) | TRUE | `apikey.go`: `make([]byte, 32)`, `hex.EncodeToString`, `HashToken(raw)` |
| 10 | `NewSecret(prefix)`: 32 random bytes, unpadded base64url, the hash covers the prefix (Decision) | TRUE | `rules.go` `NewSecret`, `HashSecret`; `TestNewSecret` |
| 11 | The raw API key is `GHD_` plus 64 hex characters; `issueAPIKey` discards the returned hash, prefixes, and stores `HashToken` of the prefixed string (Decision) | TRUE | `handler_admin_credentials.go` lines 314, 319, 323 |
| 12 | 68 characters (Decision) | TRUE | 4 + 64 |
| 13 | On every request the bearer value, prefix included, is hashed (Decision) | TRUE | `APIKeyAuth`: `auth.HashToken(raw[len(apiKeyScheme):])` |
| 14 | OAuth client secret: `GenerateToken` at creation, hash stored (Decision) | TRUE | `handleCreateOAuthClient`: `raw, hashed, err := auth.GenerateToken()`, `HashedSecret: hashed` |
| 15 | Guest links: `GenerateToken` at issue, `HashToken` on lookup (Decision) | TRUE | `guesttoken.go` lines 68 and 179 |
| 16 | Access and refresh tokens are made in `Exchange` and again in `Refresh`; the code in `Approve`; handle and binding in `Authorize` (Decision) | TRUE | `NewSecret` call sites: `tokens.go` lines 81, 85, 182, 186; `service.go` lines 483, 301, 305 |
| 17 | The session id is the primary key of its `sessions` row, not a hash (Decision, exceptions) | TRUE | Migration "000020": `id TEXT PRIMARY KEY` |
| 18 | `api_keys.hashed_token` (000001), `guest_access_tokens.token_hash` (000022), `password_reset_tokens.token_hash` (000049) | TRUE | Each column is in the named migration, `NOT NULL UNIQUE` |
| 19 | Migration 000073 adds the signup hash column and its unique index, at line 5 | TRUE | Line 5: `ALTER TABLE pending_registrations ADD COLUMN token_hash TEXT;`; the unique index follows on lines 6 and 7 |
| 20 | `TestNewSecret`: 32 bytes of unpadded base64url after the prefix, a 64-character hex hash, a hash that covers the prefix | TRUE | 43 characters with no `+`, `/` or `=`; `len(hash) == 64`; `hash == HashSecret(raw)` |
| 21 | `TestGuestToken_IsStoredHashedNotRaw`: the raw token is not a key in the store | TRUE | `require.NotContains(t, h.store.guestTokens, token)`; the stored key is 64 characters |
| 22 | `TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent` makes its token with `auth.GenerateToken` | TRUE | Line 308 of `passwordresetstore_test.go` |
| 23 | DESIGN: the outbox row for a reset holds the address that was typed and no token; only the SHA-256 is stored | TRUE | DESIGN line 3087, "Forgot password (#451)" |
| 24 | DESIGN: "A connection token is not a JWT" (Alternatives) | TRUE | DESIGN line 7231 |
| 25 | Dates: bd4dc33b 2026-04-10, 74098736 2026-10-16, b1c5194c 2026-11-28, 5938fb05 2026-11-27 | TRUE | `git log -1` for each; b1c5194c's subject includes "hashed signup links" |
| 26 | "No test in this list checks that an API key row holds only the hash" | TRUE | `TestAPIKeyAuth_ValidKey_SetsActor` is a middleware test over a lookup function; none of the five reads an `api_keys` row |
| 27 | What would reverse it: a recoverable secret would reopen the signup and reset cases in DESIGN | TRUE | Both cases are in the two DESIGN sections the note cites |

## Number recounts

- Seven files, eight sites, two in one file: correct.
- 256 bits: 32 bytes in both helpers.
- 64 hex characters, 68 with the prefix: correct.
- Two exceptions (session id, client-credentials JWT): two.
- Four migrations in the frontmatter ("000001", "000022", "000049", "000073"): each exists and holds the named column.
- Five tests under "Tests that pin it": all five exist.

## Gaps a rebuilder would have to guess

- `handleCreateOAuthClient` also makes the client id with `GenerateToken` (the raw half only). The id is public, so the rule is not affected; the note does not say where the id comes from.
- The five tests do not cover the OAuth client secret or the consent handle and binding. The note's own question covers the API key row.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Open questions in the note

One, on the missing test for an `api_keys` row and for the `GHD_` prefix of an issued key. It is real, and its count is now right.

## Not checked

- No Go test was run; test bodies were read.
- `TestMigration073_TokenHash` and `TestAPIKeyAuth_ValidKey_SetsActor` were confirmed to exist and were not reopened; the recheck read them and their lines did not change.
- That the client-credentials access token is stored nowhere (the recheck traced `auth.IssueAccessToken`).
- The frontend was not searched for a test of the `GHD_` prefix.

---
title: "Review: adr-0008-secrets-stored-as-hashes (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0008-secrets-stored-as-hashes (recheck)

Second-pass accuracy review of [[adr-0008-secrets-stored-as-hashes]] at the pinned sha, after the note failed [[adr-0008-secrets-stored-as-hashes-review]]. Reviewer: Fable. Zero-tolerance note. Every first-round finding was re-verified in code, all five cited test bodies were opened again, every number was recounted, and a new sample of 22 claims was drawn, mostly from changed text. No Go test was run.

## Verdict

**FAIL**, on the letter of the zero-tolerance rule. All 7 first-round findings (3 wrong, 4 imprecise) and the missing question are fixed, and each fix is true in code. New sample: 22 claims checked, 1 wrong, 2 imprecise, 0 unverifiable.

The one wrong claim is a count inside the new question callout: "Two server tests build a `GHD_` key by hand". Seven server test files do, at eight sites. The sentence was copied from the first-round record, which had the same wrong number. It does not change what a rebuilder would build, and the fix is one word. Everything about the secrets themselves (formats, prefixes, what is hashed, where each is made, the legacy signup path) is now correct. The coordinator may judge that a one-word fix does not merit a rewrite; the rule as written gives FAIL.

## First-round findings

| # | First-round finding | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|---|
| 6 (WRONG) | API key described as the bare 64 hex characters | Yes | Yes | `issueAPIKey` in `backend/internal/server/handler_admin_credentials.go`: `raw, _, err := auth.GenerateToken()`, `raw = "GHD_" + raw`, `HashedToken: auth.HashToken(raw)`. 4 + 64 = 68 characters. `APIKeyAuth` hashes everything after the scheme, prefix included. Both key routes (`handler_admin_credentials.go` line 143 and `handler_me_apikeys.go` line 118) go through `issueAPIKey` |
| 13 (WRONG) | "The signup and reset rows hold no token" | Yes | Yes | The bullet now carries the pre-1.3.0 exception. Migration "000073" comment: "Rows already mailed keep their UUID for their 24 hours" |
| 21 (WRONG) | `TestMigration073_TokenHash` said to move the value to a hash | Yes | Yes | New text matches the body: the legacy row keeps its UUID and has a nil hash; a row is inserted with no token; a second identical `token_hash` is refused |
| 12 (IMPRECISE) | `Lookup` "hashes the presented token" | Yes | Yes | `Lookup` calls `find`; `find` tries `uuid.Parse` first and calls `GetByToken`, else `GetByTokenHash(auth.HashToken(strings.ToLower(token)))`. `GetPendingRegistrationByToken` is at `pending_registrations.sql` line 28 with `AND token_hash IS NULL` and the comment "DELETE AFTER 2027-01-31 with the token column" |
| 14 (IMPRECISE) | Connection secrets cited to `Exchange` and `Authorize` only | Yes | Yes | `NewSecret` call sites: `service.go` lines 301 and 305 (inside `Authorize`, lines 247 to 345), line 483 (inside `Approve`, from line 478); `tokens.go` lines 81 and 85 (inside `Exchange`, from line 35), lines 182 and 186 (inside `Refresh`, from line 125) |
| 16 (IMPRECISE) | JWT alternative not marked as inferred | Yes | Yes | Marked; DESIGN.md does contain "A connection token is not a JWT" |
| 25 (IMPRECISE) | Title and Decision claimed every bearer secret | Yes | Yes | Title now says "with two exceptions"; the Decision names the session id (primary key of `sessions`, not a hash: `id TEXT PRIMARY KEY` in migration "000020", `Store.Save` stores `session.ID`) and the client-credentials JWT (`auth.IssueAccessToken` signs and returns; nothing stores it) |
| Missing question | No callout on the untested API key claims | Yes | Partly | The callout exists. Its substance is true; its count is wrong (new claim 20) |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `GenerateToken` is used as it is for OAuth client secrets, guest links, reset links and signup links, and with a prefix for API keys (Decision) | TRUE | All non-test callers: `handler_admin_credentials.go` lines 314 (API key), 532 and 537 (client secret and client id), 575 (secret rotation); `registration/service.go` 187; `passwordreset/service.go` 107; `ticket/guesttoken.go` 68 | none |
| 2 | `NewSecret`: 32 random bytes, unpadded base64url, prefixed; the hash covers the prefix (Decision) | TRUE | `rules.go` lines 423 to 430; `HashSecret` is SHA-256 hex of the whole string | none |
| 3 | Access and refresh prefixes are `ghd_at_` and `ghd_rt_` (Decision) | TRUE | `rules.go` lines 52 and 53 | none |
| 4 | "So the stored value is the SHA-256 of the 68-character key, prefix included" (Per secret) | TRUE | Recount: `GHD_` is 4 characters, hex of 32 bytes is 64 | none |
| 5 | OAuth client secrets: `GenerateToken` at creation, hash stored in the client row (Per secret) | TRUE | `handleCreateOAuthClient`: `HashedSecret: hashed`, raw returned once as `client_secret` | none |
| 6 | Guest links: `GenerateToken` at issue, `HashToken` on lookup, cited to `TicketForGuestToken` (Per secret) | TRUE | `guesttoken.go` line 68 and line 179 | none |
| 7 | Reset links: the token is made when the mail is sent, so the outbox row holds no token (Per secret) | TRUE | `passwordreset.Service.Send` makes the token after the event is read; the queued event carries `Recipient` only | none |
| 8 | `Reset` hashes the presented link before it reads the row (Per secret) | TRUE | `Reset`: `auth.HashToken(token)` then `store.IsLive(tokenHash)` | none |
| 9 | Signup links: the token is made when the verification mail is sent, and only its hash is stored (Per secret) | TRUE | `SendVerification`: `GenerateToken`, `SetTokenHash(pr.ID, hashed)`, raw passed to the mailer only | none |
| 10 | A UUID token is looked up as sent, in the old column, only on a row with no hash; any other token is lower-cased and looked up by SHA-256 (Per secret) | TRUE | `find`; `GetPendingRegistrationByToken` | none |
| 11 | The handle and binding are made in `Authorize`, the code in `Approve`, tokens in `Exchange` and rotated in `Refresh` (Per secret) | TRUE | See first-round row 14 | none |
| 12 | DESIGN: opaque and stored because a stored hash makes revocation immediate (Per secret) | TRUE | DESIGN.md, MCP connections, "Why opaque and stored. A connection must die the moment its owner loses ..." | none |
| 13 | A signup row mailed before 1.3.0 keeps its UUID in `token` for its 24 hours (Consequences) | TRUE | Migration "000073" comment | none |
| 14 | "An outbox row for a mail holds the address and not the link" (Consequences) | IMPRECISE | True for the reset mail (the event's `Recipient` is the typed address). The signup event carries no address: `registration.Service.Register` dispatches `Payload: {"pending_id": ...}` and `SendVerification` reads the address from the row. "Not the link" holds for both | See required fix 2 |
| 15 | Migration 000073 adds the hash column and its unique index, cited to line 5 (Code) | TRUE | Line 5 `ADD COLUMN token_hash TEXT`; lines 6 to 7 the partial unique index | none |
| 16 | `api_keys.hashed_token` (000001), `guest_access_tokens.token_hash` (000022), `password_reset_tokens.token_hash` (000049) (Code) | TRUE | `000001_init.up.sql` line 265; `000022_guest_access_tokens.up.sql` line 22; `000049_password_reset_tokens.up.sql` line 20; table names match | none |
| 17 | `TestNewSecret`: 32 bytes of unpadded base64url after the prefix, 64-character hex hash, hash covers the prefix (Tests) | TRUE | Body: 43 characters with none of `+/=`, `len(hash) == 64`, `hash == HashSecret(raw)`, for both prefixes and the empty one | none |
| 18 | `TestGuestToken_IsStoredHashedNotRaw`, `TestAPIKeyAuth_ValidKey_SetsActor`, `TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent` (Tests) | TRUE | First: raw token is not a key, the one key is 64 characters. Second: the lookup matches only `HashToken(rawToken)` and the actor is set. Third: four account states, `ErrTokenInvalid`, no link left; the token comes from `auth.GenerateToken` | none |
| 19 | Commits and dates: bd4dc33b 2026-04-10, 74098736 2026-10-16, b1c5194c 2026-11-28, 5938fb05 2026-11-27 (header) | TRUE | `git show -s` on each | none |
| 20 | "Two server tests build a `GHD_` key by hand; none reads the prefix off an issued key" (question callout) | WRONG | The count is wrong. Server test files with `raw = "GHD_" + raw`: `handler_apikey_lifetime_test.go`, `apikey_expiry_test.go`, `handler_webhook_key_pause_test.go`, `protect_mcp_switch_test.go`, `handler_scope_enforcement_test.go` (two sites), `handler_admin_audit_adminonly_test.go`, `mcp_envelope_test.go`. Seven files, eight sites. The second half is true: no test asserts a `GHD_` prefix on a key returned by the issue route | See required fix 1 |
| 21 | DESIGN says a lookup reads one indexed row with no bcrypt, cited to "Forgot password (#451)" (Do not fix) | TRUE | DESIGN.md: "by one indexed read and before the password is hashed"; MCP connections: "every attempt is one indexed lookup with no bcrypt" | none |
| 22 | Reversal "reopens ... the accepted-risk note on database copies" (What would reverse it) | IMPRECISE | [[accepted-risks]] has no entry about database copies. The nearest row is AR-03 (the generated JWT signing key stored unencrypted beside session rows). The sentence points at something the vault does not hold under that name | See required fix 3 |

## Number recounts

- 256 bits: 32 bytes in both `GenerateToken` and `NewSecret`. Correct.
- 64-character hex token; 68-character API key; 43 base64url characters for 32 bytes (the test's figure; the note says "32 bytes"). Correct.
- Two exceptions: session id and client-credentials JWT. Both verified. No third issued bearer credential outside the rule was found among the secrets the note lists.
- Five tests listed; five bodies read. Correct.
- "Two server tests": wrong, seven files (claim 20).
- 24 hours for a legacy signup row: migration comment. Correct. 2027-01-31: two comments. Correct.

## Gaps a rebuilder would have to guess

- The Context's list of secrets omits OAuth client secrets, which the Decision then covers. The secret is also replaced by `handleRotateOAuthClientSecret`, which the note does not name.
- The frontmatter migrations stop at "000073". The connection secrets' tables come from migration "000076", and the OAuth client secret column has no migration named.
- Codes, handles and bindings use `NewSecret("")`, with no prefix. The note gives prefixes for the two token kinds only and does not say the other three have none.
- Each new signup or reset send replaces the earlier link (comments in `SendVerification` and `Send`). Not in the note.

## Diagram check

No diagram.

## Required fixes

1. Question callout. Old: `Two server tests build a `GHD_` key by hand; none reads the prefix off an issued key.` New: `Seven server test files build a `GHD_` key by hand; none reads the prefix off an issued key.`
2. Consequences, third bullet. Old: `An outbox row for a mail holds the address and not the link, so reading the outbox does not give a link.` New: `An outbox row for a reset mail holds the typed address and no token; an outbox row for a signup mail holds the pending registration's id and no token. Reading the outbox does not give a link.`
3. What would reverse it. Old: `and the accepted-risk note on database copies`. New: `and AR-03 in the accepted-risks note, which rests on what a reader of the database can already do`. Or drop the clause.

## Not checked

- That each lookup is one indexed read in the stores behind `GetByTokenHash`, `TicketByGuestToken` and `IsLive`.
- Whether any test asserts that an `api_keys` row holds only a hash; a search for assertions on `hashed_token` found only tests that the column is absent from JSON responses.
- No Go test was executed in this pass.

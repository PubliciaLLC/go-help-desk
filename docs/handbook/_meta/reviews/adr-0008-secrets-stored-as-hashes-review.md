---
title: "Review: adr-0008-secrets-stored-as-hashes"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0008-secrets-stored-as-hashes

Accuracy review of [[adr-0008-secrets-stored-as-hashes]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (security, credentials): every per-secret statement, enforcing symbol and test was opened.

## Verdict

**FAIL.** 26 claims checked: 3 wrong, 4 imprecise, 0 unverifiable. The helpers are described correctly. The note is wrong about the form of an API key, wrong that signup rows hold no raw token, and wrong about what one of its pinning tests asserts. A rebuilder following it would issue API keys in a different format and would drop the legacy signup path that the code and DESIGN.md keep until 2027-01-31. This note goes back to its writer.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | API keys are hashed from the initial commit bd4dc33b, 2026-04-10 (header) | TRUE | `git grep HashToken bd4dc33b -- backend/internal/domain/auth/apikey.go`; `000001_init.up.sql` line 265 `hashed_token TEXT NOT NULL UNIQUE` | none |
| 2 | Reset link 74098736 (2026-10-16), signup link b1c5194c (2026-11-28), connection secrets 5938fb05 (2026-11-27) (header) | TRUE | `git log -1` on each | none |
| 3 | DESIGN: a copy of the database holds nothing that can be turned into a reset (Context) | TRUE | DESIGN.md "Forgot password (#451)", "The link" bullet | none |
| 4 | DESIGN: the old signup link was a UUID stored as sent; now 32 random bytes, hash kept (Context) | TRUE | DESIGN.md "First-run setup and signup links (C-16, C-17)" | none |
| 5 | `GenerateToken`: 32 random bytes, hex; `HashToken`: SHA-256 hex of the text (Decision) | TRUE | `backend/internal/domain/auth/apikey.go` lines 52 to 66 | none |
| 6 | For API keys "the raw token is the 64-character hex string. The stored value is the SHA-256 of that hex text"; "API keys: `GenerateToken` at creation" (Decision) | WRONG | `issueAPIKey` in `backend/internal/server/handler_admin_credentials.go` lines 314 to 322 discards the hash `GenerateToken` returns, sets `raw = "GHD_" + raw`, and stores `auth.HashToken(raw)`. An API key is `GHD_` plus 64 hex characters (68 characters), and the stored value is the SHA-256 of the whole string, prefix included | See required fix 1 |
| 7 | `NewSecret(prefix)`: 32 bytes, unpadded base64url, prefix hashed too; `ghd_at_`, `ghd_rt_` (Decision) | TRUE | `backend/internal/domain/connection/rules.go` lines 52 to 53 and 423 to 437 | none |
| 8 | `APIKeyAuth` hashes the bearer value and looks up the row (Per secret) | TRUE | `backend/internal/middleware/auth.go`, `APIKeyAuth`: `auth.HashToken(raw[len(apiKeyScheme):])` | none |
| 9 | OAuth client secrets: `GenerateToken`, hash stored in the client row (Per secret) | TRUE | `handleCreateOAuthClient`: `HashedSecret: hashed`. Also `handleRotateOAuthClientSecret`. The `client_id` is the first 16 hex characters of a second token and is not a secret | none |
| 10 | Guest links: `GenerateToken` at issue, `HashToken` on lookup (Per secret) | TRUE | `guesttoken.go` line 68 (`issueGuestToken`) and `TicketForGuestToken` | none |
| 11 | Reset links: made when the mail is sent; only the hash stored; `Reset` hashes before reading (Per secret) | TRUE | `passwordreset/service.go` lines 107 to 116 (`Send`) and 133 to 134 (`Reset`, `IsLive(tokenHash)`) | none |
| 12 | Signup links: "Lookup hashes the presented token, after lower-casing it" (Per secret) | IMPRECISE | `Lookup` calls `find`. `find` first tries `uuid.Parse(token)`; a token that parses is looked up as sent, in the old `token` column, through `GetByToken` ("DELETE AFTER 2027-01-31 with the token column"). Only a token that is not a UUID is lower-cased and hashed | See required fix 2 |
| 13 | "The signup and reset rows hold no token" and "the database keeps only its SHA-256" (Consequences; Decision) | WRONG | A signup row mailed before 1.3.0 keeps its raw UUID in `pending_registrations.token` and can still be redeemed: migration `000073` comment lines 3 to 4 ("Rows already mailed keep their UUID for their 24 hours"), `registration.Service.find`, and DESIGN.md C-17 ("a UUID is looked up in the old column, only on a row with no hash ... after 2027-01-31"). The column still exists | See required fix 2 |
| 14 | Connection tokens, codes, handles and bindings use `NewSecret`, cited to `Service.Exchange` and `Service.Authorize` (Per secret) | IMPRECISE | Handle and binding: `Service.Authorize` (`connection/service.go` lines 301 and 305). The authorisation code is made in `Service.Approve` (line 483), not `Authorize`. Tokens are made in `Service.Exchange` (`tokens.go` lines 81 and 85) and again in `Service.Refresh` (lines 182 and 186) | Add `Service.Approve` and `Service.Refresh` |
| 15 | DESIGN: opaque and stored because a stored hash makes revocation immediate (Per secret) | TRUE | DESIGN.md, "Why opaque and stored" under MCP connections | none |
| 16 | Alternative 2: "Self-contained JWT connection tokens. Rejected because a JWT cannot die when its owner loses authority", cited to DESIGN | IMPRECISE | DESIGN says why the token is opaque and that "A connection token is not a JWT". It does not record a JWT proposal that was rejected. The alternative is inferred | Mark it as inferred from DESIGN's reason |
| 17 | The guest link is the whole credential, stored as a hash (Decision) | TRUE | DESIGN.md "Guest Submission (Optional, Off by Default)", line 3926 | none |
| 18 | Migration 000073 adds the signup token hash column and its unique index, cited to line 5 (Code) | TRUE | Line 5 adds `token_hash TEXT`; lines 6 to 7 add the partial unique index; lines 8 to 9 make `token` nullable with no default | none |
| 19 | `TestNewSecret` (Tests) | TRUE | 43 characters after the prefix, no `+`, `/` or `=`; 64 hex hash; `hash == HashSecret(raw)`; two secrets differ | none |
| 20 | `TestGuestToken_IsStoredHashedNotRaw` (Tests) | TRUE | The raw token is not a key of the fake store; the one key is 64 characters | none |
| 21 | `TestMigration073_TokenHash`: "the signup token migration moves the stored value to a hash" (Tests) | WRONG | The test asserts the opposite for an existing row: after the migration the legacy row "keeps its token" (`tok` equals the seeded UUID) and "has no hash" (`hash` is nil). It then checks that a new row has no token and that `token_hash` is unique. Nothing is moved | See required fix 3 |
| 22 | `TestAPIKeyAuth_ValidKey_SetsActor`: a key is found by its hash (Tests) | TRUE | The fake lookup matches on `auth.HashToken(rawToken)` | none |
| 23 | `TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent` makes its token with `auth.GenerateToken` (Tests) | TRUE | `passwordresetstore_test.go` line 308 | none |
| 24 | The hash is unsalted SHA-256 (Consequences) | TRUE | `HashToken`, `HashSecret` | none |
| 25 | Title and Decision: "Every bearer secret the server issues is random and stored only as its SHA-256" | IMPRECISE | Two bearer credentials the server issues are outside the rule and the note does not say so. The session id is 32 random bytes and is the primary key of `sessions` as issued (`sessionstore.go`, `newSessionID` and `UpsertSession`); the cookie carries it signed. The OAuth client-credentials access token is a signed JWT and is not stored at all (`auth.IssueAccessToken`). ADR-0006 mentions the JWT; this note should name both as outside its rule | See required fix 4 |
| 26 | "No bcrypt runs on a lookup", cited to DESIGN "Forgot password (#451)" (Decision; Do not fix) | TRUE | DESIGN: "by one indexed read and before the password is hashed, so a made-up link costs no bcrypt"; and under MCP connections "every attempt is one indexed lookup with no bcrypt" | none |

## Alternatives, reversal, date and decider

- Alternative 1 (token stored as sent) is in DESIGN. Correct.
- Alternative 2 is inferred and not marked (claim 16).
- "What would reverse it" is accurate.
- The date line names four commits with their subjects, and the decider is "not recorded". Sourced.

## Gaps a rebuilder would have to guess

- The API key prefix `GHD_` (claim 6). This is the format every integration holds.
- The transitional signup lookup and its removal date (claims 12 and 13).
- A signup hash is cleared by a repeat signup, and each send replaces the link (DESIGN C-17). Not in the note.
- The guest-token issue deletes the ticket's earlier tokens unless the ticket is Closed (`issueGuestToken`). Not needed for the rule, needed to rebuild the issue path.
- The frontmatter lists migrations "000001", "000022", "000049" and "000073" and the body cites only "000073". The others should be named where their column is described (`api_keys.hashed_token`, `guest_access_tokens.token_hash`, `password_reset_tokens.token_hash`).
- The note says itself that no listed test checks that an API key row holds only the hash. Correct, and worth a question callout.

## Diagram check

No diagram.

## Required fixes

1. Decision, first bullet and "Per secret", API keys. Old: `It is used for API keys, OAuth client secrets, guest links, reset links and signup links.` New: `It is used as it is for OAuth client secrets, guest links, reset links and signup links. An API key is "GHD_" followed by the 64 hex characters: issueAPIKey adds the prefix, discards the hash GenerateToken returned, and stores HashToken of the prefixed string.` Cite `backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey`.
2. "Per secret", signup links, and Consequences, third bullet. Old: `Lookup hashes the presented token, after lower-casing it.` and `The signup and reset rows hold no token.` New: `Lookup resolves the token through find. A link mailed before 1.3.0 is a UUID: it is looked up as sent in the old token column, only on a row with no hash, until that path is deleted (after 2027-01-31). Any other token is lower-cased and looked up by its SHA-256.` and `A reset row holds no token. A signup row holds no token unless it was mailed before 1.3.0; such a row keeps its UUID for its 24 hours.` Cite `backend/internal/domain/registration/service.go#Service.find` and the DESIGN C-17 section.
3. Tests. Old: `the signup token migration moves the stored value to a hash.` New: `the migration adds token_hash and its unique index, leaves a link already mailed with its UUID and no hash, and lets a new row be written with no token.`
4. Decision, first paragraph. Add: `Two bearer credentials are outside this rule: the browser session id, which is the key of its sessions row (ADR-0006), and the OAuth client-credentials access token, which is a signed JWT and is not stored (ADR-0012).`
5. "Per secret", connections. Add citations to `Service.Approve` (the code) and `Service.Refresh` (rotated tokens).
6. Alternatives rejected, item 2. Add: `inferred from DESIGN's reason; DESIGN does not record a JWT proposal`.

## Open questions in the note

None written. One should be: no test was found that asserts an `api_keys` row holds only a hash, or that an issued key begins `GHD_` (two server tests build a `GHD_` key by hand; none reads the prefix off an issued one).

## Not checked

- The stores behind `GetByTokenHash`, `TicketByGuestToken` and `IsLive` (that each is one indexed read).
- Whether any other secret (webhook signing secret, TOTP secret) is in scope. Neither is a bearer secret, and the note does not claim them.

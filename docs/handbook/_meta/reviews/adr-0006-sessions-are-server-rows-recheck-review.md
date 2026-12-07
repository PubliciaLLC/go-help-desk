---
title: "Review: adr-0006-sessions-are-server-rows (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0006-sessions-are-server-rows (recheck)

Second-pass accuracy review of [[adr-0006-sessions-are-server-rows]] at the pinned sha, after the note failed [[adr-0006-sessions-are-server-rows-review]]. Reviewer: Fable. Zero-tolerance note. Every first-round finding was re-verified in code, every cited test body was opened again, and a new sample of 20 claims was drawn, mostly from text that changed. No Go test was run; test bodies were read.

## Verdict

**PASS WITH FIXES.** All 6 first-round findings (1 wrong, 2 imprecise, 1 unverifiable, 2 additions asked for) are fixed and each fix is true in code. New sample: 20 claims checked, 0 wrong, 2 imprecise, 0 unverifiable. Both imprecise items are about what a citation or a section name supports, not about behaviour. 2 of 20 is above the 3% line for a clean PASS.

## First-round findings

| # | First-round finding | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|---|
| 14 (WRONG) | "DESIGN accepts this" for the per-request read, cited to DESIGN | Yes | Yes | The bullet now quotes the `GetSession` comment and cites `backend/queries/sessions.sql` line 1. The quoted words are in the comment at lines 10 to 11 ("This costs no extra round trip, since the session lookup already queries the database on every authenticated request"); the quote spans a line break and drops nothing |
| 3 (IMPRECISE) | Migration fact cited to `sessions.sql:52` | Yes | Yes | Now cites `000020_sessions.up.sql` line 1, the head of the file that holds `CREATE TABLE sessions` |
| 7 (IMPRECISE) | Row read attributed to `Store.Get` | Yes | Yes | The note now gives the load to `Store.New` and says `Store.Get` only returns gorilla's per-request cache. `Store.Get` is the single line `sessions.GetRegistry(r).Get(s, name)`; `Store.New` does the cookie decode, `GetSession`, the gob decode, the role overwrite and the epoch copy |
| 11 (UNVERIFIABLE) | "There is no idle timeout" uncited | Yes | Yes | Now attributed to the comment in `main` and cited to `backend/cmd/server/main.go`, symbol `main`. The comment reads "There is no idle timeout: refreshing it would mean re-saving on every request." |
| 6 (addition) | Epoch condition missing from the Decision | Yes | Yes | The Decision now names `account_epoch` equal to `session_epoch`; `sessions.sql` lines 49 to 50 |
| Alt 1 (addition) | "JWT session" not marked as the note's own reading | Yes | Yes | The alternative now says DESIGN does not name a JWT session. DESIGN's sentence is "Sessions are server-side rows, not self-contained cookies" |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The session read loads only when: not expired, and (no owner, or owner not disabled, not deleted, not a service account, epoch equal) (Decision, paragraph 2) | TRUE | `sessions.sql` lines 45 to 50, all five conditions, `LEFT JOIN` with `s.user_id IS NULL` passing | none |
| 2 | The match on `ApiKey ` and `Bearer ` is exact, case-sensitive and includes the trailing space (Decision, paragraph 3) | TRUE | `backend/internal/middleware/auth.go`: `bearerScheme = "Bearer "`, `strings.HasPrefix` on both constants in `hasExplicitCredential`. `TestSessionAuth_KeyHeaderWins` keeps the session for `apikey whatever` and a bare `ApiKey` | none |
| 3 | Any other scheme leaves the session in place (Decision, paragraph 3) | TRUE | Same test: `Basic`, `Guest`, `Negotiate` all see the session | none |
| 4 | The id is 32 random bytes, unpadded base64url (Decision, paragraph 4) | TRUE | `sessionIDBytes = 32`; `newSessionID` uses `base64.RawURLEncoding` | none |
| 5 | The cookie carries the id encoded by `securecookie` with the configured hash and block keys (Decision, paragraph 4) | TRUE | `sessionstore.New`: `securecookie.CodecsFromPairs(hashKey, blockKey)`; `Store.Save`: `securecookie.EncodeMulti(name, session.ID, codecs...)`; `main` derives both keys with `auth.DeriveSessionKeys` | none |
| 6 | The cookie is `HttpOnly`, `SameSite=Lax`, and `Secure` when `auth.SecureCookies(BaseURL)` says so; a corrupt payload loads as a new, empty session. All four facts carry one citation, to `newSessionID` (Decision, paragraph 4) | IMPRECISE | The facts are true: `cmd/server/main.go` lines 445 to 451 set the three attributes; `Store.New` resets `session.Values` to an empty map and returns with `IsNew` still true when the gob decode fails. `newSessionID` supports only the id format. The cookie attributes and the corrupt-payload rule have no citation that says them | Add citations to `backend/cmd/server/main.go`, symbol `main`, and `backend/internal/database/sessionstore/sessionstore.go`, symbol `Store.New` |
| 7 | The old row is deleted before the new id is written (Decision, paragraph 5) | TRUE | `mintSession`: `s.sessions.Delete`, then `session.ID = ""`, then `session.Save`, where `Store.Save` mints an id when the id is empty | none |
| 8 | 7 days is `86400 * 7` in the session options (Lifetimes) | TRUE | `main.go` line 447. Recount: 86,400 s x 7 = 604,800 s = 7 days | none |
| 9 | Pre-login session lives 10 minutes, `PreLoginWindow`, for OIDC state or a passkey challenge (Lifetimes) | TRUE | `session.go` line 175 and its comment; `mintSession` sets `MaxAge` from it when `UserID == uuid.Nil` | none |
| 10 | Half-signed-in session ends with its pending deadline: 5 minutes for a code, 15 for enrolment (Lifetimes) | TRUE | `MFACodeWindow = 5 * time.Minute`, `MFAEnrolWindow = 15 * time.Minute`; `PendingDeadline`; `mintSession` sets `MaxAge` from `PendingUntil` | none |
| 11 | The database computes the expiry from the lifetime sent (Decision, paragraph 1) | TRUE | `UpsertSession`: `clock_timestamp() + make_interval(secs => lifetime_seconds)`; `Store.Save` sends `LifetimeSeconds` | none |
| 12 | The session id in the cookie is signed, and the row is keyed by that id (Consequences, bullet 3) | TRUE | `Store.Save` passes `session.ID` as `UpsertSessionParams.ID`; `sessions.id TEXT PRIMARY KEY` in migration "000020" | none |
| 13 | DESIGN counts session rows as more sensitive than the stored JWT key (Consequences, bullet 3) | TRUE | DESIGN.md, "Authentication Methods": "It sits in the same database as session tokens, which are more sensitive" | none |
| 14 | `SessionAuth` builds the actor from the session payload (Code) | TRUE | `SessionAuth` copies `sd.UserID`, `sd.Role`, `sd.MFAPassed` and the rest into `Actor`; the role in the payload was overwritten from the database in `Store.New` | none |
| 15 | `Store.New` takes the role and the epoch from the database (Code) | TRUE | `sd.Role = user.Role(row.UserRole.String)` when valid; `sd.Epoch = row.Session.AccountEpoch` | none |
| 16 | The OAuth client-credentials credential keeps a JWT shape (Alternatives) | TRUE | DESIGN.md table row "OAuth2 client credentials ... short-lived JWT"; `auth.IssueAccessToken` | none |
| 17 | "DESIGN's "Authentication Methods" and "Connections die with the owner's authority" sections" (What would reverse it) | IMPRECISE | The second heading in DESIGN.md is "Connections die with the owner's authority, and with recovery". The note names it by a shortened form | Use the full heading text |
| 18 | The question callout: no test pins the 7-day or the 10-minute lifetime (Consequences) | TRUE | `PreLoginWindow` appears in no `_test.go` file. `86400 * 7` appears twice in `internal/server/server_test.go` as harness configuration, with no assertion on it | none |
| 19 | First commit f80295b1, 2026-09-13, with the quoted subject (header) | TRUE | `git show -s f80295b1`; the same commit added the migration file | none |
| 20 | Eight tests pin it (Tests) | TRUE | Recount: 4 in `sessionstore_test.go`, 2 in `middleware/auth_test.go`, 2 in `handler_session_revocation_test.go`. Each body was re-read and asserts what the note says: disable, soft delete and `service_account = TRUE` each turn `IsNew` true; the ownerless session saves and reloads `oidc_nonce`; the header table; the expired pending session is not swept under a key header; a planted id is 401 after sign-in and after MFA verification; seven revocation subtests (six revoke, one keeps) | none |

## Number recounts

- 32 bytes: `sessionIDBytes = 32`. Correct.
- 7 days, 10 minutes, 5 minutes, 15 minutes: correct (claims 8 to 10).
- Six events in the Context (logout, password change, MFA reset, role change, disable, delete): DESIGN lists the same six.
- Eight tests, six enforcing symbols: counted, correct.

## Gaps a rebuilder would have to guess

- The frontmatter lists migration "000020" only. `sessions.account_epoch`, which the Decision relies on, comes from migration "000076" (covered in [[adr-0007-security-epoch]]).
- `SessionAuth` deletes a pending session whose deadline has passed. `DeleteExpiredSessions` and its sweep are not mentioned. Both were listed in the first round and are still absent; neither changes the decision.
- "Do not let the cookie carry the role or the owner": the cookie carries only the id; it is the stored payload that carries a role, which the read overwrites. The wording follows the `GetSession` comment and is not counted against the note.

## Diagram check

No diagram.

## Required fixes

1. Decision, paragraph 4. Keep the text; after the existing citation add a citation to `backend/cmd/server/main.go` symbol `main` (cookie attributes) and to `backend/internal/database/sessionstore/sessionstore.go` symbol `Store.New` (corrupt payload).
2. What would reverse it. Old: `"Connections die with the owner's authority" sections`. New: `"Connections die with the owner's authority, and with recovery" sections`.

## Not checked

- gorilla `securecookie` behaviour itself (that a block key means the id is encrypted as well as signed).
- The session sweep in `cmd/server/main.go`.
- No Go test was executed in this pass.

---
title: "Review: adr-0006-sessions-are-server-rows"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0006-sessions-are-server-rows

Accuracy review of [[adr-0006-sessions-are-server-rows]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (security, sessions): every rule, enforcing symbol and test was opened.

## Verdict

**FAIL.** 24 claims checked: 1 wrong, 2 imprecise, 1 unverifiable. The decision and the code behaviour are described correctly, and all eight tests pin what the note says. The note fails on one statement that attributes to DESIGN.md something DESIGN.md does not say; a zero-tolerance note passes with 0 wrong. The fixes are small.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | First appears in commit f80295b1, 2026-09-13 (header) | TRUE | `git log -S"CREATE TABLE sessions" -- backend` gives f80295b1 | none |
| 2 | DESIGN: sessions are rows because only a stored session can be revoked; six events take effect on the next request (Context) | TRUE | DESIGN.md "Authentication Methods", the paragraph after the table | none |
| 3 | "The database table is created in migration 000020", cited to `backend/queries/sessions.sql:52` (Context) | IMPRECISE | The fact is true (`000020_sessions.up.sql`). The citation does not support it: line 52 of `sessions.sql` is `-- name: UpsertSession :exec` | Cite `backend/internal/database/migrations/000020_sessions.up.sql:1` |
| 4 | The cookie is HttpOnly and its value is a signed, opaque id; the session is a row (Decision) | TRUE | `sessionstore.go`: `securecookie.EncodeMulti(name, session.ID, codecs...)`; `cmd/server/main.go` line 448 `HttpOnly: true` | none |
| 5 | The database computes the expiry from the lifetime sent (Decision) | TRUE | `UpsertSession`: `clock_timestamp() + make_interval(secs => lifetime_seconds)` | none |
| 6 | A session loads only when unexpired and its owner is not disabled, deleted or a service account; no owner, no join check (Decision) | TRUE | `GetSession`, `sessions.sql` lines 45 to 50. The same predicate also requires `s.account_epoch = u.session_epoch`, which the Decision leaves to "Code that enforces it" | Name the epoch condition in the Decision too |
| 7 | The read is cited to `Store.Get`, and "`Store.Get` and `Store.Save`: load and write the session row" (Decision; Code) | IMPRECISE | `Store.Get` is one line: `sessions.GetRegistry(r).Get(s, name)`. The cookie decode, the `GetSession` read, the gob decode, the role overwrite from the database and the epoch copy are all in `Store.New` | Cite `Store.New` for the load |
| 8 | An `ApiKey` or `Bearer` header means the cookie is never read; another scheme leaves the session (Decision) | TRUE | `hasExplicitCredential`: prefix test on the two scheme constants; `SessionAuth` returns before `store.Get` | none |
| 9 | The id changes at sign-in and at privilege change; the old row is deleted before the new id is written (Decision) | TRUE | `mintSession`: `s.sessions.Delete(session.ID)` then `session.ID = ""`, then `Save` mints | none |
| 10 | A signed-in session lives 7 days, `86400 * 7` (Lifetimes) | TRUE | `cmd/server/main.go` line 447 | none |
| 11 | "There is no idle timeout" (Lifetimes) | UNVERIFIABLE | No citation. No idle check was found in `SessionAuth` or `GetSession`, but `UpsertSession` rewrites `expires_at` on every save of an existing id, so the statement needs a source or a test | Cite it, or reword as "no idle timeout was found in the session read" |
| 12 | A session that belongs to nobody lives 10 minutes, `PreLoginWindow` (Lifetimes) | TRUE | `session.go` line 175; `mintSession` sets `MaxAge` when `UserID == uuid.Nil` | none |
| 13 | A half-signed-in session ends with its pending deadline: 5 or 15 minutes (Lifetimes) | TRUE | `MFACodeWindow` 5 minutes, `MFAEnrolWindow` 15 minutes; `mintSession` sets `MaxAge` from `PendingUntil` | none |
| 14 | "Every authenticated request costs one database read. DESIGN accepts this, because the session lookup already happens on every request." Cited to DESIGN "Authentication Methods" (Consequences) | WRONG | DESIGN.md's "Authentication Methods" section has no such sentence. The words come from the SQL comment on `GetSession` (`sessions.sql` lines 10 to 11), and there they justify the owner JOIN ("This costs no extra round trip, since the session lookup already queries the database on every authenticated request"), not the cost of a stored session | Remove "DESIGN accepts this"; cite the `GetSession` comment for what it says |
| 15 | DESIGN treats session rows as more sensitive than the stored JWT key (Consequences) | TRUE | DESIGN.md: "It sits in the same database as session tokens, which are more sensitive: a reader of this table could already act as any signed-in user." | none |
| 16 | The role comes from the database on each request (Do not fix) | TRUE | `Store.New`: `sd.Role = user.Role(row.UserRole.String)` when the join returned a role | none |
| 17 | `TestStore_DisabledUsersSessionDoesNotLoad` | TRUE | Loads, then `DisableUser`, then `IsNew` is true | none |
| 18 | `TestStore_SoftDeletedUsersSessionDoesNotLoad` | TRUE | Same shape with `SoftDeleteUser` | none |
| 19 | `TestStore_ServiceUsersSessionDoesNotLoad` | TRUE | Sets `service_account = TRUE`; session stops loading | none |
| 20 | `TestStore_SessionWithoutAUserSaves` | TRUE | Saves and reloads a session holding only `oidc_nonce` | none |
| 21 | `TestSessionAuth_KeyHeaderWins` | TRUE | Table: `ApiKey whatever` and `Bearer whatever` drop the session; `Basic`, `Guest`, `Negotiate`, lower-case `apikey` and a bare `ApiKey` keep it | none |
| 22 | `TestSessionAuth_KeyHeaderDoesNotReadTheSession` | TRUE | An expired pending session is not swept when a key header is present | none |
| 23 | `TestSessionFixation_IdRotatesOnPrivilegeChange` | TRUE | A planted id answers 401 after sign-in; a second subtest covers MFA verification | none |
| 24 | `TestSessionRevocation` | TRUE | Seven subtests: disable, role change, ordinary edit (kept), MFA reset, delete, administrator password reset, logout | none |

## Alternatives, reversal, date and decider

- Alternative 1 (self-contained cookies) is DESIGN's own sentence. A JWT session is not named there; "or a JWT session" is the note's addition and should be marked as inferred.
- "What would reverse it" is accurate.
- Date and decider carry a stated source.

## Gaps a rebuilder would have to guess

- Scheme matching is exact and case-sensitive and includes the trailing space: `apikey x` and a bare `ApiKey` keep the session (the test pins this). The note says only "an `Authorization: ApiKey` or `Authorization: Bearer` header".
- The session payload is gob-encoded in `sessions.data`, and the payload does carry a role that the read then overwrites. The note says "do not let the cookie carry the role"; the cookie carries only the id.
- The id is 32 random bytes, unpadded base64url (`newSessionID`), and it is the primary key of the row as issued, not a hash. See the review of ADR-0008, which claims every bearer secret is stored as a hash.
- The cookie is `SameSite=Lax` and `Secure` follows `auth.SecureCookies(cfg.BaseURL)`.
- `SessionAuth` deletes a pending session whose deadline has passed (`PendingExpired`).
- `DeleteExpiredSessions` and the sweep that calls it are not mentioned.
- A corrupt payload loads as a new, empty session.

## Diagram check

No diagram.

## Required fixes

1. Consequences, second bullet. Old: `Every authenticated request costs one database read. DESIGN accepts this, because the session lookup already happens on every request. (spec: DESIGN.md, section "Authentication Methods")`. New: `Every authenticated request costs one database read. The owner join adds no round trip to it: the GetSession comment says "the session lookup already queries the database on every authenticated request".` with a `src:` citation to `backend/queries/sessions.sql:1`.
2. Context. Replace the citation `backend/queries/sessions.sql:52` with `backend/internal/database/migrations/000020_sessions.up.sql:1`.
3. Decision and "Code that enforces it". Replace `Store.Get` with `Store.New` wherever the row read is meant.
4. Lifetimes. Cite or soften "There is no idle timeout."
5. Decision, second paragraph. Add the epoch condition, with a link to ADR-0007.

## Open questions in the note

The one question (no test reads back the 7-day or the 10-minute lifetime) is real: `server_test.go` sets `86400 * 7` as harness configuration and asserts nothing about it, and no test names `PreLoginWindow`.

## Not checked

- gorilla `securecookie` behaviour with a nil block key (signed only, or signed and encrypted).
- The session sweep in `cmd/server/main.go`.

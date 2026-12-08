---
title: "Review: adr-0018-one-request-policy"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0018-one-request-policy

Accuracy review of [[adr-0018-one-request-policy]] at the pinned commit. Security area; 15 claims sampled.

## Summary verdict

**PASS.** No WRONG and no IMPRECISE claim. The origin half is exact. The body half is true but thin: a rebuilder could not write `decodeJSON` from it (gaps 1 to 3).

Counts: 16 claims checked, 0 wrong, 0 imprecise, 0 unverifiable.

Method: read `backend/internal/server/origin_guard.go` (whole file), `mcp_origin.go` (`originPolicy.allows`, `canonicalOrigin`), `respond.go` (`Error`, `decodeJSON`, `readJSON`), `server.go` (`ProtectMCP`, the `r.Use(s.origin.wrap)` line in `buildRouter`), the five cited test bodies (three in full, two in part), and DESIGN.md section "One request policy". `git log` for commit 907141b5.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The guard runs before authentication, in front of `/api/` and the MCP routes | Decision 1 | TRUE | `buildRouter`: `r.Use(s.origin.wrap)`; `ProtectMCP`: `s.origin.wrap(s.mcpEnabled(chain))`, outside the auth chain | none |
| 2 | An `Origin`, if present, must be exactly the origin of `BASE_URL`; one header; no path, userinfo or escapes; `null` refused | Decision 1 | TRUE | `originPolicy.allows`: `len(vals) != 1` refuses; `canonicalOrigin` refuses `/?#@%\`, non-http schemes and `null` | none |
| 3 | An unsafe method with no `Origin` but a `Sec-Fetch-Site` must say `same-origin` or `none` | Decision 1 | TRUE | `originGuard.refuses`, `safeMethod` | none |
| 4 | A request with neither header passes | Decision 1 | TRUE | `refuses` returns false at the end | none |
| 5 | The refusal is `403 origin_not_allowed`, before authentication | Decision 1 | TRUE | `originGuard.wrap` | none |
| 6 | The one exemption is `POST /api/v1/auth/saml/acs`, one constant comparison | Decision 1 | TRUE | `samlACSPath`; `r.Method == POST && r.URL.Path == samlACSPath` | none |
| 7 | `/oauth/*` and `/.well-known/*` sit outside the guard | Decision 1 | TRUE | DESIGN; the `originGuard` type comment | none |
| 8 | The message names both origins; a warning at most once a minute per received value; a small bounded memory | Decision 1 | TRUE | `wrap` message; `originWarnEvery = time.Minute`; `originSeenMax = 32`, `loggedMax = 64`; `recentRefusals` returns up to 5 from 24 hours | none |
| 9 | `decodeJSON` requires `application/json`, refuses an unknown member; a wrong type is `415 unsupported_media_type` | Decision 2 | TRUE | `readJSON`: `mime.ParseMediaType`, `DisallowUnknownFields` | see gap 1 |
| 10 | Every refusal is written by one function with one envelope | Decision 3 | TRUE | `Error` calls `apierr.Write`; `errResponse` is `{"error":{"code","message"}}` | none |
| 11 | No `ETag` or `If-Match`, on purpose | Decision | TRUE | DESIGN: "**Not done, deliberately (C-12):** no `ETag`/`If-Match` on `PATCH`" | none |
| 12 | A wrong `BASE_URL` locks out sign-in and setup | Consequences | TRUE | DESIGN: "The guard can lock out an install whose `BASE_URL` is not the address people type" | none |
| 13 | The guard does not read the body, so multipart uploads are covered | Consequences | TRUE | DESIGN; `refuses` reads headers, method and path only | none |
| 14 | The three rejected alternatives | Alternatives rejected | TRUE | DESIGN: "requiring one of the two would refuse only clients that cannot be made to send a forged request"; "one constant comparison ... not a pattern"; the "Not done, deliberately" item | none |
| 15 | The five pinning tests | Tests | TRUE | `TestOriginGuard_Allows` (table of pass and refuse cases), `TestOriginGuard_RepeatedOriginIsRefused` (two `Origin` lines, 403), `TestOriginGuard_MessageNamesBothOrigins` (exact message), `TestMCPOrigin_RefusalComesBeforeAuthentication`, `TestMCPOrigin_NoBaseURLFailsClosed` (base, foreign and `null` origins refused, handler not reached) | none |
| 16 | Date 2026-11-27, commit 907141b5; decider not recorded | header | TRUE | `git log`; the commit adds `origin_guard.go` | none |

## Gaps

1. The body rule is incomplete for a rebuild. `readJSON` also answers `400 bad_request` "a JSON body is required" for an empty body, `413 request_too_large` over 1 MiB (`maxJSONBody`), `400 unknown_field` for an undeclared member (nested included), and `400 bad_request` for trailing data or a wrong-typed value. The ADR gives one status code out of five.
2. The media type is checked only once a non-white-space byte is found, so an empty body with any `Content-Type` is "no body", not 415.
3. `decodeOptionalJSON` (four routes where no body means `{}`) and `decodeJSONOr` exist. A map target takes any key, so the unknown-member rule does not apply to it (the settings PATCH relies on this; see [[adr-0019-settings-one-table]]).
4. The guard also runs for an unrouted `/api/` path, a 404 or a 405 (type comment). Not stated.
5. Bounds worth a line: 32 remembered origins, 5 shown, 24 hours, 200 bytes of the received value repeated.
6. No test is cited for the SAML exemption or for `decodeJSON`. DESIGN says the exemption has a test.

## Diagram check

No diagram in the note.

## Required fixes

None required. Recommended: add the five body refusals (gap 1) and a test citation for the body rule.

## Could not check

- "installed once" for the body rule: whether every JSON handler goes through `decodeJSON` was not swept.
- No Go test was run.

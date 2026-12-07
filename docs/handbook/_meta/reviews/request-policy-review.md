---
title: Request policy review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Request policy review

Accuracy review of [[request-policy]] at the pinned commit. Reviewer: Fable. Zero-tolerance note: all 26 rules, the nine edge cases, the diagram and the callouts were traced to the code. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 37 claims checked: 36 true, 0 wrong, 1 imprecise, 0 unverifiable. The origin rule, the canonical form, the refusal text, the bounds on the guard's memory and every decoder answer match the code. The one imprecise item is in rule 18. Both disagreements with DESIGN.md that the note flags are real.

## Claims

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Rule 1: guard before every authenticator on `/api/`, and before `mcp_enabled` and the authenticators on `/mcp` | TRUE | `server.go#Server.buildRouter`: `r.Use(s.origin.wrap)` precedes `SessionAuth`; `#Server.ProtectMCP`: `s.origin.wrap(s.mcpEnabled(chain))` |
| 2 | Rule 2: not on the OAuth router or the SPA | TRUE | `oauth_server.go#Server.OAuthHandler` has no `origin.wrap`; `rootmux.go#NewRootMux` |
| 3 | Rule 3: runs for an unrouted path and a wrong method | TRUE | test body: `GET /api/v1/no/such/route` and `PATCH /api/v1/auth/local/login` with a foreign `Origin` both get the origin message |
| 4 | Rule 4: the SAML ACS exemption is exact | TRUE | `origin_guard.go#originGuard.refuses`: `r.Method == http.MethodPost && r.URL.Path == samlACSPath` |
| 5 | Rule 5: one `Origin` line, equal after canonical form, on any method | TRUE | `mcp_origin.go#originPolicy.allows` (`len(vals) != 1` refuses) |
| 6 | Rule 6: canonical form and every refusal listed | TRUE | `#canonicalOrigin`: bytes `<= ' '` or `>= 0x7f`; `ContainsAny(authority, "/?#@%\\")`; trailing `:`; `ParseUint(port, 10, 16)` and `n == 0`; bracket check with `netip.ParseAddr` and `Is6`; `null` has no `://` |
| 7 | Rule 7: `BASE_URL` origin from scheme and host; no origin refuses every `Origin` | TRUE | `#newOriginPolicy`; `p.want == ""` returns false |
| 8 | Rule 8: `Sec-Fetch-Site` rule, lines joined with `, ` | TRUE | `refuses`, `#safeMethod` |
| 9 | Rule 9: status, code, message text | TRUE | `#originGuard.wrap`: the format string is the note's sentence word for word |
| 10 | Rule 9: `<received>` cleaned and cut to 200 bytes | TRUE | `#sanitizeReceived` (it also drops invalid UTF-8 left by the cut) |
| 11 | Rule 9: `<BASE_URL origin>` and its three fallbacks | TRUE | `#showOrigin`, `#newOriginGuard` |
| 12 | Rule 10: what is remembered; 32 entries; eviction; 5 in 24 hours, most refused first | TRUE | `refuses` sets `key` only for one parsed `Origin` line of at most 200 bytes, or `cross-site` or `same-site`; `#originSeenMax = 32`; `note` evicts the lowest count, oldest among equals; `originRecentMax = 5`, `originRecentFor = 24h` |
| 13 | Rule 11: one `WARN` a minute per value; 64 values; a full, recent record logs nothing | TRUE | `note`, `originWarnEvery`, `#loggedMax` |
| 14 | Rule 12: the two start-up lines | TRUE | `cmd/server/main.go#emitOriginLine` |
| 15 | Rule 13: cookie attributes | TRUE | `main.go`: `Path: "/"`, `MaxAge: 86400 * 7`, `HttpOnly`, `SameSiteLaxMode`, `Secure: auth.SecureCookies(cfg.BaseURL)` |
| 16 | Rule 13: MFA enrolment start is a `POST` | TRUE | `routes.go`: `Post("/mfa/enroll", ...)` |
| 17 | Rule 14: 1 MiB; leading white space skipped; empty body `400` whatever the type | TRUE | `respond.go#readJSON`, `#maxJSONBody`, `emptyJSON` |
| 18 | Rule 15: `415` unless the media type is exactly `application/json` | TRUE | `mime.ParseMediaType`, `mt != "application/json"` |
| 19 | Rule 16: `413 request_too_large`, also for excess after the value | TRUE | `#refuseJSON`; the second `Decode` checks `isTooLarge` |
| 20 | Rule 17: `unknown_field`, name cut to 100 bytes plus `...` | TRUE | `refuseJSON` |
| 21 | Rule 18: a wrong type is `"<field path>" must be ...` | IMPRECISE | True when the decoder names a field. When `typeErr.Field` is empty (the body itself is the wrong kind of value, such as an array where an object is wanted) the answer is "invalid JSON". The fallback wording "a different kind of value" is also not listed |
| 22 | Rule 18: "invalid JSON"; "unexpected data after the JSON body" | TRUE | `refuseJSON`, `readJSON` |
| 23 | Rule 19: `decodeJSONOr` has one user | TRUE | grep: `handler_me.go#Server.handleUpdateEmailPreferences` only; route `Patch("/email-preferences", ...)` |
| 24 | Rule 20: four users of `decodeOptionalJSON` | TRUE | `handler_tickets.go` twice (`handleUpdateTicket`, `handleResolveTicket`), `handler_guest.go` (`handleGuestResend`), `handler_me_sessions.go#Server.handleRevokeMySessions` |
| 25 | Callout under rule 20: DESIGN.md says three | TRUE | DESIGN.md "One request policy": "except on exactly three routes ... `PATCH /tickets/{id}`, `POST /tickets/{id}/resolve` and `POST /guest/resend`". The comment on `decodeOptionalJSON` says "only those four" |
| 26 | Rule 21: the scan's method names and the listed readers with their caps | TRUE | `handler_json_hygiene_test.go` allow-list; `maxTokenForm = 64 << 10`, `maxRegisterBody = 16 << 10`, `maxTokenBody = 64 << 10` |
| 27 | Rule 22: `capPasskeyBody`, 64 KiB, `413 too_large`, no media-type check | TRUE | `handler_passkeys.go#capPasskeyBody`, `#maxPasskeyBody`; called from two handlers |
| 28 | Callout under rule 22: DESIGN.md says one function reads every JSON body | TRUE | DESIGN.md "One request policy" item 2, first sentence |
| 29 | Rule 23: the envelope writer | TRUE | `apierr.go#Write`; `respond.go#Error` calls it |
| 30 | Rule 24: plain-text writers allowed in three files, counts 1, 2, 2 | TRUE | the allow-list in `no_plain_text_errors_test.go`; the same counts in the three files |
| 31 | Rule 25: `ApiKey ` and `Bearer ` (exact case, with the space) stop the cookie being read | TRUE | `middleware/auth.go#hasExplicitCredential`, `apiKeyScheme`, `bearerScheme`; `#SessionAuth` returns before `store.Get` |
| 32 | Rule 26: paging refusals and the clamp | TRUE | `handler_tickets.go#pageValues`, `#refusePaging`; `handler_admin_audit.go` calls `refusePaging`. An offset above `MaxInt32` is clamped too |
| 33 | Edge case 3: three identical `403` bodies | TRUE | `TestOriginGuard_LeavesOthersAlone`, last subtest |
| 34 | Edge case 5: the three spellings match | TRUE | `origin_guard_test.go` loop over the same three strings |
| 35 | Edge case 6: cross-site `GET` allowed | TRUE | same test, second subtest |
| 36 | Edge case 7: `text/plain` over 1 MiB is `415`; white space over 1 MiB is `413` | TRUE | `readJSON`: the type is checked after the first non-space byte and before the decoder; a `MaxBytesError` from `ReadByte` goes to `refuseJSON` |
| 37 | Edge case 9: lower-case `apikey` leaves the session in force | TRUE | `strings.HasPrefix` is case-sensitive |

## Diagram

Correct, and in the order `refuses` decides.

## Gaps a rebuilder would have to guess

1. Rule 18's top-level case (claim 21).
2. The cookie's name and the two session keys are in [[sessions-and-jwt]]; rule 13 does not link it.
3. `sanitizeReceived` removes invalid UTF-8 after the cut.

## Disagreements between DESIGN.md and the code (confirmed)

1. DESIGN.md "One request policy" says "exactly three routes" read an empty body as `{}`. The code has four: `POST /me/sessions/revoke` uses `decodeOptionalJSON`, and the function's comment names all four.
2. DESIGN.md says "One function in `respond.go` reads every JSON request body". The two passkey finish handlers read JSON through `capPasskeyBody`: 64 KiB, `413 too_large` (not `request_too_large`), no `Content-Type` check.

The note flags both.

## Required fixes

- **F1 (rule 18).** Old: "A value of the wrong type is `400 bad_request` `\"<field path>\" must be <a string | a number | true or false | an array | an object>`". New: "A value of the wrong type at a named field is `400 bad_request` `\"<field path>\" must be <a string | a number | true or false | an array | an object | a different kind of value>`; a body that is itself the wrong kind of value names no field and is answered `400 bad_request` \"invalid JSON\"".

## What I could not check

The tests in `request_policy_test.go` and the hygiene tests need the database; their bodies were read, not run. The two frontend tests cited in edge case 4 were not opened; the checker confirms they exist.

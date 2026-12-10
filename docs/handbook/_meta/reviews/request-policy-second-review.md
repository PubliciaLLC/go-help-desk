---
title: "Review: request-policy (second reviewer)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: request-policy (second reviewer)

Accuracy review of [[request-policy]] at the pinned commit. Reviewer: Fable. Zero-tolerance note
(security): every numbered rule and every edge case was traced to the code, not sampled. The note
was not edited.

This record was written at the same time as [[request-policy-review]] by a second reviewer given
the same note. That record replaced this one on disk under the same name, so this one is kept
under its own name. The two agree on the verdict. This one adds three imprecise items that record
does not have (X1, rule 26, and the two callouts X7 and X8) and a third disagreement with DESIGN.md.

## Summary verdict

**PASS WITH FIXES.** 44 claims checked: 40 true, 0 wrong, 4 imprecise, 0 unverifiable.

No rule and no edge case is wrong. The four items the writer marked as riskiest all hold: the
guard's memory (32 entries, eviction of the fewest refusals with the longest quiet among equals, 5
shown within 24 hours, the 200-byte limit), the list of body readers that are not `decodeJSON`
(eight entries, recounted against the test's allow-list), the four empty-body routes, and the
plain-text writer counts (1, 2, 2).

The four imprecise items are one sentence of the introduction that overstates what an MCP request
meets, one rule that names two of the three routes that share the paging refusals, and two open
questions that say DESIGN.md is silent where another DESIGN.md section in fact speaks. None of them
would make a rebuilt guard or decoder behave differently; each has exact replacement text below.

Method: code read at the worktree HEAD. DB-free tests run with `TEST_DATABASE_URL` unset, all
passing: `TestOriginGuard_SeenIsBounded`, `TestOriginGuard_RecentRefusals`,
`TestOriginGuard_RefusedListCannotBeCrowdedOrPoisoned`, `TestOriginGuard_WarnRateLimited`,
`TestDecodeJSON_Refusals`, `TestJSONHygiene_NoHandlerDecodesABodyItself`,
`TestNoPlainTextErrorWriters`. No database-backed test was run (the shared Postgres is in use by
another agent); their bodies were read. The note makes no claim about CI and none about MFA work
that is not merged.

Paths below are under `backend/internal/` unless shown in full.

## Rules (26)

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | TRUE | `server/server.go#Server.buildRouter`: `s.origin.wrap` is the sixth `r.Use`, before `reputationDeadline`, `SessionAuth`, `APIKeyAuth`, `BearerAuth`. `#Server.ProtectMCP` returns `ClientAddress(securityHeaders(RequestID(jsonRecoverer(requestLogger(s.origin.wrap(s.mcpEnabled(chain)))))))`, so the guard is outside `mcpEnabled` and the authenticators | none |
| 2 | TRUE | `server/oauth_server.go` comment on the handler: "It has no originGuard and reads no session"; the guard's own doc comment says `/oauth/*` and `/.well-known/*` sit outside it by design | none |
| 3 | TRUE | The guard is a router-level `r.Use`, so it runs before `apiNotFound` and `methodNotAllowed`; `request_policy_test.go#TestRequestPolicy_AppliesToUnroutedRequests` sends `GET /api/v1/no/such/route` and `PATCH /api/v1/auth/local/login` with a foreign `Origin` and requires the origin message | none |
| 4 | TRUE | `origin_guard.go#originGuard.refuses`: `r.Method == http.MethodPost && r.URL.Path == samlACSPath`; `samlACSPath = "/api/v1/auth/saml/acs"`. `TestOriginGuard_Allows` has the three cases the rule names (`GET` to it, `acs + "/x"`, `/saml/login`), all 403 | none |
| 5 | TRUE | `mcp_origin.go#originPolicy.allows`: `len(vals) != 1 || p.want == ""` is false; else `canonicalOrigin(vals[0]) == p.want`. `refuses` tests `Origin` before the method, so any method. Test read | none |
| 6 | TRUE | `mcp_origin.go#canonicalOrigin`: bytes `<= ' '` or `>= 0x7f` refused; scheme lower-cased and must be `http` or `https`; authority refused when empty, when it holds any of `/?#@%\`, or ends in `:`; port from the map `80`/`443`; `ParseUint(port, 10, 16)` and `n == 0` refused; bracketed host must parse as IPv6 and is written with `addr.String()`. `null` has no `://` and is refused | none |
| 7 | TRUE | `mcp_origin.go#newOriginPolicy`: `canonicalOrigin(u.Scheme + "://" + u.Host)`; `allows` returns false when `p.want == ""` | none |
| 8 | TRUE | `refuses`: `!safeMethod(r.Method)`, then `strings.Join(site, ", ")`, refused unless exactly `same-origin` or `none`; falls through to "not refused" when neither header is present | none |
| 9 | TRUE | `originGuard.wrap` (the exact sentence), `sanitizeReceived` (drops runes below `0x20` and `0x7f`, cuts to 200 bytes), `showOrigin` (trims `:443` for https, else `:80`), `newOriginGuard` (falls back to `baseURL`, then `(BASE_URL is not set)` for an empty or white-space value, then `scheme://host` when the URL parses with both) | Small gap: after the cut `sanitizeReceived` also drops an incomplete UTF-8 sequence (`strings.ToValidUTF8`), so the repeated value can be up to 3 bytes shorter than 200 |
| 10 | TRUE | `originSeenMax = 32`, `originRecentFor = 24 * time.Hour`, `originRecentMax = 5`, `originReceivedMax = 200`. `refuses` sets a key only for `len(origin) == 1 && len(raw) <= 200` and a value `canonicalOrigin` accepts (stored as `showOrigin(canon)`), or for `cross-site` / `same-site`. `note` evicts on `v.Count < worst.Count`, then `v.Last.Before(worst.Last)`. `recentRefusals` sorts by count descending, then most recent first. The three tests ran and pass | Optional: say that ties in the shown list are broken by the most recent refusal |
| 11 | TRUE | `note`: `originWarnEvery = time.Minute`, `loggedMax = 64`; when the map is full it drops entries a minute old or more, and logs only if it then has room. Fields `received`, `expected`, `method`, `path` | none |
| 12 | TRUE | `backend/cmd/server/main.go#emitOriginLine`: the info line, word for word, or a `WARN` "BASE_URL has no usable origin: every request that carries an Origin header is refused" with `base_url` | none |
| 13 | TRUE | `main.go#run`: `Path: "/"`, `MaxAge: 86400 * 7`, `HttpOnly: true`, `SameSite: http.SameSiteLaxMode`, `Secure: auth.SecureCookies(cfg.BaseURL)`; `SecureCookies` is a case-insensitive prefix test for `https://` after trimming. `routes.go#Server.meRouter` comment: "POST, not GET: it mints and stages a secret" | none |
| 14 | TRUE | `server/respond.go#readJSON`: `http.MaxBytesReader(w, r.Body, maxJSONBody)`, `maxJSONBody = 1 << 20`; the loop skips space, tab, LF and CR; EOF goes to `emptyJSON`, which answers `400 bad_request` "a JSON body is required" unless optional | none |
| 15 | TRUE | `readJSON`: `mime.ParseMediaType` error or `mt != "application/json"` is `415 unsupported_media_type` "send the body as application/json". `TestDecodeJSON_Refusals` has the multipart and `application/vnd.x+json` rows | none |
| 16 | TRUE | `refuseJSON`: `isTooLarge` gives `413 request_too_large` with `maxJSONBody>>20` = 1; `readJSON`'s second `Decode` routes a too-large trailing read to the same answer | none |
| 17 | TRUE | `dec.DisallowUnknownFields()`; `refuseJSON` cuts the unquoted name at 100 bytes and appends `...`; `%q` formatting | none |
| 18 | TRUE | `refuseJSON` and `wantedType`; the five phrases are as listed | Gap: the field-naming message needs `typeErr.Field != ""`. A whole body of the wrong type (`[1]` where an object is wanted) has no field and is answered "invalid JSON" (test row "an array for an object"). `wantedType` also has a sixth phrase, "a different kind of value", for a target kind outside the five |
| 19 | TRUE | Recount: `decodeJSONOr(` has one caller outside tests, `handler_me.go:195`, with "the email switches must be true or false" | none |
| 20 | TRUE | Recount: `decodeOptionalJSON(` has four callers outside tests: `handler_tickets.go:472` and `:564`, `handler_guest.go:736`, `handler_me_sessions.go:47`. The doc comment says "and only those four" | none |
| 21 | TRUE | Recount of `readsOfARequestBody` in `handler_json_hygiene_test.go`: eight entries (`readJSON`, `storeUploadedAttachment`, `handleUploadLogo`, `handleUploadSiteIcon`, `readTokenRequest`, `readRegistration`, `readOAuthForm`, `capPasskeyBody`), which is the note's list. `bodyReaders` holds the seven selectors the note names. `maxTokenForm = 64 << 10` with `413 request_too_large`; `maxRegisterBody = 16 << 10`; `maxTokenBody = 64 << 10`. The test ran and passes | See gaps G1 and G2 |
| 22 | TRUE | `handler_passkeys.go#capPasskeyBody`: `maxPasskeyBody = 64 << 10`; `413 too_large` "request body is too large"; `400 bad_request` "could not read the request body"; no media type read. Called by the register-finish and login-finish handlers | none |
| 23 | TRUE | `respond.go#Error` is `apierr.Write`; tests named exist | none |
| 24 | TRUE | Recount: `http.NotFound(` appears once in `handler_logo.go` (248), twice in `handler_site_icon.go` (71, 81), twice in `spa.go` (81, 98); `http.Error(` nowhere else. The allow-list holds 1, 2, 2. The test ran and passes | none |
| 25 | TRUE | `middleware/auth.go#hasExplicitCredential`: `strings.HasPrefix` on `"ApiKey "` and `"Bearer "`, case-sensitive | none |
| 26 | IMPRECISE | `handler_tickets.go#pageValues` and `#refusePaging` behave as stated. But `pageParams` has a third caller, `handler_admin_connections.go#Server.handleListAllConnections` (`GET /admin/connections`), which answers the same `invalid_limit` and `invalid_offset` | "`GET /tickets`, `GET /admin/audit` and `GET /admin/connections` refuse ..." (DESIGN.md's "One request policy" names the first two only) |

## Edge cases (9)

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | `TestOriginGuard_RegressionProbes`, subtest "C-01: text/plain POST /admin/users with an admin cookie", `Origin: http://evil.localhost:9999` |
| 2 | TRUE | same test, subtest "F8: a multipart POST /admin/settings/logo with a foreign Origin" |
| 3 | TRUE | `TestOriginGuard_LeavesOthersAlone`, subtest "a foreign Origin is refused whatever the credential" (good key, bad key, no key) |
| 4 | TRUE | `TestOriginGuard_LoginRefusedWithMismatchedBaseURL`: `Origin: http://helpdesk:8080`, origin message, empty `Set-Cookie`. Both frontend tests exist with that title; the sign-in one was read |
| 5 | TRUE | `TestOriginGuard_MessageNamesBothOrigins`, subtest "both spellings of the default port still match", the three values the note lists |
| 6 | TRUE | `TestOriginGuard_LeavesOthersAlone`, subtest "a cross-site GET with a cookie is a safe method" |
| 7 | TRUE | By reading `readJSON`: the media type is tested at the first byte that is not white space, before the decoder runs; a white-space-only body past the cap fails `ReadByte` with a `MaxBytesError` and reaches `refuseJSON`. The note's "no test pins this" is right |
| 8 | TRUE | `TestDecodeJSON_Refusals`, row "nested far too deep": 200,000 `[` then 200,000 `]`, `400 bad_request` "invalid JSON" |
| 9 | TRUE | `hasExplicitCredential` is case-sensitive. The note's "no test pins this" was not disproved |

## Other claims

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| X1 | Introduction: "Every request that reaches the REST API or the MCP routes meets the same three things ... one JSON body reader with its own refusals" | IMPRECISE | A body sent to `/mcp` is not read by `decodeJSON`. `mcp/server.go#limitBody` reads it under `MaxRequestBody` (1 MiB) and answers `413 request_too_large` itself; the MCP library then parses it, with no media-type or unknown-field rule of the decoder. The origin guard and the envelope do apply to MCP | Old: "meets the same three things before a handler acts on it: an origin check ..., one JSON body reader with its own refusals, and one error envelope." New: "meets the same origin check and the same error envelope before a handler acts on it, and a REST handler reads a JSON body through one reader with its own refusals (an MCP body is capped at 1 MiB by `mcp.limitBody` and parsed by the MCP library; see [[mcp-server]])." |
| X2 | Data: the guard's memory is in process memory only | TRUE | `originGuard.seen`, `originGuard.logged`: two maps on a value owned by `Server` | none |
| X3 | Flow diagram | TRUE | Order matches `refuses`: exemption, `Origin`, safe method, `Sec-Fetch-Site` | none |
| X4 | Configuration: https turns on `Secure` cookies and HSTS; no setting changes the rule | TRUE | `SecureCookies`; `server/security_headers.go` sets `Strict-Transport-Security` when `BASE_URL` is https; the guard reads only `baseURL` | none |
| X5 | Security notes: duplicate keys, case folding | TRUE | Go's `encoding/json` behaviour; DESIGN.md "One request policy" records it in the same words | none |
| X6 | Callout under rule 13: `GET /auth/oidc/login` adds a state value to the session and does not replace it | TRUE | `handler_oidc.go#Server.handleOIDCLogin` reads the existing `SessionData`, sets `OIDCState`, writes it back | none |
| X7 | Callout under rule 20: DESIGN.md says three, the code has four | IMPRECISE | True of "One request policy". But DESIGN.md's "Connections die with the owner's authority, and with recovery" says `POST /me/sessions/revoke` "takes an optional JSON body ... (an empty body means false ...)". DESIGN.md disagrees with itself; the code matches the later section | Add: "DESIGN.md's section "Connections die with the owner's authority, and with recovery" does give this route an optional body, so the two DESIGN sections disagree." |
| X8 | Callout under rule 22: "Either DESIGN.md should name the exception or the code should change" | IMPRECISE | DESIGN.md's "REST API" section does name it: "The passkey finish routes read at most 64 KiB (`413 too_large`)". What is unreconciled is the sentence "One function in `respond.go` reads every JSON request body" in "One request policy". The RFC 7591 registration body is JSON too and is read by `readRegistration` | Reword: "DESIGN.md's "REST API" section records the 64 KiB cap and `413 too_large`; its "One request policy" sentence still says one function reads every JSON body. Two JSON bodies are read elsewhere: the passkey finish bodies and the RFC 7591 registration." |
| X9 | "No test pins the `too_large` code" (passkeys) | TRUE | `too_large` appears in tests only for attachments (`handler_attachments_limit_test.go`, `handler_guest_attachment_limits_test.go`, `handler_guest_attachments_setting_test.go`) | none |

## Gap list (what a rebuilder would have to guess)

- **G1.** How the other readers answer an oversize body is stated only for `readTokenRequest`.
  `readOAuthForm` answers `400 invalid_request` "the request is too large or could not be read" (not
  413), and `readRegistration` answers `400 invalid_client_metadata`. A rebuilder would guess 413.
- **G2.** The scan in rule 21 sees only a selector on an `*http.Request` parameter inside
  `internal/server`. It cannot see a body read by a library handed the request (the SAML assertion
  consumer's form, read by the SAML library) or by another package (`internal/mcp`). The note should
  say the scan's reach, and where the MCP cap lives.
- **G3.** Rule 18: the whole-body wrong type and the sixth phrase (see the table).
- **G4.** Rule 10 does not say that each remembered entry carries a kind (`origin` or `fetch_site`),
  which the warning uses to word it; `originSeen.Kind` holds it.
- **G5.** Rule 20 does not say what `decodeOptionalJSON` returns for an empty body (true, with the
  target left untouched).

## Diagram check

The flowchart matches `originGuard.refuses` branch for branch. Nothing to fix.

## Disagreements between DESIGN.md and the code, confirmed

1. "One request policy" says "exactly three routes" read an empty body as `{}`. The code has four
   (`respond.go#decodeOptionalJSON` and its four callers). DESIGN.md's later section on connections
   agrees with the code.
2. "One request policy" says one function in `respond.go` reads every JSON request body. The passkey
   finish bodies (`capPasskeyBody`) and the RFC 7591 registration body (`readRegistration`) are JSON
   and are read elsewhere. DESIGN.md's "REST API" section records the passkey cap.
3. "One request policy" names `GET /tickets` and `GET /admin/audit` for the paging refusals. The
   code applies them to `GET /admin/connections` as well.

## Required fixes

1. Introduction (X1): old and new text in the table.
2. Rule 26: add `GET /admin/connections`.
3. Callouts under rules 20 and 22 (X7, X8): reword as in the table.

Recommended, not required: gaps G1 to G5.

## What I could not check

- Database-backed tests were read, not run.
- The setup-page frontend test was confirmed by title only.

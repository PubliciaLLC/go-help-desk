---
title: Request lifecycle review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Request lifecycle review

Accuracy review of [[request-lifecycle]] at the pinned commit. Reviewer: Fable. The note was not edited.

## Summary verdict

**FAIL (narrowly).** 33 claims checked: 29 true, 1 wrong, 3 imprecise, 0 unverifiable. Four of 33 (12%) is over the 10% line. The three middleware orders, which are the heart of the note, are all exactly right. The failures are in the prose around them: one "every chain" sentence that contradicts the note's own rule 27, and three places where a rebuilder following the text would build something different from the code.

## Middleware orders, re-derived

Read from the code, outermost first, without looking at the note's lists.

**`/api/` chain** (`backend/internal/server/server.go#Server.buildRouter`, the `r.Use` calls in order): `ClientAddress`, chi `RequestID`, `jsonRecoverer`, `requestLogger`, `securityHeaders`, `s.origin.wrap`, `reputationDeadline`, `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ActorLimit`, `Provenance`; then `NotFound`, `MethodNotAllowed`; then `GET /health`; then `/api/v1`. This is A1 to A12 exactly.

**`/mcp` chain** (`#Server.ProtectMCP`, unwinding the nested calls from the `return` statement inward): `ClientAddress`, `securityHeaders`, `RequestID`, `jsonRecoverer`, `requestLogger`, `s.origin.wrap`, `s.mcpEnabled`, `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ConnectionAuth`, `mcpChallenge`, `RequireRole(admin, staff, user)`, `RequireMFA`, `ActorLimit`, `Provenance`, `BuildViewer`, then the MCP handler. This is M1 to M17 exactly.

**OAuth router** (`backend/internal/server/oauth_server.go#Server.OAuthHandler`): `ClientAddress`, `securityHeaders`, `RequestID`, `jsonRecoverer`, `oauthRequestLogger`, `oauthCORS`. Matches rule 27.

**SPA** (`backend/internal/server/spa.go#NewSPAHandler`): `securityHeaders` only. Matches rule 28.

## Claims

All paths are under `backend/internal/` unless stated.

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Root dispatch (Rules 1) | TRUE | `server/rootmux.go#NewRootMux` | none |
| 2 | A1 to A12, then 404 and 405 handlers, then `/health` and `/api/v1` (Rules 2) | TRUE | see above | none |
| 3 | `ClientAddress`: right-to-left walk, trusted entries skipped, a non-address stops the walk, `RemoteAddr` untouched (Rules 3) | TRUE | `middleware/ratelimit.go#clientFor` | Rebuilder detail: entries may carry a port or brackets and addresses are unmapped (`::ffff:1.2.3.4` is `1.2.3.4`); only `X-Forwarded-For` is read |
| 4 | `jsonRecoverer` (Rules 4) | TRUE | `server/recover.go#jsonRecoverer` | none |
| 5 | `requestLogger` fields (Rules 5) | TRUE | `server/server.go#requestLogger` | none |
| 6 | `securityHeaders` values; `no-store` on `/api/`, `/oauth/`, `/mcp` (Rules 6) | TRUE | `server/security_headers.go#securityHeaders`, `#noStorePath` | The default CSP string is not given here; fine if [[headers-and-csp]] holds it |
| 7 | Origin guard rule and the one SAML exemption (Rules 7) | TRUE | `server/origin_guard.go#originGuard.refuses`; `server/mcp_origin.go#originPolicy.allows` | Rebuilder detail: two `Origin` headers, or an unusable `BASE_URL`, refuse every request that carries `Origin` |
| 8 | `reputationDeadline` (Rules 8) | TRUE | `server/reputation.go#reputationDeadline` | none |
| 9 | Authenticators act only when no actor is set; a failed credential attaches nothing (Rules 9) | TRUE | `middleware/auth.go#APIKeyAuth`, `#BearerAuth` | none |
| 10 | `SessionAuth` steps aside for `ApiKey ` and `Bearer `; other schemes do not stop it; expired pending session deleted (Rules 10) | TRUE | `middleware/auth.go#hasExplicitCredential`, `#SessionAuth` | none |
| 11 | `APIKeyAuth` refusals, actor shape, `last_used_at` at most once per 5 minutes (Rules 11) | TRUE | `middleware/auth.go#APIKeyAuth`, `apiKeyUsedGranularity` | none |
| 12 | `BearerAuth` "refuses a token whose secret version is not the client's current one" (Rules 12) | IMPRECISE | `middleware/auth.go#BearerAuth`: the refusal is `claims.SecretVersion != "" && claims.SecretVersion != auth.SecretVersion(c)`. A token with no secret-version claim is accepted until it expires (comment: owner decision D16) | Old: `refuses a token whose secret version is not the client's current one`. New: `refuses a token that names a secret version other than the client's current one (a token that names none predates the claim and is accepted until it expires)` |
| 13 | `ActorLimit`: keys `actor:user:<id>:session` and `:machine`, default 300, 0 off, 429 with `Retry-After`, pending sessions uncounted, unreadable counter 500 (Rules 13) | TRUE | `middleware/actorlimit.go#ActorLimit`, `#actorBucket`; limiter named `actor` in `server/server.go#New`; `ratelimit/ratelimit.go` `storeKey` | none |
| 14 | `Provenance` doors; innermost stamp wins (Rules 14) | TRUE | `middleware/provenance.go#provenanceOf`; `server/routes.go#Server.guestRouter`; `mcp/server.go#requestActor` | Say where the `mcp` re-stamp happens: in the MCP handler's context function (`requestActor`), not in `ProtectMCP` |
| 15 | 404 `no_such_route`, 405 `method_not_allowed` with one `Allow` line per method (Rules 15) | TRUE | `server/server.go#apiNotFound`, `#Server.methodNotAllowed` | none |
| 16 | Sub-router gates (Rules 16) | TRUE | `server/routes.go` `ticketRouter`, `guestRouter`, `connectRouter`, `groupsRouter`, `adminRouter`, `meRouter`, `authRouter` | none |
| 17 | `RequireRole` 401 and 403; "runs before `RequireMFA` everywhere" (Rules 17) | TRUE | Every group that uses `RequireMFA` has a `RequireRole` before it (`buildRouter`, `ticketRouter`, `adminRouter`, `groupsRouter`, `meRouter`, `connectRouter`, `ProtectMCP`) | Narrower `RequireRole(admin, staff)` checks also run after `RequireMFA` in `ticketRouter` and `meRouter`; "a `RequireRole` precedes every `RequireMFA`" is the accurate wording |
| 18 | `RequireMFA` answers (Rules 18) | TRUE | `middleware/auth.go#RequireMFA` | none |
| 19 | `RequireResource` read for GET and HEAD, write otherwise, machines only, 403 `insufficient_scope` (Rules 19) | TRUE | `middleware/auth.go#RequireResource`, `#RequireScope` | none |
| 20 | `DenyMachineCredentials`, `RequireRecentAuth`, `RequirePasswordCurrent` answers (Rules 20) | TRUE | `middleware/auth.go`, `middleware/reauth.go#RecentAuthOrRefuse` | Missing: all three answer `401 unauthorized` to no actor (the first two), and `RequireRecentAuth` answers `403 session_required` to a machine |
| 21 | `BuildViewer` after the gates that can refuse; failure is 500 (Rules 21) | TRUE | `middleware/viewer.go#BuildViewer`; order in `ticketRouter` | `requireTicketAccess` and the nested role gates run after it (they need the viewer); say "after the role, MFA and scope gates" |
| 22 | `requireTicketAccess` (Rules 22) | TRUE | `server/ticket_access.go#Server.requireTicketAccess` | none |
| 23 | M1 to M17 (Rules 23) | TRUE | see above | none |
| 24 | `mcpEnabled` 404 `not_found`, 500 on an unreadable setting (Rules 24) | TRUE | `server/server.go#Server.mcpEnabled` | none |
| 25 | `ConnectionAuth` only on MCP; challenge on a 401 when connections are on (Rules 25) | TRUE | `ProtectMCP`; `server/mcp_challenge.go#Server.mcpChallenge` | none |
| 26 | MCP body cap 1 MiB, transports, SSE message ownership (Rules 26) | TRUE | `mcp/server.go#Server.Handler`, `MaxRequestBody = 1 << 20`, `#limitBody` | none |
| 27 | OAuth router order, no origin guard, no authenticator, OAuth error shape (Rules 27) | TRUE | see above | The cited test proves only that CORS is not on `/mcp`; it does not pin the order |
| 28 | SPA handler (Rules 28) | TRUE | `server/spa.go#SPAHandler.ServeHTTP`, `#serveShell` | Its 404 is Go's plain-text `http.NotFound` |
| 29 | `decodeJSON` refusals; four routes read an empty body as `{}` (Rules 29) | TRUE | `server/respond.go#readJSON`, `#refuseJSON`; four callers of `decodeOptionalJSON`: `handleUpdateTicket`, `handleResolveTicket`, `handleGuestResend`, `handleRevokeMySessions` | none |
| 30 | `InTx` "writes one outbox row per channel for each collected event ... commits, and then wakes the outbox worker" (Rules 30) | IMPRECISE | `database/txrunner/txrunner.go#Runner.enqueue` skips a channel when `notification.Carries(ch, ev)` is false, and `runOnce` wakes only when at least one row was queued. Three channels are configured (`email`, `webhook`, `verification`); a ticket event never gets a `verification` row | Old: `writes one outbox row per channel for each collected event`. New: `writes, for each collected event, one outbox row for each configured channel that carries that event (notification.Carries)`; and `wakes the outbox worker if it queued anything` |
| 31 | `InTx` re-runs the whole callback on deadlock or serialization failure with a fresh collector (Rules 31) | TRUE | `database/dbretry/dbretry.go#Do`, `#IsRetryable` (`40P01`, `40001`); `runOnce` builds a new `Changes` | Missing numbers: 3 attempts in all, with a pause of 10 ms plus up to 40 ms random between them |
| 32 | "every refusal on every chain uses the same envelope `{"error":{"code":...,"message":...}}`" (Rules 32) | **WRONG** | Contradicts rule 27. The OAuth router answers with `oauthError` in the OAuth shape, and the SPA handler answers its 404 with plain text. DESIGN.md limits the statement to `/api/` and `/mcp` ("Every HTTP-level refusal under `/api/` and `/mcp` ... is the same JSON envelope") | Old: `every refusal on every chain uses the same envelope`. New: `every HTTP-level refusal on the /api/ and /mcp chains uses the same envelope`; add that the OAuth router uses the OAuth error shape and the SPA handler a plain 404 |
| 33 | "Every write's audit entry carries the provenance stamped by A12 or M16" (Events and audit) | IMPRECISE | A guest write carries the `guest` re-stamp from `guestRouter`, and an MCP write carries `mcp`, set by `mcp/server.go#requestActor` over what M16 stamped. Rule 14 says this correctly; this sentence drops it | New: `Every write's audit entry carries the provenance stamped by A12 or M16, as re-stamped by the guest router or the MCP handler (rule 14).` |

Security notes (all three checked, all TRUE): the origin guard precedes authentication in both chains; chi `RealIP` is not installed (comment and code in `buildRouter`); `ProtectMCP` exists because the handler sits on the root mux (its doc comment).

## Gaps a rebuilder would have to guess

1. The retry count and pause of `InTx` (claim 31).
2. `GET /health` is inside the API chain, so it passes A1 to A12, including the authenticators when a credential is sent.
3. Gates used by the router that the note never names: `requireSignedInOrGuestsEnabled`, `catalogueScope`, `requirePasskeys`, `RequireMFAOrPasswordChange`, `GuestAuth`, and the direct `RequireScope(tickets:read)` on webhook redelivery. Acceptable if [[route-map]] carries them per route; rule 16 should say the list is not complete.
4. The public `/api/v1` routes that have no gate at all (`/site`, `/logo`, `/branding/...`, `/setup/status`, `/setup`).
5. `RequireMFA` with no actor answers `403 mfa_required`; that is why `RequireRole` must come first. The note gives the consequence but not this fact.
6. In the PATCH example the handler calls `requireUserIdentity` after decoding, and `Service.Update` validates the status and the classification before it opens the transaction. Neither is in the sequence diagram.
7. `http.Server` timeouts apply to every chain; the note should point to [[runtime-and-processes]] for them.

## Diagram check

- Flowchart of the four chains: matches the code in every position.
- Sequence diagram: the calls and their order match `handleUpdateTicket`, `Service.Update` and `Runner.runOnce` (`ValidatePatch(viewer, id, patch)`, then `Update(id, patch, actor)`; BEGIN, callback, outbox insert, COMMIT, wake; then `recordResolvedAfterStatus` and a re-read). Add `requireUserIdentity` (gap 6) and change `INSERT outbox rows` to say "for the channels that carry the event".

## Required fixes

1. Rules 32 (claim 32).
2. Rules 12 (claim 12).
3. Rules 30 (claim 30).
4. Events and audit sentence (claim 33).
5. Rules 31: add the attempt count and pause.

## Open questions in the note

Both are real. DESIGN.md, section "One request policy", says "exactly three routes" and names them; the code has a fourth caller of `decodeOptionalJSON`. The two chains do order `securityHeaders` differently and `/mcp` has no `reputationDeadline`.

## What I could not check

- I ran no test. The cited tests exist and their names match their subjects; `TestRootMux_Paths` and `TestOAuthCORS_NotOnTheRealMCPChain` were opened.
- `ConnectionAuth`'s reads of `oauth_tokens` and `oauth_grants` (Data table) were not traced into the store.

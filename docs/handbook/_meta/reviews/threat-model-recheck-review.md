---
title: Threat model recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Threat model recheck review

Second-pass accuracy review of [[threat-model]] at the pinned commit, after the note failed the first review ([[threat-model-review]]). Reviewer: Fable. Zero-tolerance note: every one of the 27 numbered rules was read against the code again, every first-round finding was re-traced, and the four abuse-case tests that changed were opened. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 50 claims checked: 48 true, 0 wrong, 2 imprecise, 0 unverifiable. Both first-round wrong claims (the trust-boundary diagram and abuse case A6) are fixed and true, and so are all nine imprecise ones. Two small imprecisions remain, both in text added by the rewrite: what `mcpChallenge` does (rule 3) and the single-page app being called "static files".

## First-round findings, re-verified

Paths are under `backend/internal/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Diagram and caption | WRONG: every arrow into the process crosses the origin guard | Diagram has an OAuth router node and a single-page app node outside the guard; the caption states the SAML exemption and that the two sit outside by design | FIXED, TRUE | `server/oauth_server.go#Server.OAuthHandler` (no origin guard); `server/spa.go#NewSPAHandler` (`securityHeaders` only); `server/origin_guard.go#originGuard.refuses` first branch |
| A6 | WRONG: the named test never calls the MFA verify route | `handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget` | FIXED, TRUE | The test posts `/api/v1/auth/local/mfa/verify` six times from a key and requires 403 each time |
| Rule 1 | IMPRECISE: no SAML exemption; only two `Sec-Fetch-Site` values named | States the exemption, `/health`, and "anything but `same-origin` or `none`" | FIXED, TRUE | `originGuard.refuses`: `v != "same-origin" && v != "none"`; `null` fails `canonicalOrigin` |
| Rule 10 | IMPRECISE (citation) | Cites the two parity tests | FIXED | `parity_rest_test.go#TestParityMatrix_REST`, `parity_mcp_test.go#TestParityMatrix_MCPGolden` |
| Rule 11 | IMPRECISE: "the only permission source" | "the one statement"; names `RequireRole`, `capability.Require` and `ticket.CanView` as enforcers, and that Own, InScope and Gated cells pass through | FIXED, TRUE | `domain/capability/capability.go#RequireWith`: `case Yes, Own, InScope, Gated: return nil`; `SessionOnly` refuses a machine with `ErrSessionRequired` |
| Rule 13 | IMPRECISE (incomplete) | Full class from DESIGN; own-access removals do not ask; administrator deletes do; the webhook handler asks for some requests | FIXED, TRUE | `server/routes.go`: no `RequireRecentAuth` on `DELETE /me/api-keys/{id}`, `DELETE /me/connections...`, `POST /me/sessions/revoke`; present on `DELETE /me/passkeys/{id}` and the administrator's passkey and connection deletes; `handler_admin_credentials.go#Server.handleUpdateWebhook` calls `RecentAuthOrRefuse` when `repoints || turnsOn` |
| Rule 14 | IMPRECISE: which keys go | "on a disable or a delete every key goes; on a role change, the keys the new role could not hold" | FIXED, TRUE | `database/userstore/userstore.go`: `DeleteAllAPIKeysForUser` for disable and delete, `RevokeAPIKeysOutsideScopes` for a role change |
| Rule 26 | IMPRECISE (citation) | Says the middleware only stamps and the fill is in the audit store; cites the audit store | FIXED, TRUE | `database/auditstore/auditstore.go#Store.Create` reads `audit.ProvenanceFrom(ctx)` when the entry names no door. The cited symbol `ProvenanceFromContext` is the helper for the one statement that audits inside another; `Store.Create` would be the better symbol |
| A7 | IMPRECISE | Names `TestRoutes_AlwaysAskForAFreshProof` first | FIXED, TRUE | The test table holds `POST /api/v1/admin/api-keys` and `POST /api/v1/me/api-keys` and requires `403 reauth_required` from a stale session |
| A18 | IMPRECISE | Adds `handler_oidc_test.go#TestOIDCCallback_DoesNotLinkOntoAdmin` | FIXED, TRUE | The test exists and its comment says it pins the administrator case |
| A22 | no test named | `handler_connect_test.go#TestConsent_OtherBrowserRefused` | FIXED, TRUE | The test calls request, approve and deny with no binding cookie and requires `403 request_other_browser` |
| Boundary table row 1 | IMPRECISE | States the exemption and what is outside | FIXED, TRUE | as rule 1 |

## Rules, all 27 re-read

| # | Verdict | Evidence (for rules whose text changed, or that I traced afresh) |
|---|---|---|
| 1 | TRUE | above |
| 2 | TRUE | `server/mcp_origin.go#originPolicy.allows`: `p.want == ""` refuses every request that carries `Origin` |
| 3 | IMPRECISE | Order is right (first review re-derived it; unchanged). New text: "`mcpChallenge` (which adds the `WWW-Authenticate` challenge to the `401` a caller with no actor receives)". `server/mcp_challenge.go#Server.mcpChallenge` sets the header only when MCP connections are effective and `BASE_URL` yields an issuer: `if issuer, ok := Issuer(s.cfg.BaseURL); on && ok`. With connections off there is no challenge. It also answers 500 when the switch cannot be read |
| 4 | TRUE | `securityHeaders` is installed in `buildRouter`, `ProtectMCP`, `OAuthHandler` and `NewSPAHandler` |
| 5, 6 | TRUE | `middleware/auth.go#RequireResource` (GET and HEAD read, everything else write), `#RequireScope` (a session passes; a machine without the scope is `403 insufficient_scope`) |
| 7 | TRUE | `route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`: "Every route has a row and every row a route" |
| 8 | TRUE | `routes.go#Server.adminRouter`: `DenyMachineCredentials` on user writes, group member and scope writes, settings `PATCH`, logo and icon routes, SAML and OIDC `PUT`, API key and OAuth client creation; `authRouter`: on `/local/mfa/verify` |
| 9 | TRUE | `server/ticket_access.go`; `mcp/server.go` checks `ticket.CanView`; `handler_guest.go` reads `authmw.GuestTicketID` |
| 10, 11, 12 | TRUE | above. Rule 12's `src:` citation (`RequireWith`) is the table reader, not the harness; the two tests are the real support |
| 13, 14 | TRUE | above |
| 15 | TRUE | `middleware/actorlimit.go`; every limiter is built with `ratelimit.New(s.rateStore, ...)` in `server/server.go` and `server/connections.go`, and the store is `ratelimitstore` |
| 16 | TRUE | `middleware/ratelimit.go#clientFor` |
| 17 | TRUE (new detail) | `server/handler_attachments.go#Server.handleDownloadAttachment`: refuses when `dest != "" && dest != "document" && dest != "empty"` with `403 not_downloadable`; sets `application/octet-stream`, `Content-Disposition`, `Vary: Sec-Fetch-Dest`, `Cache-Control: private, no-cache` |
| 18 | TRUE | `antivirus/antivirus.go#Scanner.Scan`: "Every error path returns Unavailable. None returns Clean." |
| 19 | TRUE | `safehttp/safehttp.go`: `guardedDial` checks every resolved address and dials `ips[0]`; `CheckRedirect` returns `http.ErrUseLastResponse`; the transport sets no `Proxy` |
| 20 | TRUE | `adminRouter`: `DenyMachineCredentials` on webhook `POST /` and `PATCH /{id}` (delete is not session-only, and the rule does not claim it) |
| 21 | TRUE | `server/notify/format.go#summarize` forces `internal = true` for `EventTicketNoteAdded` |
| 22 | TRUE | `mcp/untrusted.go#wrapUntrusted` |
| 23 | TRUE | `mcp/server.go#sseSessionIDs.ownedBy` compares the stream's owner with `ownerOf(actor)` |
| 24 | TRUE | `maxJSONBody = 1 << 20`; `MaxRequestBody` |
| 25 | TRUE (now traced) | `frontend/src/lib/markdownAllowList.ts`: `ALLOWED_PROTOCOLS = ['http', 'https', 'mailto']` |
| 26 | TRUE | above |
| 27 | TRUE | `domain/viewer/viewer.go#KindOfRole` falls through to `Requester`; `middleware/viewer.go#BuildViewer` answers 500 when the viewer cannot be built |

## Other claims sampled

| Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|
| Single-page app: "static files" (diagram node), "none (static files)" (entry points) | IMPRECISE | The handler serves embedded files, but for every shell request it also reads the site name and the icon from the database to rewrite the head block (`server/handler_site_icon.go#Server.ShellHead`, with a 750 ms budget because "they run on every page load, bots' included"). So an anonymous request to any non-API path reaches Postgres. The node has no edge to the data zone | See required fix 2 |
| Guest REST paths: `/guest/ticket`, `/replies`, `/follow-up`, `/attachments` behind the guest link; submit, resend and `GET /guest/fields` without it (entry points) | TRUE | `routes.go#Server.guestRouter` | none |
| Guest routes answer 404 while guest submission is off (entry points) | TRUE | `handler_guest.go`: `GuestSubmissionEnabled` is checked in each handler | none |
| Console commands `unlock`, `reset-factors`, `prepare-reply-search`; audited with door `cli` (entry points, actors) | TRUE | `cmd/server/args.go`; `unlock.go` and `resetfactors.go` stamp `audit.ViaCLI` | none |
| An MCP connection carries `tickets:*` scopes only (actors) | TRUE | `domain/connection/rules.go#Grantable` | none |
| Consent: binding cookie plus a session to approve (entry points) | TRUE | `routes.go#Server.connectRouter` | none |
| Webhook create asks for a fresh proof; reapprove too (rule 13 context) | TRUE | `adminRouter` | none |
| Diagram edges into the guard: browser, sibling origin, script, assistant, guest, and the IdP post marked "POST saml/acs only" | TRUE | The post does enter the guard's function and is let through by its first branch; the caption says so | none |
| Diagram: browser, assistant and script reach the OAuth router; the OAuth router reaches the domain | TRUE | `rootmux.go#NewRootMux`; the OAuth handlers call the connection service | none |
| STRIDE "27 of 73 keys need step-up" | not re-counted | The first review counted it in `domain/admin/settings.go` | none |

The 18 abuse-case rows whose test did not change were opened in the first review and were not opened again.

## Single enforcement point claims

Unchanged from the first review, and the note now says where the origin guard is not installed and where the MCP tools and the guest routes make their own ticket check.

## Gaps a rebuilder would have to guess

1. When the MCP 401 carries a `WWW-Authenticate` challenge (rule 3).
2. That the single-page app handler reads the database (above).

## Diagram check

One flowchart, 21 nodes. Zones, the two new nodes and every edge match the code, with the one omission above: the single-page app node has no edge to Postgres although the shell reads settings and the icon.

## Required fixes

1. Rule 3. Old: `then mcpChallenge (which adds the WWW-Authenticate challenge to the 401 a caller with no actor receives)`. New: `then mcpChallenge (which, while MCP connections are on and BASE_URL yields an issuer, adds the WWW-Authenticate challenge to the 401 a caller with no actor receives)`.
2. Diagram and entry points. Node, old: `SPAH[Single-page app: static files]`. New: `SPAH[Single-page app: embedded files and the page shell]`, with an edge `SPAH --> PG`. Entry points row, old: `none (static files)`. New: `none (embedded files; the shell reads the site name and icon from the database on each load)`.
3. Rule 26 (optional): cite `backend/internal/database/auditstore/auditstore.go#Store.Create`, which does the fill, beside `ProvenanceFromContext`.

## The note's open questions

All three are real. The second (the administrator's deletes ask for a fresh proof although DESIGN says removals of someone else's access never ask) matches `adminRouter`.

## What I could not check

- I ran no test of the server package.
- The 18 unchanged abuse-case tests and the STRIDE count, which rest on the first review.
- The linked notes that are still planned.

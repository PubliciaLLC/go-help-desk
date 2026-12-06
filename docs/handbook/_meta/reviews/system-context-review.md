---
title: System context review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# System context review

Accuracy review of [[system-context]] at the pinned commit. Reviewer: Fable. The note was not edited.

## Summary verdict

**FAIL (narrowly).** 20 claims checked: 17 true, 2 wrong, 1 imprecise, 0 unverifiable. Three of 20 (15%) is over the 10% line, and two wrong is over the protocol's "at most 1 wrong". Both wrong claims are one-sentence overstatements ("never", "every") and the fixes below are small. Everything about the root dispatch, the outbound parties and the containers is correct.

## Claims

Evidence is given as `file#symbol`; all paths are under `backend/` unless they start with `docker/`.

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | One port, default 8080; `/api/` and `/health` to the API router, `/mcp` and `/mcp/` to MCP, `/.well-known/` and `/oauth/` to OAuth, the rest to the SPA (Rules 1) | TRUE | `internal/server/rootmux.go#NewRootMux` registers exactly these seven patterns; `internal/config/config.go#Config.HTTPPort` default 8080 | none |
| 2 | Plain HTTP only; HTTPS known only from `BASE_URL` (Rules 2) | TRUE | `cmd/server/main.go#run` calls `ListenAndServe`; `security_headers.go#securityHeaders` and the session options use `auth.SecureCookies(cfg.BaseURL)` | none |
| 3 | Migrations run from embedded files before the pool opens (Rules 3) | TRUE | `run` calls `database.MigrateReport` then `database.New`; `migrate.go#MigrateReport` reads `migrationsFS` through `iofs` | none |
| 4 | The API refuses a request whose `Origin` is not `BASE_URL`'s origin (Rules 4) | TRUE | `internal/server/mcp_origin.go#originPolicy.allows`; `origin_guard.go#originGuard.refuses` | Say "an `Origin` header that is present and is not ..."; a request with no `Origin` passes |
| 5 | `/mcp` Streamable HTTP, stateless; `/mcp/sse` and `/mcp/message` SSE; same authentication as `/api/` plus connection tokens (Rules 5) | TRUE | `internal/mcp/server.go#Server.Handler` (`noSessions`, `WithDisableStreaming(true)`); `server.go#Server.ProtectMCP` | none |
| 6 | Six OAuth endpoints at the root; no session cookie read; CORS for any origin except authorize (Rules 6) | TRUE | `oauth_server.go#Server.OAuthHandler`, `#oauthCORS` | Rebuilder gap: three more discovery paths exist (`/.well-known/oauth-protected-resource/mcp`, `/mcp/`, `/mcp/sse`) |
| 7 | "mail is never sent on the request, only by the outbox worker" (Rules 7) | **WRONG** | `POST /api/v1/admin/email-templates/{name}/test` sends synchronously: `handler_admin_email_templates.go#Server.handleTestEmailTemplate` calls `s.templateMailer.SendTest`, which is `notify/email.go#EmailDispatcher.SendTest` and calls `sendMessage` on the request. `main.go#run` wires it with `server.WithEmailTemplates(emailTemplates, emailDisp)` | See required fixes 1 |
| 8 | Scanning only when an address is set; saved `attachment_scan_address` wins over `CLAMAV_ADDR`; `tcp://host:port` or `unix:///path` (Rules 8) | TRUE | `main.go#emitScanWarning` (setting first, then env); `antivirus/antivirus.go#New` doc and body | none |
| 9 | Up to four reputation services: CIRCL, VirusTotal, MetaDefender, PolySwarm (Rules 9) | TRUE | `internal/reputation/circl.go`, `virustotal.go`, `metadefender.go`, `polyswarm.go` base URLs | none |
| 10 | Webhooks are sent by the outbox worker through the SSRF-guarded client (Rules 10) | TRUE | `notify/webhook.go#NewWebhookDispatcher` uses `safehttp.Client(10 * time.Second)`; `main.go#run` gives it `WithQueue`; `#WebhookDispatcher.Redeliver` enqueues, it does not post | none |
| 11 | SAML metadata fetched at start, on save and hourly; IdPs return to `/api/v1/auth/saml/acs` and `/api/v1/auth/oidc/callback` (Rules 11) | TRUE | `run` calls `srv.InitSAML`, hourly ticker calls `srv.RefreshSAML`; `routes.go#Server.authRouter` has `POST /saml/acs`, `GET /oidc/callback` | none |
| 12 | Update check at most once per seven days, only while `update_check_enabled` (Rules 12) | TRUE | `updatecheck/updatecheck.go#Interval` = `7 * 24 * time.Hour`; `#Checker.Check` | none |
| 13 | `/mcp` without the slash answers "401 without credentials", cited to `TestRootMux_Paths` (Edge cases 1) | IMPRECISE (citation) | The fact is true (both patterns registered). The cited test mounts a stub handler and asserts `200` for `/mcp`; it proves "no 307", not "401". The 401 is pinned by `internal/server/handler_mcp_test.go#TestProtectMCP_UnauthenticatedSaysUnauthorized` | Add that test as a second citation, or drop "(401 without credentials)" from the sentence the first test supports |
| 14 | A path under `/api/`, `/mcp/`, `/oauth/`, `/.well-known/` reaching the SPA handler is 404 (Edge cases 2) | TRUE | `spa.go#SPAHandler.ServeHTTP` first branch | State that this 404 is Go's plain-text `404 page not found`, not the JSON envelope |
| 15 | No scanner address: uploads accepted unscanned, WARN at every start (Edge cases 3) | TRUE | `main.go#emitScanWarning` | none |
| 16 | `GET /health` answers `200 {"status":"ok"}` without touching the database (Interfaces) | TRUE (handler); note | `server.go#Server.handleHealth`. But `/health` is on the API router, so A8 to A11 still run: a request that carries a session cookie or a key does read the database before the handler | Say "the handler touches no database; a credential on the request is still looked up by the chain" |
| 17 | "Every inbound surface but the OAuth router sits behind the origin guard" (Security notes) | **WRONG** | The SPA handler is an inbound surface and has only `securityHeaders`: `spa.go#NewSPAHandler` returns `securityHeaders(baseURL)(s)`. The origin guard is installed in `buildRouter` and `ProtectMCP` only | See required fixes 2 |
| 18 | Outbound webhook calls go through the SSRF guard (Security notes) | TRUE | as claim 10; `notify/webhook.go` maps `safehttp.ErrBlockedAddress` | none |
| 19 | In compose, ClamAV is on its own network and cannot reach the database (Security notes) | TRUE | `docker/docker-compose.yml` lines 1 to 5, `clamav` on `antivirus` only, `db` on `backend` only | none |
| 20 | 46 tables; `ATTACHMENT_DIR` default `/data/attachments` (Data) | TRUE | 46 distinct `CREATE TABLE` names in the up migrations (plus `schema_migrations`); `config.go` default | none |

## Gaps a rebuilder would have to guess

1. The old client-credentials token endpoint is under the API router (`POST /api/v1/auth/oauth/token`), not at the root. The note lists only the root `/oauth/*` endpoints, so a reader may think all OAuth lives there.
2. The server makes HTTPS POSTs to an OIDC IdP (code exchange: `domain/auth/oidc.go#OIDCProvider.Exchange`). Rule 11 and the diagram say only "metadata, discovery, keys".
3. Timeouts on outbound calls are not stated anywhere in the note (webhook client 10 s, update check 10 s, SMTP 20 s dial and 20 s connection). Acceptable if [[ssrf-and-outbound]] holds them; say so.
4. Which outbound calls are SSRF-guarded: only webhooks. SAML metadata, OIDC discovery, reputation and the release feed use ordinary clients. The note should say this in one line so a rebuilder does not assume all are guarded.
5. The SPA handler's 404 for refused prefixes is plain text (claim 14).

## Diagram check

- C4 level 1: parties and directions match the code. Two label problems: "HTTPS POST" to webhook targets (the note does not say whether `http://` hook URLs are accepted; check `safehttp.ValidateURL` and state it), and the IdP edge omits the OIDC code exchange (gap 2). Add a note that the test-mail route also reaches SMTP from a request.
- C4 level 2: correct. `workers --> stores` is a simplification (the sweeps call domain services, which call stores); harmless at this level.

## Required fixes

1. Rules 7. Old: `mail is never sent on the request, only by the outbox worker.` New: `Notification mail is never sent on the request, only by the outbox worker. The one exception is the administrator's template test (POST /api/v1/admin/email-templates/{name}/test), which sends one mail to the caller's own address synchronously.` Add a citation to `backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate`.
2. Security notes, first bullet. Old: `Every inbound surface but the OAuth router sits behind the origin guard; the OAuth router reads no cookie, so a foreign origin can borrow nothing there.` New: `The API router and the MCP chain sit behind the origin guard. The OAuth router and the SPA handler do not: the OAuth router reads no cookie, so a foreign origin can borrow nothing there, and the SPA handler serves only public static files.`
3. Edge cases 1: add the second test citation (claim 13).
4. Rules 11 and the level 1 diagram: add the OIDC code exchange.

## What I could not check

- Glossary anchors and the linked notes ([[threat-model]], [[route-map]] and others) are planned or outside my set; I did not verify that they hold what this note defers to them.
- I ran no test for this note; every verdict is from reading the code at the pinned commit.

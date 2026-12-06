---
title: System context recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# System context recheck review

Second-pass accuracy review of [[system-context]] at the pinned commit, after the note failed the first review ([[system-context-review]]). Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS.** 26 claims checked: 26 true, 0 wrong, 0 imprecise, 0 unverifiable. Every first-round finding is fixed, and each fix was re-traced to the code and is true. No new error was introduced by the rewrite.

## First-round findings, re-verified

Paths are under `backend/` unless they start with `docker/`.

| First-round # | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| 7 | WRONG: "mail is never sent on the request" | Rule 7 limits the statement to notification mail and names the administrator's template test as the one synchronous send, to the caller's own address | FIXED, TRUE | `internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate` reads the actor's own user row and calls the template mailer on the request; route `POST /api/v1/admin/email-templates/{name}/test` |
| 17 | WRONG: "every inbound surface but the OAuth router sits behind the origin guard" | Security notes say the API router and the MCP chain have the guard; the OAuth router and the SPA handler do not | FIXED, TRUE | `internal/server/server.go#Server.buildRouter` and `#Server.ProtectMCP` install `s.origin.wrap`; `internal/server/oauth_server.go#Server.OAuthHandler` and `internal/server/spa.go#NewSPAHandler` do not |
| 13 | IMPRECISE: the 401 cited to a test that asserts 200 | Edge case 1 adds `TestProtectMCP_UnauthenticatedSaysUnauthorized` | FIXED, TRUE | That test sends an unauthenticated `GET /mcp/sse` and requires 401 |
| 4 (advice) | "Origin present and not BASE_URL" | Rule 4 says so, and that a request with no `Origin` passes this check | TRUE | `internal/server/mcp_origin.go#originPolicy.allows` |
| gap 1 | client-credentials token endpoint not named | Rule 6: `POST /api/v1/auth/oauth/token` on the API router | TRUE | `internal/server/routes.go#Server.authRouter` line `r.Post("/oauth/token", s.handleOAuthToken)` |
| gap 2 | OIDC code exchange missing | Rule 11 and the level 1 diagram name it | TRUE | `internal/domain/auth/oidc.go#OIDCProvider.Exchange` |
| gaps 3, 4 | outbound timeouts and which calls are SSRF-guarded | Security notes, second bullet | TRUE | See new claims 9 to 15 |
| gap 5 | plain-text 404 from the SPA handler | Edge case 2 | TRUE | `internal/server/spa.go#SPAHandler.ServeHTTP` calls `http.NotFound` |

## New claims sampled (not checked in the first round, or text that changed)

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | The protected-resource metadata is also served at `/.well-known/oauth-protected-resource/mcp`, `/mcp/` and `/mcp/sse` (Rule 6) | TRUE | `oauth_server.go#Server.OAuthHandler`: four `r.Get` lines for `handleProtectedResource` with `""`, `"/mcp"`, `"/mcp/"`, `"/mcp/sse"` |
| 2 | Six root OAuth endpoints (Rule 6) | TRUE | Same function: two discovery GETs, `POST /oauth/register`, `GET` authorize, `POST /oauth/token`, `POST /oauth/revoke` |
| 3 | Webhook URLs are `http://` or `https://` (Rule 10, diagram label) | TRUE | `internal/safehttp/safehttp.go#ValidateURLContext`: any other scheme is refused |
| 4 | The URL is checked with `safehttp.ValidateURL` on create and on update (Rule 10) | TRUE | `internal/server/handler_admin_credentials.go#Server.handleCreateWebhook` and `#Server.handleUpdateWebhook` are the only two callers |
| 5 | `GET /health` sits on the `/api/` chain, so a credential on it is still looked up (Interfaces) | TRUE | `buildRouter` registers `/health` after the twelve `r.Use` calls; `handleHealth` itself only writes `{"status":"ok"}` |
| 6 | The SPA shell's head block carries the site name and icon (Security notes) | TRUE | `internal/server/handler_site_icon.go#Server.ShellHead` reads the names and the icon, with a 750 ms budget |
| 7 | "No other outbound call" uses the SSRF guard (Security notes) | TRUE | The only non-test uses of `safehttp.Client` are in `internal/server/notify/webhook.go`; SAML (`domain/auth/saml.go`), OIDC (`domain/auth/oidc.go`), reputation (`reputation/client.go`) and the update check build plain `http.Client` values |
| 8 | Reputation calls are HTTPS GET (diagram) | TRUE | `internal/reputation/client.go` builds every request with `http.MethodGet` |
| 9 | Webhook timeout 10 s | TRUE | `notify/webhook.go`: `safehttp.Client(10 * time.Second)` |
| 10 | Release feed timeout 10 s | TRUE | `updatecheck/updatecheck.go#DefaultTimeout` |
| 11 | SAML metadata 15 s | TRUE | `domain/auth/saml.go#metadataFetchTimeout` |
| 12 | OIDC discovery 15 s | TRUE | `domain/auth/oidc.go` `oidcFetchTimeout = 15 * time.Second` (also bounds the code exchange) |
| 13 | CIRCL 3 s | TRUE | `reputation/circl.go#clTimeout` |
| 14 | Other reputation calls 15 s | TRUE | `reputation/client.go`: `Timeout: 15 * time.Second` |
| 15 | SMTP 20 s | TRUE | `server/notify/email.go#smtpTimeout` |
| 16 | ClamAV on its own compose network, cited to line 4 (Security notes) | TRUE | `docker/docker-compose.yml` line 4 is `antivirus:`; `db` is on `backend` only, `clamav` on `antivirus` only, the app on both |
| 17 | `BASE_URL` is also the passkey relying party and the MCP issuer (Configuration) | TRUE | `internal/domain/webauthn/service.go` sets `RPID` and `RPOrigins` from it; `cmd/server/main.go` derives `server.Issuer(cfg.BaseURL)` for the connection service |
| 18 | Settings `mcp_enabled`, `update_check_enabled`, `attachment_scan_address` exist under those names (Configuration) | TRUE | `internal/domain/admin/settings.go` constants `KeyMCPEnabled`, `KeyUpdateCheckEnabled`, `KeyAttachmentScanAddress` |

## Gaps a rebuilder would have to guess

None material. Two small points, neither an error:

1. The level 1 diagram labels the identity-provider edge "HTTPS". SAML metadata is fetched through `fetchIdPMetadata`, which takes an `httpsOnly` flag; the note does not say when plain HTTP is allowed. That belongs to the SAML chapter.
2. Edge case 1's second test asks `/mcp/sse`, not `/mcp`. Together with `TestRootMux_Paths` it supports the sentence.

## Diagram check

- C4 level 1: every party and direction matches the code. The two first-round label problems are fixed ("HTTP or HTTPS POST" to webhook targets; the IdP edge names the code exchange; the SMTP edge names the test mail).
- C4 level 2: unchanged and correct. `workers --> stores` remains a simplification.

## Required fixes

None.

## What I could not check

- The linked notes that are still planned ([[route-map]], [[ssrf-and-outbound]] and others).
- I ran no test for this note; every verdict is from reading the code at the pinned commit.

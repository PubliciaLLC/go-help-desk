---
title: Threat model review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Threat model review

Accuracy review of [[threat-model]] at the pinned commit. Reviewer: Fable. Zero-tolerance note: every numbered rule, every abuse case's pinning test and every "single enforcement point" claim was checked. The note was not edited.

## Summary verdict

**FAIL.** 62 claims checked: 51 true, 2 wrong, 9 imprecise, 0 unverifiable. A zero-tolerance note passes with 0 wrong. The two wrong claims are (1) the trust-boundary diagram and its caption, which put the origin guard in front of every request into the process when the OAuth router, the SPA and the SAML ACS post do not pass it, and (2) abuse case A6, whose named test does not touch second-factor verification. Every cited test exists in the cited file (the checker confirms this; I also opened each abuse-case test). The controls themselves are all where the note says they are; the errors are in "every", in one diagram and in which test pins what.

## Claims

Paths are under `backend/internal/` unless shown in full.

### Rules (27)

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Origin guard on every `/api/` request and every MCP route, before authentication; `Origin` must equal `BASE_URL`'s origin; unsafe method with `Sec-Fetch-Site` `cross-site` or `same-site` refused; `403 origin_not_allowed` | IMPRECISE | `server/origin_guard.go#originGuard.refuses`: first branch returns "not refused" for `POST /api/v1/auth/saml/acs` (`samlACSPath`), so "every `/api/` request" has one exemption the rule does not state. With no `Origin`, an unsafe method is refused for **any** `Sec-Fetch-Site` other than `same-origin` or `none` (`TestOriginGuard_Allows` case "an unknown Sec-Fetch-Site value is not same-origin" expects 403), not only the two values named. `server/server.go#Server.buildRouter` and `#Server.ProtectMCP` install it before the authenticators: true | See required fix 2 |
| 2 | No usable origin in `BASE_URL`: every request carrying an `Origin` is refused | TRUE | `origin_guard.go#newOriginGuard`; `protect_mcp_origin_test.go#TestMCPOrigin_NoBaseURLFailsClosed` serves base, foreign and `null` origins and requires the refusal | none |
| 3 | `ProtectMCP` order, outermost first: client address, security headers, request id, panic guard, request log, origin guard, `mcp_enabled` (404 before any credential), session, API key, OAuth client, connection token, `RequireRole`, `RequireMFA`, `ActorLimit`, `Provenance`, `BuildViewer` | TRUE | `server.go#Server.ProtectMCP` builds exactly this nesting; `rootmux.go#NewRootMux` mounts `/mcp` and `/mcp/` outside the API router | Gap: `mcpChallenge` sits between `ConnectionAuth` and `RequireRole` (it writes the `WWW-Authenticate` challenge on the 401). A rebuilder needs it; name it |
| 4 | Security headers set on every response by one middleware | TRUE | `server/security_headers.go#securityHeaders`; installed in `buildRouter`, `ProtectMCP`, `oauth_server.go#Server.OAuthHandler` and the SPA handler. `no-store` also covers `/oauth/` (`noStorePath`) | Add `/oauth/` to the `no-store` list |
| 5 | Scopes enforced per route group, action from the method, only on machine credentials | TRUE | `middleware/auth.go#RequireResource`, `#RequireScope` (`if !a.Machine` passes) | none |
| 6 | Scope checks run after the role check | TRUE | `routes.go`: every group has `RequireRole` before `RequireResource`; `RequireScope` doc | none |
| 7 | Every route has a recorded class and step-up mark in one test table; a missing row, a row without a route or a measured difference fails; run-time default admits machines unless `DenyMachineCredentials` | TRUE | `server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed` checks all three directions and the step-up probe | none |
| 8 | User writes, group membership and scope writes, settings writes, logo and icon uploads, IdP configuration, API key creation and second-factor verification refused to machine credentials | TRUE | `routes.go#Server.adminRouter` (`DenyMachineCredentials` on each), `#Server.authRouter` (`/local/mfa/verify`, `/local/passkey/*`) | none |
| 9 | `/tickets/{id}` resolves once; unseen answers the same 404 as missing | TRUE | `server/ticket_access.go#Server.requireTicketAccess`, `#ticketNotFound`; `routes.go` `r.Use(s.requireTicketAccess)` on the subtree | none |
| 10 | Viewer built once per request and passed to every deciding domain function; REST, guest and MCP call the same doors | IMPRECISE (citation) | `middleware/viewer.go#BuildViewer`, `server/doors.go#Server.CreateTicket`: true. The cited test `handler_sweep_static_test.go#TestHandlers_RefuseOnlyMalformedInput` is a static sweep that handlers do not branch on who is asking; it does not pin "the three surfaces call the same doors" | Keep it, and add the parity tests of rule 12, which do pin that |
| 11 | "The capability table is the only permission source"; refused or unfilled cell refuses; session-only cell is `403 session_required` to a machine | IMPRECISE | `domain/capability/capability.go#RequireWith`: cells behave as stated. But the table is not the only thing that refuses: every route group carries `RequireRole` (the table's own `adminConsole` reason says "administrators only (RequireRole)"), `Require` returns nil for Own, InScope and Gated cells and leaves them to `ticket.CanView` and the setting reader (package comment). The table is the one *statement*; the parity matrix holds the router and doors to it | "The capability table is the one statement of who may do what; `RequireRole` on route groups, `capability.Require` in the doors and `ticket.CanView` enforce it, and the parity matrix fails when they disagree" |
| 12 | Parity harness calls every REST route and MCP tool as each caller | TRUE | `parity_rest_test.go#TestParityMatrix_REST`, `parity_mcp_test.go#TestParityMatrix_MCPGolden` | No `src:` citation (convention asks a rule to cite code) |
| 13 | Actions that make a credential or a way to sign in need a 15-minute proof | IMPRECISE (incomplete) | `middleware/reauth.go#RequireRecentAuth`, `domain/auth/session.go#RecentAuthWindow` = 15 min: true. DESIGN's rule is wider: "create or replace a way to act as someone, add, replace **or remove** a way to sign in, decide who may authenticate, or open a standing channel". `routes.go` carries `RequireRecentAuth` on `DELETE /me/passkeys/{id}`, `DELETE /admin/users/{id}/passkeys/{credId}`, the three administrator connection deletes, webhook create and reapprove, `PUT /admin/email-templates/{name}`; 27 settings keys ask too | State the full list of classes |
| 14 | Role change, disable or delete ends, in the same statement, sessions, MCP connections and pending codes, "and the API keys its new role could not hold"; re-enable restores nothing | IMPRECISE | `key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole` (role change: keys outside the ceiling) and `#TestDisable_RevokesKeys_EnableRestoresNone` (disable: **every** key). Disable and delete have no "new role"; they delete all keys | "…and its API keys: all of them on disable and delete, those outside the new role's ceiling on a role change" |
| 15 | Authenticated writes counted per person in two buckets (session, machine); every limiter counts in Postgres and refuses when the counter fails | TRUE | `middleware/actorlimit.go#ActorLimit`, `#actorBucket`; `handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed` (500, not a pass) | Say the refusal is `500 internal_error`, not `429`; say half-signed-in sessions and reads are not counted |
| 16 | Client address from `X-Forwarded-For` only when the connecting address is in `TRUSTED_PROXIES`; `RemoteAddr` never rewritten | TRUE | `middleware/ratelimit.go#ClientAddress`, `clientFor` | none |
| 17 | Downloads are `application/octet-stream` with `Content-Disposition: attachment`; render destinations refused | TRUE | `server/handler_attachments.go#Server.handleDownloadAttachment`: allow-list `document`, `empty`, absent; `403 not_downloadable`; `Vary: Sec-Fetch-Dest` | Rebuilder gap: the rule does not say it is an allow-list of two values, nor name `Vary` and `Cache-Control: private, no-cache` (the linked chapter must) |
| 18 | A scanner that cannot scan never reports clean | TRUE | `antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning` | No `src:` citation |
| 19 | Webhook requests resolve, check every address against a closed list, dial the checked address, follow no redirects, ignore proxy variables | TRUE | `safehttp/safehttp.go#guard.guardedDial`, `#checkIP`, "No Proxy, on purpose" in the transport; both cited tests read | none |
| 20 | Webhook create and edit are session-only | TRUE | `routes.go` (`DenyMachineCredentials` on POST and PATCH); `handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit` | No `src:` citation |
| 21 | No webhook payload carries an internal note's text; `ticket.note_added` is its own event | TRUE | `notify/format_note_test.go#TestRenderNoteAdded_NeverCarriesABody` (the four chat formats) | No `src:` citation |
| 22 | MCP strings wrapped as `{"untrusted_text": …}` unless structural | TRUE | `mcp/untrusted.go#wrapUntrusted`; both untrusted tests read | none |
| 23 | SSE stream bound to the user and credential that opened it; others `403` | TRUE | `protect_mcp_limits_test.go#TestMCPSSE_SessionBoundToActor` | No `src:` citation |
| 24 | Bodies capped at 1 MiB on API and MCP, `413 request_too_large` | TRUE | `server/respond.go#maxJSONBody` = `1 << 20`; `mcp/server.go#MaxRequestBody` = `1 << 20`; `TestMCPBodyLimit` | No `src:` citation; uploads and the OAuth token form (64 KiB) have their own caps |
| 25 | Markdown allow-list, schemes `http`, `https`, `mailto` | TRUE (by test title; body not traced) | `frontend/src/lib/markdownAllowList.test.ts` line 59 holds the cited title | No `src:` citation |
| 26 | "The audit store fills the door and credential of every entry from the request's provenance" | IMPRECISE (citation) | True, but the cited `middleware/provenance.go#Provenance` only stamps the context. The fill is `database/auditstore/auditstore.go` (`audit.ProvenanceFrom(ctx)`, `ProvenanceFromContext`) | Cite the audit store as well |
| 27 | Unknown role is a requester; unreadable setting or scope is a 500 before the handler; unreadable allow-list fails closed | TRUE | `domain/viewer/viewer.go#KindOfRole`; `middleware/viewer.go#BuildViewer` answers 500; `oauth_authorize_test.go#TestAuthorize_AllowListUnreadableFailsClosed` | none |

### Abuse cases (22): each pinning test opened

| # | Verdict | What the test does | Fix |
|---|---|---|---|
| A1 | TRUE | `request_policy_test.go#TestOriginGuard_RegressionProbes`: text/plain `POST /admin/users` with an admin cookie and a sibling `Origin` is refused and no user is made | none |
| A2 | TRUE | `protect_mcp_origin_test.go#TestMCPOrigin_SSEMessageCheckedWhereNothingElseStopsIt` | none |
| A3 | TRUE | `parity_gaps_test.go#TestParityMatrix_ReqOtherIsNotFoundForEveryTicketKey`: `req@other` gets `404:not_found` for every object-checked key in every profile | none |
| A4 | TRUE | `handler_me_machine_test.go#TestMachineCredential_CannotTakeOverTheAccount`: password change, MFA enrol start and confirm, all `403 session_required` | none |
| A5 | TRUE | `handler_keys_cannot_write_users_test.go#TestKeysCannotWriteUsers_PromoteThenMintFailsAtStepOne` | none |
| A6 | **WRONG** | The named test, `handler_machine_cannot_set_credentials_test.go#TestMachineCredential_CannotTakeOverAnAccountThroughItsSecondFactor`, sends `PATCH /admin/users/{id}` with `reset_mfa: true` from an administrator's key and requires `403 session_required`. It never calls `/auth/local/mfa/verify` and says nothing about the MFA budget. The test that pins A6 is `handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget` (six `POST /api/v1/auth/local/mfa/verify` from a key, each 403, then the owner still signs in) | Replace the test name |
| A7 | IMPRECISE | `stepup_reauth_test.go#TestReauth_Password_MachineCredentialIsSessionRequired` pins that a key cannot call `/me/reauth`; `route_policy_test.go#TestRoutePolicy_StepUpCounts` pins the counts 21 and 3. Neither sends a stale session to a key-creating route. The direct pin is `route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof` (17 routes including `POST /admin/api-keys` and `POST /me/api-keys`), with `TestRoutePolicy_EveryMachineRouteIsListed` measuring `403 reauth_required` for every "always" row | Name `TestRoutes_AlwaysAskForAFreshProof` |
| A8 | TRUE | both tests read; the connection test covers role change, promotion, disable, delete and seven recovery paths | none |
| A9 | TRUE | `session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead` holds the row lock, mints a session, releases, and requires it not to load | none |
| A10 | TRUE | `mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute` walks the router with an administrator's read-write token | none |
| A11 | TRUE | `oauth_authorize_test.go#TestAuthorize_PlainPKCERefused` (`plain` and lower-case `s256` both `invalid_request`) | none |
| A12 | TRUE | `middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical` (six causes, one body) | none |
| A13 | TRUE | `handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered` (15 destinations and an unknown one) | none |
| A14 | TRUE | `safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked`; redirects are pinned by `#TestClient_DoesNotFollowRedirects` (rule 19) | Name the redirect test in the row too |
| A15 | TRUE | `handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit` | none |
| A16 | TRUE | `mcp/untrusted_test.go#TestUntrusted_StructuralOnlyWhenTheValueIsTheServers`; "staff and admin connections default to read only" is DESIGN, "Threats and what answers each" | none |
| A17 | TRUE | `handler_saml_e2e_test.go#TestSAMLACS_RefusesAReplayedAssertion` | none |
| A18 | IMPRECISE | The named test has two cases: a SAML-federated account and one bound to another OIDC subject. The administrator half of the row is pinned by `TestOIDCCallback_DoesNotLinkOntoAdmin` (the test's own comment says so) | Add that test |
| A19 | TRUE | `handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed`, third subtest: a wrong password with a failing counter is 500 | none |
| A20 | TRUE | `antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning` | none |
| A21 | TRUE | both tests read | none |
| A22 | TRUE (no test named) | DESIGN, "Threats and what answers each": the `__Host-` binding cookie; `server/oauth_authorize.go` names `__Host-ghd_connect` | The table promises a test per case; name one or say none is named here |

### Edge cases (6)

All six tests exist and were read. 1 `TestMCPOrigin_NoOriginWorks`, 2 `TestMCPOrigin_RefusalComesBeforeAuthentication`, 3 `TestOriginGuard_RepeatedOriginIsRefused`, 4 `TestMCPStreamable_NoCrossSiteSurface`, 5 `TestHalfAuthenticatedSession_CannotReadReferenceData`, 6 `TestHardeningProbes`: TRUE.

### Other claims (7)

| Claim | Verdict | Evidence | Fix |
|---|---|---|---|
| Trust-boundary diagram and caption: "Each arrow into the process crosses the origin guard first" | **WRONG** | `server/oauth_server.go#Server.OAuthHandler` installs `ClientAddress`, `securityHeaders`, `RequestID`, `jsonRecoverer`, `oauthRequestLogger`, `oauthCORS` and no origin guard; its doc comment says "It has no originGuard", and `origin_guard.go` says "/oauth/* and /.well-known/* sit outside it by design". The AI assistant's and the browser's requests to `/oauth/register`, `/oauth/authorize`, `/oauth/token`, `/oauth/revoke` and `/.well-known/*` therefore enter the process without it, as do the SPA's static requests and the IdP's `POST /api/v1/auth/saml/acs`. The diagram draws `AI --> OG` and `BR --> OG` as the only entry | Required fix 1 |
| Boundary table row "Browser origin to API: every `/api/` and `/mcp` request" | IMPRECISE | Same exemption as rule 1 (SAML ACS) | fix 2 |
| Actors table | TRUE | `routes.go` role gates; `middleware/connection.go#ConnectionAuth`; `cmd/server/unlock.go` and `resetfactors.go` stamp `audit.ViaCLI` | none |
| Entry points table | TRUE | `rootmux.go`, `routes.go#Server.guestRouter`, `oauth_server.go`, `cmd/server/args.go#serverSubcommands` | Public REST omits `GET /api/v1/guest/fields` |
| STRIDE: "27 of 73 keys need step-up" | TRUE | `domain/admin/settings.go#settingPolicy`: 73 keys, 25 `stepUp` plus 2 `secret(WriterStepUp)` | none |
| UI: Security warnings content | TRUE | `server/handler_admin_settings.go` (`OriginRefused`, `AttachmentStorage`, `TrustedProxiesUnset`) | none |
| Out of scope per `SECURITY.md` "Scope" | TRUE | lines 57 to 62 of that file | none |

## Single enforcement point claims

| Control | One place? | Note |
|---|---|---|
| Origin guard | One value (`Server.origin`), installed in two chains | Not on the OAuth router or the SPA: the note must say so |
| Security headers | One function, four installs | fine |
| Ticket access | One middleware for `/tickets/{id}`; MCP tools and guest routes check with `ticket.CanView` and `GuestTicketID` themselves | The rule is worded for the REST subtree only; say where the other two check |
| Capability | One table, several enforcers | see rule 11 |
| Connection token | `ConnectionAuth` on `ProtectMCP` only | true, pinned |
| Scope | `RequireResource` per group | true |

## Gaps a rebuilder would have to guess

1. Which requests the origin guard does **not** cover (OAuth router, SPA, SAML ACS) and why (they read no cookie; the assertion is signed).
2. `mcpChallenge` in the MCP chain.
3. The exact `Sec-Fetch-Dest` allow-list and the `Vary` header (rule 17), unless [[attachment-download-only]] carries them.
4. The full class of step-up actions (rule 13).
5. The rate limiter's failure answer (500) and what `ActorLimit` does not count.

## Diagram check

One mermaid flowchart, 21 nodes. Zones and outbound parties match the code. The inbound edges are wrong as described above: every untrusted actor is drawn into `OG`, and the caption states it as a rule.

## Required fixes

1. Diagram and caption. Add a node for the OAuth router (`/oauth/*`, `/.well-known/*`: no origin guard, no cookie read, CORS `*` without credentials except authorize) and one for the SPA (static files, security headers only), and route `AI` and `BR` to them as well. Caption, old: "Each arrow into the process crosses the origin guard first; each outbound arrow is a request the server makes." New: "A request to `/api/` or to an MCP route crosses the origin guard before authentication, except the identity provider's `POST /api/v1/auth/saml/acs`. The OAuth endpoints and the single-page app sit outside the guard by design: they read no cookie. Each outbound arrow is a request the server makes." Cite `backend/internal/server/oauth_server.go#Server.OAuthHandler`.
2. Rule 1, old: "The origin guard runs on every `/api/` request and every MCP route, … an unsafe method with `Sec-Fetch-Site` of `cross-site` or `same-site` is refused" New: "The origin guard runs on every `/api/` request except `POST /api/v1/auth/saml/acs` and on every MCP route, … with no `Origin`, a method other than GET, HEAD or OPTIONS whose `Sec-Fetch-Site` is anything but `same-origin` or `none` is refused". Same exemption in the boundary table.
3. A6, old test: `handler_machine_cannot_set_credentials_test.go#TestMachineCredential_CannotTakeOverAnAccountThroughItsSecondFactor`. New: `handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget`.
4. A7: add `route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof`.
5. A18: add `TestOIDCCallback_DoesNotLinkOntoAdmin`.
6. Rules 11, 13, 14, 26: reword or re-cite as in the table.
7. Rules 12, 18, 20, 21, 23, 24, 25: add a `src:` citation; the convention asks a rule to cite the code that does it, and each has an obvious one.

## The note's open questions

Both are real. The first (route admission is not deny by default) matches DESIGN and `adr-0017-route-policy-table`. The second (packages outside the CLAUDE.md layout) is a fact about `.claude/CLAUDE.md`.

## What I could not check

- The frontend markdown allow-list (rule 25) beyond the presence of the cited test title.
- Behaviour by running the server-package tests: I read them and ran none of that package. I ran three middleware tests (`TestSessionAuth_KeyHeaderWins`, `TestAPIKeyAuth_SkipsWhenActorAlreadySet`, `TestGuestAuth_EveryRefusalIsIdentical`): pass.
- The notes the boundary table links to; most are still planned.

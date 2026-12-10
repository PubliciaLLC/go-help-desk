---
title: "Review: adr-0021-mcp-connections-oauth-pkce (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0021-mcp-connections-oauth-pkce (recheck)

Second-pass accuracy review of [[adr-0021-mcp-connections-oauth-pkce]] at the pinned commit, after the note failed its first review. Reviewer: Fable. Zero-tolerance area (MCP connections). Every cited test body was opened and every number was counted again.

## Verdict

**FAIL** (second fail). 36 new claims checked: 1 wrong, 3 imprecise, 0 unverifiable.

The first-round wrong claim (the bare-host bullet) is fixed and the new text is true. The limits, lifetimes, audience, mounts, date and tests that the fix added are all true. The note fails on one sentence the fix added: "The request and deny routes carry none of these checks." Both routes refuse a machine credential, and the request route refuses a session that has not finished signing in. The test the note cites on that same paragraph requires the refusal on all three routes. The first reviewer's suggested wording led to this sentence; it is still false, and a rebuilder who follows it would let an API key read and cancel a pending consent request.

Method: read `backend/internal/domain/connection/rules.go` (both constant blocks, `resourcePath`, `Grantable`, `ParseRedirect`, `Scopes`, `parseScopes`, `Resource`, `VerifyPKCE`, `validChallenge`, `NewSecret`, `HashSecret`, `NewClientID`); `allowlist.go` (whole file); `service.go` (`Authorize` checks and every use of the limits); `tokens.go` (`Refresh`); `backend/queries/oauth_connections.sql` (`InsertGrantUnderCap`, the pending-request insert, the token insert); `backend/internal/middleware/connection.go` (`ConnectionAuth`); `RequirePasswordCurrent` and `RequireRecentAuth`; `connectRouter` and its comment in `backend/internal/server/routes.go`; `ProtectMCP` and its comment in `server.go`; `connectOpen`, `connectLimit`, `handleConnectRequest` and `handleConnectDeny` in `handler_connect.go`; `mcpAudience`; the mount switch in `backend/internal/mcp/server.go`; the ten cited test bodies; DESIGN.md sections "MCP connections: OAuth authorization code with PKCE (1.3.0)", "Why this shape", "What is supported, and what is not", "Redirect URIs", "Tokens (`POST /oauth/token`)" and "A request with a connection token becomes a viewer"; `git log` for commit 5938fb05.

## First-round findings

| First-round item | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|
| Claim 18 (WRONG): "DESIGN accepts this because ..." | Yes. The bullet now gives the danger as the danger, says DESIGN documents and tests the behaviour, and says DESIGN does not record an accepted risk; a question callout asks the owner | True | DESIGN "Redirect URIs": "on any port (documented and tested)"; "Prefer the app's full callback address"; "The reason is that a page on an allowed host that leaks its own URL could ..." |
| Claim 2 (IMPRECISE): "The approval routes need ..." | Partly. "The approve route" is right. The sentence added after it is wrong | **No.** See new claim 4 | `connectOpen` in `handler_connect.go`; `TestConsent_MachineCredentialRefused` |
| Claim 8 (IMPRECISE): "sits last in the chain" | Yes: "the last authenticator ..., after the session, API key and OAuth client checks" | True | `ProtectMCP` wraps `ConnectionAuth` inside `BearerAuth`, `APIKeyAuth` and `SessionAuth`, and outside `mcpChallenge` and `RequireRole` |
| Claim 10 (IMPRECISE): "Every `/api/v1` route refuses it" | In the Decision, yes. Not in "Tests that pin it" | The Decision text is true. The test line still says "refused". See new claim 26 | `TestConnectionToken_RefusedOnEveryAPIRoute` |
| Citation check: the CLAUDE.md source line | Yes, removed | n/a | Sources list |
| Claim 12: cite `Scopes` as well as `Grantable` | No | The sentence is true; the citation does not hold the rule | `Grantable` only returns the two names; `Scopes` and `parseScopes` refuse and default |
| Claim 15: add OpenID Connect | Yes | True | DESIGN table row "OpenID Connect" |
| Gap 1: refresh token capped at the connection's expiry | Yes | True | The token insert takes `LEAST(now() + ttl, the grant's expires_at)` for both kinds |
| Gap 2: the limits | Yes | True, all nine values. See claims 15 to 21 | `rules.go` constants |
| Gap 3: the stored audience | Yes | True | `Resource` returns issuer plus `resourcePath`; `ConnectionAuth` requires `tok.Resource == audience` |
| Gap 4: the date | Yes | True | 5938fb05, 2026-11-27, adds `rules.go`; the subject is quoted exactly |
| Gap 5: tests for consent, step-up, refresh and role | Yes, five tests added | True, each pins its line. See claims 5, 6, 29 to 32 | test bodies |
| Gap 6: the four MCP mounts | Yes | True | `ProtectMCP` comment and the path switch in `backend/internal/mcp/server.go` |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The rules first appear in commit 5938fb05, 2026-11-27, with the quoted subject (header) | TRUE | `git log` | none |
| 2 | The approve route needs `RequireMFA`, `RequirePasswordCurrent`, a proof in the last 15 minutes (`RequireRecentAuth`) and refuses a machine credential (Decision) | TRUE | `connectRouter`: `RequireRole`, `DenyMachineCredentials`, `RequireMFA`, `RequirePasswordCurrent`, `RequireRecentAuth`; `RecentAuthWindow = 15 * time.Minute` | none |
| 3 | "... the current password (`RequirePasswordCurrent`)" (Decision) | IMPRECISE | `RequirePasswordCurrent` does not ask for the current password. It refuses a session that still owes a password change (`403 password_change_required`). The wording reads as if the person types their password | "a session that passed the second factor (`RequireMFA`) and owes no password change (`RequirePasswordCurrent`), and a fresh proof ..." |
| 4 | "The request and deny routes carry none of these checks." (Decision) | **WRONG** | True only of router middleware. `connectOpen` runs first in all three handlers and answers `403 session_required` to any actor with `Machine` set. `handleConnectRequest` also runs `RequireMFA` on the caller before it shows a pending request, and answers `401` with no session. The `connectRouter` comment says so: "Their handlers refuse a key or an OAuth client themselves ... and a pending request is shown to a full session only." `TestConsent_MachineCredentialRefused` requires `403 session_required` on the request, deny and approve paths for an API key, an administrator's key and an OAuth client | See required fix 1 |
| 5 | `TestConsent_MachineCredentialRefused` pins the machine refusal (Decision, Tests) | TRUE | Three credentials, three paths, each `403 session_required`; the request is untouched afterwards | Say it covers all three routes |
| 6 | `TestConsent_StaleProofAsks` pins the fresh proof (Decision) | TRUE | A stale session gets `403 reauth_required` on approve and no connection is made; the same session reads the request with `200` | none |
| 7 | The access token is `ghd_at_` plus 32 random bytes, one hour, capped at the connection's expiry (Decision) | TRUE | `AccessPrefix`, `NewSecret` (32 bytes, base64url), `AccessTTL`, `LEAST(...)` in the token insert | none |
| 8 | The refresh token is `ghd_rt_`, 30 days from issue, capped as well, rotated on every use (Decision) | TRUE | `RefreshPrefix`, `RefreshTTL`, the same insert, `Refresh` spends the old token and issues a new pair in one transaction | none |
| 9 | The connection is valid 90 days from approval (Decision) | TRUE | `GrantTTL`; `InsertGrantUnderCap` sets `expires_at` to now plus the TTL | none |
| 10 | The connection stores its audience, `<issuer>/mcp`; `resourcePath` is `/mcp` (Decision) | TRUE | `Resource`; `resourcePath`; DESIGN "The stored audience of every connection is `<issuer>/mcp`" | none |
| 11 | `ConnectionAuth` accepts a token only at that audience (Decision) | TRUE | `tok.Resource != audience` refuses; `mcpAudience` is issuer plus `/mcp`; two "another audience" cases in the 401 test | none |
| 12 | `ConnectionAuth` is the last authenticator, after the session, API key and OAuth client checks (Decision) | TRUE | `ProtectMCP` | none |
| 13 | The token works on `/mcp`, `/mcp/`, `/mcp/sse` and `/mcp/message` (Decision) | TRUE | Four paths; counted four in the `ProtectMCP` comment and in the mount switch | none |
| 14 | On every `/api/v1` route a connection token is treated as no credential (Decision) | TRUE | The test requires the same status and the same body as a request with no credential, route by route | none |
| 15 | An authorization code lives 60 seconds (`CodeTTL`) | TRUE | `CodeTTL = 60 * time.Second` | none |
| 16 | A pending request lives 10 minutes (`RequestTTL`) | TRUE | `RequestTTL = 10 * time.Minute` | none |
| 17 | A person holds at most 20 connections (`MaxGrantsPerUser`) | TRUE | `MaxGrantsPerUser = 20`; `InsertGrantUnderCap` inserts only while the person's row count is below it | none |
| 18 | One origin may hold at most 10 live requests per app and 100 in all | TRUE | `MaxPendingPerOriginClient = 10`, `MaxPendingPerOrigin = 100`; the pending insert counts rows with `expires_at > now()` | none |
| 19 | A registration may carry at most 10 redirect URIs (`maxRedirectURIs`) | TRUE | `n < 1 or n > maxRedirectURIs` is refused; the lower bound of one is not in the note | none |
| 20 | A client id starts `ghd_pc_` (`clientIDPrefix`) | TRUE | `NewClientID`: the prefix and 32 lower-case hex digits | none |
| 21 | A PKCE verifier is 43 to 128 characters | TRUE | `verifierMin = 43`, `verifierMax = 128`, checked in `VerifyPKCE` | none |
| 22 | Only `S256`; no challenge or `plain` is refused (Protocol rules) | TRUE | `Authorize`: method not `S256` or `validChallenge` false gives `invalid_request` | none |
| 23 | Only the two ticket scopes; another help desk scope is refused; an empty request gets both (Protocol rules) | TRUE | `parseScopes` returns `ErrInvalidScope`; `Scopes` returns `Grantable()` when no grantable scope was named | Cite `Scopes` |
| 24 | Redirect URI rules (Protocol rules) | TRUE | `ParseRedirect`: 2,000 bytes, bytes 0x21 to 0x7e only, no fragment, no userinfo, own host refused, `http` only on the three loopback names | none |
| 25 | Registration, authorize and approve all check the allow-list, and all three answer "unavailable" when it cannot be read (Protocol rules) | TRUE | `Admits` is called in `Register`, in `resolveRedirect` and in `Approve`; `connectOpen` and the register and authorize handlers answer unavailable; DESIGN "The list fails closed" | The bullet carries no citation; see citation check |
| 26 | "a connection token is refused on every `/api/v1` route" (Tests) | IMPRECISE | The test requires the answer a request with no credential gets. A public route answers as it answers anyone. This is first-round claim 10, corrected in the Decision and left here | "a connection token gets, on every `/api/v1` route, the answer a request with no credential gets" |
| 27 | `TestConnectionAuth_EveryRefusalIsTheSame401` (Tests) | TRUE | Twelve ways a token stops being good; each is `401` with the anonymous body and one identical challenge | none |
| 28 | `TestRegister_AllowListUnreadableFailsClosed` (Tests) | TRUE | Four malformed values; each answers the `404` that "off" answers, logs at `ERROR` naming the setting, and counts nothing | none |
| 29 | `TestRefresh_Rotates` (Tests) | TRUE | New access and refresh tokens differ from the old ones; the new refresh token rotates again | none |
| 30 | `TestRefresh_ReuseAfterGraceRevokes` (Tests) | TRUE | The spent token is aged 11 seconds and presented again: `invalid_grant`, no connection left, the new access token stops working | none |
| 31 | `TestConnectionAuth_OwnerRoleReadPerRequest` (Tests) | TRUE | The tool list goes from 11 to 9 to 11 as the owner's role is changed, with one token | none |
| 32 | `TestAuthorize_PlainPKCERefused` (Tests) | TRUE | `plain` and lower-case `s256` both give `invalid_request` | none |
| 33 | Revocation is immediate; the owner's role is read on every request (Consequences) | TRUE | DESIGN "Tokens": "the owner's role is read on every request anyway. A stored hash makes revocation immediate." | none |
| 34 | Refresh reuse after the 10-second grace revokes the whole connection (Consequences) | TRUE | `RefreshGrace = 10 * time.Second`; `Refresh` deletes the connection on a replay; DESIGN table | none |
| 35 | The bare-host bullet: any `https` path on any port; the editor's help; the danger; no accepted risk recorded (Consequences) | TRUE | `Admits` compares the host name only; DESIGN "Redirect URIs" | none |
| 36 | "The likely triggers are DESIGN's own revisit notes: client ID metadata documents ..., or a step-up scope for an assistant that must do more than tickets." (What would reverse it) | IMPRECISE | DESIGN has one revisit note in this chapter: "Revisit in 1.3.x through `safehttp`", on client ID metadata documents. The step-up row says only "No ... To get more, the person reconnects" | "The one trigger DESIGN names is client ID metadata documents, to be revisited in 1.3.x through `safehttp`." |

## Number recounts

- Tokens: two (access, refresh). The list under "two opaque tokens" has three bullets because the third is the connection; the lifetimes are right.
- Lifetimes: 1 hour, 30 days, 90 days, 10 seconds, 60 seconds, 10 minutes. All six match `rules.go`.
- Caps: 20, 10, 100, 10 and 2,000. All match. `MaxPendingTotal` (100,000) and `MaxUnusedClients` (1,000) are not in the note.
- Verifier 43 to 128: matches. The challenge is exactly 43 characters (`challengeLen`); the note does not say so.
- MCP mounts: four. Counted four.
- Rejected alternatives: eleven bullets. Each is in DESIGN (two in "Why this shape", eight rows of the table, and remembered consent from "Consent is asked every time").
- Tests listed: eight, plus `TestConsent_StaleProofAsks` cited in the Decision. All nine exist; `TestAuthorize_AllowListUnreadableFailsClosed` is not cited here.

## Citation check

- The limits bullet ends with a citation of `AllowList.Admits`, which holds none of the limits. It belongs on the allow-list bullet above, which has no citation.
- The scope bullet cites `Grantable` only. The refusal and the default are in `Scopes`.
- "Recorded in DESIGN, section 'Why this shape' and 'What is supported, and what is not'" covers ten of the eleven bullets; remembered consent comes from the consent rule.

## Gaps

1. What all three consent routes ask first (`connectOpen`): connections effective, the allow-list readable, and no machine credential. The note gives none of it for request and deny.
2. Request and deny take a per-address rate budget before any row is read (`connectLimit`).
3. A refresh token presented again inside the 10-second grace is refused and the connection stays. The note gives only the case after the grace.
4. `tickets:write` implies `tickets:read`, and a string that is not a help desk scope is ignored, not refused.
5. `MaxPendingTotal`, `MaxUnusedClients` and the 43-character challenge.
6. The Sources list omits the test and `rules.go` citations the body uses.

## Diagram check

No diagram in the note.

## Required fixes

1. Decision. Old: "The request and deny routes carry none of these checks." New: "The request and deny routes carry none of this middleware, because the holder of the browser's binding cookie may read an error request or cancel a request without signing in. Their handlers still refuse a machine credential (`403 session_required`, the same refusal on all three routes), and the request route shows a pending request only to a session that has finished signing in." Cite `connectOpen` and `handleConnectRequest` in `backend/internal/server/handler_connect.go`.
2. Decision: reword "the current password (`RequirePasswordCurrent`)" (claim 3).
3. Tests: reword the line for `TestConnectionToken_RefusedOnEveryAPIRoute` (claim 26).
4. What would reverse it: name the one revisit note DESIGN has (claim 36).
5. Move the `AllowList.Admits` citation to the allow-list bullet and cite `Scopes` on the scope bullet.

## Could not check

- No Go test was run (the database is shared with other reviewers). Test bodies were read.
- No scratch database was built. The expiry cap and the connection cap were read in `backend/queries/oauth_connections.sql`, not probed.
- The allow-list editor's help text in the frontend was not opened; the sentence was checked against DESIGN only.

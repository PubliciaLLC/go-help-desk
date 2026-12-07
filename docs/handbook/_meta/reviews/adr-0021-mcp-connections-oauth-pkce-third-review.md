---
title: "Review: adr-0021-mcp-connections-oauth-pkce (third pass)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0021-mcp-connections-oauth-pkce (third pass)

Third-pass accuracy review of [[adr-0021-mcp-connections-oauth-pkce]] at the pinned sha, after the note failed [[adr-0021-mcp-connections-oauth-pkce-review]] and [[adr-0021-mcp-connections-oauth-pkce-recheck-review]] and was rewritten. Reviewer: Fable. Zero-tolerance note (MCP connections). The three rewritten Decision paragraphs and the scope bullet were traced line by line in `handler_connect.go`, `routes.go`, the middleware and `rules.go`; the three consent test bodies and two others were opened.

## Verdict

**PASS.** 32 claims checked: 0 wrong, 0 imprecise, 0 unverifiable. All five recheck fixes are made and each is true. Three small gaps are listed; none is a required fix.

## Recheck findings

| Recheck item | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|
| Claim 4 (wrong): "The request and deny routes carry none of these checks" | Yes | Yes | The Decision now has three paragraphs: the shared first check, the approve route's middleware, and what request and deny do themselves. See claims 2 to 16 |
| Claim 3 (imprecise): "the current password" | Yes | Yes | Now "must owe no password change (`RequirePasswordCurrent`)" |
| Claim 26 (imprecise): "refused on every `/api/v1` route" | Yes | Yes | The test line now says the answer is the one a request with no credential gets |
| Claim 36 (imprecise): two "likely triggers" | Yes | Yes | One trigger is named. DESIGN has one "Revisit" in this chapter, on client ID metadata documents (line 7428) |
| Fix 5: citations of `Admits` and `Scopes` | Yes | Yes | The allow-list bullet cites `AllowList.Admits` and the register test; the scope bullet cites `Grantable` and `Scopes`; the limits bullet cites `CodeTTL` in `rules.go` |

## Claims

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Three routes under `/api/v1/connect`: request, approve, deny (Decision) | TRUE | `connectRouter`; mounted by `r.Mount("/connect", ...)` in `server.go` line 919 |
| 2 | Each of the three handlers begins with the same check (Decision) | TRUE | `handleConnectRequest`, `handleConnectApprove` and `handleConnectDeny` each call `s.connectOpen(w, r)` first |
| 3 | The check is: connections on, the allow-list readable, the caller not a machine credential, in that order | TRUE | `connectOpen` |
| 4 | A turned-off feature or an unreadable allow-list answers `404 unavailable` | TRUE | `connectUnavailable`: `StatusNotFound`, code `unavailable` |
| 5 | An API key or an OAuth client gets `403 session_required` on all three routes | TRUE | `connectOpen` for request and deny; `DenyMachineCredentials` (`writeSessionRequired`) for approve. `TestConsent_MachineCredentialRefused`: three credentials, three paths, each `403 session_required` |
| 6 | The approve route carries router middleware that runs before its handler | TRUE | `r.With(...).Post("/approve", ...)` |
| 7 | Roles `admin`, `staff` or `user` (`RequireRole`) | TRUE | `connectRouter` |
| 8 | Not a machine credential (`DenyMachineCredentials`) | TRUE | Same |
| 9 | Second factor passed (`RequireMFA`), no password change owed (`RequirePasswordCurrent`) | TRUE | Same; `RequirePasswordCurrent` "refuses a session that still owes the password change" |
| 10 | A fresh proof from the last 15 minutes (`RequireRecentAuth`) | TRUE | `auth.RecentAuthWindow = 15 * time.Minute` |
| 11 | `TestConsent_StaleProofAsks` pins it | TRUE | A stale session gets `403 reauth_required` on approve, no connection is made, and the same session reads the request with `200` |
| 12 | Request and deny carry no router middleware | TRUE | `r.Post("/request", ...)`, `r.Post("/deny", ...)` |
| 13 | The holder of the binding cookie may read an error request or cancel a request without signing in | TRUE | `handleConnectRequest` answers the error request before it looks at the actor; `handleConnectDeny` never reads the actor |
| 14 | Both take a per-address budget after the first check and before any row is read; over it `429` with `Retry-After` | TRUE | `if !ok \|\| !s.connectLimit(w, r)` precedes `readHandle` and `Lookup` in both; `tooManyAttempts` sets `Retry-After` and writes `429` |
| 15 | A pending request is shown only to a signed-in caller, `401` otherwise | TRUE | `a == nil` gives `401 unauthorized` |
| 16 | The handler runs `RequireMFA` itself; a session that owes the second factor or a password change gets `403` | TRUE | `authmw.RequireMFA(...).ServeHTTP(w, r)` inside `handleConnectRequest`; `RequireMFA` writes `403 password_change_required` or `403 mfa_required`. `TestConsent_HalfSignedInRefused` requires `403` and one of those two codes, and that the app's name is not in the body |
| 17 | Only `tickets:read` and `tickets:write`; write brings read (protocol rules) | TRUE | `Grantable`; `scopeSet` |
| 18 | Any other help desk scope is refused, `invalid_scope` | TRUE | `parseScopes` default branch returns `ErrInvalidScope` |
| 19 | A string that is not a help desk scope is ignored | TRUE | `parseScopes`: `auth.ParseScope` error, `continue` |
| 20 | A request that names neither grantable scope gets both | TRUE | `Scopes`: `if !seen { return Grantable(), nil }` |
| 21 | Access one hour, refresh 30 days, connection 90 days; prefixes `ghd_at_` and `ghd_rt_`; 32 random bytes; SHA-256 only | TRUE | `AccessTTL`, `RefreshTTL`, `GrantTTL`, `AccessPrefix`, `RefreshPrefix`, `NewSecret`, `HashSecret` |
| 22 | Limits: 60 seconds, 10 minutes, 20, 10 per app, 100 in all, 10 redirect URIs, `ghd_pc_`, 43 to 128 | TRUE | `CodeTTL`, `RequestTTL`, `MaxGrantsPerUser`, `MaxPendingPerOriginClient`, `MaxPendingPerOrigin`, `maxRedirectURIs`, `clientIDPrefix`, `verifierMin`, `verifierMax` |
| 23 | Redirect URI rules | TRUE | `ParseRedirect`: `https`, or `http` on the three loopback names; fragment, userinfo, over 2,000 bytes and bytes outside 0x21 to 0x7e refused; own host refused |
| 24 | Only `S256`; no challenge or `plain` is refused | TRUE | `Authorize`: `in.CodeChallengeMethod != "S256" \|\| !validChallenge(in.CodeChallenge)` |
| 25 | `ConnectionAuth` is the last authenticator in `ProtectMCP`, after session, API key and OAuth client | TRUE | `server.go` lines 137 to 141: wrapped inside `BearerAuth`, `APIKeyAuth`, `SessionAuth` |
| 26 | It is the only place that reads a connection token | TRUE | One call site of `ConnectionAuth` outside tests (`server.go` line 138) |
| 27 | It accepts a token only at the stored audience | TRUE | `tok.Resource != audience` refuses |
| 28 | `TestConnectionToken_RefusedOnEveryAPIRoute`: the same answer as no credential, `401` where a credential is needed, the route's own answer on a public route | TRUE | The test requires equal status and equal body for every `/api/v1/` route, and counts more than 50 that answer `401` |
| 29 | `TestRegister_AllowListUnreadableFailsClosed`: an unreadable allow-list refuses registration | TRUE | Four malformed values; each answers the `404` that "off" answers |
| 30 | `TestConsent_MachineCredentialRefused`, as described in "Tests that pin it" | TRUE | As claim 5; afterwards a session approves the same request, so it was left unchanged |
| 31 | What would reverse it: the one trigger DESIGN names | TRUE | DESIGN line 7428: "Revisit in 1.3.x through `safehttp`" |
| 32 | Date 2026-11-27, commit 5938fb05, quoted subject; migration "000076" | TRUE | `git log -1 5938fb05`; `000076_mcp_connections.up.sql` |

## Number recounts

- Consent routes: three. Checks in `connectOpen`: three. Middleware on approve: five, and the paragraph names all five.
- Lifetimes 1 hour, 30 days, 90 days, 60 seconds, 10 minutes, 10 seconds grace, 15 minutes proof: all match the constants.
- Caps 20, 10, 100, 10, 2,000 and 43 to 128: all match.
- Tests listed: nine, plus `TestConsent_StaleProofAsks` in the Decision. All ten exist.
- Rejected alternatives: eleven bullets (not re-read against DESIGN in this pass; the recheck counted eleven and the list did not change).

## Gaps a rebuilder would have to guess

- "Per-address" is the address for IPv4 and the /64 for IPv6 (`oauthLimitKey`), 60 a minute for the two routes together (`connectPagePerMinute`).
- With connections off, a machine credential hears `404 unavailable` on request and deny (the switch is asked first) and `403 session_required` on approve (the middleware answers first). The note's order of checks implies it and does not say it.
- A refresh token presented again inside the 10-second grace is refused and the connection stays; `MaxPendingTotal`, `MaxUnusedClients` and the 43-character challenge are not in the note (carried over from the recheck).

## Diagram check

No diagram in the note.

## Required fixes

None.

## Open questions in the note

One, on whether the bare-host behaviour is an accepted risk. It is real: DESIGN documents the behaviour and records no acceptance.

## Not checked

- No Go test was run; test bodies were read.
- The expiry cap on both tokens and the per-person cap were not probed in a database in this pass (the recheck read the SQL).
- Authorize's own answer for an unreadable allow-list, and the allow-list editor's help text in the frontend.

---
title: "Review: adr-0021-mcp-connections-oauth-pkce"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0021-mcp-connections-oauth-pkce

Accuracy review of [[adr-0021-mcp-connections-oauth-pkce]] at the pinned commit. Zero-tolerance area (MCP connections).

## Summary verdict

**FAIL.** One WRONG claim in a zero-tolerance note: the accepted-risk bullet gives DESIGN.md's statement of the danger as DESIGN's reason for accepting it. Three imprecise statements. The protocol rules, lifetimes and prefixes all match the code.

Counts: 22 claims checked, 1 wrong, 3 imprecise, 0 unverifiable.

Method: read `backend/internal/domain/connection/rules.go` (constants, `Grantable`, `Scopes`, `ParseRedirect`, `NewSecret`, `HashSecret`), `allowlist.go` (`ParseAllowList`, `AllowList.Admits`), `service.go` (`Authorize` checks), `backend/internal/server/routes.go` (`connectRouter`), `server.go` (`ProtectMCP`), the four cited test bodies, DESIGN.md sections "MCP connections: OAuth authorization code with PKCE (1.3.0)", "Why this shape", "What is supported, and what is not", "Redirect URIs" and the token table under "Tokens (`POST /oauth/token`)". Migration `000076_mcp_connections.up.sql` exists.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Consent is asked every time; nothing is remembered silently | Decision | TRUE | DESIGN: "**Consent is asked every time.** Nothing is remembered silently." | none |
| 2 | "The approval routes need" `RequireMFA`, `RequirePasswordCurrent`, `RequireRecentAuth`; a machine credential is refused | Decision | IMPRECISE | One route: `POST /approve` in `connectRouter` carries `RequireRole`, `DenyMachineCredentials`, `RequireMFA`, `RequirePasswordCurrent`, `RequireRecentAuth`. `/request` and `/deny` carry none of them | "The approve route needs ..." and say that `/request` and `/deny` do not |
| 3 | Access token `ghd_at_` plus 32 random bytes, one hour, capped at the connection's expiry | Decision | TRUE | `AccessPrefix`, `AccessTTL = time.Hour`, `NewSecret` reads 32 bytes; DESIGN token table for the cap | none |
| 4 | Refresh token `ghd_rt_` plus 32 random bytes, 30 days from issue, rotated on every use | Decision | TRUE | `RefreshPrefix`, `RefreshTTL = 30 * 24 * time.Hour`; DESIGN | see gap 1 |
| 5 | The connection is valid 90 days | Decision | TRUE | `GrantTTL = 90 * 24 * time.Hour` | none |
| 6 | Both tokens are stored only as SHA-256 hashes | Decision | TRUE | `HashSecret` is hex SHA-256; `NewSecret` returns raw and hash | none |
| 7 | A token acts as the person at their current role | Decision | TRUE | DESIGN; `mcp_connection_test.go` shows the tool list changing when the owner's role is updated | none |
| 8 | `ConnectionAuth` "sits last in the `ProtectMCP` chain" | Decision | IMPRECISE | It is the last **authenticator** (after session, API key and OAuth client). `mcpChallenge`, `RequireRole`, `RequireMFA`, `ActorLimit`, `Provenance` and `BuildViewer` run after it | "is the last authenticator in the `ProtectMCP` chain" |
| 9 | It is the only place that reads a connection token | Decision | TRUE | `ProtectMCP` comment: "only here and never on the /api chain" | none |
| 10 | "Every `/api/v1` route refuses it." | Decision | IMPRECISE | The test requires each route to answer the token exactly as it answers **no credential**: 401 where a credential is needed, and the public routes' own answer on public routes. A public route does not refuse | "Every `/api/v1` route treats it as no credential" |
| 11 | Only PKCE `S256`; no challenge or `plain` is refused | Protocol rules | TRUE | `Authorize`: `in.CodeChallengeMethod != "S256" or !validChallenge(...)` gives `invalid_request` | none |
| 12 | Only `tickets:read` and `tickets:write`; any other help desk scope refused; an empty request gets both | Protocol rules | TRUE | `Grantable`; `parseScopes` returns `ErrInvalidScope` for another help desk scope; `Scopes` returns `Grantable()` when none was named. A scope that is not a help desk scope at all is ignored | Cite `Scopes` as well as `Grantable` |
| 13 | Redirect URI rules | Protocol rules | TRUE | `ParseRedirect`: 2,000 bytes, printable ASCII, no fragment or backslash, no userinfo, own host refused, loopback forms | none |
| 14 | Registration, authorize and approve check the allow-list; unreadable fails closed | Protocol rules | TRUE | DESIGN "The list fails closed"; `ParseAllowList`; the register and authorize tests | none |
| 15 | The ten rejected alternatives | Alternatives rejected | TRUE | each is a row of DESIGN's "What is supported, and what is not" table or a bullet of "Why this shape"; remembered consent is the consent rule | Add the OpenID Connect row, which the list omits |
| 16 | Refresh reuse after the 10-second grace revokes the connection | Consequences | TRUE | `RefreshGrace = 10 * time.Second`; DESIGN table | none |
| 17 | A bare host entry admits any `https` path on that host, on any port | Consequences | TRUE | `Admits`: `slices.Contains(a.hosts, r.Host)`, host name only; DESIGN "on any port (documented and tested)" | none |
| 18 | "DESIGN accepts this because a page on an allowed host that leaks its own URL could carry a code to whoever registered that path." | Consequences | **WRONG** | In DESIGN, section "Redirect URIs", that sentence is the reason the help text says to prefer the full callback address. It is the danger, not a reason to accept it. DESIGN does not use the word "accepted" for this; it says the behaviour is "documented and tested" | "The danger, as DESIGN states it, is that a page on an allowed host that leaks its own URL could carry a code to whoever registered that path. DESIGN documents the behaviour and the editor's help tells the administrator to prefer the app's full callback address. No source calls it an accepted risk; the owner should confirm." |
| 19 | `TestAuthorize_PlainPKCERefused` | Tests | TRUE | `plain` and lower-case `s256` both give `invalid_request` | none |
| 20 | `TestConnectionToken_RefusedOnEveryAPIRoute` | Tests | TRUE | walks the router; see claim 10 for the wording | none |
| 21 | `TestConnectionAuth_EveryRefusalIsTheSame401` and `TestRegister_AllowListUnreadableFailsClosed` | Tests | TRUE | eleven or more ways a token stops being good, each the same 401 body; four malformed list values at registration | none |
| 22 | Date not recorded; decided by the owner ("Owner decision.") | header | TRUE | DESIGN, first words of the section | see gap 4 |

## Citation check

The Sources list ends with `.claude/CLAUDE.md`, section "Recorded architecture decisions". At the pin that section has seven bullets and none is about MCP connections. The citation supports nothing in this ADR. Remove it.

## Gaps

1. The refresh token is also capped at the connection's expiry (DESIGN token table). The ADR says so for the access token only.
2. Limits a rebuilder needs and the ADR omits: authorization code 60 seconds (`CodeTTL`), pending request 10 minutes (`RequestTTL`), 20 connections per person (`MaxGrantsPerUser`), the pending-request caps, 10 redirect URIs per client, the `ghd_pc_` client id, the 43-character challenge.
3. The audience check: a token is good only for the stored resource `<issuer>/mcp` (the test's "another audience" cases). The ADR says "accepted only at `<issuer>/mcp`" without saying the audience is stored and compared.
4. The date. Other ADRs give the first commit in source; this one gives none although migration `000076` and `connection/rules.go` have one. Either is acceptable, but be consistent.
5. The tests cited cover PKCE, the API boundary, the 401 and the register allow-list. Nothing is cited for consent, for the step-up on approve, for refresh rotation or reuse, or for role-follows-owner.
6. The connection token works on every MCP mount (`/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message`), not one path.

## Diagram check

No diagram in the note.

## Required fixes

1. Rewrite the accepted-risk bullet (claim 18).
2. "The approval routes" -> "The approve route" (claim 2).
3. "sits last in the chain" -> "is the last authenticator" (claim 8).
4. "refuses it" -> "treats it as no credential" (claim 10).
5. Remove the CLAUDE.md source line.

## Could not check

- The cap of a token at its connection's expiry in SQL. It is stated in DESIGN; the store statement was not found by a quick search and was not traced.
- No scratch database was built; no schema claim in the note needed one. No Go test was run.

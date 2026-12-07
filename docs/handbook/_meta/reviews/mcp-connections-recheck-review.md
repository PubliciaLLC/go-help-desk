---
title: "Review: mcp-connections (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: mcp-connections (recheck)

Second-pass accuracy review of [[mcp-connections]] at the pinned commit, after a fixer applied the
findings of the first review ([[mcp-connections-review]], PASS WITH FIXES). Reviewer: Fable.
Zero-tolerance area (MCP connections, security). Each first-round finding was checked against the
code, a new sample was drawn from the text the fixer added, and the row of [[data-mcp-connections]]
that the first review re-opened was checked.

## Summary verdict

**FAIL (first fail; the first review was a pass with fixes).** One WRONG claim, introduced by the
fix for gap G1: rule 47 now says `return_host` is "never `localhost`". It is `localhost` whenever
the stored redirect URI says `localhost`, which is the commonest loopback form. Every other fix is
applied and true. Two added sentences are incomplete (IMPRECISE). The note goes back to its fixer
for the three small changes below; the next review draws a new sample.

The `redirect_uris` row of [[data-mcp-connections]] is fixed and true.

Counts: 38 new claims checked, 1 wrong, 2 imprecise, 0 unverifiable. First-round findings: F1 to F5,
C1 to C3, the state diagram, G1 to G9 and the data-note row, 19 items, all applied; 18 true as
applied, 1 (G1, in rule 47) wrong as applied.

Method: code read at the worktree HEAD. No Go test was run (the shared Postgres is in use by
another agent). Files opened: `server/handler_connect.go`, `server/oauth_authorize.go`,
`server/oauth_token.go`, `server/connections.go`, `server/handler_me_connections.go`,
`server/handler_admin_connections.go`, `server/handler_tickets.go`, `server/routes.go`,
`connection/service.go`, `connection/rules.go`, `connection/tokens.go`, `connection/grants.go`,
`connection/store.go`, `connectionstore/store.go`, `queries/oauth_connections.sql`,
`queries/users.sql`, `queries/webauthn.sql`, `queries/password_reset.sql`, `cmd/server/main.go`.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| F1 | Rule 10: the `429` shape is token and revoke only | rewritten | Yes. `oauthAllow` (`429 temporarily_unavailable`, `Retry-After` at least 1) is called by token and revoke. A counter fault is `500 server_error` on authorize too (`handleConnectionAuthorize`) and on register (rule 16) |
| F2 | Rule 58: "the spend commits whatever follows" | rewritten | Yes. `Service.Exchange` returns nil for every refusal after the spend; `insertPair` returning `ErrGrantGone`, and any store fault, return an error and roll back |
| F3 | E table scopes: E4, E15, E20 to E23 | rewritten | Yes. `SetUserPasswordHash`: `ended` deletes every session with no condition, the epoch is always bumped, and the two connection CTEs carry `disconnect_apps`. `ClearFactors` deletes passkeys, sessions, connections and requests. `RedeemPasswordResetToken` and `RemoveUserPasskey` delete sessions. `SetUserRoleUnlessLastAdmin`: sessions and connections over `upd` only, keys over `target` |
| F4 | Revoke row: "anyone holding the token" | reworded | Yes. `GrantByTokenAndClient` joins the client |
| F5 | Rule 25: both ports fall back to 80 | rewritten | Yes. `effectivePort(u.Port()) == effectivePort(portOf(ownHost))`; `ownHost` is the host of the issuer `main` passes, which `server.Issuer` has stripped of its default port. `https://localhost` therefore refuses loopback port 80 and admits 443 |
| C1 | Rule 86: cite `pageParams` | added | Yes |
| C2 | Rule 65 and edge case 14: the spent state is pinned by code only | said in both places | Yes |
| C3 | Rule 42: the order comes from the source | said | Yes. `connectRouter`: the five middlewares in the order listed |
| Diagram | Active to NoLiveRefresh through a refused refresh | added | Yes, by `Service.Refresh` (`return nil` after the spend). See gap 3 on how reachable it is |
| G1 | The two spellings of a redirect host | added to rules 47, 48, 83 | Rule 48 and rule 83: yes. Rule 47: **no**, see N1 |
| G2 | Rule 19: `strings.TrimSpace` | added | Yes. `ValidName` |
| G3 | Rule 86: paging refusals and the total | added | Yes. `pageValues`, `refusePaging` (`invalid_limit`, `invalid_offset`), a limit above 200 is clamped; `Store.ListGrants` reads the total from the rows, so an empty page reports 0 |
| G4 | Not a UUID is `400`; no service is `500` | added to rule 83 | True for the routes named; incomplete, see N9 |
| G5 | Token endpoint order: grant type, client, then the code or token | added to rule 56 | Yes. `handleConnectionToken` |
| G6 | Rule 51: the update that matches no row | added | Yes. `Service.Approve` returns `ErrRequestNotFound`; `connectError` answers `404` |
| G7 | Rule 86: the rows carry `app_id`, `software_id`, `software_version` | added | Yes. `adminViewOf` |
| G8 | Which deletes remove the approved request rows | new paragraph under the E table | True; incomplete for E4, see N14 |
| G9 | Not audited: a successful code exchange | added | Yes. `Service.Exchange` writes no entry |
| Data row | `oauth_public_clients.redirect_uris` "in their key form" (WRONG, in [[data-mcp-connections]]) | rewritten | Yes. `Service.Register` stores `RedirectURIs: in.RedirectURIs` unchanged; only `MetadataHash` uses the key form |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | "`return_host` is derived from that URI as a browser spells its host (`127.0.0.1` or `[::1]`, never `localhost`; rule 48)" (rule 47) | **WRONG** | `redirectOf` sets `Host: displayHost(u)`, and `displayHost` is `strings.ToLower(u.Hostname())` with brackets added when the host holds a colon. For a stored `http://localhost:5555/cb` the answer is `return_host: "localhost"`. `ParseRedirect` admits `localhost`, `127.0.0.1` and `::1` as loopback hosts, so all three spellings occur. What the first review meant is that the value is not normalised to `localhost`, as the lists do; the fix turned that into the opposite absolute. For a web redirect the value is the host itself (`TestConsent_ErrorRequestShowsReturnLinkWithoutSession` asserts `app.example`) |
| N2 | The pending request's `redirect.host` is the browser's spelling, where the lists and the audit entries say `localhost` (rule 48) | TRUE | `redirectOf`, `displayHost`; `viewOfGrant` uses `Grant.Redirect().Host`, which `ParseRedirect` sets to `localhost` |
| N3 | A stored URI that no longer parses is `404 request_not_found` (rule 47) | TRUE | `handleConnectRequest`: `redirectOf` fails first |
| N4 | The list's `host` is `localhost` for every loopback form (rule 83) | TRUE | `viewOfGrant`, `connection.redirectOf` |
| N5 | Rule 10: token and revoke only | TRUE | `oauthAllow` and its two callers |
| N6 | Rule 10: a counter fault is `500 server_error` on every root endpoint | TRUE | `oauthAllow`; `handleConnectionAuthorize` (JSON, before any cookie) |
| N7 | Rule 25: the `https://localhost` example | TRUE | as F5 |
| N8 | Rule 83: `RequireRole(any)`, `DenyMachineCredentials`, `RequireMFA`; an id that is not a UUID is `400 bad_request` "invalid ID" | TRUE | `meRouter` lines 516, 599 to 610; `handleDeleteMyConnection` |
| N9 | "With no connection service, the routes of this rule and of rule 86 answer `500`" (rule 83) | IMPRECISE | True for those. The three routes of rule 85 (`/admin/users/{id}/connections` and its two deletes) call `connectionsWired` as well and answer the same `500`; the sentence leaves them out |
| N10 | Rule 86: `invalid_limit`, `invalid_offset` | TRUE | `pageValues`, `refusePaging` |
| N11 | Rule 86: a larger limit is clamped; a page past the end reports 0 | TRUE | `min(n, maxLimit)`; `Store.ListGrants` |
| N12 | Rule 86: unknown parameter refused by name; `client` once and a UUID | TRUE | `clientQuery` |
| N13 | A delete that names one connection (E1, E7, E9 to E14) leaves the approved request row (paragraph under the E table) | TRUE | `DeleteGrant`, `DeleteGrantForUser`, `DeleteGrantsForClient`, `DeleteAllGrants`, `DeleteGrantsForUserClient` touch `oauth_grants` only |
| N14 | "The statements that delete all of one person's connections (E2, E3, E5, E6, E8 ...) also delete that person's approved requests, spent or not, and so do the account changes (E15 to E23)" | IMPRECISE | True for every row named: `DeleteGrantsForUser` has the `pending` CTE, and so do the account statements and the sweep `DeleteUserConnections`. E4 is named in neither sentence: `SetUserPasswordHash` deletes the requests too when the box is ticked. The E4 row itself says nothing of requests |
| N15 | E3, E5, E6 go through `DeleteGrantsForUser` | TRUE | `Service.EndSessionsAndConnections` |
| N16 | E4: all when ticked; sessions and epoch either way | TRUE | `users.sql` lines 119 to 140 |
| N17 | E15: connections and sessions only when the role changes; keys either way | TRUE | `users.sql` lines 478 to 497; `SetRoleUnlessLastAdmin` sweeps connections only when `changed` |
| N18 | E20, E21: plus sessions and passkeys | TRUE | `ClearFactors` |
| N19 | E22: plus sessions | TRUE | `password_reset.sql` lines 46 to 62 |
| N20 | E23: plus sessions; connections only with `end_connections` | TRUE | `RemoveUserPasskey` |
| N21 | Rule 51: no row updated is `404 request_not_found`, all rolled back | TRUE | `Service.Approve` |
| N22 | Rule 56: grant type, then client, then code or token; Basic challenge only when Basic was sent | TRUE | `handleConnectionToken` |
| N23 | Rule 57: a missing `code` or `code_verifier` is `400 invalid_request` and spends nothing | TRUE | handler, before `Exchange` |
| N24 | Rule 58 as rewritten | TRUE | as F2 |
| N25 | Rule 65: a disabled owner gets nothing and the spend commits | TRUE | `Service.Refresh` |
| N26 | Rule 65: a narrower `scope` narrows the access token; one outside the connection's is `400 invalid_scope`, rolled back | TRUE | `Service.Refresh`, `tokenResult` |
| N27 | Rule 65: the new refresh token keeps the connection's full scopes | TRUE | `NewToken{... Kind: refresh, Scopes: sp.Scopes}` |
| N28 | Rule 68: the answer's five members; three outcomes are one `invalid_grant` | TRUE | `handleConnectionToken` |
| N29 | Rule 19: `strings.TrimSpace`, then 1 to 100 code points | TRUE | `ValidName` |
| N30 | Rule 42: the five middlewares on approve, in order | TRUE | `connectRouter` |
| N31 | Rule 43: unavailable, then `403 session_required` for a machine actor | TRUE | `connectOpen` |
| N32 | Rule 31: the authorize order and the three page errors | TRUE | `handleConnectionAuthorize` |
| N33 | Rule 40: the cookie's name and attributes | TRUE | `connectCookie`, the `http.SetCookie` call |
| N34 | Rule 73 and rule 74: the refusal conditions and the actor | TRUE | `ConnectionAuth`; `LookupConnectionToken` |
| N35 | Rule 76: the challenge value | TRUE | `mcpChallengeValue` |
| N36 | Audit table: which E rows write which action | TRUE | `grants.go`, `tokens.go` |
| N37 | Interfaces: the revoke row | TRUE | as F4 |
| N38 | [[data-mcp-connections]], `redirect_uris` row | TRUE | `Service.Register` |

## Gap list

1. Rule 47, once corrected, should say all three loopback spellings can appear, because the consent
   page opens "Details" when the server's host and the URI disagree and a rebuilder must produce the
   same string a browser's `URL.hostname` gives.
2. Rule 83's `500` sentence should name rule 85's routes (N9).
3. State diagram, the new edge "owner disabled, deleted or a service account, refresh spends the
   last token". The code has it. It is close to unreachable: disabling or deleting an account
   deletes its connections in the same statement (E16, E17), and a service account cannot approve
   one (rule 50). It is a guard for a race. One clause in the caption saying so would stop a reader
   taking it for an ordinary path.
4. E4 and the approved requests (N14).

## Diagram check

- Sequence diagram: unchanged and correct.
- State diagram: correct by the code, with the note of gap 3.

## Required fixes

1. Rule 47. Old: "and `return_host` is derived from that URI as a browser spells its host
   (`127.0.0.1` or `[::1]`, never `localhost`; rule 48)". New: "and `return_host` is the host of
   that URI as a browser spells it: lower case, an IPv6 literal in brackets, and not normalised, so
   a loopback URI gives `localhost`, `127.0.0.1` or `[::1]` as it was registered (rule 48)". Add a
   citation of `backend/internal/server/handler_connect.go#displayHost`.
2. Rule 48: after "so `127.0.0.1` and `[::1]` in brackets" add "and `localhost` when the URI says
   `localhost`".
3. Rule 83. Old: "the routes of this rule and of rule 86 answer `500`". New: "the routes of this
   rule and of rules 85 and 86 answer `500`".
4. Paragraph under the E table. Old: "and so do the account changes (E15 to E23)". New: "and so do
   the account changes (E15 to E23) and the person's own password change when the box is ticked
   (E4)".

## What I could not check

- No Go test was run. Edge case 11 (no deadlock between a spend and a delete) still rests on the
  lock order; the note now says so in a callout.
- The other columns and tables of [[data-mcp-connections]] were not re-sampled: its own recheck
  ([[data-mcp-connections-recheck-review]]) covers them, and only the re-opened row was read here.
- The UI bullets were not re-read.

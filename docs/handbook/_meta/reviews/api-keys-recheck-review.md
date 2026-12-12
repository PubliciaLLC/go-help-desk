---
title: "Review: api-keys (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: api-keys (recheck)

Second-pass accuracy review of [[api-keys]] at the pinned commit, after the note failed its first
review ([[api-keys-review]]) and a fixer applied the findings. Reviewer: Fable. Zero-tolerance area
(machine credentials). Each first-round finding was checked against the code, not against the first
review, and a new sample was drawn, weighted to the text the fixer added.

## Summary verdict

**FAIL (second time). The note goes to a full re-verification by Opus.**

All eight first-round fixes are applied, and seven of them are true as now written. The eighth is
the paragraph that failed the note the first time, "Errors on create, in the order the code tests
them". Its handler and insert lists are now right. Its first list, the route-level refusals, is
still not in the order the code tests them on either route, and it contradicts rule 8 of the same
note. That is an ordering claim about which refusal a credential receives, in a zero-tolerance note,
so it is counted WRONG. One sentence the fixer added without being asked is IMPRECISE: rule 38 now
says the key budget is shared with "the account's OAuth client tokens", which no account that can
be given a key today has.

Both defects are confined to one sentence each and the exact replacement text is below. Everything
else sampled is true. The WRONG verdict is the stricter of two defensible readings; the reason is
set out at N12 so that the coordinator can weigh it.

Counts: 26 new claims checked, 1 wrong, 1 imprecise, 0 unverifiable. First-round findings: 8 of 8
applied; 7 true as applied, 1 (fix 1) true in the two lists the review named and wrong in the
route list that stands in front of them.

Method: code read at the worktree HEAD. No Go test was run (the shared Postgres is in use by
another agent); no schema probe was needed. Files opened: `handler_admin_credentials.go`,
`handler_me_apikeys.go`, `routes.go`, `respond.go`, `middleware/auth.go`, `middleware/reauth.go`,
`middleware/actorlimit.go`, `middleware/connection.go`, `authstore/authstore.go`,
`userstore/userstore.go`, `domain/auth/scope.go`, `domain/auth/apikey.go`, `queries/auth.sql`,
`queries/users.sql`, and DESIGN.md, section "Credential Scopes".

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Interfaces: the ordered error list was out of order and missed three answers (WRONG) | rewritten | Handler part: yes. `handleCreateAPIKey` tests the name, then the owner lookup (`404`), deleted (`404`), service account, requester, administrator, disabled, then scopes, then expiry. Insert part: yes. `Store.createAPIKey` reads the creator first (`ErrSessionStale`, `401 session_ended` in `handleError`), then the owner (`ErrNotFound`), then `refusal`: deleted, disabled, service account (`409 service_account` in `handleError`), requester, role changed (`409 conflict`), cap (`409 too_many_keys`). Route part: WRONG, see N12 |
| 2 | Security note 5 misreported DESIGN.md (WRONG) | rewritten | Yes. DESIGN.md, section "Credential Scopes", has the bullet "Keys can't make keys". The comment above `ResourceCredentials` still says a key with `credentials:write` "can mint another credential" |
| 3 | Rule 8: order on the administrator route | added | Yes. `adminRouter`: `RequireRole(admin)`, `RequireMFA` on the router; `RequireResource(credentials)` on the `/api-keys` group; `DenyMachineCredentials`, `RequireRecentAuth` on the POST. `RequireScope` answers `403 insufficient_scope`; `DenyMachineCredentials` answers `403 session_required` |
| 4 | Rule 12: "first" on `/me` | reworded | Yes. On `/me` the order is `mayCreateAPIKeys`, `decodeJSON`, `validateCredentialName`, the `user_id` refusal |
| 5 | Rule 32: three cases left out | added | Yes, all three. The `held` step feeds `target`, and `revoked` deletes over `target`; `k.scopes <@ keep` holds for an empty array, and `cardinality(keep) = 0` deletes everything for a requester; `All` offers neither `users:write` nor `settings:write` (`offeredWritable`), and `SetRoleUnlessLastAdmin` passes the new role's ceiling as `keep_scopes` to both statements |
| 6 | Scopes row of the Interfaces table | reworded | Yes. `GET /scopes` is in a group with `RequireResource(credentials)` under `RequireRole(admin)`; `handleListScopes` answers `400 bad_request` for a `role` that is not `admin` or `staff` |
| 7 | Flow 1: three store outcomes missing | added | Yes. The seven outcomes are in the store's own order |
| 8 | Edge cases 15 and 16: callouts | moved and added | Yes |

Gap items of the first review: rule 6 now names `APIKeyID` (true: `APIKeyAuth` sets it, and
`handleDeleteAPIKey` compares it); rule 19 now says a blank string counts as omitted (true:
`strings.TrimSpace(*expiresAt) == ""`); rule 38 now names the shared budget, and says more than is true (N10).

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | The actor carries `APIKeyID`, compared by the revoke route (rule 6) | TRUE | `APIKeyAuth`; `handleDeleteAPIKey`: `a.Machine && id != a.APIKeyID` is `404` |
| N2 | Administrator route: role, second factor and scope run before the machine refusal (rule 8) | TRUE | `routes.go` lines 197, 198, 418, 426 |
| N3 | A staff key gets `403 forbidden` there (rule 8) | TRUE | `RequireRole(admin)` is first |
| N4 | Self-service route: machine refusal before the fresh proof; a stale proof is `403 reauth_required` on both (rule 8) | TRUE | `meRouter` group: `DenyMachineCredentials`, `RequireMFA`, then `RequireRole(admin, staff)` and `RequireRecentAuth` on the POST; `RecentAuthOrRefuse` |
| N5 | The name rule: trimmed, 1 to 100 runes, no control, Cf, Zl or Zp (rule 12) | TRUE | `validateCredentialName`, `maxCredentialNameRunes = 100`, `unprintableInName` |
| N6 | A blank `expires_at` counts as omitted (rule 19) | TRUE | `checkKeyExpiry` |
| N7 | Setting the role already held deletes the keys outside its ceiling (rule 32) | TRUE | `users.sql` `held`, `target`, `revoked`; the sweep `RevokeAPIKeysOutsideScopes` runs in both cases |
| N8 | A key with no scopes survives every change except one to requester (rule 32) | TRUE | `<@` on an empty array; `cardinality(...) = 0` |
| N9 | An administrator's key holding `users:write` or `settings:write` is deleted on any role change (rule 32) | TRUE | neither string is in `All`, so neither is in any `keep_scopes` |
| N10 | "That budget is also shared with the account's OAuth client tokens and MCP connection tokens, because each of them sets `Machine`" (rule 38) | IMPRECISE | The mechanism is right: the bucket is `user:<UserID>:machine` (`actorBucket`). A connection token's actor has the person's id (`ConnectionAuth`), so that half is true. An OAuth client token's actor has the id of the client's own service user (`BearerAuth` refuses any owner that is not a service account), and a service account cannot be given a key (`service_account_cannot_own_key`; `NOT u.service_account` in `CreateAPIKey`). So a person's keys never share a budget with the OAuth clients that person made: each client has a budget of its own. The sentence holds only for a key a service account was given before that rule, which migration `000072` does not delete. A reader takes it to mean the opposite of what happens. The first review asked for connection tokens only |
| N11 | The budget, 300 by default, 0 turns it off, reads not counted (rule 38, Configuration) | TRUE | `config.go` line 79 and line 174; `isRead` |
| N12 | "Errors on create, in the order the code tests them. Routes first: `403 session_required` ..., `403 reauth_required` ..., `403 api_keys_not_allowed` ..., `403 forbidden` ..., `403 insufficient_scope`" (Interfaces) | **WRONG** | The five route-level answers are listed in an order neither route tests. Administrator route (`adminRouter`): `forbidden`, (`mfa_required`), `insufficient_scope`, `session_required`, `reauth_required`. Self-service route (`meRouter`): `session_required`, (`mfa_required`), `forbidden`, `reauth_required`, then `api_keys_not_allowed` in the handler. A rebuild that follows the list gives an administrator's key without `credentials:write`, and a staff key, `403 session_required` on the administrator route, where the code gives `403 insufficient_scope` and `403 forbidden`. Rule 8 gives the administrator order correctly, so the note contradicts itself. The softer reading: the paragraph says "in order" again for the handler and the insert lists and not for the route list, so the writer may have meant the route list as a set. The opening sentence makes no such exception, and the first review failed this paragraph for the same kind of error, so the stricter reading is applied. The list also leaves out `401 unauthorized` and `403 mfa_required` |
| N13 | Handler order of the create errors (Interfaces) | TRUE | `handleCreateAPIKey`, `handleCreateMyAPIKey` |
| N14 | Insert order and codes (Interfaces) | TRUE | `Store.createAPIKey`, `refusal`, `keyCreateError`, `handleError` |
| N15 | Flow 1, the store's seven outcomes | TRUE | as N14 |
| N16 | Flow 1, the route chain line | TRUE | `meRouter` |
| N17 | Security note 5 as rewritten | TRUE | DESIGN.md, section "Credential Scopes"; `scope.go` comment |
| N18 | Scopes row: an administrator's session, or an administrator's key with `credentials:read`; other `role` values are `400` | TRUE | `handleListScopes`; `routes.go` line 412 to 414 |
| N19 | What a key cannot change (rule 25) | TRUE | `DenyMachineCredentials` on: user writes (lines 217 to 229), OAuth client create, rotate and delete (438 to 443), webhook create, edit and reapprove (454, 455, 461), SAML and OIDC saves (391, 397), the email template group (473) |
| N20 | A requester gets `403 forbidden` from the route's role check on `POST /me/api-keys` (rule 10) | TRUE | `RequireRole(admin, staff)` on the POST |
| N21 | `GET /me/api-keys` and `DELETE /me/api-keys/{id}`: any signed-in session past the second factor (Interfaces) | TRUE | group at lines 599 to 603 has no second role check |
| N22 | 22, 4, 0 (Concepts, rule 14) | TRUE | 13 resources; 13 read and 9 write strings in `All`; `ScopesForRole` |
| N23 | Expired at the instant (rule 36) | TRUE | `Expired`: `!now.Before(*k.ExpiresAt)` |
| N24 | Last-used stamp: inline, five minutes, cancellation removed (rule 37) | TRUE | `APIKeyAuth`, `apiKeyUsedGranularity` |
| N25 | The pause rule and the reapprove statement (rules 39, 41) | TRUE | `auth.sql` lines 183 to 208 |
| N26 | Audit fields of `api_key_issued` (audit table) | TRUE | `auditAPIKey` |

Citations checked for meaning: the SQL line citations of rules 21, 22, 29, 31, 32, 39 and 41 land
on the statement or on its `-- name:` line (`auth.sql` 1, 44, 63, 183, 187; `users.sql` 287, 391,
428, 479, 503). All support their sentences.

## Gap list

1. Rule 8 and DESIGN.md disagree in one detail and the note does not flag it. DESIGN.md, section
   "Credential Scopes", says "An administrator's API key gets `403 session_required` on both". On the
   administrator route that is true only for a key with `credentials:write`; a key without it gets
   `403 insufficient_scope` first, as rule 8 says. The conventions ask for a question callout where
   code and DESIGN.md differ.
2. The callout under edge case 14 quotes DESIGN.md as "stays open to a key". The text is "Listing and
   revoking stay open to a key". The Open questions section quotes it correctly.
3. The create error list does not name `401 unauthorized` (no credential) or `403 mfa_required` and
   `403 password_change_required` (`RequireMFA`).

## Diagram check

- Create sequence: matches. The store outcomes are complete and in order.
- Key judged per request: matches `APIKeyAuth`.
- Lifecycle: matches.

## Required fixes

1. Interfaces, errors paragraph. Old: "Routes first: `403 session_required` (a machine credential, on
   both routes), `403 reauth_required` (a stale proof), `403 api_keys_not_allowed` (staff with the
   setting off, `/me` only), `403 forbidden` (a role the route does not admit), and `403
   insufficient_scope` (an administrator's key without `credentials:write`, admin route only)."
   New: "Routes first. On the administrator route, in order: `401 unauthorized` (no credential),
   `403 forbidden` (not an administrator), `403 mfa_required`, `403 insufficient_scope` (a key
   without `credentials:write`), `403 session_required` (any other machine credential), `403
   reauth_required` (a stale proof). On the self-service route, in order: `401 unauthorized`, `403
   session_required` (a machine credential), `403 mfa_required`, `403 forbidden` (a requester), `403
   reauth_required`, and then, first in the handler, `403 api_keys_not_allowed` (staff with the
   setting off)."
2. Rule 38. Old: "That budget is also shared with the account's OAuth client tokens and MCP
   connection tokens, because each of them sets `Machine`." New: "That budget is also shared with
   the account's MCP connection tokens, because a connection token's actor has the same user id and
   sets `Machine`. An OAuth client's tokens act as the client's own service user, which cannot be
   given a key, so each client has a machine budget of its own." Add a citation of
   `backend/internal/middleware/connection.go#ConnectionAuth` and of
   `backend/internal/middleware/auth.go#BearerAuth`.
3. Add a question callout for gap 1. Correct the quotation of gap 2.

## What I could not check

- No Go test was run. Test bodies were not re-read this round except where a new claim cited one;
  the first review read them.
- Whether any service account still owns a key from before the owner rule on a live database.
  Migration `000072` deletes the keys of deleted, disabled and requester owners only, so such a key
  would survive, and for that one account the sentence of N10 would hold.
- Whether a test pins the two administrator-route refusals of N12 for a key. The order was read
  from `routes.go`.
- The frontend files under UI were not opened.

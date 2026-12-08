---
title: "Review: mcp-connections"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: mcp-connections

First accuracy review of [[mcp-connections]] at the pinned commit. Zero-tolerance area (MCP
connections, security). Every numbered rule (98), every row of the table of callers that end a
connection (E1 to E25), every edge case (22) and the audit, interface, configuration and security
sections were traced to the code. No Go test that needs the database was run this round (another
agent held the shared Postgres); test bodies were read instead. The citation checker
(`tools/handbookcheck`) was run and reports nothing for this note.

## Summary verdict

**PASS WITH FIXES.** No claim was found WRONG. Five claims are IMPRECISE, three citations do not
carry the whole sentence they are attached to, and one claim could not be checked without running
a test. The writer's ten riskiest claims (rules 7, 23, 35, 50, 64, 65, 70, 73, 86 and the E table,
E5 and E21 included) are all true as written. The note does not describe the unmerged S1
restricted-session work: it describes `factor_enrolled` (E5) as the pinned code has it, and has no
`owner_factor_change`, no restricted session and no `mfa_cleanup_required`.

Counts: 204 claims checked (98 rules, 25 E rows, 22 edge cases, 59 others), 0 wrong, 5 imprecise,
1 unverifiable. Citation shortfalls: 3 (the claims themselves are true).

One error was confirmed in **another** note while checking rule 23: [[data-mcp-connections]], table
`oauth_public_clients`, column `redirect_uris`, says the URIs are stored "in their key form
(loopback ports removed)". That is WRONG. See "Correction for data-mcp-connections" below.

## Findings that need a fix

| # | Location | Verdict | What the note says | What the code does | Fix |
|---|---|---|---|---|---|
| F1 | Rule 10 | IMPRECISE | "A rate-limit refusal on the root endpoints is `429 temporarily_unavailable` ... with `Retry-After` in whole seconds, at least 1" | True for token and revoke only (`connections.go#oauthAllow`). Authorize answers a `302` to `/connect?error=rate_limited` (rule 31). Register answers `429` with a fixed `Retry-After: 3600`, not the time left in the window (rule 16). | "A rate-limit refusal on `/oauth/token` and `/oauth/revoke` is `429 temporarily_unavailable` ... at least 1; register and authorize differ (rules 16 and 31). On all four, a counter that cannot be read is `500 server_error`, never 'go ahead'." |
| F2 | Rule 58 | IMPRECISE | "the spend commits whatever follows" | The spend commits for every refusal (the function returns nil). It is rolled back on a store fault and when the token insert finds the connection deleted (`ErrGrantGone`, rule 67): `connectionstore/runner.go#Runner.InTx` commits only on nil. | "the spend commits for every refusal that follows; only a store fault, or the connection being deleted under the insert (rule 67), rolls it back." |
| F3 | E table, Scope column: E4, E20, E21, E22, E23 (and E15) | IMPRECISE | E4 "all"; E20 "all"; E21 "all"; E22 "all"; E23 "all", while E15 to E19 say "all, plus sessions" | Every one of these statements also ends sessions: `SetUserPasswordHash` deletes every session whether or not the box is ticked and always bumps the epoch; `ClearFactors` (E20, E21, the same statement as E19) deletes every session and every passkey; `UnlockUser` and `RedeemPasswordResetToken` delete every session; `RemoveUserPasskey` deletes every session but `keep_session` (empty for the administrator). E15 also deletes the keys outside the new role's ceiling. A reader takes "all" beside "all, plus sessions" to mean the sessions survive. | E4: "all (sessions end and the epoch is bumped with or without the box)". E20 and E21: "all, plus sessions and passkeys". E22, E23: "all, plus sessions". E15: "all, plus sessions and the keys outside the new role's ceiling". |
| F4 | Interfaces, `POST /oauth/revoke`, "Who may call" | IMPRECISE | "anyone holding the token" | The token deletes nothing unless the request also names the `client_id` the connection belongs to (rule 70, `GrantByTokenAndClient`). | "anyone holding the token and naming its `client_id`" |
| F5 | Rule 25, last clause of the loopback sentence | IMPRECISE | "unless the issuer is itself loopback and the port (80 when absent) equals the issuer's port" | Both sides fall back to 80: `effectivePort(u.Port()) == effectivePort(portOf(ownHost))`. The issuer drops `:443`, so for an issuer of `https://localhost` the refused loopback port is 80, not 443. | "unless the issuer is itself loopback and the two ports are equal, each read as 80 when absent (the issuer's default port has already been dropped, so an `https://localhost` issuer refuses loopback port 80)". |

Citation shortfalls (the sentence is true by the code; the cited test does not pin all of it):

| # | Location | What is not pinned | Fix |
|---|---|---|---|
| C1 | Rule 86 | "100 a page by default and at most 200". `TestAdminConnections_ListPages` uses `limit=2` and never the default or the cap. The source is `handler_tickets.go#pageParams` (`restPageDefault, restPageMax = 100, 200`; a larger limit is clamped). | Add a src citation of `backend/internal/server/handler_tickets.go#pageParams`. |
| C2 | Rule 65 and edge case 14 | "the spend commits" / "the refresh token stays spent". `TestRefresh_DisabledOwnerRefused` checks `invalid_grant` and "no new pair" only; it never reads `used_at`. | Keep the src citation; add a question callout that no test pins the spent state, or cite the code alone for that half. |
| C3 | Rule 42 | The order of the five middlewares on approve. `TestRoutePolicy_EveryMachineRouteIsListed` pins the class and the step-up, not the order. The order is in `routes.go#Server.connectRouter`, which is cited. | No text change needed; say the order comes from the source. |

## Claims table: rules

Evidence is the file and symbol read; all paths are under `backend/` unless they start with `frontend/`.

| Rule | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | `server/connections.go#Server.connectionsEffective`: nil service, `usableBaseURL`, `MCPConnectionsEnabled`, `mcpOn`, read per call |
| 2 | TRUE | `connections.go#usableBaseURL`, `loopbackHost` (four refusals, each with a sentence) |
| 3 | TRUE | `oauth_metadata.go#Issuer` drops `:443` / `:80`; "" when unusable |
| 4 | TRUE | `connections.go#Server.mcpOn` logs ERROR and answers false; `mcp_challenge.go#Server.connectionsState` returns the error of either read |
| 5 | TRUE | `rootmux.go#NewRootMux`; `spa.go#SPAHandler.ServeHTTP` `http.NotFound` for the two prefixes |
| 6 | TRUE | `oauth_server.go#Server.OAuthHandler` (six `Use` lines in that order); `oauthRequestLogger` logs method, path, status, ms |
| 7 | TRUE | `oauth_server.go#oauthCORS`: skipped for authorize (with or without a trailing slash); `OPTIONS` answered 204 in the middleware, which chi runs before routing; test body `TestOAuthCORS` read |
| 8 | TRUE | `oauthNotFound`, `Server.oauthMethodNotAllowed` |
| 9 | TRUE | `connections.go#oauthError` |
| 10 | IMPRECISE | F1 |
| 11 | TRUE | `oauth_server.go` four `r.Get` lines; `oauth_metadata.go#Server.handleProtectedResource` |
| 12 | TRUE | `oauth_metadata.go#Server.handleAuthorizationServer` (twelve members, as listed) |
| 13 | TRUE | `effectiveIssuer`, `oauthJSON` (`no-store`, `no-cache`) |
| 14 | TRUE | `oauth_register.go#Server.handleOAuthRegister`, `readRegistration` (`16 << 10`; a JSON `null` body is refused) |
| 15 | TRUE | `readRegistration` reads four members |
| 16 | TRUE | `handleOAuthRegister`, `nameDigest`; `ratelimit.go#Limiter.storeKey` gives `name:key`; `queries/rate_limit.sql` `TakeRateLimit` is one statement |
| 17 | TRUE | `refund` on `err != nil \|\| !created` |
| 18 | TRUE | `connection/service.go#Service.Register`; the two descriptions are the handler's |
| 19 | TRUE | `rules.go#ValidName`, `service.go#softwareField`; migration CHECK `char_length BETWEEN 1 AND 100` agrees |
| 20 | TRUE | `rules.go#validText` |
| 21 | TRUE | `rules.go#MetadataHash`, `HashKey` |
| 22 | TRUE | `Service.Register` (`found` returns with `created` false; `ErrClientExists` re-reads); handler always answers 201 |
| 23 | TRUE | `rules.go#NewClientID`, `MaxUnusedClients = 1000`; `EvictUnusedClients` `LIMIT greatest(0, count - (1000 - 1))`; `NewClient.RedirectURIs: in.RedirectURIs`; test body read (count is 1,000 after the 1,001st) |
| 24 | TRUE | `handleOAuthRegister` body map; test body `TestRegister_Created` read |
| 25 | IMPRECISE | F5; every other clause TRUE against `rules.go#ParseRedirect`, `validHost` |
| 26 | TRUE | `rules.go#Matches`, `loopbackKey`; `Service.resolveRedirect` keeps the presented URI |
| 27 | TRUE | `allowlist.go#ParseAllowList` |
| 28 | TRUE | `allowlist.go#AllowList.Admits`, `underPrefix`, `cleanPath` |
| 29 | TRUE | `oauth_register.go#Server.redirectAllowList`; `AllowList{set: true}` admits nothing |
| 30 | TRUE | five call sites read |
| 31 | TRUE | `oauth_authorize.go#Server.handleConnectionAuthorize` |
| 32 | TRUE | `Service.Authorize` order: shape, lookup, redirect, repeated |
| 33 | TRUE | `Service.Authorize` switch, then `Scopes`, then `Resource` |
| 34 | TRUE | `Service.Authorize` stores `ErrorCode`; state kept only when valid and not empty |
| 35 | TRUE | `InsertAuthorizationRequestUnderCaps`: two counts with `user_id IS NULL`, the third without; constants 10, 100, 100000; test body read |
| 36 | TRUE | `service.go#originKey`; `connectionstore/store.go#Store.InsertRequest` |
| 37 | TRUE | `rules.go#Resource`, `originOf` |
| 38 | TRUE | `rules.go#Scopes`, `parseScopes`, `scopeSet` |
| 39 | TRUE | `Service.Authorize`, `NewSecret`, `RequestTTL` |
| 40 | TRUE | `oauth_authorize.go#connectCookie` and the `http.SetCookie` call |
| 41 | TRUE | no `MarkClientUsed` in `Authorize` |
| 42 | TRUE | `routes.go#Server.connectRouter`; `auth/session.go#RecentAuthWindow` = 15 min; the `/api` chain has the origin guard (C3 on the citation) |
| 43 | TRUE | `handler_connect.go#Server.connectOpen` |
| 44 | TRUE | `Server.connectLimit`; `respond.go#tooManyAttempts` writes `rate_limited` |
| 45 | TRUE | `readHandle`, `checkHandle` |
| 46 | TRUE | `GetConnectRequest`, `RequestHandleExists`, `connectError` |
| 47 | TRUE | `Server.handleConnectRequest` error branch; `redirectOf` fails first (404), then the allow-list (403) |
| 48 | TRUE | `handleConnectRequest`, `defaultScopes`, `registrableDomain` (see gap G1 on `redirect.host`) |
| 49 | TRUE | `Server.handleConnectApprove` |
| 50 | TRUE | `Service.Approve`: `chosenScopes` before the transaction; then `LockUser` (403 `forbidden`), `SessionLive` (401 `session_ended`), `findRequest`, error request (404), role (400), scopes (400), `ParseRedirect` and `Admits` (403); statuses from `connectError`; SQL `LockUserForGrant`, `ApprovingSessionLive` |
| 51 | TRUE | `Service.Approve` second half; `InsertGrantUnderCap` counts with no expiry filter |
| 52 | TRUE | `NewGrant{...}`, `GrantTTL` |
| 53 | TRUE | `rules.go#RedirectTo` (`url.Values.Encode` sorts: code, iss, state); `expireConnectCookie` |
| 54 | TRUE | `Service.Deny`, `Server.handleConnectDeny` |
| 55 | TRUE | `oauth_token.go#Server.handleConnectionToken`, `readOAuthForm`; `config.go` default 600; `Limiter.TakeWithLimit` allows all at `limit <= 0` |
| 56 | TRUE | `oauthClientID`, `Service.Client` |
| 57 | TRUE | handler check, then `Service.Exchange` checks `Resource` before the transaction |
| 58 | IMPRECISE | F2; the lock and the spend statement are TRUE (`Store.SpendCode`, `LockGrantOfCode`, `SpendAuthorizationCode`) |
| 59 | TRUE | `Service.Exchange` refusal condition; `rules.go#VerifyPKCE` |
| 60 | TRUE | `Store.ReplayedCodeGrant` (a NULL `grant_id` is not a replay; the FK is `ON DELETE SET NULL`), `Service.revokeReplay` |
| 61 | TRUE | `Service.Exchange`, `InsertToken` `LEAST(...)`, `MarkClientUsed`, `TouchGrant` |
| 62 | TRUE | handler; `Service.Refresh` checks `Resource` and `parseScopes` before the transaction |
| 63 | TRUE | `Store.SpendRefresh`, `LockGrantOfRefreshToken`, `SpendRefreshToken` |
| 64 | TRUE | `SpentRefreshToken`: `(clock_timestamp() - used_at) <= grace`, `WHERE token_hash AND kind = 'refresh' AND used_at IS NOT NULL` (no client, no expiry) |
| 65 | TRUE | `Service.Refresh`: `return nil` after the spend for a disabled owner; new refresh token gets `sp.Scopes`; `ErrInvalidScope` is returned so the transaction rolls back (C2 on the citation) |
| 66 | TRUE | no `MarkClientUsed` or `TouchGrant` in `Refresh` |
| 67 | TRUE | `Store.InsertToken`, `Service.tokenResult`, `Runner.InTx` via `dbretry.Do` |
| 68 | TRUE | handler answer map; `InsertToken` returns `floor(...)`; `invalidGrantDesc` |
| 69 | TRUE | `oauth_revoke.go#Server.handleConnectionRevoke` |
| 70 | TRUE | `Service.Revoke`, `GrantByTokenAndClient` (no kind, no state); handler discards `conflict` |
| 71 | TRUE | `server.go#Server.ProtectMCP` |
| 72 | TRUE | `middleware/connection.go#ConnectionAuth`; `bearerScheme = "Bearer "` |
| 73 | TRUE | `ConnectionAuth` refuse conditions; `Service.LookupToken` returns before the store for any string without `ghd_at_`; `LookupConnectionToken`; test body read (twelve refusals, same body and challenge) |
| 74 | TRUE | `ConnectionAuth` `setActor` |
| 75 | TRUE | `connectionUsedGranularity`, `context.WithoutCancel`, WARN |
| 76 | TRUE | `mcpChallengeValue`, `mcpResourceSuffix` |
| 77 | TRUE | `Server.mcpChallenge`; `Server.mcpEnabled` is outside the authenticators |
| 78 | TRUE | `actorlimit.go#actorBucket` |
| 79 | TRUE | `credential.go#CredentialOf` |
| 80 | TRUE | `mcp/server.go#sessionOwner` has `grantID`; `ownerOf` |
| 81 | TRUE | test table read: 9, 6, 11, 6, 11 |
| 82 | TRUE | `auth.go#SessionAuth` (`hasExplicitCredential`); `ConnectionAuth` only in `ProtectMCP` |
| 83 | TRUE | `handler_me_connections.go`; `routes.go#Server.meRouter` group |
| 84 | TRUE | `handler_me.go#Server.handleGetMe` |
| 85 | TRUE | `routes.go#Server.adminRouter`; `handler_admin_connections.go` |
| 86 | TRUE | `clientQuery`, `handleListAllConnections`, `handleDeleteAllConnections`; `ListGrants` `ORDER BY c.client_name NULLS LAST, g.created_at DESC, g.id`; `pageParams` 100 and 200 (C1 on the citation) |
| 87 | TRUE | `connections.go#Server.oauthLimitKey` |
| 88 | TRUE | `Server.buildOAuthLimiters` and the constants |
| 89 | TRUE | `handler_admin_settings_connections.go#Server.refuseConnectionSettings` |
| 90 | TRUE | `checkRedirectHosts` |
| 91 | TRUE | `admin/settings.go` `stepUp := SettingPolicy{WriterStepUp, DumpShown}` for both keys |
| 92 | TRUE | `handler_admin_settings.go#Server.handleGetSettingsPolicy` |
| 93 | TRUE | `Service.ReadMCPConnectionsEnabled`; `handler_setup.go` passes `usable`; `setupstore.go` writes the key |
| 94 | TRUE | `Server.connectionsNeedHTTPS`, `Server.noteUnlistedProxy` |
| 95 | TRUE | `Server.LogConnectionsNotice` |
| 96 | TRUE | `cmd/server/main.go#runConnectionCleanup`, 10 min, 2 min, WARN per joined error |
| 97 | TRUE | `grants.go#Service.Cleanup` and the four `Cleanup*` statements |
| 98 | TRUE | `MarkClientUsed` SQL; its two callers are `Approve` and `Exchange` |

## Claims table: every event that ends a connection

Every statement that deletes `oauth_grants` was found by searching `backend/queries/*.sql`
(18 statements: 7 in `oauth_connections.sql`, 9 in `users.sql`, 1 in `password_reset.sql`, 1 in `webauthn.sql`) and every caller of each was traced.
No deletion path is missing from the table.

| Row | Verdict | Evidence |
|---|---|---|
| E1 | TRUE | `handler_me_connections.go#Server.handleDeleteMyConnection` calls `RevokeOne(a.UserID, a.UserID, id, "owner")` |
| E2 | TRUE | `RevokeAllForUser(..., "owner")`; `Store.DeleteGrantsForUser` runs `LockUserForConnectionEnd` first; the statement deletes every request row with that `user_id` |
| E3 | TRUE | `handler_me_sessions.go#Server.handleRevokeMySessions` with `disconnect_apps`; `EndSessionsAndConnections(&a.UserID, ..., "owner_sign_out", nil)`; grants, then `EndSessions` |
| E4 | TRUE, scope IMPRECISE (F3) | `user/service.go` calls `Store.SetPasswordHash(..., disconnectApps)`; reason `owner_password`, actor `&id` |
| E5 | TRUE | `handler_passkeys.go#Server.writeSessionAfterNewFactor(..., first)` with `first = !a.FactorVerified` from both callers (`handler_passkeys.go` and `handler_me.go`); reason `factor_enrolled`, `&asking.Epoch` |
| E6 | TRUE | `handler_passkeys.go#Server.refuseSuspectedClone`: actor nil, `passkey_suspect` |
| E7 | TRUE | `handleDeleteUserConnection`: `RevokeOne(actor, id, grant, "admin")` |
| E8 | TRUE | `handleDeleteUserConnections`: `RevokeAllForUser(actor, id, "admin")` |
| E9 | TRUE | `Service.RevokeAllForClient`: one `revokedEntry` per row, `admin_app` |
| E10 | TRUE | `Service.RevokeAll`, `allRevokedEntry` (entity `oauth_connections`, nil UUID, no reason) |
| E11 | TRUE | `Service.Revoke`, `clientRevokedEntry` (no actor, `ViaAPI`, `CredentialOAuthToken`, `&g.ID`) |
| E12 | TRUE | `Service.revokeReplay`, `codeReplayedEntry` |
| E13 | TRUE | `Service.revokeReplay`, `refreshReusedEntry` |
| E14 | TRUE | `Service.Approve` `DisconnectOlder` branch; actor `in.UserID`, `replaced` |
| E15 | TRUE, scope IMPRECISE (F3) | `Store.SetRoleUnlessLastAdmin`: sweep only when `row.RoleChanged`; SQL `t.role IS DISTINCT FROM` |
| E16 | TRUE | `Store.DisableUnlessLastAdmin` |
| E17 | TRUE | `Store.SoftDeleteUnlessLastAdmin` |
| E18 | TRUE | `Store.AdminSetPassword`, `password_reset` |
| E19 | TRUE | `user/service.go` calls `ClearFactors(id, actorID, ConnReasonMFAReset)` |
| E20 | TRUE, scope IMPRECISE (F3) | `cmd/server/resetfactors.go`: `ClearFactors(u.ID, nil, ConnReasonMFAReset)` |
| E21 | TRUE, scope IMPRECISE (F3) | `cmd/server/unlock.go`: `ClearFactors(u.ID, nil, ConnReasonUnlocked)` then `Unlock`, both on `userstore.New(q)` over the command's transaction; one `connections_revoked` entry results because the second finds none |
| E22 | TRUE, scope IMPRECISE (F3) | `passwordresetstore.go#Store.Redeem`: statement, `DeleteUserConnections`, entry with no actor |
| E23 | TRUE, scope IMPRECISE (F3) | `Store.RemovePasskey(..., "", true, actorID)`: `LockUserForConnectionEnd`, `RemoveUserPasskey` with `EndConnections`, sweep |
| E24 | TRUE | `CleanupGrants`, no entry |
| E25 | TRUE | migration 000076: `oauth_grants.user_id` and `.client_id` `ON DELETE CASCADE` |

The sentences under the table are TRUE: E15 to E23 each bump `session_epoch` in the statement
(`RemoveUserPasskey` only with `end_connections`); `Store.ClearMFA` deletes connections and has no
caller outside the store. The list of things that do not end a connection is TRUE; "tightening the
MFA policy" has no citation but holds by exhaustion (no settings write reaches any of the deleting
statements).

## Claims table: edge cases and other sections

| Item | Verdict | Evidence |
|---|---|---|
| Edge 1 | TRUE | `oauth_e2e_test.go` `lifecycleRows`: eleven rows with the reasons listed |
| Edge 2, 3 | TRUE | `ApprovingSessionLive` after `LockUserForGrant`; `DeleteUserConnections` after the statement holds the row (tests read by name, not run) |
| Edge 4 | TRUE | `SetUserRoleUnlessLastAdmin` `upd` matches no row; store skips the sweep |
| Edge 5 | TRUE | test body read |
| Edge 6 | TRUE | test body read |
| Edge 7 | TRUE | test body read; `CleanupGrants` |
| Edge 8 | TRUE | test body read |
| Edge 9, 10 | TRUE | `LockGrantOfRefreshToken` / `LockGrantOfCode` serialise; test body for 10 read |
| Edge 11 | UNVERIFIABLE | the lock order argues it; the test was not run this round |
| Edge 12 | TRUE | `sp.RedirectSent && ...`; the question callout is real |
| Edge 13 | TRUE | the token handler requires a registered client, then `SpentRefreshToken` ignores it |
| Edge 14 | TRUE | by code (C2 on the citation) |
| Edge 15, 16 | TRUE | test bodies read |
| Edge 17, 18, 19 | TRUE | test bodies read |
| Edge 20 | TRUE | `Register` returns the found row and writes nothing |
| Edge 21, 22 | TRUE | test body read; the cleanup loop asks no switch |
| Audit table (4 rows) | TRUE | `connection/entries.go` |
| Audit bullets (4) | TRUE | zero-count paths skip the entry; the three explicit-provenance entries; keys are in `shownKeys` in normalised form; nothing audits register, authorize, deny, refresh, expiry or cleanup |
| Interfaces (20 rows) | TRUE but one | 19 operation ids found in `docs/api/openapi.yaml` at the listed paths and methods; `/mcp/` has none (as the note says); route policy rows match; F4 on revoke |
| Configuration (6 rows) | TRUE | `config.go` (`BASE_URL` required, token default 600, negative refused), `settings.go` |
| Security notes (11 bullets) | TRUE | each restates rules already checked |
| UI (7 bullets, 14 details sampled) | TRUE | `HOLD_MS = 500`, the heading, the unnamed-app line, the administrator line, origin check before following, write pre-set only for a requester whose app asked, four suggestions, the audit link, `!isService`, the "Also disconnect all N connections?" text |

## Diagram check

- Sequence diagram: every arrow matches the handler order (401 with challenge, discovery, register
  with two buckets, authorize with one bucket and the capped insert, consent read, approval
  transaction in the order of rules 50 and 51, exchange with the grant locked before the spend,
  `/mcp` lookup, refresh or revoke). Correct.
- State diagram: correct. One path is not drawn and should be: a refresh by a disabled, deleted or
  service-account owner spends the last refresh token, so the connection goes from Active to
  NoLiveRefresh without waiting 30 days (rule 65). Add the transition or name it in the caption.

## Gaps a rebuilder would have to guess

- G1. The consent answer's `redirect.host` (rule 48) and `return_host` (rule 47) are the host of
  the stored URI as a browser spells it (`127.0.0.1`, `[::1]` in brackets, lower case:
  `handler_connect.go#displayHost`), not the `localhost` that `ParseRedirect` reports. The lists
  (rule 83) and the audit entries use `Redirect.Host`, so they say `localhost` for every loopback
  form. The note states only the second.
- G2. Rule 19: the trim is `strings.TrimSpace`, which removes Unicode white space (a leading
  no-break space is trimmed and the name then passes). The rate-limit name digest (rule 16) trims
  the same way.
- G3. Rule 86: a `limit` that is not a whole number or is below 1, and an `offset` below 0, are
  `400`; a limit above 200 is clamped, not refused; a page past the end reports
  `X-Total-Count: 0` because the total is read from the rows (`Store.ListGrants`).
- G4. Rules 83 and 85: an id that is not a UUID is `400 bad_request` ("invalid ID"); every route
  of the person's and the administrator's lists answers `500` when the server has no connection
  service (`connectionsWired`).
- G5. Rules 56 and 57: the order on the token endpoint is client first (`401 invalid_client`),
  then the missing `code`, `code_verifier` or `refresh_token` (`400 invalid_request`).
- G6. Rule 51: `ApproveAuthorizationRequest` matching no row (the request expired or was approved
  between the read and the update) is `404 request_not_found` and rolls the connection back.
- G7. Rule 86: the organisation-wide list rows also carry `app_id`, `software_id` and
  `software_version` (rule 85 says so for the person's list only).
- G8. The deletes that go through `RevokeOne`, `RevokeAllForClient`, `RevokeAll`, `Revoke`,
  `revokeReplay` and `disconnect_older` leave the approved request row in place with `grant_id`
  set to NULL by the foreign key; its unspent code can no longer spend because the spend joins the
  connection. Only the per-person deletes remove the request rows. The table says "plus approved
  requests" for E2 only; say which rows do and which do not.
- G9. Not audited also includes a successful code exchange; the list in "Events and audit" omits it.

## Open questions

All nine are real. Checked against DESIGN.md: the approval step list (step 6 "The switches and the
allow-list are checked again" after the scope check), the Account sentence "Never paste your
browser session into a tool", and the "Each is recorded in the audit log with you as the actor"
text in `ConnectedAppsOrgSection.tsx` beside the single `all_connections_revoked` entry. The
question about `DELETE /api/v1/admin/connections` taking no account-row lock is correct:
`DeleteGrantsForClient` and `DeleteAllGrants` are single statements with no lock.

## Correction for data-mcp-connections

Confirmed. In [[data-mcp-connections]], table `oauth_public_clients`, the row for `redirect_uris`
reads: "The registered redirect URIs in their key form (loopback ports removed)."

That is WRONG. `connection/service.go#Service.Register` builds
`NewClient{..., RedirectURIs: in.RedirectURIs, ...}`: the array is stored exactly as the registrant
sent it (order, repeats and loopback ports kept). Only `rules.go#MetadataHash` uses the
port-stripped, sorted, de-duplicated keys (`HashKey`), and only to compute `metadata_hash`. Matching
at authorize ignores loopback ports at comparison time (`rules.go#Matches`), which is why stored
ports do not matter.

Required text: "The redirect URIs exactly as the registrant sent them (order, repeats and loopback
ports kept). Only `metadata_hash` is computed from their key form (loopback ports removed, sorted,
de-duplicated)."

Both earlier reviews of that note passed this row; it should be re-opened.

## Required fixes

1. F1 to F5 as worded in the table above.
2. C1: add the `pageParams` source citation to rule 86. C2: mark the spent state in rule 65 and
   edge case 14 as pinned by the code only.
3. State diagram: add the Active to NoLiveRefresh path of rule 65.
4. State G1 (the two different host spellings) in rules 47, 48 and 83; it is the gap most likely
   to produce a wrong rebuild.
5. Fix the `redirect_uris` row of [[data-mcp-connections]] as above.

## What could not be checked

- No database test was run (shared Postgres in use by the full suite). Every behaviour verdict
  rests on reading the handler, the Service, the store, the SQL and, for 22 cited tests, the test
  body. Edge case 11 (no deadlock between a spend and a delete) needs a run.
- The 200-odd test citations were checked for existence by the checker and for meaning in 22
  cases; the rest were not read.
- UI bullets: 14 details were sampled, not every phrase.

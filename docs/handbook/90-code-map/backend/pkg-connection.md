---
title: Package connection
type: package
area: code-map
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/connection/**
  - backend/internal/database/connectionstore/**
design_sections:
  - "MCP connections: OAuth authorization code with PKCE (1.3.0)"
migrations: []
openapi_tags: ["MCP connections", "Admin: MCP connections"]
aliases: [connection package, MCP connections package]
---
# Package connection

`backend/internal/domain/connection`

## Responsibility

The package runs the OAuth 2.1 authorization-code flow that lets an assistant app connect to the help desk's MCP server on a person's behalf. It registers apps, validates authorization requests, holds the consent request until the person answers, issues and rotates tokens, revokes connections, and ends them when their owner's authority ends. It owns the rules: redirect URI shapes, scope names, PKCE, secret and token formats, lifetimes and caps. It does not serve HTTP. The `server` package holds the endpoints and the consent page, and `middleware` checks the bearer token on each MCP request.

## Imports

- Allowed: the standard library, `github.com/google/uuid`, and three domain packages: `audit` (entries), `auth` (only `auth.ParseScope`, in `rules.go`, which tells a help-desk scope from any other word of a scope string) and `user` (the account, its role and its state).
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. Persistence is the `Store` and `Atomic` interfaces here, implemented by `backend/internal/database/connectionstore`. `log/slog` is imported only to redact inputs (`logvalue.go`). The one module outside the standard library is `golang.org/x/net/publicsuffix`, imported only by `bans.go` for `RegistrableDomain` (the registrable domain of a host, with private suffixes). See [[layering-and-dependencies]].

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `AccessTTL`, `RefreshTTL`, `GrantTTL`, `CodeTTL`, `RequestTTL`, `RefreshGrace` | const | One hour, 30 days, 90 days, 60 seconds, 10 minutes, and 10 seconds (src: backend/internal/domain/connection/rules.go#AccessTTL) |
| `MaxGrantsPerUser`, `MaxUnusedClients` | const | 20 connections per person, and 1,000 registered apps that have never been used (src: backend/internal/domain/connection/rules.go#MaxGrantsPerUser) |
| `MaxPendingPerOriginClient`, `MaxPendingPerOrigin`, `MaxPendingTotal` | const | 10, 100 and 100,000 consent requests waiting (src: backend/internal/domain/connection/rules.go#MaxPendingTotal) |
| `AccessPrefix`, `RefreshPrefix` | const | `ghd_at_` and `ghd_rt_`, the prefixes of an access and a refresh token (src: backend/internal/domain/connection/rules.go#AccessPrefix) |
| `Grantable` | func | The scopes a person may grant: `tickets:read` and `tickets:write` (src: backend/internal/domain/connection/rules.go#Grantable) |
| `ParseRedirect`, `Redirect`, `RedirectKind` | func, type | Vets a redirect URI into `web` or `loopback` (src: backend/internal/domain/connection/rules.go#ParseRedirect) |
| `Matches`, `HashKey`, `MetadataHash` | func | Finds the registered URI a request stands for, forms the key that identifies an app, and forms the metadata key that makes one registration one client (src: backend/internal/domain/connection/rules.go#Matches) |
| `Scopes`, `Resource` | func | Reads the requested scopes and the requested audience (src: backend/internal/domain/connection/rules.go#Scopes) |
| `VerifyPKCE` | func | The S256 check, in constant time (src: backend/internal/domain/connection/rules.go#VerifyPKCE) |
| `NewSecret`, `HashSecret`, `NewClientID` | func | Makes a secret and its SHA-256, and a public client ID (src: backend/internal/domain/connection/rules.go#NewSecret) |
| `ValidName`, `RedirectTo` | func | Checks an app's display name and builds the redirect (src: backend/internal/domain/connection/rules.go#ValidName) |
| `ErrInvalidRedirect`, `ErrInvalidScope`, `ErrInvalidTarget`, `ErrInvalidName`, `ErrInvalidClientMetadata`, `ErrRedirectNotAllowed`, `ErrRequestNotFound`, `ErrOtherBrowser`, `ErrRoleChanged`, `ErrTooManyConnections`, `ErrUserNotEligible`, `ErrSessionEnded`, `ErrUnknownClient`, `ErrInvalidReason`, `ErrNotFound`, `ErrClientExists`, `ErrGrantGone`, `ErrClientGone` | var | The refusals the doors map to answers (src: backend/internal/domain/connection/rules.go#ErrInvalidRedirect) (src: backend/internal/domain/connection/service.go#ErrTooManyConnections) (src: backend/internal/domain/connection/store.go#ErrGrantGone) |
| `EntityGrant`, `EntityConnections`, `EntityUser`, `ActionApproved`, `ActionRevoked`, `ActionUserRevoked`, `ActionAllRevoked`, `UserRevokedEntry` | const, func | The audit entity types and actions (`oauth_grant`, `oauth_connections`, `user`; `connection_approved`, `connection_revoked`, `connections_revoked`, `all_connections_revoked`) and the builder for the `connections_revoked` entry (src: backend/internal/domain/connection/entries.go#UserRevokedEntry) |
| `AllowList`, `ParseAllowList`, `AllowList.Admits`, `MaxAllowListEntries`, `ErrAllowListUnreadable` | type, func, method, const, var | The administrator's list of permitted redirect hosts, read from the settings. It is capped at 50 entries. A row that is absent means no restriction; an empty array means no restriction too; a row that cannot be read gives a list that admits nothing, with `ErrAllowListUnreadable` (src: backend/internal/domain/connection/allowlist.go#ParseAllowList) (src: backend/internal/domain/connection/allowlist.go#AllowList.Admits) |
| `Config`, `Service`, `NewService` | type, func | The issuer, the store and the atomic runner, and the clock (src: backend/internal/domain/connection/service.go#NewService) |
| `RegistrationInput`, `AuthorizeInput`, `AuthorizeResult`, `ApproveInput`, `ExchangeInput`, `RefreshInput`, `TokenPair`, `View`, `Request`, `Client`, `Grant`, `TokenOwner` | type | The inputs and answers of the service methods. The page-error codes `PageUnavailable`, `PageRateLimited`, `PageUnknownApp`, `PageBadRedirect` and `PageInvalidRequest` are what `Authorize` returns instead of redirecting (src: backend/internal/domain/connection/service.go#AuthorizeResult) (src: backend/internal/domain/connection/service.go#PageBadRedirect) |
| `Outcome` | type | What a token-endpoint transaction decided: `Issued`, `Refused`, `InGrace` or `Replayed`. The store commits for every outcome, and only a store fault rolls back (src: backend/internal/domain/connection/store.go#Outcome) |
| `Service.Register` | method | Records an app or finds the one it is. It takes 1 to 10 redirect URIs, each vetted and admitted by the allow-list, a name of at most 100 characters, and software id and version fields of at most 200 bytes (src: backend/internal/domain/connection/service.go#Service.Register) |
| `Service.Authorize` | method | Validates a request and stores it; it never redirects (src: backend/internal/domain/connection/service.go#Service.Authorize) |
| `Service.Lookup`, `Service.Approve`, `Service.Deny` | method | The consent page's read, the person's Allow, and the person's Deny (src: backend/internal/domain/connection/service.go#Service.Approve) |
| `Service.Exchange`, `Service.Refresh`, `Service.Revoke` | method | The code exchange, the refresh rotation and the revocation endpoint (src: backend/internal/domain/connection/tokens.go#Service.Exchange) |
| `Service.LookupToken` | method | Finds a live access token and its owner, and decides the owner's state (src: backend/internal/domain/connection/service.go#Service.LookupToken) |
| `Service.Touch` | method | Records that a connection was used (src: backend/internal/domain/connection/service.go#Service.Touch) |
| `Service.RevokeOne`, `Service.RevokeAllForUser`, `Service.RevokeAllForFactorChange`, `Service.RevokeAllForClient`, `Service.RevokeAll`, `Service.EndSessionsAndConnections` | method | Revocation by a person, an administrator, a change to the person's own factors, or a sign-out. `RevokeAllForClient` and `RevokeAll` first lock every account row (src: backend/internal/domain/connection/grants.go#Service.EndSessionsAndConnections) (src: backend/internal/domain/connection/grants.go#Service.RevokeAllForFactorChange) (src: backend/internal/domain/connection/grants.go#Service.RevokeAll) |
| `Service.Cleanup` | method | Deletes expired rows: authorization requests, tokens, connections and clients, in that order. A failed step does not stop the rest, and the errors are joined (src: backend/internal/domain/connection/grants.go#Service.Cleanup) |
| `Service.ListForUser`, `Service.ListAll`, `Service.Client`, `Service.Issuer` | method | The person's connections, the administrator's list with owners, a client by its public ID, and the issuer URL (src: backend/internal/domain/connection/grants.go#Service.ListForUser) (src: backend/internal/domain/connection/grants.go#Service.ListAll) |
| `Store`, `Atomic` | interface | The persistence, and the transactional runner that commits a change with its audit entry. `Store.LockAccountsForConnectionEnd` takes every account row (the lock an approval holds) and must run first in the transaction of an org-wide delete (src: backend/internal/domain/connection/store.go#Store) (src: backend/internal/domain/connection/store.go#Atomic) |
| `ReasonOwner`, `ReasonOwnerSignOut`, `ReasonPasskeySuspect`, `ReasonFactorEnrolled`, `ReasonAdmin`, `ReasonAdminApp`, `ReasonClient`, `ReasonRefreshReused`, `ReasonCodeReplayed`, `ReasonReplaced` | const | The reason an audit entry gives for a revocation. `ReasonFactorEnrolled` is deprecated and kept for pre-S1 entries (src: backend/internal/domain/connection/entries.go#ReasonOwner) (src: backend/internal/domain/connection/entries.go#ReasonFactorEnrolled) |
| `ResultKind`, `ResultPage`, `ResultErrorRequest`, `ResultPending` | type, const | What `Authorize` came to, and the three results it can have. `ResultPage` sends the browser to `/connect?error=<PageError>`, never a redirect. For `ResultErrorRequest` (an error request was stored) and `ResultPending` (a pending request was stored) the handler sets the binding cookie and sends the browser to `/connect?request=<handle>`, to consent for the pending one (src: backend/internal/domain/connection/service.go#ResultKind) |
| `Ended` | type | What `EndSessionsAndConnections` did: how many connections went (`Connections`), and the account's security epoch afterwards, which a session minted for the caller now must carry (`Epoch`) (src: backend/internal/domain/connection/grants.go#Ended) |
| `RedirectWeb`, `RedirectLoopback`, `KindAccess`, `KindRefresh` | const | The redirect kinds, `web` and `loopback`, and the token kinds, `access` and `refresh` (src: backend/internal/domain/connection/rules.go#RedirectWeb) (src: backend/internal/domain/connection/store.go#KindAccess) |

Not listed: the store's row and input types (`Approval`, `ConnectRequest`, `DeletedGrant`, `GrantRow`, `GrantWithOwner`, `LockedUser`, `NewClient`, `NewGrant`, `NewRequest`, `NewToken`, `Owner`, `PriorRefresh`, `RequestCaps`, `ReturnTarget`, `SpentCode`, `SpentRefresh`, `TokenKind`); see `store.go` and [[data-mcp-connections]]. The `Entity…` and `Action…` constants are the audit values the table above names.

## Rules

1. `Register` records metadata once. Identical metadata is one client, and loopback ports are ignored, so an app that picks a new port each run is still one client. It creates nothing for a repeat. (src: backend/internal/domain/connection/service.go#Service.Register) (src: backend/internal/domain/connection/rules.go#MetadataHash) (test: backend/internal/domain/connection/service_test.go#TestRegister_SameMetadataSameClient) (test: backend/internal/domain/connection/service_test.go#TestRegister_LoopbackPortsShareAClient)
2. At `MaxUnusedClients`, `Register` evicts the oldest client that has never been used and has no live request. It refuses nothing for the cap. (src: backend/internal/domain/connection/service.go#Service.Register) (test: backend/internal/domain/connection/service_test.go#TestRegister_EvictsTheOldestUnusedClientAtTheCap)
3. A redirect URI is `web` when it is `https` on a host other than the help desk's own. It is `loopback` when it is `http` on `127.0.0.1`, `[::1]` or `localhost`, on any port. Everything else is refused, including a fragment, userinfo, a backslash and more than 2,000 bytes. (src: backend/internal/domain/connection/rules.go#ParseRedirect) (test: backend/internal/domain/connection/rules_test.go#TestParseRedirect)
4. A loopback URI on the help desk's own port is refused when the help desk itself runs on a loopback address. (test: backend/internal/domain/connection/service_test.go#TestLoopbackIssuerRefusesItsOwnPort) (test: backend/internal/domain/connection/service_test.go#TestAuthorize_OwnHostRedirectRefused)
5. `Matches` accepts an exact match, or, for a loopback URI, a registered URI that differs only in its port. The browser is sent to the port that was presented. (src: backend/internal/domain/connection/rules.go#Matches) (test: backend/internal/domain/connection/rules_test.go#TestMatches) (test: backend/internal/domain/connection/service_test.go#TestAuthorize_LoopbackAnyPort)
6. `Scopes` keeps `tickets:read` and `tickets:write`, and `write` implies `read`. Other OAuth words, such as `openid`, and anything that is not a help-desk scope at all, a scope holding a NUL byte included, are ignored. A help-desk scope that is not grantable (such as `users:read`) is refused with `ErrInvalidScope`. No grantable scope named (an empty scope, or only words such as `openid`, or only words that are not help-desk scopes) means every grantable scope. (src: backend/internal/domain/connection/rules.go#Scopes) (test: backend/internal/domain/connection/rules_test.go#TestScopes) (test: backend/internal/domain/connection/scope_nul_test.go#TestParseScopes_ANULScopeIsIgnoredLikeAnUnknownOne)
7. `Resource` accepts the issuer's origin with an empty path, `/`, `/mcp`, `/mcp/` or `/mcp/sse`; a trailing slash on the issuer makes no difference. Scheme and host compare in lower case, and the default port (443 for https, 80 for http) is dropped before the comparison. A presented resource with a query, a fragment or userinfo is refused, and so is any other origin or path, as `ErrInvalidTarget`. An absent resource is accepted too and means the same audience. (src: backend/internal/domain/connection/rules.go#Resource) (test: backend/internal/domain/connection/rules_test.go#TestResource)
8. Only S256 is accepted. `VerifyPKCE` compares in constant time, and a verifier outside 43 to 128 unreserved characters never verifies. (src: backend/internal/domain/connection/rules.go#VerifyPKCE) (test: backend/internal/domain/connection/rules_test.go#TestVerifyPKCE)
9. A secret is a prefix and 32 random bytes, in unpadded base64url. Only its SHA-256 (hex) is stored. (src: backend/internal/domain/connection/rules.go#NewSecret) (src: backend/internal/domain/connection/rules.go#HashSecret) (test: backend/internal/domain/connection/rules_test.go#TestNewSecret)
10. A client ID is `ghd_pc_` and 32 lower-case hex digits. A client ID with any other shape is refused before any query. (src: backend/internal/domain/connection/rules.go#NewClientID) (test: backend/internal/domain/connection/rules_test.go#TestNewClientID) (test: backend/internal/domain/connection/service_test.go#TestClientIDShapeIsCheckedBeforeAnyQuery)
11. `Authorize` never redirects on its own. An app's error is an error page that the person reads, so a request that fails validation returns a result, not a redirect. (src: backend/internal/domain/connection/service.go#Service.Authorize) (test: backend/internal/domain/connection/service_test.go#TestAuthorize_NeverRedirectsOnItsOwn) (test: backend/internal/domain/connection/service_test.go#TestAuthorize_UnknownClientOrBadRedirectNeverRedirects)
12. `Authorize` never marks a client used. (test: backend/internal/domain/connection/service_test.go#TestAuthorize_NeverMarksClientUsed)
13. Waiting requests are capped at 10 per app and origin, 100 per origin, and 100,000 in total. (src: backend/internal/domain/connection/rules.go#MaxPendingTotal) (test: backend/internal/domain/connection/service_test.go#TestAuthorize_PendingCaps)
14. `Approve` locks the person's row, then checks the session again. A session ended under the lock makes nothing, and returns `ErrSessionEnded`. (src: backend/internal/domain/connection/service.go#Service.Approve) (test: backend/internal/domain/connection/session_end_test.go#TestApprove_SessionEndedMakesNothing) (test: backend/internal/domain/connection/service_test.go#TestApprove_LocksThePersonFirst)
15. `Approve` refuses a 21st connection for a person with `ErrTooManyConnections`, and writes nothing. With `DisconnectOlder` set, it first deletes that person's connections to the same app. (src: backend/internal/domain/connection/service.go#Service.Approve) (test: backend/internal/domain/connection/service_test.go#TestConsent_TwentyFirstRefused) (test: backend/internal/domain/connection/service_test.go#TestConsent_DisconnectOlder)
16. `Deny` redirects with `error=access_denied`, and reads the allow-list again before it does. An app that is no longer allowed gets no redirect. (src: backend/internal/domain/connection/service.go#Service.Deny) (test: backend/internal/domain/connection/service_test.go#TestConsent_DenyRedirectsAccessDenied) (test: backend/internal/domain/connection/service_test.go#TestConsent_DenyReadsTheAllowListAgain)
17. A refresh rotates the token. A token presented again within `RefreshGrace` of its rotation is refused, and the connection stays. After the grace it is `Replayed`, and the connection is deleted. (src: backend/internal/domain/connection/tokens.go#Service.Refresh) (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_Rotates) (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_GraceWindowRefusesWithoutRevoking) (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_ReuseAfterGraceRevokes)
18. A refresh grace is measured on the server's clock, not the app's. (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_GraceIgnoresTheAppClock)
19. A replayed authorization code deletes the connection it issued. (src: backend/internal/domain/connection/tokens.go#Service.revokeReplay) (test: backend/internal/domain/connection/tokens_test.go#TestCode_ReplayRevokesConnection)
20. A refresh for a connection whose owner is disabled, deleted or a service account is refused. (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_DisabledOwnerRefused) (test: backend/internal/domain/connection/service_test.go#TestConnectionToken_OwnerStateDecidedByService)
21. `Revoke` deletes the whole connection when the token and the app match. It says nothing otherwise, and it always succeeds for the app. (src: backend/internal/domain/connection/tokens.go#Service.Revoke) (test: backend/internal/domain/connection/tokens_test.go#TestRevoke_DeletesTheConnection) (test: backend/internal/domain/connection/tokens_test.go#TestRevoke_NoOps)
22. Every token expiry is the database's clock plus a lifetime. The service's clock stamps audit entries only. (src: backend/internal/domain/connection/tokens.go#Service.Exchange) (test: backend/internal/domain/connection/tokens_test.go#TestExpiries_IgnoreTheAppClock) (test: backend/internal/domain/connection/tokens_test.go#TestToken_ExpiriesCappedAndExpiresInRemaining)
23. Audit entries carry no secret. (test: backend/internal/domain/connection/tokens_test.go#TestAuditEntriesCarryNoSecrets)
24. Logging an exchange or a token pair shows the secrets as placeholders. (src: backend/internal/domain/connection/logvalue.go#ExchangeInput.LogValue) (test: backend/internal/domain/connection/logvalue_test.go#TestInputsRedactTheirSecrets)
25. `EndSessionsAndConnections` accepts three reasons: `owner_sign_out`, `passkey_suspect`, and `factor_enrolled`, which is deprecated and used only by pre-S1 entries. Any other reason is refused. (src: backend/internal/domain/connection/grants.go#endReason) (src: backend/internal/domain/connection/grants.go#Service.EndSessionsAndConnections)
26. `EndSessionsAndConnections` has two callers, the sign-out-everywhere handler and the passkey-suspect path, both through the server's `endSessionsAndConnections` helper. (src: backend/internal/server/handler_me_sessions.go#Server.endSessionsAndConnections) (src: backend/internal/domain/connection/grants.go#Service.EndSessionsAndConnections)
27. `RevokeAllForFactorChange` deletes every connection the owner holds and writes one `connections_revoked` entry with the count (reason `owner_factor_change`, the owner as the actor; no entry when there was nothing to delete), in the same way as `RevokeAllForUser`. It ends no session. The passkey registration handler calls it only when the request sets the `disconnect_apps` query value, and it runs after the key is stored. A TOTP enrolment and an own passkey removal do not call it: their apps box runs inside the userstore transaction (src: backend/internal/database/userstore/factor_change.go#disconnectApps). (src: backend/internal/domain/connection/grants.go#Service.RevokeAllForFactorChange) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_FirstPasskey_AppsBoxEndsTheConnection)
28. An organisation-wide revocation (`RevokeAll`, `RevokeAllForClient`) takes every account's row first, before any read that decides what to delete, so an approval in flight on any account is waited for and its new connection is deleted with the rest. A failed lock deletes nothing. (src: backend/internal/domain/connection/grants.go#Service.RevokeAll) (src: backend/internal/domain/connection/grants.go#Service.RevokeAllForClient) (test: backend/internal/domain/connection/tokens_test.go#TestOrgWideRevokeLocksTheAccountsFirst) (test: backend/internal/database/connectionstore/revoke_all_lock_test.go#TestRevokeAll_WaitsForAnApprovalInFlight) (DB test)
29. An empty allow-list array means no restriction, as an absent row does. A list that is not a JSON array of strings, has more than 50 entries, or holds an entry that is not a redirect URI or a bare host is unreadable, and an unreadable list admits no redirect. An entry is a full redirect URI (exact, or a prefix when it ends in `/`), a bare host (any https path, any port), or `localhost` (every loopback form). (src: backend/internal/domain/connection/allowlist.go#ParseAllowList) (test: backend/internal/domain/connection/rules_test.go#TestAllowList_EntryForms) (test: backend/internal/domain/connection/rules_test.go#TestAllowList_NoRestriction) (test: backend/internal/domain/connection/rules_test.go#TestAllowList_UnreadableFailsClosed)
30. An authorization request's `state` is kept only when it is valid UTF-8, at most 1,024 bytes and holds no NUL. A longer or invalid one is an app error (`invalid_request`). The origin key that groups waiting requests is stored as given when it is at most 100 bytes, valid UTF-8 and free of NUL, and as its SHA-256 otherwise. (src: backend/internal/domain/connection/service.go#validState) (src: backend/internal/domain/connection/service.go#originKey) (test: backend/internal/domain/connection/service_test.go#TestAuthorize_AppErrors) (test: backend/internal/database/connectionstore/service_test.go#TestService_TextThePostgresCannotTakeIsNotAFault)
31. A connection's transaction runs through `connectionstore.Runner.InTx`, which tries the transaction at most three times in all (`dbretry.Attempts`), again only after a deadlock or serialisation failure, with a random pause of 10 to 50 ms between attempts, and returns a commit failure as an ordinary error (no `ErrCommitUnknown` exists in this package). (src: backend/internal/database/connectionstore/runner.go#Runner.InTx) (src: backend/internal/database/dbretry/dbretry.go#Do) (test: backend/internal/database/connectionstore/token_concurrency_test.go#TestRunner_RetriesADeadlockedTransaction) (DB test)
32. A refresh or code exchange whose owner is disabled, deleted or a service account is refused (`Refused`), and `LookupToken` answers `ErrNotFound` for the same three states and for any string that does not start with `ghd_at_`. (src: backend/internal/domain/connection/service.go#Service.LookupToken) (src: backend/internal/domain/connection/tokens.go#Service.Exchange) (test: backend/internal/domain/connection/tokens_test.go#TestCode_InactiveOwnerRefused) (test: backend/internal/domain/connection/service_test.go#TestLookupToken)
33. Ending all of one person's connections (`EndSessionsAndConnections`, `RevokeAllForUser`, `RevokeAllForFactorChange`) calls `Store.DeleteGrantsForUser`, which takes the account's row and then deletes the person's connections and every authorization request that person approved, whether its code was spent or not: a spent request outlives its connection (its `grant_id` is set NULL, not cascaded), so only this statement removes it. The audit count is the number of connections deleted, so a person with only spent requests and no connection gets no `connections_revoked` entry. (src: backend/internal/database/connectionstore/store.go#Store.DeleteGrantsForUser) (src: backend/internal/domain/connection/grants.go#Service.EndSessionsAndConnections) (test: backend/internal/database/connectionstore/store_test.go#TestDeleteGrantsForUser_DeletesEveryApprovedRequestSpentOrNot) (DB test)

## Edge cases

1. A refresh whose scope is narrower than the connection's narrows the new access token and keeps the refresh token's scopes. A refused scope does not spend the refresh token. (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_ScopeNarrowing)
2. Revoking a token that matches no connection, or that belongs to another app, changes nothing and writes no entry. (test: backend/internal/domain/connection/tokens_test.go#TestRevoke_NoOps)
3. An authorization code presented with the wrong verifier is refused and stays spent. (test: backend/internal/domain/connection/tokens_test.go#TestCode_MismatchStaysSpent)
4. A connection deleted under a token exchange is refused as `invalid_grant`, not reported as a fault. (test: backend/internal/domain/connection/tokens_test.go#TestToken_GrantDeletedConcurrentlyIsInvalidGrant)

## Who calls it

- `backend/internal/server/` imports the package for the OAuth endpoints (`oauth_authorize.go`, `oauth_register.go`, `oauth_token.go`, `oauth_metadata.go`), the consent and connection handlers (`connections.go`, `handler_me_connections.go`, `handler_admin_connections.go`), and `mcp_challenge.go`. Those files import the package. Four more import it: `handler_admin_settings_connections.go`, `handler_connect.go`, `handler_passkeys.go` and `server.go`. `handler_me_sessions.go` also imports it.
- `backend/internal/middleware/connection.go` imports the package. `ConnectionAuth` takes the token lookup (`LookupToken`) and the use marker (`Touch`) as function arguments; `server` supplies them in `mcp_challenge.go` (`connectionLookup`, `connectionUsed`).
- `backend/internal/database/connectionstore/` implements `Store` (`store.go`) and `Atomic` (`runner.go`, as `Runner`).
- `backend/internal/database/userstore/userstore.go`, `backend/internal/database/userstore/factor_change.go`, `backend/internal/database/passwordresetstore/passwordresetstore.go` and `backend/internal/server/handler_me_sessions.go` import the package to end connections.
- `backend/cmd/server/main.go` builds the service.

## Tests

- `backend/internal/domain/connection/rules_test.go`: the redirect, scope, resource, PKCE, secret and client-ID rules.
- `backend/internal/domain/connection/service_test.go`: registration, authorization, consent, deny, lookup and the caps.
- `backend/internal/domain/connection/tokens_test.go`: exchange, refresh, replay, revocation and expiry.
- `backend/internal/domain/connection/session_end_test.go`: ending sessions and connections together.
- `RevokeAllForFactorChange` is pinned by the server's factor-change tests, not by a test in this package (see rule 27).
- `backend/internal/domain/connection/logvalue_test.go` and `provenance_test.go`: logging and audit provenance.
- `backend/internal/domain/connection/scope_nul_test.go`: a NUL scope is ignored like an unknown one.
- `backend/internal/database/connectionstore/` (`store_test.go`, `service_test.go`, `token_concurrency_test.go`, `revoke_all_lock_test.go`, `contract_test.go`): the store and the service over a real Postgres, including concurrent token spends, the grace window decided by the database and the org-wide revoke waiting for an approval in flight (DB tests).
- `backend/internal/domain/connection/allowlist.go` has no test file of its own. `rules_test.go#TestAllowList_*` covers it.

## Chapters it serves

- [[mcp-connections]]: the connection flow and the consent page.
- [[oauth-clients-and-service-users]]: the admin view of registered apps.
- [[mcp-server]]: the tools that a connection's token reaches.
- [[data-mcp-connections]]: `oauth_public_clients`, `oauth_authorization_requests`, `oauth_grants` and `oauth_tokens`.
- [[adr-0021-mcp-connections-oauth-pkce]] and [[adr-0020-mcp-mirrors-the-person]].
- [[sessions-and-jwt]] for the session that approves a connection.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

No open questions at the pinned commit. The allow-list rules (entries, host and loopback forms, fail-closed reading) are pinned by `rules_test.go#TestAllowList_*`, which covers `allowlist.go` although that file has no test file of its own.

---
title: "Data: MCP connections"
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000076_mcp_connections.up.sql
  - backend/internal/database/migrations/000076_mcp_connections.down.sql
  - backend/queries/oauth_connections.sql
  - backend/queries/users.sql
  - backend/internal/database/connectionstore/**
  - backend/internal/domain/connection/**
  - backend/internal/middleware/connection.go
  - backend/internal/server/mcp_challenge.go
  - backend/cmd/server/main.go
design_sections:
  - "MCP connections: OAuth authorization code with PKCE (1.3.0)"
  - "Tokens (`POST /oauth/token`)"
  - "Registration (`POST /oauth/register`)"
  - "The authorization request (`GET /oauth/authorize`)"
  - "Connections die with the owner's authority, and with recovery"
  - "Data and cleanup"
migrations: ["000076"]
openapi_tags: ["MCP connections", "Admin: MCP connections"]
aliases: [oauth tables, mcp connection tables, oauth_grants]
---
# Data: MCP connections

The four tables of the MCP connections feature (1.3.0). A person approves an AI assistant in the
browser, and the assistant then holds its own short-lived, refreshable, revocable token that acts
as that person on `/mcp` only. The tables hold the apps that registered themselves, the
authorization requests in flight, the approved connections, and the access and refresh tokens.
Every secret (authorization code, handle, binding, token) is stored as a SHA-256 hash. The feature
note is [[mcp-connections]]; the account-side sweep that ends connections when a person's account
changes is described in [[data-identity-and-sessions]].

```mermaid
erDiagram
    users ||--o{ oauth_grants : "user_id CASCADE"
    oauth_public_clients ||--o{ oauth_grants : "client_id CASCADE"
    oauth_public_clients ||--o{ oauth_authorization_requests : "client_id CASCADE"
    users |o--o{ oauth_authorization_requests : "user_id CASCADE"
    oauth_grants |o--o{ oauth_authorization_requests : "grant_id SET NULL"
    oauth_grants ||--o{ oauth_tokens : "grant_id CASCADE"
```

Caption: the four MCP connection tables and their links to `users` and to each other. Deleting a
registered app or a person removes the connections, pending requests and tokens beneath it.
(src: backend/internal/database/migrations/000076_mcp_connections.up.sql:25) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:47)

The other two columns this feature adds, `users.session_epoch` and `sessions.account_epoch`, belong to
[[data-identity-and-sessions]]. The four tables were all created by migration `000076`, and no later
migration alters them (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:7).

## oauth_public_clients

One row is one app that registered itself (RFC 7591). The app is public: it has an id and no
secret, and PKCE is what proves the code's holder. Identical registrations (redirect URIs compared
without loopback ports) share one row. The row is not trusted for having been used: anyone can
register an app and approve it with their own account.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000076 | Row id; the foreign keys point here. |
| `client_id` | `text` | no | none | UNIQUE; CHECK `^ghd_pc_[0-9a-f]{32}$` | 000076 | The public id the app knows: `ghd_pc_` and 32 lowercase hex digits. |
| `metadata_hash` | `text` | no | none | UNIQUE; CHECK `^[0-9a-f]{64}$` | 000076 | SHA-256 hex of the canonical registration. One registration, one row. |
| `client_name` | `text` | yes | none | CHECK NULL or 1 to 100 characters | 000076 | The name the app sent, validated and trimmed. |
| `redirect_uris` | `text[]` | no | none | CHECK 1 to 10 entries | 000076 | The redirect URIs exactly as the registrant sent them: order, repeats and loopback ports kept. Only `metadata_hash` is computed from their key form (loopback ports removed, sorted, de-duplicated). |
| `software_id` | `text` | yes | none | CHECK NULL or at most 200 octets | 000076 | The app's software id, if sent. |
| `software_version` | `text` | yes | none | CHECK NULL or at most 200 octets | 000076 | The app's software version, if sent. |
| `created_at` | `timestamptz` | no | `now()` | none | 000076 | Registration time. |
| `last_used_at` | `timestamptz` | yes | none | none | 000076 | Set by an approval or a code exchange, never by `/oauth/authorize`. NULL means never used. |

- **Primary key**: `id` (`oauth_public_clients_pkey`).
- **Indexes**: `oauth_public_clients_client_id_key` (UNIQUE), `oauth_public_clients_metadata_hash_key`
  (UNIQUE), and `oauth_public_clients_unused_idx` on `(created_at)` WHERE `last_used_at IS NULL`. The
  partial index serves the eviction and cleanup queries, which both look only at never-used rows
  (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:22).
- **Foreign keys**: none of its own. `oauth_grants.client_id` and
  `oauth_authorization_requests.client_id` reference it ON DELETE CASCADE.
- **CHECK constraints**: six, as listed in the column table (client id shape, metadata hash shape,
  name length, redirect URI count, two software field lengths). Each is named
  `oauth_public_clients_<column>_check`.
- **Triggers**: None.
- **Data-repair migrations**: None. The table was created in one step.
- **Queries**: `backend/queries/oauth_connections.sql` (`GetPublicClientByMetadataHash`,
  `GetPublicClientByClientID`, `EvictUnusedClients`, `InsertPublicClient`, `MarkClientUsed`,
  `CleanupPublicClients`, and `ClientFirstSeen`, which reads the grants table). The store is
  `connectionstore` (`Store.InsertClient`, `Store.MarkClientUsed`, `Store.ClientFirstSeen`,
  `Store.CleanupClients`).
- **Used by**: [[mcp-connections]], [[data-mcp-connections#oauth_grants]].

### oauth_public_clients: lifecycle

- **Creation.** `Service.Register` checks the redirect URIs (between 1 and 10, each one that
  `ParseRedirect` accepts and the allow-list admits), the name and the software fields. It hashes the
  metadata (`MetadataHash`) and returns the existing client if one matches. Otherwise it makes a
  client id (`NewClientID`) and inserts the row. A concurrent identical insert that loses the unique
  race is turned into a lookup of the winner (src: backend/internal/domain/connection/service.go#Service.Register).
- **Cap.** `InsertClient` first evicts the oldest never-used clients so that fewer than
  `MaxUnusedClients` (1,000) remain, then inserts (src: backend/internal/database/connectionstore/store.go#Store.InsertClient).
  A client is evictable only when it has no grant and no live (unexpired) authorization request
  (src: backend/queries/oauth_connections.sql:7). The cap bounds rows and never refuses a registration.
  The eviction and the insert are separate statements with no lock on the count, so concurrent
  registrations can leave the count above the cap.
- **Becomes used.** An approval and a code exchange call `MarkClientUsed`. It writes when
  `last_used_at` is NULL, or when the stored value is more than one hour old, so one shared row is not
  locked on every use. The first use always writes (src: backend/queries/oauth_connections.sql:33).
- **Cleanup.** `CleanupPublicClients` deletes a client that has no grant and no live request when it
  has never been used and was created more than 24 hours ago, or when its last use (its creation, if
  it was never used) was more than 30 days ago (src: backend/queries/oauth_connections.sql:302)
  (src: backend/queries/oauth_connections.sql:305). The cleanup job is described under `oauth_grants`.
- **Deletion by an administrator.** No route deletes a registered client. Clients leave the table only
  through the cleanup and the eviction above (src: backend/internal/database/connectionstore/store.go#Store.CleanupClients).

### oauth_public_clients: security notes

- Registration needs no sign-in, so the row is never trusted: `last_used_at` grants nothing, because
  anyone can register an app and approve it with their own account. The name passes `ValidName`
  (no control, format, separator or special-space characters) (src: backend/internal/domain/connection/rules.go#ValidName).
  The URI and allow-list rules are in [[mcp-connections]].
- `client_id` is public, not a secret (src: backend/internal/domain/connection/rules.go#NewClientID).

## oauth_authorization_requests

One row is one authorization request from an app: pending (waiting for the person), error (an
invalid request the app is told about on the consent page), approved (the person said yes, with a
one-minute code), or denied (deleted). Nothing is sent to the app's redirect URI until a code is
spent, and an error request is never sent anywhere automatically.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000076 | Row id; `grant_id` points at the connection this request produced. |
| `handle_hash` | `text` | no | none | UNIQUE; CHECK 64 lowercase hex | 000076 | SHA-256 hex of the handle the consent page carries. |
| `binding_hash` | `text` | no | none | CHECK 64 lowercase hex | 000076 | SHA-256 hex of the binding value. The binding is held in the requesting browser's cookie, so a handle opened in another browser is refused. |
| `client_id` | `uuid` | no | none | FK `oauth_public_clients(id)` ON DELETE CASCADE | 000076 | The app. |
| `origin_key` | `text` | no | none | CHECK at most 100 characters | 000076 | The rate limiter's key for the requester: the address, or the /64 of an IPv6 address. Empty when none was sent. A key longer than 100 bytes, or one the database cannot store as text, is stored as its SHA-256 hex. |
| `redirect_uri` | `text` | no | none | none | 000076 | The redirect URI the request resolved to: the presented one when it matches a registered URI (a loopback URI may differ by port), otherwise the one registered URI. The code is sent here. |
| `redirect_sent` | `boolean` | no | none | none | 000076 | Whether the request named `redirect_uri`. A token request must then repeat it. |
| `state` | `text` | yes | none | CHECK NULL or at most 1,024 octets | 000076 | The app's `state`, echoed back on the redirect. |
| `error_code` | `text` | yes | none | CHECK NULL or one of `unsupported_response_type`, `invalid_request`, `invalid_scope`, `invalid_target` | 000076 | Set on an error request. |
| `code_challenge` | `text` | yes | none | CHECK NULL or 43 base64url characters | 000076 | The PKCE S256 challenge of a pending request. |
| `scopes` | `text[]` | yes | none | none | 000076 | The scopes the app asked for, then the scopes the person chose. |
| `resource` | `text` | yes | none | none | 000076 | The stored audience: issuer plus `/mcp`. |
| `created_at` | `timestamptz` | no | `now()` | none | 000076 | Creation time. |
| `expires_at` | `timestamptz` | no | none | none | 000076 | Creation plus 10 minutes, from the database clock. |
| `user_id` | `uuid` | yes | none | FK `users(id)` ON DELETE CASCADE | 000076 | The person who approved. Set only by an approval. |
| `grant_id` | `uuid` | yes | none | FK `oauth_grants(id)` ON DELETE SET NULL | 000076 | The connection the approval made. |
| `code_hash` | `text` | yes | none | UNIQUE; CHECK NULL or 64 lowercase hex | 000076 | SHA-256 hex of the authorization code. |
| `code_expires_at` | `timestamptz` | yes | none | none | 000076 | Approval plus 60 seconds. |
| `code_used_at` | `timestamptz` | yes | none | none | 000076 | Set when the code is spent. |

- **Primary key**: `id` (`oauth_authorization_requests_pkey`).
- **Indexes**: UNIQUE on `handle_hash` (`oauth_authorization_requests_handle_hash_key`) and on `code_hash` (`oauth_authorization_requests_code_hash_key`); `oauth_requests_created_idx` on `created_at`;
  `oauth_requests_live_idx` on `(client_id, expires_at)`; `oauth_requests_origin_idx` on
  `(origin_key, client_id, expires_at)`; `oauth_requests_expires_idx` on `expires_at`;
  `oauth_requests_user_idx` on `user_id` WHERE NOT NULL; `oauth_requests_grant_idx` on `grant_id`
  WHERE NOT NULL. The origin index serves the per-origin caps
  (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:79).
- **Foreign keys**: `client_id` -> `oauth_public_clients(id)` CASCADE (`oauth_authorization_requests_client_id_fkey`); `user_id` -> `users(id)` CASCADE
  (`oauth_authorization_requests_user_id_fkey`); `grant_id` -> `oauth_grants(id)` SET NULL (`oauth_authorization_requests_grant_id_fkey`). The SET NULL is what makes a replayed code find no
  connection after the connection was deleted (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:68).
- **CHECK constraints**: ten. Seven are the column CHECKs in the table above, each named `oauth_authorization_requests_<column>_check` (`handle_hash`, `binding_hash`, `origin_key`, `state`, `error_code`, `code_challenge`, `code_hash`). The three table CHECKs, by name:
  - `oauth_requests_pending_or_error`: either a pending request (no error code, with a challenge,
    scopes and resource) or an error request (an error code, and no `user_id`).
  - `oauth_requests_code_set_together`: `code_hash`, `code_expires_at` and `user_id` are all NULL or
    all set.
  - `oauth_requests_used_needs_code`: `code_used_at` is set only when there is a code.
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Queries**: `backend/queries/oauth_connections.sql` (`InsertAuthorizationRequestUnderCaps`,
  `GetConnectRequest`, `RequestHandleExists`, `ApproveAuthorizationRequest`, `DeleteConnectRequest`,
  `LockGrantOfCode`, `SpendAuthorizationCode`, `ReplayedCodeGrant`, `CleanupAuthorizationRequests`, and the user-driven
  `DeleteGrantsForUser` CTE). The store is `connectionstore` (`Store.InsertRequest`,
  `Store.ApproveRequest`, `Store.SpendCode`, `Store.CleanupRequests`).
- **Used by**: [[mcp-connections]].

### oauth_authorization_requests: lifecycle

- **Created** by `Service.Authorize` with a 10-minute lifetime (`RequestTTL`). A pending request
  carries the app's PKCE challenge, scopes and resource. An error request carries only the error code.
  Both get a handle and a binding, and only their hashes are stored
  (src: backend/internal/domain/connection/service.go#Service.Authorize).
- **Page errors and app errors.** `Service.Authorize` shows some refusals on the help desk's own page
  and never sends them to the app: an unknown or removed `client_id` (`PageUnknownApp`), a redirect
  that does not resolve or is not on the allow-list (`PageBadRedirect`), a repeated parameter
  (`PageInvalidRequest`), and a request over a cap (`PageRateLimited`)
  (src: backend/internal/domain/connection/service.go#Service.Authorize). The request is stored as an error
  request, and the app hears it only through the link the consent page builds, when the request is
  `unsupported_response_type` (any `response_type` other than `code`), `invalid_request` (a request object,
  a `code_challenge_method` other than `S256`, a malformed challenge, or an invalid `state`),
  `invalid_scope` or `invalid_target` (src: backend/internal/domain/connection/service.go#Service.Authorize).
- **Caps** are enforced in the insert statement. The per-origin caps (10 per origin and app, 100 per
  origin) count live unapproved requests only, so an approved request no longer counts against its
  origin. The total cap (100,000) counts every live row, approved and error rows included. A request
  over a cap is refused with the rate-limited page (src: backend/queries/oauth_connections.sql:48)
  (src: backend/queries/oauth_connections.sql:52).
- **Approved** by `Service.Approve`. The row takes `user_id`, `grant_id`, the chosen scopes, the code
  hash and a 60-second code expiry, all in one update (src: backend/queries/oauth_connections.sql:110).
  An error request is never approved (test: backend/internal/domain/connection/service_test.go#TestApprove_ErrorRequestIsNotApprovable).
- **Denied** by `DeleteConnectRequest`, which deletes a pending request only (src: backend/queries/oauth_connections.sql:116).
  An error request is dismissed by following its link and is left to expire.
- **Spent**: `SpendAuthorizationCode` sets `code_used_at`, once, and only while the code is unused and
  unexpired. The row stays after the spend, so a second presentation can be recognised as a replay
  (src: backend/queries/oauth_connections.sql:135).
- **Cleanup**: `CleanupAuthorizationRequests` deletes any row created more than one day ago, and any
  request that no person approved once it has expired (src: backend/queries/oauth_connections.sql:286).
- **Removed with its person**: the lifecycle statements in `users.sql` delete every request that names
  the account (`user_id`) in the same statement that ends its connections, approved or spent as well as
  unspent, so an approval whose code is unspent cannot become a token later
  (src: backend/queries/users.sql:406) (src: backend/queries/users.sql:443) (src: backend/queries/users.sql:517).

### oauth_authorization_requests: security notes

- Handles, bindings and codes are 256 random bits each, and only their SHA-256 is stored
  (src: backend/internal/domain/connection/rules.go#NewSecret) (src: backend/internal/domain/connection/rules.go#HashSecret).
  The binding cookie name is `__Host-ghd_connect` on an `https` base URL and `ghd_connect` otherwise
  (src: backend/internal/server/oauth_authorize.go#connectCookie).
- `origin_key` gives the requester its own cap, so one address cannot fill the table for others.
- PKCE is required: `code_challenge` must be a 43-character S256 challenge, else the request is an
  `invalid_request` error request (src: backend/internal/domain/connection/service.go#Service.Authorize).

## oauth_grants

One row is one connection: a person's approval of one app. There is no uniqueness per person and
app. A person may hold several connections to one app, one per device, and the consent page can
replace older ones when asked. The row keeps the redirect URI it was approved for, which the
connection list and the audit entries show.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000076 | Connection id. Audit entries name it as the entity id of `oauth_grant`. |
| `user_id` | `uuid` | no | none | FK `users(id)` ON DELETE CASCADE | 000076 | The person the connection acts as. |
| `client_id` | `uuid` | no | none | FK `oauth_public_clients(id)` ON DELETE CASCADE | 000076 | The app. |
| `scopes` | `text[]` | no | none | CHECK at least one scope, and every scope is `tickets:read` or `tickets:write` | 000076 | The scopes the person granted. |
| `resource` | `text` | no | none | none | 000076 | The stored audience, issuer plus `/mcp`. |
| `redirect_uri` | `text` | no | none | CHECK (`oauth_grants_redirect_uri_check`): at most 2,000 octets, and a case-insensitive match (`~*`) of `^https?://[^/?#@:[:space:]][^/?#@[:space:]]*([/?]\|$)`. So the authority starts with a character that is not `/`, `?`, `#`, `@`, `:` or whitespace, holds no `/`, `?`, `#`, `@` or whitespace anywhere (which refuses userinfo), and is followed by `/`, `?` or the end of the text (which refuses a fragment straight after the host) | 000076 | Where the code was sent at approval. |
| `created_at` | `timestamptz` | no | `now()` | none | 000076 | Approval time. |
| `expires_at` | `timestamptz` | no | none | none | 000076 | Approval plus 90 days. No default: the insert sets it from the database clock. |
| `last_used_at` | `timestamptz` | yes | none | none | 000076 | Last use. A code exchange writes it; an authenticated `/mcp` request writes it at most once every five minutes. A refresh does not write it. |

- **Primary key**: `id` (`oauth_grants_pkey`).
- **Indexes**: `oauth_grants_user_idx` on `(user_id, client_id)`; `oauth_grants_client_idx` on `client_id`;
  `oauth_grants_expires_idx` on `expires_at`. None is unique (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:42).
- **Foreign keys**: `user_id` -> `users(id)` ON DELETE CASCADE; `client_id` ->
  `oauth_public_clients(id)` ON DELETE CASCADE. Referenced by `oauth_tokens.grant_id` (CASCADE) and
  `oauth_authorization_requests.grant_id` (SET NULL).
- **CHECK constraints**: `oauth_grants_scopes_check` (lines 29-30) and `oauth_grants_redirect_uri_check` (lines 36-37).
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Queries**: `backend/queries/oauth_connections.sql` (`InsertGrantUnderCap`, `DeleteGrantsForUserClient`,
  `TouchGrant`, `DeleteGrant`, `DeleteGrantForUser`, `DeleteGrantsForUser`, `DeleteGrantsForClient`,
  `DeleteAllGrants`, `ListGrantsForUser`, `ListGrants`, `CleanupGrants`, `GrantByTokenAndClient`,
  `CountGrantsForUserClient`, `LockUserForGrant`, `ApprovingSessionLive`, `EndSessionsOfUser`,
  `GetGrantWithClient`, `LockAllUsersForConnectionEnd`). The store is `connectionstore` (`Store.InsertGrant`, `Store.TouchGrant`,
  `Store.DeleteGrant`, `Store.DeleteGrantForUser`, `Store.ListGrants`, `Store.CleanupGrants`).
- **Used by**: [[mcp-connections]]; the account-side sweep in the `users.sql` lifecycle statements
  ([[data-identity-and-sessions]]).

### oauth_grants: lifecycle

- **Created** by `Service.Approve` in one transaction. The steps are: lock the person's row
  (`LockUserForGrant`, `FOR NO KEY UPDATE`, which returns no row for a deleted, disabled or service-account
  person, and then the approval answers `ErrUserNotEligible`); check that the approving session still exists and
  carries the account's current epoch (`ApprovingSessionLive`); check the role the page showed
  (`ErrRoleChanged`), the chosen scopes (`ErrInvalidScope`, a scope the app did not ask for) and the
  redirect URI against the allow-list (`ErrRedirectNotAllowed`); optionally delete the person's older
  connections to the same app (`DeleteGrantsForUserClient`, audit `connection_revoked` with
  `connection_reason` `replaced`); insert the connection under the cap of 20 (`InsertGrantUnderCap`);
  approve the request; mark the app used; and write audit `connection_approved`
  (src: backend/internal/domain/connection/service.go#Service.Approve) (src: backend/internal/database/connectionstore/store.go#Store.LockUser).
- **Cap.** `InsertGrantUnderCap` counts every connection the person holds, expired ones included,
  until cleanup removes them. At 20, approval is refused with `ErrTooManyConnections` (edge case 10)
  (src: backend/queries/oauth_connections.sql:108).
- **Expiry.** `expires_at` is approval time plus 90 days (`GrantTTL`). No statement extends it.
- **Use.** A code exchange writes `last_used_at` (`TouchGrant`, from `Service.Exchange`); a refresh does not (`Service.Refresh` never calls it). Neither `/oauth/authorize` (`Service.Authorize`) nor the approval writes it: the approval inserts the row with `last_used_at` NULL (src: backend/queries/oauth_connections.sql:106). An authenticated request writes
  it at most once every five minutes (`connectionUsedGranularity`)
  (src: backend/internal/middleware/connection.go#ConnectionAuth).
- **Deletion.** A connection is deleted by these paths. Each of items 1 to 12 writes an audit entry (item 10 is a path that no longer runs, and item 13 writes none): a single
  connection writes `connection_revoked` with `connection_reason` in its `before` state, a person's
  connections together write `connections_revoked` with `connections_revoked` and `connection_reason`,
  and an org-wide disconnect writes `all_connections_revoked` with no reason
  (src: backend/internal/domain/connection/entries.go#UserRevokedEntry).
  1. The person revokes one of their connections (`RevokeOne`, reason `owner`) or all of them
     (`RevokeAllForUser`, reason `owner`).
  2. The person signs out everywhere (`EndSessionsAndConnections`, reason `owner_sign_out`). It ends every
     session and every connection in one transaction, under the account's row
     (src: backend/internal/domain/connection/grants.go#Service.EndSessionsAndConnections).
  3. An administrator revokes one of a person's connections or all of them (`RevokeOne`, `RevokeAllForUser`,
     reason `admin`).
  4. An administrator disconnects everyone from one app (`RevokeAllForClient`, reason `admin_app`, one
     `connection_revoked` entry per connection). It first takes every account's row
     (`LockAccountsForConnectionEnd`, `LockAllUsersForConnectionEnd`), so an approval in flight is waited for and
     deleted with the rest (src: backend/internal/domain/connection/grants.go#Service.RevokeAllForClient)
     (test: backend/internal/domain/connection/tokens_test.go#TestOrgWideRevokeLocksTheAccountsFirst)
     (test: backend/internal/database/connectionstore/revoke_all_lock_test.go#TestRevokeAll_WaitsForAnApprovalInFlight).
  5. An administrator disconnects every connection of every person (`RevokeAll`, `DeleteAllGrants`). It
     takes every account's row first, as in item 4, and writes one `all_connections_revoked` entry for the lot
     (src: backend/internal/domain/connection/grants.go#Service.RevokeAll).
  6. The app revokes its own connection at `/oauth/revoke` (`client`), which deletes the whole connection
     (src: backend/internal/domain/connection/tokens.go#Service.Revoke).
  7. Approval replaces an older connection (`replaced`).
  8. A code is presented twice (`code_replayed`) or a refresh token is reused after its grace
     (`refresh_reused`) (src: backend/internal/domain/connection/tokens.go#Service.revokeReplay).
  9. The server ends the person's sessions and every connection when a passkey's signature counter did not
     advance, which may mean the key was copied (`passkey_suspect`, no actor)
     (src: backend/internal/domain/connection/entries.go#ReasonPasskeySuspect).
  10. Before S1 only, enrolling a first second factor ended the person's sessions and every connection
      (`factor_enrolled`, `ReasonFactorEnrolled`). Since S1 it ends no connection. The reason is kept so that
      entries written before S1 still read back (src: backend/internal/domain/connection/entries.go#ReasonFactorEnrolled).
  11. The owner's own "Also disconnect connected apps" box on a factor change ends the account's connections with
      reason `owner_factor_change`, the owner as the actor (src: backend/internal/domain/user/connection_reasons.go#ConnReasonOwnerFactorChange)
      (src: backend/internal/database/userstore/factor_change.go#disconnectApps). A passkey add (first or later)
      does the same through `RevokeAllForFactorChange`, in its own transaction after the key is stored
      (src: backend/internal/server/handler_passkeys.go#Server.disconnectAppsForFactor).
  12. A change to the account ends its connections, with the reason that change names
      (src: backend/internal/domain/user/connection_reasons.go#ConnReasonPasswordReset): `role_change`,
      `disabled`, `deleted`, `password_reset`, `mfa_reset`, `unlocked`, `owner_password` (the owner's own
      password change), and `passkey_removed_by_admin` (an administrator removing another person's passkey).
      The account statements in `users.sql` do this in the same statement as the change
      (src: backend/queries/users.sql:406) (src: backend/queries/users.sql:443) (src: backend/queries/users.sql:517)
      (src: backend/queries/users.sql:802).
  13. `CleanupGrants` (see below) deletes connections without an audit entry.
- **Cleanup.** `CleanupGrants` deletes a connection that has passed its `expires_at`, or that is more
  than one hour old and has no live (unspent, unexpired) refresh token. The hour lets a fresh
  approval's first exchange land; the refresh rule removes the connections whose app has stopped
  refreshing (src: backend/queries/oauth_connections.sql:293).

### oauth_grants: security notes

- A connection's access token is accepted on `/mcp` only: `ConnectionAuth` is mounted on `ProtectMCP` and nowhere
  else. A `ghd_rt_` token never authenticates a request, because the lookup accepts access tokens only
  (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/queries/oauth_connections.sql:194).
- The owner's state is judged at every use, not stored on the connection: a disabled, deleted or
  service-account owner gets no token, and the connection survives until a change deletes it.
  Connection lookups report the owner's state and the service decides
  (src: backend/internal/domain/connection/service.go#Service.LookupToken).
- A `ConnectionAuth` fault in the lookup, in the switch read or in the store answers `500 internal_error`,
  never a refusal (src: backend/internal/middleware/connection.go#ConnectionAuth).

## oauth_tokens

One row is one access token or one refresh token of a connection. Only the SHA-256 of the token is
stored, and the hash is the primary key. A rotated refresh token keeps its row, marked with
`used_at`, until its own expiry: that row is how a reused refresh token is recognised.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `token_hash` | `text` | no | none | primary key; CHECK 64 lowercase hex | 000076 | SHA-256 hex of the whole token, prefix included. |
| `grant_id` | `uuid` | no | none | FK `oauth_grants(id)` ON DELETE CASCADE | 000076 | The connection. |
| `kind` | `text` | no | none | CHECK `access` or `refresh` | 000076 | Which token this is. |
| `scopes` | `text[]` | no | none | CHECK at least one scope, each `tickets:read` or `tickets:write` | 000076 | The scopes this token carries. A refresh may narrow them. |
| `created_at` | `timestamptz` | no | `now()` | none | 000076 | Issue time. |
| `expires_at` | `timestamptz` | no | none | none | 000076 | The lifetime, capped at the connection's `expires_at` in the same statement. |
| `used_at` | `timestamptz` | yes | none | CHECK: only a refresh token may have it set | 000076 | When a refresh token was rotated. NULL for an access token. |

- **Primary key**: `token_hash` (`oauth_tokens_pkey`).
- **Indexes**: `oauth_tokens_grant_idx` on `grant_id`; `oauth_tokens_live_refresh_idx` on `grant_id` WHERE
  `kind = 'refresh' AND used_at IS NULL`; `oauth_tokens_expires_idx` on `expires_at`. The schema
  comment says a connection holds about 720 spent refresh rows in steady state, which the partial
  index leaves out (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:100).
- **Foreign keys**: `grant_id` -> `oauth_grants(id)` ON DELETE CASCADE.
- **CHECK constraints**: `oauth_tokens_kind_check`, `oauth_tokens_scopes_check` (lines 92-93),
  `oauth_tokens_only_refresh_is_spent` (line 97), `oauth_tokens_token_hash_check` (line 89).
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Queries**: `backend/queries/oauth_connections.sql` (`InsertToken`, `LockGrantOfRefreshToken`,
  `SpendRefreshToken`, `SpentRefreshToken`, `LookupConnectionToken`, `CleanupTokens`). The store is
  `connectionstore` (`Store.InsertToken`, `Store.SpendRefresh`, `Store.SpentRefresh`, `Store.LookupToken`,
  `Store.CleanupTokens`).
- **Used by**: [[mcp-connections]].

### Token formats and lifetimes

| Token | Format | Lifetime | Stored as |
|---|---|---|---|
| Access token | `ghd_at_` + 32 random bytes, base64url without padding (43 characters) | 1 hour, capped at the connection's `expires_at` | SHA-256 hex of the whole string |
| Refresh token | `ghd_rt_` + 32 random bytes, base64url (43 characters) | 30 days from issue, capped at the connection's `expires_at`; a new one is issued on every use | SHA-256 hex of the whole string |
| Authorization code | 32 random bytes, base64url (43 characters), no prefix | 60 seconds, single use | SHA-256 hex, `code_hash` |
| Handle and binding | 32 random bytes, base64url, no prefix | handle: 10 minutes with its request; binding: the same | SHA-256 hex, `handle_hash` and `binding_hash` |
| Connection | none | 90 days from approval; the person must approve again | the row |

(src: backend/internal/domain/connection/rules.go#NewSecret) (src: backend/internal/domain/connection/rules.go#HashSecret) (src: backend/internal/domain/connection/rules.go#AccessPrefix) (src: backend/internal/domain/connection/rules.go#RefreshPrefix)

The token lifetime constants are `AccessTTL` (1 hour), `RefreshTTL` (30 days), `RefreshGrace` (10
seconds), `GrantTTL` (90 days), `CodeTTL` (60 seconds) and `RequestTTL` (10 minutes)
(src: backend/internal/domain/connection/rules.go#AccessTTL).

### oauth_tokens: lifecycle

- **Issued** by `Service.Exchange` (a code, one access and one refresh) and `Service.Refresh` (a
  rotation). Both run in one transaction. The access token is capped at one hour, and the
  refresh token at 30 days, and each is capped at the connection's `expires_at` by the insert statement
  (src: backend/queries/oauth_connections.sql:151). The `expires_in` answer is the access token's seconds left. A `Refresh` with a scope narrows the new
  access token to a subset of the connection's scopes; the refresh token keeps the full set
  (src: backend/internal/domain/connection/tokens.go#Service.Refresh).
- **Spent.** `SpendRefreshToken` marks a refresh token `used_at = clock_timestamp()` only when it is
  unspent, unexpired, its connection is unexpired, and the presenting app is the connection's app
  (src: backend/queries/oauth_connections.sql:170). Access tokens are never spent.
- **Replay.** A refresh token that was already spent is checked by `SpentRefreshToken`. Within
  `RefreshGrace` (10 seconds) of the rotation it is refused and the connection stays. After the grace it
  deletes the connection with audit `refresh_reused` (src: backend/internal/domain/connection/tokens.go#Service.Refresh).
- **Refresh by an ineligible owner.** A refresh whose token is spent for a disabled, deleted or service-account
  owner issues no pair and is refused (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_DisabledOwnerRefused).
- **Expiry and cleanup.** `CleanupTokens` deletes every token past `expires_at` (src: backend/queries/oauth_connections.sql:291).
  Deleting a connection deletes its tokens through the cascade.
- **Revocation.** Each access token is looked up by its hash on each `/mcp` request, and only while it
  is unexpired and its connection is unexpired (`LookupConnectionToken`) (src: backend/queries/oauth_connections.sql:188).

## Rules

Invariants the schema enforces (not the application), numbered and cited.

1. Every public client id has the shape `ghd_pc_` plus 32 lowercase hex characters. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:9)
2. One registration, one client: `metadata_hash` is unique. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:10)
3. A registered client has between 1 and 10 redirect URIs. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:12)
4. A connection holds at least one scope and only `tickets:read` and `tickets:write`. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:29)
5. A connection's redirect URI is at most 2,000 octets, and it is an `http` or `https` URI (in either case) whose authority does not start with a delimiter, `@` or `:`, holds no `@` (no userinfo), and ends at `/`, `?` or the end of the text; the full expression is in the column table. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:36) The migration test refuses userinfo, a missing host, a port with no host and a redirect over 2,000 bytes, and accepts a bare host. (test: backend/internal/database/migration_000076_mcp_connections_test.go#TestMigration076_MCPConnections)
6. A connection's `expires_at` is required; no default exists, so the insert must set it. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:39)
7. A request is either pending (with challenge, scopes and resource) or an error request (with an error code and no person). (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:72)
8. A request's code columns are set together, and a code exists only with a person. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:75)
9. A used code needs a code. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:77)
10. A token is `access` or `refresh`, and only a refresh token can be spent. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:91) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:97)
11. Deleting a person deletes its connections and its requests; deleting an app deletes its connections and its requests; deleting a connection deletes its tokens, and sets the `grant_id` of a request that named it to NULL. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:27) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:67) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:51) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:68) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:90)

## Edge cases

1. A code presented a second time deletes the connection it produced and writes audit `code_replayed`. (test: backend/internal/domain/connection/tokens_test.go#TestCode_ReplayRevokesConnection)
2. A code exchanged with the wrong PKCE verifier, or a different redirect URI, is spent and refused, and the connection stays. (test: backend/internal/domain/connection/tokens_test.go#TestCode_MismatchStaysSpent) (test: backend/internal/domain/connection/tokens_test.go#TestCode_WrongVerifier)
3. A code exchanged by a person whose account was disabled inside the code's minute gets no token. (test: backend/internal/domain/connection/tokens_test.go#TestCode_InactiveOwnerRefused)
4. A refresh token presented again within 10 seconds of its rotation is refused without revoking the connection. (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_GraceWindowRefusesWithoutRevoking)
5. A refresh token presented again after the grace deletes the connection with audit `refresh_reused`. (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_ReuseAfterGraceRevokes)
6. Two parallel refreshes of one token: one is issued and the other lands in the grace window. (test: backend/internal/database/connectionstore/token_concurrency_test.go#TestToken_ConcurrentRefreshOneIssuedOneInGrace)
7. Another app presenting an unspent refresh token is refused, and nothing is spent. (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_OtherClientRefused)
8. A refresh that asks for a scope the connection does not hold is refused and the token is not spent. (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_ScopeNarrowing)
9. Access and refresh tokens never outlive their connection. (test: backend/internal/database/connectionstore/store_test.go#TestInsertToken_ExpiryIsTheDatabasesAndCappedAtTheConnection)
10. The 21st connection a person asks for is refused. (test: backend/internal/domain/connection/service_test.go#TestConsent_TwentyFirstRefused)
11. Approving again for the same app with "disconnect older" replaces the older connection and audits it as `replaced`. (test: backend/internal/domain/connection/service_test.go#TestConsent_DisconnectOlder)
12. An error request cannot be approved. (test: backend/internal/domain/connection/service_test.go#TestApprove_ErrorRequestIsNotApprovable)
13. A request over a pending cap is refused with the rate-limited page. (test: backend/internal/domain/connection/service_test.go#TestAuthorize_PendingCaps)
14. An identical registration returns the existing client. (test: backend/internal/domain/connection/service_test.go#TestRegister_SameMetadataSameClient)
15. Loopback registrations that differ only in port share one client. (test: backend/internal/domain/connection/service_test.go#TestRegister_LoopbackPortsShareAClient)
16. At 1,000 never-used clients the oldest is evicted to make room. (test: backend/internal/domain/connection/service_test.go#TestRegister_EvictsTheOldestUnusedClientAtTheCap)
17. Revoking with an unknown token says nothing and changes nothing. (test: backend/internal/domain/connection/tokens_test.go#TestRevoke_NoOps)
18. Spending a refresh token and deleting its connection concurrently do not deadlock. (test: backend/internal/database/connectionstore/token_concurrency_test.go#TestToken_SpendAndConnectionDeleteDoNotDeadlock)
19. Each cleanup statement runs whatever the others do. (test: backend/internal/domain/connection/service_test.go#TestCleanup_OneFailureDoesNotStopTheRest)
20. A refresh token whose connection has passed its 90 days gets no pair. (src: backend/queries/oauth_connections.sql:174) (test: backend/internal/database/connectionstore/store_test.go#TestRefresh_SpendThenSpent)
21. A rotated refresh token presented after the grace deletes the connection, whichever app presents it, because `SpentRefreshToken` does not compare the app (src: backend/queries/oauth_connections.sql:180) (src: backend/internal/domain/connection/tokens.go#Service.Refresh) (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_ReuseAfterGraceRevokes). Only an unspent token is compared with the app's `client_id` (src: backend/queries/oauth_connections.sql:175) (test: backend/internal/domain/connection/tokens_test.go#TestRefresh_OtherClientRefused).
22. A code whose connection was deleted has `grant_id` NULL, so the exchange finds no connection to revoke and refuses the code with no audit entry (src: backend/internal/database/connectionstore/store.go#Store.ReplayedCodeGrant) (src: backend/internal/domain/connection/tokens.go#Service.Exchange) (test: backend/internal/database/connectionstore/store_test.go#TestCode_SpendOnceThenReplayed).
23. An org-wide disconnect that cannot take the account locks deletes nothing and returns the fault. (test: backend/internal/domain/connection/tokens_test.go#TestOrgWideRevokeLocksTheAccountsFirst)

## Tests that pin it

- backend/internal/domain/connection/tokens_test.go: `TestExchange_IssuesAPair`, `TestCode_*`, `TestRefresh_*`, `TestRevoke_*`, `TestAuditEntriesCarryNoSecrets`, `TestRefresh_GraceIgnoresTheAppClock`, `TestExpiries_IgnoreTheAppClock`, `TestOrgWideRevokeLocksTheAccountsFirst`.
- backend/internal/domain/connection/rules_test.go: `TestParseRedirect`, `TestHashKey`, `TestMatches`, `TestResource`, `TestScopes`, `TestVerifyPKCE`, `TestNewSecret`, `TestNewClientID`, `TestMetadataHash`, `TestValidName`.
- backend/internal/domain/connection/service_test.go: `TestRegister_*`, `TestAuthorize_*`, `TestApprove_*`, `TestConsent_*`, `TestLookupToken`, `TestCleanup_RunsEveryStatement`, `TestCleanup_OneFailureDoesNotStopTheRest`.
- backend/internal/database/connectionstore/store_test.go: `TestClients_InsertLookupAndCap`, `TestRequests_InsertCaps`, `TestSpentRefresh_GraceIsDecidedByTheDatabase`, `TestCleanup_Requests`, `TestCleanup_Tokens`, `TestCleanup_Grants`, `TestCleanup_Clients`.
- backend/internal/database/connectionstore/token_concurrency_test.go: `TestToken_ConcurrentSpendOneWins`, `TestToken_ReuseAfterGraceRevokesOverPostgres`, `TestToken_SpendRacingARevokeIsDeterministic`.
- backend/internal/database/connectionstore/revoke_all_lock_test.go: `TestRevokeAll_WaitsForAnApprovalInFlight`.
- backend/internal/database/migration_000076_mcp_connections_test.go: `TestMigration076_MCPConnections`.
- backend/internal/server/oauth_token_test.go: the end-to-end token and replay tests.

## Configuration

These are constants in code, not settings. Whether connections exist at all is the setting
`mcp_connections_enabled`, and the allow-list of apps is `mcp_connection_redirect_hosts`; both are in
[[settings-keys]].

| Constant | Value | Where |
|---|---|---|
| `AccessTTL` | 1 hour | src: backend/internal/domain/connection/rules.go#AccessTTL |
| `RefreshTTL` | 30 days | src: backend/internal/domain/connection/rules.go#RefreshTTL |
| `RefreshGrace` | 10 seconds | src: backend/internal/domain/connection/rules.go#RefreshGrace |
| `GrantTTL` | 90 days | src: backend/internal/domain/connection/rules.go#GrantTTL |
| `CodeTTL` | 60 seconds | src: backend/internal/domain/connection/rules.go#CodeTTL |
| `RequestTTL` | 10 minutes | src: backend/internal/domain/connection/rules.go#RequestTTL |
| `MaxGrantsPerUser` | 20 connections per person | src: backend/internal/domain/connection/rules.go#MaxGrantsPerUser |
| `MaxUnusedClients` | 1,000 never-used clients | src: backend/internal/domain/connection/rules.go#MaxUnusedClients |
| `MaxPendingPerOriginClient` | 10 live requests per origin and app | src: backend/internal/domain/connection/rules.go#MaxPendingPerOriginClient |
| `MaxPendingPerOrigin` | 100 live requests per origin | src: backend/internal/domain/connection/rules.go#MaxPendingPerOrigin |
| `MaxPendingTotal` | 100,000 live requests in all | src: backend/internal/domain/connection/rules.go#MaxPendingTotal |
| Cleanup interval | every 10 minutes, first run one interval after boot | src: backend/cmd/server/main.go#connectionCleanupEvery |
| Cleanup pass timeout | 2 minutes | src: backend/cmd/server/main.go#connectionCleanupTimeout |

## Security notes

- Only hashes of codes, handles, bindings and tokens are stored. A database read yields nothing that
  can be presented.
- The code computes every expiry and the refresh grace from the database clock (`now()`,
  `clock_timestamp()`), not from the application clock (src: backend/internal/domain/connection/tokens.go#Service.Exchange).
- A code spend and a refresh spend take the connection's row lock first (`LockGrantOfCode`,
  `LockGrantOfRefreshToken`), so a spend and a delete of the same connection cannot deadlock
  (src: backend/queries/oauth_connections.sql:123) (src: backend/internal/database/connectionstore/store.go#Store.SpendCode).
- The caps are checked inside the insert statements, not in Go (src: backend/queries/oauth_connections.sql:36).

## Rebuild checklist

- [x] Every table in the group is an H2: `oauth_public_clients`, `oauth_authorization_requests`, `oauth_grants`, `oauth_tokens`.
- [x] Every column: type, null, default, constraint and introducing migration (000076).
- [x] Every index, foreign key with ON DELETE, and CHECK listed.
- [x] No triggers and no data-repair migrations.
- [x] Query file and store package named.
- [x] Chapters that use each table linked.
- [x] Diagram matches the foreign keys.

## Open questions

DESIGN.md, the section "A request with a connection token becomes a viewer", says: "The connection's `last_used_at` is written at most every 5 minutes, as for keys, and the code exchange also sets it, so the first write from `/mcp` may come up to five minutes after connecting." The code does the same, and a refresh does not write it (see `oauth_grants: lifecycle`, Use).

> [!question] The comment on `DeleteGrantsForUser` reads: "Every connection of one person and their approvals whose code is unspent. Only after LockUserForConnectionEnd in the same transaction (the store runs both): an approval holding the account's row has an insert this statement cannot see, so it waits for the row first, and its snapshot then has it." The statement deletes every request that names the person (`DELETE FROM oauth_authorization_requests r WHERE r.user_id = $1`), spent or unspent (src: backend/queries/oauth_connections.sql:220).

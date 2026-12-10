---
title: "Review: oauth-clients-and-service-users"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: oauth-clients-and-service-users

Accuracy review of [[oauth-clients-and-service-users]] at the pinned commit. Zero-tolerance area
(machine credentials): every numbered rule and edge case was traced, plus every Security note, the
Interfaces section, both diagrams, Configuration and the audit table.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Every rule describes what the code does. One rule is imprecise
about where a refusal is made, and six items carry a test citation that does not show what the
sentence says (the behaviour is true and other tests pin it; the fix is to cite those).

Counts: 71 claims checked (33 rules, 15 edge cases, 6 security notes, 17 others), 0 wrong,
7 imprecise (1 statement, 6 citations), 0 unverifiable.

The writer's riskiest claims hold. The secret is hashed before the lookup and compared with
`subtle.ConstantTimeCompare` on the two hex digests. An unknown client and a wrong secret answer the
same `401 invalid_client` with the same body; a lookup failure is `500` through `handleError`.
There is no `409` anywhere on the token endpoint: `409 service_account` belongs to the user routes.
The claims are `cid`, `scopes`, `sv` (omitted when empty), `sub`, `iat`, `exp`, with no `iss`, `aud`
or `jti`. A service-user PATCH carrying `email`, `role` `admin` or `reset_mfa` true is refused whole
with `409 service_account` before any write; DELETE is `409 service_account`; the `service_account`
list filter takes `true`, `false` or nothing.

Method: code read at the worktree HEAD. No Go test was run this round (the shared Postgres was in
use); cited tests were opened and read. Migrations `000041` and `000074` were read as files.

## Claims table

| # | Claim (short) | Verdict | Evidence |
|---|---|---|---|
| R1 | Client and service user in one statement; staff, `service_account`, address from the row id | TRUE | `auth.sql:92-99`: `'oauth-' \|\| sqlc.arg(id)::uuid \|\| '@service-account.invalid'`, and `id` is `oauth_clients.id`; migration `000041:27` uses `c.id` |
| R2 | Client id 16 hex, secret 64 hex, SHA-256 stored | TRUE | `handleCreateOAuthClient`: `clientIDRaw[:16]`; `GenerateToken` |
| R3 | Name and scopes validated at creation against the staff ceiling | TRUE | `validateCredentialName`, `checkKeyScopes(..., user.RoleStaff)` |
| R4 | Scopes checked at creation only; a role change touches no client row | TRUE | `SetUserRoleUnlessLastAdmin` deletes `api_keys`, sessions and connections only |
| R5 | Create and rotate: session and fresh proof; delete: session; list: session or `credentials:read` | TRUE | `adminRouter` |
| R6 | Only `client_credentials`, else `400 unsupported_grant_type` | TRUE | `handleOAuthToken` |
| R7 | Form or JSON, `415`, 64 KiB form `413`, JSON 1 MiB | TRUE | `readTokenRequest`, `maxTokenForm`; `respond.go#maxJSONBody` |
| R8 | Basic on the form branch only; conflicts are `400 invalid_request`; malformed Basic is `401` with a challenge | TRUE | `readBasic`; test bodies |
| R9 | Hash before lookup, constant-time compare, same answer for unknown and wrong | TRUE | `grantClientCredentials`; `TestOAuthToken_Refusals` compares the two bodies |
| R10 | Lookup failure is `500` | TRUE | `handleError` on a non-`ErrNotFound` error |
| R11 | Switched-off refusal after the secret | TRUE | `grantClientCredentials`; test body |
| R12 | `scope` subset, first unknown named, default all | TRUE (minor) | `strings.Fields` splits on any white space, repeats are dropped, the echoed scope is cut to 100 characters |
| R13 | HS256, one hour, claims set, no `iss`, `aud`, `jti` | TRUE | `IssueAccessToken`, `Claims`, `accessTokenTTL` |
| R14 | 200 body and the two cache headers | TRUE | headers are set before anything else, so refusals carry them too |
| R15 | `last_used_at` at most once a minute, best effort | TRUE | `auth.sql:109-112` |
| R16 | Verify, then look up by `cid` on every request | TRUE | `BearerAuth` |
| R17 | `sv` mismatch refused; no `sv` accepted | TRUE | `BearerAuth`; `TestBearerAuth_SecretVersion` pins all three cases |
| R18 | Active and a service account, else no actor | TRUE | `BearerAuth` |
| R19 | Actor fields | TRUE | `BearerAuth`. The `handleListOAuthClients` citation shows the groups being listed, not that they decide visibility |
| R20 | A `user`-role service user is served | TRUE | `BearerAuth` has no ceiling check |
| R21 | Role `admin` refused `409 service_account`, whole | TRUE, citation IMPRECISE | `handleUpdateUser`. The cited test (`...PatchAllowsStaffAndUserRoleButNeverAdmin`) only shows the allowed edits; it sends no `admin` |
| R22 | PATCH with `email`, `role` `admin` or `reset_mfa` true refused whole before any write | TRUE, citation IMPRECISE | `handleUpdateUser`. Same test cited; the test that pins this is `TestServiceAccount_PatchRefusesEveryOtherField` |
| R23 | Rename renames the client in the same statement | TRUE | `users.sql:224-229` |
| R24 | DELETE user is `409 service_account` | TRUE | `handleDeleteUser` |
| R25 | No password, MFA reset or passkey; "the domain refuses" | IMPRECISE | Password and MFA reset: `Service.AdminResetPassword` and `Service.ResetMFA` call `refuseServiceAccount`. The passkey refusal is not in the domain: it is `handler_passkeys.go#Server.accountFor`. The cited test covers the password only |
| R26 | The schema makes a service account inert | TRUE | migration `000041:10-17` |
| R27 | No key for a service user | TRUE | `handleCreateAPIKey`; test body |
| R28 | Disable stops the client; enable restores it | TRUE | test body |
| R29 | Rotation replaces at once; audited in the transaction | TRUE | `RotateOAuthClientSecretAudited`, `oauthClientRotatedEntry` |
| R30 | Delete removes the client and soft-deletes the user in one statement; `404` for unknown | TRUE | `auth.sql:128-133`; `DeleteOAuthClientAudited` |
| R31 | Deleted client's token stops | TRUE | `GetOAuthClientWithUser` matches nothing |
| R32 | List shows groups; hash not serialised | TRUE | `oauthClientView`; `json:"-"` |
| R33 | `service_account` filter | TRUE, citation IMPRECISE | `handleListUsersPaged`. The cited test never sends the parameter; `handler_admin_users_service_filter_test.go` does. Without `page`, `handleListUsers` replaces the whole query with `page=1`, so the parameter is dropped unread, not refused |

Edge cases: E1, E2, E3, E4, E5, E7, E9, E10, E12, E13, E14, E15 TRUE with supporting tests.

| # | Verdict | Evidence |
|---|---|---|
| E6 | TRUE, citation IMPRECISE | The cited test shows the refusal at issuance. "Refused on the next request" is pinned by `TestOAuthClients_DisablingTheUserStopsTheClient` |
| E8 | TRUE, citation IMPRECISE | The cited middleware test shows the actor is attached. Nothing in it issues a token |
| E11 | TRUE, citation IMPRECISE | `TestServiceAccount_OtherAdminRoutesRefuseIt` covers the password (`409`), a key on its behalf (`400`) and the delete (`409`). The MFA reset and the admin role are in `TestServiceAccount_AdminCannotGiveItAPasswordOrMFAOrAdminRole` |

Security notes: all six TRUE (`grantClientCredentials`, `handleConnectionToken` has its own limiter
`oauthTokenLimiter`, `BearerAuth`, `SecretVersion`, `checkKeyScopes`, `adminRouter`).

Others: the seven route rows TRUE (all seven operation ids exist in `docs/api/openapi.yaml`); token
request fields and error list TRUE; create and rotate answers TRUE; Configuration TRUE
(`config.go:39-45`); audit table TRUE with one detail (below).

## The correction suggested for data-credentials

Both parts are right.

- **Service-user address.** [[data-credentials]] writes the address as
  `oauth-<client id>@service-account.invalid`, in a note where "client id" means the public
  `client_id` column. The code uses the row id: `auth.sql:94` casts `sqlc.arg(id)` to `uuid`, and
  `id` is `oauth_clients.id`; migration `000041:27` concatenates `c.id`. Fix in data-credentials:
  "`oauth-<oauth_clients.id>@service-account.invalid` (the row's UUID, not the public `client_id`)".
  DESIGN.md says "client id" in the same place and is loose in the same way; this note's third open
  question already records that.
- **Edge case 1 citation.** data-credentials edge case 1 says "A 26th key for an account is refused,
  expired keys included" and cites `TestCreateAPIKey_CapAt25`. The test's `newKey` sets no
  `ExpiresAt`, so it pins the 26th refusal and not "expired keys included". Fix: cite
  `backend/queries/auth.sql:44` for the second half and add the `No test pins this` callout, as
  [[api-keys]] edge case 2 does.

One more in the same note, found on the way: data-credentials edge case 9 says no test pins a token
without `sv`. `TestBearerAuth_SecretVersion` does (its third assertion).

## Gap list

1. Every `401` on the Basic branch carries the `WWW-Authenticate: Basic realm="go-help-desk"`
   challenge, not only the malformed header (rule 8 names that one case).
2. The `oauth_client_deleted` entry carries its fields in `before` and nothing in `after`; the
   rotated entry carries the state in both, with `credential_replaced` in `after` only.
3. Rule 33: say that without `page` the parameter is ignored.
4. Rule 12: white space, repeats and the 100-character cut.
5. Checklist C9 says no ADR is directly related. [[adr-0009-credentials-follow-owner]] and
   [[adr-0010-fresh-proof-for-credentials]] cover rules 28 and 5.

## Diagram check

- Token sequence: matches `grantClientCredentials` and `BearerAuth` in order (lookup, compare,
  service-user check, scope subset, sign, stamp; then verify, lookup, `sv`, service-user check).
- Client state diagram: matches; disabling changes no client row.

## Required fixes

1. Rule 21 and rule 22: replace the test citation with
   `(test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_PatchRefusesEveryOtherField)`.
2. Rule 25. Old: "The domain refuses the write with `ErrServiceAccount`, which the response layer
   answers `409 service_account`." New: "The domain refuses a password and a second-factor reset
   with `ErrServiceAccount`, and the passkey ceremonies refuse it in the handler
   (`handler_passkeys.go#Server.accountFor`); the response layer answers both `409
   service_account`." Add
   `(test: backend/internal/server/service_account_guards_test.go#TestServiceAccount_PasskeyCeremoniesRefuseIt)`
   and
   `(test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_AdminCannotGiveItAPasswordOrMFAOrAdminRole)`.
3. Rule 33: cite a test in `backend/internal/server/handler_admin_users_service_filter_test.go`, and
   add gap 3.
4. Edge case 6: add
   `(test: backend/internal/server/service_account_clients_test.go#TestOAuthClients_DisablingTheUserStopsTheClient)`.
5. Edge case 8: drop "gets a token" or cite a test that issues one.
6. Edge case 11: cite `TestServiceAccount_AdminCannotGiveItAPasswordOrMFAOrAdminRole`.

## What I could not check

- No Go test was run. Test bodies were read; that shows what a test asserts, not that it passes.
- `JWT_SECRET` falling back to a generated key in `instance_secrets` (Configuration) was not traced;
  the note defers it to [[authn-overview]].
- What `UserDetailPage.tsx` renders for a service user. The note says it did not check this either.

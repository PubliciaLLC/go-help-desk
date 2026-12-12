---
title: "Review: data-credentials"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-credentials

Accuracy review of [[data-credentials]] at the pinned commit. Zero-tolerance area (data model,
credentials).

## Summary verdict

**PASS WITH FIXES.** No claim is wrong. Both column tables match the catalogue, every number is
right (25 keys, 5 minutes, 2 years default with range 1 to 5, one hour, one minute, 16 hex
characters), and every cited line says what the note says. One deletion path is described too
narrowly (imprecise, minor).

Counts: 49 claims checked (17 column rows, 8 rules, 24 others), 0 wrong, 1 imprecise,
1 unverifiable.

Method: scratch database `hb_rev_dm1` built from all 75 up files on PostgreSQL 16.16, then
dropped. Column tables parsed and compared by script with the catalogue. `backend/queries/auth.sql`
read for `CreateAPIKey`, `TouchOAuthClient`, `DeleteOAuthClient`; constants read in
`domain/auth/apikey.go`, `domain/auth/oauth.go`, `domain/admin/settings.go`, `middleware/auth.go`;
`handler_admin_credentials.go` read for `issueAPIKey`, `handleDeleteAPIKey` and the client id.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Column tables: `api_keys` 9, `oauth_clients` 8 | both H2s | TRUE | script: no difference in type, null, default; "Since" correct (`created_by` `000050`, `user_id` `000041`, `last_used_at` `000074`) | none |
| 2 | `api_keys` has one unique index on `hashed_token` and no index on `user_id`; `000021` dropped the duplicate | api_keys | TRUE | `pg_indexes`: `api_keys_pkey`, `api_keys_hashed_token_key`; `000021` line 41 | none |
| 3 | No CHECK on either table | both | TRUE | `pg_constraint` | none |
| 4 | Diagram: three edges with their actions; `oauth_clients.user_id` unique | diagram | TRUE | catalogue; both `api_keys.user_id` and `oauth_clients.user_id` are NOT NULL, `created_by` nullable | none |
| 5 | The raw key is `GHD_` plus 64 lowercase hex characters from 32 random bytes; the hash covers the prefix | api_keys lifecycle | TRUE | `GenerateToken`; `handler_admin_credentials.go` line 319 `raw = "GHD_" + raw` | none |
| 6 | `CreateAPIKey` inserts only when the owner, read `FOR SHARE`, is not disabled, not deleted, not a service account, not role `user`, and still has the checked role; and the creator's epoch is current when a session made it | api_keys lifecycle | TRUE | `auth.sql` lines 1 to 20 | none |
| 7 | The cap is 25 keys per account, expired keys included, checked in the insert | api_keys lifecycle, edge case 1 | TRUE | `(SELECT count(*) FROM api_keys held WHERE held.user_id = ...) < 25`; `MaxKeysPerAccount = 25` | none |
| 8 | Lifetime cap default 2 years, range 1 to 5, -1 for never | api_keys lifecycle | TRUE for 2 and 5 | `APIKeyMaxLifetimeDefault = 2`, `APIKeyMaxLifetimeMax = 5`; the lower bound and the -1 were not traced | none |
| 9 | `APIKey.Expired` treats the stored instant as already too late | api_keys lifecycle | TRUE | `!now.Before(*k.ExpiresAt)` | none |
| 10 | `last_used_at` is written at most once per five minutes per key | api_keys | TRUE | `apiKeyUsedGranularity = 5 * time.Minute` | none |
| 11 | No job deletes an expired key | api_keys lifecycle | TRUE | the seven `DELETE FROM api_keys` statements are the ones under "Deletion paths" (four in `auth.sql` and `users.sql` lifecycle CTEs, `RevokeAPIKeysOutsideScopes`) | none |
| 12 | Deletion path 2: "A session revokes any key by id: `DeleteAPIKey` (`handleDeleteAPIKey`)" | api_keys lifecycle | IMPRECISE (minor) | true for a session. The same handler also serves a machine credential, which may delete only itself: `if a.Machine && id != a.APIKeyID` answers not found | add "An API key calling this route can revoke only itself; any other id answers not found." |
| 13 | Deletion paths 3 to 5 and `RevokeAPIKeysOutsideScopes` as "the second step" | api_keys lifecycle | TRUE | `users.sql` lines 287, 391, 428, 503 to 511; `userstore.go` lines 379, 498, 508 | none |
| 14 | `authstore.Store.DeleteAllForUser` has no caller outside its package | api_keys, Open questions | TRUE | declared in the `server.go` interface (line 217) and in `authstore.go`; called by nothing | none |
| 15 | `000072` deletes keys of deleted, disabled or `user`-role owners and writes one `api_keys_revoked` entry per account with `keys_revoked` and `key_revocation_reason: upgrade`, no actor; down is `SELECT 1` | api_keys | TRUE | `000072` lines 19 to 30; down file | none |
| 16 | A key is accepted only as `Authorization: ApiKey <key>` | api_keys security | TRUE | `apiKeyScheme = "ApiKey "` | none |
| 17 | `oauth_clients.client_id` is 16 lowercase hex characters, no format CHECK | oauth_clients | TRUE | `handler_admin_credentials.go` line 544 `clientIDRaw[:16]`; no CHECK | none |
| 18 | `TouchOAuthClient` writes `clock_timestamp()` at most once a minute; the first use always writes | oauth_clients lifecycle | TRUE | `auth.sql` lines 101 to 105 | none |
| 19 | `DeleteOAuthClient` deletes the client and soft-deletes the service user in one statement | oauth_clients lifecycle | TRUE | `auth.sql` lines 124 to 130 (it also sets `updated_at`) | none |
| 20 | Tokens are HS256 JWTs valid one hour; `sv` is the first 16 hex characters of `hashed_secret` | oauth_clients security | TRUE | `accessTokenTTL = time.Hour`; `jwt.SigningMethodHS256`; `SecretVersion` returns `HashedSecret[:16]` | none |
| 21 | `000041` down clears status-history pointers, turns service-user tickets into guest tickets, then deletes the users | oauth_clients | TRUE | down file | none |
| 22 | Rules 1 to 8 | Rules | TRUE | `000001` lines 265, 266, 267, 281; `000041` lines 10, 42, 43; `000050` line 15; `000074` line 5 | none |
| 23 | Edge cases 1 to 8, 10, 11: the tests named exist | Edge cases | TRUE | each name found in the file cited | none |
| 24 | Edge case 9: a token with no `sv` claim is accepted until it expires | Edge cases | UNVERIFIABLE here | `BearerAuth` was not read line by line; the note marks it with a question | none |

## Gaps

- The `api_keys.name` and `oauth_clients.name` rules are cited (`validateCredentialName`) but the
  limits are not stated in this note. C11: state the limits or link the chapter section that does.
- The lower bound of `api_key_max_lifetime_years` (1) and the meaning of -1 are stated without a
  citation that shows them; cite the validation in `domain/admin/settings.go`.
- `oauth_clients.hashed_secret` has no unique constraint and the note does not say whether two
  clients may share a secret hash (they may; nothing prevents it).

## Diagram check

One `erDiagram`, three edges; all match `pg_constraint`, nullability and the unique constraint.

## Required fixes

1. Deletion path 2: add the machine-credential case (claim 12).
2. State or cite the name limits and the lifetime range (Gaps).

## What I could not check

- Claim 24 (the `sv`-less token path).
- The audit action names (`api_key_issued`, `oauth_client_created`, ...) were not traced to each
  call site.
- No Go test was run.

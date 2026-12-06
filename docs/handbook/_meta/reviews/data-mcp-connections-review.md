---
title: "Review: data-mcp-connections"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-mcp-connections

Accuracy review of [[data-mcp-connections]] at the pinned commit. Zero-tolerance area (data model,
MCP connections). Every number in the note was checked against
`backend/internal/domain/connection` and the SQL.

## Summary verdict

**FAIL**, on two WRONG claims, each stated twice.

1. "An exchange and a refresh write [`oauth_grants.last_used_at`] every time." A refresh does not
   write it. `Service.Refresh` never calls `TouchGrant`.
2. "The `DeleteGrantsForClient` and `DeleteAllGrants` store methods exist, but no caller outside
   tests reaches them at this commit." Both are reached from the admin connections route, through
   `Service.RevokeAllForClient` and `Service.RevokeAll`. The first Open question repeats the error,
   and the note contradicts itself: it lists `RevokeAllForClient` as a deletion path two lines
   earlier.

Every number is right: 1 hour, 30 days, 10 seconds, 90 days, 60 seconds, 10 minutes; caps 20,
1,000, 10, 100, 100,000; cleanup every 10 minutes with a 2-minute timeout; 5 minutes between
`last_used_at` writes on `/mcp`; 1 hour between client `last_used_at` writes; 24 hours and 30 days
for client cleanup; 1 day for requests; 1 hour for a connection with no live refresh token. All
four column tables (44 columns), every index and every CHECK match the catalogue.

Counts: 108 claims checked (44 column rows, 11 rules, 21 edge cases, 32 others), 2 wrong,
1 imprecise, 2 unverifiable.

Method: scratch database `hb_rev_dm1` built from all 75 up files on PostgreSQL 16.16, then
dropped. Column tables compared by script with the catalogue; `000076` read with line numbers;
`backend/queries/oauth_connections.sql` read whole; `rules.go`, `tokens.go`, `grants.go`,
`entries.go`, the `Approve` function of `service.go`, `middleware/connection.go` and the cleanup
loop in `cmd/server/main.go` read.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Column tables: `oauth_public_clients` 9, `oauth_authorization_requests` 19, `oauth_grants` 9, `oauth_tokens` 7 | four H2s | TRUE | script: no difference in type, null or default | none |
| 2 | Six diagram edges with their actions | diagram | TRUE | `pg_constraint`; `oauth_authorization_requests.user_id` and `grant_id` are nullable, the rest NOT NULL | none |
| 3 | `oauth_public_clients`: two unique constraints, the partial index, six CHECKs named `oauth_public_clients_<column>_check` | oauth_public_clients | TRUE | catalogue: `client_id`, `metadata_hash`, `client_name`, `redirect_uris`, `software_id`, `software_version` | none |
| 4 | Client id is `ghd_pc_` plus 32 lowercase hex digits | rule 1 | TRUE | `000076` line 9; `NewClientID` (16 random bytes, hex) | none |
| 5 | Name 1 to 100 characters; 1 to 10 redirect URIs; software fields at most 200 octets | oauth_public_clients | TRUE | CHECKs; `maxNameRunes = 100`, `maxRedirectURIs = 10`, `maxSoftwareBytes = 200` | none |
| 6 | `MaxUnusedClients` is 1,000; eviction leaves fewer than the cap; a client with a grant or a live request is not evictable | lifecycle, Cap | TRUE | `MaxUnusedClients = 1000`; `EvictUnusedClients`: `LIMIT greatest(0, count - (max_unused - 1))`, two `NOT EXISTS` | none |
| 7 | `MarkClientUsed` writes when NULL or more than one hour old; called by an approval and a code exchange | lifecycle | TRUE | `interval '1 hour'`; callers `service.go:559` (Approve) and `tokens.go:95` (Exchange) only | none |
| 8 | `CleanupPublicClients`: no grant, no live request, and never used and older than 24 hours, or last use (or creation) older than 30 days | lifecycle | TRUE | query at line 291 | none |
| 9 | `oauth_authorization_requests` indexes (two unique, six others) | oauth_authorization_requests | TRUE | `000076` lines 79 to 84 | none |
| 10 | The three named CHECKs and what they say | oauth_authorization_requests | TRUE | `000076` lines 72 to 77 | none |
| 11 | `state` at most 1,024 octets; `origin_key` at most 100 characters; challenge 43 base64url characters; four error codes | column table | TRUE | CHECKs; `maxStateBytes = 1024`, `maxOriginKey = 100`, `challengeLen = 43` | none |
| 12 | `RequestTTL` 10 minutes, from the database clock | lifecycle | TRUE | `RequestTTL = 10 * time.Minute`; `now() + make_interval(secs => ttl_seconds)` | none |
| 13 | Caps: 10 per origin and app, 100 per origin, counting live unapproved rows; 100,000 in all, counting every live row | lifecycle, Caps | TRUE | constants 10, 100, 100000; the first two subqueries have `user_id IS NULL AND expires_at > now()`, the third only `expires_at > now()` | none |
| 14 | `CodeTTL` 60 seconds; approval sets user, grant, scopes, code hash and code expiry in one update; an error request is never approved | lifecycle | TRUE | `CodeTTL = 60 * time.Second`; `ApproveAuthorizationRequest` has `error_code IS NULL` | none |
| 15 | `DeleteConnectRequest` deletes a pending request only | lifecycle | TRUE | `user_id IS NULL AND error_code IS NULL AND expires_at > now()` | none |
| 16 | `CleanupAuthorizationRequests`: created more than one day ago, or unapproved and expired | lifecycle | TRUE | query at line 272 | none |
| 17 | Binding cookie `__Host-ghd_connect` on HTTPS, `ghd_connect` on loopback | security notes | TRUE | `oauth_authorize.go` lines 18 and 20 | none |
| 18 | `oauth_grants`: three indexes, none unique; two CHECKs at lines 29-30 and 36-37 | oauth_grants | TRUE | `000076` | none |
| 19 | `GrantTTL` 90 days; cap 20 counts every connection of the person, expired included | lifecycle | TRUE | `GrantTTL = 90 * 24 * time.Hour`; `MaxGrantsPerUser = 20`; `InsertGrantUnderCap` counts with no expiry filter | none |
| 20 | Approval order: lock the person (`FOR NO KEY UPDATE`), check the session, delete older, insert under cap, approve, mark used, audit | lifecycle | TRUE | `Approve`: `LockUser`, `SessionLive`, `DeleteGrantsForUserClient` with `ReasonReplaced`, `InsertGrant`, `ApproveRequest`, `MarkClientUsed`, `approvedEntry` | none |
| 21 | "`last_used_at` ... An exchange and a refresh write it every time; an authenticated `/mcp` request writes it at most once every five minutes" | oauth_grants column table; lifecycle "Use" | **WRONG** (refresh) | `TouchGrant` has two callers: `tokens.go:98`, inside `Service.Exchange`, and `Service.Touch` (`service.go:664`), which `mcp_challenge.go:57` calls for `/mcp`. `Service.Refresh` (`tokens.go` lines 125 to 200) calls `insertPair` and nothing else that writes the connection. The five minutes is right: `connectionUsedGranularity = 5 * time.Minute` | see Required fixes |
| 22 | Deletion reasons `owner`, `owner_sign_out`, `admin`, `admin_app`, `client`, `replaced`, `code_replayed`, `refresh_reused`, and the account-change reasons | lifecycle | TRUE, incomplete | `entries.go` lines 26 to 35 and `connection_reasons.go`. Not in the note: `passkey_suspect` and `factor_enrolled` (`entries.go` 28, 29), and the route that deletes every connection of every person (`Service.RevokeAll`, one audit entry for the lot) | add the two reasons and the path |
| 23 | "The `DeleteGrantsForClient` and `DeleteAllGrants` store methods exist, but no caller outside tests reaches them at this commit." | lifecycle "Deletion"; first Open question | **WRONG** | `grants.go:205`: `RevokeAllForClient` calls `st.DeleteGrantsForClient`; `grants.go:231`: `RevokeAll` calls `st.DeleteAllGrants`; `handler_admin_connections.go` lines 125 and 127 call both services | see Required fixes |
| 24 | `CleanupGrants`: expired, or older than one hour with no live refresh token | lifecycle | TRUE | query at line 283 | none |
| 25 | `oauth_tokens`: primary key is the hash; three indexes; four CHECKs at the lines given | oauth_tokens | TRUE | `000076` lines 89, 91, 92-93, 97, 99, 102, 103 | none |
| 26 | The schema comment says about 720 spent refresh rows per connection, cited to line 100 | oauth_tokens | TRUE | lines 100 and 101 | none |
| 27 | Access token: `ghd_at_` plus 32 random bytes, unpadded base64url (43 characters); refresh the same with `ghd_rt_`; hashed whole | Token formats | TRUE | `NewSecret`: 32 bytes, `base64.RawURLEncoding`, `HashSecret(raw)`; prefixes at `rules.go` 52, 53 | none |
| 28 | `AccessTTL` 1 hour, `RefreshTTL` 30 days, `RefreshGrace` 10 seconds; both lifetimes capped at the connection's `expires_at` in the insert | Token formats, Configuration | TRUE | `rules.go` 33 to 38; `InsertToken` uses `LEAST(now() + ttl, grant.expires_at)` | none |
| 29 | `expires_in` is the access token's seconds left | lifecycle | TRUE | `RETURNING floor(extract(epoch FROM expires_at - now()))::int`; `insertPair` returns the access token's value | none |
| 30 | A refresh with a scope narrows the access token only; the new refresh token keeps the full set | lifecycle | TRUE | `tokens.go`: access `Scopes: scopes`, refresh `Scopes: sp.Scopes` | none |
| 31 | `SpendRefreshToken`: unspent, unexpired, connection unexpired, presenting app is the connection's app; `used_at = clock_timestamp()` | lifecycle | TRUE | query at line 167 | none |
| 32 | `SpentRefreshToken` decides the grace in the database and does not compare the app | lifecycle, edge case 21 | TRUE | `(clock_timestamp() - used_at) <= make_interval(secs => grace_seconds)`; no client in the WHERE | none |
| 33 | `LookupConnectionToken` accepts access tokens only, unexpired, connection unexpired | lifecycle, security | TRUE | `t.kind = 'access' AND t.expires_at > now() AND g.expires_at > now()` | none |
| 34 | Cleanup every 10 minutes, first run one interval after boot, 2-minute timeout | Configuration | TRUE | `connectionCleanupEvery = 10 * time.Minute`; `connectionCleanupTimeout = 2 * time.Minute`; a ticker with no immediate run | none |
| 35 | Rules 1 to 11 with their cited lines | Rules | TRUE | `000076` lines 9, 10, 12, 27, 29, 36, 39, 51, 68, 72, 75, 77, 90, 91, 97 | none |
| 36 | Edge cases 1 to 19: the tests named exist | Edge cases | TRUE | each name found in the file cited | none |
| 37 | Edge case 20: no test pins a refresh on an expired connection | Edge cases | TRUE | no test name mentions an expired connection or grant; `TestRefresh_ExpiredTokenRefused` exists | none |
| 38 | `origin_key` is the address, or the /64 of an IPv6 address | column table | UNVERIFIABLE here | the comments at `rules.go:42` and `service.go:213` say so; the function that computes it was not read | none |
| 39 | Audit `credential_id` names the connection (`oauth_grants.id`) | oauth_grants column table | TRUE | `entries.go` lines 89, 100, 111: `CredentialID: &g.ID` | none |
| 40 | The `oauth_authorization_requests` "Queries" list | oauth_authorization_requests | IMPRECISE (minor) | `LockGrantOfCode` (line 123) is a statement on this table and is missing from the list; it is named later under Security notes | add it |
| 41 | "Handles, bindings and codes are 256 random bits each" | security notes | UNVERIFIABLE here | `NewSecret` makes 32 bytes; that `Authorize` and `Approve` use it for all three was not traced | none |

## Gaps

- The deletion list lacks three paths (claim 22). A rebuilder would not build "disconnect
  everyone" or the two factor-driven reasons from this note.
- The `oauth_grants` "Queries" list omits `CountGrantsForUserClient`, `LockUserForGrant`,
  `ApprovingSessionLive` and `EndSessionsOfUser`; the first three are named only in prose.
- Because a refresh does not write `last_used_at`, an app that only refreshes and never calls
  `/mcp` shows a stale "last used". The note should say so once claim 21 is fixed, and should ask
  the owner whether that is intended.
- The second Open question (a replayed code after the connection was deleted) is real.

## Diagram check

One `erDiagram`, six edges. All match `pg_constraint` and nullability.

## Required fixes

1. `oauth_grants.last_used_at`, column table. Old: "Last use. An exchange and a refresh write it
   every time; an authenticated `/mcp` request writes it at most once every five minutes."
   New: "Last use. A code exchange writes it; an authenticated `/mcp` request writes it at most
   once every five minutes. A refresh does not write it."
2. `oauth_grants` lifecycle, "Use". Old: "An exchange and a refresh write `last_used_at`
   (`TouchGrant`)." New: "A code exchange writes `last_used_at` (`TouchGrant`); a refresh does
   not." Add a `> [!question]` asking whether a refresh should.
3. `oauth_grants` lifecycle, "Deletion". Delete the sentence "The `DeleteGrantsForClient` and
   `DeleteAllGrants` store methods exist, but no caller outside tests reaches them at this
   commit." Add: "an administrator disconnects everyone (`RevokeAll`, `DeleteAllGrants`, one audit
   entry for the lot)". Add the reasons `passkey_suspect` and `factor_enrolled`.
4. Open questions: delete the first question (its premise is false).
5. Add `LockGrantOfCode` to the request table's query list.

## What I could not check

- Claims 38 and 41.
- The audit action names and the exact refusal each edge case returns were taken from test names;
  no Go test was run.
- The allow-list and URI rules, which the note delegates to [[mcp-connections]].

---
title: "Review: data-mcp-connections (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-mcp-connections (recheck)

Second-pass accuracy review of [[data-mcp-connections]] at the pinned commit, after the fixes for
the first review ([[data-mcp-connections-review]]). Zero-tolerance area (data model, MCP
connections).

## Summary verdict

**PASS.** No WRONG claim and no imprecise claim in the sample. Both WRONG claims of the first
review are fixed and the new text is true: a refresh does not write `last_used_at`, and the two
"delete all" store methods are described with their real callers. The deletion list now has every
reason the code defines. The two claims the first review could not verify were traced and are true.

Counts: 96 claims checked (44 column rows, 11 rules, 41 others), 0 wrong, 0 imprecise,
0 unverifiable.

Method: scratch database `hb_rev2_scratch` built from all 75 up files, dropped at the end of the
run. The four column tables were compared by script with the catalogue (44 rows, no difference).
All 13 non-key indexes and every CHECK were read from the catalogue. 25 cited lines of `000076`
and of `backend/queries/oauth_connections.sql` opened. `entries.go`, `rules.go`, `grants.go`,
`tokens.go`, `user/connection_reasons.go`, the cleanup statements and `middleware/connection.go`
read.

## First-round findings

| First-round claim | Fix asked | State now | Is the fix true? |
|---|---|---|---|
| 21: a refresh writes `last_used_at` (WRONG) | a code exchange writes it; a refresh does not | fixed in the column table and in "Use" | yes: `TouchGrant` has two callers, `tokens.go:98` (inside `Service.Exchange`, which runs from line 35 to 124) and `service.go:664` (`Service.Touch`). `Service.Refresh` starts at line 125 and never calls it. `connectionUsedGranularity` is 5 minutes |
| 23: `DeleteGrantsForClient` and `DeleteAllGrants` have no caller (WRONG) | delete the sentence; describe `RevokeAll` | done; the first Open question is replaced | yes: `RevokeAllForClient` writes one entry per connection with `ReasonAdminApp`; `RevokeAll` calls `DeleteAllGrants` and the action is `all_connections_revoked` (`entries.go:23`) |
| 22: reasons `passkey_suspect` and `factor_enrolled` missing | add | added, with their triggers | yes: `entries.go` lines 28 and 29; `handler_passkeys.go` comments at lines 393 and 542 ("no actor: the server decided") |
| 40: `LockGrantOfCode` missing from the query list | add | added | yes: `oauth_connections.sql:123` |
| Gap: `oauth_grants` query list | add four names | added | yes: all 39 query names of the file exist as written |
| 38: `origin_key` is the address or the /64 (was UNVERIFIABLE) | none | unchanged | now verified TRUE: `server/connections.go` lines 147 and 148, passed as `OriginKey` in `oauth_authorize.go:83` |
| 41: handles, bindings and codes are 256 random bits (was UNVERIFIABLE) | none | unchanged | now verified TRUE: `NewSecret("")` at `service.go` lines 301, 305 and 483; `NewSecret` reads 32 random bytes |
| New Open question on refresh and `last_used_at` | add | added | it is a real question |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | 44 column rows: type, null, default, migration | four tables | TRUE (44 of 44) | script diff against the catalogue |
| 2 | The index list of each table | four tables | TRUE | `pg_indexes`: 13 non-key indexes and 4 unique constraints, as listed |
| 3 | Six CHECKs on `oauth_public_clients`, each named `oauth_public_clients_<column>_check` | oauth_public_clients | TRUE | `pg_constraint` |
| 4 | The three named CHECKs on requests and what each says | oauth_authorization_requests | TRUE | `pg_get_constraintdef` of `oauth_requests_pending_or_error`, `_code_set_together`, `_used_needs_code` |
| 5 | The four CHECKs on `oauth_tokens` and their line numbers (89, 91, 92-93, 97) | oauth_tokens | TRUE | `000076` lines opened |
| 6 | Rules 1 to 11 with their cited lines | Rules | TRUE | `000076` lines 9, 10, 12, 27, 29, 36, 39, 51, 68, 72, 75, 77, 90, 91, 97 |
| 7 | `MarkClientUsed` writes when NULL or older than one hour | oauth_public_clients lifecycle | TRUE | `oauth_connections.sql` lines 29 to 34 |
| 8 | Client cleanup: no grant, no live request, and never used for 24 hours or unused for 30 days | oauth_public_clients lifecycle | TRUE | `CleanupPublicClients` |
| 9 | Request cleanup: older than one day, or unapproved and expired | requests lifecycle | TRUE | `CleanupAuthorizationRequests` |
| 10 | Grant cleanup: expired, or older than one hour with no unspent, unexpired refresh token | oauth_grants lifecycle | TRUE | `CleanupGrants` |
| 11 | Constants: 1 hour, 30 days, 10 seconds, 90 days, 60 seconds, 10 minutes; caps 20, 1,000, 10, 100, 100,000 | Configuration | TRUE | `rules.go` lines 33 to 49 |
| 12 | Cleanup every 10 minutes, pass timeout 2 minutes | Configuration | TRUE | `main.go` lines 813 and 818 |
| 13 | Token prefixes `ghd_at_`, `ghd_rt_`; 32 random bytes, unpadded base64url | Token formats | TRUE | `rules.go` lines 52, 53, 423 to 430 |
| 14 | Cookie names `__Host-ghd_connect` and `ghd_connect` | requests security notes | TRUE | `oauth_authorize.go` lines 18 and 20 |
| 15 | The account-change reason for an administrator's passkey removal is `passkey_removed_by_admin` | oauth_grants lifecycle | TRUE | `ConnReasonPasskeyRemoved` in `user/connection_reasons.go` |
| 16 | Owner and administrator revocations use `owner`, `owner_sign_out`, `admin` | oauth_grants lifecycle | TRUE | `grants.go` comments at lines 44, 55, 84; `handler_me_connections.go:102`; `handler_admin_connections.go:181` |
| 17 | The 21 test names of the edge cases, sampled | Edge cases | TRUE by name | sampled; no Go test run |

## Gaps

None new. The allow-list and URI rules stay delegated to [[mcp-connections]].

## Diagram check

One `erDiagram`, six edges. All match `pg_constraint` and nullability
(`oauth_authorization_requests.user_id` and `grant_id` are nullable; the other four are NOT NULL).

## Required fixes

None.

## What I could not check

- The audit action names and the exact refusal each edge case returns were taken from test names;
  no Go test was run.
- `Service.Approve` was not re-read line by line this round; the first review read it.

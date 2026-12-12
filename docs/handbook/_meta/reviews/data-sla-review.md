---
title: "Review: data-sla"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-sla

Accuracy review of [[data-sla]] at the pinned commit. Zero-tolerance area (data model).

## Summary verdict

**FAIL**, on one WRONG claim: the `sla_policies` migrations line says `000019` allowed "tier 2
(category-only) and tier 4 (catch-all)". Category-only is tier 3, as the note's own Concepts
section and the query say. It is a one-word fix. Everything else sampled is true: both column
tables, the partial unique index, the foreign keys, the CHECKs and the query behaviour.

Counts: 24 claims checked, 1 wrong, 1 imprecise, 0 unverifiable.

Method: scratch database built from all 75 up files; catalogue read for both tables. Code read in
`backend/queries/sla.sql`, migrations `000019` (up and down), `000027`, `000043` (up and down),
`000067`, `backend/internal/domain/sla/service.go`, `crossing.go`, and `backend/cmd/server/main.go`.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `sla_policies` column table (6 columns); `priority` nullable since `000019` | sla_policies | TRUE | catalogue | none |
| 2 | `sla_policies` has the primary key only; no index on `category_id` | sla_policies | TRUE | `pg_indexes` | none |
| 3 | `sla_policies_priority_check` with four values; NULL passes | sla_policies | TRUE | `pg_get_constraintdef` | none |
| 4 | Tiers: 1 priority and category, 2 priority only, 3 category only, 4 catch-all; lowest wins | Concepts | TRUE | `FindSLAPolicy` ORDER BY CASE | none |
| 5 | "`000019` drops the NOT NULL so that tier 2 (category-only) and tier 4 (catch-all) policies can be stored" | sla_policies, Migrations | **WRONG** | category-only is tier 3. `000019` says "the last two could not be stored"; `FindSLAPolicy` says "tiers 3 and 4 could neither be stored nor matched". Tier 2 (priority only) was always storable | "tier 2 (category-only)" becomes "tier 3 (category-only)" |
| 6 | `000019` down deletes NULL-priority policies and fails if a record references one | sla_policies | TRUE | down file; `sla_records.policy_id` is RESTRICT | none |
| 7 | `ListSLAPolicies` is ordered by severity, then name | Readers | TRUE | CASE on priority, catch-all last, then `name` | none |
| 8 | `FindSLAPolicy` has no tie-break among equal tiers | sla_policies | TRUE | ORDER BY the tier only, `LIMIT 1` | none |
| 9 | Application targets: more than 0 and at most `math.MaxInt32`; name not empty | sla_policies | TRUE | `service.go#validatePolicy` | none |
| 10 | `sla_records` column table (14 columns) | sla_records | TRUE | catalogue; `id` is attnum 9, added by `000043` | none |
| 11 | Primary key on `id`; `sla_records_current_idx` unique on `(ticket_id) WHERE superseded_at IS NULL`; `sla_records_ticket_idx` | sla_records | TRUE | `pg_indexes` | none |
| 12 | Foreign keys: `ticket_id` CASCADE, `policy_id` RESTRICT; `policy_id` not indexed | sla_records | TRUE | `pg_constraint`, `pg_indexes` | none |
| 13 | One CHECK: `paused_seconds_at_start >= 0`; the elapsed columns have none | sla_records | TRUE | `pg_constraint` | none |
| 14 | A fact is written with `COALESCE`; first writer wins | Lifecycle | TRUE | `SetSLAFirstResponse` | none |
| 15 | Every record write carries `superseded_at IS NULL` | Invariants | TRUE | `SetSLAFirstResponse`, `StampSLABreaches`, `StampSLACrossings` (in `cur`), `SupersedeSLARecord`, `UpdateSLARecord` | none |
| 16 | An at-risk stamp and a breach stamp of one target are never set by one statement; at-risk is not set on a breached target | Invariants, Lifecycle | TRUE | `won` CTE: `response_at_risk AND NOT response_breach AND response_breached_at IS NULL` | none |
| 17 | `StampSLABreaches` and `UpdateSLARecord` are deprecated with no production caller | Writers | TRUE | both query comments say so | none |
| 18 | `SupersedeSLARecord` writes only `superseded_at` | Concepts | TRUE | `sla.sql:364` | none |
| 19 | `000027` fills the two elapsed columns with an UPDATE at lines 40 and 54 | Data-repair | TRUE | file | none |
| 20 | `000043` down deletes every superseded record | Edge cases 11 | TRUE | `DELETE FROM sla_records WHERE superseded_at IS NOT NULL` | none |
| 21 | Sweep runs once a minute; a crossing is announced only within 15 minutes; at-risk at 80% | Lifecycle | TRUE | `slaSweepInterval = time.Minute`; `AlertFreshness = 15 * time.Minute`; `elapsed*5-target*4` | none |
| 22 | `000067`: upgraded installs start with `sla_alerts_enabled` false, fresh installs true | Edge cases 12 | TRUE | `to_jsonb(NOT EXISTS (SELECT 1 FROM users WHERE NOT service_account))`; a fresh scratch database holds `true` | none |
| 23 | `ListRecordsForTicket` is "history, newest first" | Readers | IMPRECISE (minor) | the order is by clock start (`COALESCE(started_at, t.created_at) DESC`), then `superseded_at DESC NULLS FIRST`, so the current row leads a tie | "newest clock first, the current record first on a tie" |
| 24 | Policy create, update and delete write no audit entry | Events and audit | TRUE | no audit call in `handler_sla.go` or `sla/service.go` | none |

## Diagram check

- **erDiagram**: three edges, all match `pg_constraint` (CASCADE, RESTRICT, CASCADE). Pass.
- **stateDiagram** (record states): Current and Superseded with the three supersede causes. It
  matches `SupersedeSLARecord` and `InsertSLARecord`. I did not trace `planSLARematch` and
  `planSLARestart` line by line. Pass on what was checked.

## Gaps a rebuilder would have to guess

1. `CreateSLARecord` inserts only six columns; `InsertSLARecord` (the re-match) also carries the
   breach and at-risk stamps and the frozen elapsed numbers. The note says "keeps the clock and any
   met target"; a column list for what is carried would remove the guess.
2. `SetSLAFirstResponse` also writes the response breach stamp, in the same statement, when the
   response is already late. The Lifecycle bullet says a breach stamp "is written only while its
   fact is NULL"; say that the fact write itself can stamp the breach.

## Open questions in the note

All three are real: live targets, no tie-break among equal tiers, and no index on
`sla_policies.category_id` or `sla_records.policy_id`.

## Required fixes

1. `sla_policies`, Migrations: "tier 2 (category-only) and tier 4 (catch-all)" becomes "tier 3
   (category-only) and tier 4 (catch-all)".
2. `sla_records`, Readers: fix the order of `ListRecordsForTicket` as in claim 23.

## What I could not check

- `000028`'s repair of `sla_records` was read from the cited lines and comments, not executed
  against seeded data. Its down file has no statement (comments only), which I confirmed.
- I did not run the named tests. Each named test function exists.

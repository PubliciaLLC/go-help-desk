---
title: "Review: data-sla (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-sla (recheck)

Second-pass accuracy review of [[data-sla]] at the pinned commit, after the fixes for the first
review ([[data-sla-review]]). Zero-tolerance area (data model).

## Summary verdict

**PASS.** No WRONG claim. The one WRONG claim of the first review (the tier number in the
`000019` line) is fixed and true, and the two gaps (what a re-match carries, and that a fact write
can stamp the breach) are filled with text that matches the SQL. One citation is weak (claim 12).

Counts: 62 claims checked (20 column rows, 7 rules, 12 edge cases, 23 others), 0 wrong,
1 imprecise, 0 unverifiable.

Method: scratch database `hb_rev2_scratch` built from all 75 up files, dropped at the end of the
run. Both column tables compared by script with the catalogue (20 rows, no difference). 27 cited
lines of the migrations and of `backend/queries/sla.sql` opened. One constraint probed. Constants
and symbols read in `cmd/server/main.go`, `domain/sla/crossing.go`, `domain/sla/service.go`,
`slastore.go`, `ticketstore/sla_rematch.go`, `domain/ticket/sla_rematch.go`.

## First-round findings

| First-round claim | Fix asked | State now | Is the fix true? |
|---|---|---|---|
| 5: "tier 2 (category-only)" (WRONG) | tier 3 | "tier 3 (category-only) and tier 4 (catch-all) ... Tier 2 (priority only) was storable before it" | yes: `FindSLAPolicy` orders priority and category 1, priority 2, category 3, neither 4, and its comment says "tiers 3 and 4 could neither be stored nor matched" |
| 23: order of `ListRecordsForTicket` | clock start, then current first on a tie | "newest clock first, with the current record first on a tie" | yes: `ORDER BY COALESCE(r.started_at, t.created_at) DESC, r.superseded_at DESC NULLS FIRST` |
| Gap 1: columns carried by a re-match | list them | `CreateSLARecord` six columns listed; `InsertSLARecord` carries facts, breach stamps, frozen elapsed numbers and at-risk stamps | yes: `sla.sql` lines 61 to 63 insert exactly the six columns named; `InsertSLARecord` (line 372 on) names all thirteen, and its comment says a restart passes none |
| Gap 2: a fact write can stamp the breach | say so | added to the Lifecycle bullet | yes: the comment of `SetSLAFirstResponse`: "AND stamps a response breach if it is already late - all in ONE statement" |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | 20 column rows: type, null, default, migration | two tables | TRUE (20 of 20) | script diff |
| 2 | `sla_policies` has only its primary key; `sla_records` has `sla_records_current_idx` (unique, partial) and `sla_records_ticket_idx` | Indexes | TRUE | `pg_indexes` |
| 3 | Rule 1: at most one current record per ticket | Rules | TRUE | probe: a second current row fails on `sla_records_current_idx` |
| 4 | Rule 2: RESTRICT on `policy_id`; rule 3: CASCADE on `ticket_id` | Rules | TRUE | `000001` lines 203 and 204; probe: deleting the ticket removed its record |
| 5 | Rule 4: `paused_seconds_at_start >= 0` | Rules | TRUE | `000043:21` |
| 6 | `000019` up drops NOT NULL; its down deletes policies with NULL priority | sla_policies | TRUE | up line 11, down line 8 |
| 7 | `ListSLAPolicies` is ordered by severity, then name | Readers | TRUE | `sla.sql` lines 24 to 36 |
| 8 | `SupersedeSLARecord` sets only `superseded_at`, and only while it is NULL | Concepts, invariants | TRUE | `sla.sql` lines 364 to 369 |
| 9 | `StampSLABreaches` and `UpdateSLARecord` are deprecated with no production caller | Writers | TRUE | both query comments say so (`sla.sql` lines 71 to 75 and 255 to 261) |
| 10 | Sweep once a minute; a crossing is announced only if no more than 15 minutes old; at risk at 80% | Lifecycle | TRUE | `slaSweepInterval = time.Minute`; `AlertFreshness = 15 * time.Minute`; the 80% line in `crossingsOf` |
| 11 | Policy targets: more than 0, at most `math.MaxInt32`; name not empty | Application invariants | TRUE | `validatePolicy` |
| 12 | "Its `down` is comments only", cited to `000028` line 972 | sla_records, data-repair | TRUE, citation weak | line 972 is `DROP TABLE m28_sla_resolution;`, the last line of the up file. It does not show anything about the down file |
| 13 | `DeletePolicy` counts first and returns `ErrPolicyInUse` with the number of tickets; a race is mapped to the same error | sla_policies lifecycle | TRUE | `slastore.go` lines 71 to 82 |
| 14 | Events `sla.breached` and `sla.at_risk` | Events | TRUE | `notification.go:83`, `crossing.go:28` |
| 15 | The four operationIds | Interfaces | TRUE | `docs/api/openapi.yaml` lines 13751, 13777, 13847, 13915 |
| 16 | No audit call in the SLA handlers | Events | TRUE | `handler_sla.go` contains no audit call |
| 17 | The 23 tests named | Rules, Edge cases, Tests | TRUE by name | every function exists |

## Gaps

None that a rebuilder would have to guess.

## Diagram check

- **erDiagram**: three edges, all match `pg_constraint` (`sla_policies.category_id` nullable,
  CASCADE; `policy_id` RESTRICT; `ticket_id` CASCADE).
- **stateDiagram**: Current and Superseded, with the three supersede causes. It matches
  `SupersedeSLARecord` and `InsertSLARecord`. `planSLARematch` and `planSLARestart` exist with the
  signatures the note implies; they were not traced line by line.

## Required fixes

None required. Optional: for "Its `down` is comments only", cite
`backend/internal/database/migrations/000028_repair_resolved_status_invariant.down.sql:1` in place
of the up file's last line.

## What I could not check

- `000028`'s repair of `sla_records` was not executed against seeded data.
- No Go test was run.

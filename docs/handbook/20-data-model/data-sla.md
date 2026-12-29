---
title: SLA tables
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000019_sla_policy_tiers.up.sql
  - backend/internal/database/migrations/000027_sla_frozen_elapsed.up.sql
  - backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql
  - backend/internal/database/migrations/000043_sla_record_rematch.up.sql
  - backend/internal/database/migrations/000067_sla_alerts.up.sql
  - backend/queries/sla.sql
  - backend/internal/database/slastore/**
  - backend/internal/database/ticketstore/sla_rematch.go
  - backend/internal/domain/sla/**
design_sections:
  - SLA Tracking (v1)
  - SLA Policies
  - Breach and at-risk notifications
migrations: ["000001", "000019", "000027", "000028", "000043", "000067"]
openapi_tags: ["Admin: SLA"]
aliases: [SLA tables, sla_policies, sla_records]
---
# SLA tables

These two tables hold the service-level targets and each ticket's SLA timer. `sla_policies` is the
set of response and resolution targets, matched by priority and category. `sla_records` is the timer
a ticket runs under one policy. A ticket can have many records over its life, but at most one of
them is current. The feature that uses them is [[sla-tracking]]. The ticket columns the clock reads
(`tickets.pending_since`, `tickets.sla_paused_seconds`) are in [[data-tickets]].

```mermaid
erDiagram
    categories |o--o{ sla_policies : "category_id CASCADE"
    sla_policies ||--o{ sla_records : "policy_id RESTRICT"
    tickets ||--o{ sla_records : "ticket_id CASCADE"
```

Caption: the two SLA tables and their foreign keys, with the other tables they point at.
(src: backend/internal/database/migrations/000001_init.up.sql:197) (src: backend/internal/database/migrations/000001_init.up.sql:203) (src: backend/internal/database/migrations/000001_init.up.sql:204)

## Scope

In: the two tables, their columns, keys, constraints, indexes and migrations; the stores and query
files that write them; the rules the database enforces and the rules only the application enforces.
Out: the clock arithmetic and the breach decision ([[sla-tracking]]); the alert events ([[events-and-outbox]],
[[data-notifications]]); the settings that switch SLA on and off ([[settings-keys]]).

## Concepts

- **Policy**: one row of `sla_policies`. It holds a response target and a resolution target, both in
  minutes. Its `priority` and `category_id` narrow which tickets it applies to. A NULL column matches
  any value.
- **Tier**: the rank a policy gets when it matches a ticket. Tier 1 is priority and category, tier 2 is
  priority only, tier 3 is category only, tier 4 is the catch-all with neither set. The lowest tier
  number wins. (src: backend/queries/sla.sql:38)
- **Record**: one row of `sla_records`. It is the clock of one ticket under one policy.
- **Current record**: a record whose `superseded_at` is NULL. Every read that means "the ticket's SLA"
  filters on this. (src: backend/queries/sla.sql:65)
- **Supersede**: a re-match stops a current record by setting `superseded_at`. It never changes the
  record's facts. The re-match then inserts a new row. (src: backend/internal/database/ticketstore/sla_rematch.go#Store.SupersedeSLARecord)
- **Fact** and **stamp**: a fact is a timestamp the request path writes when a target is met
  (`first_response_at`, `resolved_at`). A stamp is a breach or at-risk timestamp. Each stamp is written
  once and never cleared. (src: backend/queries/sla.sql:81) (src: backend/queries/sla.sql:277)

## sla_policies

One row is one SLA policy: the response and resolution targets for a priority, a category, both, or
neither.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 |
| `name` | `text` | no | none | none in the database; the application refuses an empty name | 000001 |
| `priority` | `text` | yes | none | CHECK one of `critical`, `high`, `medium`, `low`; NULL means any priority | 000001 (NOT NULL dropped in 000019) |
| `category_id` | `uuid` | yes | none | foreign key to `categories(id)`, ON DELETE CASCADE; NULL means any category | 000001 |
| `response_target_min` | `integer` | no | none | none in the database; the application requires more than 0 and at most 2147483647 | 000001 |
| `resolution_target_min` | `integer` | no | none | none in the database; the application requires more than 0 and at most 2147483647 | 000001 |

- **Primary key**: `sla_policies_pkey` on `id`. (src: backend/internal/database/migrations/000001_init.up.sql:194)
- **Indexes**: the primary key only. There is no index on `category_id`, the foreign-key column.
- **Foreign keys**: `category_id` -> `categories(id)`, ON DELETE CASCADE (`sla_policies_category_id_fkey`). (src: backend/internal/database/migrations/000001_init.up.sql:197)
- **CHECK constraints**: `sla_policies_priority_check`, `priority = ANY (critical, high, medium, low)`. A CHECK passes on NULL, so NULL is allowed. (src: backend/internal/database/migrations/000001_init.up.sql:196)
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Migrations**: `000001` creates the table with `priority NOT NULL`. `000019` drops the NOT NULL so that tier 3 (category-only) and tier 4 (catch-all) policies can be stored. Tier 2 (priority only) was storable before it. Its `down` deletes every policy whose priority is NULL, and fails if a record still references one. (src: backend/internal/database/migrations/000019_sla_policy_tiers.up.sql:11) (src: backend/internal/database/migrations/000019_sla_policy_tiers.down.sql:8)
- **Writers**: `slastore.Store.CreatePolicy` (`CreateSLAPolicy`), `Store.UpdatePolicy` (`UpdateSLAPolicy`), `Store.DeletePolicy` (`CountSLARecordsByPolicy`, then `DeleteSLAPolicy`). The handlers are `handleCreateSLAPolicy`, `handleUpdateSLAPolicy` and `handleDeleteSLAPolicy`. (src: backend/internal/database/slastore/slastore.go#Store.CreatePolicy) (src: backend/internal/database/slastore/slastore.go#Store.DeletePolicy) (src: backend/internal/server/handler_sla.go#Server.handleCreateSLAPolicy)
- **Readers**: `ListSLAPolicies` (ordered by severity, then name), `GetSLAPolicy`, and `FindSLAPolicy`, which picks the tier. (src: backend/queries/sla.sql:24)
- **Used by**: [[sla-tracking]], [[data-catalogue-and-groups]] (the category delete refusal reads `sla_records`).

Lifecycle:

- A policy is created, updated in place or deleted. There is no history table and no version column.
- An update changes the targets that every open record of the policy is judged against. The breach sweep
  reads the policy again on each pass, and the record does not copy the targets, so a change to a policy
  moves the deadline of every open record under it. (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket)
- A delete is refused while any record references the policy, current or superseded. The store counts
  first and returns `ErrPolicyInUse` with the number of tickets. A foreign-key violation from a race is
  mapped to the same error. (src: backend/internal/database/slastore/slastore.go#isPolicyInUseViolation)
- Deleting a category cascades to its policies in the database. The category store refuses the delete
  first if any record points at one of those policies. (src: backend/queries/sla.sql:335) (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory)

Invariants enforced only by the application:

- The name is not empty. The name holds no NUL character: a NUL is refused with `ErrValidation` on create and on update, because Postgres cannot store it. The targets are more than 0 and no more than `math.MaxInt32` minutes. A larger target would truncate on the way into the `integer` column. (src: backend/internal/domain/sla/service.go#validatePolicy) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyValidation_NameAndTargets) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyValidation_AcceptsInt32Boundary) (test: backend/internal/domain/sla/nul_text_test.go#TestSLAService_PolicyNameWithANULIsErrValidation)
- The priority is one of the four values or absent. The service checks this before the CHECK runs. (src: backend/internal/domain/sla/service.go#validatePolicy) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyPriorityValidation)
- A category that does not exist is refused, and the foreign-key error is mapped to `ErrUnknownCategory`. (src: backend/internal/database/slastore/slastore.go#isUnknownCategoryViolation)
- One policy per priority and category, "any" included: the service refuses a second one (`409 policy_exists`).
  There is no unique index, so duplicates saved before 1.3.0 stay, and two saves in the same instant can both
  pass. `FindSLAPolicy` orders by tier and then by `id`, so among duplicates the lowest id applies.
  (src: backend/queries/sla.sql:38)

## sla_records

One row is one SLA timer of one ticket under one policy. A row is current until a re-match supersedes it.
A superseded row is history and is never read as the ticket's SLA.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key (`sla_records_pkey`) | 000043 |
| `ticket_id` | `uuid` | no | none | foreign key to `tickets(id)`, ON DELETE CASCADE. Was the primary key until 000043 | 000001 |
| `policy_id` | `uuid` | no | none | foreign key to `sla_policies(id)`, ON DELETE RESTRICT | 000001 |
| `first_response_at` | `timestamptz` | yes | none | set once by the request path, when staff first respond | 000001 |
| `resolved_at` | `timestamptz` | yes | none | set once by the request path, when the ticket is resolved | 000001 |
| `response_breached_at` | `timestamptz` | yes | none | set once, when the response target is passed | 000001 |
| `resolution_breached_at` | `timestamptz` | yes | none | set once, when the resolution target is passed | 000001 |
| `response_elapsed_at_met_seconds` | `bigint` | yes | none | the frozen elapsed time at the response; no CHECK | 000027 |
| `resolution_elapsed_at_met_seconds` | `bigint` | yes | none | the frozen elapsed time at the resolution; no CHECK | 000027 |
| `started_at` | `timestamptz` | yes | none | NULL means the clock starts at ticket creation | 000043 |
| `paused_seconds_at_start` | `bigint` | no | `0` | CHECK `>= 0` | 000043 |
| `superseded_at` | `timestamptz` | yes | none | set once, when a re-match replaces the record | 000043 |
| `response_at_risk_at` | `timestamptz` | yes | none | set once, when the response reaches 80% | 000067 |
| `resolution_at_risk_at` | `timestamptz` | yes | none | set once, when the resolution reaches 80% | 000067 |

- **Primary key**: `sla_records_pkey` on `id`. Before 000043 the primary key was `ticket_id`. (src: backend/internal/database/migrations/000043_sla_record_rematch.up.sql:9)
- **Indexes**: `sla_records_current_idx`, UNIQUE on `(ticket_id)` WHERE `superseded_at IS NULL`. This allows one current record per ticket and any number of superseded ones. `sla_records_ticket_idx` on `(ticket_id)`. (src: backend/internal/database/migrations/000043_sla_record_rematch.up.sql:30) (src: backend/internal/database/migrations/000043_sla_record_rematch.up.sql:31)
- **Foreign keys**: `ticket_id` -> `tickets(id)`, ON DELETE CASCADE (`sla_records_ticket_id_fkey`); `policy_id` -> `sla_policies(id)`, ON DELETE RESTRICT (`sla_records_policy_id_fkey`). The policy foreign key is not indexed. (src: backend/internal/database/migrations/000001_init.up.sql:204)
- **CHECK constraints**: `sla_records_paused_seconds_at_start_check`, `paused_seconds_at_start >= 0`. (src: backend/internal/database/migrations/000043_sla_record_rematch.up.sql:21)
- **Triggers**: None.
- **Data-repair migrations**: `000027` adds the two elapsed columns and fills them from the facts with an `UPDATE` (lines 40 and 54). `000028` rewrites facts on `sla_records`: `resolved_at`, `first_response_at`, the elapsed columns and the breach stamps, using estimates recovered from `tickets.updated_at` where no fact exists. Its `down` is comments only, so the repair cannot be reversed. (src: backend/internal/database/migrations/000027_sla_frozen_elapsed.up.sql:40) (src: backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql:419) (src: backend/internal/database/migrations/000028_repair_resolved_status_invariant.down.sql:1)
- **Migrations**: `000001` creates the table with `ticket_id` as primary key. `000027` adds the elapsed columns. `000028` repairs them. `000043` moves the key to `id`, adds `started_at`, `paused_seconds_at_start` and `superseded_at`, and creates the current-record index. `000067` adds the at-risk stamps. (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:11)
- **Writers**:
  - `slastore.Store.CreateRecord` (`CreateSLARecord`) writes the first record when a ticket gets a policy. `sla.Service.AttachPolicy` calls it. It inserts six columns: `ticket_id`, `policy_id`, `first_response_at`, `resolved_at`, `response_breached_at` and `resolution_breached_at`. `started_at` stays NULL (the clock starts at creation), `paused_seconds_at_start` takes its default 0, and the elapsed columns and at-risk stamps stay NULL. (src: backend/queries/sla.sql:61)
  - `slastore.Store.SetFirstResponse`, `SetResolved` and `SetResolvedAndFirstResponse` write the facts and their breach stamps in one statement each, addressed by record id. (src: backend/queries/sla.sql:81) (src: backend/queries/sla.sql:135) (src: backend/queries/sla.sql:151)
  - `ticketstore.Store.SupersedeSLARecord` (`SupersedeSLARecord`) and `StartSLARecord` (`InsertSLARecord`) write a re-match. `InsertSLARecord` takes its own id, `started_at` (NULL reads as creation) and `paused_seconds_at_start`. A staff re-match also carries the old record's facts (`first_response_at`, `resolved_at`), its breach stamps, its frozen elapsed numbers and its at-risk stamps onto the new row; a restart passes no facts. The re-match logic is `ticket.Service.rematchSLA`. (src: backend/internal/database/ticketstore/sla_rematch.go#Store.StartSLARecord) (src: backend/internal/domain/ticket/service.go#Service.rematchSLA)
  - `ticketstore.Store.StampSLACrossings` (`StampSLACrossings`) is the breach sweep's one write. It sets only the stamp columns it was asked for and reports which it newly set. (src: backend/internal/database/ticketstore/sla_rematch.go#Store.StampSLACrossings)
  - `slastore.Store.StampBreaches` (`StampSLABreaches`) and `slastore.Store.UpdateRecord` (`UpdateSLARecord`) are deprecated. The query file says no production code calls them. (src: backend/queries/sla.sql:71) (src: backend/queries/sla.sql:255)
- **Readers**: `GetRecord` (`GetSLARecord`), `ListRecordsByTicketIDs` (the status embedded in ticket reads), `ListRecordsForTicket` (history: newest clock first, with the current record first on a tie), `ListBreachCandidates` (the sweep's prefilter), and the two reads of a re-match in `ticketstore`: `GetCurrentSLARecordForUpdate` (the current record, locked until the transaction ends) and `GetLatestSupersededSLARecord` (the record the ticket most recently stopped having). (src: backend/queries/sla.sql:197) (src: backend/queries/sla.sql:353) (src: backend/queries/sla.sql:357)
- **Used by**: [[sla-tracking]], [[data-tickets]] (the status embedded in ticket reads), [[data-notifications]] (the breach and at-risk events the sweep raises).

Lifecycle:

```mermaid
stateDiagram-v2
    [*] --> Current: policy found, or re-match starts a record
    Current --> Current: a fact or stamp is set, once
    Current --> Superseded: priority re-match, reopen restart, or no policy matches
    Superseded --> [*]
```

Record states and the moves between them. A superseded record keeps every fact and stamp it had.
(src: backend/internal/domain/ticket/service.go#Service.rematchSLA) (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch) (src: backend/internal/domain/ticket/sla_rematch.go#planSLARestart)

- A new ticket with a matching policy gets one record with every fact and stamp NULL. A ticket with no
  matching policy gets none. (src: backend/internal/domain/sla/service.go#Service.AttachPolicy)
- A re-match on a priority change supersedes the current row and inserts a new one. The new row keeps the
  clock and any met target of the old one. A reopen restart starts both clocks again. A priority with no
  policy supersedes the row and inserts nothing. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch)
- A fact is written with `COALESCE`, so the first writer wins. A response breach stamp is written only
  while `first_response_at` is NULL, and never cleared. `SetSLAFirstResponse` writes the fact and, in the
  same statement, stamps the response breach when the fact's own elapsed reading is at or over the
  target, so the fact write can set the breach stamp. `SetSLAResolved` does the same for the resolution
  pair, and `SetSLAResolvedAndFirstResponse` writes both pairs in one statement. `StampSLACrossings`
  stamps the breach and at-risk columns the sweep asks for. (src: backend/queries/sla.sql:81) (src: backend/queries/sla.sql:135) (src: backend/queries/sla.sql:151) (src: backend/queries/sla.sql:277)
- The breach sweep runs once a minute while `sla_enabled` is on. It reads the current record, decides the
  crossings from the record's own clock, and writes them in one transaction. A crossing is announced only
  when `sla_alerts_enabled` is on and the crossing is no more than 15 minutes old. (src: backend/cmd/server/main.go#slaSweepInterval) (src: backend/cmd/server/main.go#runSLASweepTick) (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (src: backend/internal/domain/sla/crossing.go#AlertFreshness)
- An at-risk stamp is set when the elapsed time reaches 80% of a target. It is not set on a target that has
  already breached. (src: backend/internal/domain/sla/crossing.go#crossingsOf) (src: backend/queries/sla.sql:277)

Invariants enforced only by the application:

- A breach stamp, an at-risk stamp and a fact are each written once. The statements enforce this with
  `COALESCE` and `IS NULL` guards, not with constraints. (src: backend/queries/sla.sql:277)
- A superseded record is never written, except to set `superseded_at` once. Every write carries
  `superseded_at IS NULL` in its `WHERE`. (src: backend/queries/sla.sql:81) (src: backend/queries/sla.sql:364)
- An at-risk stamp and a breach stamp of the same target are never both set by one statement. (src: backend/queries/sla.sql:277)
- A met target is not judged again. Its frozen elapsed number is kept, so a later pause cannot change it. (src: backend/internal/database/migrations/000027_sla_frozen_elapsed.up.sql:1) (src: backend/internal/domain/sla/crossing.go#Crossings)

## Rules

Invariants the database enforces, numbered and cited.

1. A ticket has at most one current SLA record: no two rows for one `ticket_id` may both have `superseded_at` NULL. (src: backend/internal/database/migrations/000043_sla_record_rematch.up.sql:30) (test: backend/internal/database/sla_record_rematch_test.go#TestSLARecordSuperseded_SecondCurrentRecordIsRefused)
2. A policy row cannot be deleted while any SLA record, current or superseded, references it. (src: backend/internal/database/migrations/000001_init.up.sql:204) (test: backend/internal/database/database_test.go#TestSLAStore_DeletePolicy_RefusesPolicyWithRecords)
3. Deleting a ticket deletes its SLA records. (src: backend/internal/database/migrations/000001_init.up.sql:203)
4. A record's `paused_seconds_at_start` is never negative. (src: backend/internal/database/migrations/000043_sla_record_rematch.up.sql:21)
5. A policy's `priority` is one of `critical`, `high`, `medium`, `low`, or NULL for any priority. (src: backend/internal/database/migrations/000001_init.up.sql:196) (src: backend/internal/database/migrations/000019_sla_policy_tiers.up.sql:11)
6. A policy's `category_id` is an existing category, or NULL for any category. Deleting a category deletes its policies. (src: backend/internal/database/migrations/000001_init.up.sql:197)
7. The database does not enforce positive targets, a non-empty name, a name with no NUL character, one stamp per target, or the rule that a superseded record is unchanged. The application enforces them; see the application-only lists under `sla_policies` and `sla_records`. (src: backend/internal/domain/sla/service.go#validatePolicy) (src: backend/queries/sla.sql:277)

## Edge cases

1. A superseded record still blocks the delete of its policy. (test: backend/internal/database/sla_record_rematch_test.go#TestSLARecordSuperseded_StillCountsTowardPolicyInUse)
2. A superseded record is invisible to every query that asks for the current record. (test: backend/internal/database/sla_record_rematch_test.go#TestSLARecordSuperseded_IsInvisibleToEveryCurrentQuery)
3. A stamp written to a record that a re-match has superseded writes nothing. (test: backend/internal/database/sla_stamp_crossings_test.go#TestStampSLACrossings_ASupersededRecordIsNotWritten)
4. A stamp that is already set is not set again, and the statement reports it as not newly set. (test: backend/internal/database/sla_stamp_crossings_test.go#TestStampSLACrossings_AColumnAlreadySetIsNotSetAgain)
5. A met target is never stamped as a breach. (test: backend/internal/database/sla_stamp_crossings_test.go#TestStampSLACrossings_AMetTargetIsNotStamped)
6. An at-risk stamp travels with the record through a re-match, so a crossing that was already announced is not announced again. (test: backend/internal/database/sla_rematch_at_risk_test.go#TestRematch_CarriesTheAtRiskStampsAgainstRealRows) (test: backend/internal/database/sla_rematch_at_risk_test.go#TestRematch_ACarriedAtRiskStampIsNotStampedAgain)
7. The policy lookup picks the most specific tier that matches: priority and category, then priority, then category, then the catch-all. (test: backend/internal/database/database_test.go#TestSLAStore_FindPolicyTiers)
8. With `sla_alerts_enabled` off the sweep stamps the crossing and sends nothing. (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_WithTheSettingOffItStampsAndSendsNothing)
9. A backlog of already-overdue tickets is stamped without announcing each one. (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_ABacklogOfOverdueTicketsLeavesNoOutboxRow)
10. Two sweeps that read the same crossing announce it once. (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_ConcurrentSweepsGiveOneEvent)
11. Rolling back `000043` and applying it again works. The rollback deletes every superseded record. (test: backend/internal/database/sla_record_rematch_test.go#TestMigration000043_DownThenUpRoundTrips)
12. The `000067` upgrade starts with the alert setting off and a fresh install starts it on. (test: backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_UpgradedInstallStartsOff) (test: backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_FreshInstallDefaults)

## Flows

Not applicable: the record lifecycle diagram sits under [[data-sla#sla_records]].

## Interfaces

### REST

The policy routes are `listSLAPolicies`, `createSLAPolicy`, `updateSLAPolicy` and `deleteSLAPolicy` under the tag `Admin: SLA`. (src: docs/api/openapi.yaml#listSLAPolicies) (src: docs/api/openapi.yaml#createSLAPolicy) (src: docs/api/openapi.yaml#updateSLAPolicy) (src: docs/api/openapi.yaml#deleteSLAPolicy)

### MCP tools

Not applicable: no MCP tool writes these tables.

### UI

Not applicable: the admin SLA page is in [[sla-tracking]].

## Configuration

`sla_enabled` gates the sweep. `sla_alerts_enabled` decides whether the sweep announces. Both are rows of `settings` ([[settings-keys]]). The sweep interval is a constant, `slaSweepInterval`. (src: backend/cmd/server/main.go#slaSweepInterval)

## Events and audit

- The sweep raises one `sla.breached` or `sla.at_risk` event per ticket per pass. It is written to the outbox in the sweep's transaction. (src: backend/internal/domain/sla/sweep.go#slaEvent) See [[data-notifications]].
- Policy create, update and delete write no audit entry at this commit. The SLA handlers and the SLA service make no audit call, and the policy routes add no audit middleware. The audit log is described in [[data-audit]]. (src: backend/internal/server/handler_sla.go#Server.handleCreateSLAPolicy) (src: backend/internal/server/routes.go#Server.adminRouter)

## Security notes

Not applicable: these tables hold no credential and no personal data beyond a ticket id.

## Tests that pin it

- `backend/internal/database/database_test.go#TestSLAStore_Policies` and `#TestSLAStore_Records`: store round trips.
- `backend/internal/database/database_test.go#TestSLAStore_ListBreachCandidates`: the sweep prefilter.
- `backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_OneEventAndOneRowPerChannelPerTicketPerPass`: one event per pass.

## Rebuild checklist

- [x] Every table in the group is an H2
- [x] Every column: type, null, default, constraint and introducing migration
- [x] Every index, foreign key (with ON DELETE), CHECK and trigger listed
- [x] Data-repair migrations explained (`000027`, `000028`)
- [x] Query file and store package named (`backend/queries/sla.sql`, `backend/internal/database/slastore`, `backend/internal/database/ticketstore/sla_rematch.go`)
- [x] Chapters that use each table linked
- [x] Diagram matches the foreign keys
- [ ] C2 and C3: the routes and MCP twins are in [[sla-tracking]]
- [x] C11: every rule and check is stated in this note

## Open questions

Three points are open for the owner. None is a DESIGN-versus-code disagreement, so none is a callout here. The facts:

- A policy edit moves the deadline of every open record (Lifecycle). A record does not copy its targets at creation.
- Two policies of one tier can both match a ticket, and the match has no tie-break (Invariants enforced only by the application).
- `sla_policies.category_id` and `sla_records.policy_id` have no index. The indexes on `sla_records` are the primary key, `sla_records_current_idx` and `sla_records_ticket_idx`.

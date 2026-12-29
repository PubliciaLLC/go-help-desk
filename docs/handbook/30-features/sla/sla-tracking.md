---
title: SLA tracking
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/sla/**
  - backend/internal/database/slastore/**
  - backend/internal/database/ticketstore/sla_rematch.go
  - backend/internal/server/handler_sla.go
  - backend/internal/server/ticket_view.go
  - backend/cmd/server/sla_wiring.go
  - backend/cmd/server/main.go
  - backend/internal/domain/ticket/sla_rematch.go
  - backend/queries/sla.sql
design_sections:
  - SLA Tracking (v1)
  - SLA Policies
  - Policy Matching
  - Re-matching when priority changes
  - Re-matching when the category changes
  - Timer Mechanics (pause / resume)
  - Breach Evaluation
  - Breach and at-risk notifications
  - SLA Indicators
migrations: ["000001", "000019", "000025", "000027", "000043", "000047", "000067"]
openapi_tags: ["Admin: SLA"]
aliases: [SLA, service levels]
---
# SLA tracking

SLA tracking gives each ticket two timed targets, a first response and a resolution, chosen by a policy. A background sweep stamps a breach the first time a target runs out, and raises an alert for staff and webhooks when a target is breached or reaches 80% of its time. Staff see a live colour on each ticket. Requesters never see any of it.

**Spec:** `DESIGN.md`, section "SLA Tracking (v1)" and its subsections. This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The alert delivery is described in [[notifications-and-email]] and the webhook shape in [[webhook-payloads]].

## Scope

In: the on and off switch, policies and matching, the per-ticket record and its clock, pause on Pending, first response and resolution recording, priority and category re-matching, the reopen restart, the breach sweep, the at-risk and breach alerts (their decision and their one-event rule), the indicator, and the policy admin routes.

Out: staff and requester e-mail for the alerts ([[notifications-and-email]], [[email-templates]]), the webhook formats ([[webhooks]]), the ticket status machine that decides when Pending is entered ([[ticket-lifecycle]]), the ticket queue's SLA filter and sort ([[ticket-list-views-and-filters]]), the dashboard's SLA counts ([[dashboard]]) and the report figures ([[kpi-reports]]), and the table layout ([[data-sla]]). Escalation tiers and a group lead are not built (spec, "Breach and at-risk notifications").

## Concepts

- **Policy**: a named pair of targets in minutes (response, resolution), optionally narrowed to a priority and a category.
- **Tier**: how specific a policy is. Priority and category beats priority alone, which beats category alone, which beats the catch-all.
- **Record**: one row per ticket and SLA clock (`sla_records`). At most one is current. A superseded record is history and is never evaluated again.
- **Facts**: what a record says happened: `first_response_at`, `resolved_at`, the frozen elapsed numbers taken when each was met, and the four stamps (`response_breached_at`, `resolution_breached_at`, `response_at_risk_at`, `resolution_at_risk_at`).
- **Clock**: a record's start (`started_at`, or the ticket's creation when empty) and its pause base (`paused_seconds_at_start`).
- **Pause**: time the ticket spends in the status named `Pending`. It is subtracted from elapsed time.
- **Elapsed**: time since the clock started, minus the pause total counted from the base, minus any open Pending interval.
- **Breach**: elapsed time reaches the target. Stamped once, in `response_breached_at` or `resolution_breached_at`.
- **At risk**: elapsed time reaches 80% of the target, and the target is not yet breached. Stamped once, in `response_at_risk_at` or `resolution_at_risk_at`.
- **Fresh crossing**: a breach or at-risk crossing that the sweep stamps within 15 minutes of the threshold. Only fresh crossings are announced.
- **Re-match**: a staff change of priority or category that supersedes the record and starts a new one under the policy that now matches. It keeps the clock and the facts.
- **Restart**: what a reopen does. It supersedes the record and starts a new one at the reopen, with no facts.

## Data

| Table | Role here | Data note |
|---|---|---|
| `sla_policies` | Name, optional priority and category, two target minutes. A policy is not audited. | [[data-sla]] |
| `sla_records` | One row per clock. See the column list below. | [[data-sla]] |
| `tickets` | `pending_since` and `sla_paused_seconds` (pause state, migration `000025`); `last_reopened_at` and `paused_seconds_at_last_reopen` (restart point, migration `000047`) | [[data-tickets]] |
| `settings` | `sla_enabled`, `sla_alerts_enabled`, `staff_email_sla_override` | [[settings-keys]] |
| `users` | `email_notify_sla`, the per-person alert switch (`BOOLEAN NOT NULL DEFAULT TRUE`, migration `000067`) | [[data-identity-and-sessions]] |

`sla_policies` columns (migrations `000001`, `000019`):

| Column | Type | Rule |
|---|---|---|
| `id` | `UUID` primary key | default `gen_random_uuid()` |
| `name` | `TEXT NOT NULL` | |
| `priority` | `TEXT`, null allowed | `CHECK (priority IN ('critical','high','medium','low'))`; null is "any priority" (migration `000019` dropped `NOT NULL`) |
| `category_id` | `UUID`, null allowed | references `categories` `ON DELETE CASCADE`; null is "all categories" |
| `response_target_min` | `INTEGER NOT NULL` | no database check; the application refuses zero, negative and above 2147483647 (Rule 6) |
| `resolution_target_min` | `INTEGER NOT NULL` | same |

`sla_records` columns (migrations `000001`, `000027`, `000043`, `000067`):

| Column | Type | Rule |
|---|---|---|
| `id` | `UUID` primary key | default `gen_random_uuid()` (since `000043`; before it `ticket_id` was the key) |
| `ticket_id` | `UUID NOT NULL` | references `tickets` `ON DELETE CASCADE`; a partial unique index `sla_records_current_idx` on `(ticket_id) WHERE superseded_at IS NULL` allows one current record per ticket; `sla_records_ticket_idx` indexes `ticket_id` |
| `policy_id` | `UUID NOT NULL` | references `sla_policies` `ON DELETE RESTRICT` |
| `first_response_at`, `resolved_at` | `TIMESTAMPTZ` | the instant each target was met |
| `response_breached_at`, `resolution_breached_at` | `TIMESTAMPTZ` | the breach stamps |
| `response_at_risk_at`, `resolution_at_risk_at` | `TIMESTAMPTZ` | the at-risk stamps (`000067`) |
| `response_elapsed_at_met_seconds`, `resolution_elapsed_at_met_seconds` | `BIGINT` | elapsed seconds of the record's clock, frozen when the target was met (`000027`); null for a record met before that migration whose instant could not be recovered |
| `started_at` | `TIMESTAMPTZ` | where the clock starts; null is the ticket's creation (`000043`) |
| `paused_seconds_at_start` | `BIGINT NOT NULL DEFAULT 0`, `CHECK (>= 0)` | the ticket's pause total at `started_at` (`000043`) |
| `superseded_at` | `TIMESTAMPTZ` | set once, when a re-match or restart replaces the record (`000043`) |

`tickets.pending_since` is the start of the open Pending interval, null when the ticket is not Pending. `tickets.sla_paused_seconds` is `BIGINT NOT NULL DEFAULT 0 CHECK (>= 0)` and is the sum of the closed intervals. `tickets.last_reopened_at` and `tickets.paused_seconds_at_last_reopen` (`BIGINT NOT NULL DEFAULT 0 CHECK (>= 0)`) are written by every reopen and are not on the wire (src: backend/internal/domain/ticket/ticket.go#Ticket.LastReopenedAt) (src: backend/internal/domain/ticket/ticket.go#Ticket.PausedSecondsAtLastReopen).

JSON shapes (pinned by tests):

- A policy is `{"id", "name", "priority", "category_id", "response_target_min", "resolution_target_min"}`. `priority` and `category_id` are omitted, not null, when the policy does not narrow by them. (src: backend/internal/domain/sla/sla.go#Policy) (test: backend/internal/domain/sla/sla_test.go#TestPolicy_JSONContract) (test: backend/internal/domain/sla/sla_test.go#TestPolicy_JSONOmitsAnyPriorityAndCategory) (test: backend/internal/server/sla_wire_test.go#TestSLAPolicyAPI_UsesSnakeCaseOnTheWire)
- The `sla` key on a ticket is `{"policy_id", "policy_name", "response": T, "resolution": T}` plus `"earlier"` on the one-ticket read when a restart applies. `T` is `{"color", "target_min", "elapsed_min", "remaining_min", "met_at"}`; `met_at` is present and `null` while the target is outstanding. `elapsed_min` is the elapsed time truncated to whole minutes and `remaining_min` is `target_min` minus elapsed, truncated toward zero, so it is negative when over. (src: backend/internal/domain/sla/status.go#Status) (src: backend/internal/domain/sla/status.go#TargetStatus) (test: backend/internal/server/sla_wire_test.go#TestSLAStatus_JSONContract)
- `earlier` is `{"policy_id", "policy_name", "started_at", "superseded_at", "outcome"}` with `outcome` one of `met` or `breached`. (src: backend/internal/domain/sla/earlier.go#EarlierView)
- No route returns a record. The record's at-risk stamps and `paused_seconds_at_start` are tagged `json:"-"` in any case, so no endpoint can gain keys the spec does not list. (src: backend/internal/domain/sla/sla.go#Record)

## Rules

Switches

1. SLA tracking runs only while the `sla_enabled` setting is true. Migration `000001` seeds it `false`. It is read on each use, so a change needs no restart. The reader has no default: an absent row, or a stored value that is not a boolean, is a read error (`getting setting "sla_enabled"` or `parsing setting "sla_enabled" as bool`), and each caller picks the safe side of it: attaching a policy to a new ticket logs the failure and attaches nothing; the re-match reads it as off and logs it; the sweep skips the tick and logs it; the indicator is left out and the failure is logged. Only a signed-in session may write the setting, with no fresh proof; an API key is refused `403` (the `session` row of `settingPolicy`). (src: backend/internal/domain/admin/service.go#Service.SLAEnabled) (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/server/ticket_view.go#Server.ticketViews) (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar) (test: backend/cmd/server/sla_wiring_test.go#TestGatedSLA_ReadsTheSettingLiveNotOnceAtConstruction) (test: backend/internal/server/handler_sla_settings_test.go#TestSLASettings_ASessionMayChangeThemAndAKeyMayNot) (spec: DESIGN.md, section "SLA Tracking (v1)")
2. `SLA_ENABLED=true` sets the setting to true at every start. It never sets it to false. A failure to write it stops the start with `pre-enabling SLA tracking`. (src: backend/cmd/server/main.go#run) (src: backend/internal/config/config.go#Config.SLAEnabled) (spec: DESIGN.md, section "SLA Tracking (v1)")
   > [!question] No test pins this.
3. A new ticket gets a record only while SLA tracking is on. The plain create and both follow-up creations go through one function, which calls `AttachPolicy` after the creation transaction commits and discards the result, so an SLA failure never fails the ticket. It does not end with the request: a client that disconnects does not stop it, and it is given 10 seconds. `AttachPolicy` matches a policy (Rule 7), and when one matches it writes a record with only the ticket and the policy: no `started_at` (the clock runs from creation), base 0, no facts. A read failure on the setting is logged and treated as off for that ticket. Nothing attaches records to tickets that existed while tracking was off: switching it on gives them none until a staff priority or category change attaches one (Rule 28) or a reopen starts one (Rule 32). (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/sla/service.go#Service.AttachPolicy) (src: backend/cmd/server/sla_wiring.go#gatedSLA.AttachPolicy) (test: backend/cmd/server/sla_wiring_test.go#TestGatedSLA_AttachPolicyNoOpsWhenDisabled) (test: backend/cmd/server/sla_wiring_test.go#TestGatedSLA_AttachPolicyLogsReadFailureAndFailsSafe) (test: backend/internal/domain/sla/service_test.go#TestSLAService_AttachPolicy_WithPolicy)
4. Recording a first response or a resolution onto an existing record is not gated on the setting: a late breach is stamped at record time even while tracking is off. (src: backend/cmd/server/sla_wiring.go#gatedSLA.RecordFirstResponse) (test: backend/cmd/server/sla_wiring_test.go#TestGatedSLA_RecordMethodsAlwaysDelegateRegardlessOfToggle) (test: backend/cmd/server/sla_wiring_test.go#TestSLAToggleOff_StillStampsALateBreachAtRecordTime)
5. A re-match (priority change, category change, reopen) reads the same live setting through `ticket.Service.SetSLAEnabled`. An unset reader, or a failed read (logged), counts as off. Off, the plan answers `sla_off` and writes nothing: no record is superseded and none is started, though the current record is still read under lock. (src: backend/cmd/server/sla_wiring.go#slaToggle) (src: backend/internal/domain/ticket/service.go#Service.rematchSLA) (test: backend/cmd/server/sla_toggle_test.go#TestSLAToggle_ReadsTheLiveSettingAndCountsAnErrorAsOff) (test: backend/internal/domain/ticket/sla_rematch_internal_test.go#TestPlanSLARematch)

Policies

6. A policy needs a non-empty name with no NUL character, each target must be more than zero minutes and at most 2147483647 (the largest 32-bit integer, because the column is `INTEGER`), and the priority, if given, must be one of `critical`, `high`, `medium`, `low`. The checks run in this order on create and, on the merged result, on update: the name is present, the name has no NUL, the priority is valid, the response target is more than zero, the resolution target is more than zero, the response target is not too large, the resolution target is not too large (the order of the messages listed below). A request with two faults gets the message of the first check it fails. Each failure is `sla.ErrValidation`, answered `400 bad_request` with the message `<text>: validation failed`, where the text is one of `policy name is required`, `policy name must not contain a NUL character`, `invalid priority "<value>"`, `response target must be greater than zero`, `resolution target must be greater than zero`, `response target is too large` and `resolution target is too large`. The name is checked as sent and is not trimmed, so a name of spaces passes. A `category_id` that names no category is `sla.ErrUnknownCategory` (`SLA policy category does not exist`), also `400 bad_request`. (src: backend/internal/domain/sla/service.go#validatePolicy) (src: backend/internal/database/slastore/slastore.go#isUnknownCategoryViolation) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyValidation_NameAndTargets) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyPriorityValidation) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyValidation_AcceptsInt32Boundary) (test: backend/internal/domain/sla/nul_text_test.go#TestSLAService_PolicyNameWithANULIsErrValidation) (test: backend/internal/server/handler_sla_test.go#TestCreateSLAPolicy_UnknownCategory_ReturnsBadRequest) No test pins the order of the checks: each case in the validation tests has one fault.
7. A policy is matched by the four tiers, most specific first: priority and category; priority only; category only; then the catch-all. A null column matches any value. If nothing matches, the ticket has no SLA. The one query `FindSLAPolicy` admits every candidate whose null-or-equal test passes, orders by the tier number and takes `LIMIT 1`; a new ticket (`Store.FindPolicy`) and a re-match (`Store.MatchSLAPolicy`) both run it. Neither the table nor the query refuses two policies of one tier and one match, and the query orders by tier alone, so which of two equal candidates it returns is not specified. (src: backend/queries/sla.sql:38) (src: backend/internal/database/slastore/slastore.go#Store.FindPolicy) (src: backend/internal/database/ticketstore/sla_rematch.go#Store.MatchSLAPolicy) (test: backend/internal/database/database_test.go#TestSLAStore_FindPolicyTiers) (test: backend/internal/database/ticketstore/sla_rematch_test.go#TestMatchSLAPolicy) (spec: DESIGN.md, section "Policy Matching") No test pins which of two equal-tier policies is returned.
8. A policy that any record references cannot be deleted. The refusal is `409 policy_in_use` with the message `SLA policy is in use and cannot be deleted: it is attached to <n> ticket(s), whose SLA history is measured against it`. The store counts first (`CountSLARecordsByPolicy`), and the foreign key backs the count up: a violation of `sla_records_policy_id_fkey` at delete time becomes the same sentinel with `a ticket was attached to it while it was being deleted`. A superseded record counts, because it still references its policy. (src: backend/internal/database/slastore/slastore.go#Store.DeletePolicy) (src: backend/queries/sla.sql:17) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_sla_test.go#TestDeleteSLAPolicy_InUse_Returns409) (test: backend/internal/database/slastore/policy_in_use_test.go#TestDeletePolicy_RecordReferencingIt_TriggersRealForeignKeyViolation) (test: backend/internal/database/sla_record_rematch_test.go#TestSLARecordSuperseded_StillCountsTowardPolicyInUse)
   > [!question] DESIGN.md, section "SLA Policies", says: "The API refuses with 409, naming how many tickets depend on it." The code counts rows of `sla_records`, not tickets: `SELECT COUNT(*) FROM sla_records WHERE policy_id = $1;` (`CountSLARecordsByPolicy`) and puts the count in the words `it is attached to %d ticket(s), whose SLA history is measured against it`. A ticket with two records under the policy, after a reopen restart, is counted twice. This note records what the code does and decides nothing.
9. A policy that no record references can be deleted (`204`). An unknown id on delete is `sla.ErrNotFound`, answered `404 not_found` with the message `SLA policy <id>: not found`. An unknown id on update answers `404 not_found` with the message `policy not found`. A malformed id is `400 bad_request` with the message `invalid id`. (src: backend/internal/server/handler_sla.go#Server.handleDeleteSLAPolicy) (src: backend/internal/server/handler_sla.go#Server.handleUpdateSLAPolicy) (test: backend/internal/server/handler_sla_test.go#TestDeleteSLAPolicy_Unused_Returns204) (test: backend/internal/server/handler_admin_delete404_test.go#TestAdminDelete_UnknownIDIs404) No test pins the update's `404` text `policy not found` or the `400` text `invalid id`.
10. `sla_policies.category_id` references `categories` with `ON DELETE CASCADE`, so deleting a category would delete its policies. The category delete refuses first, with `409 category_in_use`, when any ticket uses the category or any SLA record references a policy scoped to it (the count is `CountSLARecordsByCategory`), because the cascade would otherwise run into the `RESTRICT` on records. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory) (src: backend/queries/sla.sql:335) (test: backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_DeleteCategory_BlockedBySLARecord) The test pins the `409 category_in_use` for a record left behind by a ticket that has moved to another category.
11. Editing a policy writes no audit entry, and neither does creating or deleting one. The handler merges the request into the stored policy, writes the row and returns the merged policy. The edit does not touch any record or ticket: nothing re-matches, so a ticket stays under the policy id it holds even when the edit changes the policy's priority or category. A record holds only the policy id, so the next read of the indicator and the next sweep use the edited targets. A breach stamp already written is not cleared. (src: backend/internal/server/handler_sla.go#Server.handleUpdateSLAPolicy) (src: backend/internal/domain/sla/service.go#Service.StatusesFor) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepBreaches_AStampSurvivesAPolicyEdit) (spec: DESIGN.md, section "SLA Policies") No test pins that editing, creating or deleting a policy writes no audit entry, or that an edit re-matches nothing.
12. The list answers a bare array in severity order, `critical`, `high`, `medium`, `low`, with the policies that have no priority last, then by name. An empty list is `[]`. (src: backend/queries/sla.sql:24) (src: backend/internal/server/handler_sla.go#Server.handleListSLAPolicies) (test: backend/internal/server/handler_admin_responses_test.go#TestSLAPolicyList_OrdersBySeverityNotAlphabet) No test pins the empty list answering `[]`.

Clock and pause

13. A record's clock starts at its `started_at`, or at the ticket's creation when `started_at` is empty. Elapsed time is the time since the start, minus the ticket's pause total counted from the record's base (`sla_paused_seconds - paused_seconds_at_start`), minus any open Pending interval. The open interval is taken from `pending_since` and clipped to the instant being read, so a reading taken as of an instant before the ticket went Pending does not subtract time that had not been paused yet. The formula exists three times and the copies change together: in Go (`ElapsedFrom`), in the sweep's candidate query, and in the ticket list's SLA filter and sort. (src: backend/internal/domain/sla/sla.go#Record.Elapsed) (src: backend/internal/domain/sla/sla.go#ElapsedFrom) (test: backend/internal/domain/sla/sla_test.go#TestRecord_Elapsed) (test: backend/internal/domain/sla/sla_test.go#TestElapsedFrom) (test: backend/internal/domain/sla/sla_test.go#TestElapsed)
14. The status named `Pending` (the seeded custom status, matched by name) is the pause status. Entering it from another status opens an interval (`pending_since` is set). Leaving it, to any status, closes the interval and adds its length, in whole seconds, to `sla_paused_seconds`; a negative length (clock skew between two replicas) adds nothing, so the column's `CHECK (>= 0)` is never violated. Moving Pending to Pending changes nothing. The decision reads the row, not the old status, so a status renamed away from `Pending` still closes the interval it opened, and renaming the status stops pauses from then on. (src: backend/internal/domain/ticket/service.go#applyStatusTimestamps) (src: backend/internal/domain/ticket/ticket.go#StatusNamePending) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestStatusTransitions_MaintainSLAPause) (test: backend/internal/database/database_test.go#TestTicketStore_PersistsSLAPause)
15. Every door that changes a status calls that function inside its transaction on the locked row: `updateStatusInTx` (REST `PATCH`, MCP `update_ticket_status`), the reopening reply in `addReply`, `resolveInTx`, `close` and `Reopen`. A status change into an inactive status is refused with `ErrStatusInactive` unless the ticket already holds that status, so a deactivated `Pending` stops tickets entering it. A reopen never enters an inactive target, nor Resolved or Closed: `reopenTargetStatusID` skips it and the reopen goes to `New`. (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (src: backend/internal/server/handler_tickets.go#Server.reopenTargetStatusID) (test: backend/internal/server/handler_admin_responses_test.go#TestInactiveStatus_RefusesMovesInForEveryRoleAndLetsTicketsOut) (test: backend/internal/server/handler_reopen_target_inactive_test.go#TestReopenTarget_InactiveFallsBackToNew_OnEveryPath)
16. A record a reopen starts records the pause total at the reopen as its base: every closed interval plus the part of an open one already elapsed, in whole seconds. A record a staff change attaches keeps base 0 when the ticket never had a record and was never reopened. Otherwise a staff-attached record takes the start and base of the newest superseded record, or of the last reopen when that is later. Time paused before the base does not count. (src: backend/internal/domain/ticket/sla_rematch.go#pausedSecondsAt) (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch) (src: backend/internal/domain/ticket/service.go#Service.rematchSLA) (test: backend/internal/domain/ticket/sla_rematch_internal_test.go#TestPausedSecondsAt)

Recording the first response and the resolution

17. The first response is a staff public reply. The call is made after the reply commits, with the reply's own creation time, when the replier is not on the requester side of the ticket and the reply is not internal. The requester side is the reporter signed in as a user, a guest, and any copy recipient whatever its role (a staff member in the copy persona included). A staff member who filed the ticket, a staff member on someone else's ticket and an administrator are staff, so their public replies count. An internal note does not count, and neither does a reply an Idempotency-Key replays: a replay writes and records nothing ([[ticket-lifecycle]] rule 44). (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/actor.go#Actor.RequesterSide) (test: backend/internal/domain/ticket/requester_side_test.go#TestRequesterSide_ReplySitesFollowTheActor) (test: backend/internal/domain/ticket/requester_side_test.go#TestReply_StaffCCDoesNotStopSLAOrClearAwaiting) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAddReply_InternalNoteDoesNotSatisfyResponseTarget) (spec: DESIGN.md, section "SLA Policies")
    See [[copy-recipients]] for who a copy is.
18. Moving a ticket into Resolved or Closed records the resolution, after the commit, through every door that does it: a status change (REST `PATCH` and the MCP status tool), `Resolve`, `ResolveAsDuplicate` and `close` (the shared close step behind the close route and the auto-close scheduler). It does not end with the request: a client that disconnects does not stop it, and it is given 10 seconds. The instant is the ticket's own `resolved_at` when it has one, and only otherwise the moment of the call, so closing an already-Resolved ticket, or repairing a dropped write, records the original resolution instant and not the later one. The write is a no-op when a resolution is already recorded. A person's move out of an open status into Resolved or Closed that the resolve gate refuses (a custom field required to resolve is empty, [[ticket-lifecycle]] rule 42) is refused before its transaction, so nothing is recorded; the close route goes through `CloseAs` and is held to the gate ([[ticket-lifecycle]] rule 6), while `Close` itself, the auto-close and `ResolveAsDuplicate` are not. (src: backend/internal/domain/ticket/service.go#Service.recordResolvedAfterStatus) (src: backend/internal/domain/ticket/service.go#resolutionInstant) (src: backend/internal/domain/sla/service.go#Service.RecordResolved) (test: backend/internal/domain/sla/service_test.go#TestRecordResolved) (test: backend/internal/domain/sla/service_test.go#TestRecordResolved_ClosedWithoutResolvingFreezesStatusInsteadOfGrowingLive)
19. Resolving or closing a ticket with no earlier staff reply records the first response at the resolution instant too, in the same statement as the resolution (`SetResolvedAndFirstResponse`), so no failure between two writes can leave a resolution with a response that is never recorded. A ticket with an earlier reply keeps that reply, and the breach decision already made for it, untouched. (src: backend/internal/domain/sla/service.go#Service.RecordResolved) (src: backend/queries/sla.sql:151) (test: backend/internal/domain/sla/service_test.go#TestRecordResolved_NoPriorReplyDoesNotShowFalseResponseBreach) (test: backend/internal/domain/sla/service_test.go#TestRecordResolved_FoldsIntoOneStoreCall) (test: backend/internal/database/slastore/slastore_test.go#TestSetResolvedAndFirstResponse_LeavesAnEarlierGenuineResponseUntouched) (spec: DESIGN.md, section "SLA Policies")
20. The first-response and resolution writes are addressed to the record they were computed from. If that record was superseded, the write changes nothing and reports `ErrRecordSuperseded`, and the recording code reads the current record again, recomputes and retries, up to three attempts in all (`recordAttempts`). After the third it returns an error that the boundary logs. A record that already holds the fact makes the call a no-op before any policy is read. A ticket with no record is not an error. (src: backend/internal/domain/sla/service.go#Service.recordOnCurrentRecord) (src: backend/internal/domain/sla/service.go#recordAttempts) (src: backend/internal/database/slastore/slastore.go#recordWrite) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_GivesUpAfterThreeAttempts) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_RetriesOnTheRecordThatReplacedIt) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_ARecordRemovedMeanwhileIsNotAnError)
21. A first response or resolution from before the record's clock started is dropped, not written, and the call returns no error: it is a response or resolution from before a reopen restarted the clocks. An instant equal to `started_at` counts. (src: backend/internal/domain/sla/service.go#Service.recordOnCurrentRecord) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_AReadingFromBeforeTheRecordStartedIsNeverWritten) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_ARestartDropsAReadingFromBeforeIt) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_AReadingAtTheRecordStartCounts)
22. The write freezes the record's elapsed time as of the met instant, in whole seconds, into `response_elapsed_at_met_seconds` or `resolution_elapsed_at_met_seconds`, so a later Pending cycle cannot change a final reading. The same statement stamps the breach when that frozen number is at or past the target, and every column is written only while it is still NULL (first writer wins). A target met at exactly its length is therefore stamped breached. (src: backend/queries/sla.sql:81) (src: backend/internal/domain/sla/service.go#Service.recordOnCurrentRecord) (test: backend/internal/database/slastore/slastore_test.go#TestSetFirstResponse_StampsBreachAtomicallyWithTheFact) (test: backend/internal/database/slastore/slastore_test.go#TestSetFirstResponse_OnTimeDoesNotStampABreach) (test: backend/internal/database/slastore/slastore_test.go#TestRecordTimeStatements_ElapsedExactlyAtTargetStampsABreach) (test: backend/internal/domain/sla/status_test.go#TestTargetStatus_UsesFrozenElapsedSeconds_IgnoringTicketChanges)
23. A record write never sends an alert and never touches the at-risk columns. Only the sweep raises alerts. A late reply that stamps first leaves the outbox empty, and a reply that lands after the sweep announced adds no second row. (src: backend/internal/domain/sla/service.go#Service.RecordFirstResponse) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_ALateReplyThatStampsFirstAnnouncesNothing) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_ASweepThatStampsFirstStillAnnouncesAndTheReplyKeepsTheStamp) (spec: DESIGN.md, section "Breach and at-risk notifications")
24. A recording failure is logged at the boundary (`recording SLA first response failed; the ticket may report a false breach`, and the same for the resolution) and does not fail the reply or the resolution. (src: backend/cmd/server/sla_wiring.go#loggingSLA.RecordFirstResponse) (test: backend/cmd/server/sla_wiring_test.go#TestLoggingSLA_LogsDiscardedErrorsAtTheBoundary) (test: backend/internal/domain/ticket/service_reply_test.go#TestAddReply_SLAFailureDoesNotLoseTheReply)

Re-matching on a priority or category change (staff changes)

25. A priority change or a category change matches the policy again, by the same four tiers, in the change's own transaction, under the ticket's row lock. What it does is decided in this order. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch) (src: backend/internal/domain/ticket/sla_rematch.go#SLAOutcome) (src: backend/internal/domain/ticket/service.go#Service.changePriorityInTx) (test: backend/internal/domain/ticket/sla_rematch_internal_test.go#TestPlanSLARematch) (spec: DESIGN.md, section "Re-matching when priority changes")

    | The ticket and its current record | Outcome | The new record |
    |---|---|---|
    | tracking is off | `sla_off` | none |
    | no record and no policy matches | `none` | none |
    | no record and a policy matches | `attached` | clock resumes (Rules 27 and 28), no facts |
    | the matched policy is the record's own | `unchanged` | none, nothing written |
    | another policy matches | `rematched` | replaces the old record under the new policy, keeping its start, its pause base and all its facts |
    | a record and no policy matches | `removed` | none; the record is superseded |

    A reopen uses its own plan (`planSLARestart`) with outcomes `sla_off`, `none`, `attached`, `removed` and `restarted` (Rule 32). A priority change to the priority the ticket already has writes nothing and returns, before any re-match.
26. A staff change never restarts a clock. A new record keeps the old record's start, pause base, met facts, frozen numbers, and breach and at-risk stamps, so a target already met stays met and a crossing already announced is not announced again. The old record is superseded and kept, and its `superseded_at` is the only column ever written on it again. (src: backend/internal/domain/ticket/sla_rematch.go#SLAFacts) (src: backend/internal/database/ticketstore/sla_rematch.go#Store.StartSLARecord) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_StaffChangeNeverRestartsAMetRecord) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_SamePolicyIsUnchanged) (test: backend/internal/database/sla_stamp_crossings_test.go#TestStartSLARecord_CarriesTheAtRiskStamps) (test: backend/internal/database/change_priority_test.go#TestChangePriority_RematchCarriesTheClockAndFactsAgainstRealRows)
27. A priority with no matching policy supersedes the record and leaves the ticket with none. A later change that gives it a policy again resumes from the later of the last reopen and the newest superseded record's start, with the pause base that goes with whichever wins, and none of the old record's facts: the new record is not punished beyond what happened and gains nothing. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch) (src: backend/internal/database/ticketstore/sla_rematch.go#Store.LatestSupersededSLARecord) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_NoMatchingPolicySupersedesAndStartsNothing) (test: backend/internal/domain/ticket/reopen_test.go#TestReopenWithNoPolicy_TheNewestRestartWins) (spec: DESIGN.md, section "Re-matching when priority changes")
28. A ticket with no record that gets a policy on a staff change starts its record at creation, not at the change, provided the ticket was never reopened and never had a record: it may be breached when it is attached, and the sweep then stamps that silently (Rule 46). A ticket that had a record, or was reopened onto a priority with no policy, resumes as Rule 27 says. (src: backend/internal/domain/ticket/service.go#Service.rematchSLA) (src: backend/internal/domain/ticket/ticket.go#Ticket.LastReopenedAt) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_NoRecordYetStartsOneFromTicketCreation) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_RunningRecordFromCreationStaysFromCreation) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_AttachedWithAnAlreadyOverdueClockIsStampedSilently)
29. A priority change on a Resolved or Closed ticket is refused with `409 ticket_closed` (the message `this ticket is closed`), and changes nothing: not the priority, not the SLA. The check is made on the locked row, after the role check. (src: backend/internal/domain/ticket/service.go#Service.changePriorityLocked) (src: backend/internal/domain/ticket/service.go#Service.isFinished) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_ResolvedAndClosedAreRefused) (test: backend/internal/database/change_priority_test.go#TestChangePriority_ResolvedTicketIsRefusedAgainstRealRows)
30. A category change re-matches the policy the same way, and only the category can change the match. A change of type or item alone is audited with no SLA outcome. A Resolved or Closed ticket cannot be reclassified at all (`409 ticket_closed`, every role), checked on the locked row, unless the same request reopens it first. A classification that changes nothing writes nothing. (src: backend/internal/domain/ticket/service.go#Service.classifyInTx) (test: backend/internal/domain/ticket/reclassify_sla_test.go#TestReclassify_OutcomesFollowThePriorityTable) (test: backend/internal/domain/ticket/reclassify_sla_test.go#TestReclassify_ATypeOnlyChangeIsAuditedAndLeavesTheSLAAlone) (spec: DESIGN.md, section "Re-matching when the category changes")
31. A superseded record is never evaluated, and its stamps are never changed by the sweep. The sweep and the record writes address the current record by id with `superseded_at` NULL. (src: backend/queries/sla.sql:277) (test: backend/internal/domain/sla/record_race_test.go#TestSweepBreaches_ARecordSupersededBeforeTheStampIsSkipped) (test: backend/internal/database/sla_record_rematch_test.go#TestSLARecordSuperseded_IsInvisibleToEveryCurrentQuery)

Reopen restarts both clocks

32. Every reopen supersedes the current record and starts a new one at the reopen, with no facts and no stamps. Both targets are timed again, from the reopen, with the pause total at that instant as the base. It does so on every reopen, not only the first, even at the same priority and even under the same policy. The first reopen of a ticket also raises its priority one level before the policy is matched, so the new record is under the raised priority's policy; later reopens keep the priority. The five doors are a requester's reply, a guest's reply, a staff status change out of Resolved, an administrator's status change out of Closed when the closed-reopen policy allows it, and the force-reopen. The restart plan's outcomes are `sla_off`, `none`, `attached` (no record before), `removed` (a record, no policy) and `restarted`. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARestart) (src: backend/internal/domain/ticket/service.go#Service.finishReopenInTx) (src: backend/internal/domain/ticket/service.go#markReopened) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA) (test: backend/internal/domain/ticket/priority_change_test.go#TestReopenBump_AtTheSamePriorityStillRestartsBothClocks) (test: backend/internal/domain/ticket/sla_rematch_internal_test.go#TestPlanSLARestart) (spec: DESIGN.md, section "Re-matching when priority changes") See [[ticket-lifecycle]] for the reopen doors.
33. A reopen writes `sla_restarted` when it supersedes a record (outcome `restarted` or `removed`), whether or not a new record starts. A reopen that starts a first clock on a ticket with no record writes none, and neither does a reopen with tracking off. (src: backend/internal/domain/ticket/service.go#Service.changePriorityInTx) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_StartingAFirstClockWritesNoSLARestarted) (test: backend/internal/domain/ticket/reopen_test.go#TestReopenWithNoPolicy_SLARestartedIsWrittenOnlyWhenARecordWasReplaced)
34. The "SLA restarted" badge appears only when the clock restarted and the record it replaced ended with something met or breached. `GET /tickets/{id}` and the MCP `get_ticket` carry the earlier record as `sla.earlier`; a list row never does. What tells a restart from a re-match is the clock start, not the stamps. The current record's `started_at` is the reference: empty means the clock runs from creation and cannot have restarted. Otherwise the first superseded record (newest clock first) whose own start differs from the current record's start is the one the restart replaced. A record that shares the current start is a re-match of it and is passed over, so the badge stays after a re-match that follows a restart. The outcome is `breached` when a breach stamp is set, else `met` when a first response or resolution is set, and when neither is set there is no outcome and no badge. The outcome reads the stored stamps, so a breach the sweep has not stamped yet is not reported. (src: backend/internal/domain/sla/earlier.go#EarlierRecord) (src: backend/internal/domain/sla/service.go#Service.Earlier) (src: backend/internal/server/doors.go#Server.TicketView) (test: backend/internal/domain/sla/earlier_test.go#TestEarlierRecord) (test: backend/internal/server/handler_tickets_sla_earlier_test.go#TestTicketSLA_EarlierRecord_HTTP)

Breach and at-risk crossings

35. A target is breached when elapsed time on the record's own clock is at or past the target. Reaching it exactly counts, the same instant the indicator turns red. The sweep decides this through `Crossings`. The exported helpers `IsResponseBreached` and `IsResolutionBreached` have no caller outside tests since the sweep moved to `Crossings`. (src: backend/internal/domain/sla/crossing.go#crossingsOf) (src: backend/internal/domain/sla/crossing.go#Crossings) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_ReadsTheRecordsOwnClock)
36. A target is at risk when elapsed time is at or past 80% of the target, computed as `elapsed × 5 ≥ target × 4` in `time.Duration`, with no division, so the boundary is exact. The same function (`atRisk`) decides the indicator's amber and the sweep's at-risk crossing. (src: backend/internal/domain/sla/status.go#atRisk) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness) (test: backend/internal/domain/sla/status_test.go#TestColorFor_OddTargetBoundary)
37. An at-risk crossing is stamped only while the target is below 100%. A breach and an at-risk stamp are never written for one target in one pass, and a breached target never gets an at-risk stamp afterwards, even if its policy is loosened in place. A target that jumps past both thresholds between ticks gets the breach only. (src: backend/internal/domain/sla/crossing.go#crossingsOf) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BreachStampedTargetNeverCrossesAgain) (test: backend/internal/database/sla_stamp_crossings_test.go#TestStampSLACrossings_AColumnAlreadySetIsNotSetAgain)
38. A met target never crosses: its clock is frozen. (src: backend/internal/domain/sla/crossing.go#Crossings) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_MetTargetNeverCrosses) (test: backend/internal/database/sla_stamp_crossings_test.go#TestStampSLACrossings_AMetTargetIsNotStamped)
39. A breach stamp is a fact about what happened and is never cleared. An edit to a policy does not clear it (Rule 11), and a priority or category re-match copies it onto the record that replaces the old one. A reopen starts a record with no stamps, so the breach stays on the superseded record and the new record can breach, and be announced, again. (src: backend/queries/sla.sql:277) (src: backend/queries/sla.sql:371) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepBreaches_AStampSurvivesAPolicyEdit) (test: backend/internal/domain/ticket/sla_rematch_internal_test.go#TestPlanSLARestart) (spec: DESIGN.md, section "Breach Evaluation")

The sweep

40. The sweep runs every minute (`slaSweepInterval`) from a goroutine that `run` starts, always, whatever `SLA_ENABLED` says. Each tick reads `sla_enabled` and does nothing while SLA tracking is off or unreadable (a failed read is logged and skips the tick). The interval is a constant, not a setting. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#runSLASweepTick) (src: backend/cmd/server/main.go#slaSweepInterval) (test: backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_SkipsSweepWhenDisabled) (test: backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_RunsAndPropagatesWhenEnabled) No test pins the one-minute interval or that the goroutine starts whatever `SLA_ENABLED` says.
41. A tick reads `sla_alerts_enabled` itself, never cached, and passes it on as whether to announce. A failed read skips the tick, so no crossing is stamped silently because a setting could not be read. (src: backend/cmd/server/sla_wiring.go#sweepSLA) (test: backend/cmd/server/sla_alerts_wiring_test.go#TestSweepSLA_AFailedSettingReadSkipsTheTick) (test: backend/cmd/server/sla_alerts_wiring_test.go#TestSweepSLA_ReadsTheAlertsSettingPerTickAndPassesItOn)
42. The candidate query (`ListSLABreachCandidates`) returns the ids of tickets whose `closed_at` is null and whose current record has, for at least one target, no fact and no breach stamp and an elapsed time at or past the target, or (while the target also has no at-risk stamp) at or past `target_min × 48` seconds, which is exactly 80%. Elapsed is `LEAST(COALESCE(pending_since, now), now) − (COALESCE(started_at, created_at) + (sla_paused_seconds − paused_seconds_at_start) seconds)`, so a ticket parked in Pending whose frozen elapsed time is under target is never selected. Oldest ticket first (`ORDER BY t.created_at`), no limit. It is a superset of what the Go decision stamps, never the decision itself. A Resolved ticket is still a candidate by this filter (`closed_at` is null), but its record normally holds both facts (Rule 19), so it has no outstanding target. (src: backend/queries/sla.sql:197) (test: backend/internal/database/database_test.go#TestSLAStore_ListBreachCandidates) (test: backend/internal/database/database_test.go#TestSLAStore_ListBreachCandidates_LeavingPending) (test: backend/internal/database/sla_record_rematch_test.go#TestSLARecordSuperseded_BreachCandidatesAreASupersetForRestartedRecords) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepBreaches_APausedTicketIsNotStamped)
43. For each candidate the pass loads the full ticket row, reads the current record and policy, decides the crossings in Go from the record's own clock, and, only when a crossing is due, writes and announces it in one `ticket.Atomic` transaction. A ticket with no record is skipped. When nothing is due no transaction opens. A failure on one ticket is joined into the pass's error and the others go on; the pass stops early only when its context is done, between candidates. A `Service` built without a transaction runner refuses to stamp. (src: backend/internal/domain/sla/service.go#Service.SweepBreaches) (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AFailedTransactionRaisesNothingAndTheOthersGoOn) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_NoTransactionWhenNothingIsDue) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_ATicketWithNoRecordIsSkipped) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_WithoutATransactionRunnerItRefusesToStamp)
44. The stamp statement (`StampSLACrossings`) locks the current record `FOR UPDATE`, sets each of the four columns it is asked for only where the column is still NULL and the target is still outstanding (an at-risk column also needs the same target's breach column NULL and is not set by a statement that breaches that target), and reports per column whether this statement set it. Only those columns are announced. No row back is a superseded record: nothing is written, nothing is raised, and the next pass reads the record that replaced it. (src: backend/queries/sla.sql:277) (src: backend/internal/database/ticketstore/sla_rematch.go#Store.StampSLACrossings) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AnnouncesOnlyWhatTheStatementSet) (test: backend/internal/database/sla_stamp_crossings_test.go#TestStampSLACrossings_ReportsWhatItNewlySet) (test: backend/internal/database/sla_stamp_crossings_test.go#TestStampSLACrossings_ASupersededRecordIsNotWritten)
45. A crossing is fresh when the sweep stamps it within 15 minutes of the threshold on the SLA clock, inclusive: `elapsed − target ≤ 15 min` for a breach, `elapsed − 80% of target ≤ 15 min` for at-risk (as `elapsed × 5 − target × 4 ≤ 5 × 15 min`). Pause time does not make a crossing stale. The window is the constant `AlertFreshness`, not a setting. (src: backend/internal/domain/sla/crossing.go#AlertFreshness) (src: backend/internal/domain/sla/crossing.go#crossingsOf) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_FreshnessAcrossAPause) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness)
46. A stale crossing is stamped silently, counted in `SweepResult.Stale`, and never announced later. A crossing the statement newly set that the Go reading did not find due is also counted stale. The pass logs one line with the counts (`evaluated`, `stamped`, `announced`, `stale`) when any of `stamped`, `announced` or `stale` is non-zero, never one line per ticket. (src: backend/internal/domain/sla/crossing.go#Announce) (src: backend/cmd/server/sla_wiring.go#logSLASweep) (test: backend/internal/domain/sla/crossing_test.go#TestAnnounce) (test: backend/cmd/server/sla_alerts_wiring_test.go#TestLogSLASweep) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_ABacklogOfOverdueTicketsLeavesNoOutboxRow)
47. Each ticket's pass raises at most one event, in the same transaction as its stamps, chosen from the fresh crossings it newly stamped. A fresh breach outranks an at-risk crossing, and a fresh at-risk of the other target rides along in the one `sla.breached` as `at_risk_targets`. A stale breach with a fresh at-risk of the other target raises `sla.at_risk` for the fresh one, and a fresh breach with a stale at-risk of the other leaves the other out of the event and counts it stale. Both targets of one kind in one pass are one event listing both. (src: backend/internal/domain/sla/crossing.go#Announce) (src: backend/internal/domain/sla/sweep.go#slaEvent) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_OneTransactionStampsAndRaisesOnePerTicket) (test: backend/internal/domain/sla/crossing_test.go#TestAnnounce) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_OneEventAndOneRowPerChannelPerTicketPerPass) (spec: DESIGN.md, section "Breach and at-risk notifications")
48. The event's payload carries `targets`, `policy_id` and `record_id`, with `at_risk_targets` only on `sla.breached` and only when an at-risk target rides along (absent, never an empty list). The actor is null. The ticket is read inside the stamp's transaction. The typed `SLA` field carries the same enums for mail. The raw webhook body is exactly `{"Type", "TicketID", "ActorID": null, "Payload": {at_risk_targets (when present), policy_id, record_id, targets}, "OccurredAt"}` with the payload keys in that order, and carries no tracking number and no subject. (src: backend/internal/domain/sla/sweep.go#slaEvent) (src: backend/internal/server/notify/webhook_body.go#rawBody) (test: backend/internal/server/notify/sla_events_test.go#TestRawBody_SLAShapes) (test: backend/internal/server/notify/sla_events_test.go#TestRawKeysFor_SLA)
49. When `sla_alerts_enabled` is off, the sweep still stamps, breach and at-risk alike, and raises nothing. A crossing stamped while it is off is never announced later, because the stamp is set. (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (src: backend/cmd/server/sla_wiring.go#sweepSLA) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_WithTheSettingOffItStampsAndSendsNothing) (spec: DESIGN.md, section "Breach and at-risk notifications")
50. Migration `000067` stores `sla_alerts_enabled` as `false` on an upgrade that already has a person (a service account does not count), and as `true` for a fresh install. An existing value wins (`ON CONFLICT DO NOTHING`). It also stores `staff_email_sla_override` as `"off"` on an upgraded install. The reader has no default: an absent row is a read error and the sweep skips its tick. Only a signed-in session may write the setting, with no fresh proof, and a value that is not a boolean is refused `400` with nothing written. (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:34) (src: backend/internal/domain/admin/service.go#Service.SLAAlertsEnabled) (test: backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_UpgradedInstallStartsOff) (test: backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_FreshInstallDefaults) (test: backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_StoredValuesWin) (test: backend/internal/server/handler_sla_settings_test.go#TestSLAAlertsEnabled_RefusesANonBool)
    > [!question] DESIGN.md, section "Breach and at-risk notifications", says: "An existing value wins (`ON CONFLICT DO NOTHING`). The setting is not session-only: it widens nothing anyone can see." The code is the `settingPolicy` row `KeySLAEnabled: session, KeySLAAlertsEnabled: session,` with `session := SettingPolicy{Writer: WriterSession, Dump: DumpShown}` and `WriterSession Writer = iota + 1 // a signed-in session`, and the comment on the test that pins it reads: "Both keys decide what staff are told, not who may sign in, so a session may set them without a fresh proof, as it may set their siblings. Since 1.3.0 an API key may not (C-04): mail forced on every staff member is not ordinary configuration." A key may read the setting through the dump and may not write it. This note records what the code does and decides nothing.
51. The at-risk stamps are write-once. Two statements write the columns: `StampSLACrossings`, which sets a column only while it is NULL, and the insert of a new record, which copies the old stamps for a re-match and writes none for a restart. No statement sets them back to NULL. (src: backend/queries/sla.sql:277) (src: backend/queries/sla.sql:371) (test: backend/internal/database/sla_stamp_crossings_test.go#TestStampSLACrossings_AColumnAlreadySetIsNotSetAgain) (test: backend/internal/database/sla_stamp_crossings_test.go#TestStartSLARecord_CarriesTheAtRiskStamps) (spec: DESIGN.md, section "Breach and at-risk notifications")

Indicator and visibility

52. The indicator is green below 80% of the target, amber from 80% to below 100%, and red at 100% or past it. The response and resolution targets read separately. A target whose time is already recorded shows its frozen colour: it reads the frozen elapsed number, so a late response stays red and an on-time one stays green, however long ago. (src: backend/internal/domain/sla/status.go#colorFor) (src: backend/internal/domain/sla/status.go#targetStatus) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_ResponseColorBoundaries) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_MetTargetsFreezeAtTheirOwnInstant) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_TargetsAreIndependent)
53. The indicator reads the live clock, not the breach or at-risk stamps, so red shows at once and not on the next sweep. A record restarted by a reopen counts from its own start. (src: backend/internal/domain/sla/status.go#StatusFor) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_IgnoresBreachStamps) (test: backend/internal/domain/sla/crossing_test.go#TestStatusFor_IgnoresAtRiskStamps) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_RestartedRecordCountsFromItsOwnStart)
54. A ticket with no record has no indicator. The API answers `"sla": null`. A page of tickets costs two reads however many are on it: one for their records, one for the whole policy table. A record whose policy is missing is skipped, which the `RESTRICT` key makes impossible. (src: backend/internal/domain/sla/service.go#Service.StatusesFor) (test: backend/internal/server/handler_tickets_sla_test.go#TestTicketSLA_NoPolicy_NullOnListAndDetail) (test: backend/internal/domain/sla/service_test.go#TestSLAService_StatusesFor)
55. With SLA tracking off, the indicator is null even when a record exists, and the store is not called. A failed read of the setting is logged and treated as off. (src: backend/internal/server/ticket_view.go#Server.ticketViews) (test: backend/internal/server/handler_tickets_sla_test.go#TestTicketSLA_DisabledFeature_NullEvenWithRecord)
56. A requester never sees SLA data on their ticket. Only staff and administrators get the status: any other role, one this code does not recognise included, gets `"sla": null`, key present, on the one-ticket read and on every list row. `pending_since` and `sla_paused_seconds` are not on a requester's allowed list either. A guest's view has no `sla` key at all. (src: backend/internal/server/ticket_view.go#Server.ticketViews) (src: backend/internal/domain/ticket/requester_view.go#requesterNeverTicketKeys) (src: backend/internal/domain/ticket/requester_view.go#guestWrapperKeys) (test: backend/internal/server/handler_tickets_sla_test.go#TestTicketSLA_UserRoleNeverSeesSLA) (test: backend/internal/domain/ticket/requester_view_test.go#TestRequesterKeys_EveryTicketKeyIsClassified)
57. The policy routes sit in the admin router, which requires the administrator role and the MFA check, and then, for a machine credential, the `sla` resource scope: `sla:read` for `GET`, `sla:write` for every other method (write implies read). A signed-in session carries no scopes and is not narrowed. None of the four routes asks for a fresh proof. An OAuth client is measured as refused by role: the route's row names key scopes only. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#RequireResource) (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/domain/auth/scope.go#ResourceSLA) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_NamesRealScopes)
58. A restricted session (the account holds a second factor that the session has not proved, `auth.Restricted`) is refused the policy routes with `403 mfa_cleanup_required` before the administrator role check runs, because the cleanup gate sits ahead of routing in `Server.buildRouter`. None of the policy routes is on the cleanup allow list. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)

## Edge cases

1. A ticket that reaches Resolved before any staff reply has its response breach judged at the resolution instant, not left open. (test: backend/internal/domain/sla/service_test.go#TestRecordResolved_NoPriorReplyDoesNotShowFalseResponseBreach)
2. A target met at exactly its length is stamped breached when the reply lands at that instant. (test: backend/internal/database/slastore/slastore_test.go#TestRecordTimeStatements_ElapsedExactlyAtTargetStampsABreach)
3. A late breach found by the sweep that is more than 15 minutes old is stamped and not announced. (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness)
4. A sweep that finds a breach on one target and an at-risk on the other sends one `sla.breached`, with `at_risk_targets` naming the other. (test: backend/internal/domain/sla/crossing_test.go#TestAnnounce)
5. Two sweeps at once on one ticket (every replica runs one): the row lock puts one after the other, and the second finds the columns set and announces nothing. (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_ConcurrentSweepsGiveOneEvent) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AnnouncesOnlyWhatTheStatementSet)
6. A first response or resolution that finds its record superseded is retried against the record that replaced it. (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_RetriesOnTheRecordThatReplacedIt)
7. A policy loosened in place after a breach: the stamp stays, the breached target never crosses again, and the indicator, which reads the live clock against the edited target, can fall back to amber or green. (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BreachStampedTargetNeverCrossesAgain) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepBreaches_AStampSurvivesAPolicyEdit)
8. A ticket parked in Pending is not stamped on the wall clock: it is judged on the clock it ran. (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepBreaches_APausedTicketIsNotStamped)
9. A staff change that attaches a record to an old ticket whose clock is already past its targets stamps the crossings silently, and a backlog of such tickets leaves no outbox row. (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_AttachedWithAnAlreadyOverdueClockIsStampedSilently) (test: backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_ABacklogOfOverdueTicketsLeavesNoOutboxRow)
10. Two changes to one ticket at the same moment: the second waits for the first, and the schema keeps one current record. (test: backend/internal/database/change_priority_test.go#TestChangePriority_ConcurrentChangesLeaveOneCurrentRecord) (test: backend/internal/database/ticketstore/sla_rematch_test.go#TestSLARematchStore_StartRefusesASecondCurrentRecord)
11. An audit failure in a priority change rolls the SLA rows back with it. (test: backend/internal/database/change_priority_test.go#TestChangePriority_AuditFailureRollsBackAgainstRealRows)

## Flows

The breach sweep, one pass for one ticket:

```mermaid
sequenceDiagram
    participant G as Sweep goroutine (run)
    participant W as runSLASweepTick and sweepSLA
    participant S as sla.Service.SweepBreaches
    participant T as ticket.Atomic transaction
    participant O as Outbox (in the transaction)
    G->>W: tick every minute
    W->>W: sla_enabled? (skip when off or unreadable)
    W->>W: sla_alerts_enabled? (announce flag, skip the tick when unreadable)
    W->>S: SweepBreaches(now, announce)
    S->>S: candidates (ListBreachCandidates)
    loop each candidate
        S->>S: load ticket, read record and policy
        S->>S: Crossings(elapsed on the record's clock)
        alt nothing due
            S->>S: next ticket (no transaction)
        else something due
            S->>T: InTx
            T->>T: StampSLACrossings (sets NULL columns only)
            T->>S: columns this statement set
            S->>S: Announce (fresh crossings only)
            alt a fresh crossing and announce on
                S->>O: one sla.breached or sla.at_risk
            end
            T-->>S: commit (stamps and rows together)
        end
    end
    S-->>W: SweepResult (evaluated, stamped, announced, stale)
```

Caption: one sweep pass, with the decision made from the reading and the stamp statement telling the pass what it set. (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (src: backend/cmd/server/sla_wiring.go#sweepSLA)

The state of one target's indicator:

```mermaid
stateDiagram-v2
    [*] --> Green: below 80%
    Green --> Amber: elapsed reaches 80%
    Amber --> Red: elapsed reaches 100%
    Green --> Met: first response or resolution recorded
    Amber --> Met: first response or resolution recorded
    Red --> Met: first response or resolution recorded (breach kept)
    Green --> Superseded: staff re-match or reopen replaces the record
    Amber --> Superseded: staff re-match or reopen replaces the record
    Red --> Superseded: staff re-match or reopen replaces the record
    Met --> [*]
    Superseded --> [*]
```

Caption: the states one target passes through. The colour is a live read, so it changes the moment the clock crosses a line, and the sweep stamps the crossing on its next tick. Pause freezes elapsed time, so a paused target does not move between Green, Amber and Red. A met target keeps its frozen colour. (src: backend/internal/domain/sla/status.go#colorFor) (src: backend/internal/domain/sla/crossing.go#crossingsOf)

What a priority or category change does to the record, in order:

```mermaid
stateDiagram-v2
    [*] --> Off: tracking off
    [*] --> NoRecord: no current record
    [*] --> Current: a current record
    Off --> [*]: sla_off, nothing written
    NoRecord --> [*]: none, no policy matches
    NoRecord --> Attached: a policy matches
    Attached --> [*]: attached, clock resumes, no facts
    Current --> Unchanged: matched policy is the record's own
    Current --> Rematched: another policy matches
    Current --> Removed: no policy matches
    Unchanged --> [*]: unchanged, nothing written
    Rematched --> [*]: rematched, old superseded, new keeps clock and facts
    Removed --> [*]: removed, old superseded, none starts
```

Caption: the staff plan. A reopen runs the restart plan instead: with a policy it supersedes the record (if any) and starts a new one at the reopen with no facts, outcome `restarted`, or `attached` when there was no record. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch) (src: backend/internal/domain/ticket/sla_rematch.go#planSLARestart)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/admin/sla/policies` | listSLAPolicies | Administrator with MFA; a key needs `sla:read` |
| POST | `/api/v1/admin/sla/policies` | createSLAPolicy | Administrator with MFA; a key needs `sla:write` |
| PATCH | `/api/v1/admin/sla/policies/{id}` | updateSLAPolicy | Administrator with MFA; a key needs `sla:write` |
| DELETE | `/api/v1/admin/sla/policies/{id}` | deleteSLAPolicy | Administrator with MFA; a key needs `sla:write` |

The policy routes sit in the admin router (Rule 57). The `sla` object on a ticket is part of `GET /api/v1/tickets/{id}` and the ticket list (operationIds in [[ticket-list-views-and-filters]]). `GET /api/v1/me` carries `sla_enabled` for staff and administrators only, so the queue knows whether to offer the SLA filter and sort; the key is absent for a requester, absent when the setting cannot be read (a client reads absent as unknown, not as off), and is not on the public `/site` answer (src: backend/internal/server/handler_me.go#meUser.SLAEnabled) (test: backend/internal/server/handler_me_sla_enabled_test.go#TestMe_SLAEnabled) (test: backend/internal/server/handler_me_sla_enabled_test.go#TestMe_SLAEnabled_UnreadableSettingLeavesTheKeyOut).

Request bodies are read as `application/json` (`415` otherwise), must be present (`400` `a JSON body is required`), refuse an unknown field (`400`) and are capped (`413`). (src: backend/internal/server/respond.go#readJSON)

- Create: `name` (required in effect), `priority` (omitted or null is "any priority"; `""` is `400`), `category_id` (omitted or null is "all categories"), `response_target_min`, `resolution_target_min` (omitted reads as 0 and is refused). The answer is `201` with the policy. (src: backend/internal/server/handler_sla.go#Server.handleCreateSLAPolicy) (test: backend/internal/server/handler_sla_test.go#TestCreateSLAPolicy_PriorityIsOptionalAndValidated)
- Update: partial. An absent field is unchanged. A null `priority` or `category_id` decodes as absent and leaves the value as it is. `clear_priority` or `clear_category` set to `true` clears it and wins over a value sent in the same request. The checks of Rule 6 run on the merged result. The answer is `200` with the merged policy. (src: backend/internal/server/handler_sla.go#Server.handleUpdateSLAPolicy) (test: backend/internal/server/handler_sla_test.go#TestUpdateSLAPolicy_ClearPriority) (test: backend/internal/server/handler_sla_test.go#TestUpdateSLAPolicy_UnknownCategory_ReturnsBadRequest)
- Delete: `204`, or `409 policy_in_use` (Rule 8), or `404` (Rule 9).

Refusals: `400 bad_request` (Rule 6), `401`, `403`, `404 not_found`, `409 policy_in_use`, `413`, `415` (src: docs/api/openapi.yaml#createSLAPolicy) (src: docs/api/openapi.yaml#updateSLAPolicy) (src: docs/api/openapi.yaml#deleteSLAPolicy) (src: docs/api/openapi.yaml#listSLAPolicies).

### MCP tools

No MCP tool reads or writes SLA policies. `get_ticket` answers through the same view door as REST, so it carries `sla` (and `sla.earlier`) for staff and administrators and `null` for a requester. The `list_tickets` tool accepts an `sla` filter of `breached` or `at_risk` and an `sla` sort, both for staff and administrators and refused while SLA tracking is off (src: backend/internal/mcp/server.go#Server.handleGetTicket) (src: backend/internal/mcp/server.go#Server.handleListTickets) (spec: DESIGN.md, section "SLA Indicators").

### UI

- `frontend/src/pages/admin/settings/sections/SLASection.tsx`: the "SLA tracking" switch on the Features page; the policy editor below it shows only while the switch is on.
- `frontend/src/pages/admin/settings/sections/SLAPoliciesSection.tsx`: the policy list and editor. The table columns are Name, Priority, Category, Response and Resolution. The form starts at priority `medium`, no category, response 480 and resolution 2880 minutes; it offers "Any priority" and "All categories" and lists only active categories; the number inputs floor at 1; an edit always sends `clear_priority` and `clear_category` for a blank choice. A save runs in the background: the row shows as saving, and a failed save stays listed with Reopen and Dismiss. Delete asks for confirmation and shows the server's refusal.
- `frontend/src/pages/admin/settings/sections/SLAAlertsSection.tsx`: the "SLA alerts" switch, on the Email settings page.
- `frontend/src/components/ticket/SLAIndicator.tsx`: two dots in the queue and two pills on the ticket page (response, resolution), coloured by the server's `color`, the queue dot drawn dimmer when the target is met, and the "SLA restarted" badge when `sla.earlier` is present. The pill text comes from `slaTargetText` (src: frontend/src/lib/format.ts#slaTargetText): `48m left`, `1h 20m over`, `Met with 12m to spare`, `Met 1h 5m late`, and `<1m` for a red target within a minute of its limit; durations come from `fmtMin` (`45m`, `2h`, `1h 30m`) (src: frontend/src/lib/format.ts#fmtMin).

## Configuration

| Key or variable | Default | What it changes here |
|---|---|---|
| `sla_enabled` (setting) | `false` on a fresh install (migration `000001`) | Whether new tickets get a record, whether re-matches run, whether the sweep runs and whether the indicator shows. Read live, no default in the reader. Session write only. ([[settings-keys]]) |
| `SLA_ENABLED` (env) | `false` | When `true`, sets `sla_enabled` to true at each start. Never sets it to false. ([[env-vars]]) |
| `sla_alerts_enabled` (setting) | `false` after an upgrade with people, `true` for a fresh install (migration `000067`) | Whether the sweep announces what it stamps, for mail and webhooks alike. Read each tick, no default in the reader. Session write only. ([[settings-keys]]) |
| `staff_email_sla_override` (setting) | `user`; `off` stored by migration `000067` on an upgraded install | Whether the SLA switch is forced on or off for every staff member, for mail. ([[notifications-and-email]]) |
| `users.email_notify_sla` (column) | `true` | One person's SLA mail switch. ([[notifications-and-email]]) |

The sweep interval is one minute (`slaSweepInterval`) and the freshness window is 15 minutes (`AlertFreshness`). Both are constants, not settings (src: backend/cmd/server/main.go#slaSweepInterval) (src: backend/internal/domain/sla/crossing.go#AlertFreshness).

## Events and audit

Events raised by the sweep: `sla.breached` and `sla.at_risk`, one per ticket per pass, both in the webhook list and not opt-in, so a `*` hook receives them (src: backend/internal/domain/notification/channels.go#WebhookEvents) (src: backend/internal/domain/notification/notification.go#EventSLABreached). The staff mail made from them (`staff.sla_breached`, `staff.sla_at_risk`) is decided by the staff fan-out under the SLA switch alone, and names the targets by `SLAStatus`, one of exactly eight fixed phrases built from the two enum lists and never from typed text; the six templates are `staff_sla_breached`, `staff_sla_breached_group`, `staff_sla_breached_follow`, `staff_sla_at_risk`, `staff_sla_at_risk_group` and `staff_sla_at_risk_follow` (src: backend/internal/server/notify/email.go#slaStatus) (src: backend/internal/server/notify/templates.go#slaSubject) (test: backend/internal/server/notify/staff_sla_test.go#TestSLAStatus_EightStrings) (test: backend/internal/server/notify/staff_sla_test.go#TestStaffFanout_SLAAnswersOnlyToTheSLASwitch). The mail and webhook details are in [[notifications-and-email]] and [[webhooks]]. The event rules are in [[events-and-outbox]].

Audit entries written by the ticket side of this feature:

- `priority_changed`, with `sla_outcome`, `priority_change_reason` (`manual` or `reopened`) and the policy and record ids before and after. Written only when the priority moved: a reopen at the same priority writes no `priority_changed` entry (src: backend/internal/domain/ticket/service.go#Service.changePriorityInTx). (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_WritesThePriorityAndOneAuditEntry)
- `classified`, with the same outcome vocabulary, on a category change (test: backend/internal/domain/ticket/reclassify_sla_test.go#TestReclassify_IsAuditedWithTheSLAOutcome).
- `sla_restarted`, when a reopen supersedes a record. Before: `sla_record_id` and `sla_policy_id`. After: `previous_sla_record_id`, plus `sla_record_id` and `sla_policy_id` when a new record starts. (src: backend/internal/domain/ticket/service.go#Service.changePriorityInTx) (test: backend/internal/domain/ticket/reopen_test.go#TestReopenWithNoPolicy_SLARestartedIsWrittenOnlyWhenARecordWasReplaced).

The sweep writes no audit entry. Policy create, edit and delete write none (Rule 11). The spec says so (spec: DESIGN.md, section "SLA Policies"). See [[audit]] for the trail itself.

## Security notes

- A requester sees no SLA fact about their own ticket (Rule 56). Staff see the indicator and the breach state.
- The sweep reads the settings each tick and fails safe: a failed read skips the tick, so no stamp is written silently by mistake (Rules 40 and 41).
- A breach stamp is a fact about what happened, so no edit, reopen or re-match clears it (Rule 39).
- The SLA events carry ids and enums only in their payload, the raw webhook body carries no tracking number and no subject, and the mail names targets by one of eight fixed phrases (Rule 48 and the Events section above).
- Both SLA switches are session-only writes: an API key cannot turn tracking or alerts on or off (Rules 1 and 50).
- A policy name is not trimmed and may be any text without a NUL; it is shown to staff in the indicator and the admin list only (Rule 6).

## Tests that pin it

- `backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AnnouncesOnlyWhatTheStatementSet`: only columns the statement set are announced.
- `backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness`: breach at exactly the target, at-risk at 80%, the 15-minute window inclusive.
- `backend/internal/domain/sla/crossing_test.go#TestCrossings_FreshnessAcrossAPause`: pause does not make a crossing stale.
- `backend/internal/domain/sla/crossing_test.go#TestAnnounce`: which event the fresh and stale crossings make.
- `backend/internal/domain/sla/record_race_test.go#TestRecordWrite_GivesUpAfterThreeAttempts`: the retry bound.
- `backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_StaffChangeNeverRestartsAMetRecord`: staff changes keep the clock.
- `backend/internal/domain/ticket/reopen_test.go#TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA`: a reopen restarts both clocks, by each of five doors.
- `backend/internal/domain/ticket/sla_rematch_internal_test.go#TestPlanSLARematch`: the re-match outcomes.
- `backend/internal/domain/ticket/sla_rematch_internal_test.go#TestPlanSLARestart`: the restart outcomes.
- `backend/internal/domain/ticket/requester_side_test.go#TestRequesterSide_ReplySitesFollowTheActor`: which repliers record a first response.
- `backend/internal/server/handler_tickets_sla_test.go#TestTicketSLA_UserRoleNeverSeesSLA`: requester visibility.
- `backend/internal/server/handler_sla_test.go#TestDeleteSLAPolicy_InUse_Returns409`: the policy in-use refusal.
- `backend/internal/server/handler_sla_settings_test.go#TestSLASettings_ASessionMayChangeThemAndAKeyMayNot`: the two switches are session writes.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`: the policy routes and their scopes.
- `backend/cmd/server/sla_alerts_wiring_test.go#TestSweepSLA_AFailedSettingReadSkipsTheTick`: a failed alerts-setting read skips the tick.
- `backend/internal/database/sla_sweep_alerts_test.go#TestSweepAlerts_WithTheSettingOffItStampsAndSendsNothing`: stamps with alerts off, never announced later.
- `backend/internal/database/sla_stamp_crossings_test.go#TestStampSLACrossings_AColumnAlreadySetIsNotSetAgain`: write-once stamps.
- `backend/internal/database/database_test.go#TestSLAStore_ListBreachCandidates`: the candidate query.
- `backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_UpgradedInstallStartsOff`: the upgrade default.
- `backend/internal/server/notify/sla_events_test.go#TestRawBody_SLAShapes`: the webhook body, byte for byte.

## Rebuild checklist

- [ ] C1 tables listed and linked: `sla_policies`, `sla_records`, `tickets` pause and reopen columns ([[data-sla]], [[data-tickets]]).
- [ ] C2 routes listed with operationId and who may call (table above).
- [ ] C3 MCP twins: none for policies; `get_ticket` and the list filter are described above and in [[ticket-list-views-and-filters]].
- [ ] C4 settings and environment variables linked ([[settings-keys]], [[env-vars]]).
- [ ] C5 rules and edge cases numbered and cited (Rules 1-58, Edge cases 1-11).
- [ ] C6 events and audit actions listed (Events and audit).
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: [[adr-0024-one-event-transactional-outbox]] for the one-event rule and the transaction.
- [ ] C10 open questions flagged below and under Rules 8 and 50.
- [ ] C11 every fact a rebuilder needs is stated above.
- [ ] Feature-specific: timer state machine (diagram above); "reached exactly now = breached" (Rule 35, Edge case 2); the 80% rule (Rule 36); the freshness window (Rule 45); one record current per ticket and one event per ticket per pass (Rules 31 and 47); a copy recipient's reply is not a first response (Rule 17, [[copy-recipients]]).

## Open questions

- Rule 8: DESIGN.md says the refusal names how many tickets depend on a policy, and the code counts records. The callout under the rule quotes both sides; nothing is decided here.
- Rule 50: DESIGN.md says `sla_alerts_enabled` is "not session-only", and the code lets only a signed-in session write it. The callout under the rule quotes both sides; nothing is decided here.
- Rule 2 has no test in the tree at `verified_at`. Rules 7, 9, 10, 11, 12 and 40 are pinned only in part; each item says in plain text which part no test pins.

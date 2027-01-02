---
title: Ticket lifecycle
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/create.go
  - backend/internal/domain/ticket/reply.go
  - backend/internal/domain/ticket/status.go
  - backend/internal/domain/ticket/links.go
  - backend/internal/domain/ticket/attachments.go
  - backend/internal/domain/ticket/update.go
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/domain/ticket/events.go
  - backend/internal/domain/ticket/sla_rematch.go
  - backend/internal/domain/ticket/idempotency.go
  - backend/internal/domain/customfield/service.go
  - backend/cmd/server/idempotency_sweep.go
  - backend/queries/idempotency_keys.sql
  - backend/internal/domain/ticket/guesttoken.go
  - backend/internal/domain/ticket/actor.go
  - backend/internal/domain/ticket/store.go
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/database/dbretry/dbretry.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/handler_guest.go
  - backend/internal/server/doors.go
  - backend/internal/server/respond.go
  - backend/internal/server/ticket_view.go
  - backend/internal/mcp/server.go
  - backend/cmd/server/main.go
  - backend/queries/tickets.sql
  - frontend/src/pages/TicketDetailPage.tsx
  - frontend/src/pages/admin/settings/sections/TicketLifecycleSection.tsx
  - frontend/src/components/ticket/ReplyComposer.tsx
  - frontend/src/lib/idempotencyKey.ts
  - frontend/src/lib/everResolved.ts
design_sections:
  - Ticket Lifecycle
  - Closed is terminal and read-only
migrations: ["000001", "000008", "000025", "000047", "000079", "000085", "000087"]
openapi_tags: [Tickets]
aliases: [lifecycle, status transitions, auto-close, reopen, force-reopen]
---
# Ticket lifecycle

How a ticket moves between statuses after it is created: who may move it, by which door,
what each move writes, and what each move announces. Staff and administrators move tickets
by hand; a requester, a copy recipient ([[copy-recipients]]) or a guest moves one only by replying to it while it is Resolved; a
background sweep closes Resolved tickets when the reopen window has passed. Closed is
terminal unless the `closed_reopen_policy` setting lets staff or administrators force a
reopen; requesters never can.

**Spec:** `DESIGN.md`, sections "Ticket Lifecycle" and "Closed is terminal and read-only".
This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on
conflict; where the code differs, the note says what the code does and flags it.

## Scope

In: every status change after creation (status change by PATCH or MCP, Resolve, resolve as
duplicate, Close, auto-close, force-reopen, the reopen by a requester's reply); the
closed-is-terminal rule and its policy; the reopen window and the reopen target; what each
move stamps on the ticket row, the status history and the audit log; the events each move
raises; the SLA hooks each move calls; the locked-row re-checks.

Out: creating a ticket ([[ticket-submission-by-role]]); the status list itself, its
colours, order and the active flag ([[ticket-model-and-statuses]]); follow-ups of a Closed
ticket ([[follow-ups-and-linked-tickets]]); how the SLA clock is measured
([[sla-tracking]]); who is mailed and how ([[notifications-and-email]]); the guest link
mechanics ([[guest-access]]); the outbox ([[events-and-outbox]]); priority and
classification changes other than the reopen bump ([[ticket-model-and-statuses]],
[[cti-classification]]).

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Concepts

- **System statuses**: New, Resolved and Closed, found by name at start-up and cached by id
  (`LoadSystemStatuses`). Every other status is custom. See [[glossary#Status]] and
  [[glossary#Status model]].
- **Open status**: any status that is neither Resolved nor Closed: New, In Progress,
  Pending, and any status an administrator adds. In this note "Open" in a diagram means a
  custom status; New is drawn on its own.
- **Finished**: Resolved or Closed (`Service.isFinished`).
- **Reopen**: a move from a finished status to an open one (`Service.isReopen`). Resolved
  to Closed and Closed to Resolved are not reopens.
- **Force-reopen**: any move out of Closed. Allowed only when `closed_reopen_policy` lets
  the actor's role.
- **Reopen window**: `reopen_window_days`. How long after `resolved_at` a requester's reply
  still reopens a Resolved ticket, and how long before the sweep closes it.
- **Reopen target**: the status a reopen by reply or by `POST /reopen` lands on, named by
  `reopen_target_status_name`.
- **System actor**: `ticket.SystemActor`, a nil user id with the administrator role. The
  auto-close sweep acts as it.
- **Requester**: an account holder with the user role, or a guest through a link. See
  [[glossary#Requester]] and [[glossary#Guest]].
- **Requester side**: the side of a ticket that a reply is judged by. It is the reporting
  account holder, a guest (no account), and any copy recipient whatever its role
  (`Actor.RequesterSide`). Staff and administrators are never on it. A copy recipient is
  on the requester side of its ticket only; see [[copy-recipients]].

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `tickets` | reads and writes `status_id`, `resolved_at`, `closed_at`, `resolution_notes`, `pending_since`, `sla_paused_seconds`, `reopen_count`, `last_reopened_at`, `paused_seconds_at_last_reopen`, `priority`, `updated_at`; every lifecycle write reads the row `FOR UPDATE` first | [[data-tickets#tickets]] |
| `ticket_status_history` | one row per status write: from, to, who, when | [[data-tickets#ticket_status_history]] |
| `statuses` | reads the target status (name, active) | [[data-tickets#statuses]] |
| `ticket_replies` | a requester's reply that reopens is inserted in the same transaction | [[data-tickets#ticket_replies]] |
| `ticket_links` | resolve as duplicate inserts a `duplicate_of` link | [[data-tickets#ticket_links]] |
| `audit_log` | `status_changed`, `resolved`, `closed`, `reopened`, `priority_changed`, `sla_restarted`, `reply_added`, `note_added` | [[data-audit#audit_log]] |
| `sla_records` | a reopen supersedes the current record and may start a new one; a move into Resolved or Closed records the resolution after commit | [[data-sla#sla_records]] |
| `notification_outbox` | one row per event per channel that carries it, in the same transaction | [[data-notifications#notification_outbox]] |
| `settings` | reads `reopen_window_days`, `reopen_target_status_name`, `closed_reopen_policy` | [[data-instance-and-misc#settings]] |
| `guest_access_tokens` | read by the guest write lookup; a guest link is issued when a mail is sent | [[data-instance-and-misc#guest_access_tokens]] |

There is no `done_at` column. "Done" is the expression `COALESCE(resolved_at, closed_at)`,
which the dashboard reads through the index `tickets_done_at_idx`; no lifecycle door writes
it. (src: backend/internal/database/migrations/000068_tickets_done_at_index.up.sql:14)

## The transition table

Status groups: **New**, **Open** (any active custom status), **Resolved**, **Closed**.
"Staff" means staff with the ticket in scope ([[groups-and-scope]]); a ticket out of scope
is a 404 before any rule below runs. Every row runs in one transaction (`ticket.Atomic`)
that reads the ticket with `GetByIDForUpdate`, so all of a row's writes and its event commit
together or not at all.

| # | From -> to | Door (service method) | Who | Conditions, checked in this order | Writes | Event kinds (one event) | Refusals |
|---|---|---|---|---|---|---|---|
| T1 | New or Open -> New or Open | `PATCH /tickets/{id}` `status_id` (`Update` -> `updateStatusInTx`); MCP `update_ticket_status` (`UpdateStatus` -> `updateStatusInTx`) | staff, admin | target exists; role (`CanTransitionStatus`); on the locked row: target active, or already held | row; history; audit `status_changed` | `status_changed` | requester 403 `forbidden`; unknown status 404 `not_found`; inactive 409 `status_inactive` |
| T2 | New or Open -> Resolved | same doors as T1 | staff, admin | as T1, and before the transaction the resolve gate (rule 42) | `resolved_at` = now, `closed_at` = null; history; audit `status_changed`; after commit `RecordResolved` | `resolved`, `status_changed` | as T1; 400 `bad_request` naming each field the place requires to resolve that holds no value |
| T3 | New or Open -> Resolved | `POST /tickets/{id}/resolve` (`Resolve` -> `resolveInTx`) | staff, admin | role (`CanTransitionStatus`); notes text check; the resolve gate (rule 42) | as T2 and `resolution_notes` = the notes sent (empty allowed); audit `resolved` instead of `status_changed` | `resolved`, `status_changed` | requester 403 `forbidden`; 400 `bad_request` from the gate |
| T4 | New or Open -> Resolved | `POST /tickets/{id}/links` with `resolve_as_duplicate` (`ResolveAsDuplicate`; not held to the resolve gate, rule 42) | staff, admin | target visible to the caller; `link_type` is `duplicate_of`; role; `ticket.links.write`; not a self link; both rows locked, the smaller id first | the `duplicate_of` link if it is not there yet; then as T3, with notes defaulting to "Duplicate of <tracking number>" | `resolved`, `status_changed`, and `linked` when the link is new | requester 403 at the route; 400 `bad_request`, 404, 400 `cannot_link_self` |
| T5 | New, Open or Resolved -> Closed | same doors as T1 | admin only | as T1; from New or Open also the resolve gate (rule 42), from Resolved none | `closed_at` = now when null; `resolved_at` kept; history; audit `status_changed`; after commit `RecordResolved` | `closed`, `status_changed`; no recipient, no guest link | staff and requester 403 `forbidden`; 400 `bad_request` from the gate |
| T6 | any -> Closed | `POST /tickets/{id}/close` (`CloseAs`: the resolve gate for a ticket still open, then `Close` -> `close`) | admin only (handler's capability check) | from New or Open the gate (rule 42); already Closed: no-op | as T5 with audit `closed` | `closed`, `status_changed`; no recipient | staff and requester 403 "only admins can close tickets"; 400 `bad_request` from the gate |
| T7 | Resolved -> Closed | auto-close sweep (`AutoClose` -> `close`) | system actor | listed: Resolved, `resolved_at` before now minus the window, `closed_at` null; on the locked row: still Resolved and still before the cutoff | as T6, with no user in the history row or the audit entry | `closed`, `status_changed`; no actor, no recipient | none: a ticket that no longer qualifies is skipped |
| T8 | Resolved -> reopen target (New or Open) | `POST /tickets/{id}/replies`, MCP `add_reply` (`AddReply`); `POST /guest/replies` (`AddGuestReply`); a copy's reply (`AddCopyReplyByLink`, or signed in as a copy) | the reporting account holder; a copy recipient at a tier that may reply; the guest | the reply is judged by its persona (rule 17); on the requester side (rule 16); now not after `resolved_at` + window; target id not nil; on the locked row: not Closed and still inside the window; reopen only when the locked row is still Resolved | reply; audit `reply_added`; then row (see rule 22); history; audit `reopened`; reopen bump and SLA restart | `reopened`, `status_changed`, `priority_changed` (first reopen, if it moved), `replied` | 409 `reopen_window_closed`; 400 `bad_request` (no target); signed-in requester or copy 409 `ticket_closed` on a Closed ticket; a read-only copy 403 `forbidden`; guest 404; 429 `rate_limited` over the requester's hourly reply budget (rule 45) |
| T9 | Resolved -> New or Open | same doors as T1 | staff, admin | as T1 | as T1, plus the reopen writes (rule 22) and audit `reopened` beside `status_changed` | `reopened`, `status_changed`, `priority_changed` (first reopen, if it moved) | as T1 |
| T10 | Resolved -> Resolved | `POST /resolve` with different notes | staff, admin | notes differ from the stored ones | `resolution_notes`; `resolved_at` kept; history Resolved -> Resolved; audit `resolved`; after commit `RecordResolved` | `resolved` only | identical notes: no-op, 200 |
| T11 | Closed -> New or Open | same doors as T1 | staff or admin, as the policy allows | target exists and role (`statusFor`, before the transaction); on the locked row: the policy gate first (the ticket is Closed and the target is not Closed), then target active or already held | as T9, with `forced_reopen` and `closed_reopen_policy` in both audit entries | `reopened`, `status_changed`, `priority_changed` (first reopen, if it moved) | requester 403; staff or admin refused by the policy 409 `ticket_closed`, even when the target is inactive (the gate runs first); an admitted actor moving to an inactive target 409 `status_inactive` |
| T12 | Closed -> reopen target | `POST /tickets/{id}/reopen` (`Reopen`) | staff or admin, as the policy allows | role is not user; ticket Closed (unlocked read); target id not nil; target exists; on the locked row: still Closed, then the policy gate | as T9 but the only status audit entry is `reopened`, with `forced_reopen` and `closed_reopen_policy` | `reopened`, `status_changed`, `priority_changed` (first reopen, if it moved) | requester 403 "users cannot directly reopen tickets"; not Closed 409 `ticket_not_closed`; policy 409 `ticket_closed` |
| T13 | Closed -> Resolved | same doors as T1; `POST /resolve`; resolve as duplicate | staff or admin, as the policy allows | as T1, T3 or T4; on the locked row the policy gate is the first test, before the no-op test of T10 and before the target-active test. For T4 the `duplicate_of` link is written first in the same transaction and is rolled back by a refusal (edge case 11) | `resolved_at` = now, `closed_at` = null; not a reopen; `forced_reopen` and `closed_reopen_policy` in the `status_changed` or `resolved` entry; after commit `RecordResolved` | `resolved`, `status_changed` | requester 403; policy 409 `ticket_closed` |
| T14 | X -> X (same status) | same doors as T1 | as T1 | as T1 | nothing is written (no row, history or audit); for Resolved or Closed, `RecordResolved` after commit, which fills a missing SLA resolution | none about status | as T1 |

Every row but T14 also sets `updated_at` and keeps the SLA pause fields in step (rule 21).
T14 records nothing (spec: DESIGN.md, section "The event").

## Rules

### Who may move a ticket

1. A ticket is created in New, and its first history row has no previous status. (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestCreate_TrimsSubjectAndRecordsOpening)
2. A status change by PATCH or by MCP `update_ticket_status` checks the target and the role before the transaction: the target status must exist (`getStatusByID`, `ErrStatusNotFound`, 404), and `CanTransitionStatus` refuses every move by the user role and a move into Closed by anyone but an administrator (`ErrForbidden`, 403). (src: backend/internal/domain/ticket/service.go#Service.statusFor) (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus) (spec: DESIGN.md, section "Ticket Lifecycle") (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestUpdateStatus_Authorisation) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestUpdateStatus_UnknownStatusIsRefused)
3. `CanTransitionStatus` names no source status: any staff or admin may move a ticket from any open or Resolved status to any other status the role may set. The only source-dependent rules are the Closed gate (rule 9) and the inactive-target rule (rule 4). (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus) (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx)
4. A move into an inactive status is refused for every role with `ErrStatusInactive` (409 `status_inactive`), decided on the locked row; a ticket that already holds the inactive status may be sent it again and may leave it. (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (test: backend/internal/server/handler_admin_responses_test.go#TestInactiveStatus_RefusesMovesInForEveryRoleAndLetsTicketsOut)
5. Resolve and resolve-as-duplicate ask `CanTransitionStatus` for Resolved, so a requester is refused with `ErrForbidden` (403) before anything is read. Resolve-as-duplicate then asks the capability `ticket.links.write`, then refuses a self link (400 `cannot_link_self`). (src: backend/internal/domain/ticket/service.go#Service.Resolve) (src: backend/internal/domain/ticket/service.go#Service.ResolveAsDuplicate) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestResolve_UserMayNotResolve) (test: backend/internal/domain/ticket/service_atomic_test.go#TestResolveAsDuplicate_SelfLinkRefused) (test: backend/internal/server/handler_ticket_assign_authz_test.go#TestReportingUser_ResolveIsForbiddenNotServerError)
6. `Service.Close` does not ask `CanTransitionStatus` and does not ask the resolve gate (rule 42); the close route asks the capability `ticket.close` first, whose cell admits only administrators, and refuses everyone else with 403 "only admins can close tickets". It then calls `Service.CloseAs`, which asks the resolve gate and then `Close`. The actor passed is for attribution only. (src: backend/internal/domain/ticket/service.go#Service.Close) (src: backend/internal/domain/ticket/service.go#Service.CloseAs) (src: backend/internal/server/handler_tickets.go#Server.handleCloseTicket) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_BypassesTransitionRules) (test: backend/internal/server/handler_closed_readonly_test.go#TestReporter_EveryWriteIsRefusedOnTheirClosedTicket) See [[adr-0002-close-skips-transition-check]].
7. A requester moves a ticket only by replying to it while it is Resolved (rule 16); a requester has no status route, no resolve, no close and no reopen. Over MCP `update_ticket_status` asks the capability `ticket.status` first, and the requester's cell refuses with "you do not have permission to perform this action". (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus) (src: backend/internal/mcp/server.go#Server.handleUpdateTicketStatus) (test: backend/internal/server/handler_closed_mcp_test.go#TestMCP_ClosedIsReadOnlyForRequestersAndTerminalForEveryone)
8. The actor's role and id come from one of two sources, by door. (a) Built from the viewer by `ticket.ActorOf`: the REST reply door (`Server.AddReply`, route `POST /tickets/{id}/replies`, which also reads the Idempotency-Key and charges the requester's hourly reply budget, rules 44 and 45), the REST follow-up door (`Server.CreateFollowUp`), and the MCP tools `update_ticket_status` and `assign_ticket`. `ActorOf` maps an administrator viewer to the admin role, staff to staff, and a requester viewer (including a session that is not fully signed in) to the user role, and refuses a viewer with no user id (`ErrNoUserIdentity` on the doors; the MCP tools answer with their own sentence). A copy recipient's viewer also sets the actor's copy row and tier (`CCID`, `CCTier`), so the copy's reply is judged as a copy (rule 17) (src: backend/internal/domain/ticket/actor.go#ActorOf). MCP `add_reply` and `create_follow_up` reach the same two doors. (b) Built from the middleware actor (`authmw.GetActor`) as `ticket.Actor{UserID: &a.UserID, Role: a.Role}` after `Server.requireUserIdentity` has passed: the REST handlers `handleUpdateTicket` (PATCH, status and other fields), `handleResolveTicket`, `handleReopenTicket`, `handleCloseTicket` and `handleAddLink`. `requireUserIdentity` answers 403 `user_identity_required` for a credential with no user behind it. `handleRemoveLink` builds the actor from the same middleware actor, with the user id only when one is present, and makes no status write. The guest doors act as `Actor{Role: RoleUser}` with no user id. In both sources the outcome is the same for a session not fully signed in, because `RequireMFA` on the ticket router refuses it before any of these handlers runs. An API key or OAuth client acts with the role of the account behind it and, on POST and PATCH, needs the `tickets:write` scope. (src: backend/internal/domain/ticket/actor.go#ActorOf) (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/mcp/server.go#Server.handleUpdateTicketStatus) (src: backend/internal/mcp/server.go#Server.handleAssignTicket) (src: backend/internal/server/handler_tickets.go#Server.requireUserIdentity) (src: backend/internal/server/handler_tickets.go#Server.handleUpdateTicket) (src: backend/internal/server/handler_tickets.go#Server.handleReopenTicket) (src: backend/internal/middleware/auth.go#RequireResource) (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_OverREST)

### Closed is terminal

9. Every move out of Closed asks one predicate, `CanForceReopen(policy, role)`, through `Service.forceReopenGate`, after the ticket's row lock is taken: a status change to any status other than Closed (`updateStatusInTx`), Resolve and resolve-as-duplicate (`resolveInTx`, before its no-op test), and `Reopen`. (src: backend/internal/domain/ticket/service.go#Service.forceReopenGate) (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (src: backend/internal/domain/ticket/service.go#Service.resolveInTx) (src: backend/internal/domain/ticket/service.go#Service.Reopen) (spec: DESIGN.md, section "Closed is terminal and read-only") (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_Matrix)
10. `CanForceReopen` is true for `admin` with the admin role, and for `staff_admin` with the admin or staff role; it is false for the user role in every mode, and false for `off`, an empty value and any other string. (src: backend/internal/domain/ticket/ticket.go#CanForceReopen) (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestCanForceReopen)
11. The policy is read on each decision, after the lock, through a function the server wires to `admin.Service.ClosedReopenPolicy`; that reader returns `off` for an unset, unreadable or unrecognised value, and a service with no reader wired reads `off`. A setting flipped while a request waited for the lock is the one that applies. (src: backend/internal/domain/ticket/service.go#Service.SetClosedReopenPolicy) (src: backend/internal/domain/admin/service.go#Service.ClosedReopenPolicy) (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_APolicyFlippedToOffBeforeTheLockIsRefused) (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_AnUnwiredPolicyIsOff) (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_DefaultsToOffAndAnUnrecognisedStoredValueIsOff)
12. A refusal by the policy is a `*ReopenRefusedError`, which `errors.Is` matches as `ErrClosed`; REST answers 409 `ticket_closed` with its text: "reopening closed tickets is restricted to administrators on this instance; ask an administrator, or create a follow-up ticket instead" under `admin`, and "reopening closed tickets is disabled on this instance; create a follow-up ticket instead" otherwise. MCP returns the same text as a tool error. (src: backend/internal/domain/ticket/ticket.go#ReopenRefusedError) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/mcp/server.go#storeErr) (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_RefusalSaysWhy) (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_OverMCP)
13. A requester never reaches the policy: status change, resolve and resolve-as-duplicate refuse the user role by `CanTransitionStatus`, and `Reopen` refuses it first with `ErrForbidden`; the REST reopen route refuses it earlier still, by the capability `ticket.reopen_closed`, with 403 "users cannot directly reopen tickets". (src: backend/internal/domain/ticket/service.go#Service.Reopen) (src: backend/internal/server/handler_tickets.go#Server.handleReopenTicket) (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_Matrix) (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_OverREST)
14. On a Closed ticket the refusal depends on who asks. A guest's write routes (reply, upload) resolve the link through `GuestLinkForWrite`, which answers a Closed ticket as a link that does not exist, so the guest gets the generic 404, byte-identical to a bad link; a guest write that raced past it and meets `ErrClosed` in the service is mapped to the same 404 by `guestWriteError`. A signed-in requester's or copy recipient's reply or upload is refused 409 `ticket_closed` (the lock check of rule 19 gives the same answer for either; a copy at the read tier is refused 403 `forbidden` first, rule 17); a requester's status change, resolve, close and reopen are 403. A copy's own link on a Closed ticket is not covered by this rule; [[copy-recipients]] states its answer. Staff and administrators get 409 `ticket_closed` for a way out of Closed the policy refuses, and keep replying, internal notes, uploads, assignment and links. (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestLinkForWrite) (src: backend/internal/server/handler_guest.go#guestWriteError) (src: backend/internal/domain/ticket/ticket.go#closedRefusal) (spec: DESIGN.md, section "Closed is terminal and read-only") (test: backend/internal/server/handler_closed_readonly_test.go#TestGuest_EveryWriteRouteRefusesAClosedTicketWithTheGenericNotFound) (test: backend/internal/server/handler_guest_write_error_test.go#TestGuestWriteError_ClosedIsTheGenericNotFound) (test: backend/internal/server/handler_closed_readonly_test.go#TestReporter_EveryWriteIsRefusedOnTheirClosedTicket) (test: backend/internal/server/handler_closed_readonly_test.go#TestClosedIsTerminalOverREST)
15. A priority change or a reclassification on a Resolved or Closed ticket is refused 409 `ticket_closed` for every role, checked early by `ValidatePatch` and again on the locked row; a PATCH that moves the ticket to an open status in the same request passes, because the status step runs first. (src: backend/internal/domain/ticket/service.go#Service.ValidatePatch) (src: backend/internal/domain/ticket/service.go#Service.changePriorityLocked) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_ResolvedAndClosedAreRefused) (test: backend/internal/domain/ticket/reclassify_sla_test.go#TestReclassify_ARequestThatReopensAndReclassifiesIsAllowed) Detail in [[ticket-model-and-statuses]].

### The reopen window and the reply that reopens

16. A reply reopens the ticket only when the actor is on the requester side of it (`Actor.RequesterSide`: the reporting account holder, a guest, or a copy recipient whatever its role) and the ticket's status, on the locked row, is Resolved. A copy's reply reopens under the same rule as a requester's. A staff or admin reply never changes the status, on any ticket. (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/actor.go#Actor.RequesterSide) (test: backend/internal/domain/ticket/service_reply_test.go#TestAddReply_SucceedsAndReopens) (test: backend/internal/domain/ticket/requester_side_test.go#TestReply_CCReopensUnderRequesterRule) (test: backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_StaffKeepTheirOtherActions)
17. Before the transaction, a signed-in reply (and upload) is checked by `CanAccessUpdate`, as the persona the actor reaches the ticket as (`replyAccess`): a reporter is judged by the lifecycle rule, a copy by its tier (a copy at the read tier is refused with `ErrForbidden` before the lifecycle rule runs), and staff and administrators pass with no check. A guest's reply is checked by `CanGuestUpdate`, which skips ownership because the link already names the ticket; `AddGuestReply` supplies that check. Both then apply `lifecycleAllowsReply`: Closed is `ErrClosed`; Resolved with no `resolved_at` is `ErrReopenWindowClosed`; Resolved when the current time is after `resolved_at` plus `reopen_window_days` calendar days (`AddDate`) is `ErrReopenWindowClosed` (409 `reopen_window_closed`). (src: backend/internal/domain/ticket/service.go#replyAccess) (src: backend/internal/domain/ticket/ticket.go#CanAccessUpdate) (src: backend/internal/domain/ticket/ticket.go#CanGuestUpdate) (src: backend/internal/domain/ticket/ticket.go#lifecycleAllowsReply) (src: backend/internal/domain/ticket/service.go#Service.AddGuestReply) (spec: DESIGN.md, section "Ticket Lifecycle") (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestReply_ObeysTheLifecycleItDidNotAuthor) (test: backend/internal/domain/ticket/requester_side_test.go#TestCanAccessUpdate_Table) (test: backend/internal/server/handler_closed_readonly_test.go#TestReporter_ResolvedReopensInsideTheWindowAndNotOutsideIt)
18. A window of 0 days means no reopen: any reply after the resolution instant is refused, and the ticket is closed on the next sweep. (src: backend/internal/domain/ticket/ticket.go#lifecycleAllowsReply) (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (test: backend/internal/server/handler_closed_readonly_test.go#TestReporter_ResolvedReopensInsideTheWindowAndNotOutsideIt) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_WindowOfZeroClosesOnFirstSweep)
19. Inside the transaction a reply from the requester role (a user-role actor, which includes a guest, or a copy recipient: `requesterRole`) takes the ticket's row lock and is refused with `ErrClosed` if the locked row is Closed, so a close that committed between the check and the insert refuses the reply and writes nothing; staff replies take no lock and are not refused. (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed) The lock check runs the whole lifecycle rule (`lifecycleAllowsReply`) on the locked row, so a Resolved ticket whose window has passed, or that has no `resolved_at`, is also refused `ErrReopenWindowClosed` under the lock. If the locked row is no longer the status the reply was checked against but is not Closed, and is still inside the window, the reply is written and the reopen is dropped. (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed) (src: backend/internal/domain/ticket/service.go#Service.addReply) (test: backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_AReplyRacingTheCloseIsRefusedAndReopensNothing) (test: backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_AGuestReplyRacingTheCloseIsRefused) (test: backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_ResolvedPastWindowRefused_Reply)
20. The reopen target is resolved by the server, not the domain: `reopenTargetStatusID` returns the id of the status whose name equals `reopen_target_status_name` when that status is active and is neither Resolved nor Closed, and otherwise the id of New (a missing name, a name of Resolved or Closed stored before the settings route refused it, and an inactive status all log a warning); the settings route refuses a `reopen_target_status_name` of `Resolved` or `Closed` with 400 `invalid_reopen_target` (an unknown or inactive name is still saved and reads as New); a failure to list statuses is returned as an error, not as New. The reply doors, the guest reply door and `POST /reopen` all use it. A nil target id reaching the domain is refused 400 `bad_request` ("no valid reopen target status is configured") before anything is written. (src: backend/internal/server/handler_tickets.go#Server.reopenTargetStatusID) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/service.go#Service.Reopen) (test: backend/internal/server/handler_reopen_target_inactive_test.go#TestReopenTarget_InactiveFallsBackToNew_OnEveryPath) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestReopenPaths_RejectAnUnusableTargetBeforeWriting)

### What every move stamps

21. Every door that changes a status applies `applyStatusTimestamps` to the locked row: into Resolved, `resolved_at` is set to now unless the ticket was already Resolved with a `resolved_at`, and `closed_at` is cleared; into Closed, `closed_at` is set to now only when it is null and `resolved_at` is kept; into any other status, both are cleared. Independently, entering the status named Pending sets `pending_since` when it is null, and leaving it adds the whole seconds since `pending_since` to `sla_paused_seconds` (a negative interval adds nothing) and clears `pending_since`. `updated_at` is set to now. (src: backend/internal/domain/ticket/service.go#applyStatusTimestamps) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestUpdateStatus_MaintainsResolvedAndClosedTimestamps) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestStatusTransitions_MaintainSLAPause)
22. A reopen, by any door, increments `reopen_count` (never reset), sets `last_reopened_at` to now and `paused_seconds_at_last_reopen` to the Pending total at that instant, in the same write as the status. (src: backend/internal/domain/ticket/service.go#markReopened) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_EveryDoorStampsTheRestartPoint)
23. After its status write, a reopen raises the priority one level (low, medium, high, critical; critical stays) only when `reopen_count` was 0 before it, and writes `priority_changed` with reason `reopened` only when the priority moved. A PATCH that reopens and also sends a priority applies the bump first and the sent priority last. (src: backend/internal/domain/ticket/service.go#Service.finishReopenInTx) (src: backend/internal/domain/ticket/ticket.go#Priority.Raised) (spec: DESIGN.md, section "Ticket Lifecycle") (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_OnlyTheFirstReopenBumpsThePriority) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_CriticalStaysCritical)
24. Moves between finished statuses (Resolved to Closed, Closed to Resolved) and moves between open statuses are not reopens: no count, no bump, no SLA restart, no `reopened` entry, no `ticket.reopened`. (src: backend/internal/domain/ticket/service.go#Service.isReopen) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_OtherStatusMovesAreNotReopens) That test covers open to open, open to Resolved and Resolved to Closed. No test pins the Closed to Resolved case: the code answers it through `isReopen`, which is false for it, but no test asserts it.
25. Resolve writes `resolution_notes` (the text sent, possibly empty); a status change and a reopen leave `resolution_notes` as they were. Resolving an already-Resolved ticket with notes equal to the stored ones is a no-op (no write, no history, no audit, no event, no SLA call); with different notes it is a real re-resolve that keeps the original `resolved_at`. Notes longer than 50,000 bytes are refused at both resolve doors (`400 bad_request`). (`TestResolutionNotes_LengthLimit` in api_rules_test.go, not yet at verified_at.) Resolve-as-duplicate skips the resolve only when the source is Resolved, the identical `duplicate_of` link already existed and the notes (after the default) match. (src: backend/internal/domain/ticket/service.go#Service.resolveInTx) (src: backend/internal/domain/ticket/service.go#resolutionNotesMatch) (test: backend/internal/domain/ticket/resolve_idempotency_test.go#TestResolve_DoubleSubmitIsIdempotent) (test: backend/internal/domain/ticket/resolve_idempotency_test.go#TestResolve_DifferentNotesUpdateOnReResolve) (test: backend/internal/domain/ticket/resolve_idempotency_test.go#TestResolveAsDuplicate_DoubleSubmitIsIdempotent)
26. Every status write inserts one `ticket_status_history` row (from, to, `changed_by_user_id` = the actor's id, null for the system actor, `created_at` = the application's time) in the same transaction; the status change, Resolve, `close`, `Reopen` and the reopening reply all write through one function, `Service.moveStatus`. `close` writes nothing for a ticket already Closed. (src: backend/internal/domain/ticket/service.go#statusHistoryEntry) (src: backend/internal/domain/ticket/service.go#Service.close) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_AttributesAndAuditsTheActor) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_IsIdempotent)

### Close and auto-close

27. `Close(ticket, actor)` and `AutoClose(days)` share the unexported `close`. `Close` passes no eligibility test, so it closes from any status; in non-test code it is called only by `CloseAs`, which only the close route calls, with the administrator as actor. `AutoClose` is called only by the sweep: it computes the cutoff once as now minus the window in calendar days, lists the candidates with `ListResolvedTicketsBefore` (status Resolved, `resolved_at` not null and before the cutoff, `closed_at` null, oldest first, ties by id) a page of 500 at a time, each page after the last row of the one before, until a page comes back short, and closes each in its own transaction as `SystemActor`. (src: backend/internal/domain/ticket/service.go#Service.Close) (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (src: backend/queries/tickets.sql:158) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_ResolvedPastWindowCloses) (test: backend/internal/domain/ticket/autoclose_drain_test.go#TestAutoClose_ClosesTheWholeBacklogInOneCall) (test: backend/internal/domain/ticket/autoclose_drain_test.go#TestAutoClose_ATicketThatCannotCloseDoesNotStopTheRest) (test: backend/internal/database/autoclose_resolved_before_test.go#TestTicketStore_ListResolvedBefore_PagesThroughTiesByCursor) (test: backend/internal/database/autoclose_resolved_before_test.go#TestTicketStore_ListResolvedBefore_ExcludesWrongStatus)
28. On the locked row the sweep re-checks that the ticket is still Resolved with a `resolved_at` before the cutoff; a ticket that fails is skipped with no write, no history row and no event, as is a ticket already Closed. A failure on one ticket is collected, the rest are still closed, and the call returns the number closed and the joined errors. (src: backend/internal/domain/ticket/service.go#Service.close) (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_SkipsTicketReopenedAfterListing) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_ErrorsAreAccumulated) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_SecondSweepLeavesClosedTicketAlone)
29. The sweep runs in a goroutine started by the server's `run`, on a 5-minute ticker (the first tick 5 minutes after start), reads `reopen_window_days` afresh on each tick, calls `AutoClose`, which drains every eligible ticket in the tick, logs a failure as a warning and a non-zero count as information, closes nothing on a tick where the window cannot be read (a warning), and stops when the scheduler context ends. The goroutine runs on the scheduler context, which carries the audit provenance door `system` ([[data-audit]]). (src: backend/cmd/server/main.go#run) (src: backend/internal/domain/ticket/status.go#autoClosePage) (src: backend/cmd/server/main.go#schedulerContext) (spec: DESIGN.md, section "Ticket Lifecycle")
   `TestRun_StartsEveryBackgroundJob` pins that `run` starts the sweep on a 5-minute ticker.
   > [!question] No test pins the page size passed.
30. Closing tells no one directly: neither `close` nor a status change into Closed sets a recipient or a guest link on the event, and neither rotates nor revokes the guest's links, so the last link mailed still reads the ticket until it expires. (src: backend/internal/domain/ticket/service.go#Service.close) (src: backend/internal/domain/ticket/guesttoken.go#guestNotifyTarget) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ClosingByStatusTellsNobody) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_AutoCloseKeepsTheLinkForReading) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ClosedIsReadableAndNeverWritable)

### Force-reopen by POST /reopen

31. `Reopen` refuses the user role (`ErrForbidden`), then reads the ticket without a lock and refuses one that is not Closed (`ErrNotClosed`, 409 `ticket_not_closed`) before the policy is read, then refuses a nil target (400) and reads the target status; under the lock it refuses a ticket that is no longer Closed (`ErrNotClosed`) and only then asks the policy gate. It does not check that the target is active or open; the server's target resolution does (rule 20). (src: backend/internal/domain/ticket/service.go#Service.Reopen) (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_Preconditions)
32. A successful `Reopen` writes the row, one history row, and one audit entry `reopened` whose "after" carries `forced_reopen: true` and the policy; a status change or resolve out of Closed writes the same two keys into its `status_changed` (and `reopened`) or `resolved` entry. (src: backend/internal/domain/ticket/service.go#forcedAudit) (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_IsRecordedAsForced) (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_StatusChangeAndResolveAreAuditedAsForced)

### Events, notifications and SLA hooks

33. Each lifecycle transaction raises into one collector, and the collector merges everything raised for one ticket into one event whose kinds are ordered by `KindOrder` (created, reopened, resolved, closed, status_changed, assigned, priority_changed, classified, replied, note_added, linked, and the rest); the outbox rows are written in the same transaction, so a refused or rolled-back move announces nothing. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (src: backend/internal/domain/ticket/store.go#Atomic) (test: backend/internal/domain/ticket/one_event_test.go#TestOneChange_OneEvent) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_ARefusedReopenChangesNothing) See [[events-and-outbox]].
34. A status move carries `ticket.status_changed`, plus `ticket.resolved` into Resolved, `ticket.closed` into Closed, and `ticket.reopened` from a finished to an open status, whichever door made it; a move to the status the ticket already has carries no status kind. The one exception is the Resolve button on an already-Resolved ticket with new notes, which carries `ticket.resolved` alone. (src: backend/internal/domain/ticket/events.go#Service.statusKinds) (src: backend/internal/domain/ticket/service.go#Service.resolveInTx) (test: backend/internal/domain/ticket/one_event_test.go#TestSameStatus_AnnouncesNothingAboutStatus) (test: backend/internal/domain/ticket/one_event_test.go#TestSameResolved_IsNotAStatusMoveAtAnyDoorButTheResolveButton)
35. A reply that reopens is one event carrying the reopen's kinds and `ticket.replied`, marked as from the requester; its recipient is the reply's (the address the reply is mailed to), not a status mail of its own. (src: backend/internal/domain/ticket/service.go#Service.addReply) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_AReplyThatReopensIsOneEventCarryingBothKinds)
36. Lifecycle mail to the requester goes to guests only: a status change (except into Closed), Resolve and `Reopen` set the guest's address as the recipient and ask for a guest link issued at send time; an account holder gets no lifecycle mail. Staff mail is derived later: an event carrying `ticket.reopened` is queued for the email channel, and the outbox worker's staff fan-out decides which staff are mailed; the tests below show the assignee mailed for each reopen door. (src: backend/internal/domain/ticket/guesttoken.go#guestRecipient) (src: backend/internal/domain/notification/channels.go#Event.MailsStaff) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_OtherStatusChangesStillNotify) (test: backend/internal/server/handler_staff_reopen_email_test.go#TestStaffReopenEmail_AStatusChangeOutOfResolved) (test: backend/internal/server/handler_staff_reopen_email_test.go#TestStaffReopenEmail_AForceReopenOfAClosedTicket) Who receives staff mail is in [[notifications-and-email]].
37. Every reopen restarts the SLA inside its transaction: the current record, if any, is superseded and a new one starts now with no met or breach facts, on the policy that matches the ticket's priority and category after the bump; when no policy matches, the current record (if any) is superseded and none starts; with SLA tracking off no SLA row is written. `sla_restarted` is written only when a record was superseded, so a reopen that starts a ticket's first record writes none. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARestart) (src: backend/internal/domain/ticket/service.go#Service.rematchSLA) (src: backend/internal/domain/ticket/service.go#Service.changePriorityInTx) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_SLAOffStillFlagsAndBumps) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_StartingAFirstClockWritesNoSLARestarted)
38. After a committed move into Resolved or Closed (status change, Resolve, resolve-as-duplicate, `close`), the service calls `RecordResolved` with the ticket's `resolved_at` when it has one and now otherwise; the call is outside the transaction and its error is discarded. It does not end with the request: a client that disconnects does not stop it, and it is given 10 seconds. A no-op resolve and a skipped or already-Closed close make no call. `Reopen` and the reply reopen make none. (src: backend/internal/domain/ticket/service.go#Service.recordResolvedAfterStatus) (src: backend/internal/domain/ticket/service.go#resolutionInstant) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestUpdateStatus_RecordsSLAForClosedToo) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_RecordsSLAAtTheOriginalResolvedInstant) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestResolve_ReResolvePreservesOriginalSLAInstant)
39. Every audit entry of a move is written through the transaction's audit store, with entity type `ticket`, the actor's id (null for the system actor and for a guest), and "before" and "after" maps holding the ticket's `id`, `status_id`, `priority` and `subject`; an audit write that fails rolls the whole move back. (src: backend/internal/domain/ticket/service.go#ticketMap) (src: backend/internal/domain/ticket/service.go#auditEntry) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_AnAuditFailureRollsEverythingBack) (test: backend/internal/domain/ticket/service_atomic_test.go#TestUpdateStatus_AuditFailureLeavesTheStatusAlone)
40. A restricted session (the account holds a second factor that the session has not proved, `auth.Restricted`) is refused every staff route in the REST table below, and every MCP tool, with `403 mfa_cleanup_required` before the checks in rules 1 to 39 run. The cleanup gate sits ahead of routing in `Server.buildRouter`, and ahead of the MCP tools in `Server.ProtectMCP`. The guest route `POST /api/v1/guest/replies` is on the cleanup allow list, so the gate admits it and the guest token decides. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession)

### A commit whose outcome is unknown

41. A COMMIT that fails after the transaction body succeeded is reported as `ErrCommitUnknown`: the transaction may have gone through. A ticket create, a reply or a status write that gets this error answers 500 with code `outcome_unknown` and the text "the change may have been saved; check before trying again". It is not `internal_error`, so a client does not repeat it blindly. A create or a reply sent with an Idempotency-Key (rule 44) is the exception that makes a repeat safe: the key is written in the same transaction as the change, so the repeat finds the key if the change committed and makes a new one if it did not. The transaction is rerun only on a deadlock or serialization conflict (SQLSTATE 40P01 or 40001, `dbretry`). Whether a 40001 raised by the COMMIT itself is rerun is not pinned by any test: the commit error is wrapped with `ErrCommitUnknown` and then tested by `dbretry` as well. (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (src: backend/internal/domain/ticket/store.go#ErrCommitUnknown) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown) (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_AfterOutcomeUnknownTheRetryIsSafe)

> [!question] `respond.go` says that after an `ErrCommitUnknown` "the caller must look before repeating", and `runOnce` says the COMMIT "may have gone through". `dbretry.IsRetryable` matches a `*pgconn.PgError` with SQLSTATE 40001 or 40P01 anywhere in the error chain (`errors.As`), and `runOnce` wraps the COMMIT error so that it still matches, so `dbretry.Do` reruns an attempt whose COMMIT raised 40001 without a look at the outcome. No test pins that case. Which is meant? (src: backend/internal/server/respond.go#handleError) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (src: backend/internal/database/dbretry/dbretry.go#IsRetryable) (src: backend/internal/database/dbretry/dbretry.go#Do)

### The resolve gate, the first resolve, and the reply door's key and budget

42. A person's move of a ticket out of an open status (any status that is neither Resolved nor Closed) into Resolved or Closed is refused with 400 `bad_request` while an active custom field that the ticket's place marks required to resolve (`required_to_resolve`, set on the assignment of the field to a category, type or item; the most specific place wins) holds no value (empty, or only spaces). The message names each missing field in the order the form lists them: `custom field "X" is required to resolve this ticket`, or `custom fields are required to resolve this ticket: "X", "Y"`. The gate (`Service.gateResolve`) is asked before the transaction, after the role check, by `UpdateStatus` (MCP `update_ticket_status`), `Update` (PATCH with `status_id`, so an assignment in the same request is not applied either), `Resolve` (after the notes text check) and `CloseAs` (the close route). It is not asked for a move between open statuses, from Resolved to Closed, out of Closed (a reopen), to the status the ticket already holds, for a ticket that is already finished, by `ResolveAsDuplicate` (the duplicate's work lives on the other ticket), by `Close` itself, or by `AutoClose` (the scheduler has no actor). A requester never reaches it, because the role refusal comes first and so no refusal tells a requester which field is required. A value cleared between the check and the move lets one ticket through, which is accepted. With no gate wired, nothing is gated. (src: backend/internal/domain/ticket/service.go#Service.gateResolve) (src: backend/internal/domain/ticket/service.go#Service.SetResolveGate) (src: backend/internal/domain/customfield/service.go#Service.CheckToResolve) (src: backend/internal/domain/customfield/service.go#Service.MissingToResolve) (src: backend/internal/server/server.go#New) (spec: DESIGN.md, section "Ticket Lifecycle") (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_UpdateStatusIntoResolvedAndClosedFromOpen) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_MovesThatAreNotGated) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_ARequesterIsRefusedBeforeItIsAsked) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_CloseAndAutoCloseAreNotGated) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_REST) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_MCP)
43. A ticket has been resolved once when it is Resolved or Closed now, or was and has been reopened since: `Ticket.EverResolved` is `resolved_at` set, or `closed_at` set, or `reopen_count` above 0. A reopen clears `resolved_at` and `closed_at` and never `reopen_count`, and every door that moves a ticket out of Resolved or Closed counts the reopen, so the three columns are the whole answer and nothing more is stored. A custom field locked once resolved stays an administrator's alone from the first resolve on, through any number of reopens (see [[custom-fields]]). (src: backend/internal/domain/ticket/ticket.go#Ticket.EverResolved) (test: backend/internal/domain/ticket/ever_resolved_test.go#TestTicket_EverResolved)
44. A reply sent with an `Idempotency-Key` (REST header, or MCP `add_reply` argument `idempotency_key`; 1 to 128 visible ASCII characters, otherwise REST answers 400 `invalid_idempotency_key` before the body is read and MCP refuses in the same words as a tool error before it looks the ticket up) is made once. The reply door looks the key up, for a caller with an account, after `ShapeReply` and before any body rule or budget charge: a key held for this same request (same scope, same ticket, same decoded body, whatever the order and spacing the client wrote) answers with the reply it made, as it is now and shaped for the viewer, with `201` and the header `Idempotent-Replayed: true` (MCP: `replayed: true` in the result), and writes, audits, announces and mails nothing and spends no budget; a key held for a different request is 422 `idempotency_key_reused`; a new key is claimed as the first statement of the reply's transaction (`AddReply`), before the closed re-check, the reply and the reopen, so the key exists exactly when the reply does. A duplicate that arrives while the first is still running waits on its row and then replays it, and a key taken between the lookup and the claim is looked up again. A key is per account, scope (`tickets.reply` for REST, `mcp.add_reply` for MCP) and value, so another account's use of the same value is its own. The replay refuses (404) a reply the caller can no longer open. A key is kept for at least 24 hours (`IdempotencyKeyTTL`) and the hourly housekeeping removes older ones. The guest reply door does not read the header. A reply is replayed only while the caller may still read it (an internal note the caller can no longer read is 404). (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/doors.go#Server.lookupKey) (src: backend/internal/server/doors.go#Server.replayReply) (src: backend/internal/server/doors.go#readIdempotencyKey) (src: backend/internal/domain/ticket/service.go#Service.AddReply) (src: backend/internal/domain/ticket/idempotency.go#claim) (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (src: backend/internal/database/ticketstore/idempotency.go#Store.ClaimIdempotencyKey) (src: backend/queries/idempotency_keys.sql:9) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:19) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplyTwiceMakesOneReply) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_DifferentBodyIs422) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplyKeyOnAnotherTicketIs422) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ConcurrentDuplicateRepliesMakeOneReply) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_MalformedIs400BeforeTheBody) (test: backend/internal/server/mcp_idempotency_test.go#TestAddReplyTool_IdempotencyKeyReplaysAndReusedIsRefused)
45. A reply by a ticket's own signed-in requester (not staff, not a copy) is charged one unit of that ticket's hourly budget `requester-reply`, 20 an hour, shared by REST and MCP (key: the ticket's id, in the `requester-reply` limiter). The door charges it after the shape, the body rules and the identity check and before anything is stored, so a refused reply spends nothing and a replay (rule 44) spends nothing. Over the budget the answer is 429 `rate_limited` with `Retry-After` (MCP gets the words through `Refusal`), and the reply is not stored. Staff and copies are not charged it (a copy has its own hourly budget, [[copy-recipients]] rule 76), and a guest's own link has `guest-reply` (see [[guest-access]]). (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_IsBudgetedPerTicket) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_RefusedIsNotCharged) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_StaffAreNotCharged) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestMCPAddReply_RequesterSharesTheRESTBudget)

## Edge cases

1. A requester's reply on a Resolved ticket inside the window, raced by an administrator's close that commits first: refused `ErrClosed`, no reply, no reopen, the transaction rolls back. (test: backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_AReplyRacingTheCloseIsRefusedAndReopensNothing)
2. A requester's upload raced by a close: refused `ErrClosed`, no attachment row; the handler removes the stored file when the create fails (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment). An account holder gets 409, a guest the generic 404. (test: backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_AnAttachmentRacingTheCloseIsRefused) (test: backend/internal/server/handler_attachments_race_test.go#TestUpload_AReporterUploadLosingTheRaceToTheCloseIsConflict) (test: backend/internal/server/handler_attachments_race_test.go#TestUpload_AGuestUploadLosingTheRaceToTheCloseIsTheGenericNotFound)
3. A requester's reply on a Resolved ticket that staff moved to an open status between the check and the lock: the reply is written and the ticket is not reopened again (no count, no bump). (src: backend/internal/domain/ticket/service.go#Service.addReply)
   > [!question] No test pins this branch (the locked row is open where the earlier read was Resolved).
4. A Resolved ticket listed by the sweep and reopened before the sweep locks it: skipped, no write. (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_SkipsTicketReopenedAfterListing)
5. A Resolved ticket with no `resolved_at`: a requester's reply is refused `reopen_window_closed`, and the sweep never lists it, so it stays Resolved until staff move it. (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_ResolvedWithNoTimestampIsInvisible) (src: backend/internal/domain/ticket/ticket.go#lifecycleAllowsReply)
6. A legacy row with a stale `resolved_at` that is not in Resolved (open, or Closed): never listed by the sweep. (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_LegacyRowWithWrongStatusNeverListed)
7. A negative window reaching `AutoClose` (only a direct database edit can store one; the settings PATCH refuses it): the cutoff is in the future and every Resolved ticket is closed on the next tick. (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_NegativeWindowBehavesAsZero)
8. More than 500 eligible tickets: the first 500 by `resolved_at` close on one tick; the rest on later ticks. (test: backend/internal/domain/ticket/autoclose_drain_test.go#TestAutoClose_ClosesTheWholeBacklogInOneCall) (test: backend/internal/domain/ticket/autoclose_drain_test.go#TestAutoClose_ATicketThatCannotCloseDoesNotStopTheRest) (test: backend/internal/database/autoclose_resolved_before_test.go#TestTicketStore_ListResolvedBefore_PagesThroughTiesByCursor)
9. The policy is flipped to `off` while a force-reopen waits for the row lock: refused, nothing written. (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_APolicyFlippedToOffBeforeTheLockIsRefused)
10. `POST /reopen` on a ticket that is not Closed, by staff or an admin, under any policy: 409 `ticket_not_closed`, because the not-Closed check comes before the gate. (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_Preconditions)
11. Resolve-as-duplicate of a Closed source with the policy off: refused 409 `ticket_closed`, and the `duplicate_of` link written earlier in the same transaction is rolled back. (test: backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_ResolveDoesNotLeaveIt) (test: backend/internal/server/handler_closed_readonly_test.go#TestClosedIsTerminalOverREST)
12. Closing a ticket that is already Closed through `POST /close`: 200, no write, no history, no event. (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_IsIdempotent)
13. A PATCH that repeats the ticket's current status: nothing is written for the status (no history row, no audit entry, no event); with an assignee in the same request only `ticket.assigned` is announced, and a guest is not mailed. (`TestSameStatus_RecordsNothing` in api_rules_test.go, not yet at verified_at.) (test: backend/internal/domain/ticket/one_event_test.go#TestSameStatus_AnnouncesNothingAboutStatus) (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx)
14. An administrator's PATCH of `status_id` = Closed on a ticket already Closed: nothing is written or announced, as for `POST /close`; `RecordResolved` is still called. (`TestSameStatus_RecordsNothing` in api_rules_test.go, not yet at verified_at.) (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx)
    > [!question] No test pins this.
15. A staff PATCH that repeats `status_id` = Closed on a Closed ticket (for example with an assignee): refused 403 by `CanTransitionStatus`, because staff may not set Closed even when it is the current status; the assignment in the same request is not saved. (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus) (src: backend/internal/domain/ticket/service.go#Service.Update)
    > [!question] No test pins this.
16. A reopen whose target is the status the ticket already has (a misconfigured target of Closed reaching `Reopen`): no status kind is announced; the count, the bump and the SLA restart still run. (test: backend/internal/domain/ticket/one_event_test.go#TestReopen_ToTheSameStatusDoesNotPanicAndAnnouncesNoStatus) (src: backend/internal/domain/ticket/service.go#Service.Reopen)
17. A reopen that fails at any of its audit writes (`reopened`, `priority_changed`, `sla_restarted`): everything rolls back, the flag, the priority, the status and the SLA rows. (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_AnAuditFailureRollsEverythingBack)
18. Leaving Pending under clock skew between replicas: the negative interval adds nothing and the `sla_paused_seconds >= 0` check is not hit. (test: backend/internal/database/sla_pause_clock_skew_test.go#TestUpdateStatus_LeavingPendingUnderClockSkewDoesNotFailTheCheckConstraint)
19. A force-reopened guest ticket is writable again. The reopen mail carries a guest link issued when the mail is sent (rule 36). The cited server test writes through a freshly issued token, not through the mailed link, so the mailed link's own behaviour is not pinned. (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_IsRecordedAsForced) (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_AReopenedGuestTicketIsWritableAgain)
20. A guest reply on a Closed ticket in any policy mode: 404, the ticket stays Closed. (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_GuestsNeverReopen)
21. A requester's reply on a Resolved ticket whose window passes between the check and the lock: refused `ErrReopenWindowClosed` (409 `reopen_window_closed`), no reply, no reopen. Uploads, a guest's included, are refused the same way. (test: backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_ResolvedPastWindowRefused_Reply) (test: backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_ResolvedPastWindowRefused_Attachment) (test: backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_ResolvedPastWindowRefused_GuestAttachment)
22. A PATCH that sends `status_id` Resolved together with an assignment while a field required to resolve is empty: 400 `bad_request`, and the assignment is not applied either, because the gate is asked before the transaction. (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_UpdateIsAllOrNothing) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_REST)
23. An administrator closes a Resolved ticket whose required value was cleared since it was resolved: the close goes through, because a ticket that is already Resolved is not gated. (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_CloseOfAResolvedTicketIsNotHeldToIt)
24. A reply replayed by its Idempotency-Key after the caller lost sight of the ticket (or the ticket was deleted): 404, not the reply. (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayOfATicketTheCallerCanNoLongerOpenIs404) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayOfATicketThatIsGoneIs404)
25. A requester's reply on an open ticket that staff resolved between the check and the lock: the reply is written and the ticket is reopened. (src: backend/internal/domain/ticket/service.go#Service.addReply) (`TestAddReply_AResolveThatCommitsFirstIsReopened` in reply_resolve_race_test.go, not yet at verified_at.)

## Flows

```mermaid
stateDiagram-v2
    [*] --> New : create or follow-up
    New --> Open : staff or admin status change
    Open --> New : staff or admin status change
    Open --> Open : staff or admin status change
    New --> Resolved : staff or admin status change, resolve, resolve as duplicate
    Open --> Resolved : staff or admin status change, resolve, resolve as duplicate
    New --> Closed : admin status change or close
    Open --> Closed : admin status change or close
    Resolved --> New : staff or admin status change; requester, copy or guest reply in window, target New
    Resolved --> Open : staff or admin status change; requester, copy or guest reply in window, target custom
    Resolved --> Resolved : resolve with new notes
    Resolved --> Closed : auto-close sweep, admin status change or close
    Closed --> New : status change or POST reopen, if the policy allows
    Closed --> Open : status change or POST reopen, if the policy allows
    Closed --> Resolved : status change, resolve, resolve as duplicate, if the policy allows
```

Caption: every status move the code allows, between New, Open (any active custom status) and
the two finished statuses. A reply moves a ticket only from Resolved, and only to the reopen
target (New by default). Leaving Closed needs `closed_reopen_policy` to admit the actor's
role, never a requester's. Moves into an inactive status and repeats of the current status
are not drawn. (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus) (src: backend/internal/domain/ticket/ticket.go#CanForceReopen) (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/service.go#Service.close)

```mermaid
sequenceDiagram
    participant R as Requester
    participant D as Reply door (Server.AddReply)
    participant S as ticket.Service.addReply
    participant DB as Transaction
    R->>D: POST /tickets/{id}/replies
    D->>D: Access (CanView), CopyViewer, ShapeReply
    D->>D: Idempotency-Key lookup (a replay answers here)
    D->>D: ActorOf, requester-reply charge (20 an hour per ticket)
    D->>D: ReplyRecipient, ReopenWindowDays, reopenTargetStatusID
    D->>S: AddReply
    S->>S: body checks, read ticket and status (no lock)
    S->>S: CanAccessUpdate: reporter or copy, not Closed, inside window
    S->>S: reopen if RequesterSide and Resolved; target id not nil, target read
    S->>DB: begin
    S->>DB: GetByIDForUpdate (requester role, copies included), refuse if Closed or past the window
    S->>DB: insert reply, audit reply_added
    alt locked row still Resolved
        S->>DB: update ticket (status, timestamps, reopen_count)
        S->>DB: history row, audit reopened
        S->>S: raise reopened and status_changed into the collector
        S->>DB: bump priority on first reopen, audit priority_changed
        S->>DB: supersede and start SLA record, audit sla_restarted
    else moved by someone else
        S->>S: no reopen, the reply stands
    end
    S->>S: raise replied into the collector
    DB->>DB: runner writes the outbox rows, commits
    S-->>D: reply
    D-->>R: 201
```

Caption: a requester's reply on a Resolved ticket, in the order `addReply` runs it. The
lifecycle rule (Closed, and the window) is checked before the transaction and again on the
locked row; the reopen decision is made on the locked row. (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)

```mermaid
sequenceDiagram
    participant T as Ticker (run, every 5 minutes)
    participant A as admin.Service
    participant S as ticket.Service
    participant DB as Database
    T->>A: ReopenWindowDays
    T->>S: AutoClose(days)
    S->>DB: ListResolvedTicketsBefore(now minus days)
    loop each candidate, own transaction
        S->>DB: GetByIDForUpdate
        alt still Resolved and before the cutoff
            S->>DB: update to Closed, history row, audit closed
            S->>DB: outbox rows for closed and status_changed, commit
            S->>S: RecordResolved after commit
        else
            S->>DB: commit, nothing written
        end
    end
    S-->>T: count, joined errors
```

Caption: one tick of the auto-close sweep. (src: backend/cmd/server/main.go#run) (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (src: backend/internal/domain/ticket/service.go#Service.close)

**Changing the requester on a Closed or Resolved ticket (#857).** This is not a status move, so Closed stays terminal. Staff and administrators may change the requester on a Closed ticket, and on a Resolved one, and the change does not reopen the ticket, writes no status history and does not move `closed_at` or the status. It moves `updated_at`. On a Closed ticket it also deletes the ticket's guest links, so the old guest's link answers the generic `404` at once. Copy links are not revoked by it, except a copy that is now the requester.

## Interfaces

### REST

All ticket routes below sit under `/api/v1/tickets/{id}`, behind `RequireRole(admin, staff,
user)`, `RequireMFA`, the `tickets` scope check for machine credentials, and
`requireTicketAccess`, which answers 404 for a ticket the caller may not see. The path id is a
UUID or a tracking number. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: docs/api/openapi.yaml#reopenTicket)

| Method | Path | OpenAPI operationId | Who may call | Body and answer |
|---|---|---|---|---|
| PATCH | `/api/v1/tickets/{id}` | `updateTicket` | staff, admin for `status_id` (`ticket.status`); Closed target admin only | `status_id` with any of the other PATCH fields; 200 with the ticket; errors 400 (including a field required to resolve, rule 42), 403, 404, 409 `status_inactive`, `ticket_closed` |
| POST | `/api/v1/tickets/{id}/resolve` | `resolveTicket` | staff, admin | optional `{"notes": "..."}`; 200 with the ticket; 400 `bad_request` (a field required to resolve is empty, rule 42); 403, 409 `ticket_closed` |
| POST | `/api/v1/tickets/{id}/close` | `closeTicket` | admin (`ticket.close`) | no body; 200 with the ticket; 400 `bad_request` (rule 42); 403 |
| POST | `/api/v1/tickets/{id}/reopen` | `reopenTicket` | staff, admin as the policy allows (`ticket.reopen_closed`) | no body; 200 with the ticket; 400, 403, 409 `ticket_closed`, `ticket_not_closed` |
| POST | `/api/v1/tickets/{id}/links` | `addLink` | staff, admin (route `RequireRole`) | `target_id`, `link_type` `duplicate_of`, `resolve_as_duplicate: true`, `resolution_notes`; 200 with the ticket |
| POST | `/api/v1/tickets/{id}/replies` | `addReply` | anyone who may reply ([[requester-view-and-visibility]]) | a requester's reply may reopen; optional `Idempotency-Key` header (rule 44); 201 (a replay also carries `Idempotent-Replayed: true`); 400 `invalid_idempotency_key`; 409 `ticket_closed`, `reopen_window_closed`; 422 `idempotency_key_reused`; 429 `rate_limited` |
| GET | `/api/v1/tickets/{id}/history` | `listStatusHistory` | staff, admin | the status history rows |
| POST | `/api/v1/guest/replies` | `guestAddReply` | a guest link (write lookup) | may reopen; 201; 404 for a closed ticket or bad link; 409 `reopen_window_closed` |
| PATCH | `/api/v1/admin/settings` | `updateSettings` | admin, session only for the three keys | the lifecycle keys; 400 `invalid_closed_reopen_policy`, 400 `invalid_reopen_target` for a target of Resolved or Closed, 400 `bad_request` for a negative window |
| GET | `/api/v1/admin/security-warnings` | `getSecurityWarnings` | admin | `reopen_target` names an inactive target |

Every ticket response to staff and administrators carries `can_reopen`, true only for a
ticket with `closed_at` set when `CanForceReopen(policy, role)` holds; the policy is read once
per response and only when a closed ticket is in it. Other viewers get `can_reopen` false.
(src: backend/internal/server/ticket_view.go#Server.ticketViews) (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_CanReopenOnTheTicketResponse)

### MCP tools

| Tool | REST twin | Who may call |
|---|---|---|
| `update_ticket_status` | `PATCH /api/v1/tickets/{id}` with `status_id` (calls `UpdateStatus`, not `Update`), and stands in for close and force-reopen | staff, admin; requester refused by the `ticket.status` cell |
| `add_reply` | `POST /api/v1/tickets/{id}/replies` (the same reply door); takes an optional `idempotency_key` argument, and a replay says `replayed: true` | as REST |
| `create_follow_up` | `POST /api/v1/tickets/{id}/follow-up` | see [[follow-ups-and-linked-tickets]] |

There is no MCP tool for Resolve, Close or Reopen; an administrator closes over MCP with
`update_ticket_status`, which goes through `updateStatusInTx` (rows T5 and T14), not `Close`.
Refusals come back as tool errors (`storeErr`). The permission refusals and the policy refusal (`ReopenRefusedError`) carry the REST sentence. A plain `ErrClosed` (MCP `add_reply` by a requester on a Closed ticket) and `ErrNotClosed` (MCP `create_follow_up` on an open ticket) come back as the domain error's own text ("ticket is closed", "ticket is not closed: a follow-up is created from a closed ticket"), not REST's "this ticket is closed" or "this applies only to a closed ticket". (src: backend/internal/mcp/server.go#Server.handleUpdateTicketStatus) (src: backend/internal/mcp/server.go#storeErr) (src: backend/internal/server/respond.go#handleError) See [[mcp-tools]].

### UI

- `frontend/src/pages/TicketDetailPage.tsx` (`TicketDetailPage`): the Resolve button for
  staff and admin on a ticket that is neither Resolved nor Closed; Close Ticket for an
  administrator on a Resolved ticket only; Reopen when the ticket is Closed and
  `can_reopen` is true; the status picker hidden on a Closed ticket unless `can_reopen`,
  and offering only active statuses plus the current one; the closed-ticket note and the
  follow-up button; the reply box hidden from requesters on a Closed ticket.
- `frontend/src/components/ticket/ReplyComposer.tsx` (`ReplyComposer`): sends each reply with an `Idempotency-Key` from `useIdempotencyKey` (`frontend/src/lib/idempotencyKey.ts`): the key follows the request, so a resubmit of the same words after a failure reuses it, changed words get a new one, and a success renews it; an `outcome_unknown` answer reads "We could not confirm this was saved. Try again: it will not be sent twice." (`saveError`). (src: frontend/src/lib/idempotencyKey.ts#useIdempotencyKey) (src: frontend/src/lib/idempotencyKey.ts#saveError)
- `frontend/src/lib/everResolved.ts` (`everResolved`): the client's copy of `Ticket.EverResolved`, used to say which field a staff member may no longer change; the server decides.
- `frontend/src/components/ticket/ReopenedBadge.tsx` (`ReopenedBadge`): renders when
  `reopen_count` > 0 and the status is neither Resolved nor Closed; the ticket page and the
  ticket list render it for staff and admin only; the dashboard's needs-attention list
  (`frontend/src/components/dashboard/NeedsAttention.tsx`) uses it too.
- `frontend/src/pages/admin/settings/sections/TicketLifecycleSection.tsx`
  (`TicketLifecycleSection`): the window (a number, floored at 0), the policy (Off, Admins
  only, Staff and admins) and the reopen target picker, which lists active custom statuses
  only.
- `frontend/src/pages/GuestTicketViewPage.tsx` (`GuestTicketViewPage`): no reply box on a
  Closed ticket; the guest follow-up.

The UI offers less than the API: the API closes from any status while the page offers Close
only on a Resolved ticket, and the target picker lists only active custom statuses while the
setting accepts any string. The code-map notes for these folders are listed in
[[moc-frontend]].

## Configuration

| Key | Default | Read by | Effect here |
|---|---|---|---|
| [[settings-keys#reopen_window_days]] | 7 (seeded by `000001`; the reader also returns 7 when no row is stored; a failed read is a 500 on a reply or upload, and skips a sweep tick) | `admin.Service.ReopenWindowDays`, per reply, per upload, per sweep tick | the reply window and the sweep cutoff; 0 means no reopen and close on the next tick; negative refused on save |
| [[settings-keys#reopen_target_status_name]] | "New" (seeded by `000001`; the reader returns "New" on a read error) | `admin.Service.ReopenTargetStatusName` through `Server.reopenTargetStatusID` | the status a reply reopen and `POST /reopen` land on; an unknown or inactive name lands on New, and a name of Resolved or Closed is refused on save (400 `invalid_reopen_target`) and, if one was stored before that, lands on New |
| [[settings-keys#closed_reopen_policy]] | `off` (no seed; the reader returns `off` for unset, unreadable and unknown values) | `admin.Service.ClosedReopenPolicy`, on the locked row and in `ticketViews` | who may leave Closed: `off`, `admin`, `staff_admin`; any other value is refused on save with 400 `invalid_closed_reopen_policy` |

All three are written only from a session, not by an API key. (src: backend/internal/domain/admin/settings.go#KeyClosedReopenPolicy) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_SettingIsValidatedAndSessionGated)

The sweep interval (5 minutes) and page size (500) are constants, not settings, and so are the Idempotency-Key lifetime (24 hours, `IdempotencyKeyTTL`) and the requester's reply budget (20 an hour per ticket). No
environment variable changes this feature.

## Events and audit

Events (kinds; see [[events-and-outbox]] and [[webhook-payloads]]):

| Door | Kinds | Recipient on the event | Guest link |
|---|---|---|---|
| status change into an open status | `ticket.status_changed` (+ `ticket.reopened`, + `ticket.priority_changed`) | the guest's address | yes, for a guest ticket |
| status change into Resolved | `ticket.resolved`, `ticket.status_changed` | the guest's address | yes, for a guest ticket |
| status change into Closed | `ticket.closed`, `ticket.status_changed` | none | no |
| Resolve | `ticket.resolved`, `ticket.status_changed` (re-resolve: `ticket.resolved` only) | the guest's address | yes, for a guest ticket |
| resolve as duplicate | as Resolve, + `ticket.linked` when the link is new | the guest's address | yes, for a guest ticket |
| Close, auto-close | `ticket.closed`, `ticket.status_changed` | none | no |
| `POST /reopen` | `ticket.reopened`, `ticket.status_changed` (+ `ticket.priority_changed`) | the guest's address | yes, for a guest ticket |
| reply that reopens | `ticket.reopened`, `ticket.status_changed` (+ `ticket.priority_changed`), `ticket.replied` | the reply's address | when the reply is mailed to a guest |

Payload: `new_status_id` for a status move; the event's `StatusName` is the new status's
name; changes list `status_id` from and to, and `priority` when it moved.
(src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (src: backend/internal/domain/ticket/events.go#statusChanges)

Audit actions (entity `ticket`): `status_changed`, `reopened`, `resolved`, `closed`,
`priority_changed` (with `priority_change_reason` `reopened`, `sla_outcome` and the SLA ids),
`sla_restarted` (before: the old record and policy; after: `previous_sla_record_id` and the new
record and policy if one started), `reply_added` and `note_added` (with `reply_id` and
`internal`, never the text). Forced moves out of Closed add `forced_reopen` and
`closed_reopen_policy` to "after". See [[data-audit]] and [[audit]].

## Security notes

- The closed-ticket rule lives in the service and is asked on the locked row by every door,
  REST and MCP alike, so no handler can open a second path out of Closed; the earlier
  incident GHSA-2x4f-j4jv-m2cm was two surfaces deciding the rule separately. See
  [[adr-0023-closed-is-terminal]]. (src: backend/internal/domain/ticket/ticket.go#CanForceReopen)
- A guest is never told that a ticket exists in a state that refuses them: a closed ticket's
  write refusal is byte-identical to a bad link's. (src: backend/internal/server/handler_guest.go#guestWriteError)
- An account holder's 409 `ticket_closed` is only given for a ticket they can already see; a
  ticket they cannot see is a 404 first, so the 409 is not an existence oracle. (test: backend/internal/server/handler_closed_readonly_test.go#TestReporter_ClosedRefusalIsNotAnOracleForTicketsTheyCannotSee)
- `Service.Close` has no authorisation of its own; the close route's capability check is the
  only guard. A new caller of `Close` must authorise first. See
  [[adr-0002-close-skips-transition-check]].
- The policy reader fails closed: anything but `admin` or `staff_admin` reads as `off`.
- Auto-close does not revoke guest links; a link bounds how long an archive stays readable
  (30 days, `GuestTokenTTL`). (src: backend/internal/domain/ticket/guesttoken.go#GuestTokenTTL)

## Tests that pin it

- `backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_NoStatusChangeLeavesIt`: under the default policy no status change by staff, admin or the system actor leaves Closed, and nothing is written or announced.
- `backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_Matrix`: every door out of Closed under every policy value for staff, admin and user.
- `backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_APolicyFlippedToOffBeforeTheLockIsRefused`: the policy is read after the lock.
- `backend/internal/domain/ticket/reopen_test.go#TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA`: the five reopen doors each count, bump and restart.
- `backend/internal/domain/ticket/one_event_test.go#TestOneChange_OneEvent`: the kinds each door announces, in order.
- `backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_SkipsTicketReopenedAfterListing`: the locked-row re-check of the sweep.
- `backend/internal/domain/ticket/service_lifecycle_test.go#TestUpdateStatus_MaintainsResolvedAndClosedTimestamps`: the timestamp rule.
- `backend/internal/domain/ticket/resolve_idempotency_test.go#TestResolve_DoubleSubmitIsIdempotent`: identical notes are a no-op.
- `backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_OverREST`: the policy over REST for each role.
- `backend/internal/server/handler_closed_readonly_test.go#TestClosedIsTerminalOverREST`: 409 for staff and admin, 403 for the reporter, by default.
- `backend/internal/server/handler_reopen_target_inactive_test.go#TestReopenTarget_InactiveFallsBackToNew_OnEveryPath`: the target fallback on all three reopen paths.
- `frontend/src/pages/ticket-detail-closed.test.tsx`: (test: frontend/src/pages/ticket-detail-closed.test.tsx#"shows it, the status picker and a different note when the viewer may") and (test: frontend/src/pages/ticket-detail-closed.test.tsx#"posts to the reopen endpoint when clicked").
- `frontend/src/components/ticket/ReopenedBadge.test.tsx`: (test: frontend/src/components/ticket/ReopenedBadge.test.tsx#"shows on an open ticket that has been reopened").

## Rebuild checklist

- [x] C1 tables listed and linked (Data)
- [x] C2 routes listed with operationId and who may call (Interfaces)
- [x] C3 MCP twins listed
- [x] C4 settings keys linked; no environment variable applies
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit actions listed
- [x] C7 UI pages and components named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked: [[adr-0002-close-skips-transition-check]], [[adr-0023-closed-is-terminal]], [[adr-0024-one-event-transactional-outbox]]
- [x] C10 open questions flagged
- [x] C11 the transition table and rules state every fact
- [ ] Feature-specific: build `applyStatusTimestamps`, `isReopen`, `markReopened` and `finishReopenInTx` first as pure or in-transaction helpers, and route every door through them; prove with `TestStatusTransitions_MaintainSLAPause` and `TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA`.
- [ ] Feature-specific: one predicate `CanForceReopen`, asked after the row lock by every door out of Closed, with the policy read per call; prove with `TestForceReopen_Matrix` and `TestForceReopen_APolicyFlippedToOffBeforeTheLockIsRefused`.
- [ ] Feature-specific: `Close` without a transition check, authorised by the route; the sweep through `AutoClose` with a locked re-check; prove with `TestClose_BypassesTransitionRules` and the `TestAutoClose_*` tests.
- [ ] Feature-specific: the refusal per actor on a Closed ticket (guest 404 byte-identical, account holder 409 for replies and uploads and 403 for staff actions, staff and admin 409 with the reason); prove with `TestGuest_EveryWriteRouteRefusesAClosedTicketWithTheGenericNotFound`, `TestReporter_EveryWriteIsRefusedOnTheirClosedTicket` and `TestClosedIsTerminalOverREST`.

## Open questions

> [!question] `reopen_target_status_name` still accepts any other string over the API (an unknown or inactive name is saved and reads as New at send time). DESIGN.md agrees that the server refuses Resolved and Closed on save (S-6, rule 20). The open point is that DESIGN.md also describes the picker as "limited to active, non-system statuses", while the default, New, is a system status, and the server accepts New and any unknown name. Is that what is meant? (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)

> [!question] An administrator who closes over MCP (`update_ticket_status`) or by PATCH goes through `updateStatusInTx`, and the close button goes through `close`. Both stamp, audit and announce the same kinds, but they differ on a ticket already Closed (edge cases 12 and 14) and in the audit action (`status_changed` against `closed`). Is the difference intended?

> [!question] `resolution_notes` survive a reopen and are shown again if the ticket is later moved to Resolved by a status change (which does not write notes). No test pins either, and DESIGN.md does not say whether a reopen should clear them.

---
title: "ADR-0023: Closed is terminal by default, and a requester can never reopen it"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/reply.go
  - backend/internal/domain/ticket/status.go
  - backend/internal/domain/ticket/attachments.go
  - backend/internal/server/handler_closed_readonly_test.go
  - backend/internal/server/handler_closed_mcp_test.go
design_sections:
  - "Closed is terminal and read-only"
migrations: []
openapi_tags:
  - "Tickets"
  - "Guest"
aliases: [ADR-0023, closed is terminal, closed_reopen_policy]
---
# ADR-0023: Closed is terminal by default, and a requester can never reopen it

- **Decision status:** Proposed
- **Date:** not recorded (DESIGN says the rule was "Decided in #349" and gives no day)
- **Decided by:** not recorded

## Context

Before this rule, two surfaces decided whether a Closed ticket could be reopened, and they decided differently. The earlier incident, GHSA-2x4f-j4jv-m2cm, came from that split: the rule was enforced on one path and not on another. DESIGN makes a Closed ticket an archive and puts the one rule in a single predicate. The predicate's own comment records the incident. (spec: DESIGN.md, section "Closed is terminal and read-only") (src: backend/internal/domain/ticket/ticket.go#CanForceReopen)

## Decision

A Closed ticket is terminal by default. Requesters and guests can only read it, and their one way forward is a follow-up, which is a new ticket linked to the old one. Staff and administrators cannot reopen a Closed ticket unless the instance setting `closed_reopen_policy` allows their role. The setting has three values: `off` (the default), `admin` and `staff_admin`. An unset, unreadable or unrecognised value is `off`. (src: backend/internal/domain/admin/service.go#Service.ClosedReopenPolicy) (spec: DESIGN.md, section "Closed is terminal and read-only")

Every way out of Closed asks the same predicate on the locked row. The ways are the reopen endpoint, a status change, Resolve, and Resolve as duplicate. The MCP `update_ticket_status` tool calls the same status change, so it is covered too. `CanForceReopen` returns false for a requester in every mode. The policy is read after the row lock is taken, through `Service.forceReopenGate`, and not earlier. (src: backend/internal/domain/ticket/ticket.go#CanForceReopen) (src: backend/internal/domain/ticket/service.go#Service.forceReopenGate)

## Alternatives rejected

- Per-handler checks. Each surface deciding the rule on its own is how the earlier incident happened, so the rule lives in one predicate. Inferred from the stated rule: the service decides it, not each handler, and the predicate is `CanForceReopen`. (src: backend/internal/domain/ticket/ticket.go#CanForceReopen) (spec: DESIGN.md, section "Closed is terminal and read-only")
- Telling a requester about the setting. A requester gets the `403` they always had, and the setting is never mentioned to them. (spec: DESIGN.md, section "Closed is terminal and read-only")
- A permissive default. Inferred from the stated rule: an unreadable or unknown policy is `off`, never a permissive value. (src: backend/internal/domain/admin/service.go#Service.ClosedReopenPolicy)

Related: [[adr-0002-close-skips-transition-check]] covers `Close`, which moves a ticket into Closed. This ADR governs leaving Closed.

The method `CanForceReopen`'s comment names is `Service.forceReopenGate`. (src: backend/internal/domain/ticket/service.go#Service.forceReopenGate)

## Consequences

- A requester can never reopen or change a Closed ticket, whatever the instance setting says. Their follow-up is the path forward.
- A copy recipient (1.3.0) is on the requester's side of this rule, whatever their account's role. A signed-in copy's reply or upload on a Closed ticket is `409 ticket_closed`, a copy's link is the guest's generic `404`, and a copy whose row is read-only is refused before the lifecycle is read, so it learns nothing of the ticket's state. The locked-row check runs for them too, because `refuseRequesterOnClosed` asks every requester-role actor. (src: backend/internal/domain/ticket/ticket.go#CanAccessUpdate) (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed) (test: backend/internal/server/handler_closed_readonly_test.go#TestGuest_EveryWriteRouteRefusesAClosedTicketWithTheGenericNotFound)
- Staff are refused by default, with a `409 ticket_closed` whose message says why. Administrators can reopen only when the setting allows it.
- The refusal depends on who asks. A guest's write gets the generic `404`. An account holder's reply or upload gets `409 ticket_closed`. A staff-only action (status change, assign, reclassify, resolve, close) tried by an account holder gets `403`. (src: backend/internal/server/respond.go#handleError)
- A forced reopen writes `forced_reopen: true` and the policy into the audit entry. (src: backend/internal/domain/ticket/service.go#forcedAudit)
- The requester check runs again on the locked row for replies and uploads, through `refuseRequesterOnClosed`, so a ticket closed while the request waited is still refused. (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/service.go#Service.CreateAttachment) (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed)
- Priority and classification cannot change on a Resolved or Closed ticket (DESIGN's "Priority and classification are the exceptions"), in every mode. (spec: DESIGN.md, section "Closed is terminal and read-only")
- The policy is read on every request and never cached, so a change applies to the next request. (spec: DESIGN.md, section "Closed is terminal and read-only")
- Reclassifying a Resolved or Closed ticket is refused in every mode.

## Since then

- **The reopen target cannot be Resolved or Closed (S-6).** The setting `reopen_target_status_name` is where a requester's reply sends a Resolved ticket. A `PATCH` that sets it to `Resolved` or `Closed` is refused with `400 invalid_reopen_target`, because a stored `Closed` made a requester's reply close the ticket. A value stored before the refusal existed, and a name that matches nothing or an inactive status, is not refused when read: `reopenTargetStatusID` skips the two terminal names and falls back to New on every path that reopens. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_tickets.go#Server.reopenTargetStatusID) (test: backend/internal/server/handler_reopen_target_terminal_test.go#TestUpdateSettings_ReopenTargetRefusesTerminalStatuses) (test: backend/internal/server/handler_reopen_target_terminal_test.go#TestReopenTarget_TerminalTargetFallsBackToNew_OnEveryPath)
- **Entering Resolved or Closed has a new gate; leaving Closed does not (#603).** A person's move of a ticket out of an open status into Resolved or Closed is refused while a custom field the ticket's place requires "to resolve" holds no value. `gateResolve` asks the gate wired at start-up (`SetResolveGate`), before the transaction, in `UpdateStatus`, `Update` (a patch whose status part is Resolved or Closed), `Resolve` and `CloseAs`. It does not ask for a move between open statuses, from Resolved to Closed, a reopen, or a ticket sent the status it already holds. `Close`, `AutoClose` and `ResolveAsDuplicate` do not call it, so the scheduler's auto-close and the rule in [[adr-0002-close-skips-transition-check]] are unchanged. None of this touches `CanForceReopen`: the predicate that guards leaving Closed is not changed, and the gate is a second, separate refusal at the other door. `Ticket.EverResolved` reports whether a ticket has ever been resolved (resolved or closed now, or reopened since). (src: backend/internal/domain/ticket/service.go#Service.gateResolve) (src: backend/internal/domain/ticket/service.go#Service.CloseAs) (src: backend/internal/domain/ticket/ticket.go#Ticket.EverResolved) (src: backend/internal/server/server.go#New) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_MovesThatAreNotGated)

## Tests that pin it

- (test: backend/internal/server/handler_closed_readonly_test.go#TestClosedIsTerminalOverREST): a Closed ticket is terminal over REST.
- (test: backend/internal/server/handler_closed_mcp_test.go#TestMCP_ClosedIsReadOnlyForRequestersAndTerminalForEveryone): over MCP, a Closed ticket is read-only for requesters and terminal for everyone.

## Do not "fix"

- Do not add a per-handler check for reopen, status change, Resolve or duplicate. Each new path must call `CanForceReopen` through the gate, so the rule stays in one place.
- Do not let a requester reopen a Closed ticket, even under a permissive setting. `CanForceReopen` refuses the requester role in every mode on purpose.
- Do not read the policy before the row lock is taken. A policy read before the lock can be out of date at the moment of the write.
- Do not change the unset or unrecognised policy from `off`.

## What would reverse it

A new ADR that supersedes this one. The setting's three values and their defaults are the decision. Changing the default, or letting requesters reopen, is a change of the rule and needs its own ADR and an upgrade note.

## Sources

- (spec: DESIGN.md, section "Closed is terminal and read-only")
- (src: backend/internal/domain/ticket/ticket.go#CanForceReopen)
- (src: backend/internal/domain/ticket/service.go#Service.forceReopenGate)
- (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx)
- (src: backend/internal/domain/ticket/service.go#Service.resolveInTx)
- (src: backend/internal/domain/ticket/service.go#Service.Reopen)
- (src: backend/internal/domain/ticket/service.go#Service.addReply)
- (src: backend/internal/domain/ticket/service.go#Service.CreateAttachment)
- (src: backend/internal/mcp/server.go#Server.handleUpdateTicketStatus)
- (src: backend/internal/domain/ticket/ticket.go#closedRefusal)
- (src: backend/internal/domain/ticket/ticket.go#lifecycleAllowsReply)

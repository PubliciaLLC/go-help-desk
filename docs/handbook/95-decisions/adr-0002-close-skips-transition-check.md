---
title: "ADR-0002: ticket.Service.Close does not call CanTransitionStatus"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/server/handler_tickets.go
design_sections: []
migrations: []
openapi_tags: []
aliases: [ADR-0002, Close skips transition check]
---
# ADR-0002: ticket.Service.Close does not call CanTransitionStatus

- **Decision status:** Proposed
- **Date:** 2026-04-10 (the behaviour and the comment "It does NOT call CanTransitionStatus" are in the initial commit bd4dc33b, "Initial commit: open-help-desk project scaffold"; commit 0047230f, 2026-09-12, first calls it a recorded architecture decision; the pinning test `TestClose_BypassesTransitionRules` arrives in fbab64f2, 2026-09-12; the date the decision was taken is not recorded)
- **Decided by:** not recorded (the code comment gives the reason; no owner ruling is cited)

## Context

Ticket status changes are checked by `CanTransitionStatus`. It refuses any status change by a requester, and it refuses setting Closed unless the actor is an administrator. (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus)

`Service.Close` closes a ticket. It is called by the administrator's close route, and the auto-close sweep does not call it: the sweep goes through `Service.AutoClose`, which calls the unexported `close` with `SystemActor` and a re-check predicate that re-reads the row under its lock. Both `Close` and `close` close a ticket from any status and do not consult the transition rule. `close` returns without error and changes nothing for a ticket that is already Closed, and for one that fails the caller's eligibility test (the auto-close sweep's test). (src: backend/internal/domain/ticket/service.go#Service.Close) (src: backend/internal/domain/ticket/service.go#Service.close)

The code comment says the reason is that "the auto-close scheduler has no actor, and the authorisation decision belongs to the caller". That reason is weaker than it reads, see Consequences.

## Decision

`ticket.Service.Close` does not call `CanTransitionStatus`. Authorisation for a close belongs to the caller. The actor argument is for attribution only (status history and audit entry), and never for authorisation. (src: backend/internal/domain/ticket/service.go#Service.Close)

## Consequences

- Any caller of `Service.Close` can close a ticket from any status, whatever its role. The administrator rule is enforced by the HTTP handler, which checks the `TicketClose` capability before calling `Close`. (src: backend/internal/server/handler_tickets.go#Server.handleCloseTicket)
- The capability table's `TicketClose` row says only administrators close tickets, and records that `Service.Close` is unauthorised by design. That row is in `backend/internal/domain/capability/table.go`, cited as inline code because it is a table literal, not a symbol.
- The reason in the comment does not hold as written. `ticket.SystemActor` carries the administrator role (`Role: user.RoleAdmin`), so `CanTransitionStatus` would allow the sweep's close. The sweep is not refused by the rule; it is simply not asked. The real argument is that the caller decides, which the comment also says.
- A new caller that forgets the capability check bypasses the administrator rule. No domain test would catch that.

> [!question] The comment on `Service.Close` says the scheduler "has no actor", but `SystemActor` is an administrator (`Role: user.RoleAdmin`), so the stated reason does not block calling the rule. The decision stands on "the caller decides", which is what the tests pin. This ADR does not decide whether the comment changes. (The comment at the pinned sha said `Close` was "used by the auto-close scheduler"; at 886631b1 it says the scheduler calls `AutoClose` instead, so that part is resolved.)

## Code that enforces it

The enforcement is the absence of the call. `Service.Close` and `Service.close` do not reference `CanTransitionStatus`. The call sites of `CanTransitionStatus` are `Service.statusFor`, `Service.Resolve` and `Service.ResolveAsDuplicate`. (src: backend/internal/domain/ticket/service.go#Service.statusFor)

The route guard is the capability map entry for `POST /api/v1/tickets/{id}/close`, which maps to `TicketClose`. (src: backend/internal/domain/capability/routes.go#RouteCaps)

## Tests that pin it

- `backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_BypassesTransitionRules`: closes a New ticket through `Close` with the system actor and expects Closed. This is the test the comment names. It does not by itself prove the bypass: the system actor is an administrator, so `CanTransitionStatus` would also allow the call.
- The stronger pin is the staff-actor closes that succeed in other tests, where `CanTransitionStatus` would refuse a staff member closing a ticket. Examples: `backend/internal/domain/ticket/attachment_auth_test.go#TestCanUploadAttachment_ObeysTheLifecycle`, `backend/internal/domain/ticket/followup_test.go#TestCreateFollowUp_LeavesTheOriginalUntouched`, `backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ClosingKeepsTheLinkForReading`.
- `backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_IsIdempotent`: closing a Closed ticket writes no history, no event and no update. It pins what `Close` does on the path the bypass allows.

> [!question] No test asserts that `Close` succeeds for a non-administrator and refuses nothing, by name. The pin is spread across tests that close as staff, not one named test.

## Do not "fix"

Do not add a `CanTransitionStatus` call to `Service.Close` or `close`. That would make `Close` refuse staff actors, and several tests above close as staff. Do not move the administrator rule into `Close` by adding a check on the actor; that is a different design and needs its own ADR. Do not remove the `TicketClose` capability from the route thinking the domain covers it: it does not.

## What would reverse it

Moving the administrator rule from the HTTP layer into the domain, so that `Close` refuses a non-administrator actor, would reverse this. That is a new ADR. It would need the sweep to keep working under the system actor, and the staff-actor tests listed above would need to change.

## Sources

- (src: backend/internal/domain/ticket/service.go#Service.Close)
- (src: backend/internal/domain/ticket/service.go#Service.AutoClose)
- (src: backend/internal/domain/ticket/service.go#SystemActor)
- (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus)
- (src: backend/internal/server/handler_tickets.go#Server.handleCloseTicket)
- (src: backend/internal/domain/capability/routes.go#RouteCaps)
- (src: backend/cmd/server/main.go#main), which calls `AutoClose` on a timer
- (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_BypassesTransitionRules)
- `backend/internal/domain/capability/table.go` (inline code: the `TicketClose` row)

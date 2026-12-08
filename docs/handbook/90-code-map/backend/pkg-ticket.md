---
title: "Package ticket"
type: package
area: code-map
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/domain/ticket/**
design_sections:
  - Tickets (v1)
  - Ticket Lifecycle
  - Ticket Classification (Remedy-style Cascading)
migrations: []
openapi_tags: []
aliases: [ticket package, ticket service]
---
# Package ticket

`backend/internal/domain/ticket`

## Responsibility

The package owns the ticket: its model, its statuses and the rules for moving between them, its replies and notes, its attachments and their reputation records, its links and follow-ups, its followers and status history, the classification and free-text checks, the tracking number, and the filters and lists over tickets. The `Service` runs each change as one unit through `Atomic`, which pairs the ticket store with the audit store and the notification collector. The package is large (17 non-test files and 438 test functions); this note names its main parts and states the rules read for it. The rebuild of each part is in its feature chapter.

**Spec:** `DESIGN.md`, sections "Tickets (v1)", "Ticket Lifecycle" (with "Closed is terminal and read-only") and "Ticket Classification (Remedy-style Cascading)". DESIGN.md wins on conflict. The chapters are [[ticket-lifecycle]], [[ticket-model-and-statuses]], [[cti-classification]] and [[ticket-list-views-and-filters]].

## Imports

- Allowed (per [[layering-and-dependencies]] rule 13): `internal/domain/audit`, `auth`, `capability`, `catalogue`, `notification`, `user` and `viewer`; plus `github.com/google/uuid`, and `regexp`, `unicode/utf8` and the standard library.
- Forbidden: the database, the server and the middleware. The persistence is `Store`, and the transactional runner is `Atomic`.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Ticket` | type | The ticket record. (src: backend/internal/domain/ticket/ticket.go#Ticket) |
| `Status`, `StatusKind`, `StatusHistoryEntry` | types | A status and its kind, and one history row. (src: backend/internal/domain/ticket/ticket.go#Status) |
| `Priority`, `Priority.Valid`, `Priority.Raised` | type and methods | The priority values and the step up. (src: backend/internal/domain/ticket/ticket.go#Priority.Valid) |
| `Reply`, `Attachment`, `AttachmentReputation`, `AttachmentProviderVerdict` | types | Replies and notes; attachments and their hash-reputation records. (src: backend/internal/domain/ticket/ticket.go#Reply) |
| `TicketLink`, `LinkType`, `FollowUpRef` | types | Linked tickets and follow-ups. (src: backend/internal/domain/ticket/ticket.go#TicketLink) |
| `SourceChannel`, `TextFormat`, `TrackingNumber` | types | Where a ticket came from; the reply format; the tracking number. (src: backend/internal/domain/ticket/ticket.go#SourceChannel) |
| `Atomic` | interface | `InTx(fn(Store, audit.Store, *notification.Changes))`: one change, one transaction. (src: backend/internal/domain/ticket/store.go#Atomic) |
| `Store` | interface | Persistence of tickets and their sub-resources. (src: backend/internal/domain/ticket/store.go#Store) |
| `StatusStore` | interface | Persistence of statuses. (src: backend/internal/domain/ticket/store.go#StatusStore) |
| `SLAStampRequest`, `SLAStamped`, `ErrSLARecordSuperseded` | types and var | The SLA hand-off; the superseded refusal. (src: backend/internal/domain/ticket/store.go#ErrSLARecordSuperseded) |
| `SLAService` | interface | What the ticket service asks of the SLA package. (src: backend/internal/domain/ticket/service.go#SLAService) |
| `Service` | type | The ticket service. (src: backend/internal/domain/ticket/service.go#Service) |
| `NewService` | func | Builds the service from the stores and collaborators. (src: backend/internal/domain/ticket/service.go#NewService) |
| `Service.Create`, `CreateFollowUp`, `CreateRequesterFollowUp` | methods | Open tickets, and follow-ups from closed ones. (src: backend/internal/domain/ticket/service.go#Service.Create) |
| `Service.UpdateStatus` | method | Moves a ticket to a status. (src: backend/internal/domain/ticket/service.go#Service.UpdateStatus) |
| `Service.Update` | method | Applies a `Patch` to a ticket. (src: backend/internal/domain/ticket/service.go#Service.Update) |
| `Service.Assign`, `Service.ChangePriority` | methods | Assignment and priority. (src: backend/internal/domain/ticket/service.go#Service.Assign) |
| `Service.Close` | method | Closes a ticket for the admin's Close action (`handleCloseTicket` passes the user who pressed it). The auto-close scheduler does not call it. (src: backend/internal/domain/ticket/service.go#Service.Close) |
| `Service.AutoClose` | method | The auto-close sweep: closes up to `limit` resolved tickets older than the reopen window, as `SystemActor`, and re-checks each under its row lock (src: backend/internal/domain/ticket/service.go#Service.AutoClose) |
| `Service.AddReply` | method | Adds a reply or note. (src: backend/internal/domain/ticket/service.go#Service.AddReply) |
| `CanTransitionStatus` | func | The role gate on a status change. (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus) |
| `CanAccessUpdate`, `CanUserUpdate`, `CanGuestUpdate` | funcs | Whether a reply or upload may be made: `CanAccessUpdate` is the rule for the persona an account reaches the ticket as (the reply and upload doors, #696); `CanUserUpdate` is the requester-only form it replaced for them; `CanGuestUpdate` is for a guest. Each is given the reopen window. (src: backend/internal/domain/ticket/ticket.go#CanUserUpdate) (src: backend/internal/domain/ticket/ticket.go#CanGuestUpdate) |
| `CanAssign`, `CanChangePriority` | funcs | Role gates on assignment and priority. (src: backend/internal/domain/ticket/ticket.go#CanAssign) (src: backend/internal/domain/ticket/ticket.go#CanChangePriority) |
| `VisibleReplies` | func | The replies a role may see. (src: backend/internal/domain/ticket/ticket.go#VisibleReplies) |
| `ValidateTrackingPrefix`, `GenerateTrackingNumber` | funcs | The prefix rule and the number format. (src: backend/internal/domain/ticket/ticket.go#ValidateTrackingPrefix) (src: backend/internal/domain/ticket/ticket.go#GenerateTrackingNumber) |
| `CheckFreeText` | func | Refuses free text that is not UTF-8 or contains a NUL. (src: backend/internal/domain/ticket/service.go#CheckFreeText) |
| `MaxSubjectLength`, `MaxDescriptionLength`, `MaxReplyLength` | const | 500, 50,000 and 50,000. (src: backend/internal/domain/ticket/service.go#MaxSubjectLength) (src: backend/internal/domain/ticket/service.go#MaxReplyLength) |
| `ReopenRefusedError` | type | A reopen refusal that `errors.Is` matches to `ErrClosed`. (src: backend/internal/domain/ticket/ticket.go#ReopenRefusedError) |
| `SystemActor` | var | The actor of automatic changes: no user, role admin. (src: backend/internal/domain/ticket/service.go#SystemActor) |

## Who calls it

- `internal/server` (the ticket handlers in `handler_tickets.go`) and `internal/mcp` call the service; `Server` holds it. (src: backend/internal/server/server.go#Server)
- `internal/database/txrunner` implements `Atomic` by running the ticket store and the audit store in one transaction. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
- `internal/database/ticketstore` implements `Store`. (src: backend/internal/database/ticketstore/ticketstore.go#Store)
- `cmd/server/main.go` (`run`) builds the service and sets its collaborators.

## Rules

1. `CanTransitionStatus` refuses every change by a requester (`user` role) with `ErrForbidden`, and refuses a change to the Closed status by anyone but an administrator. (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus)
2. `UpdateStatus` applies `CanTransitionStatus` before it changes the status. (src: backend/internal/domain/ticket/service.go#Service.UpdateStatus) (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus)
3. `Service.Close` and `Service.AutoClose` do not call `CanTransitionStatus`. Both go to the shared `close` body. The comment says the scheduler has no actor, so for `Close` the caller decides who may close. The decision is recorded in [[adr-0002-close-skips-transition-check]]. (src: backend/internal/domain/ticket/service.go#Service.Close) (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (src: backend/internal/domain/ticket/service.go#Service.close) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_BypassesTransitionRules)
4. A subject is at most 500 and a description at most 50,000 bytes of stored text, as the constants and their comment state. (src: backend/internal/domain/ticket/service.go#MaxSubjectLength) (src: backend/internal/domain/ticket/service.go#MaxDescriptionLength)
5. A reply or note is at most `MaxReplyLength`, the same 50,000 bytes; a longer one returns `ErrReplyTooLong`. (src: backend/internal/domain/ticket/service.go#MaxReplyLength) (src: backend/internal/domain/ticket/service.go#ErrReplyTooLong)
6. `CheckFreeText` refuses text that is not valid UTF-8, and text that contains a NUL character. (src: backend/internal/domain/ticket/service.go#CheckFreeText) On creation, the guest name and guest phone are checked the same way (src: backend/internal/domain/ticket/service.go#checkCreateText).
7. A tracking prefix must match `^[A-Z0-9]{1,8}$`; otherwise `ValidateTrackingPrefix` returns `ErrInvalidTrackingPrefix`. (src: backend/internal/domain/ticket/ticket.go#ValidateTrackingPrefix)
8. `GenerateTrackingNumber` falls back to the default prefix `GHD` when the given prefix is empty or invalid, so a ticket can still be opened. (src: backend/internal/domain/ticket/ticket.go#GenerateTrackingNumber) (src: backend/internal/domain/ticket/ticket.go#DefaultTrackingPrefix) The tracking number is `PREFIX-YEAR-NNNNNN`: the sequence is zero-padded to six digits (`fmt.Sprintf("%s-%d-%06d", ...)`, src: backend/internal/domain/ticket/ticket.go#GenerateTrackingNumber).
9. `ReopenRefusedError` matches `ErrClosed` through `errors.Is`. (src: backend/internal/domain/ticket/ticket.go#ReopenRefusedError.Is)
10. Each change runs in one `Atomic.InTx` call, so the ticket write, the audit entry and the notification changes commit together. (src: backend/internal/domain/ticket/store.go#Atomic) (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)

> [!question] Rule 10 is the contract of `Atomic`. That every `Service` method uses `InTx` was not traced method by method; the method names with `InTx` suffixes (`updateStatusInTx`, `assignInTx`, `changePriorityInTx`) suggest it.

## Edge cases

1. A change by a requester to the status Closed: refused by Rule 1. (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus)
2. A ticket that stops qualifying between the auto-close listing and its row lock is left alone: `AutoClose` passes an eligibility test to `close`, which re-reads the row under the lock and makes no write, history row or notification for it. (src: backend/internal/domain/ticket/service.go#Service.close) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_SkipsTicketReopenedAfterListing)
3. A reply of exactly 50,000 bytes: accepted; one more byte: `ErrReplyTooLong`. The count is bytes, so 25,000 two-byte characters are accepted and 25,001 are refused. Pinned by `TestAddReply_LengthLimit` (test: backend/internal/domain/ticket/reply_length_test.go#TestAddReply_LengthLimit) (src: backend/internal/domain/ticket/service.go#MaxReplyLength)

## Flows

Not applicable: this package note does not draw the status lifecycle. The state diagram, with the reopen rules, is in [[ticket-lifecycle]]. The two methods that move a status, `UpdateStatus` and `Close`, are cited in the Rules.

## Interfaces

### REST

The ticket routes are in `routes.go` (`ticketRouter`, `adminRouter`) and the handlers in `handler_tickets.go`. The paths and operation IDs were not listed in this note. See [[ticket-lifecycle]] and [[moc-api]].

### MCP tools

Not applicable in this note; see [[mcp-server]].

### UI

Not applicable in this note; the pages are in [[fe-pages]].

## Configuration

- The SLA switch and the closed-reopen policy are read through functions the wiring passes in (`SetSLAEnabled`, `SetClosedReopenPolicy`); the environment variable `SLA_ENABLED` is read elsewhere (see [[pkg-config]]). (src: backend/internal/domain/ticket/service.go#Service.SetSLAEnabled) (src: backend/internal/domain/ticket/service.go#Service.SetClosedReopenPolicy)

## Events and audit

Changes raise notification events (`events.go`, `SystemEvent`, and `statusKinds`), collected in the `notification.Changes` value and written to the outbox by `txrunner` (see [[events-and-outbox]]). Audit entries are written in the same transaction. The action names are in [[data-audit]].

## Security notes

- Authorisation is in the server and the viewer; `CanTransitionStatus` is a role gate, not the full check. The capability rules are in [[capability-table]].
- Free text is checked for UTF-8 and NUL (Rule 6). Tracking prefixes are restricted to upper-case letters and digits (Rule 7).

## Tests that pin it

The package has 554 test functions. Named here, not read individually:

- `backend/internal/domain/ticket/closed_terminal_test.go`: closed tickets are terminal.
- `backend/internal/domain/ticket/closed_reopen_policy_test.go`: the reopen policy.
- `backend/internal/domain/ticket/reply_rules_test.go`, `reply_length_test.go`: reply rules and the length limit.
- `backend/internal/domain/ticket/freetext_test.go`: free-text checks.
- `backend/internal/domain/ticket/create_rules_test.go`, `patch_rules_test.go`: create and patch rules.
- `backend/internal/domain/ticket/service_lifecycle_test.go`: the lifecycle.
- `backend/internal/domain/ticket/resolve_idempotency_test.go`: resolve idempotence.

## Rebuild checklist

- [ ] C1 the ticket tables are in [[data-tickets]] (not re-listed)
- [ ] C2 routes: named in Interfaces; the OpenAPI operation IDs are not in this note
- [ ] C3 MCP twins: see [[mcp-server]]
- [ ] C4 `SLA_ENABLED` and the closed-reopen policy linked to [[settings-keys]]
- [ ] C5 rules and edge cases numbered and cited (partial: see Rules and Edge cases)
- [ ] C6 events and audit named in [[events-and-outbox]] and [[data-audit]]
- [ ] C7 pages: see [[fe-pages]]
- [ ] C8 pinning tests named (by name)
- [ ] C9 related ADRs: [[adr-0002-close-skips-transition-check]], [[adr-0003-atomic-takes-audit-store]], [[adr-0023-closed-is-terminal]]
- [ ] C10 open questions flagged
- [ ] C11 the role gates, the limits, the prefix rule and the atomic contract are stated here
- [ ] A rebuild gives the same statuses, the same gates, the same limits, and runs each change in one transaction.

## Open questions

Rule 3 and [[adr-0002-close-skips-transition-check]] say `Close` and `AutoClose` do not check the transition by design. The test that pins it is `TestClose_BypassesTransitionRules` (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_BypassesTransitionRules).

> [!question] The package is 554 tests and 22 source files. Only the rules above were traced. The reopen window, the follow-up rules, and the visibility rules (`visibility.go`, `requester_view.go`) need their own reading before the note moves past draft.

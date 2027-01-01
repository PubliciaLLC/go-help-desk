---
title: Follow-ups and linked tickets
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/create.go
  - backend/internal/domain/ticket/links.go
  - backend/internal/domain/ticket/cc_service.go
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/domain/ticket/requester_view.go
  - backend/internal/domain/capability/caps.go
  - backend/internal/domain/capability/tools.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/handler_guest.go
  - backend/internal/server/doors.go
  - backend/internal/server/respond.go
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/internal/database/migrations/000064_ticket_links_follow_up.up.sql
  - backend/queries/tickets.sql
design_sections:
  - Linked Tickets
  - Closed is terminal and read-only
migrations:
  - "000001"
  - "000064"
openapi_tags:
  - Tickets
  - Guest
aliases: [follow-up, linked tickets, ticket links, parent child, duplicate of]
---

# Follow-ups and linked tickets

A **follow-up** is the way forward from a Closed ticket: a new ticket, opened from the closed
one, that links back to it. A **link** is a typed, directed relation between any two tickets.
Staff and administrators manage links. A follow-up is a link of type `parent_child` that the
follow-up action wrote, and that flag is what limits a requester to one follow-up per closed
ticket.

**Spec:** `DESIGN.md`, sections "Linked Tickets" and the follow-up rules under "Closed is terminal
and read-only" (in the Ticket Lifecycle part). This note maps the spec to the code and states what
a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the follow-up action by each actor, the copy rules, the one-per-closed-ticket limit, the
guest route, the link types, the directional key, who may link and what each actor sees, links
on a Closed ticket, the duplicate-of resolve path, and migration 000064.

Out:
- The status state machine and the reopen policy: [[ticket-lifecycle]].
- The ticket fields and the tracking number: [[ticket-model-and-statuses]].
- Who may file a ticket, by persona: [[ticket-submission-by-role]].
- What a requester sees of a ticket: [[requester-view-and-visibility]].
- The guest link and its tokens: [[guest-access]].
- Event delivery: [[events-and-outbox]].

See also [[copy-reach]] for what a copy recipient sees at each copy reach; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Concepts

- **Follow-up**: [[glossary#Follow-up]]. A new ticket linked as the child of a Closed ticket.
- **Linked ticket**: [[glossary#Linked ticket]]. One of four link types.
- **Parent and child**: for `parent_child`, the source ticket is the parent. The direction of the
  row is the distinction, not a second type.
- **Follow-up flag**: the `follow_up` column on a link. The follow-up action sets it on the links it writes, and migration 000064 sets it on some older links.

## Data

| Table | Role here | Data note |
|---|---|---|
| `ticket_links` | One row per link. Keyed on `(source_ticket_id, target_ticket_id, link_type)`. Column `follow_up` from 000064. | [[data-tickets#ticket_links]] |
| `tickets` | The follow-up is an ordinary ticket row, written in the same transaction as its link. | [[data-tickets#tickets]] |
| `ticket_status_history` | The new ticket gets its opening row. The original's history is not written. | [[data-tickets#ticket_status_history]] |

The `ticket_links` table, with its unique key and its foreign keys, is described in
[[data-tickets#ticket_links]]. The rules below say what the code does with it.

## Rules

### Follow-ups

1. A follow-up is a new ticket created from a Closed ticket. It goes through the same creation path as any ticket, with two exemptions from its validation: the archived-pick check is skipped (a follow-up copies a classification that may have been retired since, `validateClassification`), and a guest address copied unchanged from the closed ticket is not validated again. Otherwise it gets a new tracking number, the opening status history, the audit entry, the created event and the routing and link described in rules 4, 5 and 20. (src: backend/internal/domain/ticket/service.go#Service.CreateFollowUp) (src: backend/internal/domain/ticket/service.go#Service.create)
2. A follow-up of a ticket that is not Closed is refused with `ErrNotClosed`, which the REST layer answers with 409 `ticket_not_closed`. The check happens before anything is written. (src: backend/internal/domain/ticket/service.go#Service.CreateFollowUp) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_closed_readonly_test.go#TestFollowUp_Refusals)
3. Staff and administrators may follow up any Closed ticket they can see. Their follow-ups are not limited to one, and each one counts toward the requester's one follow-up (rule 14). A follow-up of a ticket with a guest address takes one unit of the staff member's on-behalf budget, because it mails that address a new link; over the budget it is refused 429 `rate_limited` with `Retry-After`, and nothing is filed. On REST the words are the shared "too many attempts; please wait and try again" (`writeDoorError` answers every on-behalf 429 through `tooManyAttempts`); the door's own words, "too many tickets filed for a guest address; please wait and try again", reach an MCP caller only. The budget is 40 an hour, shared with `reporter_email` (see [[ticket-submission-by-role]] rule 26). (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/doors.go#writeDoorError) (test: backend/internal/server/handler_followup_onbehalf_test.go#TestFollowUp_StaffFollowUpOfAGuestTicketSpendsTheOnBehalfBudget)
4. A staff follow-up copies the subject, description, description format, category, type, item and priority of the closed ticket, and the requester (the reporting user, or the guest's address, name and phone). It does not copy the assignee, replies, attachments, tags, status history or SLA state. The new ticket starts in New. It is routed on the original's category and type: `Server.CreateFollowUp` passes the routing candidates for them, and the first assignable one is assigned inside the create transaction (rule 5 describes the same routing for a requester). (src: backend/internal/domain/ticket/service.go#Service.CreateFollowUp) (test: backend/internal/domain/ticket/followup_test.go#TestCreateFollowUp_CopiesTheDetailsAndLinksBack) (test: backend/internal/server/handler_closed_readonly_test.go#TestFollowUp_StaffAndAdminOpenALinkedTicketFromAClosedOne) A follow-up is filed even when the closed ticket has no description, which every other create requires.
5. A requester (an account holder, or a guest through a link) gets a follow-up that holds what a requester may set on a normal create: subject, description, format, category, who they are, and the type and item only as rule 6 keeps them. The priority is `medium`, whatever the closed ticket had. The original's assignee, tags and SLA state are not copied. The follow-up is routed as a new ticket is: `Server.CreateFollowUp` passes the routing candidates for the category and the kept type, and the first assignable candidate is assigned inside the create transaction. That writes an audit entry `assigned` with no person behind it and raises `ticket.assigned` on the new ticket's event. After the commit, `AttachPolicy` runs on the new ticket and a failure is discarded; whether it starts an SLA record is the SLA policy's answer for its priority and category. (src: backend/internal/domain/ticket/service.go#Service.CreateRequesterFollowUpKeeping) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (test: backend/internal/domain/ticket/followup_requester_test.go#TestRequesterFollowUp_AnAccountHolderCopiesOnlyWhatTheyMaySet) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestFollowUpKeepsWhatIsShownAndRoutesOnTheType)
6. A requester keeps the closed ticket's type only where the requester's form shows types, and the item only where it shows items. The levels are decided by the caller and passed as `keep`. An account holder keeps types from the viewer's levels, and a guest keeps them only while guests are shown types. (src: backend/internal/domain/ticket/service.go#Service.CreateRequesterFollowUpKeeping) (src: backend/internal/server/handler_tickets.go#Server.followUpKeep) (test: backend/internal/domain/ticket/followup_keeping_test.go#TestCreateRequesterFollowUpKeeping_CarriesTheLevelsItIsGiven)
7. `followUpKeep` drops a level the original holds when that level is no longer active. An archived type drops the type and the item beneath it. An archived item drops only the item. A lookup that fails is a 500, and nothing is filed. (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_RequesterFollowUpKeepsTheChoice) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestFollowUpKeepsWhatIsShownAndRoutesOnTheType) (src: backend/internal/server/handler_tickets.go#Server.followUpKeep)
8. A requester's follow-up checks that the category is active, and the type and item too when they are kept. A guest's follow-up and an account holder's follow-up both use this check, and a refusal from it is a 400 with the reason. (src: backend/internal/server/handler_tickets.go#Server.requesterClassificationOpen) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_AnArchivedCategoryIsA400WithTheReason)
9. A requester may follow up only a ticket they reported. Someone else's closed ticket is refused with `ErrForbidden`. A ticket the requester cannot see is answered 404 before the follow-up is checked. (src: backend/internal/domain/ticket/service.go#Service.CreateRequesterFollowUpKeeping) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (test: backend/internal/domain/ticket/followup_requester_test.go#TestRequesterFollowUp_Refusals) (test: backend/internal/server/handler_follow_up_requester_test.go#TestRequesterFollowUp_AnAccountHolderRefusals)
10. A guest may follow up only the ticket their link names, and only while that ticket is Closed. The guest route resolves the link with the read lookup, so a Closed ticket resolves, and then requires Closed itself. (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_ACloseTicketsLinkOpensANewGuestTicket)
11. On the guest route the link must be the guest's own (a copy's link never follows up; see [[copy-recipients]]), guest submission must be on, and the ticket must be Closed; a refusal at any of these is the same generic 404 with no side effect, so their order cannot be observed. Then the per-address budget applies. Every refusal before the budget is the generic 404 `not_found`, and a 429 comes only from the budget. After the budget, the service's `ErrNotClosed`, `ErrFollowUpExists` and `ErrForbidden` are also the generic 404, and `ErrValidation` (an archived or mismatched classification, rule 13) is a 400 `bad_request`. (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_EveryRefusalIsTheGenericNotFound) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_NeedsGuestSubmissionOn)
12. A guest follow-up shares one budget with direct guest submissions. Both use the bucket keyed `guest-submit:` and the client address. (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_SharesTheGuestSubmissionBudget)
13. A guest follow-up of a ticket whose category or type an administrator has archived is a 400 with the reason, not a 404. (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_AnArchivedCategoryIsA400WithTheReason)
14. A requester may open one follow-up of a given Closed ticket. A second attempt is refused with `ErrFollowUpExists`: 409 `follow_up_exists` for an account holder, and the generic 404 for a guest. The count is of `parent_child` links out of the closed ticket that have the `follow_up` flag set. A follow-up staff opened counts. (src: backend/internal/domain/ticket/service.go#Service.refuseSecondFollowUp) (test: backend/internal/domain/ticket/followup_requester_test.go#TestRequesterFollowUp_OnePerClosedTicket)
15. The one-per-ticket check runs twice for a requester: before the tracking number is drawn, and again on the locked closed row inside the create transaction. A refused second request takes no tracking number. (src: backend/internal/domain/ticket/service.go#Service.CreateRequesterFollowUpKeeping) (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/followup_requester_test.go#TestRequesterFollowUp_OnePerClosedTicket)
16. A hand-made `parent_child` link does not count as the requester's follow-up, and it does not stop one. The follow-up action sets the flag on the links it writes. Migration 000064 sets it on some older links (rule 45). (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/followup_limits_test.go#TestFollowUpLink_OnlyTheFollowUpActionMarksIt) (test: backend/internal/domain/ticket/followup_limits_test.go#TestRequesterFollowUp_OnlyAFollowUpLinkUsesUpTheOne)
17. A follow-up is a ticket with its own entry point. Its source channel is the channel of the request that opened it, not the original's. (src: backend/internal/domain/ticket/service.go#Service.CreateFollowUp) (test: backend/internal/server/handler_source_channel_test.go#TestSourceChannel_FollowUpRecordsItsOwnEntryPoint)
18. A follow-up can itself be closed and followed up again. (test: backend/internal/domain/ticket/followup_test.go#TestCreateFollowUp_CanContinueAChain)
19. The original ticket is not written by a follow-up. It stays Closed, its replies and history are unchanged, and a guest's link tokens are not touched. (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/followup_test.go#TestCreateFollowUp_LeavesTheOriginalUntouched)
20. The follow-up and its link are written in one transaction. A failed link write rolls back the new ticket. (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/followup_requester_test.go#TestRequesterFollowUp_AFailedLinkRollsTheTicketBack)
21. A follow-up's custom field values are copied after the follow-up commits, by a hook the server wires. The copy runs on a context detached from the request, so a client that disconnects does not stop it. It is not atomic with the follow-up. A failed copy is logged and the follow-up stands without its values. (src: backend/internal/domain/ticket/service.go#Service.carryValues) (src: backend/internal/domain/ticket/service.go#Service.SetFollowUpValueCopier) (test: backend/internal/domain/ticket/followup_values_test.go#TestFollowUp_TheCopyOutlivesTheRequest)
22. A requester's follow-up copies only the custom field values that the new-ticket form shows (`visible_on_new`) and that are not on a staff-only field (#603): a staff-only value never reaches a requester's new ticket. A staff follow-up copies every value whose field resolves on the new classification, staff-only fields included. The copy hook tells the custom field service which of the two applies. (src: backend/internal/domain/customfield/service.go#Service.CopyValues) (test: backend/internal/domain/customfield/service_copy_test.go#TestCopyValues_ARequesterCarriesOnlyWhatTheFormShows) (test: backend/internal/domain/customfield/service_copy_test.go#TestCopyValues_StaffCarryEveryFieldThatResolves) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestCopyValues_StaffOnly) (test: backend/internal/domain/ticket/followup_values_test.go#TestFollowUp_RequesterFollowUpsAskAsARequester)
23. A refused follow-up copies no custom field values. (test: backend/internal/domain/ticket/followup_values_test.go#TestFollowUp_NoCopyWhenTheFollowUpIsRefused)
24. The follow-up's created event carries a `FollowUp` flag. The flag selects the follow-up mail template. (src: backend/internal/domain/notification/notification.go#Event) (test: backend/internal/server/handler_followup_limits_test.go#TestGuestFollowUp_TheCreatedEventSaysItIsAFollowUp)
25. A follow-up is available in each reopen policy mode: the unset value (read as `off`), `admin` and `staff_admin`. (test: backend/internal/domain/ticket/followup_requester_test.go#TestRequesterFollowUp_IsAvailableInEveryPolicyMode)
26. A staff follow-up of a ticket whose reporting account has been deleted is refused with 409 `reporter_deleted`. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_followup_limits_test.go#TestFollowUp_ADeletedReporterIsA409) No test pins the requester route against a deleted reporter.

### Closed ticket page and the one follow-up

27. The single-ticket read of a Closed ticket carries `follow_up` (id and tracking number) when a follow-up exists. The value is the newest follow-up the viewer may open, and the viewer rule is applied to it. (src: backend/internal/domain/ticket/service.go#Service.FollowUpOf) (test: backend/internal/domain/ticket/followup_limits_test.go#TestFollowUpOf_OnlyNamesATicketTheViewerMayOpen) (test: backend/internal/server/handler_followup_limits_test.go#TestTicketView_AClosedTicketCarriesItsFollowUp)
28. A follow-up link to a ticket the viewer may not open is not named. The viewer sees no follow-up. (test: backend/internal/server/handler_followup_visibility_test.go#TestTicketView_AFollowUpLinkToSomeoneElsesTicketIsNotShown)
29. A guest's ticket response carries `has_follow_up`, a boolean only. The guest is not told which ticket it is; the new ticket's link goes by mail. (src: backend/internal/server/handler_guest.go#Server.handleGuestGetTicket) (test: backend/internal/server/handler_followup_limits_test.go#TestGuestTicket_SaysWhetherAFollowUpWasOpened)

### Links

30. Only staff and administrators may add, list or remove a link. A requester who calls the link routes is refused. (src: backend/internal/domain/capability/caps.go#TicketLinksWrite) (src: backend/internal/server/handler_tickets.go#Server.handleAddLink) (test: backend/internal/server/reporter_limits_test.go#TestRemoveLink_IsStaffOnly)
31. The link service checks the `TicketLinksWrite` capability before it writes anything, in `AddLink` and in `RemoveLink`. (src: backend/internal/domain/ticket/service.go#Service.AddLink) (src: backend/internal/domain/ticket/service.go#Service.RemoveLink)
32. Both tickets of a link must be visible to the caller. The REST handler checks the target with the viewer rule and answers 404 for a target it may not open, and the path ticket is checked by the route gate. (src: backend/internal/server/handler_tickets.go#Server.handleAddLink) (src: backend/internal/server/handler_tickets.go#Server.handleRemoveLink)
33. The four link types are `related_to`, `parent_child`, `caused_by` and `duplicate_of`. Any other value is refused with `ErrInvalidLinkType`, a 400. (src: backend/internal/domain/ticket/ticket.go#LinkType.Valid) (src: backend/internal/domain/ticket/service.go#Service.AddLink) (test: backend/internal/domain/ticket/service_link_test.go#TestAddLink_InvalidLinkType) (test: backend/internal/domain/ticket/service_link_test.go#TestAddLink_ValidTypes)
34. A ticket cannot be linked to itself. The refusal is a 400 `cannot_link_self`. (src: backend/internal/domain/ticket/service.go#Service.AddLink) (test: backend/internal/domain/ticket/service_link_test.go#TestAddLink_SelfLinkRefused)
35. A link is directional. The key is `(source_ticket_id, target_ticket_id, link_type)`, so the same two tickets may hold a link in each direction with the same type. The application does not refuse the reverse pair. No test pins this. (src: backend/queries/tickets.sql:251) (src: backend/internal/database/migrations/000001_init.up.sql:150)
36. A second identical link (same source, target and type) is refused with `ErrLinkAlreadyExists`, which is a 409 `link_already_exists`. (src: backend/internal/database/ticketstore/ticketstore.go#Store.CreateLink) (test: backend/internal/domain/ticket/service_link_test.go#TestAddLink_DuplicateLink) (test: backend/internal/server/handler_ticket_access_test.go#TestAddLink_ReturnsDuplicateLinkWith409)
37. Removing a link deletes the one row named by source, target and type. The reverse row, if there is one, stays. A removal that matches no row succeeds and raises no event. (src: backend/queries/tickets.sql:257) (src: backend/internal/domain/ticket/service.go#Service.RemoveLink)
38. A link may point at a Closed ticket, and staff may add one. The link service does not check the status of either end. (src: backend/internal/domain/ticket/service.go#Service.AddLink) (test: backend/internal/domain/ticket/closed_terminal_test.go#TestAddLink_ARequesterCannotLinkAndStaffMayLinkAClosedTicket)
39. `GET /tickets/{id}/links` and the links on a ticket page are shaped by the viewer. A requester gets none. Staff in scope get only the links whose other end they may open. Administrators and staff with scope enforcement off get all of them. (src: backend/internal/domain/ticket/requester_view.go#LinksFor) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestLinksFor_NotStaffGetsNone) (test: backend/internal/server/handler_ticket_view_door_test.go#TestTicketView_DoorShapesForTheViewer_ScopedLinks)
40. The MCP `get_ticket` tool sends a requester no `links`. (test: backend/internal/server/mcp_ticket_views_test.go#TestMCP_GetTicket_RequesterHasNoLinks)
41. A link is added or removed under a row lock on both tickets, taken in id order. A link write and a duplicate resolve on the same pair take their locks in the same order. (src: backend/internal/domain/ticket/service.go#lockLinkPair) (test: backend/internal/database/add_link_deadlock_test.go#TestAddLink_RacesResolveAsDuplicateWithoutDeadlocking)
42. Adding a link raises `ticket.linked` on the source ticket. Removing a link that existed raises `ticket.unlinked`. Neither writes an audit entry. (src: backend/internal/domain/ticket/service.go#Service.AddLink) (src: backend/internal/domain/ticket/service.go#Service.RemoveLink) (src: backend/internal/domain/notification/notification.go#EventTicketLinked)
43. Resolve as duplicate (`resolve_as_duplicate` on the link route, with `link_type` `duplicate_of`) adds the `duplicate_of` link and resolves the source ticket in one transaction. A blank resolution note becomes `Duplicate of <target tracking number>`. If the identical `duplicate_of` link already exists, the call is satisfied and is not a conflict. (src: backend/internal/domain/ticket/service.go#Service.ResolveAsDuplicate) (src: backend/internal/domain/ticket/ticket.go#DuplicateResolutionNotes) (test: backend/internal/domain/ticket/service_atomic_test.go#TestResolveAsDuplicate_AlreadyLinkedIsSatisfiedNotConflict) (test: backend/internal/domain/ticket/service_atomic_test.go#TestResolveAsDuplicate_DefaultsTheNotes)
44. A `resolve_as_duplicate` request that names a link type other than `duplicate_of` is a 400 `bad_request`. (src: backend/internal/server/handler_tickets.go#Server.handleAddLink)

### Migration 000064

45. Migration 000064 adds `ticket_links.follow_up`, default false. It sets the flag on each existing `parent_child` link whose two tickets share a reporting account, or share a guest address compared without case. Links between different requesters stay false. (src: backend/internal/database/migrations/000064_ticket_links_follow_up.up.sql:1) (test: backend/internal/database/followup_limits_test.go#TestMigration064_BackfillsOnlyLinksBetweenOneRequestersTickets)
46. A link written after the migration is `follow_up` false unless the follow-up action writes it. (test: backend/internal/database/followup_limits_test.go#TestMigration064_BackfillsOnlyLinksBetweenOneRequestersTickets)
47. A restricted session (the account holds a second factor that the session has not proved, `auth.Restricted`) is refused every staff route in the REST table below, and every MCP tool, with `403 mfa_cleanup_required` before the checks in rules 1 to 46 run. The cleanup gate sits ahead of routing in `Server.buildRouter`, and ahead of the MCP tools in `Server.ProtectMCP`. The guest route `POST /api/v1/guest/follow-up` is on the cleanup allow list, so the gate admits it and the guest token decides. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession)

48. A follow-up carries no copies. No follow-up door accepts `cc`, and the original's copies are not copied to the follow-up. A copy recipient may not open a follow-up: the door asks `CanView` first, which answers a signed-in copy 404 (and the capability cell `ticket.follow_up` is Refused in the CC column, should a copy get past it), and a copy's own link is refused by the guest gate (rule 11). A signed-in copy reaches the ticket at all only while the copy reaches it (`viewer.CopyReach`, see [[copy-recipients]] rule 36). (src: backend/internal/domain/ticket/service.go#Service.CreateFollowUp) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (spec: DESIGN.md, section "Ticket CC recipients") (test: backend/internal/server/ticket_cc_access_test.go#TestMCP_ACopyIsToldAFollowUpIsNotFound) (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_FollowUpIs404)

## Flows

A requester's follow-up, in the order the code runs it. The staff and admin path
(`Server.CreateFollowUp` with a staff or admin viewer, which calls `ticket.Service.CreateFollowUp`)
differs in these ways: it has no owner check, no second-follow-up check (neither before the
tracking number nor on the locked row), no open hook (the category, type and item are not checked
for being active), and no lock or re-check of the original (the lock is taken only for the user
role). It copies the priority, type and item of the original unconditionally, not as
`followUpKeep` decides, and routes on the original's category and type. It refuses the user role
with `ErrForbidden`. Both paths refuse an open original with `ErrNotClosed` on an unlocked read
before any write.

```mermaid
sequenceDiagram
    participant R as Account holder
    participant D as Server.CreateFollowUp
    participant S as ticket.Service
    participant DB as Postgres
    R->>D: POST /tickets/{id}/follow-up
    D->>D: CanView: not visible gives 404 (a copy too)
    D->>D: capability TicketFollowUp (requester cell)
    D->>D: ActorOf: no user identity gives 403
    D->>D: followUpKeep, Routing candidates
    D->>S: CreateRequesterFollowUpKeeping(keep levels, open hook, routing)
    S->>S: owner check (403 if not theirs)
    S->>S: Closed check (409 ticket_not_closed)
    S->>S: refuseSecondFollowUp (409 follow_up_exists)
    S->>S: build input: priority medium, keep levels
    S->>S: open hook: category, type, item active
    S->>S: create: field, subject, channel and reporter checks
    S->>DB: BEGIN
    S->>DB: SELECT original FOR UPDATE, still Closed?
    S->>S: refuseSecondFollowUp again on the locked row
    S->>DB: nextval ticket_seq, insert ticket, history, audit
    S->>DB: assign first assignable candidate, audit assigned (no person)
    S->>DB: insert link parent_child, follow_up true
    S->>DB: COMMIT
    S->>S: AttachPolicy (detached, failure discarded), carry custom field values (detached context)
    S-->>R: 201 new ticket
```

Caption: the order of checks and writes for a requester's follow-up, as the code runs them. The
staff path is the same sequence without the owner, second-follow-up, open and locked-original steps. (src: backend/internal/domain/ticket/service.go#Service.CreateRequesterFollowUpKeeping) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/domain/ticket/service.go#Service.create)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| POST | `/api/v1/tickets/{id}/follow-up` | `createFollowUp` | Staff and administrators, for any closed ticket they can see. An account holder, and an API key or OAuth client acting as one, for their own closed ticket. Answers 201. (src: backend/internal/server/handler_tickets.go#Server.handleCreateFollowUp) |
| POST | `/api/v1/guest/follow-up` | `guestFollowUp` | A guest, through the link to a Closed ticket, while guest submission is on. Answers 201 with the new tracking number. (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) |
| GET | `/api/v1/tickets/{id}/links` | `listLinks` | Staff and administrators. (src: backend/internal/server/handler_tickets.go#Server.handleListLinks) |
| POST | `/api/v1/tickets/{id}/links` | `addLink` | Staff and administrators. Answers 204; with `resolve_as_duplicate` answers 200 with the ticket. (src: backend/internal/server/handler_tickets.go#Server.handleAddLink) |
| DELETE | `/api/v1/tickets/{id}/links/{targetId}/{linkType}` | `removeLink` | Staff and administrators. (src: backend/internal/server/handler_tickets.go#Server.handleRemoveLink) |

Error codes in this part: `ticket_not_closed` (409), `follow_up_exists` (409, account holder),
`reporter_deleted` (409), `link_already_exists` (409), `cannot_link_self` (400), `bad_request`
(400), and the generic `not_found` (404) for a guest. (src: backend/internal/server/respond.go#handleError)

### MCP tools

| Tool | REST twin | Who may call |
|---|---|---|
| `create_follow_up` | POST `/api/v1/tickets/{id}/follow-up` | Staff and administrators for any closed ticket they can see; a requester for their own. Its capability is `ticket.follow_up`. (src: backend/internal/domain/capability/caps.go#TicketFollowUp) |

No MCP tool adds or removes a link. The capability row for linking says the link is a staff screen
with no MCP tool. (src: backend/internal/domain/capability/caps.go#TicketLinksWrite) An MCP `get_ticket` answer carries links for staff only (rule 40).

### UI

- `frontend/src/components/ticket/LinkedTicketsPanel.tsx`: the Linked tickets panel on the staff ticket page. Shown to staff and administrators only.
- `frontend/src/pages/TicketDetailPage.tsx`: the follow-up button. Staff keep it on a Closed ticket. For a requester it is hidden once the ticket has a follow-up (DESIGN.md, section "Closed is terminal and read-only"; the component is not read for this note).
- `frontend/src/pages/GuestTicketViewPage.tsx`: the guest page. It says a follow-up exists when `has_follow_up` is true, and shows no link to it (rule 29).

## Configuration

Settings and environment variables: none read by the follow-up or link path. The reopen policy
does not change follow-up (rule 25).

## Events and audit

- A follow-up writes the new ticket's `created` audit entry with `follow_up_of` set to the closed ticket. (src: backend/internal/domain/ticket/service.go#Service.create)
- When routing assigns the new ticket, the create also writes an audit entry `assigned` with no actor, and raises `ticket.assigned` (with `RoutedAssignment` set) in the same transaction. (src: backend/internal/domain/ticket/service.go#Service.create)
- A follow-up raises `ticket.created` on the new ticket with the `FollowUp` flag, and `ticket.linked` on the original, with `link_type` `parent_child` and the new ticket as the target. Both are raised in the create transaction. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/notification/notification.go#Event)
- Every link made or removed writes a `linked` or `unlinked` audit entry on the source ticket, with `target_ticket_id` and `link_type`, in the same transaction: `AddLink`, `RemoveLink`, `ResolveAsDuplicate` when it makes the link, and a follow-up (whose source is the closed ticket). The ticket feed leaves out an entry whose other ticket the viewer may not open. (`TestLinks_AreAudited` and `TestAuditEntriesFor_FollowsTheLinksList` in the ticket package's tests, not yet at verified_at.) (src: backend/internal/domain/ticket/service.go#Service.AddLink)
- The event delivery path is [[events-and-outbox]].

## Security notes

- The follow-up route answers 404 for a ticket a requester cannot see, so it does not confirm that the ticket exists (rule 9). A guest gets the same 404 for every refusal before the budget (rule 11). The guest's 429 is seen only by a holder of a good link to a Closed ticket, because the order puts the budget last.
- Links are staff data. A requester is not shown the linked ticket ids, so a requester cannot read the ids of tickets they cannot open (rules 30, 39, 40).
- A link route checks the target ticket as well as the path ticket, because a link is written onto the target's thread too (src: backend/internal/server/handler_tickets.go#Server.handleRemoveLink).
- A requester's follow-up copies only the custom field values the new-ticket form shows; a staff or admin follow-up copies every value whose field resolves on the new classification (rule 22). A value a field no longer accepts is left out and logged.
- Only the follow-up flag uses up a requester's one follow-up. A link made by hand after 1.3.0 does not (rule 16). A hand-made link made before 1.3.0 between one requester's own tickets does count, because migration 000064 marked it (rule 45; open question).

## Tests that pin it

- `backend/internal/domain/ticket/followup_test.go#TestCreateFollowUp_CopiesTheDetailsAndLinksBack`: the staff copy and the link.
- `backend/internal/domain/ticket/followup_test.go#TestCreateFollowUp_LeavesTheOriginalUntouched`: the original is not written.
- `backend/internal/domain/ticket/followup_requester_test.go#TestRequesterFollowUp_AnAccountHolderCopiesOnlyWhatTheyMaySet`: the requester copy, medium priority, the link with `FollowUp` true.
- `backend/internal/domain/ticket/followup_requester_test.go#TestRequesterFollowUp_OnePerClosedTicket`: the second follow-up is refused and takes no number.
- `backend/internal/domain/ticket/followup_limits_test.go#TestFollowUpLink_OnlyTheFollowUpActionMarksIt`: a staff or requester follow-up sets the flag, and a link made by hand does not.
- `backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_EveryRefusalIsTheGenericNotFound`: the guest refusals.
- `backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_SharesTheGuestSubmissionBudget`: the shared 429 budget.
- `backend/internal/server/handler_closed_readonly_test.go#TestFollowUp_Refusals`: a follow-up of an open ticket is 409 `ticket_not_closed`.
- `backend/internal/server/handler_followup_limits_test.go#TestFollowUp_ADeletedReporterIsA409`: the `reporter_deleted` answer.
- `backend/internal/domain/ticket/followup_values_test.go#TestFollowUp_RequesterFollowUpsAskAsARequester`: a requester's custom field copy.
- `backend/internal/domain/ticket/service_link_test.go#TestAddLink_DuplicateLink`: a second identical link is refused.
- `backend/internal/server/handler_ticket_access_test.go#TestAddLink_ReturnsDuplicateLinkWith409`: the 409 over HTTP.
- `backend/internal/server/reporter_limits_test.go#TestRemoveLink_IsStaffOnly`: a requester cannot remove a link.
- `backend/internal/domain/ticket/viewer_shapes_test.go#TestLinksFor_NotStaffGetsNone`: links are empty for a non-staff viewer.
- `backend/internal/database/followup_limits_test.go#TestMigration064_BackfillsOnlyLinksBetweenOneRequestersTickets`: the 000064 backfill.

## Rebuild checklist

- [ ] C1 Tables listed and linked: `ticket_links`, `tickets` ([[data-tickets]]).
- [ ] C2 Routes listed with operationId and who may call (REST table above).
- [ ] C3 MCP twins listed (`create_follow_up`; no link tool).
- [ ] C4 Settings and env vars: none.
- [ ] C5 Rules and edge cases numbered and cited (rules 1 to 48).
- [ ] C6 Events and audit actions listed (Events and audit).
- [ ] C7 UI pages and components named by path (UI).
- [ ] C8 Pinning tests named (Tests that pin it).
- [ ] C9 Related ADRs: none.
- [ ] C10 Open questions flagged (below).
- [ ] C11 Every fact a rebuilder needs is stated in this note.
- [ ] Feature-specific: the five link-type rules, the directional key, the follow-up flag set only by the follow-up action, the guest check order, and the copy rules by actor.

## Open questions

> [!question] Migration 000064 marks every existing `parent_child` link between two tickets of one requester, whether or not it was made by the follow-up action or the parent is Closed. So a hand-made link made before 1.3.0 between one requester's own tickets counts as that requester's one follow-up. DESIGN.md says the backfill is meant to keep real follow-ups counting. Is the wider match intended? (src: backend/internal/database/migrations/000064_ticket_links_follow_up.up.sql:1)

> [!question] A link is directional and the reverse pair is accepted. Nothing in the code or the schema refuses `A → B` and `B → A` with the same type. Should the reverse pair of a symmetric type such as `related_to` be refused? (src: backend/internal/database/migrations/000001_init.up.sql:150)


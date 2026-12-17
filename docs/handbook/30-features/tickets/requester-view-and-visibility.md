---
title: Requester view and visibility
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/requester_view.go
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/domain/ticket/cc.go
  - backend/internal/domain/ticket/scope.go
  - backend/internal/domain/ticket/filter.go
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/domain/viewer/viewer.go
  - backend/internal/server/ticket_access.go
  - backend/internal/server/ticket_scope.go
  - backend/internal/server/ticket_view.go
  - backend/internal/server/doors.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/handler_admin_audit.go
  - backend/internal/server/routes.go
  - backend/internal/server/handler_guest.go
  - backend/internal/server/handler_guest_position.go
  - backend/internal/domain/customfield/viewer_rules.go
  - backend/internal/database/ticketstore/ticketstore.go
design_sections:
  - What a requester sees of a ticket
  - Ticket CC recipients
migrations: ["000056", "000064", "000079"]
openapi_tags: [Tickets, Guest]
aliases: [requester view, ticket visibility]
---


# Requester view and visibility

This chapter says what each kind of caller sees of one ticket and which tickets a caller may open at all. A requester is a signed-in account that is not staff or an administrator, including a role the code does not recognise ([[glossary#Requester]]). A guest holds a link, not an account ([[glossary#Guest]]). Staff and administrators see the ticket as the database holds it, subject to the scope rules in [[groups-and-scope]].

A copy recipient is a third way in. A signed-in account that is copied on a ticket reaches that one ticket with the requester's shape (Rule 35). A copy that holds its own link reaches it as a guest does, with the guest shape (Rules 11 and 27). Both need the copy to reach the ticket (`viewer.CopyReach`: the switch on, the guest position not Off, and a guest's ticket only in Guest submission). The copy rules and the copy tiers are in [[copy-recipients]]; this chapter says only what a copy sees of the ticket and how it reaches it (Rules 1, 20 and 35).

**Spec:** `DESIGN.md`, section "What a requester sees of a ticket". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the allowed list of ticket keys a requester receives, the never list, the wrapper keys, the shaping of replies, attachments, custom field values and links for each kind of caller, the requester's own filters and queues, the way a copy recipient reaches a ticket, the rule that an invisible ticket answers as a missing one, and the mask on requester names in the history views.

Out: the viewer that says who is asking and what they may do ([[viewer-layer]]); the capability cells for each route ([[capability-table]]); who may file a ticket and on whose behalf ([[ticket-submission-by-role]]); the ticket states ([[ticket-lifecycle]]); the audit feed's contents and retention ([[audit]]); guest link issue and expiry ([[guest-access]]); attachment storage and download ([[attachment-download-only]]); the copy list itself, its tiers and its mail ([[copy-recipients]]).

See also [[copy-reach]] for what a copy recipient sees at each copy reach; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Concepts

- **Allowed list.** The keys a requester may receive, applied to the response on its way out. A new field is hidden until someone adds it to the list (Rules 2 and 4).
- **Never list.** Keys that the code has classified as not for requesters. The test fails when a ticket key is on neither list.
- **Wrapper key.** A key a response adds around a ticket, such as `replies` or `sla`. Only the names on the wrapper list survive for a requester.
- **Viewer kinds.** Anonymous, Guest, Requester, Staff and Admin. Staff and Admin are the two kinds for which `IsStaff` is true. Anything the viewer layer does not place elsewhere is a Requester (src: backend/internal/domain/viewer/viewer.go#KindOfRole). There is no copy kind: a copy is a per-ticket party, and a signed-in copy is a Requester with the copy row attached (src: backend/internal/domain/viewer/viewer.go#Viewer.CC) (src: backend/internal/domain/ticket/visibility.go#Service.Access).
- **Tracking number.** The public ticket identifier, for example `GHD-2026-000001`. A ticket is addressed by its UUID or its tracking number, in either letter case (src: backend/internal/domain/ticket/service.go#CanonicalIdentifier).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `tickets` | Read for every ticket response. The allowed list is applied to its JSON keys. `reporter_user_id` decides who may open a ticket (`CanView`). | [[data-tickets]] |
| `ticket_replies` | Read for the conversation. `internal` decides who gets a reply. `author_id` and the author's display name feed `author_name`. A copy's reply keeps its copy flag (`by_cc`) and the copy row it was written with, when that row still exists. | [[data-tickets]] |
| `ticket_ccs` | Read for a signed-in caller who is not the reporter, to find the live copy row that lets them reach the ticket (`Service.Access`). Written by the copy rules. | [[data-tickets]] |
| `ticket_links` | Read for the links panel. Staff only (`LinksFor`). | [[data-tickets]] |
| `attachments` | Read for each ticket's files. A requester gets the keys in Rule 13. | [[data-attachments]] |
| `ticket_custom_field_values` | Read for the ticket's held values, shaped by `Service.ValuesFor`. | [[data-custom-fields]] |
| `users` | Read to name the reporter on the staff Requester line, and the author of a reply. | [[data-identity-and-sessions]] |
| audit entries | Read for the history and audit routes, which a requester cannot call. | [[data-audit]] |

## Rules

1. Staff and administrators receive a ticket response unchanged. A guest is cut to the guest list instead (Rule 27). For anyone else (a requester, a copy recipient reaching the ticket through its copy row, a role nobody recognises, or a viewer nobody built), `FilterForViewer` keeps only the allowed-list keys and the wrapper keys, inside each top-level object or each object of a top-level array. (src: backend/internal/domain/ticket/requester_view.go#FilterForViewer) (spec: DESIGN.md, section "What a requester sees of a ticket")
2. The allowed list has 13 keys: `id`, `tracking_number`, `subject`, `description`, `description_format`, `status_id`, `priority`, `category_id`, `type_id`, `item_id`, `created_at`, `resolved_at`, `resolution_notes`. (src: backend/internal/domain/ticket/requester_view.go#RequesterTicketKeys) (test: backend/internal/domain/ticket/requester_view_test.go#TestRequesterKeys_EveryTicketKeyIsClassified)
3. The never list has 12 keys: `assignee_group_id`, `assignee_user_id`, `reporter_user_id`, `guest_email`, `guest_name`, `guest_phone`, `closed_at`, `updated_at`, `pending_since`, `sla_paused_seconds`, `reopen_count` and `source_channel`. The test pins both lists as exact sets. (src: backend/internal/domain/ticket/requester_view.go#requesterNeverTicketKeys) (test: backend/internal/domain/ticket/requester_view_test.go#TestRequesterKeys_EveryTicketKeyIsClassified)
4. A key that `Ticket` produces and that is on neither list fails the classification test, so a new ticket field is decided on purpose before anything ships. (test: backend/internal/domain/ticket/requester_view_test.go#TestRequesterKeys_EveryTicketKeyIsClassified)
5. `type_id` is withheld from a requester whose viewer does not carry the Types level, and `item_id` is withheld when either Types or Items is off, because an item hangs under a type. Staff are never cut. (src: backend/internal/domain/ticket/requester_view.go#FilterForViewer) (test: backend/internal/domain/ticket/requester_levels_test.go#TestFilterForViewer_WithoutTypesTheRequesterGetsNeitherTypeNorItem)
6. The wrapper keys a requester keeps are `sla`, `can_reopen`, `replies`, `warnings`, `follow_up`, `reply_match` and `custom_fields`. `links` is not one of them. Any other wrapper key is dropped. (src: backend/internal/domain/ticket/requester_view.go#requesterWrapperKeys) (test: backend/internal/domain/ticket/requester_view_test.go#TestFilterForViewer_RequesterSeesExactlyTheseKeys)
7. Values are not rewritten by the filter. Numbers are decoded with `UseNumber`, so an integer above 2^53 survives the round trip. (src: backend/internal/domain/ticket/requester_view.go#keepKeys) (test: backend/internal/domain/ticket/requester_view_test.go#TestFilterForViewer_BigIntegersSurviveUnchanged)
8. The SLA status, `can_reopen` and the quarantine marker are built only for staff and administrators. Any other role gets `"sla": null`. (src: backend/internal/server/ticket_view.go#Server.ticketViews) (test: backend/internal/server/ticket_view_roles_test.go#TestTicketViews_OnlyStaffAndAdminGetSLAAndCanReopen)
9. The `requester` line (`{name, email}`) is built only for staff and administrators, judged on the actor's role. A requester does not get the lookup. A copy recipient's actor is set to the requester role for the rest of the request, so a staff member reading a ticket as a copy gets no requester line either. The field is also off the allowed list, so the filter would drop it anyway. (src: backend/internal/server/ticket_view.go#Server.requesterFor) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (test: backend/internal/server/handler_ticket_requester_line_test.go#TestGetTicket_ARequesterIsNotSentTheRequesterLine) (test: backend/internal/server/ticket_cc_access_req_test.go#TestRequesterFor_NilForACC)
10. For staff, the requester is the reporting account's name and email, or the guest's name and email. A deleted account is still named. If the account cannot be read, the line is left out and the failure is logged. (src: backend/internal/server/ticket_view.go#Server.requesterOf) (test: backend/internal/server/handler_ticket_requester_line_test.go#TestGetTicket_TheRequesterLineSurvivesADeletedAccount)
11. A requester sees only public replies. `VisibleReplies` drops internal notes for every role that is not staff or administrator. A copy recipient at the reply-notes tier is the exception: it reads internal notes, read-only, and no other copy tier does (`seesNotes`). That tier exists only for a signed-in staff account that reaches the ticket as a copy (scope enforcement on, the ticket outside its scope), whose copy row is linked to the account and carries the staff grant (`cc.go#EffectiveCCAccess`). An administrator always opens a ticket as an administrator (`CanView`), never as a copy. Any viewer that is neither staff nor a requester (a guest on a guest link, an anonymous viewer, a viewer nobody built) gets the guest shape of each reply instead: `id`, `body`, `body_format`, `created_at`, `from_you` and `side`. `side` is `you`, `requester`, `copy` or `support`, read from the viewer's seat (`guestSide`). `from_you` is true only when `side` is `you`. A reply with no author and no copy row is the guest's own words on the guest's link; on a copy's own link, a reply with no author is the requester's (src: backend/internal/domain/ticket/requester_view.go#replyView) (src: backend/internal/domain/ticket/requester_view.go#guestSide) (src: backend/internal/domain/ticket/requester_view.go#RepliesFor) (src: backend/internal/domain/ticket/ticket.go#VisibleReplies) (test: backend/internal/server/handler_ticket_access_test.go#TestListReplies_HidesInternalNotesFromTheReporter) (test: backend/internal/server/handler_guest_test.go#TestGuest_FromYouDistinguishesTheTwoSides)
12. A requester's reply carries `id`, `body`, `body_format`, `created_at`, `author_name` and `copy_recipient`. The author's name is shown: a requester is told who answered, by display name, and never the author's id. A missing name reads "Unknown user". `copy_recipient` is `null` for a reply no copy wrote, and `{"self": true|false}` for a reply a copy wrote. It never carries the copy's address (`requesterCopy`). A copy at the reply-notes tier gets one more key, `internal`, so it can tell a note it may read from a public reply (`copyNotesReply`). (src: backend/internal/domain/ticket/requester_view.go#RepliesFor) (src: backend/internal/domain/ticket/requester_view.go#requesterCopy) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestRepliesFor_EmptyNameIsUnknownUser) The answer to a reply write (`ReplyFor`) is that reply shaped as the list shapes it for the same viewer. It is nil for an internal note the viewer may not read (`seesNotes`: anybody but staff, and a copy below the reply-notes tier). A copy's write answer carries no `internal` key, because `Server.AddReply` derives the copy tier again with the requester kind. (src: backend/internal/domain/ticket/requester_view.go#ReplyFor) (src: backend/internal/server/doors.go#Server.AddReply)
13. A requester gets these attachment keys: `id`, `filename`, `mime_type`, `size_bytes`, `created_at`, `detected_mime`, `sha256`, `virus_name`, `mismatch`, `reputation_url` and `quarantined`. `ticket_id` and the paid `reputation` verdict are never sent. The answer to an upload (`AttachmentFor`) uses the same list and fails closed to an empty object, never to the unfiltered row. (src: backend/internal/domain/ticket/requester_view.go#AttachmentFor) (src: backend/internal/domain/ticket/requester_view.go#AttachmentsFor) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestAttachmentsFor_RequesterNeverReputation)
14. A requester reads a custom field value as `field_def_id`, `field_name`, `field_type` and `value`. Only values that hold something are sent, and a value on a field that only a hidden level supplies is left out. A staff-only field (#603) is never shown to a requester or a copy: `Readable` is asked before every other rule, so its definition, its name, its id and any value it holds are left out whether the field is attached to the ticket's classification, detached from it or deactivated, and the keys `staff_only`, `locked_once_resolved` and `required_to_resolve` are never on a requester's value or form row (the locked flag is cleared on the copy of the definition a requester is given). A requester's value for a staff-only field sent at creation is dropped as `not_on_ticket`, as an id that names no field is. Requesters cannot write values after creation. (src: backend/internal/domain/customfield/viewer_rules.go#Service.ValuesFor) (src: backend/internal/domain/customfield/viewer_rules.go#Readable) (src: backend/internal/domain/customfield/viewer_rules.go#valueViewOf) (src: backend/internal/domain/customfield/viewer_rules.go#formFieldOf) (test: backend/internal/server/handler_ticket_view_door_test.go#TestTicketView_DoorShapesForTheViewer_CustomFields) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestValuesFor_StaffOnlyHiddenFromRequesterAndCC) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestRequesterKeys_StaffOnlyIsNeverOnAValueView) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestFormFieldsFor_StaffOnlyKeyNeverReachesARequester)
15. Links are staff data. `LinksFor` returns an empty list to anyone who is not staff or administrator, copy recipients included. Staff in scope see a link only when they may open both of its ends. (src: backend/internal/domain/ticket/requester_view.go#LinksFor) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestLinksFor_NotStaffGetsNone)
16. The conversation is read at `GET /api/v1/tickets/{id}/replies`. The single-ticket read at `GET /api/v1/tickets/{id}` does not include replies; only the MCP `get_ticket` tool adds the thread. (src: backend/internal/server/handler_tickets.go#Server.handleGetTicket) (src: backend/internal/server/handler_tickets.go#Server.handleListReplies) (src: backend/internal/mcp/server.go#Server.handleGetTicket)
17. The status timeline and the audit feed are behind a route group that admits only staff and administrators. The group sits inside the `/tickets/{id}` subtree, after the access gate of Rule 23. On a ticket a requester may open (their own, or one they are copied on), the group refuses with 403 before the handler runs. On any other ticket the 404 of Rule 23 comes first. (src: backend/internal/server/routes.go#Server.ticketRouter) (test: backend/internal/server/handler_ticket_audit_test.go#TestListTicketAudit_WithholdsAssignmentActorFromReportingUser)
18. A requester lists tickets as their own. The list filter refuses any parameter that reads what a requester is never sent. The refusal is a 403 that names the parameter, in the words "<param> is not available to requesters". The ten refused parameters are `reporter_id`, `requester`, `updated_after`, `updated_before`, `assignee_user_id`, `assignee_group_id`, `source_channel`, `sla`, `held_by` and `awaiting_reply`. A sort on a key a requester may not see is refused the same way ("sort by <key> is not available to requesters"), and `type_id` or `item_id` at a level the viewer does not see is refused with "<param> is not available to this account". (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (test: backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_FilterByRole)
19. A requester has no queues. Scope `unassigned` and `all` are refused with 403 "only admins can use this scope" for a requester. Other scopes answer with the requester's own tickets. (src: backend/internal/domain/ticket/scope.go#ResolveQueue) (test: backend/internal/domain/ticket/scope_test.go#TestResolveQueue)
20. `CanView` lets a requester open a ticket only when `reporter_user_id` is the requester's own id. Group membership and category scope do not widen this. This is the reporter arm of the access decision, not the whole of it: Rule 35 adds the copy arm. (src: backend/internal/domain/ticket/visibility.go#CanView) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_ReportingUser)
21. Staff with scope enforcement on may open a ticket they reported, a ticket assigned to them, a ticket assigned to one of their groups, or a ticket in a category or type their groups cover. With enforcement off they may open every ticket. (src: backend/internal/domain/ticket/visibility.go#CanView) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_Staff) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_EnforcementOffStaffSeesAll)
22. A viewer with no kind, an unknown kind, an anonymous viewer and a guest viewer can open no ticket through `CanView`. The guest routes check the guest's own ticket themselves. (src: backend/internal/domain/ticket/visibility.go#CanView) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_AnonymousAndGuestSeeNothing)
23. A ticket the caller may not open is answered with the same 404 a missing ticket gets, for the same identifier. The answer is status 404, code `not_found`, and message `not found: ticket <identifier>`, where the identifier is the UUID in lower case or the tracking number trimmed and upper-cased (`CanonicalIdentifier`). An identifier that matches no ticket gets the same answer. The route gate asks `Service.Access` (Rule 35) and answers this 404 for the whole `/tickets/{id}` subtree, so PATCH, replies, links and tags are covered as well as the read. This replaced a 403 that let a signed-in user tell which tickets existed (#174). (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/server/ticket_access.go#ticketNotFound) (src: backend/internal/database/ticketstore/ticketstore.go#TicketNotFoundError) (test: backend/internal/server/handler_ticket_access_test.go#TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket)
24. A link's target is checked as well as the ticket in the path, because a link names a second ticket in its body. The check asks `CanView`, not `Access`. (src: backend/internal/server/ticket_access.go#Server.canViewTicketID) (test: backend/internal/server/handler_ticket_access_test.go#TestAddLink_ChecksTheTargetTicketToo)
25. The tracking-number form of `{id}` goes through the same gate as the UUID form. (test: backend/internal/server/handler_ticket_access_test.go#TestTicketSubtree_TrackingNumberIsAlsoGated)
26. The list door sets the visibility mode from the viewer. Non-staff get the reporter mode. Staff get the scoped mode when enforcement is on and the full mode when it is off. A requester's list is the reporter mode, and it takes the tickets they are copied on only as Rule 35 and `relation` allow. (src: backend/internal/domain/ticket/visibility.go#TicketVisibility) (src: backend/internal/server/doors.go#Server.ListTickets) (test: backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility)
27. A guest receives only `tracking_number`, `subject`, `description`, `description_format` and `created_at`, plus the wrapper keys `status` (the status name), `replies` and `has_follow_up`. The guest response does not carry the requester's wider list. The guest read builds this map itself and then passes it through `FilterForGuest` (`guestJSON`), which keeps only these keys and answers an empty object if filtering fails. The requester filter does not run on it. (src: backend/internal/server/handler_guest.go#Server.handleGuestGetTicket) (src: backend/internal/server/handler_guest.go#guestJSON) (src: backend/internal/domain/ticket/requester_view.go#FilterForGuest) (test: backend/internal/domain/ticket/requester_view_test.go#TestFilterForGuest_IsASubsetOfTheRequesterList)
28. For a closed ticket with a follow-up, the requester receives `follow_up` with the id and tracking number of the new ticket. A guest receives only the boolean `has_follow_up`. (test: backend/internal/domain/ticket/requester_view_test.go#TestFilter_TheFollowUpReachesTheRequesterAndTheGuestIsToldOnlyThatThereIsOne)
29. A requester's search match is shown as `reply_match` only when it came from the public conversation. The search never reads an internal note for a requester. (src: backend/internal/domain/ticket/requester_view.go#requesterWrapperKeys) (test: backend/internal/domain/ticket/requester_view_test.go#TestReplyMatch_IsARequesterWrapperKeyAndNotAGuestKey)
30. The audit feed names a requester as "Requester" when the requester-name mask applies to that view. The mask is on by default: an unset or unrecognised setting reads as `everywhere`. (src: backend/internal/server/handler_admin_audit.go#auditActorName) (src: backend/internal/domain/admin/service.go#Service.AuditMaskRequesterNames) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAudit_RequesterNameMasking)
31. The status timeline names a requester the same way, under the ticket-log view of the same setting. A deleted account is withheld in both views. (src: backend/internal/server/handler_tickets.go#Server.maskStatusHistory) (test: backend/internal/server/handler_status_history_mask_test.go#TestStatusHistory_RequesterNameIsMaskedLikeTheActivityFeed)
32. The audit feed's before and after values are shown to staff when `staff_can_view_ticket_change_history` is on. A staff member who may see follow entries (`staff_can_view_follow_audit`) also gets the before and after of `followed` and `unfollowed` entries, whatever the change-history setting. Every value shown is redacted by `audit.Redact`. Administrators always see them, and requesters never reach the feed. (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit) (src: backend/internal/domain/admin/service.go#Service.StaffCanViewTicketChangeHistory) (src: backend/internal/domain/admin/service.go#Service.StaffCanViewFollowAudit)
33. A requester's reply never carries `author_id`, `ticket_id`, `internal` or `notify_customer`; the one exception is `internal` for a copy at the reply-notes tier (Rule 12). The reply keys a requester gets and the never list are held to the `Reply` struct by a test. (src: backend/internal/domain/ticket/requester_view.go#requesterNeverReplyKeys) (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestRequesterKeys_EveryReplyKeyIsClassified)
34. A restricted session (a sign-in that finished its first step, on an account that holds a second factor, where the session did not prove the factor the account holds now: it verified none, or the TOTP or passkey it used has since been replaced or removed; an SSO sign-in and a sign-in still owing its second step are never restricted, `auth.Restricted`) is refused every route in the REST table below except `GET /api/v1/guest/ticket`, and every MCP tool, with `403 mfa_cleanup_required` before the checks in rules 1 to 33 run. A requester whose session is restricted is refused the same way. The cleanup gate sits ahead of routing in `Server.buildRouter`, and ahead of the MCP tools in `Server.ProtectMCP`. The guest route `GET /api/v1/guest/ticket` is on the cleanup allow list, so the gate admits it and the guest token decides. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession)
35. A signed-in account that is not the reporter reaches a ticket as a requester when all three hold: the copy reaches this ticket (`viewer.CopyReach`, built with the viewer from `ticket_cc_enabled`, `guest_submission_enabled` and `guest_cc_enabled`: it is `CopyReachNone` when the switch is off or the position is Off, `CopyReachAccountTickets` in Copy recipients only, and `CopyReachAll` in Guest submission; a guest's ticket needs `CopyReachAll`), the account has a live copy row on that ticket (`ticket_ccs`: the row names the account, and the account is not deleted, not disabled and not a service account), and the account is not staff in scope (Rule 21 decides that first). The access decision is `Service.Access`: it tries `CanView` first and reads the copy row only after `CanView` says no. A copy is then shaped as a requester (`AsCopy`): kind Requester, no staff scope, the copy row attached, and the requester levels (`CopyViewer`). Its credential and door are unchanged. With no reach (the switch off, the position Off, or a guest's ticket short of Guest submission), a copy row opens nothing and the answer is the 404 of Rule 23. A copy at the read tier is refused the reply write and the upload (see [[copy-recipients]]). (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy) (src: backend/internal/domain/ticket/visibility.go#Service.CopyViewer) (test: backend/internal/server/cc_position_access_test.go#TestCCAccess_SignedInCopyFollowsThePosition) (test: backend/internal/domain/ticket/access_test.go#TestAccess_Table) (test: backend/internal/domain/ticket/access_test.go#TestAsCopy_IsRequesterShaped) (test: backend/internal/server/ticket_cc_access_test.go#TestCCPersona_StaffIsAUserCC)

## Edge cases

1. A requester asks for another person's ticket, by UUID or by tracking number. The answer is the 404 that a missing ticket gets. (test: backend/internal/server/handler_ticket_access_test.go#TestTicketSubtree_RefusesAnUnrelatedReportingUser)
2. A requester asks for a ticket in a category that a staff member covers, which the requester did not report and is not copied on. The answer is the same 404. (src: backend/internal/domain/ticket/visibility.go#CanView) No test pins this case on its own; the reporter-only rule is pinned by Rule 20.
   > [!question] Whether a covered category should ever widen a requester's view is a spec question, not a code one: the code gives a requester no scope at all (`CanView`, Requester arm).
3. A requester whose account is in a group does not see that group's tickets. Membership of a group does not widen the reporter rule. (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_ReportingUser)
4. A requester reads their own thread and sees the public replies only. An internal note is never in the body. (test: backend/internal/server/handler_ticket_access_test.go#TestListReplies_HidesInternalNotesFromTheReporter)
5. A requester sends `scope=unassigned` or `scope=all`. The answer is 403 "only admins can use this scope". (test: backend/internal/domain/ticket/scope_test.go#TestResolveQueue)
6. A requester sends any of the ten parameters in Rule 18, for example `requester=`, `reporter_id=`, `assignee_user_id=`, `source_channel=`, `held_by=` or `awaiting_reply=`. The answer is 403 with the parameter's name. (test: backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_FilterByRole)
7. A viewer whose levels do not include Types gets a ticket with `type_id` and `item_id` removed. (test: backend/internal/domain/ticket/requester_levels_test.go#TestFilterForViewer_WithoutTypesTheRequesterGetsNeitherTypeNorItem)
8. A requester's ticket filed for them by staff shows no requester line, and the staff member's name and address are not in the body. (test: backend/internal/server/handler_ticket_requester_line_test.go#TestGetTicket_ARequesterIsNotSentTheRequesterLine)
9. A reply whose author has no display name is shown to a requester as "Unknown user". Staff rows keep the empty name as built. (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestRepliesFor_EmptyNameIsUnknownUser)
10. A zero-value viewer, which is how a route that built none looks, loses `type_id`, `item_id` and `reopen_count` from the response. The test checks those three keys only. (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestFilterForViewer_AnonymousFailsClosed)
11. A requester lists tickets and reads each one's `sla` as `null`, not as absent. The key stays so the response has the same shape. (src: backend/internal/server/ticket_view.go#Server.ticketViews)
12. A requester reads a ticket that has links over MCP `get_ticket`. The links query runs, `LinksFor` gives none, and the response has no `links` key. The REST single-ticket read builds no thread and runs no links query, and `GET /tickets/{id}/links` is refused with 403 by the route group. (src: backend/internal/server/doors.go#Server.addThread) (test: backend/internal/server/mcp_ticket_views_test.go#TestMCP_GetTicket_RequesterHasNoLinks)
13. A requester's ticket with no type, item, resolution or resolved date carries no `type_id`, `item_id`, `resolution_notes` or `resolved_at` key. Those four `Ticket` fields are `omitempty`, so the empty value is absent, not `null`. No test pins this. (src: backend/internal/domain/ticket/ticket.go#Ticket.TypeID)
14. A copy recipient opens the ticket it is copied on. The answer is 200 in the requester shape: no requester line, no links, `sla` is `null`, and its own copy reply marked `copy_recipient: {"self": true}`. A copy at the read tier that posts a reply is refused by the service before the lifecycle rule runs. The copy's full rules are in [[copy-recipients]]. (test: backend/internal/server/ticket_cc_access_test.go#TestCCPersona_StaffCopyGetsTheCopyViewAndNoPower) (test: backend/internal/domain/ticket/cc_reply_test.go#TestReply_CopyRecipientShape) (test: backend/internal/domain/ticket/requester_side_test.go#TestCanAccessUpdate_Table) (test: backend/internal/domain/ticket/requester_side_test.go#TestReply_ReadOnlyCCRefusedByTheService)
15. A signed-in requester whose copy row was removed gets the 404 of Rule 23 on the next request. No copy row is cached in the viewer between requests. No test pins this on its own; the copy read is `Service.Access` on each request. (src: backend/internal/domain/ticket/visibility.go#Service.Access)

> [!question] DESIGN.md gives the generic 404 for guest links (see the Guest Submission section), but this note's 404 rule for a signed-in requester or staff member comes from the code comment on `ticketNotFound` and from issue #174. No DESIGN.md section states it for signed-in callers. Confirm that the spec is meant to cover it.

> [!question] The comment on `requesterRules` in `filter.go` says `assignee_user_id` "is sent to requesters". The never list and the test say it is not. Which is right? The code behaviour matches the never list (Rule 3); the comment looks stale. (src: backend/internal/domain/ticket/filter.go#requesterRules)

> [!question] The comment on `EffectiveCCAccess` in `cc.go` says a staff account reached as the CC persona, out of scope, "gets the requester's tier" (the comment on `TestEffectiveCCAccess_ActingKindNotStoredRole` says the same in other words: the acting kind is Requester, so the stored role grants nothing). `Service.Access` passes the viewer's kind before the copy shape is applied, so that account gets `reply_notes` on a staff-granted linked row, and `TestAccess_Table` pins it. DESIGN.md (section "Ticket CC recipients") says `Access` computes the tier from the acting kind before the downgrade, and Rule 11 gives that account the reply-notes tier. Which is meant? (src: backend/internal/domain/ticket/cc.go#EffectiveCCAccess) (src: backend/internal/domain/ticket/visibility.go#Service.Access)

## Flows

A signed-in requester opens one ticket. The root middleware only identifies the caller and checks the role. The access gate runs inside the `/tickets/{id}` subtree, before any handler, and it is where a copy recipient is given the requester viewer. The filter runs on the way out.

```mermaid
sequenceDiagram
    participant R as Requester
    participant M as Route middleware
    participant G as requireTicketAccess
    participant A as Service.Access
    participant H as handleGetTicket / TicketView
    participant F as FilterForViewer
    R->>M: GET /api/v1/tickets/{id}
    M->>M: RequireRole, RequireMFA, RequireResource, BuildViewer
    M->>G: route under /tickets/{id}
    G->>G: ByIdentifier, then Access
    A->>A: CanView (reporter, or staff in scope)
    alt CanView says no
        A->>A: does the copy reach this ticket (CopyReach), and is there a live copy row?
    end
    alt not open
        G-->>R: 404 not_found, same body as a missing ticket
    else open
        G->>G: copy persona: viewer becomes a requester
        G->>H: ticket in context
        H->>H: ticketViews (no SLA), requesterFor (nil), follow-up ref when Closed
        H->>F: ticket as built, viewer
        F-->>R: allowed keys and wrapper keys only
    end
```

Caption: the order a requester's read of one ticket follows, from the route to the filtered answer, including the copy arm of the access decision. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/server/doors.go#Server.TicketView)

A list call takes a different route through the same rules. The list door parses the filter, refuses requester-forbidden parameters, sets the visibility mode from the viewer, resolves the queue, and then reads the page. (src: backend/internal/server/doors.go#Server.ListTickets)

**When the requester changes (#857).** Visibility is decided on each request from the ticket's current requester, so a change applies from the next request. The old account requester gets `404` for the ticket from then on, and the new one gets all of it, earlier replies included. Staff and administrators who can see a ticket through their group or category scope keep it. A scoped staff member who could see the ticket only because they reported it loses it when the requester changes, and gets `404` from then on. A copy recipient who becomes the requester is removed from the copies in the same change. A guest's link for the old address stops working (see [[guest-access]]). A mail queued before the change may still reach the old address.

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/tickets` | `listTickets` | Capability `list.own` for a requester, who gets their own tickets (Rules 18, 19, 26), and, as far as their copy reaches (Rule 35), the tickets they are copied on through `relation`, from a browser session only: a requester's OAuth client (a requester owns no API key) that sends `relation=cc` or `all` is refused 403 `session_required`. Queue capabilities (`list.queues`, `list.available`, `list.all`) are for staff. |
| GET | `/api/v1/tickets/{id}` | `getTicket` | Capability `ticket.read`, through the access gate. A requester gets own tickets and copied tickets; anything else is the 404 (Rule 23). |
| GET | `/api/v1/tickets/{id}/replies` | `listReplies` | Behind the access gate; the `ticket.read` cell applies. A requester gets public replies only (Rule 11). |
| GET | `/api/v1/tickets/{id}/attachments` | `listAttachments` | Capability `ticket.attachments.read`. A requester gets own or copied tickets, with the keys in Rule 13. |
| GET | `/api/v1/tickets/{id}/custom-fields` | `listTicketCustomFields` | Capability `fields.values.read`. A requester gets the values in Rule 14. |
| GET | `/api/v1/tickets/{id}/links` | `listLinks` | Capability `ticket.links.read`. Staff and administrators only (route group); a requester gets 403 from the route (Rule 15). |
| GET | `/api/v1/tickets/{id}/history` | `listStatusHistory` | Capability `ticket.history`. Staff and administrators only (route group); a requester gets 403 from the route (Rule 17). |
| GET | `/api/v1/tickets/{id}/audit` | `listTicketAudit` | Capability `ticket.audit`. Staff and administrators only (route group); a requester gets 403 from the route (Rules 17 and 32). |
| GET | `/api/v1/guest/ticket` | `guestGetTicket` | Guest by link (the `ticket.read` cell for a guest). Answers 404 when guest submission is off, for the guest's own link; a copy's own link is gated by `ticket_cc_enabled` and the guest position (`admin.CopyReachOf`), and on a guest-filed ticket by guest submission too (Rules 27 and 35, see the Configuration section). |

The capability cells are the ones [[capability-table]] owns; the capability names above are the constants in the capability package. (src: backend/internal/domain/capability/caps.go#TicketRead)

### MCP tools

| Tool | REST twin | Who may call |
|---|---|---|
| `get_ticket` | `GET /api/v1/tickets/{id}` with the replies, links and custom fields added | Any signed-in user for a ticket they may open. Links are not sent to a requester (Rule 15, Edge case 12). |
| `list_tickets` | `GET /api/v1/tickets` | Any signed-in user, for their own tickets. MCP `list_tickets` takes no `relation` argument, so it never lists copied tickets, whatever credential calls it (a browser session reaches MCP too) ([[ticket-list-views-and-filters#Rules]] rule 34). (src: backend/internal/mcp/server.go#listQuery) |
| `list_attachments` | `GET /api/v1/tickets/{id}/attachments` | Any signed-in user for a ticket they may open. |

The MCP tools are classified for a requester field by field in the MCP package; a tool that is not classified fails that package's test (test: backend/internal/mcp/requester_tools_test.go#TestEveryToolIsClassifiedForRequesterTicketFields).

### UI

- `frontend/src/pages/TicketDetailPage.tsx`: the staff ticket page. It shows the Requester line only when `ticket.requester` is present. A requester's page does not get that field (test: frontend/src/pages/ticket-detail-requester.test.tsx#"is not shown to a requester, whatever the response carries"). The history row names a masked requester as "Requester (name hidden)".
- `frontend/src/pages/GuestTicketViewPage.tsx`: the guest's view of a ticket, which renders the guest shape.

See [[fe-pages]] for the page list.

![Closed ticket as the requester sees it: a read-only notice pointing to Create follow-up, the description and the timeline](../../assets/screenshots/27-closed-ticket-requester.png)

*Screen: closed ticket, requester view, signed in as Taylor Brooks (user), main seed. Shot 27-closed-ticket-requester.png, captured at 7ca7e671078d.*

## Configuration

- `audit_mask_requester_names` (settings key, see [[settings]]): values `admin_log`, `ticket_log` and `everywhere`. The settings handler refuses any other value. Unset, or a stored value that is not one of the three, reads as `everywhere` (src: backend/internal/domain/admin/service.go#Service.AuditMaskRequesterNames). What each value masks: `everywhere` masks the admin log and every ticket's activity feed and status timeline. `admin_log` masks the admin log only. `ticket_log` masks the ticket feed and the status timeline only. A masked entry is named "Requester" and keeps its `actor_id`; the feed flags it `actor_masked` and the timeline `changed_by_masked`. A deleted account is withheld in both views (src: backend/internal/server/handler_admin_audit.go#Server.masksRequestersIn) (src: backend/internal/server/handler_tickets.go#Server.maskStatusHistory).
- `staff_can_view_ticket_change_history` (settings key): when on, staff see before and after values in the audit feed. Off by default (src: backend/internal/domain/admin/service.go#Service.StaffCanViewTicketChangeHistory).
- `staff_can_view_follow_audit` (settings key): when on, staff see follow and unfollow entries, and their before and after values whatever the change-history setting (Rule 32). Administrators always see them and requesters never do (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit).
- `guest_submission_enabled` (settings key): when off, the guest ticket and guest ticket read routes answer 404 (src: backend/internal/server/handler_guest.go#Server.handleGuestGetTicket). This holds for the guest's own link. A copy's own link is admitted while `ticket_cc_enabled` is on and the guest position is not off (guest submission or `guest_cc_enabled` on). On a ticket a guest filed it also needs guest submission on, because a copy must not outlive the original (see [[copy-recipients]]). (src: backend/internal/server/handler_guest_position.go#guestLinkMayReach) (src: backend/internal/server/handler_guest_position.go#ccLinkMayReach) (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_OnGuestTicketNeedsSubmission) (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_DiesWhenTicketCCIsOff)
- `guest_cc_enabled` (settings key, see [[copy-recipients]]): with guest submission off, it is what keeps the guest position at copy-recipients-only, so a copy's own link, and a signed-in copy, on an account's ticket still reads. With both off, the position is Off and every copy's link is refused (src: backend/internal/domain/admin/service.go#PositionOf).
- `ticket_cc_enabled` (settings key, see [[copy-recipients]]): default off. When off, a copy row reaches nothing (Rule 35) and a requester's list takes no copied tickets (Rule 26). It is one of the three switches that make `viewer.CopyReach`: the position Off also reaches nothing, and Copy recipients only leaves a guest's tickets out (src: backend/internal/domain/admin/settings.go#KeyTicketCCEnabled) (src: backend/internal/domain/ticket/visibility.go#Service.Access).
- `ticket_scope_enforced` (settings key, see [[groups-and-scope]]): with it off, staff see every ticket and the scoped visibility mode is not used (src: backend/internal/domain/ticket/visibility.go#TicketVisibility). The levels and this switch are read together in `Server.buildViewer` (src: backend/internal/server/viewer.go#Server.buildViewer).

No environment variable is read by this part.

## Events and audit

This part writes no events and no audit entries. It reads them. The audit feed for a ticket is written by the ticket service, and this part decides who reads which parts of it (see [[audit]] and [[events-and-outbox]]).

## Security notes

- The allowed list is the control. A new field is hidden from requesters by default, and the classification test is what makes that true.
- The 404 for an invisible ticket removes an existence oracle. Tracking numbers are sequential, so a 403 would let a signed-in user count them (#174).
- A requester is never sent the assignee, the assignee group, the reporter id, or the guest's contact details. They are on the never list.
- A reply never tells a requester or a copy which address wrote it: `copy_recipient` carries only `self` for them. On a reply, the copy's address is shown to staff only, from the `cc_email` stored on the reply (Rule 12; `requester_view.go#staffCopy`). The copy list is a different surface: there a requester reads every row's address and a copy reads only its own (`Server.ccListFor`, `handler_ccs.go`; [[copy-recipients]]).
- The reputation verdict for an attachment is a paid lookup. A requester gets the free link and never the verdict (Rule 13).
- Staff names in a requester's reply are shown by display name only (Rule 12). The author's id is not sent.
- The requester-name mask defaults to `everywhere`, and it cannot be switched off: the only other values are `admin_log` and `ticket_log` (see Configuration). Under `admin_log`, the admin log masks requester names, but the feed and timeline of each ticket show them to the staff who may open that ticket, because the ticket views are read only through the access gate. Under `ticket_log`, the admin log shows them, which only administrators read. [[adr-0026-audit-access-retention-provenance]] records the audit access decisions.
- Authorisation for each route is decided by the route group and by the capability table. The 404 gate is a middleware on the subtree, so a route added under `/tickets/{id}` cannot skip it (test: backend/internal/server/ticket_access_routes_test.go#TestTicketRoutes_AreAllBehindTheAccessGate).

## Tests that pin it

- `backend/internal/domain/ticket/requester_view_test.go#TestRequesterKeys_EveryTicketKeyIsClassified`: the two lists are exact and disjoint, and every ticket key is on one of them.
- `backend/internal/domain/ticket/requester_view_test.go#TestFilterForViewer_RequesterSeesExactlyTheseKeys`: the requester's wrapped ticket keeps exactly the ticket keys and the wrapper keys named in Rules 2 and 6.
- `backend/internal/domain/ticket/requester_view_test.go#TestFilterForGuest_IsASubsetOfTheRequesterList`: the guest list is a subset of the requester's.
- `backend/internal/domain/ticket/viewer_shapes_test.go#TestRepliesFor_RequesterDropsAuthorIDAndNotify`: the requester's reply has no author id and no notify flag, and internal notes are gone.
- `backend/internal/domain/ticket/viewer_shapes_test.go#TestRepliesFor_AnythingButARequesterFailsClosedToTheGuestShape`: a viewer that is not a requester gets the guest reply shape.
- `backend/internal/domain/ticket/viewer_shapes_test.go#TestAttachmentsFor_RequesterNeverReputation`: the reputation verdict and the ticket id are never sent to a requester.
- `backend/internal/domain/ticket/visibility_test.go#TestCanView_ReportingUser`: a reporter sees only their own ticket, whatever their groups.
- `backend/internal/domain/ticket/visibility_test.go#TestCanView_AnonymousAndGuestSeeNothing`: no anonymous, guest or unknown-kind viewer may open a ticket through `CanView`.
- `backend/internal/domain/ticket/access_test.go#TestAccess_Table`: the reporter, staff in scope and copy rows, with the copy switch on and off.
- `backend/internal/domain/ticket/scope_test.go#TestResolveQueue`: the requester's queue answers for every scope and every visibility mode.
- `backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_FilterByRole`: each staff-only filter parameter is refused to a requester with its own message.
- `backend/internal/server/ticket_access_routes_test.go#TestTicketRoutes_AreAllBehindTheAccessGate`: every `/tickets/{id}` route is behind `requireTicketAccess`.
- `backend/internal/server/handler_ticket_access_test.go#TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket`: a hidden ticket answers byte-for-byte like a missing one, by UUID and by tracking number. Its third subtest, "link target_id", does not pin the link-target property (see Open questions).
- `backend/internal/server/handler_ticket_access_test.go#TestTicketSubtree_RefusesAnUnrelatedReportingUser`: a reporter is refused on the whole subtree, with 404.
- `backend/internal/server/handler_ticket_view_door_test.go#TestTicketView_DoorShapesForTheViewer_CustomFields`: a requester reads four custom field keys and no ticket id.
- `backend/internal/server/handler_admin_audit_hardening_test.go#TestAudit_RequesterNameMasking`: the audit feed shows a requester as "Requester" when the mask is on.
- `backend/internal/server/handler_status_history_mask_test.go#TestStatusHistory_RequesterNameIsMaskedLikeTheActivityFeed`: the timeline uses the same mask as the feed.
- `frontend/src/pages/ticket-detail-requester.test.tsx#"is not shown to a requester, whatever the response carries"`: the page never shows the Requester line to a requester.

## Rebuild checklist

- [ ] C1 tables listed and linked: `tickets`, `ticket_replies`, `ticket_ccs`, `ticket_links`, `attachments`, `ticket_custom_field_values`, `users`, and the audit tables ([[data-tickets]], [[data-attachments]], [[data-custom-fields]], [[data-identity-and-sessions]], [[data-audit]]).
- [ ] C2 routes listed with operationId and the capability row: see the REST table.
- [ ] C3 MCP twins listed: see the MCP table.
- [ ] C4 settings keys and environment variables linked: `audit_mask_requester_names`, `staff_can_view_ticket_change_history`, `staff_can_view_follow_audit`, `guest_submission_enabled`, `guest_cc_enabled`, `ticket_cc_enabled`, `ticket_scope_enforced` ([[settings]]). No environment variable.
- [ ] C5 rules and edge cases numbered and cited: Rules 1 to 35, Edge cases 1 to 15.
- [ ] C6 events and audit actions listed: none written here; the audit reads are named in Rules 30 to 32.
- [ ] C7 UI pages named by path: see the UI list.
- [ ] C8 pinning tests named: see Tests that pin it.
- [ ] C9 related ADRs linked: [[adr-0013-viewer-layer]], [[adr-0015-capability-table]], [[adr-0026-audit-access-retention-provenance]].
- [ ] C10 open questions flagged: question callouts above.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: a rebuild builds the allowed and never lists as exact sets, and a test fails when a ticket field is on neither. It answers a hidden ticket with the same 404 as a missing one. It names the requester only in staff views, and it sends an empty list of links to anyone who is not staff. It lets a copy recipient reach a ticket only through the live copy row and the copy's reach (switch and guest position), in the requester shape.

## Open questions

> [!question] Rule 23 is recorded in the code and in #174. Whether DESIGN.md should state it for signed-in callers is open (see the callout under Edge cases).

> [!question] The 404 for a ticket in a covered category, which the requester did not report, is not pinned by its own test (Edge case 2).

> [!question] The "link target_id" subtest of `TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket` posts to `/links` as a requester. Links are a staff route group, which refuses a requester with 403 `forbidden` before the handler runs, so both bodies are equal for that reason and the subtest does not test the property that a hidden link target answers as a missing one. The staff case is pinned by a different test: `TestAddLink_ChecksTheTargetTicketToo` asserts the 404 and that no link is written, for a scoped staff member, but not byte equality. No committed test compares the two bodies for staff.

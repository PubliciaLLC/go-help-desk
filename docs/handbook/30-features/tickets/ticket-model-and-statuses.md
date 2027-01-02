---
title: Ticket model and statuses
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/create.go
  - backend/internal/domain/ticket/reply.go
  - backend/internal/domain/ticket/status.go
  - backend/internal/domain/ticket/assignment.go
  - backend/internal/domain/ticket/links.go
  - backend/internal/domain/ticket/statuses.go
  - backend/internal/domain/ticket/update.go
  - backend/internal/domain/ticket/create_rules.go
  - backend/internal/domain/capability/caps.go
  - backend/internal/domain/capability/tools.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/ticket/reply_rules.go
  - backend/internal/domain/ticket/statuses_with_counts.go
  - backend/internal/server/handler_admin_statuses.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/server/respond.go
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/queries/tickets.sql
  - backend/queries/statuses.sql
design_sections:
  - Tickets (v1)
  - Closed is terminal and read-only
migrations:
  - "000001"
  - "000007"
  - "000028"
  - "000055"
  - "000056"
openapi_tags:
  - Tickets
  - "Admin: Statuses"
aliases: [ticket fields, statuses, tracking number, priority, source channel, replies]
---
# Ticket model and statuses

A ticket is one request for help. This chapter covers what a ticket holds, how it is numbered,
how its validation works, the status list an administrator edits, priority, the channel a ticket
arrived by, who may assign it, and the reply thread. Staff, administrators, account holders
(requesters), guests, API keys and OAuth clients, and MCP clients all reach the same ticket
record through different doors.

**Spec:** `DESIGN.md`, section "Tickets (v1)", and the status rules in DESIGN.md under "Closed is
terminal and read-only" (they sit in the Ticket Lifecycle part of the spec). This note maps the
spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the ticket record and its fields, subject and description validation, tracking numbers, the
`ticket_prefix` setting, the status table and its admin rules, priority, the source channel,
who may assign and to whom, the reply thread (append-only, internal notes, who may post), and a
pointer to attachments.

Out:
- The status state machine, resolve, close, reopen and auto-close: [[ticket-lifecycle]].
- Who may create a ticket, by persona, and filing on behalf: [[ticket-submission-by-role]].
- Follow-ups and links between tickets: [[follow-ups-and-linked-tickets]].
- What a requester or guest sees of a ticket: [[requester-view-and-visibility]].
- Column types and indexes: [[data-tickets]].
- Category, type and item: [[cti-classification]]. Reply and description text formats: [[text-formatting]].
- SLA fields and pause: [[sla-tracking]]. Attachments: [[attachment-upload-and-storage]] and [[attachment-download-only]].

See also [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Concepts

- **Ticket**: the record, see [[glossary#Ticket]].
- **Tracking number**: the human identifier, for example `GHD-2026-000001`. Rule 12 below.
- **Status**: a row in the `statuses` table that a ticket points at. See [[glossary#Status]].
- **System status**: a status of kind `system`. There are three: New, Resolved and Closed.
- **Custom status**: a status of kind `custom`. An administrator may add, retire and delete it.
- **Priority**: one of four fixed values, `critical`, `high`, `medium`, `low`.
- **Source channel**: how the ticket arrived, one of five values. Derived by the server.
- **Assignee**: a staff member or administrator, a group, or both.
- **Reply**: a message on the thread. An **internal note** is a reply that only staff see.

## Data

| Table | Role here | Data note |
|---|---|---|
| `tickets` | The ticket row, overwritten as it changes | [[data-tickets#tickets]] |
| `statuses` | The status list, seeded with five rows | [[data-tickets#statuses]] |
| `ticket_seq` | The sequence behind the tracking number | [[data-tickets#ticket_seq]] |
| `ticket_replies` | The reply thread | [[data-tickets#ticket_replies]] |
| `ticket_status_history` | One row per status change, read by delete checks | [[data-tickets#ticket_status_history]] |
| `ticket_links` | Links, read here only as far as the viewer rules go | [[follow-ups-and-linked-tickets]] |

The ticket struct, with the wire name of each field (`json:` tag) (src: backend/internal/domain/ticket/ticket.go#Ticket):

| Field (wire name) | What it holds | Shown to requesters |
|---|---|---|
| `id`, `tracking_number`, `created_at`, `updated_at` | Identity and times | Yes, through the requester view |
| `subject`, `description`, `description_format` | The request text and its format (`plain` or `markdown`) | Yes |
| `source_channel` | How the ticket arrived | No. Staff and administrators only |
| `category_id`, `type_id`, `item_id` | The classification | Per the requester's visible levels |
| `priority` | One of the four values | Shown, not settable |
| `status_id` | The current status | Yes, as the status name |
| `assignee_user_id`, `assignee_group_id` | Who works it | Per the requester view |
| `reporter_user_id`, `guest_email`, `guest_name`, `guest_phone` | Who the ticket is for | Per the requester view |
| `resolution_notes`, `resolved_at`, `closed_at` | Set by the lifecycle | Per the requester view |
| `pending_since`, `sla_paused_seconds` | SLA pause state | No. Staff and administrators only |
| `reopen_count` | Omitted when 0 | No. Staff and administrators only |
| `last_reopened_at`, `paused_seconds_at_last_reopen` | Not on the wire (`json:"-"`) | No |

Fields tagged `omitempty` are left out of the JSON when they are empty: `type_id`, `item_id`,
`assignee_user_id`, `assignee_group_id`, `reporter_user_id`, `guest_email`, `guest_name`,
`guest_phone`, `resolution_notes`, `resolved_at`, `closed_at`, `pending_since` and `reopen_count`.
The other wire fields are always present. `Ticket.EverResolved()` is a method, not a field: true when `resolved_at` or `closed_at` is set or `reopen_count` is above 0, that is, the ticket is Resolved or Closed now or was and has been reopened since (a reopen clears the two stamps and never the count). The custom field rules read it for a field locked once resolved ([[ticket-lifecycle]] rule 43). (src: backend/internal/domain/ticket/ticket.go#Ticket.EverResolved)

The requester-view rules are in [[requester-view-and-visibility]]; the table above is what the
struct carries, not the full filter.

## Rules

1. The subject is required. The server trims it before it compares and before it stores it, so a
   subject of only spaces is refused and a padded subject is stored without its padding.
   (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestCreate_TrimsSubjectAndRecordsOpening)
2. The subject is at most 500 bytes, counted with `len()`. The constant is `MaxSubjectLength`. The refusal text says "characters", which is wrong for multi-byte text. (src: backend/internal/domain/ticket/service.go#MaxSubjectLength) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestCreate_Validation)
3. The description is at most 50,000 bytes, counted with `len()`. The constant is `MaxDescriptionLength`, and its refusal text says "bytes". (src: backend/internal/domain/ticket/service.go#MaxDescriptionLength) (test: backend/internal/domain/ticket/text_format_test.go#TestCreate_DescriptionLimitSaysBytes) Resolution notes have the reply limit, 50,000 bytes, at Resolve and Resolve as duplicate; longer notes already stored are not touched. (`TestResolutionNotes_LengthLimit` in api_rules_test.go, not yet at verified_at.)
4. A new ticket needs a description: an empty or blank one is refused. It is stored as sent, not trimmed. A follow-up is the exception, since it copies the closed ticket's description, which an older ticket may not have; existing tickets with none can still be edited, answered and resolved. (src: backend/internal/domain/ticket/service.go#Service.create) (`TestCreate_ADescriptionIsRequired` and `TestATicketWithNoDescription_StillWorks` in description_required_test.go, not yet at verified_at.) (spec: DESIGN.md, section "Tickets (v1)")
5. The subject, the description, the guest name, the guest phone, a reply body, the notes of a resolve (`notes`), the resolution notes of a duplicate resolve (`resolution_notes`), a status's name and colour must be valid UTF-8 and must not contain a NUL character. A NUL or invalid UTF-8 in one of those fields is a validation refusal (`ErrValidation`), not a fault. The guest-link lookup also checks its tracking number and email for NUL and invalid UTF-8. (src: backend/internal/domain/ticket/service.go#CheckFreeText) (src: backend/internal/domain/ticket/service.go#checkCreateText) (src: backend/internal/domain/ticket/service.go#CheckReplyText) (src: backend/internal/domain/ticket/service.go#Service.Resolve) (src: backend/internal/domain/ticket/service.go#Service.ResolveAsDuplicate) (src: backend/internal/domain/ticket/service.go#checkStatusText) (test: backend/internal/server/handler_nul_text_test.go#TestStaffWrites_ANULIsRefusedNotFaulted)
6. `description_format` must be exactly `plain` or `markdown`. The domain never fills in a default; the REST and MCP layers choose their own. (src: backend/internal/domain/ticket/ticket.go#ParseTextFormat) (test: backend/internal/domain/ticket/text_format_test.go#TestCreate_RefusesAnEmptyOrUnknownDescriptionFormat)
7. A ticket must name a reporter: a reporting user, or a non-empty guest email. Without either, the create is refused. (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestCreate_Validation)
8. A category is required, and it must exist. Type and item are optional. A type must belong to its category, and an item to its type, and each must be active when it is filed. The service applies the active check to every create except a follow-up: `validateClassification` skips `refuseArchivedPick` when the create is a follow-up, so a staff follow-up can carry a category, type or item retired since the original was filed. A requester's follow-up is held to the active rule by its door's own check (`Server.requesterClassificationOpen`). See [[follow-ups-and-linked-tickets]]. (src: backend/internal/domain/ticket/service.go#Service.validateClassification) (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/server/handler_tickets.go#Server.requesterClassificationOpen)
9. Priority is one of `critical`, `high`, `medium` or `low`. An empty priority becomes `medium`. Any other value is a validation error. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/ticket/ticket.go#Priority.Valid) (test: backend/internal/domain/ticket/ticket_test.go#TestCreate_PriorityValidation)
10. A requester's ticket is filed at `medium`. A priority sent by a requester is dropped, and reported as a warning with reason `not_offered` unless the value, after surrounding spaces are trimmed, is `medium` in any letter case: that gets no warning, and any other value sent (a valid priority or not) does. A guest's priority is dropped with no warning. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate) The test pins lower-case `medium` only; the any-case match is the `strings.EqualFold` in `ShapeCreate`.
11. Staff and administrators change priority after creation. A requester cannot. The change is refused with `ErrClosed` when the ticket is Resolved or Closed, and the refusal is a 409 `ticket_closed`. (src: backend/internal/domain/ticket/service.go#Service.changePriorityLocked) (src: backend/internal/domain/ticket/service.go#Service.isFinished) (src: backend/internal/domain/ticket/ticket.go#CanChangePriority) (test: backend/internal/domain/ticket/ticket_test.go#TestCanChangePriority)
12. The tracking number is `PREFIX-YEAR-SEQUENCE`. The sequence is `nextval('ticket_seq')`, padded to six digits. The year is the server clock's year in its local time zone, read once when the create begins, before the transaction; a retried transaction keeps that year. (src: backend/internal/domain/ticket/ticket.go#GenerateTrackingNumber) (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/ticket_test.go#TestGenerateTrackingNumber)
13. The prefix comes from the `ticket_prefix` setting. It must be one to eight uppercase letters or digits. Saving an invalid prefix is refused with 400 `invalid_ticket_prefix`. A stored value that is not valid falls back to `GHD` when a number is minted. (src: backend/internal/domain/ticket/ticket.go#ValidateTrackingPrefix) (src: backend/internal/domain/admin/service.go#Service.TicketPrefix) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_ticket_prefix_test.go#TestUpdateSettings_RejectsInvalidTicketPrefix)
14. A change to the prefix does not rewrite numbers already issued. (test: backend/internal/server/handler_ticket_prefix_test.go#TestTicketPrefix_ExistingNumbersAreNotRewritten)
15. The number is drawn inside the create transaction, after the checks that can refuse the request. A refused create takes no number, and neither does a create whose Idempotency-Key is already taken, because the key is the first statement of the transaction (rule 54). A transaction that rolls back after drawing one loses it, which is a gap in the sequence. (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/followup_limits_test.go#TestCreate_TheTrackingNumberIsTakenInsideTheTransaction)
16. The source channel is derived from the entry point. A request body can name only `phone` (rule 18). The domain has five values: `web`, `api`, `mcp`, `guest` and `phone`. `email` is not a value yet. (src: backend/internal/domain/ticket/ticket.go#SourceChannel) (src: backend/internal/domain/ticket/create_rules.go#ChannelFor) (test: backend/internal/domain/ticket/source_channel_test.go#TestSourceChannel_Valid)
17. The entry point decides the channel. MCP is `mcp`. A guest is `guest`. A machine credential is `api`. Anything else is `web`. (src: backend/internal/domain/ticket/create_rules.go#ChannelFor) (test: backend/internal/server/handler_source_channel_test.go#TestSourceChannel_EachEntryPointRecordsItsOwn)
18. A caller may send `source_channel` only as `phone`, and only from a browser session by a member of staff who names a requester. Every other value, and any value from an API key, an OAuth client, the guest form or MCP, is refused with 400 and nothing is written. (src: backend/internal/domain/ticket/create_rules.go#ChannelFor) (test: backend/internal/server/handler_source_channel_test.go#TestSourceChannel_PhoneOnlyFromStaffOnBehalfInTheWebForm) (test: backend/internal/server/handler_source_channel_test.go#TestSourceChannel_APIKeyAndOAuthClientCannotSetIt) (test: backend/internal/server/handler_source_channel_test.go#TestSourceChannel_GuestFormCannotSetIt)
19. A `phone` ticket with no filer is a validation error. (src: backend/internal/domain/ticket/service.go#checkPhoneHasFiler) (test: backend/internal/domain/ticket/source_channel_test.go#TestCreate_PhoneRequiresSomeoneFilingForThem)
20. A follow-up records the channel of the request that opened it, not the original's channel. (src: backend/internal/domain/ticket/service.go#Service.CreateFollowUp) (test: backend/internal/server/handler_source_channel_test.go#TestSourceChannel_FollowUpRecordsItsOwnEntryPoint)
21. Staff and administrators see `source_channel`. Requesters and guests do not. (spec: DESIGN.md, section "Tickets (v1)") The requester filter is in [[requester-view-and-visibility]].
22. Only staff and administrators may assign or unassign a ticket. The gate is the capability `ticket.assign`, checked by `ValidatePatch` for REST and by the MCP tool map for `assign_ticket`. (src: backend/internal/domain/capability/caps.go#TicketAssign) (src: backend/internal/domain/ticket/service.go#Service.ValidatePatch) (src: backend/internal/domain/capability/tools.go#ToolCaps) (test: backend/internal/server/handler_ticket_assign_authz_test.go#TestReportingUser_CannotAssignTheirOwnTicket) (test: backend/internal/server/handler_ticket_assign_authz_test.go#TestStaffAndAdmin_CanStillAssign)
23. No role predicate on the ticket decides assignment. The `CanAssign` predicate that refused the user role was removed as unused (#738); the gate is the capability `ticket.assign` named in rule 22. (src: backend/internal/domain/capability/caps.go#TicketAssign)
24. An assignee user must exist, be neither deleted nor disabled, have the `staff` or `admin` role, and not be a service account. The check runs inside the assignment transaction, under a share lock on the user row. (src: backend/internal/domain/ticket/service.go#checkAssignable) (src: backend/queries/tickets.sql:106) (test: backend/internal/server/handler_patch_list_doors_test.go#TestAssign_OneAnswerForEveryUnassignableAccount), which refuses a disabled, a deleted, a service and a nonexistent account, and a requester, over REST. No test pins the share lock.
25. An assignee group must exist and be active. A new pick of an archived group is refused with a validation error (`ErrValidation`, "it does not exist or is archived"). The group a ticket already holds is exempt (`sameGroup`), so sending it back is not a new pick (see rule 26). Archiving is how a group leaves the picker: deleting a group that a ticket holds answers 409 `group_in_use` and says to archive it instead (src: backend/internal/domain/ticket/service.go#checkAssignable) (src: backend/internal/domain/ticket/service.go#sameGroup) (src: backend/internal/database/ticketstore/ticketstore.go#Store.IsAssignableGroup) (src: backend/internal/server/respond.go#handleError) (src: backend/queries/tickets.sql:133) (test: backend/internal/database/group_archived_pick_test.go#TestIsAssignableGroup_FalseForArchived)
26. An assignment sets both the user and the group from the request. An assignment with a user and no group clears the group, except that an archived group the ticket holds is kept (S-4: a person named alone is not a new pick). (src: backend/internal/domain/ticket/service.go#Service.assignInTx) (spec: DESIGN.md, section "Tickets (v1)")
27. An assignment writes an audit entry with action `assigned`, or `unassigned` when both fields are empty. The actor is the person who assigned. (src: backend/internal/domain/ticket/service.go#Service.assignInTx) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAssign_ToNobodyIsUnassignment)
28. The database enforces the enumerations: the priority, source channel and description format CHECKs, the status kind CHECK, and the unique tracking number. The application enforces the length caps, the assignee rules and the status rules. (src: backend/queries/tickets.sql:4) See [[data-tickets#tickets]] for the column-level list.
29. The system statuses are New, Resolved and Closed. `LoadSystemStatuses` finds each one by name at start-up and fails start-up when one is missing. It does not check the kind. (src: backend/internal/domain/ticket/service.go#Service.LoadSystemStatuses) (src: backend/queries/statuses.sql:7) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestLoadSystemStatuses_FailsLoudlyWhenMissing)
30. Migration 000001 seeds five statuses: New (system, sort 1), In Progress (custom, sort 2), Pending (custom, sort 3), Resolved (system, sort 98) and Closed (system, sort 99). The seeded colours are `#6366f1`, `#f59e0b`, `#8b5cf6`, `#10b981` and `#6b7280`. (src: backend/internal/database/migrations/000001_init.up.sql:96)
31. Pending is found by its name, not its id. A status renamed away from `Pending` stops the SLA pause rule. (src: backend/internal/domain/ticket/ticket.go#StatusNamePending) (src: backend/internal/domain/ticket/service.go#applyStatusTimestamps)
32. A custom status is created with `active` set to true and its name trimmed. `Service.AddStatus` sets `active` and refuses an empty name (`ErrInvalidStatusName`). The kind is set by the handler, which passes `custom` (`Server.handleCreateStatus`); `AddStatus` does not set it, so a caller that leaves it empty reaches the kind CHECK. The name must be unique as the exact text, and a duplicate is a 409 `status_name_taken`. (src: backend/internal/domain/ticket/service.go#Service.AddStatus) (src: backend/internal/server/handler_admin_statuses.go#Server.handleCreateStatus) (src: backend/internal/database/ticketstore/ticketstore.go#Store.CreateStatus) (test: backend/internal/server/server_test.go#TestCreateStatus_DuplicateName_ReturnsConflict)
33. A colour is empty, `#rgb` or `#rrggbb`; anything else is `400 bad_request`. It is checked when it is set or changed, so a value saved before the rule does not block a rename. An empty colour is stored as an empty string, not the column default. Sort order must fit a signed 32-bit integer (-2147483648 to 2147483647), because the column is `integer`; `AddStatus` and `SaveStatus` refuse a value outside it with a validation error (400 `bad_request`) where it would otherwise wrap round silently (#581). (src: backend/internal/domain/ticket/service.go#checkStatusSortOrder) (src: backend/internal/server/handler_admin_statuses.go#Server.handleCreateStatus) (src: backend/queries/statuses.sql:1) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestStatus_SortOrderOutOfRangeIsErrValidation) (test: backend/internal/server/handler_admin_sortorder_test.go#TestAdminSortOrder_OutOfRangeIs400)
34. A system status cannot be renamed. The refusal is a 403 `forbidden`. (src: backend/internal/domain/ticket/service.go#Service.SaveStatus) (test: backend/internal/server/server_test.go#TestUpdateStatus_SystemStatusCannotBeRenamed)
35. A system status cannot be deactivated. The handler refuses it with a 403 `forbidden` before the save runs, so a request that both renames and deactivates a system status gets the deactivation message. (src: backend/internal/server/handler_admin_statuses.go#Server.handleUpdateStatus) (test: backend/internal/server/server_test.go#TestUpdateStatus_CombinedRenameAndDeactivate_RefusesDeactivateFirst)
36. A system status's colour and sort order can still be changed. (src: backend/internal/domain/ticket/service.go#Service.SaveStatus) (test: backend/internal/server/server_test.go#TestUpdateStatus_SystemStatusOtherFieldsStillEditable)
37. A custom status is retired by setting `active` to false. No ticket may move into a retired status, whichever role asks, and the refusal is a 409 `status_inactive`. A ticket already in the status may stay in it, and may move out of it. (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_admin_responses_test.go#TestInactiveStatus_RefusesMovesInForEveryRoleAndLetsTicketsOut)
38. A custom status can be deleted only when no ticket holds it and no status-history row names it. Otherwise the delete is refused with a 409 `status_in_use`, which tells the caller to deactivate the status instead. (src: backend/internal/domain/ticket/service.go#Service.RemoveStatus) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestRemoveStatus_RefusesWhenHistoryReferencesIt) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestRemoveStatus_DeletesWhenNothingReferencesIt)
39. A delete that races a ticket write is caught by the database. The foreign key violation is mapped to `ErrStatusInUse`. (src: backend/internal/database/ticketstore/ticketstore.go#Store.DeleteStatus) (test: backend/internal/database/ticketstore/status_violations_integration_test.go#TestDeleteStatus_TicketReferencingIt_ReturnsErrStatusInUse)
40. A system status cannot be deleted. The refusal is a 403 `forbidden`. (src: backend/internal/domain/ticket/service.go#Service.RemoveStatus) (test: backend/internal/server/server_test.go#TestDeleteStatus_System_AsAdmin)
41. Status administration is for administrators only. The routes sit in the admin router, which requires the `admin` role and MFA. The three write routes (POST, PATCH and DELETE on `/admin/statuses`) refuse every machine credential: an administrator's key gets `403 insufficient_scope` from the settings scope check (no key the product mints holds `settings:write`), and a staff member's key or an OAuth client gets `403 forbidden` from the role check. The list (GET `/admin/statuses`) does not: a machine credential whose account is an administrator and that holds `settings:read` can read it. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/capability/caps.go#AdminSettingsWrite) The capability row has no MCP tool. [[capability-table]] owns the matrix.
42. The status add, save and delete methods write no audit entry. Their bodies call no audit store, and the admin status handler writes none. (src: backend/internal/domain/ticket/service.go#Service.AddStatus) (src: backend/internal/domain/ticket/service.go#Service.SaveStatus) (src: backend/internal/domain/ticket/service.go#Service.RemoveStatus) (src: backend/internal/server/handler_admin_statuses.go#Server.handleDeleteStatus) No test pins the absence.
43. `GET /api/v1/statuses` counts tickets for the caller. An administrator counts every ticket. Staff count tickets assigned to them or to a group they belong to. A requester counts their own reported tickets. Any other caller is refused. (src: backend/internal/domain/ticket/statuses_with_counts.go#Service.StatusesWithCounts) (test: backend/internal/database/status_counts_test.go#TestStatusCount_IsAssignedNotVisible)
44. A reply is a row in `ticket_replies`. The application has a query to create a reply and queries to list replies. No query updates a reply's text or deletes a reply; `GetReplyByID` reads one reply back, for an Idempotency-Key replay. The reply search index updates only its own `body_tsv` column. No database trigger refuses an update or a delete. (src: backend/queries/tickets.sql:170) (src: backend/queries/tickets.sql:184) (src: backend/queries/tickets.sql:206) (src: backend/internal/database/migrations/000062_reply_search.up.sql:44) The rule is therefore enforced by the code's query set, not by the schema. Replies are append-only by design, decided on #468 (spec: DESIGN.md, section "Tickets (v1)"). No test pins append-only.
45. A reply body must not be blank after trimming. It must be valid UTF-8 with no NUL character. It is at most 50,000 bytes (`MaxReplyLength`, counted with `len()`), and a longer body is refused with 400 `body_too_long`. The body is stored as sent. (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/service.go#MaxReplyLength) (test: backend/internal/domain/ticket/reply_length_test.go#TestAddReply_LengthLimit) (test: backend/internal/domain/ticket/reply_length_test.go#TestAddGuestReply_LengthLimit)
46. A reply's format must be `plain` or `markdown`. (src: backend/internal/domain/ticket/service.go#Service.addReply) (test: backend/internal/domain/ticket/text_format_test.go#TestAddReply_RefusesAnEmptyOrUnknownFormat)
47. An internal note is a reply with `internal` true. Only staff and administrators may post one. The reply code sets the notify flag to false and clears the reporter address for an internal note, whatever `notify_customer` says, so no customer mail is sent for it. (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) (test: backend/internal/domain/ticket/reply_rules_test.go#TestShapeReply) (test: backend/internal/server/handler_staff_email_test.go#TestStaffEmail_StaffRepliesAndInternalNotesMailNobody)
48. Staff and administrators may set `notify_customer` to false. Anyone else who sends it gets a warning with reason `not_offered` and the reply is still sent. (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) (src: backend/internal/domain/capability/caps.go#TicketReplySilent)
49. A reporter does not read internal notes. The reply list drops them for any caller who is not staff or an administrator. A copy is judged by its tier: a copy at the reply-notes tier reads them, and no other copy does, whatever its role ([[requester-view-and-visibility]] rule 11). (src: backend/internal/domain/ticket/ticket.go#VisibleReplies) (src: backend/internal/domain/ticket/requester_view.go#seesNotes) (test: backend/internal/server/handler_ticket_access_test.go#TestListReplies_HidesInternalNotesFromTheReporter)
50. A guest reply has no author. A reply made by an account carries that account as its author. A copy's reply through its own link also has no author, and carries `by_cc` and the copy row ([[copy-recipients]]). (src: backend/internal/domain/ticket/ticket.go#Reply) (src: backend/internal/domain/ticket/service.go#Service.addReply)
51. Who may post a reply is decided by the capability rows `ticket.reply.public` and `ticket.reply.internal`: a guest only through a link while guest submission is on, a requester on their own ticket, a copy recipient at a tier that may reply ([[copy-recipients]]), staff in scope, and administrators. Internal notes are for staff and administrators only. (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) (src: backend/internal/domain/capability/caps.go#TicketReplyPublic) (src: backend/internal/domain/capability/caps.go#TicketReplyInternal) [[capability-table]] owns the full matrix.
52. Attachments belong to a ticket. They are uploaded and downloaded. The product has no previewer for them. (spec: DESIGN.md, section "Tickets (v1)") See [[attachment-download-only]] and [[adr-0004-attachments-download-only]].
53. A restricted session (a sign-in that finished its first step, on an account that holds a second factor, where the session did not prove the factor the account holds now: it verified none, or the TOTP or passkey it used has since been replaced or removed; an SSO sign-in and a sign-in still owing its second step are never restricted, `auth.Restricted`) is refused every signed-in route in the REST table below, and every MCP tool, with `403 mfa_cleanup_required` before the checks in rules 1 to 52 run. The cleanup gate sits ahead of routing in `Server.buildRouter`, and ahead of the MCP tools in `Server.ProtectMCP`. The guest route `POST /api/v1/guest/tickets` is on the cleanup allow list, so the gate admits it without acting on the session; the handler answers it as the anonymous guest form, and only while guest submission is on. It carries no token. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession)
54. A ticket create is idempotent when it carries an `Idempotency-Key` (REST header on `POST /tickets`; MCP `create_ticket` argument `idempotency_key`; the web form sends one, see [[ticket-submission-by-role]] rules 45 and 46). The key is 1 to 128 visible ASCII characters (0x21 to 0x7E), else 400 `invalid_idempotency_key` (REST: before the body is read; the header sent twice is the same refusal). The key belongs to the account the request acts as and to the door (`tickets.create` for REST, `mcp.create_ticket` for MCP), and is stored with a SHA-256 of the door, the ticket in the path (none for a create) and the decoded request as JSON, so the order and spacing of the client's members do not count and the key itself is not hashed. A key kept for this same request answers with the ticket it made, as it is now and shaped for the caller, with `201` and the header `Idempotent-Replayed: true` (MCP: `replayed: true`), and writes, audits, announces and mails nothing and spends no budget; a key kept for a different request is 422 `idempotency_key_reused`. The claim is written as the first statement of the create's transaction (`ClaimIdempotencyKey`, `INSERT ... ON CONFLICT DO NOTHING`), so the key exists exactly when the ticket does and a commit of unknown outcome leaves both or neither; a duplicate that arrives while the first is still running waits on the row and then replays it. A key is remembered at least 24 hours (`IdempotencyKeyTTL`, a constant) and the hourly housekeeping deletes older rows in batches (table `idempotency_keys`, migration 000087, no foreign keys). The guest create does not read the header: a guest has no account to scope a key to. A request refused before the key is looked up (a body the decoder refuses, an invalid `format`, or on REST a non-empty `cc` while copy recipients are off) is that refusal, not a replay. A replay answers the ticket as it now is and does not repair or re-check it: a ticket whose custom field values or SLA clock were not written after its commit (an unknown commit outcome, a lost connection) is replayed as it stands. The per-account write budget counts a replay like any write, and a duplicate that arrives while the first is still running may already have spent a unit of a budget charged before the transaction, which is not given back. (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#readIdempotencyKey) (src: backend/internal/server/doors.go#idempotencyRequestKey) (src: backend/internal/server/doors.go#Server.replayCreate) (src: backend/internal/domain/ticket/idempotency.go#NewRequestKey) (src: backend/internal/domain/ticket/idempotency.go#ValidIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/mcp/server.go#idempotencyKeyArg) (src: backend/internal/database/ticketstore/idempotency.go#Store.ClaimIdempotencyKey) (src: backend/queries/idempotency_keys.sql:9) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:19) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_CreateTwiceMakesOneTicketAndReplaysIt) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_DifferentBodyIs422) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_KeyOrderAndSpacingAreTheSameRequest) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ConcurrentDuplicatesMakeOneTicket) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplaySpendsNoOnBehalfUnit) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_IgnoredOnOtherRoutes) (test: backend/internal/server/mcp_idempotency_test.go#TestCreateTicketTool_IdempotencyKeyReplays)

## Flows

The order of checks in one create, from the code. The domain runs the checks before it draws a
tracking number. The number is drawn inside the transaction.

```mermaid
flowchart TD
    A[ShapeCreate: capability, who it is for, channel, subject present, category present] --> A2[door: Idempotency-Key lookup, a replay answers here]
    A2 --> B[create: CheckFreeText on text fields]
    B --> C[subject required, subject at most 500 bytes]
    C --> D[description format, source channel, phone needs a filer]
    D --> E[description present and at most 50,000 bytes, reporter or guest email present]
    E --> F[guest email checked, priority defaulted and checked]
    F --> G[validateClassification: category, type, item, archived picks]
    G --> H[reporter user exists]
    H --> I[transaction: claim the Idempotency-Key first, then draw tracking number from ticket_seq]
    I --> J[route to first assignable candidate]
    J --> K[insert ticket, status history, audit created, link if follow-up]
```

Caption: the order of refusals in one ticket create, as the code runs them. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate)

A status row's life under administration. The three system rows can only be edited in colour and
sort order. The administrator's page edits a row with its **Edit** button (a system row has no name
field), and shows a refused edit, Deactivate or Reactivate.

```mermaid
stateDiagram-v2
    [*] --> Active: AddStatus (kind custom, active true)
    Active --> Retired: SaveStatus with active false (custom only)
    Retired --> Active: SaveStatus with active true
    Active --> Deleted: RemoveStatus (no ticket, no history row)
    Retired --> Deleted: RemoveStatus (no ticket, no history row)
    Active --> Active: rename, colour or sort order
    note right of Retired: no new move into it; tickets already in it may leave
```

Caption: the admin lifecycle of a custom status row. System rows (New, Resolved, Closed) cannot be renamed, deactivated or deleted. (src: backend/internal/domain/ticket/service.go#Service.SaveStatus) (src: backend/internal/domain/ticket/service.go#Service.RemoveStatus) (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx)

## Interfaces

### REST

| Method | Path | operationId | Who may call (summary) |
|---|---|---|---|
| POST | `/api/v1/tickets` | `createTicket` | Requesters, staff, administrators, and API keys or OAuth clients. A requester's priority is dropped with a warning. `source_channel` only as `phone` (rule 18). Optional `Idempotency-Key` header (rule 54). (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) |
| POST | `/api/v1/guest/tickets` | `guestCreateTicket` | Guests, only while guest submission is on. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) |
| GET | `/api/v1/tickets/{id}` | `getTicket` | Per the viewer rules. (src: backend/internal/server/handler_tickets.go#Server.handleGetTicket) |
| PATCH | `/api/v1/tickets/{id}` | `updateTicket` | Staff in scope and administrators for priority, reclassify and assign. Status moves, and the refusal of a move into Resolved or Closed while a field required to resolve is empty, are [[ticket-lifecycle]]. (src: backend/internal/server/handler_tickets.go#Server.handleUpdateTicket) |
| GET | `/api/v1/tickets/{id}/replies` | `listReplies` | Per the viewer rules; internal notes only to staff. (src: backend/internal/server/handler_tickets.go#Server.handleListReplies) |
| POST | `/api/v1/tickets/{id}/replies` | `addReply` | Per rule 51. (src: backend/internal/server/handler_tickets.go#Server.handleAddReply) |
| GET | `/api/v1/statuses` | `listStatuses` | Any caller the viewer rules admit; counts per rule 43. (src: backend/internal/server/handler_admin_statuses.go#Server.handleListStatuses) |
| GET | `/api/v1/admin/statuses` | `adminListStatuses` | Administrators. |
| POST | `/api/v1/admin/statuses` | `createStatus` | Administrators, session only. (src: backend/internal/server/handler_admin_statuses.go#Server.handleCreateStatus) |
| PATCH | `/api/v1/admin/statuses/{id}` | `updateStatus` | Administrators, session only. (src: backend/internal/server/handler_admin_statuses.go#Server.handleUpdateStatus) |
| DELETE | `/api/v1/admin/statuses/{id}` | `deleteStatus` | Administrators, session only. (src: backend/internal/server/handler_admin_statuses.go#Server.handleDeleteStatus) |

Error codes named in this note: `bad_request` (400, validation, including a subject or description
over its cap), `body_too_long` (400), `invalid_ticket_prefix` (400), `ticket_closed` (409),
`status_name_taken` (409), `status_in_use` (409), `status_inactive` (409), `forbidden` (403, for a
system status's rename, deactivation or delete), `invalid_idempotency_key` (400) and `idempotency_key_reused` (422, rule 54). (src: backend/internal/server/respond.go#handleError)

### MCP tools

| Tool | REST twin | Who may call |
|---|---|---|
| `create_ticket` | POST `/api/v1/tickets` | Signed-in users. No `source_channel` argument (rule 16); an optional `idempotency_key` argument (rule 54). (src: backend/internal/domain/capability/tools.go#ToolCaps) |
| `get_ticket` | GET `/api/v1/tickets/{id}` | Per the viewer rules. |
| `assign_ticket` | PATCH `/api/v1/tickets/{id}` (assignee fields) | Staff in scope and administrators. (src: backend/internal/mcp/server.go#Server.handleAssignTicket) |
| `add_reply` | POST `/api/v1/tickets/{id}/replies` | Per rule 51. |
| `list_statuses` | GET `/api/v1/statuses` | Per rule 43. |

No MCP tool changes a status definition, a priority or a link. The priority and classification
rows declare no tool (src: backend/internal/domain/capability/caps.go#TicketPriority).

### UI

- `frontend/src/pages/TicketDetailPage.tsx`: the Details card with the priority select, the Assignee panel and the reply composer.
- `frontend/src/components/ticket/ReplyComposer.tsx`: the reply composer.
- `frontend/src/pages/admin/StatusesPage.tsx`: the administrator's status list: create, edit (name, colour and sort order; a system status's name is fixed), Deactivate, Reactivate and Delete.

![Ticket detail for staff: the description, a timeline with a public reply and an internal note, the work log composer, and the side panel with assignee, status, tags, linked tickets and followers](../../assets/screenshots/05-ticket-detail.png)

*Screen: ticket detail, signed in as Jordan Blake (staff), main seed. Shot 05-ticket-detail.png, captured at 7ca7e671078d.*

## Configuration

- `ticket_prefix`: the tracking prefix. Default `GHD`. See [[settings-keys#ticket_prefix]].
- Environment variables: none read by this part.

## Events and audit

- A create raises `ticket.created` (src: backend/internal/domain/notification/notification.go#EventTicketCreated) and writes audit action `created`, with `follow_up_of` added when the ticket is a follow-up. (src: backend/internal/domain/ticket/service.go#Service.create)
- An assignment writes audit action `assigned` or `unassigned`. The routing done at create writes its own `assigned` entry with no person behind it. (src: backend/internal/domain/ticket/service.go#Service.assignInTx)
- Status administration writes no audit entry (rule 42).
- The reply and link events are in [[events-and-outbox]] and [[follow-ups-and-linked-tickets]].

## Security notes

- The channel is decided by the server from the credential and the entry point. A caller cannot assert `web`, `api`, `mcp` or `guest`, and a phone call can only be recorded by staff in a browser session (rules 16 to 18). The point is that a report on the channel can be trusted.
- Internal notes are withheld from callers who are not staff or administrators (rule 49).
- The length caps exist partly because the subject and description feed the full-text search vector (`MaxSubjectLength` comment, src: backend/internal/domain/ticket/service.go#MaxSubjectLength).
- Assignee validity is checked inside the transaction that writes the assignment, under a share lock on the user row, so a concurrent delete cannot land between the check and the write (rule 24).
- Status changes to configuration are refused to machine credentials (rule 41). An API key cannot change the status list.
- Each tracking number takes the next value of `ticket_seq`, so a number is not handed out twice. A rolled-back create leaves a gap (rule 15).

## Tests that pin it

- `backend/internal/domain/ticket/service_lifecycle_test.go#TestCreate_Validation`: the subject, description and reporter refusals.
- `backend/internal/domain/ticket/text_format_test.go#TestCreate_DescriptionLimitSaysBytes`: the 50,000-byte description refusal and its wording.
- `backend/internal/domain/ticket/reply_length_test.go#TestAddReply_LengthLimit`: the reply limit, with multi-byte cases counted in bytes.
- `backend/internal/domain/ticket/ticket_test.go#TestGenerateTrackingNumber`: the number format, the fallback to `GHD`, and the sequence padding.
- `backend/internal/domain/ticket/ticket_test.go#TestValidateTrackingPrefix`: what a prefix may contain.
- `backend/internal/domain/ticket/source_channel_test.go#TestCreate_PhoneRequiresSomeoneFilingForThem`: `phone` without a filer.
- `backend/internal/server/handler_source_channel_test.go#TestSourceChannel_PhoneOnlyFromStaffOnBehalfInTheWebForm`: the one value a person can choose.
- `backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate`: the requester priority warning and the level cuts.
- `backend/internal/server/handler_ticket_assign_authz_test.go#TestReportingUser_CannotAssignTheirOwnTicket`: a requester cannot assign.
- `backend/internal/domain/ticket/service_lifecycle_test.go#TestRemoveStatus_ProtectsSystemStatuses`: system statuses cannot be deleted.
- `backend/internal/server/server_test.go#TestUpdateStatus_SystemStatusCannotBeRenamed`: the rename refusal.
- `backend/internal/server/handler_admin_responses_test.go#TestInactiveStatus_RefusesMovesInForEveryRoleAndLetsTicketsOut`: retired statuses.
- `backend/internal/database/status_counts_test.go#TestStatusCount_IsAssignedNotVisible`: staff counts are by assignment.
- `backend/internal/domain/ticket/reply_rules_test.go#TestShapeReply`: internal notes and `notify_customer`.

## Rebuild checklist

- [ ] C1 Tables listed and linked: `tickets`, `statuses`, `ticket_seq`, `ticket_replies`, `ticket_status_history`, `ticket_links` ([[data-tickets]]).
- [ ] C2 Routes listed with operationId and who may call (REST table above).
- [ ] C3 MCP twins listed (MCP table above).
- [ ] C4 Settings and env vars linked (`ticket_prefix`; no env vars).
- [ ] C5 Rules and edge cases numbered and cited (rules 1 to 54).
- [ ] C6 Events and audit actions listed (Events and audit).
- [ ] C7 UI pages and components named by path (UI).
- [ ] C8 Pinning tests named (Tests that pin it).
- [ ] C9 Related ADRs linked: [[adr-0004-attachments-download-only]].
- [ ] C10 Open questions flagged (below).
- [ ] C11 Every fact a rebuilder needs is stated in this note.
- [ ] Feature-specific: rebuild the tracking-number sequence (one global sequence, six-digit padding, the prefix rule), the five-value channel rule with its refusals, the status seed and its admin rules, and the assignee validity check inside the write transaction.

## Open questions

> [!question] The subject refusal says "characters", but the check counts bytes with `len()`, as the description check does and as the test for the description says. No test pins the subject limit with multi-byte text. Should the subject limit count bytes, and should the message say so? (src: backend/internal/domain/ticket/service.go#MaxSubjectLength)

> [!question] An empty colour is stored as `''`. Should an empty colour take the column default `#6b7280`? (src: backend/internal/server/handler_admin_statuses.go#Server.handleCreateStatus)

> [!question] The status admin writes no audit entry. Changing a status's name, colour or active flag, or deleting a status, leaves no record in the audit log. Is that intended? (src: backend/internal/domain/ticket/service.go#Service.SaveStatus)

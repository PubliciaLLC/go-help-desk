---
title: Custom field rules
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/customfield/customfield.go
  - backend/internal/domain/customfield/viewer_rules.go
  - backend/internal/domain/customfield/service.go
  - backend/internal/domain/customfield/audit.go
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/status.go
  - backend/internal/domain/ticket/update.go
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/server/handler_custom_fields.go
  - backend/internal/server/server.go
  - backend/internal/database/migrations/000083_custom_field_staff_only.up.sql
  - backend/internal/database/migrations/000083_custom_field_staff_only.down.sql
  - backend/internal/database/migrations/000084_custom_field_locked.up.sql
  - backend/internal/database/migrations/000084_custom_field_locked.down.sql
  - backend/internal/database/migrations/000085_custom_field_required_to_resolve.up.sql
  - backend/internal/database/migrations/000085_custom_field_required_to_resolve.down.sql
  - frontend/src/pages/admin/CustomFieldsPage.tsx
  - frontend/src/pages/admin/CategoriesPage.tsx
  - frontend/src/pages/admin/CategoryFields.tsx
  - frontend/src/pages/admin/FieldPlacesSection.tsx
  - frontend/src/pages/admin/customFields.ts
  - frontend/src/components/ticket/CustomFieldsPanel.tsx
  - frontend/src/lib/everResolved.ts
design_sections:
  - "Who sees a field"
  - "Custom Fields > Audit"
migrations: ["000083", "000084", "000085"]
openapi_tags: ["Admin: Catalogue", "Tickets"]
aliases: [staff only fields, locked once resolved, required to resolve, who sees a field]
---
# Custom field rules

Three flags on a custom field decide who sees it, who may change its value and whether a ticket may be resolved without it (#603). **Staff only** hides a field and every value it holds from requesters, people copied and guests. **Locked once resolved** takes the right to change a value from staff once the ticket has been resolved, and leaves it to administrators. **Required to resolve** holds back a person's move of a ticket into Resolved or Closed until the field has a value. Each flag is off for every field and place that exists, so an upgrade changes nothing until an administrator sets one.

**Spec:** `DESIGN.md`, sections "Who sees a field" and "Custom Fields > Audit" (under "Custom Fields"). This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The rest of the feature (types, options, attachments, creation, display order) is in [[custom-fields]], and the tables are in [[data-custom-fields]].

## Scope

In: the two columns on `custom_field_defs` and the one on `custom_field_assignments` (migrations 000083 to 000085) and what the down migrations do; every reader of a held value and of a definition that applies the staff-only rule; the lock on a value edit and the meaning of "first resolved"; the resolve gate in the ticket service and every move that does and does not ask it; the admin routes that set the flags; the audit entries; the pages; what an existing install sees; the tests.
Out: field types, options, retirement, the display order, guest offers in general and the value write at creation ([[custom-fields]]); the ticket status rules ([[ticket-lifecycle]]); who counts as a copy ([[copy-recipients]]); the viewer ([[viewer-layer]]).

## Concepts

- **Staff only** (`custom_field_defs.staff_only`): the field's own rule, not the place's. It travels with every value, attached or not, active or not. (src: backend/internal/domain/customfield/customfield.go#FieldDef)
- **Locked once resolved** (`custom_field_defs.locked_once_resolved`): the field's own rule about who may change a value after the ticket is first resolved. It hides nothing. (src: backend/internal/domain/customfield/customfield.go#FieldDef)
- **Required to resolve** (`custom_field_assignments.required_to_resolve`): the place's rule, as `required_on_new` is: the most specific attachment of the field on the ticket's classification decides. (src: backend/internal/domain/customfield/customfield.go#Assignment)
- **First resolved / ever resolved**: `ticket.Ticket.EverResolved`.
- **Resolve gate**: the one function `ticket.ResolveGate` that the server wires into the ticket service so the service can ask the field rules without importing them. (src: backend/internal/domain/ticket/service.go#ResolveGate)

## Data

| Table | Role here | Data note |
|---|---|---|
| `custom_field_defs` | `staff_only` and `locked_once_resolved`, boolean, not null, default false (migrations 000083 and 000084) | [[data-custom-fields#custom_field_defs]] |
| `custom_field_assignments` | `required_to_resolve`, boolean, not null, default false (migration 000085) | [[data-custom-fields#custom_field_assignments]] |
| `ticket_custom_field_values` | the values the staff-only rule hides and the lock protects; read by the gate | [[data-custom-fields#ticket_custom_field_values]] |
| `tickets` | `resolved_at`, `closed_at` and `reopen_count` are what "first resolved" reads | [[data-tickets#tickets]] |
| `audit_log` | the entries in the audit section | [[data-audit#audit_log]] |

A constant default, so Postgres adds each column without rewriting the table. (src: backend/internal/database/migrations/000083_custom_field_staff_only.up.sql:11) (src: backend/internal/database/migrations/000084_custom_field_locked.up.sql:12) (src: backend/internal/database/migrations/000085_custom_field_required_to_resolve.up.sql:14) (test: backend/internal/database/migration_000083_custom_field_staff_only_test.go#TestMigration083_DefaultKeepsBehaviour) (test: backend/internal/database/migration_000084_custom_field_locked_test.go#TestMigration084_DefaultKeepsBehaviour) (test: backend/internal/database/migration_000085_custom_field_required_to_resolve_test.go#TestMigration085_DefaultKeepsBehaviour)

## Rules

### Setting the flags

1. A field is created with `staff_only` and `locked_once_resolved` false unless the body of `POST /api/v1/admin/custom-fields` sends them true. `PATCH /api/v1/admin/custom-fields/{id}` takes both as optional booleans: absent leaves the value as it is. (src: backend/internal/server/handler_custom_fields.go#Server.handleCreateFieldDef) (src: backend/internal/server/handler_custom_fields.go#Server.handleUpdateFieldDef) (src: backend/internal/domain/customfield/service.go#FieldDefPatch) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestCreateFieldDef_StaffOnlyDefaultsOff) (test: backend/internal/domain/customfield/service_locked_test.go#TestCreateFieldDef_LockedDefaultsOff) (test: backend/internal/domain/customfield/service_locked_test.go#TestPatchFieldDef_LockedAbsentLeavesItAlone)
2. A place is attached with `required_to_resolve` false unless `POST .../fields` of a category, type or item sends it true; `PATCH .../fields/{assignmentId}` takes it as an optional boolean (absent leaves it) and a value that is not a boolean is `400`. (src: backend/internal/server/handler_custom_fields.go#Server.handleCreateAssignment) (src: backend/internal/server/handler_custom_fields.go#Server.handleUpdateAssignment) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_AdminAssignmentRoutes) (test: backend/internal/domain/customfield/service_resolve_test.go#TestAttach_RequiredToResolveIsStoredAndDefaultsOff)
3. The routes that set the flags sit in the administrator router behind `RequireResource(categories)`: an administrator's session, or an administrator's API key with `categories:read` (the lists) or `categories:write` (create, patch, delete). The page's helper routes `GET /admin/custom-fields/{id}/usage`, `GET /admin/custom-fields/{id}/assignments` and `PUT /admin/custom-fields/order` are session only. (src: backend/internal/server/routes.go#Server.adminRouter) (spec: DESIGN.md, section "Who sees a field")
4. Every change is audited in the transaction that makes it, with the acting administrator as the actor (the owner of the key, for an API key). (src: backend/internal/server/handler_custom_fields.go#actorIDOf) (src: backend/internal/domain/customfield/audit.go#entriesForChange) (spec: DESIGN.md, section "Custom Fields > Audit")

### Staff only

5. `customfield.Readable(viewer, staffOnly)` is true for staff and administrators, and for anyone else only when the field is not staff only. It is asked before every other rule, so a field that is not readable is hidden whatever the form, the levels or the guest switch say. A copy recipient reads as a requester, so a copy at any tier reads no staff-only field. (src: backend/internal/domain/customfield/viewer_rules.go#Readable) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestReadable)
6. A requester or a copy is sent no staff-only definition, name or id: `FormFieldsFor` returns for a requester only the rows shown on the new-ticket form, for an active field that is not staff only. Staff and administrators get every resolved row, with `staff_only: true` on the definition, sent only when true. (src: backend/internal/domain/customfield/viewer_rules.go#shownOnForm) (src: backend/internal/domain/customfield/viewer_rules.go#Service.FormFieldsFor) (src: backend/internal/domain/customfield/customfield.go#FieldDef) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestFormFieldsFor_StaffOnly) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestFormFieldsFor_StaffOnlyKeyNeverReachesARequester)
7. A requester or a copy is sent no value held on a staff-only field: `ValuesFor` skips a held value whose field is not readable, whether the field is attached, detached or deactivated, so reclassifying a ticket never shows a requester what staff wrote. The two keys `staff_only` and `locked_once_resolved` are on a value row for staff only. (src: backend/internal/domain/customfield/viewer_rules.go#Service.ValuesFor) (src: backend/internal/domain/customfield/viewer_rules.go#valueViewOf) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestValuesFor_StaffOnlyHiddenFromRequesterAndCC) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestValuesFor_StaffOnlyAcrossReclassification) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestRequesterKeys_StaffOnlyIsNeverOnAValueView)
8. Every REST route and MCP tool that reads definitions or values goes through those two functions: `GET /api/v1/tickets/fields` and MCP `list_ticket_fields` through `FormFieldsFor`; `GET /api/v1/tickets/{id}/custom-fields` and the `custom_fields` member of MCP `get_ticket` (REST `GET /api/v1/tickets/{id}` carries no thread and no values) through `ValuesFor`. The MCP list is narrower than REST for staff (shown on the form and active only) and carries neither flag. (src: backend/internal/server/handler_custom_fields.go#Server.writeFormFields) (src: backend/internal/server/handler_custom_fields.go#Server.handleListTicketCustomFields) (src: backend/internal/server/doors.go#Server.addThread) (src: backend/internal/mcp/server.go#Server.handleListTicketFields) (test: backend/internal/server/handler_custom_fields_staffonly_test.go#TestStaffOnly_RequesterNeverSeesIt)
9. A requester filing a ticket is neither offered nor held to a staff-only field: `creationFields` leaves it out of what they are judged over, so a staff-only required field does not bind them (`CheckCreation`), and a value they send for one is dropped with the warning reason `not_on_ticket`, the answer for an id that names no field, so the reason does not say the id is one. (src: backend/internal/domain/customfield/viewer_rules.go#Service.creationFields) (src: backend/internal/domain/customfield/service.go#Service.CheckCreation) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestCheckCreation_StaffOnlyRequiredDoesNotBindRequester) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestSetCreationValues_RequesterStaffOnlyIsNotWrittenAndDoesNotAnnounceItself)
10. A requester's follow-up does not carry a staff-only value; a staff member's follow-up does. (src: backend/internal/domain/customfield/service.go#Service.CopyValues) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestCopyValues_StaffOnly)
11. A staff-only field is never offered to guests. `GuestFields` leaves it out whatever its attachments say. `visible_to_guests` on any place of a staff-only field is refused `400 bad_request` ("field ... is staff only and is never offered to guests"). Making a field staff only while any place offers it to guests is refused `400 bad_request`, naming the place ("field ... is offered to guests at ...: turn off Offer to guests there before making it staff only"). (src: backend/internal/domain/customfield/service.go#Service.GuestFields) (src: backend/internal/domain/customfield/service.go#Service.checkGuestOffer) (src: backend/internal/domain/customfield/service.go#Service.checkNotOfferedToGuests) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestGuestOffer_RefusedOnStaffOnlyField) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestStaffOnly_RefusedWhileOfferedToGuests) (test: backend/internal/server/handler_custom_fields_staffonly_test.go#TestAdminFieldDefs_StaffOnlyAndGuests)
12. A copy reads the requester's side, so the staff-only rule hides the field from a copy on the same code: the copy's viewer is a requester with the copy row attached, and `Readable` is false for it. (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy) (src: backend/internal/domain/customfield/viewer_rules.go#Readable) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestValuesFor_StaffOnlyHiddenFromRequesterAndCC)
13. The parity matrix plants a staff-only field's name and value as canaries and fails if any body sent to a requester, a copy or a guest carries either. A new reader of `ticket_custom_field_values` must go through `ValuesFor`, the one place the rule is applied to a held value. (src: backend/internal/server/parity_harness_test.go#canaryStaffOnlyName) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_NoCanaryInForbiddenBody) (spec: DESIGN.md, section "Who sees a field")
14. No event, email template or webhook body names a custom field: the notify and notification packages carry no custom field value, and a webhook message layout cannot name `custom_field` (a layout line that is not in the event's catalogue is refused when the layout is saved). The staff-only rule therefore has no mail or webhook path to guard. (src: backend/internal/domain/notification/message_layout.go#OfferedFields) (test: backend/internal/domain/notification/message_layouts_test.go#TestMessageLayouts_ValidateRefusesTheForbidden) (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_NeverOffersForbidden)
    > [!question] The task brief for this note names mail and webhooks among the surfaces that hide a staff-only field. The code has no custom field value in either: no source under the notify and notification packages names one, and DESIGN lists REST and MCP only. No test pins "no value in a mail", only that a layout cannot name `custom_field`.
15. Changing `staff_only` writes the audit entry `custom_field_visibility_changed` (entity `custom_field`, the definition's id) with `field_name` and `staff_only` on each side. A field created staff only says `staff_only: true` in its `custom_field_created` entry; any other field's entry reads as before. (src: backend/internal/domain/customfield/audit.go#entriesForChange) (src: backend/internal/domain/customfield/audit.go#entriesForCreated) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestAudit_StaffOnlyBothSides)
16. Making a staff-only field visible to requesters again shows them every value it holds on every ticket. The page asks first, with the number of tickets from `GET /admin/custom-fields/{id}/usage` (`tickets_with_value`); when the count has not loaded it asks anyway, and making a field staff only asks nothing. (src: frontend/src/pages/admin/CustomFieldsPage.tsx#FieldDetails) (src: backend/internal/server/handler_custom_fields.go#Server.handleFieldDefUsage) (test: frontend/src/pages/admin/custom-fields-staff-only.test.tsx#"asks, with the number of tickets, before showing requesters what staff wrote") (test: frontend/src/pages/admin/custom-fields-staff-only.test.tsx#"asks anyway when the count of tickets could not be loaded") (test: frontend/src/pages/admin/custom-fields-staff-only.test.tsx#"does not ask when no ticket holds a value")
17. The down migration of 000083 refuses while any field is staff only, because dropping the column would show every such value to a requester of the older release. The refusal says to clear **Who sees it** on each field (Admin, Custom Fields) and run it again, and that if requesters must not see the values they are deleted first and the flag cleared after; deleting the values alone does not lift it. (src: backend/internal/database/migrations/000083_custom_field_staff_only.down.sql:11) (test: backend/internal/database/migration_000083_custom_field_staff_only_test.go#TestMigration083_DownRefusesWithStaffOnly)

### Locked once resolved

18. `Ticket.EverResolved` is true when `resolved_at` or `closed_at` is set or `reopen_count` is above zero. A reopen clears the first two and never the count, so a reopened ticket stays resolved-once and nothing new is stored. (src: backend/internal/domain/ticket/ticket.go#Ticket.EverResolved) (test: backend/internal/domain/ticket/ever_resolved_test.go#TestTicket_EverResolved)
19. A ticket resolved and reopened before `reopen_count` existed (migration 000047) and still open reads as never resolved: staff may change a locked field on it until its next resolve, after which it is locked as any other. (src: backend/internal/domain/ticket/ticket.go#Ticket.EverResolved) (spec: DESIGN.md, section "Who sees a field")
    > [!question] No test pins the pre-1.3.0 reopened ticket. `TestTicket_EverResolved` pins the three stamps; the limit follows from `reopen_count` not being back-filled (DESIGN states it).
20. `customfield.CanEditValue(viewer, def, facts)` decides in this order: a viewer who is not staff or an administrator is refused `ErrForbidden` with "only staff can edit custom fields"; an inactive field is refused `400` (a validation refusal, the reason `inactive`); a field locked once resolved on a ticket with `Facts.Resolved` true is refused `ErrForbidden` for staff, in the words "field "<name>" is locked: its ticket has been resolved, and only an administrator can change it now"; otherwise it is allowed. An administrator is never refused by the lock. (src: backend/internal/domain/customfield/viewer_rules.go#CanEditValue) (test: backend/internal/domain/customfield/service_locked_test.go#TestCanEditValue_LockedOnceResolved)
21. `Facts.Resolved` is `EverResolved` of the ticket the handler read, so a field locked once resolved is staff's until the ticket is first resolved and an administrator's alone from then on, a reopened ticket included. (src: backend/internal/server/handler_custom_fields.go#factsOf) (test: backend/internal/server/handler_custom_fields_locked_test.go#TestHandlerPutCustomFields_LockedOnceResolved)
22. `PUT /api/v1/tickets/{id}/custom-fields` answers `204` on success and checks in this order: the capability `fields.values.write` (a requester or a copy is refused `403 forbidden` "only staff can edit custom fields" before the body is read), every key is a field id, no two keys spell one id, every field is one the ticket has at the levels the viewer sees, `CanEditValue` for each field, each value is one its field accepts, then one transaction writes the values and one entry per changed field. One refused field refuses the whole request: nothing is written and no entry. (src: backend/internal/domain/customfield/viewer_rules.go#Service.SetValues) (src: backend/internal/domain/customfield/viewer_rules.go#RequireWrite) (src: backend/internal/server/handler_custom_fields.go#Server.handlePutTicketCustomFields) (test: backend/internal/server/handler_custom_fields_locked_test.go#TestHandlerPutCustomFields_LockedOnceResolved) (test: backend/internal/domain/customfield/service_locked_test.go#TestSetValues_LockedOnceResolved)
23. An administrator's change of a locked field's value is audited as every edit is: the entry `custom_field_changed` on the ticket, with the administrator as actor and `field_def_id`, `field_name` and `value_set` on each side, never the value. An entry is written only for a field whose value changed. (src: backend/internal/domain/customfield/audit.go#entriesForValueChange) (test: backend/internal/server/handler_custom_fields_locked_test.go#TestHandlerPutCustomFields_LockedOnceResolved)
24. A locked field is written at creation and copied to a follow-up as any other field: the lock is about changing a value after the first resolve, not about filing. (src: backend/internal/domain/customfield/service.go#Service.CopyValues) (test: backend/internal/domain/customfield/service_locked_test.go#TestLocked_CreationAndFollowUpWriteItAsAnyOtherField) (test: backend/internal/server/handler_custom_fields_locked_test.go#TestLocked_CreationAndFollowUpWriteIt)
25. `locked_once_resolved` is sent only to staff and administrators, and only when true: on a definition (`formFieldOf` returns a copy of the definition without it for anyone else) and on a value row. A requester, a copy and a guest are never told. (src: backend/internal/domain/customfield/viewer_rules.go#formFieldOf) (src: backend/internal/domain/customfield/viewer_rules.go#valueViewOf) (test: backend/internal/domain/customfield/service_locked_test.go#TestValuesFor_LockedFlagIsStaffs) (test: backend/internal/domain/customfield/service_locked_test.go#TestFormFieldsFor_LockedFlagIsStaffs) (test: backend/internal/server/handler_custom_fields_locked_test.go#TestLocked_RuleIsNeverSentToARequester)
26. Changing `locked_once_resolved` writes `custom_field_lock_changed` with `field_name` and `locked_once_resolved` on each side; a field created locked says so in its `custom_field_created` entry. (src: backend/internal/domain/customfield/audit.go#entriesForChange) (test: backend/internal/domain/customfield/service_locked_test.go#TestAudit_LockedBothSides)
27. The down migration of 000084 drops the column and does not refuse: a lock only narrows who may change a value, so losing it shows nobody anything they could not read before. (src: backend/internal/database/migrations/000084_custom_field_locked.down.sql:4) (test: backend/internal/database/migration_000084_custom_field_locked_test.go#TestMigration084_DownDropsItAndUpRestoresIt)

### Required to resolve

28. `MissingToResolve` returns the names of the fields a ticket must hold before a person may resolve it: every active field whose most specific place on the ticket's classification says `required_to_resolve`, and for which the ticket holds no value or only spaces. Names come in the order the form lists the fields (category, then type, then item). A field the classification does not attach is not required, whatever the ticket holds of it. A staff-only or locked field counts, because the gate is not a requester's form. (src: backend/internal/domain/customfield/service.go#Service.MissingToResolve) (test: backend/internal/domain/customfield/service_resolve_test.go#TestMissingToResolve)
29. The most specific place decides: an item whose own place says `required_to_resolve` false frees a field its category requires, and the category's place applies to a ticket with no item. (src: backend/internal/domain/customfield/service.go#Service.ResolveFieldsForCTI) (test: backend/internal/domain/customfield/service_resolve_test.go#TestMissingToResolve)
30. `CheckToResolve` turns what is missing into a validation error: with one field `custom field "<name>" is required to resolve this ticket`; with several `custom fields are required to resolve this ticket: "<a>", "<b>"`, each name quoted. (src: backend/internal/domain/customfield/service.go#Service.CheckToResolve) (test: backend/internal/domain/customfield/service_resolve_test.go#TestCheckToResolve_Words)
31. The refusal is `400 bad_request` with those words as the message. There is no sentinel of its own: the error is `customfield.Invalid`, which `handleError` maps to `400 bad_request` and MCP's `storeErr` maps to a tool error carrying the message. A requester is never told a field's name: the role rule (`CanTransitionStatus`) is asked first, so a requester is refused as ever before the gate runs. (src: backend/internal/domain/customfield/customfield.go#Invalid) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/mcp/server.go#storeErr) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_REST) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_ARequesterIsRefusedBeforeItIsAsked)
32. The server wires the gate once: `tickets.SetResolveGate` calls `CheckToResolve` with the ticket's id, category, type and item, when the custom field service exists. A nil gate gates nothing. (src: backend/internal/server/server.go#New) (src: backend/internal/domain/ticket/service.go#Service.SetResolveGate) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_NoGateWiredIsToday)
33. `gateResolve` asks the gate only for a move whose target is Resolved or Closed and only when the ticket is not already finished (Resolved or Closed). It reads the ticket as stored before the transaction, so a refusal writes and announces nothing. A value cleared between the check and the move lets one ticket through. (src: backend/internal/domain/ticket/service.go#Service.gateResolve) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_UpdateStatusIntoResolvedAndClosedFromOpen) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_MovesThatAreNotGated)
34. Four service methods ask the gate before their transaction: `UpdateStatus` (MCP `update_ticket_status`), `Update` when the patch carries a status (`PATCH /api/v1/tickets/{id}`), `Resolve` (`POST /api/v1/tickets/{id}/resolve`) and `CloseAs` (`POST /api/v1/tickets/{id}/close`). A `PATCH` that carries a status and other changes is refused as a whole, so an assignment in the same request is not applied. (src: backend/internal/domain/ticket/service.go#Service.UpdateStatus) (src: backend/internal/domain/ticket/service.go#Service.Update) (src: backend/internal/domain/ticket/service.go#Service.Resolve) (src: backend/internal/domain/ticket/service.go#Service.CloseAs) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_REST) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_MCP) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_UpdateIsAllOrNothing)
35. `CloseAs` is a person's close: it asks the gate (with the Closed status) and then calls `Close`. A ticket already Resolved or Closed is not asked, so closing a resolved ticket is never held to a field. `handleCloseTicket`, the HTTP door, calls `CloseAs`. (src: backend/internal/domain/ticket/service.go#Service.CloseAs) (src: backend/internal/server/handler_tickets.go#Server.handleCloseTicket) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_CloseAs) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_CloseOfAResolvedTicketIsNotHeldToIt)
36. `Close` itself and `AutoClose` never ask the gate: the scheduler has no actor, and for `Close` authorisation belongs to the caller (a recorded decision, see [[adr-0002-close-skips-transition-check]]). `ResolveAsDuplicate` is not gated either, because a duplicate's work lives on the other ticket. A reopen, a move between open statuses, Resolved to Closed and a follow-up are not gated. (src: backend/internal/domain/ticket/service.go#Service.Close) (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_CloseAndAutoCloseAreNotGated) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_ResolveAsDuplicateIsNotGated) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_ReopenIsNotGated) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_AsADuplicateIsNotHeldToIt)
37. `required_to_resolve` is sent on the admin assignment routes always, and on a `GET /tickets/fields` row to staff and administrators only (`FormField.RequiredToResolve` is nil for anyone else): a requester, a copy and a guest are never sent it. (src: backend/internal/domain/customfield/viewer_rules.go#formFieldOf) (src: backend/internal/domain/customfield/customfield.go#Assignment) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_RuleIsNeverSentToARequester) (test: backend/internal/domain/customfield/service_resolve_test.go#TestFormFieldsFor_RequiredToResolveIsStaffs)
38. Changing `required_to_resolve` writes `custom_field_attachment_changed` with `required_to_resolve` on each side (and the attachment's other keys); a place attached with it on says `required_to_resolve: true` in its `custom_field_attached` entry; every other entry reads as it did. A refused resolve writes nothing. (src: backend/internal/domain/customfield/audit.go#entriesForAttachmentChange) (src: backend/internal/domain/customfield/audit.go#withGuests) (test: backend/internal/domain/customfield/service_resolve_test.go#TestAudit_RequiredToResolveBothSides) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_AdminAssignmentRoutes)
39. `required_to_resolve` is independent of the form: a place that does not show the field on the new-ticket form can still require it to resolve, and a place with `required_on_new` and nothing else gates no resolve. (src: backend/internal/domain/customfield/customfield.go#Assignment) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_IsOffForAPlaceThatDoesNotSayIt)
40. The down migration of 000085 drops the column and does not refuse: losing a gate lets a ticket be resolved without a value and shows nobody anything they could not read before. (src: backend/internal/database/migrations/000085_custom_field_required_to_resolve.down.sql:4) (test: backend/internal/database/migration_000085_custom_field_required_to_resolve_test.go#TestMigration085_DownDropsItAndUpRestoresIt)
41. A field that is both locked once resolved and required to resolve can trap a ticket: on a ticket that was resolved without the value (as a duplicate, which is not gated, or before either setting was turned on) and then reopened with the field empty, staff cannot fill it (`403`, the lock) and cannot resolve (`400`, the gate). An administrator can fill it, or resolve the ticket as a duplicate. Neither rule bends for the other, and the Custom Fields page says so under a field that has both settings. (src: backend/internal/domain/customfield/viewer_rules.go#CanEditValue) (src: backend/internal/domain/customfield/service.go#Service.MissingToResolve) (`describeResolve` in `frontend/src/pages/admin/FieldPlacesSection.tsx`) (test: frontend/src/pages/admin/custom-fields-required-to-resolve.test.tsx#"warns when the field is also locked once resolved: staff cannot fill it on a reopened ticket")

## Edge cases

1. A requester sends a value for a staff-only field in `custom_fields` on create: the ticket is made, the value is dropped, and the warning says `not_on_ticket`. (test: backend/internal/domain/customfield/service_staffonly_test.go#TestSetCreationValues_RequesterStaffOnlyIsNotWrittenAndDoesNotAnnounceItself)
2. A staff-only field held on a ticket whose category no longer attaches it: a requester still does not see the value; staff see it. (test: backend/internal/domain/customfield/service_staffonly_test.go#TestValuesFor_StaffOnlyAcrossReclassification)
3. `staff_only` set on a field that a place offers to guests: refused `400`, naming the place. (test: backend/internal/domain/customfield/service_staffonly_test.go#TestStaffOnly_RefusedWhileOfferedToGuests)
4. Staff `PUT` a locked field and an ordinary one together on a resolved ticket: `403` naming the locked field, and the ordinary one is not written. (test: backend/internal/server/handler_custom_fields_locked_test.go#TestHandlerPutCustomFields_LockedOnceResolved)
5. A locked field on a resolved ticket that is reopened: staff are still refused; an administrator changes it. (test: backend/internal/server/handler_custom_fields_locked_test.go#TestHandlerPutCustomFields_LockedOnceResolved)
6. An inactive locked field: refused `400` for staff and for an administrator; the lock does not change that. (test: backend/internal/domain/customfield/service_locked_test.go#TestCanEditValue_LockedOnceResolved)
7. `POST /tickets/{id}/resolve` with two required fields empty: `400 bad_request` naming both, in form order, and the status is unchanged. (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_REST)
8. A required field that holds only spaces counts as empty, and one missing field is named alone. (test: backend/internal/domain/customfield/service_resolve_test.go#TestMissingToResolve)
9. A move from New to In Progress, or between any open statuses, is not held to the gate. (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_MovesThatAreNotGated)
10. A resolved ticket reopened and resolved again is gated again: it is open, and the move is out of an open status. (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_MovesThatAreNotGated)
11. An administrator's `POST /close` of a ticket that was never resolved is held to the gate; of a Resolved ticket it is not. (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_REST) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_CloseAs)
12. A ticket in the same `PATCH` as a status change into Resolved is refused with its assignment; neither is applied. (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_REST)
13. A requester who tries to move a ticket to Resolved is refused by the role rule, not by the gate, and learns no field name. (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_ARequesterIsRefusedBeforeItIsAsked)

## Flows

```mermaid
flowchart TD
    A[Move to Resolved or Closed by a person] --> B{role may move there?}
    B -- no --> X[refused as ever: 403, no field named]
    B -- yes --> C{target Resolved or Closed, ticket not finished?}
    C -- no --> Y[no gate: ordinary change]
    C -- yes --> D[MissingToResolve: active fields whose most specific place requires it and hold no value]
    D -- none missing --> Y
    D -- some missing --> Z[400 bad_request naming each field; nothing written]
```

Caption: the resolve gate as `UpdateStatus`, `Update`, `Resolve` and `CloseAs` run it before their transaction. (src: backend/internal/domain/ticket/service.go#Service.gateResolve) (src: backend/internal/domain/customfield/service.go#Service.MissingToResolve)

```mermaid
flowchart TD
    P[PUT custom-fields] --> Q{staff or administrator?}
    Q -- no --> R[403 only staff can edit custom fields]
    Q -- yes --> S{field active?}
    S -- no --> T[400 inactive]
    S -- yes --> U{locked, ticket ever resolved, caller not administrator?}
    U -- yes --> V[403 naming the field]
    U -- no --> W[write all, one entry per changed field]
```

Caption: `CanEditValue`, run for every field of a `PUT`; one refusal refuses all. (src: backend/internal/domain/customfield/viewer_rules.go#CanEditValue)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| POST, PATCH | `/api/v1/admin/custom-fields`, `/api/v1/admin/custom-fields/{id}` | `createFieldDef`, `updateFieldDef` | administrator session, or an administrator's key with `categories:write`; sets `staff_only`, `locked_once_resolved` |
| POST, PATCH | `/api/v1/admin/categories/{id}/fields`, `.../types/{typeId}/fields`, `.../items/{itemId}/fields` and `/{assignmentId}` | `createCategoryFieldAssignment`, `updateCategoryFieldAssignment` and the type and item pairs | the same; sets `required_to_resolve` |
| GET | `/api/v1/admin/custom-fields/{id}/usage` | `getFieldDefUsage` | administrator session only |
| GET | `/api/v1/tickets/fields` | `resolveFieldsForCTI` | any signed-in caller; rows by viewer (rules 6, 25, 37) |
| GET | `/api/v1/tickets/{id}/custom-fields` | `listTicketCustomFields` | a caller who may read the ticket; values by viewer (rule 7) |
| PUT | `/api/v1/tickets/{id}/custom-fields` | `putTicketCustomFields` | staff and administrators; the lock applies (rules 20 to 22) |
| PATCH, POST | `/api/v1/tickets/{id}`, `/resolve`, `/close` | `updateTicket`, `resolveTicket`, `closeTicket` | staff and administrators; the gate applies (rule 34) |

Capability rows: `fields.form`, `fields.values.read`, `fields.values.write`, `ticket.status`, `ticket.resolve` and `ticket.close` ([[capability-table]]). (src: docs/api/openapi.yaml#resolveFieldsForCTI) (src: docs/api/openapi.yaml#putTicketCustomFields) (src: docs/api/openapi.yaml#createCategoryFieldAssignment)

### MCP tools

| Tool | REST twin | Rule that applies |
|---|---|---|
| `list_ticket_fields` | `GET /api/v1/tickets/fields` | staff-only fields are left out for a requester (rule 8) |
| `get_ticket` | `GET /api/v1/tickets/{id}` with `GET /api/v1/tickets/{id}/custom-fields` | `ValuesFor` (rule 7) |
| `create_ticket` with `custom_fields` | `POST /api/v1/tickets` | rule 9 |
| `update_ticket_status` | `PATCH /api/v1/tickets/{id}` | the resolve gate (rule 34) |

No MCP tool writes a value after creation, so the lock has no MCP surface. (src: backend/internal/mcp/server.go#Server.handleListTicketFields)

### UI

- Custom Fields page, `frontend/src/pages/admin/CustomFieldsPage.tsx`: a **Who sees it** radio group (Requester and staff, Staff only; Staff only is disabled, with a line naming the places, while a place offers the field to guests), a **Locked once resolved** checkbox, a **Required to resolve** checkbox on each place beside Required, and the badges **Staff only** and **Locked** in the list. A sentence under the place list says what the required places add up to, and one more warns of the locked-and-required trap (rule 41).
- Categories page, `frontend/src/pages/admin/CategoriesPage.tsx`: a **Required to resolve** checkbox on each field of a node, and "Staff only: never offered to guests." under a staff-only field.
- Ticket page field card, `frontend/src/components/ticket/CustomFieldsPanel.tsx`: for staff and administrators, the marks **Staff only**, **Locked once resolved** and **Needed to resolve** (an empty field its place requires, while the ticket is open), and "Only an administrator can change it now." with the field read-only for staff once `everResolved(ticket)` is true. `frontend/src/lib/everResolved.ts` mirrors `EverResolved` and the server decides regardless.

(src: frontend/src/pages/admin/CustomFieldsPage.tsx#WhoSeesField) (src: frontend/src/pages/admin/CustomFieldsPage.tsx#LockedField) (src: frontend/src/components/ticket/CustomFieldsPanel.tsx#CustomFieldsPanel) (src: frontend/src/lib/everResolved.ts#everResolved) (test: frontend/src/components/ticket/CustomFieldsPanel.test.tsx#"makes a locked field read-only for staff once the ticket has been resolved, and says who can change it") (test: frontend/src/components/ticket/CustomFieldsPanel.test.tsx#"marks an empty one for staff while the ticket is open, and no other")

## Configuration

No setting and no environment variable. The flags are columns, set per field or per place by an administrator. What an existing install sees: migrations 000083 to 000085 add the three columns with default false, so every existing field is for requesters and staff, editable by staff at any time and gates nothing. A new field is the same unless the create body (or the assignment body for `required_to_resolve`) says otherwise. (src: backend/internal/database/migrations/000083_custom_field_staff_only.up.sql:11) (spec: DESIGN.md, section "Who sees a field")

## Events and audit

Audit actions, entity `custom_field` and the definition's id unless noted:

| Action | When | Keys |
|---|---|---|
| `custom_field_created` | a field is created | `staff_only: true` and `locked_once_resolved: true` only where set |
| `custom_field_visibility_changed` | `staff_only` changes | `field_name`, `staff_only`, each side |
| `custom_field_lock_changed` | `locked_once_resolved` changes | `field_name`, `locked_once_resolved`, each side |
| `custom_field_attached` | a place is attached | `required_to_resolve: true` only where set |
| `custom_field_attachment_changed` | a place's flags change | `required_to_resolve` on each side when it changed |
| `custom_field_changed` | a ticket's value changes (entity `ticket`) | `field_def_id`, `field_name`, `value_set`; never the value |

The keys `staff_only`, `locked_once_resolved` and `required_to_resolve` are on the audit view's allow-list, so the admin audit shows them. No event is raised: a refused resolve writes and announces nothing. (src: backend/internal/domain/customfield/audit.go#entriesForChange) (src: backend/internal/domain/audit/audit.go#shownKeys) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestAudit_StaffOnlyBothSides) (test: backend/internal/domain/customfield/service_locked_test.go#TestAudit_LockedBothSides) (test: backend/internal/domain/customfield/service_resolve_test.go#TestAudit_RequiredToResolveBothSides)

## Security notes

- A staff-only value reaches a requester only through a reader that skips `Readable`. The parity matrix plants canaries to catch one. (src: backend/internal/domain/customfield/viewer_rules.go#Readable) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_NoCanaryInForbiddenBody)
- A refusal to a requester names no field: a value sent for a staff-only field is `not_on_ticket`, and a requester's resolve is refused by the role rule before the gate is asked. (src: backend/internal/domain/customfield/viewer_rules.go#Service.creationFields) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_ARequesterIsRefusedBeforeItIsAsked)
- Widening a staff-only field is the one change that shows old values to new readers, so the page asks with a count and the down migration of 000083 refuses while any field is staff only.
- The audit entries never carry a value; `custom_field_changed` carries only whether a value is set. (src: backend/internal/domain/customfield/audit.go#entriesForValueChange)

## Tests that pin it

- `backend/internal/domain/customfield/service_staffonly_test.go`: readability, form rows, values, creation, follow-up, the guest rules, the audit.
- `backend/internal/domain/customfield/service_locked_test.go`: `CanEditValue`, `SetValues`, creation and follow-up, who is told, the audit.
- `backend/internal/domain/customfield/service_resolve_test.go`: `MissingToResolve`, the words, defaults, the audit, who is told.
- `backend/internal/domain/ticket/resolve_gate_test.go`: every move that is and is not gated, and `CloseAs`.
- `backend/internal/domain/ticket/ever_resolved_test.go#TestTicket_EverResolved`: the three stamps.
- `backend/internal/server/handler_custom_fields_staffonly_test.go`, `handler_custom_fields_locked_test.go`, `handler_custom_fields_required_to_resolve_test.go`: the HTTP and MCP behaviour.
- `backend/internal/database/migration_000083_custom_field_staff_only_test.go`, `migration_000084_custom_field_locked_test.go`, `migration_000085_custom_field_required_to_resolve_test.go`: defaults and the down migrations.
- `frontend/src/pages/admin/custom-fields-staff-only.test.tsx`, `custom-fields-required-to-resolve.test.tsx`, `categories-staff-only.test.tsx`, `categories-required-to-resolve.test.tsx` and `frontend/src/components/ticket/CustomFieldsPanel.test.tsx`: the pages.

## Rebuild checklist

- [ ] C1 the three columns, default false, no check constraints ([[data-custom-fields]])
- [ ] C2 the admin routes accept the three flags; the form and value routes shape rows by viewer
- [ ] C3 MCP twins: `list_ticket_fields`, `get_ticket`, `create_ticket`, `update_ticket_status`
- [ ] C4 no setting and no environment variable
- [ ] C5 rules 1 to 41 and the edge cases numbered and cited
- [ ] C6 the six audit actions of the table are written in the transaction of the change
- [ ] C7 the Custom Fields page, the Categories page and the ticket field card
- [ ] C8 the tests above pass
- [ ] C9 related decisions: [[adr-0002-close-skips-transition-check]]
- [ ] C10 the questions under rules 14 and 19 are open
- [ ] C11 every fact a rebuilder needs is stated here
- [ ] `Readable` is asked before every other rule by every reader of a definition or a held value
- [ ] `CanEditValue` order: not staff, inactive, locked after the first resolve
- [ ] The gate is asked by `UpdateStatus`, `Update` (with a status), `Resolve` and `CloseAs`, and not by `Close`, `AutoClose`, `ResolveAsDuplicate`, a reopen or a follow-up

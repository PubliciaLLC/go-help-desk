---
title: Custom fields
type: chapter
area: features
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/customfield/**
  - backend/internal/database/customfieldstore/**
  - backend/internal/server/handler_custom_fields.go
  - backend/queries/custom_fields.sql
design_sections:
  - Custom Fields
  - Field Definitions
  - Deactivating a field
  - "Options: retiring and deleting"
  - Where a field appears
  - Required fields
  - Guests
  - Display order
  - Custom Fields > Audit
  - Values
migrations: ["000009", "000039", "000040", "000059", "000065"]
openapi_tags: ["Admin: Catalogue", "Tickets", "Guest"]
aliases: [custom fields, fields]
---
# Custom fields

Custom fields let an administrator attach structured data to a ticket beyond the fixed fields (subject, description, priority, classification). An administrator defines a field once, attaches it to categories, types or items of the classification tree, and chooses whether the new-ticket form shows it, requires it, and offers it to guests. Staff write values after creation. Requesters and guests write values only while they create a ticket.

**Spec:** `DESIGN.md`, section "Custom Fields" and its subsections. This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: field definitions (type, options, retired options, order, active flag, own maximum length), attachments to the classification tree, the form rows each caller sees, required checks, value writes at creation and after, guest offers, the field audit entries, and the MCP and REST doors for them.

Out: ticket creation as a whole ([[ticket-submission-by-role]]), the public guest form ([[guest-access]]), the classification tree itself ([[cti-classification]]), the audit view ([[audit]]), and the table layout ([[data-custom-fields]]). Follow-up tickets copy values; the copy rule is here, the follow-up flow is in [[follow-ups-and-linked-tickets]].

## Concepts

- **Field definition**: one row in `custom_field_defs`, global, with a unique name. Never hard-deleted (Rule 9).
- **Option in use / retired option**: for a `select` field, `options` holds the values that may be chosen; `retired_options` holds values no longer offered that tickets may still hold.
- **Attachment (placement)**: one row in `custom_field_assignments` that puts a field on a category, a type or an item. Creating a field attaches it nowhere.
- **Level**: category, type or item. A field reaches a ticket through the category, type and item the ticket has.
- **Most specific attachment**: when a field is attached at more than one level of one path, the item beats the type and the type beats the category. Its settings and its level apply.
- **Form row**: a field a caller's new-ticket form shows, with its settings.
- **Offered to guests**: an attachment on a category with `visible_to_guests` set. Only these fields reach a guest.

## Data

| Table | Role here | Data note |
|---|---|---|
| `custom_field_defs` | Definition: name (unique), type, `options` and `retired_options` (JSON arrays), `sort_order`, `active`, `max_length` | [[data-custom-fields]] |
| `custom_field_assignments` | Placement: `scope_type`, `scope_id` (no foreign key), `visible_on_new`, `required_on_new`, `visible_to_guests`, `sort_order` (stored, not used for ordering) | [[data-custom-fields]] |
| `ticket_custom_field_values` | One row per ticket and field; `value` is text | [[data-custom-fields]] |
| `categories`, `types`, `items` | Deleting a node deletes its assignments in the same statement (Rule 16) | [[data-catalogue-and-groups]] |
| `tickets` | A value belongs to a ticket; the ticket's classification decides which fields it has | [[data-tickets]] |

## Rules

Definitions

1. A field is one of four types: `text`, `textarea`, `number`, `select`. Any other type is refused. (src: backend/internal/domain/customfield/customfield.go#FieldType) (src: backend/internal/domain/customfield/service.go#validateFieldType)
2. The name is trimmed and must not be empty. A duplicate name is refused as a conflict, because `custom_field_defs.name` is unique. (src: backend/internal/domain/customfield/service.go#Service.CreateFieldDefLimited) (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.CreateFieldDef) (spec: DESIGN.md, section "Field Definitions")
3. A `select` field needs at least one option when it is created and whenever a change leaves it with none. (src: backend/internal/domain/customfield/service.go#checkChange) (test: backend/internal/domain/customfield/service_test.go#TestPatchFieldDef_OptionRules)
4. An option is refused when it is blank after trimming, when it appears twice across the two lists (compared exactly: `a` and `A` differ), or, for an option in use that the field did not already have as a select, when it is over 255 characters. A retired option is not checked for length. These checks run on create, and on an update that changes either list or makes the field a select. An update that changes neither list is not checked, so an old bad option can still be renamed or reordered. (src: backend/internal/domain/customfield/service.go#checkOptionLists) (src: backend/internal/domain/customfield/service.go#checkOptionLength) (test: backend/internal/domain/customfield/service_legacy_options_test.go#TestLegacyLongOption_CanBeShortenedAndDoesNotBlockOtherEdits) (test: backend/internal/server/handler_custom_fields_rules_test.go#TestFieldDefs_RefuseBlankAndDuplicateOptions)
5. An option can be retired only if it is in the options in use already. A value in both lists is refused. (src: backend/internal/domain/customfield/service.go#checkChange) (test: backend/internal/domain/customfield/service_rules_test.go#TestFieldDef_RefusesBlankAndDuplicateOptions)
6. A value that leaves both lists is a delete. The delete is refused with `409 conflict` while any ticket holds that value. The check runs under a row lock on the definition, in the transaction that writes the change. (src: backend/internal/domain/customfield/service.go#checkChange) (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.UpdateFieldDef) (test: backend/internal/domain/customfield/service_test.go#TestPatchFieldDef_OptionRules)
7. The field type can change only while no ticket holds a value for the field. A change with a held value is refused as a conflict. (src: backend/internal/domain/customfield/service.go#checkChange) (test: backend/internal/domain/customfield/service_test.go#TestPatchFieldDef_TypeChangeAfterTheValueIsCleared)
8. Options on a type other than `select` are stored as sent and never read. (src: backend/internal/domain/customfield/service.go#checkChange) (spec: DESIGN.md, section "Field Definitions")
9. Definitions are deactivated, never deleted. The routes offer no delete for a definition. (src: backend/internal/server/routes.go#Server.adminRouter) (spec: DESIGN.md, section "Deactivating a field")
10. Display order is set by `PUT /admin/custom-fields/order`. The body lists every definition once. A repeated id is `400`. A list that does not match the stored definitions is `409` and writes nothing. (src: backend/internal/domain/customfield/service.go#Service.ReorderFieldDefs) (test: backend/internal/domain/customfield/service_test.go#TestReorderFieldDefs)
11. A text or textarea field may carry its own `max_length`, a whole number from 1 up to one below the type's cap (254, or 9,999 for textarea). Other types refuse it. (src: backend/internal/domain/customfield/service.go#checkMaxLength) (test: backend/internal/domain/customfield/service_maxlength_test.go#TestCreateFieldDefLimited_Validation)
12. The limit that applies is the smaller of the field's own limit and the type's cap. (src: backend/internal/domain/customfield/customfield.go#FieldDef.EffectiveMaxLength) (test: backend/internal/domain/customfield/service_maxlength_test.go#TestEffectiveMaxLength)

Attachments and where a field appears

13. An attachment puts a field on one category, type or item. A field attached at a category shows on every type and item under it; a field attached at a type shows on the type's items. (src: backend/internal/domain/customfield/service.go#Service.attachedAt) (spec: DESIGN.md, section "Where a field appears")
14. A field is refused when it is attached above or below a place it already sits on along one path of the tree, or at the same place twice. The refusal is `409 conflict` and names where the field already is; for the same place twice the message is only `this field is already assigned here`, with no place named. Two sibling types under one category may both carry it. The check runs under a row lock on the definition, so two attachments made together cannot both land. (src: backend/internal/database/customfieldstore/customfieldstore.go#refuseOverlap) (test: backend/internal/server/handler_custom_fields_rules_test.go#TestAttachOverlapping_IsRefused)
15. Overlaps that already exist in a 1.3.0-beta database are left alone. The most specific attachment still decides for them. (src: backend/internal/domain/customfield/service.go#mostSpecific) (spec: DESIGN.md, section "Where a field appears")
16. Deleting a category, type or item deletes its attachments in the same statement, and a category's delete also covers its types' and items' attachments. (src: backend/queries/categories.sql:26) (spec: DESIGN.md, section "Display order")
17. Attachment routes check the whole path first. An item must belong to its type, and a type to its category. A mismatch, or a missing scope, is `404`. (src: backend/internal/server/handler_admin_cti.go#Server.resolveCTIPath) (spec: DESIGN.md, section "Display order")
18. A field is offered once, however many of its attachments the ticket's path has. Its settings and level come from its most specific attachment. (src: backend/internal/domain/customfield/service.go#Service.ResolveFieldsForCTI) (src: backend/internal/domain/customfield/service.go#mostSpecific) (test: backend/internal/domain/customfield/service_test.go#TestResolveFields_FieldOnCategoryAndTypeAppearsOnce) (test: backend/internal/domain/customfield/service_test.go#TestResolveFields_MostSpecificAttachmentWins)
19. Fields are listed by level (category, type, item), then by the field's own number, then by name. A field that holds a value but is no longer attached goes after the item level. (src: backend/queries/custom_fields.sql:124) (src: backend/internal/domain/customfield/viewer_rules.go#levelRank) (test: backend/internal/domain/customfield/service_test.go#TestResolveFieldsForCTI_OrdersByScopeLevel) (spec: DESIGN.md, section "Display order")
20. The attachment's own `sort_order` is accepted and stored, and nothing orders by it. (src: backend/internal/domain/customfield/service.go#Service.ResolveFieldsForCTI) (spec: DESIGN.md, section "Display order")
21. Attachment flags are `visible_on_new`, `required_on_new` and `visible_to_guests`. `required_on_new` means something only while the field is shown on the form. (src: backend/internal/domain/customfield/customfield.go#Assignment) (spec: DESIGN.md, section "Where a field appears")
22. `visible_to_guests` is allowed only on a category's attachment. Any other scope is `400`. (src: backend/internal/domain/customfield/service.go#checkGuestScope) (test: backend/internal/domain/customfield/service_rules_test.go#TestAttach_GuestFlagIsForCategoryAttachmentsOnly)

The form and required fields

23. The form rows for a staff member or administrator are every attachment the ticket's path resolves to, active or not. The staff form reads inactive fields too. (src: backend/internal/domain/customfield/viewer_rules.go#Service.FormFieldsFor) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestFormFieldsFor_RequesterOnlyFormRows)
24. The form rows for a requester are the attachments with `visible_on_new` on an active field, at the levels the requester may see. An archived node gives a requester no rows. (src: backend/internal/domain/customfield/viewer_rules.go#Service.FormFieldsFor) (src: backend/internal/domain/customfield/viewer_rules.go#shownOnForm) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestFormFieldsFor_ArchivedNothingForRequester)
25. The form rows for a guest are the offered fields (Rule 54). (src: backend/internal/domain/customfield/viewer_rules.go#Service.FormFieldsFor) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_ListsOnlyWhatWasOffered_InANarrowShape)
26. A field is required of a new ticket when its most specific attachment has `visible_on_new` and `required_on_new` and the field is active. A hidden, inactive or non-resolving field is not required. (src: backend/internal/domain/customfield/service.go#checkRequired) (test: backend/internal/domain/customfield/service_rules_test.go#TestCheckRequired_MostSpecificAttachmentDecides) (spec: DESIGN.md, section "Required fields")
27. A missing value, an empty value and a value of spaces all count as missing. The refusal is `400 bad_request` and names each missing field. (src: backend/internal/domain/customfield/service.go#checkRequired) (test: backend/internal/server/handler_custom_fields_rules_test.go#TestCreateTicket_RequiredFieldsAreEnforced)
28. A required value must also be one the field accepts. A value the field would drop is refused as `400` before creation. The same pre-create check refuses a value over the field's limit on any offered active field, required or not: `checkRequired` runs the length test for every offered active attachment before it looks at `required_on_new`. So an over-length value is a `400` before the ticket exists, and is not only the creation warning of Rule 32. (src: backend/internal/domain/customfield/service.go#checkRequired) (test: backend/internal/server/handler_custom_fields_rules_test.go#TestCreateTicket_RequiredValueMustBeAcceptable)
29. The required check runs before the ticket is created, for every caller, so a refusal does not spend a tracking number. The check and the create are not one transaction, so an administrator who makes a field required in between lets one ticket through without it. (src: backend/internal/domain/customfield/service.go#Service.CheckCreation) (spec: DESIGN.md, section "Required fields") (test: backend/internal/server/handler_custom_fields_rules_test.go#TestCreateTicket_RequiredFieldsAreEnforcedOnBehalf)
30. A requester is judged over the fields their form offers, not every field the path resolves to. (src: backend/internal/domain/customfield/viewer_rules.go#Service.creationFields) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestCheckCreation_RequesterIsJudgedOverTheFormOnly)
31. Follow-up tickets take no `custom_fields` and are never checked for required fields. They copy the original's values afterwards (Rule 37). (src: backend/internal/domain/customfield/service.go#Service.CopyValues) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestFollowUp_IsNotHeldToRequiredFields)

Creation writes

32. Values sent with a new ticket are written after the ticket exists, in one transaction. Each entry that cannot be written becomes a warning with a reason. The reasons are `invalid_field_id`, `duplicate_field_id`, `not_on_ticket`, `not_offered`, `inactive`, `retired_option`, `not_an_option`, `not_a_number`, `too_long` and `not_saved`. (src: backend/internal/domain/customfield/customfield.go#Reason) (src: backend/internal/domain/customfield/service.go#Service.SetCreationValues) (test: backend/internal/domain/customfield/service_test.go#TestSetCreationValues_WarningsNameEachDroppedField)
33. Two keys that spell one field id (case or braces) are both dropped with `duplicate_field_id`. Neither is written. (src: backend/internal/domain/customfield/service.go#Service.setCreationValues) (test: backend/internal/domain/customfield/service_test.go#TestSetCreationValues_TwoSpellingsOfOneFieldAreDroppedAndReported)
34. A requester's value for a field the form does not offer is not written and comes back as `not_offered`. (src: backend/internal/domain/customfield/service.go#Service.setCreationValues) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetCreationValues_RequesterHiddenFieldIsNotOffered)
35. An empty value is "no value": it is not written and not a warning. (src: backend/internal/domain/customfield/service.go#Service.setCreationValues) (spec: DESIGN.md, section "Values")
36. A failed write of the values is answered by the door, by what the ticket needs. If a required field is on the ticket, REST and MCP creation fail (`500` on REST, an error on MCP) and the answer names the ticket that was filed. A guest gets `201` with `custom_fields_saved: false` and a notice. A NUL character in a value is refused with `400` before anything is created, with no warning. Otherwise the request is `201` with `not_saved` in `warnings` (for a write that failed; a value that is not valid UTF-8 cannot arrive, because the JSON decoder replaces its bytes with U+FFFD). (src: backend/internal/domain/customfield/service.go#Service.CheckCreation) (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestCreateTicket_AFailedValueWriteFailsTheRequestWhenAFieldIsRequired) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestCreateTicket_AFailedValueWriteIsStillAWarningWhenNothingIsRequired) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestGuestCreate_AFailedValueWriteSaysTheTicketWasReceivedAndToCheckEmail) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestMCPCreateTicket_AFailedValueWriteFailsTheCallWhenAFieldIsRequired)
37. Follow-up values are copied from the original. A requester's follow-up copies only the fields the form shows. Each copied value is held to the field's current rules. A refused one is left out and logged; the follow-up's answer carries no warning for it. (src: backend/internal/server/server.go#New) The copy is not atomic with the follow-up. (src: backend/internal/domain/customfield/service.go#Service.CopyValues) (test: backend/internal/domain/customfield/service_copy_test.go#TestCopyValues_ARequesterCarriesOnlyWhatTheFormShows) (test: backend/internal/domain/customfield/service_copy_test.go#TestCopyValues_OneRefusedValueDoesNotStopTheOthers)

Values after creation

38. A value is written through `PUT /tickets/{id}/custom-fields`. The order of refusals is fixed: the capability is checked first, then the keys must be field ids and none may repeat, then each field must be on the ticket at the levels the caller sees, then each field must be writable by the caller, then each value must be one the field accepts. Nothing is written if any entry is refused. (src: backend/internal/domain/customfield/viewer_rules.go#Service.SetValues) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_OrderOfRefusals) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_RefusesRequesterBeforeParsing)
39. Only staff and administrators write values after creation. A requester gets `403` with "only staff can edit custom fields", before the body is read. (src: backend/internal/domain/customfield/viewer_rules.go#CanEditValue) (src: backend/internal/domain/customfield/viewer_rules.go#RequireWrite) (test: backend/internal/server/handler_custom_fields_viewer_test.go#TestPutCustomFields_RequesterIs403BeforeParsing) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestCanEditValue)
40. A deactivated field takes no write, a clear included, and its stored value is kept. (src: backend/internal/domain/customfield/service.go#checkValue) (test: backend/internal/server/handler_custom_fields_inactive_test.go#TestPutCustomFields_InactiveFieldRefusesAClear) (test: backend/internal/server/handler_custom_fields_inactive_test.go#TestPutCustomFields_InactiveFieldKeepsItsStoredValue)
41. A value is checked against a field's own limit and its type's limit. The check is in `checkValue`, which every write runs. (src: backend/internal/domain/customfield/service.go#checkValue) (test: backend/internal/domain/customfield/service_limits_test.go#TestSetValues_RefusesAValueOverTheLimit)
42. A text value is at most 255 characters, a textarea value 10,000 characters, and a number or select value 255. Length counts Unicode characters, not bytes. (src: backend/internal/domain/customfield/customfield.go#MaxChars) (test: backend/internal/domain/customfield/service_limits_test.go#TestValueLimits_ByFieldType) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestCreateTicket_ValueLimits)
43. A value that is already stored over a limit, and sent back unchanged, is not checked again. A different value is checked. (src: backend/internal/domain/customfield/service.go#decideWrite) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestPutCustomFields_AValueAlreadyOverTheLimitStaysAndIsNotRecheckedUnchanged) (test: backend/internal/domain/customfield/service_maxlength_test.go#TestLoweredLimit_LeavesStoredValuesAndDoesNotRecheckAnUnchangedOne)
44. Lowering a field's own limit never changes stored data. The store and the database know only the type's cap, so a direct store write is held only to that cap. (src: backend/internal/database/customfieldstore/customfieldstore.go#checkTypeCap) (spec: DESIGN.md, section "Values")
45. A `number` value is trimmed, then must parse as a decimal number. Hexadecimal, underscores, `NaN` and infinities are refused. The trimmed text is stored as written. (src: backend/internal/domain/customfield/number.go#IsNumber) (test: backend/internal/domain/customfield/number_test.go#TestIsNumber)
46. A `select` value must be one of the options in use. A retired option is refused with its own reason, and a guest is told the same as for an unknown option. (src: backend/internal/domain/customfield/service.go#checkRest) (src: backend/internal/domain/customfield/service.go#refusalFor) (test: backend/internal/domain/customfield/service_test.go#TestSetValue_RefusesARetiredOption) (test: backend/internal/domain/customfield/service_limits_test.go#TestCheckGuestValues_RetiredOptionReadsLikeAnUnknownOne)
47. A ticket that holds a retired option keeps showing it, marked as retired, and a write may not set it again. (src: backend/internal/domain/customfield/customfield.go#TicketFieldValue) (test: backend/internal/server/handler_custom_fields_rules_test.go#TestTicketRoutes_ReturnRetiredOptions)
48. Locks differ by path. Only the audited `PUT` (`SetValuesAudited`) locks the ticket row first, `FOR NO KEY UPDATE`, through `LockTicketForValueEdit`. Creation writes and `WriteValues` (through `SetValues`) take no ticket lock. Every path then locks the field definitions it touches with `FOR SHARE`, `LockCustomFieldDefsForShare`, in id order, and decides under those locks. (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.setValues) (src: backend/queries/custom_fields.sql:29) (src: backend/queries/custom_fields.sql:42) (spec: DESIGN.md, section "Values")

Audit

49. Every change to a definition, its options or its attachments writes an audit entry in the same transaction. The entity type is `custom_field`, and the entity id is the definition id. (src: backend/internal/domain/customfield/audit.go#newEntry) (test: backend/internal/domain/customfield/service_test.go#TestPatchFieldDef_AuditsWithTheActor) (test: backend/internal/domain/customfield/service_test.go#TestEveryMutatingMethodRecordsItsActor)
50. A value change writes one entry per field whose stored value changed, on entity type `ticket`, with action `custom_field_changed`. The entry records only whether a value is set, never the value. An unchanged field writes no entry. (src: backend/internal/domain/customfield/audit.go#entriesForValueChange) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_AuditsEachChangedField) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_NoChangeNoEntry)
51. Values written at creation write no entry of their own. The ticket's creation entry stands for them. (src: backend/internal/domain/customfield/service.go#Service.SetCreationValues) (spec: DESIGN.md, section "Custom Fields > Audit")
    > [!question] No test pins this.
52. Field actions are `custom_field_created`, `custom_field_option_added`, `custom_field_renamed`, `custom_field_type_changed`, `custom_field_deactivated`, `custom_field_reactivated`, `custom_field_reordered`, `custom_field_max_length_changed`, `custom_field_option_moved`, `custom_field_option_retired`, `custom_field_option_restored`, `custom_field_option_deleted`, `custom_field_attached`, `custom_field_attachment_changed` and `custom_field_detached`. Each names the field in every state it records. (src: backend/internal/domain/customfield/audit.go#entriesForChange) (test: backend/internal/domain/customfield/audit_test.go#TestEntriesForChange) (test: backend/internal/domain/customfield/audit_guests_test.go#TestAssignmentEntries_GuestFlag)
53. A change to a field's own maximum length is audited with the limit that applied before and after. (src: backend/internal/domain/customfield/audit.go#entriesForChange) (test: backend/internal/server/handler_custom_fields_maxlength_test.go#TestAdminFieldDefs_MaxLengthChangeIsAudited)

Guests

54. A guest is offered the category's own attachments that have `visible_to_guests`, `visible_on_new` and an active field. Nothing on a type or an item is offered. (src: backend/internal/domain/customfield/service.go#Service.GuestFields) (test: backend/internal/domain/customfield/service_rules_test.go#TestGuestFields_OnlyWhatTheOperatorOffered) (spec: DESIGN.md, section "Guests")
55. `POST /guest/tickets` refuses any key that is not an offered field, with `400`. The message does not say whether the field exists. Every value is checked, and every required offered field needs one. Nothing is partly saved. (src: backend/internal/domain/customfield/service.go#Service.CheckGuestValues) (test: backend/internal/domain/customfield/service_rules_test.go#TestCheckGuestValues) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestCreate_RefusesWhatWasNotOffered)
56. A guest's ticket view carries no custom fields. (src: backend/internal/domain/customfield/viewer_rules.go#Service.ValuesFor) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestTicketView_ShowsNoCustomFields)
57. `GET /guest/fields` answers `404` while guest submission is off, `429` past its own budget, and `400` for a category not open to guests. (src: backend/internal/server/handler_guest.go#Server.handleGuestFields) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_Gates) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_IsThrottled)
58. A guest's values, after the ticket is created, are held to the offered set again, so a field withdrawn between the check and the write is dropped, not stored. (src: backend/internal/domain/customfield/service.go#Service.SetGuestCreationValues) (test: backend/internal/domain/customfield/service_rules_test.go#TestSetGuestCreationValues_WritesOnlyWhatIsOffered)

Interfaces and MCP

59. MCP `create_ticket` takes `custom_fields` with the same rules and warnings as REST. MCP `list_ticket_fields` returns the form rows for the caller. MCP `create_follow_up` copies values as the REST follow-up does. No MCP tool writes a value after creation. (src: backend/internal/mcp/server.go#customFieldArgs) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestMCPCreateTicket_ValueLimits) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestMCPGetTicket_CustomFieldValuesAreTheViewers)

## Edge cases

1. Retiring the only option in use is refused, because a select field needs at least one option in use: the answer is `400` "select fields require at least one option". (src: backend/internal/domain/customfield/service.go#checkChange)
   > [!question] No test pins this.
2. A number value that is only spaces is a clear, both at creation and on a `PUT`. On a `PUT` the stored row is deleted. At creation nothing is written and no warning is given. Text and textarea values are not trimmed: spaces-only text is stored as sent on a `PUT`. (src: backend/internal/domain/customfield/service.go#checkValue) (src: backend/internal/domain/customfield/service.go#Service.setCreationValues)
   > [!question] No test pins this.
3. A value of exactly 255 characters in a text field is accepted, and 256 is refused. (test: backend/internal/domain/customfield/service_limits_test.go#TestSetValues_RefusesAValueOverTheLimit)
4. A value of 10,000 four-byte characters (40 KB) in a textarea is accepted, because length counts characters. (src: backend/internal/domain/customfield/service.go#tooLong) (test: backend/internal/domain/customfield/service_limits_test.go#TestValueLimits_ByFieldType)
5. A field that is attached to a category and then its type is refused with `409` naming the category. (test: backend/internal/server/handler_custom_fields_rules_test.go#TestAttachOverlapping_IsRefused)
6. A field on two sibling types of one category is accepted. (test: backend/internal/server/handler_custom_fields_rules_test.go#TestAttachOverlapping_IsRefused)
7. A write to a deactivated field is refused, and the value the ticket already holds is still shown, read-only, on a view. (src: backend/internal/domain/customfield/viewer_rules.go#Service.ValuesFor) (test: backend/internal/server/handler_custom_fields_inactive_test.go#TestPutCustomFields_InactiveFieldRefusesAValue)
8. An edit that leaves an over-limit value out is accepted, and the stored value is left as it was. (test: backend/internal/server/handler_custom_fields_limits_test.go#TestPutCustomFields_AValueAlreadyOverTheLimitStaysAndIsNotRecheckedUnchanged)
9. A staff member's create with a value for a field the ticket does not have is dropped with `not_on_ticket`. (src: backend/internal/domain/customfield/service.go#Service.setCreationValues) (test: backend/internal/domain/customfield/service_test.go#TestSetCreationValues_WarningsNameEachDroppedField)
10. A requester's value for a deactivated field that their form once showed is refused as `inactive`, not reported as `not_offered`. (src: backend/internal/domain/customfield/viewer_rules.go#Service.creationFields)
   > [!question] No test pins this.

## Flows

Writing a value after creation (`PUT /tickets/{id}/custom-fields`):

```mermaid
sequenceDiagram
    participant C as Caller
    participant H as Handler
    participant V as customfield.Service.SetValues
    participant S as Store (SetValuesAudited)
    C->>H: PUT custom-fields {field_def_id: value}
    H->>V: SetValues(viewer, facts, raw)
    V->>V: RequireWrite (capability)
    alt requester
        V-->>H: 403 only staff can edit custom fields
    end
    V->>V: keys are ids, none repeated
    V->>V: field on ticket at viewer's levels
    V->>V: CanEditValue (active)
    V->>S: lock ticket, lock defs, decideWrite
    S-->>V: write set, audit entries (changed fields only)
    V-->>H: nil, or a 400 naming the first refused field
```

Caption: the order a value write is judged in and what it writes. (src: backend/internal/domain/customfield/viewer_rules.go#Service.SetValues)

Option lifecycle for a select field:

```mermaid
stateDiagram-v2
    [*] --> InUse: added to options
    InUse --> Retired: retired (in retired_options, not offered)
    Retired --> InUse: brought back
    InUse --> Gone: removed from both lists (refused while a ticket holds it)
    Retired --> Gone: removed from both lists (refused while a ticket holds it)
    Gone --> [*]
```

Caption: the states an option moves through. The Gone edge is refused by the server while any ticket holds the value. (src: backend/internal/domain/customfield/service.go#checkChange)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/admin/custom-fields` | listFieldDefs | Administrator, MFA, key or session (route group `ResourceCategories`) |
| POST | `/api/v1/admin/custom-fields` | createFieldDef | Administrator, MFA, key or session |
| PATCH | `/api/v1/admin/custom-fields/{id}` | updateFieldDef | Administrator, MFA, key or session |
| PUT | `/api/v1/admin/custom-fields/order` | reorderFieldDefs | Administrator, session only (`DenyMachineCredentials`) |
| GET | `/api/v1/admin/custom-fields/{id}/assignments` | listFieldDefPlacements | Administrator, session only |
| GET | `/api/v1/admin/custom-fields/{id}/usage` | getFieldDefUsage | Administrator, session only |
| GET, POST | `/api/v1/admin/categories/{id}/fields` (and `/types/{typeId}/fields`, `/types/{typeId}/items/{itemId}/fields`) | listCategoryFieldAssignments, createCategoryFieldAssignment (and the type and item variants) | Administrator |
| PATCH, DELETE | `/api/v1/admin/categories/{id}/fields/{assignmentId}` (and the type and item variants) | updateCategoryFieldAssignment, deleteCategoryFieldAssignment | Administrator |
| GET | `/api/v1/tickets/fields` | resolveFieldsForCTI | Any signed-in caller; rows by viewer (Rules 23-24) |
| GET | `/api/v1/tickets/{id}/custom-fields` | listTicketCustomFields | Ticket reader; the values the viewer may see |
| PUT | `/api/v1/tickets/{id}/custom-fields` | putTicketCustomFields | Staff and administrators (`fields.values.write`); a requester gets 403 |
| GET | `/api/v1/guest/fields` | guestListFields | Anonymous, while guest submission is on |
| POST | `/api/v1/guest/tickets` | guestCreateTicket | Anonymous; `custom_fields` judged strictly (Rule 55) |
| POST | `/api/v1/tickets` | createTicket | Any signed-in caller; `custom_fields` (Rules 26-36) |

The capability row and cell for each route are in [[capability-table]]. The machine-credential column is from the route group: session-only routes refuse API keys and OAuth clients.

`GET /tickets/fields` and `GET /tickets/{id}/custom-fields` shape their answer by viewer. A requester gets `field_def_id`, `field_name`, `field_type` and `value`, and nothing else (Rule 39 and the value-view rule in `ValueView`).

### MCP tools

| Tool | REST twin | Who may call |
|---|---|---|
| `create_ticket` (argument `custom_fields`) | `POST /api/v1/tickets` | Same as the REST route |
| `list_ticket_fields` | `GET /api/v1/tickets/fields` | Same viewer rules |
| `create_follow_up` (copies values) | `POST /api/v1/tickets/{id}/follow-up` | Same as the REST route |

No MCP tool writes a value after creation. (src: backend/internal/mcp/server.go#customFieldArgs)

### UI

- `frontend/src/pages/admin/CustomFieldsPage.tsx`: the Custom Fields page. Lists definitions, shows inactive ones on request, edits options, orders by drag or keyboard, and shows each field's placements.
- `frontend/src/components/ticket/CustomFieldsPanel.tsx`: the field panel on the ticket page. Staff see every active field and every inactive field that holds a value. A requester sees held values read-only.
- Form fields on the new-ticket and guest forms come from the form-rows endpoints above, with `maxlength` set from `effective_max_length` (Rule 12).

![Custom fields page with the Condition on arrival select field open: its options, its retired value and where it appears](../../assets/screenshots/41-admin-custom-fields.png)

*Screen: custom fields, signed in as Alex Rivera (admin), extras seed. Shot 41-admin-custom-fields.png, captured at 886631b18f9b.*

## Configuration

No settings key or environment variable is read by this part. The guest form's choice of type and item is governed by the guest settings described in [[guest-access]]. See [[settings-keys]] and [[env-vars]].

## Events and audit

No webhook event is raised by a custom-field change. The ticket-side events are in [[events-and-outbox]].

Audit actions are listed in Rule 52 and Rule 50. The audit view shows field names and option texts, because an administrator wrote them. It never shows a ticket value; it shows `value_set` only (Rule 50).

## Security notes

- A requester can read only the fields their form shows and the values that hold something, and cannot write after creation (Rules 23-24, 39). A test pins the requester's key list (test: backend/internal/domain/customfield/viewer_keys_test.go#TestRequesterKeys_EveryFieldValueKeyIsClassified).
- A guest is offered a field only by an explicit switch on a category attachment. Reusing `visible_on_new` would have published names and options to anyone (Rule 54). Spec: DESIGN.md, section "Guests".
- The store and the database hold only the type's cap. A write that bypasses the API can store a value the API would refuse (Rule 44). The API and forms enforce the field's own limit.
- Values are free text. This part does not render them; the frontend's escaping is not covered here.

## Tests that pin it

- `backend/internal/domain/customfield/service_test.go#TestPatchFieldDef_OptionRules`: option retire and delete rules.
- `backend/internal/domain/customfield/service_limits_test.go#TestValueLimits_ByFieldType`: 255 and 10,000 characters by type.
- `backend/internal/domain/customfield/service_maxlength_test.go#TestLoweredLimit_LeavesStoredValuesAndDoesNotRecheckAnUnchangedOne`: a lowered limit keeps stored values.
- `backend/internal/domain/customfield/service_rules_test.go#TestGuestFields_OnlyWhatTheOperatorOffered`: guest offers.
- `backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_OrderOfRefusals`: the refusal order in `SetValues`.
- `backend/internal/domain/customfield/number_test.go#TestIsNumber`: number parsing.
- `backend/internal/server/handler_custom_fields_rules_test.go#TestAttachOverlapping_IsRefused`: the path overlap refusal.
- `backend/internal/server/handler_custom_fields_limits_test.go#TestGuestCreate_AFailedValueWriteSaysTheTicketWasReceivedAndToCheckEmail`: the guest's failed write answer.

## Rebuild checklist

- [ ] C1 tables listed and linked: `custom_field_defs`, `custom_field_assignments`, `ticket_custom_field_values` ([[data-custom-fields]]); cascades from [[data-catalogue-and-groups]].
- [ ] C2 routes listed with operationId and who may call (table above).
- [ ] C3 MCP twins listed (table above).
- [ ] C4 settings and environment variables: none read here; guest settings in [[guest-access]].
- [ ] C5 rules and edge cases numbered and cited (Rules 1-59, Edge cases 1-10).
- [ ] C6 events and audit actions listed (Rules 49-53).
- [ ] C7 UI pages named (`CustomFieldsPage.tsx`, `CustomFieldsPanel.tsx`).
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: [[adr-0013-viewer-layer]] and [[adr-0015-capability-table]] for who may read and write values.
- [ ] C10 open questions flagged below.
- [ ] C11 every fact a rebuilder needs is stated above.
- [ ] Feature-specific: validation rules per field type (Rules 1-12, 42-46); where a field appears (Rules 13-22); required fields (Rules 26-31); guest offers (Rules 54-58).

## Open questions

> [!question] DESIGN.md says a value over a lowered limit "stays and shows"; the code keeps it and shows it, and a different value is refused. This matches. Recorded here only because the rule is easy to misread.

> [!question] Rule 51: values written at creation write no audit entry. The code comment says so. No test pins it.

> [!question] Edge case 1 (a select whose only option is retired and deleted) is inferred from the `checkChange` rule that a select needs one option. No test pins it.

> [!question] The spec sets the limits by owner decision (2026-11-11). The code matches. The spec also describes the page's rename-as-retire flow; that flow is in the frontend and this note does not verify it.

---
title: Package customfield
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/customfield/**
  - backend/internal/database/customfieldstore/**
design_sections:
  - Custom Fields
  - Custom Fields > Audit
migrations: ["000083", "000084", "000085"]
openapi_tags: ["Admin: Catalogue", "Tickets"]
aliases: [customfield package, custom fields package]
---
# Package customfield

`backend/internal/domain/customfield`

## Responsibility

The package owns custom fields: the field definitions an administrator makes, where each field is attached in the category tree, and the values a ticket holds for each field. It checks every value a door offers before it is stored, decides which fields a viewer sees and may fill in (including the staff-only and locked-once-resolved rules of #603), says which fields a ticket still needs before a person may resolve it, and records the audit entries for definition and value changes. It does not decide who the viewer is (that is the `viewer` and `capability` packages), and it does not render a form.

See also [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Imports

- Allowed: the standard library, `github.com/google/uuid`, and three domain packages: `audit` (entries), `capability` (the answer for the values write, via `RequireWrite`) and `viewer` (the viewer type and the level rules). The allowed domain-to-domain edges are listed in [[layering-and-dependencies]].
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. The store is the `Store` and `Held` interfaces here, implemented by `backend/internal/database/customfieldstore`.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `FieldType` | type | `text`, `textarea`, `number` or `select` (src: backend/internal/domain/customfield/customfield.go#FieldType) |
| `MaxTextChars`, `MaxLongTextChars` | const | 255 and 10,000 characters (src: backend/internal/domain/customfield/customfield.go#MaxTextChars) |
| `MaxChars` | func | The type's limit: 10,000 for `textarea`, 255 for the other types (src: backend/internal/domain/customfield/customfield.go#MaxChars) |
| `ScopeType` | type | `category`, `type` or `item`: the CTI level an assignment attaches to (src: backend/internal/domain/customfield/customfield.go#ScopeType) |
| `FieldDef` | type | A definition: name, type, options, retired options, number, active flag, an optional lower limit, and two flags (#603): `StaffOnly` (no requester, copy or guest sees the field, its name, its id or any value) and `LockedOnceResolved` (staff change a value until the ticket is first resolved, administrators only after). Both default to false and are sent only when true (src: backend/internal/domain/customfield/customfield.go#FieldDef) |
| `FieldDef.EffectiveMaxLength` | method | The administrator's limit when set, else the type's (src: backend/internal/domain/customfield/customfield.go#FieldDef.EffectiveMaxLength) |
| `Assignment` | type | One attachment of a field to a node, with its visible-on-new and required flags, the guest flag and `RequiredToResolve` (#603: a ticket filed under this place cannot be resolved while the field holds no value) (src: backend/internal/domain/customfield/customfield.go#Assignment) |
| `NewFieldDef`, `Service.CreateFieldDefWith` | type, method | The input of a new definition with every setting (`StaffOnly`, `LockedOnceResolved` included); `CreateFieldDef` and `CreateFieldDefLimited` call it (src: backend/internal/domain/customfield/service.go#NewFieldDef) (src: backend/internal/domain/customfield/service.go#Service.CreateFieldDefWith) |
| `Readable` | func | Whether a viewer may know a field exists: staff and administrators always, anyone else only when the field is not staff only (src: backend/internal/domain/customfield/viewer_rules.go#Readable) |
| `Service.MissingToResolve`, `Service.CheckToResolve` | method | The names of the active fields a ticket's most specific places require to resolve that hold no value (empty or spaces), in form order; `CheckToResolve` refuses them as a 400 naming each field (src: backend/internal/domain/customfield/service.go#Service.MissingToResolve) (src: backend/internal/domain/customfield/service.go#Service.CheckToResolve) |
| `Reason` | type | Why a value was not written. Ten constants: `invalid_field_id`, `duplicate_field_id`, `not_on_ticket`, `not_offered`, `inactive`, `retired_option`, `not_an_option`, `not_a_number`, `too_long` and `not_saved` (src: backend/internal/domain/customfield/customfield.go#Reason) |
| `Warning` | type | A value dropped when a ticket was created (src: backend/internal/domain/customfield/customfield.go#Warning) |
| `ErrNotFound`, `ErrValidation`, `ErrConflict`, `ErrInvalidReference`, `ErrForbidden` | var | The five error kinds a door maps (src: backend/internal/domain/customfield/customfield.go#ErrValidation) |
| `Invalid`, `Conflict`, `InvalidReference`, `Forbidden` | func | Constructors of the error kinds a door maps to 400, 409 and 403 (src: backend/internal/domain/customfield/customfield.go#Invalid) |
| `Store`, `Held` | interface | Persistence for definitions, assignments, values and the audit writes. Every method that changes a definition or an attachment writes its audit entries in the same transaction. `UpsertValue` and `DeleteValue` are deprecated, kept in the interface because implementations and tests outside the package use them, and nothing in production calls them (src: backend/internal/domain/customfield/store.go#Store) (src: backend/internal/domain/customfield/store.go#Held) |
| `Service`, `NewService` | type, func | Holds one `Store` (src: backend/internal/domain/customfield/service.go#Service) (src: backend/internal/domain/customfield/service.go#NewService) |
| `Service.CreateFieldDef`, `Service.CreateFieldDefLimited` | method | Create a definition, the second with an optional lower limit (src: backend/internal/domain/customfield/service.go#Service.CreateFieldDef) (src: backend/internal/domain/customfield/service.go#Service.CreateFieldDefLimited) |
| `AssignmentInfo`, `PlaceNode`, `Placement`, `TicketFieldValue`, `Usage`, `ValueCount` | type | The read shapes: the field name and scope path an assignment's audit entry records (`AssignmentInfo`), a node and a placement in the tree, one stored value, and the usage counts (src: backend/internal/domain/customfield/customfield.go#TicketFieldValue) (src: backend/internal/domain/customfield/customfield.go#PlaceNode) (src: backend/internal/domain/customfield/audit.go#AssignmentInfo) |
| `Service.PatchFieldDef` | method | Applies a patch under a lock on the row, and refuses an option a ticket holds and a type change once a value exists (src: backend/internal/domain/customfield/service.go#Service.PatchFieldDef) |
| `Service.ReorderFieldDefs` | method | Sets the field numbers from the full list of ids (src: backend/internal/domain/customfield/service.go#Service.ReorderFieldDefs) |
| `Service.Usage` | method | How many tickets hold a value, and per option for a select field (src: backend/internal/domain/customfield/service.go#Service.Usage) |
| `Service.WriteValues` | method | Stores values for several fields of one ticket, all or none, each checked under a lock on its definition. It reads what the ticket holds first, so a value already stored that is over a lowered limit is left alone (src: backend/internal/domain/customfield/service.go#Service.WriteValues) |
| `Service.CopyValues` | method | Carries a ticket's values to a follow-up. Staff carry every field that resolves on the new classification; a requester carries only the fields the form shows. A refused value is a warning and does not stop the rest (src: backend/internal/domain/customfield/service.go#Service.CopyValues) |
| `Service.GuestFields` | method | The category's own attachments that an administrator offered to guests, shown on the new-ticket form, with an active field (src: backend/internal/domain/customfield/service.go#Service.GuestFields) |
| `FieldDefPatch`, `Service.ListFieldDefs`, `Service.GetFieldDef`, `Service.ListPlacements`, `Service.CreateAssignment`, `Service.UpdateAssignment`, `Service.DeleteAssignment`, `Service.ListAssignments`, `Service.GetAssignment`, `Service.ListValuesForTicket` | type, method | The patch shape and the plain reads and writes the admin routes use (src: backend/internal/domain/customfield/service.go#FieldDefPatch) |
| `Facts`, `FormField`, `ValueView` | type | One ticket's classification and whether it has ever been resolved (`Facts.Resolved`, read only by `CanEditValue`; the caller sets it from `ticket.Ticket.EverResolved`), one row of a form (`FormField.RequiredToResolve` is nil for anyone but staff) and one value as a viewer sees it (`StaffOnly` and `LockedOnceResolved` are sent to staff only, and only when true) (src: backend/internal/domain/customfield/viewer_rules.go#Facts) (src: backend/internal/domain/customfield/viewer_rules.go#FormField) (src: backend/internal/domain/customfield/viewer_rules.go#ValueView) |
| `ActionValueChanged` | const | `custom_field_changed`, the ticket's audit entry for a value changed after creation (src: backend/internal/domain/customfield/audit.go#ActionValueChanged) |
| `IsNumber` | func | Whether a string is a number the number field accepts (src: backend/internal/domain/customfield/number.go#IsNumber) |
| `Service.Attach` | method | Attaches a field to a node (src: backend/internal/domain/customfield/service.go#Service.Attach) |
| `Service.ResolveFieldsForCTI` | method | The fields for a category, type and item, one per field, at its most specific attachment (src: backend/internal/domain/customfield/service.go#Service.ResolveFieldsForCTI) |
| `checkValue` | func | The value check, in the order the rules below state (src: backend/internal/domain/customfield/service.go#checkValue) |
| `Service.SetValues` | method | The write a door calls: all or nothing, with one audit entry for each changed field (src: backend/internal/domain/customfield/viewer_rules.go#Service.SetValues) |
| `Service.SetCreationValues`, `Service.SetGuestCreationValues` | method | Store the values of a new ticket, and return a warning for each dropped value (src: backend/internal/domain/customfield/service.go#Service.SetCreationValues) |
| `Service.CheckRequired`, `Service.CheckCreation`, `Service.CheckGuestValues` | method | Refuse a creation whose required fields are missing or whose values are invalid (src: backend/internal/domain/customfield/service.go#Service.CheckRequired) |
| `Service.FormFieldsFor`, `Service.ValuesFor` | method | The form rows and the values one viewer may see (src: backend/internal/domain/customfield/viewer_rules.go#Service.FormFieldsFor) |
| `CanEditValue` | func | `nil` only for staff and administrators on an active field; a field locked once resolved is refused to staff (`ErrForbidden`, naming the field) once `Facts.Resolved` is true, and stays open to an administrator (src: backend/internal/domain/customfield/viewer_rules.go#CanEditValue) |
| `RequireWrite` | func | The capability table's answer for `fields.values.write`, returned unchanged (src: backend/internal/domain/customfield/viewer_rules.go#RequireWrite) |
| `CutLevels` | func | The type and item a viewer may resolve fields for (src: backend/internal/domain/customfield/viewer_rules.go#CutLevels) |

## Rules

1. A value is at most `MaxChars` of its type, in characters and not bytes. `checkValue` checks the length before the type's own rule, so a refusal never echoes a long value. (src: backend/internal/domain/customfield/service.go#checkValue) (src: backend/internal/domain/customfield/service.go#tooLong) (test: backend/internal/domain/customfield/service_limits_test.go#TestValueLimits_ByFieldType) (test: backend/internal/domain/customfield/service_limits_test.go#TestSetValues_RefusesAValueOverTheLimit)
2. A number field and a select field are held to 255 characters, whatever the type's own limit. (test: backend/internal/domain/customfield/service_limits_test.go#TestSetValues_NumberAndSelectAreHeldTo255) (test: backend/internal/domain/customfield/service_limits_test.go#TestFieldDef_RefusesAnOptionOver255Characters)
3. `checkValue` refuses a value for a deactivated field, a clear included, and an empty value is otherwise exempt. The checks run in this order: active, storable text, trim (a number only), length, then the type's own rule. (src: backend/internal/domain/customfield/service.go#checkValue) (test: backend/internal/domain/customfield/service_test.go#TestSetValues)
4. A select value must be one of the options in use. A retired option is refused, though a ticket that holds it keeps showing it. (src: backend/internal/domain/customfield/service.go#checkValue) (test: backend/internal/domain/customfield/service_test.go#TestWriteValues_RefusesARetiredOption)
5. A number is stored trimmed, so a number that is only spaces is a clear. A text or long-text value is stored as given, spaces included. (src: backend/internal/domain/customfield/service.go#checkValue) (test: backend/internal/domain/customfield/service_test.go#TestSetValues_NumberFields)
6. An option may not be blank, and may not appear twice across the options and the retired options. The comparison is exact and case-sensitive. (src: backend/internal/domain/customfield/service.go#checkOptionLists) (test: backend/internal/domain/customfield/service_rules_test.go#TestFieldDef_RefusesBlankAndDuplicateOptions)
7. A new option may not be longer than 255 characters. An option the field already has is exempt, so it can be shortened. (src: backend/internal/domain/customfield/service.go#checkOptionLength) (test: backend/internal/domain/customfield/service_legacy_options_test.go#TestLegacyLongOption_CanBeShortenedAndDoesNotBlockOtherEdits)
8. A field's own limit must be at least 1 and below the type's limit. Only a text or textarea field may have one. `EffectiveMaxLength` returns the field's own limit when it has one. (src: backend/internal/domain/customfield/service.go#checkMaxLength) (src: backend/internal/domain/customfield/customfield.go#FieldDef.EffectiveMaxLength) (test: backend/internal/domain/customfield/service_maxlength_test.go#TestEffectiveMaxLength) (test: backend/internal/domain/customfield/service_maxlength_test.go#TestCreateFieldDefLimited_Validation)
9. `PatchFieldDef` refuses to remove an option that a ticket holds, and refuses a change of type once a ticket holds a value. Both are conflicts. (src: backend/internal/domain/customfield/service.go#Service.PatchFieldDef) (test: backend/internal/domain/customfield/service_test.go#TestPatchFieldDef_OptionRules) (test: backend/internal/domain/customfield/service_test.go#TestPatchFieldDef_TypeChangeAfterTheValueIsCleared)
10. `ReorderFieldDefs` refuses an id that repeats (invalid), and a list that does not match the stored fields (a conflict). It writes nothing in either case. (src: backend/internal/domain/customfield/service.go#Service.ReorderFieldDefs) (test: backend/internal/domain/customfield/service_test.go#TestReorderFieldDefs)
11. A field attached at more than one level is returned once, as its most specific attachment. The order is category, then type, then item. (src: backend/internal/domain/customfield/service.go#mostSpecific) (test: backend/internal/domain/customfield/service_test.go#TestResolveFields_MostSpecificAttachmentWins) (test: backend/internal/domain/customfield/service_test.go#TestResolveFieldsForCTI_OrdersByScopeLevel)
12. Only a category attachment may be offered to a guest. A guest flag on a type or item attachment is refused as invalid. (src: backend/internal/domain/customfield/service.go#checkGuestScope) (test: backend/internal/domain/customfield/service_rules_test.go#TestAttach_GuestFlagIsForCategoryAttachmentsOnly)
13. Only staff and administrators may edit a value after creation, and only for an active field. Any other caller gets `ErrForbidden` with the words "only staff can edit custom fields". A field flagged locked once resolved is editable by staff until the ticket has been resolved once and by an administrator alone from then on; staff get `ErrForbidden` with `field "X" is locked: its ticket has been resolved, and only an administrator can change it now`. (src: backend/internal/domain/customfield/viewer_rules.go#CanEditValue) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestCanEditValue) (test: backend/internal/domain/customfield/service_locked_test.go#TestCanEditValue_LockedOnceResolved) (test: backend/internal/domain/customfield/service_locked_test.go#TestSetValues_LockedOnceResolved)
14. `RequireWrite` returns the capability table's refusal unchanged. (src: backend/internal/domain/customfield/viewer_rules.go#RequireWrite) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestRequireWrite_IsTheCapabilityRefusalUntouched)
15. `SetValues` is all or nothing. A value equal to the stored one is not a change and writes no entry. An empty request writes no entry. (src: backend/internal/domain/customfield/viewer_rules.go#Service.SetValues) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_NoChangeNoEntry) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_AuditsEachChangedField)
16. `SetValues` refuses a requester before it parses the body. (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_RefusesRequesterBeforeParsing)
17. A value written at creation drops, and reports as a warning, any field the viewer may not see or the ticket does not have. Warning reasons are `not_offered` and `not_on_ticket`, `invalid_field_id` for a key that is not a UUID, `duplicate_field_id` (neither entry is written) when two keys spell one field id, the value reasons of `checkValue`, and `not_saved` for a failed write. A failed read of the ticket's fields returns `not_saved` for every entry and an error. Warnings are sorted by field id. (src: backend/internal/domain/customfield/service.go#Service.SetCreationValues) (test: backend/internal/domain/customfield/service_test.go#TestSetCreationValues_WarningsNameEachDroppedField)
18. A guest's creation writes only the fields offered to guests. A value for any other field is dropped with the warning `not_on_ticket`. (src: backend/internal/domain/customfield/service.go#Service.SetGuestCreationValues) (test: backend/internal/domain/customfield/service_rules_test.go#TestSetGuestCreationValues_WritesOnlyWhatIsOffered)
19. An option in use is listed by `Usage`, then the retired options, then any stored value that is in neither list. The counts are advisory. (src: backend/internal/domain/customfield/service.go#Service.Usage) (test: backend/internal/domain/customfield/service_test.go#TestUsage)
20. A value with a NUL byte or invalid UTF-8 is not storable and is refused with the reason `not_saved`; the refusal says the value has a character the help desk cannot store and does not echo it. A NUL in a field's name or in any option, in use or retired, is `ErrValidation` on create and on change. (src: backend/internal/domain/customfield/service.go#storableText) (src: backend/internal/domain/customfield/service.go#checkOptionText) (test: backend/internal/domain/customfield/checkvalue_text_test.go#TestCheckValue_NotStorableTextIsNotSaved) (test: backend/internal/domain/customfield/nul_text_test.go#TestFieldDef_NULInNameOrOptionIsErrValidation)
21. A creation that names a value with a NUL byte is refused before anything is filed (`CheckCreation`), under every spelling of the field id, as the guest form is. A value with invalid UTF-8 is dropped with the warning `not_saved` instead. (src: backend/internal/domain/customfield/service.go#checkCreationNUL) (test: backend/internal/domain/customfield/checkcreation_nul_test.go#TestCheckCreationNUL_AnySpellingOfTheIdRefuses)
22. A field is attached at one level of a category, its types and their items: attaching it where it already is gives a conflict ("this field is already assigned here"), and attaching it below or above an existing attachment on the same branch is refused with the path of the existing one. The store checks this under a lock on the definition. (src: backend/internal/database/customfieldstore/customfieldstore.go#refuseOverlap)
23. A definition change and a value write run in one transaction with their audit entries, and the store runs the transaction again (up to three attempts) when Postgres aborts it to break a lock cycle, so the decision functions keep no state between calls. (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.inTx) (src: backend/internal/domain/customfield/store.go#Store)
24. `CheckGuestValues` refuses a key that is not a UUID or not a field offered to guests with "custom_fields names a field that is not offered to guests", a field listed twice, and a retired option as an unknown option. (src: backend/internal/domain/customfield/service.go#Service.CheckGuestValues) (test: backend/internal/domain/customfield/service_limits_test.go#TestCheckGuestValues_RetiredOptionReadsLikeAnUnknownOne)
25. `CheckRequired` refuses a missing required field (visible on the new-ticket form, required, active) by name, one field in the singular and several in a list; a value that is only spaces counts as missing. (src: backend/internal/domain/customfield/service.go#checkRequired) (test: backend/internal/domain/customfield/service_limits_test.go#TestCheckRequired_RefusesAValueOverTheLimitOnAnyField)
26. A staff-only field does not exist for a requester, a copy or a guest. `Readable` is asked first, before every other rule: `FormFieldsFor` and `shownOnForm` leave the field out, `ValuesFor` drops a held value whether the field is attached, detached or deactivated, `creationFields` hides it so a value a requester sends for it is dropped as `not_on_ticket` (the answer for an id that names no field, so the reason does not say the id is one) and a staff-only required field does not bind a requester, and `CopyValues` carries it to a follow-up for staff but not for a requester. (src: backend/internal/domain/customfield/viewer_rules.go#Readable) (src: backend/internal/domain/customfield/viewer_rules.go#Service.creationFields) (src: backend/internal/domain/customfield/viewer_rules.go#Service.ValuesFor) (src: backend/internal/domain/customfield/service.go#Service.CopyValues) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestReadable) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestValuesFor_StaffOnlyHiddenFromRequesterAndCC) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestCheckCreation_StaffOnlyRequiredDoesNotBindRequester) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestCopyValues_StaffOnly)
27. A staff-only field is never offered to guests: `GuestFields` leaves it out whatever its attachments say, attaching or updating a place with the guest switch on is refused as invalid for a staff-only field, and making a field staff only is refused while any place offers it to guests, with the message naming the place. (src: backend/internal/domain/customfield/service.go#Service.checkGuestOffer) (src: backend/internal/domain/customfield/service.go#Service.checkNotOfferedToGuests) (src: backend/internal/domain/customfield/service.go#Service.GuestFields) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestGuestOffer_RefusedOnStaffOnlyField) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestStaffOnly_RefusedWhileOfferedToGuests)
28. A place flagged `RequiredToResolve` holds back resolving: `MissingToResolve` resolves the ticket's fields at its category, type and item, keeps the active fields whose most specific place says required to resolve, and names those with no stored value (empty or spaces) in the order the form lists them. A field the classification no longer attaches is not required, and a staff-only or locked one counts. `CheckToResolve` answers `custom field "X" is required to resolve this ticket` for one and `custom fields are required to resolve this ticket: "A", "B"` for several. The package does not say which status moves are held to it: the ticket service's resolve gate does. (src: backend/internal/domain/customfield/service.go#Service.MissingToResolve) (src: backend/internal/domain/customfield/service.go#Service.CheckToResolve) (test: backend/internal/domain/customfield/service_resolve_test.go#TestMissingToResolve) (test: backend/internal/domain/customfield/service_resolve_test.go#TestCheckToResolve_Words)
29. A sort order outside the 32-bit signed range is refused as invalid on create, on change and on an attachment (`sort_order must be between -2147483648 and 2147483647`), instead of wrapping in the int32 column. (src: backend/internal/domain/customfield/service.go#checkSortOrder) (test: backend/internal/domain/customfield/sort_order_test.go#TestService_SortOrderOutOfRangeIsErrValidation) (test: backend/internal/domain/customfield/sort_order_test.go#TestService_SortOrderAtTheInt32BoundsIsAccepted)
30. The audit entries for the new settings are: `custom_field_visibility_changed` (`field_name` and `staff_only` on each side), `custom_field_lock_changed` (`field_name` and `locked_once_resolved` on each side), a created entry that says `staff_only` or `locked_once_resolved` when true, and `required_to_resolve` on `custom_field_attached` (only when true) and on `custom_field_attachment_changed` (on each side when it changed). A new field is not staff only and not locked, and `PatchFieldDef` leaves a flag alone when the patch does not name it. (src: backend/internal/domain/customfield/audit.go#entriesForChange) (src: backend/internal/domain/customfield/audit.go#entriesForAttachmentChange) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestAudit_StaffOnlyBothSides) (test: backend/internal/domain/customfield/service_locked_test.go#TestAudit_LockedBothSides) (test: backend/internal/domain/customfield/service_resolve_test.go#TestAudit_RequiredToResolveBothSides) (test: backend/internal/domain/customfield/service_locked_test.go#TestPatchFieldDef_LockedAbsentLeavesItAlone)

## Edge cases

1. A value over the limit that is already stored is left alone, and is refused only when someone writes it again. (test: backend/internal/domain/customfield/service_maxlength_test.go#TestLoweredLimit_LeavesStoredValuesAndDoesNotRecheckAnUnchangedOne)
2. A required field is refused at creation when a value is over its limit, required or not. (test: backend/internal/domain/customfield/service_limits_test.go#TestCheckRequired_RefusesAValueOverTheLimitOnAnyField)
3. A retired option read by a guest gets the same answer as an option that never existed. (test: backend/internal/domain/customfield/service_limits_test.go#TestCheckGuestValues_RetiredOptionReadsLikeAnUnknownOne)
4. A requester's form shows only the rows the form offers. A deactivated field the form once showed is refused as `inactive`. (test: backend/internal/domain/customfield/viewer_rules_test.go#TestCheckCreation_RequesterIsJudgedOverTheFormOnly)

## Who calls it

- `backend/internal/server/handler_custom_fields.go`, `handler_admin_cti.go`, `doors.go` and `handler_guest.go` import the package. The admin and ticket-value routes sit in the first two files.
- `backend/internal/server/server.go` builds it, and `respond.go` maps the error kinds (src: backend/internal/server/respond.go#handleError).
- `backend/internal/mcp/server.go` and `backend/internal/mcp/untrusted.go` import the package.
- `backend/internal/database/customfieldstore/customfieldstore.go` implements `Store` and `Held`; it carries `staff_only`, `locked_once_resolved` and `required_to_resolve` between the rows and the domain types (columns added by migrations 000083, 000084 and 000085, see [[data-custom-fields]]).
- `backend/internal/domain/ticket/service.go` takes the resolve gate (`Service.SetResolveGate`), wired in `server.New`, and calls `CheckToResolve` before a person's move into Resolved or Closed; the full list of moves is in [[custom-fields]]. (src: backend/internal/domain/ticket/service.go#Service.SetResolveGate)
- `backend/cmd/server/main.go` builds the service.

## Tests

- `backend/internal/domain/customfield/service_test.go`, `service_limits_test.go`, `service_rules_test.go`, `service_maxlength_test.go`, `service_copy_test.go`, `service_legacy_options_test.go`: definitions, options, limits, ordering, usage, attachments and creation.
- `backend/internal/domain/customfield/viewer_rules_test.go`: the requester and staff rules for forms, values and writes.
- `backend/internal/domain/customfield/service_staffonly_test.go`, `service_locked_test.go`, `service_resolve_test.go` and `sort_order_test.go`: the staff-only, locked-once-resolved and required-to-resolve rules of #603, and the sort-order range check.
- `backend/internal/domain/customfield/audit_test.go` and `audit_guests_test.go`: the audit entries.
- `backend/internal/domain/customfield/errors_test.go`: the error kinds.
- `backend/internal/domain/customfield/nul_text_test.go`, `checkvalue_text_test.go` and `checkcreation_nul_test.go`: a NUL or invalid UTF-8 is refused, or dropped with `not_saved`, before it reaches Postgres.
- `backend/internal/domain/customfield/viewer_keys_test.go`: `TestRequesterKeys_EveryFieldValueKeyIsClassified` and `TestRequesterKeys_EveryFormFieldKeyIsClassified`.
- `backend/internal/domain/customfield/number_test.go`: `TestIsNumber`.

## Chapters it serves

- [[custom-fields]]: the feature.
- [[data-custom-fields]]: the `custom_field_defs`, `custom_field_assignments` and `ticket_custom_field_values` tables.
- [[guest-access]]: the guest form and its field rules.
- [[cti-classification]]: the attachment levels.
- [[capability-table]] and [[viewer-layer]] for `RequireWrite` and the viewer.
- [[adr-0013-viewer-layer]] and [[adr-0015-capability-table]].

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

`CheckRequired` says the check and the create are "not one transaction" and that this is accepted: a field made required between them lets one ticket through without it. (src: backend/internal/domain/customfield/service.go#Service.CheckRequired)

`Service.UpdateFieldDef` and `Service.SetValue`, both deprecated, were removed in #738. The store interface keeps the deprecated `UpsertValue` and `DeleteValue`, which only tests call. (src: backend/internal/domain/customfield/store.go#Store) (doc: .claude/CLAUDE.md, section "No breaking changes")

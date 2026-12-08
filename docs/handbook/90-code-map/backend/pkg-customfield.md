---
title: Package customfield
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/customfield/**
  - backend/internal/database/customfieldstore/**
design_sections:
  - Custom Fields
  - Custom Fields > Audit
migrations: []
openapi_tags: ["Admin: Catalogue", "Tickets"]
aliases: [customfield package, custom fields package]
---
# Package customfield

`backend/internal/domain/customfield`

## Responsibility

The package owns custom fields: the field definitions an administrator makes, where each field is attached in the category tree, and the values a ticket holds for each field. It checks every value a door offers before it is stored, decides which fields a viewer sees and may fill in, and records the audit entries for definition and value changes. It does not decide who the viewer is (that is the `viewer` and `capability` packages), and it does not render a form.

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
| `FieldDef` | type | A definition: name, type, options, retired options, number, active flag and an optional lower limit (src: backend/internal/domain/customfield/customfield.go#FieldDef) |
| `FieldDef.EffectiveMaxLength` | method | The administrator's limit when set, else the type's (src: backend/internal/domain/customfield/customfield.go#FieldDef.EffectiveMaxLength) |
| `Assignment` | type | One attachment of a field to a node, with its visible-on-new and required flags and the guest flag (src: backend/internal/domain/customfield/customfield.go#Assignment) |
| `Reason` | type | Why a value was not written. Ten constants, such as `too_long`, `not_offered` and `retired_option` (src: backend/internal/domain/customfield/customfield.go#Reason) |
| `Warning` | type | A value dropped when a ticket was created (src: backend/internal/domain/customfield/customfield.go#Warning) |
| `Invalid`, `Conflict`, `InvalidReference`, `Forbidden` | func | Constructors of the error kinds a door maps to 400, 409 and 403 (src: backend/internal/domain/customfield/customfield.go#Invalid) |
| `Store`, `Held` | interface | Persistence for definitions, assignments, values and the audit writes (src: backend/internal/domain/customfield/store.go#Store) |
| `Service` | type | Holds one `Store` (src: backend/internal/domain/customfield/service.go#Service) |
| `Service.CreateFieldDefLimited` | method | Creates a definition with an optional lower limit (src: backend/internal/domain/customfield/service.go#Service.CreateFieldDefLimited) |
| `Service.PatchFieldDef` | method | Applies a patch under a lock on the row, and refuses an option a ticket holds and a type change once a value exists (src: backend/internal/domain/customfield/service.go#Service.PatchFieldDef) |
| `Service.ReorderFieldDefs` | method | Sets the field numbers from the full list of ids (src: backend/internal/domain/customfield/service.go#Service.ReorderFieldDefs) |
| `Service.Usage` | method | How many tickets hold a value, and per option for a select field (src: backend/internal/domain/customfield/service.go#Service.Usage) |
| `Service.Attach` | method | Attaches a field to a node (src: backend/internal/domain/customfield/service.go#Service.Attach) |
| `Service.ResolveFieldsForCTI` | method | The fields for a category, type and item, one per field, at its most specific attachment (src: backend/internal/domain/customfield/service.go#Service.ResolveFieldsForCTI) |
| `checkValue` | func | The value check, in the order the rules below state (src: backend/internal/domain/customfield/service.go#checkValue) |
| `Service.SetValues` | method | The write a door calls: all or nothing, with one audit entry for each changed field (src: backend/internal/domain/customfield/viewer_rules.go#Service.SetValues) |
| `Service.SetCreationValues`, `Service.SetGuestCreationValues` | method | Store the values of a new ticket, and return a warning for each dropped value (src: backend/internal/domain/customfield/service.go#Service.SetCreationValues) |
| `Service.CheckRequired`, `Service.CheckCreation`, `Service.CheckGuestValues` | method | Refuse a creation whose required fields are missing or whose values are invalid (src: backend/internal/domain/customfield/service.go#Service.CheckRequired) |
| `Service.FormFieldsFor`, `Service.ValuesFor` | method | The form rows and the values one viewer may see (src: backend/internal/domain/customfield/viewer_rules.go#Service.FormFieldsFor) |
| `CanEditValue` | func | `nil` only for staff and administrators on an active field (src: backend/internal/domain/customfield/viewer_rules.go#CanEditValue) |
| `RequireWrite` | func | The capability table's answer for `fields.values.write`, returned unchanged (src: backend/internal/domain/customfield/viewer_rules.go#RequireWrite) |
| `CutLevels` | func | The type and item a viewer may resolve fields for (src: backend/internal/domain/customfield/viewer_rules.go#CutLevels) |

## Rules

1. A value is at most `MaxChars` of its type, in characters and not bytes. `checkValue` checks the length before the type's own rule, so a refusal never echoes a long value. (src: backend/internal/domain/customfield/service.go#checkValue) (src: backend/internal/domain/customfield/service.go#tooLong) (test: backend/internal/domain/customfield/service_limits_test.go#TestValueLimits_ByFieldType) (test: backend/internal/domain/customfield/service_limits_test.go#TestSetValues_RefusesAValueOverTheLimit)
2. A number field and a select field are held to 255 characters, whatever the type's own limit. (test: backend/internal/domain/customfield/service_limits_test.go#TestSetValues_NumberAndSelectAreHeldTo255) (test: backend/internal/domain/customfield/service_limits_test.go#TestFieldDef_RefusesAnOptionOver255Characters)
3. `checkValue` refuses a value for a deactivated field, a clear included, and an empty value is otherwise exempt. (src: backend/internal/domain/customfield/service.go#checkValue) (test: backend/internal/domain/customfield/service_test.go#TestSetValues)
4. A select value must be one of the options in use. A retired option is refused, though a ticket that holds it keeps showing it. (src: backend/internal/domain/customfield/service.go#checkValue) (test: backend/internal/domain/customfield/service_test.go#TestSetValue_RefusesARetiredOption)
5. A number is stored trimmed. Text that is only spaces is a clear. (src: backend/internal/domain/customfield/service.go#checkValue) (test: backend/internal/domain/customfield/service_test.go#TestSetValues_NumberFields)
6. An option may not be blank, and may not appear twice across the options and the retired options. The comparison is exact and case-sensitive. (src: backend/internal/domain/customfield/service.go#checkOptionLists) (test: backend/internal/domain/customfield/service_rules_test.go#TestFieldDef_RefusesBlankAndDuplicateOptions)
7. A new option may not be longer than 255 characters. An option the field already has is exempt, so it can be shortened. (src: backend/internal/domain/customfield/service.go#checkOptionLength) (test: backend/internal/domain/customfield/service_legacy_options_test.go#TestLegacyLongOption_CanBeShortenedAndDoesNotBlockOtherEdits)
8. A field's own limit must be at least 1 and below the type's limit. Only a text or textarea field may have one. `EffectiveMaxLength` returns the field's own limit when it has one. (src: backend/internal/domain/customfield/service.go#checkMaxLength) (src: backend/internal/domain/customfield/customfield.go#FieldDef.EffectiveMaxLength) (test: backend/internal/domain/customfield/service_maxlength_test.go#TestEffectiveMaxLength) (test: backend/internal/domain/customfield/service_maxlength_test.go#TestCreateFieldDefLimited_Validation)
9. `PatchFieldDef` refuses to remove an option that a ticket holds, and refuses a change of type once a ticket holds a value. Both are conflicts. (src: backend/internal/domain/customfield/service.go#Service.PatchFieldDef) (test: backend/internal/domain/customfield/service_test.go#TestPatchFieldDef_OptionRules) (test: backend/internal/domain/customfield/service_test.go#TestPatchFieldDef_TypeChangeAfterTheValueIsCleared)
10. `ReorderFieldDefs` refuses an id that repeats (invalid), and a list that does not match the stored fields (a conflict). It writes nothing in either case. (src: backend/internal/domain/customfield/service.go#Service.ReorderFieldDefs) (test: backend/internal/domain/customfield/service_test.go#TestReorderFieldDefs)
11. A field attached at more than one level is returned once, as its most specific attachment. The order is category, then type, then item. (src: backend/internal/domain/customfield/service.go#mostSpecific) (test: backend/internal/domain/customfield/service_test.go#TestResolveFields_MostSpecificAttachmentWins) (test: backend/internal/domain/customfield/service_test.go#TestResolveFieldsForCTI_OrdersByScopeLevel)
12. Only a category attachment may be offered to a guest. A guest flag on a type or item attachment is refused as invalid. (src: backend/internal/domain/customfield/service.go#checkGuestScope) (test: backend/internal/domain/customfield/service_rules_test.go#TestAttach_GuestFlagIsForCategoryAttachmentsOnly)
13. Only staff and administrators may edit a value after creation, and only for an active field. Any other caller gets `ErrForbidden` with the words "only staff can edit custom fields". (src: backend/internal/domain/customfield/viewer_rules.go#CanEditValue) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestCanEditValue)
14. `RequireWrite` returns the capability table's refusal unchanged. (src: backend/internal/domain/customfield/viewer_rules.go#RequireWrite) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestRequireWrite_IsTheCapabilityRefusalUntouched)
15. `SetValues` is all or nothing. A value equal to the stored one is not a change and writes no entry. An empty request writes no entry. (src: backend/internal/domain/customfield/viewer_rules.go#Service.SetValues) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_NoChangeNoEntry) (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_AuditsEachChangedField)
16. `SetValues` refuses a requester before it parses the body. (test: backend/internal/domain/customfield/viewer_rules_test.go#TestSetValues_RefusesRequesterBeforeParsing)
17. A value written at creation drops, and reports as a warning, any field the viewer may not see or the ticket does not have. Warning reasons are `not_offered` and `not_on_ticket`. (src: backend/internal/domain/customfield/service.go#Service.SetCreationValues) (test: backend/internal/domain/customfield/service_test.go#TestSetCreationValues_WarningsNameEachDroppedField)
18. A guest's creation writes only the fields offered to guests. A value for any other field is dropped with the warning `not_on_ticket`. (src: backend/internal/domain/customfield/service.go#Service.SetGuestCreationValues) (test: backend/internal/domain/customfield/service_rules_test.go#TestSetGuestCreationValues_WritesOnlyWhatIsOffered)
19. An option in use is listed by `Usage`, then the retired options, then any stored value that is in neither list. The counts are advisory. (src: backend/internal/domain/customfield/service.go#Service.Usage) (test: backend/internal/domain/customfield/service_test.go#TestUsage)

## Edge cases

1. A value over the limit that is already stored is left alone, and is refused only when someone writes it again. (test: backend/internal/domain/customfield/service_maxlength_test.go#TestLoweredLimit_LeavesStoredValuesAndDoesNotRecheckAnUnchangedOne)
2. A required field is refused at creation when a value is over its limit, required or not. (test: backend/internal/domain/customfield/service_limits_test.go#TestCheckRequired_RefusesAValueOverTheLimitOnAnyField)
3. A retired option read by a guest gets the same answer as an option that never existed. (test: backend/internal/domain/customfield/service_limits_test.go#TestCheckGuestValues_RetiredOptionReadsLikeAnUnknownOne)
4. A requester's form shows only the rows the form offers. A deactivated field the form once showed is refused as `inactive`. (test: backend/internal/domain/customfield/viewer_rules_test.go#TestCheckCreation_RequesterIsJudgedOverTheFormOnly)

## Who calls it

- `backend/internal/server/handler_custom_fields.go`, `handler_admin_cti.go`, `doors.go` and `handler_guest.go` import the package. The admin and ticket-value routes sit in the first two files.
- `backend/internal/server/respond.go` maps the error kinds (src: backend/internal/server/respond.go#handleError).
- `backend/internal/mcp/server.go` and `backend/internal/mcp/untrusted.go` import the package.
- `backend/internal/database/customfieldstore/customfieldstore.go` implements `Store` and `Held`.
- `backend/cmd/server/main.go` builds the service.

## Tests

- `backend/internal/domain/customfield/service_test.go`, `service_limits_test.go`, `service_rules_test.go`, `service_maxlength_test.go`, `service_copy_test.go`, `service_legacy_options_test.go`: definitions, options, limits, ordering, usage, attachments and creation.
- `backend/internal/domain/customfield/viewer_rules_test.go`: the requester and staff rules for forms, values and writes.
- `backend/internal/domain/customfield/audit_test.go` and `audit_guests_test.go`: the audit entries.
- `backend/internal/domain/customfield/errors_test.go`: the error kinds.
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

> [!question] `CheckRequired` says the check and the create are "not one transaction" and that this is accepted. Confirm that the window is accepted, not an oversight. (src: backend/internal/domain/customfield/service.go#Service.CheckRequired)

> [!question] `UpdateFieldDef` is marked deprecated, and `SetValue` is marked deprecated. Both are kept because tests call them. The project rule is to deprecate before removing, so no action is needed here. Record the removal date when one is set. (doc: .claude/CLAUDE.md, section "No breaking changes")

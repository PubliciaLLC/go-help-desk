---
title: Ticket submission by role
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/create_rules.go
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/create.go
  - backend/internal/domain/ticket/update.go
  - backend/internal/domain/ticket/requester_view.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/handler_ccs.go
  - backend/internal/server/handler_guest.go
  - backend/internal/server/doors.go
  - backend/internal/server/text_format.go
  - backend/internal/server/handler_admin_users.go
  - backend/internal/mcp/server.go
  - backend/internal/domain/user/user.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/customfield/viewer_rules.go
  - backend/internal/domain/customfield/service.go
  - backend/internal/domain/ticket/idempotency.go
  - frontend/src/lib/idempotencyKey.ts
  - backend/internal/domain/capability/caps.go
  - backend/internal/domain/capability/table.go
  - backend/internal/server/notify/email.go
  - backend/internal/server/routes.go
  - frontend/src/pages/NewTicketPage.tsx
  - frontend/src/pages/GuestTicketPage.tsx
design_sections:
  - Ticket Submission by Role
migrations: ["000055", "000056", "000083", "000087", "000090"]
openapi_tags: [Tickets, Guest, Attachments]
aliases: [filing a ticket, create ticket]
---
# Ticket submission by role

This chapter says who may file a ticket, what each kind of caller may set, what happens when a caller sets something they may not, and what the system sends when a ticket is created. There are four ways in: a signed-in person in the web app, a key or OAuth client over REST, the MCP tool `create_ticket`, and the public guest form. A member of staff may also file on behalf of someone else. The personas are described in [[glossary#Persona]].

**Spec:** `DESIGN.md`, section "Ticket Submission by Role". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the create routes (REST, guest, MCP), the create door and its rules, the fields each role is offered, filing for someone else, the per-hour budget on typed addresses, the validation that runs before anything is written, the text format and size limits a create applies, and the notifications and audit entries a create raises.

Out: how a ticket moves after creation ([[ticket-lifecycle]]); follow-up tickets from a closed one ([[follow-ups-and-linked-tickets]]); the text format of replies ([[text-formatting]]); uploading attachments after creation ([[attachment-upload-and-storage]]); guest link issue and the track page ([[guest-access]]); what each person may see afterwards ([[requester-view-and-visibility]]); the capability cells ([[capability-table]]).

See also [[email-case]] for how email addresses are stored and compared ignoring case; [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Concepts

- **Create door.** The one function that files a ticket for REST and MCP. It is `Server.CreateTicket`, which calls `ticket.ShapeCreate` first (src: backend/internal/server/doors.go#Server.CreateTicket).
- **Shaped request.** The part of a create request the caller may apply. Anything else is removed and, for a requester, said back as a warning (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate).
- **Filed for.** The person a ticket is about (the reporter or the guest). The member of staff who files is the actor in history and audit (src: backend/internal/domain/ticket/service.go#CreateInput).
- **Channel.** How a ticket arrived: `web`, `api`, `mcp`, `guest` or `phone`. The server chooses it from the credential, never from the body (src: backend/internal/domain/ticket/create_rules.go#ChannelFor).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `tickets` | Writes one row. `reporter_user_id` or `guest_email`, `guest_name`, `guest_phone`, `category_id`, `type_id`, `item_id`, `priority`, `subject`, `description`, `description_format`, `source_channel`, the tracking number. | [[data-tickets]] |
| `ticket_status_history` and the audit log | Write one `created` audit entry and the first status history row in the same transaction. When routing assigns the ticket, a second audit entry with action `assigned` and no actor is written in that transaction. | [[data-audit]] |
| `attachments` | Not written by a create. Files go up after the ticket exists. | [[data-attachments]] |
| `ticket_custom_field_values` | Written after the ticket row, for the fields the form offers. | [[data-custom-fields]] |
| `users` | Read to find an account by id or by typed address. Written by no create. | [[data-identity-and-sessions]] |
| `settings` | Read for guest submission, guest-visible classification levels, the ticket number prefix and the auto-assign rule. | [[settings]] |

## Rules

1. `POST /api/v1/tickets` takes JSON only. It reads `subject`, `description`, `format`, `source_channel`, `category_id`, `type_id`, `item_id`, `priority`, `reporter_user_id`, `reporter_email`, `guest_name`, `guest_phone`, `custom_fields`, `cc` and `cc_can_reply`. The body `guest_email` is declared and ignored. A file cannot be sent with the create. A member the handler does not declare is refused with 400 `unknown_field`, because the body is decoded strictly. An `Idempotency-Key` header is read before the body is (rule 45). (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) (src: backend/internal/server/respond.go#decodeJSON)
2. The create door checks, in order: the capability to create (`ticket.create`); the capability to copy people at creation (`ticket.create.cc`), when `cc` names an address or `cc_can_reply` is sent; the capability to file on behalf, when a reporter is named (`ticket.create.on_behalf`); the channel; a non-blank subject; a category. Authorisation comes before validation, so a caller who may not file learns nothing from the body. On REST, a request whose `cc` is not empty is refused 403 `forbidden` while copy recipients are off, or, for a non-staff caller, while the guest position is Off (rule 44), before this order. That refusal comes after the body is decoded (an undeclared member is a 400) and `format` is parsed (an invalid one is a 400), so a body that fails either is refused 400 first. `cc_can_reply` from anyone but staff is refused with 400 after the channel, before the subject and category checks. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
3. After the shape, the door checks that a user identity exists, then the Idempotency-Key when the request carries one (rule 45), then the category, type and item, then the custom fields, then the reporter, then the routing, then the write. A caller with no user identity (a credential with no user) is refused with 403 `user_identity_required`, before any of the later checks. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#writeDoorError)
4. The classification check comes before the custom field check for every caller, so a refusal of the classification does not tell the caller what a retired node holds. (src: backend/internal/server/doors.go#Server.CreateTicket)
5. A requester may not set a priority. A value other than `medium` (case-insensitive) is dropped, the ticket is filed at medium, and `warnings` says `{"field": "priority", "reason": "not_offered"}`. A value that is not a priority at all is treated the same way. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
6. A requester whose Types level is off has `type_id` and `item_id` dropped with a warning. A requester whose Items level is off has `item_id` dropped with a warning. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
7. A guest viewer's priority is ignored and no warning is given. The guest handler does not read `priority` into the create input. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
8. Staff and administrators keep every field they send, including any priority and any level. A priority that is not `critical`, `high`, `medium` or `low` is refused with 400. A staff member who sends no priority gets `medium` (the default `Service.create` gives an empty priority). (src: backend/internal/domain/ticket/service.go#Service.ValidateCreate) (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/server/mcp_caller_mistakes_test.go#TestMCP_CallerMistakesAreAnsweredAndNotLoggedAsErrors)
9. A caller that is not a person in a browser cannot name a channel. Every other value than `phone` is refused with 400. `phone` is accepted only from a staff member in the web app who is filing for someone else. Over MCP, a `source_channel` argument is refused. (src: backend/internal/domain/ticket/create_rules.go#ChannelFor) (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
10. The subject is trimmed and must not be blank. The category is required. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/domain/ticket/service.go#Service.ValidateCreate)
11. The subject must be at most 500 bytes. The check uses `len`, which counts bytes, and the error message says so. No test pins the byte count for subjects. (src: backend/internal/domain/ticket/service.go#MaxSubjectLength) (src: backend/internal/domain/ticket/service.go#Service.ValidateCreate)
12. The description is required: empty or blank is `400` "description is required", on every way of filing except a follow-up (which copies its original's). It is stored as sent, and must be at most 50,000 bytes. (`TestCreate_ADescriptionIsRequired` in description_required_test.go, not yet at verified_at.) (src: backend/internal/domain/ticket/service.go#MaxDescriptionLength) (test: backend/internal/domain/ticket/text_format_test.go#TestCreate_DescriptionLimitSaysBytes)
13. Free text (subject, description, guest name, guest phone) must be valid UTF-8 with no NUL character. (src: backend/internal/domain/ticket/service.go#CheckFreeText) (src: backend/internal/domain/ticket/service.go#checkCreateText)
14. The format is `plain` or `markdown`. On REST an absent `format` is `plain`. On MCP an absent `format` is `markdown`. Any other value, including an explicit empty string, is refused with 400 `invalid_format`, and nothing is written. (src: backend/internal/server/text_format.go#restTextFormat) (src: backend/internal/mcp/server.go#mcpTextFormat) (test: backend/internal/server/text_format_test.go#TestRESTCreateTicket_FormatDefaultsToPlainAndIsValidated) (test: backend/internal/server/text_format_test.go#TestMCP_FormatDefaultsToMarkdownAndIsValidated)
15. The category must exist. For a requester it must also be active, and the requester's type and item must be active and belong together. A guest's category must appear in the list of active categories. The refusals are 400 with the words "category_id is not an active category" (a requester or staff), "type_id does not belong to category_id" (a type outside its category, for every caller), and "category_id is not a category open to guests" (a guest). (src: backend/internal/domain/ticket/service.go#Service.doorPick) (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket)
16. A type must belong to its category, and an item must belong to its type. A node that is archived cannot be picked for a new ticket. A follow-up is the exception and is handled by its own rule. (src: backend/internal/domain/ticket/service.go#Service.validateClassification) (src: backend/internal/domain/ticket/service.go#Service.refuseArchivedPick)
17. Custom field values are checked against the classification by `Service.CheckCreation` before the ticket is written. A value over the field's length limit, on any offered active field, refuses the ticket with 400. So does a value with a NUL character on any offered field, under either spelling of its id, because Postgres cannot store it. So does a missing or invalid value on a required field that is offered and visible: a blank required field refuses with "custom field <name> is required" (or "custom fields are required" with the names, for several), and an invalid one with the field's reason. Any other value the ticket cannot hold is dropped after the ticket exists, by `SetCreationValues`, and listed under `warnings`, with the field id and a reason. The reason codes are the `customfield.Reason` values. A staff-only field (#603) is not a field of the ticket as far as a requester can tell: a value a requester sends for one is dropped with the reason `not_on_ticket`, the answer for an id that names no field, so the reason does not say the id is a field; and a staff-only field marked required on the new-ticket form does not bind a requester (`CheckCreation` judges the readable fields only). Staff and administrators are offered it and held to it like any field. (src: backend/internal/domain/customfield/service.go#Service.CheckCreation) (src: backend/internal/domain/customfield/viewer_rules.go#Service.creationFields) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestSetCreationValues_RequesterStaffOnlyIsNotWrittenAndDoesNotAnnounceItself) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestCheckCreation_StaffOnlyRequiredDoesNotBindRequester) (src: backend/internal/domain/customfield/service.go#Service.CheckCreation) (src: backend/internal/domain/customfield/service.go#checkRequired) (src: backend/internal/server/doors.go#customFieldWarnings) (test: backend/internal/server/handler_create_ticket_warnings_test.go#TestCreateTicket_WarningsNameEachDroppedField) (src: backend/internal/domain/customfield/service.go#Service.CheckCreation) (src: backend/internal/server/doors.go#customFieldWarnings) (test: backend/internal/server/handler_create_ticket_warnings_test.go#TestCreateTicket_WarningsNameEachDroppedField)
18. The fields a create form offers are decided per viewer. Staff and administrators get every resolved field, including hidden and deactivated ones. A requester gets fields marked visible on new tickets that are not staff only, at the levels they see, and none when the category, type or item is archived; the rows they get carry no `required_to_resolve` and no `staff_only` key, and the locked-once-resolved flag is cleared on the definition they are given. A guest gets the fields an administrator offered to guests for the category (src: backend/internal/domain/customfield/viewer_rules.go#Service.FormFieldsFor).
19. Filing for someone else requires `ticket.create.on_behalf`. A requester who names a reporter is refused with 403 and the capability's own words, "only staff can file a ticket for someone else". The refusal comes before every check in `ShapeCreate` except the two capabilities to file (`ticket.create`) and to copy (`ticket.create.cc`). A guest cannot reach it: the guest route never calls `ShapeCreate`, and its body declares neither `reporter_user_id` nor `reporter_email`, so a guest who sends one is refused with 400 `unknown_field`. See the third question callout under Edge cases. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_RequesterIsRefused) (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
20. `reporter_user_id` and `reporter_email` cannot both be sent. Sending both is refused with 400 "only one of reporter_user_id and reporter_email may be given". (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_Refusals)
21. A picked `reporter_user_id` must name an account the requester picker would offer: not deleted, not disabled, not a service account. Any other id, including the nil id, is refused with 400 "reporter_user_id is not an account a ticket can be filed for". Naming your own id is not filing for someone else. (src: backend/internal/domain/user/service.go#Service.LookupRequesterByID) (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (test: backend/internal/server/handler_on_behalf_lookup_test.go#TestOnBehalf_ByIDRefusesWhatThePickerRefuses)
22. A typed `reporter_email` is trimmed and checked by `user.ValidateEmail`: ASCII only, no display name, and no quoted local part that needs its quotes. The address is lower-cased, and the lookup is an exact match on the lower-cased `users.email`, which since migration 000090 holds every address in lower case and is unique, so an account is found whatever case the staff member typed. A blank `guest_name` is refused with 400 "guest_name: name is required with reporter_email", whether or not the address has an account. (src: backend/internal/domain/user/user.go#ValidateEmail) (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_Refusals)
23. When a typed address belongs to an account the picker offers, the ticket is filed for that account, as if its id had been sent. Otherwise the ticket is filed as a guest ticket for the address. (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_TypedAddressOfAnAccountFilesForTheAccount)
24. A typed address with no account is decided by whether email is set up (#858). **While email is on**, it is refused with 400 `guest_submission_required` when guest submission is off, and nothing is filed; the message names the setting `guest_submission_enabled`. **While email is off** the switch is not read: no link is mailed whatever it says, so the ticket is filed as a guest ticket and the 201 carries the warning `{"field":"reporter_email","reason":"no_link_sent"}`. An account address is not affected by guest submission, with email on or off, and carries no warning. (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (src: backend/internal/server/doors.go#Server.CreateTicket) (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_TypedAddressOfAnAccountFilesForTheAccount) (added with #858, not yet at verified_at: TestCreateTicket_OnBehalf_GuestSwitchMatrix, TestCreateTicket_OnBehalf_EmailOff_SwitchDoesNotChangeTheAnswer)
25. A typed address whose account is deleted, disabled or a service account is filed as a guest ticket for the address, with no link to the account, while guest submission is on. The lookup does not tell these cases from an address with no account. With guest submission off and email on, Rule 24 applies. With email off, a disabled account's address is filed exactly as a stranger's is: a guest ticket with no link, and the 201 carries the warning `no_link_sent` (Rule 24, #858). (src: backend/internal/domain/user/service.go#Service.LookupRequesterByEmail) (test: backend/internal/server/handler_on_behalf_lookup_test.go#TestOnBehalf_ByEmailDisabledFilesAsGuest)
26. Each typed address that passes validation takes one unit from the caller's budget of 40 per hour, before the address is looked up. A unit is not returned after it is taken. The 41st attempt in the window is answered 429 `rate_limited` with `Retry-After`, and nothing is filed. The budget is shared by REST and MCP. (src: backend/internal/server/handler_tickets.go#onBehalfMailPerHour) (src: backend/internal/server/server.go#New) (test: backend/internal/server/handler_create_on_behalf_limit_test.go#TestCreateTicket_OnBehalf_TypedAddressIsCappedPerHour) (test: backend/internal/server/mcp_reporter_email_test.go#TestMCPCreateTicket_ReporterEmailIsCappedWithRESTsBudget)
27. A picked `reporter_user_id` costs no unit and is not stopped by a spent budget. A staff follow-up of a ticket with a guest address (REST or MCP `create_follow_up`) spends a unit of this same budget, because it mails that address a new link; a follow-up of an account's ticket does not. Over the budget it is `429 rate_limited` and nothing is filed. (test: backend/internal/server/handler_create_on_behalf_limit_test.go#TestCreateTicket_OnBehalf_PickedUsersDoNotSpendTheBudget)
28. The budget is per staff member, keyed on the authenticated user. Another staff member is not affected. The window is fixed at one hour and opens at that staff member's first use, and it is counted in the database. The 429 answer carries `Retry-After` set to the time left in that window, with the shared words "too many attempts; please wait and try again", not the on-behalf words. (test: backend/internal/server/handler_create_on_behalf_limit_test.go#TestCreateTicket_OnBehalf_BudgetIsPerStaffMember)
29. The insert runs in one transaction. Inside it, a tracking number is taken, the ticket row is written, the `created` audit entry and the first status history row are written, and the notification rows are queued. When routing picks an assignee, a second audit entry with action `assigned` and no actor is written in the same transaction, with the assignee ids before and after. The SLA policy is attached after the commit, and a failure there does not fail the create. (src: backend/internal/domain/ticket/service.go#Service.create)
30. The `created` event carries the tracking number, the subject and the priority. The email for it is addressed to the guest, or to the account filed for. It is not sent to the filer when the filer is the requester or a staff member filing for themselves. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/ticket/service.go#Service.filedForAddress) (test: backend/internal/domain/ticket/create_notify_requester_test.go#TestCreate_NotifiesAnAccountFiledFor) (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_NotifiesTheAccountFiledFor)
31. The email carries no ticket content. It names the tracking number and links to the ticket. For a guest the link is the guest link. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail)
32. A guest create answers 404 and writes nothing when guest submission is off. Otherwise it is throttled before the body is read, on the login limiter, keyed `guest-submit:` and the client address. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket)
33. A guest create requires `guest_email` and `guest_name`, and it takes `guest_phone` as optional. `source_channel` is refused with 400 when it is sent. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket)
34. A guest may name a type or an item only where the guest levels show them (`guests_show_types`, `guests_show_items`). A level that is not shown is not read, so a value sent for it is ignored. (src: backend/internal/server/handler_guest.go#guestPick)
35. A successful guest create answers 201 with the tracking number and nothing else. The token goes only by email. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket)
36. A guest create whose custom field values fail to save still answers 201, with `custom_fields_saved` false and a notice telling the guest to check the email. The ticket exists, so the answer is not a 500 that would invite a retry. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket)
37. MCP `create_ticket` takes `subject`, `description`, `format`, `category_id`, `type_id`, `item_id`, `priority`, `reporter_user_id`, `reporter_email`, `guest_name`, `guest_phone`, `custom_fields` and `idempotency_key` (rule 45). It answers with the ticket as the caller may see it, plus `warnings`. (src: backend/internal/mcp/server.go#Server.handleCreateTicket) (src: backend/internal/domain/ticket/create_rules.go#CreatedTicket.MarshalJSON)
38. An MCP typed address is filed exactly as a REST one, and it spends the same budget. (src: backend/internal/mcp/server.go#Server.handleCreateTicket) (test: backend/internal/server/mcp_reporter_email_test.go#TestMCPCreateTicket_ReporterEmailMatchesREST)
39. A `created` ticket carries a `warnings` key only when there is something to say: a part of the request that was not applied, or the notice `no_link_sent` (Rule 24, #858), which drops nothing. Entries come in this order: request members, then custom field entries, then the notice. (src: backend/internal/domain/ticket/create_rules.go#withWarnings) (test: backend/internal/server/handler_create_ticket_warnings_test.go#TestCreateTicket_NoWarningsKeyWhenNothingDropped)
40. The web new-ticket page offers a requester no requester control. Staff and administrators get a choice of Me, Another user or Email address. (src: frontend/src/pages/NewTicketPage.tsx#NewTicketPage) (test: frontend/src/pages/new-ticket-requester.test.tsx#"is offered no requester control and files for themselves")
41. The web app always sends `format: markdown` on a create, from both the staff and the guest forms. (src: frontend/src/api/tickets.ts#createTicket) (src: frontend/src/api/guest.ts#createGuestTicket)
42. If saving the custom field values fails with a database fault, and the classification has a required field, the ticket already exists, so the door answers 500 `internal_error`. The message names the tracking number (`FiledIncompleteError`), and the ticket is not undone. Without a required field the failure is logged and the create still answers with the ticket. The guest path answers 201 instead (Rule 36). (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#FiledIncompleteError)
43. A restricted session (a sign-in that finished its first step, on an account that holds a second factor, where the session did not prove the factor the account holds now: it verified none, or the TOTP or passkey it used has since been replaced or removed; an SSO sign-in and a sign-in still owing its second step are never restricted, `auth.Restricted`) is refused every signed-in route in the REST table below, and every MCP tool, with `403 mfa_cleanup_required` before the checks in rules 1 to 42 run. The cleanup gate sits ahead of routing in `Server.buildRouter`, and ahead of the MCP tools in `Server.ProtectMCP`. The guest routes `POST /api/v1/guest/tickets` and `GET /api/v1/guest/fields` are on the cleanup allow list, so the gate admits them without acting on the session. Neither route takes a token. Both are public, and each handler answers as the anonymous guest form only while guest submission is on (`handleGuestCreateTicket`, `handleGuestFields`). (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession)

44. Copies named at creation are a session act. `cc` (the addresses to copy) and `cc_can_reply` (staff's "Can reply" box) need `ticket.create.cc`. A machine credential is refused them in `ShapeCreate` with 403 `session_required` before any other field is read. Before the door, the REST handler refuses a non-empty `cc` with 403 `forbidden` "copy recipients are turned off on this help desk" while `ticket_cc_enabled` is off, or, for anyone but staff, while the guest position is Off (`requesterCopiesOff`). That refusal comes before the door, for a machine credential too, so with the switch off a machine credential whose body decodes and whose `format` is valid, and which sends `cc`, gets `forbidden`, not `session_required`. A request the decoder refuses (415 for a content type that is not JSON, 413 for a body that is too large, 400 for a body that does not decode or a `format` that is not valid) is refused before either. `cc_can_reply` alone is not checked against the switch. A requester who sends `cc_can_reply` is refused whatever its value. Who may be copied, the copy caps and the copy mail are in [[copy-recipients]]; which personas hold `ticket.create.cc` is in [[capability-table]]. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/domain/ticket/create_rules.go#CreateRequest.CCCanReply) (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) (src: backend/internal/server/handler_ccs.go#requesterCopiesOff) (src: backend/internal/server/handler_ccs.go#refuseCCsOff)

Retries

45. A create sent with an `Idempotency-Key` is made once. REST reads the `Idempotency-Key` header before the body (exactly one value, 1 to 128 visible ASCII characters, else 400 `invalid_idempotency_key`; the header sent twice is the same refusal); MCP `create_ticket` takes an optional `idempotency_key` argument with the same form. The key is stored per account, per door (`tickets.create` for REST, `mcp.create_ticket` for MCP, so a key is not shared between them) with a SHA-256 of the decoded request, and kept at least 24 hours (rule 54 of [[ticket-model-and-statuses]] states the mechanism, the store and the sweep in full). The door looks the key up after `ShapeCreate` and the user-identity check and before it classifies the ticket, checks the custom fields, resolves who the ticket is for or spends any budget (on REST the handler has already refused a non-empty `cc` while copy recipients are off, before the key is looked up): a key kept for this same request answers 201 with the ticket the first request made, as it is now and shaped for the caller, with the header `Idempotent-Replayed: true` (MCP: `replayed: true`) and no warnings, and files, audits, announces and mails nothing, spending no on-behalf unit and no copy unit; a key kept for a different request is 422 `idempotency_key_reused`; a new key is written as the first statement of the create's transaction, so a create that does not commit takes the key with it. A replay answers 404 for a ticket the caller can no longer open. The guest create and the follow-up doors read no key. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.replayCreate) (src: backend/internal/server/doors.go#readIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#NewRequestKey) (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) (src: backend/internal/mcp/server.go#idempotencyKeyArg) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_CreateTwiceMakesOneTicketAndReplaysIt) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplaySpendsNoOnBehalfUnit) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayMailsNobody) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ARefusedRequestStoresNothing) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_MalformedIs400BeforeTheBody) (test: backend/internal/server/mcp_idempotency_test.go#TestCreateTicketTool_IdempotencyKeyReplays)
46. The new-ticket page sends one key per request: `useIdempotencyKey` gives the same key to the same request (a resubmit after a failure, a double click) and a new key when the form's content changed, and `renew` is called after a success, so the same words sent later file a new ticket. An `outcome_unknown` answer reads "We could not confirm this was saved. Try again: it will not be sent twice." (`saveError`); the retry carries the same key, so it either returns what was saved or saves once. (src: frontend/src/lib/idempotencyKey.ts#useIdempotencyKey) (src: frontend/src/lib/idempotencyKey.ts#saveError) (src: frontend/src/pages/NewTicketPage.tsx#NewTicketPage) (test: frontend/src/lib/idempotencyKey.test.ts#"gives the same key to the same request, so a resubmit is a retry") (test: frontend/src/lib/idempotencyKey.test.ts#"says it will not be sent twice for outcome_unknown")

## Edge cases

1. A requester sends `priority: "urgent"`. The ticket is filed at medium, and the response lists the priority under `warnings` as `not_offered`. (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
2. A requester sends `priority: "medium"` in capitals. Nothing is warned. (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
3. A staff member sends `priority: "urgent"`. The create is refused with the words "priority must be one of critical, high, medium, low", which is a validation refusal (400 on REST through the general error mapping). The MCP test pins the words for a `list_tickets` call, not for a create; no test in this note pins the create refusal itself. (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/mcp_caller_mistakes_test.go#TestMCP_CallerMistakesAreAnsweredAndNotLoggedAsErrors)
4. A requester sends `reporter_user_id`. The answer is 403 with the capability's words, and nothing is filed. (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_RequesterIsRefused)
5. A requester sends `source_channel: "phone"`. The answer is 400, and nothing is filed. (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
6. A staff member files for themselves with `source_channel: "phone"`. The answer is 400: `phone` is for someone else. (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
7. A key sends `source_channel`. The answer is 400, because a key cannot name a channel. (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate)
8. A staff member names a reporter by id who is disabled. The answer is 400, the same as for an unknown id. (test: backend/internal/server/handler_on_behalf_lookup_test.go#TestOnBehalf_ByIDRefusesWhatThePickerRefuses)
9. A staff member names a reporter by a typed address that matches a disabled account. The ticket is a guest ticket, with no link to the account. (test: backend/internal/server/handler_on_behalf_lookup_test.go#TestOnBehalf_ByEmailDisabledFilesAsGuest)
10. A staff member sends a typed address with a quoted local part. The answer is 400 for the address. (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_Refusals)
11. A staff member sends a valid typed address with no account, while email is on and guest submission is off. The answer is 400 `guest_submission_required`, and the unit is spent. (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (Added with #858, not yet at verified_at: `TestCreateTicket_OnBehalf_EmailOn_TypedAddressNeedsGuestSubmission` in handler_create_on_behalf_test.go, and `TestOnBehalf_EmailOn_GuestSubmissionOff_ProbesAreCappedAt40` in on_behalf_enumeration_test.go.)
12. A request refused before the address is read, here a category that is not on the help desk, costs no unit. (test: backend/internal/server/on_behalf_enumeration_test.go#TestOnBehalf_ValidationRefusalsSpendNothing)
13. A typed address that passes validation, and then the create fails, still costs a unit. (test: backend/internal/server/on_behalf_enumeration_test.go#TestOnBehalf_ACreateThatFailsAfterTheUnitStillCostsIt)
14. A staff member names an account by typed address. The ticket is filed for that account, and the account is emailed. (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_NotifiesTheAccountFiledFor)
15. A staff member files for themselves, by naming their own id or their own address. Nobody is emailed. (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_NotifiesTheAccountFiledFor)
16. A guest names a type while the guest levels do not show types. The type is ignored and the ticket is filed in the category. No test pins this. (src: backend/internal/server/handler_guest.go#guestPick)
17. A guest sends a custom field value for a field not offered to guests. The answer is 400, and no tracking number is taken. No test pins this in this note. (src: backend/internal/domain/customfield/service.go#Service.CheckGuestValues)
18. A guest create with guest submission off answers 404, and no ticket is written. No test pins this in this note. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket)
19. A staff member sends a typed address with no account while email is off and guest submission is off. The ticket is filed as a guest ticket, with no link mailed, and the 201 carries the warning `no_link_sent`. The unit is spent as before. (src: backend/internal/server/doors.go#Server.CreateTicket) (Added with #858, not yet at verified_at: `TestCreateTicket_OnBehalf_GuestSwitchMatrix` and `TestCreateTicket_OnBehalf_EmailOff_StillSpendsTheBudget`, in handler_create_on_behalf_test.go.)
20. A staff member sends a typed address with an account while email is off. The ticket is filed for the account with no warning, whatever the switch says. (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (Added with #858, not yet at verified_at: `TestCreateTicket_OnBehalf_EmailOff_AccountAddressHasNoWarning`, in handler_create_on_behalf_test.go.)

> [!question] The subject limit is 500 bytes by `len`, and its error message says "characters". The description limit is correctly described as bytes. Which unit is meant for the subject? No test pins it.

> [!question] DESIGN.md says a guest who names a reporter is "refused the same way" as a requester. The code does not do that. A requester gets 403 from the capability table (Rule 19). A guest gets 400 `unknown_field`, because the guest route never reaches that check and does not declare the reporter fields. This note states what the code does. Confirm whether the spec means the same answer, and check the capability cell against this note.

## Flows

Filing a ticket over REST. The shape comes first, so a refused caller learns nothing from the body. The typed-address lookup runs only after every check that does not depend on the address, and the typed address's unit is taken before the lookup, not after it.

```mermaid
sequenceDiagram
    participant C as Caller (REST or MCP)
    participant D as Server.CreateTicket
    participant S as ticket.ShapeCreate
    participant V as ResolveOnBehalf
    participant T as ticket.Service.create
    participant F as FilterForViewer
    C->>D: create request
    D->>S: request, viewer
    S-->>D: shaped request, channel, warnings (or 403/400)
    D->>D: user identity present, else 403 user_identity_required
    D->>D: Idempotency-Key lookup, a replay answers here (201, Idempotent-Replayed)
    D->>D: ValidateClassification, then CheckCreation (custom fields)
    alt reporter_user_id or reporter_email sent
        D->>V: resolve who the ticket is for
        V->>V: ValidateCreate, both-fields check, typed address and guest_name checks
        V->>V: typed address takes one unit of 40 per hour, before the lookup
        V->>V: picked id or typed address looked up
        V-->>D: reporter set, or guest address set, or refusal
    else neither
        D->>D: reporter is the caller
    end
    D->>D: routing candidates (auto-assign)
    D->>T: Create (one transaction)
    T->>T: claim the key first, then tracking number, insert, created audit, status history, assigned audit if routed, notification rows
    D->>D: SetCreationValues for custom fields (best effort)
    D->>F: created ticket, viewer
    F-->>C: 201 ticket as the viewer may see it, plus warnings
```

Caption: the order of checks and writes in a REST create. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (src: backend/internal/domain/ticket/service.go#Service.create)

A guest create follows a different path. It does not call the create door. It checks the setting, the throttle, the required fields, the active categories and the guest levels, then calls the ticket service directly. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket)

**Changing the requester (#857).** Staff and administrators can replace who a ticket is for, on any status, with the same target rule as filing: an account that may be a requester, or a guest name and address, and an address that belongs to an account moves the ticket to that account. The change does not reopen the ticket and does not change its status. It mails nobody unless the dialog's **Notify the new requester** box is ticked (#1124), and then only the new requester, and only while email is on (for a typed address, also while guest submission is on). A requester may not change it. The change applies from the next request. The full rule is in DESIGN.md under the same heading.

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| POST | `/api/v1/tickets` | `createTicket` | Capability `ticket.create`: a requester and staff may call it; anonymous may not. Filing for someone else is `ticket.create.on_behalf`, staff and administrators only. A key may not name a channel. Optional `Idempotency-Key` header (rule 45). |
| POST | `/api/v1/guest/tickets` | `guestCreateTicket` | Capability `ticket.create`, guest cell: open only while guest submission is on. Otherwise 404. |
| GET | `/api/v1/tickets/fields` | `resolveFieldsForCTI` | Capability `FieldsForm` for each role, as Rule 18 says what each role is offered. |
| GET | `/api/v1/guest/fields` | `guestListFields` | Guest form only; 404 while guest submission is off. |
| GET | `/api/v1/users/lookup` | `lookupUsers` | Staff and administrators in a signed-in session only. A key is refused with `session_required`, and so is an OAuth client whose service user is staff; an OAuth client whose service user is a `user` gets `forbidden`, because the role check runs first (src: backend/internal/middleware/auth.go#DenyMachineCredentials). Needs at least two characters in `q`; at most ten results. |
| PUT | `/api/v1/tickets/{id}/requester` | `changeTicketRequester` | Staff and administrators only (capability `ticket.requester`): a session, an API key or an OAuth client with `tickets:write`. A requester and a copy recipient get `403 forbidden`. Body: `reporter_user_id`, or `reporter_email` with `guest_name` and an optional `guest_phone`, and an optional `notify_new_requester` (default false, #1124). Answers the ticket, with `warnings` when the mail could not be sent (`notify_not_sent`). Nobody else is mailed. |

### MCP tools

| Tool | REST twin | Who may call |
|---|---|---|
| `create_ticket` | `POST /api/v1/tickets` | Any signed-in user. A requester files for themselves; `reporter_user_id` and `reporter_email` are for staff and administrators, and a typed address with no account follows the REST rule, including #858 (email off: filed, with the `no_link_sent` warning). Takes an optional `idempotency_key` (rule 45). |
| `list_ticket_fields` | `GET /api/v1/tickets/fields` | Any signed-in user. |

The guest form has no MCP twin.

### UI

- `frontend/src/pages/NewTicketPage.tsx`: the new-ticket page for staff and requesters. It uses `frontend/src/components/ticket/RequesterPicker.tsx` for the requester control, which staff see and requesters do not.
- `frontend/src/components/ticket/ChangeRequesterControl.tsx`: on the ticket page, the Requester line of a staff member or administrator has a Change button (44px on a touch screen). It opens a dialog titled Change requester that holds the requester picker in its change wording (the picked person is shown as "New requester") and the Notify the new requester box, offered only while email is on (and, for a typed address, only while guest submission is on); without it, the notice that nobody is emailed and that the new requester is told only by a public reply with Notify customer on. A refusal from the server is shown inside the dialog, which stays open. A change closes the dialog, announces the new requester and returns focus to the Change button. The last screenshot below shows the dialog.
- `frontend/src/pages/GuestTicketPage.tsx`: the public guest form. It shows the category, and the type and item only where the guest levels allow them.

See [[fe-pages]] for the page list.

![New ticket form for a staff member: requester choice, subject, rich-text description and category, type and item selectors](../../assets/screenshots/04-new-ticket.png)

*Screen: new ticket, signed in as Jordan Blake (staff), main seed. Shot 04-new-ticket.png, captured at 7ca7e671078d.*

![New ticket form with Another user chosen as requester, Casey Nguyen filed for, and Phone call chosen for how it reached the desk](../../assets/screenshots/34-staff-new-ticket-on-behalf.png)

*Screen: new ticket filed on behalf of a requester, signed in as Jordan Blake (staff), extras seed. Shot 34-staff-new-ticket-on-behalf.png, captured at 7ca7e671078d.*

![Ticket header showing the tracking number, the time opened, via phone, the subject, the requester and its Change button](../../assets/screenshots/35-ticket-via-phone.png)

*Screen: ticket header for a ticket taken by phone, signed in as Jordan Blake (staff), extras seed. Shot 35-ticket-via-phone.png, captured at 7ca7e671078d.*

![The Change requester dialog: the Requester choice with Another user chosen and Casey Nguyen picked as the new requester, the Notify the new requester box unticked, the notice that the new requester is emailed only if the box is ticked, and the Cancel and Change requester buttons](../../assets/screenshots/67-ticket-change-requester.png)

*Screen: the Change requester dialog on a ticket with email on, signed in as Alex Rivera (admin), extras seed. Shot 67-ticket-change-requester.png, captured at 7ca7e671078d.*

## Configuration

- `guest_submission_enabled` (settings key, see [[settings]]): when off, the guest create and the guest form answer 404, and a typed address with no account is refused (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket).
- `guests_show_types`, `guests_show_items`, `users_show_items` (settings keys): what a guest or requester may pick. The viewer's levels are read from these keys in `Server.buildViewer`, and `guestPick` takes the levels already worked out (src: backend/internal/server/viewer.go#Server.buildViewer) (src: backend/internal/server/handler_guest.go#guestPick).
- `ticket_prefix` (settings key, read by `Service.TicketPrefix` in the admin domain, which falls back to the default prefix when the value is invalid): passed in as `TrackingPrefix` (src: backend/internal/domain/ticket/service.go#CreateInput).
- The per-hour budget for typed addresses is fixed at 40 and is not configurable (src: backend/internal/server/handler_tickets.go#onBehalfMailPerHour).

No environment variable is read by the create path.

## Events and audit

- Audit: one entry with action `created` on entity `ticket`, written in the create's transaction. The actor is the member of staff who filed, when it was someone else; otherwise the requester (src: backend/internal/domain/ticket/service.go#auditEntry). When routing assigns the ticket, a second entry with action `assigned` is written in the same transaction, with no actor, and with the assignee ids before and after (src: backend/internal/domain/ticket/service.go#Service.create).
- Event: `ticket.created`, with `TrackingNumber`, `Subject`, `Priority` and, for a guest, `guest_email`. The `ticket.assigned` event follows when routing picks an assignee (src: backend/internal/domain/ticket/service.go#Service.create) (see [[notifications-and-email]] and [[events-and-outbox]]).
- A receipt goes to the guest, or to the account that was filed for, and not to the filer. Staff recipients are chosen by the notification rules.

## Security notes

- Authorisation runs before validation, so a refused caller learns nothing from a bad body.
- The typed-address path is the only way to learn whether an address has an account. It is capped at 40 per hour per staff member, and a unit is spent before the lookup, so a failed attempt is never free. The cap counts in the database, so a restart does not reset it and replicas share it (src: backend/internal/server/handler_tickets.go#onBehalfMailPerHour) (test: backend/internal/server/on_behalf_enumeration_test.go#TestOnBehalf_REST_BadRequestAnswersTheSameForEveryAddress).
- A key or an OAuth client cannot name a channel, so a report cannot be trusted to say where a ticket came from unless the server chose it (src: backend/internal/domain/ticket/create_rules.go#ChannelFor).
- A guest cannot set a priority or a reporter. The guest's contact details are stored on the ticket and the guest is mailed a link (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket).
- Address text is validated before it is stored or mailed. A display name is refused, so a chosen name cannot be carried into a mail header (src: backend/internal/domain/user/user.go#ValidateEmail).

## Tests that pin it

- `backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate`: the capability, channel, required fields and requester warnings, case by case.
- `backend/internal/domain/ticket/create_rules_test.go#TestChannelFor_GuestWords`: the channel for a guest.
- `backend/internal/domain/ticket/text_format_test.go#TestCreate_DescriptionLimitSaysBytes`: the 50,000 byte limit and its message.
- `backend/internal/domain/ticket/text_format_test.go#TestCreate_StoresTheFormatItWasGiven`: a stored format is the one given.
- `backend/internal/domain/ticket/create_notify_requester_test.go#TestCreate_NotifiesAnAccountFiledFor`: who is emailed for a create, case by case.
- `backend/internal/server/text_format_test.go#TestRESTCreateTicket_FormatDefaultsToPlainAndIsValidated`: REST format default and refusals.
- `backend/internal/server/text_format_test.go#TestMCP_FormatDefaultsToMarkdownAndIsValidated`: MCP format default and refusals.
- `backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_Refusals`: both fields, bad address, quoted address, bad id, nil id.
- Added with #858, not yet at verified_at (the citation check resolves names at verified_at, so they are named here and not cited): `TestCreateTicket_OnBehalf_GuestSwitchMatrix` (the four states of email and guest submission for a typed address with no account), `TestCreateTicket_OnBehalf_EmailOff_SwitchDoesNotChangeTheAnswer`, `TestCreateTicket_OnBehalf_EmailOff_AccountAddressHasNoWarning` and `TestCreateTicket_OnBehalf_EmailOff_StillSpendsTheBudget`, all in `backend/internal/server/handler_create_on_behalf_test.go`.
- `backend/internal/server/handler_create_on_behalf_limit_test.go#TestCreateTicket_OnBehalf_TypedAddressIsCappedPerHour`: the 41st typed address in the hour is 429 with `Retry-After`.
- `backend/internal/server/handler_create_ticket_warnings_test.go#TestCreateTicket_WarningsNameEachDroppedField`: each dropped custom field is named in `warnings`.
- `backend/internal/server/mcp_reporter_email_test.go#TestMCPCreateTicket_ReporterEmailIsCappedWithRESTsBudget`: MCP and REST share the budget.
- `backend/internal/server/on_behalf_enumeration_test.go#TestOnBehalf_ValidationRefusalsSpendNothing`: a refusal that does not depend on the address costs nothing.
- `frontend/src/pages/new-ticket-requester.test.tsx#"is offered no requester control and files for themselves"`: the requester's form has no requester control.
- `frontend/src/pages/guest-ticket-description-limit.test.tsx#"counts bytes: 16,667 three-byte characters are refused"`: the guest form counts bytes.

## Rebuild checklist

- [ ] C1 tables listed and linked: `tickets`, the audit and status history tables, `ticket_custom_field_values`, `users`, `settings` ([[data-tickets]], [[data-audit]], [[data-custom-fields]], [[data-identity-and-sessions]], [[settings]]).
- [ ] C2 routes listed with operationId and capability: see the REST table.
- [ ] C3 MCP twins listed: see the MCP table.
- [ ] C4 settings keys and environment variables linked: see Configuration.
- [ ] C5 rules and edge cases numbered and cited: Rules 1 to 46, Edge cases 1 to 18.
- [ ] C6 events and audit actions listed: see Events and audit.
- [ ] C7 UI pages and components named by path: see UI.
- [ ] C8 pinning tests named: see Tests that pin it.
- [ ] C9 related ADRs linked: [[adr-0003-atomic-takes-audit-store]] (the `created` audit entry is written in the create's transaction).
- [ ] C10 open questions flagged: two question callouts above.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: per-persona matrix (Rules 5 to 9, 14 and 19 to 25); the typed-address budget (Rules 26 to 28); the create order (Rules 2 and 3).

## Open questions

> [!question] Two points need an owner decision: the subject unit (bytes or characters), and whether the create path's refusal of a requester's named reporter should be listed in the capability table as its own cell. See the callouts under Edge cases.

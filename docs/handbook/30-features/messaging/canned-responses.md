---
title: Canned responses
type: chapter
area: features
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/cannedresponse/**
  - backend/internal/database/cannedresponsestore/cannedresponsestore.go
  - backend/internal/server/handler_cannedresponses.go
  - backend/queries/canned_responses.sql
  - frontend/src/pages/admin/CannedResponsesPage.tsx
  - frontend/src/components/ticket/ReplyComposer.tsx
design_sections:
  - "Canned Responses"
migrations: ["000012", "000013"]
openapi_tags: ["Admin: Canned responses", "Tickets"]
aliases: [canned response, reply template]
---
# Canned responses

A canned response is a reusable reply template. Administrators define them once, each with a name,
a body and an optional scope (a category, or a category and a type). Staff and administrators
insert one into a reply from the reply composer, where its body becomes ordinary editable reply
text. The specification is `docs/DESIGN.md`, section "Canned Responses". This note states what the
code does. DESIGN wins on conflict.

**Spec:** `DESIGN.md`, section "Canned Responses". The data is in `canned_responses`, described in
[[data-instance-and-misc#canned_responses]].

## Scope

In: the template record and its scope; who may define templates and who may insert them; the
picker's filter and order; the validation of a template; the UI that manages and inserts them.

Out: the reply itself and its rules; the category and type tree a scope
points at ([[cti-classification]]); the attachment and reply rules; the MCP surface, which has no
canned-response tool.

## Concepts

- **Template**: one row of `canned_responses`. See [[glossary#Canned response]].
- **Scope**: global (no category), category (whole category, any type), or category and type. A
  type is never set without its category.
- **Picker**: the list the reply composer shows for one ticket. It holds the templates whose scope
  matches the ticket's category and type.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `canned_responses` | Reads and writes every column: `name`, `body`, `category_id`, `type_id`, `sort_order`, `created_at`. | [[data-instance-and-misc#canned_responses]] |
| `categories`, `types` | Read by the foreign keys only. A deleted category or type removes the templates scoped to it. | [[data-catalogue-and-groups]] |

## Rules

1. A template has a name, a body, an optional category, an optional type, and a sort order. (src: backend/internal/domain/cannedresponse/cannedresponse.go#CannedResponse) (spec: DESIGN.md, section "Canned Responses")
2. `Service.Create` and `Service.Update` trim the name and the body. A name or body that is blank after trimming is refused as a validation error. (src: backend/internal/domain/cannedresponse/service.go#Service.Create) (src: backend/internal/domain/cannedresponse/service.go#Service.Update)
3. A type without a category is refused as a validation error, before the database is asked. (src: backend/internal/domain/cannedresponse/service.go#validateScope)
4. `sort_order` must fit a 32-bit integer. A value outside that range is refused as a validation error. (src: backend/internal/domain/cannedresponse/service.go#validateSortOrder)
5. The database refuses a type without a category: `canned_responses_scope_chk` (backend/internal/database/migrations/000012_canned_responses.up.sql:14). It also refuses a type that belongs to another category, through the composite foreign key `canned_responses_type_category_fk` on `(category_id, type_id)` to `types` (backend/internal/database/migrations/000013_type_category_consistency.up.sql:16). (src: backend/internal/database/cannedresponsestore/cannedresponsestore.go#isUnknownScopeViolation)
6. A foreign-key refusal of the category or the type is mapped to `ErrUnknownScope`, which the handler answers as `400 bad_request`. (src: backend/internal/database/cannedresponsestore/cannedresponsestore.go#Store.Create) (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminCreateCannedResponse)
7. A template is available for a ticket when it is global, or its category is the ticket's category and it has no type, or its type is the ticket's type. A type-scoped template is never available to a ticket that has no type. (src: backend/internal/domain/cannedresponse/cannedresponse.go#available)
8. The picker lists the available templates in sort order, then by name. Names are compared as Go strings, so the order is byte order and case-sensitive: an upper-case name sorts before a lower-case one. The admin list (`GET /admin/canned-responses`, `Service.List`) uses the same order. (src: backend/internal/domain/cannedresponse/service.go#Service.Available) (src: backend/internal/domain/cannedresponse/service.go#sortResponses) (src: backend/internal/domain/cannedresponse/service.go#Service.List)
9. Deleting a template is a hard delete. The row is removed. The body was copied into each reply when it was inserted, so no reply keeps a link to the template. (src: backend/internal/database/cannedresponsestore/cannedresponsestore.go#Store.Delete) (src: backend/queries/canned_responses.sql:17)
10. Deleting a category or a type removes the templates scoped to it, by `ON DELETE CASCADE` on both foreign keys (backend/internal/database/migrations/000012_canned_responses.up.sql:9). (spec: DESIGN.md, section "Canned Responses")
11. The four admin routes are in the admin router, so they need the administrator role and a session that has passed any second factor it owes and owes no password change (`RequireMFA`). They also check the `canned_responses` scope: a read for GET and a write for the others. A machine credential passes the role check with its owner's role. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#RequireMFA)
12. The picker route, `GET /tickets/{id}/canned-responses`, needs the administrator or staff role. A requester gets `403`. The route sits under the ticket router, so a machine credential also needs `tickets:read`, and the ticket must pass the per-ticket access check (`requireTicketAccess`), which runs before the role check. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess)
13. The body is stored as typed, after trimming. The service expands no placeholder and substitutes no variable. (src: backend/internal/domain/cannedresponse/service.go#Service.Create)
14. The canned-response code writes no audit entry and raises no event. (src: backend/internal/domain/cannedresponse/service.go#Service.Create) (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminCreateCannedResponse)

## Edge cases

1. A name or body that is blank after trimming is refused. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create)
2. A type-scoped template with no category is refused. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create)
3. A template scoped to a category that does not exist is answered `400` on create and on update. (test: backend/internal/server/admin_delete_unknown_test.go#TestAdminCannedResponse_UnknownScopeIs400)
4. A template whose type belongs to another category is refused by the database. (test: backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_TypeCategoryMismatch)
5. A type without a category is refused by the database check. (test: backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_ScopeCheckConstraint)
6. A `sort_order` outside the 32-bit range is refused. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create_SortOrderOutOfRange)
7. Deleting an unknown template answers `404`. (test: backend/internal/server/admin_delete_unknown_test.go#TestAdminDeleteCannedResponse_UnknownID)
8. A ticket in an unrelated category sees only the global templates. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available)
9. A ticket with no type does not see a type-scoped template. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available)
10. Deleting a category removes its scoped templates and keeps the global one. (test: backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_CascadeOnCategoryDelete)
11. The picker is in sort order, then by name. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available_SortedByOrderThenName)
12. Updating an unknown template answers `404`. No test pins this. > [!question] No test pins this. The code reloads the row after the update and returns `ErrNotFound` when it is missing (src: backend/internal/domain/cannedresponse/service.go#Service.Update).

## Flows

Inserting a template into a reply. The composer loads the picker for the ticket, filters it by name, and inserts the chosen body at the cursor.

```mermaid
sequenceDiagram
    participant S as Staff or administrator
    participant C as ReplyComposer
    participant API as GET /tickets/{id}/canned-responses
    participant D as cannedresponse.Service
    S->>C: opens Insert canned response
    C->>API: request the picker
    API->>D: Available(ticket category, ticket type)
    D-->>C: templates in sort order, then name
    S->>C: types a name filter, picks one
    C->>C: insert the body at the cursor (editor insertAtCursor)
```

Caption: The picker's request and the insert. (src: frontend/src/components/ticket/ReplyComposer.tsx#ReplyComposer) (src: backend/internal/server/handler_cannedresponses.go#Server.handleListTicketCannedResponses)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/admin/canned-responses` | adminListCannedResponses | Administrator. A machine credential needs `canned_responses:read` and an administrator owner. (src: docs/api/openapi.yaml#adminListCannedResponses) |
| POST | `/admin/canned-responses` | adminCreateCannedResponse | Administrator. Needs `canned_responses:write` for a machine credential. Answers `201`. (src: docs/api/openapi.yaml#adminCreateCannedResponse) |
| PATCH | `/admin/canned-responses/{id}` | adminUpdateCannedResponse | Administrator. Needs `canned_responses:write` for a machine credential. Answers `200`. (src: docs/api/openapi.yaml#adminUpdateCannedResponse) |
| DELETE | `/admin/canned-responses/{id}` | adminDeleteCannedResponse | Administrator. Needs `canned_responses:write` for a machine credential. Answers `204`, or `404` for an unknown id. (src: docs/api/openapi.yaml#adminDeleteCannedResponse) |
| GET | `/tickets/{id}/canned-responses` | listTicketCannedResponses | Administrator or staff. The capability cell `ticket.canned_responses` allows staff and administrators, and a machine credential whose owner is staff. A machine credential also needs `tickets:read`, and the ticket must pass the per-ticket access check. (src: docs/api/openapi.yaml#listTicketCannedResponses) (src: backend/internal/server/routes.go#Server.ticketRouter) |

Request fields for create and update: `name`, `body`, `category_id` (optional), `type_id` (optional), `sort_order`. Response fields: `id`, `name`, `body`, `category_id` and `type_id` (omitted when unset), `sort_order` and `created_at`. (src: backend/internal/server/handler_cannedresponses.go#cannedResponseBody) (src: backend/internal/domain/cannedresponse/cannedresponse.go#CannedResponse)

`PATCH` is a full replace, not a partial update. The handler builds the whole record from the body, so an omitted field takes its zero value: a `PATCH` without `name` or `body` is refused as `400 bad_request`; one without `category_id` makes the template global; a `type_id` sent without a `category_id` is refused as `400 bad_request`; and one without `sort_order` sets it to 0. A client that wants to change one field must send every field. (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminUpdateCannedResponse)

Errors: `400 bad_request` for a validation failure or an unknown scope, `400 invalid_id` for a bad id, `404 not_found` for an unknown id, `500 list_failed` or `delete_failed` for a store failure. (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminUpdateCannedResponse)

### MCP tools

No MCP tool twins this feature: no file under `backend/internal/mcp` mentions a canned response (a case-insensitive grep at the pinned sha finds none).

### UI

- `frontend/src/pages/admin/CannedResponsesPage.tsx`: Admin, Canned Responses. Lists the templates, and creates, edits and deletes them. The scope picker offers "Global (all categories)" and, under a category, "Whole category (all types)" or one type. A type is sent only when a category is chosen.
- `frontend/src/components/ticket/ReplyComposer.tsx`: the **Insert canned response** control and its picker. The picker filters by name (case-insensitive substring) and inserts the chosen body at the cursor through the editor's `insertAtCursor`.

![Canned responses admin page with the add form above a table of responses showing their scope and sort order](../../assets/screenshots/10-canned-responses-admin.png)

*Screen: canned responses, signed in as Alex Rivera (admin), main seed. Shot 10-canned-responses-admin.png, captured at 886631b18f9b.*

![Insert canned response menu open on a ticket reply, listing Acknowledgement and Laptop screen replacement scheduled](../../assets/screenshots/11-canned-response-picker.png)

*Screen: canned response picker, signed in as Jordan Blake (staff), main seed. Shot 11-canned-response-picker.png, captured at 886631b18f9b.*

## Configuration

None. No settings key and no environment variable read by this feature.

## Events and audit

Events raised: none. Audit entries written: none. (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminDeleteCannedResponse) > [!question] DESIGN does not say whether template changes are audited. The code audits none of them, and the data note records the same gap. The owner should decide.

## Security notes

- Only administrators define templates, so a template is trusted content. A non-admin role cannot change a template, and the route check refuses it. (spec: DESIGN.md, section "Canned Responses")
- A template body enters the reply as typed text, and no control specific to templates applies to it. The reply's own rules apply.
- The picker route is closed to requesters, so a requester cannot list templates the staff use. (src: backend/internal/server/routes.go#Server.ticketRouter)

## Tests that pin it

- `backend/internal/domain/cannedresponse/service_test.go#TestService_Create`: blank name, blank body and type without category.
- `backend/internal/domain/cannedresponse/service_test.go#TestService_Available`: the scope rules for global, category and type.
- `backend/internal/domain/cannedresponse/service_test.go#TestService_Available_SortedByOrderThenName`: the picker's order.
- `backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_TypeCategoryMismatch`: the composite foreign key.
- `backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_CascadeOnCategoryDelete`: cascade on category delete.
- `backend/internal/server/admin_delete_unknown_test.go#TestAdminCannedResponse_UnknownScopeIs400`: `400` for an unknown category, an unknown type and a type from another category, on create and update.
- `backend/internal/server/admin_delete_unknown_test.go#TestAdminDeleteCannedResponse_UnknownID`: `404` for an unknown id.


## Rebuild checklist

- [ ] C1 table listed and linked: `canned_responses`.
- [ ] C2 routes listed with operationId and capability cell (see REST).
- [ ] C3 no MCP twin (stated).
- [ ] C4 no settings key or environment variable (stated).
- [ ] C5 rules 1 to 14 and edge cases 1 to 12 numbered and cited.
- [ ] C6 no events and no audit entries (stated).
- [ ] C7 UI pages and components named.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: none. The admin-only rule rests on the role check and on DESIGN's deferred custom-roles work.
- [ ] C10 open questions flagged below.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: a rebuilder can reproduce the picker's rule (rule 7) and the three scope errors (edge cases 3 to 5) from this note alone.

## Open questions

> [!question] Template changes are not audited. DESIGN is silent on it.

> [!question] DESIGN says the body is spliced into the reply textarea and appended to the end when the reply is empty. The code inserts through the markdown editor's `insertAtCursor`. The empty-reply case was not checked.

> [!question] Per-user or per-group permission to manage templates is deferred to v3 (spec: DESIGN.md, section "Canned Responses"). Until then, a key owned by an administrator with `canned_responses:write` can manage templates, which the DESIGN text does not mention. The owner should confirm that is intended.

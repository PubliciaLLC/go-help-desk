---
title: Canned responses
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/cannedresponse/**
  - backend/internal/database/cannedresponsestore/cannedresponsestore.go
  - backend/internal/server/handler_cannedresponses.go
  - backend/queries/canned_responses.sql
  - frontend/src/pages/admin/CannedResponsesPage.tsx
  - frontend/src/components/ticket/ReplyComposer.tsx
  - frontend/src/components/editor/MarkdownEditor.tsx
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
[[data-instance-and-misc#canned_responses]]. The package is mapped in [[pkg-cannedresponse]].

## Scope

In: the template record and its scope; who may define templates and who may insert them; the
picker's filter and order; the validation of a template; the answers each route gives; the UI that
manages and inserts them.

Out: the reply itself and its rules (the reply is an ordinary reply once the body is in it; see
[[ticket-lifecycle]] and [[text-formatting]]); the category and type tree a scope points at
([[cti-classification]]); who is mailed a public reply, including the copy recipients on the
ticket ([[copy-recipients]]); how the capability table and the parity matrix are built
([[capability-table]], [[parity-matrix]]); the MCP surface, which has no canned-response tool.

## Concepts

- **Template**: one row of `canned_responses`. See [[glossary#Canned response]].
- **Scope**: global (no category), category (whole category, any type), or category and type. A
  type is never set without its category.
- **Picker**: the list the reply composer shows for one ticket. It holds the templates whose scope
  matches the ticket's category and type.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `canned_responses` | Reads and writes every column: `id`, `name`, `body`, `category_id`, `type_id`, `sort_order`, `created_at`. `created_at` is set by the database and no statement changes it afterwards. | [[data-instance-and-misc#canned_responses]] |
| `categories`, `types` | Read by the foreign keys only. A deleted category or type removes the templates scoped to it. | [[data-catalogue-and-groups]] |

Database shape a rebuilder needs: `id uuid` primary key; `name text not null`; `body text not null`;
`category_id uuid` and `type_id uuid`, both nullable, each a foreign key with `ON DELETE CASCADE`;
`sort_order integer not null default 0`; `created_at timestamptz not null default now()`; the CHECK
`canned_responses_scope_chk` (`type_id IS NULL OR category_id IS NOT NULL`); a non-unique index
`canned_responses_scope_idx` on `(category_id, type_id)`; and, from migration 000013, the composite
foreign key `canned_responses_type_category_fk` on `(category_id, type_id)` to `types (category_id, id)`.
There is no unique constraint, so two templates may share a name. (src: backend/internal/database/migrations/000012_canned_responses.up.sql:5) (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:16)

## Rules

1. A template has an id, a name, a body, an optional category, an optional type, a sort order and a creation time. (src: backend/internal/domain/cannedresponse/cannedresponse.go#CannedResponse) (spec: DESIGN.md, section "Canned Responses")
2. `Service.Create` and `Service.Update` trim leading and trailing white space from the name and the body (`strings.TrimSpace`), then check them in this order and stop at the first failure: a blank name (`name is required: validation failed`), a blank body (`body is required: validation failed`), a NUL character in the name (`name must not contain a NUL character: validation failed`), a NUL character in the body (`body must not contain a NUL character: validation failed`), a type without a category (`type scope requires a category: validation failed`), and a `sort_order` outside the 32-bit range (`sort_order out of range: validation failed`). Each is `ErrValidation`. The NUL check exists because Postgres cannot store the character. (src: backend/internal/domain/cannedresponse/service.go#checkText) (src: backend/internal/domain/cannedresponse/service.go#Service.Create) (src: backend/internal/domain/cannedresponse/service.go#Service.Update) (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create_TrimsWhitespace) (test: backend/internal/domain/cannedresponse/nul_text_test.go#TestService_NULInNameOrBodyIsErrValidation)
3. A type without a category is refused as a validation error before the database is asked. (src: backend/internal/domain/cannedresponse/service.go#validateScope)
4. `sort_order` must lie between -2147483648 and 2147483647 inclusive. A negative value is allowed. (src: backend/internal/domain/cannedresponse/service.go#validateSortOrder) (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create_SortOrderOutOfRange)
5. Neither the service nor the database limits the length of a name or a body. The only bound is the request body cap of 1 MiB (`maxJSONBody`), which answers `413 request_too_large`. (src: backend/internal/server/respond.go#maxJSONBody) (src: backend/internal/database/migrations/000012_canned_responses.up.sql:7) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
6. The body is stored as typed, after trimming. The service expands no placeholder and substitutes no variable. (src: backend/internal/domain/cannedresponse/service.go#Service.Create) (spec: DESIGN.md, section "Canned Responses")
7. The database refuses a type without a category: `canned_responses_scope_chk` (backend/internal/database/migrations/000012_canned_responses.up.sql:14). It also refuses a type that belongs to another category, through the composite foreign key `canned_responses_type_category_fk` on `(category_id, type_id)` to `types` (backend/internal/database/migrations/000013_type_category_consistency.up.sql:16). With `type_id` NULL the composite key is not checked (the default `MATCH SIMPLE`). (src: backend/internal/database/cannedresponsestore/cannedresponsestore.go#isUnknownScopeViolation)
8. `Store.Create` and `Store.Update` turn a foreign-key refusal (SQLSTATE `23503`) on one of the constraints `canned_responses_category_id_fkey`, `canned_responses_type_id_fkey` or `canned_responses_type_category_fk` into `ErrUnknownScope`. The test is on the typed Postgres error and its constraint name, never on message text. The service wraps it (`creating canned response: unknown category or type`, or `updating canned response: unknown category or type`) and the handler answers `400 bad_request` with that text. (src: backend/internal/database/cannedresponsestore/cannedresponsestore.go#Store.Create) (src: backend/internal/database/cannedresponsestore/cannedresponsestore.go#Store.Update) (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminCreateCannedResponse) (test: backend/internal/database/cannedresponsestore/cannedresponsestore_test.go#TestCreateAndUpdate_UnknownScopeIsErrUnknownScope)
9. `Service.Create` and `Service.Update` write the row and then read it back. The caller gets the stored row, so `created_at` is the database's value. `Create` answers `201` and `Update` answers `200`. (src: backend/internal/domain/cannedresponse/service.go#Service.Create) (src: backend/internal/domain/cannedresponse/service.go#Service.Update) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
10. An update replaces `name`, `body`, `category_id`, `type_id` and `sort_order` in one statement and leaves `id` and `created_at` alone. (src: backend/queries/canned_responses.sql:13)
11. An update of an id that names no row changes nothing in SQL and succeeds there. `Service.Update` then reads the row, finds none and returns `ErrNotFound`, which `handleError` answers as `404 not_found` with the text `reloading canned response after update: canned response not found: <id>`. A scope or validation refusal comes first, so an unknown id with a bad body is `400`. (src: backend/internal/domain/cannedresponse/service.go#Service.Update) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/server_test.go#TestAdminUpdateCannedResponse_NotFound) The test pins the `404`, not the text.
12. Deleting a template is a hard delete. `DeleteCannedResponse` reports the number of rows removed, and `Store.Delete` turns zero into `ErrNotFound`, answered `404 not_found`. The body was copied into each reply when it was inserted, so no reply keeps a link to the template. (src: backend/internal/database/cannedresponsestore/cannedresponsestore.go#Store.Delete) (src: backend/queries/canned_responses.sql:18) (spec: DESIGN.md, section "Canned Responses") (test: backend/internal/database/cannedresponsestore/cannedresponsestore_test.go#TestDelete_UnknownIDIsNotFound) (test: backend/internal/database/cannedresponsestore/cannedresponsestore_test.go#TestDelete_RemovesTheRow)
13. Deleting a category removes the templates scoped to it, and deleting a type removes the templates scoped to that type, by `ON DELETE CASCADE` on both foreign keys (backend/internal/database/migrations/000012_canned_responses.up.sql:9). Archiving a category or type is an update of its row (`active = false`), so it removes nothing. (src: backend/queries/categories.sql:13) (src: backend/queries/categories.sql:74) (spec: DESIGN.md, section "Canned Responses") (test: backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_CascadeOnCategoryDelete) (test: backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_CascadeOnTypeDelete)
14. A template is available for a ticket when it is global, or its category is the ticket's category and it has no type, or its type is the ticket's type. A type-scoped template is never available to a ticket that has no type. (src: backend/internal/domain/cannedresponse/cannedresponse.go#available) (spec: DESIGN.md, section "Canned Responses") (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available)
15. `Service.Available` reads every template and filters in Go with `available`; the filter is not a SQL predicate. (src: backend/internal/domain/cannedresponse/service.go#Service.Available)
16. The picker lists the available templates in sort order, then by name. `sortResponses` compares names as Go strings, so the order is byte order and case-sensitive: an upper-case name sorts before a lower-case one. The admin list (`GET /admin/canned-responses`, `Service.List`) uses the same order, and it replaces the order the SQL gave (`ORDER BY sort_order, name`, in the database's collation). `sort.Slice` is not stable, so two templates with the same sort order and the same name may come back in either order. (src: backend/internal/domain/cannedresponse/service.go#Service.Available) (src: backend/internal/domain/cannedresponse/service.go#sortResponses) (src: backend/internal/domain/cannedresponse/service.go#Service.List) (src: backend/queries/canned_responses.sql:10) (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available_SortedByOrderThenName)
17. The four admin routes sit in the admin router, which asks for the administrator role (`RequireRole`) and then a session that has passed any second factor it owes and owes no password change (`RequireMFA`). The group then checks the `canned_responses` scope with `RequireResource`: `read` for GET and `write` for POST, PATCH and DELETE, and a write scope implies the read scope. A session carries no scopes and is not scoped. None of the four admin routes, nor the picker, asks for a fresh proof (`RequireRecentAuth`). (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#RequireRole) (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/auth.go#RequireResource) (src: backend/internal/domain/auth/scope.go#Allows) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
18. A machine credential reaches the admin routes only as an API key owned by an administrator and carrying `canned_responses:read` or `canned_responses:write`. An API key acts at its owner's role. An OAuth client acts as its service user, whose role is staff or requester and never administrator, so the admin routes answer an OAuth client `403 forbidden`. A staff key and a requester answer `403 forbidden` too. (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix)
19. The picker route is `GET /tickets/{id}/canned-responses`, where `{id}` is the ticket's UUID or its tracking number. The ticket router runs `RequireRole` (administrator, staff or user), `RequireMFA`, `RequireResource` for `tickets` (a machine credential needs `tickets:read`, or `tickets:write`, which implies it), and builds the viewer. `requireTicketAccess` then resolves the ticket and refuses a caller who may not see it with `404 not_found`, the same answer as a ticket that does not exist. Only after that does the route's own `RequireRole(administrator, staff)` run, so a requester who can see the ticket gets `403 forbidden` and one who cannot gets `404`. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/handler_ticket_access_test.go#TestTicketSubtree_RefusesAnUnrelatedReportingUser) (test: backend/internal/server/handler_ticket_routes_trackingnumber_test.go#TestTicketRoutes_AcceptTrackingNumbersEverywhere)
20. A copy recipient reaches a ticket as a requester: `requireTicketAccess` replaces the actor's role with the requester role for the rest of the request. A copy recipient, and a staff member who holds the ticket only as a copy, therefore get `403 forbidden` from the picker while their copy reaches the ticket (for a staff member, only while scope is enforced: with it off, staff see the ticket as staff and get `200`). A copy reaches a ticket when copies are on and the guest position lets it: with the position Guest submission it reaches every ticket, with Copy recipients only it reaches an account holder's tickets and not a guest's, and with the position Off, or with copies off, it reaches none. Otherwise the caller has no access to the ticket and gets `404`, as does any caller with no access. (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/domain/viewer/viewer.go#CopyReach) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
21. For the picker an API key acts at its owner's role and needs `tickets:read` or `tickets:write`; a key that carries only `canned_responses:*` scopes answers `403 insufficient_scope`. An OAuth client whose service user is staff and which holds `tickets:read` reaches the picker; one whose service user is a requester answers `403 forbidden`. (src: backend/internal/middleware/auth.go#RequireScope) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
22. The capability table row `ticket.canned_responses` lets staff and administrators in and refuses an anonymous caller, a guest, a requester and a copy recipient; it names no MCP tool. `capability.RouteCaps` maps the picker route to that row, and the parity matrix holds the router to it. (src: backend/internal/domain/capability/caps.go#TicketCannedResponses) (src: backend/internal/domain/capability/routes.go#RouteCaps) (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix)
23. Both lists answer a bare JSON array and never `null`: the store and `Service.Available` build their slices with `make`. A template's `category_id` and `type_id` are omitted when unset, not sent as `null`. (src: backend/internal/domain/cannedresponse/cannedresponse.go#CannedResponse) (src: backend/internal/domain/cannedresponse/service.go#Service.Available) (test: backend/internal/server/listshape_test.go#TestListEndpointsReturnEmptyArrayNotNull)
24. The canned-response code writes no audit entry and raises no event. Neither the service, the store nor the handlers call the audit store or the event outbox. (src: backend/internal/domain/cannedresponse/service.go#Service.Create) (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminCreateCannedResponse)

    > [!question] No test pins this.

## Edge cases

1. A name or body that is blank after trimming is refused, and the handler answers `400 bad_request`. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create)
2. A type-scoped template with no category is refused by the service. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create)
3. A template scoped to a category that does not exist, to a type that does not exist, or to a type of another category is answered `400` on create and on update. (test: backend/internal/server/admin_delete_unknown_test.go#TestAdminCannedResponse_UnknownScopeIs400)
4. A template whose type belongs to another category is refused by the database. (test: backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_TypeCategoryMismatch)
5. A type without a category is refused by the database check when the service is bypassed. (test: backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_ScopeCheckConstraint)
6. A `sort_order` outside the 32-bit range is refused. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create_SortOrderOutOfRange)
7. A NUL in the name or the body is `ErrValidation` on create and on update, and `400 bad_request` over REST with no SQL named and no ERROR log line. (test: backend/internal/domain/cannedresponse/nul_text_test.go#TestService_NULInNameOrBodyIsErrValidation) (test: backend/internal/server/handler_admin_nul_test.go#TestAdminWrites_ANULIsABadRequest)
8. Deleting an unknown template answers `404`. (test: backend/internal/server/admin_delete_unknown_test.go#TestAdminDeleteCannedResponse_UnknownID)
9. A ticket in an unrelated category sees only the global templates. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available)
10. A ticket with no type does not see a type-scoped template. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available)
11. Deleting a category removes its scoped templates and keeps the global one; deleting only a type removes the type-scoped templates and keeps the category-scoped one. (test: backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_CascadeOnCategoryDelete) (test: backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_CascadeOnTypeDelete)
12. The picker is in sort order, then by name. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available_SortedByOrderThenName)
13. A caller who is neither staff nor administrator, a requester who can see the ticket, answers `403`; a caller who cannot see the ticket answers `404`; a half-signed-in session answers `403 mfa_required`; no credential answers `401`. (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
14. Updating an unknown template answers `404 not_found`. (test: backend/internal/server/server_test.go#TestAdminUpdateCannedResponse_NotFound)
15. `PATCH` with an invalid body for an id that does not exist answers `400`, not `404`, because validation runs before the existence check. (src: backend/internal/domain/cannedresponse/service.go#Service.Update)

    > [!question] No test pins this.
16. `PATCH` and `DELETE` with an id that is not a UUID answer `400 invalid_id` with the message `invalid canned response id`, before the body is read. (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminUpdateCannedResponse)

    > [!question] No test pins this.
17. A `PATCH` that leaves out `category_id`, `type_id` or `sort_order` resets that field (global, no type, 0). (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminUpdateCannedResponse)

    > [!question] No test pins this.
18. A request body with a field the operation does not declare is `400 unknown_field`, a body that is not `application/json` is `415 unsupported_media_type`, and a body over 1 MiB is `413 request_too_large`. These come from the shared JSON reader, not from this feature. (src: backend/internal/server/respond.go#decodeJSON) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
19. Two templates with the same sort order and the same name are both kept and listed in an unspecified order. (src: backend/internal/domain/cannedresponse/service.go#sortResponses)

    > [!question] No test pins this.

## Flows

Inserting a template into a reply. The composer loads the picker for the ticket, filters it by name, and inserts the chosen body at the caret.

```mermaid
sequenceDiagram
    participant S as Staff or administrator
    participant C as ReplyComposer
    participant G as Ticket router gates
    participant API as handleListTicketCannedResponses
    participant D as cannedresponse.Service
    S->>C: opens the ticket page
    C->>G: GET /tickets/{id}/canned-responses
    G->>G: role, MFA, tickets scope, ticket access (404 if not visible)
    G->>G: route role check (403 for a requester or a copy)
    G->>API: allowed
    API->>D: Available(ticket category, ticket type)
    D-->>C: templates in sort order, then name
    S->>C: opens Insert canned response, types a name filter, picks one
    C->>C: editor insertAtCursor(body)
```

Caption: The picker's request, its gates in the order the router applies them, and the insert. (src: frontend/src/components/ticket/ReplyComposer.tsx#ReplyComposer) (src: backend/internal/server/handler_cannedresponses.go#Server.handleListTicketCannedResponses) (src: backend/internal/server/routes.go#Server.ticketRouter)

Writing a template. The service validates, the store writes, and the service reads the row back.

```mermaid
sequenceDiagram
    participant A as Administrator
    participant H as handleAdmin*CannedResponse
    participant D as cannedresponse.Service
    participant DB as canned_responses
    A->>H: POST /admin/canned-responses or PATCH /admin/canned-responses/{id}
    H->>H: id (PATCH), then JSON body
    H->>D: Create / Update
    D->>D: trim, checkText, validateScope, validateSortOrder
    D->>DB: INSERT or UPDATE
    DB-->>D: foreign key refusal becomes ErrUnknownScope (400)
    D->>DB: read the row back
    DB-->>D: the row (ErrNotFound on update of an unknown id: 404)
    D-->>A: 201 or 200 with the row
```

Caption: The write path of a template. (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminUpdateCannedResponse) (src: backend/internal/domain/cannedresponse/service.go#Service.Update)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/admin/canned-responses` | adminListCannedResponses | Administrator session, or an API key owned by an administrator with `canned_responses:read`. Answers `200` with a bare array. (src: docs/api/openapi.yaml#adminListCannedResponses) |
| POST | `/admin/canned-responses` | adminCreateCannedResponse | Administrator session, or such a key with `canned_responses:write`. Answers `201`. (src: docs/api/openapi.yaml#adminCreateCannedResponse) |
| PATCH | `/admin/canned-responses/{id}` | adminUpdateCannedResponse | The same as POST. Answers `200`. (src: docs/api/openapi.yaml#adminUpdateCannedResponse) |
| DELETE | `/admin/canned-responses/{id}` | adminDeleteCannedResponse | The same as POST. Answers `204` with no body, or `404` for an unknown id. (src: docs/api/openapi.yaml#adminDeleteCannedResponse) |
| GET | `/tickets/{id}/canned-responses` | listTicketCannedResponses | Administrator or staff, through the capability cell `ticket.canned_responses`. A session needs no scope. A machine credential needs `tickets:read` (or `tickets:write`), and its owner or service user must be staff or administrator. The ticket must pass the per-ticket access check. (src: docs/api/openapi.yaml#listTicketCannedResponses) (src: backend/internal/server/routes.go#Server.ticketRouter) |

Request fields for create and update: `name`, `body`, `category_id` (optional), `type_id` (optional), `sort_order` (optional, an integer). A field the handler does not declare is refused (edge case 18). Response fields: `id`, `name`, `body`, `category_id` and `type_id` (omitted when unset), `sort_order` and `created_at`. (src: backend/internal/server/handler_cannedresponses.go#cannedResponseBody) (src: backend/internal/domain/cannedresponse/cannedresponse.go#CannedResponse)

`PATCH` is a full replace, not a partial update. The handler builds the whole record from the body, so an omitted field takes its zero value: a `PATCH` without `name` or `body` is refused as `400 bad_request`; one without `category_id` makes the template global; a `type_id` sent without a `category_id` is refused as `400 bad_request`; and one without `sort_order` sets it to 0. A client that wants to change one field must send every field. The handler's order is: the id (`400 invalid_id`), the JSON body, the service's validation (`400 bad_request`), the write (`400 bad_request` for an unknown scope), and the read-back (`404 not_found`). (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminUpdateCannedResponse)

Errors the handlers write: `400 bad_request` for a validation failure or an unknown scope, `400 invalid_id` for a bad id on `PATCH` and `DELETE`, `404 not_found` for an unknown id, `500 list_failed` for a failed read of either list and `500 delete_failed` for a failed delete other than not-found (each logs the error at ERROR level and answers the fixed message `an internal error occurred`, so no store text reaches the client), and, for a failed create or update that is not a validation or scope refusal, `handleError`'s `500 internal_error` with the same message (the error is logged). The picker's ticket lookup failing is answered by `handleError`. (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminListCannedResponses) (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminDeleteCannedResponse) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/store_error_text_test.go#TestStoreFailure_DoesNotLeakDriverText)

### MCP tools

No MCP tool twins this feature: no file under `backend/internal/mcp` mentions a canned response (a case-insensitive search at the verified commit finds none), and the capability row declares no tool. (src: backend/internal/domain/capability/caps.go#TicketCannedResponses)

### UI

- `frontend/src/pages/admin/CannedResponsesPage.tsx`: Admin, Canned Responses, route `/admin/canned-responses`, behind `requireAdmin`, a tab of the Tickets hub beside Categories, Statuses, Tags, Custom Fields and Routing (the hub list is `ADMIN_HUBS`). It shows an "Add new canned response" button above a table; the button opens the "Add canned response" form (name, sort order, body, category, type) in place, and the form is closed until it is pressed (#871). The table with the columns Name, Body, Scope and Sort order and an Actions column (Edit, Delete). The table is the server's order; the page does not sort. The body column is cut to 80 characters with the whole body in the `title`. The scope column reads "Global", the category name, or "Category > Type". The scope picker offers "Global (all categories)" and, under a category, "Whole category (all types)" or one type; the type control is disabled until a category is chosen, and changing the category clears the type. A type is sent only when a category is chosen. Add and Save are disabled while the trimmed name is empty; a blank body is therefore refused by the server and its message is shown under the form. The page sends the body untrimmed (the server trims) and sends the sort order as `Number(value) || 0`. Delete asks for confirmation ("Delete canned response ..."), and a failed delete shows no message. (src: frontend/src/pages/admin/CannedResponsesPage.tsx#CannedResponsesPage) (src: frontend/src/router.tsx#adminCannedResponsesRoute) (src: frontend/src/lib/adminNav.tsx#ADMIN_HUBS)
- `frontend/src/components/ticket/ReplyComposer.tsx`: the **Insert canned response** control and its picker, shown only when `isStaffOrAdmin` is true. The ticket page passes `isStaffOrAdmin` false for a staff member who holds the ticket only as a copy recipient (the server refuses the picker to them too, rule 20) and for a requester. The picker is requested only for staff and administrators (`enabled: isStaffOrAdmin`). It filters by name (case-insensitive substring), shows the name and a one-line body preview, says "No canned responses available for this ticket." when the list is empty and "No matches" when the filter matches none, and closes on Escape or a click outside. It shows on a closed ticket as well, because staff keep the composer there. Choosing a template calls the editor's `insertAtCursor` with the body and closes the picker. The composer sends the finished reply with an `Idempotency-Key` header: one key per unchanged reply (ticket, body, internal flag and notify flag), kept across a resubmit after a failure and renewed after a success, so a double click does not post the reply twice. A failed send shows its message under the composer through `saveError`: the server's own message, except that an `outcome_unknown` answer reads "We could not confirm this was saved. Try again: it will not be sent twice." (The server side of that header is outside this chapter.) (src: frontend/src/components/ticket/ReplyComposer.tsx#ReplyComposer) (src: frontend/src/lib/idempotencyKey.ts#useIdempotencyKey) (src: frontend/src/lib/idempotencyKey.ts#saveError) (test: frontend/src/components/ticket/ReplyComposer.test.tsx#"sees the reply box and attachments, but not staff-only controls") (test: frontend/src/pages/ticket-detail-copy.test.tsx#"gets the copy\'s page, with no staff controls")
- `frontend/src/components/editor/MarkdownEditor.tsx`: `insertAtCursor`. In the plain editor it splices the body into the textarea at the caret, replacing a selection, and puts the caret after it. In the rich editor it inserts the body as Markdown at the caret. If neither editor is mounted yet it sets the value to the body when the value is empty and otherwise appends the body after a blank line. (src: frontend/src/components/editor/MarkdownEditor.tsx#MarkdownEditor) (test: frontend/src/components/ticket/ReplyComposer.editor.test.tsx#"in the plain editor a canned response lands at the caret, which ends after it") (test: frontend/src/components/ticket/ReplyComposer.editor.test.tsx#"in the plain editor a selection is replaced by the canned response") (test: frontend/src/components/ticket/ReplyComposer.editor.test.tsx#"in the rich editor a canned response is formatted and reaches the form value")
- The composer shows a note under a public reply that mails ("1 person is copied on this ticket and will be emailed this reply." or "N people are copied ..."), so a staff member who inserts a template into a public reply sees that the copies get it. The note is absent for an internal note, when the customer email is unticked, with no copies, and for a requester. Who is mailed is in [[copy-recipients]]. (src: frontend/src/components/ticket/ReplyComposer.tsx#ReplyComposer) (test: frontend/src/components/ticket/ReplyComposer.copies.test.tsx#"says how many people will be emailed a public reply")

> [!question] DESIGN says of a template, "**Body**: plain text, inserted verbatim into the reply" and "Selecting a response splices its body into the reply textarea at the cursor position (appended to the end when empty). The inserted text is fully editable before the reply is sent." and, in "Ticket text formatting", "Notes and resolution notes, canned responses and settings are not descriptions or replies: they stay plain text." The code comment on the composer's insert says "At the caret, as the textarea always did; the editor decides how (see MarkdownEditor's insertAtCursor)." and the editor's handle says "Puts Markdown at the caret, replacing a selection, and leaves the caret after it." The composer sends the reply with `format: 'markdown'` (src: frontend/src/api/tickets.ts#addReply), and in the rich editor a body of `Hello **there**` is shown formatted (the test "in the rich editor a canned response is formatted and reaches the form value").

![Canned responses admin page with an Add new canned response button above a table of responses showing their scope and sort order](../../assets/screenshots/10-canned-responses-admin.png)

*Screen: canned responses, signed in as Alex Rivera (admin), main seed. Shot 10-canned-responses-admin.png, captured at 7ca7e671078d.*

![Insert canned response menu open on a ticket reply, listing Acknowledgement and Laptop screen replacement scheduled](../../assets/screenshots/11-canned-response-picker.png)

*Screen: canned response picker, signed in as Jordan Blake (staff), main seed. Shot 11-canned-response-picker.png, captured at 7ca7e671078d.*

## Configuration

None. No settings key and no environment variable read by this feature. (src: backend/internal/domain/cannedresponse/service.go#Service)

## Events and audit

Events raised: none. Audit entries written: none (rule 24). A template change leaves no trace in the audit log: the change is not attributed, and neither is the credential used. (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminDeleteCannedResponse)

## Security notes

- Only administrators define templates, so a template is trusted content. A non-admin role cannot change a template, and the route check refuses it. A key owned by an administrator and carrying `canned_responses:write` can manage templates; the credential scope narrows what a key does and never grants more than its owner's role. (spec: DESIGN.md, section "Canned Responses") (src: backend/internal/middleware/auth.go#RequireScope)
- A template body enters the reply as typed text, and no control specific to templates applies to it. The reply's own rules apply, including the reply length limit, which answers `400 body_too_long`.
- The picker route is closed to requesters, to copy recipients and to guests, so none of them can list the templates the staff use. A requester, copy recipient or staff member without access to the ticket cannot tell from the picker whether the ticket exists: it answers `404` as for any ticket they cannot see. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess)
- A store failure does not leak. `list_failed` (the admin list and the picker) and `delete_failed` answer a fixed message, `an internal error occurred`, and the driver's text goes to the log only; the status and the code are unchanged. (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminListCannedResponses) (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminDeleteCannedResponse) (test: backend/internal/server/store_error_text_test.go#TestStoreFailure_DoesNotLeakDriverText)

## Tests that pin it

- `backend/internal/domain/cannedresponse/service_test.go#TestService_Create`: blank name, blank body and type without category.
- `backend/internal/domain/cannedresponse/service_test.go#TestService_Create_TrimsWhitespace` and `#TestService_Create_SortOrderOutOfRange`: trimming and the 32-bit bound.
- `backend/internal/domain/cannedresponse/service_test.go#TestService_Update` and `#TestService_Update_Invalid`: an update and its validation. `#TestService_Update_NotFound` asserts only that an error is returned, because its fake store returns a plain error, not `ErrNotFound`.
- `backend/internal/domain/cannedresponse/service_test.go#TestService_Available`: the scope rules for global, category and type.
- `backend/internal/domain/cannedresponse/service_test.go#TestService_Available_SortedByOrderThenName`: the picker's order.
- `backend/internal/domain/cannedresponse/nul_text_test.go#TestService_NULInNameOrBodyIsErrValidation`: NUL in the name or body on create and update.
- `backend/internal/database/cannedresponsestore_test.go#TestCannedResponseStore_TypeCategoryMismatch`: the composite foreign key. `#TestCannedResponseStore_ScopeCheckConstraint`: the CHECK. `#TestCannedResponseStore_CascadeOnCategoryDelete` and `#TestCannedResponseStore_CascadeOnTypeDelete`: the cascades. `#TestCannedResponseStore_List_Sorted`: the store's list order.
- `backend/internal/database/cannedresponsestore/cannedresponsestore_test.go#TestDelete_UnknownIDIsNotFound`, `#TestDelete_RemovesTheRow` and `#TestCreateAndUpdate_UnknownScopeIsErrUnknownScope`: not-found on delete and the three foreign keys recognised by name.
- `backend/internal/server/admin_delete_unknown_test.go#TestAdminCannedResponse_UnknownScopeIs400`: `400` for an unknown category, an unknown type and a type from another category, on create and update.
- `backend/internal/server/admin_delete_unknown_test.go#TestAdminDeleteCannedResponse_UnknownID`: `404` for an unknown id.
- `backend/internal/server/handler_admin_nul_test.go#TestAdminWrites_ANULIsABadRequest`: the four NUL rows for canned responses (create and patch, name and body) answer `400 bad_request`.
- `backend/internal/server/listshape_test.go#TestListEndpointsReturnEmptyArrayNotNull`: the admin list is `[]`, not `null`.
- `backend/internal/server/store_error_text_test.go#TestStoreFailure_DoesNotLeakDriverText`: the admin list, the picker and the delete answer `500` with none of the store's text.
- `backend/internal/server/parity_rest_test.go#TestParityMatrix_REST` with `backend/internal/server/testdata/parity/rest.golden`: the class of every caller's answer on all five routes and the keys of the success bodies.
- `backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix` with `backend/internal/server/route_policy_test.go`: the scopes each route asks of a key.
- `backend/internal/server/handler_ticket_access_test.go#TestTicketSubtree_RefusesAnUnrelatedReportingUser` and `backend/internal/server/handler_ticket_routes_trackingnumber_test.go#TestTicketRoutes_AcceptTrackingNumbersEverywhere`: `404` for an unreachable ticket and the tracking-number spelling on the picker.
- `frontend/src/components/ticket/ReplyComposer.editor.test.tsx`: the insert in the plain and the rich editor. `frontend/src/components/ticket/ReplyComposer.test.tsx` and `frontend/src/pages/ticket-detail-copy.test.tsx`: the control is absent for a requester and for a copy. `frontend/src/components/ticket/ReplyComposer.copies.test.tsx`: the composer's note about copies.

## Rebuild checklist

- [ ] C1 table listed and linked: `canned_responses` (with the CHECK, the three foreign keys and the index).
- [ ] C2 routes listed with operationId and capability cell (see REST), and the gate order of the picker (rule 19).
- [ ] C3 no MCP twin (stated).
- [ ] C4 no settings key and no environment variable (stated).
- [ ] C5 rules 1 to 24 and edge cases 1 to 19 numbered and cited.
- [ ] C6 no events and no audit entries (stated).
- [ ] C7 UI pages and components named.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: none. The admin-only rule rests on the role check and on DESIGN's deferred custom-roles work.
- [ ] C10 open questions listed below.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: a rebuilder can reproduce the picker's rule (rule 14), the validation order (rule 2), the three scope errors (edge cases 3 to 5) and the 400, 403, 404 answers of the picker (rule 19) from this note alone.

## Open questions

- Template changes are not audited. DESIGN does not say whether they should be, and the data note records the same gap.
- Until per-user or per-group permission to manage templates arrives (deferred to v3, spec: DESIGN.md, section "Canned Responses"), a key owned by an administrator with `canned_responses:write` can manage templates; the DESIGN text does not mention keys.
- The disagreement between DESIGN's "plain text, inserted verbatim" and the rich editor's Markdown insert is recorded in the callout under Interfaces.

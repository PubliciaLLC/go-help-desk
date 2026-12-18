---
title: Package cannedresponse
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/cannedresponse/**
design_sections:
  - Canned Responses
migrations: []
openapi_tags: []
aliases: [cannedresponse package]
---
# Package cannedresponse

`backend/internal/domain/cannedresponse`

## Responsibility

The package owns the canned response: a named reply template that staff insert into a ticket reply, with an optional category and type scope. It validates a response, filters the responses that match a ticket's category and type for the reply composer, and sorts them. It does not render templates, insert text, or check who may call it; the HTTP handlers and the route policy do that.

## Imports

- Allowed: the standard library and `github.com/google/uuid`. The package imports no other module package (`go list` at the pinned commit).
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. The persistence is the `Store` interface in this package, implemented by `backend/internal/database/cannedresponsestore` (layering rule in [[layering-and-dependencies]]).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `CannedResponse` | type | The record: ID, Name, Body, optional CategoryID and TypeID, SortOrder, CreatedAt. JSON field names are the snake_case names (src: backend/internal/domain/cannedresponse/cannedresponse.go#CannedResponse) |
| `CannedResponse.TypeID` | field | Set only together with CategoryID; the struct comment says so, and `validateScope` enforces it (src: backend/internal/domain/cannedresponse/cannedresponse.go#CannedResponse) |
| `available` | func | The picker filter. A response with no category is global. A category-scoped response matches a ticket in that category. A type-scoped response also needs the ticket's type to equal its TypeID (src: backend/internal/domain/cannedresponse/cannedresponse.go#available) |
| `Store` | interface | List, Get, Create, Update, Delete over `CannedResponse` (src: backend/internal/domain/cannedresponse/store.go#Store) |
| `Service` | type | Holds one `Store` (src: backend/internal/domain/cannedresponse/service.go#Service) |
| `NewService` | func | Returns a `Service` for a `Store` (src: backend/internal/domain/cannedresponse/service.go#NewService) |
| `checkText` | func | Refuses a blank name or body, and a NUL character in either, with `ErrValidation`; Create and Update both call it (src: backend/internal/domain/cannedresponse/service.go#checkText) |
| `Service.Create` | method | Trims name and body, rejects empty ones, a NUL in either, and a type without a category, rejects an out-of-range sort order, stores the row, and reloads it (src: backend/internal/domain/cannedresponse/service.go#Service.Create) |
| `Service.Update` | method | The same checks as Create, then stores the change and reloads the row (src: backend/internal/domain/cannedresponse/service.go#Service.Update) |
| `Service.Delete` | method | Calls the store's Delete. It does not check that the row exists first (src: backend/internal/domain/cannedresponse/service.go#Service.Delete) |
| `Service.Get` | method | Returns one response from the store (src: backend/internal/domain/cannedresponse/service.go#Service.Get) |
| `Service.List` | method | Returns every response, sorted (src: backend/internal/domain/cannedresponse/service.go#Service.List) |
| `Service.Available` | method | Lists every response, keeps those that `available` admits for the ticket's category and type, and sorts them (src: backend/internal/domain/cannedresponse/service.go#Service.Available) |
| `ErrValidation` | var | Wraps input failures from Create and Update (src: backend/internal/domain/cannedresponse/service.go#ErrValidation) |
| `ErrUnknownScope` | var | The category or type does not exist, or the type belongs to another category. The service never returns it; the store returns it (src: backend/internal/database/cannedresponsestore/cannedresponsestore.go#Store.Create) (src: backend/internal/domain/cannedresponse/service.go#ErrUnknownScope) |
| `ErrNotFound` | var | The response does not exist (src: backend/internal/domain/cannedresponse/service.go#ErrNotFound) |

## Rules

1. Create and Update trim leading and trailing whitespace from the name and the body, then reject an empty name or body with `ErrValidation`. The checks run in this order: name empty, body empty, NUL in name, NUL in body. (src: backend/internal/domain/cannedresponse/service.go#checkText) (src: backend/internal/domain/cannedresponse/service.go#Service.Create) (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create) (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create_TrimsWhitespace)
2. A type scope without a category is refused with `ErrValidation`. (src: backend/internal/domain/cannedresponse/service.go#validateScope) (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Update_Invalid)
3. The sort order must fit in a 32-bit signed integer, the width of the database column. Anything outside that range is refused with `ErrValidation`. (src: backend/internal/domain/cannedresponse/service.go#validateSortOrder) (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create_SortOrderOutOfRange)
4. The picker filter admits a global response for every ticket, a category response for tickets in its category, and a type response only for tickets in its category with the matching type. A ticket with no type never sees a type-scoped response. (src: backend/internal/domain/cannedresponse/cannedresponse.go#available) (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available)
5. Available and List return responses sorted by sort order, then by name. (src: backend/internal/domain/cannedresponse/service.go#sortResponses) (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available_SortedByOrderThenName)
6. Update writes the row, then reloads it. Because a SQL update that matches no row does not fail, the reload is how an unknown ID is reported: the store's Get returns `ErrNotFound`. (src: backend/internal/domain/cannedresponse/service.go#Service.Update) (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Update_NotFound)
7. A name or body that contains a NUL character is refused with `ErrValidation`, on create and on update, because Postgres cannot store the character; the handler answers 400 `bad_request`. (src: backend/internal/domain/cannedresponse/service.go#checkText) (test: backend/internal/domain/cannedresponse/nul_text_test.go#TestService_NULInNameOrBodyIsErrValidation)

## Edge cases

1. Delete of an unknown ID returns `ErrNotFound`. The service passes the call through, and the store reports the missing row. (src: backend/internal/database/cannedresponsestore/cannedresponsestore.go#Store.Delete) (test: backend/internal/database/cannedresponsestore/cannedresponsestore_test.go#TestDelete_UnknownIDIsNotFound) (the store test needs Postgres; this note does not run it)
2. A category or type ID that does not exist makes the store return `ErrUnknownScope`, from the foreign-key violation (SQLSTATE 23503). (src: backend/internal/database/cannedresponsestore/cannedresponsestore.go#Store.Create) (test: backend/internal/database/cannedresponsestore/cannedresponsestore_test.go#TestCreateAndUpdate_UnknownScopeIsErrUnknownScope) (the store test needs Postgres)
3. Create with a whitespace-only name returns an error before any store call. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create)

## Who calls it

- `backend/internal/server/handler_cannedresponses.go` answers 400 for `ErrValidation` and `ErrUnknownScope` on create and update. On delete, `ErrNotFound` goes to `handleError`, and any other error is 500 `delete_failed` with the generic message `an internal error occurred`; the list handlers answer 500 `list_failed` the same way, and the handlers log the real error instead of returning it (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminDeleteCannedResponse) (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminListCannedResponses).
- `backend/internal/server/server.go` holds the service (`Server.cannedResponses`) and `backend/internal/server/respond.go#handleError` maps `ErrNotFound` (src: backend/internal/server/respond.go#handleError).
- `backend/cmd/server/main.go` builds the service from `cannedresponsestore` and passes it to `server.New`.
- `backend/internal/database/cannedresponsestore/cannedresponsestore.go` implements `Store`.

## Tests

- `backend/internal/domain/cannedresponse/service_test.go`: table-driven tests of create validation (`TestService_Create`), trimming, sort order, update validation, the picker filter and sort order. These are DB-free.
- `backend/internal/domain/cannedresponse/nul_text_test.go`: `TestService_NULInNameOrBodyIsErrValidation` (NUL in the name or the body, on create and on update). DB-free.
- `backend/internal/database/cannedresponsestore/cannedresponsestore_test.go`: `TestDelete_UnknownIDIsNotFound`, `TestDelete_RemovesTheRow` and `TestCreateAndUpdate_UnknownScopeIsErrUnknownScope`. These need Postgres.

## Chapters it serves

- [[canned-responses]]: the feature, its routes and the reply-composer picker.
- [[data-instance-and-misc]] (the `canned_responses` table) holds the storage.
- [[ticket-model-and-statuses]] and [[ticket-lifecycle]] for the ticket category and type that the picker reads.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] `Service.Update` returns `ErrNotFound` only through the store's reload. The service comment says so, and `TestService_Update_NotFound` asserts only that an error is returned, not which one. Confirm that this is the intended contract before a rebuild relies on the sentinel.

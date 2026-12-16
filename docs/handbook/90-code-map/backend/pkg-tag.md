---
title: "Package tag"
type: package
area: code-map
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/domain/tag/**
design_sections:
  - Tags
migrations: []
openapi_tags: []
aliases: [tag package]
---
# Package tag

`backend/internal/domain/tag`

## Responsibility

The package owns ticket tags: a label with a globally unique, lower-case name that staff attach to tickets. It creates a tag on first use, soft-deletes and restores tags, lists and searches them, and attaches or detaches them from a ticket. It does not decide who may do these things; the server checks the capability before it calls the service.

**Spec:** `DESIGN.md`, section "Tags". The feature chapter is [[tags]]. DESIGN.md wins on conflict.

## Imports

- Allowed: the standard library (`context`, `errors`, `fmt`, `strings`, `time`) and `github.com/google/uuid`.
- Forbidden: the database and the server. The store is an interface (`Store`) that `internal/database/tagstore` implements.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Tag` | type | ID, name, created time, and `DeletedAt` (omitted from JSON when nil). (src: backend/internal/domain/tag/tag.go#Tag) |
| `ErrValidation` | var | The name is empty, only blanks, or holds a NUL character; a search prefix with a NUL gets it too. The handler answers 400. (src: backend/internal/domain/tag/tag.go#ErrValidation) |
| `ErrNotFound` | var | No tag has the ID. (src: backend/internal/domain/tag/service.go#ErrNotFound) |
| `ErrDeleted` | var | A tag with the name exists and is soft-deleted. Only an administrator may restore it. (src: backend/internal/domain/tag/service.go#ErrDeleted) |
| `Store` | interface | `ListActive`, `ListAll`, `Search`, `GetByName`, `Create`, `SoftDelete`, `Restore`, and the ticket-link methods. (src: backend/internal/domain/tag/store.go#Store) |
| `Service` | type | Holds the store. (src: backend/internal/domain/tag/service.go#Service) |
| `NewService` | func | Builds a `Service` on a store. (src: backend/internal/domain/tag/service.go#NewService) |
| `Service.Resolve` | method | Finds a tag by its trimmed, lower-cased name, and creates it only when the lookup answers `ErrNotFound`. (src: backend/internal/domain/tag/service.go#Service.Resolve) |
| `Service.AddToTicket` | method | Resolves the name, then links the tag to the ticket. (src: backend/internal/domain/tag/service.go#Service.AddToTicket) |
| `Service.Search` | method | Lists active tags whose name starts with a prefix. (src: backend/internal/domain/tag/service.go#Service.Search) |
| `Service.Delete`, `Service.Restore` | methods | Soft-delete and restore a tag by ID. (src: backend/internal/domain/tag/service.go#Service.Delete) (src: backend/internal/domain/tag/service.go#Service.Restore) |
| `Service.ListActive`, `Service.ListAll`, `Service.ListForTicket`, `Service.RemoveFromTicket` | methods | List and unlink. (src: backend/internal/domain/tag/service.go#Service.ListActive) (src: backend/internal/domain/tag/service.go#Service.RemoveFromTicket) |

## Who calls it

- `cmd/server/main.go` (`run`) calls `tag.NewService(tagStore)`. (src: backend/cmd/server/main.go#run)
- `internal/server` holds the service as `Server.tags` and its handlers call it. (src: backend/internal/server/server.go#Server)
- `internal/database/tagstore` implements `Store`; see [[pkg-database-stores]].

## Rules

1. `Resolve` refuses a name that holds a NUL character with `ErrValidation` before it asks the store, then trims the name and lower-cases it before any lookup or create. (src: backend/internal/domain/tag/service.go#Service.Resolve) (test: backend/internal/domain/tag/service_test.go#TestResolve_ANULNameIsErrValidation)
2. `Resolve` rejects an empty name after trimming with `ErrValidation`, and makes no store call. (src: backend/internal/domain/tag/service.go#Service.Resolve) (test: backend/internal/domain/tag/service_test.go#TestResolve_EmptyNameIsErrValidation)
3. `Resolve` calls `Create` only when `GetByName` returns an error that satisfies `errors.Is(err, ErrNotFound)`. Any other lookup error is returned unchanged and nothing is created. (src: backend/internal/domain/tag/service.go#Service.Resolve) (test: backend/internal/domain/tag/service_test.go#TestResolve_LookupAndCreate)
4. A tag row that is soft-deleted makes `Resolve` return `ErrDeleted` and does not restore it. The check runs on the row that either step returned, so a `Create` that comes back with a deleted row is also `ErrDeleted`. (src: backend/internal/domain/tag/service.go#Service.Resolve) (test: backend/internal/domain/tag/service_test.go#TestResolve_LookupAndCreate)
5. A live row, found or created, is returned as it is. (src: backend/internal/domain/tag/service.go#Service.Resolve) (test: backend/internal/domain/tag/service_test.go#TestResolve_LookupAndCreate)

6. `Search` refuses a prefix with a NUL (`ErrValidation`; the handler answers 400), checked on the raw prefix, then trims and lower-cases it. Bytes that are not UTF-8 are not refused. An empty prefix after trimming lists active tags; otherwise it passes `prefix%` to the store as a SQL `LIKE` pattern. (src: backend/internal/domain/tag/service.go#Service.Search) (test: backend/internal/domain/tag/service_test.go#TestSearch_ANULPrefixIsErrValidation) (test: backend/internal/domain/tag/service_test.go#TestSearch_InvalidUTF8StillSearches)
7. The `LIKE` pattern is not escaped: a `%` or `_` in the prefix is a wildcard. The query returns at most 20 rows. (src: backend/internal/domain/tag/service.go#Service.Search) (src: backend/queries/tags.sql:7)

> [!question] Rule 7: a prefix of `_` matches any one character, and `%` matches any run. No test pins this, and the code does not escape either character.

8. `AddToTicket` resolves the name first (Rules 1 to 5) and links the resulting tag; a `Resolve` error stops the link. The store's link insert is `ON CONFLICT DO NOTHING`, so adding a tag already on the ticket is not an error. (src: backend/internal/domain/tag/service.go#Service.AddToTicket) (src: backend/queries/tags.sql:36)
9. `Delete` and `Restore` take a tag ID and pass it to the store. The service does not check who calls it. The store's delete is `SoftDeleteTag`, which keeps the original `deleted_at` of a tag that is already deleted but counts it as found; only an unknown ID reports zero rows, which the store turns into `ErrNotFound`. (src: backend/internal/domain/tag/service.go#Service.Delete) (src: backend/internal/domain/tag/service.go#Service.Restore) (src: backend/queries/tags.sql:21) (test: backend/internal/database/tagstore/tagstore_test.go#TestSoftDelete_AlreadyDeletedKeepsItsOriginalTime)
10. The store creates a tag with the `CreateTag` query, which is the only insert path for a tag name in the queries. It is `INSERT ... ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name RETURNING *`, so a name another request inserted first comes back as that row instead of a unique violation, and a soft-deleted row comes back too (the service then answers `ErrDeleted`, Rule 4). The `DO UPDATE` form, not `DO NOTHING`, is what makes `RETURNING` always yield the row. (src: backend/queries/tags.sql:13) (test: backend/internal/database/tagstore/tagstore_test.go#TestCreate_ExistingNameReturnsTheRow) (test: backend/internal/database/tagstore/race_test.go#TestResolve_ConcurrentNewNameBothGetTheSameTag)
11. The schema makes the name unique (`name TEXT NOT NULL UNIQUE`, migration 000004), and the service does not check for a duplicate before `Create`; the conflict is settled in the insert (Rule 10). (src: backend/internal/database/migrations/000004_tags.up.sql:5)

## Edge cases

1. Resolve with a name of only blanks: `ErrValidation`. (test: backend/internal/domain/tag/service_test.go#TestResolve_EmptyNameIsErrValidation)
2. Resolve with a NUL in the name, or search with a NUL in the prefix: `ErrValidation`, and the store is not reached. (test: backend/internal/domain/tag/service_test.go#TestResolve_ANULNameIsErrValidation) (test: backend/internal/domain/tag/service_test.go#TestSearch_ANULPrefixIsErrValidation)
3. Delete or restore of an unknown tag ID: `ErrNotFound`. (test: backend/internal/domain/tag/service_test.go#TestDeleteAndRestore_UnknownTagIsErrNotFound)
4. Resolve of a name that is soft-deleted, found or returned by `Create`: `ErrDeleted`. (test: backend/internal/domain/tag/service_test.go#TestResolve_LookupAndCreate)
5. Resolve when the lookup fails with an error that is not `ErrNotFound`: that error is returned and `Create` is not called. (test: backend/internal/domain/tag/service_test.go#TestResolve_LookupAndCreate)
6. Eight callers resolve one new name at once: all of them get the same tag and none sees an error. The test is a smoke test; the interleaving is likely but not forced. (test: backend/internal/database/tagstore/race_test.go#TestResolve_ConcurrentNewNameBothGetTheSameTag)
7. A search prefix that is not valid UTF-8 still searches. (test: backend/internal/domain/tag/service_test.go#TestSearch_InvalidUTF8StillSearches)
8. A search prefix containing `%` or `_`: the wildcard is applied (Rule 7). (src: backend/internal/domain/tag/service.go#Service.Search)

> [!question] No test pins this (edge case 8).

## Flows

Not applicable: the package has no lifecycle beyond the states in Rule 3 and Rule 4. A tag is live, or soft-deleted and restorable by an administrator.

## Interfaces

### REST

The tag service backs eight routes. The `/tags` paths below are under `/api/v1`; the ticket routes sit under `/api/v1/tickets/{id}`.

| Method | Path | operationId | Handler | Who (middleware) |
|---|---|---|---|---|
| GET | `/tags` | `listActiveTags` | `handleListActiveTags` | admin or staff with the `tickets` resource, MFA complete (`buildRouter`) |
| GET | `/tickets/{id}/tags` | `listTicketTags` | `handleListTicketTags` | admin or staff, after the ticket-access check |
| POST | `/tickets/{id}/tags` | `addTicketTag` | `handleAddTicketTag` | admin or staff |
| DELETE | `/tickets/{id}/tags/{tagId}` | `removeTicketTag` | `handleRemoveTicketTag` | admin or staff |
| GET | `/admin/tags` | `adminListTags` | `handleAdminListTags` | `RequireResource(auth.ResourceTags)` |
| POST | `/admin/tags` | `adminCreateTag` | `handleAdminCreateTag` | same |
| DELETE | `/admin/tags/{id}` | `adminDeleteTag` | `handleAdminDeleteTag` | same |
| POST | `/admin/tags/{id}/restore` | `adminRestoreTag` | `handleAdminRestoreTag` | same |

(src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/server.go#Server.buildRouter) (src: docs/api/openapi.yaml#listActiveTags) (src: docs/api/openapi.yaml#addTicketTag) (src: docs/api/openapi.yaml#adminCreateTag)

What the handlers answer, in the code read for this note:

- Add to a ticket: 201 with the tag; a soft-deleted name is `403 tag_deleted`; `ErrValidation` is 400 through `handleError`. (src: backend/internal/server/handler_tags.go#Server.handleAddTicketTag)
- Admin create: a blank name is `400 bad_request`; a soft-deleted name is `409 tag_deleted` ("restore it instead"); success is 201. An existing live name is not a conflict: `Resolve` returns the live row and the handler answers 201 with it. (src: backend/internal/server/handler_tags.go#Server.handleAdminCreateTag)
- Admin delete and restore: a bad UUID is `400 invalid_id`, an unknown tag is 404 through `handleError`, success is 204; any other store error is a 500 with the codes `delete_failed` or `restore_failed` and the fixed message "an internal error occurred", the error itself only logged. (src: backend/internal/server/handler_tags.go#Server.handleAdminDeleteTag) (src: backend/internal/server/handler_tags.go#Server.handleAdminRestoreTag)
- Listing, search and remove failures answer 500 with `list_failed` or `remove_failed` and the same fixed message. (src: backend/internal/server/handler_tags.go#Server.handleListActiveTags) (src: backend/internal/server/handler_tags.go#Server.handleRemoveTicketTag)

The OpenAPI tag is `Tags`. Who may call each route is in [[tags]] and [[capability-table]].

### MCP tools

Not applicable here; see [[tags]].

### UI

Not applicable in this note. The tag picker and admin list are described in [[tags]].

## Configuration

Not applicable: the package reads no settings or environment variables.

## Events and audit

The package raises no events and writes no audit entries itself. The tag handlers in `handler_tags.go` call no audit writer, so a tag create, delete, restore, add or remove writes no audit entry. (src: backend/internal/server/handler_tags.go#Server.handleAdminCreateTag) (src: backend/internal/server/handler_tags.go#Server.handleAddTicketTag)

## Security notes

- The service does not check the caller. Authorisation is in the server (see [[capability-table]]).
- The search prefix is passed to a `LIKE` query (Rule 7). The SQL parameter is bound, so this is a wildcard issue, not an injection.

## Tests that pin it

- `backend/internal/domain/tag/service_test.go#TestResolve_EmptyNameIsErrValidation`: a blank name is refused.
- `backend/internal/domain/tag/service_test.go#TestResolve_ANULNameIsErrValidation` and `#TestSearch_ANULPrefixIsErrValidation`: a NUL is refused before the store is asked.
- `backend/internal/domain/tag/service_test.go#TestSearch_InvalidUTF8StillSearches`: bytes that are not UTF-8 still search.
- `backend/internal/domain/tag/service_test.go#TestResolve_LookupAndCreate`: create only on `ErrNotFound`, a lookup fault is returned, a deleted row from either step is `ErrDeleted`.
- `backend/internal/domain/tag/service_test.go#TestDeleteAndRestore_UnknownTagIsErrNotFound`: an unknown ID.
- `backend/internal/database/tagstore/tagstore_test.go#TestCreate_ExistingNameReturnsTheRow`, `#TestGetByName_UnknownIsErrNotFound`, `#TestSoftDeleteThenRestore`: the store half (need `TEST_DATABASE_URL`).
- `backend/internal/database/tagstore/race_test.go#TestResolve_ConcurrentNewNameBothGetTheSameTag`: the concurrent-create smoke test (commits in an isolated database).

## Rebuild checklist

- [ ] C1 the `tags` and ticket-tag tables are in [[data-tickets]] (not re-listed here)
- [ ] C2 routes: see [[tags]]
- [ ] C3 MCP twins: see [[tags]]
- [ ] C4 n/a: no settings
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: no events or audit in the package
- [ ] C7 n/a: no pages
- [ ] C8 pinning tests named
- [ ] C9 n/a: no ADR
- [ ] C10 open questions flagged
- [ ] C11 the Resolve rules and the search pattern are stated here
- [ ] A rebuild creates a tag on first use, only when the lookup says there is none; settles a concurrent create of one name in the insert; returns deleted tags as deleted; and decides the search pattern on purpose (escaped or not).

## Open questions

> [!question] Rule 7: the search prefix is not escaped for `LIKE`. Should it be?

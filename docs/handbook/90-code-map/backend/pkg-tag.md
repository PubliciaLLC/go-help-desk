---
title: "Package tag"
type: package
area: code-map
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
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
| `ErrValidation` | var | The name is empty or only blanks. The handler answers 400. (src: backend/internal/domain/tag/tag.go#ErrValidation) |
| `ErrNotFound` | var | No tag has the ID. (src: backend/internal/domain/tag/service.go#ErrNotFound) |
| `ErrDeleted` | var | A tag with the name exists and is soft-deleted. Only an administrator may restore it. (src: backend/internal/domain/tag/service.go#ErrDeleted) |
| `Store` | interface | `ListActive`, `ListAll`, `Search`, `GetByName`, `Create`, `SoftDelete`, `Restore`, and the ticket-link methods. (src: backend/internal/domain/tag/store.go#Store) |
| `Service` | type | Holds the store. (src: backend/internal/domain/tag/service.go#Service) |
| `NewService` | func | Builds a `Service` on a store. (src: backend/internal/domain/tag/service.go#NewService) |
| `Service.Resolve` | method | Finds a tag by its trimmed, lower-cased name, or creates it. (src: backend/internal/domain/tag/service.go#Service.Resolve) |
| `Service.AddToTicket` | method | Resolves the name, then links the tag to the ticket. (src: backend/internal/domain/tag/service.go#Service.AddToTicket) |
| `Service.Search` | method | Lists active tags whose name starts with a prefix. (src: backend/internal/domain/tag/service.go#Service.Search) |
| `Service.Delete`, `Service.Restore` | methods | Soft-delete and restore a tag by ID. (src: backend/internal/domain/tag/service.go#Service.Delete) (src: backend/internal/domain/tag/service.go#Service.Restore) |
| `Service.ListActive`, `Service.ListAll`, `Service.ListForTicket`, `Service.RemoveFromTicket` | methods | List and unlink. (src: backend/internal/domain/tag/service.go#Service.ListActive) (src: backend/internal/domain/tag/service.go#Service.RemoveFromTicket) |

## Who calls it

- `cmd/server/main.go` (`run`) calls `tag.NewService(tagStore)`. (src: backend/cmd/server/main.go#run)
- `internal/server` holds the service as `Server.tags` and its handlers call it. (src: backend/internal/server/server.go#Server)
- `internal/database/tagstore` implements `Store`; see [[pkg-database-stores]].

## Rules

1. `Resolve` trims the name and lower-cases it before any lookup or create. (src: backend/internal/domain/tag/service.go#Service.Resolve)
2. `Resolve` rejects an empty name after trimming with `ErrValidation`, and makes no store call. (src: backend/internal/domain/tag/service.go#Service.Resolve) (test: backend/internal/domain/tag/service_test.go#TestResolve_EmptyNameIsErrValidation)
3. When the lookup succeeds and the tag is soft-deleted, `Resolve` returns `ErrDeleted` and does not restore it. (src: backend/internal/domain/tag/service.go#Service.Resolve)
4. When the lookup succeeds and the tag is live, `Resolve` returns it. (src: backend/internal/domain/tag/service.go#Service.Resolve)
5. When the lookup returns any error, `Resolve` calls `Create` with the name. The code does not compare the error with `ErrNotFound`. (src: backend/internal/domain/tag/service.go#Service.Resolve)

> [!question] Rule 5 means a database error on the lookup is treated as "the tag does not exist", and `Create` is attempted. The store's `GetByName` wraps the query error. The comment says "If the tag does not exist it is created". No test pins the non-not-found case. (src: backend/internal/domain/tag/service.go#Service.Resolve) (src: backend/internal/database/tagstore/tagstore.go#Store.GetByName)

6. `Search` refuses a prefix with a NUL (`400 bad_request`), then trims and lower-cases it. An empty result lists active tags; otherwise it passes `prefix%` to the store as a SQL `LIKE` pattern. (src: backend/internal/domain/tag/service.go#Service.Search)
7. The `LIKE` pattern is not escaped: a `%` or `_` in the prefix is a wildcard. The query returns at most 20 rows. (src: backend/internal/domain/tag/service.go#Service.Search) (src: backend/queries/tags.sql:7)

> [!question] Rule 7: a prefix of `_` matches any one character, and `%` matches any run. No test pins this, and the code does not escape either character.

8. `AddToTicket` resolves the name first (Rules 1 to 5) and links the resulting tag; a `Resolve` error stops the link. (src: backend/internal/domain/tag/service.go#Service.AddToTicket)
9. `Delete` and `Restore` take a tag ID and pass it to the store. The service does not check who calls it. (src: backend/internal/domain/tag/service.go#Service.Delete) (src: backend/internal/domain/tag/service.go#Service.Restore)
10. The store creates a tag with the `CreateTag` query, which is the only insert path for a tag name in the queries. (src: backend/queries/tags.sql:13)

The schema makes the name unique (`name TEXT NOT NULL UNIQUE`, migration 000004), so a concurrent second `Create` fails with a unique violation, and the service returns that error as it is. The service does not check for a duplicate before `Create`. (src: backend/internal/database/migrations/000004_tags.up.sql:5)

## Edge cases

1. Resolve with a name of only blanks: `ErrValidation`. (test: backend/internal/domain/tag/service_test.go#TestResolve_EmptyNameIsErrValidation)
2. Delete or restore of an unknown tag ID: `ErrNotFound`. (test: backend/internal/domain/tag/service_test.go#TestDeleteAndRestore_UnknownTagIsErrNotFound)
3. Resolve of a name that is soft-deleted: `ErrDeleted`. No test pins this in `service_test.go` by name; the rule is from the code. (src: backend/internal/domain/tag/service.go#Service.Resolve)

> [!question] No test pins this. The test names in `service_test.go` cover the two cases above only.

4. A search prefix containing `%` or `_`: the wildcard is applied (Rule 7). No test pins this. (src: backend/internal/domain/tag/service.go#Service.Search)

## Flows

Not applicable: the package has no lifecycle beyond the states in Rule 3 and Rule 4. A tag is live, or soft-deleted and restorable by an administrator.

## Interfaces

### REST

Two route groups in `routes.go` use the tag service:

| Method | Path | Group | Handler |
|---|---|---|---|
| GET | `/tags` | ticket | `handleListTicketTags` |
| POST | `/tags` | ticket | `handleAddTicketTag` |
| DELETE | `/tags/{tagId}` | ticket | `handleRemoveTicketTag` |
| GET | `/` | admin `/tags` (behind `RequireResource(auth.ResourceTags)`) | `handleAdminListTags` |
| POST | `/` | admin `/tags` | `handleAdminCreateTag` |
| DELETE | `/{id}` | admin `/tags` | `handleAdminDeleteTag` |
| POST | `/{id}/restore` | admin `/tags` | `handleAdminRestoreTag` |

(src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.ticketRouter) A third route uses the service: `GET /tags` (`handleListActiveTags`, registered in `buildRouter`, src: backend/internal/server/server.go#Server.buildRouter) lists active tags, with an optional `q` prefix. The handler bodies and the OpenAPI operation IDs were not read for this note. The OpenAPI tag is `Tags`. Who may call each route is in [[tags]] and [[capability-table]].

### MCP tools

Not applicable here; see [[tags]].

### UI

Not applicable in this note. The tag picker and admin list are described in [[tags]].

## Configuration

Not applicable: the package reads no settings or environment variables.

## Events and audit

The package raises no events and writes no audit entries itself. Whether the handlers audit a tag change is not checked in this note.

## Security notes

- The service does not check the caller. Authorisation is in the server (see [[capability-table]]).
- The search prefix is passed to a `LIKE` query (Rule 7). The SQL parameter is bound, so this is a wildcard issue, not an injection.

## Tests that pin it

- `backend/internal/domain/tag/service_test.go#TestResolve_EmptyNameIsErrValidation`: a blank name is refused.
- `backend/internal/domain/tag/service_test.go#TestDeleteAndRestore_UnknownTagIsErrNotFound`: an unknown ID.

Both are the only tests in the package (`service_test.go`). The rest of `service_test.go` was not read for this note.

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
- [ ] A rebuild creates a tag on first use, returns deleted tags as deleted, and decides the search pattern on purpose (escaped or not).

## Open questions

> [!question] Rule 5: `Resolve` treats any lookup error as absence (see Rules). Should it compare with the store's not-found error?

> [!question] Rule 7: the search prefix is not escaped for `LIKE`. Should it be?

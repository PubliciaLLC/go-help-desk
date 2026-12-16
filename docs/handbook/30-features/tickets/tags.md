---
title: Tags
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/tag/tag.go
  - backend/internal/domain/tag/service.go
  - backend/internal/domain/tag/store.go
  - backend/internal/database/tagstore/tagstore.go
  - backend/internal/server/handler_tags.go
  - backend/queries/tags.sql
  - frontend/src/components/TagInput.tsx
  - frontend/src/pages/admin/TagsPage.tsx
design_sections:
  - "Tags"
migrations: ["000004", "000021"]
openapi_tags: [Tickets, "Reference data", "Admin: Tags"]
aliases: [tag, labels, tag catalogue]
---
# Tags

A tag is a free-form label that staff attach to a ticket to mark it for other staff, for example "fraud-suspect" or "legal-hold". Tags are one flat list shared by every ticket. Staff and administrators create them by using them. Administrators deactivate and restore them. Requesters cannot see or change tags.

**Spec:** `DESIGN.md`, section "Tags". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the tag model, the name rules, who may create, attach, remove, deactivate and restore a tag, the autocomplete list, and the ticket tag routes.
Out: the tables themselves, which are in [[data-tickets#tags]] and [[data-tickets#ticket_tags]]. Ticket filters: no list filter reads tags (see Open questions). Ticket access, which is in [[requester-view-and-visibility]].

## Concepts

- **Tag**: a name and its state. A tag is live, or deactivated (soft-deleted).
- **Ticket tag**: one tag on one ticket. A ticket can carry many tags, and a tag can sit on many tickets.
- **Deactivated tag**: a tag with `deleted_at` set. It is hidden from autocomplete, and it stays on any ticket that already has it.
- **Normalised name**: the trimmed, lower-cased form of what the caller typed. The code applies it. The database does not check it. Neither the code nor the database sets a length limit or refuses a character: the column is plain `TEXT`, so a name of any length and any characters is accepted once it is not blank. (src: backend/internal/database/migrations/000004_tags.up.sql:3)

## Data

| Table | Role here | Data note |
|---|---|---|
| `tags` | one row per name: `name` (unique), `deleted_at` (the deactivation time) | [[data-tickets#tags]] |
| `ticket_tags` | one row per tag on a ticket; the primary key is `(ticket_id, tag_id)` | [[data-tickets#ticket_tags]] |
| `tickets` | the ticket a tag is attached to; the tag routes first check that the ticket is in reach | [[data-tickets#tickets]] |

## Rules

1. A tag name is trimmed and lower-cased before it is looked up or stored. `Service.Resolve` applies `strings.ToLower(strings.TrimSpace(...))`. (src: backend/internal/domain/tag/service.go#Service.Resolve) (spec: DESIGN.md, section "Tags") (test: backend/internal/domain/tag/service_test.go#TestResolve_EmptyNameIsErrValidation)
2. A name that is empty after trimming is refused with `ErrValidation`, which the handler answers as `400 bad_request`. (src: backend/internal/domain/tag/service.go#Service.Resolve) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/error_shape_test.go#TestAddTicketTag_EmptyNameIs400)
3. Lookup is by exact match on the normalised name. A lookup that finds no row is reported as `tag.ErrNotFound` (wrapped), so the service can tell "no such tag" from a database fault. (src: backend/queries/tags.sql:11) (src: backend/internal/database/tagstore/tagstore.go#Store.GetByName) (test: backend/internal/database/tagstore/tagstore_test.go#TestGetByName_UnknownIsErrNotFound)
4. A name that is not found is created on first use, by the same call that attaches it. There is no separate create step for staff. (src: backend/internal/domain/tag/service.go#Service.Resolve) (src: backend/internal/domain/tag/service.go#Service.AddToTicket) (spec: DESIGN.md, section "Tags")
5. `Resolve` creates a tag only when `GetByName` says there is none (`ErrNotFound`). Any other lookup error is returned as it is, and no insert follows a database fault. (src: backend/internal/domain/tag/service.go#Service.Resolve) (test: backend/internal/domain/tag/service_test.go#TestResolve_LookupAndCreate)
6. A live tag is returned as it is. Creating a name that already exists and is live returns that tag. (src: backend/internal/domain/tag/service.go#Service.Resolve) (src: docs/api/openapi.yaml#adminCreateTag)
7. A deactivated tag is refused with `ErrDeleted` for every staff path that would use it, whether `Resolve` found it or the create returned it. The ticket route answers `403 tag_deleted`, and the administrator create route answers `409 tag_deleted`. Only an administrator restores it. (src: backend/internal/domain/tag/service.go#Service.Resolve) (src: backend/internal/server/handler_tags.go#Server.handleAddTicketTag) (src: backend/internal/server/handler_tags.go#Server.handleAdminCreateTag) (test: backend/internal/server/error_shape_test.go#TestAddTicketTag_EmptyNameIs400) (test: backend/internal/domain/tag/service_test.go#TestResolve_LookupAndCreate)
8. Staff and administrators may attach a tag to a ticket, and only they may. The routes sit behind `RequireRole(admin, staff)`. A requester gets `403` on list, add and remove. (src: backend/internal/server/routes.go#Server.ticketRouter) (test: backend/internal/server/handler_ticket_access_test.go#TestTags_AreStaffOnly)
9. An API key or OAuth client may attach or remove a tag only if it holds `tickets:write`, and may list tags with `tickets:read`. The tag routes do not apply `DenyMachineCredentials`. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/middleware/auth.go#RequireResource)
    > [!question] No test pins the scope refusal for a key. `TestTags_AreStaffOnly` uses sessions only. `TestAddTicketTag_EmptyNameIs400` and `TestAddTicketTag_NameOfTheWrongTypeNamesTheField` send a full-scope API key to the add route, and pin only that the key reaches it and gets `400`. Neither sends a key without `tickets:write`.
10. Attaching a tag that is already on the ticket is `201` with the tag, and writes no second row. The insert is `ON CONFLICT DO NOTHING`. (src: backend/queries/tags.sql:35) (src: backend/internal/database/tagstore/tagstore.go#Store.AddToTicket)
11. Removing a tag from a ticket is `204`, whether or not the tag was on it, and it works for a deactivated tag. The service does not check the tag's state. (src: backend/internal/domain/tag/service.go#Service.RemoveFromTicket) (src: backend/queries/tags.sql:38) (spec: DESIGN.md, section "Tags")
12. A ticket's tags are listed by name. A deactivated tag is still listed for a ticket that carries it. (src: backend/queries/tags.sql:29) (spec: DESIGN.md, section "Tags")
13. An administrator deactivates a tag by setting `deleted_at` once. Deactivating an already deactivated tag keeps the first time. An unknown id is `404`. (src: backend/queries/tags.sql:21) (test: backend/internal/database/tagstore/tagstore_test.go#TestSoftDelete_AlreadyDeletedKeepsItsOriginalTime) (test: backend/internal/server/admin_delete_unknown_test.go#TestAdminDeleteTag_UnknownID) (test: backend/internal/server/admin_delete_unknown_test.go#TestAdminDeleteTag_AlreadyDeletedStaysNoContent)
14. An administrator restores a tag by clearing `deleted_at`. An unknown id is `404`. (src: backend/queries/tags.sql:26) (test: backend/internal/database/tagstore/tagstore_test.go#TestSoftDeleteThenRestore) (test: backend/internal/server/admin_delete_unknown_test.go#TestAdminRestoreTag_UnknownID)
15. The autocomplete list, `GET /api/v1/tags`, is for staff and administrators only, and needs a second factor. With `q`, it returns live tags whose names start with the trimmed, lower-cased `q`, at most 20. Without `q`, it returns every live tag, with no limit. Both forms order by name. (src: backend/internal/domain/tag/service.go#Service.Search) (src: backend/queries/tags.sql:8) (src: docs/api/openapi.yaml#listActiveTags) (src: backend/internal/server/server.go#Server.buildRouter)
16. The value of `q` is used as a LIKE prefix, and `%` and `_` are not escaped, so they act as wildcards. A `q` that holds a NUL is `400 bad_request`. One that is not valid UTF-8 is searched as U+FFFD, as it was before, and answers `200`. (src: backend/internal/domain/tag/service.go#Service.Search) (src: docs/api/openapi.yaml#listActiveTags) > [!question] No test pins this. The OpenAPI operation documents it.
17. Tags are a flat list. A tag has no parent, child or group. (spec: DESIGN.md, section "Tags") (src: backend/queries/tags.sql:1)
18. A tag change writes no audit entry. The tag service and handlers do not call the audit store. (src: backend/internal/domain/tag/service.go#Service.AddToTicket) > [!question] No test pins this. Whether tag changes belong in the audit trail is not stated in DESIGN.md.

## Edge cases

1. A name in mixed case is stored and matched in lower case: `VIP` and ` vip ` are the same tag. (src: backend/internal/domain/tag/service.go#Service.Resolve) > [!question] No test pins the case folding.
2. A name of only blanks, tabs or newlines is `400 bad_request`. (test: backend/internal/server/error_shape_test.go#TestAddTicketTag_EmptyNameIs400)
3. A name that is not a JSON string is `400 bad_request` and names the field. (test: backend/internal/server/error_shape_test.go#TestAddTicketTag_NameOfTheWrongTypeNamesTheField)
4. A staff member adds a name that is deactivated: `403 tag_deleted`, and the tag stays deactivated. (test: backend/internal/server/error_shape_test.go#TestAddTicketTag_EmptyNameIs400)
5. An administrator creates a name that is already live: `201` with the existing tag, not `409`. The handler's own comment says `409`. The OpenAPI document says `201`, and the code does what the OpenAPI document says. (src: backend/internal/server/handler_tags.go#Server.handleAdminCreateTag) (src: docs/api/openapi.yaml#adminCreateTag) > [!question] No test pins this. The comment above the handler is out of date.
6. An administrator creates a name that is deactivated: `409 tag_deleted`. (src: backend/internal/server/handler_tags.go#Server.handleAdminCreateTag) > [!question] No test pins this for the admin route. The `403` case is pinned (edge case 4).
7. Two staff members attach the same new name at the same moment. Both lookups miss, and both create. `CreateTag` is `INSERT ... ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name RETURNING *`, so the loser's insert returns the winner's row (DO UPDATE rather than DO NOTHING, so a row is always returned, a deactivated one included), and both callers get the same tag and the same `201`. (S-9, fixed.) (src: backend/queries/tags.sql:13) (src: backend/internal/domain/tag/service.go#Service.Resolve) (test: backend/internal/database/tagstore/race_test.go#TestResolve_ConcurrentNewNameBothGetTheSameTag) (test: backend/internal/database/tagstore/tagstore_test.go#TestCreate_ExistingNameReturnsTheRow) (test: backend/internal/domain/tag/service_test.go#TestResolve_LookupAndCreate)
8. An administrator deactivates a tag that is on five tickets. The five tickets keep it, and it stops appearing in autocomplete. (src: backend/queries/tags.sql:29) (src: backend/queries/tags.sql:8) > [!question] No test pins this for a ticket that already has the tag.
9. An administrator deactivates a tag twice: `204` both times, and the first time is kept. (test: backend/internal/database/tagstore/tagstore_test.go#TestSoftDelete_AlreadyDeletedKeepsItsOriginalTime)
10. An administrator restores a tag that is live: `204`, and nothing changes. (src: backend/queries/tags.sql:26) > [!question] No test pins this.
11. A staff member removes a tag that a ticket does not carry: `204`. (src: backend/internal/server/handler_tags.go#Server.handleRemoveTicketTag) > [!question] No test pins this.
12. A staff member tags a ticket that is Closed. The handler does not check the ticket's state, so the tag is added. (src: backend/internal/server/handler_tags.go#Server.handleAddTicketTag) The rule that Closed is read-only is stated for requesters in DESIGN.md. > [!question] DESIGN.md says a Closed ticket is read-only to requesters, and says nothing about staff tagging a Closed ticket. Should staff be refused? No test pins this for staff.

## Flows

```mermaid
sequenceDiagram
    actor S as Staff member
    participant H as POST tickets/id/tags
    participant T as tag.Service
    participant DB as Postgres
    S->>H: POST /tickets/{id}/tags {name}
    H->>T: AddToTicket(ticket, name)
    T->>T: Resolve: trim and lower-case the name
    alt name is empty
        T-->>H: ErrValidation
        H-->>S: 400 bad_request
    end
    T->>DB: SELECT tag by name
    alt tag not found
        T->>DB: INSERT tags (name) ON CONFLICT (name) DO UPDATE RETURNING
    end
    alt the tag, found or created, is deactivated
        T-->>H: ErrDeleted
        H-->>S: 403 tag_deleted
    end
    T->>DB: INSERT ticket_tags ON CONFLICT DO NOTHING
    H-->>S: 201 tag
```

Caption: attaching a tag by name, in the order the service runs it. Only a lookup that finds no row goes on to the create, and the create returns the existing row when another request inserted the same name first (edge case 7). (src: backend/internal/domain/tag/service.go#Service.AddToTicket) (src: backend/internal/domain/tag/service.go#Service.Resolve)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/tags?q=` | `listActiveTags` | Staff and administrator, second factor, `tickets:read` for a key. |
| GET | `/api/v1/tickets/{id}/tags` | `listTicketTags` | Staff and administrator, `tickets:read` for a key. |
| POST | `/api/v1/tickets/{id}/tags` | `addTicketTag` | Staff and administrator, `tickets:write` for a key. Returns `201`. |
| DELETE | `/api/v1/tickets/{id}/tags/{tagId}` | `removeTicketTag` | Staff and administrator, `tickets:write` for a key. Returns `204`. |
| GET | `/api/v1/admin/tags` | `adminListTags` | Administrator, `tags:read` for a key. Lists every tag, deactivated ones too. |
| POST | `/api/v1/admin/tags` | `adminCreateTag` | Administrator, `tags:write` for a key. |
| DELETE | `/api/v1/admin/tags/{id}` | `adminDeleteTag` | Administrator, `tags:write` for a key. `204`, or `404` for an unknown id. |
| POST | `/api/v1/admin/tags/{id}/restore` | `adminRestoreTag` | Administrator, `tags:write` for a key. `204`, or `404` for an unknown id. |

Error answers, by code:

- `400 bad_request`: an empty name (`ErrValidation`), a name of the wrong JSON type. On the admin create route a blank name is answered first, by the handler, with `400 bad_request` and the message "name is required"; the ticket route answers through the service, with its own message.
- `400 invalid_id`: a tag id that is not a UUID (`handleAdminDeleteTag`, `handleAdminRestoreTag`, `handleRemoveTicketTag`).
- `403 tag_deleted`: adding a deactivated tag to a ticket.
- `409 tag_deleted`: creating a deactivated name in the admin route.
- `404 not_found`: an unknown tag id in the admin delete and restore routes.
- `500 internal_error`: a store failure on the two create routes (`POST /tickets/{id}/tags` and `POST /admin/tags`), which go through `handleError`.
- `500 list_failed`: a store failure on `GET /tags`, `GET /tickets/{id}/tags` and `GET /admin/tags`.
- `500 remove_failed`: a store failure on `DELETE /tickets/{id}/tags/{tagId}`.
- `500 delete_failed` and `500 restore_failed`: a store failure on the admin delete and restore routes.

The handler-local 500 codes (`list_failed`, `remove_failed`, `delete_failed` and `restore_failed`, across six handlers) carry the fixed message "an internal error occurred" and the handler logs the error text at ERROR ("listing tags failed", "deactivating tag failed", "restoring tag failed", "searching tags failed", "listing ticket tags failed", "removing ticket tag failed"), so a client never sees a database error (S-27, fixed). No test pins the message. (src: backend/internal/server/handler_tags.go#Server.handleRemoveTicketTag) (src: backend/internal/server/handler_tags.go#Server.handleAdminDeleteTag) (src: backend/internal/server/handler_tags.go#Server.handleAdminRestoreTag) (src: backend/internal/server/handler_tags.go#Server.handleListActiveTags) (src: backend/internal/server/handler_tags.go#Server.handleListTicketTags) (src: backend/internal/server/handler_tags.go#Server.handleAdminListTags) (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/server.go#Server.buildRouter) (src: docs/api/openapi.yaml#adminCreateTag)
    > [!question] No test pins the fixed 500 message of the handler-local codes.

The answer body of a tag is `id`, `name`, `created_at` and `deleted_at`. `deleted_at` is omitted while the tag is live. Every list is a bare JSON array. (src: backend/internal/domain/tag/tag.go#Tag)

The admin routes sit under the administrator router, which also requires a second factor (src: backend/internal/server/routes.go#Server.adminRouter). The capability table records them in [[capability-table]].

### MCP tools

No MCP tool lists, adds, removes or deactivates a tag.

### UI

- `frontend/src/components/TagInput.tsx` attaches and removes tags on a ticket, with autocomplete from `GET /api/v1/tags`. `frontend/src/pages/TicketDetailPage.tsx` shows it to staff and administrators only.
- `frontend/src/pages/admin/TagsPage.tsx` lists, creates, deactivates and restores tags for administrators.

## Configuration

No settings key and no environment variable applies to tags.

## Events and audit

Events raised: none. The tag code does not raise an event.

Audit actions written: none (rule 18).

## Security notes

- Requesters cannot read a ticket's tags, the global list or change either. The routes refuse them with `403`. (test: backend/internal/server/handler_ticket_access_test.go#TestTags_AreStaffOnly)
- Tags carry internal classification, so the tag routes do not answer requesters, not even with the ticket in reach. (src: backend/internal/server/routes.go#Server.ticketRouter)
- A leaked API key with `tickets:write` can attach tags. No test pins this for a key. The DESIGN does not restrict keys from tagging. > [!question] Should a key be allowed to attach internal classification, the way the follow routes refuse machine credentials? No test pins this.
- Deactivating a tag does not remove it from tickets. An administrator who deactivates a tag to hide it leaves it visible on the tickets that carry it. (src: backend/queries/tags.sql:29)

## Tests that pin it

- `backend/internal/domain/tag/service_test.go#TestResolve_EmptyNameIsErrValidation`: an empty name is refused, with spaces, tabs and newlines.
- `backend/internal/domain/tag/service_test.go#TestDeleteAndRestore_UnknownTagIsErrNotFound`: an unknown tag is `ErrNotFound` on delete and restore.
- `backend/internal/database/tagstore/tagstore_test.go#TestSoftDelete_UnknownIDIsNotFound` and `#TestRestore_UnknownIDIsNotFound`: the store reports an unknown id.
- `backend/internal/database/tagstore/tagstore_test.go#TestSoftDeleteThenRestore`: deactivate and restore round trip.
- `backend/internal/server/error_shape_test.go#TestAddTicketTag_EmptyNameIs400`: the `400` cases and a deactivated name answered `403 tag_deleted` (subtest "a deleted tag is still 403 tag_deleted").
- `backend/internal/server/error_shape_test.go#TestAddTicketTag_NameOfTheWrongTypeNamesTheField`: a wrong JSON type names the field.
- `backend/internal/server/handler_ticket_access_test.go#TestTags_AreStaffOnly`: the reporter is refused and staff are allowed.
- `backend/internal/server/handler_closed_readonly_test.go#TestReporter_EveryWriteIsRefusedOnTheirClosedTicket`: a requester's tag add on a Closed ticket is `403`.
- `backend/internal/server/admin_delete_unknown_test.go#TestAdminDeleteTag_UnknownID`, `#TestAdminDeleteTag_AlreadyDeletedStaysNoContent`, `#TestAdminRestoreTag_UnknownID`: the admin routes' status codes.

## Rebuild checklist

- [ ] C1 tables listed and linked: `tags`, `ticket_tags` ([[data-tickets#tags]], [[data-tickets#ticket_tags]]).
- [ ] C2 routes listed with operationId and who may call: see the REST table.
- [ ] C3 MCP twins: none, stated above.
- [ ] C4 settings keys and environment variables: none apply.
- [ ] C5 rules and edge cases numbered and cited.
- [ ] C6 events raised and audit entries written: none, stated above.
- [ ] C7 UI pages and components named.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs linked: none apply here.
- [ ] C10 open questions flagged.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: the normalisation is in the service, not the database; two staff creating one new name at once get one tag; a deactivated tag stays on tickets; autocomplete is a LIKE prefix with `%` and `_` unescaped; the admin create answers `201` for a live name.

## Open questions

> [!question] No list filter reads tags. `GET /api/v1/tickets` and MCP `list_tickets` have no tag parameter, and DESIGN.md's list filters (Ticket list views and List filters) have none either. Is a tag filter wanted? If it is, the `ticket_tags` table has no index that leads with `tag_id` (see [[data-tickets#ticket_tags]]).

> [!question] The code allows staff to tag a Closed ticket (edge case 12). DESIGN.md states the read-only rule for requesters only.

> [!question] The admin create comment says `409` for a live name, and the code and the OpenAPI document say `201` (edge case 5). The comment is the one that is wrong, so it should be corrected in the code.

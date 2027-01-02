---
title: "Data model: tickets"
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: e9ac1582208350309efc3f4e4e926283bb2b7b6c
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000004_tags.up.sql
  - backend/internal/database/migrations/000005_guest_fields.up.sql
  - backend/internal/database/migrations/000006_reply_notify_customer.up.sql
  - backend/internal/database/migrations/000007_status_active.up.sql
  - backend/internal/database/migrations/000008_ticket_status_history.up.sql
  - backend/internal/database/migrations/000013_type_category_consistency.up.sql
  - backend/internal/database/migrations/000014_ticket_search.up.sql
  - backend/internal/database/migrations/000021_search_indexes.up.sql
  - backend/internal/database/migrations/000022_guest_access_tokens.up.sql
  - backend/internal/database/migrations/000025_sla_pause.up.sql
  - backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql
  - backend/internal/database/migrations/000046_ticket_followers.up.sql
  - backend/internal/database/migrations/000047_ticket_reopen_count.up.sql
  - backend/internal/database/migrations/000053_unassign_deleted_assignees.up.sql
  - backend/internal/database/migrations/000055_text_format.up.sql
  - backend/internal/database/migrations/000056_ticket_source_channel.up.sql
  - backend/internal/database/migrations/000060_ticket_filter_indexes.up.sql
  - backend/internal/database/migrations/000061_ticket_type_index.up.sql
  - backend/internal/database/migrations/000062_reply_search.up.sql
  - backend/internal/database/migrations/000064_ticket_links_follow_up.up.sql
  - backend/internal/database/migrations/000068_tickets_done_at_index.up.sql
  - backend/internal/database/migrations/000079_ticket_ccs.up.sql
  - backend/internal/database/migrations/000081_group_archive.up.sql
  - backend/internal/database/migrations/000087_idempotency_keys.up.sql
  - backend/queries/tickets.sql
  - backend/queries/statuses.sql
  - backend/queries/status_history.sql
  - backend/queries/tags.sql
  - backend/queries/ticket_followers.sql
  - backend/queries/ticket_ccs.sql
  - backend/queries/idempotency_keys.sql
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/internal/database/ticketstore/ccs.go
  - backend/internal/database/ticketstore/cc_convert.go
  - backend/internal/database/ticketstore/followers.go
  - backend/internal/database/ticketstore/idempotency.go
  - backend/internal/database/tagstore/tagstore.go
  - backend/internal/database/replyindex/replyindex.go
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/create.go
  - backend/internal/domain/ticket/reply.go
  - backend/internal/domain/ticket/status.go
  - backend/internal/domain/ticket/links.go
  - backend/internal/domain/ticket/statuses.go
  - backend/internal/domain/ticket/update.go
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/domain/ticket/actor.go
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/domain/ticket/followers.go
  - backend/internal/domain/ticket/cc.go
  - backend/internal/domain/ticket/cc_service.go
  - backend/internal/domain/ticket/cc_convert.go
  - backend/internal/domain/ticket/idempotency.go
  - backend/internal/domain/tag/service.go
design_sections:
  - Data Model
  - Tickets (v1)
  - Ticket Lifecycle
  - Ticket Followers
  - Tags
  - Linked Tickets
  - Timer Mechanics (pause / resume)
  - Ticket CC recipients
migrations: ["000001", "000004", "000005", "000006", "000007", "000008", "000013", "000014", "000021", "000022", "000025", "000028", "000046", "000047", "000053", "000055", "000056", "000060", "000061", "000062", "000064", "000068", "000079", "000081", "000087"]
openapi_tags: []
aliases: [ticket tables, ticket schema]
---
# Data model: tickets

The eleven tables that hold a ticket and everything kept against it: the ticket row itself, its
replies, its status history, the status list, its links to other tickets, its followers, its
tags (the `tags` table and the `ticket_tags` join), its copied recipients (`ticket_ccs` and
`ticket_cc_optouts`, added by `000079`), and the Idempotency-Key of a create or reply
(`idempotency_keys`, added by `000087`). The tickets feature owns them; the
ticket lifecycle, follow-ups, followers, tags and search chapters read and write them. The
group also owns the sequence `ticket_seq`, which numbers tickets. The `tickets` row refers
into the catalogue (categories, types, items), the groups and the users, which belong to other
groups; those references are drawn here because the ticket row cannot be read without them.

```mermaid
erDiagram
    categories ||--o{ tickets : "category_id RESTRICT"
    types |o--o{ tickets : "type_id RESTRICT, composite with category_id"
    items |o--o{ tickets : "item_id RESTRICT"
    statuses ||--o{ tickets : "status_id RESTRICT"
    groups |o--o{ tickets : "assignee_group_id RESTRICT"
    users |o--o{ tickets : "reporter_user_id, assignee_user_id SET NULL"
    tickets ||--o{ ticket_replies : "ticket_id CASCADE"
    users |o--o{ ticket_replies : "author_id SET NULL"
    tickets ||--o{ ticket_status_history : "ticket_id CASCADE"
    statuses ||--o{ ticket_status_history : "to_status_id NO ACTION"
    statuses |o--o{ ticket_status_history : "from_status_id NO ACTION"
    users |o--o{ ticket_status_history : "changed_by_user_id NO ACTION"
    tickets ||--o{ ticket_links : "source and target, CASCADE"
    tickets ||--o{ ticket_followers : "ticket_id CASCADE"
    users ||--o{ ticket_followers : "user_id CASCADE"
    tickets ||--o{ ticket_tags : "ticket_id CASCADE"
    tags ||--o{ ticket_tags : "tag_id CASCADE"
    tickets ||--o{ ticket_ccs : "ticket_id CASCADE"
    users |o--o{ ticket_ccs : "user_id CASCADE, added_by_user_id SET NULL"
    tickets ||--o{ ticket_cc_optouts : "ticket_id CASCADE"
    ticket_ccs |o--o{ ticket_replies : "cc_id SET NULL"
```

Caption: the tables of this group, their foreign keys and the ON DELETE action of each. The
catalogue and user tables are other groups' tables, drawn for the references only. The actions are
as stated in `000001`, `000008` and `000079`. (src: backend/internal/database/migrations/000001_init.up.sql:109) (src: backend/internal/database/migrations/000008_ticket_status_history.up.sql:1) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:7)

## Scope

In: the eleven tables, the `ticket_seq` sequence, the one trigger on a reply, and the search
columns on `tickets` and `ticket_replies`. The lifecycle rules are stated here only where the
schema or the status tables hold the state; the full rule set is in [[ticket-lifecycle]].
Out: the other groups' tables, the search indexes as a whole ([[search-and-indexes]]), the
order of migrations ([[migration-history]]) and the foreign-key catalogue ([[erd-overview]]).

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Concepts

- **Ticket**: one request for help. Its row is `tickets`. Its id is a uuid; its human number is
  `tracking_number`, for example `GHD-2026-000001`.
- **Status**: a row of `statuses`. A status has a kind: `system` or `custom`. The three system
  statuses the code names are New, Resolved and Closed. Pending is a seeded custom status that
  the code finds by name. (src: backend/internal/database/migrations/000001_init.up.sql:96) (src: backend/internal/domain/ticket/ticket.go#StatusNamePending)
- **Reply**: a row of `ticket_replies`: a message on the thread, or an internal note that only
  staff may read.
- **Status change**: one row of `ticket_status_history`, written by every door that moves a
  ticket between statuses.
- **Link**: a row of `ticket_links`, a typed, directed relation between two tickets.
- **Follow-up**: a new ticket opened from a closed one, joined to it by a `parent_child` link
  whose `follow_up` flag is true.
- **Copy**: a row of `ticket_ccs`: an address copied on a ticket. A copy whose `user_id` is set belongs to an account; the section below gives the columns.

## Data

Eleven tables, one sequence, one trigger function, one trigger. Column counts at `000090`:
`tickets` 28, `ticket_replies` 12 (the dropped `guest_token` leaves a gap in the column order;
`000079` added `cc_id`, `cc_email` and `by_cc`), `ticket_status_history` 6, `statuses` 6,
`ticket_links` 4, `ticket_followers` 3, `tags` 4, `ticket_tags` 2, `ticket_ccs` 9,
`ticket_cc_optouts` 3 and `idempotency_keys` 7. The counts of the first eight tables were read from `pg_attribute` at
`000076`; migrations `000077` to `000090` change no column of them except `ticket_replies`. The
counts of the three newer tables are from their `CREATE TABLE` statements. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:49)

| Table | Role here | Data note |
|---|---|---|
| `tickets` | the ticket | this note |
| `ticket_replies` | thread messages and internal notes | this note |
| `ticket_status_history` | every status change | this note |
| `statuses` | the status list | this note |
| `ticket_links` | links between tickets | this note |
| `ticket_followers` | people following a ticket | this note |
| `tags` | tag names | this note |
| `ticket_tags` | tags on a ticket | this note |
| `ticket_ccs` | copied recipients (1.3.0) | this note |
| `ticket_cc_optouts` | addresses that removed their own copy (1.3.0) | this note |
| `idempotency_keys` | the Idempotency-Key of a committed create or reply (1.3.0) | this note |

## Rules

Invariants of this group. The ones marked *database* are held by a constraint or trigger
in the schema. The ones marked *application* are held only by Go code or a query, and a second
writer that skips the code can break them.

1. *Database.* A ticket has a reporter user or a guest email, or both. (src: backend/internal/database/migrations/000001_init.up.sql:129)
2. *Database.* A ticket's type belongs to its category, through the composite key `(category_id, type_id)`. A null type skips the check. (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:22)
3. *Database.* A tracking number is unique across all tickets. (src: backend/internal/database/migrations/000001_init.up.sql:111)
4. *Database.* `tickets.priority`, `tickets.description_format`, `tickets.source_channel`, `ticket_replies.body_format`, `ticket_links.link_type` and `statuses.kind` each take only the values in their CHECK. (src: backend/internal/database/migrations/000055_text_format.up.sql:14) (src: backend/internal/database/migrations/000056_ticket_source_channel.up.sql:19)
5. *Database.* No two links have the same source, target and link type, and no link starts and ends on one ticket. The reverse of a link is a separate row and is accepted. (src: backend/internal/database/migrations/000001_init.up.sql:149)
6. *Database.* A tag name is unique. The schema does not require it to be lower case. (src: backend/internal/database/migrations/000004_tags.up.sql:5)
7. *Database.* A reply's `body_tsv` is set from the first 50,000 characters of its body by a trigger on insert and on an update of `body`. (src: backend/internal/database/migrations/000062_reply_search.up.sql:36)
8. *Database.* The three counters and timers on a ticket never go negative: `sla_paused_seconds`, `reopen_count` and `paused_seconds_at_last_reopen` each have a CHECK `>= 0`. (src: backend/internal/database/migrations/000025_sla_pause.up.sql:13) (src: backend/internal/database/migrations/000047_ticket_reopen_count.up.sql:11)
9. *Application.* A ticket's status, and the timestamps that go with it (`resolved_at`, `closed_at`, `pending_since`), are kept consistent by the application only. No CHECK ties a status to a timestamp. (src: backend/internal/domain/ticket/service.go#applyStatusTimestamps)
10. *Application.* The category, type and item of a ticket agree with each other. The item has no composite key to its type; the query `CTIIsCoherent` checks it before the insert, and again before a reclassification (`Service.ValidateCTI`, called by a PATCH and by `UpdateCTI`). (src: backend/queries/tickets.sql:57) (src: backend/internal/domain/ticket/service.go#Service.ValidateCTI)
11. *Application.* A reply is append-only. No query or store method updates or deletes a reply body. The database itself allows an `UPDATE` (see the `ticket_replies` section below). (src: backend/queries/tickets.sql:170)
12. *Application.* A system status cannot be renamed, deactivated or deleted. The database allows all three. `Service.SaveStatus` refuses a rename and `Service.RemoveStatus` refuses a delete. A deactivation is refused earlier, in the HTTP handler `Server.handleUpdateStatus` (403 "cannot be deactivated"), before `SaveStatus` is called. (src: backend/internal/domain/ticket/service.go#Service.SaveStatus) (src: backend/internal/domain/ticket/service.go#Service.RemoveStatus) (src: backend/internal/server/handler_admin_statuses.go#Server.handleUpdateStatus)
13. *Application.* Only a custom status can be deleted, and a status still used by a ticket or by a status change cannot be deleted. The query filters on kind; the foreign keys are the backstop. (src: backend/queries/statuses.sql:13) (test: backend/internal/database/ticketstore/status_violations_integration_test.go#TestDeleteStatus_TicketReferencingIt_ReturnsErrStatusInUse)
14. *Application.* The ticket number is `PREFIX-YEAR-SEQUENCE`, with the sequence number taken from `ticket_seq` inside the create transaction. (src: backend/internal/domain/ticket/ticket.go#GenerateTrackingNumber) (src: backend/internal/domain/ticket/service.go#Service.create)

## Edge cases

1. A ticket is created with neither a reporter nor a guest email: the insert fails on `ticket_reporter_or_guest`. (src: backend/internal/database/migrations/000001_init.up.sql:129)
   > [!question] No test pins this.
2. A ticket's item belongs to a different type than its `type_id`: the database accepts it (probe on the scratch database). The application's `CTIIsCoherent` refuses it before the insert. (src: backend/queries/tickets.sql:57)
3. A duplicate link in the same direction is refused by `ticket_links_unique`. The store maps the violation to `ErrLinkAlreadyExists`. (src: backend/internal/database/ticketstore/ticketstore.go#Store.CreateLink)
4. The same pair of tickets linked in the reverse direction with the same type is accepted by the database (probe on the scratch database). (src: backend/internal/database/migrations/000001_init.up.sql:150)
   > [!question] Migration `000001` says the unique key "prevents duplicate bidirectional links by canonicalising order", but nothing canonicalises the order and the key is directional. No test pins either behaviour. (src: backend/internal/database/migrations/000001_init.up.sql:149)
5. Deleting a status that a ticket still holds is refused by the foreign key `tickets_status_id_fkey` (`RESTRICT`). (src: backend/internal/database/migrations/000001_init.up.sql:118)
6. The database accepts a reply of any length. A direct insert with more than 50,000 characters is stored whole, and only its first 50,000 characters are searched. The application refuses a reply longer than `MaxReplyLength` (50,000 bytes) before the insert. Bytes are at least characters, so a reply the application accepts has at most 50,000 characters and the trigger's cut never applies to it. (src: backend/internal/database/migrations/000062_reply_search.up.sql:36) (src: backend/internal/domain/ticket/service.go#Service.addReply) (test: backend/internal/database/migration_000062_reply_search_test.go#TestMigration062_TriggerBoundsALongReply)
7. The database holds one copy row per account per ticket, whatever address the row uses: a second row for the same account under another address is refused by `ticket_ccs_ticket_user`. (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_UniqueLinkedAccountPerTicket)
8. A copy's link cannot name a copy row on another ticket: the composite foreign key refuses it. (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_CompositeFKRefusesACCLinkToAnotherTicket)
9. A staff-added copy row without the staff grant, and a read-only row without a grant, are refused by the CHECKs. (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_ChecksRefuseAStaffRowWithoutGrant) (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_ChecksRefuseReadOnlyWithoutGrant)
10. A soft delete of a user keeps the linked copy row (inert, see `GetLinkedTicketCC`) and the address's opt-out row. A hard delete removes the copy row by cascade and keeps the opt-out row. (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_OptOutSurvivesUserSoftDelete)

## Flows

The ticket's status moves, as the code allows them. Staff and admin change a status through
`updateStatusInTx` (PATCH and MCP), `resolveInTx` (Resolve, resolve as duplicate), `close` and
`Reopen`; a requester's, guest's or copy recipient's reply and the auto-close sweep go through the same timestamp
rule. The full rule set, with the refusals, is in [[ticket-lifecycle]]. The diagram does not draw the required-to-resolve gate: a person's move out of an open status into Resolved or Closed can be refused while a required field is empty (see [[data-custom-fields]] Rule 23).

```mermaid
stateDiagram-v2
    [*] --> New : create or follow-up, history row with no previous status
    New --> Open : staff or admin status change
    Open --> New : staff or admin status change
    Open --> Open : staff or admin move to another active custom status
    New --> Resolved : staff or admin status change, resolve, resolve as duplicate
    Open --> Resolved : staff or admin status change, resolve, resolve as duplicate
    New --> Closed : admin status change or close
    Open --> Closed : admin status change or close
    Resolved --> New : staff or admin status change; requester, guest or copy reply in window, target New
    Resolved --> Open : staff or admin status change; requester, guest or copy reply in window, target custom
    Resolved --> Resolved : resolve with new notes
    Resolved --> Closed : auto-close sweep after the window, admin status change or close
    Closed --> New : status change or POST reopen, if closed_reopen_policy allows the role
    Closed --> Open : status change or POST reopen, if closed_reopen_policy allows the role
    Closed --> Resolved : status change, resolve, resolve as duplicate, if closed_reopen_policy allows the role
```

Caption: the status moves the code allows, between four groups: New, Open (any active custom
status, including In Progress, Pending and admin-made statuses), Resolved and Closed. Staff and
admin may move a ticket between any of them by a status change; only an admin sets Closed by a
status change (`CanTransitionStatus`) or by the close button (`Server.handleCloseTicket`); the
auto-close sweep closes Resolved tickets with no actor check. A requester, a guest or a copy
recipient moves a ticket only by a reply inside the reopen window, and only from Resolved to the reopen target
status (New unless an administrator picked another; an unknown or inactive target falls back to
New). Leaving Closed, by a status change, a resolve or `Reopen`, needs `closed_reopen_policy` to
allow the actor's role (`forceReopenGate`, `CanForceReopen`), never a requester's. A move into an
inactive status is refused, unless the ticket already holds it. A status change that repeats the
current status is not drawn; it writes nothing. (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (src: backend/internal/domain/ticket/service.go#Service.close) (src: backend/internal/domain/ticket/service.go#Service.Reopen) (src: backend/internal/domain/ticket/service.go#Service.resolveInTx) (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus) (src: backend/internal/domain/ticket/ticket.go#CanForceReopen)

## Interfaces

Not applicable: this note describes tables. The REST and MCP surfaces that write them are in
[[ticket-lifecycle]], [[follow-ups-and-linked-tickets]] and [[followers-and-activity]].

## Configuration

Not applicable: no setting changes the schema of these tables. Settings that change how the
rows are written (`reopen_window_days`, `closed_reopen_policy`, `reopen_target_status_name`)
are in [[settings-keys]].

## Events and audit

Every status change writes a `ticket_status_history` row and an `audit_log` row in one
transaction (see [[data-audit]]). (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx)

## Security notes

A requester's reads and writes are limited by the application, not by the schema. The schema
does not hide a reply's internal flag or a follower's details from anyone; the list queries and
the visibility rules do. See [[requester-view-and-visibility]].

## Tests that pin it

- `backend/internal/database/database_test.go#TestTicketStore_TypeCategoryMismatch`: the composite type-category key.
- `backend/internal/database/ticket_followers_test.go#TestTicketFollowers_Store`: follower rows.
- `backend/internal/database/migration_000068_done_at_index_test.go#TestMigration068_TicketsDoneAtIndex`: the done-at index.
- `backend/internal/database/migration_000062_reply_search_test.go#TestMigration062_TriggerBoundsALongReply`: the reply trigger and its 50,000-character limit.
- `backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_NoStatusChangeLeavesIt`: Closed is terminal.
- `backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_ChecksRefuseAStaffRowWithoutGrant`: the two flag CHECKs on `ticket_ccs`.
- `backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_UniqueLinkedAccountPerTicket`: one copy row per account per ticket.
- `backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_CompositeFKRefusesACCLinkToAnotherTicket`: a copy's link names a row on its own ticket only.
- `backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_OptOutSurvivesUserSoftDelete`: the opt-out row outlives the account.
- `backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_DeletingACCRowKeepsItsRepliesAndFiles`: a removed copy keeps its replies and files.
- `backend/internal/domain/ticket/cc_link_reply_test.go#TestAddCopyReplyByLink_TheCopyReplies`: a copy with "can reply" replies by its link.

## Rebuild checklist

- [x] Every table in the group is an H2
- [x] Every column: type, null, default, constraints, introducing migration
- [x] Every index, foreign key (with ON DELETE), CHECK and trigger listed
- [x] Data-repair migrations explained
- [x] Query file and store package named
- [x] Chapters that use each table linked
- [x] Diagram matches the foreign keys

## ticket_seq

A sequence, not a table. It numbers tickets. `CREATE SEQUENCE ticket_seq START 1` with no
other options: bigint, increment 1, no cycle, cache 1. (src: backend/internal/database/migrations/000001_init.up.sql:107)

- **Read by**: `SELECT nextval('ticket_seq')::bigint` (`NextTicketSeq`), called by `Store.NextSeq`. (src: backend/queries/tickets.sql:1) (src: backend/internal/database/ticketstore/ticketstore.go#Store.NextSeq)
- **When**: inside the create transaction, after the classification checks, so a refused create takes no number. (test: backend/internal/domain/ticket/followup_limits_test.go#TestCreate_TheTrackingNumberIsTakenInsideTheTransaction)
- **Gaps**: a rolled-back create still uses its number, so gaps are normal. (src: backend/internal/domain/ticket/service.go#Service.create)

## statuses

The status list. Each ticket points at one row, and each status change names two rows.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 |
| `name` | `text` | no | none | unique (`statuses_name_key`) | 000001 |
| `kind` | `text` | no | `'custom'` | CHECK in (`system`, `custom`) | 000001 |
| `sort_order` | `integer` | no | `0` | none | 000001 |
| `color` | `text` | no | `'#6b7280'` | none (no format check) | 000001 |
| `active` | `boolean` | no | `true` | none | 000007 |

A status row is one row per name. The migration seeds five: New (system, sort 1), In Progress
(custom, 2), Pending (custom, 3), Resolved (system, 98) and Closed (system, 99). The fixed
`id`s are not set; the seed takes the defaults, and the code finds the rows by name. The seed sets these colours: New `#6366f1`, In Progress `#f59e0b`, Pending `#8b5cf6`, Resolved `#10b981`, Closed `#6b7280`. (src: backend/internal/database/migrations/000001_init.up.sql:96)

- **Primary key**: `id`.
- **Indexes**: `statuses_pkey` (unique on `id`); `statuses_name_key` (unique on `name`).
- **Foreign keys**: none on this table. Referenced by `tickets.status_id` (`RESTRICT`) and by `ticket_status_history.from_status_id` and `to_status_id` (`NO ACTION`). (src: backend/internal/database/migrations/000001_init.up.sql:118)
- **CHECK constraints**: `statuses_kind_check`: `kind IN ('system', 'custom')`. (src: backend/internal/database/migrations/000001_init.up.sql:90)
- **Triggers**: none.
- **Data-repair migrations**: `000028` takes a `SHARE` lock on this table and aborts if a system status is missing or renamed. It updates no status row. (src: backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql:78)
- **Writers and queries**: `backend/queries/statuses.sql` (`CreateStatus`, `UpdateStatus`, `DeleteStatus`, `ListStatuses`, and the counts). Store: `ticketstore` (`Store.CreateStatus`, `Store.UpdateStatus`, `Store.DeleteStatus`). Service: `ticket.Service.AddStatus`, `SaveStatus`, `RemoveStatus`. HTTP: `Server.handleCreateStatus`, `Server.handleUpdateStatus`, `Server.handleDeleteStatus`. (src: backend/internal/database/ticketstore/ticketstore.go#Store.DeleteStatus) (src: backend/internal/server/handler_admin_statuses.go#Server.handleCreateStatus)
- **Lifecycle**: `LoadSystemStatuses` reads New, Resolved and Closed by name at start-up and fails start-up if one is missing. It does not check the kind. (src: backend/internal/domain/ticket/service.go#Service.LoadSystemStatuses) Pending is matched by name in the SLA pause rule, so renaming it stops the pause. (src: backend/internal/domain/ticket/ticket.go#StatusNamePending) A retired (`active = false`) status takes no new ticket and no move into it; a ticket already in it may leave. (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx)
- **Enforced by the database**: unique name; kind in its CHECK; the foreign keys that stop a status in use from being deleted.
- **Enforced only by the application**: a system status is not renamed (`SaveStatus` refuses it), not deactivated (`Server.handleUpdateStatus` refuses it before `SaveStatus`) and not deleted (`RemoveStatus` refuses it; `DeleteStatus` filters on kind); a new status is created with kind `custom` (`Server.handleCreateStatus` sets it; `AddStatus` does not). A status name or colour that is not valid UTF-8, or holds a NUL byte, is refused (`checkStatusText`, `CheckFreeText`). (src: backend/internal/server/handler_admin_statuses.go#Server.handleUpdateStatus)  (src: backend/internal/domain/ticket/service.go#checkStatusText)
- **Sort order range**: a status's `sort_order` outside the range of a 32-bit integer (below -2,147,483,648 or above 2,147,483,647) is refused on create and on update with a validation error (400 `bad_request`) instead of being wrapped by the `int32` cast; the value at either bound is accepted. (src: backend/internal/domain/ticket/service.go#checkStatusSortOrder) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestStatus_SortOrderOutOfRangeIsErrValidation) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestStatus_SortOrderAtTheInt32BoundsIsAccepted)
- **Used by**: [[ticket-model-and-statuses]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[sla-tracking]].

## tickets

The ticket. One row is one request for help, from its opening to the present. The row is
overwritten as the ticket changes; the history of its changes is kept in other tables.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 |
| `tracking_number` | `text` | no | none | unique (`tickets_tracking_number_key`) | 000001 |
| `subject` | `text` | no | none | none (500-byte cap, counted with `len()`, is in the application) | 000001 |
| `description` | `text` | no | `''` | none (50,000-byte cap, counted with `len()`, is in the application) | 000001 |
| `category_id` | `uuid` | no | none | FK `categories`, RESTRICT | 000001 |
| `type_id` | `uuid` | yes | none | FK `types`, RESTRICT; composite key with `category_id` | 000001, 000013 |
| `item_id` | `uuid` | yes | none | FK `items`, RESTRICT | 000001 |
| `priority` | `text` | no | `'medium'` | CHECK in (`critical`, `high`, `medium`, `low`) | 000001 |
| `status_id` | `uuid` | no | none | FK `statuses`, RESTRICT | 000001 |
| `assignee_user_id` | `uuid` | yes | none | FK `users`, SET NULL | 000001 |
| `assignee_group_id` | `uuid` | yes | none | FK `groups`, RESTRICT (SET NULL before 000081) | 000001, 000081 |
| `reporter_user_id` | `uuid` | yes | none | FK `users`, SET NULL | 000001 |
| `guest_email` | `text` | yes | none | none | 000001 |
| `resolution_notes` | `text` | yes | none | none | 000001 |
| `resolved_at` | `timestamptz` | yes | none | none | 000001 |
| `closed_at` | `timestamptz` | yes | none | none | 000001 |
| `created_at` | `timestamptz` | no | `now()` | none | 000001 |
| `updated_at` | `timestamptz` | no | `now()` | none; no trigger keeps it current | 000001 |
| `guest_name` | `text` | no | `''` | none | 000005 |
| `guest_phone` | `text` | no | `''` | none | 000005 |
| `search_vector` | `tsvector` | yes | generated | `GENERATED ALWAYS AS ... STORED`: `setweight(to_tsvector('english', COALESCE(subject, '')), 'A') \|\| setweight(to_tsvector('english', COALESCE(description, '')), 'B')` | 000014 |
| `pending_since` | `timestamptz` | yes | none | none; start of the open Pending interval | 000025 |
| `sla_paused_seconds` | `bigint` | no | `0` | CHECK `>= 0` | 000025 |
| `reopen_count` | `integer` | no | `0` | CHECK `>= 0` | 000047 |
| `last_reopened_at` | `timestamptz` | yes | none | none | 000047 |
| `paused_seconds_at_last_reopen` | `bigint` | no | `0` | CHECK `>= 0` | 000047 |
| `description_format` | `text` | no | none (dropped after backfill) | CHECK in (`plain`, `markdown`) | 000055 |
| `source_channel` | `text` | no | none (dropped after backfill) | CHECK in (`web`, `api`, `mcp`, `guest`, `phone`) | 000056 |
| `reply_tsv_public` | `tsvector` | yes | none | words of the public replies, kept by a trigger on `ticket_replies`; for search only | 000104 |
| `reply_tsv_internal` | `tsvector` | yes | none | words of the internal notes, kept the same way | 000104 |

The two format and channel columns have no default: every insert names them (see
migration `000055` and `000056` for why; both backfilled existing rows, `000056` with `'web'`,
which the file says invents history for API and MCP tickets). (src: backend/internal/database/migrations/000056_ticket_source_channel.up.sql:1)

- **Primary key**: `id`.
- **Indexes** (15 besides the key): `tickets_tracking_number_key` (unique); `tickets_status_idx` (`status_id`); `tickets_reporter_idx` (`reporter_user_id`, partial `IS NOT NULL`); `tickets_assignee_user_idx` (`assignee_user_id`, partial); `tickets_assignee_group_idx` (`assignee_group_id`, partial); `tickets_created_at_idx` (`created_at DESC`); `tickets_updated_at_idx` (`updated_at DESC`); `tickets_category_id_idx` (`category_id`); `tickets_type_id_idx` (`type_id`, partial `IS NOT NULL`); `tickets_resolved_at_open_idx` (`resolved_at`, partial `closed_at IS NULL`, for the auto-close sweep); `tickets_done_at_idx` (`COALESCE(resolved_at, closed_at)`); `tickets_search_vector_idx` (GIN); `tickets_tracking_number_trgm_idx` (GIN, trigram); `tickets_guest_name_trgm_idx` and `tickets_guest_email_trgm_idx` (GIN, trigram). (src: backend/internal/database/migrations/000021_search_indexes.up.sql:17) (src: backend/internal/database/migrations/000068_tickets_done_at_index.up.sql:14)
- **Foreign keys**: `category_id` to `categories(id)`, RESTRICT. `type_id` to `types(id)`, RESTRICT, and the composite `(category_id, type_id)` to `types(category_id, id)` with no ON DELETE clause, so NO ACTION. `item_id` to `items(id)`, RESTRICT. `status_id` to `statuses(id)`, RESTRICT. `assignee_user_id` and `reporter_user_id` to `users(id)`, SET NULL. `assignee_group_id` to `groups(id)`, RESTRICT from migration 000081 (SET NULL before it). (src: backend/internal/database/migrations/000001_init.up.sql:114) (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:22) (src: backend/internal/database/migrations/000081_group_archive.up.sql:9)
- **CHECK constraints**: `ticket_reporter_or_guest` (`reporter_user_id IS NOT NULL OR guest_email IS NOT NULL`); `tickets_priority_check`; `tickets_description_format_check`; `tickets_source_channel_check`; `tickets_sla_paused_seconds_check`; `tickets_reopen_count_check`; `tickets_paused_seconds_at_last_reopen_check`. (src: backend/internal/database/migrations/000001_init.up.sql:117) (src: backend/internal/database/migrations/000055_text_format.up.sql:14)
- **Triggers**: none. (The only trigger in the schema is on `ticket_replies`.)
- **Data-repair migrations that touched this table**:
  - `000025` backfills `pending_since` for every ticket now in Pending, from its latest status-history row. Pause intervals that closed before the migration are not rebuilt. (src: backend/internal/database/migrations/000025_sla_pause.up.sql:23)
  - `000028` repairs the resolution timestamps of the three system statuses: it clears `resolved_at` outside Resolved and Closed, sets `resolved_at` on a Resolved ticket that lacks it (from its history, or from `updated_at` when there is no history), clears `closed_at` outside Closed, and sets `closed_at` on a Closed ticket that lacks it. It repairs `sla_records` too. (src: backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql:476)
  - `000053` moves open tickets (neither resolved nor closed) off a user who was deleted under 1.2.x, writes an `unassigned` audit entry for each with no actor. (src: backend/internal/database/migrations/000053_unassign_deleted_assignees.up.sql:26)
  - `000055` and `000056` backfill existing rows with a default, then drop the default. (src: backend/internal/database/migrations/000056_ticket_source_channel.up.sql:21)
- **Queries**: `backend/queries/tickets.sql` (`CreateTicket`, `GetTicketByID`, `GetTicketByIDForUpdate` with `FOR UPDATE`, `GetTicketByTrackingNumber`, `UpdateTicket`, `UpdateTicketCTI`, `UnassignTicketsForUser`, `ListResolvedTicketsBefore`, `ListTicketsFiltered`, and the KPI queries). Store: `ticketstore` (`Store.Create`, `Store.Update`, `Store.GetByIDForUpdate`). (src: backend/queries/tickets.sql:35) (src: backend/internal/database/ticketstore/ticketstore.go#Store.Update)
- **Writers**: `UpdateTicket` overwrites every mutable column the lifecycle code owns in one statement: subject, description, type, item, priority, status, assignees, resolution notes, the three timestamps, the SLA pause and reopen columns. It does not touch `category_id` (`UpdateTicketCTI` does), the reporter, the guest fields, the format or the channel. Every status door reads the row with `FOR UPDATE` first, so two writers serialise. (src: backend/queries/tickets.sql:35) (src: backend/queries/tickets.sql:16)
- **Lifecycle**: created with status New and no timestamps; the status moves as the diagram in Flows shows. `resolved_at` is stamped on entry to Resolved from any other status; a move from Resolved to Resolved keeps it when it is already set. Entry to Resolved also clears `closed_at`. Entry to Closed leaves `resolved_at` alone, and `closed_at` is stamped on entry to Closed only when it is not already set. Entry to any status that is neither Resolved nor Closed, New included, clears both `resolved_at` and `closed_at`. (src: backend/internal/domain/ticket/service.go#applyStatusTimestamps)
- **Enforced by the database**: the reporter-or-guest rule; the type-category key; the enumerations; the non-negative counters; the unique tracking number; the foreign keys (including RESTRICT on category, group (from `000081`), item and status, and the `tickets.status_id` block on deleting a status in use).
- **Enforced only by the application**: the status moves and their permissions (`CanTransitionStatus`, `CanAccessUpdate`); the timestamps' consistency with the status; the item-to-type check (`CTIIsCoherent`); the length caps (500 bytes for the subject, 50,000 bytes for the description, counted with `len()`); the rule that a closed ticket takes no requester reply. (src: backend/internal/domain/ticket/ticket.go#CanAccessUpdate) (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus)
- **Used by**: [[ticket-model-and-statuses]], [[ticket-lifecycle]], [[follow-ups-and-linked-tickets]], [[requester-view-and-visibility]], [[ticket-search]], [[ticket-list-views-and-filters]], [[sla-tracking]], [[cti-classification]], [[pkg-ticket]].

## ticket_replies

A message on a ticket's thread, from a staff member, the reporter, a guest or a copy recipient. An internal note
is a reply with `internal = true`, which only staff may read. A reply is never edited or
deleted by the application; a correction is a new reply (DESIGN.md, section "Tickets (v1)").

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 |
| `ticket_id` | `uuid` | no | none | FK `tickets`, CASCADE | 000001 |
| `author_id` | `uuid` | yes | none | FK `users`, SET NULL; null when no account wrote the reply: a guest's reply, or a copy recipient's reply by its link. A copy signed in to its account writes its account id here, and its reply also has `by_cc` true. The `CreateReply` query comment says only a guest's reply is null; it predates copies. (src: backend/internal/domain/ticket/actor.go#GuestActor) (src: backend/internal/domain/ticket/actor.go#ActorOf) | 000001 |
| `body` | `text` | no | none | none (50,000-byte cap, counted with `len()`, is in the application) | 000001 |
| `internal` | `boolean` | no | `false` | none | 000001 |
| `created_at` | `timestamptz` | no | `now()` | none | 000001 |
| `notify_customer` | `boolean` | no | `true` | none | 000006 |
| `body_format` | `text` | no | none (dropped after backfill) | CHECK in (`plain`, `markdown`) | 000055 |
| `body_tsv` | `tsvector` | yes | none | set by trigger and by the reply-index fill | 000062 |
| `cc_id` | `uuid` | yes | none | FK `ticket_ccs(id)`, SET NULL; names the copy row of a copy recipient's reply, and is cleared when that row is removed | 000079 |
| `cc_email` | `text` | yes | none | none; the copy's address, read from its row when the reply is written; not cleared when the row is removed | 000079 |
| `by_cc` | `boolean` | no | `false` | none; the side of the reply, set when it is written and never changed | 000079 |

Column `guest_token` (created in `000001`, never written) is dropped by `000022`; the column
order keeps a gap at position 4. (src: backend/internal/database/migrations/000022_guest_access_tokens.up.sql:50)

- **Primary key**: `id`.
- **Indexes**: `ticket_replies_pkey`; `ticket_replies_ticket_idx` (`ticket_id`); `ticket_replies_cc_id` (`cc_id`, partial `WHERE cc_id IS NOT NULL`, from `000079`, so removing a copy row does not scan the replies). (src: backend/internal/database/migrations/000001_init.up.sql:171) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:56) (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_CCReferencesAreIndexed) The reply-search indexes are on `tickets` (`reply_tsv_public`, `reply_tsv_internal`), built by the server after start-up, not by a migration. See [[search-and-indexes]]. (src: backend/internal/database/replyindex/replyindex.go#Preparer.prepare)
- **Foreign keys**: `ticket_id` to `tickets(id)`, CASCADE; `author_id` to `users(id)`, SET NULL; `cc_id` to `ticket_ccs(id)`, SET NULL. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:49)
- **CHECK constraints**: `ticket_replies_body_format_check`.
- **Trigger**: `ticket_replies_body_tsv_trg`, `BEFORE INSERT OR UPDATE OF body`, runs `ticket_replies_body_tsv()`, which sets `body_tsv` to `to_tsvector('english', left(NEW.body, 50000))`. The reply-index fill sets `body_tsv` itself, and its update does not name `body`, so the trigger does not fire for it. (src: backend/internal/database/migrations/000062_reply_search.up.sql:36) (src: backend/internal/database/migrations/000062_reply_search.up.sql:44)
- **Data-repair migrations**: none. The fill of `body_tsv` for old rows runs in the server after start-up (`replyindex`); a reply too long for a `tsvector` is stored with an empty `body_tsv` so the fill can move past it. (src: backend/internal/database/replyindex/replyindex.go#Preparer.fillRowsOneByOne)
- **Queries**: `backend/queries/tickets.sql` (`CreateReply`, `ListReplies`); `backend/queries/ticket_reply_search.sql` (`ReplyMatchesForTickets`, `ReplySearchReady`). Store: `ticketstore.Store.CreateReply`. (src: backend/internal/database/ticketstore/ticketstore.go#Store.CreateReply)
- **Lifecycle**: one insert per reply. A requester's, guest's or copy recipient's reply on a Resolved ticket inside the reopen window also moves the ticket to the reopen target status in the same transaction. (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/actor.go#Actor.RequesterSide) A copy recipient's reply names its copy row and its side in the same insert, so `by_cc` is fixed when the reply is written. (src: backend/queries/tickets.sql:170)
- **Enforced by the database**: the foreign keys, the body-format CHECK, the `body_tsv` trigger.
- **Enforced only by the application**: append-only (the database accepts `UPDATE` and `DELETE`; probe on the scratch database: an `UPDATE` of `body` succeeded). Internal notes are hidden from requesters in the read path (`VisibleReplies`). The 50,000-byte cap (`MaxReplyLength`, counted with `len()`), and the refusal of a reply body that is not valid UTF-8 or holds a NUL byte (`CheckReplyText`, `CheckFreeText`). (src: backend/internal/domain/ticket/service.go#CheckReplyText) (src: backend/internal/domain/ticket/ticket.go#VisibleReplies)
- **Used by**: [[ticket-lifecycle]], [[ticket-search]], [[text-formatting]], [[requester-view-and-visibility]].

## ticket_status_history

One row per status change of a ticket, including the first status a ticket is created with.
The rows are never deleted by the application.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000008 |
| `ticket_id` | `uuid` | no | none | FK `tickets`, CASCADE | 000008 |
| `from_status_id` | `uuid` | yes | none | FK `statuses`, NO ACTION; null on the first row | 000008 |
| `to_status_id` | `uuid` | no | none | FK `statuses`, NO ACTION | 000008 |
| `changed_by_user_id` | `uuid` | yes | none | FK `users`, NO ACTION; null for a system change | 000008 |
| `changed_by_role` | `text` | yes | none | CHECK `ticket_status_history_changed_by_role_check` (admin, staff or user, or NULL). The role `changed_by_user_id` held when the row was written; NULL for a system change, and for a row written before 000098, which is read from the snapshot (see *Role stamps* in `data-audit.md`) | 000098 |
| `role_stamped` | `boolean` | no | `true` for a new row; `false` for a row written before 000098 | Set by the insert trigger. `false` marks a row with no stamp by design; the presence CHECK needs it and readers do not use it (see *Role stamps* in `data-audit.md`) | 000098 |
| `created_at` | `timestamptz` | no | `NOW()` | none; the application passes its own time | 000008 |

- **Primary key**: `id`.
- **Indexes**: `ticket_status_history_pkey`; `idx_ticket_status_history_ticket_id` (`ticket_id, created_at`), which serves the history list.
- **Role stamp** (#888): `changed_by_role` is stamped from `changed_by_user_id` by a `BEFORE INSERT` trigger (`ticket_status_history_stamp_role_trg`). Rows written before the upgrade are not backfilled; they are read from the snapshot taken when the upgrade ran, by `audit_role_read` (see *Role stamps* in `data-audit.md`). A role change writes no row here.
- **Foreign keys**: `ticket_id` to `tickets(id)`, CASCADE. `from_status_id` and `to_status_id` to `statuses(id)` with no ON DELETE clause, so NO ACTION. `changed_by_user_id` to `users(id)`, no ON DELETE clause, so NO ACTION. (src: backend/internal/database/migrations/000008_ticket_status_history.up.sql:1)
- **CHECK constraints**: `ticket_status_history_changed_by_role_check` (admin, staff or user, or NULL) and `ticket_status_history_changed_by_role_present` (`changed_by_user_id IS NULL OR changed_by_role IS NOT NULL OR NOT role_stamped`), both NOT VALID.
- **Triggers**: `ticket_status_history_stamp_role_trg`, `BEFORE INSERT`, which stamps `changed_by_role` and `role_stamped` (#888). No other trigger on this table.
- **Data-repair migrations**: `000025` and `000028` read this table to rebuild timestamps; they do not write it.
- **Queries**: `backend/queries/status_history.sql` (`CreateStatusHistoryEntry`, `ListTicketStatusHistory`); `backend/queries/statuses.sql#CountStatusHistoryByStatus`. Store: `ticketstore.Store.CreateStatusHistoryEntry`. (src: backend/internal/database/ticketstore/ticketstore.go#Store.CreateStatusHistoryEntry)
- **Writers**: every status door writes a row in the same transaction as the ticket update: create (from no status), status change, Resolve and resolve as duplicate, Close and the auto-close sweep (both through the unexported `close`), Reopen, and a requester's, guest's or copy recipient's reply that reopens. Every door after create writes it through `Service.moveStatus`. `created_at` is the time the application reads when it builds the row, not the column default `NOW()`. (src: backend/internal/domain/ticket/service.go#statusHistoryEntry)
- **Enforced by the database**: the foreign keys. A status with a history row cannot be deleted, and neither can a user named as `changed_by_user_id`.
- **Enforced only by the application**: a row is written for every change (no trigger does it). A repeat of the current status writes nothing: `close` skips a ticket already Closed, a status change (PATCH or MCP) to the status the ticket already holds returns early, and Resolve with unchanged notes writes nothing. The one exception is Resolve with new notes, which writes a row from Resolved to Resolved. (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (test: backend/internal/domain/ticket/resolve_idempotency_test.go#TestResolve_DifferentNotesUpdateOnReResolve)
- **Used by**: [[ticket-lifecycle]], [[ticket-model-and-statuses]], [[data-audit]].

> [!question] The three foreign keys are `NO ACTION` while every other user reference on ticket data is `SET NULL`. On the scratch database a status with a history row could not be deleted, as the NO ACTION rule predicts. The user case could not be isolated, because a `SET NULL` on `tickets.reporter_user_id` fails first (see the open questions below). The `erd-overview` open question asks the same thing. (src: backend/internal/database/migrations/000008_ticket_status_history.up.sql:1)

## ticket_links

A typed, directed link between two tickets. The source is the parent for `parent_child`. A
follow-up is a `parent_child` link whose `follow_up` flag is true.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `source_ticket_id` | `uuid` | no | none | FK `tickets`, CASCADE; part of unique key | 000001 |
| `target_ticket_id` | `uuid` | no | none | FK `tickets`, CASCADE; part of unique key | 000001 |
| `link_type` | `text` | no | none | CHECK in (`related_to`, `parent_child`, `caused_by`, `duplicate_of`) | 000001 |
| `follow_up` | `boolean` | no | `false` | none | 000064 |

- **Primary key**: none. The table has no primary key. (src: backend/internal/database/migrations/000001_init.up.sql:143)
- **Indexes**: `ticket_links_unique`, a unique index on `(source_ticket_id, target_ticket_id, link_type)`. `ticket_links_target_idx` on `(target_ticket_id)`, added by migration `000092`, serves a lookup by target alone.
- **Foreign keys**: `source_ticket_id` and `target_ticket_id` to `tickets(id)`, both CASCADE.
- **CHECK constraints**: `ticket_links_link_type_check`; `ticket_links_no_self_link` (`source_ticket_id <> target_ticket_id`). (src: backend/internal/database/migrations/000001_init.up.sql:146)
- **Triggers**: none.
- **Data-repair migrations**: `000064` sets `follow_up = true` on existing `parent_child` links only where both tickets have the same reporter user or the same guest email (the guest emails are compared with `lower()`, so case is ignored). Links made by hand between different requesters stay false. (src: backend/internal/database/migrations/000064_ticket_links_follow_up.up.sql:22)
- **Queries**: `backend/queries/tickets.sql` (`CreateTicketLink`, `DeleteTicketLink`, `ListTicketLinks`). Store: `ticketstore.Store.CreateLink`, `DeleteLink`, `ListLinks`. (src: backend/internal/database/ticketstore/ticketstore.go#Store.DeleteLink)
- **Writers**: `AddLink` (staff; a requester cannot link), `RemoveLink`, and the follow-up path, which writes `follow_up = true`. (src: backend/internal/domain/ticket/service.go#Service.AddLink) (src: backend/internal/domain/ticket/service.go#Service.CreateFollowUp)
- **Lifecycle**: the link is created and deleted; it is never updated. `refuseSecondFollowUp` counts only the `follow_up` links out of a closed ticket. (src: backend/internal/domain/ticket/service.go#Service.refuseSecondFollowUp)
- **Enforced by the database**: the two foreign keys; no self link; the four link types; no repeated link in one direction.
- **Enforced only by the application**: the link is staff-only; both tickets are locked in a fixed order (`lockLinkPair`) to avoid deadlocks; the reverse-direction duplicate is not prevented (see the edge case above).
- **Used by**: [[follow-ups-and-linked-tickets]], [[ticket-lifecycle]].

## ticket_followers

People who asked to hear about a ticket's activity without holding it.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `ticket_id` | `uuid` | no | none | FK `tickets`, CASCADE; part of primary key | 000046 |
| `user_id` | `uuid` | no | none | FK `users`, CASCADE; part of primary key | 000046 |
| `created_at` | `timestamptz` | no | `now()` | none | 000046 |

- **Primary key**: `(ticket_id, user_id)`.
- **Indexes**: `ticket_followers_pkey`; `ticket_followers_user_idx` (`user_id`), which serves the cascade from a user and "which tickets does this person follow". (src: backend/internal/database/migrations/000046_ticket_followers.up.sql:18)
- **Foreign keys**: `ticket_id` to `tickets(id)` CASCADE; `user_id` to `users(id)` CASCADE. The migration's comment says the cascades are for hard deletes only; users are soft-deleted, so a departed follower's row stays. (src: backend/internal/database/migrations/000046_ticket_followers.up.sql:9)
- **CHECK constraints**: none.
- **Triggers**: none.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/ticket_followers.sql` (`AddTicketFollower`, `RemoveTicketFollower`, `ListTicketFollowers`, `ListMailableTicketFollowers`). Store: `ticketstore.Store.AddFollower`, `RemoveFollower`, `ListFollowers`, `ListMailableFollowerIDs`. (src: backend/internal/database/ticketstore/followers.go#Store.AddFollower)
- **Writers**: `Service.Follow` and `Unfollow` act on the caller's own row. `AddFollower` and `RemoveFollower` act on another person's row and need staff or admin. A follower must be an assignable user (active staff or admin, not a service account). (src: backend/internal/domain/ticket/followers.go#Service.setFollowing) (src: backend/internal/domain/ticket/followers.go#Service.CanFollow)
- **Lifecycle**: a follower is removed when the ticket is assigned away from them (`dropAssigneeFollow`) and when a user is unassigned on deletion. Soft-deleted followers are left out of the list queries; their rows stay. (src: backend/internal/domain/ticket/followers.go#dropAssigneeFollow)
- **Enforced by the database**: one row per person per ticket; the two foreign keys.
- **Enforced only by the application**: who may follow and whose follows may be changed; a deleted or disabled account is filtered in the mailing query.
- **Used by**: [[followers-and-activity]].

## tags

A tag name. Tags are shared across tickets; a tag is never removed, only soft-deleted.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000004 |
| `name` | `text` | no | none | unique (`tags_name_key`); the comment says always lower case, the schema does not check it | 000004 |
| `created_at` | `timestamptz` | no | `now()` | none | 000004 |
| `deleted_at` | `timestamptz` | yes | none | NULL means live | 000004 |

- **Primary key**: `id`.
- **Indexes**: `tags_pkey`; `tags_name_key` (unique on `name`); `tags_active_idx` (`name`, partial `WHERE deleted_at IS NULL`). The non-unique `tags_name_idx` created by `000004` is dropped by `000021` because the unique key already indexes `name`. (src: backend/internal/database/migrations/000021_search_indexes.up.sql:42)
- **Foreign keys**: none on this table. Referenced by `ticket_tags.tag_id`, CASCADE.
- **CHECK constraints**: none.
- **Triggers**: none.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/tags.sql` (`ListActiveTags`, `ListAllTags`, `SearchActiveTags`, `GetTagByName`, `CreateTag`, `SoftDeleteTag`, `RestoreTag`). Store: `tagstore.Store.Create`, `SoftDelete`, `Restore`, `GetByName`. (src: backend/internal/database/tagstore/tagstore.go#Store.SoftDelete)
- **Writers**: `tag.Service.Resolve` refuses a name with a NUL byte before the store is asked (`ErrValidation`), lower-cases and trims the name, then finds it or creates it: it creates only when `GetByName` answers `tag.ErrNotFound` (no row; any other lookup error is returned), and `CreateTag` is `INSERT ... ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name RETURNING *`, so two requests adding the same new name at once both get the one row and neither fails on `tags_name_key` (S-9). A deleted row, found or created, is `ErrDeleted`. (src: backend/internal/domain/tag/service.go#Service.Resolve) (src: backend/internal/database/tagstore/tagstore.go#Store.GetByName) (src: backend/queries/tags.sql:13) (test: backend/internal/database/tagstore/race_test.go#TestResolve_ConcurrentNewNameBothGetTheSameTag) (test: backend/internal/database/tagstore/tagstore_test.go#TestCreate_ExistingNameReturnsTheRow) (test: backend/internal/database/tagstore/tagstore_test.go#TestGetByName_UnknownIsErrNotFound) (test: backend/internal/domain/tag/service_test.go#TestResolve_LookupAndCreate) A soft-deleted tag is refused with `ErrDeleted`; only an administrator restores it (`Server.handleAdminRestoreTag`). (src: backend/internal/domain/tag/service.go#Service.Resolve) (src: backend/internal/server/handler_tags.go#Server.handleAdminRestoreTag)
- **Lifecycle**: created live; soft-deleted (`deleted_at` set once, kept on a second delete); restored by clearing `deleted_at`. The row is never removed, so `ticket_tags` rows keep resolving.
- **Enforced by the database**: unique name; the soft-delete column.
- **Enforced only by the application**: lower case and trimming; the non-empty name; the refusal to use a deleted tag; the administrator-only restore.
  > [!question] The schema accepts a mixed-case tag name (`MixedCase` inserted directly is stored as written); only `Resolve` lower-cases. No test pins the database half.
- **Used by**: [[tags]], [[pkg-tag]].

## ticket_tags

The join: a tag on a ticket.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `ticket_id` | `uuid` | no | none | FK `tickets`, CASCADE; part of primary key | 000004 |
| `tag_id` | `uuid` | no | none | FK `tags`, CASCADE; part of primary key | 000004 |

- **Primary key**: `(ticket_id, tag_id)` (`ticket_tags_pkey`).
- **Indexes**: only the primary key. No index leads with `tag_id`, so "which tickets carry this tag" has no index to use.
- **Foreign keys**: `ticket_id` to `tickets(id)` CASCADE; `tag_id` to `tags(id)` CASCADE. (src: backend/internal/database/migrations/000004_tags.up.sql:13)
- **CHECK constraints**: none.
- **Triggers**: none.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/tags.sql` (`ListTicketTags`, `AddTicketTag` with `ON CONFLICT DO NOTHING`, `RemoveTicketTag`). Store: `tagstore.Store.AddToTicket`, `RemoveFromTicket`. (src: backend/internal/database/tagstore/tagstore.go#Store.AddToTicket)
- **Writers**: `tag.Service.AddToTicket` and `RemoveFromTicket`. A soft-deleted tag is not added to a ticket. (src: backend/internal/domain/tag/service.go#Service.AddToTicket)
- **Lifecycle**: rows are added and removed; the join is never updated. A soft-deleted tag keeps its rows.
- **Enforced by the database**: the primary key (one tag once per ticket), the two foreign keys.
- **Enforced only by the application**: the refusal of a deleted tag.
- **Used by**: [[tags]].

## ticket_ccs

One row is one address copied on a ticket (a "copy"). A copy whose `user_id` is set belongs to an
account; a copy without one is an email-only row for an address that has no account yet. The
requester or a staff member adds a copy; a copy can remove itself, and a staff member or the
requester can remove a copy the rules allow. The feature is described in [[copy-recipients]]:
the rules, the copy link and the limits. The table was added by `000079`, and the
columns on the replies, the attachments and the guest links that point at a copy were added by the
same migration. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:5)

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | none | primary key (`ticket_ccs_pkey`). The Go code supplies the id. | 000079 |
| `ticket_id` | `uuid` | no | none | FK `tickets`, CASCADE; `UNIQUE (ticket_id, email)` (`ticket_ccs_ticket_id_email_key`); `UNIQUE (id, ticket_id)` (`ticket_ccs_id_ticket_id_key`) | 000079 |
| `email` | `text` | no | none | CHECK `email = lower(email)` and `octet_length(email) <= 254` (`ticket_ccs_email_check`). The length is in bytes. | 000079 |
| `user_id` | `uuid` | yes | none | FK `users`, CASCADE; null for an email-only copy | 000079 |
| `added_by` | `text` | no | none | CHECK in (`requester`, `staff`) (`ticket_ccs_added_by_check`) | 000079 |
| `can_reply` | `boolean` | no | none | none. The migration's comment says it is true except for a staff-added guest without "Can reply", and that it is never lowered. | 000079 |
| `staff_grant` | `boolean` | no | none | none. A staff or administrator add sets it; it is never cleared. | 000079 |
| `added_by_user_id` | `uuid` | yes | none | FK `users`, SET NULL | 000079 |
| `created_at` | `timestamptz` | no | `now()` | none | 000079 |

- **Primary key**: `id`. There is no default: the application supplies a uuid on every insert. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:6)
- **Indexes**: `ticket_ccs_pkey`; the two unique constraints, each with its own index; `ticket_ccs_ticket_user`, a unique index on `(ticket_id, user_id)` where `user_id` is set, so one account has at most one copy per ticket; `ticket_ccs_user`, on `user_id` where it is set; `ticket_ccs_email_only`, on `email` where `user_id` is null. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:19) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:23)
- **Foreign keys**: `ticket_id` to `tickets(id)`, CASCADE; `user_id` to `users(id)`, CASCADE; `added_by_user_id` to `users(id)`, SET NULL. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:7) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:9) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:17)
- **CHECK constraints**: two table CHECKs, unnamed in the migration (PostgreSQL names them `ticket_ccs_check` and `ticket_ccs_check1`): `added_by <> 'staff' OR staff_grant` (a staff add always sets the staff grant) and `can_reply OR staff_grant` (a copy has at least one of the two). The `added_by` and `email` CHECKs are column checks, named `ticket_ccs_added_by_check` and `ticket_ccs_email_check`. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:15) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:16)
- **Triggers**: none.
- **Data-repair migrations**: none. `000079` has no data step: no copy exists until someone adds one.
- **Referenced by** (added by `000079` in the same migration): `guest_access_tokens (cc_id, ticket_id)` as a composite FK with CASCADE (see [[data-instance-and-misc]]), `ticket_replies.cc_id` with SET NULL (see the `ticket_replies` section above), and `attachments.cc_id` with SET NULL. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:42) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:49) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:52)
- **Queries**: `backend/queries/ticket_ccs.sql`: `InsertTicketCC` (line 1, `ON CONFLICT DO NOTHING`), `UpsertTicketCC` (line 12), `ListTicketCCs` (line 33), `CountTicketCCs` (line 39, read under the ticket row lock), `DeleteTicketCC` (line 45), `GetLinkedTicketCC` (line 62), `ListCopiedTicketIDs` (line 75), `EmailOnlyCCsForUpdate` (line 88), `LockCCUserID` (line 100), `LinkTicketCC` (line 107), `RevokeCCGuestTokens` (line 112), `RepointCCGuestTokens` (line 119), and `GetRevokedCCLinkByTokenHash` (line 128), which reads a revoked copy link that has not expired and joins `ticket_ccs` for the row's account, so `POST /me/cc-link` can find the ticket. Store: `ticketstore.Store.InsertCC`, `UpsertCC`, `ListCCs`, `CountCCs`, `DeleteCC`, `LinkedCCFor` (in `ccs.go`) and `EmailOnlyCCsForUpdate`, `LockCCRow`, `LinkCC` (in `cc_convert.go`). (src: backend/internal/database/ticketstore/ccs.go#Store.InsertCC) (src: backend/internal/database/ticketstore/cc_convert.go#Store.EmailOnlyCCsForUpdate)
- **Writers**: `Service.AddCCs` (an add on an existing ticket) and `Service.create` (copies given with a new ticket, written in the create transaction) each plan every address (`planCopies`) and write it (`writeCopies`, which calls `writeCopy` for each address). `writeCopy` calls `InsertCC` for a requester's add, which never changes an existing row, and `UpsertCC` for a staff add, which raises `can_reply` or `staff_grant` on an existing row and never lowers them. `Service.RemoveCC` calls `DeleteCC`. `Service.ConvertEmailOnlyCCs` links an email-only row with `LinkCC` and revokes its guest links with `RevokeCCTokens`. It deletes the row instead (`deleteConvertedCC`) when the account is the requester, or when the account already has a copy on the ticket; in the second case the links move to that copy first. (src: backend/internal/domain/ticket/cc_service.go#Service.writeCopy) (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/ticket/cc_service.go#Service.RemoveCC) (src: backend/internal/domain/ticket/cc_convert.go#Service.ConvertEmailOnlyCCs)
- **Readers**: `ListCCs` (the ticket views, the copy mail, the guest-token read and the access checks), `LinkedCCFor` (three callers: the access check for a signed-in account, `Service.Access` in `visibility.go`; `CCLinkTicket`, behind `POST /me/cc-link`; and `convertCC`, which finds the surviving row of a merge), `ListCopiedTicketIDs` (the "copied" arm of the ticket list; it takes a `guest_tickets` flag, and with it false leaves out the tickets that have a guest address, so a copy reaches a guest's ticket only where the instance's copy reach says it does: `Filter.Copies.Reaches(true)`, read by `Store.filterParams`), `CountCCs` (the cap on copies, read under the ticket lock). (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/queries/ticket_ccs.sql:75)
- **Lifecycle**: a copy is inserted, possibly upgraded by a staff add, and linked to an account when its address converts. It is deleted by `RemoveCC`; by `deleteConvertedCC` when an email-only row converts for the requester (`convertCC`) or merges into the account's existing copy; by the cascade from its ticket; or by the cascade from its account (`user_id`, ON DELETE CASCADE). When a duplicate row is merged into the account's existing copy, `RepointCCGuestTokens` moves the merged row's guest links to the surviving row and revokes them. (src: backend/queries/ticket_ccs.sql:119)
- **Enforced by the database**: one row per address per ticket; one row per account per ticket (partial unique index); the lower-case and length checks on `email`; the `added_by` values; the two flag CHECKs; the FKs and their actions.
- **Enforced only by the application**: the address rules (`normaliseCCAddress`, `maxCCAddressOctets`); who may add or remove a copy (`CheckCCAdd`, `CCMayRemove`); the cap on copies per ticket (read under the ticket lock, `CountCCs`); a deleted, disabled or service account's copy is inert (`GetLinkedTicketCC` filters on all three, `ticket_ccs.sql` lines 71 to 73). (src: backend/internal/domain/ticket/cc.go#normaliseCCAddress) (src: backend/internal/domain/ticket/cc.go#CCMayRemove)
- **Used by**: [[copy-recipients]], [[data-instance-and-misc]] (`guest_access_tokens`), [[data-audit]] (`cc_added`, `cc_removed`, `cc_access_changed`, `cc_linked` audit actions: see [[pkg-ticket]]).

## ticket_cc_optouts

One row is "remove me": an address that removed its own copy from a ticket. The row is keyed by
address, not by account, so it survives the account being deleted. A staff add of the same address
clears the row. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:27)

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `ticket_id` | `uuid` | no | none | FK `tickets`, CASCADE; part of primary key | 000079 |
| `email` | `text` | no | none | CHECK `email = lower(email)` (`ticket_cc_optouts_email_check`); part of primary key | 000079 |
| `created_at` | `timestamptz` | no | `now()` | none | 000079 |

- **Primary key**: `(ticket_id, email)`, named `ticket_cc_optouts_pkey`. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:33)
- **Indexes**: `ticket_cc_optouts_pkey` only.
- **Foreign keys**: `ticket_id` to `tickets(id)`, CASCADE. There is no foreign key to `users`: the row is keyed by address on purpose. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:30)
- **CHECK constraints**: `ticket_cc_optouts_email_check` (`email = lower(email)`). Unlike `ticket_ccs.email`, there is no length check. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:31)
- **Triggers**: none.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/ticket_ccs.sql`: `AddTicketCCOptOut` (line 49, `ON CONFLICT DO NOTHING`), `DeleteTicketCCOptOut` (line 54), `TicketCCOptedOut` (line 59). Store: `ticketstore.Store.AddCCOptOut`, `ClearCCOptOut`, `IsCCOptedOut` (in `ccs.go`). (src: backend/internal/database/ticketstore/ccs.go#Store.AddCCOptOut)
- **Writers**: `Service.RemoveCC` calls `AddCCOptOut` only when the copy removes its own row: the actor is the copy itself, either by its link or signed in as the copy's account (`ActorOf` sets the copy's row for a signed-in account that is the copy too). `Service.writeCopy` calls `ClearCCOptOut` when the plan's clear flag is set for a staff add. (src: backend/internal/domain/ticket/cc_service.go#Service.RemoveCC) (src: backend/internal/domain/ticket/cc_service.go#Service.writeCopy)
- **Readers**: `Service.planCopy` calls `IsCCOptedOut` while it plans an add. What the plan does with an opted-out address is a copy rule, stated in the chapter [[copy-recipients]], not in this note. (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy) (src: backend/internal/database/ticketstore/ccs.go#Store.IsCCOptedOut)
- **Lifecycle**: one row per address per ticket, inserted by a self-removal and deleted by a staff add of that address; removed with its ticket by the cascade.
- **Enforced by the database**: one row per address per ticket; the lower-case CHECK; the cascade from the ticket.
- **Enforced only by the application**: which removals write a row (only the copy's own removal), and the rule that a staff add clears it.
- **Used by**: [[copy-recipients]].

## idempotency_keys

One row is the Idempotency-Key of a ticket create or reply that committed: the account it acted
as, the door it came by, the key, a SHA-256 of the request and the ticket (and reply) it made.
The row is written as the first statement of the change's own transaction, so it exists exactly
when the ticket or reply does; a later request with the same key and request is answered with
what the row points at. Rows are kept at least 24 hours and swept hourly. Migration 000087.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `user_id` | `uuid` | no | none | part of primary key; no foreign key | 000087 |
| `scope` | `text` | no | none | part of primary key: `tickets.create`, `tickets.reply`, `mcp.create_ticket` or `mcp.add_reply` | 000087 |
| `key` | `text` | no | none | CHECK 1 to 128 characters; part of primary key | 000087 |
| `request_hash` | `bytea` | no | none | CHECK 32 bytes | 000087 |
| `ticket_id` | `uuid` | no | none | none: no foreign key | 000087 |
| `reply_id` | `uuid` | yes | none | none: set for a reply, null for a create | 000087 |
| `created_at` | `timestamptz` | no | `now()` | none | 000087 |

- **Primary key**: `(user_id, scope, key)`.
- **Indexes**: the primary key, and `idempotency_keys_created_at` on `created_at`, which the sweep reads.
- **Foreign keys**: none, on purpose. A key to `users` would take a share lock on the account row at insert, and with the last-administrator guards' `FOR UPDATE` on every administrator row that forms the lock cycle the transaction runner retries on; a key to `tickets` could not be satisfied, because the key is written before the ticket row.
- **Writers**: `ticketstore.Store.ClaimIdempotencyKey` (`INSERT ... ON CONFLICT DO NOTHING`, from `Service.create` and `Service.addReply`; a duplicate writes nothing and the change answers `ErrIdempotencyKeyTaken`, which rolls it back; a conflicting row owned by a transaction still running makes the claim wait for it, so a duplicate that arrives while the first is in flight comes to replay it); `Store.DeleteExpiredIdempotencyKeys` (the hourly sweep, `Service.SweepExpiredIdempotencyKeys`: keys created more than `IdempotencyKeyTTL` (24 hours) ago, oldest first, in batches of 5,000 with `FOR UPDATE SKIP LOCKED`, each batch its own statement). (src: backend/internal/database/ticketstore/idempotency.go#Store.ClaimIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#claim) (src: backend/queries/idempotency_keys.sql:1) (src: backend/queries/idempotency_keys.sql:19) (src: backend/internal/database/ticketstore/idempotency.go#Store.DeleteExpiredIdempotencyKeys) (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (src: backend/cmd/server/idempotency_sweep.go#sweepIdempotencyKeys)
- **Readers**: `Store.GetIdempotencyKey` (no filter on age: a key is remembered at least 24 hours), from the create and reply doors (`Server.lookupKey`), which compare the stored `request_hash` with the request's: a match replays what the row points at, a mismatch is `ErrIdempotencyKeyReused` ("this Idempotency-Key was already used for a different request"). The hash is the SHA-256 of the door, a NUL byte, the ticket in the path (the nil uuid for a create), a NUL byte and the decoded request as JSON, and not of the key. A key is 1 to 128 visible ASCII characters (0x21 to 0x7E), checked by the application; the table's CHECK counts characters only. (src: backend/internal/server/doors.go#Server.lookupKey) (src: backend/internal/domain/ticket/idempotency.go#NewRequestKey) (src: backend/internal/domain/ticket/idempotency.go#ValidIdempotencyKey) (test: backend/internal/domain/ticket/idempotency_test.go#TestValidIdempotencyKey)
- **Lifecycle**: inserted with the ticket or reply, deleted by the hourly sweep once older than 24 hours.
- **Enforced by the database**: one row per account, door and key; the length checks.
- **Enforced only by the application**: that the row commits with the ticket or reply, that the same key with another request is refused, and the 24 hours.

## Rebuild notes for this group

- The eleven tables, the sequence and the trigger above are the whole group. Recreate them in
  the order of the migrations: `statuses` and `tickets` before `ticket_replies`, and the
  composite `(category_id, type_id)` key on `types` before `tickets`. `ticket_ccs` comes after
  `tickets` and `users`; `ticket_replies.cc_id` and `attachments.cc_id` come after `ticket_ccs`.
- Seed the five statuses by name. The code finds New, Resolved and Closed by name at start-up.
- Keep `ticket_seq` a bigint sequence starting at 1. The tracking number is built in Go.
- Keep the reply trigger. The reply search reads `body_tsv`, not `body`.

## Open questions

> [!question] `ticket_links` migration comment says the unique key prevents duplicate bidirectional links by canonicalising the order. The stored pair is kept as given (`AddLink` passes source and target straight to `CreateLink`); `lockLinkPair` sorts the two row locks by id, but that does not reorder the stored pair. The key is directional, so the reverse pair is accepted. Which behaviour is intended? (src: backend/internal/database/migrations/000001_init.up.sql:149)

> [!question] `tickets.reporter_user_id` is `ON DELETE SET NULL`, but the reporter-or-guest CHECK refuses the SET NULL for a ticket with no guest email. A hard delete of such a reporter fails instead of clearing the reference. Which is intended? The app soft-deletes users, so the path is not reached today. (src: backend/internal/database/migrations/000001_init.up.sql:121)

> [!question] `ticket_status_history` uses NO ACTION on every foreign key, while the tables around it use SET NULL for user references. The erd open question asks the same thing. Is NO ACTION deliberate?

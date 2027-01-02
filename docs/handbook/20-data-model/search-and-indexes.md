---
title: Search and indexes
type: note
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/queries/**
  - backend/internal/database/migrations/**
  - backend/internal/database/replyindex/replyindex.go
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/cmd/server/prepare_reply_search.go
design_sections:
  - "Ticket Search"
migrations: ["000001", "000014", "000021", "000030", "000060", "000061", "000062", "000065", "000068", "000075", "000079", "000081", "000087"]
openapi_tags: [Tickets, Reference data]
aliases: [search, indexes, sqlc query map]
---
# Search and indexes

How the ticket search reads the database, which indexes it needs, every index the schema holds
(134 at migration `000090`), the map from each sqlc query file to its tables and store package, and
the statements whose plan the team checks by hand. The tables that the indexes belong to are in the
data notes linked from [[moc-data-model]].

**Spec:** `DESIGN.md`, section "Ticket Search". DESIGN.md wins on conflict.

## Scope

In: the full-text and trigram search over tickets and replies, the reply-search index build that
runs in the server after startup, the index inventory of the schema, the sqlc query file map, and
the recorded plan measurements.
Out: the list filters' parameter rules, which are in [[ticket-list-views-and-filters]]; the audit
log's own search, which is in [[audit]]; the staff directory's permission rules, which are in
[[users-and-user-management]].

## Concepts

- **tsvector and tsquery**: Postgres full-text types. A `tsvector` is the stemmed word set of a text
  under a text-search configuration. The configuration here is `english` everywhere. A `tsquery` is
  the search expression matched with `@@`. (see [[glossary#Ticket]])
- **Prefix match**: a query word `print:*` matches any word that starts with `print`.
- **GIN index**: an inverted index. It serves `@@` on a `tsvector`, and the trigram operator class
  (`gin_trgm_ops`) serves `ILIKE '%text%'`.
- **Trigram index**: from the `pg_trgm` extension, installed by 000021. It lets a substring match
  (`ILIKE '%x%'`) use an index, which a btree cannot do.
- **Partial index**: an index with a `WHERE`, covering only the rows that need it, for example
  `WHERE assignee_user_id IS NOT NULL`.
- **Concurrent build**: `CREATE INDEX CONCURRENTLY`, which blocks no write. It cannot run inside a
  transaction, so the migration runner cannot run it: the migration file that adds the reply column says so,
  and the server builds the reply indexes outside the migrations (rule 14). (src: backend/internal/database/migrations/000062_reply_search.up.sql:14) (see [[migration-history]])

## Data

Columns that the search reads, and the indexes that serve them.

| Table | Column | Type | Null | Generated or filled by | Served by | Since |
|---|---|---|---|---|---|---|
| `tickets` | `search_vector` | `tsvector` | yes | generated, stored: subject weight A, description weight B, `english` | `tickets_search_vector_idx` (GIN) | 000014 |
| `tickets` | `tracking_number` | `text` | no | application | `tickets_tracking_number_key` (unique btree), `tickets_tracking_number_trgm_idx` (trigram, substring) and `tickets_tracking_number_id_idx` (terms under three characters, built by the server) | 000001, 000021 |
| `tickets` | `guest_name` | `text` | no, default `''` | application | `tickets_guest_name_trgm_idx` (trigram) | 000005, 000060 |
| `tickets` | `guest_email` | `text` | yes | application | `tickets_guest_email_trgm_idx` (trigram) | 000001, 000060 |
| `ticket_replies` | `body_tsv` | `tsvector` | yes | trigger on insert and on update of `body`, and the background fill for older rows | `ticket_replies_body_tsv_idx` (GIN, built by the server, not a migration) | 000062 |
| `ticket_replies` | `created_at` | `timestamptz` | no | application | `ticket_replies_created_at_idx` (btree, `DESC`, built by the server) | 000001 (column); the index is not a migration |

Migration 000014 defines `search_vector` as a generated column. Its definition is
`setweight(to_tsvector('english', coalesce(subject, '')), 'A') || setweight(to_tsvector('english', coalesce(description, '')), 'B')`,
stored, so it is always in step with the two source columns (src: backend/internal/database/migrations/000014_ticket_search.up.sql:7).
The GIN index is created on the next statement (src: backend/internal/database/migrations/000014_ticket_search.up.sql:13).

Migration 000062 adds `ticket_replies.body_tsv` and the trigger that fills it. It does not fill
existing rows and does not build an index, on purpose (src: backend/internal/database/migrations/000062_reply_search.up.sql:34). The trigger computes the column from the first 50,000 characters of the reply, through `left(NEW.body, 50000)` (src: backend/internal/database/migrations/000062_reply_search.up.sql:39).

## Rules

1. A search applies when the caller asked for one: the search text, trimmed, is not empty. The store then runs `SearchTickets`, which UNIONs three sets of ticket ids (the search-arms flow below): by tracking number, by the stored vector, and by the reply hits; each set carries the visibility rule, and the result is joined to the tickets under the list's filters. A single letter on its own is refused before this. The vector arm matches `tickets.search_vector` with `@@` against a `to_tsquery('english', ...)` of the search text, and only when that tsquery is not empty. A search whose text has no words (for example `???`) therefore matches on the tracking number or nothing; it does not match every ticket. (src: backend/queries/tickets.sql:518) (src: backend/queries/tickets.sql:518) (spec: DESIGN.md, section "Ticket Search")
2. The search text becomes a `tsquery` in Go: letter and digit runs only, at most 10 of them, each cut to 64 characters, lower-cased, given a `:*` prefix, and joined with `&`. Text with no such run becomes the empty string. (src: backend/internal/database/ticketstore/ticketstore.go#buildSearchTSQuery) (src: backend/internal/database/ticketstore/ticketstore.go#maxSearchTokens) (src: backend/internal/database/ticketstore/ticketstore.go#maxSearchTokenRunes) (test: backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery) (test: backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery_Caps)
3. The order is relevance when the sort is `relevance`, which is the default when a search is given and no sort is named. Under relevance, a ticket that matches on its subject or description has a positive `ts_rank` and comes first. A ticket that matches only through a reply, or only through its tracking number, has rank 0; those two tie and are ordered by `created_at DESC`, `id`. Under any other sort, the sort decides the order and rank is not used. Every sort ends with `created_at DESC, id`. (src: backend/queries/tickets.sql:518) (spec: DESIGN.md, section "Ticket Search")
4. The tracking-number arm uses `searchPattern`. When the trimmed search text starts with an ASCII letter, in either case, and contains a hyphen, the tracking number is matched as a prefix: the text, upper-cased, followed by `%`. Otherwise it is matched as a substring: `%` followed by the raw text and `%`, case-insensitive. In both forms `\`, `%` and `_` in the search text are escaped first, so they match as themselves. (src: backend/internal/database/ticketstore/ticketstore.go#searchPattern) (test: backend/internal/server/handler_tickets_filters_test.go#TestListTickets_TicketNumberSearchIsUnchanged)
5. The `requester` filter (the `requester` query parameter, not `q`) matches the guest name, the guest email, and the display name or email of the reporting account, each as an escaped, case-insensitive substring. The store builds its pattern as `%` followed by the text, with `\`, `%` and `_` escaped, and `%`. The filter is a separate AND clause of the list query: it does not add an arm to the search. The guest columns have trigram indexes (migration 000060). (src: backend/queries/tickets.sql:518) (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (Moved after verified_at: `EscapeLike` in `backend/internal/database/like.go`.) (src: backend/internal/database/migrations/000060_ticket_filter_indexes.up.sql:14)
6. The display name and email of the reporting account, matched by rule 5, are read through a subquery on `users` with `ILIKE`. No index on `users` is trigram or text-search, so that part of the `requester` filter reads the `users` table with no index to narrow it. Deleted and disabled accounts are included on purpose. (src: backend/queries/tickets.sql:518) (question: the cost of that subquery was not measured; see the open questions.)
7. A reply is searched only through `body_tsv`, and a reply that is still unfilled (`body_tsv` NULL) never matches. (src: backend/queries/tickets.sql:518) (src: backend/internal/database/migrations/000062_reply_search.up.sql:33)
8. The reply match keeps the 2,000 newest matching replies among the tickets the viewer may see. The cap is applied after the viewer's visibility and before the other filters, which the main query applies afterwards. A search that asks for replies runs its whole ticket-list statement under a 5-second limit. When that limit passes, the statement is run again without the reply arm, and the page is answered from ticket text, with `X-Replies-Searched: false`. Every list statement without the reply arm has its own 5-second limit, and past it the request is `503 list_timeout`. (src: backend/internal/database/ticketstore/ticketstore.go#DefaultReplyCap) (src: backend/internal/database/ticketstore/ticketstore.go#DefaultReplyTimeout) (spec: DESIGN.md, section "Ticket Search")
9. Reply search is off until both reply indexes are valid. `ReplySearchReady` checks that each index exists, is valid and is ready. Until then a search that asks for replies is skipped and answered with `X-Reply-Index: building`. (src: backend/queries/ticket_reply_search.sql:37) (test: backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_NoReplyMatchWhileTheIndexIsBuilt) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_SkippedWhilePreparing)
10. A requester's reply search reads public replies only. Staff and administrators also read internal notes, and the role decides it, not the request. (src: backend/queries/tickets.sql:518) (src: backend/queries/ticket_reply_search.sql:1) (spec: DESIGN.md, section "Ticket Search")
11. The excerpt for a matched ticket is built from its newest matching reply the viewer may read, by `ts_headline` on the first 50,000 characters, for at most 200 tickets on the page. The options are `MaxFragments=1, MaxWords=24, MinWords=10`, and the matched words are wrapped in U+0002 and U+0003 (`StartSel`, `StopSel`). (src: backend/queries/ticket_reply_search.sql:24) (src: backend/queries/ticket_reply_search.sql:1) (test: backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_ReplyMatchNeverShowsAnInternalNoteToARequester)
12. The trigger fills `body_tsv` on insert and on an update of `body`, and the background fill is the only other writer of the column in the code (its `UPDATE` sets `body_tsv` on rows that are still NULL). (src: backend/internal/database/migrations/000062_reply_search.up.sql:39) (test: backend/internal/database/migration_000062_reply_search_test.go#TestMigration062_ReplySearchColumn)
13. The background preparer fills `body_tsv` in batches of 1,000 replies, one transaction per batch, with a 250-millisecond pause between batches. It takes a window of 100 heap blocks at a time, in physical order. A window that had nothing to fill is followed by a 10-millisecond pause instead. A long fill logs its progress every 30 seconds. The schema work it does before a fill (`EnsureSchema`, run by the command in rule 19) waits at most 2 seconds for each lock, pauses 10 seconds between attempts, and makes 30 attempts. (src: backend/internal/database/replyindex/replyindex.go#New) (src: backend/internal/database/replyindex/replyindex.go#blocksPerWindow) (src: backend/internal/database/replyindex/replyindex.go#fillBatch) (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_FillsInPhysicalOrderNotKeyOrder)
14. The preparer builds the recency index first, then the GIN index, then `tickets_tracking_number_id_idx` (`(tracking_number) INCLUDE (id)`, read for a number term under three characters; search works without it and reply search does not wait for it), each with `CREATE INDEX CONCURRENTLY IF NOT EXISTS`. For each index, before its build: an index that exists and is valid is skipped; an index that exists but is invalid, which a failed build left behind, is dropped with `DROP INDEX CONCURRENTLY IF EXISTS` first; an index that does not exist is built. (src: backend/internal/database/replyindex/replyindex.go#indexes) (src: backend/internal/database/replyindex/replyindex.go#Preparer.buildIndexes) (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_ReplacesAnInvalidIndex)
15. Each index build runs in its own session with `maintenance_work_mem` set to 256 MB, and the setting is not lowered for an administrator who set a larger value. (src: backend/internal/database/replyindex/replyindex.go#Preparer.buildIndex) (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_BuildsWithItsOwnMaintenanceWorkMem) (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_DoesNotLowerAnAdministratorsMaintenanceWorkMem)
16. One preparer runs at a time, across replicas, under the advisory lock `LockKey` (`0x47484452504C59`), held for the whole pass. A second runner that cannot take the lock does nothing. (src: backend/internal/database/replyindex/replyindex.go#LockKey) (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_OnlyOneRunnerAtATime)
17. A failed pass is retried after 30 seconds, and each further failure doubles the wait up to 10 minutes. A pass that finds the lock taken waits the normal interval. (src: backend/internal/database/replyindex/replyindex.go#Preparer.Run) (src: backend/internal/database/replyindex/replyindex.go#NextRetry) (test: backend/internal/database/replyindex/replyindex_test.go#TestRun_WaitsLongerAfterEachFailure)
18. The server starts the preparer in the background after the migrations, and it returns at once when all three indexes are there. Where only the number index is missing it builds that one and fills nothing. (Added after verified_at: `TestPrepare_BuildsTheNumberIndexWhereReplySearchIsAlreadyReady` in `backend/internal/database/replyindex/replyindex_test.go`.) (src: backend/internal/database/replyindex/replyindex.go#Preparer.prepare) (src: backend/cmd/server/main.go#run) (test: backend/internal/database/replyindex/replyindex_test.go#TestRun_ReturnsWhenReady)
19. An operator can run the same pass as a command before the upgrade, `prepare-reply-search`, which adds the column and trigger if they are missing, does the fill and builds the indexes in the foreground. Exit codes: 0 ready, 1 error or interrupted, 2 bad arguments, 3 another run holds the lock. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearch) (src: backend/internal/database/replyindex/replyindex.go#Preparer.PrepareWithSchema)
20. A row the fill cannot index is given an empty column and a log line, and the fill goes on. (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_ARowThatCannotBeIndexedIsEmptiedAndTheFillCarriesOn)

## Edge cases

1. A search that tokenises to nothing, such as `???`, `!!!` or `@#$`, matches on the tracking number or matches nothing; it never returns every visible ticket. A search of only spaces is no search at all and returns the same list as no term. (src: backend/queries/tickets.sql:518) (test: backend/internal/database/ticketstore_filtered_test.go#TestListFiltered_UnindexableQueryMatchesNothing)
2. A search of more than 10 words uses the first 10. (test: backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery_Caps)
3. A word longer than 64 characters is cut to 64. (test: backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery_Caps)
4. A reply search while the index is still being built is skipped, never run as a scan of every reply, and the page says so. (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_SkippedWhilePreparing)
5. A reply longer than 50,000 characters is searched and excerpted only on its first 50,000 characters. (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_ALongReplyIsSearchedOnItsFirst50000Characters)
6. A preparer that is interrupted resumes from its last committed batch. (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_ResumesAfterAnInterruption)
7. A reply written while the fill is running is filled by the trigger or by the fill, and neither leaves it out. (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_ConcurrentInsertsAreFilled)
8. A pass on a database that already has both indexes changes nothing. (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_IsIdempotentAndLeavesFilledRowsAlone)
9. A pass that starts while another process holds the lock returns `Locked` and touches nothing, including the schema. (test: backend/internal/database/replyindex/schema_test.go#TestPrepareWithSchema_ARunnerThatCannotTakeTheLockTouchesNothing)
10. The reply match can use both reply indexes: with the alternatives switched off, the planner picks the content index for a rare word and the recency index for a common one. (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_MatchQueryCanUseItsIndexes)
11. A search whose only words are stop words, such as `the`, matches nothing through the vector arm: `to_tsquery` under the `english` configuration drops the words and returns an empty query, and a match against an empty query is false. The tracking-number arm still applies. A stop word next to a real word is dropped and the real word still has to match. (src: backend/internal/database/ticketstore/ticketstore.go#buildSearchTSQuery)

It was checked by hand on a database built from the up migrations, with `to_tsvector('english', 'the printer is broken') @@ to_tsquery('english', 'the:*')` (false, with a notice that the query contains only stop words) and `... @@ to_tsquery('english', 'the:* & print:*')` (true).

> [!question] No test pins this.



## Flows

The background pass that makes reply search ready. Each step is committed on its own, so a restart
resumes where the last committed batch stopped.

```mermaid
sequenceDiagram
    participant S as Server (Preparer.Run)
    participant DB as Postgres
    S->>DB: Ready: are both reply indexes present, valid and ready?
    alt both ready
        DB-->>S: true, return at once
    else not ready
        S->>DB: pg_try_advisory_lock(LockKey)
        alt lock held elsewhere
            DB-->>S: false, wait the normal interval
        else lock taken
            DB-->>S: true
            loop each window of 100 heap blocks
                S->>DB: fill up to 1,000 unfilled body_tsv rows (one transaction)
                DB-->>S: rows filled
                Note over S: pause 250 ms, or 10 ms after an empty window
            end
            Note over S,DB: for ticket_replies_created_at_idx, ticket_replies_body_tsv_idx, then tickets_tracking_number_id_idx
            S->>DB: index valid: skip; invalid: DROP INDEX CONCURRENTLY; absent: build
            S->>DB: CREATE INDEX CONCURRENTLY IF NOT EXISTS (created_at DESC, then gin on body_tsv)
            S->>DB: pg_advisory_unlock(LockKey)
        end
    end
```

Caption: the background pass that fills `ticket_replies.body_tsv` and builds the two reply indexes,
and the order of its writes. (src: backend/internal/database/replyindex/replyindex.go#Preparer.prepare) (src: backend/internal/database/replyindex/replyindex.go#Preparer.buildIndexes)

`SearchTickets`, the statement a search runs. A ticket appears if any of the three id sets holds
it and it passes the list's visibility and filters. The tracking number is matched by pattern; the
subject and description by the stored vector; replies through the `reply_hits` set, which the store
asks for only when the reply index is valid. The guest fields and the reporting account are not
matched by `q`: the `requester` filter matches them (rule 5).

```mermaid
flowchart TD
    Q["Search text, trimmed not empty (searching)"] --> P["searchPattern: tracking prefix or substring"]
    Q --> T["buildSearchTSQuery: prefix terms joined with AND, or empty"]
    P --> A1["tracking_number ILIKE (trigram index)"]
    T --> A4["search_vector @@ tsquery, when the tsquery is not empty (GIN index)"]
    T --> A5["reply_hits: body_tsv @@ tsquery, when search_replies and the tsquery is not empty (GIN index, capped at 2,000)"]
    A1 --> R["Ticket appears"]
    A4 --> R
    A5 --> R
```

Caption: the three id sets of `SearchTickets`, and the index each arm uses. The
`requester` filter is a separate AND clause and is not drawn.
(src: backend/queries/tickets.sql:518) (src: backend/internal/database/ticketstore/ticketstore.go#searchPattern)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/tickets` | `listTickets` | any signed-in person; the search arms follow the viewer's scope and role |
| GET | `/api/v1/staff` | `listAssignableStaff` | staff and administrators, with a second factor (`RequireMFA`); an API key also needs the `tickets` resource (`RequireResource`) |

Parameters that drive the search are `q`, `search_replies` and `scope`; the `requester` parameter drives the separate requester filter (rule 5) (src: docs/api/openapi.yaml#listTickets) (src: backend/internal/domain/ticket/filter.go#Filter). The search response headers are `X-Replies-Searched` and `X-Reply-Index`. They are sent only when the request asked for reply search (spec: DESIGN.md, section "Ticket Search"). The staff directory is served from `ListAssignableStaff` (src: backend/internal/server/server.go#Server.buildRouter).

### MCP tools

`list_tickets` takes the same filters as the REST list, including `q` and `search_replies`, through the same parser (spec: DESIGN.md, section "Ticket Search"). The MCP answer carries the reply-search state as a second text block.

### UI

The ticket list's search bar and its 300 ms debounce are described in [[ticket-search]]. The staff picker reads the directory described in [[users-and-user-management]].

## Configuration

The search and the preparer have no environment variables. Their limits are constants: the 10-word and 64-character caps, the 2,000-reply cap, the 5-second time limits on the reply search and on the list without it, the 50,000-character text limit, and the preparer's batch size, pause, retry and lock values. See [[env-vars]] for the variables that do exist.

## Events and audit

None. A search writes nothing. The preparer writes no audit entry and no outbox event.

## Security notes

- A requester searches public replies only, and an internal note is never excerpted to a requester, even on a ticket that matched by its subject (src: backend/queries/ticket_reply_search.sql:1) (test: backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_ReplyMatchNeverShowsAnInternalNoteToARequester).
- The role decides whether internal notes are searched. No request parameter can change it (spec: DESIGN.md, section "Ticket Search").
- The search text reaches `to_tsquery` only as a bound argument, built from validated tokens, so a search cannot inject SQL or a malformed tsquery (src: backend/internal/database/ticketstore/ticketstore.go#buildSearchTSQuery).

## Index inventory

The schema after migration 000092 holds **135 indexes**: 48 primary-key indexes and 87 other
indexes. The database was built for this note by applying the 88 up migrations (000001 to 000090,
with 000048 and 000086 absent) in filename order on PostgreSQL 17, and the index definitions were
read from `pg_indexes`. Migration 000091 adds no index, and 000092 adds `ticket_links_target_idx`, listed from its file. The two reply
indexes are not in that list, because the server builds them after the migrations, outside any
migration file (see the Rules above). Each index is listed once. The "Since" column is the
migration that created it: for an index the migrations create by name, the last migration that
creates it (a rebuild wins); for an index a constraint creates, the migration that creates the table.

Dropped indexes are not listed. Migration 000021 drops `users_email_idx`, `api_keys_hashed_token_idx`
and `tags_name_idx`. Migration 000065 drops and recreates `idx_cfv_field_def` with a 255-character
prefix of `value` (src: backend/internal/database/migrations/000065_custom_field_guest_visible.up.sql:28).

### Primary keys (48)

One unique index on the primary key of each of these 48 tables: `api_keys`, `attachment_reputation`, `attachments`, `audit_log`, `canned_responses`, `categories`, `custom_field_assignments`, `custom_field_defs`, `email_template_overrides`, `group_members`, `groups`, `guest_access_tokens`, `idempotency_keys`, `instance_secrets`, `items`, `notification_outbox`, `oauth_authorization_requests`, `oauth_clients`, `oauth_grants`, `oauth_public_clients`, `oauth_tokens`, `password_reset_tokens`, `pending_registrations`, `plugins`, `rate_limit_counters`, `secret_key_check`, `sessions`, `settings`, `site_icon`, `site_icon_files`, `sla_policies`, `sla_records`, `spent_saml_handovers`, `statuses`, `tags`, `ticket_cc_optouts`, `ticket_ccs`, `ticket_custom_field_values`, `ticket_followers`, `ticket_replies`, `ticket_status_history`, `ticket_tags`, `tickets`, `types`, `users`, `webauthn_credentials`, `webhook_configs`, `webhook_deliveries`. `idempotency_keys` is keyed by `(user_id, scope, key)`. `group_scopes` and `ticket_links` have no primary key; each has a unique index instead (listed below).

### Other indexes (87)

| Index | Table | Definition | Since |
|---|---|---|---|
| `api_keys_hashed_token_key` | `api_keys` | `btree (hashed_token)` | 000001 |
| `attachments_cc_id` | `attachments` | `btree (cc_id) WHERE (cc_id IS NOT NULL)` | 000079 |
| `attachments_ticket_idx` | `attachments` | `btree (ticket_id)` | 000001 |
| `audit_log_action_idx` | `audit_log` | `btree (action)` | 000030 |
| `audit_log_actor_id_idx` | `audit_log` | `btree (actor_id) WHERE (actor_id IS NOT NULL)` | 000030 |
| `audit_log_created_at_idx` | `audit_log` | `btree (created_at)` | 000030 |
| `audit_log_credential_idx` | `audit_log` | `btree (credential_id, created_at DESC) WHERE (credential_id IS NOT NULL)` | 000075 |
| `audit_log_entity_idx` | `audit_log` | `btree (entity_type, entity_id)` | 000001 |
| `canned_responses_scope_idx` | `canned_responses` | `btree (category_id, type_id)` | 000012 |
| `custom_field_assignments_field_def_id_scope_type_scope_id_key` | `custom_field_assignments` | `btree (field_def_id, scope_type, scope_id)` | 000009 |
| `custom_field_defs_name_key` | `custom_field_defs` | `btree (name)` | 000009 |
| `group_members_user_id_idx` | `group_members` | `btree (user_id)` | 000021 |
| `group_scopes_unique` | `group_scopes` | `btree (group_id, category_id, COALESCE(type_id, '00000000-0000-0000-0000-000000000000'::uuid))` | 000001 |
| `groups_name_key` | `groups` | `btree (name)` | 000001 |
| `guest_access_tokens_token_hash_key` | `guest_access_tokens` | `btree (token_hash)` | 000022 |
| `idx_guest_access_tokens_cc` | `guest_access_tokens` | `btree (cc_id) WHERE (cc_id IS NOT NULL)` | 000079 |
| `idx_guest_access_tokens_expires_at` | `guest_access_tokens` | `btree (expires_at)` | 000022 |
| `idx_guest_access_tokens_ticket_id` | `guest_access_tokens` | `btree (ticket_id)` | 000022 |
| `idempotency_keys_created_at` | `idempotency_keys` | `btree (created_at)` | 000087 |
| `notification_outbox_due_idx` | `notification_outbox` | `btree (available_at) WHERE (failed_at IS NULL)` | 000031 |
| `notification_outbox_failed_idx` | `notification_outbox` | `btree (failed_at) WHERE (failed_at IS NOT NULL)` | 000031 |
| `oauth_authorization_requests_code_hash_key` | `oauth_authorization_requests` | `btree (code_hash)` | 000076 |
| `oauth_authorization_requests_handle_hash_key` | `oauth_authorization_requests` | `btree (handle_hash)` | 000076 |
| `oauth_requests_created_idx` | `oauth_authorization_requests` | `btree (created_at)` | 000076 |
| `oauth_requests_expires_idx` | `oauth_authorization_requests` | `btree (expires_at)` | 000076 |
| `oauth_requests_grant_idx` | `oauth_authorization_requests` | `btree (grant_id) WHERE (grant_id IS NOT NULL)` | 000076 |
| `oauth_requests_live_idx` | `oauth_authorization_requests` | `btree (client_id, expires_at)` | 000076 |
| `oauth_requests_origin_idx` | `oauth_authorization_requests` | `btree (origin_key, client_id, expires_at)` | 000076 |
| `oauth_requests_user_idx` | `oauth_authorization_requests` | `btree (user_id) WHERE (user_id IS NOT NULL)` | 000076 |
| `oauth_clients_client_id_key` | `oauth_clients` | `btree (client_id)` | 000001 |
| `oauth_clients_user_id_key` | `oauth_clients` | `btree (user_id)` | 000041 |
| `oauth_grants_client_idx` | `oauth_grants` | `btree (client_id)` | 000076 |
| `oauth_grants_expires_idx` | `oauth_grants` | `btree (expires_at)` | 000076 |
| `oauth_grants_user_idx` | `oauth_grants` | `btree (user_id, client_id)` | 000076 |
| `oauth_public_clients_client_id_key` | `oauth_public_clients` | `btree (client_id)` | 000076 |
| `oauth_public_clients_metadata_hash_key` | `oauth_public_clients` | `btree (metadata_hash)` | 000076 |
| `oauth_public_clients_unused_idx` | `oauth_public_clients` | `btree (created_at) WHERE (last_used_at IS NULL)` | 000076 |
| `oauth_tokens_expires_idx` | `oauth_tokens` | `btree (expires_at)` | 000076 |
| `oauth_tokens_grant_idx` | `oauth_tokens` | `btree (grant_id)` | 000076 |
| `oauth_tokens_live_refresh_idx` | `oauth_tokens` | `btree (grant_id) WHERE ((kind = 'refresh'::text) AND (used_at IS NULL))` | 000076 |
| `password_reset_tokens_token_hash_key` | `password_reset_tokens` | `btree (token_hash)` | 000049 |
| `pending_registrations_email_idx` | `pending_registrations` | `btree (lower(email))` | 000011 |
| `pending_registrations_token_hash_idx` | `pending_registrations` | `btree (token_hash) WHERE (token_hash IS NOT NULL)` | 000073 |
| `pending_registrations_token_idx` | `pending_registrations` | `btree (token)` | 000011 |
| `rate_limit_counters_window_end_idx` | `rate_limit_counters` | `btree (window_end)` | 000063 |
| `idx_sessions_expires_at` | `sessions` | `btree (expires_at)` | 000020 |
| `idx_sessions_user_id` | `sessions` | `btree (user_id) WHERE (user_id IS NOT NULL)` | 000020 |
| `sla_records_current_idx` | `sla_records` | `btree (ticket_id) WHERE (superseded_at IS NULL)` | 000043 |
| `sla_records_ticket_idx` | `sla_records` | `btree (ticket_id)` | 000043 |
| `idx_spent_saml_handovers_spent_at` | `spent_saml_handovers` | `btree (spent_at)` | 000035 |
| `statuses_name_key` | `statuses` | `btree (name)` | 000001 |
| `tags_active_idx` | `tags` | `btree (name) WHERE (deleted_at IS NULL)` | 000004 |
| `tags_name_key` | `tags` | `btree (name)` | 000004 |
| `ticket_ccs_email_only` | `ticket_ccs` | `btree (email) WHERE (user_id IS NULL)` | 000079 |
| `ticket_ccs_id_ticket_id_key` | `ticket_ccs` | `btree (id, ticket_id)` | 000079 |
| `ticket_ccs_ticket_id_email_key` | `ticket_ccs` | `btree (ticket_id, email)` | 000079 |
| `ticket_ccs_ticket_user` | `ticket_ccs` | `btree (ticket_id, user_id) WHERE (user_id IS NOT NULL)` | 000079 |
| `ticket_ccs_user` | `ticket_ccs` | `btree (user_id) WHERE (user_id IS NOT NULL)` | 000079 |
| `idx_cfv_field_def` | `ticket_custom_field_values` | `btree (field_def_id, "left"(value, 255))` | 000065 |
| `ticket_followers_user_idx` | `ticket_followers` | `btree (user_id)` | 000046 |
| `ticket_links_target_idx` | `ticket_links` | `btree (target_ticket_id)` | 000092 |
| `ticket_links_unique` | `ticket_links` | `btree (source_ticket_id, target_ticket_id, link_type)` | 000001 |
| `ticket_replies_cc_id` | `ticket_replies` | `btree (cc_id) WHERE (cc_id IS NOT NULL)` | 000079 |
| `ticket_replies_ticket_idx` | `ticket_replies` | `btree (ticket_id)` | 000001 |
| `idx_ticket_status_history_ticket_id` | `ticket_status_history` | `btree (ticket_id, created_at)` | 000008 |
| `tickets_assignee_group_idx` | `tickets` | `btree (assignee_group_id) WHERE (assignee_group_id IS NOT NULL)` | 000001 |
| `tickets_assignee_user_idx` | `tickets` | `btree (assignee_user_id) WHERE (assignee_user_id IS NOT NULL)` | 000001 |
| `tickets_category_id_idx` | `tickets` | `btree (category_id)` | 000021 |
| `tickets_created_at_idx` | `tickets` | `btree (created_at DESC)` | 000021 |
| `tickets_done_at_idx` | `tickets` | `btree (COALESCE(resolved_at, closed_at))` | 000068 |
| `tickets_guest_email_trgm_idx` | `tickets` | `gin (guest_email gin_trgm_ops)` | 000060 |
| `tickets_guest_name_trgm_idx` | `tickets` | `gin (guest_name gin_trgm_ops)` | 000060 |
| `tickets_reporter_idx` | `tickets` | `btree (reporter_user_id) WHERE (reporter_user_id IS NOT NULL)` | 000001 |
| `tickets_resolved_at_open_idx` | `tickets` | `btree (resolved_at) WHERE (closed_at IS NULL)` | 000021 |
| `tickets_search_vector_idx` | `tickets` | `gin (search_vector)` | 000014 |
| `tickets_status_idx` | `tickets` | `btree (status_id)` | 000001 |
| `tickets_tracking_number_key` | `tickets` | `btree (tracking_number)` | 000001 |
| `tickets_tracking_number_trgm_idx` | `tickets` | `gin (tracking_number gin_trgm_ops)` | 000021 |
| `tickets_type_id_idx` | `tickets` | `btree (type_id) WHERE (type_id IS NOT NULL)` | 000061 |
| `tickets_updated_at_idx` | `tickets` | `btree (updated_at DESC)` | 000060 |
| `types_category_id_id_key` | `types` | `btree (category_id, id)` | 000013 |
| `users_email_key` | `users` | `btree (email)` | 000001 |
| `users_oidc_subject_idx` | `users` | unique, `btree (oidc_provider, oidc_subject) WHERE (oidc_subject <> ''::text)` | 000095 |
| `users_saml_subject_idx` | `users` | unique, `btree (saml_provider, saml_subject) WHERE ((saml_subject <> ''::text) AND (deleted_at IS NULL))` | 000095 |
| `webauthn_credentials_credential_id_key` | `webauthn_credentials` | `btree (credential_id)` | 000029 |
| `webauthn_credentials_user_id_idx` | `webauthn_credentials` | `btree (user_id)` | 000029 |
| `webhook_deliveries_hook_idx` | `webhook_deliveries` | `btree (webhook_id, created_at DESC, id DESC)` | 000037 |

The `ticket_ccs` indexes and `ticket_replies_cc_id` belong to a ticket's copy recipients; the feature is described in [[copy-recipients]].

## Query file map

The sqlc configuration reads the migration files as the schema and writes every query into the one
package `internal/dbgen` (src: backend/sqlc.yaml:3). The 34 files in `backend/queries/` hold 419
named queries. Each file maps to the tables its SQL names and to the store package that wraps its
queries. The store is the package whose `Store` calls the generated method most often. Callers are
counted by method name, so a count can include a domain method that shares the name. A file with no
Go caller is generated code that nothing runs.

| Query file | Queries | Tables read or written (by name in the SQL) | Store package (most callers) | Other callers |
|---|---|---|---|---|
| `attachment_reputation.sql` | 2 | `attachment_reputation` | `internal/database/reputationstore` | none |
| `audit.sql` | 6 | `audit_log`, `users` | `internal/database/auditstore` | none |
| `audit_feed.sql` | 1 | `audit_log` | `internal/database/auditstore` | none |
| `auth.sql` | 32 | `api_keys`, `group_members`, `groups`, `oauth_clients`, `users`, `webhook_configs` | `internal/database/authstore` | `internal/server` (5), `internal/database/userstore` (3), `internal/database/atreststore` (3), `internal/server/notify` (1) |
| `canned_responses.sql` | 5 | `canned_responses` | `internal/database/cannedresponsestore` | none |
| `categories.sql` | 24 | `audit_log`, `categories`, `custom_field_assignments`, `custom_field_defs`, `items`, `tickets`, `types` | `internal/database/categorystore` | `internal/server` (29), `internal/domain/category` (17), `internal/domain/catalogue` (7), `internal/database/setupstore` (1) |
| `custom_fields.sql` | 25 | `categories`, `custom_field_assignments`, `custom_field_defs`, `items`, `ticket_custom_field_values`, `tickets`, `types` | `internal/database/customfieldstore` | `internal/database/categorystore` (1) |
| `email_templates.sql` | 6 | `email_template_overrides` | `internal/database/emailtemplatestore` | none |
| `groups.sql` | 19 | `group_members`, `group_scopes`, `groups`, `tickets`, `users` | `internal/database/groupstore` | `internal/domain/group` (5), `internal/server` (3), `internal/database/ticketstore` (1) |
| `guest_tokens.sql` | 8 | `guest_access_tokens`, `tickets` | `internal/database/ticketstore` | none |
| `idempotency_keys.sql` | 3 | `idempotency_keys` | `internal/database/ticketstore` | `internal/domain/ticket` (3), `internal/server` (1) |
| `instance_secrets.sql` | 2 | `instance_secrets` | `internal/database` | none |
| `oauth_connections.sql` | 40 | `oauth_authorization_requests`, `oauth_grants`, `oauth_public_clients`, `oauth_tokens`, `sessions`, `users` | `internal/database/connectionstore` | `internal/domain/connection` (23), `internal/database/sessionstore` (1) |
| `outbox.sql` | 9 | `notification_outbox` | `internal/database/outboxstore` | `internal/database/txrunner` (1) |
| `password_reset.sql` | 3 | `oauth_authorization_requests`, `oauth_grants`, `password_reset_tokens`, `sessions`, `users` | `internal/database/passwordresetstore` | none |
| `pending_registrations.sql` | 6 | `pending_registrations` | `internal/database/registrationstore` | none |
| `plugins.sql` (deleted by #1059, after `verified_at`) | 5 | `plugins` | `none (no Go caller)` | none |
| `rate_limit.sql` | 5 | `rate_limit_counters` | `internal/database/ratelimitstore` | none |
| `secret_key_check.sql` | 5 | `secret_key_check` | `internal/database/atreststore` | none |
| `sessions.sql` | 10 | `sessions`, `spent_saml_handovers`, `users`, `webauthn_credentials` | `internal/database/sessionstore` | `internal/server` (3), `internal/database/userstore` (2) |
| `settings.sql` | 6 | `settings` | `internal/database/adminstore` | `internal/database/atreststore` (5), `internal/database/setupstore` (1) |
| `setup.sql` | 3 | `categories`, `users` | `internal/database/setupstore` | none |
| `site_icon.sql` | 7 | `site_icon`, `site_icon_files` | `internal/database/siteiconstore` | none |
| `sla.sql` | 23 | `sla_policies`, `sla_records`, `tickets` | `internal/database/slastore` | `internal/database/ticketstore` (6), `internal/domain/sla` (1), `internal/database/categorystore` (1), `internal/domain/ticket` (1) |
| `status_history.sql` | 2 | `statuses`, `ticket_status_history`, `users` | `internal/database/ticketstore` | `internal/domain/ticket` (6) |
| `statuses.sql` | 11 | `group_members`, `statuses`, `ticket_status_history`, `tickets` | `internal/database/ticketstore` | `internal/domain/ticket` (10), `internal/server` (7), `internal/mcp` (1) |
| `tags.sql` | 10 | `tags`, `ticket_tags` | `internal/database/tagstore` | none |
| `ticket_ccs.sql` | 16 | `guest_access_tokens`, `ticket_cc_optouts`, `ticket_ccs`, `tickets`, `users` | `internal/database/ticketstore` | `internal/domain/ticket` (1) |
| `ticket_followers.sql` | 4 | `ticket_followers`, `users` | `internal/database/ticketstore` | none |
| `ticket_reply_search.sql` | 2 | `ticket_replies` | `internal/database/ticketstore` | `internal/database/replyindex` (1) |
| `tickets.sql` | 40 | `attachments`, `categories`, `group_members`, `group_scopes`, `groups`, `items`, `sla_policies`, `sla_records`, `statuses`, `ticket_ccs`, `ticket_links`, `ticket_replies`, `tickets`, `types`, `users` | `internal/database/ticketstore` | `internal/domain/ticket` (27), `internal/server` (10), `internal/mcp` (2) |
| `users.sql` | 66 | `api_keys`, `oauth_authorization_requests`, `oauth_clients`, `oauth_grants`, `sessions`, `ticket_ccs`, `tickets`, `users`, `webauthn_credentials` | `internal/database/userstore` | `internal/server` (15), `internal/domain/user` (15), `internal/domain/registration` (3), `internal/database/atreststore` (3), `internal/database/authstore` (2), `internal/database` (2), `cmd/server` (2), `internal/database/setupstore` (1), `internal/database/webauthnstore` (1), `internal/database/ticketstore` (1), `internal/database/connectionstore` (1), `internal/database/passwordresetstore` (1) |
| `webauthn.sql` | 7 | `oauth_authorization_requests`, `oauth_grants`, `sessions`, `users`, `webauthn_credentials` | `internal/database/webauthnstore` | `internal/database/userstore` (3) |
| `webhook_deliveries.sql` | 6 | `webhook_deliveries` | `internal/database/authstore` | `internal/server/notify` (2), `internal/server` (1) |

Total named queries: 419.

## Plans that matter

These statements have a plan that a test or a recorded measurement pins. A change to one of them
needs its plan checked again.

| Statement | Plan check | What it pins |
|---|---|---|
| Reply match, `SearchTickets` `reply_hits` | `TestReplySearch_MatchQueryCanUseItsIndexes` (src: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_MatchQueryCanUseItsIndexes) | the content index serves a rare word, the recency index serves a common one |
| KPI arms (volume, resolved, open) | `TestKPI_EveryArmCanUseItsIndex` (src: backend/internal/database/ticketstore/kpi_plan_test.go#TestKPI_EveryArmCanUseItsIndex) | each arm can use its index |
| Ticket list at scale | `TestListScale`, run only when `BENCH_LIST` is set (src: backend/internal/database/ticketlist_scale_test.go#TestListScale) | the 1M-ticket shape, with buffers from `auto_explain` |
| Resolved arm of the dashboard | `TestMigration068_TicketsDoneAtIndex` (test: backend/internal/database/migration_000068_done_at_index_test.go#TestMigration068_TicketsDoneAtIndex) | `tickets_done_at_idx` serves `COALESCE(resolved_at, closed_at)` |
| Staff directory, `ListAssignableStaff` | `TestServiceUser_ListedForAdministratorsOnly` (test: backend/internal/database/userstore/service_account_test.go#TestServiceUser_ListedForAdministratorsOnly) for the rows; the plan is the recorded measurement below | the `IN` subquery uses `tickets_assignee_user_idx` |

### Recorded measurements

Numbers that were measured and written down, with the conditions they were measured under. None of
them is a test in the repository, and each would need re-measuring after a change.

- **The query behind `GET /api/v1/staff`, 100,000 accounts and 100,000 tickets.** On Postgres 16.16, a median of 43 ms over three runs (70.9 ms on the first, cold-plan run), 14,272 names returned, about 1.3 MB of JSON. The record is an `EXPLAIN ANALYZE` of the query plus the session lookup; no HTTP request was timed. The ticket lookup is read once from `tickets_assignee_user_idx` as a hashed subplan, not once per account. Conditions: data was synthetic and random; the machine was a local, otherwise idle laptop; only the session sign-in path was timed (0.04 ms). The recorded result is kept with the release gate for this programme, not in the repository. (question: the cost grows with the number of accounts, because each call reads the whole `users` table; no figure at 1 million accounts was measured. The record estimates about ten times the scan time.)
- **Extreme case, every account holds a ticket.** 99,010 names, about 9 MB, 156 ms with an external sort spilling to disk. This cannot happen through the application, because only staff can be given a ticket.
- **Rejected rewrite.** An `EXISTS` form of the directory query was tested and was slower (53.7 to 53.9 ms warm, against 38 to 39 ms for the `IN` form). The `IN` form is kept.
- **Scoped ticket list before `000061`.** Measured at 1 million tickets, a scope on a rare type read 205,000 buffers in 0.8 s, and the partial index `tickets_type_id_idx` was added for it (src: backend/internal/database/migrations/000061_ticket_type_index.up.sql:11).
- **Reply search expression index, rejected.** At 1 million replies, a word in a quarter of them took 39 s with an expression index on `to_tsvector('english', body)`, because the bitmap went lossy and every reply was parsed again. The stored column replaced it (src: backend/internal/database/migrations/000062_reply_search.up.sql:20).
- **Reply search build time.** No measured duration is recorded. The migration's own comment estimates that filling and indexing a million replies takes minutes to hours (src: backend/internal/database/migrations/000062_reply_search.up.sql:10). The tests use small tables.

## Rebuild checklist

- [x] C1 Every table a search reads is in the Data table, and linked to its data note through [[moc-data-model]]
- [n/a] C2 No route is new here; the two routes are in Interfaces
- [x] C3 `list_tickets` is named as the MCP twin
- [n/a] C4 No settings key or environment variable; the limits are constants
- [x] C5 Rules and edge cases are numbered and cited
- [n/a] C6 No events and no audit entries
- [x] C7 The search bar is named in Interfaces
- [x] C8 Pinning tests are named in the rules and in Plans that matter
- [x] C9 Related decision: [[adr-0026-audit-access-retention-provenance]] for the audit search; no ADR covers the ticket search
- [x] C10 Open questions flagged below
- [x] C11 Every rule the search needs is stated in the rules, not only cited
- [x] Feature-specific: each of the 135 indexes is listed once in the inventory; the counts match `pg_indexes` on a database built from the up migrations

## Open questions

Facts the owner should know. The `requester` filter reads `users.display_name` and `users.email` with `ILIKE`, through a subquery, and no index on `users` supports it (rule 6). Its cost at scale was not measured.

The GET /staff figure was measured on synthetic data on one laptop, and the record leaves the figure for 1 million accounts unmeasured. A rebuilder should measure it on their own data before relying on the number.

The reply-search build time was not measured on a real database. The estimate in the migration comment is the only figure in the repository.

DESIGN.md, section "Ticket Search", says: "A ticket also matches when **one** reply holds every word of the search, each as a prefix as above." The same section says: "Uses Postgres's `english` text search configuration, which drops common English stop words (e.g. searching just "IT" matches nothing) — an accepted tradeoff of FTS, not a bug." The code is `buildSearchTSQuery`: it lower-cases each letter-and-digit run, gives it a `:*` prefix and joins the runs with `&`; it does not remove stop words. `to_tsquery('english', ...)` removes them afterwards, so a reply does not have to hold a stop word of the search. The fact for the owner: "every word" in DESIGN.md means every word that is not a stop word (Edge case 11).

The reply arm passes that string to `to_tsquery('english', ...)`: `AND r.body_tsv @@ to_tsquery('english', sqlc.arg(search_query)::text)` (the `reply_hits` CTE of `SearchTickets`). `ReplyMatchesForTickets` uses the same expression for the excerpt (backend/queries/ticket_reply_search.sql:31). (spec: DESIGN.md, section "Ticket Search") (src: backend/internal/database/ticketstore/ticketstore.go#buildSearchTSQuery) (src: backend/queries/tickets.sql:518) (src: backend/queries/ticket_reply_search.sql:31)

---
title: Review of search-and-indexes
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of search-and-indexes

Accuracy review of [[search-and-indexes]] at the pinned commit. Reviewer: Fable. The note is a
data-model note, so it is zero tolerance.

## Summary verdict

**FAIL.** The note goes back to its writer.

What holds:

- The schema holds 121 indexes: 44 primary keys and 77 others. Counted on a scratch database built
  from the 75 up migrations.
- All 77 listed indexes exist, on the table the note names, with the definition the note gives
  (one paraphrase, see claim 12). No index is missing and none is extra. The ten group counts
  (17, 6, 15, 9, 9, 10, 4, 5, 1, 1) match their rows and sum to 77.
- The 44 primary-key tables match. `group_scopes` and `ticket_links` have no primary key.
- 31 query files and 369 named queries. Every per-file count in the map matches.
- The 43 ms statement matches the recorded verdict word for word in its numbers.
- The tsvector design, the trigger, the background fill, the two index builds, the lock, the retry
  and the exit codes are described correctly.

What fails:

- The note presents the guest name, guest email and linked-user matches as arms of the text search.
  They are a separate filter (`requester`), joined with AND.
- Rule 4 gives the wrong condition for the tracking-number prefix match.
- The Data table says `tickets.guest_name` is nullable. It is NOT NULL.
- Two indexes have the wrong "Since" migration.
- Edge case 1 says no test pins it. A test does.

Counts: about 165 claims checked (77 index rows, 44 primary keys, 31 query-file counts, 13 others
sampled one by one below plus the rules). 8 wrong, 5 imprecise, 3 not verifiable.

## Method

- Built scratch database `hb_rev_r3` from every up migration with `psql -1 -v ON_ERROR_STOP=1`,
  read `pg_indexes` and `information_schema.columns`, compared every inventory row by script, ran
  one `to_tsquery` probe, dropped the database.
- For "Since", searched the up migrations for the first one that names each index.
- Counted `-- name:` lines in each file of `backend/queries/`.
- Read `ListTicketsFiltered` and `CountTicketsFiltered` in `backend/queries/tickets.sql`,
  `backend/queries/ticket_reply_search.sql`, `searchPattern` and `buildSearchTSQuery` in the ticket
  store, `backend/internal/database/replyindex/replyindex.go`, and migrations 000014, 000060,
  000061 and 000062.
- Read the staff-lookup gate verdict (programme notes, not in the repository) for the measurement.

## Claims table

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 121 indexes; 44 primary keys, 77 others; 75 up migrations; highest is 000076 | Index inventory | TRUE | scratch database: 121 rows in `pg_indexes`, 44 back a primary key; 75 files; last file `000076_mcp_connections.up.sql` | none |
| 2 | Every listed index, its table and its definition | Index inventory, ten tables | TRUE (77 of 77) | script diff against `pg_indexes` | none |
| 3 | `oauth_clients_user_id_key`, Since 000001 | Uniqueness of a natural key | WRONG | `000041` adds it: `ALTER TABLE oauth_clients ADD CONSTRAINT oauth_clients_user_id_key UNIQUE (user_id)` (line 42). 000001 has no such constraint | change to 000041 |
| 4 | `types_category_id_id_key`, Since 000001 | Uniqueness of a natural key | WRONG | `000013` adds it: `ALTER TABLE types ADD CONSTRAINT types_category_id_id_key UNIQUE (category_id, id)` (line 14) | change to 000013 |
| 5 | `tickets.guest_name`: Null "yes" | Data | WRONG | `000005_guest_fields.up.sql:2`: `guest_name TEXT NOT NULL DEFAULT ''`. `information_schema` says `is_nullable = NO` | Null "no", default `''` |
| 6 | `guest_name` and `guest_email`: Since 000060 | Data | IMPRECISE | 000060 is the trigram index. The column `guest_name` is from 000005 and `guest_email` from 000001. The row for `tracking_number` gives both ("000001, 000021"); these two should as well | "000005, 000060" and "000001, 000060" |
| 7 | "The guest name and guest email are matched as substrings" as a search rule; "A requester's free text also matches the display name and email of the linked user" | Rules, 5 and 6 | WRONG as placed | in `ListTicketsFiltered` these three matches use `requester_pattern`, which the store builds from the `requester` filter (`"%" + likeEscaper.Replace(r) + "%"`), not from `q`. The clause is `AND (requester_pattern IS NULL OR guest_name ILIKE ... OR guest_email ILIKE ... OR reporter_user_id = ANY(...))`. The search clause is separate and has three arms only | see Required fixes 1 |
| 8 | Flow diagram 2: "Search text" feeds `searchPattern`, which feeds the guest and user matches; prose: "A ticket appears if any arm holds. The tracking number, the guest fields and the requester's linked user are matched by pattern" | Flows | WRONG | the search clause is `NOT searching OR tracking_number ILIKE tracking_pattern OR (search_query <> '' AND search_vector @@ ...) OR id IN (SELECT ticket_id FROM reply_hits)`. Three arms. The guest and user matches are a different AND clause with a different pattern | fix 1 |
| 9 | "When the search text starts with an upper-case letter and contains a hyphen, the tracking number is matched as a prefix" | Rules, rule 4 | WRONG | `searchPattern` upper-cases the trimmed text first, then tests the first byte for `A` to `Z`. So `ghd-2025` in lower case is a prefix match too. The pattern is the upper-cased text plus `%` | fix 2 |
| 10 | "No test pins this" (a search that tokenises to nothing) | Edge cases, 1 | WRONG | `backend/internal/database/ticketstore_filtered_test.go#TestListFiltered_UnindexableQueryMatchesNothing` runs `???`, `!!!`, `@#$` and spaces | cite the test; remove the callout |
| 11 | "The requester arm of the search ... no index on `users` supports it" | Open questions, 1 | WRONG framing | same as claim 7: it is the requester filter. The fact that no index on `users` is trigram is TRUE | reword |
| 12 | `group_scopes_unique`: `COALESCE(type_id, 'nil uuid')` | Uniqueness of a natural key | IMPRECISE | the definition is `COALESCE(type_id, '00000000-0000-0000-0000-000000000000'::uuid)`. "nil uuid" is not SQL | write the value |
| 13 | "the reply match in one search has a 5-second time limit" | Rules, rule 8 | IMPRECISE | `DefaultReplyTimeout` is "how long a search that includes replies may run", and DESIGN.md says "the whole statement runs under a five-second limit". When it passes, the statement is run again without the reply arm | say the whole statement |
| 14 | Subject or description matches rank above reply-only matches; tracking-only hits rank last | Rules, rule 3 | IMPRECISE | true only when no `sort` is given. `ORDER BY` uses `ts_rank` only when `sort_key = 'relevance'`. A reply-only hit and a tracking-only hit both have rank 0 and are ordered by `created_at DESC` between themselves | add the condition |
| 15 | "a median of 43 ms over three runs (70.9 ms on the first, cold-plan run), 14,272 names returned, about 1.3 MB ... Postgres 16.16" | Recorded measurements | TRUE | VERDICT.md: "baseline median 42.7 ms (first, cold-plan run 70.9 ms), 14,272 rows", "three runs each", "Postgres 16.16", "~1.3 MB" | none |
| 16 | The ticket lookup is read once as a hashed subplan from `tickets_assignee_user_idx` | Recorded measurements | TRUE | VERDICT.md: "hashed SubPlan 1 -> Index Only Scan using tickets_assignee_user_idx ... built once, not once per user" | none |
| 17 | Heavy case 99,010 names, about 9 MB, 156 ms, external sort; EXISTS form 53.7 to 53.9 ms against 38 to 39 ms; about ten times at 1 million accounts; session path 0.04 ms; synthetic data; idle laptop | Recorded measurements | TRUE | VERDICT.md, sections 2, 4 and 5 | none |
| 18 | The figure is for "`GET /api/v1/staff`" | Recorded measurements | IMPRECISE | the record is an `EXPLAIN ANALYZE` of the query, plus the session lookup. No HTTP request was timed. The record's own heading says so | say "the query behind" |
| 19 | 31 files, 369 queries, and each per-file count | Query file map | TRUE (31 of 31) | counted `-- name:` lines | none |
| 20 | `plugins.sql` has no Go caller | Query file map | TRUE | no call to any of its five methods outside `internal/dbgen` | none |
| 21 | `search_vector` is generated and stored, subject weight A, description weight B, `english`; GIN index on the next statement | Data | TRUE | `000014_ticket_search.up.sql` lines 7 to 13 | none |
| 22 | 000062 adds the column and trigger, fills nothing, builds no index; trigger uses `left(NEW.body, 50000)`; fires on insert and update of `body` | Data; Rules 7 and 12 | TRUE | `000062_reply_search.up.sql` lines 33 to 45; the cited lines 33, 34 and 39 are the right lines | none |
| 23 | Query words: letter and digit runs, at most 10, cut to 64, lower-cased, `:*`, joined with `&` | Rules, rule 2 | TRUE | `buildSearchTSQuery`, `maxSearchTokens = 10`, `maxSearchTokenRunes = 64` | none |
| 24 | Reply cap 2,000; time limit 5 seconds | Rules, rule 8 | TRUE | `DefaultReplyCap = 2000`, `DefaultReplyTimeout = 5 * time.Second` | none |
| 25 | `ReplySearchReady` needs both indexes valid and ready | Rules, rule 9 | TRUE | `ticket_reply_search.sql` line 37 onward: `indisvalid AND indisready` for both | none |
| 26 | Requester searches public replies only; the role decides | Rules, rule 10 | TRUE | `(include_internal OR NOT r.internal)` in both queries | none |
| 27 | Batches of 1,000, 250 ms pause, windows of 100 heap blocks | Rules, rule 13 | TRUE | `replyindex.New`: `BatchSize: 1000, Pause: 250 * time.Millisecond`; `blocksPerWindow = 100` | none |
| 28 | Recency index first, then GIN; `CREATE INDEX CONCURRENTLY IF NOT EXISTS`; an invalid index is dropped first | Rules, rule 14 | TRUE | `indexes`, `Preparer.buildIndexes` | none |
| 29 | `maintenance_work_mem` 256 MB, never lowered | Rules, rule 15 | TRUE | `MaintenanceWorkMem: "256MB"`; `set_config ... WHERE pg_size_bytes($1) > pg_size_bytes(current_setting(...))` | none |
| 30 | Lock key `0x47484452504C59`; a second runner does nothing | Rules, rule 16 | TRUE | `LockKey`; `pg_try_advisory_lock`; `res.Locked` | none |
| 31 | Retry after 30 seconds, doubling to 10 minutes; a taken lock waits the normal interval | Rules, rule 17 | TRUE | `Retry: 30 * time.Second`, `MaxRetry: 10 * time.Minute`, `NextRetry`, `Preparer.Run` | none |
| 32 | Exit codes 0, 1, 2, 3 | Rules, rule 19 | TRUE | `prepare_reply_search.go`: returns 0, 2, 1 and 3 in those cases | none |
| 33 | A stop-word-only search may match nothing | Edge cases, 11 | TRUE, and now run | on the scratch database `to_tsvector('english','the printer is broken') @@ to_tsquery('english','the:*')` is false, with the notice "contains only stop words"; with `the:* & print:*` it is true | state it as fact; close the open question |
| 34 | `GET /api/v1/staff` is for staff and administrators with `RequireMFA` | Interfaces | TRUE | `server.go`: `RequireRole(admin, staff)`, `RequireMFA`, `RequireResource(tickets)` | add that a key needs `tickets:read` |
| 35 | 39 s for the rejected expression index; 205,000 buffers and 0.8 s before 000061 | Recorded measurements | UNVERIFIABLE | the migration comments say so (000062 line 20, 000061 lines 5 to 7). No record of the runs exists | none |
| 36 | "Other callers" counts in the query file map | Query file map | UNVERIFIABLE here | not recomputed; three rows spot-checked (`settings.sql`, `plugins.sql`, `instance_secrets.sql`) and correct | none |
| 37 | `TestListScale` pins the 1M shape | Plans that matter | UNVERIFIABLE here | the test exists and is skipped without `BENCH_LIST`; not run | none |

## Gap list (what a rebuilder would have to guess)

1. **The real search clause.** After fix 1 the note should state the three arms and that the clause
   is `NOT searching OR ...`, where `searching` is "the trimmed `q` is not empty". That flag, and
   not an empty tsquery, is what stops `???` from returning every ticket.
2. **The substring pattern is not escaped.** `searchPattern` returns `"%" + q + "%"` with the raw
   text, so `%` and `_` in `q` are wildcards for the tracking-number match. The requester filter
   does escape (`likeEscaper`). A rebuilder would not know the two differ.
3. **Order of reply hits.** `reply_hits` is ordered `created_at DESC, id` and limited to the cap
   before any other filter applies. DESIGN.md says so; the note says only "capped".
4. **The snippet options.** `ts_headline` runs with `MaxFragments=1, MaxWords=24, MinWords=10`, and
   wraps matches in U+0002 and U+0003. The note does not say.
5. **The preparer's first step.** `prepare` calls `Ready` before it takes a connection or the lock,
   and returns at once when both indexes are valid. The diagram starts at the lock.
6. **Empty-window pause** (10 ms), **text limit** (50,000, shared with the trigger), **progress log
   every 30 seconds**, and the schema lock settings of `EnsureSchema` (2 s timeout, 10 s pause, 30
   attempts) are not in the note.
7. **Dropped and recreated index.** `idx_cfv_field_def` is listed as Since 000009 with the 000065
   definition. The text above the tables explains it; the row should say "000009, redefined 000065".

## Diagram check

- **Sequence diagram (the background pass).** The order is right: lock, fill, recency index, GIN
  index, unlock. It leaves out the `Ready` check before the lock and the drop of an invalid index.
  "wait 250 ms" is drawn as a message to the database; it is a wait in the server.
- **Flowchart (the search arms).** Wrong: see claim 8. Nodes A2 and A3 must go. The correct picture
  is `q` to `searchPattern` to the tracking-number match; `q` to `buildSearchTSQuery` to the vector
  match and to `reply_hits`.

## Open questions in the note

- Question 1 (requester arm, no index): the fact is real, the framing is wrong (claim 11).
- Question 2 (1 million accounts not measured): real; the record says the same.
- Question 3 (build time not measured): real.
- Question 4 (stop words): resolved by claim 33. It can become a rule with a `No test pins this`
  callout.

## Required fixes

1. Remove rules 5 and 6 from the search rules, or restate them as one rule about the filter:
   "The `requester` filter (not `q`) matches the guest name, the guest email, and the display name
   or email of the reporting account, as an escaped, case-insensitive substring. It is joined to the
   search with AND." Redraw flow diagram 2 without A2 and A3. Replace the sentence
   `The tracking number, the guest fields and the requester's linked user are matched by pattern`
   with `The tracking number is matched by pattern`.
2. Rule 4. Old text: `When the search text starts with an upper-case letter and contains a hyphen`.
   New text: `When the trimmed search text starts with an ASCII letter, in either case, and contains a hyphen`.
   Add: "the pattern is the upper-cased text followed by `%`".
3. Data table: `guest_name` Null `no`; Since `000005, 000060`. `guest_email` Since `000001, 000060`.
4. `oauth_clients_user_id_key` Since `000041`. `types_category_id_id_key` Since `000013`.
5. Edge case 1: cite `TestListFiltered_UnindexableQueryMatchesNothing` and delete the callout.
6. Claims 12, 13, 14 and 18 as the table says.

## What I could not check

- I ran no Go test.
- I did not recompute the "Tables read or written" or "Other callers" columns of the query file
  map for all 31 files.
- I did not check the `openapi.yaml` parameters of `listTickets`.
- The measurements in migration comments have no record behind them.

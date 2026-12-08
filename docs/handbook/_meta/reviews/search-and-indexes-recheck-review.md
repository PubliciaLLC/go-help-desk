---
title: "Review: search-and-indexes (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: search-and-indexes (recheck)

Second-pass accuracy review of [[search-and-indexes]] at the pinned commit, after the fixes for
the first review ([[search-and-indexes-review]]). Zero-tolerance area (data model).

## Summary verdict

**PASS.** No WRONG claim and no imprecise claim in the sample. All eight WRONG and five imprecise
claims of the first review are fixed and the new text is true. The search clause is now described
with its three arms, the `requester` filter is a separate rule, and the prefix rule matches
`searchPattern`. The index inventory was compared again by script: 77 of 77 rows match
`pg_indexes` on name, table, definition and introducing migration, and the 44 primary-key tables
match.

Counts: 190 claims checked (77 index rows, 44 primary keys, 31 query-file rows with their counts
and tables, 20 rules, 11 edge cases, 7 others), 0 wrong, 0 imprecise, 2 unverifiable.

Method: scratch database `hb_rev2_scratch` built from all 75 up files, dropped at the end of the
run. The inventory was parsed and diffed against `pg_indexes` (definition compared with spaces and
`::text` casts removed); each "Since" was checked against the first up file that names the index,
and for the 16 constraint-named indexes against the migration that creates the table. The query
file map was checked by script: `-- name:` counts per file, and the set of tables that follow
`FROM`, `JOIN`, `INTO`, `UPDATE` or `USING` in each file's SQL. `ListTicketsFiltered`,
`searchPattern`, `buildSearchTSQuery`, `likeEscaper`, `ticket_reply_search.sql`, the constants of
`replyindex.New` and the recorded verdict file were read. One `to_tsquery` probe was run.

## First-round findings

| First-round claim | State now | Is the fix true? |
|---|---|---|
| 7, 8, 11: guest and linked-user matches presented as search arms (WRONG) | rules 5 and 6 describe the `requester` filter as a separate AND clause; the flowchart has three arms; the Open question is reworded | yes: the search clause is `NOT searching OR tracking_number ILIKE tracking_pattern OR (search_query <> '' AND search_vector @@ ...) OR id IN (SELECT ticket_id FROM reply_hits)`; the `requester_pattern` clause is a separate `AND (... IS NULL OR guest_name ILIKE ... OR guest_email ILIKE ... OR reporter in a users subquery)`; the store builds it with `likeEscaper` (`\`, `%`, `_` escaped) |
| 9: prefix rule (WRONG) | "starts with an ASCII letter, in either case, and contains a hyphen ... the text, upper-cased, followed by `%`" | yes: `searchPattern` upper-cases the trimmed text, tests the first byte for `A` to `Z` and for a hyphen, and returns `upper + "%"`, else `"%" + q + "%"` unescaped |
| 5, 6: `guest_name` nullable, Since (WRONG, IMPRECISE) | "no, default `''`"; Since "000005, 000060" and "000001, 000060" | yes: catalogue and migrations |
| 3, 4: Since of `oauth_clients_user_id_key` and `types_category_id_id_key` (WRONG) | 000041 and 000013 | yes: `000041:42`, `000013:14` |
| 10: "No test pins" edge case 1 (WRONG) | cites `TestListFiltered_UnindexableQueryMatchesNothing` | yes: the function exists |
| 12: `'nil uuid'` | the literal uuid | yes: matches `pg_indexes` |
| 13: 5-second limit | "its whole ticket-list statement" | yes: `DefaultReplyTimeout = 5 * time.Second` |
| 14: ranking condition | rule 3 states it for `relevance` only | yes: `ts_rank` is in the `ORDER BY` only when `sort_key = 'relevance'` and the tsquery is not empty; every sort ends `created_at DESC, id` |
| 18: "for `GET /api/v1/staff`" | "The query behind ..."; "no HTTP request was timed" | yes: the record gives 42.7 ms median, 70.9 ms first run, 14,272 rows, about 1.3 MB, 0.04 ms for the session lookup |
| 33: stop words | edge case 11 states it as fact, with a "No test pins this" callout | yes: probe, `to_tsvector('english','the printer is broken') @@ to_tsquery('english','the:*')` is false with the stop-word notice; with `the:* & print:*` it is true |
| Gaps 1 to 7 | `searching` flag, unescaped pattern, `ts_headline` options, `Ready` first, pauses and lock settings, "000009, redefined 000065" | yes: `Searching: strings.TrimSpace(f.Query) != ""`; `MaxFragments=1, MaxWords=24, MinWords=10`, `chr(2)`, `chr(3)`; `EmptyPause` 10 ms, `ProgressEvery` 30 s, `LockTimeout` 2 s, `LockPause` 10 s, `LockAttempts` 30 |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | 121 indexes: 44 primary keys and 77 others | Index inventory | TRUE | `pg_indexes` count 121; 44 are primary-key indexes |
| 2 | Each of the 77 rows: table, definition, Since | Index inventory | TRUE (77 of 77) | script diff; no row missing, none extra |
| 3 | The ten group counts 17, 6, 15, 9, 9, 10, 4, 5, 1, 1 | Index inventory | TRUE | rows counted under each heading |
| 4 | The 44 primary-key tables; `group_scopes` and `ticket_links` have none | Primary keys | TRUE | set difference is empty |
| 5 | 31 files, 369 queries, each per-file count | Query file map | TRUE (31 of 31) | counted |
| 6 | "Tables read or written" of each file | Query file map | TRUE (31 of 31) | script: the set of tables named after `FROM`, `JOIN`, `INTO`, `UPDATE`, `USING` equals the note's set for every file |
| 7 | Rule 2: letter and digit runs, at most 10, each cut to 64 characters, lower-cased, `:*`, joined with `&` | Rules | TRUE | `buildSearchTSQuery`; the pattern is `[\p{L}\p{N}]+`; the cut is in runes |
| 8 | Rule 8: cap of 2,000 replies | Rules | TRUE | `DefaultReplyCap = 2000`; `reply_hits` is `ORDER BY r.created_at DESC, r.id LIMIT reply_cap` |
| 9 | Rule 10: a requester reads public replies only | Rules | TRUE | `(include_internal OR NOT r.internal)` in both statements |
| 10 | Rule 11: excerpt for at most 200 tickets, from the first 50,000 characters | Rules | TRUE | `ticket_reply_search.sql` lines 6 and 24 |
| 11 | Rule 13: 1,000 rows per batch, 250 ms pause, windows of 100 heap blocks | Rules | TRUE | `replyindex.go` lines 127 and 225 |
| 12 | Rule 15: 256 MB | Rules | TRUE | `MaintenanceWorkMem: "256MB"` |
| 13 | Rule 16: lock key `0x47484452504C59` | Rules | TRUE | `replyindex.go:40` |
| 14 | Rule 17: retry after 30 seconds, doubling to 10 minutes | Rules | TRUE in its constants | `Retry: 30 * time.Second`, `MaxRetry: 10 * time.Minute`; the doubling is pinned by the named test, not run |
| 15 | Rule 19: exit codes 0, 1, 2, 3 | Rules | TRUE | the usage text of `prepare_reply_search.go` line 37 |
| 16 | REST row for `/api/v1/staff`: staff and administrators, `RequireMFA`, and `RequireResource` for an API key | Interfaces | TRUE | `server.go` lines 976 to 978 |
| 17 | Headers `X-Replies-Searched` and `X-Reply-Index: building` | Interfaces | TRUE | `handler_tickets.go` lines 197 and 200 |
| 18 | `000062` does not fill and does not index; trigger uses `left(NEW.body, 50000)` | Data | TRUE | `000062` lines 34 and 39 |
| 19 | `000065` drops and recreates `idx_cfv_field_def` | Index inventory | TRUE | `000065:28` |
| 20 | The directory figures: 43 ms median, 70.9 ms cold, 14,272 names, 99,010 names and 156 ms, 53.7 to 53.9 ms against 38 to 39 ms | Recorded measurements | TRUE to the record | the recorded verdict, lines 40 to 43, 87, 88, 108, 109, 136 to 140 |
| 21 | 39 s for the rejected expression index; 205,000 buffers and 0.8 s before `000061` | Recorded measurements | UNVERIFIABLE | only the migration comments say so (`000062:20`, `000061` header) |
| 22 | "Store package" and "Other callers" columns | Query file map | UNVERIFIABLE in full | not recomputed for all 31 files. The store-package call sets derived for [[schema-conventions-recheck-review]] agree with every row compared (`users.sql`, `sessions.sql`, `password_reset.sql`, `sla.sql`, `oauth_connections.sql`, `outbox.sql`, `webauthn.sql`, `settings.sql`) |
| 23 | The 26 tests named | Rules, Edge cases, Plans | TRUE by name | every function exists |

## Gaps

None that a rebuilder would have to guess.

## Diagram check

- **Sequence diagram (background pass)**: starts with the `Ready` check, then the lock, the fill
  loop with both pauses drawn as a note on the server, the per-index decision (valid: skip;
  invalid: drop; absent: build), the two builds in order, and the unlock. Matches
  `Preparer.prepare` and `Preparer.buildIndexes`.
- **Flowchart (search arms)**: three arms (tracking number, stored vector, reply hits), fed by
  `searchPattern` and `buildSearchTSQuery`. Matches the statement. Nodes A2 and A3 of the first
  version are gone.

## Required fixes

None.

## What I could not check

- No Go test was run; `TestListScale` needs `BENCH_LIST`.
- The measurements quoted from migration comments have no record behind them (claim 21).
- The `openapi.yaml` parameters of `listTickets` were not read; the operationId exists.

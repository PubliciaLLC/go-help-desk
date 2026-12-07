---
title: "Review: ticket-search"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: ticket-search

First accuracy review of [[ticket-search]] at the pinned commit. Every numbered rule and edge case
was checked.

## Summary verdict

**PASS WITH FIXES.** No claim is wrong. Three are imprecise, and one of them would fail a named
test in a rebuild.

1. Rule 19 and the REST section describe `X-Replies-Searched` as a signal of what could not be
   done, with the value `false`. The server also sends `X-Replies-Searched: true` when the reply
   arm ran to the end. `TestWriteReplySearchHeaders` pins the `true` case.
2. Rule 12 and a security note cite `IncludeInternalFor` as the gate on internal notes. Nothing
   outside tests calls that function. The list door sets the flag from `Viewer.IsStaff()`.
3. Rule 8 says a ticket that matches only through a reply or its number has rank zero. With two or
   more words it can have rank 1e-20. The order the rule concludes still holds.

The writer's riskiest claims hold. The reply cap is applied after visibility and before the other
filters (Rule 14). While the index is not ready the reply arm is skipped, not scanned, and the
answer says so (Rules 16 and 19). The tracking arm is a prefix for text that starts with an ASCII
letter and holds a hyphen, a substring otherwise, unescaped (Rule 6).

Counts: 44 claims checked, 0 wrong, 3 imprecise, 0 unverifiable.

Method: read `searchPattern`, `buildSearchTSQuery`, `Store.searchFilteredAt`, `isTimeout`,
`Store.filterParams`, `Store.ReplyMatches`, `cutSnippet`, the `reply_hits` CTE, the search clause
and the `ORDER BY` of `ListTicketsFiltered`, `backend/queries/ticket_reply_search.sql` whole,
migrations 000014 and 000062, `reply_match.go`, `list_result.go`, `writeReplySearchHeaders`,
`Server.ListTickets`, and `handleListTickets` and `repliesNote` in `backend/internal/mcp/server.go`.
Built a scratch database from every up file, probed `ts_rank` and the indexes on
`ticket_replies`, and dropped it. No Go test was run this round; three test bodies were read.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | A search applies when trimmed `q` is not empty | Rule 1 | TRUE | `Searching: strings.TrimSpace(f.Query) != ""` | none |
| 2 | Three arms joined with OR | Rule 2 | TRUE | The last `AND (...)` of the `WHERE` | none |
| 3 | Letter and digit runs, lower-cased, `:*`, joined with `&`; 10 tokens, 64 characters | Rule 3 | TRUE | `searchTokenPattern` is `[\p{L}\p{N}]+`; `maxSearchTokens`, `maxSearchTokenRunes` (runes) | none |
| 4 | `won't-print` is three tokens | Rule 4 | TRUE | Test row: `"won:* & t:* & print:*"` | none |
| 5 | No letters or digits gives an empty query; only the tracking arm is left | Rule 5 | TRUE | Both text arms test `search_query <> ''` | none |
| 6 | Tracking arm: a prefix for an ASCII letter start with a hyphen, a substring otherwise, ignoring case, not escaped | Rule 6 | TRUE | `searchPattern`: `upper[0] >= 'A' && upper[0] <= 'Z' && strings.Contains(upper, "-")` gives `upper + "%"`; else `"%" + q + "%"`; the SQL uses `ILIKE`; no escaper. The cited test searches bare digits and expects a substring match | none |
| 7 | The vector weights the subject above the description | Rule 7 | TRUE | Migration 000014 lines 9 and 10: weights A and B, `english` | none |
| 8 | Order: `ts_rank` highest first, then newest, then id | Rule 8 | TRUE | First and last terms of `ORDER BY` | none |
| 9 | "A ticket that matches only through a reply, or only through its tracking number, has rank zero" | Rule 8 | **IMPRECISE** | Scratch probe: `ts_rank` of a vector that holds one of two ANDed words is `1e-20`, not 0; with one word it is 0. Such a ticket still sorts after every text match, so the conclusion stands. Among non-text matches the order is then not purely by date | Write "has a rank of zero, or of 1e-20 when its own text holds some of the words" |
| 10 | A chosen sort replaces relevance | Rule 9 | TRUE | `ResolvedSort` | none |
| 11 | Reply search is off unless asked for; on by default in the page | Rule 10 | TRUE | `parseBool(q, "search_replies", false)`; `if (q && s.replies !== false) p.search_replies = true` | none |
| 12 | One reply must hold the whole query | Rule 11 | TRUE | `r.body_tsv @@ to_tsquery(...)` per reply row | none |
| 13 | Staff and administrators read internal notes; anyone else reads public replies only; a request cannot change it | Rule 12 | TRUE | `f.IncludeInternal = v.IsStaff()` in the door; `(include_internal OR NOT r.internal)` in both queries; the parser ignores `include_internal` | none |
| 14 | The citation `filter.go#IncludeInternalFor` for that rule | Rule 12, Security note 1 | **IMPRECISE** (citation) | `IncludeInternalFor` has no caller outside tests at this commit. The list door uses `viewer.Viewer.IsStaff`. The function states the same rule by role, but it is not the code that enforces it | Cite `backend/internal/server/doors.go#Server.ListTickets` and `backend/internal/domain/viewer/viewer.go#Viewer.IsStaff` |
| 15 | A reply hit does not widen visibility | Rule 13 | TRUE | The CTE repeats the visibility predicate, and the main query applies it again | none |
| 16 | The newest 2,000 matching replies the viewer may see; the cap is applied after visibility | Rule 14 | TRUE | `DefaultReplyCap = 2000`; in the CTE the visibility predicate is in the `WHERE` and `LIMIT reply_cap` follows `ORDER BY r.created_at DESC, r.id`. Status, date and every other filter are in the outer query only, so they apply after the cap | none |
| 17 | A five-second limit; on expiry the statement runs again without the reply arm | Rule 15 | TRUE | `DefaultReplyTimeout`; `context.WithTimeout`; the `isTimeout` branch | none |
| 18 | While the index is not ready the reply arm is skipped and the answer says so | Rule 16 | TRUE | `ReplySearchReady` false: `f.SearchReplies = false`, then `Searched: ptr(false), IndexBuilding: true`. Ready means both `ticket_replies_body_tsv_idx` and `ticket_replies_created_at_idx` are valid and ready. Scratch database: neither index exists after the migrations alone | none |
| 19 | The index is built in the background or by `prepare-reply-search` | Rule 17 | TRUE | Both cited symbols exist; detail is in the other note | none |
| 20 | A reply is searched on its first 50,000 characters | Rule 18 | TRUE | Migration 000062 line 39; `left(m.body, 50000)` in the excerpt query | none |
| 21 | "The headers say what the reply arm could not do ... sent only ... when there is something to say." | Rule 19, REST | **IMPRECISE** | `writeReplySearchHeaders`: `if m.Searched != nil { Set("X-Replies-Searched", strconv.FormatBool(*m.Searched)) }`. A search whose reply arm ran to the end sends `X-Replies-Searched: true`. The cited test has the row "replies were fully searched" expecting `"true"`. The chapter names only the `false` value. DESIGN.md also names only `false`, so this is a code and spec difference that needs a `> [!question]` | See fix 1 |
| 22 | `reply_match` fields; a snippet of at most 300 characters; never an author | Rule 20 | TRUE | `ReplyMatch`; `MaxSnippetRunes = 300`; `cutSnippet` | See gap 1 |
| 23 | The excerpt comes from the viewer's readable replies | Rule 21 | TRUE | `ticket_reply_search.sql` line 32 | none |
| 24 | An excerpt is shown only when the reply arm ran to the end | Rule 22 | TRUE | `ExcerptsApply`; the door's `if res.Replies.ExcerptsApply() && len(res.Tickets) > 0` | none |
| 25 | Search text never changes what the viewer may see | Rule 23 | TRUE | As claim 15 | none |
| 26 | Fuzzy matching and saved searches are not built | Rule 24 | TRUE | DESIGN.md lists both as deferred; no code for either | none |
| 27 | `???`, `!!!`, `@#$` match on the number or nothing | Edge case 1 | TRUE | The cited test loops those three | none |
| 28 | More than 10 words uses the first 10; a long word is cut to 64 | Edge cases 2, 3 | TRUE | `buildSearchTSQuery` | none |
| 29 | Only spaces is no search | Edge case 4 | TRUE | The cited test has the `"   "` case: "a blank term means no search" | none |
| 30 | Index not ready: text matches, `X-Replies-Searched: false`, `X-Reply-Index: building` | Edge case 5 | TRUE | Claims 18 and 21 | none |
| 31 | `search_replies=true` with no words runs no reply arm and sends no header | Edge case 6 | TRUE | `searchFilteredAt` returns the zero meta; `Searched` is nil and `IndexBuilding` false, so neither header is set | none |
| 32 | A requester does not match through an internal note | Edge case 7 | TRUE | Claim 13 | none |
| 33 | Only stop words match nothing through the vector | Edge case 8 | TRUE | `english` configuration; DESIGN.md says the same | none |
| 34 | The caller's own cancel returns the error | Edge case 9 | TRUE | The fallback branch needs `ctx.Err() == nil` | none |
| 35 | A long reply is searched and excerpted on its first 50,000 characters | Edge case 10 | TRUE | Claim 20 | none |
| 36 | The sequence diagram | Flows | TRUE | Matches `searchFilteredAt` and the door | See diagram check |
| 37 | MCP: `reply_match` on a ticket; a second text block when replies were not searched | MCP tools | TRUE | `handleListTickets`, `repliesNote` (two wordings: index building, time limit) | none |
| 38 | The box waits 300 ms | UI | TRUE | `TicketListPage.tsx` line 188 to 194 | none |
| 39 | "Jump to ticket" is for staff and administrators | UI | TRUE | Rendered under `isStaffOrAdmin` | none |
| 40 | The two notes under the table | UI | TRUE, shortened | Both strings exist. Each has a second sentence the chapter drops: "Try again later to include replies." and "Try a narrower search, or search again." | Quote in full or say "begins" |
| 41 | "Searching all tickets you can see" | UI | TRUE | Line 593 | none |
| 42 | Constants: 2,000, five seconds, 10, 64, 300 | Configuration | TRUE | The five constants | none |
| 43 | `body_tsv` is filled by a trigger and the background build; an empty column never matches | Data | TRUE | Migration 000062: trigger `BEFORE INSERT OR UPDATE OF body`; a NULL never matches `@@` | none |
| 44 | Security notes 2 to 4 | Security notes | TRUE | Claims 15, 16, 17; every value is a bound parameter | none |

## Gaps a rebuilder would have to guess

1. **How the matched words are marked, and which reply is excerpted.** The snippet wraps each
   matched word in U+0002 and U+0003 (`SnippetStart`, `SnippetStop`), not in HTML. It comes from
   the newest matching reply the viewer may read, one per ticket. It is built by `ts_headline`
   with `MaxFragments=1, MaxWords=24, MinWords=10`. A cut that lands inside a highlight is closed
   with the stop marker inside the 300. DESIGN.md states the markers; the chapter says only
   "marked".
2. **The value `true` of `X-Replies-Searched`** (claim 21).
3. **The prefix pattern is upper-cased and the substring pattern is not.** Both go through
   `ILIKE`, so the answer is the same. Worth one clause so a rebuilder does not look for a
   case rule.
4. **The time limit covers the group and scope reads too.** `listFilteredAt(limited, ...)` runs
   `filterParams` under the limited context. A slow group read counts against the five seconds.
5. **A failed `ReplySearchReady` read is an error**, not a fallback: the request answers 500.
6. **The MCP note's two wordings** are not quoted.
7. **Excerpts are read only for the page.** `ReplyMatchesForTickets` takes the ids of the page
   (at most 200) and runs after the list. The diagram shows this; no rule says it.

## Diagram check

The sequence diagram matches the code. One label is loose: the first branch reads "q yields no
tokens or replies not asked", and its message "list with tracking and vector arms only" is right
only when `q` is set at all; with no `q` there is no search clause. The last step is correct:
`ReplyMatches` runs only when `Searched` is true and the page is not empty.

## Required fixes

1. Rule 19 and the REST list. Old: "`X-Replies-Searched: false` when the reply arm was dropped by
   the time limit or the index is not ready."
   New: "`X-Replies-Searched` is sent whenever the request asked for reply search and the store
   reached a verdict: `true` when the reply arm ran to the end, `false` when it was dropped by the
   time limit or the index is not ready. It is absent when the search has no words." Add
   `> [!question] DESIGN.md names only the value false. The code also sends true. Which is meant?`
2. Rule 12 and Security note 1: replace the `IncludeInternalFor` citation (claim 14).
3. Rule 8: reword the rank sentence (claim 9).
4. Rule 20: add the markers, "newest", and the headline options (gap 1).
5. UI: quote both notes in full.

## Open questions check

All three are real. The third is correct that filters apply after the cap; the SQL shows it
(claim 16).

## Not checked

- No Go test was run.
- The background build (Rule 17) beyond the existence of the two cited symbols; it belongs to
  [[search-and-indexes]].
- The page's jump-to-ticket error handling.

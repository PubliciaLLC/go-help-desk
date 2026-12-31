---
title: Ticket search
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/filter.go
  - backend/internal/domain/ticket/reply_match.go
  - backend/internal/domain/ticket/list_result.go
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/internal/database/replyindex/replyindex.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/mcp/server.go
  - backend/queries/tickets.sql
  - backend/queries/ticket_reply_search.sql
  - backend/internal/database/migrations/000014_ticket_search.up.sql
  - backend/internal/database/migrations/000062_reply_search.up.sql
  - backend/cmd/server/prepare_reply_search.go
  - frontend/src/pages/TicketListPage.tsx
  - frontend/src/lib/ticketSearch.ts
design_sections:
  - "Ticket Search"
migrations: ["000014", "000021", "000062"]
openapi_tags: [Tickets]
aliases: [search, full text search, reply search, q]
---
# Ticket search

Staff and requesters search the ticket list with the `q` parameter. A search matches three things: the tracking number, the subject and description (through a stored full-text vector), and, when asked for, the text of the replies. Results are ranked by relevance unless a sort is chosen. Reply search is built in the background after an upgrade, and until the index is ready the page says so. This chapter covers the search clause, how the text becomes a query, the reply arm and its limits, and the web page. The list parameters and their rules are in [[ticket-list-views-and-filters]]. The indexes and the query-file map are in [[search-and-indexes]], which this chapter does not repeat.

**Spec:** `DESIGN.md`, section "Ticket Search". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the search clause and its three arms; the text-to-query rules; the tracking-number match; the full-text vector; reply search (the `search_replies` flag, the reply arm, its caps, timeout and build state); the reply excerpt; relevance ordering; the signals the page and MCP receive; the web search box and the jump to a ticket.
Out: the indexes, their definitions and the plans the team checks by hand, which are in [[search-and-indexes]]. The background build's batching, locking and retries, which are in [[search-and-indexes#Rules]] (rules 13 to 20). The list parameters other than `q`, which are in [[ticket-list-views-and-filters]]. The audit log's own search, which is in [[audit]].

## Concepts

- **Search arm**: one of three conditions joined with OR in the search clause: the tracking number, the vector, and the reply hits.
- **Tokens**: the letter and digit runs of the search text. Each token is lower-cased and matched as a prefix.
- **Reply hit**: a ticket with at least one reply that holds every token. Words in different replies do not combine.
- **Reply index**: the stored `body_tsv` column of `ticket_replies` and its two indexes. It is built by the server, not by a migration, except for the column. See [[search-and-indexes]].
- **Excerpt**: the short piece of a matching reply that the page shows under a ticket, with the matched words marked. The code calls it a snippet (`reply_match.snippet`).

## Data

| Table | Column | Role here | Data note |
|---|---|---|---|
| `tickets` | `search_vector` | a generated `tsvector` of the subject (weight A) and description (weight B), `english` configuration | [[data-tickets#tickets]] |
| `tickets` | `tracking_number` | matched by the tracking-number arm | [[data-tickets#tickets]] |
| `ticket_replies` | `body_tsv` | the reply's `tsvector`, filled by a trigger and by the background build; a reply whose column is empty never matches | [[data-tickets#ticket_replies]] |
| `ticket_replies` | `internal` | decides whether a reply is searched for this viewer | [[data-tickets#ticket_replies]] |

## Rules

1. A search applies when `q`, trimmed, is not empty. The store reads it as `searching` and builds the query from it. (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/internal/domain/ticket/filter.go#ParseListFilter)
2. The search clause has three arms, joined with OR: the tracking number matches the tracking pattern, the vector matches the text query, or the ticket appears in the reply hits. (src: backend/queries/tickets.sql:270) (spec: DESIGN.md, section "Ticket Search")
3. The text becomes a query in Go. The code takes runs of letters and digits, lower-cases them, gives each a prefix mark (`:*`), and joins them with `&`. At most 10 tokens are kept and each is cut to 64 characters. (src: backend/internal/database/ticketstore/ticketstore.go#buildSearchTSQuery) (src: backend/internal/database/ticketstore/ticketstore.go#maxSearchTokens) (src: backend/internal/database/ticketstore/ticketstore.go#maxSearchTokenRunes) (test: backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery) (test: backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery_Caps)
4. Punctuation separates words. An apostrophe or a hyphen splits a word, so `won't-print` becomes three tokens. (test: backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery)
5. Text with no letters or digits gives an empty query. The vector arm then does not match, and the tracking arm is the only one left, so such a search never returns every ticket. (src: backend/queries/tickets.sql:270) (test: backend/internal/database/ticketstore_filtered_test.go#TestListFiltered_UnindexableQueryMatchesNothing)
6. The tracking arm matches a prefix when the trimmed text starts with an ASCII letter and contains a hyphen, for example `GHD-2025-0`. Otherwise it matches a substring, ignoring case. The prefix pattern is upper-cased and the substring pattern is not; both are matched with `ILIKE`, so the case of the text does not change the answer. `%`, `_` and `\` in the text match literally. (src: backend/internal/database/ticketstore/ticketstore.go#searchPattern) (test: backend/internal/server/handler_tickets_filters_test.go#TestListTickets_TicketNumberSearchIsUnchanged) > [!question] DESIGN.md describes the tracking-number search as a prefix match (`GHD-2025-0` matches the series). The code matches a substring for text that does not start with a letter and contain a hyphen, so a bare `0001` matches any tracking number containing it. The test named in this rule pins the substring case for a bare number, and it also pins that `%`, `_` and `\` match literally.
7. The vector arm matches `search_vector`, which weights the subject above the description. (src: backend/internal/database/migrations/000014_ticket_search.up.sql:9) (test: backend/internal/database/database_test.go#TestTicketStore_FullTextSearch)
8. Under no sort, a search is ranked by `ts_rank` on the vector, highest first, then by creation time, newest first, then by id. A ticket that matches only through a reply, or only through its tracking number, has a rank of zero when the query is one word, and of `1e-20` when it has two or more. `ts_rank` returns that small value for a vector that holds only some of the ANDed words, or none. Either way such a ticket sorts after every ticket whose text matches. Within one query, every such ticket has the same rank, so they fall back to date order. (src: backend/queries/tickets.sql:270) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_TicketTextOutranksReplyOnly)
9. A sort chosen by the caller replaces relevance. The text then only narrows the list. (src: backend/internal/domain/ticket/filter.go#Filter.ResolvedSort) (test: backend/internal/database/ticketstore_search_test.go#TestListFiltered_RelevanceUntilAColumnIsChosen)
10. Reply search is off unless the request sends `search_replies=true`. The default is `false` in the API and on in the page. (src: backend/internal/domain/ticket/filter.go#ParseListFilter) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_OffUnlessAskedFor) (test: backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_NoReplyMatchUnlessAskedFor)
11. The reply arm asks for replies whose `body_tsv` holds the whole query, and the ticket matches when one reply does. Words that are in different replies, or one in a reply and one in the subject, do not combine. (src: backend/queries/tickets.sql:270) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_WordsMustShareOneReply)
12. The role decides which replies the reply arm may read. Staff and administrators read public replies and internal notes. A requester, and any viewer that is not staff or administrator, reads public replies only. A request cannot change this. The list door sets the flag from the viewer's kind (`Viewer.IsStaff`). A copy recipient's search reads public replies only. A requester listing copied tickets (`relation`) is a requester viewer, so the flag is off. A staff account, the only kind a reply-notes copy can be (an administrator always opens a ticket as an administrator, never as a copy), is refused `relation` and lists by its own scope, so no search reaches notes through a copy row. (src: backend/internal/server/doors.go#Server.ListTickets) (src: backend/internal/domain/viewer/viewer.go#Viewer.IsStaff) (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (src: backend/queries/tickets.sql:270) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_OnlyAnInternalNoteMatches)
13. A reply hit does not widen what the viewer may see. The reply arm applies the same visibility as the rest of the query. (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_ReplyHitDoesNotWidenVisibility)
14. The reply arm looks at the newest 2,000 matching replies the viewer may see. The cap is applied after visibility, so a requester's own matches are not crowded out. (src: backend/internal/database/ticketstore/ticketstore.go#DefaultReplyCap) (src: backend/queries/tickets.sql:270) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_CapIsAppliedToWhatTheViewerMaySee) > [!question] No test pins the value 2,000. The test uses a cap of one.
15. A search that asks for replies runs its statement under a five-second limit. The limit covers the whole statement, including the group and scope reads that run before it. When the limit passes, the statement runs again without the reply arm, and the answer says so. (src: backend/internal/database/ticketstore/ticketstore.go#DefaultReplyTimeout) (src: backend/internal/database/ticketstore/ticketstore.go#Store.searchFilteredAt) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_TimeLimitDropsTheReplyArm) (test: backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_NoReplyMatchWhenTheTimeLimitPassed) Every list statement without the reply arm, the one that follows a dropped reply arm included, has its own five-second limit, with or without search text. Past it the request is `503 list_timeout`. The caller's own cancellation is not turned into that error. (src: backend/internal/database/ticketstore/ticketstore.go#Store.listFilteredAt) One account runs two lists at once from a browser session and one through keys and connected apps; up to 20 more of each wait at most 10 seconds, and past that the answer is the same `503`. REST and MCP share the turns.
16. While the reply index is not ready, a search that asks for replies is answered from the ticket text only. The reply arm is skipped, not run as a scan, and the answer says that the index is building. A failed read of the readiness check is an error, not a fallback: the list fails with it. (src: backend/internal/database/ticketstore/ticketstore.go#Store.searchFilteredAt) (src: backend/queries/ticket_reply_search.sql:37) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_SkippedWhilePreparing) (test: backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_NoReplyMatchWhileTheIndexIsBuilt)
17. The reply index is built by the server in the background after the migrations, or by the command `prepare-reply-search` in the foreground. The batching, the lock, the index builds and their retries are in [[search-and-indexes#Rules]]. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearch) (src: backend/internal/database/replyindex/replyindex.go#Preparer.Run)
18. A reply is searched on its first 50,000 characters. Words after that point are not found, and the excerpt comes from the same part. (src: backend/internal/database/migrations/000062_reply_search.up.sql:39) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_ALongReplyIsSearchedOnItsFirst50000Characters)
19. The `X-Replies-Searched` and `X-Reply-Index` headers report what the reply arm did. Both are sent only when the request asked for reply search (`search_replies=true`). `X-Replies-Searched` is sent whenever the store reached a verdict: `true` when the reply arm ran to the end, and `false` when the time limit dropped it or the index is not ready. `X-Reply-Index: building` is sent while the index is not ready. Neither header is sent when the query has no words. (test: backend/internal/server/handler_tickets_reply_signals_http_test.go#TestListTickets_ReplySearchHeaders) (test: backend/internal/server/handler_tickets_reply_signals_http_test.go#TestListTickets_ReplySearchHeadersAreAbsentUnlessAskedFor)
    DESIGN.md states both values. (spec: DESIGN.md, section "Ticket Search") (src: backend/internal/server/handler_tickets.go#writeReplySearchHeaders) (test: backend/internal/server/handler_tickets_reply_signals_test.go#TestWriteReplySearchHeaders) (test: backend/internal/server/handler_tickets_reply_signals_http_test.go#TestListTickets_ReplySearchHeadersAreAbsentUnlessAskedFor)
20. A ticket found through a reply carries `reply_match`: the reply's id, whether it is internal, its time, and a snippet of at most 300 characters with the matched words marked. It never carries an author. The snippet is taken from one reply per ticket, the newest reply the viewer may read that holds the query. It is built by `ts_headline` with `MaxFragments=1, MaxWords=24, MinWords=10`. The matched words are wrapped in U+0002 and U+0003, not in HTML. A cut of the snippet that lands inside a highlight is shortened by one character and closed with the U+0003 stop marker, so it stays within 300 characters. (src: backend/internal/domain/ticket/reply_match.go#ReplyMatch) (src: backend/internal/database/ticketstore/ticketstore.go#Store.ReplyMatches) (src: backend/internal/database/ticketstore/ticketstore.go#cutSnippet) (test: backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_ReplyMatchForStaff)
21. The excerpt is taken from the viewer's own readable replies, so a requester never receives an excerpt of an internal note, even on a ticket that matched on its subject. (src: backend/queries/ticket_reply_search.sql:1) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_NoSnippetFromAnInternalNote) (test: backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_ReplyMatchNeverShowsAnInternalNoteToARequester)
22. An excerpt is shown only when the reply arm ran to the end. A page chosen without the reply arm shows no excerpts. Excerpts are read only for the tickets on the page (at most 200), after the list runs. (src: backend/internal/domain/ticket/reply_match.go#ReplySearchMeta.ExcerptsApply) (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_TimeLimitDropsTheReplyArm)
23. Search text never changes what the viewer may see. A requester's search reads their own tickets only, and, with `relation` set to `cc` or `all` and the copy reaching the ticket (`viewer.CopyReach`: the switch on, the guest position not Off, a guest's ticket only in Guest submission), the tickets they are copied on ([[copy-recipients]]). (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (spec: DESIGN.md, section "Ticket Search") (test: backend/internal/server/handler_tickets_search_visible_test.go#TestSearchVisible_RequesterStillSeesOnlyTheirOwn)
24. Fuzzy and typo-tolerant matching are not built. Saved searches are not built. (spec: DESIGN.md, section "Ticket Search")

## Edge cases

1. A search of `???`, `!!!` or `@#$` matches on the tracking number or nothing. It never returns every visible ticket. (test: backend/internal/database/ticketstore_filtered_test.go#TestListFiltered_UnindexableQueryMatchesNothing)
2. A search with more than 10 words uses the first 10. (test: backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery_Caps)
3. A word longer than 64 characters is cut to 64. (test: backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery_Caps)
4. A search of only spaces is the same as no search. (test: backend/internal/database/ticketstore_filtered_test.go#TestListFiltered_UnindexableQueryMatchesNothing)
5. A search for `printer` when the index for replies is not ready returns the ticket-text matches, `X-Replies-Searched: false` and `X-Reply-Index: building`. (test: backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_NoReplyMatchWhileTheIndexIsBuilt)
6. A search with `search_replies=true` and no words in `q` runs no reply arm, and sends no reply header. (src: backend/internal/database/ticketstore/ticketstore.go#Store.searchFilteredAt) > [!question] No test pins the absence of the headers for this case.
7. A requester searches a word that appears only in an internal note: the ticket does not match through the reply. (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_RequesterResultsDoNotDependOnInternalNotes)
8. A search of only stop words, such as `the`, matches nothing through the vector. This is the `english` configuration's behaviour and is described in [[search-and-indexes#Edge cases]]. (src: backend/internal/database/ticketstore/ticketstore.go#buildSearchTSQuery) > [!question] No test in this chapter pins it.
9. A statement cancelled by the caller's own context returns the error and does not fall back to the search without replies. (src: backend/internal/database/ticketstore/ticketstore.go#Store.searchFilteredAt) (src: backend/internal/database/ticketstore/ticketstore.go#isTimeout) > [!question] No test pins the caller-cancel case.
10. A reply longer than 50,000 characters is searched and excerpted on its first 50,000 characters. (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_ALongReplyIsSearchedOnItsFirst50000Characters)

## Flows

```mermaid
sequenceDiagram
    participant C as Client
    participant D as List door
    participant S as ticketstore
    participant DB as Postgres
    C->>D: GET /tickets?q=...&search_replies=true
    D->>S: ListFilteredWithMeta(filter)
    alt q has no words, or replies not asked
        S->>DB: list with no reply arm (with q empty, no search clause at all), 5 s limit
    else replies asked and words present
        S->>DB: ReplySearchReady?
        alt index not ready
            S->>DB: list without reply arm (5 s limit)
            S-->>D: Searched=false, IndexBuilding=true
        else index ready
            S->>DB: list with reply arm (5 s limit)
            alt limit passed
                S->>DB: list again without reply arm (5 s limit)
                S-->>D: Searched=false
            else
                S-->>D: Searched=true
            end
        end
    end
    D->>DB: ReplyMatches for the page (only when Searched=true)
    D-->>C: 200 bare array; headers only when there is something to say
```

Caption: the store's path through a search that asks for replies. The reply arm is skipped while the index is building and dropped when the time limit passes. A list statement without the reply arm that passes its own limit ends in `503 list_timeout`. (src: backend/internal/database/ticketstore/ticketstore.go#Store.searchFilteredAt) (src: backend/internal/server/doors.go#Server.ListTickets)

## Interfaces

### REST

`GET /api/v1/tickets` with `q` and `search_replies`, documented under `listTickets` in [[ticket-list-views-and-filters]] (src: docs/api/openapi.yaml#listTickets). The body is a bare array. When `search_replies=true` is sent with words in `q`, the headers are:

- `X-Replies-Searched: true` when the reply arm ran to the end, and `false` when the time limit dropped it or the index is not ready. Absent when the query has no words.
- `X-Reply-Index: building` while the index is not ready.

DESIGN.md names both values; a test pins `true` (rule 19). (spec: DESIGN.md, section "Ticket Search")

(src: backend/internal/server/handler_tickets.go#writeReplySearchHeaders)

### MCP tools

`list_tickets` takes `q` and `search_replies`. A ticket found through a reply carries `reply_match`. When the replies could not be searched, a second text block says so, in one of two wordings. While the index is building it reads "Replies were not searched: reply search is still being prepared after an upgrade. The tickets listed match on subject, description or number only. Try again later." When the time limit passed it reads "Replies were not searched: the search took too long. The tickets listed match on subject, description or number only. A more specific search may finish in time." (src: backend/internal/mcp/server.go#Server.handleListTickets) (src: backend/internal/mcp/server.go#repliesNote) (test: backend/internal/server/mcp_reply_search_test.go#TestMCP_ReplySearch_SaysWhenRepliesWereNotSearched) (test: backend/internal/server/mcp_reply_search_test.go#TestMCP_ReplySearch_RequesterNeverMatchesInternalNotes)

### UI

- `frontend/src/pages/TicketListPage.tsx` holds the search box. The box waits 300 milliseconds after typing, then writes the search into the address. The list is fetched as the address changes, with no minimum length.
- The page sends `search_replies=true` whenever `q` is set and the replies filter is not turned off (`frontend/src/lib/ticketSearch.ts#toApiParams`).
- For a staff member or administrator, the box also offers "Jump to ticket". It sends the box text to `GET /api/v1/tickets/{id}` as a tracking number or an id, and opens the ticket. A failure is shown inline, and typing clears it. Enter in the box does the same as the button when the text looks like a tracking number or a UUID; any other text is only a search. A requester has no jump. While a later search is still running, a spinner in the box says the rows are still the previous search's.
- On the Search view the page says "Searching all tickets you can see".
- When the reply search was not complete, the page shows one of two notes under the table. While the index is building it reads "Reply search is still being prepared, so these results cover ticket subjects and descriptions only. Try again later to include replies." When the time limit passed it reads "Replies weren't fully searched, so tickets that matched only through a reply may be missing. Try a narrower search, or search again." (src: frontend/src/pages/TicketListPage.tsx#TicketListPage)

![Search results for fuser, with a reply that matches shown as a snippet beside its ticket](../../assets/screenshots/43-ticket-list-reply-match.png)

*Screen: ticket search with a reply match, signed in as Jordan Blake (staff), extras seed. Shot 43-ticket-list-reply-match.png, captured at 7ca7e671078d.*

![Search results for printer under a yellow warning that replies were not fully searched](../../assets/screenshots/44-ticket-list-replies-not-searched.png)

*Screen: ticket search with replies not searched, signed in as Jordan Blake (staff), extras seed. Shot 44-ticket-list-replies-not-searched.png, captured at 7ca7e671078d.*

![Search results for printer under a yellow notice that reply search is still being prepared](../../assets/screenshots/45-ticket-list-reply-index-preparing.png)

*Screen: ticket search while the reply index is preparing, signed in as Jordan Blake (staff), extras seed. Shot 45-ticket-list-reply-index-preparing.png, captured at 7ca7e671078d.*

## Configuration

No settings key and no environment variable applies to search. The reply cap (2,000), the time limits (five seconds each), the lists one account runs at once (two, and one for keys and connected apps), the token limits (10 and 64 characters) and the excerpt length (300 characters) are constants in the code. (src: backend/internal/database/ticketstore/ticketstore.go#DefaultReplyCap) (src: backend/internal/domain/ticket/reply_match.go#MaxSnippetRunes)

## Events and audit

No event and no audit entry. A search only reads.

## Security notes

- The viewer's role decides whether internal notes are searched and whether an excerpt may show them. The request cannot change it. The query applies the same test a second time when it builds an excerpt. (src: backend/internal/server/doors.go#Server.ListTickets) (src: backend/internal/domain/viewer/viewer.go#Viewer.IsStaff) (src: backend/queries/ticket_reply_search.sql:1)
- A search cannot reveal a ticket that the viewer cannot see, because the visibility clause applies to every arm. (test: backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_ScopedStaffFindsExactlyWhatTheirScopeAdmits)
- The cost of a search is bounded by the token limit, the reply cap and the five-second limits, so one request cannot run without end, and the turns keep one account from holding the whole connection pool. (src: backend/internal/database/ticketstore/ticketstore.go#DefaultReplyTimeout)
- The text is passed as a bound parameter, so it cannot change the SQL. (src: backend/queries/tickets.sql:270)

## Tests that pin it

- `backend/internal/database/database_test.go#TestTicketStore_FullTextSearch`: prefix matching, subject above description.
- `backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery`: the token rules.
- `backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery_Caps`: the token and length caps.
- `backend/internal/database/ticketstore_filtered_test.go#TestListFiltered_UnindexableQueryMatchesNothing`: a search with no tokens matches nothing.
- `backend/internal/database/ticketstore_search_test.go#TestListFiltered_RelevanceUntilAColumnIsChosen`: relevance, and a sort replacing it.
- `backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_WordsMustShareOneReply`: words do not combine across replies.
- `backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_OnlyAnInternalNoteMatches` and `#TestReplySearch_NoSnippetFromAnInternalNote`: role and excerpts.
- `backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_CapIsAppliedToWhatTheViewerMaySee`: the cap applies after visibility.
- `backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_TimeLimitDropsTheReplyArm`: the timeout fallback.
- `backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_SkippedWhilePreparing`: the skipped arm while the index builds.
- `backend/internal/database/ticketstore_reply_search_test.go#TestReplySearch_ALongReplyIsSearchedOnItsFirst50000Characters`: the first 50,000 characters.
- `backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_NoReplyMatchWhenTheTimeLimitPassed`: the header and the absent excerpts.
- `backend/internal/server/handler_tickets_reply_match_test.go#TestListTickets_ReplyMatchNeverShowsAnInternalNoteToARequester`: no internal excerpt for a requester.
- `backend/internal/server/mcp_reply_search_test.go#TestMCP_ReplySearch_SaysWhenRepliesWereNotSearched`: the MCP second block.

## Rebuild checklist

- [ ] C1 tables listed and linked: `tickets`, `ticket_replies` ([[data-tickets#tickets]], [[data-tickets#ticket_replies]]).
- [ ] C2 routes listed: `GET /api/v1/tickets` (operationId `listTickets`).
- [ ] C3 MCP twin: `list_tickets`.
- [ ] C4 settings keys and environment variables: none apply.
- [ ] C5 rules and edge cases numbered and cited.
- [ ] C6 events and audit: none.
- [ ] C7 UI pages and components named.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: none apply here.
- [ ] C10 open questions flagged.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: the index inventory and the background build are in [[search-and-indexes]], which a rebuilder reads with this note; the query text is in `backend/queries/tickets.sql`.

## Open questions

> [!question] The tracking arm does not escape `%` and `_` (rule 6). A search for `_` matches any single character in the tracking number. DESIGN.md does not say whether this is wanted. The list-filter `requester` does escape them.

> [!question] The limit of 2,000 newest matching replies (rule 14) is not pinned by any test. The value is a constant. Should a test hold it?

> [!question] A search that asks for replies is answered without the reply arm when the index is not ready or the time limit passes, and the page says so. A common word can still miss an older ticket when the cap is reached, because filters apply after the cap. DESIGN.md states this. No test pins the case where a filter applies after the cap.


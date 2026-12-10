---
title: "Review: text-formatting"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: text-formatting

First accuracy review of [[text-formatting]] at the pinned commit. Not a zero-tolerance area. The
frontend pipeline was read file by file, and every limit was checked for its unit (bytes,
characters or UTF-16 code units).

## Summary verdict

**FAIL.** 2 WRONG and 6 IMPRECISE of 46 claims checked is 17 percent, over the 10 percent line.

- **WRONG, Edge case 1:** "Plain posts are never formatted." Every plain post has a
  **Show formatted** button that formats it through the same renderer. A test and DESIGN.md both
  say so.
- **WRONG, Rule 21:** the bracket limit is "more than 3,000 square-bracket characters". The code
  counts only the opening bracket `[`.
- The note leaves out a whole limit that its DESIGN.md section states: the page budget of
  300,000 formatted nodes and its sixth message. It also leaves out the rule that a link to the
  help desk's own attachment routes is not a link.
- Units: the server limits are correctly in bytes. The page limits of 50,000 and 5,000 are UTF-16
  code units; Rule 20 says so, and Rules 28 and 29, the Concepts entry and the checklist call the
  same thresholds "characters".

Counts: 46 claims checked (31 rules, 7 edge cases, 8 others), 2 wrong, 6 imprecise,
0 unverifiable.

## Method

Read `markdownLimits.ts`, `markdownRunner.ts`, `markdownBackend.ts`, `markdown.worker.ts`,
`markdownCore.ts`, `markdownAllowList.ts`, `markdownComponents.tsx`, `pageBudget.ts`,
`TicketText.tsx`, `api/tickets.ts`, `api/guest.ts`, `eslint.config.js`; on the server
`text_format.go`, `mcp/server.go` (`mcpTextFormat`), `ticket.go` (`ParseTextFormat`),
`service.go` (limits, `addReply`, `create`), `notify/format.go`, migration `000055`; and the whole
DESIGN.md section "Ticket text formatting". Test titles were listed for the collapse, hardening,
page and runner suites. One server probe (run for the submission review) confirmed
`"format":""` is `400 invalid_format`. No frontend test was run.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Format is `plain` or `markdown`, stored, never inferred | Rule 1 | TRUE | `ParseTextFormat` | |
| 2 | Four REST routes; absent is `plain` | Rule 2 | TRUE | `restTextFormat` | |
| 3 | MCP default `markdown` | Rule 3 | TRUE | `mcpTextFormat` | |
| 4 | Empty, wrong case, `html`, number, `null` refused; 400 `invalid_format` or a tool error | Rule 4 | TRUE | raw JSON is kept, so a number and `null` reach `ParseTextFormat`; probe for `""` | |
| 5 | The web app always sends `markdown` | Rule 5 | TRUE | `tickets.ts` (create and reply), `guest.ts` (create and reply) | |
| 6 | Reply at most 50,000 **bytes**; 400 `body_too_long` | Rule 7 | TRUE | `len(body) > MaxReplyLength`; "body must be at most 50000 bytes" | |
| 7 | Description at most 50,000 **bytes** by `len` | Rule 8 | TRUE | `len(in.Description) > MaxDescriptionLength` | |
| 8 | Notes, canned responses and settings are plain | Rule 9 | TRUE | DESIGN.md | |
| 9 | React text nodes; `href` the only user-data attribute; lint bans | Rule 10 | TRUE | `markdownComponents.tsx` header comment and component map; `eslint.config.js` bans `dangerouslySetInnerHTML`, `rehype-raw`, `hast-util-raw` | |
| 10 | Raw HTML is text | Rule 11 | TRUE | `htmlToText` | |
| 11 | The allow list | Rule 12 | TRUE | `MARKDOWN_ALLOW_LIST`: 26 tags. `span` (highlight tokens) and the table parts are not named in the note | |
| 12 | Six heading levels are one small bold line | Rule 13 | TRUE | `heading` renders an `h4` | |
| 13 | Image becomes `[image: alt]`; inside a link, plain text | Rule 14 | TRUE | `imagesToLinks` | |
| 14 | New tab, the `rel`, `safeUrl` | Rule 15 | TRUE | `renderLink`, `safeUrl`. One exception is missing: see Gaps 2 | |
| 15 | `mailto:` rules | Rule 16 | TRUE | `mailtoAddresses` (also refuses a backslash and a second `@`) | |
| 16 | Invisible characters removed; `xn--` | Rule 17 | TRUE | `stripInvisibleInLinks`, `describeTarget` | |
| 17 | 13 languages; lowlight; closed class pattern | Rule 18 | TRUE | `CODE_LANGUAGES` has 13; `LANGUAGE_CLASS`, `HLJS_CLASS` | |
| 18 | Real host after the link unless the text is exactly the URL | Rule 19 | TRUE | `textIsExactDestination` (also needs printable ASCII and no `user:password@`) | |
| 19 | Over 50,000 is never formatted; `text.length` is **UTF-16 code units** | Rule 20 | TRUE | `text.length > MAX_FORMATTED_CHARS` | |
| 20 | "more than 4,000 runs of delimiter characters, more than 3,000 square-bracket characters, or a block nesting deeper than 20" | Rule 21 | **WRONG** (the bracket figure) | `if (c === '[') brackets++`. Only `[` counts. A text with 2,000 `[` and 2,000 `]` has 4,000 square-bracket characters and passes this limit. The comment says "Each `[` opens a possible link label", and the constant is `MAX_OPEN_BRACKETS`. The 4,000 and the 20 are right | "more than 3,000 opening square brackets (`[`)" |
| 21 | "A table with more than 5,000 cells is refused" | Rule 22 | IMPRECISE | `limitTables` keeps one running total over every table in the post: three tables of 2,000 cells are refused. Columns are the larger of the alignment row and the first row; rows include the header | "The tables of one post, added together, ..." |
| 22 | More than 40,000 elements and text nodes is refused | Rule 23 | TRUE | `finalize`, `++nodes > MAX_NODES` | |
| 23 | Web Worker, 3,000 ms wall clock, terminated, fresh worker next | Rule 24 | TRUE | `BUDGET_MS`, `startTimer`, `kill`; the clock starts when the job is posted to a ready worker | |
| 24 | No ready message within 10,000 ms is unavailable | Rule 25 | TRUE | `STARTUP_MS` | |
| 25 | Three reasons a post is shown as written | Rule 26 | IMPRECISE | `NOTES` has a sixth entry: `budget`, "this page already shows a lot of formatted text". DESIGN.md states it. The line shown is "Shown as plain text: <reason>." | add the reason and Gaps 1 |
| 26 | Kept for 20 posts; "too long" and "too complex" kept; timeout, error, unavailable not | Rule 27 | IMPRECISE (minor) | a "too long" answer and an up-front "too complex" answer return before the cache and are never stored; only a worker's `complex` (table or node limit) is. The oldest entry is evicted first; the key is the text | reword |
| 27 | Collapsed over 50,000 "characters": its first 5,000 "characters" | Rule 28, Concepts, checklist | IMPRECISE (unit) | the threshold is `text.length` (UTF-16 units), as in Rule 20. The start is `text.slice(0, 5000)`, 5,000 UTF-16 units, one fewer if that would split a pair. A post of emoji shows its first 2,500 characters, and the note beside it says so because it counts real characters | "over 50,000 UTF-16 code units: its first 5,000 code units" |
| 28 | Plain text over 5,000 "characters" is laid out lazily | Rule 29 | IMPRECISE (unit) | `text.length > LAZY_LAYOUT_CHARS` | "UTF-16 code units" |
| 29 | Stored as sent after UTF-8 and NUL checks; subject trimmed, description not | Rule 32 | TRUE | `Service.create` | |
| 30 | Mail carries no ticket text | Rule 33 | TRUE | `eventToEmail` | |
| 31 | Chat escaping; excerpt of public replies, cut to 1,000 characters | Rule 34 | TRUE | `truncateRunes(b, 1000)`: 1,000 code points | |
| 32 | "Plain posts are never formatted" | Edge case 1 | **WRONG** | `TicketText.tsx`: the button under a plain post reads "Show formatted" and `wantsRendered = (format === 'markdown') !== flipped`. `TicketText.test.tsx` has "\"Show formatted\" is off by default, then shows the rendered form, and back". DESIGN.md: "Every plain post has **Show formatted**, which shows the same text through the same strict renderer". The cited test shows only the default view | see Required fixes 1 |
| 33 | Fullwidth dot | Edge case 7 | TRUE | test title present | |
| 34 | 50,000 characters of hard breaks is the slowest admitted text | Edge case 8 | TRUE | the comment on `BUDGET_MS` | |
| 35 | Exactly at 50,000 is still formatted | Edge case 9 | TRUE | `>` and not `>=`; the unit is UTF-16 | |
| 36 | Exactly 50,000 bytes accepted; 16,667 three-byte characters refused | Edge case 10 | TRUE | `reply_length_test.go` | |
| 37 | Over 50,000, asked for in full, is plain with the reason | Edge case 12 | TRUE | `FullText` asks `formatMarkdown`, which answers `long` | |
| 38 | Older posts can be up to a megabyte and are collapsed | Edge case 13 | TRUE | DESIGN.md | |
| 39 | Migration `000055`, line 14, no default afterwards | Data | TRUE | lines 14 to 20 | |
| 40 | Three independent controls | Security notes | TRUE | component map, `rehypeSanitize` last in the processor, CSP | |
| 41 | "Parse time is bounded by counting risky input, a 3,000 ms budget, and the table and node limits" | Security notes | TRUE, incomplete | the page budget and the near-screen rule are also bounds | |
| 42 | The state diagram | Flows | IMPRECISE | see Diagram check | |
| 43 | Rules 21, 23 and 25 have no test of their numbers | Open questions | TRUE | no test file names the constants; `e2e/markdown-dos.spec.ts` tests behaviour | |
| 44 | Four operationIds and paths | REST table | TRUE | found in `docs/api/openapi.yaml` | |
| 45 | No settings key or environment variable | Configuration | TRUE | the limits are constants | |
| 46 | DESIGN.md says characters where the code uses UTF-16 units | question callout | TRUE | real, and wider than stated: it also holds for the collapse and the lazy layout | |

Rules 6, 30 and 31 were not sampled.

## Units, limit by limit

| Limit | Code | Unit | Note says |
|---|---|---|---|
| Description 50,000 | `len(in.Description)` | bytes | bytes: right |
| Reply 50,000 | `len(body)` | bytes | bytes: right |
| Never format over 50,000 | `text.length` | UTF-16 units | UTF-16 units: right (Rule 20) |
| Collapse over 50,000 | `text.length` | UTF-16 units | "characters": imprecise |
| Start of a collapsed post 5,000 | `text.slice` | UTF-16 units | "characters": imprecise |
| Count in the collapse note | `countChars` | code points | "real character count": right |
| Size on the button | `TextEncoder` | UTF-8 bytes, 1,000 to the KB | not stated |
| Lazy layout over 5,000 | `text.length` | UTF-16 units | "characters": imprecise |
| Chat excerpt 1,000 | `truncateRunes` | code points | "characters": acceptable |

## Gaps (what a rebuilder would have to guess)

All of these are in the DESIGN.md section the note covers, or in the files it lists.

1. **The page budget.** One page formats at most 300,000 nodes in total (`pageBudget.ts`). A post
   reserves its node count when it is formatted and gives it back when it leaves the page. A post
   that does not fit stays as written with "this page already shows a lot of formatted text".
2. **A link to the help desk's own attachment routes is not a link.** It reads "(attachment: open
   it from the attachments list)" (`isOwnAttachmentRoute`): same host without scheme, port, case
   or trailing dot; path with repeated slashes collapsed, decoded once, lower-cased; first segment
   `api` and any later segment `attachment` or `attachments`. This guards the download-only rule
   of [[adr-0004-attachments-download-only]].
3. **The reader's toggles.** Every Markdown post has **Plain text**; every plain post has
   **Show formatted**. Both use `aria-pressed`, store nothing and send nothing. No toggle is shown
   for an empty post or while a post is collapsed.
4. **How "near the screen" is measured.** 1,500 px above and below, on an `IntersectionObserver`
   rooted at the nearest scrolling ancestor. Once near, it stays near.
5. **What counts as a delimiter run and a block marker.** Delimiters: `*`, `_`, `~`, `[`, `]`,
   `!`, the backtick and `<`. A run starts at a delimiter that differs from the character before
   it. Block markers per line: `>`; `-`, `*` or `+` followed by a space or tab; one to nine digits,
   `.` or `)`, then a space or tab.
6. **The pipeline order.** `remark-parse`, `remark-gfm`, raw HTML to text, the table limit,
   `remark-rehype`, images to links, invisible characters, highlighting, `rehype-sanitize`, then
   the final pass that unwraps unknown elements, drops an unsafe `href`, and counts nodes. The
   page checks the tree again (`assertAllowed`) inside an error boundary per post.
7. **The worker protocol.** One shared worker, one job at a time; the budget starts when a job is
   posted, not when the worker is created; a worker that never starts fails every waiting job.
8. **The collapse button text**, "Show full text (size)" and "Show only the start", and the note
   "Showing the first N of M characters. This is only part of the post: copying here copies only
   that part."
9. **The editor** (Milkdown, built from the same allow list, plain textarea fallback) is in the
   DESIGN.md section and is not mentioned or pointed to.
10. Rule 15 and Rule 19 leave out conditions: a link's text counts as "exactly the URL" only when
    it is printable ASCII and the URL has no `user:password@` part.

## Diagram check

The state diagram is incomplete against `TicketText.tsx` and `markdownRunner.ts`:

- No edge from a plain post to Formatting. "Show formatted" is one.
- No edge from Formatting to TooComplex. The table and node limits are raised inside the worker,
  after the up-front check passed.
- No state for the page budget refusal.
- "Formatting --> AsWritten: timeout, error or worker unavailable" drops the reason. A timeout or
  an error shows "too complex to format" and an unavailable worker "formatting unavailable".
- The 50,000 thresholds are UTF-16 code units.

## Required fixes

1. Edge case 1, old: "A plain post containing `*stars*` is shown as written. Plain posts are never
   formatted."
   New: "A plain post containing `*stars*` is shown as written by default. Its **Show formatted**
   button shows the same text through the same renderer; nothing is stored." Cite
   `TicketText.test.tsx`, "\"Show formatted\" is off by default, then shows the rendered form, and
   back". Fix the Concepts entry "Plain text view" and Rule 19's "only in Markdown text" to match.
2. Rule 21, old: "more than 3,000 square-bracket characters". New: "more than 3,000 opening
   square brackets (`[`)". Same in the checklist ("3,000 bracket").
3. Rule 26: add the `budget` reason. Add a rule for the page budget (Gaps 1) and one for the
   attachment-route link (Gaps 2).
4. Rule 22: the total is over all tables in the post.
5. Rules 28 and 29, Concepts, the diagram and the checklist: UTF-16 code units, as Rule 20 says.
6. Rule 27: say which refusals are stored.
7. Redraw the diagram with the missing edges.
8. Add Gaps 3 to 8.

## What I could not check

- No frontend test was run; the cited titles were found in the files.
- Rules 6, 30 and 31 were not sampled.
- Timing claims (0.6 s for hard breaks) come from code comments and DESIGN.md and were not
  measured.

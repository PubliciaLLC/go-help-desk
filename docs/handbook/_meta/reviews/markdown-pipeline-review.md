---
title: "Review: markdown-pipeline"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: markdown-pipeline

Accuracy review of [[markdown-pipeline]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**PASS WITH FIXES.** 39 claims checked: 0 wrong, 2 imprecise, 0 unverifiable.

This note defends against script in ticket text, so every numbered rule that states a number, a list or an order was checked, not a sample. Every limit is right: 50,000, 5,000, 4,000, 3,000, 20, 3,000 ms, 10,000 ms, 5,000 cells, 40,000 nodes, 20 cached, 300,000, 1,500 px. The allow-list was recounted at 26 elements. Two rules are looser than the code, and three facts a rebuilder needs are missing.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Stored format by default; a toggle that stores nothing (rule 1) | TRUE | `TicketText.tsx#FullText`: `wantsRendered = (format === 'markdown') !== flipped`; the button labels are "Plain text" and "Show formatted"; it is not drawn for blank text. | none |
| 2 | Formatted only up to 50,000 UTF-16 code units; exactly 50,000 still formatted (rules 2, 3) | TRUE | `MAX_FORMATTED_CHARS = 50_000`; `text.length > MAX_FORMATTED_CHARS` in `formatMarkdown`; `text.length <= MAX_FORMATTED_CHARS` in `TicketText`. | none |
| 3 | Over the limit: collapsed, first 5,000 code units, never half a surrogate pair (rule 4) | TRUE | `PREVIEW_CHARS = 5_000`; `startOf`. Applies to plain and Markdown posts alike. | none |
| 4 | The note counts characters as a reader does (rule 5) | TRUE | `countChars`. | none |
| 5 | Expanded: one block as stored; a Markdown post shows "too long to format" (rule 6) | TRUE | Expanded renders `FullText`; `formatMarkdown` returns `long`; `NOTES.long`. | none |
| 6 | Too complex: over 4,000 delimiter runs, over 3,000 `[`, or block markers nested deeper than 20 (rule 7) | TRUE | `markdownLimits.ts`: `MAX_DELIMITER_RUNS = 4000`, `MAX_OPEN_BRACKETS = 3000`, `MAX_CONTAINER_DEPTH = 20`, the eight `DELIMITERS`, `c !== prev`. Ordered markers are 1 to 9 digits then `.` or `)`. | none |
| 7 | 20,000 `a*` pairs are refused as too complex (rule 8) | TRUE | `TicketText.xss.test.tsx` line 185: `'a*'.repeat(20000)`. | none |
| 8 | The complexity check runs before the cache is read (rule 9) | TRUE | `formatMarkdown`: length, complexity, then `results.get(text)`. | none |
| 9 | One worker for the page, one job at a time (rule 10) | TRUE | `markdownBackend.ts#WorkerClient`: `queue`, `current`, module-level `client`. | none |
| 10 | 3,000 ms per job from when the job is sent to a ready worker; on overrun the worker is terminated, the job gets `timeout`, the next job starts a new worker (rule 11) | TRUE | `BUDGET_MS = 3000`; `pump` starts the timer when it posts the job; `startTimer` calls `kill()` then `finish`. | none |
| 11 | 10,000 ms to start; a worker that never starts fails every waiting job with `unavailable`; a failure after start is `error` (rule 12) | TRUE | `STARTUP_MS = 10_000`; `failAll('unavailable')`; `onerror` with `started`. | none |
| 12 | No Web Workers: every post as written, "formatting unavailable" (rule 13) | TRUE | `pump` catches a throwing `spawn()` and resolves the queue with `unavailable`. | none |
| 13 | The worker answers `complex` when the parser threw `FormatRefused` (a table or a tree too large, or the input's own complexity) (rule 14) | IMPRECISE | `FormatRefused` is thrown in two places only: `limitTables` ("table too large") and `finalize` ("result too large"). The input's own complexity is judged on the page by `isTooComplexToFormat` before any job is sent, and never reaches the worker. | See fix 1. |
| 14 | Pipeline order: parse with GFM, raw HTML to text, table limit, to hast, images to links, invisible characters, highlight, sanitise, `finalize` (rule 15) | TRUE | `markdownCore.ts` `processor` chain, then `finalize` in `markdownToHast`. | none |
| 15 | Raw HTML becomes text (rule 16) | TRUE | `htmlToText`: a paragraph in flow parents (`root`, `blockquote`, `listItem`), a text node elsewhere. | none |
| 16 | A table over 5,000 cells is refused before the tree is built (rule 17) | IMPRECISE | `limitTables` keeps one counter for the whole post (`let cells = 0` outside the `visit`, `cells += columns * rows`). The limit is on the total of all tables in a post: two tables of 3,000 cells are refused. Columns are the larger of the alignment row's length and the first row's cell count; rows include the header row. | See fix 2. |
| 17 | At most 40,000 elements and text nodes; a larger tree is `result too large`, reported as `complex` (rule 18) | TRUE | `MAX_NODES = 40_000`; `finalize`. | none |
| 18 | An image becomes a link labelled `[image: alt]`, or that text alone with no source or inside a link (rule 19) | TRUE | `imagesToLinks`. | none |
| 19 | Invisible characters are removed from link text (rule 20) | TRUE | `stripInvisibleInLinks`; `INVISIBLE`. | none |
| 20 | 13 highlighted languages, as listed (rule 21) | TRUE | `CODE_LANGUAGES` has 13 entries, the same 13 as `createLowlight({...})`. | none |
| 21 | The allow-list has 26 elements (rule 22) | TRUE | Recounted from `MARKDOWN_ALLOW_LIST.elements`: `p`, `h1` to `h6`, `blockquote`, `ul`, `ol`, `li`, `pre`, `hr`, `table`, `thead`, `tbody`, `tr`, `th`, `td`, `em`, `strong`, `del`, `code`, `br`, `a`, `span`: 26. | none |
| 22 | Attributes: `href` on `a`, `start` on `ol`, `className` on `code` and `span` (rule 24) | TRUE | The `attributes` of each entry; `LANGUAGE_CLASS` and `HLJS_CLASS`. | none |
| 23 | Protocols `http`, `https`, `mailto` (rule 25) | TRUE | `ALLOWED_PROTOCOLS`; `safeUrl`. | none |
| 24 | The `mailto` rule (rule 26) | TRUE | `mailtoAddresses`: no `?` anywhere in the address, the refused character class, each address needs a local part with no second `@`, and a host with no path, query, hash, user, password or port. | none |
| 25 | Links: `target="_blank"`, `rel="noopener noreferrer nofollow ugc"` (rule 27) | TRUE | `markdownComponents.tsx#renderLink`. | none |
| 26 | The host is shown unless the text is exactly the destination (rule 28) | TRUE | `textIsExactDestination`, `describeTarget`; the span has `dir="ltr"` and `unicode-bidi: isolate`. | none |
| 27 | A link to this help desk's attachment route is not a link; the words shown (rule 29) | TRUE | `isOwnAttachmentRoute`; the text is "(attachment: open it from the attachments list)". | none |
| 28 | `renderHast` checks the tree first and throws on a tag outside the list, another attribute, or another node type (rule 31) | TRUE | `assertAllowed`. | none |
| 29 | Every element comes from the component map; no component spreads props (rule 32) | TRUE | `markdownComponents`; `passNode: false`. | none |
| 30 | Kept: a tree, `long`, `complex`. Not kept: `timeout`, `error`, `unavailable`. At most 20, oldest dropped (rule 33) | TRUE | `MAX_CACHED = 20`; `results.delete(results.keys().next().value)`. | none |
| 31 | Page budget of 300,000 nodes; reserve on format, release on leave (rule 34) | TRUE | `pageBudget.ts`; the effect in `FullText`. | none |
| 32 | Formatted only within 1,500 px of the screen, from the nearest scrolling ancestor (rule 35) | TRUE | `NEAR = '1500px 0px'`; `scrollParent`. | none |
| 33 | A plain post over 5,000 code units is marked for lazy layout (rule 36) | TRUE | `LAZY_LAYOUT_CHARS = 5_000`; class `lazy-layout`. | none |
| 34 | A failed draw falls back to the stored source (rule 38) | TRUE | `FallbackToSource`, an error boundary keyed by the text. | none |
| 35 | The editor is loaded with `import()`; a textarea holds the same text meanwhile (rule 39) | TRUE | `MarkdownEditor.tsx` line 34. | none |
| 36 | The link button uses the renderer's check (rule 40) | TRUE | `editorCore.ts#addLink` and `MilkdownView.tsx` both call `safeUrl`. | none |
| 37 | The two CSP tests exist under those titles (rule 41) | TRUE | `e2e-csp/worker-under-csp.spec.ts` lines 8 and 24. | none |
| 38 | The refusal-note table test covers `unavailable`, `long`, `complex`, `timeout`, and not `error` or `budget` (edge case 13) | TRUE | `TicketText.page.test.tsx` lines 97 to 102. `budget` has its own test in the same file. | none |
| 39 | The editor is used by the reply composer, the new-ticket page and the two guest pages (Interfaces) | TRUE | The four importers of `MarkdownEditor`. | none |

## Gaps a rebuilder would have to guess

- **All six heading levels render as one small `h4`** (`markdownComponents.tsx` `heading`). Rule 22 lists six heading levels as allowed and nothing says they are flattened. DESIGN.md gives the reason: a requester cannot post a page-sized banner. A rebuilder would render real headings. This is the most serious gap in the note.
- How an own attachment route is recognised: the first path segment is `api` and any later segment is `attachment` or `attachments`, after one decode, lower-casing, collapsing repeated slashes and backslashes, and dropping `;` parameters; the host is compared without port, case or trailing dot. Rule 29 names the inputs and not the test.
- The in-thread backend. The unit tests replace `@/lib/markdownBackend` with `markdownBackend.inthread.ts` (jsdom has no Worker). The map of content promises it; the note never mentions it, so the unit tests named here cannot pass as written.
- The worker protocol: the worker posts `{ type: 'ready' }` once, takes `{ id, text }`, answers `{ id, ok: true, tree }` or `{ id, ok: false, reason }`; the page ignores a message from a worker it has replaced or for another job id. The checklist claims the protocol is covered.
- The sanitise schema's other settings: `strip: ['script', 'style']`, `clobber: []`, `clobberPrefix: ''`, `required: {}`.
- `finalize` also drops an `href` that fails `safeUrl`, removes positions, and drops comments and doctypes.
- The exact set of invisible characters (`INVISIBLE`), and that it is also removed from the host label and from a `mailto` local part.
- The Vite alias for `decode-named-character-reference`, without which the worker dies on load (see [[frontend-architecture-review]]).
- How the placeholder height of a lazy post is computed (`plainRows`, the measured Latin width, the 1.1 wrap factor). DESIGN.md has it; the note says only that an estimate stands in.
- The collapsed note's words and the button labels ("Show full text (size)", "Show only the start"), and that the size is in KB or MB of UTF-8 bytes.

## Diagram check

The flowchart matches `TicketText` and `formatMarkdown`. Two small points: the box for the near-screen wait (rule 35) is missing between the format test and the worker, and `unavailable` is not on the `timeout or error` edge.

## DESIGN.md and the code

- Confirmed, not flagged by the note. DESIGN.md, "Ticket text formatting": "a table is limited to 5,000 cells". Code: `limitTables` limits the sum over every table in the post.
- Confirmed, inside DESIGN.md. The bullet Formatting is bounded says "a reply has no length cap"; the next bullet says replies are limited to 50,000 bytes. The stale sentence is also in the comment at the top of `markdownRunner.ts`. The note's second open question touches it.
- Not a disagreement, an omission: DESIGN.md does not state the complexity pre-check (4,000 runs, 3,000 brackets, depth 20), the 40,000-node limit, the 20-entry cache or the 10-second start limit. The code has all four and the note states them.

## Required fixes

1. Rule 14, old: `(a table or a tree too large, or the input's own complexity)` New: `(the tables too large, or the tree too large)`. Add: `The input's own complexity (rule 7) is judged on the page before a job is sent, and gives `complex` without a worker.`
2. Rule 17, old: `A table over 5,000 cells (`MAX_TABLE_CELLS`) is refused before the tree is built.` New: `The cells of all the tables in one post are added up, and a post whose tables hold more than 5,000 cells (`MAX_TABLE_CELLS`) is refused before the tree is built. The column count is the larger of the alignment row's length and the first row's cell count; the header row counts as a row.`
3. Add a rule: `All six heading levels are drawn as the same small `h4` (`text-sm font-semibold`), so a post cannot show a page-sized heading.` Cite `frontend/src/lib/markdownComponents.tsx#markdownComponents` and DESIGN.md, section "Ticket text formatting".
4. Add rules for the in-thread test backend and for the attachment-route test (see Gaps).

## Not checked

- No Playwright suite was run; e2e test titles were matched against the spec files by reading them.
- The e2e timing and heap claims (edge cases 5 to 7) were matched to test titles only.
- The editor's schema (`editorCore.ts`) was not compared with `EDITOR_NODES` and `EDITOR_MARKS`.
- `styles/markdown.css` and `plainRows.ts` are in `code_sources` and were not read.

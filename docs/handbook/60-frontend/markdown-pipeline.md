---
title: Markdown pipeline for ticket text
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - frontend/src/lib/markdown*.ts
  - frontend/src/lib/markdown*.tsx
  - frontend/src/lib/markdown.worker.ts
  - frontend/src/lib/pageBudget.ts
  - frontend/src/lib/plainRows.ts
  - frontend/src/components/TicketText.tsx
  - frontend/src/components/editor/**
  - frontend/src/styles/markdown.css
  - frontend/e2e/markdown*.spec.ts
  - frontend/e2e-csp/worker-under-csp.spec.ts
design_sections:
  - Ticket text formatting
  - Editor and rendered Markdown
migrations: []
openapi_tags: []
aliases: [markdown, ticket text, worker, allow-list]
---
# Markdown pipeline for ticket text

Ticket descriptions, replies and internal notes are stored as text with a format, either `plain` or `markdown`. A `markdown` post is shown through a strict renderer: it is parsed in a Web Worker under a time budget, sanitised, checked again on the page, and drawn as React elements from one component map. Anything too long, too complex, too slow or too large for the page is shown as written, with a note. This note covers the whole path, from the stored text to the element on screen, and the editor that writes Markdown. The limits and the allow-list are the parts a rebuilder must copy exactly.

**Spec:** `DESIGN.md`, sections "Ticket text formatting" and "Editor and rendered Markdown". This note maps the spec to the code and states the numbers. DESIGN.md wins on conflict.

## Scope

In: the stored-format rule, the length and complexity limits, the worker and its time budget, the parser pipeline, the allow-list, the link and image rules, the page-side renderer, the collapsed view of very long text, the lazy layout, the page-wide budget, the result cache, and the editor's fallback.
Out: the server's validation of the format field and the length cap on new posts ([[text-formatting]]); the attachment links that the renderer labels ([[attachment-download-only]]); the headers and the CSP the worker runs under ([[headers-and-csp]], [[xss-and-content]]).

## Concepts

- **Plain form**: the stored characters, shown as written in a `whitespace-pre-wrap` paragraph, with no links. See [[glossary]].
- **Formatted form**: the stored Markdown, shown through the renderer.
- **Refusal**: the reason a post is shown as written. The reasons are `long`, `complex`, `timeout`, `error`, `unavailable` and `budget` (`FormatRefusal`).
- **Allow-list**: the one list of elements, attributes and protocols the renderer may produce (`MARKDOWN_ALLOW_LIST`).

## Data

Not applicable: no tables. The stored text and its `format` are in [[data-tickets]] and [[text-formatting]].

## Rules

1. A post is shown in its stored format by default: `markdown` posts formatted, `plain` posts as written. The reader can flip either one with a button that stores nothing. (src: frontend/src/components/TicketText.tsx#FullText) (test: frontend/src/components/TicketText.test.tsx#"renders formatted by default, with a Plain text toggle that shows the stored source")
2. A post is formatted only when its length is at most 50,000 UTF-16 code units (`text.length`, not bytes and not characters). Longer text is never formatted. (src: frontend/src/lib/markdownLimits.ts#MAX_FORMATTED_CHARS) (src: frontend/src/lib/markdownRunner.ts#formatMarkdown) (test: frontend/src/components/TicketText.hardening.test.tsx#"over 50,000 characters starts collapsed; asked for in full it is plain text with the reason, and toggles")
3. A post of exactly 50,000 code units is still formatted. (test: frontend/src/components/TicketText.hardening.test.tsx#"exactly at the limit is still formatted")
4. Text longer than 50,000 code units is shown collapsed: its first 5,000 code units (`PREVIEW_CHARS`), a note that it is only part of the post, and a button for all of it. The start never ends in half of a surrogate pair. (src: frontend/src/components/TicketText.tsx#TicketText) (src: frontend/src/components/TicketText.tsx#startOf) (test: frontend/src/components/TicketText.collapse.test.tsx#"does not cut a character in two at the end of the start")
5. The note under a collapsed post counts characters as a reader does, so an emoji is one, not two. (src: frontend/src/components/TicketText.tsx#countChars) (test: frontend/src/components/TicketText.collapse.test.tsx#"counts real characters in the note, not UTF-16 units")
6. Expanding a collapsed post shows the whole text in one block, exactly as stored. A Markdown post that is expanded is shown as written with the reason "too long to format". (src: frontend/src/components/TicketText.tsx#TicketText) (test: frontend/src/components/TicketText.collapse.test.tsx#"expands to the whole text in one block, exactly as stored") (test: frontend/src/components/TicketText.collapse.test.tsx#"a Markdown post, expanded, is the whole text as written, with the usual reason")
7. A post is refused as too complex when it has more than 4,000 runs of delimiter characters (`* _ ~ [ ] ! \` <`; adjacent equal characters form one run), more than 3,000 `[` characters, or a line whose leading block markers (`>`, `-`, `*`, `+`, `1.`) nest deeper than 20. (src: frontend/src/lib/markdownLimits.ts#isTooComplexToFormat) (src: frontend/src/lib/markdownLimits.ts#MAX_DELIMITER_RUNS) (src: frontend/src/lib/markdownLimits.ts#MAX_OPEN_BRACKETS) (src: frontend/src/lib/markdownLimits.ts#MAX_CONTAINER_DEPTH)
8. A string of 20,000 `a*` pairs (40,000 code units) is refused as too complex and shown as written with the note "too complex to format". (test: frontend/src/components/TicketText.xss.test.tsx#"is shown as plain text with a note, not parsed")
9. The check in rule 7 runs before the cache is read, in `formatMarkdown`. (src: frontend/src/lib/markdownRunner.ts#formatMarkdown)
10. Parsing runs in a Web Worker (`markdown.worker.ts`). One worker serves the whole page, and one job runs at a time. (src: frontend/src/lib/markdownBackend.ts#WorkerClient) (src: frontend/src/lib/markdown.worker.ts#scope)
11. A job has 3,000 ms of wall-clock time once the worker says it is ready (`BUDGET_MS`). When the budget runs out the worker is terminated, the job is refused with `timeout`, and the next job starts a new worker. (src: frontend/src/lib/markdownBackend.ts#BUDGET_MS) (src: frontend/src/lib/markdownBackend.ts#WorkerClient) (test: frontend/e2e/markdown-dos.spec.ts#"a post that overruns the time budget is shown as written, its worker is terminated, and the next post formats")
12. A new worker has 10,000 ms to say it is ready (`STARTUP_MS`). A worker that does not start fails every job waiting for it with `unavailable`. A job that fails after the worker started is refused with `error`. (src: frontend/src/lib/markdownBackend.ts#STARTUP_MS) (src: frontend/src/lib/markdownBackend.ts#WorkerClient)
13. Where Web Workers are not available, every post is shown as written, with the note "formatting unavailable". (src: frontend/src/lib/markdownBackend.ts#WorkerClient) (src: frontend/src/components/TicketText.tsx#NOTES)
14. The worker's answer is `complex` when the parser threw `FormatRefused` (the tables too large, or the tree too large), and `error` for any other exception. The page shows `complex` and `timeout` as "too complex to format", and `error` with the same words in the NOTES map. (src: frontend/src/lib/markdown.worker.ts#scope) (src: frontend/src/lib/markdownBackend.ts#WorkerClient) (src: frontend/src/components/TicketText.tsx#NOTES) (test: frontend/src/components/TicketText.page.test.tsx#"%s")
15. The parser pipeline runs in this order: GitHub-flavoured Markdown parse; raw HTML becomes text; the table limit; conversion to HTML syntax tree; images become links; invisible characters are removed from link text; code fences are highlighted; sanitise; then `finalize`. (src: frontend/src/lib/markdownCore.ts#markdownToHast)
16. Raw HTML is never turned into elements. A block of HTML becomes a paragraph of its characters, and inline HTML becomes its characters. So `<server01>` and `<b>x</b>` read as written. (src: frontend/src/lib/markdownCore.ts#htmlToText) (test: frontend/src/lib/markdownAllowList.test.ts#"<server01> and <b>x</b> survive as text: the raw-to-text step runs before sanitize")
17. A table's cell count is its column count times its row count. The cells of all the tables in one post are added up, and a post whose tables hold more than 5,000 cells (`MAX_TABLE_CELLS`) is refused before the tree is built. The column count is the larger of the alignment row's length and the first row's cell count; the header row counts as a row. (src: frontend/src/lib/markdownCore.ts#limitTables) (src: frontend/src/lib/markdownCore.ts#limitTables) (src: frontend/src/lib/markdownCore.ts#MAX_TABLE_CELLS) (test: frontend/src/components/TicketText.hardening.test.tsx#"a table with too many cells is shown as plain text")
18. The result may hold at most 40,000 elements and text nodes (`MAX_NODES`). `finalize` refuses a larger tree with `result too large`, which the worker reports as `complex`. (src: frontend/src/lib/markdownCore.ts#finalize) (src: frontend/src/lib/markdownCore.ts#MAX_NODES) Tested by `frontend/src/lib/markdownNodeLimit.test.ts`.
19. An image is never loaded. It becomes a link to its source, labelled `[image: <alt>]`. An image with no source, or inside a link, becomes that text alone. (src: frontend/src/lib/markdownCore.ts#imagesToLinks) (test: frontend/src/components/TicketText.xss.test.tsx#"an image with a hostile src is not a link at all")
20. Bidi controls, zero-width characters and variation selectors are removed from link text. (src: frontend/src/lib/markdownCore.ts#stripInvisibleInLinks) (src: frontend/src/lib/markdownAllowList.ts#INVISIBLE) (test: frontend/src/components/TicketText.spoofing.test.tsx#"are removed from what is shown")
21. A code fence is highlighted only when its language is one of 13 registered languages: `bash`, `powershell`, `json`, `yaml`, `xml`, `sql`, `javascript`, `typescript`, `python`, `go`, `ini`, `diff` and `plaintext`. A fence with no language, or another one, is left plain. (src: frontend/src/lib/markdownCore.ts#highlightFences) (src: frontend/src/lib/markdownAllowList.ts#CODE_LANGUAGES) (test: frontend/src/lib/markdownAllowList.test.ts#"an unknown language is left unhighlighted; no language is not guessed")
22. The allow-list has 26 elements (`p`, six heading levels, `blockquote`, `ul`, `ol`, `li`, `pre`, `hr`, `table`, `thead`, `tbody`, `tr`, `th`, `td`, `em`, `strong`, `del`, `code`, `br`, `a` and `span`). Counted with awk over `MARKDOWN_ALLOW_LIST.elements`. Every element outside the list is unwrapped, keeping its children. (src: frontend/src/lib/markdownAllowList.ts#MARKDOWN_ALLOW_LIST) (src: frontend/src/lib/markdownCore.ts#finalize) (test: frontend/src/lib/markdownAllowList.test.ts#"a fixture using every construct renders exactly the allowed set of tags")
23. The sanitise schema, the page's renderer and the constant name the same elements, and the schema allows exactly the attributes in the constant. (src: frontend/src/lib/markdownAllowList.ts#markdownSanitizeSchema) (test: frontend/src/lib/markdownAllowList.test.ts#"the sanitize schema, the renderer and the constant name the same elements") (test: frontend/src/lib/markdownAllowList.test.ts#"the sanitize schema allows exactly the attributes in the constant")
24. The allowed attributes are `href` on `a`, `start` on `ol`, and `className` on `code` (language class only) and `span` (highlight class only). (src: frontend/src/lib/markdownAllowList.ts#MARKDOWN_ALLOW_LIST) (src: frontend/src/lib/markdownAllowList.ts#HLJS_CLASS)
25. The allowed link protocols are `http`, `https` and `mailto`. (src: frontend/src/lib/markdownAllowList.ts#ALLOWED_PROTOCOLS) (src: frontend/src/lib/markdownAllowList.ts#safeUrl) (test: frontend/src/lib/markdownAllowList.test.ts#"allows only http, https and mailto, and the 13 languages")
26. A `mailto` link is kept only when it has no query, names only addresses with a local part and a host, and its path holds none of `;`, quotes, backslashes, `%`, whitespace or control characters. Each domain is written in the form the browser uses. (src: frontend/src/lib/markdownAllowList.ts#mailtoAddresses) (test: frontend/src/components/TicketText.hardening.test.tsx#"show the domain in its xn-- form, like http hosts") (test: frontend/src/components/TicketText.hardening.test.tsx#"with a domain that is not a host are not linked")
27. The link element has `target="_blank"` and `rel="noopener noreferrer nofollow ugc"`. (src: frontend/src/lib/markdownComponents.tsx#renderLink) (test: frontend/src/components/TicketText.xss.test.tsx#"links open in a new tab with a restrictive rel")
28. When the link text is not the destination, the host is shown beside it, in a left-to-right isolated span. The text counts as the destination only when it is plain ASCII and is the address itself (for `mailto:`, the addresses after the scheme), or the bare `www.` form for `http://www.`, and the address has no user part. (src: frontend/src/lib/markdownComponents.tsx#textIsExactDestination) (src: frontend/src/lib/markdownComponents.tsx#describeTarget) (test: frontend/src/components/TicketText.test.tsx#"shows the real host next to a link whose text hides it") (test: frontend/src/components/TicketText.test.tsx#"shows no host for a bare URL, whose text is the address")
29. A link to this help desk's own attachment route is not a link. Its label is shown with the words "attachment: open it from the attachments list". The route is recognised by host, decoded path, case and path parameters. (src: frontend/src/lib/markdownComponents.tsx#isOwnAttachmentRoute) (src: frontend/src/lib/markdownComponents.tsx#renderLink) (test: frontend/src/components/TicketText.hardening.test.tsx#"a bare attachment URL is not linked either")
30. A link to another site with the same path is an ordinary link. (test: frontend/src/components/TicketText.hardening.test.tsx#"another site with the same path is an ordinary link")
31. On the page, `renderHast` checks the tree against the allow-list before it builds any element. It throws on a tag outside the list, an attribute other than `href`, `start` or `className`, or a node that is not an element or text. (src: frontend/src/lib/markdownComponents.tsx#renderHast) (src: frontend/src/lib/markdownComponents.tsx#assertAllowed) (test: frontend/src/lib/markdownComponents.boundary.test.tsx#"%s")
32. The page creates every element from a component map. No component spreads its props. Only `href` is user data on an element, and it is checked by `safeUrl`. (src: frontend/src/lib/markdownComponents.tsx#markdownComponents) (src: frontend/src/lib/markdownComponents.tsx#renderLink)
33. A worker answer is kept when it is a tree, or a refusal that will not change (`long`, `complex`). A `timeout`, `error` or `unavailable` answer is not kept, so the next view tries again. The cache holds at most 20 results (`MAX_CACHED`), dropping the oldest. (src: frontend/src/lib/markdownRunner.ts#formatMarkdown) (src: frontend/src/lib/markdownRunner.ts#MAX_CACHED) (test: frontend/src/lib/markdownRunner.test.ts#"remembers a result, so the same text is not formatted twice") (test: frontend/src/lib/markdownRunner.test.ts#"does not remember %s: it is tried again on the next view")
34. Each kept tree has a node count. A formatted post reserves its count from one page-wide budget of 300,000 (`pageBudget`). A post that does not fit stays as written with the note "this page already shows a lot of formatted text". Its share is given back when the post leaves the page. (src: frontend/src/lib/pageBudget.ts#pageBudget) (src: frontend/src/components/TicketText.tsx#FullText) (test: frontend/src/lib/pageBudget.test.ts#"admits work up to its limit and refuses the rest") (test: frontend/src/lib/pageBudget.test.ts#"takes work back when it is released, so a page that is left frees its share")
35. A post is formatted only when it is within 1,500 px of the screen (`NEAR`), measured from the nearest scrolling ancestor. Until then it is shown as written. (src: frontend/src/components/TicketText.tsx#useNearScreen) (src: frontend/src/components/TicketText.tsx#scrollParent) (src: frontend/src/components/TicketText.tsx#NEAR) No test pins the margin; jsdom has no IntersectionObserver, so every post counts as near in the unit tests.
36. A plain post of more than 5,000 code units (`LAZY_LAYOUT_CHARS`) is marked for lazy layout: the browser skips its layout until it scrolls near, and a row estimate from `plainRows` stands in for its height. (src: frontend/src/components/TicketText.tsx#PlainText) (src: frontend/src/components/TicketText.tsx#LAZY_LAYOUT_CHARS) (test: frontend/src/components/TicketText.lazyLayout.test.tsx#"a long plain post is marked for lazy layout") (test: frontend/src/components/TicketText.lazyLayout.test.tsx#"a short plain post is laid out as usual")
37. A plain post is shown with its line breaks and its characters exactly as stored: its text is not changed. (test: frontend/src/components/TicketText.lazyLayout.test.tsx#"does not change the text") (test: frontend/src/components/TicketText.test.tsx#"renders exactly the stored text in a pre-wrap paragraph, with no links")
38. If the page fails to draw a formatted tree, the post is shown as its stored source. (src: frontend/src/components/TicketText.tsx#FallbackToSource) Tested by `frontend/src/components/TicketText.fallback.test.tsx`.
39. The editor is a Milkdown rich editor, loaded with `import()` so only pages with a form pay for it. While it loads, or when it fails or the writer picks it, the existing textarea is shown bound to the same text. A writer who puts the focus in the textarea before the rich editor has loaded keeps the textarea, so no typing is lost, and can switch with "Switch to rich editor". The form sends `format: "markdown"` either way. (src: frontend/src/components/editor/MarkdownEditor.tsx#MarkdownEditor) (test: frontend/src/components/editor/MarkdownEditor.test.tsx#"can switch to the plain editor and back, keeping the text") The kept textarea is tested in `frontend/src/components/editor/MarkdownEditor.test.tsx` and `frontend/e2e/markdown.spec.ts`.
40. The editor's link button refuses an address outside `http`, `https` and `mailto`, using the same check as the renderer. (src: frontend/src/components/editor/editorCore.ts#addLink) (test: frontend/src/components/editor/MarkdownEditor.test.tsx#"the link button refuses an address outside http, https and mailto")
40a. A link in pasted HTML is parsed as a link only when its `href` passes the same `safeUrl` check (#586): the editor's link mark (`editorLinkSchema`) wraps the preset's own `parseDOM` rules, so the title attribute and the other attributes come through unchanged, and a refused `<a>` is not a link, its text stays as plain text. The mark is also not inclusive, so typing at the end of a link does not extend it. Both changes are made by one `extendSchema` call, because a second call would extend the preset's own schema and drop the first's change. What is saved and what anyone else sees was already safe (the renderer checks the address again); the rule keeps a pasted `javascript:` link from being live in the author's own editor. (src: frontend/src/components/editor/editorCore.ts#editorLinkSchema) (src: frontend/src/components/editor/editorCore.ts#editorPlugins) (test: frontend/src/components/editor/editorCore.test.tsx#"a real paste of mixed links keeps only the allowed ones, and saves Markdown without the others") (test: frontend/src/components/editor/editorCore.test.tsx#"refuses an address that fails the link rule, whoever calls it")
41. The worker loads and formats under the production Content-Security-Policy, and hostile input still degrades to plain text under it. (test: frontend/e2e-csp/worker-under-csp.spec.ts#"the worker loads under the real CSP and formats a post") (test: frontend/e2e-csp/worker-under-csp.spec.ts#"hostile input still degrades to plain text under the CSP")
42. All six heading levels (`h1` to `h6`) are drawn as one `h4` with the classes `text-sm font-semibold`, so a post cannot show a page-sized heading. The rule is in the allow-list, and the renderer flattens it. (src: frontend/src/lib/markdownComponents.tsx#markdownComponents) (spec: DESIGN.md, section "Ticket text formatting")
43. Unit tests run where there is no Worker (jsdom). They replace `@/lib/markdownBackend` with `frontend/src/lib/markdownBackend.inthread.ts`, which runs the same `markdownToHast` on the page. It answers `complex` for a `FormatRefused` and `error` for any other throw. The production build does not use this file. (src: frontend/src/lib/markdownBackend.inthread.ts#runFormat)

## Edge cases

1. A post of 50,001 code units is collapsed, not formatted. (test: frontend/src/components/TicketText.hardening.test.tsx#"over 50,000 characters starts collapsed; asked for in full it is plain text with the reason, and toggles")
2. A table with too many cells is shown as plain text with "too complex to format". (test: frontend/src/components/TicketText.hardening.test.tsx#"a table with too many cells is shown as plain text")
3. A reasonable table is formatted. (test: frontend/src/components/TicketText.hardening.test.tsx#"a reasonable table is formatted")
4. 64 KB of nesting (`>`, `*`, `[`, `- ` and `>*`) renders in under one second without throwing. (test: frontend/src/components/TicketText.xss.test.tsx#"64 KB of nesting renders in under a second without throwing")
5. A post that overruns the budget is shown as written, and the next post formats. (test: frontend/e2e/markdown-dos.spec.ts#"a post that overruns the time budget is shown as written, its worker is terminated, and the next post formats")
6. A post at the length limit on a slow machine is still formatted, not called too complex. (test: frontend/e2e/markdown-dos.spec.ts#"a post at the length limit on a slow machine is still formatted, not called too complex")
7. 220 hostile replies keep the heap bounded, on open and after jumping through them. (test: frontend/e2e/markdown-dos.spec.ts#"220 hostile replies keep the heap bounded, on open and after jumping through them")
8. A link the allow-list refuses is shown as its text, not as a link. (test: frontend/src/components/TicketText.xss.test.tsx#"the link refused by the allow-list is shown as its text, not as a link")
9. A code fence's info string cannot set an attribute. (test: frontend/src/components/TicketText.xss.test.tsx#"a code fence info string cannot set attributes")
10. A bidi control in a link's text is removed, and the host label is forced left to right. (test: frontend/src/components/TicketText.spoofing.test.tsx#"the host label is forced left-to-right and is isolated from the text around it")
11. A plain post with Markdown syntax is shown as written, with no links. (test: frontend/src/components/TicketText.xss.test.tsx#"a plain post is never rendered: no links, no elements, even for Markdown text")
12. A list keeps its start number. (test: frontend/src/components/TicketText.test.tsx#"an ordered list keeps its start number")
13. A worker that is slow to start, or is refused, shows the post as written with the note "formatting unavailable". The table test for the four refusal notes (`%s`) pins the words for `unavailable`, `long`, `complex` and `timeout`; `error` and `budget` are not in that table. (test: frontend/src/components/TicketText.page.test.tsx#"%s")

## Flows

```mermaid
flowchart TD
    A[Stored text and format] --> B{format markdown?}
    B -- no --> P1[plain paragraph]
    B -- yes --> C{over 50,000 code units?}
    C -- yes --> L1[collapsed, shown as written]
    C -- no --> D{isTooComplexToFormat?}
    D -- yes --> L2[shown as written: too complex]
    D -- no --> E{cached?}
    E -- yes --> H[tree]
    E -- no --> F[worker: markdownToHast, 3 s budget]
    F -- tree --> G[page budget check]
    F -- timeout or error --> L3[shown as written]
    G -- fits --> H
    G -- full --> L4[shown as written: budget]
    H --> R[renderHast: allow-list check, then React elements]
```

Caption: the path from stored text to the screen, and each place a post is shown as written. (src: frontend/src/lib/markdownRunner.ts#formatMarkdown) (src: frontend/src/components/TicketText.tsx#FullText)

## Interfaces

### REST

Not applicable: the renderer works on text the page already has. The writes that carry the format are in [[api-client-and-data]] (its rule 24).

### MCP tools

Not applicable.

### UI

- `frontend/src/components/TicketText.tsx#TicketText`: the component every ticket post uses.
- `frontend/src/components/editor/MarkdownEditor.tsx#MarkdownEditor`: the form editor. It is used by the reply composer (`components/ticket/ReplyComposer.tsx`), the new-ticket page and the two guest pages (`GuestTicketPage.tsx`, `GuestTicketViewPage.tsx`).
- `frontend/src/components/editor/MilkdownView.tsx#MilkdownView` and `frontend/src/components/editor/editorCore.ts#createEditor`: the rich editor itself.

## Configuration

Settings keys: none. The limits are constants in code, not settings. Environment variables: none. See [[settings-keys]] and [[env-vars]].

## Events and audit

Not applicable: the renderer raises no events.

## Security notes

- Ticket text is shown only through React elements from the component map. The lint ban on raw HTML is in [[frontend-architecture]] (rule 20). The page check (`renderHast`) and the worker's sanitiser are separate checks, and each one is enough on its own to refuse an element the list does not name.
- The allow-list is the only definition of what Markdown may produce. The schema, the renderer and the editor derive from it, and a test fails when they disagree.
- A link never loads anything: the renderer creates an anchor for the person to click. Images become links, so the browser never fetches an image from a post.
- The attachment-route rule (rule 29) stops a requester hiding their own upload behind a friendly label.
- Long input is bounded in time (3 seconds per job), in size (50,000 code units) and in the page's total (300,000 nodes). The reasons above are the bounds; a limit not named here is not a bound.

## Tests that pin it

- `frontend/src/components/TicketText.test.tsx`: plain and formatted display, the toggle, links, and lists.
- `frontend/src/components/TicketText.hardening.test.tsx`: the mailto and attachment-route rules, the 50,000 limit and the table limit.
- `frontend/src/components/TicketText.xss.test.tsx`: hostile input, images, fences, and nesting time.
- `frontend/src/components/TicketText.spoofing.test.tsx`: invisible and bidi characters in links.
- `frontend/src/components/TicketText.collapse.test.tsx`: the collapsed view of very long posts.
- `frontend/src/components/TicketText.lazyLayout.test.tsx`: lazy layout.
- `frontend/src/lib/markdownAllowList.test.ts`: the allow-list agreement and the rendered output.
- `frontend/src/lib/markdownRunner.test.ts`: the result cache and what it keeps.
- `frontend/src/lib/pageBudget.test.ts`: the page budget class.
- `frontend/src/lib/markdownComponents.boundary.test.tsx`: crafted trees that the page refuses.
- `frontend/e2e/markdown-dos.spec.ts`: the time budget, the length limit and the heap bound in a browser.
- `frontend/e2e-csp/worker-under-csp.spec.ts`: the worker under the production CSP.
- `frontend/src/components/editor/MarkdownEditor.test.tsx`: the editor and its link check.

## Rebuild checklist

- [ ] C1 Not applicable: no tables (the stored text is in [[data-tickets]]).
- [ ] C2 Not applicable: no routes.
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: the limits are code constants.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 Components, worker and editor named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none governs the renderer directly. The attachment rule is in [[adr-0004-attachments-download-only]].
- [x] C10 Open questions below.
- [x] C11 Every limit and every reason text is stated in this note.
- [x] Feature-specific: the limits and where each applies, the worker protocol, the allow-list, the link rules, the page budget and the lazy layout.

To rebuild: write the limits in rules 2, 4, 7, 11, 12, 17, 18, 34 and 36 as constants; run the parser in a worker with the order in rule 15; build elements from the component map only; and pass the tests named above.

## Open questions

> [!question] `TicketText.tsx` says a reply "had no cap before 1.3.0; new ones are refused". This note does not state the server's cap; the server's behaviour is in [[text-formatting]]. No frontend test pins the server's refusal.

> [!question] A tree refused for `MAX_NODES` (rule 18) is reported as `complex` by the worker, which is the same message as a parse error, so a reader cannot tell them apart.

> [!question] Rule 14: the notes map a `timeout` and an `error` to the words "too complex to format". The words are the code's choice in `NOTES`; DESIGN.md's "Ticket text formatting" section is not checked for these words here. Whether a timeout should say something else is for the owner to say.

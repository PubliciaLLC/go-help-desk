---
title: XSS and untrusted content
type: note
area: security
owner_area: security
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - frontend/src/lib/markdownAllowList.ts
  - frontend/src/lib/markdownCore.ts
  - frontend/src/lib/markdownComponents.tsx
  - frontend/src/lib/markdownLimits.ts
  - frontend/src/lib/markdownRunner.ts
  - frontend/src/lib/markdownBackend.ts
  - frontend/src/lib/markdown.worker.ts
  - frontend/src/components/TicketText.tsx
  - backend/internal/mcp/untrusted.go
  - backend/internal/server/handler_site_icon.go
  - backend/internal/server/handler_attachments.go
design_sections:
  - Ticket text formatting
  - MCP hardening (1.3.0)
  - Attachment scanning
  - Other protections
migrations: []
openapi_tags: []
aliases: [XSS, markdown sanitising, untrusted_text, download-only attachments]
---
# XSS and untrusted content

Text people write (ticket subjects and descriptions, replies, names, file names) and
files they upload reach three kinds of reader: a staff member's browser on the help
desk's own origin, an AI model through MCP, and chat tools through webhooks. This
note states how each is kept from treating that content as code: the Markdown
renderer that cannot output markup, the download-only rule for attachments, the
escaped page shell, the `untrusted_text` marker on MCP answers, and the escaping in
chat payloads. It ties the defences together and links to the chapters that own them.

**Spec:** `DESIGN.md`, sections "Ticket text formatting", "MCP hardening (1.3.0)",
"Attachment scanning" (download-only) and "Other protections" (chat payloads). This
note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on
conflict.

## Scope

In: the Markdown pipeline's security rules (allow-list, sanitiser, link rules,
limits, the worker), plain text, the absence of raw-HTML sinks in the frontend, the
SPA shell's escaping, attachments as downloads, the MCP untrusted-text envelope, and
chat payload escaping.

Out: the formatting feature and the 50,000-byte reply limit ([[text-formatting]]);
the pipeline's architecture ([[markdown-pipeline]]); attachment download headers in
full ([[attachment-download-only]]); scanning and reputation
([[attachment-scanning]], [[attachment-reputation]]); the CSP backstop
([[headers-and-csp]]); email template HTML validation ([[email-templates]]); MCP
tools in general ([[mcp-server]]); webhook formats in full ([[webhooks]]).

## Concepts

- Markdown text and plain text: each stored text carries its format
  (`body_format`, `description_format`); by default only Markdown text is formatted; the reader can ask for the other view of either (rule 1).
- Allow-list: the one list of elements and attributes Markdown may become.
- [[glossary#Attachment]]: a file on a ticket; always served as a download.
- `untrusted_text`: the wrapper the MCP server puts around every string a person may
  have written.

## Data

| Table | Role here | Data note |
|---|---|---|
| `tickets`, `ticket_replies` | text and its format are read; nothing is sanitised on write | [[data-tickets]] |
| `attachments` | the stored file name and bytes are served as a download | [[data-attachments]] |

## Rules

### Markdown in the browser

1. By default only text whose stored format is Markdown is formatted; a plain post is
   shown as one pre-wrapped paragraph with no links and no elements, even when it contains
   Markdown syntax. The reader can switch either way: a Markdown post has a **Plain text**
   button and a plain post has **Show formatted**, which sends the same text through the
   same strict renderer and the same limits. So plain text is parser input too, and every
   rule below applies to it. Nothing is stored and nothing is sent to the server. (src: frontend/src/components/TicketText.tsx#TicketText) (test: frontend/src/components/TicketText.xss.test.tsx#"a plain post is never rendered: no links, no elements, even for Markdown text") (test: frontend/src/components/TicketText.test.tsx#"is off by default, then shows the rendered form, and back") (spec: DESIGN.md, section "Ticket text formatting")
2. One constant, `MARKDOWN_ALLOW_LIST`, lists the 26 elements Markdown may become
   (`p`, `h1` to `h6`, `blockquote`, `ul`, `ol`, `li`, `pre`, `hr`, `table`, `thead`,
   `tbody`, `tr`, `th`, `td`, `em`, `strong`, `del`, `code`, `br`, `a`, `span`) and the
   only attributes it may set: `start` on `ol`, `href` on `a`, and `className` on
   `code` (only `language-<one of 13 languages>`) and `span` (only `hljs-<letters or
   _>`). The sanitiser schema and the editor's schema are derived from it; the page's
   component map is written by hand and a test fails when it disagrees with it. Counted with a script over the
   `elements` object. (src: frontend/src/lib/markdownAllowList.ts#MARKDOWN_ALLOW_LIST) (src: frontend/src/lib/markdownAllowList.ts#markdownSanitizeSchema) (test: frontend/src/lib/markdownAllowList.test.ts#"the sanitize schema, the renderer and the constant name the same elements") (test: frontend/src/lib/markdownAllowList.test.ts#"the sanitize schema allows exactly the attributes in the constant")
3. The pipeline is remark-parse, GFM, raw HTML to text, the table limit,
   remark-rehype, images to links, invisible characters out of link text, fence
   highlighting, then rehype-sanitize with the allow-list schema (no `id` or `name`
   clobbering, `script` and `style` stripped), then a final pass. (src: frontend/src/lib/markdownCore.ts#markdownToHast) (src: frontend/src/lib/markdownAllowList.ts#markdownSanitizeSchema)
4. Raw HTML in Markdown is never turned into elements: a block becomes a paragraph of
   its characters and inline HTML becomes text, so `<b>x</b>` reads as written.
   (src: frontend/src/lib/markdownCore.ts#markdownToHast) (test: frontend/src/lib/markdownAllowList.test.ts#"<server01> and <b>x</b> survive as text: the raw-to-text step runs before sanitize")
5. An image is never loaded: it becomes a link labelled `[image: <alt>]` to its
   source, which then meets the link rules; inside a link it becomes plain text.
   (src: frontend/src/lib/markdownCore.ts#markdownToHast) (test: frontend/src/components/TicketText.xss.test.tsx#"an image with a hostile src is not a link at all")
6. A link survives only when `safeUrl` accepts it: an absolute URL with protocol
   `http`, `https` or `mailto`; a `mailto` with any query, or with a control
   character, quote, backslash, `;`, `%` or space in its addresses after one decode,
   or with a domain that is not a bare host, is refused. A `mailto` whose address has no
   local part, or whose local part holds a second `@`, is refused too. A refused link is
   shown as its text. (src: frontend/src/lib/markdownAllowList.ts#safeUrl) (src: frontend/src/lib/markdownAllowList.ts#mailtoAddresses) (test: frontend/src/components/TicketText.xss.test.tsx#"the link refused by the allow-list is shown as its text, not as a link")
7. The final pass unwraps any element outside the list (keeping its children), drops
   an `href` that fails `safeUrl`, drops comments and doctypes, removes source
   positions, and refuses a result over 40,000 nodes. The table limit is one counter for
   the whole post: each table's width times its rows (the width is the wider of its
   alignment row and its first row) is added up across every table, and a post whose
   tables together pass 5,000 cells is refused before any table is built. A refusal shows the text as written.
   (src: frontend/src/lib/markdownCore.ts#MAX_NODES) (src: frontend/src/lib/markdownCore.ts#MAX_TABLE_CELLS) (test: frontend/src/components/TicketText.hardening.test.tsx#"a table with too many cells is shown as plain text")
8. The page does not trust the worker's tree: `renderHast` throws on any element
   outside the list, any node other than an element or text, and any attribute other
   than `href`, `start` and `className`, and then builds every element from its own
   component map, which spreads no props. (src: frontend/src/lib/markdownComponents.tsx#renderHast) (src: frontend/src/lib/markdownComponents.tsx#markdownComponents) (test: frontend/src/lib/markdownComponents.boundary.test.tsx#"renderHast boundary")
9. A link opens in a new tab with `rel="noopener noreferrer nofollow ugc"`. Unless its
   visible text is exactly the URL (printable ASCII, no userinfo; or the bare `www.`
   form GFM autolinks), the real host (with its port, when it has one; or the mailto
   addresses), in `xn--` form, is
   shown beside it in a left-to-right isolated label. Bidi controls and zero-width
   characters are removed from link text. (src: frontend/src/lib/markdownComponents.tsx#markdownComponents) (src: frontend/src/lib/markdownAllowList.ts#INVISIBLE) (test: frontend/src/components/TicketText.xss.test.tsx#"links open in a new tab with a restrictive rel") (test: frontend/src/components/TicketText.spoofing.test.tsx#"the host label is forced left-to-right and is isolated from the text around it")
10. A link to this help desk's own attachment routes (same host, any scheme or port,
    a path under `/api/` with a segment `attachment` or `attachments`, compared after
    collapsing runs of `/` or `\` as separators, one decode, lower-casing and dropping `;` parameters) is not a
    link: it is shown as text with "(attachment: open it from the attachments list)".
    (src: frontend/src/lib/markdownComponents.tsx#markdownComponents) (test: frontend/src/components/TicketText.hardening.test.tsx#"a bare attachment URL is not linked either")
11. A fence's info string cannot set attributes; only a known `language-*` class
    survives on `code`. (src: frontend/src/lib/markdownComponents.tsx#markdownComponents) (test: frontend/src/components/TicketText.xss.test.tsx#"a code fence info string cannot set attributes")

### Limits on formatting work

12. Text longer than 50,000 (JavaScript string length, so UTF-16 code units) is never
    formatted; text with more than 4,000 delimiter runs, more than 3,000 `[`, or a line
    nested more than 20 quote or list markers deep is called too complex and shown as
    written. (src: frontend/src/lib/markdownLimits.ts#MAX_FORMATTED_CHARS) (src: frontend/src/lib/markdownLimits.ts#isTooComplexToFormat) (src: frontend/src/lib/markdownRunner.ts#formatMarkdown) (test: frontend/src/components/TicketText.hardening.test.tsx#"exactly at the limit is still formatted") (test: frontend/src/components/TicketText.xss.test.tsx#"is shown as plain text with a note, not parsed")
13. Everything else is parsed in one shared Web Worker, one job at a time, with a
    3,000 ms budget per post, started when the post is handed to a worker that has said
    it is ready, and 10 s for a new worker to start; past the budget the worker is terminated and the post is shown as
    written. A post is formatted only when it is near the screen (`useNearScreen`, a
    1,500 px margin), and a formatted tree is shown only if the page budget accepts its
    nodes (300,000 across the page, `pageBudget`); a refusal shows the text as written.
    The results are kept in a cache of 20 entries (`MAX_CACHED`). (src: frontend/src/lib/markdownBackend.ts#BUDGET_MS) (src: frontend/src/lib/markdown.worker.ts#scope) (test: frontend/e2e-csp/worker-under-csp.spec.ts#"hostile input still degrades to plain text under the CSP")

### Raw HTML sinks and the page shell

14. ESLint (run in CI as `npm run lint`) bans, in every `.ts` and `.tsx` file:
    `dangerouslySetInnerHTML` however it is spelled (JSX attribute, object key, or a
    string or template containing "dangerously"), `allowDangerousHtml`, importing or
    requiring `rehype-raw` or `hast-util-raw`, and the properties `innerHTML`,
    `outerHTML`, `insertAdjacentHTML`, `document.write` and `document.writeln`. Test
    files (`**/*.test.{ts,tsx}`) and `e2e/**/*.ts` may use the properties (to read the DOM)
    but not the other bans; `e2e-csp/` is not exempt. A
    test lints a probe for each ban. (src: frontend/eslint.config.js#banHtml) (test: frontend/src/lint-bans.test.ts#"ordinary JSX and ordinary properties are not flagged")

15. The server rewrites the marked region of the `<head>` of `index.html` on each request with the site
    name, the home-screen name and the icon links; every value is passed through
    `html.EscapeString`, so markup in an administrator's site name does not reach the
    page as markup. (src: backend/internal/server/handler_site_icon.go#shellHeadBlock) (test: backend/internal/server/spa_shell_test.go#TestShell_HostileNamesAreEscaped)

### Attachments are downloads

16. Every attachment download is `Content-Type: application/octet-stream` with
    `Content-Disposition: attachment`, and is refused `403 not_downloadable` when
    `Sec-Fetch-Dest` is present and is not `document` or `empty`; `Vary:
    Sec-Fetch-Dest` keeps a cache from answering a render with an earlier download.
    There is no previewer. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender) (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
17. In the frontend, an attachment URL is built in one place and used only on an
    `<a download>`; no file makes a `Blob` or an object URL. (src: frontend/src/api/tickets.ts#attachmentDownloadUrl) (test: frontend/src/pages/attachments-download-only.test.tsx#"has exactly one way to build an attachment URL") (test: frontend/src/pages/attachments-download-only.test.tsx#"uses the attachment URL only on a link that downloads") (test: frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL")

### Text that reaches a model

18. Every MCP tool answer passes through one rewriter that wraps every JSON string as
    `{"untrusted_text": "..."}` where it stands, except at a structural key whose value
    passes that key's rule: `id` and `*_id` only as a UUID, `*_at` only as an RFC 3339
    time, and the listed keys (`tracking_number`, `priority`, `link_type`, `kind`,
    `level`, `scope_type`, `field_type`, `body_format`, `description_format`,
    `source_channel`, `mime_type`, `detected_mime`, `sha256`, `reputation_url`,
    `outcome`, `color`, `reason`, `field`) only within their fixed set or pattern. Object
    keys are never wrapped; an empty string is wrapped. A string inside an array is judged
    under the array's key, so `"x_ids": ["..."]` is held to the UUID rule. (src: backend/internal/mcp/untrusted.go#ruleFor) (src: backend/internal/mcp/untrusted.go#valueRules) (src: backend/internal/mcp/server.go#answer) (test: backend/internal/mcp/untrusted_test.go#TestUntrusted_StructuralOnlyWhenTheValueIsTheServers) (test: backend/internal/mcp/untrusted_rules_test.go#TestUntrusted_EveryStructuralKeyHasAValueRule) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
19. `status`, `format`, `name`, `description`, `subject`, `email`, `body` and
    `filename` are not structural and are always wrapped. (test: backend/internal/mcp/untrusted_rules_test.go#TestUntrusted_StatusAndFormatAreNotStructural)
20. A tool's refusal (`errResult`) is a sentence the server wrote and is not wrapped;
    the `initialize` instructions tell the client that wrapped text is data and that a
    refusal may quote a value the caller sent. A rewrite failure answers "internal
    error" and logs the detail. (src: backend/internal/mcp/server.go#errResult) (src: backend/internal/mcp/envelope.go#instructions) (test: backend/internal/mcp/untrusted_test.go#TestJSONResult_WrapsAndErrResultDoesNot)
21. A test drives every tool as staff and as a requester against canary text and fails
    for any plain string at a key that is not structural or a value outside its rule.
    (test: backend/internal/server/mcp_untrusted_test.go#TestMCPResultKeys_EveryStringIsWrappedOrStructural)

### Text that reaches chat tools

22. The Slack format escapes `&`, `<` and `>` in user-chosen text; the Discord format
    sends `allowed_mentions: {"parse": []}` on every message and escapes chat Markdown;
    no chat or ITSM format carries an internal note's body. (src: backend/internal/server/notify/format_slack.go#slackEscape) (src: backend/internal/server/notify/format_discord.go#renderDiscord) (spec: DESIGN.md, section "Other protections") (test: backend/internal/server/notify/format_test.go#TestRenderSlack_EscapesMrkdwnControlCharacters) (test: backend/internal/server/notify/format_test.go#TestRenderDiscord_AlwaysDisablesMentionParsing) (test: backend/internal/server/notify/format_test.go#TestRender_InternalNoteBodyNeverLeavesTheServer)

## Edge cases

1. A `javascript:` link in Markdown (`[click me](javascript:alert(1))`): shown as its text, no link. (test: frontend/src/components/TicketText.xss.test.tsx#"the link refused by the allow-list is shown as its text, not as a link")
2. A crafted tree with an `onclick`, a `style` or a prototype-polluting key sent to
   `renderHast`: refused or rendered with no `on*` attribute, no `style`, no `src`.
   (test: frontend/src/lib/markdownComponents.boundary.test.tsx#"renderHast boundary")
3. 64 KB of nesting: renders in under a second without throwing. (test: frontend/src/components/TicketText.xss.test.tsx#"64 KB of nesting renders in under a second without throwing")
4. A site name of `<script>alert(1)</script>&"`: the title shows it escaped, and the
   shell holds exactly one `<script` tag, its own. (test: backend/internal/server/spa_shell_test.go#TestShell_HostileNamesAreEscaped)
5. A status name in a chat headline: escaped like any user text. (test: backend/internal/server/notify/format_test.go#TestRenderSlack_EscapesStatusNameInHeadline)
6. An MCP answer whose `tracking_number` is `GHD-2026-000001\n`: wrapped, because it
   does not match the pattern. (test: backend/internal/mcp/untrusted_rules_test.go#TestUntrusted_EveryStructuralKeyHasAValueRule)

## Flows

```mermaid
sequenceDiagram
    participant T as TicketText
    participant R as formatMarkdown
    participant W as Web Worker
    participant H as renderHast
    T->>R: text (format markdown, or a plain post the reader asked to see formatted; only when near the screen)
    R->>R: over 50,000 or too complex? then plain text
    R->>W: text (3 s budget)
    W->>W: parse, raw HTML to text, sanitize, final pass
    W-->>R: hast tree, or refused
    R-->>T: tree or reason
    T->>H: tree
    H->>H: assertAllowed, then component map
    H-->>T: React elements (text nodes, checked href)
```

One Markdown post from stored text to elements on the page. (src: frontend/src/lib/markdownRunner.ts#formatMarkdown) (src: frontend/src/lib/markdownCore.ts#markdownToHast) (src: frontend/src/lib/markdownComponents.tsx#renderHast)

## Interfaces

### REST

`GET /api/v1/tickets/{id}/attachments/{attachId}` is the one download route; see
[[attachment-download-only]] for its operation and capability cell.

### MCP tools

Every tool's answer is wrapped (rule 18); see [[mcp-server]] and [[mcp-tools]].

### UI

`frontend/src/components/TicketText.tsx` renders every ticket description and reply;
the pipeline is in `frontend/src/lib/markdown*`. See [[markdown-pipeline]] and
[[fe-lib]].

## Configuration

None. The limits in rules 7, 12 and 13 are constants, and so are the page budget of 300,000
nodes (`frontend/src/lib/pageBudget.ts#pageBudget`) and the 20-entry result cache
(`frontend/src/lib/markdownRunner.ts#MAX_CACHED`).

## Events and audit

Not applicable.

## Security notes

- The renderer is the first line of defence and the CSP the backstop
  ([[headers-and-csp]]).
- The MCP marker is a marker, not a boundary: a model may still follow text it was
  told is data. What holds is that a tool can do no more than its credential.
  (src: backend/internal/mcp/untrusted.go#untrustedKey) See [[adr-0020-mcp-mirrors-the-person]].
- Attachments are download-only by recorded decision; do not add a previewer, a
  thumbnail or an inline PDF view. See [[adr-0004-attachments-download-only]].
- Server-side, ticket text is stored as written; nothing on the server sanitises
  Markdown, so every client that renders it must apply these rules.

## Tests that pin it

- `frontend/src/components/TicketText.xss.test.tsx`: a hostile corpus through both paths.
- `frontend/src/lib/markdownAllowList.test.ts`: the three consumers agree.
- `frontend/src/lib/markdownComponents.boundary.test.tsx`: crafted trees are refused.
- `frontend/src/pages/attachments-download-only.test.tsx`: download-only in the frontend.
- `backend/internal/mcp/untrusted_test.go#TestUntrusted_WrapsAtAnyDepth`: wrapping at any depth (DB-free).
- `backend/internal/server/mcp_untrusted_test.go#TestMCPResultKeys_EveryStringIsWrappedOrStructural`: every tool, both roles.

## Rebuild checklist

- [ ] C1 tables listed
- [ ] C2 the download route linked
- [ ] C3 MCP envelope stated
- [ ] C4 n/a: no setting
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: no events
- [ ] C7 `TicketText` and the pipeline files named
- [ ] C8 pinning tests named
- [ ] C9 [[adr-0004-attachments-download-only]] and [[adr-0020-mcp-mirrors-the-person]] linked
- [ ] C10 open questions flagged
- [ ] C11 the allow-list, link rules, limits and structural keys stated here
- [ ] A rebuild answers: `<script>` in Markdown is text; `javascript:` is text; an image is a link; a plain post has no links until the reader asks for the formatted view; an attachment is never rendered; every MCP string a person wrote is wrapped

## Open questions

> [!question] None beyond those recorded inline. The probes in `lint-bans.test.ts` run as one `it.each` titled `%s is refused`, so this note cites the named test beside it.

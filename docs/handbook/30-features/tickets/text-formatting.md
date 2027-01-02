---
title: Ticket text formatting
type: chapter
area: features
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/create.go
  - backend/internal/domain/ticket/reply.go
  - backend/internal/domain/ticket/requester_view.go
  - backend/internal/server/text_format.go
  - backend/internal/server/handler_guest.go
  - backend/internal/mcp/server.go
  - backend/internal/server/notify/format.go
  - backend/internal/server/notify/email.go
  - backend/internal/server/notify/format_discord.go
  - backend/internal/server/notify/format_slack.go
  - backend/internal/server/notify/layout.go
  - backend/internal/domain/notification/message_layout.go
  - backend/internal/server/notify/format_teams.go
  - frontend/src/lib/markdownAllowList.ts
  - frontend/src/lib/markdownCore.ts
  - frontend/src/lib/markdownComponents.tsx
  - frontend/src/lib/markdownLimits.ts
  - frontend/src/lib/markdownRunner.ts
  - frontend/src/lib/markdownBackend.ts
  - frontend/src/lib/markdown.worker.ts
  - frontend/src/components/TicketText.tsx
  - frontend/src/components/ticket/ReplyMatch.tsx
  - frontend/src/api/tickets.ts
  - frontend/src/api/guest.ts
design_sections:
  - Ticket text formatting
migrations: ["000055"]
openapi_tags: [Tickets, Guest]
aliases: [markdown, ticket markdown]
---
# Ticket text formatting

Ticket descriptions, replies and internal notes can be written in Markdown or in plain text. The format is stored with each record. The page turns Markdown into React elements from a fixed list. Nothing on the server renders Markdown, and nothing sent in mail carries ticket text. This chapter covers the stored format, the size limits, the list of what Markdown may become, the links, the code highlighting, and what happens when a post is too large or too slow to format.

**Spec:** `DESIGN.md`, section "Ticket text formatting". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the stored `format` on descriptions and replies, the REST, guest and MCP defaults, the size limits on descriptions and replies, the Markdown pipeline and its allow list, link and image handling, code highlighting, the limits that stop a slow post, and the collapsed view of a long post.

Out: how a ticket is created ([[ticket-submission-by-role]]); reply rules and reopen ([[ticket-lifecycle]]); the content security policy and the other XSS controls ([[xss-and-content]], [[headers-and-csp]]); the search excerpt beyond what it shows here ([[ticket-search]]); how chat and webhook messages are built ([[notifications-and-email]]); the Markdown editor's own behaviour, beyond the allow list it is built to match ([[ui-components]]).

See also [[webhook-message-layouts]] for the per-event message layouts of Slack, Teams and Discord webhooks.

## Concepts

- **Format.** `plain` or `markdown`, stored on each description and reply. It is never guessed from the text (src: backend/internal/domain/ticket/ticket.go#ParseTextFormat).
- **Allow list.** The one list of Markdown elements the page may create. It drives the sanitiser, the renderer and the editor (src: frontend/src/lib/markdownAllowList.ts#MARKDOWN_ALLOW_LIST).
- **Plain text view.** The stored text as written, in a box with preserved line breaks. Shown by default for a plain post, and for any post that cannot be formatted. A plain post's **Show formatted** button shows the same text through the same renderer (Rule 37).
- **Collapsed view.** For a post over 50,000 UTF-16 code units (`text.length`): its first 5,000 code units, with a button to show all of it (src: frontend/src/components/TicketText.tsx#TicketText).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `tickets` | Writes `description` and `description_format` on create. Reads both for the page. | [[data-tickets]] |
| `ticket_replies` | Writes `body` and `body_format` on each reply. Reads both for the page. | [[data-tickets]] |

Migration `000055` adds `description_format` and `body_format`, each `text` with a check that it is `plain` or `markdown`. Every row written before 1.3.0 is `plain`, and the column has no default after the migration, so a write path that forgets the format fails (src: backend/internal/database/migrations/000055_text_format.up.sql:14).

## Rules

1. Every description and reply carries `plain` or `markdown`. The format is stored as sent and is never inferred from the text. (src: backend/internal/domain/ticket/ticket.go#ParseTextFormat) (spec: DESIGN.md, section "Ticket text formatting")
2. REST takes an optional `format` on `POST /tickets`, `POST /tickets/{id}/replies`, `POST /guest/tickets` and `POST /guest/replies`. An absent `format` is `plain`. (src: backend/internal/server/text_format.go#restTextFormat) (test: backend/internal/server/text_format_test.go#TestRESTCreateTicket_FormatDefaultsToPlainAndIsValidated) (test: backend/internal/server/text_format_test.go#TestRESTAddReply_FormatDefaultsToPlainAndIsValidated) (test: backend/internal/server/text_format_test.go#TestGuestRoutes_FormatDefaultsToPlainAndIsValidated)
3. MCP `create_ticket` and `add_reply` take `format` and default it to `markdown`. (src: backend/internal/mcp/server.go#mcpTextFormat) (test: backend/internal/server/text_format_test.go#TestMCP_FormatDefaultsToMarkdownAndIsValidated)
4. An explicit empty string, a wrong-case value, `html`, a number or `null` is refused, and nothing is written. On REST the answer is 400 `invalid_format`; on MCP it is a tool error. (src: backend/internal/domain/ticket/ticket.go#ErrInvalidTextFormat) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/domain/ticket/text_format_test.go#TestCreate_RefusesAnEmptyOrUnknownDescriptionFormat) (test: backend/internal/domain/ticket/text_format_test.go#TestAddReply_RefusesAnEmptyOrUnknownFormat)
5. The web app always sends `format: "markdown"` on its create and reply calls, from the staff, requester and guest forms. (src: frontend/src/api/tickets.ts#createTicket) (src: frontend/src/api/guest.ts#createGuestTicket)
6. A follow-up copies the closed ticket's description and its format together. (test: backend/internal/server/text_format_test.go#TestFollowUp_CopiesTheOriginalsFormat)
7. A reply is held to 50,000 bytes, the same limit as a description. The check counts bytes of the stored text. A reply over it is 400 `body_too_long`, and nothing is written or announced. (src: backend/internal/domain/ticket/service.go#MaxReplyLength) (src: backend/internal/domain/ticket/service.go#Service.addReply) (test: backend/internal/domain/ticket/reply_length_test.go#TestAddReply_LengthLimit)
8. A description is held to 50,000 bytes. The check is `len` on the stored text, so the limit is in bytes, not characters. (src: backend/internal/domain/ticket/service.go#MaxDescriptionLength) (test: backend/internal/domain/ticket/text_format_test.go#TestCreate_DescriptionLimitSaysBytes)
9. Notes and resolution notes, canned responses and settings are not descriptions or replies. Their text is plain. (spec: DESIGN.md, section "Ticket text formatting")
10. The text is shown with React text nodes. (src: frontend/src/lib/markdownComponents.tsx#renderLink) The only attribute that carries user data is a link's `href`, and that is checked against `http`, `https` and `mailto`. `dangerouslySetInnerHTML` and the `rehype-raw` and `hast-util-raw` modules are banned by the lint configuration (`frontend/eslint.config.js`).
11. Raw HTML is shown as text. `<server01>` and `<b>x</b>` read as written. (src: frontend/src/lib/markdownCore.ts#htmlToText) (test: frontend/src/lib/markdownAllowList.test.ts#"<server01> and <b>x</b> survive as text: the raw-to-text step runs before sanitize")
12. The allow list is the one list of elements: paragraphs, all six heading levels, block quotes, bullet and numbered lists (numbered lists keep `start`), code blocks, rules, tables, emphasis, strong, strike-through, inline code, line breaks and links. Images, task-list checkboxes, footnotes, `style`, `id` and `on*` attributes are not on it. (src: frontend/src/lib/markdownAllowList.ts#MARKDOWN_ALLOW_LIST) (test: frontend/src/lib/markdownAllowList.test.ts#"the sanitize schema, the renderer and the constant name the same elements")
13. All six heading levels render as one small bold line. A requester cannot post a page-sized banner. (src: frontend/src/lib/markdownComponents.tsx#heading) (test: frontend/src/lib/markdownAllowList.test.ts#"all six heading levels render as one small h4")
14. An image is never loaded. It becomes the link text `[image: alt]`, and its source goes through the link rules. An image inside a link becomes plain text. (src: frontend/src/lib/markdownCore.ts#imagesToLinks) (test: frontend/src/components/TicketText.xss.test.tsx#"an image with a hostile src is not a link at all")
15. A link opens in a new tab with `rel="noopener noreferrer nofollow ugc"`. Its href must pass `safeUrl`: an absolute `http`, `https` or `mailto` URL. A relative URL, a fragment, `javascript:`, `data:`, `vbscript:` and `tel:` render as plain text. (src: frontend/src/lib/markdownComponents.tsx#renderLink) (src: frontend/src/lib/markdownAllowList.ts#safeUrl) (test: frontend/src/components/TicketText.xss.test.tsx#"links open in a new tab with a restrictive rel")
16. A `mailto:` link must name only real addresses and carry no query. A `;`, a quote, a `%`, a space or a control character in the address refuses the link. (src: frontend/src/lib/markdownAllowList.ts#mailtoAddresses)
17. Invisible and direction-changing characters are removed from link text and from the host shown after a link. The host label is shown in its `xn--` form when it is a look-alike. (src: frontend/src/lib/markdownAllowList.ts#INVISIBLE) (src: frontend/src/lib/markdownCore.ts#stripInvisibleInLinks) (test: frontend/src/components/TicketText.spoofing.test.tsx#"is removed from link text")
18. Code in a fence is highlighted only for the 13 languages in `CODE_LANGUAGES`, by lowlight, and the output is elements, never an HTML string. A fence with no language or an unknown one is not guessed at. The class on a code element must match a closed pattern. (src: frontend/src/lib/markdownCore.ts#highlightFences) (src: frontend/src/lib/markdownAllowList.ts#CODE_LANGUAGES) (test: frontend/src/lib/markdownAllowList.test.ts#"highlighting yields hljs-* spans and keeps only the language class on code")
19. A link's visible text is shown with its real host after it, unless the text is exactly the URL. The text counts as exactly the URL only when it is printable ASCII and the URL has no `user:password@` part. Bare URLs and `www.` addresses are linked only where the text is rendered as Markdown: in a Markdown post, or in a plain post whose reader chose **Show formatted**. (src: frontend/src/lib/markdownComponents.tsx#describeTarget) (test: frontend/src/components/TicketText.test.tsx#"shows the real host next to a link whose text hides it")
20. Text longer than 50,000 UTF-16 code units is never formatted. The page checks `text.length`, which counts UTF-16 code units, not characters. (src: frontend/src/lib/markdownLimits.ts#MAX_FORMATTED_CHARS) (src: frontend/src/lib/markdownRunner.ts#formatMarkdown) (test: frontend/src/components/TicketText.hardening.test.tsx#"over 50,000 characters starts collapsed; asked for in full it is plain text with the reason, and toggles")
21. Text is refused as too complex, with no parse, when it has more than 4,000 delimiter runs, more than 3,000 opening square brackets (`[`), or a block nesting deeper than 20. Only `[` counts toward the bracket limit; `]` does not. A delimiter run starts at a delimiter (`*`, `_`, `~`, `[`, `]`, `!`, backtick or `<`) that differs from the character before it. The nesting count is per line: each leading `>` adds one, and so does each `-`, `*` or `+` followed by a space or tab, and each one to nine digits followed by `.` or `)` and a space or tab; spaces and tabs may come between them. The count stops once it passes 20. (src: frontend/src/lib/markdownLimits.ts#isTooComplexToFormat) (src: frontend/src/lib/markdownLimits.ts#MAX_DELIMITER_RUNS) (src: frontend/src/lib/markdownLimits.ts#MAX_CONTAINER_DEPTH) (src: frontend/src/lib/markdownLimits.ts#MAX_OPEN_BRACKETS). No test pins these numbers in this note.
22. Text is refused as too complex when the tables of one post, added together, have more than 5,000 cells. A table's columns are the larger of its alignment row and its first row, and its rows include the header; its cells are columns times rows. The count runs in the worker, so the reason is `complex`. (src: frontend/src/lib/markdownCore.ts#limitTables) (src: frontend/src/lib/markdownCore.ts#MAX_TABLE_CELLS) (test: frontend/src/components/TicketText.hardening.test.tsx#"a table with too many cells is shown as plain text")
23. A parse result with more than 40,000 elements and text nodes is refused as too complex. The count is made in the worker when the tree is finished. (src: frontend/src/lib/markdownCore.ts#finalize) (src: frontend/src/lib/markdownCore.ts#MAX_NODES) Tested by `frontend/src/lib/markdownNodeLimit.test.ts`.
24. Parsing runs in a Web Worker under a wall-clock budget of 3,000 ms. One shared worker runs one job at a time. The budget starts when a job is posted to a ready worker, not when the worker is created. Past it, the job is answered `timeout`, the worker is terminated, and the next post starts a fresh one. A worker that fails after it said ready answers `error`. A refusal from the table or node limit answers `complex`. (src: frontend/src/lib/markdownBackend.ts#BUDGET_MS) (src: frontend/src/lib/markdownBackend.ts#runFormat) A browser test holds that a job which does not answer is shown as written, its worker terminated and the next post formatted, and another that a worker 1.2 s slow still formats a post at the length limit; neither asserts the figure 3,000. (test: frontend/e2e/markdown-dos.spec.ts#"a post that overruns the time budget is shown as written, its worker is terminated, and the next post formats") (test: frontend/e2e/markdown-dos.spec.ts#"a post at the length limit on a slow machine is still formatted, not called too complex")
25. A worker that does not answer its ready message within 10,000 ms counts as unavailable, and so does one that fails before it says ready. Every post waiting for such a worker is answered `unavailable`, and the next post tries a new worker. (src: frontend/src/lib/markdownBackend.ts#STARTUP_MS) No test pins this number in this note.
26. A post that cannot be formatted is shown as written, with the note "Shown as plain text: <reason>.". The reasons are "too long to format" (`long`, over 50,000 UTF-16 code units), "too complex to format" (`complex`, from the up-front limits or the worker, and also for a `timeout` or an `error`), "formatting unavailable" (`unavailable`), and "this page already shows a lot of formatted text" (`budget`, Rule 35). The post's toggle stays available. (src: frontend/src/components/TicketText.tsx#NOTES) (test: frontend/src/components/TicketText.xss.test.tsx#"is shown as plain text with a note, not parsed") (test: frontend/src/components/TicketText.hardening.test.tsx#"over 50,000 characters starts collapsed; asked for in full it is plain text with the reason, and toggles")
27. The result of a parse is kept for 20 posts, keyed by the text, and the oldest is dropped first. A `long` refusal and an up-front `complex` refusal (Rules 20 and 21) are never kept: both are decided before the cache is read or written. A tree from the worker, and a `complex` refusal from the worker, are kept. A timeout, an error or an unavailable worker is not kept, so the next view tries again. (src: frontend/src/lib/markdownRunner.ts#formatMarkdown) (test: frontend/src/lib/markdownRunner.test.ts#"keeps at most 20 results") (test: frontend/src/lib/markdownRunner.test.ts#"does remember a refusal that will not change")
28. A post over 50,000 UTF-16 code units (`text.length`) is shown collapsed: its first 5,000 code units, one fewer when the last would split a surrogate pair. A note says "Showing the first N of M characters. This is only part of the post: copying here copies only that part.", where N and M are the start's and the whole post's character counts, an emoji counting as one. The button reads "Show full text (SIZE)", where SIZE is the UTF-8 size: whole kilobytes, at least 1 KB, or one-decimal megabytes from 1,000,000 bytes. Expanded, the button reads "Show only the start", and the whole post is shown in one block as stored. A plain post stays plain. A Markdown post is shown as written with the `long` reason, because it is over the limit: it is never formatted. (src: frontend/src/components/TicketText.tsx#TicketText) (src: frontend/src/components/TicketText.tsx#startOf) (test: frontend/src/components/TicketText.collapse.test.tsx#"expands to the whole text in one block, exactly as stored") (test: frontend/src/components/TicketText.collapse.test.tsx#"counts real characters in the note, not UTF-16 units")
29. Plain text longer than 5,000 UTF-16 code units (`text.length`) is laid out lazily: only when it nears the screen, and until then its height is estimated from its rows at the box's own width. (src: frontend/src/components/TicketText.tsx#LAZY_LAYOUT_CHARS) (test: frontend/src/components/TicketText.lazyLayout.test.tsx#"a long plain post is marked for lazy layout")
30. A search excerpt is plain text. It is split around the matched words and shown with those words highlighted, so Markdown markers in it show as typed. It never names its author. (src: frontend/src/components/ticket/ReplyMatch.tsx#ReplyMatchLine)
31. The subject of a ticket is shown as plain text in every list and on the ticket page. It is not formatted. (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage)
32. The server stores the text as sent, after the free-text checks: valid UTF-8 and no NUL character. The subject is trimmed, the description is not. The server does not render Markdown. (src: backend/internal/domain/ticket/service.go#CheckFreeText) (src: backend/internal/domain/ticket/service.go#Service.create)
33. The email for a ticket or reply carries no ticket text. It names the tracking number and links to the ticket. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (src: backend/internal/server/notify/email.go#EmailDispatcher.sendMessageWith) Every mail to a copy recipient carries `Auto-Submitted: auto-generated` and ends with a notice line saying why the address receives it and how to stop. The requester's own notice that a copy was added (`ticket_cc_added_notice`) is not a copy's mail and carries neither. None of them carries ticket text (see [[copy-recipients]]). For a copy at the read tier, the copy notice's contact sentence reads "visit" the site instead of "reply on the ticket through that link, or visit", and the mail also carries the fixed line "You can read the conversation through the link above." (`ccReadOnlyNotice`) just before that notice, which still ends the mail. Neither is ticket text. (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (src: backend/internal/server/notify/cc_mail.go#isCopyMail) (src: backend/internal/server/notify/cc_mail.go#ccNotice)
34. A chat message (Slack, Teams and Discord) is built from a fixed header (`[tracking number] headline`), the subject when the event's layout says so, the layout's lines (classification, holder, priority, status, changes, reply: the fields in `notification.MessageField`, in the layout's order, a field with nothing to say being no line at all) and the ticket link. An event with no stored layout (`hook.MessageLayouts`) uses `DefaultLayout`, which is the message as it was before layouts: subject, then on `ticket.created` the classification and holder lines for Slack and Teams only (Discord never had them), then the changes line, then the reply on the events that can announce one. Every line is escaped for its renderer: Discord and Teams through `escapeChatMarkdown`, Slack through `slackEscape`, and Slack and Discord quote every line of a reply whichever line-break character ends it, so a reporter's subject, an administrator's category or group name, and a reply read as text and cannot become a masked link. The reply line is the public reply text only: it is empty for an internal note and for a hook that does not subscribe to `ticket.replied`, and it is cut to 1,000 characters (`truncateRunes`). Slack and Discord show it as a quoted block, Teams as a plain block. (src: backend/internal/server/notify/format.go#summarize) (src: backend/internal/server/notify/format.go#summary.lines) (src: backend/internal/server/notify/layout.go#DefaultLayout) (src: backend/internal/server/notify/format.go#escapeChatMarkdown) (src: backend/internal/server/notify/format_slack.go#slackEscape) (src: backend/internal/server/notify/format_slack.go#renderSlack) (src: backend/internal/server/notify/format_discord.go#renderDiscord) (src: backend/internal/server/notify/format_teams.go#renderTeams) (src: backend/internal/domain/notification/message_layout.go#MessageLayout) (test: backend/internal/server/notify/layout_test.go#TestRender_LayoutDrivesLinesAndOrder) (test: backend/internal/server/notify/layout_test.go#TestDefaultLayout_ReproducesToday)
35. One page holds at most 300,000 elements and text nodes of formatted posts in total. A post reserves its node count when it is formatted and gives it back when it leaves the page or its text changes. A post whose count does not fit stays as written, with the `budget` reason. (src: frontend/src/lib/pageBudget.ts#pageBudget) (src: frontend/src/components/TicketText.tsx#FullText) (test: frontend/src/components/TicketText.page.test.tsx#"shows posts over the budget as plain text with a note, and gives the share back when they go")
36. A post is formatted only once it is near the screen: within 1,500 px above or below the nearest scrolling ancestor, which is the observer's root. Once a post has been near, it stays near. Where there is no IntersectionObserver, every post counts as near. A plain post is never observed until its reader asks for **Show formatted**. (src: frontend/src/components/TicketText.tsx#useNearScreen) (test: frontend/src/components/TicketText.page.test.tsx#"a plain post is never observed or formatted")
37. Every post that is not blank has one toggle button with `aria-pressed`. On a Markdown post it reads **Plain text** and shows the stored source; on a plain post it reads **Show formatted** and shows the same text through the same renderer. The toggle stores nothing and sends nothing. No toggle is shown for a blank post. A collapsed post has its own collapse button, and its toggle appears once it is expanded. (src: frontend/src/components/TicketText.tsx#FullText) (test: frontend/src/components/TicketText.test.tsx#"is off by default, then shows the rendered form, and back") (test: frontend/src/components/TicketText.test.tsx#"the toggle does not submit a surrounding form")
38. A link to one of the help desk's own attachment routes is not a link. It is shown as its text, followed by "(attachment: open it from the attachments list)". A link matches when its host is this site's host (scheme, port, letter case and a trailing dot ignored), and its path, decoded once, lower-cased, split on slashes and backslashes with empty segments and `;` parameters dropped, starts with `api` and has a later segment `attachment` or `attachments`. This keeps attachments download-only (see [[adr-0004-attachments-download-only]]). (src: frontend/src/lib/markdownComponents.tsx#isOwnAttachmentRoute) (test: frontend/src/components/TicketText.hardening.test.tsx#"a bare attachment URL is not linked either")
39. The Markdown pipeline runs in this order: `remark-parse`, `remark-gfm`, raw HTML to text, the table limit, `remark-rehype`, images to links, invisible characters in links, highlighting, `rehype-sanitize`, and then the final pass (unwrap any element not on the allow list, drop an unsafe `href`, remove positions, count nodes). The page checks the tree again with `renderHast`, which runs `assertAllowed`, inside an error boundary for each post that falls back to the stored source. (src: frontend/src/lib/markdownCore.ts#markdownToHast) (src: frontend/src/lib/markdownCore.ts#finalize) (src: frontend/src/lib/markdownComponents.tsx#renderHast) (src: frontend/src/components/TicketText.tsx#FallbackToSource)
40. A restricted session (a sign-in that finished its first step, on an account that holds a second factor, where the session did not prove the factor the account holds now: it verified none, or the TOTP or passkey it used has since been replaced or removed; an SSO sign-in and a sign-in still owing its second step are never restricted, `auth.Restricted`) is refused every signed-in route in the REST table below, and every MCP tool, with `403 mfa_cleanup_required` before the checks in rules 1 to 39 run. The cleanup gate sits ahead of routing in `Server.buildRouter`, and ahead of the MCP tools in `Server.ProtectMCP`. The guest routes `POST /api/v1/guest/tickets` and `POST /api/v1/guest/replies` are on the cleanup allow list, so the gate admits them without acting on the session. A guest create takes no token: it is public and answered as the anonymous guest form, only while guest submission is on. A guest reply is behind the guest token's write lookup (`GuestAuth` with `resolveGuestTokenForWrite`), which decides it. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession)

## Edge cases

1. A plain post containing `*stars*` is shown as written by default. Its **Show formatted** button shows the same text through the same renderer, and nothing is stored (Rule 37). (test: frontend/src/components/TicketText.xss.test.tsx#"a plain post is never rendered: no links, no elements, even for Markdown text") (test: frontend/src/components/TicketText.test.tsx#"is off by default, then shows the rendered form, and back")
2. Raw HTML in a Markdown post, such as `<server01>` or `<b>x</b>`, shows as the characters, with no element created. (test: frontend/src/lib/markdownAllowList.test.ts#"<server01> and <b>x</b> survive as text: the raw-to-text step runs before sanitize")
3. A code fence whose info string tries to set an attribute gets no attribute. (test: frontend/src/components/TicketText.xss.test.tsx#"a code fence info string cannot set attributes")
4. A link to `javascript:` is shown as its text, not as a link. (test: frontend/src/components/TicketText.xss.test.tsx#"the link refused by the allow-list is shown as its text, not as a link")
5. An image with a hostile `src` is not a link at all. (test: frontend/src/components/TicketText.xss.test.tsx#"an image with a hostile src is not a link at all")
6. A look-alike international domain shows in its `xn--` form. (test: frontend/src/components/TicketText.test.tsx#"shows a look-alike domain in its xn-- spelling")
7. A fullwidth dot in an address is shown as the dot it looks like. (test: frontend/src/components/TicketText.hardening.test.tsx#"treat a fullwidth dot as the dot it looks like")
8. A post of 50,000 UTF-16 code units of hard breaks is formatted, and it is the slowest text the length limit admits. The budget is wall-clock, so it leaves room for a slow machine. (src: frontend/src/lib/markdownBackend.ts#BUDGET_MS) No test pins the timing in this note.
9. A post exactly at 50,000 UTF-16 code units is still formatted. (test: frontend/src/components/TicketText.hardening.test.tsx#"exactly at the limit is still formatted")
10. A reply of exactly 50,000 bytes is accepted, and one byte more is refused. A reply of 16,667 three-byte characters (50,001 bytes) is refused. (test: backend/internal/domain/ticket/reply_length_test.go#TestAddReply_LengthLimit)
11. A guest reply over the limit is not sent, and the form says so. (test: frontend/src/pages/guest-reply-limit.test.tsx#"will not send one over, and says so")
12. A Markdown post over 50,000 UTF-16 code units that its reader expands gets its whole text as written, with the `long` reason. It is never formatted. (test: frontend/src/components/TicketText.hardening.test.tsx#"over 50,000 characters starts collapsed; asked for in full it is plain text with the reason, and toggles")
13. A post over the collapse limit that was stored before 1.3.0 can be up to a megabyte. It is shown collapsed. (spec: DESIGN.md, section "Ticket text formatting") The boundary is pinned by a test: a post at the limit is not collapsed. (test: frontend/src/components/TicketText.collapse.test.tsx#"a post at the limit is not collapsed")
14. The toggle between formatted and plain does not submit a surrounding form. (test: frontend/src/components/TicketText.test.tsx#"the toggle does not submit a surrounding form")
15. A link to one of the help desk's own attachment routes is shown as its text with the attachment note, and not as a link (Rule 38). (test: frontend/src/components/TicketText.hardening.test.tsx#"a bare attachment URL is not linked either")

> [!question] The DESIGN.md text says "over 50,000 characters" and "counting real characters, an emoji as one" for the collapse note. The code uses UTF-16 code units (`text.length`) for every page threshold: the formatting limit, the collapse, the 5,000 code unit start and the lazy layout. Only the collapse note's own count is in characters, so an emoji counts as two in each threshold. The 50,000-byte limit on the server is a different check and is in bytes. Confirm which unit the spec means for the page thresholds.

> [!question] The DESIGN.md text describes the timeout reason as "too complex to format". The code maps the timeout and error reasons to that same words. This matches the spec; it is noted because a rebuilder may expect a separate message.

## Flows

A post is shown. The page decides whether to format it before any worker is started, and a worker is started only when the post is near the screen.

```mermaid
stateDiagram-v2
    [*] --> Collapsed: text over 50,000 UTF-16 code units
    [*] --> AsWritten: plain, or Markdown not yet near the screen
    Collapsed --> AsWritten: Show full text (over the limit, so never formatted)
    AsWritten --> Formatting: near the screen, within the up-front limits, Markdown or Show formatted chosen
    AsWritten --> Refused: over 50,000 code units (long), or delimiter, bracket or depth limit (complex)
    Formatting --> Formatted: worker returns a tree within 3,000 ms and the page budget has room
    Formatting --> Refused: worker refuses a table or node limit (complex, remembered)
    Formatting --> Refused: timeout or error (too complex, not remembered)
    Formatting --> Refused: worker unavailable (formatting unavailable, not remembered)
    Formatting --> Refused: page budget full (budget)
    Formatted --> AsWritten: Plain text or Show formatted toggle
    Refused --> AsWritten: reason shown, toggle stays
```

Caption: the states of one post on the page, and the edges between them. A refused post is shown as written with its reason. Only a `long` or up-front `complex` refusal and a worker `complex` refusal are remembered (Rule 27). (src: frontend/src/components/TicketText.tsx#TicketText) (src: frontend/src/lib/markdownRunner.ts#formatMarkdown) (src: frontend/src/lib/markdownBackend.ts#WorkerClient)

A reply's size is checked on the server before anything is written. The Markdown is parsed only on the page.

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Format field |
|---|---|---|---|
| POST | `/api/v1/tickets` | `createTicket` | `format` on the body: `plain` (default) or `markdown`. |
| POST | `/api/v1/tickets/{id}/replies` | `addReply` | `format` on the body: `plain` (default) or `markdown`. |
| POST | `/api/v1/guest/tickets` | `guestCreateTicket` | `format` on the body, as above. |
| POST | `/api/v1/guest/replies` | `guestAddReply` | `format` on the body, as above. |

Each response carries `description_format` or `body_format` on every ticket and reply object, including the requester and guest shapes (src: backend/internal/domain/ticket/requester_view.go#requesterReplyKeys) (src: backend/internal/domain/ticket/requester_view.go#guestReply). Requester and guest views both carry the format field, so the page knows how to show the text.

### MCP tools

| Tool | REST twin | Format argument |
|---|---|---|
| `create_ticket` | `POST /api/v1/tickets` | `format`, default `markdown`. |
| `add_reply` | `POST /api/v1/tickets/{id}/replies` | `format`, default `markdown`. |

### UI

- `frontend/src/components/TicketText.tsx`: the one component that shows a description or reply. Used by `frontend/src/pages/TicketDetailPage.tsx` and `frontend/src/pages/GuestTicketViewPage.tsx`.
- `frontend/src/lib/markdown*.ts` and `frontend/src/lib/markdownComponents.tsx`: the pipeline (see Rules).
- `frontend/src/components/ticket/ReplyMatch.tsx`: the search excerpt, plain text.
- `frontend/src/components/editor/MarkdownEditor.tsx`: the editor for writing a Markdown post. Its Milkdown view is built to match the same allow list (`frontend/src/components/editor/editorCore.ts`), and a plain textarea is shown when the editor fails to load or the writer chooses plain. This note does not give the editor's rules.

See [[markdown-pipeline]] and [[ui-components]] for the code map.

![Work log composer with a reply in bold, inline code and a bullet list, and the internal note and send email options](../../assets/screenshots/29-reply-markdown-editor.png)

*Screen: reply editor, signed in as Jordan Blake (staff), extras seed. Shot 29-reply-markdown-editor.png, captured at 7ca7e671078d.*

![Ticket description and reply rendered with formatting, including bold text, inline code and a numbered list](../../assets/screenshots/30-ticket-show-formatted.png)

*Screen: ticket with formatted text, signed in as Jordan Blake (staff), extras seed. Shot 30-ticket-show-formatted.png, captured at 7ca7e671078d.*

## Configuration

No settings key and no environment variable changes this behaviour. The limits are constants in the code, listed under Rules.

## Events and audit

No event or audit entry is written for formatting. A reply write records its own audit entry under the reply rules ([[ticket-lifecycle]]).

## Security notes

- Three independent controls stop script in a post. The first is the renderer, which builds elements from its own component map only. The second is `rehype-sanitize` with the same allow list, run last. The third is the content security policy, which is not the guarantee on its own ([[headers-and-csp]]).
- The link rules stop `javascript:`, `data:`, `vbscript:` and `tel:` links. A link's destination is shown beside it, so a reader can see where it goes.
- Images are never fetched. A tracking pixel is not possible through a post.
- Parse time is bounded by counting risky input before parsing, by a 3,000 ms worker budget, by the table and node limits, by the page budget of Rule 35, and by the near-screen rule of Rule 36. A post that trips a limit is shown as text, so one post cannot freeze the page of the staff member who opens it.
- A requester never gets an internal note, so the search excerpt shown to them is only ever public text (see [[requester-view-and-visibility]]).
- A chat message escapes Markdown control characters for Discord and Teams, so a reporter's subject cannot become a masked link there. Slack uses its own escaping. The lines a layout can add carry no person's address, note text, description, custom field value or guest link: the set of fields is fixed in code (`MessageField`), and the reply line is the public reply only.
- The XSS guarantees are pinned by the tests named under Rules 11 to 17.

## Tests that pin it

- `backend/internal/domain/ticket/text_format_test.go#TestParseTextFormat`: only `plain` and `markdown` are valid.
- `backend/internal/domain/ticket/text_format_test.go#TestCreate_StoresTheFormatItWasGiven`: the stored format is the one given.
- `backend/internal/domain/ticket/reply_length_test.go#TestAddReply_LengthLimit`: the reply limit in bytes, exact and one over, nothing written when refused.
- `backend/internal/server/text_format_test.go#TestReplyLength_EveryWayIn`: the reply limit on every route that writes a reply.
- `backend/internal/server/text_format_test.go#TestTextFormatDefault_PerSurface`: the default format per surface.
- `frontend/src/lib/markdownAllowList.test.ts#"the sanitize schema, the renderer and the constant name the same elements"`: the three derived lists agree with the allow list.
- `frontend/src/lib/markdownAllowList.test.ts#"a fixture using every construct renders exactly the allowed set of tags"`: the renderer produces only allowed elements.
- `frontend/src/components/TicketText.xss.test.tsx#"a plain post is never rendered: no links, no elements, even for Markdown text"`: plain text is never parsed.
- `frontend/src/components/TicketText.spoofing.test.tsx#"the host label is forced left-to-right and is isolated from the text around it"`: the host label cannot be reordered by the text around it.
- `frontend/src/components/TicketText.hardening.test.tsx#"a table with too many cells is shown as plain text"`: the table limit.
- `frontend/src/components/TicketText.collapse.test.tsx#"expands to the whole text in one block, exactly as stored"`: the full text is one block and copies exactly.
- `frontend/src/lib/markdownRunner.test.ts#"keeps at most 20 results"`: the result cache size.

## Rebuild checklist

- [ ] C1 tables listed and linked: `tickets`, `ticket_replies` ([[data-tickets]]).
- [ ] C2 routes listed with operationId: see the REST table.
- [ ] C3 MCP twins listed: see the MCP table.
- [ ] C4 settings and environment variables: none read.
- [ ] C5 rules and edge cases numbered and cited: Rules 1 to 40, Edge cases 1 to 15.
- [ ] C6 events and audit actions: none written here.
- [ ] C7 UI components named by path: see UI.
- [ ] C8 pinning tests named: see Tests that pin it.
- [ ] C9 related ADRs linked: none. [[adr-0022-replies-append-only]] governs the reply records that carry the format.
- [ ] C10 open questions flagged: two question callouts above.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: 50,000-byte server limit for descriptions and replies; 50,000 UTF-16 code unit limit on the page; the allow list in Rule 12; the 3,000 ms budget; the 5,000 cell, 4,000 run, 3,000 opening-bracket, 20 depth and 40,000 node limits; the 300,000 node page budget; the collapse at 50,000 code units with a 5,000 code unit start; the lazy layout at 5,000 code units.

## Open questions

> [!question] Which unit does the spec mean for the page's 50,000-character formatting limit? The code uses UTF-16 code units (see the question callout above).

> [!question] Rules 21, 23 and 25 give numbers that no test pins in this note. They come from the code and from the comments in it.

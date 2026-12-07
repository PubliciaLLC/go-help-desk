---
title: XSS and untrusted content review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# XSS and untrusted content review

Accuracy review of [[xss-and-content]] at the pinned commit. Reviewer: Fable. Zero-tolerance note: all 22 rules, the six edge cases, the diagram and the security notes were traced to the code. The note was not edited.

## Summary verdict

**FAIL.** 30 claims checked: 26 true, 1 wrong, 3 imprecise, 0 unverifiable. One wrong claim in a zero-tolerance note fails it. Rule 1 says only Markdown-format text is formatted and a plain post never has links or elements; the code and DESIGN.md give every plain post a **Show formatted** button that sends it through the same parser and renderer. Everything the writer marked as risky is right: the 26 elements, the 13 languages, the attachment-route rule (rule 10) and the 18 MCP keys (rule 18) all match the code exactly.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Rule 1: "Only text whose stored format is Markdown is formatted; a plain post is shown as one pre-wrapped paragraph with no links and no elements, even when it contains Markdown syntax" | WRONG | `frontend/src/components/TicketText.tsx#TicketText` (inner `FullText`): `wantsRendered = (format === 'markdown') !== flipped`, and the button reads `Show formatted` for a plain post. DESIGN.md "Ticket text formatting", "Reader toggles": "Every plain post has **Show formatted**, which shows the same text through the same strict renderer." `frontend/src/components/TicketText.test.tsx#"\"Show formatted\" is off by default, then shows the rendered form, and back"`. The cited test renders without clicking, so it pins the default only | see fix F1 |
| 2 | Rule 2: 26 elements, as listed | TRUE | `markdownAllowList.ts#MARKDOWN_ALLOW_LIST`: recounted by hand, 26 keys, the same names | none |
| 3 | Rule 2: attributes `start` on `ol`, `href` on `a`, `className` on `code` and `span`; 13 languages; `hljs-<letters or _>` | TRUE | the constant; `CODE_LANGUAGES` has 13 entries; `HLJS_CLASS = /^hljs-[a-z_]+$/` (lower-case letters) | none |
| 4 | Rule 2: schema, component map and editor schema "are derived from it" | IMPRECISE (minor) | The sanitiser schema and the editor's node list are computed from the constant. `markdownComponents` is written by hand and held to the constant by the test | "derived from it or, for the component map, held to it by a test" |
| 5 | Rule 3: pipeline order | TRUE | `markdownCore.ts` `processor`: parse, GFM, `htmlToText`, `limitTables`, remark-rehype, `imagesToLinks`, `stripInvisibleInLinks`, `highlightFences`, sanitize; then `finalize` | none |
| 6 | Rule 3: `clobber` empty, `script` and `style` stripped | TRUE | `markdownSanitizeSchema` | none |
| 7 | Rule 4: raw HTML becomes text | TRUE | `htmlToText` | none |
| 8 | Rule 5: image becomes `[image: <alt>]` link; text inside a link | TRUE | `imagesToLinks` (also text when the image has no `src`) | none |
| 9 | Rule 6: `safeUrl` and the mailto refusals | TRUE | `safeUrl`, `mailtoAddresses`. The note omits two refusals: an address with no local part, and a second `@` in the local part | add them |
| 10 | Rule 7: final pass; 40,000 nodes | TRUE | `finalize`, `MAX_NODES = 40_000` | none |
| 11 | Rule 7: "a table over 5,000 cells (header width times rows) is refused" | IMPRECISE | `limitTables` keeps one counter for the whole post: `cells += columns * rows` across every table, refused when the sum passes 5,000. The width is the larger of the alignment row and the first row | see fix F2 |
| 12 | Rule 8: `renderHast` throws on unknown elements, node types and attributes | TRUE | `markdownComponents.tsx#renderHast` calls `assertAllowed` | none |
| 13 | Rule 9: `rel`, new tab, exact-destination rule, host label, invisible characters | TRUE | `renderLink`, `textIsExactDestination`, `describeTarget` (the label is `u.host`, so it includes a port) | none |
| 14 | Rule 10: own attachment route is not a link | TRUE | `isOwnAttachmentRoute`: host compared lower-cased without trailing dots, so scheme and port are ignored; path decoded once, lower-cased, split on runs of `/` or `\`, `;` parameters dropped; first segment `api` and any later segment `attachment` or `attachments`. The text is exactly "(attachment: open it from the attachments list)". DESIGN.md says the same | Note that a backslash also separates segments |
| 15 | Rule 11: fence info string cannot set attributes | TRUE | the `code` component keeps only a known `language-*` class | none |
| 16 | Rule 12: 50,000 UTF-16 units; 4,000 runs; 3,000 `[`; depth 20 | TRUE | `markdownLimits.ts`; `markdownRunner.ts#formatMarkdown` uses `text.length` | none |
| 17 | Rule 13: one shared worker, one job at a time, 3,000 ms from hand-off to a ready worker, 10 s to start, terminate on overrun | TRUE | `markdownBackend.ts` `WorkerClient`, `BUDGET_MS = 3000`, `STARTUP_MS = 10_000` | none |
| 18 | Rule 14: the ESLint bans and the test-file exemption | TRUE | `frontend/eslint.config.js`; CI runs `npm run lint` (`.github/workflows/ci.yml` line 69, at the pin and on `origin/v1.3.0-beta`) | The exemption is `**/*.test.{ts,tsx}` and `e2e/**/*.ts`; `e2e-csp/` is not exempt |
| 19 | Rule 15: head values escaped with `html.EscapeString` | TRUE | `handler_site_icon.go#shellHeadBlock` escapes the name, the home-screen name, the version and the colour. It rewrites the marked region of the head, not the whole `<head>` | "the marked region of the `<head>`" |
| 20 | Rule 16: octet-stream, attachment disposition, `403 not_downloadable`, `Vary` | TRUE | `handler_attachments.go#Server.handleDownloadAttachment` | none |
| 21 | Rule 17: one URL builder | TRUE | `frontend/src/api/tickets.ts#attachmentDownloadUrl`; the three tests exist under those titles | none |
| 22 | Rule 18: every string wrapped except at a key whose value passes its rule; `id`, `*_id` UUID; `*_at` RFC 3339 | TRUE | `untrusted.go#ruleFor`, `isUUID`, `isTime` (`time.RFC3339Nano`, which also parses plain RFC 3339) | none |
| 23 | Rule 18: the 18 listed keys | TRUE | `valueRules`: recounted, 18 keys, the same names as the note | none |
| 24 | Rule 18: keys never wrapped; empty string wrapped; one rewriter for every tool answer | TRUE | `wrapper.value`; `server.go#answer` is the only caller of `NewToolResultText` in non-test code | none |
| 25 | Rule 19: the eight keys always wrapped | TRUE | `TestUntrusted_StatusAndFormatAreNotStructural` lists the same eight | none |
| 26 | Rule 20: `errResult` not wrapped; instructions; "internal error" | TRUE | `server.go#errResult`, `#answer`; `envelope.go#instructions` | none |
| 27 | Rule 21: every tool, both roles | TRUE (read, not run) | `mcp_untrusted_test.go#TestMCPResultKeys_EveryStringIsWrappedOrStructural` | none |
| 28 | Rule 22: Slack escaping, Discord `allowed_mentions`, no internal note body | TRUE | `format_slack.go#slackEscape`, `format_discord.go#renderDiscord`; the note test covers Slack, Teams, Discord and JIRA | none |
| 29 | Security notes: nothing on the server sanitises Markdown | TRUE | no Markdown or HTML sanitising library in `backend/go.mod`; the only "sanitize" functions strip CR and LF from mail headers and subjects | none |
| 30 | Configuration: "None" | IMPRECISE (minor) | True of settings. The page budget of 300,000 nodes (`frontend/src/lib/pageBudget.ts#pageBudget`) and the 20-entry result cache are limits the note does not list | add them to rule 13 |

Edge cases 1 to 6: TRUE (`GHD-2026-000001\n` is in the wrapped list of the rules test; the hostile site name test asserts one `<script` tag).

## Diagram

Correct for a Markdown post. It is missing the two page-side gates that decide whether `formatMarkdown` is called at all: the post must be near the screen (`useNearScreen`, 1,500 px), and a formatted tree is shown only if the page budget accepts its nodes, else the refusal "budget". With fix F1 the first arrow's label should read "text (format markdown, or a plain post the reader asked to see formatted)".

## Gaps a rebuilder would have to guess

1. The reader toggles (F1).
2. The page budget and the near-screen rule (claim 30).
3. In the MCP rewriter, a string inside an array is judged under the array's key (`wrapper.value` passes `key` down), so `"x_ids": ["..."]` is held to the UUID rule.
4. All six heading levels render as one small `h4`.
5. Teams and JIRA escaping are not described; only that they carry no note body.
6. Text over 50,000 characters is shown collapsed to its first 5,000 with a "Show full text" button.

## Disagreement between DESIGN.md and the code

None found for this note. DESIGN.md and the code agree on the toggles; the note disagrees with both.

## Required fixes

- **F1 (rule 1, blocks the note).** Old: "Only text whose stored format is Markdown is formatted; a plain post is shown as one pre-wrapped paragraph with no links and no elements, even when it contains Markdown syntax." New: "By default only text whose stored format is Markdown is formatted; a plain post is shown as one pre-wrapped paragraph with no links and no elements, even when it contains Markdown syntax. The reader can switch either way: a Markdown post has a **Plain text** button and a plain post has **Show formatted**, which sends the same text through the same strict renderer and the same limits. So plain text is parser input too, and every rule below applies to it. Nothing is stored and nothing is sent to the server." Add `(test: frontend/src/components/TicketText.test.tsx#"\"Show formatted\" is off by default, then shows the rendered form, and back")`. Change the rebuild line "a plain post has no links" to "a plain post has no links until the reader asks for the formatted view".
- **F2 (rule 7).** Old: "a table over 5,000 cells (header width times rows) is refused before it is built". New: "a post whose tables together hold more than 5,000 cells (each table's width times its rows, the width being the wider of its alignment row and its first row) is refused before any table is built".
- **F3.** The minor wording fixes in claims 4, 9, 14, 18, 19 and 30.

## What I could not check

Frontend tests and the Playwright specs were read, not run. `TestMCPResultKeys_EveryStringIsWrappedOrStructural`, `TestShell_HostileNamesAreEscaped` and the attachment download tests need the database and were read, not run. The DB-free wrapper tests in `backend/internal/mcp` (`TestUntrusted*`, `TestJSONResult*`, `TestRewrite*`) were run and pass.

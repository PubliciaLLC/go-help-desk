---
title: XSS and untrusted content recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# XSS and untrusted content recheck review

Second-pass accuracy review of [[xss-and-content]] at the pinned commit, after the note failed the first review ([[xss-and-content-review]]). Reviewer: Fable. Zero-tolerance note. Every first-round finding was traced to the code again, and a new sample was drawn that is weighted to the text the fixer added. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 29 claims checked: 27 true, 0 wrong, 2 imprecise, 0 unverifiable. The first-round wrong claim (rule 1) is fixed and true. No rule, edge case or security note is wrong.

Both imprecise items are the same thing: the old rule 1 sentence survives in two short places outside the rules (the Concepts bullet and the last line of the rebuild checklist). Each is true of the default view only and now disagrees with the note's own rule 1. I grade them imprecise, not wrong, because rule 1 states the full behaviour two screens below and a rebuilder who reads the rules builds the right thing. A stricter reading would count the Concepts bullet as the first-round wrong claim left in place. The fix is two lines and is given below; it does not need a rewrite.

## First-round findings, re-verified

Paths are under `frontend/src/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| F1, rule 1: only Markdown text is formatted | WRONG | "By default only ... The reader can switch either way: a Markdown post has a **Plain text** button and a plain post has **Show formatted** ... the same strict renderer and the same limits ... Nothing is stored and nothing is sent to the server." | FIXED, TRUE | `components/TicketText.tsx` (inner `FullText`): `wantsRendered = (format === 'markdown') !== flipped`; the button text is `format === 'markdown' ? 'Plain text' : 'Show formatted'`; both paths call `formatMarkdown(text)`; `flipped` is component state only |
| F2, rule 7: table limit | IMPRECISE | one counter for the whole post, width the wider of the alignment row and the first row, refused before any table is built | FIXED, TRUE | `lib/markdownCore.ts` `limitTables`: `cells += columns * table.children.length` outside the visitor's per-table scope; `Math.max(table.align?.length ?? 0, table.children[0]?.children.length ?? 0)`; it runs before `remarkRehype` |
| Claim 4, rule 2: "derived from it" | IMPRECISE | sanitiser schema and editor schema derived; component map written by hand and held by a test | FIXED, TRUE | `lib/markdownAllowList.ts`: `markdownSanitizeSchema`, `EDITOR_NODES`, `EDITOR_MARKS` are computed from the constant; `lib/markdownComponents.tsx#markdownComponents` is a literal |
| Claim 9, rule 6: two mailto refusals missing | gap | added: no local part, a second `@` in the local part | FIXED, TRUE | `mailtoAddresses`: `if (at < 1 || local.includes('@')) return null` |
| Claim 14, rule 10: backslash as a separator | gap | "collapsing runs of `/` or `\` as separators" | FIXED, TRUE | `isOwnAttachmentRoute`: `.split(/[/\\]+/)` |
| Claim 18, rule 14: the exemption | gap | `**/*.test.{ts,tsx}` and `e2e/**/*.ts`; `e2e-csp/` not exempt | FIXED, TRUE | `frontend/eslint.config.js`, last block: those two globs, `'no-restricted-properties': 'off'` and nothing else |
| Claim 19, rule 15: whole `<head>` | wording | "the marked region of the `<head>`" | FIXED, TRUE | `backend/internal/server/handler_site_icon.go#shellHeadBlock` writes between `<!-- ghd:head -->` and `<!-- /ghd:head -->` |
| Claim 30, Configuration: limits not listed | IMPRECISE | page budget 300,000 and the 20-entry cache named in rule 13 and Configuration | FIXED, TRUE | `lib/pageBudget.ts`: `new PageBudget(300_000)`; `lib/markdownRunner.ts`: `MAX_CACHED = 20` |
| Diagram: first arrow | wording | "text (format markdown, or a plain post the reader asked to see formatted; only when near the screen)" | FIXED, TRUE | `FullText`: the effect returns early unless `wantsRendered && near` |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Rule 1: the plain view is one pre-wrapped paragraph | TRUE | `PlainText` renders one `<p>` with `whitespace-pre-wrap` |
| 2 | Rule 1: "the same limits" for a plain post shown formatted | TRUE | one `formatMarkdown` for both; the length, complexity, worker budget and page budget checks are inside it or after it, not keyed on the stored format |
| 3 | Rule 2: 26 elements | TRUE | recounted the keys of `MARKDOWN_ALLOW_LIST.elements`: 26 |
| 4 | Rule 2: 13 languages; `hljs-<letters or _>` | TRUE | `CODE_LANGUAGES` has 13 entries; `HLJS_CLASS = /^hljs-[a-z_]+$/` |
| 5 | Rule 6: the characters refused after one decode | TRUE | `/[\u0000-\u001f\u007f"\\;%\s]/` after one `decodeURIComponent`; a query is refused by `u.href.includes('?')` |
| 6 | Rule 6: a domain that is not a bare host | TRUE | the host is re-parsed as `http://<domain>` and refused with a path, query, fragment, userinfo or port |
| 7 | Rule 7: 40,000 nodes; unwrap, drop `href`, drop comments | TRUE | `finalize`, `MAX_NODES = 40_000` |
| 8 | Rule 9: the host label carries the port | TRUE | `describeTarget` returns `u.host` |
| 9 | Rule 9: the exact-destination rule | TRUE | `textIsExactDestination`: printable ASCII, no userinfo, equal to the `href`, or the bare `www.` form |
| 10 | Rule 10: same host whatever the scheme or port; one decode; lower-case; `;` parameters dropped; first segment `api` | TRUE | `isOwnAttachmentRoute`, `sameHost` (compares `hostname`) |
| 11 | Rule 12: 50,000 UTF-16 units, 4,000 runs, 3,000 `[`, depth 20 | TRUE | `lib/markdownLimits.ts`; `text.length` in `formatMarkdown` |
| 12 | Rule 13: near the screen, 1,500 px | TRUE | `useNearScreen`, `NEAR = '1500px 0px'`. Without `IntersectionObserver` (unit tests) every post counts as near; the note does not say so, and need not |
| 13 | Rule 13: a tree is shown only if the page budget accepts it; a refusal shows the text | TRUE | `pageBudget.reserve(result.nodes)`, else reason `budget`; the plain text is rendered whenever there is no tree |
| 14 | Rule 13: 3,000 ms, 10 s start | TRUE | `lib/markdownBackend.ts`: `BUDGET_MS = 3000`, `STARTUP_MS = 10_000` |
| 15 | Rule 14: the banned names | TRUE | `frontend/eslint.config.js`: the four `dangerously` selectors, `allowDangerousHtml`, the `rehype-raw` and `hast-util-raw` selectors and import patterns, the five properties |
| 16 | Rule 15: every value goes through `html.EscapeString` | TRUE | `shellHeadBlock`: name, home-screen name, icon version and background are escaped; the paths are constants |
| 17 | Rule 16: `octet-stream`, attachment disposition, `403 not_downloadable`, `Vary` | TRUE | `backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment`, lines 1402 to 1447 |
| 18 | Rule 18: a string inside an array is judged under the array's key | TRUE | `backend/internal/mcp/untrusted.go`, `wrapper.value`, the `'['` case calls `w.value(key, depth+1)` |
| 19 | Rule 18: 18 listed keys | TRUE | recounted the note's list (18) against `valueRules` |
| 20 | Rule 22: Slack escapes `&`, `<`, `>`; Discord sends `allowed_mentions` with an empty `parse` | TRUE | `notify/format_slack.go#slackEscape`; `notify/format_discord.go`: `AllowedMentions: discordAllowedMentions{Parse: []string{}}` |

## Imprecise items

| # | Location | Text | Why | Fix |
|---|---|---|---|---|
| I1 | Concepts, first bullet | "each stored text carries its format (`body_format`, `description_format`); only Markdown text is formatted." | True of the default view only. Rule 1 says a plain post is formatted when the reader presses **Show formatted** | Old: "only Markdown text is formatted." New: "by default only Markdown text is formatted; the reader can ask for the other view of either (rule 1)." |
| I2 | Rebuild checklist, last line | "a plain post has no links" | The first review's F1 asked for this line to change; it did not | Old: "a plain post has no links". New: "a plain post has no links until the reader asks for the formatted view" |

## Smaller points (no verdict change)

- Rule 1 cites the test as `#"is off by default, then shows the rendered form, and back"`. The test's title is `"Show formatted" is off by default, then shows the rendered form, and back`. The checker accepts the shortened form; the citation is the right test.
- `frontend/src/lib/pageBudget.ts` is described in rule 13 and Configuration and is not in `code_sources`.
- First-round gaps 4 to 6 are still open: all six heading levels render as one small `h4`; Teams and JIRA escaping are not described; text over 50,000 characters is shown collapsed to its first 5,000 with a "Show full text" button.

## Diagram

Correct, with the first arrow's new label. The page budget is not drawn; rule 13 states it.

## Required fixes

1. I1 and I2, old and new text above.

## What I could not check

Frontend unit tests and Playwright specs were read, not run. No database-backed Go test was run (another agent uses the shared database). The S1 multi-factor work is not merged and the note does not describe it. The note's one CI claim (`npm run lint` runs in CI) holds at the pin and on `origin/v1.3.0-beta` (`.github/workflows/ci.yml` line 69 at both).

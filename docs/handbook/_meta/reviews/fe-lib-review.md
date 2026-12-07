---
title: "Review: fe-lib"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: fe-lib

Accuracy review of [[fe-lib]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS WITH FIXES.**

The note is a table of constants, and every constant checked is right: both file counts, and 22 values across the limit, Markdown and storage modules. One sentence repeats a stale code comment as fact: that a reply has no length cap on the server. The server caps a reply at 50,000 bytes. The note must flag the disagreement, as the conventions require, and not pass the comment on.

Counts: 24 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No test was run. Numbers were recounted with `wc -l`, `find`, `ls` and `grep -c`. Constants read with `grep` from each module in `frontend/src/lib`; `publicPaths.ts`, `returnTo.ts` (`safeReturnPath`) and the head of `markdownRunner.ts` read in full. Compared with `backend/internal/domain/ticket/service.go` and `docs/DESIGN.md`, section "Ticket text formatting".

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 46 non-test modules | Responsibility | TRUE | `find lib -type f ! -name '*.test.*'`: 46 | none |
| 2 | 36 test modules | Responsibility | TRUE | 36 | none |
| 3 | `MAX_TEXT_BYTES` is 50,000, counted as UTF-8 bytes | Limits | TRUE | `50_000` | none |
| 4 | `TEXT_CAP` 255, `LONG_TEXT_CAP` 10,000 | Limits | TRUE | 255 and `10_000` | none |
| 5 | `CTI_DESCRIPTION_MAX` 500 | Limits | TRUE | 500 | none |
| 6 | Attachment size setting 1 to 100 MB, default 25 | Limits | TRUE | `ATTACHMENT_MAX_MB_MIN = 1`, `_MAX = 100`, `_DEFAULT = 25` | none |
| 7 | `DEFAULT_MAX_YEARS` 2; `NO_LIMIT` -1 | Limits | TRUE | 2 and -1 | none |
| 8 | `RETURN_TO_TTL_MS` is 15 minutes, in `sessionStorage` | Return path | TRUE | `15 * 60 * 1000`; `sessionStorage.setItem` | none |
| 9 | `safeReturnPath` accepts a path that starts with `/`, with no control characters and no other origin | Return path | TRUE | true and incomplete: it also refuses a result that starts with `//`, and refuses `/login` and anything under it in any letter case | none |
| 10 | `MAX_ALLOW_LIST` 50 | Return path | TRUE | 50 | none |
| 11 | Ten public paths, as listed | Return path | TRUE | `PUBLIC_PATHS` has exactly the ten, in the note's order; `isPublicPath` also admits anything under `/g/` | none |
| 12 | `DISMISS_PREFIX` is `ghd.notice-dismissed.` | Return path | TRUE | exact string | none |
| 13 | `MAX_FORMATTED_CHARS` 50,000; last 20 results cached | Markdown | TRUE | `50_000`; `MAX_CACHED = 20` | none |
| 14 | 4,000 delimiter runs, 3,000 open brackets, depth 20 | Markdown | TRUE | 4000, 3000, 20 | none |
| 15 | Worker budget 3,000 ms, start-up allowance 10 seconds | Markdown | TRUE | `BUDGET_MS = 3000`, `STARTUP_MS = 10_000` | none |
| 16 | `MAX_NODES` 40,000, `MAX_TABLE_CELLS` 5,000 | Markdown | TRUE | `40_000`, `5_000` | none |
| 17 | `markdownBackend.inthread.ts` is for tests only, because jsdom has no Worker | Markdown | TRUE | comment at lines 4 and 5 | none |
| 18 | `markdownCore.ts` builds its parser from `unified` and `lowlight` | Imports | TRUE | imports at lines 1 and 6 | none |
| 19 | "The comment on `markdownRunner.ts` says a reply has no length cap on the server, so the browser bounds the work itself (#443)." | Markdown | IMPRECISE | the comment says "a reply has no length cap" (it does not say "on the server"). At the pinned commit that is false: `ticket.MaxReplyLength` is 50,000 bytes and a longer reply is refused, and DESIGN.md, section "Ticket text formatting", says "Replies are limited to 50,000 bytes, and older longer posts are collapsed". The comment is stale. Posts stored before the cap can still be longer, which is why the budget still matters. The note repeats the comment without a question callout | see fix 1 |
| 20 | `DEFAULT_PER_ROW` is 80 | Other | TRUE | 80 | none |
| 21 | The snippet marks are U+0002 before and U+0003 after a matched word | Other | TRUE | `START = '\u0002'`; `STOP = '\u0003'` | none |
| 22 | `THEME_KEY` is `ghd.theme` | Appearance | TRUE | exact string | none |
| 23 | `lint-bans.test.ts` exists under `frontend/src` | Imports | TRUE | present | none |
| 24 | The eleven test files named exist | Tests | TRUE | all present | none |

## Gaps a rebuilder would have to guess

- What `classifyEntry` admits is not stated ("not read in full"). The redirect allow-list is a security control; the kinds of entry should be in the note or in the chapter it links.
- `markdownAllowList.ts`: the allowed elements and protocols are named as symbols and not listed. A rebuilder needs the lists; a link to [[text-formatting]] is enough if they are there.
- "Each module with a rule has a `.test.ts` next to it" was not checked module by module (46 modules, 36 tests).
- The two 50,000 limits are different units (bytes and UTF-16 code units). The note's open question says so; good.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

Sampled citations support their sentences.

## Open questions in the note

The one open question is real and useful.

## Required fixes

1. Markdown section, last paragraph (claim 19).

Old:

````text
The comment on `markdownRunner.ts` says a reply has no length cap on the server, so the browser bounds the work itself (#443).
````

New:

````text
The comment on `markdownRunner.ts` says "a reply has no length cap", so the browser bounds the work itself (#443).

> [!question] That comment is out of date. The server refuses a reply over 50,000 bytes (`ticket.MaxReplyLength`), and DESIGN.md, section "Ticket text formatting", says replies are limited to 50,000 bytes and older longer posts are collapsed. The budget still matters for posts stored before the cap. The comment and the server disagree; this note does not decide which to change.
````

## What could not be checked

No test was run. Most modules were checked by their constants only; the audit-wording, KPI, dashboard and hook modules were checked only as far as the checker resolves their cited symbols.

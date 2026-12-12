---
title: "Review: fe-components"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: fe-components

Accuracy review of [[fe-components]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS.**

Every number in the note was recounted and every one is right: 175 files, 56 at the top level, 18 of them non-test, eight subfolders with the stated counts, and 21 pages that render `Layout`. The three rules and the caller statements are true.

Counts: 17 claims checked, 0 wrong, 0 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No test was run. Numbers were recounted with `wc -l`, `find`, `ls` and `grep -c`. `find` over `frontend/src/components`; `grep` for `<Layout`, `ReauthDialog`, `RootShell`, `QuarantineBanner` and the Markdown runner; `frontend/src/App.tsx` and `router.tsx`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 175 files including tests | Responsibility | TRUE | `find components -type f`: 175 | none |
| 2 | 56 at the top level, 18 non-test | Responsibility | TRUE | 56 and 18 | none |
| 3 | Eight subfolders | Responsibility | TRUE | `admin`, `charts`, `dashboard`, `editor`, `reports`, `theme`, `ticket`, `ui` | none |
| 4 | `ticket/` 19 non-test files | Folders | TRUE | 19 | none |
| 5 | `admin/` 17 | Folders | TRUE | 17 | none |
| 6 | `charts/` 8 | Folders | TRUE | 8: four charts, `exportImage.ts`, `geometry.ts`, `tones.ts`, `index.ts` | none |
| 7 | `dashboard/` 3, `reports/` 3, `editor/` 3, `theme/` 3 | Folders | TRUE | 3 each, with the file names the note gives | none |
| 8 | `ui/` 9, the nine primitives named | Folders | TRUE | the nine names match | none |
| 9 | `QuarantineBanner` is in `AttachmentList.tsx` | Folders | TRUE | `export function QuarantineBanner` at line 173 | none |
| 10 | Rule 1: `RootShell` adds the appearance switch to pages with no sidebar | Rules | TRUE | router comment above `rootRoute`: "The shell adds the appearance switch to the pages that have no sidebar (#709)" | none |
| 11 | Rule 2: `ReauthDialog` is the dialog the API client opens | Rules | TRUE | `client.ts` calls `reauth.request()`; `App.tsx` renders `<ReauthDialog />` | none |
| 12 | Rule 3: `TicketText` uses the Markdown runner | Rules | TRUE | it is the only component that does: `grep` finds `TicketText.tsx` and the `lib` modules | none |
| 13 | `router.tsx` uses `RootShell` | Who calls it | TRUE | `createRootRoute({ component: RootShell })` | none |
| 14 | `Layout` is rendered in 21 non-test page files | Who calls it | TRUE | `grep -rln '<Layout' pages`, tests excluded: 21 | none |
| 15 | `App.tsx` renders `ReauthDialog` | Who calls it | TRUE | import at line 5, element at line 22 | none |
| 16 | The nine test files named exist | Tests | TRUE | all present | none |
| 17 | `frontend/components.json` and `frontend/eslint.config.js` exist | Folders, Imports | TRUE | both present | none |

## Gaps a rebuilder would have to guess

- The `ticket/` row names fifteen of nineteen files. Not named: `CtiDescription.tsx`, `PriorityControl.tsx`, `QuarantinedBadge.tsx`, `ReopenedBadge.tsx`.
- The note is a folder index. It states three rules. What each component must do is in the feature chapters, and the note says so in its open question. As a rebuild source it only tells a team where things are.
- "A component does not import a page" is stated as a rule and, by the note's own words, not checked by a tool and not measured.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

Sampled citations support their sentences.

## Open questions in the note

The one open question (no per-file table) is real.

## Required fixes

None.

## What could not be checked

No test was run. No component body was read; the review checked counts, names and the three rules.

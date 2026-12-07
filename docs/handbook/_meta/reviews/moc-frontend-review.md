---
title: "Review: moc-frontend"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: moc-frontend

Accuracy review of [[moc-frontend]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**PASS WITH FIXES.** 15 claims checked: 0 wrong, 1 imprecise, 0 unverifiable.

A map of content holds no rules, so the claims are its links, its one-line descriptions and its DESIGN.md references. All ten links resolve to written notes and all four headings exist. One description promises a topic its note does not cover, and the status is behind.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Links to ten notes, and the folder holds no other note (Notes) | TRUE | The ten files exist in `60-frontend/`; with this map that is all eleven files. | none |
| 2 | `frontend-architecture`: bootstrap, build helpers, embedding (Notes) | TRUE | Matches the note. | none |
| 3 | `routing-and-guards`: router, public paths, returnTo, redirect allow-list (Notes) | TRUE | Matches the note. | none |
| 4 | `api-client-and-data`: API client, error mapping, TanStack Query conventions (Notes) | TRUE | Matches the note. | none |
| 5 | `state-stores`: the auth and theme stores (Notes) | TRUE | True; the note also covers the re-authentication module and the six browser keys. | none |
| 6 | `theme-and-no-flash` (Notes) | TRUE | Matches the note. | none |
| 7 | `markdown-pipeline`: worker, allow-list, limits, in-thread fallback, CSP (Notes) | IMPRECISE | The note does not describe the in-thread backend (`markdownBackend.inthread.ts`, used by the unit tests through an alias in `vite.config.ts`). See [[markdown-pipeline-review]]. | Add the in-thread backend to the note, or drop it from this line. |
| 8 | `settings-shell-and-drafts`: shell, drafts, leave guard (Notes) | TRUE | Matches the note. | none |
| 9 | `ui-components`: shadcn/ui, shared components, charts (Notes) | TRUE | Matches the note. | none |
| 10 | `small-screens` and `accessibility` (Notes) | TRUE | Match the notes. | none |
| 11 | DESIGN.md has a section "Small screens" | TRUE | Heading at level 3. | none |
| 12 | DESIGN.md has a section "Appearance (dark mode) (#709, 1.3.0)" | TRUE | Heading at level 3, exact text. | none |
| 13 | DESIGN.md has a section "Settings pages under System (#674)" | TRUE | Heading at level 3, exact text. | none |
| 14 | DESIGN.md has a section "Ticket text formatting" | TRUE | Heading at level 3. | none |
| 15 | "notes not yet written are `planned`" in the inventory (introduction) | TRUE | The inventory lists all ten as `draft`; none is planned any more. The map itself is still `planned` there and in its frontmatter. | none |

## Gaps a rebuilder would have to guess

- The area checklist for the frontend asks that every top-level `frontend/src/` folder has a code-map note. The folders are `api`, `assets`, `components`, `hooks`, `lib`, `pages`, `store`, `styles`, `test`; notes exist for api, components, lib, pages, pages/admin and store. `fe-hooks` and `fe-misc` are decided and not written. The map could link the code-map notes so the reader finds them.
- The map does not point to the feature chapters that own the same screens (appearance, text formatting, settings), which is where the server side of each lives.

## Diagram check

No diagram.

## Required fixes

1. Set `status: draft` in the frontmatter and in the inventory row: every note it lists is written.
2. Settle the `in-thread fallback` wording with [[markdown-pipeline]] (claim 7).

## Not checked

- The one-line descriptions were compared with each note's introduction and scope, not with every rule.

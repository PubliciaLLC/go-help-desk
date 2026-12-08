---
title: "Review: fe-pages-admin"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: fe-pages-admin

Accuracy review of [[fe-pages-admin]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**FAIL.**

The file lists and both counts are right. Two statements are not: "each page has a test beside it" (three pages have none anywhere), and "each route has `requireAdmin`" (the two redirect routes have none; the page they land on has it). Two defects in 14 sampled claims is over the 10% line. The note is also the thinnest in this set: it says of four of the five shared settings helpers that their bodies were not read.

Counts: 14 claims checked, 1 wrong, 1 imprecise, 1 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No test was run. Numbers were recounted with `wc -l`, `find`, `ls` and `grep -c`. `ls` and `find` over `frontend/src/pages/admin`; `grep` for the page names across `frontend/src` and `frontend/e2e`; `frontend/src/router.tsx`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Fifteen non-test files at the top level, as listed | Files | TRUE | 15, same names. One of them, `FieldFormHint.tsx`, is a helper component and not a page, so "fifteen page files" in the heading line is loose | none |
| 2 | The `settings` folder holds the eighteen files named and a `sections` subfolder | Files | TRUE | eighteen names match `ls` | none |
| 3 | Forty-five non-test files in the settings folder | Files | TRUE | `find settings -type f ! -name '*.test.*'`: 45 (18 at its top level and 27 under `sections`) | none |
| 4 | `useSettingsDraft.ts`, `buildSettingsPatch.ts`, `useLeaveGuard.tsx`, `SettingsTabs.tsx`, `SettingsPageShell.tsx`, `ConnectionsSwitchOff.tsx` exist | Settings draft | TRUE | all present | none |
| 5 | "The router guards every administrator route with `requireAdmin`" and "each route has `requireAdmin`" | Responsibility, Who calls it | IMPRECISE | 23 of the 25 `/admin` routes do. `/admin/settings` and `/admin/email-templates` are redirects with no user check; the router comment says "The redirect does not check the user: the page it lands on does". [[fe-pages]] has this right | see fix 1 |
| 6 | "Each page and several helpers have a `.test.tsx` beside them." | Tests | WRONG | `CannedResponsesPage.tsx`, `StatusesPage.tsx` and `TagsPage.tsx` have no unit test: the three names appear in no file under `frontend/src` except their own source and `router.tsx`. Several other pages are tested by files named for a behaviour, not for the page (`categories-*.test.tsx`, `apikeys-*.test.tsx`, `user-*.test.tsx`) | see fix 2 |
| 7 | `UsersPage.test.tsx`, `GroupsPage.test.tsx`, `RolesPage.test.tsx`, `RoutingPage.test.tsx` exist | Tests | TRUE | all four present | none |
| 8 | The `oauth-clients-*.test.tsx` files exist | Tests | TRUE | five: audit-link, last-used, rotate, scope-picker, service-user | none |
| 9 | `WebhooksPage.*.test.tsx`: history, paused, masked URL, opt-in, event types | Tests | TRUE | `history`, `paused`, `masked-url`, `optin`, `typeitem`, `sla-events`, and the plain `WebhooksPage.test.tsx` | none |
| 10 | `AdminAuditPage.*.test.tsx`: actor, connections, provenance | Tests | TRUE | three, and the plain `AdminAuditPage.test.tsx` | none |
| 11 | The settings folder has its own tests | Tests | TRUE | seven test files at its top level | none |
| 12 | The pages call `frontend/src/api/admin.ts` | Who calls it | TRUE | not measured; `router.tsx` imports `getSettings` from it and the page files import from `@/api/admin` | none |
| 13 | `frontend/src/components/admin` exists | Imports | TRUE | 17 non-test files | none |
| 14 | The settings pages "share a draft model and a leave guard" | Responsibility | UNVERIFIABLE | the two files exist. Their bodies were not read by the note or by this review, so what the draft holds and when the guard fires is not established | none |

## Gaps a rebuilder would have to guess

- The draft model: what `useSettingsDraft` holds, what counts as dirty, and what `buildSettingsPatch` sends (changed keys only, or all). The note says the bodies were not read. This is the one piece of behaviour the folder owns that no other note carries.
- The leave guard: which navigations it blocks (router navigation, tab close, both).
- `ConnectionsSwitchOff.tsx`: "Its behaviour was not read."
- The 27 files under `settings/sections` are not listed at all.
- No rule or edge case is stated anywhere in the note. Against checklist item C11 the note is an index of file names.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

The note has no symbol citations; it names paths in inline code. Nothing to mis-cite. The two wrong statements carry no evidence.

## Open questions in the note

The one open question (no per-page field table) is real.

## Required fixes

1. Responsibility and Who calls it (claim 5). Apply the same change to both sentences.

Old:

````text
- `frontend/src/router.tsx` mounts each page, and each route has `requireAdmin` (see [[fe-pages]] for the table).
````

New:

````text
- `frontend/src/router.tsx` mounts each page, and each page route has `requireAdmin`. The two redirect routes, `/admin/settings` and `/admin/email-templates`, check nothing themselves; the page they land on does (see [[fe-pages]] for the table).
````

2. Tests, first sentence (claim 6).

Old:

````text
Each page and several helpers have a `.test.tsx` beside them. Names only; the bodies were not read:
````

New:

````text
Most pages have tests beside them, some named for the page and some for a behaviour (`categories-*.test.tsx`, `apikeys-*.test.tsx`, `user-*.test.tsx`). `CannedResponsesPage.tsx`, `StatusesPage.tsx` and `TagsPage.tsx` have no unit test. Names only; the bodies were not read:
````

## What could not be checked

No test was run. No page or helper body was read. Whether the three untested pages are covered by the browser tests in `frontend/e2e` was checked only by searching for the component names, which a browser test would not use.

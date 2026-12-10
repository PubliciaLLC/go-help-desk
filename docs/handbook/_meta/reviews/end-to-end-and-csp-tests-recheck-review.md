---
title: "Review: end-to-end-and-csp-tests (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: end-to-end-and-csp-tests (recheck)

Second-pass accuracy review of the note `end-to-end-and-csp-tests` (folder `80-testing`) at the
pinned commit, after the fixes for the first review (`end-to-end-and-csp-tests-review`). Read
against `frontend/playwright.config.ts`, `frontend/playwright.csp.config.ts`, `frontend/e2e/mock.ts`,
`frontend/e2e/axe-theme.spec.ts`, `frontend/e2e/markdown-dos.spec.ts`, the four `e2e-csp` specs,
`frontend/scripts/csp-server.mjs`, `frontend/package.json` and `.github/workflows/ci.yml` (pin and
`origin/v1.3.0-beta`). The note was not edited. No Playwright run.

## Summary verdict

**PASS.** 27 claims checked: 0 wrong, 0 imprecise, 0 unverifiable. Two small gaps remain.

All seven wrong claims of the first review are gone, and each replacement is true in the code.

## Recount

| Count | Note | Recount | Verdict |
|---|---|---|---|
| Spec files | 28 and 4 | 28 and 4 | TRUE |
| `test(` at the start of a line / anywhere | 213 / 218 | 213 / 218 | TRUE |
| `test.describe(` | 85 | 85 | TRUE |
| Skips | 2 | 2 (`reports.spec.ts:131`, `theme.spec.ts:71`) | TRUE |
| Per file, largest first | 44, 15, 12, 11, 10 | `mobile-layout` 44, `ticket-filters` 15, `theme` 12, `custom-fields` 11, `markdown` 10 | TRUE |
| `e2e-csp` call sites | 7 | 3 + 2 + 1 + 1 | TRUE |
| Axe cases | 16 | 16 entries of `CASES` | TRUE |
| Axe tests | 36, and 72 across two projects | (16 + 2) x 2 themes; `chromium` and `webkit` both run the file | TRUE |
| Files that use a mock | 28 of 28 | 28 (no file lacks `page.route` or a helper) | TRUE |
| Spec names in CONTRIBUTING.md | 10 | 10 distinct | TRUE |

## First-round findings

| First-round finding | State now | Is the fix true in code? |
|---|---|---|
| Rule 12, fallback "goes to the server" (WRONG) | now: `mockAdminApi` installs `mockApi` first; the fallback lands on `mockApi` | yes. `mock.ts` line 667 `await mockApi(...)`, then `page.route('**/api/v1/**', ...)` ending in `route.fallback()`; `mockApi`'s handler always fulfils |
| Rule 13 (IMPRECISE) | "to `mockApi` when the spec registered it first" | yes. The comment above `mockCti`; in the axe `guest submit` case `signedOut` calls `mockApi` before `mockCti` |
| Edge case 8, open questions 3 and 4 (WRONG) | deleted | yes |
| Rule 14 and Counts, 15 and 34 (WRONG) | 16 and 36 | yes |
| Call-site counts (WRONG x2) | 213, and the per-file list | yes |
| UI section, 65 | 44 | yes |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | `mockAdminApi` answers GET requests from its own table and falls back for the rest | Rule 12 | TRUE | lines 743 to 760 |
| 2 | Playwright runs the most recently registered matching route first | Rule 12 | TRUE | the two comments in `mock.ts` say so, and the layering depends on it |
| 3 | No API request reaches the preview server | Rule 12, lead | TRUE | `mockApi`: `route.fulfill({ json: [] })` for any unnamed path |
| 4 | `mockCti` answers categories requests and falls back for the rest | Rule 13 | TRUE | three `fulfill` branches, then `route.fallback()` |
| 5 | 375 pixels: only `login` and `ticket list` | Rule 14 | TRUE | the `filter` |
| 6 | `KNOWN` is empty | Rule 14 | TRUE | line 46 |
| 7 | `chromium` and `webkit` ignore `markdown-dos` | Rules 8, 10 | TRUE | two `testIgnore` |
| 8 | `markdown-dos` depends on `chromium`, not parallel | Rule 9 | TRUE | config |
| 9 | Six samples, under 1500 ms; waits of 8000 ms | Rule 16 | TRUE | `i < 6`; `toBeLessThan(1500)`; five `timeout: 8000` |
| 10 | CSP config: `node scripts/csp-server.mjs dist 5199`, no reuse | Rule 17 | TRUE | config lines 11, 13 |
| 11 | `startsWith(dist + sep)`; a path outside `dist` gets `index.html` | Rule 18, Security notes | TRUE | `csp-server.mjs` |
| 12 | 400 on a malformed escape | Rule 19 | TRUE | the `catch` |
| 13 | The policy string equals `defaultCSP`; a Go test guards it | Rule 20 | TRUE | both strings read; `TestFrontendCSPServerCopiesTheRealPolicy` at line 35 |
| 14 | `test:e2e:csp` builds first | Rule 21 | TRUE | `package.json` line 14 |
| 15 | CI runs `test:e2e` at `ci.yml:80`, not the CSP suite | Rule 22 | TRUE | pin line 80; no `e2e:csp` in any workflow at the pin or on `origin/v1.3.0-beta` |
| 16 | The server binds `127.0.0.1` | Security notes | TRUE | `.listen(port, '127.0.0.1')` |
| 17 | The comment says "Chromium only" (line 9) and speaks of an entry in `KNOWN` (line 13) | Open question 2 | TRUE | lines 9 and 13 |

(The ten recount lines above are the other ten claims.)

## Gap list

1. The checklist's command is `npx playwright install chromium webkit`. CI uses `--with-deps`. Both work; CI's form is what a clean Linux machine needs.
2. `forbidOnly: !!process.env.CI` is still not stated.
3. Edge cases 3 and 4 carry a `> [!question]` callout on the same line as the list item, so it does not render as a callout.

## Required fixes

None.

## What I could not check

- No Playwright run, so 36 and 72 are from reading the loops, not from `playwright test --list`.

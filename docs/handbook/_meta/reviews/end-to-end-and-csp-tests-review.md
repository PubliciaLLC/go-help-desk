---
title: Review of end-to-end-and-csp-tests
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of end-to-end-and-csp-tests

Accuracy review of the note `end-to-end-and-csp-tests` (folder `80-testing`), read against
`frontend/playwright.config.ts`, `frontend/playwright.csp.config.ts`, `frontend/e2e/mock.ts`,
`frontend/e2e/axe-theme.spec.ts`, `frontend/e2e/markdown-dos.spec.ts`,
`frontend/scripts/csp-server.mjs`, `frontend/package.json`, `.github/workflows/ci.yml` (pin and
`origin/v1.3.0-beta`), `CONTRIBUTING.md` and `docs/DESIGN.md` at the pinned commit. Reviewer:
Fable. The note was not edited. No Playwright suite was run: the worktree has no `node_modules`.

## Summary verdict

**FAIL.** 52 claims checked: 7 wrong, 1 imprecise, 0 unverifiable (15%; the line is 10%).

The configuration rules (1 to 10, 17 to 22) are right, and the security notes about the CSP
server are true. Three things are wrong, and each is repeated in more than one place:

1. **Where a mock fallback goes.** The note says `route.fallback()` in `mockAdminApi` "leaves the
   mock and goes to the server that Playwright started". It does not. `mockAdminApi` calls
   `mockApi` first, then registers its own handler. `fallback` hands the request to the next
   matching handler, which is `mockApi`'s catch-all on `**/api/v1/**`, and that one always
   fulfils. Nothing reaches the preview server. The same holds for `mockCti`, whose comment says
   it is "registered after mockApi". Rule 12, edge case 8 and open questions 3 and 4 all rest on
   the wrong reading.
2. **The number of axe cases.** The note says 15 and 34 tests. `CASES` has 16 entries; the note
   counted `{ name:` lines and one entry (`guest submit`) is written over several lines. The spec
   declares 36 tests.
3. **The `test(` call-site counts.** "About 300" and the per-file figures (65, 19, 16, 16, 15)
   add `test.describe(` to `test(`, and then the note counts `test.describe` again as 85.

## Recount

| Count | Note | Recount | Verdict |
|---|---|---|---|
| Spec files in `e2e`, `e2e-csp` | 28, 4 | 28, 4 | TRUE |
| `test(`/`it(` call sites, all 32 files | about 300 | 213 `test(` at the start of a line (218 anywhere on a line); 303 = 218 + 85 `test.describe(` | WRONG |
| `test.describe` call sites | 85 | 85 | TRUE |
| Skipped tests | 2 (`reports`, `theme`) | 2 `test.skip(` | TRUE |
| `mobile-layout.spec.ts` | 65 | 44 `test(` + 21 `test.describe(` | WRONG (counted with the line above) |
| `ticket-filters`, `theme`, `custom-fields`, `reports` | 19, 16, 16, 15 | `test(` at the start of a line: 15, 12, 11, 8 | WRONG (same) |
| `e2e-csp` call sites | 7 | 3 + 1 + 1 + 2 = 7 | TRUE |
| Axe cases | 15 | 16 | WRONG |
| Axe tests | 34 | 36 = 16 x 2 themes + 2 x 2 themes | WRONG |
| Files that call `page.route` or a mock helper | 28 of 28 | 28 of 28 | TRUE |
| Spec files CONTRIBUTING.md names | 10 of 28 | 10 distinct names | TRUE |

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Suite in `frontend/e2e`, no retries | Rule 1 | TRUE | `testDir`, `retries: 0` | none |
| 2 | `fullyParallel: true` | Rule 2 | TRUE | config | none |
| 3 | Trace kept on failure, list reporter | Rule 3 | TRUE | config | none |
| 4 | Production build into `dist-e2e-<port>`, `vite preview`, `--strictPort`; `PW_DEV=1` for the dev server | Rule 4 | TRUE | `command` | none |
| 5 | `PW_PORT`, default 5183, range checked | Rule 5 | TRUE | lines 17 to 20 | none |
| 6 | Reuse only with `PW_REUSE=1` | Rule 6 | TRUE | config; CONTRIBUTING.md "Frontend tests" | none |
| 7 | 180-second timeout | Rule 7 | TRUE | `timeout: 180_000` | none |
| 8 | `chromium` ignores `markdown-dos.spec.ts` | Rule 8 | TRUE | `testIgnore` | none |
| 9 | `markdown-dos` runs only that file, after `chromium`, not in parallel | Rule 9 | TRUE | `dependencies: ['chromium']`, `fullyParallel: false` | none |
| 10 | `webkit` runs every other spec | Rule 10 | TRUE | config | none |
| 11 | `mockApi` answers every `/api/v1/**` request, with `[]` for an unnamed path | Rule 11 | TRUE | `mock.ts` lines 535 to 545 | none |
| 12 | `mockAdminApi` falls back for every other request; "A fallback leaves the mock and goes to the server that Playwright started" | Rule 12 | WRONG | `mock.ts`: `await mockApi(page, { me: ME_ADMIN, ... })` is the first line of `mockAdminApi`; its doc comment: "Layers long-data fixtures ... over mockApi. Registered after it, so these win" | see fixes |
| 13 | `mockCti` answers categories requests and falls back for the rest | Rule 13 | IMPRECISE | true as far as it goes; the fallback lands on `mockApi` when that is registered, as the comment says | see fixes |
| 14 | "15 page cases at 1280 pixels"; two cases at 375; `KNOWN` is empty | Rule 14 | WRONG | 16 entries in `CASES` (lines 78 to 103); `KNOWN` is empty | see fixes |
| 15 | Axe rules: contrast, labels, button names, every `aria-*` rule | Rule 15 | TRUE | comment at line 11 | none |
| 16 | Six animation-frame samples under 1500 ms; waits up to 8000 ms | Rule 16 | TRUE | `toBeLessThan(1500)`; five `timeout: 8000` | none |
| 17 | CSP config: `csp-server.mjs dist 5199`, no reuse | Rule 17 | TRUE | config | none |
| 18 | The policy on every response; a path outside `dist` is refused, by `startsWith(dist + sep)` | Rule 18 | TRUE | `csp-server.mjs`; "refused" means `index.html` is served instead | none |
| 19 | A malformed escape is 400 and the server lives | Rule 19 | TRUE | the `catch` branch | none |
| 20 | The policy is a copy, guarded by a Go test | Rule 20 | TRUE | `TestFrontendCSPServerCopiesTheRealPolicy` exists | none |
| 21 | `test:e2e:csp` builds, then runs the CSP config | Rule 21 | TRUE | `package.json` line 14 | none |
| 22 | CI runs `test:e2e` and not `test:e2e:csp` | Rule 22 | TRUE | `ci.yml` line 80; `grep` for `e2e:csp` in the workflows of both the pin and the target: nothing | none |
| 23-29 | Edge cases 1 to 7 | Edge cases | TRUE | the two `test.skip` lines; the axe comment at line 9 against the `webkit` project; test titles | none |
| 30 | "An unmatched non-GET request in `mockAdminApi` falls through to the server" | Edge case 8 | WRONG | as claim 12: it falls through to `mockApi`, which answers `[]` | see fixes |
| 31 | Sequence diagram | Flows | TRUE | config and `mockApi` | none |
| 32-34 | Three variables | Configuration | TRUE | config | none |
| 35 | The pinned Chromium path is used when it exists | Configuration | TRUE | `sandboxChrome` | none |
| 36-38 | Security notes | Security notes | TRUE | `listen(port, '127.0.0.1')`; the `startsWith` guard | none |
| 39-43 | Five tests named | Tests that pin it | TRUE | titles exist | none |
| 44-48 | Counts | Counts | 3 WRONG, rest TRUE | recount table (the wrong lines are counted as three claims: total call sites, per-file call sites, axe) | see fixes |
| 49 | DESIGN.md "KPI reports" says a blocked `data:` image "fails the build" | Open question 1 | TRUE | DESIGN.md line 1681 | none |
| 50 | The axe comment says "Chromium only" and that `KNOWN` has one entry | Open question 2 | TRUE | lines 9 and 13 | none |
| 51 | "whether that answers, proxies or fails was not traced" | Open question 3 | WRONG | there is nothing to trace: the request never leaves the mocks | see fixes |
| 52 | "`mockAdminApi` and `mockCti` fall through for some requests", against CONTRIBUTING.md's "every backend call is mocked" | Open question 4 | WRONG | CONTRIBUTING.md is right for both helpers as the specs use them | see fixes |

## Disagreements between DESIGN.md and the code that I confirm

1. DESIGN.md, section "KPI reports": the image download is checked under the production CSP in
   `e2e-csp`, "so a CSP that blocks the `data:` image fails the build". No workflow runs
   `npm run test:e2e:csp`, at the pin or on `origin/v1.3.0-beta`. A blocked image fails the CSP
   suite only when someone runs it by hand. The note's open question 1 is right.
2. Not DESIGN.md, but the same kind: the comment in `axe-theme.spec.ts` says "Chromium only" and
   the `webkit` project runs the file; the same comment says `KNOWN` has an entry and it is empty.

## Gap list

1. The fixtures of `mockApi`: which paths it knows (`/api/v1/me`, `/api/v1/site`, the ticket list
   and detail, and so on) and its options (`me`, `warnings`). A new spec starts here.
2. The other helpers in `mock.ts` are not named: `mockConnect`, `mockSiteIcon`, `siteIconSet`,
   `connectDetails`.
3. `forbidOnly: !!process.env.CI`: a stray `test.only` fails CI. Not stated.
4. The CI install step: `npx playwright install --with-deps chromium webkit`. The checklist gives
   it without `--with-deps`.
5. The CSP server's other two headers (`X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`),
   its content-type table, and that an unknown path gets `index.html`.
6. The CSP suite needs `dist`, which `npm run test:e2e:csp` builds with `tsc -b` first; the
   default suite builds without the type check.
7. Per browser project the axe file runs 36 tests, so 72 across `chromium` and `webkit`.

## Diagram check

One sequence diagram, four participants. Correct for a spec that uses `mockApi`. It would also be
correct for `mockAdminApi`, which is the point the note misses: every API call is answered by a
mock.

## Open questions check

Question 1 is real and confirmed. Question 2 is real. Questions 3 and 4 are not questions: the
code answers them (claims 51 and 52).

## Required fixes

1. Rule 12. Old: ``mockAdminApi answers GET requests from its table and calls route.fallback() for every other request. A fallback leaves the mock and goes to the server that Playwright started.``
   New: ``mockAdminApi first installs mockApi, then answers GET requests from its own table and calls route.fallback() for every other request. The fallback hands the request to mockApi's handler, which answers it. No request reaches the preview server.``
   Delete the callout under it.
2. Rule 13. Old: `falls back for the rest` New:
   `falls back for the rest, to mockApi when the spec registered it first`
3. Edge case 8: delete it. Open questions 3 and 4: delete them.
4. Rule 14. Old: `runs 15 page cases at 1280 pixels` New: `runs 16 page cases at 1280 pixels`
5. Counts. Old: `Axe cases: 15 (lines 78 to 103 of axe-theme.spec.ts, counted as { name: lines). Axe tests in all: 34 (15 per theme at 1280 pixels, plus 2 per theme at 375 pixels)`
   New: `Axe cases: 16 (the entries of CASES; one is written over several lines). Axe tests in all: 36 (16 per theme at 1280 pixels, plus 2 per theme at 375 pixels), in each of the chromium and webkit projects`
6. Counts. Old: `Call sites of test( or it( across all 32 files: about 300, by a line regex.` New:
   `Call sites of test( across all 32 files: 213 (lines that start with test( after indentation).`
7. Counts. Old: `mobile-layout.spec.ts 65, ticket-filters.spec.ts 19, theme.spec.ts 16, custom-fields.spec.ts 16, reports.spec.ts 15`
   New: `mobile-layout.spec.ts 44, ticket-filters.spec.ts 15, theme.spec.ts 12, custom-fields.spec.ts 11, markdown.spec.ts 10`
   And in the UI section, old: `65 call sites, the largest` new: `44 test( call sites, the largest`.

## What I could not check

- No Playwright run (no `node_modules`), so the count of 36 is from reading the two loops, not
  from `playwright test --list`.
- `markdown-dos.spec.ts` was read for the two bounds only.

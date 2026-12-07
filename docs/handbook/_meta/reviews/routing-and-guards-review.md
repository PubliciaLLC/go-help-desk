---
title: "Review: routing-and-guards"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: routing-and-guards

Accuracy review of [[routing-and-guards]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**PASS WITH FIXES.** 22 claims checked: 0 wrong, 1 imprecise, 0 unverifiable.

The route table was recounted: 43 `createRoute` calls, 43 children of the root, 43 table rows, and every row's guard matches `router.tsx`. The guards, the return-to rules and the allow-list helper are as written. One edge case cites a test of a different route.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The route table has 43 routes and every one is a child of the root (rule 2) | TRUE | `grep -c 'createRoute('` gives 43; the `addChildren` list has 43 entries; the Interfaces table has 43 rows. | none |
| 2 | `requireAuth` returns when the store has a user, else calls `GET /me`, and redirects to `/login` on any error (rule 3) | TRUE | `router.tsx#requireAuth`: a bare `catch` throws `redirect({ to: '/login' })`. | none |
| 3 | `requireAdmin`: not `admin` goes to `/dashboard` (rule 4) | TRUE | `user?.role !== 'admin'`. | none |
| 4 | `requireStaff`: role `user` goes to `/dashboard` (rule 5) | TRUE | `user?.role === 'user'`. | none |
| 5 | `dashboardGuard` order: auth, `takeReturnTo`, non-admin through, settings, wizard (rule 6) | TRUE | `router.tsx#dashboardGuard`, in that order; the redirect uses `href`. | none |
| 6 | The settings read in `dashboardGuard` is in a `try`; `/after-upgrade` reads without one (rules 7, 8) | TRUE | Lines 134 to 140 and 155 to 158 of `router.tsx`. | none |
| 7 | `/setup` redirects to `/login` when setup is not needed; `/` goes to `/setup` or `/dashboard` and renders nothing (rules 9, 10) | TRUE | `setupRoute`, `indexRoute` (`component: () => null`). | none |
| 8 | `/admin/settings` redirects to General with `replace`; `/admin/email-templates` keeps the query (rules 11, 12) | TRUE | `redirect({ to: '/admin/settings/general', replace: true })`; `redirect({ to: ..., search, replace: true })`. The second also replaces the entry, which the note does not say. | none |
| 9 | Nine routes have no guard: `/login`, `/connect`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password`, `/submit`, `/track`, `/g` (rule 13) | TRUE | None of the nine has `beforeLoad`. | none |
| 10 | The login page reads the remembered path too (rule 14) | TRUE | `LoginPage.tsx` lines 116, 158 and 359 (`peekReturnTo`, `takeReturnTo`). | none |
| 11 | A remembered path is ignored after 15 minutes (900,000 ms); a path with no time is followed (rule 15) | TRUE | `RETURN_TO_TTL_MS = 15 * 60 * 1000`; `returnTo.ts#read`. `read` only ignores it; the clearing is done by `takeReturnTo`, not by `peekReturnTo`. | none |
| 12 | `safeReturnPath`: same origin, one leading slash, no raw or encoded control character, not `//` after resolving, not `/login` in any case (rule 16) | TRUE | `returnTo.ts#safeReturnPath`, `#hasControl`, `ENCODED_CONTROL`. | none |
| 13 | `rememberReturnTo` stores path and query with the time; an unsafe value leaves the old one (rule 17) | TRUE | `rememberReturnTo` returns before writing when `safeReturnPath` is null. The fragment is dropped because the resolved `pathname + search` is what is stored. | none |
| 14 | Sign-out in `Layout` calls `forgetReturnTo`; a `401` stores the address (rule 18) | TRUE | `Layout.tsx` `handleLogout`; `client.ts` line 167. | none |
| 15 | The public list has ten entries; trailing slashes are dropped; `/g` matches `/g/...` (rule 19) | TRUE | `publicPaths.ts#PUBLIC_PATHS` (ten), `#isPublicPath`. | none |
| 16 | The root shell shows the switch on public pages only, top right (rule 20) | TRUE | `RootShell.tsx`: `isPublicPath(pathname) &&` a `absolute right-3 top-3` box. | none |
| 17 | Four kinds of allow-list entry; `https` only, `http` for the three loopback names; no port on a host; `#`, backslash and a user part refused (rules 21, 22) | TRUE | `redirectAllowList.ts#classifyEntry`. It also refuses `%` in the authority, a port outside 1 to 65535, non-ASCII, and a host that fails `validHost`. | none |
| 18 | At most 50 entries; a host is lower-cased; a duplicate is refused (rule 23) | TRUE | `MAX_ALLOW_LIST = 50`; `addEntry`. | none |
| 19 | Suggested entries: claude.ai, claude.com, ChatGPT callbacks and `localhost` (rule 24) | TRUE | `SUGGESTED_ENTRIES`, four entries. | none |
| 20 | An administrator who opens `/after-upgrade` after finishing the wizard goes to `/dashboard`, cited to the test "does not once the wizard has been finished or skipped" (edge case 3) | IMPRECISE (citation) | That test is in the describe `landing on the dashboard` and pins that the dashboard does not send the person to the wizard. The test of the `/after-upgrade` route is "turns an administrator who has answered back to the dashboard" (same file, describe `the /after-upgrade route`). | See fix 1. |
| 21 | Eight `router.*.test.tsx` files, one per guard group (Tests that pin it) | TRUE | after-upgrade, audit-guard, connect, email-templates-guard, reports-guard, return-to, settings-pages, webhooks-guard. | none |
| 22 | The return-to path is the only address read from storage and then navigated to (Security notes) | TRUE | The only `getItem` calls outside tests are in `returnTo.ts`, `InsecureConfigBanner.tsx` (a version string) and `Layout.tsx` (menu state). | none |

## Gaps a rebuilder would have to guess

- Four routes validate their search and the table does not say so: `/reports` (`kpiSearchToRecord(kpiSearchFromRecord(...))`), `/tickets` (`parseTicketSearch`), `/admin/audit` (`parseAuditSearch`), `/admin/custom-fields` (`field` kept only when a non-empty string). Edge case 9 touches one of them.
- Rule 22 leaves out refusals the helper makes: a `%` in the authority, a port outside 1 to 65535 or empty, anything that is not printable ASCII, and a host longer than 253 characters or with characters outside `a-z0-9.-`, a leading or trailing dot, an empty label or a leading hyphen.
- Rule 23 does not give the order of the checks in `addEntry`: classify, then the 50-entry cap, then the duplicate test.
- `/login` is refused by `safeReturnPath` but `/loginx` and `/admin/login` are accepted (pinned by a test); worth one line.
- Who else forgets the return-to memory: the consent page and Sign out everywhere on the account page also call `forgetReturnTo`.

## Diagram check

The flowchart matches `dashboardGuard` step for step: store check, `GET /me`, any error to `/login`, `takeReturnTo`, the role test, the settings read with its error branch, `needsAfterUpgrade`.

## Required fixes

1. Edge case 3, old: `` (test: frontend/src/router.after-upgrade.test.tsx#"does not once the wizard has been finished or skipped") `` New: `` (test: frontend/src/router.after-upgrade.test.tsx#"turns an administrator who has answered back to the dashboard") ``
2. Add the four `validateSearch` functions to the Interfaces table or to a rule (see Gaps).

## Not checked

- No Playwright suite was run; e2e test titles were matched against the spec files by reading them.
- The allow-list helper was not compared with the server's `connection.ParseAllowList`; the note says the same.
- Rows of the route table were compared with `router.tsx` for path, guard and route constant; that each page file exports the named component was taken from the import list.

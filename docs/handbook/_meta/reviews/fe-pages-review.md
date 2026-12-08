---
title: "Review: fe-pages"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: fe-pages

Accuracy review of [[fe-pages]] at the pinned commit. Reviewer: Fable. Zero-tolerance area (authorisation: the route guards (browser side)).

## Summary verdict

**PASS.**

The route table has 43 rows and the router has 43 routes. Every row was compared with `router.tsx`: path, component and guard all match. The four guard functions are described exactly. Nothing is wrong or imprecise.

Counts: 20 claims checked, 0 wrong, 0 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No test was run. Numbers were recounted with `wc -l`, `find`, `ls` and `grep -c`. `frontend/src/router.tsx` read for every `createRoute` call (path, component, `beforeLoad`), and the four guard functions in full; `frontend/src/lib/publicPaths.ts`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Seventeen non-test page files at the top level | Files | TRUE | `ls pages/*.tsx` without tests: 17, with the names listed | none |
| 2 | The router defines 43 routes | Routes | TRUE | `grep -c '^const .*Route = createRoute'`: 43; the table has 43 rows | none |
| 3 | `/login` and `/connect` have no guard | Routes | TRUE | no `beforeLoad`; the comment on `/connect` says why | none |
| 4 | `/setup` redirects to `/login` unless setup is needed | Routes | TRUE | `if (!needed) throw redirect({ to: '/login' })` | none |
| 5 | `/dashboard` uses `dashboardGuard` | Routes | TRUE | `beforeLoad: dashboardGuard` | none |
| 6 | `/after-upgrade`: `requireAdmin`, then to `/dashboard` unless the wizard is owed | Routes | TRUE | as written | none |
| 7 | `/reports`: `requireStaff` | Routes | TRUE | `beforeLoad: requireStaff` | none |
| 8 | `/tickets`, `/tickets/new`, `/tickets/$id`, `/account`: `requireAuth` | Routes | TRUE | four routes | none |
| 9 | The 23 `/admin/...` page routes use `requireAdmin` | Routes | TRUE | all 23 rows match route for route, with the component named | none |
| 10 | `/admin/settings` redirects with `replace` to `/admin/settings/general` | Routes | TRUE | the comment adds: "The redirect does not check the user: the page it lands on does" | none |
| 11 | `/admin/email-templates` redirects with `replace` to `/admin/settings/email/templates`, keeping the search | Routes | TRUE | `redirect({ to: ..., search, replace: true })` | none |
| 12 | `/g` is public and the token rides in the fragment | Routes | TRUE | comment on `guestViewRoute` | none |
| 13 | The six other public routes have no guard | Routes | TRUE | `/track`, `/submit`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password` have no `beforeLoad` | none |
| 14 | `/` asks the setup status and redirects to `/setup` or `/dashboard` | Routes | TRUE | `redirect({ to: needed ? '/setup' : '/dashboard' })` | none |
| 15 | `requireAuth`: no user in the store means `getMe`, store it, and `/login` on failure | Guards | TRUE | body of `requireAuth` | none |
| 16 | `requireAdmin`: then `/dashboard` unless the role is `admin` | Guards | TRUE | `user?.role !== 'admin'` | none |
| 17 | `requireStaff`: then `/dashboard` when the role is `user` | Guards | TRUE | `user?.role === 'user'` | none |
| 18 | `dashboardGuard`: return path first, then for an administrator the settings; a failed read lets the page through | Guards | TRUE | `takeReturnTo()` then `redirect({ href: back })`; `catch { return }` | none |
| 19 | `PUBLIC_PATHS` has ten entries, and `/setup` is in it though it has a guard | Routes | TRUE | ten entries; `/setup` is the second | none |
| 20 | The router tests named exist | Tests | TRUE | `router.return-to`, `router.after-upgrade`, `router.connect`, `router.settings-pages` are present, with four more guard tests not named | none |

## Gaps a rebuilder would have to guess

- The guards are a convenience, not a control: every route's data comes from an API route with its own server-side guard. One sentence saying so would stop a rebuilder treating `requireAdmin` as the authorisation.
- `/reports` also has `validateSearch`: the address holds the whole state of the report (#131). Not stated.
- The return-path redirect uses `href`, not `to`, on purpose (the router would re-quote a query value). A rebuilder would get this wrong; the reason is in the code comment.
- Four router tests are not named: `router.audit-guard`, `router.email-templates-guard`, `router.reports-guard`, `router.webhooks-guard`.

## Diagram check

No diagram in the note. The route table was checked row by row.

## Citations and uncited statements

Sampled citations support their sentences.

## Open questions in the note

The one open question (a failed settings read skips the wizard) is real as an observation. The intent IS stated in the router comment above `dashboardGuard`: "A settings read that fails lets them through; the wizard is not worth locking anyone out of the app." The callout can become that sentence.

## Required fixes

1. Open questions: the intent is in the code.

Old:

````text
The code says so by returning; the intent is not stated in the router comments read.
````

New:

````text
The comment above `dashboardGuard` gives the intent: "A settings read that fails lets them through; the wizard is not worth locking anyone out of the app."
````

## What could not be checked

No test was run. No page component was read.

---
title: "Review: fe-api"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: fe-api

Accuracy review of [[fe-api]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS WITH FIXES.**

All sixteen line counts are right, and the five-step account of the interceptors matches `client.ts`. One sentence about tests is wrong (not every module has a test file), and the list of rotating paths leaves one out. Two defects in 26 sampled claims.

Counts: 26 claims checked, 1 wrong, 1 imprecise, 1 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No test was run. Numbers were recounted with `wc -l`, `find`, `ls` and `grep -c`. Files opened: `frontend/src/api/client.ts` in full; the file list of `frontend/src/api`; `frontend/src/router.tsx` (imports and guards).

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `client.ts` 224 lines | Key modules | TRUE | `wc -l`: 224 | none |
| 2 | `types.ts` 1,138 | Key modules | TRUE | 1,138 | none |
| 3 | `admin.ts` 1,173 | Key modules | TRUE | 1,173 | none |
| 4 | `tickets.ts` 370 | Key modules | TRUE | 370 | none |
| 5 | `auth.ts` 142 | Key modules | TRUE | 142 | none |
| 6 | `passkeys.ts` 193 | Key modules | TRUE | 193 | none |
| 7 | `connections.ts` 123 | Key modules | TRUE | 123 | none |
| 8 | `guest.ts` 148 | Key modules | TRUE | 148 | none |
| 9 | `setup.ts` 49 | Key modules | TRUE | 49 | none |
| 10 | `apikeys.ts` 30 | Key modules | TRUE | 30 | none |
| 11 | `reports.ts` 24, `dashboard.ts` 9 | Key modules | TRUE | 24 and 9 | none |
| 12 | `preferences.ts` 17, `sessions.ts` 18, `settingsPolicy.ts` 22 | Key modules | TRUE | 17, 18, 22 | none |
| 13 | `seg.ts` 13 | Key modules | TRUE | 13 | none |
| 14 | One axios instance sends every request to `/api/v1` with the session cookie | Responsibility | TRUE | `axios.create({ baseURL: '/api/v1', withCredentials: true, ... })` | none |
| 15 | `client.ts` imports `noticeDismissal`, `reauth`, `returnTo` from `lib` | Imports | TRUE | three `@/lib/...` imports | none |
| 16 | Three pieces of state: settled rotations, rotations in flight, waiters | Interceptors | TRUE | `rotations`, `inFlight`, `idle` | none |
| 17 | Step 1: the rotating paths are "the proof routes (re-authentication, MFA verify, passkey finish), the MFA and passkey enrolment routes, and `PATCH /me/password`" | Interceptors | IMPRECISE | `ROTATING_PATHS` has nine entries. The description covers eight. `/auth/local/passkey/start` (the sign-in start, not an enrolment route and not a proof route) is the ninth | see fix 1 |
| 18 | Step 2: a rotating call is counted as settled whatever its status | Interceptors | TRUE | `settleRotation` runs in both the success and the error handler | none |
| 19 | Step 3: on 403 `reauth_required`, a non-proof request is resent once if a proof has landed since it was sent; otherwise the dialog opens and the request is resent on success | Interceptors | TRUE | `_lateResent`, then `reauth.request()` and `_reauthRetried` | none |
| 20 | Step 4: a 401 for a request sent before a rotation, or while one is in flight, waits and is sent once more; the sign-in route never is | Interceptors | TRUE | `rotated \|\| inFlight > 0`, `await rotationsSettled()`; `NO_SESSION_RETRY = ['/auth/local/login']`. A call that itself rotated is not resent either (`wasRotation`) | none |
| 21 | Step 5: any other 401 that is not a refused proof clears the dismissals, remembers the path and query, and goes to `/login`, or `/login?error=passkey_suspect` | Interceptors | TRUE | as written. Two details: `REFUSED_PROOF` is `invalid_mfa_code` and `assertion_refused`, and nothing is remembered or redirected when the page is already under `/login` | none |
| 22 | `extractErrorCode` returns `error.code`; its comment tells the verify-email story | Interceptors | TRUE | `data?.error?.code ?? ''`; doc comment | none |
| 23 | `router.tsx` calls `getMe`, `getSetupStatus` and `getSettings` in its guards | Who calls it | TRUE | imports at lines 2 to 4; used in `requireAuth`, the setup and index routes, and `dashboardGuard` | none |
| 24 | "Each module has a `.test.ts` next to it." | Tests | WRONG | sixteen modules, fifteen test files, and they do not pair up. No test file exists for `sessions.ts`, `settingsPolicy.ts`, `setup.ts` or `types.ts`. `seg.ts` is tested by `pathSegments.test.ts`. `client.ts` has three (`client.test.ts`, `client.reauth.test.ts`, `client-return-to.test.ts`) and `tickets.ts` two | see fix 2 |
| 25 | The six test files named exist | Tests | TRUE | all present in `frontend/src/api` | none |
| 26 | The folder's only module-level state is the counters in `client.ts` | Responsibility | UNVERIFIABLE | true of `client.ts`; the other fifteen modules were not opened to rule out state | none |

## Gaps a rebuilder would have to guess

- The proof paths are a separate, shorter list (`PROOF_PATHS`: `/me/reauth`, `/auth/local/mfa/verify`, `/auth/local/passkey/finish`). The note merges the idea into step 1 without naming the constant.
- `/me/password` rotates only on `PATCH` (`rotatesSession`). The note says so; good.
- Paths are matched on the exact pathname with the query removed (`pathOf`).
- The instance sets `Content-Type: application/json` by default.
- `Who calls it` says `frontend/src/lib` calls `reauth`. It is the other way round: `lib/reauth.ts` defines `reauth`, and this folder calls it.

## Diagram check

No diagram in the note. The numbered list was checked step by step against the response interceptor.

## Citations and uncited statements

Sampled citations support their sentences.

## Open questions in the note

The one open question (types against the OpenAPI file) is real.

## Required fixes

1. Interceptors, step 1 (claim 17).

Old:

````text
The rotating paths are the proof routes (re-authentication, MFA verify, passkey finish), the MFA and passkey enrolment routes, and `PATCH /me/password`
````

New:

````text
The rotating paths are nine: the three proof routes (`/me/reauth`, `/auth/local/mfa/verify`, `/auth/local/passkey/finish`), the passkey sign-in start (`/auth/local/passkey/start`), the two MFA enrolment routes, the two passkey registration routes, and `PATCH /me/password`
````

2. Tests, first sentence (claim 24).

Old:

````text
Each module has a `.test.ts` next to it. Read for this note:
````

New:

````text
Most modules have a `.test.ts` next to them; `sessions.ts`, `settingsPolicy.ts`, `setup.ts` and `types.ts` have none, and `seg.ts` is tested by `pathSegments.test.ts`. Named for this note:
````

3. Who calls it, third bullet.

Old:

````text
- `frontend/src/lib` calls `reauth` and the dismissal helpers.
````

New:

````text
- This folder calls into `frontend/src/lib`, not the reverse: `client.ts` uses `reauth`, `clearDismissedNotices` and `rememberReturnTo` from there.
````

## What could not be checked

No test was run. Only `client.ts` was read in full; the per-module descriptions (what `admin.ts`, `tickets.ts` and the rest hold) were checked by line count and file name only.

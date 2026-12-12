---
title: "Review: api-client-and-data"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: api-client-and-data

Accuracy review of [[api-client-and-data]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**FAIL.** 22 claims checked: 2 wrong, 3 imprecise, 0 unverifiable.

The interceptor rules (rotation counting, the one-dialog step-up, the retry after a proof) are right and well cited. The note fails on its first sentence and on a count: guest calls do not go through the shared instance, and the axios call count is 183, not 182. Three more sentences say slightly more than the code does.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Every call goes through one axios instance, `api`, with base URL `/api/v1`, cookies and JSON (introduction and rule 1) | WRONG | `frontend/src/api/guest.ts` creates its own instance: `const guestApi = axios.create({ baseURL: '/api/v1/guest' })`, with no `withCredentials`, no interceptors and seven calls. Its comment says why: a guest has no session and must not be bounced to `/login`. So none of the `401` or `403` rules apply to guest calls. Also `attachmentDownloadUrl` in `tickets.ts` returns a raw `/api/v1/...` address that is not an axios call at all. | See fix 1. |
| 2 | One request interceptor and two response interceptors (rule 2) | IMPRECISE | `client.ts` registers one response interceptor (`api.interceptors.response.use(onOk, onError)`) with two handlers. | See fix 2. |
| 3 | Paths are matched on the pathname only (rule 3) | TRUE | `client.ts#pathOf` cuts at the first `?` or `#`. | none |
| 4 | Nine rotating paths; `/me/password` only for `PATCH` (rule 4) | TRUE | `ROTATING_PATHS` has nine entries; `rotatesSession`. | none |
| 5 | Three proof paths; a proof call never opens the dialog (rule 5) | TRUE | `PROOF_PATHS`; the `!isProofCall(config)` test in the `403` branch. | none |
| 6 | A rotating call is counted once when it settles, success or failure (rule 6) | TRUE | `settleRotation`, called from both handlers; `_proofsAtSend` set in the request interceptor. | none |
| 7 | A `401` on a request sent before a rotation, or while one is in flight, is sent again once after the rotations settle (rule 7) | TRUE | The second `if` in the error handler: `rotated or inFlight > 0`, `_sessionRetried`, `await rotationsSettled()`. | none |
| 8 | Never retried: the login call, a rotating call's own answer, a request already retried, a refused proof (rule 8) | TRUE | `NO_SESSION_RETRY`, `wasRotation`, `_sessionRetried`, `isRefusedProof`. | none |
| 9 | A refused proof is `401` with `invalid_mfa_code` or `assertion_refused` (rule 9) | TRUE | `REFUSED_PROOF`. `isRefusedProof` looks at the code only, not the status. | none |
| 10 | `403 reauth_required`: ask once, resend once with `_reauthRetried`; a request sent before a proof landed is resent once without a dialog (rules 10, 11) | TRUE | The first `if` in the error handler; `_lateResent`. | none |
| 11 | A `401` that is not a refused proof and is not on the login path clears the dismissed notices, stores the address and goes to `/login` (rule 13) | IMPRECISE | `clearDismissedNotices()` runs for every such `401`, also when the page is already under `/login`; only the storing and the redirect are skipped there. And the test is on the page's address (`window.location.pathname`), not the request's path, which rule 15 says and rule 13 blurs. | See fix 3. |
| 12 | `passkey_suspect`: redirect to `/login?error=passkey_suspect`, and the request is never sent again (rule 14) | IMPRECISE | The redirect is right. Nothing in the code exempts `passkey_suspect` from the retry in rule 7. The cited test sends `POST /auth/local/passkey/finish`, which is itself a rotating call, and that is why it is not resent. Another request that got this code after a rotation would be sent once more. | See fix 4. |
| 13 | No redirect when the page is under `/login` (rule 15) | TRUE | `!window.location.pathname.startsWith('/login')`. This also matches a page such as `/login-help`. | none |
| 14 | `extractError`, `extractErrorCode`, `apiRefusal` (rules 17 to 19) | TRUE | As written in `client.ts`. | none |
| 15 | `seg` encodes one segment and throws for the empty string, `.` and `..` (rule 20) | TRUE | `seg.ts#seg`. | none |
| 16 | The API modules hold 182 axios calls by the quoted grep, and 102 `seg(` uses (rule 22) | WRONG (number) | The quoted command, excluding test files, gives 183 lines: admin 99, tickets 38, auth 15, connections 12, passkeys 6, apikeys 4, preferences 2, sessions 2, setup 2, dashboard 1, reports 1, settingsPolicy 1. It does not see the seven `guestApi` calls. `seg(` is used on 102 lines (the count is right as lines), 141 times in all. | See fix 5. |
| 17 | Settings calls: `GET` and `PATCH /admin/settings`, `GET /admin/settings/policy` (rule 23) | TRUE | `admin.ts#getSettings`, `#updateSettings`; `settingsPolicy.ts#getSettingsPolicy`. | none |
| 18 | `createTicket` and `addReply` send `format: "markdown"` (rule 24) | TRUE | `tickets.ts` lines 107 and 214; both tests exist. | none |
| 19 | 22 non-test lines set `retry: false`; `ReportsPage` has a retry function (rule 25) | TRUE | Recounted: 22. `ReportsPage.tsx` line 68. | none |
| 20 | Settings key `['admin', 'settings']`; a save invalidates `site-config`, `security-warnings`, `me` and the settings key (rule 26) | TRUE | `useSettingsDraft.ts` lines 7 and 233 to 241. | none |
| 21 | List and detail poll every 60 seconds, only while the data holds an SLA (rule 27) | TRUE | `TicketListPage.tsx` line 279, `TicketDetailPage.tsx` line 246. | none |
| 22 | 16 non-test files in `frontend/src/api/` (Interfaces) | TRUE | Counted: 16, the names as listed. | none |

## Gaps a rebuilder would have to guess

- The guest client: its base URL, that it sends no cookie, that it has no interceptors, how it maps errors (`GuestLinkInvalid` for a `404`, `GuestFollowUpRateLimited` for a `429`). Today a rebuilder would route guest calls through `api` and send a guest with an expired link to `/login`.
- `deleteIfPresent` in `admin.ts` (used for ten deletes): what it does with a `404` is not stated.
- The query key list. The open question says the styles are mixed but gives no list of the keys a page must use to be invalidated by another page.
- The scan in rule 21 is the `it.each(files)` test titled `%s`; the cited test "finds the helper modules" only checks that the file list is not empty.
- The `staleTime` of the queries that override the default (`site-config` is 5 minutes, the settings policy is `Infinity`).

## Diagram check

Sequence diagram: matches the `403` branch (not a proof call, not yet retried, `reauth.request()`, resend with `_reauthRetried`). State diagram: matches the `401` branch; the edge `401, no rotation, or already retried` should also name a rotating call's own `401` and the login call, which go straight to the sign-out path.

## Required fixes

1. Introduction, old: `Every call from the page to the REST API goes through one axios instance, `api`, in `frontend/src/api/client.ts`.` New: `Every call a signed-in page makes to the REST API goes through one axios instance, `api`, in `frontend/src/api/client.ts`. Guest calls use a second instance, `guestApi` in `frontend/src/api/guest.ts` (base URL `/api/v1/guest`), which sends no cookie and has no interceptors, so a guest is never redirected to `/login`.` Rule 1, old: `Every API call uses one axios instance` New: `Every API call except the guest calls uses one axios instance`. Add a rule for `guestApi` with a `src:` citation to `frontend/src/api/guest.ts#guestApi`.
2. Rule 2, old: `one request interceptor and two response interceptors (success and error)` New: `one request interceptor and one response interceptor with two handlers (success and error)`
3. Rule 13, old: `A `401` that is not a refused proof and is not on the login path clears the dismissed notices, stores the current path and query for the next sign-in (`rememberReturnTo`), and sets the window location to `/login`.` New: `A `401` that is not a refused proof clears the dismissed notices. Unless the page the person is on is under `/login`, it then stores the current path and query for the next sign-in (`rememberReturnTo`) and sets the window location to `/login`.`
4. Rule 14, old: `and the request is never sent again.` New: `The pinned case is the passkey finish call, which is a rotating call and so is never sent again (rule 8). The code has no rule of its own that stops a resend for this code.`
5. Rule 22, old: `hold 182 axios calls` New: `hold 183 calls on the shared instance`, and add `plus 7 on `guestApi``. Old: `and 102 `seg(` uses` New: `and `seg(` on 102 lines (141 uses)`.

## Not checked

- No Playwright suite was run; e2e test titles were matched against the spec files by reading them.
- The server side of the rotation (that the old session row is deleted before the answer) was not traced; the note links to another note for it.
- Edge cases 2, 3, 7 and 10 were matched to test titles; the test bodies were not read.

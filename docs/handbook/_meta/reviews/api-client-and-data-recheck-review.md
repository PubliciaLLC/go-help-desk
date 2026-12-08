---
title: "Review: api-client-and-data (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: api-client-and-data (recheck)

Second-pass accuracy review of [[api-client-and-data]] at the pinned commit, after the first review ([[api-client-and-data-review]], FAIL) and a fixer. Reviewer: Fable. Each first-round fix was checked in the code, and a new sample was drawn, weighted to the text the fixer added. Claims about a credential are zero tolerance. Image lines and captions were not reviewed.

## Summary verdict

**FAIL (second time).** The five first-round fixes are applied and true. The new rule the fixer wrote for the guest client (rule 29) holds two false statements, and one of them is about which requests carry the guest credential. The rest of the note is right.

Counts: 23 new claims checked, 2 wrong, 0 imprecise, 0 unverifiable. First-round findings: 5 of 5 applied, 5 true.

The defect is confined to rule 29 and one echo in Security notes. The exact replacement text is under Required fixes.

Method: code read at the worktree HEAD. No test was run. Files opened: `frontend/src/api/client.ts`, `guest.ts` and `seg.ts` whole; `admin.ts#deleteIfPresent`; `pathSegments.test.ts`; `frontend/src/lib/reauth.ts`; `frontend/src/App.tsx`; `useSettingsDraft.ts`; the `refetchInterval` lines of the two ticket pages; `GuestTicketViewPage.tsx`; the test titles of `client.test.ts`, `client.reauth.test.ts`, `client-return-to.test.ts` and `reauth.test.ts`.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Introduction and rule 1 said every call uses `api` | reworded; rule 29 added | The rewording is true: `guest.ts` has `axios.create({ baseURL: '/api/v1/guest' })`, with no `withCredentials` and no interceptors. Rule 29 itself is not all true: see N10 and N11 |
| 2 | Rule 2: "two response interceptors" | reworded | Yes. One `api.interceptors.response.use(onOk, onError)` |
| 3 | Rule 13: the notices are cleared also under `/login` | reworded | Yes. `clearDismissedNotices()` runs before the `/login` test; the storing and the redirect are inside it |
| 4 | Rule 14: nothing exempts `passkey_suspect` from a resend | reworded | Yes. The retry branch tests the status, `isRefusedProof`, `_sessionRetried`, `wasRotation` and `NO_SESSION_RETRY`; it never reads this code |
| 5 | Rule 22: 182 calls | corrected | Yes. Recounted: 183 lines on `api`, 7 calls on `guestApi`, `seg(` on 102 lines and 141 uses outside `seg.ts` |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | `guestApi` has base URL `/api/v1/guest`, sends no cookie and has no interceptors (introduction, rule 29) | TRUE | `guest.ts` line 10; no `interceptors` call in the file |
| N2 | Every call except the guest calls uses `api` (rule 1) | TRUE | Only two `axios.create` calls under `frontend/src/api` |
| N3 | One request interceptor, one response interceptor with two handlers (rule 2) | TRUE | `client.ts` lines 102 and 109 |
| N4 | A `401` that is not a refused proof clears the notices; unless the page is under `/login` it stores the path and query and goes to `/login` (rule 13) | TRUE | `client.ts` lines 158 to 170 |
| N5 | Another request that gets `passkey_suspect` after a rotation is sent once more (rule 14) | TRUE | The second `if` in the error handler has no test of this code |
| N6 | The redirect test reads the page's address, not the request's path (rule 15) | TRUE | `window.location.pathname.startsWith('/login')` |
| N7 | 183 calls on the shared instance by the quoted command (rule 22) | TRUE | Recounted: 183 |
| N8 | 7 calls on `guestApi` (rule 22) | TRUE | `/ticket`, `/replies`, `/attachments`, `/fields`, `/tickets`, `/follow-up`, `/resend` |
| N9 | `seg(` on 102 lines, 141 uses (rule 22) | TRUE | Recounted, `seg.ts` left out |
| N10 | "Each guest call adds `Authorization: Guest <token>`" (rule 29) | WRONG | Four of the seven calls pass `auth(token)`: `getGuestTicket`, `addGuestReply`, `uploadGuestAttachment`, `createGuestFollowUp`. Three send no `Authorization` header because the guest has no token yet: `listGuestFields`, `createGuestTicket`, `resendGuestLink` |
| N11 | "the module maps that `404` to `GuestLinkInvalid`" (rule 29) | WRONG | Only `getGuestTicket` throws `GuestLinkInvalid`, and it does so for any failure, not only a `404` (a bare `catch`). `addGuestReply` maps nothing: the axios error reaches the page. `uploadGuestAttachment` maps a `404`, and every other failure, to `GuestUploadRefused`. `createGuestFollowUp` maps every failure but a `429` to `GuestFollowUpRefused` |
| N12 | A `429` on the follow-up call maps to `GuestFollowUpRateLimited` (rule 29) | TRUE | `guest.ts` line 138 |
| N13 | A `401` on a guest call does not redirect (rule 29) | TRUE | No interceptor on `guestApi` |
| N14 | `deleteIfPresent` treats a `404` with the code `not_found` as success and throws anything else (rule 30) | TRUE | `admin.ts` line 17; the comment names `no_such_route` as the other `404` |
| N15 | Ten delete calls use it (rule 30) | TRUE | 11 matches for `deleteIfPresent(`, one of them the declaration |
| N16 | `site-config` uses 5 minutes; the policy query in `AfterUpgradePage` uses `Infinity` (rule 31) | TRUE | `useSiteBranding.ts` line 22; `AfterUpgradePage.tsx` line 341, inside `AfterUpgradePage` |
| N17 | `retry: 1`, `staleTime: 30_000`; 22 non-test lines set `retry: false` (rule 25) | TRUE | `App.tsx` lines 7 to 14; recounted 22 |
| N18 | A save invalidates `site-config`, `security-warnings`, `me` and the settings key (rule 26) | TRUE | `useSettingsDraft.ts` lines 233 to 241 |
| N19 | One pending promise; `settle` answers all (rule 28) | TRUE | `reauth.ts` |
| N20 | State diagram: the `401 not retried` edge names no rotation, already retried, the login call and a rotating call's own answer (Flows) | TRUE | Matches the four tests of the retry branch |
| N21 | The shared client adds no `Authorization` header; the session cookie is the only credential for a signed-in person (Security notes) | TRUE | `client.ts` sets only `Content-Type` |
| N22 | 16 non-test files in `frontend/src/api/` (Interfaces) | TRUE | Counted 16, the names as listed |
| N23 | The query key examples in the second open question exist (Open questions) | TRUE | `ticketAudit`, `statusHistory`, `ctiFieldsResolved`, `adminAudit`, `ticket-tags`, `group-members` all found |

## Gap list

1. Rule 21 still cites the test "finds the helper modules", which only checks that the file list is not empty. The scan is the `it.each(files)` test titled `%s` in the same describe. The rule also reads "and fail unless"; it should read "and fails unless".
2. `GuestUploadRefused` and `GuestFollowUpRefused` are not named anywhere in the note.
3. Still open from the first round: no list of the query keys a page must use to be invalidated by another page.
4. Rule 31 names two of the overrides. There are 17 non-test `staleTime` lines outside `App.tsx`; the note says so in general terms only.

## Diagram check

Sequence diagram: unchanged and right. State diagram: the first-round note is applied (N20).

## Required fixes

1. Rule 29, old: `Each guest call adds `Authorization: Guest <token>`` New: `The four calls made with a guest link (`getGuestTicket`, `addGuestReply`, `uploadGuestAttachment`, `createGuestFollowUp`) add `Authorization: Guest <token>`. The three made before a guest has a link (`listGuestFields`, `createGuestTicket`, `resendGuestLink`) send no `Authorization` header`
2. Rule 29, old: `The server answers `404` for every reason a token does not work, and the module maps that `404` to `GuestLinkInvalid`. A `429` on the follow-up call maps to `GuestFollowUpRateLimited`` New: `The server answers `404` for every reason a token does not work. `getGuestTicket` turns any failure into `GuestLinkInvalid`. `addGuestReply` maps nothing; the page gets the axios error. `uploadGuestAttachment` turns every failure into `GuestUploadRefused`, with the server's message when the answer is not a `404` and has one. `createGuestFollowUp` turns a `429` into `GuestFollowUpRateLimited` and every other failure into `GuestFollowUpRefused``, and cite `frontend/src/api/guest.ts#GuestUploadRefused` and `#GuestFollowUpRefused`.
3. Security notes, old: `The guest API module adds `Authorization: Guest <token>` to guest calls` New: `The guest API module adds `Authorization: Guest <token>` to the four calls made with a guest link (rule 29)`
4. Rule 21, old: `and fail unless` New: `and fails unless`.

## What I could not check

- No test was run; test titles were matched by reading the files.
- The server side of the guest `404` (that every dead token answers `404`) is taken from the comment in `guest.ts`; the guest handlers were not traced.
- The server side of the rotation was not traced; the note links to another note for it.

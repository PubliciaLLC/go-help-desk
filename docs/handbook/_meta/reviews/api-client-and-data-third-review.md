---
title: "Review: api-client-and-data (third review)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: api-client-and-data (third review)

Third accuracy review of [[api-client-and-data]] at the pinned commit, after the first review ([[api-client-and-data-review]], FAIL), the second ([[api-client-and-data-recheck-review]], FAIL) and a rewrite. Reviewer: Fable. The rule numbers moved in the rewrite; this record uses the numbers of the note as it stands now. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 36 claims checked: 0 wrong, 2 imprecise, 0 unverifiable (5.6%).

Every finding of the first two reviews is fixed, and each fix is true in the code. Every number in the note was recounted and is right. Two statements say more than the code does. One of them is about a cookie, so it must be fixed before the note is marked reviewed; the replacement text is under Required fixes.

Method: code read at the worktree HEAD. No test was run. Files opened whole: `frontend/src/api/client.ts`, `guest.ts`, `seg.ts`, `frontend/src/lib/reauth.ts`, `frontend/src/App.tsx`. Read in part: `admin.ts` (`deleteIfPresent`, its ten callers, `emailTemplateProblems`, `securityWarningsQuery`), `tickets.ts`, `pathSegments.test.ts`, `admin.test.ts`, `client.test.ts`, `client.reauth.test.ts`, `guest.test.ts`, `lib/returnTo.ts`, `lib/useFilterLookups.ts`, `lib/useRequesterById.ts`, `useSettingsDraft.ts`, `ReauthDialog.tsx`, the two ticket pages, `ReportsPage.tsx`, `DashboardPage.tsx` and every non-test line that sets `staleTime`. A script matched all 44 cited test titles and all cited symbols against their files.

## Earlier findings

| Review | Finding | State now | True in the code? |
|---|---|---|---|
| First, 1 | Every call uses `api` | Introduction, rules 1 and 27 | Yes. Two `axios.create` calls under `frontend/src/api` |
| First, 2 | Two response interceptors | Rule 2 | Yes. One `response.use(onOk, onError)` |
| First, 3 | Notices cleared under `/login` too | Rules 14 and 16 | Yes. `clearDismissedNotices()` runs before the `/login` test |
| First, 4 | Nothing exempts `passkey_suspect` from a resend | Rule 15 | Yes. The retry branch never reads that code |
| First, 5 | 182 calls | Rule 23 | Yes. Recounted 183 |
| Second, N10 | "Each guest call adds `Authorization: Guest <token>`" | Rule 28: four with, three without | Yes. `auth(token)` is passed by `getGuestTicket`, `addGuestReply`, `uploadGuestAttachment`, `createGuestFollowUp` only |
| Second, N11 | The module maps the `404` to `GuestLinkInvalid` | Rule 29: per-call mapping | Yes. Each of the seven calls read; the mapping is as stated |
| Second, fix 3 | Security notes echo | Reworded, cites rule 28 | Yes |
| Second, fix 4 | "and fail unless" | Rule 22: "fails unless" | Yes |
| Second, gap 1 | Rule cites "finds the helper modules" for the scan | Rule 22 names the `it.each(files)` test titled `%s` and says what the other test checks | Yes |
| Second, gap 2 | `GuestUploadRefused`, `GuestFollowUpRefused` not named | Rule 29 names and cites both | Yes |
| Second, gap 3 | No map of which page invalidates which key | Stated as an open question, with the 45 literal first elements | The list matches a recount exactly |
| Second, gap 4 | Only two `staleTime` overrides named | Rule 32 lists all 17 lines by key | Yes, see C27 |

## Claims

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| C1 | Base URL `/api/v1`, `withCredentials: true`, default JSON content type; the test pins the first two only (rule 1) | TRUE | `client.ts#api`; `client.test.ts` lines 173 to 178 |
| C2 | One request interceptor; one response interceptor with two handlers; both settle first (rule 2) | TRUE | `client.ts` lines 102 to 119 |
| C3 | The path is the `url` up to the first `?` or `#`, matched exactly (rule 3) | TRUE | `pathOf`, `ROTATING_PATHS.includes`; the test table has `/me/passkeys/register/finish?name=Laptop` |
| C4 | Nine rotating paths; `/me/password` for `PATCH` only (rule 4) | TRUE | `ROTATING_PATHS` has nine entries; `rotatesSession` |
| C5 | Three proof paths (rule 5) | TRUE | `PROOF_PATHS` |
| C6 | A rotating call is counted once when it settles, either way; waiters are released at zero (rule 6) | TRUE | `settleRotation`, `rotationsSettled` |
| C7 | Step-up branch runs first and always returns (rule 7) | TRUE | lines 124 to 141: three returns |
| C8 | Late resend: `_proofsAtSend` differs from `rotations`, no `_lateResent`; no dialog (rule 8) | TRUE | lines 132 to 135 |
| C9 | Dialog, `_reauthRetried`, cancel gives the original 403, a refused late resend asks once (rule 9) | TRUE | lines 136 to 140; the request interceptor resets `_proofsAtSend` on the resend |
| C10 | Session retry conditions (rule 11) and their negation (rule 12) | TRUE | lines 146 to 156 |
| C11 | Refused proof codes; `isRefusedProof` reads the code only (rule 13) | TRUE | `REFUSED_PROOF`, `isRefusedProof` |
| C12 | Sign-out order: clear notices, then store and redirect unless under `/login` (rule 14) | TRUE | lines 158 to 170; `rememberReturnTo` returns when `safeReturnPath` is null |
| C13 | `passkey_suspect` goes to `/login?error=passkey_suspect`; the pinned case is the passkey finish; nothing stops a resend for the code (rule 15) | TRUE | line 168; test at `client.reauth.test.ts` line 195 posts `/auth/local/passkey/finish` |
| C14 | The test is `window.location.pathname.startsWith('/login')` (rule 16) | TRUE | line 164 |
| C15 | `extractError`: envelope message, else axios message, else `String(err)` (rule 18) | TRUE | lines 203 to 209 |
| C16 | `extractErrorCode`; one other direct read of `error.code`, in `emailTemplateProblems`; no comparison of `extractError`'s result with a string (rule 19) | TRUE | `grep -rnE 'error\??\.code'` over non-test code: `admin.ts` line 1172 and `client.ts` line 198 only; no match for a comparison |
| C17 | "`AttachmentList` and `TicketDetailPage` use it" (rule 20) | **IMPRECISE** | Four non-test files call `apiRefusal`: `AttachmentList.tsx` line 879, `TicketDetailPage.tsx` line 389, `TicketListPage.tsx` line 473 and `ConnectPage.tsx` lines 241 and 303. The note names two as if they were all |
| C18 | `seg` encodes and throws for the empty string, `.` and `..` (rule 21) | TRUE | `seg.ts` |
| C19 | The scan: every `./*.ts` except `*.test.ts`, template literals that start with `/`, the part before `?`, each `${...}` must be `seg(\w+)` (rule 22) | TRUE | `pathSegments.test.ts` lines 115 to 138 |
| C20 | 183 lines on `api`; three `api.request(config)`; 7 calls on `guestApi`; two outside files, both `GET /groups`; `seg(` on 102 lines, 141 uses (rule 23) | TRUE | Recounted with the note's own commands: 183, 3, 7, 2 (`useFilterLookups.ts` line 42, `TicketDetailPage.tsx` line 58), 102, 141 |
| C21 | `GET` and `PATCH /admin/settings` in `admin.ts`; `GET /admin/settings/policy` in `settingsPolicy.ts` (rule 24) | TRUE | `admin.ts` lines 447 and 457; `settingsPolicy.ts` line 20 |
| C22 | `createTicket` and `addReply` send `format: "markdown"`; the two test titles exist (rule 25) | TRUE | `tickets.ts` lines 107 and 209; `tickets.test.ts` lines 62 and 82 |
| C23 | `deleteIfPresent`: `404` with `not_found` resolves, anything else is thrown; ten callers, as named (rule 26) | TRUE | `admin.ts` lines 12 to 20; ten call sites; the test table has the same ten |
| C24 | Rule 27 (`guestApi` as created) and rule 28 (four calls with the header, three without; paths and bodies) | TRUE | `guest.ts` |
| C25 | Per-call failure mapping (rule 29) | TRUE | `guest.ts` lines 46 to 53, 66 to 81, 133 to 141 |
| C26 | `createGuestTicket` returns the tracking number and passes the notice; `resendGuestLink` catches nothing (rule 30) | TRUE | lines 116 to 122 and 146 to 148 |
| C27 | `retry: 1`, `staleTime: 30_000`; 22 lines with `retry: false`; 17 `staleTime` lines outside `App.tsx`, by key (rules 31 and 32) | TRUE | Recounted 22 and 17. Each of the 17 lines read: the keys and values are as listed |
| C28 | The KPI query retries at most once, never for a `400`, `retryDelay: 300` (rule 31) | TRUE | `ReportsPage.tsx` lines 44 and 68 to 69 |
| C29 | `SETTINGS_KEY` is `['admin', 'settings']`; a save invalidates three keys and, awaited, `SETTINGS_KEY` (rule 33) | TRUE | `useSettingsDraft.ts` lines 7 and 233 to 241 |
| C30 | Polling every 60 seconds only while the data holds an SLA; no test pins it (rule 34) | TRUE | `TicketListPage.tsx` line 279, `TicketDetailPage.tsx` line 246; no test names `refetchInterval` |
| C31 | The re-authentication request module and the dialog's use of it (rule 35) | TRUE | `reauth.ts`; `ReauthDialog.tsx` lines 41, 51, 89, 138 |
| C32 | "`guestApi` ... which sends no cookie" (introduction) | **IMPRECISE** | The code fact is that `guestApi` does not set `withCredentials` (rule 27 says exactly that, and is right). `withCredentials` only governs cross-origin requests. The page and the API are one origin, so a browser that holds a session cookie attaches it to a guest call as well. The comment in `guest.ts` says "a guest has no session to send", which is the true form |
| C33 | 16 non-test files in `frontend/src/api/`, as named (Interfaces) | TRUE | Counted 16; names match |
| C34 | The 45 literal first elements of `queryKey` (Open questions) | TRUE | `grep -rhoE "queryKey: \['[^']+'"` over non-test code gives the same 45, in the same order |
| C35 | Both diagrams (Flows) | TRUE | See Diagram check |
| C36 | Every `(test: ...)` title and `(src: ...)` symbol in the note exists in its file | TRUE | Script: 44 titles and all symbols found |

## Gap list

1. Rule 8 does not say that a rotating call settles itself before the step-up test. So a rotating call that is not a proof call (`PATCH /me/password`, the enrolment and passkey-registration calls) and is refused with `403 reauth_required` always takes the late-resend branch first: it is sent a second time without a dialog, and only a refusal of that resend opens the dialog. A rebuilder who follows rules 2 and 8 in order gets this, but nobody is told to expect it. No test pins it.
2. Rule 20: "No test pins it" is true only of a direct call; component tests may reach `apiRefusal` through the four callers. Say "No test calls it directly", as rule 19 does.
3. The note does not say what the session cookie's path is, so a reader cannot tell from this note that guest calls can carry it (C32). The server side of the guest routes was not traced here.

## Diagram check

Sequence diagram: matches lines 124 to 141 of `client.ts`. The late resend and the dialog are the two branches; "a 403 reauth_required runs this handler again" is right, because the resend is a new pass through both interceptors. State diagram: the five edges out of `Sent` match the three `if` blocks in order; the caption's definition of "retry allowed" matches rule 11.

## Required fixes

1. Introduction. Old: `which sends no cookie and has no interceptors, so a guest is never redirected to `/login`` New: `which does not set `withCredentials` and has no interceptors, so a guest is never redirected to `/login`. The page and the API are one origin, so a browser that holds a session cookie still attaches it; the guest calls authenticate with the `Authorization: Guest` header (rule 28), not with a cookie`
2. Rule 20. Old: `` `AttachmentList` and `TicketDetailPage` use it. No test pins it. `` New: `` `AttachmentList`, `TicketDetailPage`, `TicketListPage` and `ConnectPage` use it. No test calls it directly. ``
3. Rule 8 (recommended). Add: `A rotating call counts itself: it settles before this test runs, so a rotating call that is not a proof call and is refused with `403 reauth_required` is sent again once before any dialog opens.`

## What I could not check

- No test was run; titles and bodies were read.
- Whether the server's guest routes ignore a session cookie that arrives with a guest call. The note does not claim either way.
- The server side of the rotation (the old session row deleted before the answer). The note says it does not trace it.

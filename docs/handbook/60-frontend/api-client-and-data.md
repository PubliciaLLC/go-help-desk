---
title: API client and data fetching
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - frontend/src/api/**
  - frontend/src/lib/reauth.ts
  - frontend/src/lib/noticeDismissal.ts
  - frontend/src/lib/returnTo.ts
  - frontend/src/lib/useFilterLookups.ts
  - frontend/src/App.tsx
  - frontend/src/components/ReauthDialog.tsx
  - frontend/src/hooks/useSiteBranding.ts
  - frontend/src/pages/TicketListPage.tsx
  - frontend/src/pages/TicketDetailPage.tsx
  - frontend/src/pages/admin/settings/useSettingsDraft.ts
design_sections: []
migrations: []
openapi_tags: []
aliases: [axios client, 401 handling, 403 reauth]
---
# API client and data fetching

Every call a signed-in page makes to the REST API goes through one axios instance, `api`, in `frontend/src/api/client.ts`. Guest calls use a second instance, `guestApi`, in `frontend/src/api/guest.ts` (base URL `/api/v1/guest`), which does not set `withCredentials` and has no interceptors, so a guest is never redirected to `/login`. The page and the API are one origin, so a browser that holds a session cookie still attaches it; the guest calls authenticate with the `Authorization: Guest` header (rule 28), not with a cookie. The shared instance sends the session cookie, and its response interceptor decides what a `401` or a `403 reauth_required` means for the page in front of the person. The React Query layer (TanStack Query) caches the answers. This note covers the client's rules, the way the API modules build paths, and the query conventions the pages follow. The re-authentication dialog is opened by the client and drawn by `ReauthDialog`.

**Spec:** `DESIGN.md` describes the sign-in and step-up behaviour that the client implements (the fresh-proof rules are in [[fresh-proof-reauth]]). The client's rules here come from the code and its tests. DESIGN.md wins on conflict.

## Scope

In: the axios instances and the shared instance's interceptors, the rotating and proof path lists, the 401 and 403 handling, the error helpers, the path-segment helper, the API modules, the React Query defaults and key conventions, and the re-authentication request module.
Out: the server routes the modules call ([[route-map]], [[api-conventions]], [[error-codes]]); the stores the answers update ([[state-stores]]); the guards that call `/me` before a page loads ([[routing-and-guards]]).

## Concepts

- **Rotating call**: a request whose answer replaces the session cookie (a password change, a second-factor check, a passkey step, an enrolment step). The comment in `client.ts` says the server deletes the old session row before it answers such a call, so a request already on its way with the old cookie can get `401`. This note does not trace the server side; see [[sessions-and-jwt]].
- **Proof call**: a request that is the proof itself (`/me/reauth`, the second-factor verify, the passkey finish). It never opens the re-authentication dialog, because it would wait on itself.
- **Step-up**: the server refuses a sensitive change with `403 reauth_required` until the person proves who they are again. See [[glossary#Fresh proof]].
- **Rotation counter**: two module variables in `client.ts`. `rotations` counts the rotating calls that have settled; `inFlight` counts those still on their way. Each request records `rotations` on its own config (`_proofsAtSend`) when it is sent.

## Data

Not applicable: the client holds no database tables. Its only persistent browser state is listed in [[state-stores]].

## Rules

The shared instance

1. Every API call except the guest calls uses one axios instance with base URL `/api/v1`, credentials sent with the request (`withCredentials: true`), and a default `Content-Type: application/json` header. The cited test pins the base URL and `withCredentials`; no test pins the header. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.test.ts#"is configured for the versioned API and sends cookies")
2. The instance has one request interceptor and one response interceptor with two handlers (success and error). The request interceptor records `rotations` on the request (`_proofsAtSend`), marks a rotating call (`_rotates`), and adds one to `inFlight` for it. Both response handlers first settle a rotating call (rule 6). (src: frontend/src/api/client.ts#api)
3. Paths are matched on the request's `url` up to the first `?` or `#`: the query string and the fragment are cut before the match, and the match is exact, not a prefix. (src: frontend/src/api/client.ts#pathOf) (test: frontend/src/api/client.reauth.test.ts#"counts %s %s as a rotation")
4. Nine paths are rotating: `/me/reauth`, `/auth/local/mfa/verify`, `/auth/local/passkey/start`, `/auth/local/passkey/finish`, `/me/password`, `/me/mfa/enroll`, `/me/mfa/enroll/confirm`, `/me/passkeys/register/start` and `/me/passkeys/register/finish`. `/me/password` counts only for `PATCH`; the other eight count for any method. A `DELETE` on `/me/passkeys/{id}`, for any id, also counts as a rotation, because a passkey removal can move the session epoch (matched by the `PASSKEY_DELETE` pattern in `rotatesSession`). A `GET` on that path does not. (src: frontend/src/api/client.ts#ROTATING_PATHS) (src: frontend/src/api/client.ts#rotatesSession) (test: frontend/src/api/client.reauth.test.ts#"counts %s %s as a rotation")
5. Three paths are proof calls: `/me/reauth`, `/auth/local/mfa/verify` and `/auth/local/passkey/finish`. A proof call never opens the dialog. (src: frontend/src/api/client.ts#PROOF_PATHS) (src: frontend/src/api/client.ts#isProofCall) (test: frontend/src/api/client.reauth.test.ts#"does not open the dialog for the calls that prove it, which would wait on themselves")
6. A rotating call is counted once, when it settles, whether it succeeded or failed: the handler clears `_rotates`, adds one to `rotations` and takes one from `inFlight`. When `inFlight` reaches zero, every request waiting on `rotationsSettled()` is released. `rotationsSettled()` resolves at once when nothing is in flight. (src: frontend/src/api/client.ts#settleRotation) (src: frontend/src/api/client.ts#rotationsSettled) (test: frontend/src/api/client.reauth.test.ts#"counts %s %s as a rotation when it is refused too")
6a. `rotationCount()` returns how many rotating calls have settled in this tab. It rises by one per settled call, whether the call succeeded or failed, and by nothing else. The passkey add reads it to tell whether registration options fetched earlier are still usable: a settled rotating call since then (a key removed or added, a password change, another step-up) makes them unusable, because each one can replace the single challenge the server stages per session. The reading is taken after the start returns, not before it: the start settles one rotation of its own, so a reading taken before the call would already be stale. A rotation from elsewhere that settles inside that window is counted in as well, and is not caught by this check; the server's refusal at finish still stops the add. A second counter, `proofsAnswered()`, rises by one each time a "Confirm it's you" dialog is answered with a proof and the refused request is sent again. The registration fetch compares two of its readings to report `proved`, and a plain add that was given `proved` holds its options for another click rather than calling `create` in the gesture that answered the dialog (rule 30 of passkeys.md).

The error handler, in the order it runs

7. Step-up first. A `403` whose code is `reauth_required`, on a request that is not a proof call and does not carry `_reauthRetried`, is handled here and never reaches the `401` rules. (src: frontend/src/api/client.ts#api)
8. Late refusal. If a rotating call has settled since the request was sent (`_proofsAtSend` differs from `rotations`) and the request does not carry `_lateResent`, the client sets `_lateResent` and sends the same request again at once, without a dialog. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.reauth.test.ts#"is sent again without a second dialog")
9. Otherwise the client asks the shared re-authentication request (`reauth.request()`). When the person proves it, the client sets `_reauthRetried` and sends the same request again; when they cancel, the page gets the original `403`. A `403 reauth_required` on the request sent after the dialog is final, because it carries `_reauthRetried`. A late resend (rule 8) that is refused again opens the dialog, once. (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/reauth.ts#reauth) (test: frontend/src/api/client.reauth.test.ts#"opens the dialog, and sends the request again once the person has proved it") (test: frontend/src/api/client.reauth.test.ts#"asks only once for one request: a second refusal after the retry is the answer") (test: frontend/src/api/client.reauth.test.ts#"still asks, once, when the resend is refused as well")
10. Requests refused at the same moment share one dialog, and each is sent again when the person proves it. (src: frontend/src/lib/reauth.ts#reauth) (test: frontend/src/api/client.reauth.test.ts#"shares one dialog between requests refused at once, and sends both again")
10a. Cleanup redirect. A `403` whose error code is `mfa_cleanup_required` (a restricted session, S1) sends the browser to `/mfa-cleanup`, unless the page is already under `/mfa-cleanup`. Before it redirects, it stores the current path and query for the next return (`rememberReturnTo`). The request is then rejected with the same error, and no dialog opens. It runs after the step-up branch (rules 7 to 10) and before the session retry (rule 11). (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/returnTo.ts#rememberReturnTo) (test: frontend/src/api/client.mfa-cleanup.test.ts#"sends the browser to the cleanup screen and remembers where it was") (test: frontend/src/api/client.mfa-cleanup.test.ts#"does not send the cleanup screen to itself")
11. Session retry. A `401` is sent again, once, when all of these hold: its code is not a refused proof (rule 13); it does not carry `_sessionRetried`; it is not the answer to a rotating call itself; its path is not `/auth/local/login`; and either a rotating call has settled since it was sent, or a rotating call is in flight when the `401` is handled. The client sets `_sessionRetried`, waits for `rotationsSettled()`, and sends the same request again, which carries the new cookie. (src: frontend/src/api/client.ts#api) (src: frontend/src/api/client.ts#NO_SESSION_RETRY) (test: frontend/src/api/client.reauth.test.ts#"is retried once when the request was sent before a proof resolved, and is not a sign-out") (test: frontend/src/api/client.reauth.test.ts#"waits for a rotation that is still in flight, then retries once")
12. So a `401` is not sent again for the login call (`/auth/local/login`), for a rotating call's own answer, for a request already sent again once under rule 11, for a refused proof, or when no rotation settled since the request was sent and none is in flight. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.reauth.test.ts#"does not send a sign-in request again after a proof") (test: frontend/src/api/client.reauth.test.ts#"signs out when the second answer is 401 too") (test: frontend/src/api/client.reauth.test.ts#"signs out for a request sent after the proof")
13. A refused proof is a failure whose error code is `invalid_mfa_code` or `assertion_refused`; `isRefusedProof` reads the code only, and the two `401` branches check the status. A `401` refused proof keeps the session: the client does not clear notices, store a path or redirect. (src: frontend/src/api/client.ts#REFUSED_PROOF) (src: frontend/src/api/client.ts#isRefusedProof) (test: frontend/src/api/client.test.ts#"does not redirect on %s") (test: frontend/src/api/client-return-to.test.ts#"stores nothing for a refused proof, which keeps the session")
14. Sign-out. A `401` that is not a refused proof and was not sent again under rule 11 clears the dismissed notices (`clearDismissedNotices`). Then, unless the page the person is on is under `/login` (rule 16), it stores the current path and query for the next sign-in (`rememberReturnTo`, which stores nothing for a value that is not a safe path on this site) and sets the window location to `/login`. (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/noticeDismissal.ts#clearDismissedNotices) (src: frontend/src/lib/returnTo.ts#rememberReturnTo) (test: frontend/src/api/client.test.ts#"clears hidden server notices on 401, before the redirect") (test: frontend/src/api/client-return-to.test.ts#"stores the path and the query before it navigates to /login")
15. When the error code of that `401` is `passkey_suspect`, the redirect goes to `/login?error=passkey_suspect` instead. The pinned case is the passkey finish call, which is a rotating call and so is not sent again (rule 12). The code has no rule of its own that stops a resend for this code, so another request that gets this code after a rotation is sent once more under rule 11. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.reauth.test.ts#"is not sent again, and the sign-in page is told why")
16. The redirect test reads the page the person is on (`window.location.pathname`), not the request's path, and is a plain prefix test on the string `/login`. So `/login`, `/login/reset`, and any other path that starts with those six characters do not redirect or store a path; the notices are still cleared. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.test.ts#"does not redirect when already on the login page") (test: frontend/src/api/client.test.ts#"does not redirect from a nested login path") (test: frontend/src/api/client-return-to.test.ts#"stores nothing on the login page, which does not redirect either")
17. A failure that is not a `401` does not clear notices, store a path or redirect, with one exception: a `403 mfa_cleanup_required` stores the path and redirects (rule 10a). A failure the client does not send again is rejected again with the same error object, so the caller still sees it; a request the client sends again settles with the answer to the resend. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.test.ts#"leaves non-401 failures alone") (test: frontend/src/api/client.test.ts#"re-rejects so callers still see the failure") (test: frontend/src/api/client.reauth.test.ts#"leaves other 403s alone")

Error helpers and paths

18. `extractError` returns the server's message from the error envelope (`error.message`), or the axios message when the envelope or its message is missing. Anything that is not an axios failure is converted with `String(err)`. (src: frontend/src/api/client.ts#extractError) (test: frontend/src/api/client.test.ts#"prefers the server message from the error envelope") (test: frontend/src/api/client.test.ts#"falls back when the envelope is present but the message is missing") (test: frontend/src/api/client.test.ts#"stringifies a non-axios error rather than throwing")
19. `extractErrorCode` returns the envelope's `error.code`, or an empty string when there is none or the error is not an axios failure. It is the way the code compares error codes; a grep of non-test code finds no comparison of `extractError`'s message with a string. One function reads `error.code` from the envelope directly: `emailTemplateProblems` in `admin.ts`. (src: frontend/src/api/client.ts#extractErrorCode) (src: frontend/src/api/admin.ts#emailTemplateProblems) No test calls it directly; the interceptor tests use it through the handler.
20. `apiRefusal` returns `{ status, message }` from a failed axios call: the HTTP status and the envelope's message, the message `undefined` when the body has no envelope message. For anything that is not an axios failure it returns `{}`. A caller can so tell a proxy's `503` with no body from a server message. `AttachmentList`, `TicketDetailPage`, `TicketListPage` and `ConnectPage` use it. No test calls it directly. (src: frontend/src/api/client.ts#apiRefusal)
21. `seg(v)` returns `encodeURIComponent(v)`, one URL-encoded path segment. It throws for the empty string, `.` and `..`, which a browser would collapse or resolve as a directory move. (src: frontend/src/api/seg.ts#seg) (test: frontend/src/api/pathSegments.test.ts#"encodes what would otherwise leave its segment") (test: frontend/src/api/pathSegments.test.ts#"refuses %j")
22. A test reads every `.ts` file directly in `frontend/src/api/` except `*.test.ts` as text. In each template literal that starts with `/`, it takes the part before the first `?` and fails unless each `${...}` in it is exactly `seg(name)` with one identifier argument. That scan is the `it.each(files)` test titled `%s` in the describe cited here; the test "finds the helper modules" in the same describe only checks that `admin.ts`, `tickets.ts`, `apikeys.ts` and `passkeys.ts` are in the list. (test: frontend/src/api/pathSegments.test.ts#"every API helper routes path values through seg")
23. The API modules hold 184 lines that call the shared instance (counted: `grep -rnE 'api\.(get|post|patch|put|delete)' frontend/src/api`, test files left out). `client.ts` adds three `api.request(config)` resends in its interceptor. `guest.ts` holds 7 calls on `guestApi`. Outside `frontend/src/api/`, two files call `api` directly, both `GET /groups`: `useFilterLookups` and `listGroupsShared` in `TicketDetailPage.tsx`. `seg(` is used on 102 lines (141 uses), not counting its definition in `seg.ts`. Each module groups one area of the REST API (for example `tickets.ts`, `admin.ts`, `apikeys.ts`, `passkeys.ts`, `connections.ts`). (src: frontend/src/api/tickets.ts#listTickets) (src: frontend/src/lib/useFilterLookups.ts#useFilterLookups) (src: frontend/src/pages/TicketDetailPage.tsx#listGroupsShared)
24. The settings read and write are `GET /admin/settings` and `PATCH /admin/settings`, in `admin.ts`. The settings policy is `GET /admin/settings/policy`, in `settingsPolicy.ts`. (src: frontend/src/api/admin.ts#getSettings) (src: frontend/src/api/admin.ts#updateSettings) (src: frontend/src/api/settingsPolicy.ts#getSettingsPolicy)
25. `createTicket` and `addReply` send `format: "markdown"` with the text. (src: frontend/src/api/tickets.ts#createTicket) (src: frontend/src/api/tickets.ts#addReply) The tests `always sends format "markdown"` and `always sends format "markdown" with the description (#443)` in `frontend/src/api/tickets.test.ts` pin this; their titles have quotes that the citation form cannot quote.
26. `deleteIfPresent` in `admin.ts` runs a `DELETE` (with a body when one is given) and resolves when the answer is a `404` whose error code is `not_found`: the row is already gone. Any other failure is thrown again, including a `404` with another code, such as the router's `no_such_route`. Ten delete functions use it: `deleteGroup`, `removeGroupScope`, `deleteCategory`, `deleteType`, `deleteItem`, `deleteOAuthClient`, `deleteAPIKey`, `deleteCategoryAssignment`, `deleteTypeAssignment` and `deleteItemAssignment`. (src: frontend/src/api/admin.ts#deleteIfPresent) (test: frontend/src/api/admin.test.ts#"deletes treat a not_found 404 as already gone")

The guest instance

27. `guestApi` is `axios.create({ baseURL: '/api/v1/guest' })`: no `withCredentials`, no default headers, and no interceptors. A `401` on a guest call therefore neither retries nor redirects. (src: frontend/src/api/guest.ts#guestApi)
28. The four calls made with a guest link add `Authorization: Guest <token>` (`auth(token)`): `getGuestTicket` (`GET /ticket`), `addGuestReply` (`POST /replies` with `format: "markdown"`), `uploadGuestAttachment` (`POST /attachments`, multipart field `file`) and `createGuestFollowUp` (`POST /follow-up`). The three made before a guest has a link send no `Authorization` header: `listGuestFields` (`GET /fields?category_id=...`), `createGuestTicket` (`POST /tickets` with `format: "markdown"`) and `resendGuestLink` (`POST /resend`). The token never goes in a path. (src: frontend/src/api/guest.ts#auth) (test: frontend/src/api/guest.test.ts#"sends it as an Authorization header under the Guest scheme") (test: frontend/src/api/guest.test.ts#"does the same when replying")
29. The comment in `guest.ts` says the server answers `404` for every reason a token does not work. The module maps failures per call. `getGuestTicket` turns any failure, of any status or none, into `GuestLinkInvalid`. `addGuestReply` maps nothing; the page gets the axios error. `uploadGuestAttachment` turns every failure into `GuestUploadRefused`: a `404` with a fixed sentence about a replaced link or uploads turned off, another axios failure with the server's message when the body has one, anything else with "The file could not be uploaded." `createGuestFollowUp` turns a `429` into `GuestFollowUpRateLimited` and every other failure into `GuestFollowUpRefused`. `listGuestFields`, `createGuestTicket` and `resendGuestLink` map nothing. (src: frontend/src/api/guest.ts#GuestLinkInvalid) (src: frontend/src/api/guest.ts#GuestUploadRefused) (src: frontend/src/api/guest.ts#GuestFollowUpRefused) (src: frontend/src/api/guest.ts#GuestFollowUpRateLimited) (test: frontend/src/api/guest.test.ts#"collapses every failure into one error") No test pins the upload and follow-up mappings in `guest.ts` itself.
30. `createGuestTicket` returns the tracking number only. When the answer has `custom_fields_saved: false` and a `notice`, it passes the notice to the optional `onNotice` callback. `resendGuestLink` catches nothing: its comment says it always resolves because the server answers `202` either way, but a failed request still rejects. (src: frontend/src/api/guest.ts#createGuestTicket) (src: frontend/src/api/guest.ts#resendGuestLink) (test: frontend/src/api/guest.test.ts#"a ticket filed whose custom field values could not be saved")

React Query

31. The React Query client is created once at module level in `App.tsx`, with `retry: 1` and `staleTime: 30_000` (30 seconds) for every query by default. Twenty-three non-test lines contain `retry: false` (counted: `grep -rn 'retry: false'` in `frontend/src`, tests left out). The KPI query in `ReportsPage` has a retry function instead: at most one retry, none for a `400`, with `retryDelay: 300`. (src: frontend/src/App.tsx#queryClient) (src: frontend/src/pages/ReportsPage.tsx#ReportsPage)
32. Seventeen non-test lines outside `App.tsx` set `staleTime` (counted: `grep -rn staleTime frontend/src`, tests left out). By key: `['site-config']` 5 minutes (`useSiteBranding`); `['security-warnings']` 5 minutes (`securityWarningsQuery` in `admin.ts`, and `MalwareScanningSection`); `['admin', 'settings', 'policy']` `Infinity` (`AfterUpgradePage`, `useStepUpKeys` in `primitives.tsx`, `MCPConnectionsSection`); `['requester', id]` 5 minutes; `['filter-categories']`, `['filter-types', ...]`, `['filter-items', ...]`, `['filter-staff']` and `['filter-groups']` 5 minutes each (`useFilterLookups`); `['dashboard', tz]` 60 seconds; `['reports', 'kpi', params]` 60 seconds; `['reauth', 'me']` 0 with `gcTime: 0` (`ReauthDialog`); and two `fetchQuery` calls with `staleTime: 0` (the field usage in `CustomFieldsPage`, the connection count in `ConnectionsSwitchOff`). (src: frontend/src/hooks/useSiteBranding.ts#useSiteBranding) (src: frontend/src/api/admin.ts#securityWarningsQuery) (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (src: frontend/src/lib/useFilterLookups.ts#useFilterLookups)
33. The settings dump is cached under the key `['admin', 'settings']` (`SETTINGS_KEY`). A successful save invalidates `['site-config']`, `['security-warnings']`, `['me']` and, awaited, `SETTINGS_KEY`. TanStack Query matches an invalidation key as a prefix unless `exact` is set, so the last call also invalidates `['admin', 'settings', 'policy']`. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#SETTINGS_KEY)
34. The ticket list (`['tickets', params]`) and the ticket detail (`['ticket', id]`) poll every 60 seconds, and only while the last data holds an SLA: the list when any ticket on the page has a non-null `sla`, the detail when its own `sla` is not null. Otherwise `refetchInterval` is `false`. (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage) No test pins the polling interval.
35. The re-authentication request module keeps one pending promise. Any caller who asks while one is pending gets the same promise, and `settle(proved)` answers all of them at once and clears it; a `settle` with nothing pending does nothing, and the next `request()` starts a new promise. Subscribers are told when it opens and when it closes; `ReauthDialog` reads `isOpen` through them and calls `settle(true)` after a proof call succeeds, `settle(false)` on cancel. (src: frontend/src/lib/reauth.ts#reauth) (src: frontend/src/components/ReauthDialog.tsx#ReauthDialog) (test: frontend/src/lib/reauth.test.ts#"is one pending promise however many ask") (test: frontend/src/lib/reauth.test.ts#"ignores a settle with nothing pending")

## Edge cases

1. A password change (`PATCH /me/password`) rotates the session; a `GET` to the same path does not, so a `401` that arrives after such a `GET` signs the person out. (src: frontend/src/api/client.ts#rotatesSession) (test: frontend/src/api/client.reauth.test.ts#"does not count a call that does not rotate the session")
2. A rotation is still in flight when another request gets `401`: that request waits for the rotation to settle, then is sent once more. (test: frontend/src/api/client.reauth.test.ts#"waits for a rotation that is still in flight, then retries once")
3. The request is refused with `401` again after the wait: the person is signed out. (test: frontend/src/api/client.reauth.test.ts#"signs out when the request is refused again after waiting for the rotation")
4. A rotating call that the server refuses (for example a passkey finish answered `400 assertion_refused`) still counts as a rotation. (test: frontend/src/api/client.reauth.test.ts#"counts %s %s as a rotation when it is refused too")
5. The person cancels the re-authentication dialog: the page gets the original `403`. (test: frontend/src/api/client.reauth.test.ts#"gives the page the original refusal when the person cancels")
6. A second-factor code that is wrong gets `401 invalid_mfa_code`: the session is kept, nothing is stored and no redirect happens. (test: frontend/src/api/client-return-to.test.ts#"stores nothing for a refused proof, which keeps the session")
7. A `401` on the login request itself (a wrong password) is not sent again, even after a rotation. (test: frontend/src/api/client.reauth.test.ts#"does not send a sign-in request again after a proof")
8. A hidden server notice is kept when a `401` only refuses a mistyped code. (test: frontend/src/api/client.test.ts#"keeps hidden notices when a 401 only refuses a mistyped code")
9. A `403` that is not `reauth_required` is left alone by the client. (test: frontend/src/api/client.reauth.test.ts#"leaves other 403s alone")
10. A multipart body is sent again unchanged after a re-authentication. (test: frontend/src/api/client.reauth.test.ts#"sends a multipart body again unchanged")
11. A `403 reauth_required` on a request sent after the last proof opens the dialog; the late resend of rule 8 applies only to a request sent before a rotation settled. (test: frontend/src/api/client.reauth.test.ts#"opens the dialog for a refusal of a request sent after the proof")
12. A guest link that fails for any reason, including a network error, shows one error (`GuestLinkInvalid`), so the page cannot tell an expired link from a closed ticket. (test: frontend/src/api/guest.test.ts#"collapses every failure into one error")
13. A `403 mfa_cleanup_required` on a request made from the cleanup screen itself does not redirect, and the error still goes to the caller. (test: frontend/src/api/client.mfa-cleanup.test.ts#"does not send the cleanup screen to itself")

## Flows

```mermaid
sequenceDiagram
    participant P as Page
    participant C as api (axios)
    participant S as Server
    participant D as ReauthDialog
    P->>C: PATCH /admin/settings
    C->>S: request (records rotations as _proofsAtSend)
    S-->>C: 403 reauth_required
    C->>C: not a proof call, no _reauthRetried
    alt a rotating call settled since send, and no _lateResent
        C->>S: same request, _lateResent set, no dialog
        S-->>C: answer (a 403 reauth_required runs this handler again)
        C-->>P: that answer
    else otherwise
        C->>D: reauth.request() (one pending promise for all)
        alt person proves it
            D->>S: proof call through api (/me/reauth, MFA verify or passkey)
            D-->>C: reauth.settle(true)
            C->>S: same request, _reauthRetried set
            S-->>C: answer (a 403 now is final)
            C-->>P: that answer
        else person cancels
            D-->>C: reauth.settle(false)
            C-->>P: original 403
        end
    end
```

Caption: a step-up refusal on the shared instance: the late resend, the dialog and the resend. (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/reauth.ts#reauth) (src: frontend/src/components/ReauthDialog.tsx#ReauthDialog)

```mermaid
stateDiagram-v2
    [*] --> Sent
    Sent --> Done: 2xx
    Sent --> StepUp: 403 reauth_required, not a proof call, no _reauthRetried
    Sent --> Rejected: other non-401 failure, or 401 refused proof
    Sent --> Waiting: 401 retry allowed, and a rotation settled since send or one is in flight
    Sent --> SignedOut: 401 not a refused proof, retry not allowed or no rotation
    Waiting --> Sent: rotations settled, sent again with _sessionRetried
    SignedOut --> Rejected: notices cleared, path stored and redirect unless page is under /login
    Done --> [*]
    Rejected --> [*]
```

Caption: what one answer does on the shared instance, in the order the error handler runs. "Retry allowed" means no `_sessionRetried`, not a rotating call's own answer, and not `/auth/local/login` (rule 11). A resent request carries `_sessionRetried`, so its own `401` goes to SignedOut. StepUp is the sequence above. Every answer first settles a rotating call (rule 6). (src: frontend/src/api/client.ts#api)

## Interfaces

### REST

The client calls the routes of the REST API that the pages use. The routes and their operation IDs are in [[route-map]]; the envelope the client reads is in [[errors-and-envelope]].

### MCP tools

Not applicable: the page does not call MCP tools.

### UI

- `frontend/src/components/ReauthDialog.tsx#ReauthDialog`: the one dialog for step-up, mounted once in `App`.
- The API modules in `frontend/src/api/`: `admin.ts`, `apikeys.ts`, `auth.ts`, `client.ts`, `connections.ts`, `dashboard.ts`, `endUnverified.ts`, `guest.ts`, `passkeys.ts`, `preferences.ts`, `reports.ts`, `seg.ts`, `sessions.ts`, `settingsPolicy.ts`, `setup.ts`, `tickets.ts` and `types.ts` (17 non-test files). `endUnverified.ts` posts `POST /me/sessions/end-unverified`, the cleanup screen's action that ends the sessions which did not prove a factor (S1). (src: frontend/src/api/endUnverified.ts#endUnverifiedSessions)

## Configuration

Settings keys: none. Environment variables: none. The base URLs are fixed in code: `/api/v1` for the shared instance and `/api/v1/guest` for the guest instance. See [[env-vars]].

## Events and audit

Not applicable: the client writes no audit entries. The server audits the requests it makes.

## Security notes

- Path values in the API modules go through `seg` (rule 21). The scan in rule 22 is the check that keeps new calls in `frontend/src/api/` on that rule; it does not read files outside that folder.
- The `401` redirect stores the page the person was on in session storage; `safeReturnPath` checks the value when it is stored and again when it is read (see [[routing-and-guards]], rules 14 to 17).
- Step-up is enforced by the server. The dialog and the resend are a convenience; a request that the server refuses is still refused.
- The shared client adds no `Authorization` header. The guest API module adds `Authorization: Guest <token>` to the four calls made with a guest link (rule 28). The session cookie is the only credential for a signed-in person.

## Tests that pin it

- `frontend/src/api/client.test.ts`: the 401 interceptor, `extractError` and the instance configuration.
- `frontend/src/api/client.reauth.test.ts`: the 403 step-up, the late resend, the 401 after a rotation, passkey_suspect and the rotation counting.
- `frontend/src/api/client.mfa-cleanup.test.ts`: the 403 `mfa_cleanup_required` redirect (rule 10a).
- `frontend/src/api/client-return-to.test.ts`: what a 401 stores for the next sign-in.
- `frontend/src/lib/reauth.test.ts`: the shared request module.
- `frontend/src/api/pathSegments.test.ts`: `seg` and the scan of the API modules.
- `frontend/src/api/tickets.test.ts`: the `format` field on ticket writes.
- `frontend/src/api/admin.test.ts`: `deleteIfPresent` through the ten delete functions.
- `frontend/src/api/guest.test.ts`: the guest header, the one link error, the ticket notice and the resend.

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 The routes the client calls are in [[route-map]]; the client adds no route.
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: no settings or env vars read.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 The client, the dialog and the modules are named by path.
- [x] C8 Tests named above.
- [x] C9 Related ADR: none; the fresh-proof rules are in [[fresh-proof-reauth]].
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the rotating and proof path lists, the error handler's order (step-up, late resend, session retry, sign-out), the one-dialog rule, the guest instance and its error mapping, and the query defaults and overrides.

## Open questions

> [!question] The comment on the client says "the ticket pages poll every minute, so this is routine". The code polls only when the data holds an SLA (rule 34), and no test pins the interval. Which is meant is for the owner to say. The comment is at `frontend/src/api/client.ts`, in the block about rotating calls.

> [!question] The key conventions are mixed, and nothing enforces one style. The literal first elements of `queryKey` arrays in non-test code (a grep for `queryKey: ['...'`; keys built from constants such as `SETTINGS_KEY`, `ORG_CONNECTIONS_KEY` and `MY_CONNECTIONS_KEY` are not in it) are: `admin`, `ticket`, `ticketAudit`, `me`, `tickets`, `statusHistory`, `security-warnings`, `site-config`, `links`, `statuses`, `passkeys`, `groups`, `ctiFieldsResolved`, `ticket-tags`, `public-types`, `public-items`, `public-categories`, `group-members`, `assignable-staff`, `users`, `ticket-canned-responses`, `requester-lookup`, `replies`, `guest-ticket`, `customFields`, `attachments`, `tag-search`, `staff`, `setup`, `search-tickets`, `requester`, `reports`, `reauth`, `guest-fields`, `groups-shared`, `filter-types`, `filter-staff`, `filter-items`, `filter-groups`, `filter-categories`, `dashboard`, `ctiFields`, `categories`, `adminAuditActors` and `adminAudit`. A page invalidates another page's data only when it names the same key or a prefix of it; this note does not map which page invalidates which key.

> [!question] The path-segment scan (rule 22) covers only template literals that start with `/` in files directly in `frontend/src/api/`. A path built from a variable or by string concatenation, or a call outside that folder (rule 23), is not scanned. No test pins this gap; it is stated so a reviewer knows what the scan cannot see.

> [!question] `extractErrorCode` and `apiRefusal` have no test that calls them directly. The step-up and session tests reach `extractErrorCode` through the interceptor.

> [!question] `resendGuestLink`'s comment says "Always resolves", but the function catches nothing, so a network failure or a non-2xx answer rejects (rule 30). The only test covers a success.

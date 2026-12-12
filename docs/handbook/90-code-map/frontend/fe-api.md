---
title: "Code map: frontend/src/api"
type: package
area: code-map
owner_area: frontend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - frontend/src/api/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [fe-api, frontend api client, axios client code map]
---
# Code map: frontend/src/api

`frontend/src/api`

## Responsibility

This folder is the browser's only path to the REST API. One axios instance, `api`, sends every request to `/api/v1` with the session cookie, and its interceptors handle the three things the server asks of a browser: a step-up re-authentication (`reauth_required`), a session id that rotated under an in-flight request, and a session that has ended (401, which sends the person to `/login`). Each other module in the folder is a set of typed functions, one per route group, that call that instance and return the response data. The folder has no UI. Its only module-level state is the counters in `client.ts` that the interceptors read.

## Imports

- Allowed by the frontend rules: the axios instance, the shared types, and the helper modules in `frontend/src/lib` (`noticeDismissal`, `reauth`, `returnTo`), imported with the `@/` alias.
- Forbidden: React, the stores (`frontend/src/store`), and the pages and components. The API layer is below them. The import list for each module is in its source; this note did not measure it with a tool.

## Key modules

| Module | Lines | What it holds |
|---|---|---|
| `client.ts` | 274 | The `api` axios instance, the rotation and re-authentication interceptors, and the error helpers `extractErrorCode`, `extractError`, `apiRefusal` and `isRefusedProof`, and `rotationCount` and `proofsAnswered`, read-only counts of the settled rotations and of the proofs answered in the re-authentication dialog (src: frontend/src/api/client.ts#api) (src: frontend/src/api/client.ts#extractErrorCode) (src: frontend/src/api/client.ts#apiRefusal) (src: frontend/src/api/client.ts#isRefusedProof). |
| `types.ts` | 1,175 | Interfaces for the API's objects: tickets, users, settings, reports and so on. The file exports types only. |
| `admin.ts` | 1,200 | Functions for the administrator routes: users, groups, categories, statuses, settings, audit, webhooks, OAuth clients, email templates and SAML/OIDC. It also declares the `SecurityWarnings` interface, whose `secrets_at_rest` field (type `SecretsAtRest`: the key id this process started under, the count sealed at start, the locations that do not open, and the count of unreadable authenticator-app secrets) was added in 1.3.0 (src: frontend/src/api/admin.ts#SecretsAtRest). |
| `tickets.ts` | 370 | Ticket routes: list, search, create, get, update, resolve, reopen, close, replies, status history, followers, audit, links, tags, attachments, custom fields, and the public catalogue reads. Example: (src: frontend/src/api/tickets.ts#listTickets), (src: frontend/src/api/tickets.ts#resolveTicket). |
| `auth.ts` | 162 | Sign-in, sign-out, MFA verify (which answers `passkey_enrollment_needed` for a restricted session in a passkey-required role whose account holds no passkey; one that holds a passkey is refused with 403 `passkey_required`) and enrolment (with the two factor-change boxes), `getMe`, password change, signup, email verification, password reset, the identity-provider list and re-authentication with a password (src: frontend/src/api/auth.ts#login) (src: frontend/src/api/auth.ts#reauthWithPassword). |
| `passkeys.ts` | 270 | The WebAuthn browser calls: register (with the apps box), remove (with the two boxes), list, and sign in with a passkey. It wraps the browser API and decodes the server's base64 fields. Registration options can be fetched apart from the ceremony (`prepareRegistration`), and `registrationUsable` says whether held ones may still be used (src: frontend/src/api/passkeys.ts#signInWithPasskey). |
| `endUnverified.ts` | 16 | The cleanup screen's end: `endUnverifiedSessions` posts `/me/sessions/end-unverified`, with `disconnect_apps` only when the apps box is ticked (src: frontend/src/api/endUnverified.ts#endUnverifiedSessions). |
| `connections.ts` | 123 | MCP connections: the consent calls, the user's own connections, and the administrator's list and disconnects (src: frontend/src/api/connections.ts#approveConsent) (src: frontend/src/api/connections.ts#listAllConnections). |
| `guest.ts` | 148 | The guest routes: the form's field list, guest tickets, replies, uploads, resend link and follow-up. |
| `setup.ts` | 49 | First-run status and the first administrator (src: frontend/src/api/setup.ts#setupAdmin). |
| `apikeys.ts` | 30 | A person's own API keys and their scopes (src: frontend/src/api/apikeys.ts#createMyAPIKey). |
| `reports.ts`, `dashboard.ts` | 24, 9 | The KPI report and the dashboard data (src: frontend/src/api/reports.ts#getKpi) (src: frontend/src/api/dashboard.ts#getDashboard). |
| `preferences.ts`, `sessions.ts`, `settingsPolicy.ts` | 17, 18, 22 | Email and appearance preferences; revoke every session; the settings policy the page reads (src: frontend/src/api/preferences.ts#updateAppearance) (src: frontend/src/api/sessions.ts#revokeAllSessions) (src: frontend/src/api/settingsPolicy.ts#getSettingsPolicy). |
| `seg.ts` | 13 | A path-segment helper for ids in URLs (src: frontend/src/api/seg.ts#seg). |

## The interceptors, in the order they run

`client.ts` has three pieces of state: a count of session rotations that have settled, a count of rotating calls still in flight, and a list of waiters for "no rotation in flight" (src: frontend/src/api/client.ts#rotations) (src: frontend/src/api/client.ts#inFlight).

1. **Request.** Each request records how many rotations had settled when it was sent, and whether its path is a rotating one (src: frontend/src/api/client.ts#rotatesSession). The rotating paths are nine: the three proof routes (`/me/reauth`, `/auth/local/mfa/verify`, `/auth/local/passkey/finish`), the passkey sign-in start (`/auth/local/passkey/start`), the two MFA enrolment routes, the two passkey registration routes, and `PATCH /me/password` (src: frontend/src/api/client.ts#ROTATING_PATHS). A `DELETE /me/passkeys/{id}` also rotates, because the removal can move the epoch; it is matched by a pattern, not by the list (src: frontend/src/api/client.ts#rotatesSession).
2. **Response, success.** A rotating call is counted as settled, whatever its status (src: frontend/src/api/client.ts#settleRotation).
3. **Response, 403 `reauth_required`.** A request that is not itself a proof call is sent again once if a proof has landed since it was sent. Otherwise `reauth.request()` opens the re-authentication dialog and the request is sent again if the person proves who they are; if not, the error is returned (src: frontend/src/api/client.ts#api).
4. **Response, 403 `mfa_cleanup_required`.** A restricted session (S1) may reach only the cleanup screen. For any such 403 the interceptor remembers the current path and query with `rememberReturnTo`, sends the browser to `/mfa-cleanup` unless it is already on that path, and rejects the request. Every other 403 is left to its caller (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/returnTo.ts#rememberReturnTo).
5. **Response, 401.** A request sent before a rotation, or while one is in flight, is waited for and sent once more (src: frontend/src/api/client.ts#rotationsSettled). The sign-in route is never sent again (src: frontend/src/api/client.ts#NO_SESSION_RETRY).
6. **Response, any other 401** that is not a refused proof (`REFUSED_PROOF`: `invalid_mfa_code`, `assertion_refused`). The notice dismissals are cleared, the current path and query are remembered with `rememberReturnTo`, and the page moves to `/login`, or to `/login?error=passkey_suspect` when the code is `passkey_suspect` (src: frontend/src/lib/returnTo.ts#rememberReturnTo) (src: frontend/src/lib/noticeDismissal.ts#clearDismissedNotices).

The error helpers never read the human message to decide a branch. `extractErrorCode` returns the `error.code` field. The comment on it says the verify-email page once compared the message and so could never show "link expired" (src: frontend/src/api/client.ts#extractErrorCode).

## Who calls it

- Pages and components call these functions directly (for example `frontend/src/pages/TicketDetailPage.tsx`, `frontend/src/pages/admin/UsersPage.tsx`).
- `frontend/src/router.tsx` calls `getMe`, `getSetupStatus` and `getSettings` in its route guards.
- This folder calls into `frontend/src/lib`, not the reverse: `client.ts` uses `reauth`, `clearDismissedNotices` and `rememberReturnTo` from there.

## Tests

Most modules have a `.test.ts` next to them; `sessions.ts`, `settingsPolicy.ts`, `setup.ts` and `types.ts` have none, and `seg.ts` is tested by `pathSegments.test.ts`. Named for this note:

- `frontend/src/api/client.mfa-cleanup.test.ts`: the cleanup-screen 403 path. Body not read; cited by name only.
- `frontend/src/api/client.reauth.test.ts`: the re-authentication retry path. Its body was not read; cited by name only.
- `frontend/src/api/client-return-to.test.ts`: the remembered path on a 401. Body not read.
- `frontend/src/api/client.test.ts`: the client's base behaviour. Body not read.
- `frontend/src/api/pathSegments.test.ts`: the path-segment helper. Body not read.
- `frontend/src/api/tickets.search.test.ts` and `frontend/src/api/tickets.test.ts`: the ticket calls. Bodies not read.

The unit tests run with vitest. Tests were not run for this note.

## Chapters it serves

- [[authn-overview]], [[sessions-and-jwt]], [[mfa-totp]], [[passkeys]], [[local-auth-and-passwords]]: the sign-in and step-up calls.
- [[ticket-lifecycle]] and [[attachment-upload-and-storage]]: the ticket and attachment calls.
- [[mcp-connections]]: the consent and connection calls.
- [[guest-access]]: the guest calls.
- [[moc-frontend]]: the frontend map.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported function a page calls is listed or named in its module row (the full list is in the source)
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The interceptor order above is the order a rebuilder implements (C5)
- [ ] Every route in `tickets.ts` and `admin.ts` is listed with its operationId in the feature chapter (C2)

## Open questions

> [!question] `types.ts` is 1,175 lines of hand-written interfaces. Whether they match `docs/api/openapi.yaml` was not checked field by field.

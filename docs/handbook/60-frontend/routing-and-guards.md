---
title: Routing and guards
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - frontend/src/router.tsx
  - frontend/src/lib/publicPaths.ts
  - frontend/src/lib/returnTo.ts
  - frontend/src/lib/redirectAllowList.ts
  - frontend/src/lib/afterUpgrade.ts
  - frontend/src/components/theme/RootShell.tsx
  - frontend/src/router.*.test.tsx
  - frontend/src/lib/returnTo.test.ts
  - frontend/src/lib/redirectAllowList.test.ts
  - frontend/src/lib/publicPaths.ts
design_sections: []
migrations: []
openapi_tags: []
aliases: [route guards, beforeLoad, return to]
---
# Routing and guards

The router maps each address to one page component and, for most addresses, one guard that runs before the page loads. The guard asks the server who is signed in, and sends the person to sign-in, to the setup page or to the dashboard when the address is not allowed. This note lists every route and its guard, the rules for the three guard helpers and the redirects, the public address list and the "return to" memory that brings a person back after a sign-in. It also covers the redirect allow-list editor helper, which is a copy of the server's rule for the apps that may return to.

**Spec:** `DESIGN.md` does not describe the routes. The rules here come from `frontend/src/router.tsx` and its tests. DESIGN.md wins on conflict.

## Scope

In: the route table, the three guard helpers, the index and setup redirects, the public address list and the appearance switch on public pages, the return-to memory, and the redirect allow-list helper.
Out: how the page loads its data ([[api-client-and-data]]); the stores the guards read ([[state-stores]]); the settings pages behind `/admin/settings/*` ([[settings-shell-and-drafts]]); the connect page's own sign-in handling (`/connect`, see [[fe-pages]]).

## Concepts

- **Guard**: the `beforeLoad` function of a route. It runs before the page renders and may throw a redirect. See [[glossary]].
- **Public address**: an address in `PUBLIC_PATHS` (sign-in, setup, sign-up, email verification, password reset, guest submit, guest track, guest ticket view, the consent page, and the cleanup screen `/mfa-cleanup`). The appearance switch is shown on these pages.
- **Restricted session**: a signed-in session whose account needs a second step it has not proved (`mfa_cleanup_required` on `GET /me`). Every guarded route sends it to `/mfa-cleanup`. See rule 3.
- **Return-to memory**: the path and query that a sign-in interrupted. Kept per tab, for 15 minutes (`RETURN_TO_TTL_MS`). See rule 14.
- **Redirect allow-list**: the list of places an AI app may return to, entered by an administrator. See rules 21 to 24.

## Data

Not applicable: the router holds no tables. The guards read the signed-in user from the auth store (see [[state-stores]]) and call the REST routes named in rule 3.

## Rules

1. The router is one exported object, created from a root route whose component is `RootShell`. Every route has the root as its parent. (src: frontend/src/router.tsx#router) (src: frontend/src/components/theme/RootShell.tsx#RootShell)
2. The route table has 44 routes, one `createRoute` each, and every route is listed in the root's children. The table in the Interfaces section lists all 44 paths. (src: frontend/src/router.tsx#router)
3. `requireAuth` takes the user from the auth store when one is held. Otherwise it calls `GET /me`, stores the answer, and on any error from that call throws a redirect to `/login`. It does not check the error's status. Then, for every user, held or fetched, it checks `mfa_cleanup_required`: when the flag is set, it remembers the path and query the person was going to (rule 14) and throws a redirect to `/mfa-cleanup`. A session with the flag set reaches no other guarded page. (src: frontend/src/router.tsx#requireAuth) (src: frontend/src/api/auth.ts#getMe) (test: frontend/src/router.mfa-cleanup.test.tsx#"a user already loaded that says so is sent to the cleanup screen too") (test: frontend/src/router.mfa-cleanup.test.tsx#"an ordinary session is let through")
4. `requireAdmin` runs `requireAuth` first. A signed-in user whose role is not `admin` is redirected to `/dashboard`. (src: frontend/src/router.tsx#requireAdmin) (test: frontend/src/router.audit-guard.test.tsx#"sends staff the same place as another admin page")
5. `requireStaff` runs `requireAuth` first. A user whose role is `user` (a requester) is redirected to `/dashboard`. The Reports page reads a route that answers requesters `403`, so the guard is the only check the page has. (src: frontend/src/router.tsx#requireStaff) (test: frontend/src/router.reports-guard.test.tsx#"turns a requester back to the dashboard")
6. `dashboardGuard` runs in this order: `requireAuth`; then `takeReturnTo()`, and a remembered path is followed with a redirect; then a non-admin user is let through; then an administrator's settings are read and, when `needsAfterUpgrade` says so, the person is sent to `/after-upgrade`. (src: frontend/src/router.tsx#dashboardGuard) (src: frontend/src/lib/afterUpgrade.ts#needsAfterUpgrade)
7. The settings read inside `dashboardGuard` is wrapped in `try`: when it fails, the person is let through to the dashboard. (src: frontend/src/router.tsx#dashboardGuard) (test: frontend/src/router.after-upgrade.test.tsx#"lets an administrator through if the settings cannot be read")
8. The `/after-upgrade` route's guard runs `requireAdmin`, then reads the settings without a `try`. A failed read makes the route fail rather than let the person through. When the wizard is not needed, the guard redirects to `/dashboard`. (src: frontend/src/router.tsx#afterUpgradeRoute) (test: frontend/src/router.after-upgrade.test.tsx#"turns an administrator who has answered back to the dashboard")
9. The `/setup` guard calls `GET /setup/status`. When the server says no setup is needed, it redirects to `/login`. (src: frontend/src/router.tsx#setupRoute) (src: frontend/src/api/setup.ts#getSetupStatus)
10. The index route `/` calls `GET /setup/status` and redirects to `/setup` when setup is needed, otherwise to `/dashboard`. The index page renders nothing. (src: frontend/src/router.tsx#indexRoute)
11. `/admin/settings` redirects to `/admin/settings/general` and replaces the history entry. The redirect does not check the user; the page it lands on does. (src: frontend/src/router.tsx#adminSettingsRoute) (test: frontend/src/router.settings-pages.test.tsx#"sends /admin/settings to General, replacing the history entry")
12. `/admin/email-templates` redirects to `/admin/settings/email/templates` and keeps the query string, so `?t=<template>` still opens the template. (src: frontend/src/router.tsx#adminEmailTemplatesRoute) (test: frontend/src/router.settings-pages.test.tsx#"sends /admin/email-templates to the Templates tab, keeping the query")
13. Public routes have no guard: `/login`, `/connect`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password`, `/submit`, `/track`, `/g` and `/mfa-cleanup`. The cleanup route has no guard on purpose: a guard there would send a restricted session to itself. (src: frontend/src/router.tsx#guestViewRoute) (src: frontend/src/router.tsx#mfaCleanupRoute) (test: frontend/src/router.connect.test.tsx#"is public: no sign-in guard, and the shell treats it as a page without a sidebar") (test: frontend/src/router.mfa-cleanup.test.tsx#"is outside the guards, so it cannot send the person to itself")
14. A remembered path is followed once, after a sign-in that began elsewhere. The dashboard guard takes it (reads and clears it) before the administrator wizard check. The login page reads it too, for sign-ins that pass through the page itself. The cleanup screen reads it too, once the person has made a factor proof there: the screen goes back to the remembered path, or to the dashboard when none is held. (src: frontend/src/lib/returnTo.ts#takeReturnTo) (src: frontend/src/router.tsx#dashboardGuard) (src: frontend/src/pages/MFACleanupPage.tsx#MFACleanupPage) (test: frontend/src/router.connect.test.tsx#"comes before the administrator wizard, which is asked at the next landing")
15. A remembered path is ignored after 15 minutes (`RETURN_TO_TTL_MS`, 900,000 ms) and cleared. A path with no time beside it is followed. (src: frontend/src/lib/returnTo.ts#read) (test: frontend/src/lib/returnTo.test.ts#"is not followed after fifteen minutes, and is dropped")
16. `safeReturnPath` accepts a path only when it resolves on this origin, starts with one slash, holds no control character or encoded control character, does not start with `//` after resolving, and is not the sign-in page (`/login` or `/login/...`, in any letter case). (src: frontend/src/lib/returnTo.ts#safeReturnPath) (test: frontend/src/router.return-to.test.tsx#"never follows the sign-in page, in any case")
17. `rememberReturnTo` stores the path and query, never the fragment, with the time it was stored. A value that is not a safe path leaves what was stored before in place. (src: frontend/src/lib/returnTo.ts#rememberReturnTo) (test: frontend/src/lib/returnTo.test.ts#"keeps the path and the query, and the time it was kept")
18. Sign-out clears the return-to memory: the sign-out handler in `Layout` calls `forgetReturnTo`. The opposite happens on a 401 from the API: the API client stores the current address for the next sign-in. (src: frontend/src/components/Layout.tsx#Layout) (src: frontend/src/lib/returnTo.ts#forgetReturnTo) (test: frontend/src/components/Layout.logout-notices.test.tsx#"forgets where the last person was going") (test: frontend/src/api/client-return-to.test.ts#"stores the path and the query before it navigates to /login")
19. The public address list has eleven entries. `isPublicPath` drops trailing slashes before it compares, and `/g` matches `/g/...` too. (src: frontend/src/lib/publicPaths.ts#isPublicPath) (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS)
20. The root shell shows the appearance switch in the top right corner of public pages only. Pages with a sidebar hold the switch in the sidebar. (src: frontend/src/components/theme/RootShell.tsx#RootShell) (test: frontend/src/components/theme/RootShell.test.tsx#"lists the pages that have no sidebar")
21. The redirect allow-list editor accepts four kinds of entry: an exact address, an address ending in `/` (everything under it), a host name (every page on it, any port), and `localhost` (apps on this computer). (src: frontend/src/lib/redirectAllowList.ts#classifyEntry) (test: frontend/src/lib/redirectAllowList.test.ts#"%s is %s")
22. An address needs `https`, except `http` for `localhost`, `127.0.0.1` and `[::1]`. A host entry is written without a port, and an entry holding a `#` or a backslash is refused. An address with a user part (`@`) in its authority is refused too. (src: frontend/src/lib/redirectAllowList.ts#classifyEntry) (test: frontend/src/lib/redirectAllowList.test.ts#"%j")
23. The list holds at most 50 entries (`MAX_ALLOW_LIST`). A host or `localhost` entry is stored in lower case; an address keeps its case. An entry already in the list is refused, a host compared without case. (src: frontend/src/lib/redirectAllowList.ts#addEntry) (test: frontend/src/lib/redirectAllowList.test.ts#"refuses one already there, in any case for a host")
24. The editor's suggested entries are the callback addresses for claude.ai, claude.com and ChatGPT, and `localhost`. (src: frontend/src/lib/redirectAllowList.ts#SUGGESTED_ENTRIES) (test: frontend/src/lib/redirectAllowList.test.ts#"are the ones DESIGN names, and each is a valid entry")
25. Four routes parse their search string in `validateSearch` and drop what does not parse: `/reports` (`kpiSearchToRecord(kpiSearchFromRecord(search))`), `/tickets` (`parseTicketSearch`), `/admin/audit` (`parseAuditSearch`) and `/admin/custom-fields` (the `field` value is kept only when it is a non-empty string). (src: frontend/src/lib/kpi.ts#kpiSearchFromRecord) (src: frontend/src/lib/ticketSearch.ts#parseTicketSearch) (src: frontend/src/lib/auditSearch.ts#parseAuditSearch)
26. `addEntry` checks in this order: the entry's own classification (rule 22), then the 50-entry cap, then the duplicate test. A host or computer entry is lower-cased before the duplicate test. (src: frontend/src/lib/redirectAllowList.ts#addEntry) `safeReturnPath` refuses `/login` and `/login/...` in any letter case, but accepts `/loginx` and `/admin/login` (src: frontend/src/lib/returnTo.ts#safeReturnPath) (test: frontend/src/lib/returnTo.test.ts#"never stores %j, and leaves what was there alone") (test: frontend/src/lib/returnTo.test.ts#"accepts %j, which is not the sign-in page")

## Edge cases

1. `/admin/settings/general` is opened by a signed-out person: the guard sends them to `/login`. (test: frontend/src/router.settings-pages.test.tsx#"sends someone signed out to the login page")
2. A requester opens `/reports`: they go to `/dashboard`. (test: frontend/src/router.reports-guard.test.tsx#"turns a requester back to the dashboard")
3. An administrator opens `/after-upgrade` after finishing the wizard: they go to `/dashboard`. (test: frontend/src/router.after-upgrade.test.tsx#"turns an administrator who has answered back to the dashboard")
4. A fresh install: the dashboard does not send the administrator to the wizard, because setup recorded the answer. (test: frontend/src/router.after-upgrade.test.tsx#"does not on a fresh install, where setup recorded the answer")
5. A remembered path with a query value that holds a question mark keeps that value whole. (test: frontend/src/lib/returnTo.test.ts#"keeps a query value that holds a question mark whole")
6. A remembered path that is not on this site is ignored and cleared. (test: frontend/src/router.return-to.test.tsx#"ignores an address that is not a path on this site, and clears it")
7. `//evil.example` as a remembered path is refused, as is `/\evil.example`. (src: frontend/src/lib/returnTo.ts#safeReturnPath) The table test that pins these cases is `refuses %j (%s)` in `frontend/src/lib/returnTo.test.ts`; its title has parentheses, which the citation form cannot quote.
8. `/admin/email-templates?t=ticket_created` lands on the Templates tab with `?t=` kept. (test: frontend/src/router.settings-pages.test.tsx#"lands /admin/email-templates?t=ticket_created on the Templates tab with ?t= kept")
9. An `/admin/audit` search with a `credential_id` that is not a UUID drops that value. (test: frontend/src/router.audit-guard.test.tsx#"drops one that is not, whatever else is in the address")

## Flows

```mermaid
flowchart TD
    A[Navigate to /dashboard] --> B{user in auth store?}
    B -- no --> C[GET /me]
    C -- any error --> L[redirect /login]
    C -- ok --> D[store user]
    B -- yes --> M{mfa_cleanup_required?}
    D --> M
    M -- yes --> MC[remember path, redirect /mfa-cleanup]
    M -- no --> E[takeReturnTo]
    E -- a safe path --> R1[redirect to that path]
    E -- none --> F{role is admin?}
    F -- no --> P[render dashboard]
    F -- yes --> G[GET /admin/settings]
    G -- error --> P
    G -- ok --> H{needsAfterUpgrade?}
    H -- yes --> R2[redirect /after-upgrade]
    H -- no --> P
```

Caption: the dashboard guard, in the order the code runs it. (src: frontend/src/router.tsx#dashboardGuard)

## Interfaces

### REST

The guards call `GET /me` (`getMe`), `GET /setup/status` (`getSetupStatus`) and `GET /admin/settings` (`getSettings`). The OpenAPI operation IDs are listed in [[route-map]]; this note names the frontend functions only.

### MCP tools

Not applicable: the router has no MCP surface.

### UI

Every route, its guard and its page component. The guard column is the `beforeLoad` of the route in `frontend/src/router.tsx`: `-` means none.

| Path | Guard | Route constant | Page component |
|---|---|---|---|
| `/login` | - | `loginRoute` | `frontend/src/pages/LoginPage.tsx` |
| `/connect` | - | `connectRoute` | `frontend/src/pages/ConnectPage.tsx` |
| `/setup` | inline: setup status | `setupRoute` | `frontend/src/pages/SetupPage.tsx` |
| `/dashboard` | `dashboardGuard` | `dashboardRoute` | `frontend/src/pages/DashboardPage.tsx` |
| `/after-upgrade` | inline: `requireAdmin` and settings | `afterUpgradeRoute` | `frontend/src/pages/AfterUpgradePage.tsx` |
| `/reports` | `requireStaff` | `reportsRoute` | `frontend/src/pages/ReportsPage.tsx` |
| `/tickets` | `requireAuth` | `ticketsRoute` | `frontend/src/pages/TicketListPage.tsx` |
| `/tickets/new` | `requireAuth` | `newTicketRoute` | `frontend/src/pages/NewTicketPage.tsx` |
| `/account` | `requireAuth` | `accountRoute` | `frontend/src/pages/AccountPage.tsx` |
| `/tickets/$id` | `requireAuth` | `ticketDetailRoute` | `frontend/src/pages/TicketDetailPage.tsx` |
| `/admin/users` | `requireAdmin` | `adminUsersRoute` | `frontend/src/pages/admin/UsersPage.tsx` |
| `/admin/users/$id` | `requireAdmin` | `adminUserDetailRoute` | `frontend/src/pages/admin/UserDetailPage.tsx` |
| `/admin/groups` | `requireAdmin` | `adminGroupsRoute` | `frontend/src/pages/admin/GroupsPage.tsx` |
| `/admin/roles` | `requireAdmin` | `adminRolesRoute` | `frontend/src/pages/admin/RolesPage.tsx` |
| `/admin/categories` | `requireAdmin` | `adminCategoriesRoute` | `frontend/src/pages/admin/CategoriesPage.tsx` |
| `/admin/statuses` | `requireAdmin` | `adminStatusesRoute` | `frontend/src/pages/admin/StatusesPage.tsx` |
| `/admin/settings/general` | `requireAdmin` | `adminSettingsGeneralRoute` | `frontend/src/pages/admin/settings/GeneralSettingsPage.tsx` |
| `/admin/settings/features` | `requireAdmin` | `adminSettingsFeaturesRoute` | `frontend/src/pages/admin/settings/FeaturesSettingsPage.tsx` |
| `/admin/settings/branding` | `requireAdmin` | `adminSettingsBrandingRoute` | `frontend/src/pages/admin/settings/BrandingSettingsPage.tsx` |
| `/admin/settings/email` | `requireAdmin` | `adminSettingsEmailRoute` | `frontend/src/pages/admin/settings/EmailSettingsPage.tsx` |
| `/admin/settings/email/templates` | `requireAdmin` | `adminSettingsEmailTemplatesRoute` | `frontend/src/pages/admin/settings/EmailTemplatesSettingsPage.tsx` |
| `/admin/settings/attachments` | `requireAdmin` | `adminSettingsAttachmentRoute` | `frontend/src/pages/admin/settings/AttachmentSettingsPage.tsx` |
| `/admin/settings/guest-access` | `requireAdmin` | `adminSettingsGuestAccessRoute` | `frontend/src/pages/admin/settings/GuestAccessSettingsPage.tsx` |
| `/admin/settings/authentication` | `requireAdmin` | `adminSettingsAuthenticationRoute` | `frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx` |
| `/admin/settings/privacy` | `requireAdmin` | `adminSettingsPrivacyRoute` | `frontend/src/pages/admin/settings/PrivacySettingsPage.tsx` |
| `/admin/settings` | redirect to `/admin/settings/general` | `adminSettingsRoute` | none |
| `/admin/audit` | `requireAdmin` | `adminAuditRoute` | `frontend/src/pages/admin/AdminAuditPage.tsx` |
| `/admin/tags` | `requireAdmin` | `adminTagsRoute` | `frontend/src/pages/admin/TagsPage.tsx` |
| `/admin/canned-responses` | `requireAdmin` | `adminCannedResponsesRoute` | `frontend/src/pages/admin/CannedResponsesPage.tsx` |
| `/admin/custom-fields` | `requireAdmin` | `adminCustomFieldsRoute` | `frontend/src/pages/admin/CustomFieldsPage.tsx` |
| `/admin/api-keys` | `requireAdmin` | `adminAPIKeysRoute` | `frontend/src/pages/admin/APIKeysPage.tsx` |
| `/admin/oauth-clients` | `requireAdmin` | `adminOAuthClientsRoute` | `frontend/src/pages/admin/OAuthClientsPage.tsx` |
| `/admin/webhooks` | `requireAdmin` | `adminWebhooksRoute` | `frontend/src/pages/admin/WebhooksPage.tsx` |
| `/admin/email-templates` | redirect to `/admin/settings/email/templates` | `adminEmailTemplatesRoute` | none |
| `/admin/routing` | `requireAdmin` | `adminRoutingRoute` | `frontend/src/pages/admin/RoutingPage.tsx` |
| `/g` | - | `guestViewRoute` | `frontend/src/pages/GuestTicketViewPage.tsx` |
| `/track` | - | `guestTrackRoute` | `frontend/src/pages/GuestTrackPage.tsx` |
| `/submit` | - | `submitRoute` | `frontend/src/pages/GuestTicketPage.tsx` |
| `/signup` | - | `signupRoute` | `frontend/src/pages/SignupPage.tsx` |
| `/verify-email` | - | `verifyEmailRoute` | `frontend/src/pages/VerifyEmailPage.tsx` |
| `/forgot-password` | - | `forgotPasswordRoute` | `frontend/src/pages/ForgotPasswordPage.tsx` |
| `/reset-password` | - | `resetPasswordRoute` | `frontend/src/pages/ResetPasswordPage.tsx` |
| `/mfa-cleanup` | - (the page checks `GET /me` itself) | `mfaCleanupRoute` | `frontend/src/pages/MFACleanupPage.tsx` |
| `/` | inline: setup status, then redirect | `indexRoute` | none |

Pages are in [[fe-pages]] and [[fe-pages-admin]]. The `/admin/settings/*` pages are described in [[settings-shell-and-drafts]].

## Configuration

Settings keys: none read by the router. The `/after-upgrade` and `/dashboard` guards read the settings dump (`GET /admin/settings`); which keys decide the wizard is in `needsAfterUpgrade` (see [[settings-keys]]).

Environment variables: none. See [[env-vars]].

## Events and audit

Not applicable: the router raises no events and writes no audit entries.

## Security notes

- A guard is a convenience for the person, not the access control. The server checks every call (see [[viewer-layer]] and [[capability-table]]). A requester who types an admin address sees the redirect, and an API call that the server refuses gets a `401` or `403`.
- The return-to path is the only address that is read from storage and then navigated to. It is checked on read and on write (rules 14 to 17): same origin, a single leading slash, no control characters, not the sign-in page.
- The redirect allow-list helper is a copy of the server's rule for the apps that may return to. The server decides what it accepts (`connection.ParseAllowList`, named in the source comment; not checked here). See [[mcp-connections]].

## Tests that pin it

- `frontend/src/router.*.test.tsx`: one file per guard group (after-upgrade, audit-guard, connect, email-templates-guard, mfa-cleanup, reports-guard, return-to, settings-pages, webhooks-guard). These are the route tests named in rules 3 to 14.
- `frontend/src/router.mfa-cleanup.test.tsx`: the boot check for a restricted session (rule 3) and the cleanup route outside the guards (rule 13).
- `frontend/src/lib/returnTo.test.ts`: the path rules and the 15-minute lifetime (rules 15 to 17).
- `frontend/src/lib/redirectAllowList.test.ts`: the four forms, the refusals and the list rules (rules 21 to 24).
- `frontend/src/components/theme/RootShell.test.tsx`: the public-path list (rules 19 and 20).
- `frontend/src/components/Layout.routing-nav.test.tsx`: the sidebar links, not the guards.

No test pins that `requireAuth` treats every error from `GET /me` as a sign-out (rule 3), other than the settings-pages test for a signed-out person.

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 Routes listed with their guard (the Interfaces table). The REST operation IDs are in [[route-map]].
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Settings read by the guards are named in Configuration.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 Every page component is named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none govern the routes.
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the 44-route table with guards, the three guard helpers, the dashboard order, the 15-minute return-to rule, the public path list, and the redirect allow-list rules.

## Open questions

> [!question] `/after-upgrade` reads the settings without a `try`, while `/dashboard` reads them inside one (rules 7 and 8). The code comment at the dashboard guard says a failed read "lets them through" and that "the wizard is not worth locking anyone out of the app". The `/after-upgrade` guard has no such fallback. Which is meant is for the owner to say.

> [!question] `requireAuth` sends a person to `/login` for any error from `GET /me`, including a server error (rule 3). The DESIGN has no statement on this. The code's comment does not say why.


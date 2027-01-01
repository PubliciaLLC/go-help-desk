---
title: Routing and guards
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - frontend/src/router.tsx
  - frontend/src/lib/publicPaths.ts
  - frontend/src/lib/returnTo.ts
  - frontend/src/lib/redirectAllowList.ts
  - frontend/src/lib/afterUpgrade.ts
  - frontend/src/lib/mfaCleanup.ts
  - frontend/src/lib/enrolNow.ts
  - frontend/src/lib/ccLink.ts
  - frontend/src/components/theme/RootShell.tsx
  - frontend/src/router.*.test.tsx
  - frontend/src/lib/returnTo.test.ts
  - frontend/src/lib/redirectAllowList.test.ts
design_sections:
  - Post-upgrade wizard (1.3.0)
  - Settings pages under System (#674)
  - Restricted sessions and own factor changes
migrations: []
openapi_tags: []
aliases: [route guards, beforeLoad, return to]
---
# Routing and guards

The router maps each address to one page component and, for most addresses, one guard that runs before the page loads. The guard asks the server who is signed in, and sends the person to sign-in, to the setup page, to the cleanup screen or to the dashboard when the address is not allowed. This note lists every route and its guard, the rules for the three guard helpers and the redirects, the public address list, and the "return to" memory that brings a person back after a sign-in: its two storage keys, every place that writes, reads and clears it, and its safety checks. It also covers the redirect allow-list editor helper, which is a copy of the server's rule for the apps that may return to, and the way the guest page `/g` (the page a copy's own link opens, see [[copy-recipients]]) stays outside the guards.

**Spec:** `DESIGN.md` describes three parts that touch the router, and the code agrees with each. (1) The post-upgrade wizard: "Only the dashboard redirects, so a deep link after sign-in is not interrupted, and a failure to read the settings lets the administrator straight through" (rules 6 to 8). (2) The settings pages: the old addresses are routes whose `beforeLoad` throws a redirect with `replace: true`, and "The redirect routes do not check the signed-in user" (rules 11 and 12). (3) The cleanup screen: "The client sends a person to `/mfa-cleanup` on any `403 mfa_cleanup_required`, and when `GET /me` carries `mfa_cleanup_required`." (rules 3, 13 and 14). (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (spec: DESIGN.md, section "Settings pages under System (#674)") (spec: DESIGN.md, section "Restricted sessions and own factor changes") Every other rule here comes from `frontend/src/router.tsx`, the files listed in `code_sources` and their tests. DESIGN.md wins on conflict.

## Scope

In: the route table, the three guard helpers, the index and setup redirects, the public address list and the appearance switch on public pages, the return-to memory (its keys, writers, readers and checks), the guest page's place outside the guards, and the redirect allow-list helper.
Out: how the page loads its data ([[api-client-and-data]]); the stores the guards read ([[state-stores]]); the settings pages behind `/admin/settings/*` ([[settings-shell-and-drafts]]); the wizard's steps ([[post-upgrade-wizard]]); the cleanup screen's own two choices and the server side of a restricted session ([[sessions-and-jwt]]); the guest page's content and the copy-link server rules ([[guest-access]], [[copy-recipients]]); the connect page's own sign-in handling (`/connect`, see [[fe-pages]]).

See also [[admin-hubs]] for the admin hub links and tab bar.

## Concepts

- **Guard**: the `beforeLoad` function of a route. It runs before the page renders and may throw a redirect. See [[glossary]].
- **Public address**: an address in `PUBLIC_PATHS` (sign-in, setup, sign-up, email verification, password reset, guest submit, guest track, guest ticket view, the consent page, and the cleanup screen `/mfa-cleanup`). The appearance switch is shown on these pages. A public address is not the same as a route with no guard: `/setup` is public and has a guard (rule 9), and `/after-upgrade` has a guard and is not in the list.
- **Restricted session**: a signed-in session whose account needs a second step it has not proved (`mfa_cleanup_required` on `GET /me`). Every guarded route sends it to `/mfa-cleanup`. See rule 3.
- **Return-to memory**: the path and query that a sign-in or a proof interrupted. Kept per tab, for 15 minutes (`RETURN_TO_TTL_MS`). See the Data section and rules 14 to 18.
- **Copy link**: the address a person copied on a ticket receives, `/g#<token>`. It opens the guest page `/g`, not a signed-in page. See rules 29 to 31.
- **Redirect allow-list**: the list of places an AI app may return to, entered by an administrator. See rules 21 to 24 and 26.

## Data

The router holds no tables. The guards read the signed-in user from the auth store (see [[state-stores]]) and call the REST routes named in the Interfaces section. Three `sessionStorage` keys (per tab, gone when the tab closes) carry the state that crosses a sign-in:

| Key | Constant | Value | Lifetime |
|---|---|---|---|
| `ghd:return-to` | `RETURN_TO_KEY` | A path and query, never a fragment, as `safeReturnPath` returns it (rule 16) | Until taken, forgotten or older than 15 minutes (rule 15) |
| `ghd:return-to:at` | `RETURN_TO_AT_KEY` | The time of the write, `String(Date.now())` | Written and removed with the key above |
| `ghd:cc-link` | `CC_LINK_KEY` | A copy link's token, kept across a sign-in (rule 31) | Until the guest page redeems it or the server answers `404` for it |

(src: frontend/src/lib/returnTo.ts#RETURN_TO_KEY) (src: frontend/src/lib/returnTo.ts#RETURN_TO_AT_KEY) (src: frontend/src/lib/ccLink.ts#CC_LINK_KEY)

The newest write wins: `rememberReturnTo` overwrites both keys. (test: frontend/src/lib/returnTo.test.ts#"overwrites: the newest place wins, with a new time") Every `sessionStorage` call in `returnTo.ts` and `ccLink.ts` sits in a `try`; when storage is blocked a write does nothing, a read answers null and the sign-in lands on the dashboard. (src: frontend/src/lib/returnTo.ts#rememberReturnTo)

> [!question] No test pins this.

Who writes, reads and clears the memory. The list is every caller of `rememberReturnTo`, `peekReturnTo`, `takeReturnTo` and `forgetReturnTo` outside tests, found by a search of `frontend/src`.

| Caller | Does | When |
|---|---|---|
| `requireAuth` | writes the path and query being opened | the user holds `mfa_cleanup_required` (rule 3) |
| the API client's response handler | writes `window.location.pathname + window.location.search`, then sets `window.location.href` to `/login` (to `/login?error=passkey_suspect` when the error code is `passkey_suspect`) | a `401` that is not a refused proof (`invalid_mfa_code`, `assertion_refused`), that is not answered by the once-only resend of a request sent before a session rotation, and the page is not already under `/login` (a path that starts with `/login`) |
| the API client's response handler | writes the same value, then sets `window.location.href` to `/mfa-cleanup` | a `403` whose code is `mfa_cleanup_required`, unless the page is already under `/mfa-cleanup` |
| `openMfaCleanup` | writes the current path and query, then assigns `/mfa-cleanup`, with `?removedPasskey=1` when the person removed the passkey this session signed in with | called after a factor change and by the guest page (rule 31); writes nothing when the page is already under `/mfa-cleanup` |
| `openEnrolNow` | clears the stored user, writes the fixed path `/account`, then assigns `/login?sso_step=enrol_now` or `/login?sso_step=enrol_now_passkey` | the session removed the account's last factor and its role requires one |
| `openPasskeyEnrolAfterCode` | writes nothing: clears the stored user and assigns `/login?sso_step=passkey_enroll`, so the path the cleanup screen found is still held when the registration ends | a code verified on the cleanup screen leaves a passkey owed |
| `ReauthDialog` (`signInAgain`) | writes the current path and query, then assigns `/api/v1/auth/<sso>/login?reauth=1` | "Sign in again with your identity provider", only when the server named a provider |
| `ConnectPage` | writes the page's own path and query before the first consent call, and again when a `401` or a sign-in step sends the person away; forgets it when the server answered the consent call without sending anyone to sign in, and on a refusal that does not need a sign-in | the consent page |
| `BadLink` on `GuestTicketViewPage` | writes the fixed path `/g` when "Sign in" is followed | rule 31 |
| `dashboardGuard` | takes (reads and clears) | every landing on `/dashboard` (rule 6) |
| `LoginPage` | takes after a finished sign-in; peeks (reads, leaves) to build the "Go back to what you were doing" link after a refused re-authentication, and takes when that link is followed | the sign-in page |
| `MFACleanupPage` | takes, then goes to it or to `/dashboard` | after a proof, or when the page finds the session is not restricted (rule 14) |
| `Layout` (sign-out), `SignOutEverywhereSection` on `AccountPage`, `EndUnverifiedControl` when the session that asked was itself ended | forget | the person signs out |

(src: frontend/src/router.tsx#requireAuth) (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/mfaCleanup.ts#openMfaCleanup) (src: frontend/src/lib/enrolNow.ts#openEnrolNow) (src: frontend/src/lib/enrolNow.ts#openPasskeyEnrolAfterCode) (src: frontend/src/components/ReauthDialog.tsx#ReauthDialog) (src: frontend/src/pages/ConnectPage.tsx#ConnectPage) (src: frontend/src/pages/GuestTicketViewPage.tsx#BadLink) (src: frontend/src/pages/LoginPage.tsx#LoginPage) (src: frontend/src/pages/MFACleanupPage.tsx#MFACleanupPage) (src: frontend/src/components/Layout.tsx#Layout) (src: frontend/src/pages/AccountPage.tsx#SignOutEverywhereSection) (src: frontend/src/components/FactorChangeNotice.tsx#EndUnverifiedControl) (test: frontend/src/api/client-return-to.test.ts#"stores the path and the query before it navigates to /login") (test: frontend/src/api/client.mfa-cleanup.test.ts#"sends the browser to the cleanup screen and remembers where it was") (test: frontend/src/lib/mfaCleanup.test.ts#"remembers the page it was on, then opens the cleanup screen") (test: frontend/src/lib/enrolNow.test.ts#"leaves the remembered return-to as the cleanup screen found it") (test: frontend/src/components/reauth-dialog.test.tsx#"sso: %s goes to the provider the account named, remembering the page") (test: frontend/src/pages/connect-page.test.tsx#"keeps the address, handle included, before it is made") (test: frontend/src/pages/login-return-to.test.tsx#"goes back to the page that was interrupted, query and all, and clears it") (test: frontend/src/pages/login-reauth-origin.test.tsx#"does not follow a remembered address that is not a path on this site") (test: frontend/src/pages/mfa-cleanup.test.tsx#"goes back to the remembered path, not the dashboard") (test: frontend/src/pages/account-sign-out-everywhere.test.tsx#"forgets where this tab was going, so the next person is not sent there")

Test gap: Three writes and clears have no test of their own: `openEnrolNow` writing `/account` (its test file covers `openPasskeyEnrolAfterCode` only, and the account page's test replaces `openEnrolNow` with a mock), `EndUnverifiedControl` calling `forgetReturnTo` when the session that asked was itself ended, and the `BadLink` write of `/g`.
> [!question] No test pins this.

## Rules

1. The router is one exported object, created from a root route whose component is `RootShell`. Every route has the root as its parent. (src: frontend/src/router.tsx#router) (src: frontend/src/components/theme/RootShell.tsx#RootShell) (test: frontend/src/components/theme/RootShell.test.tsx#"uses the root shell")
2. The route table has 44 routes, one `createRoute` each, each with `getParentRoute: () => rootRoute`, and every route is listed in the root's `addChildren` call (a script counted 44 in each of the three places). The table in the Interfaces section lists all 44 paths. (src: frontend/src/router.tsx#router)
3. `requireAuth` takes the user from the auth store when one is held. Otherwise it calls `GET /me`, stores the answer with `setUser`. When that call is refused with a status below 500 (401, 403 and 429 are tested) it throws a redirect to `/login`. When there is no answer, or the status is 500 or above, it rethrows the error, because that says nothing about the session: the router shows `RouteError`, "This page could not be loaded", with a Reload the page button. `RouteError` is the router's `defaultErrorComponent`, so it also replaces the router's own error display for any other guard that throws and for a page that crashes while it renders. The component is `frontend/src/components/RouteError.tsx` and `frontend/src/router.route-error.test.tsx` holds these cases; both are newer than this note's `verified_at`, so they are named here and not cited. The guard does not itself remember the path (the API client's `401` handler stores an address, rule 18). Then, for every user, held or fetched, it checks `mfa_cleanup_required`: when the flag is set, it remembers the path and query the person was going to (`location.pathname + location.searchStr`, rule 14) and throws a redirect to `/mfa-cleanup` with no search string. A session with the flag set reaches no other guarded page. (src: frontend/src/router.tsx#requireAuth) (src: frontend/src/api/auth.ts#getMe) (test: frontend/src/router.mfa-cleanup.test.tsx#"a user already loaded that says so is sent to the cleanup screen too") (test: frontend/src/router.mfa-cleanup.test.tsx#"a signed-in page with no user loaded goes to the cleanup screen when /me says so") (test: frontend/src/router.mfa-cleanup.test.tsx#"remembers where the person was going, so a verified proof returns there") (test: frontend/src/router.mfa-cleanup.test.tsx#"an ordinary session is let through") (test: frontend/src/router.settings-pages.test.tsx#"sends someone signed out to the login page")
4. `requireAdmin` runs `requireAuth` first. A signed-in user whose role is not `admin` is redirected to `/dashboard`. (src: frontend/src/router.tsx#requireAdmin) (test: frontend/src/router.audit-guard.test.tsx#"sends staff the same place as another admin page")
5. `requireStaff` runs `requireAuth` first. A user whose role is `user` (a requester) is redirected to `/dashboard`. The code comment says why: "Staff and administrators: Reports reads GET /reports/kpi, which answers a requester 403. The nav item is hidden for them; this is the guard." The server route is behind `RequireRole(user.RoleAdmin, user.RoleStaff)`, which answers `403 forbidden` ("insufficient permissions") to any other role, so the guard is the only check the page itself has. (src: frontend/src/router.tsx#requireStaff) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/middleware/auth.go#RequireRole) (test: frontend/src/router.reports-guard.test.tsx#"turns a requester back to the dashboard")
6. `dashboardGuard` runs in this order: `requireAuth`; then `takeReturnTo()`, and a remembered path is followed with `redirect({ href: back })`; then a non-admin user is let through; then an administrator's settings are read and, when `needsAfterUpgrade` says so, the person is sent to `/after-upgrade`. The path goes to `href`, not to `to` and `search`, because the router's serializer would quote a query value that parses as JSON (`page=2` would come back as `page="2"`) and would cut a `?` inside a value. `needsAfterUpgrade` is `settings.post_upgrade_130_seen !== true`: the server writes `true` at setup on a fresh install and the wizard writes it when finished or skipped, so an upgraded install has neither. A staff member or requester never causes the settings read. (src: frontend/src/router.tsx#dashboardGuard) (src: frontend/src/lib/afterUpgrade.ts#needsAfterUpgrade) (test: frontend/src/router.return-to.test.tsx#"sends the person back to %s exactly, and forgets it") (test: frontend/src/router.after-upgrade.test.tsx#"sends an administrator on an upgraded install to the wizard") (test: frontend/src/router.after-upgrade.test.tsx#"never asks a %s, or even reads the settings") (test: frontend/src/router.return-to.test.tsx#"comes before the post-upgrade wizard: the person was in the middle of something")
7. The settings read inside `dashboardGuard` is wrapped in `try`: when it fails, the person is let through to the dashboard. The code comment says "A settings read that fails lets them through; the wizard is not worth locking anyone out of the app." (src: frontend/src/router.tsx#dashboardGuard) (test: frontend/src/router.after-upgrade.test.tsx#"lets an administrator through if the settings cannot be read")
8. The `/after-upgrade` route's guard runs `requireAdmin`, then reads the settings without a `try`: `needsAfterUpgrade(await getSettings())`. An error from that read is not caught, so it leaves `beforeLoad` and the page does not load. When the wizard is not needed, the guard redirects to `/dashboard`. (src: frontend/src/router.tsx#afterUpgradeRoute) (test: frontend/src/router.after-upgrade.test.tsx#"turns an administrator who has answered back to the dashboard") (test: frontend/src/router.after-upgrade.test.tsx#"turns a %s away")
   Test gap: The failed settings read on `/after-upgrade` (no `try`) has no test; the neighbouring test covers the dashboard's read only.
   > [!question] No test pins this.
9. The `/setup` guard calls `GET /setup/status` and does not catch an error from it. When the server says no setup is needed (`needed` is false), it redirects to `/login`. (src: frontend/src/router.tsx#setupRoute) (src: frontend/src/api/setup.ts#getSetupStatus) Tested by `frontend/src/router.setup-guard.test.tsx`.
10. The index route `/` calls `GET /setup/status` and redirects to `/setup` when setup is needed, otherwise to `/dashboard`. The index page renders nothing (`component: () => null`). (src: frontend/src/router.tsx#indexRoute) Tested by `frontend/src/router.setup-guard.test.tsx`.
11. `/admin/settings` redirects to `/admin/settings/general` and replaces the history entry. The redirect does not check the user; the page it lands on does. (src: frontend/src/router.tsx#adminSettingsRoute) (test: frontend/src/router.settings-pages.test.tsx#"sends /admin/settings to General, replacing the history entry") (test: frontend/src/router.settings-pages.test.tsx#"does not look at who is signed in: the page they land on does")
12. `/admin/email-templates` redirects to `/admin/settings/email/templates` and keeps the query string, so `?t=<template>` still opens the template. The history entry is replaced. (src: frontend/src/router.tsx#adminEmailTemplatesRoute) (test: frontend/src/router.settings-pages.test.tsx#"sends /admin/email-templates to the Templates tab, keeping the query")
13. Ten routes have no `beforeLoad`: `/login`, `/connect`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password`, `/submit`, `/track`, `/g` and `/mfa-cleanup`. The cleanup route has no guard on purpose; the code comment reads "It has no guard: the guards send a restricted session here, and a guard here would send it to itself." The consent route has none either; its comment reads "No guard here, or the sign-in would lose the query." (src: frontend/src/router.tsx#guestViewRoute) (src: frontend/src/router.tsx#mfaCleanupRoute) (src: frontend/src/router.tsx#connectRoute) (test: frontend/src/router.connect.test.tsx#"is public: no sign-in guard, and the shell treats it as a page without a sidebar") (test: frontend/src/router.mfa-cleanup.test.tsx#"is outside the guards, so it cannot send the person to itself") (test: frontend/src/router.mfa-cleanup.test.tsx#"/g has no guard, so a copy\'s own link opens with a restricted session in the browser")
14. A remembered path is followed once, after a sign-in or a proof that began elsewhere, by whichever reader comes first (see the table in the Data section). The dashboard guard takes it (reads and clears it) before the administrator wizard check. The login page takes it after a finished sign-in. The cleanup screen takes it after a verified proof, and also when its own check of `GET /me` finds the session is not restricted: it then goes to the remembered path, or to `/dashboard` when none is held; a `GET /me` that fails sends it to `/login`. A restricted session on the cleanup screen is kept there. (src: frontend/src/lib/returnTo.ts#takeReturnTo) (src: frontend/src/router.tsx#dashboardGuard) (src: frontend/src/pages/MFACleanupPage.tsx#MFACleanupPage) (src: frontend/src/pages/LoginPage.tsx#LoginPage) (test: frontend/src/router.connect.test.tsx#"comes before the administrator wizard, which is asked at the next landing") (test: frontend/src/pages/mfa-cleanup.test.tsx#"goes back to the remembered path, not the dashboard") (test: frontend/src/pages/mfa-cleanup.test.tsx#"a restricted session is kept on the page") (test: frontend/src/pages/login-return-to.test.tsx#"keeps it through the second-factor step and uses it when that finishes")
15. A remembered path is ignored once it is older than 15 minutes (`RETURN_TO_TTL_MS`, 900,000 ms). A time that is not a number is ignored too. A path with no time beside it is followed (written by code that kept no time). `peekReturnTo` only reads; `takeReturnTo` also clears both keys, whether the value was followed, too old or unsafe. (src: frontend/src/lib/returnTo.ts#read) (src: frontend/src/lib/returnTo.ts#takeReturnTo) (test: frontend/src/lib/returnTo.test.ts#"is not followed after fifteen minutes, and is dropped") (test: frontend/src/lib/returnTo.test.ts#"is followed just inside it") (test: frontend/src/lib/returnTo.test.ts#"does not trust a time that is not a number") (test: frontend/src/lib/returnTo.test.ts#"clears an unsafe value and answers null") The test for a path with no time beside it is `follows a path that has no time at all` in the same file; its title continues in parentheses, which the citation form cannot quote.
16. `safeReturnPath(p, origin = window.location.origin)` answers null for anything that is not a string and for an empty string. It accepts a path only when it starts with a slash, holds no raw control character (below `0x20`, or DEL) and no percent-encoded control character (`%00` to `%1f`, `%7f`, in either case), resolves against the origin to the same origin, does not start with `//` after resolving, and is not the sign-in page (`/login` or `/login/...`, in any letter case). What it returns is the resolved path and query, so `/a/./b/../c?x=1` comes back as `/a/c?x=1`, and a fragment is dropped; what was checked is what is returned. An encoded double slash (`/%2f%2f...`) stays inside one segment and is returned as written. (src: frontend/src/lib/returnTo.ts#safeReturnPath) (test: frontend/src/router.return-to.test.tsx#"never follows the sign-in page, in any case") (test: frontend/src/lib/returnTo.test.ts#"returns the resolved path, not the raw string") (test: frontend/src/lib/returnTo.test.ts#"keeps an encoded double slash inside one segment") (test: frontend/src/lib/returnTo.test.ts#"refuses a non-string %j")
17. `rememberReturnTo` stores the path and query, never the fragment, with the time it was stored. A value that is not a safe path leaves what was stored before in place. (src: frontend/src/lib/returnTo.ts#rememberReturnTo) (test: frontend/src/lib/returnTo.test.ts#"keeps the path and the query, and the time it was kept") (test: frontend/src/lib/returnTo.test.ts#"never stores %j, and leaves what was there alone")
18. Sign-out clears the return-to memory: the sign-out handler in `Layout` waits for the `logout` call, stops with a message if it fails (see [[state-stores]], rule 3), and otherwise clears the hidden notices, calls `forgetReturnTo`, clears the auth store and sets `window.location.href` to `/login`. The "sign out everywhere" action does the same after it succeeds. The opposite happens on a `401` from the API: the API client stores the current address for the next sign-in (the second row of the writers table). (src: frontend/src/components/Layout.tsx#Layout) (src: frontend/src/lib/returnTo.ts#forgetReturnTo) (src: frontend/src/pages/AccountPage.tsx#SignOutEverywhereSection) (test: frontend/src/components/Layout.logout-notices.test.tsx#"forgets where the last person was going") (test: frontend/src/pages/account-sign-out-everywhere.test.tsx#"forgets where this tab was going, so the next person is not sent there") (test: frontend/src/api/client-return-to.test.ts#"stores the path and the query before it navigates to /login") (test: frontend/src/api/client-return-to.test.ts#"stores nothing on the login page, which does not redirect either") (test: frontend/src/api/client-return-to.test.ts#"stores nothing for a refused proof, which keeps the session")
19. The public address list has eleven entries: `/login`, `/setup`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password`, `/submit`, `/track`, `/g`, `/connect` and `/mfa-cleanup`. `isPublicPath` drops trailing slashes (unless the path is `/` alone) before it compares, and `/g` matches `/g/...` too, so `/gx` is not public. (src: frontend/src/lib/publicPaths.ts#isPublicPath) (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS) (test: frontend/src/components/theme/RootShell.test.tsx#"lists the pages that have no sidebar") (test: frontend/src/components/theme/RootShell.test.tsx#"%s is %s")
20. The root shell renders the page (`Outlet`) and, after it and on public pages only, the appearance switch (`ThemeSwitch` with `variant="icons"`) inside an element with the classes `absolute right-3 top-3 z-30`. Pages with a sidebar hold the switch in the sidebar footer (`Layout`). (src: frontend/src/components/theme/RootShell.tsx#RootShell) (src: frontend/src/components/Layout.tsx#Layout) (test: frontend/src/components/theme/RootShell.test.tsx#"shows the switch on %s") (test: frontend/src/components/theme/RootShell.test.tsx#"does not show it on %s") The test of the corner classes is `puts it in the top right corner of the page` in the same file; its title continues in parentheses, which the citation form cannot quote.
21. The redirect allow-list editor accepts four kinds of entry: an exact address (`exact`, shown as "This address only"), an address ending in `/` (`prefix`, "Everything under this address"), a host name (`host`, "Every page on this host, on any port"), and `localhost` in any case (`computer`, "Apps on this computer"). An entry that holds `://` is an address; `localhost` is tested next; any other entry is a host. (src: frontend/src/lib/redirectAllowList.ts#classifyEntry) (src: frontend/src/lib/redirectAllowList.ts#KIND_WORDS) (test: frontend/src/lib/redirectAllowList.test.ts#"%s is %s")
22. An address needs `https`, except `http` for `localhost`, `127.0.0.1` and `[::1]` (any other scheme or `http` on another host: "Only https addresses are allowed (http only for localhost, 127.0.0.1 and [::1])."). An entry is trimmed first and must be printable ASCII (`0x21` to `0x7e`, so no inner space and no non-ASCII letter); an entry holding a `#` or a backslash is refused. An address with a user part (`@`) or a `%` in its authority, an empty authority, or a port that is empty, below 1 or above 65535 is refused. A host (checked after lower-casing) is letters, digits, dots and hyphens only, at most 253 characters, with no leading or trailing dot, no `..` and no leading hyphen; an `https` address may also hold a bracketed IPv6 host. A host entry is written without a port ("Write the host without a port: a host admits every port. To name a port, give the full callback address."), and `localhost:3000` is refused the same way. An empty entry is refused ("Type something to add: the list is empty otherwise."). Every other refusal says "That is not a place an app may return to. Use a full callback address (https://claude.ai/api/mcp/auth_callback), an address ending in / to allow everything under it, a host name (claude.ai), or localhost." (src: frontend/src/lib/redirectAllowList.ts#classifyEntry) (src: frontend/src/lib/redirectAllowList.ts#validHost) (test: frontend/src/lib/redirectAllowList.test.ts#"%j")
23. The list holds at most 50 entries (`MAX_ALLOW_LIST`, the same number as the server's `MaxAllowListEntries`). A host or `localhost` entry is stored in lower case; an address keeps its case, because its path may depend on it. An entry already in the list is refused, a host or `localhost` compared without case and an address compared exactly. The refusal reads "That entry is already in the list." (src: frontend/src/lib/redirectAllowList.ts#addEntry) (src: backend/internal/domain/connection/allowlist.go#MaxAllowListEntries) (test: frontend/src/lib/redirectAllowList.test.ts#"refuses one already there, in any case for a host") (test: frontend/src/lib/redirectAllowList.test.ts#"keeps the case of an address, which a path may depend on")
24. The editor's suggested entries are the callback addresses for claude.ai, claude.com and ChatGPT, and `localhost`: `https://claude.ai/api/mcp/auth_callback`, `https://claude.com/api/mcp/auth_callback`, `https://chatgpt.com/connector_platform_oauth_redirect` and `localhost`. The editor lives in the MCP connections section of the settings; it lists each stored entry with the words of its kind, or "The server may refuse this entry" for one that does not classify, adds on Enter without submitting the page, and disables a suggestion already in the list (compared in lower case). (src: frontend/src/lib/redirectAllowList.ts#SUGGESTED_ENTRIES) (src: frontend/src/pages/admin/settings/sections/MCPConnectionsSection.tsx#MCPConnectionsSection) (test: frontend/src/lib/redirectAllowList.test.ts#"are the ones DESIGN names, and each is a valid entry") (test: frontend/src/pages/admin/settings-mcp-connections.test.tsx#"lists what is stored, each with what it admits, as text") (test: frontend/src/pages/admin/settings-mcp-connections.test.tsx#"adds with Enter, and Enter does not save the page") (test: frontend/src/pages/admin/settings-mcp-connections.test.tsx#"a suggestion already in the list is not offered again")
    > [!question] No test pins this.
25. Five routes parse their search string in `validateSearch` and drop what does not parse: `/reports` (`kpiSearchToRecord(kpiSearchFromRecord(search))`, which gives `{ range: 30 }` for an empty address), `/tickets` (`parseTicketSearch`, which keeps `relation` only when it is `cc` or `all`: an absent value and `mine` are the same and are not stored), `/admin/audit` (`parseAuditSearch`), `/admin/custom-fields` (the `field` value is kept only when it is a non-empty string) and `/mfa-cleanup` (rule 28). (src: frontend/src/lib/kpi.ts#kpiSearchFromRecord) (src: frontend/src/lib/ticketSearch.ts#parseTicketSearch) (src: frontend/src/lib/auditSearch.ts#parseAuditSearch) (test: frontend/src/router.reports-guard.test.tsx#"cleans the address it is given") (test: frontend/src/lib/ticketSearch.test.ts#"absent and mine are the same, so only cc and all are stored") (test: frontend/src/router.audit-guard.test.tsx#"drops one that is not, whatever else is in the address")
    Test gap: The `/admin/custom-fields` `field` rule has no test of its own.
    > [!question] No test pins this.
26. `addEntry` checks in this order: the entry's own classification (rule 22), then the 50-entry cap, then the duplicate test. A host or `localhost` entry is lower-cased before the duplicate test. The refusal for a full list reads "The list holds at most 50 entries." and the reason of a classification refusal is passed on unchanged. (src: frontend/src/lib/redirectAllowList.ts#addEntry) (test: frontend/src/lib/redirectAllowList.test.ts#"refuses a ${MAX_ALLOW_LIST + 1}th entry") (test: frontend/src/lib/redirectAllowList.test.ts#"passes on the reason an entry is refused for")
27. `safeReturnPath` refuses `/login` and `/login/...` in any letter case, but accepts `/loginx`, `/logins` and `/admin/login`, because only the whole first segment is compared. (src: frontend/src/lib/returnTo.ts#safeReturnPath) (test: frontend/src/lib/returnTo.test.ts#"accepts %j, which is not the sign-in page")
28. The `/mfa-cleanup` search is read by `validateSearch`: the result is `{ removedPasskey: true }` when `removedPasskey` is the string `true`, the string `1` or the boolean `true`, and `{}` otherwise. `1` is what `openMfaCleanup` writes; `true` is what a typed route search gives. The route's component, `MFACleanupRoute`, reads the value and renders `MFACleanupPage`. (src: frontend/src/router.tsx#mfaCleanupRoute) (src: frontend/src/pages/MFACleanupPage.tsx#MFACleanupRoute) (test: frontend/src/router.mfa-cleanup.test.tsx#"reads ?removedPasskey=true and nothing else from the address")
29. `/g` has no guard, so the router does not send a restricted session away from it: a copy's own link, with its token in the address, opens in a browser whose session still owes the cleanup screen, and the page stays on `/g`. (With no token in the address and a kept link, the page itself sends a restricted session to the cleanup screen: rule 31.) The token is in the URL fragment (`/g#<token>`), which a browser never sends to a server; the page reads it once on mount (`window.location.hash` without the `#`) and then replaces the history entry with `/g`, so the token does not stay in the address bar or the history. The guest page decides what a copy sees (see [[copy-recipients]] and [[guest-access]]). (src: frontend/src/router.tsx#guestViewRoute) (src: frontend/src/pages/GuestTicketViewPage.tsx#GuestTicketViewPage) (test: frontend/src/router.mfa-cleanup.test.tsx#"/g has no guard, so a copy\'s own link opens with a restricted session in the browser") (test: frontend/e2e/copy-recipients.spec.ts#"a restricted session on /g: the copy link still opens, and the page stays on /g") Tested by `frontend/src/pages/guest-token-address.test.tsx`.
30. A restricted session reaches the cleanup screen through three doors, each of which remembers where the person was: `requireAuth` on a page load (rule 3), the API client on any `403` whose code is `mfa_cleanup_required`, and `openMfaCleanup` when a factor change leaves the session restricted. The screen itself is never remembered and never sent to itself. (src: frontend/src/router.tsx#requireAuth) (src: frontend/src/lib/mfaCleanup.ts#openMfaCleanup) (test: frontend/src/router.mfa-cleanup.test.tsx#"the cleanup screen is the only guarded place a restricted session is sent to, and /g is not it") (test: frontend/src/api/client.mfa-cleanup.test.ts#"does not send the cleanup screen to itself") (test: frontend/src/lib/mfaCleanup.test.ts#"does not remember the cleanup screen itself")
31. A copy link that no longer opens a ticket for a guest (the copy was converted when the person signed up, see [[copy-recipients]]) is traded for the ticket once the person is signed in. On the guest page's bad-link card, following "Sign in" keeps the token in `ghd:cc-link` (`keepCCLink`, only when the address held a token) and remembers `/g` as the return path. After the sign-in `/g` opens with no token in the address and a kept link, so the page calls `GET /me`: an error shows the sign-in line and keeps the link; `mfa_cleanup_required` calls `openMfaCleanup` and keeps the link; otherwise it calls `POST /me/cc-link` with the token, forgets the link and goes to `/tickets/<ticket_id>`. A `404` forgets the link and says "This link no longer works."; a `401` shows the sign-in line; any other failure keeps the link for another try. (src: frontend/src/pages/GuestTicketViewPage.tsx#BadLink) (src: frontend/src/lib/ccLink.ts#keepCCLink) (src: frontend/src/api/client.ts#redeemCCLink) (test: frontend/src/pages/guest-cc-link.test.tsx#"a dead link shows the sign-in line, and Sign in keeps the token for the round trip") (test: frontend/src/pages/guest-cc-link.test.tsx#"a signed-in person with a stored link is taken to the ticket it opens, and the link is forgotten") (test: frontend/src/pages/guest-cc-link.test.tsx#"keepsTokenAcrossCleanup: a restricted session is sent to the cleanup screen and the stored link stays") (test: frontend/src/pages/guest-cc-link.test.tsx#"a stored link the server no longer answers for is forgotten and says so") (test: frontend/e2e/copy-recipients.spec.ts#"an old copy link, once signed up, leads to the ticket, and Copied to me lists it")
32. `/after-upgrade` is not in `PUBLIC_PATHS` and its page does not render `Layout`, so it shows neither the corner switch nor the sidebar switch. (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS) (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (test: frontend/src/components/theme/RootShell.test.tsx#"lists the pages that have no sidebar") The test asserts the exact list of the eleven paths in `PUBLIC_PATHS`, and `/after-upgrade` is not among them. No test pins that its page does not render `Layout`, or that neither switch shows there.
    > [!question] No test pins this.

## Edge cases

1. `/admin/settings/general` is opened by a signed-out person: the guard sends them to `/login`. (test: frontend/src/router.settings-pages.test.tsx#"sends someone signed out to the login page")
2. A requester opens `/reports`: they go to `/dashboard`. (test: frontend/src/router.reports-guard.test.tsx#"turns a requester back to the dashboard")
3. An administrator opens `/after-upgrade` after finishing the wizard: they go to `/dashboard`. (test: frontend/src/router.after-upgrade.test.tsx#"turns an administrator who has answered back to the dashboard")
4. A fresh install: the dashboard does not send the administrator to the wizard, because setup recorded the answer. (test: frontend/src/router.after-upgrade.test.tsx#"does not on a fresh install, where setup recorded the answer")
5. A remembered path with a query value that holds a question mark keeps that value whole. (test: frontend/src/lib/returnTo.test.ts#"keeps a query value that holds a question mark whole")
6. A remembered path that is not on this site is ignored and cleared by the dashboard guard. (test: frontend/src/router.return-to.test.tsx#"ignores an address that is not a path on this site, and clears it")
7. `//evil.example` as a remembered path is refused, as is `/\evil.example`. (src: frontend/src/lib/returnTo.ts#safeReturnPath) The table test that pins these cases is `refuses %j (%s)` in `frontend/src/lib/returnTo.test.ts`; its title has parentheses, which the citation form cannot quote.
8. `/admin/email-templates?t=ticket_created` lands on the Templates tab with `?t=` kept. (test: frontend/src/router.settings-pages.test.tsx#"lands /admin/email-templates?t=ticket_created on the Templates tab with ?t= kept")
9. An `/admin/audit` search with a `credential_id` that is not a UUID drops that value. (test: frontend/src/router.audit-guard.test.tsx#"drops one that is not, whatever else is in the address")
10. A restricted session opens `/tickets?page=2`: the guard remembers `/tickets?page=2` and sends the person to `/mfa-cleanup`. (test: frontend/src/router.mfa-cleanup.test.tsx#"remembers where the person was going, so a verified proof returns there")
11. A person who signed in at the identity provider after "Confirm it's you" lands on `/dashboard` and is sent back to the page they were on, once, before any wizard check. (test: frontend/src/router.return-to.test.tsx#"sends the person back to %s exactly, and forgets it")
12. A consent-page address survives a trip through `/login` and the wizard check: the administrator is sent back to `/connect?request=...` first and asked about the wizard at the next landing. (test: frontend/src/router.connect.test.tsx#"goes back to where the person was going, query included, and clears it") (test: frontend/e2e/connect.spec.ts#"without a session the page sends the person to sign in and keeps the way back")
13. A bad stored address (`//evil.example`, `/%09`, an absolute address) is ignored and cleared; the person lands on the dashboard. (test: frontend/src/router.connect.test.tsx#"ignores and clears %j, and lands on the dashboard")

## Flows

```mermaid
flowchart TD
    A[Navigate to /dashboard] --> B{user in auth store?}
    B -- no --> C[GET /me]
    C -- refused, below 500 --> L[redirect /login]
    C -- no answer or 500+ --> X[RouteError]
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

```mermaid
flowchart TD
    S[A sign-in interrupted a person] --> W[a writer stores path and query<br/>ghd:return-to and ghd:return-to:at]
    W --> I{how does the sign-in finish?}
    I -- through the login page's own code --> LP[LoginPage takes the path<br/>navigates to it, else /dashboard]
    I -- via the identity provider --> DG[lands on /dashboard<br/>dashboardGuard takes the path]
    I -- proof on the cleanup screen --> CP[MFACleanupPage takes the path<br/>navigates to it, else /dashboard]
    LP --> T{safe and under 15 minutes?}
    DG --> T
    CP --> T
    T -- yes --> G[go to the path, once]
    T -- no --> N[ignored and cleared]
```

Caption: the readers of the return-to memory. Each of the three moves the person through `takeReturnTo`, so a value is followed once and a bad or old one is cleared; the login page's "Go back to what you were doing" link, shown after a refused re-authentication, reads with `peekReturnTo` and calls `takeReturnTo` when it is followed. (src: frontend/src/lib/returnTo.ts#takeReturnTo) (src: frontend/src/pages/LoginPage.tsx#LoginPage) (src: frontend/src/pages/MFACleanupPage.tsx#MFACleanupPage)

## Interfaces

### REST

The guards call `GET /me` (`getMe`), `GET /setup/status` (`getSetupStatus`) and `GET /admin/settings` (`getSettings`). The guest page calls `POST /me/cc-link` (`redeemCCLink`, rule 31). The OpenAPI operation IDs are listed in [[route-map]]; this note names the frontend functions only.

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
| `/admin/settings/authentication/saml` | `requireAdmin` | `adminSettingsAuthenticationSAMLRoute` | `frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx` |
| `/admin/settings/authentication/oidc` | `requireAdmin` | `adminSettingsAuthenticationOIDCRoute` | `frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx` |
| `/admin/settings/authentication/api` | `requireAdmin` | `adminSettingsAuthenticationAPIRoute` | `frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx` |
| `/admin/settings/authentication/mcp` | `requireAdmin` | `adminSettingsAuthenticationMCPRoute` | `frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx` |
| `/admin/settings/authentication/connected-apps` | `requireAdmin` | `adminSettingsAuthenticationConnectedAppsRoute` | `frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx` |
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
| `/mfa-cleanup` | - (the page checks `GET /me` itself) | `mfaCleanupRoute` | `frontend/src/pages/MFACleanupPage.tsx` (`MFACleanupRoute` renders `MFACleanupPage`) |
| `/` | inline: setup status, then redirect | `indexRoute` | none |

Pages are in [[fe-pages]] and [[fe-pages-admin]]. The `/admin/settings/*` pages are described in [[settings-shell-and-drafts]].


## Configuration

Settings keys read by the router: none by name. The `/after-upgrade` and `/dashboard` guards read the settings dump (`GET /admin/settings`) and look at one key, `post_upgrade_130_seen` (a boolean: only the value `true` means the wizard has been answered; see [[settings-keys]] and [[post-upgrade-wizard]]). The allow-list helper is the editor's copy of the rule for `mcp_connection_redirect_hosts` (a list of at most 50 strings; see [[settings-keys]] and [[mcp-connections]]).

Environment variables: none. See [[env-vars]].

## Events and audit

Not applicable: the router raises no events and writes no audit entries.

## Security notes

- A guard is a convenience for the person, not the access control. The server checks every call (see [[viewer-layer]] and [[capability-table]]). A requester who types an admin address sees the redirect, and an API call that the server refuses gets a `401` or `403`.
- The return-to path is the only stored value found by a search of `sessionStorage` and `localStorage` under `frontend/src` that is later used as an address to navigate to. It is checked on write and on read (rules 14 to 17): same origin, a single leading slash, no control characters, not the sign-in page, and it is returned in its resolved form. A value planted in storage by other means is refused the same way on read, and cleared by `takeReturnTo`. (test: frontend/src/lib/returnTo.test.ts#"does not follow %j that got in some other way")
- The router sends a restricted session to the cleanup screen from every guarded route (rule 3), and the API client does so on any `403` whose code is `mfa_cleanup_required` (rule 30). The server is what refuses a restricted session's calls (see [[sessions-and-jwt]]); the redirect is the person's way to the one page that can lift the restriction. The guard-less routes, among them `/g`, are outside the redirect (rules 13 and 29).
- The copy link's token lives in the URL fragment so that no server log, proxy or `Referer` header holds it, and is wiped from the address bar and history on mount (rule 29). The kept copy of an old link in `sessionStorage` (`ghd:cc-link`) is per tab, and is forgotten once redeemed or answered `404` (rule 31). The comment in `ccLink.ts` says the token is kept "per tab (sessionStorage), read and forgotten by the guest page, and never sent anywhere but /me/cc-link".
- The redirect allow-list helper is a copy of the server's rule for the apps that may return to. The server decides what it accepts (`connection.ParseAllowList`: its comment names the same four forms, and a list of more than `MaxAllowListEntries` (50) entries is unreadable and fails closed). The helper does not call the server. See [[mcp-connections]]. (src: backend/internal/domain/connection/allowlist.go#ParseAllowList)

## Tests that pin it

- `frontend/src/router.*.test.tsx`: nine files and 50 `it` or `it.each` declarations (a table counts once; counted by script): after-upgrade (8), audit-guard (5), connect (6), email-templates-guard (2), mfa-cleanup (8), reports-guard (3), return-to (6), settings-pages (10) and webhooks-guard (2). They call each route's `beforeLoad` and `validateSearch` through `router.routesByPath`. They are the route tests named in rules 3 to 14.
- `frontend/src/router.mfa-cleanup.test.tsx`: the boot check for a restricted session (rule 3), the cleanup route outside the guards and its search (rules 13 and 28), and the guest page `/g` outside the guards (rules 13 and 29).
- `frontend/src/lib/returnTo.test.ts` (22 declarations): the path rules, the lifetime, `peekReturnTo`, `takeReturnTo` and `forgetReturnTo` (rules 15 to 17 and 27).
- `frontend/src/lib/redirectAllowList.test.ts` (9 declarations): the four forms, the refusals and the list rules (rules 21 to 24 and 26).
- `frontend/src/components/theme/RootShell.test.tsx` (7 declarations): the public-path list, the corner switch and the root shell (rules 1, 19 and 20).
- The writers of the memory: `frontend/src/api/client-return-to.test.ts`, `frontend/src/api/client.mfa-cleanup.test.ts`, `frontend/src/lib/mfaCleanup.test.ts`, `frontend/src/lib/enrolNow.test.ts`, `frontend/src/components/reauth-dialog.test.tsx`, `frontend/src/pages/connect-page.test.tsx`; the readers and clearers: `frontend/src/pages/login-return-to.test.tsx`, `frontend/src/pages/mfa-cleanup.test.tsx`, `frontend/src/components/Layout.logout-notices.test.tsx`, `frontend/src/pages/account-sign-out-everywhere.test.tsx` (the Data section's table).
- `frontend/src/pages/guest-cc-link.test.tsx`: the kept copy link and its redemption (rule 31).
- Browser tests: `frontend/e2e/connect.spec.ts` (a signed-out visitor to the consent page is sent to `/login` with the way back kept), `frontend/e2e/copy-recipients.spec.ts` (a restricted session on `/g`, and an old copy link redeemed after sign-up) and `frontend/e2e/after-upgrade.spec.ts` (the dashboard sends an upgraded install's administrator to `/after-upgrade`). (test: frontend/e2e/after-upgrade.spec.ts#"an upgraded install is walked through the wizard once, at 320px")
- `frontend/src/components/Layout.routing-nav.test.tsx`: the Routing tab of the Tickets bar and the sidebar's Tickets hub link, not the guards.

## Rebuild checklist

- [ ] C1 Not applicable: no tables. The three `sessionStorage` keys are in the Data section.
- [x] C2 Routes listed with their guard (the Interfaces table). The REST operation IDs are in [[route-map]].
- [ ] C3 Not applicable: no MCP tools.
- [x] C4 The one setting key read by the guards, `post_upgrade_130_seen`, is named in Configuration.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 Every page component is named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none govern the routes.
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the 44-route table with guards, the three guard helpers, the dashboard order, the three storage keys with every writer, reader and clearer, the 15-minute return-to rule and its safety checks, the public path list, the guest page outside the guards with its copy-link round trip, and the redirect allow-list rules.

To rebuild: create the root route with `RootShell` and the 50 flat routes of the table; write `requireAuth`, `requireAdmin` and `requireStaff` as in rules 3 to 5, and `dashboardGuard` in the order of rule 6; give the ten routes of rule 13 no `beforeLoad`; write `returnTo.ts` with the two keys, the 15-minute limit and `safeReturnPath` (rules 14 to 17 and 27); write `publicPaths.ts` with the eleven paths and mount the corner switch in the root shell. The proof is the nine `router.*.test.tsx` files, `returnTo.test.ts`, `redirectAllowList.test.ts` and `RootShell.test.tsx`, which exercise each rule above.

## Open questions

No disagreement between `DESIGN.md` and the code was found in the rules above; the three DESIGN passages named under Spec match what the router does. The gaps are the items marked "No test pins this." in the Data section and in rules 8 to 10, 24, 25, 29 and 32.

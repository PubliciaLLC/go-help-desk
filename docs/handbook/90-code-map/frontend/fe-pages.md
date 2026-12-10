---
title: "Code map: frontend/src/pages"
type: package
area: code-map
owner_area: frontend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - frontend/src/pages/*.tsx
  - frontend/src/router.tsx
design_sections: []
migrations: []
openapi_tags: []
aliases: [fe-pages, route pages code map, router code map]
---
# Code map: frontend/src/pages

`frontend/src/pages` (the top-level pages; the administrator pages are in `frontend/src/pages/admin`, see [[fe-pages-admin]])

## Responsibility

This folder holds one React component per route for the person-facing pages: sign-in and first-run setup, the dashboard, the ticket list, ticket detail and new-ticket pages, the account page, reports, the guest pages, signup and password recovery, the MCP connection page, and the after-upgrade wizard. Each page loads its data through `frontend/src/api`, and shows it with the components in `frontend/src/components`.

The route table itself is in `frontend/src/router.tsx`, not in this folder. This note lists it, because a rebuilder needs every route and its guard in one place. The guard functions are in the same file.

## Imports

- Allowed: the API folder, the helpers, the stores, the hooks and the components. Pages import the admin pages only through the router.
- Forbidden: a page does not import another page. Not checked by a tool; the lint configuration was not read for this note.

## Files

Eighteen non-test page files sit at the top level (`ls`, counted at the code commit `886631b18f9ba3a9c5a949dc7a1539b284799d34`; 17 before the S1 change): `AccountPage.tsx`, `AfterUpgradePage.tsx`, `ConnectPage.tsx`, `DashboardPage.tsx`, `ForgotPasswordPage.tsx`, `GuestTicketPage.tsx`, `GuestTicketViewPage.tsx`, `GuestTrackPage.tsx`, `LoginPage.tsx`, `MFACleanupPage.tsx` (the cleanup screen, S1), `NewTicketPage.tsx`, `ReportsPage.tsx`, `ResetPasswordPage.tsx`, `SetupPage.tsx`, `SignupPage.tsx`, `TicketDetailPage.tsx`, `TicketListPage.tsx` and `VerifyEmailPage.tsx`. The router also names `frontend/src/pages/admin/*` pages, listed in [[fe-pages-admin]].

## Routes

The router defines 44 routes (`grep -c` of `^const .*Route = createRoute` in `frontend/src/router.tsx`, which is 44 at the code commit; 43 before the S1 change). Each row gives the path, the page component and the guard that runs before the page loads. "none" means the route has no `beforeLoad`.

| Path | Component | Guard (`beforeLoad`) |
|---|---|---|
| `/login` | `LoginPage` | none (public) |
| `/connect` | `ConnectPage` | none (public) |
| `/mfa-cleanup` | `MFACleanupRoute` (the component of `MFACleanupPage.tsx`) | none. The guards send a restricted session here, so a guard here would send it to itself. `?removedPasskey=1` (or `true`) selects the variant shown after the person removed the passkey the session signed in with (src: frontend/src/router.tsx#mfaCleanupRoute) |
| `/setup` | `SetupPage` | redirects to `/login` unless `GET /setup/status` reports that setup is needed |
| `/dashboard` | `DashboardPage` | `dashboardGuard`: signed in; then the remembered return path, if any; then, for an administrator, `/after-upgrade` while the wizard is owed |
| `/after-upgrade` | `AfterUpgradePage` | `requireAdmin`, then redirects to `/dashboard` unless the wizard is owed |
| `/reports` | `ReportsPage` | `requireStaff` (not a requester) |
| `/tickets` | `TicketListPage` | `requireAuth` |
| `/tickets/new` | `NewTicketPage` | `requireAuth` |
| `/tickets/$id` | `TicketDetailPage` | `requireAuth` |
| `/account` | `AccountPage` | `requireAuth` |
| `/admin/users` | `UsersPage` | `requireAdmin` |
| `/admin/users/$id` | `UserDetailPage` | `requireAdmin` |
| `/admin/groups` | `GroupsPage` | `requireAdmin` |
| `/admin/roles` | `RolesPage` | `requireAdmin` |
| `/admin/categories` | `CategoriesPage` | `requireAdmin` |
| `/admin/statuses` | `StatusesPage` | `requireAdmin` |
| `/admin/settings/general` | `GeneralSettingsPage` | `requireAdmin` |
| `/admin/settings/features` | `FeaturesSettingsPage` | `requireAdmin` |
| `/admin/settings/branding` | `BrandingSettingsPage` | `requireAdmin` |
| `/admin/settings/email` | `EmailSettingsPage` | `requireAdmin` |
| `/admin/settings/email/templates` | `EmailTemplatesSettingsPage` | `requireAdmin` |
| `/admin/settings/attachments` | `AttachmentSettingsPage` | `requireAdmin` |
| `/admin/settings/guest-access` | `GuestAccessSettingsPage` | `requireAdmin` |
| `/admin/settings/authentication` | `AuthenticationSettingsPage` | `requireAdmin` |
| `/admin/settings/privacy` | `PrivacySettingsPage` | `requireAdmin` |
| `/admin/settings` | none (it redirects) | redirects with `replace` to `/admin/settings/general` |
| `/admin/audit` | `AdminAuditPage` | `requireAdmin` |
| `/admin/tags` | `TagsPage` | `requireAdmin` |
| `/admin/canned-responses` | `CannedResponsesPage` | `requireAdmin` |
| `/admin/custom-fields` | `CustomFieldsPage` | `requireAdmin` |
| `/admin/api-keys` | `APIKeysPage` | `requireAdmin` |
| `/admin/oauth-clients` | `OAuthClientsPage` | `requireAdmin` |
| `/admin/webhooks` | `WebhooksPage` | `requireAdmin` |
| `/admin/email-templates` | none (it redirects) | redirects with `replace` to `/admin/settings/email/templates`, keeping the search string |
| `/admin/routing` | `RoutingPage` | `requireAdmin` |
| `/g` | `GuestTicketViewPage` | none (public; the token rides in the fragment, not the path) |
| `/track` | `GuestTrackPage` | none (public) |
| `/submit` | `GuestTicketPage` | none (public) |
| `/signup` | `SignupPage` | none (public) |
| `/verify-email` | `VerifyEmailPage` | none (public) |
| `/forgot-password` | `ForgotPasswordPage` | none (public) |
| `/reset-password` | `ResetPasswordPage` | none (public) |
| `/` | none (it redirects) | asks `GET /setup/status`; redirects to `/setup` when setup is needed, else to `/dashboard` |

The pages with no sidebar are also listed in (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS); all of them but `/mfa-cleanup` need no session. The list has eleven entries. Its list is `/login`, `/setup`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password`, `/submit`, `/track`, `/g`, `/connect` and `/mfa-cleanup`. `/setup` has a guard in the router but is in that list too.

### The guard functions

- `requireAuth`: if the store has no user, it calls `getMe`, stores the answer, and redirects to `/login` if that call fails. Then, for a user loaded earlier or just now, a session whose `mfa_cleanup_required` is set is remembered with `rememberReturnTo` (the path and search) and redirected to `/mfa-cleanup` (src: frontend/src/router.tsx#requireAuth) (src: frontend/src/lib/returnTo.ts#rememberReturnTo).
- `requireAdmin`: `requireAuth` (so the cleanup redirect applies first), then redirects to `/dashboard` unless the role is `admin` (src: frontend/src/router.tsx#requireAdmin).
- `requireStaff`: `requireAuth`, then redirects to `/dashboard` when the role is `user` (src: frontend/src/router.tsx#requireStaff).
- `dashboardGuard`: `requireAuth`, then takes the remembered return path and redirects to it (src: frontend/src/router.tsx#dashboardGuard) (src: frontend/src/lib/returnTo.ts#takeReturnTo). For an administrator it reads the settings; a failed read lets the page through. It sends an administrator to `/after-upgrade` when the wizard is owed (src: frontend/src/lib/afterUpgrade.ts#needsAfterUpgrade).

## Who calls it

The router mounts every page. The API client sends a person to `/login` on a 401, and remembers the path (`frontend/src/api/client.ts`, see [[fe-api]]).

## Tests

The page tests sit beside the pages, for example:

- `frontend/src/pages/dashboard.test.tsx`, `frontend/src/pages/ReportsPage.test.tsx`, `frontend/src/pages/login-return-to.test.tsx`, `frontend/src/pages/setup-first-category.test.tsx`: names only, bodies not read.
- `frontend/src/router.return-to.test.tsx`, `frontend/src/router.after-upgrade.test.tsx`, `frontend/src/router.connect.test.tsx`, `frontend/src/router.settings-pages.test.tsx`: router tests at the top of `src`, names only.
- `frontend/e2e` holds the browser tests of the same routes (not listed here).

No test was run for this note.

## Chapters it serves

- [[authn-overview]], [[local-auth-and-passwords]], [[mfa-totp]], [[passkeys]], [[self-service-signup]], [[setup-and-first-run]], [[post-upgrade-wizard]]: the sign-in, setup, signup and recovery pages.
- [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-submission-by-role]], [[requester-view-and-visibility]]: the ticket pages.
- [[guest-access]]: the guest pages.
- [[kpi-reports]] and [[dashboard]]: the reports and dashboard pages.
- [[mcp-connections]]: the connect page.
- [[moc-frontend]]: the frontend map.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every route is listed with its guard (the table above; C7 for the pages)
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] `dashboardGuard` lets the page through when the settings read fails (`catch` returns). A failed read therefore skips the after-upgrade redirect for an administrator. The code says so by returning; the intent is not stated in the router comments read.

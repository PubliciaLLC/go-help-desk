---
title: Appearance and dark mode
type: chapter
area: features
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/user.go
  - backend/internal/domain/user/service.go
  - backend/internal/server/handler_me.go
  - backend/internal/server/handler_admin_users.go
  - backend/internal/server/handler_admin_groups.go
  - backend/internal/database/userstore/userstore.go
  - backend/queries/users.sql
  - backend/internal/database/migrations/000071_user_theme.up.sql
  - backend/internal/database/migrations/000071_user_theme.down.sql
  - frontend/src/lib/theme.ts
  - frontend/src/store/theme.ts
  - frontend/src/components/theme/**
  - frontend/src/components/AppearanceSection.tsx
  - frontend/src/lib/publicPaths.ts
  - frontend/src/lib/statusColor.ts
  - frontend/src/components/charts/tones.ts
  - frontend/src/components/reports/exportElement.ts
  - frontend/scripts/screenshots/lightPin.mjs
  - frontend/src/test/theme-colours.test.ts
  - frontend/src/test/theme-contrast.test.ts
  - frontend/src/index.css
  - frontend/src/styles/markdown.css
  - frontend/public/theme-init.js
  - frontend/src/api/preferences.ts
design_sections:
  - Appearance (dark mode) (#709, 1.3.0)
  - The choice and where it is stored
  - Which theme a page uses (precedence)
  - The switch
  - "Colours: tokens, not palette classes"
  - Charts and exports
  - Editor and rendered Markdown
  - Website screenshots
  - Not in scope
migrations: ["000071"]
openapi_tags: ["Account"]
aliases: [dark mode, theme, appearance, ghd.theme]
---
# Appearance and dark mode

Every person chooses how the help desk looks: **Light**, **Dark** or **Match my device**. The
choice belongs to the account (`users.theme`), so it follows the person between devices, and the
browser keeps a copy (`ghd.theme` in `localStorage`) so that pages before sign-in look the same.
Nobody else can set it: there is no instance default and no administrator switch. In the browser,
every colour is a semantic token whose value changes with a `dark` class on `<html>`; a unit test
keeps palette colours out of the source, with eight exempt places (rule 27).

**Spec:** `DESIGN.md`, section "Appearance (dark mode) (#709, 1.3.0)" and its subsections "The
choice and where it is stored", "Which theme a page uses (precedence)", "The switch", "Colours:
tokens, not palette classes", "Charts and exports", "Editor and rendered Markdown", "Website
screenshots" and "Not in scope". This note maps the spec to the code and states what a rebuilder
needs. DESIGN.md wins on conflict.

## Scope

In: the `users.theme` column and its route; which server answers carry the theme and which do not;
the precedence rules in the browser; the switch in its three places; the token system and the
colour guard; status colours in dark; charts, PNG export, Markdown and website screenshots as the
theme touches them.

Out: how `theme-init.js` sets the theme before first paint and why it is a file
([[theme-and-no-flash]]); the Markdown pipeline beyond its colours ([[markdown-pipeline]]); the
UI primitives ([[ui-components]]); the KPI export itself ([[kpi-reports]]); the account page as a
whole ([[users-and-user-management]]). Branding is unchanged by the theme
([[branding-and-site-icon]]). The strict JSON reader every body goes through is described in
[[request-policy]] and [[api-conventions#Request bodies]]; this note states only what it does to
this route.

## Concepts

- **Preference**: what the person chose, one of `light`, `dark`, `device`
  (`ThemePreference` in `frontend/src/api/types.ts`; `user.Theme` in Go).
- **Resolved theme**: `light` or `dark`; `device` resolves through
  `matchMedia('(prefers-color-scheme: dark)')`, and a browser without `matchMedia` is light.
- **`ghd.theme`**: the one `localStorage` key, holding the last preference chosen or adopted on
  this browser by anyone.
- **Token**: a CSS custom property such as `--fg-muted`, defined for light on `:root` and
  overridden for dark on `.dark`, and registered with Tailwind so `text-fg-muted` is a utility.
- **Colour guard**: a unit test that fails on a palette class or a colour literal in the source.
- **Machine credential**: an API key or OAuth client ([[glossary#Machine credential]]).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | reads and writes `theme` only; `updated_at` is not touched | [[data-identity-and-sessions#users]] |

`users.theme` is `text NOT NULL DEFAULT 'device'` with
`CONSTRAINT users_theme_valid CHECK (theme IN ('light', 'dark', 'device'))`, added by migration
000071 (src: backend/internal/database/migrations/000071_user_theme.up.sql:15). A constant
default is a catalogue change, so no table rewrite; every existing account reads `device`. The
down step drops the column, with `IF EXISTS`, so a repeat is harmless
(src: backend/internal/database/migrations/000071_user_theme.down.sql:3). A test runs both
files against a stand-in table: no rewrite (the file node is unchanged), a row that existed before
reads `device`, an `INSERT` that does not name the column gets `device`, `light`, `dark` and
`device` are accepted, and `auto`, `Dark`, `system`, the empty string, `NULL` and an `UPDATE` to
`auto` are refused. (test: backend/internal/database/migration_000071_user_theme_test.go#TestMigrationTheme_UserTheme)
The only statement in `backend/queries/` that names the column is `SetUserTheme`
(src: backend/queries/users.sql:256): no `INSERT` and no whole-row `UPDATE` mentions it, and the
store's row converter copies it into `User.Theme` (src: backend/internal/database/userstore/userstore.go#convertRow).
Service accounts have the column and never use it.

The browser stores one more value, `ghd.theme`, outside the server (rule 9).

### Token values

The colour tokens are the data of the colour rules (25 to 29). Each row below is one custom property of `frontend/src/index.css` as the `:root` block (light) and the `.dark` block (dark) define it at this commit, written by script from those blocks; `--radius: 0.5rem` is the one non-colour property of `:root` and is left out. A bare name such as `gray-50` is Tailwind's palette variable `var(--color-gray-50)`. "As light" means `.dark` does not override the token; a token that points at another one (`muted-foreground` points at `fg-faint`) then follows the other token's dark value. `color-mix` is always `in oklab`; `subtle` and the `-soft`, `selected` and `selected-strong` tints mix over the dark card (`gray-900`) so that they sit on it without a hard edge, which is the comment above the `.dark` block. The contrast test of rule 28 asserts the pairs these values must meet, so a rebuilder who changes a value runs it.

| Token | Light (`:root`) | Dark (`.dark`) |
|---|---|---|
| `canvas` | `gray-50` | `gray-950` |
| `card` | `white` | `gray-900` |
| `card-foreground` | `gray-900` | `gray-50` |
| `popover` | `white` | `gray-900` |
| `popover-foreground` | `gray-900` | `gray-50` |
| `background` | `white` | `gray-950` |
| `foreground` | `gray-900` | `gray-50` |
| `subtle` | `gray-50` | `color-mix(in oklab, gray-800 50%, gray-900)` |
| `muted` | `gray-100` | `gray-800` |
| `muted-strong` | `gray-200` | `gray-700` |
| `overlay` | `oklch(0 0 0 / 0.4)` | `oklch(0 0 0 / 0.6)` |
| `code` | `oklch(0 0 0 / 0.1)` | `oklch(1 0 0 / 0.1)` |
| `highlight` | `yellow-200` | `color-mix(in oklab, yellow-400 35%, transparent)` |
| `inverse` | `gray-900` | `gray-100` |
| `inverse-foreground` | `white` | `gray-900` |
| `fg` | `gray-900` | `gray-50` |
| `fg-soft` | `gray-700` | `gray-200` |
| `fg-muted` | `gray-600` | `gray-300` |
| `fg-faint` | `gray-500` | `gray-400` |
| `link` | `blue-600` | `blue-400` |
| `muted-foreground` | `var(--fg-faint)` | as light |
| `secondary` | `var(--muted)` | as light |
| `secondary-foreground` | `var(--fg)` | as light |
| `accent` | `var(--muted)` | as light |
| `accent-foreground` | `var(--fg)` | as light |
| `border` | `hsl(214.3 31.8% 91.4%)` | `gray-800` |
| `border-strong` | `gray-300` | `gray-700` |
| `input` | `var(--border)` | `gray-700` |
| `ring` | `blue-500` | `blue-400` |
| `selected` | `blue-50` | `color-mix(in oklab, blue-500 18%, gray-900)` |
| `selected-fg` | `blue-700` | `blue-200` |
| `selected-strong` | `blue-100` | `color-mix(in oklab, blue-500 30%, gray-900)` |
| `primary` | `blue-600` | as light |
| `primary-foreground` | `white` | as light |
| `primary-hover` | `blue-700` | as light |
| `danger` | `red-600` | as light |
| `danger-foreground` | `white` | as light |
| `danger-hover` | `red-700` | as light |
| `danger-fg` | `red-600` | `red-400` |
| `danger-fg-strong` | `red-800` | `red-200` |
| `danger-soft` | `red-50` | `color-mix(in oklab, red-500 15%, gray-900)` |
| `danger-border` | `red-200` | `red-800` |
| `warning` | `amber-500` | as light |
| `warning-foreground` | `gray-950` | as light |
| `warning-fg` | `amber-700` | `amber-400` |
| `warning-fg-strong` | `amber-900` | `amber-200` |
| `warning-soft` | `amber-50` | `color-mix(in oklab, amber-500 15%, gray-900)` |
| `warning-border` | `amber-300` | `amber-800` |
| `attention-fg` | `orange-700` | `orange-300` |
| `attention-soft` | `orange-100` | `color-mix(in oklab, orange-500 18%, gray-900)` |
| `attention-border` | `orange-300` | `orange-800` |
| `success` | `green-700` | as light |
| `success-foreground` | `white` | as light |
| `success-hover` | `green-800` | as light |
| `success-fg` | `green-700` | `green-400` |
| `success-fg-strong` | `green-800` | `green-200` |
| `success-soft` | `green-50` | `color-mix(in oklab, green-500 15%, gray-900)` |
| `success-border` | `green-200` | `green-800` |
| `info` | `blue-600` | as light |
| `info-foreground` | `white` | as light |
| `info-fg` | `blue-700` | `blue-300` |
| `info-fg-strong` | `blue-800` | `blue-200` |
| `info-soft` | `blue-50` | `color-mix(in oklab, blue-500 15%, gray-900)` |
| `info-border` | `blue-200` | `blue-800` |
| `chart-blue` | `blue-600` | `blue-400` |
| `chart-green` | `green-600` | `green-400` |
| `chart-amber` | `amber-600` | `amber-400` |
| `chart-red` | `red-600` | `red-400` |
| `chart-gray` | `gray-500` | `gray-400` |

## Rules

### The account's choice (server)

1. A theme is valid only if it is exactly `light`, `dark` or `device` (case-sensitive, no trimming). The service refuses anything else with `ErrInvalidTheme` before the store is asked, and the database CHECK refuses it again. (src: backend/internal/domain/user/user.go#Theme.Valid) (src: backend/internal/domain/user/service.go#Service.SetTheme) (test: backend/internal/domain/user/theme_test.go#TestService_SetTheme) (test: backend/internal/domain/user/theme_test.go#TestTheme_Valid) (test: backend/internal/database/userstore/theme_test.go#TestTheme_DatabaseRefusesAnUnknownValue) (spec: DESIGN.md, section "The choice and where it is stored")
2. `PATCH /api/v1/me/appearance` reads its body through the strict JSON reader `decodeJSON`, so before the theme is looked at: no body, or white space alone, is `400 bad_request` "a JSON body is required"; a non-empty body under any `Content-Type` but `application/json` (parameters such as `charset` are fine) is `415 unsupported_media_type`; a body over 1 MiB is `413 request_too_large`; malformed JSON, a non-object or bytes after the object are `400 bad_request`; any key but `theme` is `400 unknown_field`. Then a `theme` that is missing, null, not a string, or not one of the three values is `400 invalid_theme` "theme must be light, dark or device" (the handler holds `theme` as raw JSON so that a non-string is this error and not a decoding error). (src: backend/internal/server/handler_me.go#Server.handleUpdateAppearance) (src: backend/internal/server/respond.go#readJSON) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRefusesABodyItDoesNotRead) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRefusesWhatIsNotATheme) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
3. A valid theme is written with `SetUserTheme`, which updates `theme` only, leaves `updated_at` alone and skips deleted accounts; no row updated is `ErrNotFound`, which `handleError` answers `404 not_found`. The answer is `200` with the caller's `/me` view read after the write. (src: backend/queries/users.sql:256) (src: backend/internal/database/userstore/userstore.go#Store.SetTheme) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/database/userstore/theme_test.go#TestTheme_SetWritesOnlyTheTheme) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceIsSavedForEveryRole)
4. Every role may change its own theme: administrators, staff and requesters. The route sits in the `/me` router behind `RequireRole(admin, staff, user)`, `DenyMachineCredentials` and `RequireMFA`, so an API key or OAuth client is `403`, an unauthenticated caller `401`, and a session that has not passed its second factor `403`. A restricted session (`auth.Restricted`: the session passed its second step, the account holds a factor, the session is not an SSO sign-in, and it has not proved, in this session, a factor the account holds now; see [[mfa-totp]]) is refused earlier, `403 mfa_cleanup_required`, by the root cleanup gate, because the route is not on its allow-list. The route reads no ticket, so being copied on a ticket changes nothing for it: the capability table's CC cell equals the Requester cell ([[copy-recipients]]). (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceIsNotForMachineCredentials) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRequiresMFA) (spec: DESIGN.md, section "The choice and where it is stored")
5. A theme change writes no audit entry and raises no event. The test counts the rows of `audit_log` before and after. (src: backend/internal/server/handler_me.go#Server.handleUpdateAppearance) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceLeavesUpdatedAtAndWritesNoAudit) (spec: DESIGN.md, section "The choice and where it is stored")
6. `theme` is a field of the user object (`json:"theme"`), so it is in `GET /api/v1/me`, the `PATCH /me/appearance` answer, the user in a sign-in answer and the user in a sign-up answer. A new account is answered as `device` before any read: `Service.newUser` sets it, and every account the user service creates goes through it (`Create`, which the self sign-up service calls once the emailed link is verified; `CreateByAdmin`; and the first sign-in through each identity provider, `upsertOIDCOnce` and `upsertSAMLOnce`); the setup handler sets it on the first administrator it builds itself. (src: backend/internal/domain/user/user.go#User.Theme) (src: backend/internal/domain/user/service.go#Service.newUser) (src: backend/internal/domain/user/service.go#Service.upsertOIDCOnce) (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (src: backend/internal/domain/registration/service.go#Service.Verify) (src: backend/internal/server/handler_setup.go#Server.handleSetup) (test: backend/internal/server/handler_me_appearance_test.go#TestLogin_AnswerCarriesTheTheme) (test: backend/internal/domain/user/theme_test.go#TestUserService_Create_StartsOnDevice) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_ReportsDeviceForANewAccount)
7. The administrator's user list, user detail and `PATCH /admin/users/{id}` answer are built from `adminUserSummary`, which has no `theme` field, so none of them carries it. Two other administrator answers do carry it, because they return the user object itself: `POST /admin/users` answers the account it has just created (always `device`, see rule 6), and `GET /admin/groups/{id}/members` answers every member as a user object, each with its own current `theme`; the second is open to an administrator's session and to an administrator's API key holding `groups:read` (the operation lists `apiKey: ['groups:read']`). (src: backend/internal/server/handler_admin_users.go#adminUserSummary) (src: backend/internal/server/handler_admin_users.go#Server.handleCreateUser) (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroupMembers) (src: docs/api/openapi.yaml#listGroupMembers) (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserView_HasNoTheme) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_AdminUserSummaryHasNoTheme)

> [!question] DESIGN.md "The choice and where it is stored" says: "`theme` is a field of the user object, so it is in `GET /api/v1/me`, in the user object a sign-in answers with, and in the administrator's user views (read-only there)." DESIGN.md "A credential's life follows its owner's (C-03, F5)" says: "**A person's display theme is not in the administrator's view of them** (CREDENTIALS B-01): the admin user responses leave out `theme`, which a `users:read` key also reads; it is the person's own choice and shows only on their own `/me`." The comment on the `ServiceAccount` field of `adminUserSummary` says: "ServiceAccount: the identity an OAuth client acts as. Listed here so an administrator can rename it, give it groups and switch it off, and badged "Service" because it can never sign in. No appearance choice (#709) is shown here: it is the person's own, no administrator route writes it, and an administrator has no use for it (B-01, TestAdminUserView_HasNoTheme). GET /me carries it." `docs/upgrade-notes-1.3.0.md` says both: "**API (additive):** `PATCH /api/v1/me/appearance` with `{"theme": "light" | "dark" | "device"}` (a signed-in person only; API keys and OAuth clients are refused, as for the other `/me` settings) answers with the person's `/me` record, and `theme` is now a field of every user the API returns (`/me`, the sign-in answers and the admin user views)." and "**(Beta only.) The administrator's view of a user no longer returns `theme`** (a person's display choice, shown only on their own `/me`), and `PATCH /admin/users/{id}` refuses a `theme`." The code leaves `theme` out of the three views built from `adminUserSummary` and puts it in the member list of a group (rule 7).

8. An administrator cannot set or overwrite someone's theme: `PATCH /admin/users/{id}` with a `theme` key is `400 unknown_field` and changes nothing, and the whole-row `UpdateUser` statement does not name the column. (src: backend/queries/users.sql:62) (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/handler_me_appearance_test.go#TestAdminUpdateUser_DoesNotTouchTheTheme) (test: backend/internal/database/userstore/theme_test.go#TestTheme_AWholeRowUpdateLeavesItAlone)

> [!question] DESIGN.md "The choice and where it is stored" says: "`PATCH /admin/users/{id}` does not read the field, and the administrator's whole-row `UpdateUser` does not write the column, so an administrator saving a user page cannot put back an older choice." The test comment above `TestAdminUpdateUser_DoesNotTouchTheTheme` says: "The administrator's user page cannot set, or put back, somebody's choice. It used to ignore a theme in the body; since 1.3.0 (C-12) it refuses it, so the attempt is not mistaken for something that worked, and the rest of the request is not applied either." The code answers `400 unknown_field` for a `theme` key on that route.

### Which theme a page uses (browser)

9. `ghd.theme` is read through a wrapper: storage that throws, a missing storage, or a value other than the three reads as "nothing stored". A write that throws is ignored. (src: frontend/src/lib/theme.ts#readStored) (src: frontend/src/lib/theme.ts#writeStored) (test: frontend/src/store/theme.test.tsx#"is device when storage refuses") (spec: DESIGN.md, section "Which theme a page uses (precedence)")
10. Before the account is known, the page uses `ghd.theme` if it holds one of the three values, else `device`. (src: frontend/src/lib/theme.ts#initialPreference) (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"is device when nothing is stored")
11. When the account is known (on mount if the auth store already holds a user, and whenever the user's id or theme changes in the auth store: sign-in, SSO return, `/me`, a saved switch), the account's `theme` replaces the page's preference and is written to `ghd.theme`. A user object without `theme` (an older server) changes nothing. An update of the same user with the same theme does not re-apply it. (src: frontend/src/components/theme/ThemeController.tsx#ThemeController) (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"the account's value replaces what this browser had, and is stored") (test: frontend/src/store/theme.test.tsx#"does not re-apply the account value when only another field changed")
12. While a save is in flight, an account value arriving from elsewhere is ignored, so a stale `/me` answer cannot undo the new choice. `saving` stays true while any save is in flight, so two overlapping saves keep the guard up until the second answers. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"does not let an older /me answer overwrite a choice that is still being saved") (spec: DESIGN.md, section "Which theme a page uses (precedence)")
13. Signing out changes neither the preference nor `ghd.theme`, so the login page keeps the session's look. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"keeps the preference and the stored value") (test: frontend/e2e/theme.spec.ts#"signing out keeps the choice, so the login page looks the way the session did")
14. A choice made with no signed-in user applies at once, writes `ghd.theme` and sends nothing. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"applies and remembers the choice, and sends nothing")
15. A choice made while signed in applies at once, writes `ghd.theme`, and sends `PATCH /me/appearance`. On success the answer replaces the auth store's user, unless a newer save has already been confirmed or the user has changed (signed out). On failure, if the failed choice is still the current one, the page goes back to the account's last confirmed theme (the auth store's `user.theme`, else the value before the click), writes it to `ghd.theme`, and shows "Couldn't save your appearance. Try again." for 5 seconds; a failure of a choice that a newer one has replaced changes nothing. A failed save is not sent again; nothing retries it, and the person's next choice is the only new request. (src: frontend/src/store/theme.ts#useThemeStore) (src: frontend/src/store/theme.ts#SAVE_ERROR) (test: frontend/src/store/theme.test.tsx#"puts back the last value the server confirmed, not the value before the failed click") (test: frontend/src/store/theme.test.tsx#"keeps the newer choice when an older save fails after it") (test: frontend/src/store/theme.test.tsx#"forgets the error by itself after five seconds")
16. A `storage` event for `ghd.theme` with one of the three values (from another tab) is adopted without a request: `adoptLocal` applies it and does not write storage. When a user is signed in and its `theme` differs, `adoptLocal` also updates this tab's copy of the user in the auth store, so a later unrelated user update does not undo it; that update reaches `adoptServer`, which writes the same value back to `ghd.theme` (the same value the other tab stored). Signed out, nothing is written. Any other key, a cleared storage (key `null`) or an unknown value is ignored. (src: frontend/src/components/theme/ThemeController.tsx#ThemeController) (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"is followed without a request or a write") (test: frontend/src/store/theme.test.tsx#"does not undo a theme another tab chose") (test: frontend/src/store/theme.test.tsx#"is ignored when the value is not one of the three") (test: frontend/src/store/theme.test.tsx#"is ignored for another key")
17. While the preference is `device`, a change of the operating system's colour scheme is followed live through the media query's `change` event; `light` and `dark` ignore it. `ThemeController` also calls `setSystemDark` once on mount with the current system value, so the device choice is right before any change event, and removes the listener when it unmounts. (src: frontend/src/components/theme/ThemeController.tsx#ThemeController) (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"follows the system live while the preference is device") (test: frontend/src/store/theme.test.tsx#"does not follow the system when the choice is light or dark") (test: frontend/src/store/theme.test.tsx#"starts dark when the system is dark at mount") (test: frontend/src/store/theme.test.tsx#"stops listening when the controller unmounts")
18. Applying a resolved theme sets or removes `class="dark"` on `<html>`, sets `<meta name="color-scheme">` to `light` or `dark`, and sets the first `<meta name="theme-color">` to `#101828` in dark; in light it sets it to the last `theme-color` meta's content when there are two (the server adds the icon's background as a second one, see [[branding-and-site-icon]]) and to `#ffffff` otherwise. `public/theme-init.js` applies the same rules before the bundle loads; it only ever adds `dark` (the page starts light) and does not set `data-theme-switching`. (src: frontend/src/lib/theme.ts#applyTheme) (src: frontend/src/lib/theme.ts#THEME_COLOR) (test: frontend/src/lib/theme.test.ts#"sets the colour-scheme and theme-color metas") (test: frontend/src/lib/theme.test.ts#"uses the same colours as public/theme-init.js")
19. A change of theme is not animated: when the class actually changes, `data-theme-switching` is set on `<html>` for one animation frame (a 16 ms timer where the browser has no `requestAnimationFrame`), and the stylesheet turns every transition off under it (`[data-theme-switching] *` and its `::before` and `::after` get `transition: none !important`). Applying the theme the page already has starts no switch. (src: frontend/src/lib/theme.ts#applyTheme) (test: frontend/src/lib/theme.test.ts#"turns transitions off for the switch, and back on a frame later") (test: frontend/src/lib/theme.test.ts#"is idempotent, and a second call with the same theme starts no switch") (test: frontend/e2e/theme.spec.ts#"there is no animated switch: transitions are off for one frame") (spec: DESIGN.md, section "No flash of the wrong theme")

### The switch

20. One component, `ThemeSwitch`, in two variants. `icons`: three icon-only options (sun, moon, monitor) in the sidebar footer beside Sign out (`SidebarContent`, which both the permanent sidebar and the mobile drawer render) and in the top right corner of every page in `PUBLIC_PATHS` (`RootShell`, the root route's component: an absolutely positioned box at `top-3 right-3`, `z-30`). `labelled`: the words "Light", "Dark", "Match my device", in the first section of Your account, **Appearance**, with "Saved to your account, so it follows you to other devices." (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (src: frontend/src/components/theme/RootShell.tsx#RootShell) (src: frontend/src/components/Layout.tsx#SidebarContent) (src: frontend/src/components/AppearanceSection.tsx#AppearanceSection) (spec: DESIGN.md, section "The switch")
21. `PUBLIC_PATHS` is `/login`, `/setup`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password`, `/submit`, `/track`, `/g` (and any path under `/g/`), `/connect` and `/mfa-cleanup` (the cleanup screen a restricted session is kept on); a trailing slash is ignored, and `/gx` is not public. The corner switch is not drawn on any other path, `/dashboard`, `/tickets` and `/account` included. (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS) (src: frontend/src/lib/publicPaths.ts#isPublicPath) (test: frontend/src/components/theme/RootShell.test.tsx#"lists the pages that have no sidebar") (test: frontend/src/components/theme/RootShell.test.tsx#"shows it on a guest ticket address under /g/")
22. The switch is a native radio group: a `fieldset` with the legend "Appearance" (visually hidden), one radio per option with its words as the accessible name and as a `title` tooltip; each instance has its own group name so two on a page do not share a group. It saves on change; there is no Save button. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"do not share a radio group")
23. The labelled switch says "Saved." for 3 seconds after a save succeeds, and the error after a failure, in a polite live region. When a labelled switch is on the page the icon switches do not announce; an icon switch shows a failure as a tooltip and a danger-coloured frame. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"says the error in a polite live region when a save fails, and is quiet before that") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"leaves the announcing to the labelled switch when both are on the page")
24. An icon option is 28 × 28 px (`h-7 w-7`); on a coarse pointer it is 44 px tall and 32 px wide (`pointer-coarse:h-11 pointer-coarse:w-8`). The checked option is marked by the selected fill, the selected text colour and a ring-coloured border, not by fill alone. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"keeps its segments narrow enough on a coarse pointer for Sign out to share the row") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"marks the checked option by more than a fill: the selected colours and a ring-coloured border")

> [!question] DESIGN.md "The switch" says: "Targets are 28 px (44 px on a coarse pointer, as elsewhere in the sidebar)." The comment above the option's classes in `ThemeSwitch.tsx` says: "The checked option is told apart by colour and a border, not by a fill alone (a gray on white is 1.1:1, under the 3:1 WCAG asks of a state indicator). 32px wide on a coarse pointer: three of them and Sign out fit the sidebar's row; the height stays 44px." The code makes a coarse-pointer option 44 px tall and 32 px wide.

### Colours

25. `src/index.css` defines each token as a custom property on `:root` (light, mostly references to Tailwind palette variables such as `var(--color-gray-600)`) and overrides some on `.dark`; the `:root` block also sets `color-scheme: light` and the `.dark` block `color-scheme: dark`. `@theme inline` registers each token as a Tailwind colour (`--color-fg-muted: var(--fg-muted)`, so that `text-fg-muted`, `bg-card` and `ring-ring` are utilities that read the token at use and so change under `.dark`), and `@custom-variant dark (&:where(.dark, .dark *))` makes `dark:` follow the class. Counted by script over the three blocks of that file at this commit: 70 custom properties on `:root` (69 colour tokens and `--radius`), 51 on `.dark` (each of them also on `:root`), and 69 `--color-*` registrations (every `:root` token except `--radius`). A contrast-test case checks that every token a pair names is defined on `:root`, and another that `.dark` names no token `:root` lacks. (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined") (spec: DESIGN.md, section "Colours: tokens, not palette classes")
26. The token families are: surfaces (`canvas`, `card`, `popover`, `background`, `subtle`, `muted`, `muted-strong`, `overlay`, `code`, `highlight`, `inverse`, and the foregrounds `card-foreground`, `popover-foreground`, `foreground`, `inverse-foreground`), text (`fg`, `fg-soft`, `fg-muted`, `fg-faint`, `link`), lines (`border`, `border-strong`, `input`, `ring`), selection and primary (`selected`, `selected-fg`, `selected-strong`, `primary`, `primary-foreground`, `primary-hover`), meaning families `danger`, `warning`, `success`, `info` (solid fill and its foreground `-foreground`, then `-fg`, `-fg-strong`, `-soft`, `-border`; `danger` and `success` also `-hover`), `attention` (`-fg`, `-soft`, `-border` only), and charts (`chart-blue`, `chart-green`, `chart-amber`, `chart-red`, `chart-gray`). The shadcn aliases are `muted-foreground`, `secondary`, `secondary-foreground`, `accent` and `accent-foreground`; all of the above are in the `:root` block of `frontend/src/index.css` and registered in `@theme inline`. (spec: DESIGN.md, section "Colours: tokens, not palette classes")
27. The colour guard is a unit test that reads every `.ts`, `.tsx` and `.css` file under `src/` except `*.test.ts(x)` files and everything under `src/test/`. In a `.ts`/`.tsx` line it fails on: a Tailwind palette class (including the `text-shadow`, `drop-shadow`, `inset-shadow` and `inset-ring` families), an arbitrary colour value (`bg-[#fff]`, `bg-[var(--x)]`, `bg-(--x)`), a colour inside a longer arbitrary value, an arbitrary property with a colour, a hex literal in a string (a whole string of 3 to 8 hex digits, or six or eight digits anywhere in a string), a colour function in a string, a named colour in a style or SVG attribute, and a canvas `fillStyle`/`strokeStyle`/`shadowColor` assigned from a literal. In a stylesheet it fails on a palette utility, a raw palette variable or a literal colour in a declaration outside the `:root`, `.dark` and `@theme inline` blocks; a line holding `.hljs-` is not checked. It also fails on a class string putting `text-fg-faint`, `text-danger-fg` or `text-success-fg` on `bg-muted`/`bg-muted-strong`, or `text-fg-faint` on `bg-selected`/`bg-selected-strong`. A `.ts`/`.tsx` line is exempt with `theme-ok:` and a reason of at least 10 characters, and a block with `theme-ok-begin:` ... `theme-ok-end`; a stylesheet has no exemption. A second test caps the number of lines holding `theme-ok:` or `theme-ok-begin:` at 8 (`MAX_THEME_OK`); there are 8 at this commit (`exportImage.ts` twice, `MFAEnrollForm.tsx`, `exportElement.ts`, `lib/theme.ts`, `IconSection.tsx`, `EmailTemplatesTab.tsx` for the block, `StatusesPage.tsx`), so the cap is reached. (src: frontend/src/test/theme-colours.test.ts#MAX_THEME_OK) (test: frontend/src/test/theme-colours.test.ts#"finds no palette class, arbitrary colour or colour literal") (test: frontend/src/test/theme-colours.test.ts#"honours theme-ok: with a reason of at least 10 characters, and only then") (test: frontend/src/test/theme-colours.test.ts#"skips the token blocks and nothing else") (spec: DESIGN.md, section "Colours: tokens, not palette classes")
28. A contrast test reads the `:root` and `.dark` blocks of `index.css` and Tailwind's own palette (`node_modules/tailwindcss/theme.css`), resolves `var()` and `color-mix()` in OKLab as a browser does, and checks, in both themes, at least 4.5:1 for every text-on-surface pair in its `PAIRS` list (among them the text tokens on `canvas`, `card`, `subtle` and `muted`; the base text tokens on `popover` and `background`; each foreground on its solid fill; each family's `-fg-strong` on its `-soft` tint and on `card`; `fg` and `fg-soft` on `highlight`) and 3:1 for the focus `ring` and the five chart colours against `card` and `canvas`. In light it skips the four pairs in `NOT_IN_LIGHT` (`fg-faint` on `muted`, `danger-fg` on `muted`, `success-fg` on `muted`, `fg-faint` on `selected`: the combinations the guard in rule 27 forbids). Status dots are not among its pairs. It also colours every `.hljs-*` class of `markdown.css` against the code box (the `muted` surface) in both themes at 4.5:1, and checks that the dark highlighting set covers every class the light set colours. (src: frontend/src/test/theme-contrast.test.ts#NOT_IN_LIGHT) (src: frontend/src/test/theme-contrast.test.ts#PAIRS) (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined") (test: frontend/src/test/theme-contrast.test.ts#"has a dark set for every class the light set colours") (test: frontend/src/test/theme-contrast.test.ts#"finds the rules it is meant to check") (spec: DESIGN.md, section "Colours: tokens, not palette classes")
29. A status colour an administrator chose is drawn as chosen in light. In dark, when it is under 4.5:1 against `#101828` (`THEME_COLOR.dark`), its text and border colour is mixed toward white in OKLab in steps of 10%, at most 10 steps, until it reaches 4.5:1 (the tenth step is returned whatever its ratio); the dot keeps the chosen colour. A value that is not 3- or 6-digit hex, an empty value and `null` are returned unchanged. The ticket list and the ticket detail page call it. (src: frontend/src/lib/statusColor.ts#readableStatusColor) (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage) (test: frontend/src/lib/statusColor.test.ts#"makes a dark navy readable on the dark card") (test: frontend/src/lib/statusColor.test.ts#"returns the administrator-chosen colour unchanged in light") (test: frontend/src/lib/statusColor.test.ts#"returns anything that is not a hex colour as it is") (spec: DESIGN.md, section "Colours: tokens, not palette classes")

### Charts, exports, Markdown, screenshots

30. Chart marks are drawn in `currentColor` from the tone classes `text-chart-blue`, `text-chart-green`, `text-chart-amber`, `text-chart-red` and `text-chart-gray` (`TONE_CLASS`), which resolve to the 600 shades in light (gray 500) and the 400 shades in dark (`--chart-*` in `index.css`). (src: frontend/src/components/charts/tones.ts#TONE_CLASS) (spec: DESIGN.md, section "Charts and exports")
31. The PNG export reads the page inside `withLightTheme`: `readLight` sets `data-theme-switching` (transitions off), `withLightTheme` removes `dark` from `<html>`, the layout and the colours are read synchronously, and the class is put back in the same task (also when the read throws), so the image is always light; `paintPng` then runs on the values already read. The fallback background, when no ancestor has a colour, is `#ffffff`. (src: frontend/src/lib/theme.ts#withLightTheme) (src: frontend/src/components/reports/exportElement.ts#backgroundOf) (src: frontend/src/components/reports/exportElement.ts#exportElement) (test: frontend/src/lib/theme.test.ts#"runs with the dark class off and puts it back") (test: frontend/src/lib/theme.test.ts#"puts it back when the function throws") (test: frontend/src/components/reports/exportElement.test.ts#"reads the page without the dark class and puts it back") (test: frontend/src/components/reports/exportElement.test.ts#"switches transitions off while it reads, and back on after") (spec: DESIGN.md, section "Charts and exports")
32. The editor surface (`.md-editor`) reads token variables (`var(--border-strong)`, `var(--link)`, `var(--muted)`) in `markdown.css`, and the rendered text (`[data-md-body]`, in `TicketText.tsx`) uses token utilities under the guard of rule 27. highlight.js keeps its light colours (literal hex values, which the guard allows on `.hljs-` lines) and has a second set under `.dark [data-md-body]`, both in `frontend/src/styles/markdown.css`, which `index.css` imports. (test: frontend/src/test/theme-contrast.test.ts#"has a dark set for every class the light set colours") (spec: DESIGN.md, section "Editor and rendered Markdown")
33. The website screenshot script stays light: `newContext` in `frontend/scripts/screenshots/capture.mjs` makes the browser context of each shot with `colorScheme: 'light'`, `pinLight` stores `ghd.theme = light` before each page loads, and `assertLight` refuses a shot when `<html>` has `dark` (both in `frontend/scripts/screenshots/lightPin.mjs`). (test: frontend/src/test/screenshot-light-pin.test.ts#"refuses a dark page, naming the shot") (test: frontend/src/test/screenshot-light-pin.test.ts#"stores ghd.theme=light before each page load") (test: frontend/src/test/screenshot-light-pin.test.ts#"is wired into capture.mjs: a light colour scheme, the pin, and the check before each shot") (spec: DESIGN.md, section "Website screenshots")
34. Emails, CSV exports, attachments and the API are not themed, and there is no instance default, no administrator override, no high-contrast theme and no theme for the API docs page. (spec: DESIGN.md, section "Not in scope") (spec: DESIGN.md, section "Charts and exports")

## Edge cases

1. `{"theme":"Dark"}`, `{"theme":" dark"}`, `{"theme":"auto"}`, `{"theme":""}`, `{}`, `{"theme":null}`, `{"theme":1}`: `400 invalid_theme`, nothing changed. (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRefusesWhatIsNotATheme)
2. `{"theme":"dark","role":"admin"}`: `400 unknown_field`; the theme is not changed either. (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRefusesABodyItDoesNotRead)
3. An empty body: `400 bad_request` "a JSON body is required"; this route does not call `decodeOptionalJSON`, the reader of the handful of routes that read an empty body as `{}` (the list is in [[api-conventions#Request bodies]], rule 5). (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRefusesABodyItDoesNotRead) (src: backend/internal/server/respond.go#decodeOptionalJSON) (spec: DESIGN.md, section "One request policy")
4. `SetTheme` on a soft-deleted account or an unknown id: `ErrNotFound`, not success. (test: backend/internal/database/userstore/theme_test.go#TestTheme_SetOnAMissingAccountIsNotFound)
5. An administrator saves a user page with a stale copy of the user: the person's theme is unchanged. (test: backend/internal/database/userstore/theme_test.go#TestTheme_AWholeRowUpdateLeavesItAlone)
6. `ghd.theme` holds `Dark`, `auto`, `system`, the empty string or the text `null`: read as nothing stored, so `device`. (test: frontend/src/lib/theme.test.ts#"accepts exactly the three values") (test: frontend/src/store/theme.test.tsx#"is device when the stored value is not one of the three")
7. A browser that refuses storage: the login page follows the device, and a choice still applies to the open page. (test: frontend/e2e/theme.spec.ts#"storage that refuses is tolerated: the page follows the device and a choice still applies") (test: frontend/src/store/theme.test.tsx#"still applies when storage refuses the write")
8. A browser with no `matchMedia` and nothing stored: light; a stored `dark` is still dark. (test: frontend/src/lib/theme-init.test.ts#"is light when the browser has no matchMedia and nothing is stored") (test: frontend/src/lib/theme-init.test.ts#"still honours a stored dark with no matchMedia")
9. Two saves in flight whose answers arrive out of order: the auth store keeps the newest saved theme. (test: frontend/src/store/theme.test.tsx#"leaves the auth store with the newest saved theme when the answers arrive out of order")
10. A save answer arriving after sign-out: the signed-out state is kept; the user is not put back. (test: frontend/src/store/theme.test.tsx#"does not put a signed-out user back when an answer arrives after sign-out")
11. Signing in on a browser whose `ghd.theme` differs from the account: the account wins, once, at sign-in. (test: frontend/e2e/theme.spec.ts#"signing in: the account's value wins over what this browser had")
12. Two tabs open: a change in one is followed in the other without a reload. (test: frontend/e2e/theme.spec.ts#"another tab follows a change without reloading")
13. A stored dark, or `device` on a dark system: `<html>` is dark by `DOMContentLoaded`, and `/theme-init.js` is requested before the bundle. `frontend/index.html` loads the file as a classic, render-blocking script in `<head>`, after the two metas and before the module script. Two Playwright cases pin the timing; their titles are generated from a list (`${name}: <html> is dark by DOMContentLoaded, before the application runs` in `frontend/e2e/theme.spec.ts`), so a `test:` citation cannot name them, and [[theme-and-no-flash]] covers the mechanism. The same rule on the file's own inputs is pinned by the unit tests below. (test: frontend/src/lib/theme-init.test.ts#"still honours a stored dark with no matchMedia") (test: frontend/e2e/theme.spec.ts#"the metas follow the theme") (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit) (spec: DESIGN.md, section "No flash of the wrong theme")

## Flows

```mermaid
stateDiagram-v2
    [*] --> Stored: page loads, ghd.theme is light, dark or device
    [*] --> Device: page loads, nothing valid stored
    Stored --> Account: account known (sign-in or /me), no save in flight
    Device --> Account: account known (sign-in or /me), no save in flight
    Account --> Saving: person picks, signed in (apply, store, PATCH)
    Stored --> Stored: person picks, signed out (apply, store, no request)
    Device --> Stored: person picks, signed out (apply, store, no request)
    Saving --> Account: 200, newest save confirmed
    Saving --> Account: failure, last confirmed value restored, error 5 s
    Account --> Account: storage event from another tab
    Account --> Stored: sign-out (nothing changes on screen)
```

Caption: where the page's preference comes from, drawn from the theme store and its controller;
`device` in any state then resolves through the media query.
(src: frontend/src/store/theme.ts#useThemeStore)
(src: frontend/src/components/theme/ThemeController.tsx#ThemeController)

```mermaid
sequenceDiagram
    participant U as Person
    participant S as ThemeSwitch
    participant T as theme store
    participant A as API PATCH /me/appearance
    participant Q as auth store
    U->>S: picks Dark
    S->>T: setPreference(dark)
    T->>T: applyTheme, writeStored(dark)
    T->>A: theme dark (session, MFA passed)
    A-->>T: 200 /me view
    T->>Q: setUser(saved) if newest and same user
    Q-->>T: subscription: adoptServer called, a save is still pending, ignored
    T-->>S: saveCount + 1, "Saved." for 3 s
```

Caption: a signed-in choice in the code's order; the page changes before the request answers.
(src: frontend/src/store/theme.ts#useThemeStore)
(src: backend/internal/server/handler_me.go#Server.handleUpdateAppearance)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| PATCH | `/api/v1/me/appearance` | `updateAppearance` | `AccountAppearance`: Requester, CC, Staff, Admin `SessionOnly`; Anonymous and Guest `Refused` |
| GET | `/api/v1/me` | `getMe` (see [[users-and-user-management]]) | carries `theme`, also to a restricted session (the route is on the cleanup allow-list) and to an API key, which is answered with its owner's account; an OAuth client is answered `machine`, `role` and `scopes` only (src: backend/internal/server/handler_me.go#Server.handleGetMe) |
| POST | `/api/v1/admin/users` | `createUser` | the answer is the created user object and carries `theme`, always `device` (rule 7); who may call: see [[capability-table]] |
| GET | `/api/v1/admin/groups/{id}/members` | `listGroupMembers` | the answer carries each member's `theme` (rule 7); who may call: see [[capability-table]] and [[groups-and-scope]] |

The cells come from the capability table row `AccountAppearance`
(src: backend/internal/domain/capability/table.go#table); see [[capability-table]].

### MCP tools

Not applicable: a machine credential has no screen, and the row names no tool.

### UI

- `frontend/src/components/theme/ThemeSwitch.tsx`, `RootShell.tsx` (root route component: the
  page plus the corner switch on public paths), `ThemeController.tsx` (mounted once in
  `frontend/src/App.tsx`, beside the router).
- `frontend/src/components/Layout.tsx`: the icon switch in the sidebar footer row with Sign out.
- `frontend/src/components/AppearanceSection.tsx`, the first section of
  `frontend/src/pages/AccountPage.tsx` (after the notice that asks for a backup factor, when it shows).
- `frontend/src/store/theme.ts` (the store), `frontend/src/lib/theme.ts` (pure rules),
  `frontend/public/theme-init.js` (before first paint), `frontend/src/index.css` and
  `frontend/src/styles/markdown.css` (tokens).

See [[ui-components]], [[state-stores]], [[fe-lib]], [[fe-store]], [[accessibility]].

## Configuration

Not applicable: there is no settings key and no environment variable. The choice is a column of
the person's own row; DESIGN records that dark mode is not a setting.

## Events and audit

No event is raised and no audit entry is written (rule 5).

## Security notes

- **Privacy.** The person reads their own theme on `GET /me`, in the sign-in and sign-up answers
  and in the answer to their own change. The administrator's user list, detail and `PATCH` answer
  (and so a `users:read` key's reads of them) leave it out. Two administrator answers return the
  user object and so carry it: the created account (always `device`) and the member list of a
  group, which carries every member's current choice (rule 7). The theme is a display preference
  with three possible values; nothing else about the account is added by it.
- **No machine writes.** A key or OAuth client cannot change it (rule 4), and no administrator
  route writes it (rule 8).
- **The CSP stays `script-src 'self'`.** The pre-paint script is a same-origin file, not inline
  code, so the policy needs neither `'unsafe-inline'` nor a hash; see [[theme-and-no-flash]] and
  [[headers-and-csp]].
- **Shared computers.** `ghd.theme` survives sign-out, so the next person at the login page sees
  the last person's choice; it reveals nothing else about the account
  (spec: DESIGN.md, section "Which theme a page uses (precedence)").

## Tests that pin it

- `backend/internal/server/handler_me_appearance_test.go`: the route's refusals, roles, MFA, machine credentials, no audit, the sign-in answer, the admin edit.
- `backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserView_HasNoTheme` and `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_AdminUserSummaryHasNoTheme`: no theme in the admin list, detail and `PATCH` answer, nor in the OpenAPI summary schema. No test pins that the group member list carries it.
- `backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals`: the strict reader this route uses.
- `backend/internal/domain/user/theme_test.go#TestTheme_Valid`, `#TestService_SetTheme`, `#TestUserService_Create_StartsOnDevice`.
- `backend/internal/database/userstore/theme_test.go` (`TestTheme_DefaultsToDevice`, `TestTheme_SetWritesOnlyTheTheme`, `TestTheme_DatabaseRefusesAnUnknownValue`, `TestTheme_SetOnAMissingAccountIsNotFound`, `TestTheme_AWholeRowUpdateLeavesItAlone`) and `backend/internal/database/migration_000071_user_theme_test.go#TestMigrationTheme_UserTheme` (database tests; they run when `TEST_DATABASE_URL` is set).
- `backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit`: `/theme-init.js` is served as JavaScript under the same policy as the rest.
- `frontend/src/store/theme.test.tsx`: every precedence rule and the save races.
- `frontend/src/lib/theme.test.ts` and `frontend/src/lib/theme-init.test.ts`: the pure rules and that the script agrees with them.
- `frontend/src/components/theme/ThemeSwitch.test.tsx`, `RootShell.test.tsx`: the switch and where it appears.
- `frontend/src/test/theme-colours.test.ts` (guard), `frontend/src/test/theme-contrast.test.ts` (contrast), `frontend/src/lib/statusColor.test.ts`, `frontend/src/test/screenshot-light-pin.test.ts`.
- `frontend/e2e/theme.spec.ts`, `frontend/e2e/theme-pages.spec.ts`, `frontend/e2e/axe-theme.spec.ts`: in a browser, for example (test: frontend/e2e/theme.spec.ts#"choosing Dark applies at once, is saved to the account, and survives a reload").

## Rebuild checklist

- [x] C1 `users.theme` listed and linked.
- [x] C2 the route listed with operationId and capability cell.
- [x] C3 MCP twins: none; stated.
- [x] C4 no settings key or environment variable; stated.
- [x] C5 rules and edge cases numbered and cited.
- [x] C6 no events and no audit; stated.
- [x] C7 components named by path.
- [x] C8 pinning tests named.
- [x] C9 related ADRs, and notes on the other doors the route shares: [[request-policy]], [[api-conventions]], [[copy-recipients]] (the CC cell). Related ADRs: [[adr-0015-capability-table]] (the `AccountAppearance` row), [[adr-0018-one-request-policy]] (the strict body), [[adr-0028-no-breaking-changes]] (existing accounts read `device`, which is how 1.2 looked).
- [x] C10 open questions flagged.
- [x] C11 facts stated here.
- [x] Feature-specific: precedence table (below). Produce the column and route so that `handler_me_appearance_test.go` passes; produce `lib/theme.ts`, `store/theme.ts`, `ThemeController` and `theme-init.js` so that `store/theme.test.tsx` and `theme-init.test.ts` pass; produce the tokens so that the guard and contrast tests pass.

Precedence, as the code applies it:

| Situation | Theme used | Writes `ghd.theme` | Sends a request |
|---|---|---|---|
| Page load, not signed in or account not yet read | `ghd.theme` if valid, else `device` | no | no |
| Account read (sign-in answer, `/me`, saved switch) | the account's `theme` | yes | no |
| Account read while a save is in flight | unchanged | no | no |
| Pick while signed out | the pick | yes | no |
| Pick while signed in | the pick | yes | `PATCH /me/appearance` |
| That save fails, pick still current | last confirmed account value | yes | no |
| `storage` event, valid value | the new value | no when signed out; when signed in, the same value is written back through the account copy | no |
| Sign-out | unchanged | no | no |

## Open questions

The colour guard does not match a hex colour that is followed by `_` inside a Tailwind arbitrary value, because `\b` after the hex digits does not match before an underscore. `frontend/src/pages/admin/settings/sections/IconSection.tsx` has `bg-[conic-gradient(#e5e7eb_25%,#ffffff_0_50%,#e5e7eb_0_75%,#ffffff_0)]` with no `theme-ok:` comment, and the guard's own regular expressions, run over that line with a script, match none of the rules. The checkerboard is meant to stay light. Open for the owner: whether the guard should catch this form. No decision is recorded.

> [!question] DESIGN.md "The switch" says: "**Pre-sign-in pages.** The same icon switch in the top right corner of every page that has no sidebar: login, setup, sign-up, email verification, forgot password, reset password, and the guest submit, track and ticket pages." The comment above `PUBLIC_PATHS` in `frontend/src/lib/publicPaths.ts` says: "The pages that have no sidebar, so no footer to hold the appearance switch (#709): sign-in, setup, sign-up, email verification, the password reset pair the guest submit, track and ticket pages, the consent page an app sends a person to (/connect: it decides for itself whether it needs a session), and the cleanup screen a restricted session is kept on (S1). The root route puts the switch in the corner of exactly these (components/theme/RootShell.tsx). `/g` is the guest ticket view; its address also continues past `/g/`." The code draws the corner switch on eleven path entries, which include `/connect` and `/mfa-cleanup`.

> [!question] DESIGN.md "Which theme a page uses (precedence)" says: "**Choosing while signed in** (sidebar or Your account) applies at once, writes `ghd.theme`, and sends `PATCH /me/appearance`. If the request fails, the previous value is put back (on screen and in `ghd.theme`) and the switch says "Couldn't save your appearance. Try again." in a polite live region." The comment in the failure branch of `setPreference` in `frontend/src/store/theme.ts` says: "Put back what the server last confirmed (never a value that was only clicked, as `prev` may be), unless a newer choice has been made since: that one has its own save and says what the person wants." The code puts back the last value the server confirmed (rule 15), which differs from the value before the click when several saves overlap.

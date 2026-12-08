---
title: Appearance and dark mode
type: chapter
area: features
owner_area: frontend
status: draft
verified_at: f214aec8e7221b64a4d263775b059bbeebf9ad4b
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/user.go
  - backend/internal/domain/user/service.go
  - backend/internal/server/handler_me.go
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
every colour is a semantic token whose value changes with a `dark` class on `<html>`.

**Spec:** `DESIGN.md`, section "Appearance (dark mode) (#709, 1.3.0)" and its subsections "The
choice and where it is stored", "Which theme a page uses (precedence)", "The switch", "Colours:
tokens, not palette classes", "Charts and exports", "Editor and rendered Markdown", "Website
screenshots" and "Not in scope". This note maps the spec to the code and states what a rebuilder
needs. DESIGN.md wins on conflict.

## Scope

In: the `users.theme` column and its route; the precedence rules in the browser; the switch in
its three places; the token system and the colour guard; status colours in dark; charts, PNG
export, Markdown and website screenshots as the theme touches them.

Out: how `theme-init.js` sets the theme before first paint and why it is a file
([[theme-and-no-flash]]); the Markdown pipeline beyond its colours ([[markdown-pipeline]]); the
UI primitives ([[ui-components]]); the KPI export itself ([[kpi-reports]]); the account page as a
whole ([[users-and-user-management]]). Branding is unchanged by the theme
([[branding-and-site-icon]]).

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
down step drops the column (src: backend/internal/database/migrations/000071_user_theme.down.sql:3).
Service accounts have the column and never use it.

The browser stores one more value, `ghd.theme`, outside the server.

## Rules

### The account's choice (server)

1. A theme is valid only if it is exactly `light`, `dark` or `device` (case-sensitive, no trimming). The service refuses anything else with `ErrInvalidTheme` before the store is asked, and the database CHECK refuses it again. (src: backend/internal/domain/user/user.go#Theme.Valid) (src: backend/internal/domain/user/service.go#Service.SetTheme) (test: backend/internal/domain/user/theme_test.go#TestService_SetTheme) (test: backend/internal/database/userstore/theme_test.go#TestTheme_DatabaseRefusesAnUnknownValue) (spec: DESIGN.md, section "The choice and where it is stored")
2. `PATCH /api/v1/me/appearance` reads its body through the strict JSON reader: no body, white space, malformed JSON, a non-object or bytes after the object are `400 bad_request`; any key but `theme` is `400 unknown_field`. Then a `theme` that is missing, null, not a string, or not one of the three values is `400 invalid_theme` "theme must be light, dark or device". (src: backend/internal/server/handler_me.go#Server.handleUpdateAppearance) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRefusesABodyItDoesNotRead) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRefusesWhatIsNotATheme)
3. A valid theme is written with `SetUserTheme`, which updates `theme` only, leaves `updated_at` alone and skips deleted accounts; no row updated is `ErrNotFound`. The answer is `200` with the caller's `/me` view read after the write. (src: backend/queries/users.sql:252) (src: backend/internal/database/userstore/userstore.go#Store.SetTheme) (test: backend/internal/database/userstore/theme_test.go#TestTheme_SetWritesOnlyTheTheme) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceIsSavedForEveryRole)
4. Every role may change its own theme: administrators, staff and requesters. The route sits in the `/me` router behind `RequireRole(admin, staff, user)`, `DenyMachineCredentials` and `RequireMFA`, so an API key or OAuth client is `403`, an unauthenticated caller `401`, and a session that has not passed its second factor `403`. A restricted session (`auth.Restricted`: the session passed its second step, the account holds a factor, the session is not an SSO sign-in, and it has not proved, in this session, a factor the account holds now; see [[mfa-totp]]) is refused earlier, `403 mfa_cleanup_required`, by the root cleanup gate, because the route is not on its allow-list. (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceIsNotForMachineCredentials) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRequiresMFA) (spec: DESIGN.md, section "The choice and where it is stored")
5. A theme change writes no audit entry. (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceLeavesUpdatedAtAndWritesNoAudit) (spec: DESIGN.md, section "The choice and where it is stored")
6. `theme` is a field of the user object (`json:"theme"`), so it is in `GET /api/v1/me`, the `PATCH /me/appearance` answer and the user in a sign-in answer. A new account is answered as `device` before any read, as is the first administrator from setup. (src: backend/internal/domain/user/user.go#User.Theme) (src: backend/internal/domain/user/service.go#Service.Create) (test: backend/internal/server/handler_me_appearance_test.go#TestLogin_AnswerCarriesTheTheme) (test: backend/internal/domain/user/theme_test.go#TestUserService_Create_StartsOnDevice) (test: backend/internal/server/handler_me_appearance_test.go#TestMe_ReportsDeviceForANewAccount)
7. The administrator's user responses (list, detail, the `PATCH` answer) carry no `theme`: they are built from `adminUserSummary`, which has no such field. (src: backend/internal/server/handler_admin_users.go#adminUserSummary) (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserView_HasNoTheme) (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")

> [!question] DESIGN.md "The choice and where it is stored" says `theme` is "in the administrator's user views (read-only there)". The code leaves it out, and DESIGN's own section "A credential's life follows its owner's (C-03, F5)" (CREDENTIALS B-01) says the admin responses leave it out. `docs/upgrade-notes-1.3.0.md` says both (the "Dark Mode (#709)" bullet lists "the admin user views"; the "What keys and clients can no longer do" list says they no longer return it). The code follows B-01.

8. An administrator cannot set or overwrite someone's theme: `PATCH /admin/users/{id}` with a `theme` key is `400 unknown_field` and changes nothing, and the whole-row `UpdateUser` statement does not name the column. (src: backend/queries/users.sql:58) (test: backend/internal/server/handler_me_appearance_test.go#TestAdminUpdateUser_DoesNotTouchTheTheme) (test: backend/internal/database/userstore/theme_test.go#TestTheme_AWholeRowUpdateLeavesItAlone)

> [!question] DESIGN.md "The choice and where it is stored" says `PATCH /admin/users/{id}` "does not read the field", which reads as "ignores it". The code refuses it with `400 unknown_field`, as DESIGN's "One request policy" section requires. Both say the column is never written by an administrator.

### Which theme a page uses (browser)

9. `ghd.theme` is read through a wrapper: storage that throws, a missing storage, or a value other than the three reads as "nothing stored". A write that throws is ignored. (src: frontend/src/lib/theme.ts#readStored) (src: frontend/src/lib/theme.ts#writeStored) (test: frontend/src/store/theme.test.tsx#"is device when storage refuses") (spec: DESIGN.md, section "Which theme a page uses (precedence)")
10. Before the account is known, the page uses `ghd.theme` if it holds one of the three values, else `device`. (src: frontend/src/lib/theme.ts#initialPreference) (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"is device when nothing is stored")
11. When the account is known (on mount if the auth store already holds a user, and whenever the user's id or theme changes in the auth store: sign-in, SSO return, `/me`, a saved switch), the account's `theme` replaces the page's preference and is written to `ghd.theme`. A user object without `theme` (an older server) changes nothing. An update of the same user with the same theme does not re-apply it. (src: frontend/src/components/theme/ThemeController.tsx#ThemeController) (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"the account's value replaces what this browser had, and is stored") (test: frontend/src/store/theme.test.tsx#"does not re-apply the account value when only another field changed")
12. While a save is in flight, an account value arriving from elsewhere is ignored, so a stale `/me` answer cannot undo the new choice. `saving` stays true while any save is in flight, so two overlapping saves keep the guard up until the second answers. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"does not let an older /me answer overwrite a choice that is still being saved") (spec: DESIGN.md, section "Which theme a page uses (precedence)")
13. Signing out changes neither the preference nor `ghd.theme`, so the login page keeps the session's look. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"keeps the preference and the stored value") (test: frontend/e2e/theme.spec.ts#"signing out keeps the choice, so the login page looks the way the session did")
14. A choice made with no signed-in user applies at once, writes `ghd.theme` and sends nothing. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"applies and remembers the choice, and sends nothing")
15. A choice made while signed in applies at once, writes `ghd.theme`, and sends `PATCH /me/appearance`. On success the answer replaces the auth store's user, unless a newer save has already been confirmed or the user has changed (signed out). On failure, if the failed choice is still the current one, the page goes back to the account's last confirmed theme (the auth store's `user.theme`, else the value before the click), writes it to `ghd.theme`, and shows "Couldn't save your appearance. Try again." for 5 seconds; a failure of a choice that a newer one has replaced changes nothing. A failed save is not sent again; nothing retries it, and the person's next choice is the only new request. (src: frontend/src/store/theme.ts#useThemeStore) (src: frontend/src/store/theme.ts#SAVE_ERROR) (test: frontend/src/store/theme.test.tsx#"puts back the last value the server confirmed, not the value before the failed click") (test: frontend/src/store/theme.test.tsx#"keeps the newer choice when an older save fails after it") (test: frontend/src/store/theme.test.tsx#"forgets the error by itself after five seconds")
16. A `storage` event for `ghd.theme` with one of the three values (from another tab) is adopted without a request and without writing storage; it also updates this tab's copy of the user, so a later unrelated user update does not undo it. Any other key, a cleared storage (key `null`) or an unknown value is ignored. (src: frontend/src/components/theme/ThemeController.tsx#ThemeController) (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"is followed without a request or a write") (test: frontend/src/store/theme.test.tsx#"does not undo a theme another tab chose")
17. While the preference is `device`, a change of the operating system's colour scheme is followed live through the media query's `change` event; `light` and `dark` ignore it. `ThemeController` also calls `setSystemDark` once on mount with the current system value, so the device choice is right before any change event. (src: frontend/src/components/theme/ThemeController.tsx#ThemeController) (test: frontend/src/store/theme.test.tsx#"follows the system live while the preference is device") (test: frontend/src/store/theme.test.tsx#"does not follow the system when the choice is light or dark")
18. Applying a resolved theme sets or removes `class="dark"` on `<html>`, sets `<meta name="color-scheme">` to `light` or `dark`, and sets the first `<meta name="theme-color">` to `#101828` in dark; in light it sets it to the last `theme-color` meta's content when there are two (the server adds the icon's background as a second one, see [[branding-and-site-icon]]) and to `#ffffff` otherwise. `public/theme-init.js` applies the same rules before the bundle loads. (src: frontend/src/lib/theme.ts#applyTheme) (src: frontend/src/lib/theme.ts#THEME_COLOR) (test: frontend/src/lib/theme.test.ts#"sets the colour-scheme and theme-color metas") (test: frontend/src/lib/theme.test.ts#"uses the same colours as public/theme-init.js")
19. A change of theme is not animated: when the class actually changes, `data-theme-switching` is set on `<html>` for one animation frame, and the stylesheet turns every transition off under it. (src: frontend/src/lib/theme.ts#applyTheme) (test: frontend/src/lib/theme.test.ts#"turns transitions off for the switch, and back on a frame later") (test: frontend/e2e/theme.spec.ts#"there is no animated switch: transitions are off for one frame") (spec: DESIGN.md, section "No flash of the wrong theme")

### The switch

20. One component, `ThemeSwitch`, in two variants. `icons`: three icon-only options (sun, moon, monitor) in the sidebar footer beside Sign out (and in the mobile drawer) and in the top right corner of every page in `PUBLIC_PATHS`. `labelled`: the words "Light", "Dark", "Match my device", in the first section of Your account, **Appearance**, with "Saved to your account, so it follows you to other devices." (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (src: frontend/src/components/theme/RootShell.tsx#RootShell) (src: frontend/src/components/AppearanceSection.tsx#AppearanceSection) (spec: DESIGN.md, section "The switch")
21. `PUBLIC_PATHS` is `/login`, `/setup`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password`, `/submit`, `/track`, `/g` (and any path under `/g/`), `/connect` and `/mfa-cleanup` (the cleanup screen a restricted session is kept on); a trailing slash is ignored. (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS) (src: frontend/src/lib/publicPaths.ts#isPublicPath) (test: frontend/src/components/theme/RootShell.test.tsx#"lists the pages that have no sidebar")
22. The switch is a native radio group: a `fieldset` with the legend "Appearance" (visually hidden), one radio per option with its words as the accessible name and as a `title` tooltip; each instance has its own group name so two on a page do not share a group. It saves on change; there is no Save button. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"do not share a radio group")
23. The labelled switch says "Saved." for 3 seconds after a save succeeds, and the error after a failure, in a polite live region. When a labelled switch is on the page the icon switches do not announce; an icon switch shows a failure as a tooltip and a danger-coloured frame. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"says the error in a polite live region when a save fails, and is quiet before that") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"leaves the announcing to the labelled switch when both are on the page")
24. An icon option is 28 × 28 px (`h-7 w-7`); on a coarse pointer it is 44 px tall and 32 px wide (`pointer-coarse:h-11 pointer-coarse:w-8`). The checked option is marked by the selected fill, the selected text colour and a ring-coloured border, not by fill alone. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"keeps its segments narrow enough on a coarse pointer for Sign out to share the row")

> [!question] DESIGN.md "The switch" says targets are "28 px (44 px on a coarse pointer)". The code makes a coarse-pointer option 44 px tall but 32 px wide, so three options and Sign out fit the sidebar row. Is 32 px wide accepted?

### Colours

25. `src/index.css` defines each token as a custom property on `:root` (light, mostly references to Tailwind palette variables) and overrides some on `.dark`; `@theme inline` registers each as a Tailwind colour (`--color-fg-muted: var(--fg-muted)`), and `@custom-variant dark (&:where(.dark, .dark *))` makes `dark:` follow the class. The `@custom-variant` line and the `@theme inline` block are in `frontend/src/index.css`. Counted with `awk` over the blocks of that file: 70 custom properties on `:root`, 51 on `.dark`, 69 `--color-*` registrations. (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined") (spec: DESIGN.md, section "Colours: tokens, not palette classes")
26. The token families are: surfaces (`canvas`, `card`, `popover`, `background`, `subtle`, `muted`, `muted-strong`, `overlay`, `code`, `highlight`, `inverse`), text (`fg`, `fg-soft`, `fg-muted`, `fg-faint`, `link`), lines (`border`, `border-strong`, `input`, `ring`), selection and primary (`selected`, `selected-fg`, `selected-strong`, `primary`, `primary-foreground`, `primary-hover`), meaning families `danger`, `warning`, `success`, `info` (solid fill and its foreground, `-fg`, `-fg-strong`, `-soft`, `-border`; `danger` and `success` also `-hover`), `attention` (`-fg`, `-soft`, `-border` only), and charts (`chart-blue`, `chart-green`, `chart-amber`, `chart-red`, `chart-gray`). shadcn aliases (`muted-foreground`, `secondary`, `accent` and their foregrounds) point at these; all are in the `:root` and `.dark` blocks of `frontend/src/index.css`. (spec: DESIGN.md, section "Colours: tokens, not palette classes")
27. The colour guard fails on: a Tailwind palette class (including `text-shadow`, `drop-shadow`, `inset-shadow`, `inset-ring`), an arbitrary colour value, a colour inside an arbitrary value, an arbitrary property with a colour, a hex literal in a string, a colour function in a string, a named colour in a style or SVG attribute, a canvas `fillStyle`/`strokeStyle`/`shadowColor` from a literal, in any `.ts`/`.tsx` under `src/` except tests; and on a palette utility, raw palette variable or literal colour in a stylesheet outside the token blocks (highlight.js rules excepted). It also fails on a class string putting `text-fg-faint`, `text-danger-fg` or `text-success-fg` on `bg-muted`/`bg-muted-strong`, or `text-fg-faint` on `bg-selected`/`bg-selected-strong`. A line is exempt with `theme-ok:` and a reason of at least 10 characters; a block with `theme-ok-begin:`/`theme-ok-end`; at most 8 such uses. (src: frontend/src/test/theme-colours.test.ts#MAX_THEME_OK) (test: frontend/src/test/theme-colours.test.ts#"finds no palette class, arbitrary colour or colour literal") (spec: DESIGN.md, section "Colours: tokens, not palette classes")
28. A contrast test reads the two token blocks and checks, in both themes, at least 4.5:1 for every text-on-surface pair it lists and 3:1 for the focus `ring` and the five chart colours against `card` and `canvas`; in light it skips the pairs listed in `NOT_IN_LIGHT` (the low-contrast tint combinations the guard forbids). Status dots are not among its pairs. It also checks that the code-highlighting dark set covers every class the light set colours. (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined") (test: frontend/src/test/theme-contrast.test.ts#"finds the rules it is meant to check")
29. A status colour an administrator chose is drawn as chosen in light. In dark, when it is under 4.5:1 against `#101828`, its text and border colour is mixed toward white in OKLab in steps of 10%, at most 10 steps, until it reaches 4.5:1; the dot keeps the chosen colour. A value that is not 3- or 6-digit hex is returned unchanged. (src: frontend/src/lib/statusColor.ts#readableStatusColor) (test: frontend/src/lib/statusColor.test.ts#"makes a dark navy readable on the dark card") (spec: DESIGN.md, section "Colours: tokens, not palette classes")

### Charts, exports, Markdown, screenshots

30. Chart marks use `currentColor` from the tone classes `text-chart-*`, which are the 600 shades in light (gray 500) and the 400 shades in dark. (src: frontend/src/components/charts/tones.ts#TONE_CLASS) (spec: DESIGN.md, section "Charts and exports")
31. The PNG export reads the page inside `withLightTheme`: it removes `dark` from `<html>` with transitions off, runs the read synchronously, and puts the class back in the same task, so the image is always light; the fallback background is white. (src: frontend/src/lib/theme.ts#withLightTheme) (src: frontend/src/components/reports/exportElement.ts#backgroundOf) (test: frontend/src/lib/theme.test.ts#"runs with the dark class off and puts it back") (spec: DESIGN.md, section "Charts and exports")
32. Rendered Markdown and the editor use the tokens; highlight.js keeps its light colours and has a `.dark [data-md-body]` set, in `frontend/src/styles/markdown.css`. (spec: DESIGN.md, section "Editor and rendered Markdown")
33. The website screenshot script stays light: its browser contexts use `colorScheme: 'light'`, it stores `ghd.theme = light` before each page loads, and it refuses a shot when `<html>` has `dark` (`pinLight` and `assertLight` in `frontend/scripts/screenshots/lightPin.mjs`). (test: frontend/src/test/screenshot-light-pin.test.ts#"refuses a dark page, naming the shot") (spec: DESIGN.md, section "Website screenshots")
34. Emails, CSV exports, attachments and the API are not themed, and there is no instance default, no administrator override, no high-contrast theme and no theme for the API docs page. (spec: DESIGN.md, section "Not in scope") (spec: DESIGN.md, section "Charts and exports")

## Edge cases

1. `{"theme":"Dark"}`, `{"theme":" dark"}`, `{"theme":"auto"}`, `{"theme":""}`, `{}`, `{"theme":null}`, `{"theme":1}`: `400 invalid_theme`, nothing changed. (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRefusesWhatIsNotATheme)
2. `{"theme":"dark","role":"admin"}`: `400 unknown_field`; the theme is not changed either. (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRefusesABodyItDoesNotRead)
3. An empty body: `400 bad_request` "a JSON body is required"; this route is not one of the three that read an empty body as `{}`. (test: backend/internal/server/handler_me_appearance_test.go#TestMe_AppearanceRefusesABodyItDoesNotRead) (spec: DESIGN.md, section "One request policy")
4. `SetTheme` on a soft-deleted account or an unknown id: `ErrNotFound`, not success. (test: backend/internal/database/userstore/theme_test.go#TestTheme_SetOnAMissingAccountIsNotFound)
5. An administrator saves a user page with a stale copy of the user: the person's theme is unchanged. (test: backend/internal/database/userstore/theme_test.go#TestTheme_AWholeRowUpdateLeavesItAlone)
6. `ghd.theme` holds `Dark`, `auto`, `''` or `null`: read as nothing stored, so `device`. (test: frontend/src/lib/theme.test.ts#"reads nothing when there is nothing") (test: frontend/src/store/theme.test.tsx#"is device when the stored value is not one of the three")
7. A browser that refuses storage: the login page follows the device, and a choice still applies to the open page. (test: frontend/e2e/theme.spec.ts#"storage that refuses is tolerated: the page follows the device and a choice still applies") (test: frontend/src/store/theme.test.tsx#"still applies when storage refuses the write")
8. A browser with no `matchMedia` and nothing stored: light; a stored `dark` is still dark. (test: frontend/src/lib/theme-init.test.ts#"is light when the browser has no matchMedia and nothing is stored") (test: frontend/src/lib/theme-init.test.ts#"still honours a stored dark with no matchMedia")
9. Two saves in flight whose answers arrive out of order: the auth store keeps the newest saved theme. (test: frontend/src/store/theme.test.tsx#"leaves the auth store with the newest saved theme when the answers arrive out of order")
10. A save answer arriving after sign-out: the signed-out state is kept; the user is not put back. (test: frontend/src/store/theme.test.tsx#"does not put a signed-out user back when an answer arrives after sign-out")
11. Signing in on a browser whose `ghd.theme` differs from the account: the account wins, once, at sign-in. (test: frontend/e2e/theme.spec.ts#"signing in: the account's value wins over what this browser had")
12. Two tabs open: a change in one is followed in the other without a reload. (test: frontend/e2e/theme.spec.ts#"another tab follows a change without reloading")
13. A stored dark, or `device` on a dark system: `<html>` is dark by `DOMContentLoaded`, and `/theme-init.js` is requested before the bundle. (spec: DESIGN.md, section "No flash of the wrong theme")

> [!question] Edge case 13 is pinned by a Playwright test whose title is built from a template (`${name}: <html> is dark by DOMContentLoaded, before the application runs` in `frontend/e2e/theme.spec.ts`), which a `test:` citation cannot name. It is covered in [[theme-and-no-flash]].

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
| GET | `/api/v1/me` | see [[users-and-user-management]] | carries `theme` |

The cells come from the capability table row `AccountAppearance`
(src: backend/internal/domain/capability/table.go#table); see [[capability-table]].

### MCP tools

Not applicable: a machine credential has no screen, and the row names no tool.

### UI

- `frontend/src/components/theme/ThemeSwitch.tsx`, `RootShell.tsx` (root route component: the
  page plus the corner switch on public paths), `ThemeController.tsx` (mounted once in
  `frontend/src/App.tsx`, beside the router).
- `frontend/src/components/Layout.tsx`: the icon switch in the sidebar footer row with Sign out.
- `frontend/src/components/AppearanceSection.tsx`, first section of
  `frontend/src/pages/AccountPage.tsx`.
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

- **Privacy.** The theme is visible only on the person's own `/me`; the administrator's views and
  a `users:read` key do not see it (rule 7).
- **No machine writes.** A key or OAuth client cannot change it (rule 4).
- **The CSP stays `script-src 'self'`.** The pre-paint script is a same-origin file, not inline
  code, so the policy needs neither `'unsafe-inline'` nor a hash; see [[theme-and-no-flash]] and
  [[headers-and-csp]].
- **Shared computers.** `ghd.theme` survives sign-out, so the next person at the login page sees
  the last person's choice; it reveals nothing else about the account
  (spec: DESIGN.md, section "Which theme a page uses (precedence)").

## Tests that pin it

- `backend/internal/server/handler_me_appearance_test.go`: the route's refusals, roles, MFA, machine credentials, no audit, the sign-in answer, the admin edit.
- `backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserView_HasNoTheme`: no theme in the admin views.
- `backend/internal/domain/user/theme_test.go#TestTheme_Valid`, `#TestService_SetTheme`, `#TestUserService_Create_StartsOnDevice`.
- `backend/internal/database/userstore/theme_test.go` and `backend/internal/database/migration_000071_user_theme_test.go#TestMigrationTheme_UserTheme` (database tests).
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
- [x] C9 related ADRs: [[adr-0015-capability-table]] (the `AccountAppearance` row), [[adr-0018-one-request-policy]] (the strict body), [[adr-0028-no-breaking-changes]] (existing accounts read `device`, which is how 1.2 looked).
- [x] C10 open questions flagged.
- [x] C11 facts stated here.
- [ ] Feature-specific: precedence table. Produce the column and route so that `handler_me_appearance_test.go` passes; produce `lib/theme.ts`, `store/theme.ts`, `ThemeController` and `theme-init.js` so that `store/theme.test.tsx` and `theme-init.test.ts` pass; produce the tokens so that the guard and contrast tests pass.

Precedence, as the code applies it:

| Situation | Theme used | Writes `ghd.theme` | Sends a request |
|---|---|---|---|
| Page load, not signed in or account not yet read | `ghd.theme` if valid, else `device` | no | no |
| Account read (sign-in answer, `/me`, saved switch) | the account's `theme` | yes | no |
| Account read while a save is in flight | unchanged | no | no |
| Pick while signed out | the pick | yes | no |
| Pick while signed in | the pick | yes | `PATCH /me/appearance` |
| That save fails, pick still current | last confirmed account value | yes | no |
| `storage` event, valid value | the new value | no | no |
| Sign-out | unchanged | no | no |

## Open questions

> [!question] The colour guard does not see a hex colour that is followed by `_` inside a Tailwind arbitrary value: `\b` after the hex does not match before an underscore. `frontend/src/pages/admin/settings/sections/IconSection.tsx` has `bg-[conic-gradient(#e5e7eb_25%,#ffffff_0_50%,...)]` with no `theme-ok:` comment, and the guard's own regular expressions, run over that line, match none of the four relevant rules (checked with a script). The checkerboard is meant to stay light, so the colours are not a bug; the question is whether the guard should catch this form.

> [!question] DESIGN.md lists nine pre-sign-in pages for the corner switch; `PUBLIC_PATHS` also holds `/connect`, which DESIGN's MCP connections section mentions, and `/mfa-cleanup`, the cleanup screen of S1. Should "The switch" list them?

> [!question] DESIGN.md says a failed save puts back "the previous value". The code puts back the last value the server confirmed, which differs from the value before the click when several saves overlap (rule 15). The code's rule is the stricter one; is DESIGN due a one-line edit?

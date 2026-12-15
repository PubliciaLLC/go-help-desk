---
title: Theme and no flash of the wrong theme
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - frontend/src/lib/theme.ts
  - frontend/public/theme-init.js
  - frontend/index.html
  - frontend/src/index.css
  - frontend/src/store/theme.ts
  - frontend/src/components/theme/**
  - frontend/src/components/AppearanceSection.tsx
  - frontend/src/components/reports/exportElement.ts
  - frontend/src/lib/statusColor.ts
  - frontend/src/lib/publicPaths.ts
  - frontend/src/lib/theme-init.test.ts
  - frontend/src/lib/theme.test.ts
  - frontend/src/store/theme.test.tsx
  - frontend/src/components/theme/ThemeSwitch.test.tsx
  - backend/internal/server/spa.go
design_sections:
  - Which theme a page uses (precedence)
  - No flash of the wrong theme
  - The switch
  - "Colours: tokens, not palette classes"
migrations: []
openapi_tags: []
aliases: [dark mode, appearance, theme-init]
---
# Theme and no flash of the wrong theme

Each person chooses light, dark or "match my device". The choice belongs to the account and is saved with `PATCH /me/appearance`. The browser also keeps a copy in `localStorage`, so the pages before sign-in (and the first paint of every page) use the right colours. A script in the head sets the theme before the first paint, and React then takes over. This note covers the theme's pure rules, the early script and the way the server serves it, the document changes that apply a theme, the switch component and where it appears, and the status colours that read the resolved theme. The store's save and sign-in rules are in [[state-stores]]; the server's `theme` field, its `CHECK` constraint and the colour tokens in depth are in [[appearance-dark-mode]].

**Spec:** `DESIGN.md`, section "Appearance (dark mode) (#709, 1.3.0)" and its sections "Which theme a page uses (precedence)", "No flash of the wrong theme", "The switch" and "Colours: tokens, not palette classes". The code and its tests are cited below. DESIGN.md wins on conflict.

## Scope

In: the three values, the storage key, the precedence rules as the code keeps them, the early script and its copy of the rules, the order of the page's head and how the server serves the script, the document changes (the `dark` class, the two meta tags, the transition switch-off), the light-theme read used by the image export, the token mechanism in `index.css` (counts only), the switch component and its places, and the status colours that read the resolved theme.
Out: the store's save and sign-in rules ([[state-stores]]); the colour tokens, their contrast tests and the colour guard ([[accessibility]], [[appearance-dark-mode]]); the account page's other sections ([[fe-components]]); the server's `theme` field and its `CHECK` constraint ([[appearance-dark-mode]]); the touch sizes in the sidebar beyond the switch ([[small-screens]]).

## Concepts

- **Preference**: what the person chose: `light`, `dark` or `device`. See [[glossary]].
- **Resolved theme**: what the page shows: `light` or `dark`. `device` resolves through `prefers-color-scheme`.
- **Early script**: `frontend/public/theme-init.js`, a classic script in the head, 21 lines, that runs before the module script and before the part of the head the server rewrites. It is copied into the build untouched.
- **Chrome colour**: the colour of the browser's own interface (a phone's address bar), set with the first `theme-color` meta.
- **Icon form and labelled form**: the two variants of `ThemeSwitch`.

## Data

Not applicable: the account's `theme` column is in [[appearance-dark-mode]]. The browser keeps one value (`ghd.theme`), listed in [[state-stores]]. The user object the page holds carries `theme`, typed as optional (`theme?: ThemePreference`), so a server that does not send it is tolerated. (src: frontend/src/api/types.ts#User)

## Rules

### The values, the key and the resolved theme

1. The three preference values are `light`, `dark` and `device`. Any other value is not a preference. (src: frontend/src/lib/theme.ts#isPreference) (test: frontend/src/lib/theme.test.ts#"accepts exactly the three values")
2. The browser's copy of the choice is the key `ghd.theme` in `localStorage`. A value that is not one of the three, a missing storage, and a storage that throws on read (even on reading the `localStorage` property) all read as no choice. (src: frontend/src/lib/theme.ts#readStored) (src: frontend/src/lib/theme.ts#THEME_KEY) (test: frontend/src/lib/theme.test.ts#"uses the key ghd.theme") (test: frontend/src/lib/theme.test.ts#"reads nothing when the storage refuses") (test: frontend/src/lib/theme.test.ts#"reads nothing without a storage")
3. A write that throws (quota, a blocked site, a private mode) is ignored; the choice still applies to the open page. (src: frontend/src/lib/theme.ts#writeStored) (test: frontend/src/lib/theme.test.ts#"ignores a storage that refuses") (test: frontend/src/store/theme.test.tsx#"still applies when storage refuses the write")
4. When nothing is stored, the preference is `device`. (src: frontend/src/lib/theme.ts#initialPreference) (test: frontend/src/lib/theme.test.ts#"is the stored value, else device")
5. A resolved theme is `dark` when the preference is `dark`, or when it is `device` and the browser prefers dark. Otherwise it is `light`. (src: frontend/src/lib/theme.ts#resolve) (test: frontend/src/lib/theme.test.ts#"%s with the system dark = %s is %s") (spec: DESIGN.md, section "Which theme a page uses (precedence)")
6. The browser prefers dark when `matchMedia('(prefers-color-scheme: dark)')` matches. A browser with no `matchMedia` is light. (src: frontend/src/lib/theme.ts#systemPrefersDark) (test: frontend/src/lib/theme.test.ts#"is light when the browser has no matchMedia")

### Which theme a page uses

7. The theme store starts from the stored value, else `device`, and from the browser's dark preference. The account's `theme`, once known (on mount when the auth store already holds a user, and whenever the user's id or theme changes), replaces the preference and is written to `ghd.theme`. A user with no `theme` changes nothing. Signing out changes neither the preference nor `ghd.theme`. A choice with no signed-in user applies at once, is written to `ghd.theme` and is sent nowhere. The mechanics (saves in flight, other tabs, the media query) are in [[state-stores]]. (src: frontend/src/store/theme.ts#useThemeStore) (src: frontend/src/components/theme/ThemeController.tsx#ThemeController) (test: frontend/src/store/theme.test.tsx#"the account's value replaces what this browser had, and is stored") (test: frontend/src/store/theme.test.tsx#"keeps the local value when the server does not say") (test: frontend/src/store/theme.test.tsx#"keeps the preference and the stored value") (test: frontend/src/store/theme.test.tsx#"applies and remembers the choice, and sends nothing") (test: frontend/e2e/theme.spec.ts#"signing in: the account's value wins over what this browser had")
8. When a save fails and the failed choice is still the current one, the page goes back to the account's last confirmed theme (`user.theme`, else the value before the click), in the page and in `ghd.theme`, and the store's error is `Couldn't save your appearance. Try again.` (`SAVE_ERROR`). The error clears by itself after 5000 ms (`ERROR_FOR_MS`) unless a newer error has replaced it. (src: frontend/src/store/theme.ts#SAVE_ERROR) (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"puts the previous value back, on screen and in storage, and says so when the save fails") (test: frontend/src/store/theme.test.tsx#"puts back the last value the server confirmed, not the value before the failed click") (test: frontend/src/store/theme.test.tsx#"forgets the error by itself after five seconds")
9. `ThemeController` is mounted once, in `App`, beside the router. On mount it records the browser's dark preference and adopts the account's theme if the auth store has a user. It then follows the auth store, the `storage` event for `ghd.theme` and the `prefers-color-scheme` media query. The root route's component is `RootShell`. (src: frontend/src/App.tsx#App) (src: frontend/src/components/theme/ThemeController.tsx#ThemeController) (src: frontend/src/router.tsx#rootRoute) (test: frontend/src/components/theme/RootShell.test.tsx#"uses the root shell")

### The document changes

10. `applyTheme` adds or removes the `dark` class on the root element, sets the `color-scheme` meta to the resolved theme (`light` or `dark`), and sets the first `theme-color` meta to the theme's chrome colour. The metas are looked up with `querySelector`, so a page without one is left alone. (src: frontend/src/lib/theme.ts#applyTheme) (test: frontend/src/lib/theme.test.ts#"puts dark on <html> and takes it off again") (test: frontend/src/lib/theme.test.ts#"sets the colour-scheme and theme-color metas")
11. When a page has two `theme-color` metas (the second is the uploaded icon's colour, added by the server), `applyTheme` keeps the last one as the light colour and drives the first: dark sets the first to `#101828`, light sets it to the last one's content. The code's comment says browsers use the first meta. (src: frontend/src/lib/theme.ts#applyTheme) (test: frontend/src/lib/theme.test.ts#"keeps the server\'s icon colour as the light colour")
12. The chrome colours are `#ffffff` for light and `#101828` for dark. The literal carries a `theme-ok:` comment for the colour guard, "browser chrome colour, must equal public/theme-init.js". (src: frontend/src/lib/theme.ts#THEME_COLOR) (test: frontend/src/lib/theme.test.ts#"uses the same colours as public/theme-init.js")
13. When the class actually changes, `applyTheme` sets `data-theme-switching` on the root element, toggles the class, reads `offsetHeight` so the style is computed with transitions off, and removes the attribute in the next animation frame: the document's `requestAnimationFrame`, or a 16 ms `setTimeout` when the window has none. A call with the theme already showing sets no attribute (the metas are still set). (src: frontend/src/lib/theme.ts#applyTheme) (test: frontend/src/lib/theme.test.ts#"turns transitions off for the switch, and back on a frame later") (test: frontend/src/lib/theme.test.ts#"is idempotent, and a second call with the same theme starts no switch") (test: frontend/e2e/theme.spec.ts#"there is no animated switch: transitions are off for one frame")
14. The stylesheet turns every transition off under the attribute: `[data-theme-switching] *`, `[data-theme-switching] *::before` and `[data-theme-switching] *::after` get `transition: none !important`. Nothing else about the theme animates, so `prefers-reduced-motion` needs no special case. (spec: DESIGN.md, section "No flash of the wrong theme")

> [!question] No test pins this.

15. `withLightTheme(fn)` runs `fn` synchronously with the `dark` class removed and puts the class back afterwards, also when `fn` throws. While it runs it sets `data-theme-switching` (so a computed style is the light value and not the start of a fade) and removes it afterwards unless it was already set. It returns what `fn` returns; a light page stays light. (src: frontend/src/lib/theme.ts#withLightTheme) (test: frontend/src/lib/theme.test.ts#"runs with the dark class off and puts it back") (test: frontend/src/lib/theme.test.ts#"puts it back when the function throws") (test: frontend/src/lib/theme.test.ts#"leaves a light page light") (test: frontend/src/lib/theme.test.ts#"turns transitions off while it runs, so a computed style is the light value and not the start of a fade, and leaves nothing behind")
16. The chart and report image export reads the layout and the colours inside `withLightTheme` (`readLight` in `exportElement.ts`), so an exported image is the same in either theme. The painting that follows is asynchronous and uses the values already read; the fallback background is `#ffffff`. (src: frontend/src/components/reports/exportElement.ts#exportElement) (src: frontend/src/components/reports/exportElement.ts#backgroundOf) (test: frontend/src/components/reports/exportElement.test.ts#"reads the page without the dark class and puts it back") (test: frontend/src/components/reports/exportElement.test.ts#"puts the dark class back when reading throws") (spec: DESIGN.md, section "Charts and exports")

### The early script and the head of the page

17. `public/theme-init.js` applies the same rules as `lib/theme.ts` before any module loads. It reads `ghd.theme` inside a `try`; any value other than `light` or `dark` (including a failed read, `device` and an unknown string) is `device`. It resolves `device` through `matchMedia` when there is one (no `matchMedia` is light, but a stored `dark` is still dark), adds the `dark` class to the root element when dark, sets the `color-scheme` meta to `dark` or `light`, and sets the first `theme-color` meta (the last one's content for light when there are two, else `#ffffff`; `#101828` for dark). It is a file, not an inline script, because the Content-Security-Policy is `script-src 'self'`. It has no imports and fewer than 30 lines. (test: frontend/src/lib/theme-init.test.ts#"needs no imports and stays small") (test: frontend/src/lib/theme-init.test.ts#"still honours a stored dark with no matchMedia") (test: frontend/src/lib/theme-init.test.ts#"dark=%s: the first meta shows %s")
18. The early script and `lib/theme.ts` are kept in step by a test that reads the script's source and runs it against a throwaway document, for each of 13 pairs of stored value and system preference: `light`, `dark`, `device` and no value, each with the system light and dark (eight pairs), a storage that throws (two, system light and dark), and three unknown stored values: `auto` and the empty string with a dark system, and `Dark` with a light one. Each pair must give the same class, `color-scheme` and colour as `lib/theme.ts`. An input outside the 13 is not compared. A reader who changes one rule changes both. (test: frontend/src/lib/theme-init.test.ts#"stored %j, system dark = %s: the same answer as lib/theme.ts")
19. `frontend/index.html` holds, in this order inside `<head>`: the charset and viewport metas, `<meta name="color-scheme" content="light dark" />`, `<meta name="theme-color" content="#ffffff" />`, `<script src="/theme-init.js"></script>` (classic, no `type="module"`, so it blocks parsing), and then the `<!-- ghd:head -->` ... `<!-- /ghd:head -->` block. The module script `/src/main.tsx` is at the end of `<body>`. The two metas ship as `light dark` and `#ffffff`, and the early script narrows them. The file's comment says the script must stay after the two metas and before the module script, and that Vite warns that it "can't be bundled without type=module" and copies it untouched from `public/`; that warning is expected. (test: frontend/e2e/theme.spec.ts#"<html> is dark by DOMContentLoaded, before the application runs") (test: frontend/e2e/theme.spec.ts#"the metas follow the theme") (spec: DESIGN.md, section "No flash of the wrong theme")
20. The server rewrites everything between the two `ghd:head` markers on each request. It writes a second `theme-color` meta (the uploaded icon's background) inside that block, and only when an icon is set. The build refuses a block that holds a script, a stylesheet or a `<meta>`, so the early script cannot be placed inside it. (src: backend/internal/server/handler_site_icon.go#shellHeadBlock) (src: backend/internal/server/spa.go#SPAHandler.serveShell) (test: backend/internal/server/spa_shell_test.go#TestShell_DefaultBlock) (test: backend/internal/server/spa_shell_test.go#TestShell_WithAnIcon) (test: frontend/src/index-html.test.ts#"holds the icon link and the title between them, and the rest of the head outside") (test: frontend/src/index-html.test.ts#"refuses %s")
20a. The script sits before the block, so on a served page it runs before that meta exists and sees one meta. In light, with an uploaded icon, the first meta therefore stays `#ffffff` until `ThemeController` mounts and `applyTheme` runs, which sets it from the last meta. In dark it is already `#101828`. (src: backend/internal/server/spa.go#SPAHandler.serveShell) (src: frontend/src/lib/theme.ts#applyTheme)

> [!question] No test pins this.

21. The server serves `/theme-init.js` as a file: `Content-Type: text/javascript; charset=utf-8`, `Cache-Control: no-cache`, and an `ETag` that is a double-quoted lowercase hex of the first 8 bytes of the SHA-256 of the file (16 hex characters), so a revalidation is a `304` and an upgraded script is a new tag. A build without the file answers `404`, never the `index.html` fallback, because the browser would run a page of HTML as a script. The answer passes through the same security headers as every page (`script-src 'self'`, `nosniff`). The dot-file and restricted-file guard answers `404` before this branch, and `/theme-init.js` is neither. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ThemeInitRevalidates) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_MissingThemeInitIsNotFound)

### The colour tokens (mechanism only)

22. `index.css` declares `@custom-variant dark (&:where(.dark, .dark *))`, so Tailwind's `dark:` variant follows the `dark` class on the root element and not the operating system's setting. Tokens are the rule; `dark:` is for the rare non-colour difference. (spec: DESIGN.md, section "Colours: tokens, not palette classes")

> [!question] No test pins this.

23. At this commit the `:root` block declares 69 colour tokens (surfaces, text, lines, selection and primary, one family each for `danger`, `warning`, `attention`, `success` and `info`, and five chart colours) and `--radius`, and sets `color-scheme: light`. The `.dark` block sets `color-scheme: dark` and overrides 51 of the 69. An `@theme inline` block registers each of the 69 as a Tailwind colour (`--color-<name>: var(--<name>)`), which is what makes `bg-card`, `text-fg-muted`, `border-border` and `ring-ring` real utilities that change with the theme. The 69, the 70 and the 51 were counted from the file by script. (test: frontend/src/test/theme-contrast.test.ts#"define the same names in both themes, or inherit them") (spec: DESIGN.md, section "Colours: tokens, not palette classes")
24. The page's `<body>` takes `background-color: var(--canvas)` and `color: var(--fg)`; every element's `border-color` is `var(--border)`. (spec: DESIGN.md, section "Colours: tokens, not palette classes") The families, the contrast pairs and the guard that keeps palette classes out of the source are in [[appearance-dark-mode]] and [[accessibility]].

### The switch

25. The switch is a native radio group in a `fieldset` with the legend "Appearance" (visually hidden). Its three options, in this order, are "Light" (sun icon), "Dark" (moon icon) and "Match my device" (monitor icon), each a `label` with the same words as its `title` tooltip, holding a visually hidden `radio` input. Each switch on a page has its own radio group name (from `useId`), because the desktop sidebar and the drawer are both in the page at a phone width. Clicking an option calls `setPreference`. Tab reaches the group once; the arrow keys move between and select the options. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"is a group named Appearance with three radios named Light, Dark and Match my device") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"has the tooltip words on each option") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"is one tab stop, and the arrow keys move and select") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"do not share a radio group") (test: frontend/e2e/theme.spec.ts#"the keyboard: the arrows select, and the focused option has a visible ring")
26. The switch has two forms. `icons` shows three icon buttons with the words in the accessible name only, inside an `inline-flex rounded-md border bg-card p-px` frame; it is used in the sidebar footer (both copies of the sidebar) and in the corner of public pages. `labelled` shows the icon and the words in bordered `px-3 py-2` boxes that wrap (`flex flex-wrap gap-2`); it is used on the account page. The focused option gets a `ring-2 ring-ring`. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (src: frontend/src/components/AppearanceSection.tsx#AppearanceSection) (src: frontend/src/components/Layout.tsx#SidebarContent) (test: frontend/src/components/Layout.theme-switch.test.tsx#"puts the switch in the same row as Sign out, after it") (test: frontend/e2e/theme-pages.spec.ts#"has its own working switch, independent of the hidden sidebar one")
27. An icon option is 28 px square (`h-7 w-7`; with the frame's 1 px padding and 1 px border the group is 32 px tall). On a coarse pointer it is 44 px tall and 32 px wide (`pointer-coarse:h-11 pointer-coarse:w-8`), so three options and the Sign out button fit the sidebar's row. In the sidebar the switch carries `-my-[2px] pointer-coarse:my-0`, so the row is no taller than the Sign out button on a fine pointer. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (src: frontend/src/components/Layout.tsx#SidebarContent) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"keeps its segments narrow enough on a coarse pointer for Sign out to share the row") (test: frontend/e2e/theme.spec.ts#"the switch costs the sidebar no height: its row is as tall as the Sign out button, and both fit the width")
28. The checked option is marked by a border and a fill, not by a fill alone: `has-[:checked]:border-ring`, `has-[:checked]:bg-selected` and `has-[:checked]:text-selected-fg`. The code's comment gives the reason: a gray on white is 1.1:1, under the 3:1 that WCAG asks of a state indicator. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"marks the checked option by more than a fill: the selected colours and a ring-coloured border")
29. The message line is one element, always rendered. Its text is the store's error, else "Saved." in the labelled form when a save has landed in the last 3 seconds (`SAVED_FOR_MS` is 3000), else empty. The error wins over "Saved.". In the labelled form the line is visible and `aria-live="polite"`: red for an error, green for "Saved.". In the icon form the line is visually hidden; it is `aria-live="polite"` only when no labelled switch is mounted (a labelled switch registers itself in the store's `labelledSwitches`), so a screen reader does not hear one sentence twice. The icon form also shows an error as a `title` tooltip on the group and a `border-danger-border` frame instead of the `border-border` one, without growing the row. "Saved." follows a successful save only, so a choice made when nobody is signed in never says it. Three tests that pin the "Saved." line (it appears after a save, it goes after three seconds, it is absent when nobody is signed in) have titles that contain quotation marks and cannot be cited by title; they are in `ThemeSwitch.test.tsx`, in the describe "the labelled switch". (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/e2e/theme.spec.ts#"Your account has the labelled choices and saves on change") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"says the error in a polite live region when a save fails, and is quiet before that") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"shows a failed save as a tooltip and a red frame, without growing the row") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"leaves the announcing to the labelled switch when both are on the page")
30. The account page's section is "Appearance": a card with the heading "Appearance", the line "Saved to your account, so it follows you to other devices." and the labelled switch. It has no Save button (the choice saves on change) and every role has it. (src: frontend/src/components/AppearanceSection.tsx#AppearanceSection) (test: frontend/src/components/AppearanceSection.test.tsx#"is there for a %s") (test: frontend/src/components/AppearanceSection.test.tsx#"has no Save button") (test: frontend/e2e/theme.spec.ts#"Your account has the labelled choices and saves on change")
30a. `AccountPage` renders the Appearance section before the email notifications section. (src: frontend/src/pages/AccountPage.tsx#AccountPage)

> [!question] No test pins this.

31. The root shell shows the icon form, in an element `absolute right-3 top-3 z-30`, on the pages in `PUBLIC_PATHS` and nowhere else. At this commit the list has eleven entries: `/login`, `/setup`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password`, `/submit`, `/track`, `/g`, `/connect` and `/mfa-cleanup` (the cleanup screen a restricted session is kept on). `isPublicPath` ignores trailing slashes, and `/g` also matches any path under `/g/`; `/gx` is not public. The pages that have a sidebar hold the switch in the sidebar footer instead. (src: frontend/src/components/theme/RootShell.tsx#RootShell) (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS) (src: frontend/src/lib/publicPaths.ts#isPublicPath) (test: frontend/src/components/theme/RootShell.test.tsx#"lists the pages that have no sidebar") (test: frontend/src/components/theme/RootShell.test.tsx#"shows the switch on %s") (test: frontend/src/components/theme/RootShell.test.tsx#"does not show it on %s") (test: frontend/src/components/theme/RootShell.test.tsx#"%s is %s")
32. The after-upgrade wizard (`/after-upgrade`) has no sidebar and is not in `PUBLIC_PATHS`, so no switch is on that page. The theme still applies there. (src: frontend/src/router.tsx#afterUpgradeRoute) (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS) (test: frontend/src/components/theme/RootShell.test.tsx#"lists the pages that have no sidebar") The test asserts the exact list of the eleven paths in `PUBLIC_PATHS`, and `/after-upgrade` is not among them. No test pins that the wizard has no sidebar, that no switch shows there, or that the theme still applies.

> [!question] No test pins this.

### Status colours

33. An administrator chooses a colour for each ticket status. In the light theme it is drawn as chosen. In the dark theme, `readableStatusColor` returns a colour that reaches 4.5:1 (`AA`) against `#101828` (`THEME_COLOR.dark`, standing in for the dark card): the colour itself when it already does, else the colour mixed toward white in OKLab (Bjorn Ottosson's matrices) in steps of 10% (`STEP`), up to 10 steps (`MAX_STEPS`), stopping at the first step that reaches 4.5:1. Only a 3-digit or 6-digit hex colour is changed; an empty value, `undefined`, a name such as `red` or `var(--x)` is returned as it was. A lightened result is lowercase 6-digit hex; a colour that already reaches 4.5:1 is returned as it was written. (src: frontend/src/lib/statusColor.ts#readableStatusColor) (src: frontend/src/lib/statusColor.ts#contrastRatio) (src: frontend/src/store/theme.ts#useResolvedTheme) (test: frontend/src/lib/statusColor.test.ts#"returns the administrator-chosen colour unchanged in light") (test: frontend/src/lib/statusColor.test.ts#"makes a dark navy readable on the dark card") (test: frontend/src/lib/statusColor.test.ts#"leaves a colour that is already readable alone in dark") (test: frontend/src/lib/statusColor.test.ts#"expands three-digit hex") (test: frontend/src/lib/statusColor.test.ts#"returns anything that is not a hex colour as it is")
34. The tenth step is a full mix to white, which the loop returns without testing the ratio. No test pins that last step or the order of the steps. (src: frontend/src/lib/statusColor.ts#readableStatusColor)

> [!question] No test pins this.

35. The text and border of the status chip use the readable colour in the ticket list (the chip in the table and in the cards) and in the ticket detail header; the "from" and "to" status names in the ticket history take the readable colour as their text colour only. The status dots and the dashboard card's left border keep the chosen colour, because they are not text. The browser check sets a navy status, expects `rgb(30, 58, 138)` in light, a lightened chip colour in dark with at least 4.5:1 against `rgb(16, 24, 40)`, and a dot that keeps `rgb(30, 58, 138)` and has a box shadow. (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage) (src: frontend/src/pages/DashboardPage.tsx#DashboardPage) (test: frontend/e2e/theme-pages.spec.ts#"is shown as chosen in light") (test: frontend/e2e/theme-pages.spec.ts#"is lightened in dark until it reads on the card, and its dot keeps the colour inside a ring")

## Edge cases

1. The operating system switches to dark while the preference is `device`: the page follows without a reload. (test: frontend/src/store/theme.test.tsx#"follows the system live while the preference is device")
2. The operating system switches while the choice is `light` or `dark`: nothing changes. (test: frontend/src/store/theme.test.tsx#"does not follow the system when the choice is light or dark")
3. The browser has no `matchMedia`: the page is light, in the store and in the early script. A stored `dark` is still dark in both. (test: frontend/src/store/theme.test.tsx#"is light in a browser without matchMedia") (test: frontend/src/lib/theme-init.test.ts#"is light when the browser has no matchMedia and nothing is stored") (test: frontend/src/lib/theme-init.test.ts#"still honours a stored dark with no matchMedia")
4. The browser refuses storage: the page follows the device, a signed-in page follows the account, a choice still applies, and no error is raised. (test: frontend/src/store/theme.test.tsx#"is device when storage refuses") (test: frontend/src/store/theme.test.tsx#"still applies when storage refuses the write") (test: frontend/e2e/theme.spec.ts#"storage that refuses is tolerated: the page follows the device and a choice still applies")
5. A stored value that is not one of the three is treated as `device`, in the store and in the early script. The cases `auto`, `Dark` and the empty string are in the comparison table of rule 18. (test: frontend/src/store/theme.test.tsx#"is device when the stored value is not one of the three") (test: frontend/src/lib/theme-init.test.ts#"stored %j, system dark = %s: the same answer as lib/theme.ts")
6. A theme change while an element has a colour transition: the transition does not run for that frame. (test: frontend/src/lib/theme.test.ts#"turns transitions off for the switch, and back on a frame later")
7. A chart exported while the page is dark is drawn in the light theme, and the dark class is back on the page when the read ends, also when the read throws. (test: frontend/src/components/reports/exportElement.test.ts#"reads the page without the dark class and puts it back") (test: frontend/src/components/reports/exportElement.test.ts#"puts the dark class back when reading throws")
8. Another tab changes `ghd.theme`: this tab follows without a request. A value that is not one of the three, a cleared storage and another key are ignored. (test: frontend/src/store/theme.test.tsx#"is followed without a request or a write") (test: frontend/src/store/theme.test.tsx#"is ignored when the value is not one of the three") (test: frontend/e2e/theme.spec.ts#"another tab follows a change without reloading")
9. Two switches are on one page (the permanent sidebar and the open drawer): they agree, because both read the store, and neither un-checks the other. (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"do not share a radio group")
10. A status colour that is not hex (a name, an empty value): shown as it is in dark. (test: frontend/src/lib/statusColor.test.ts#"returns anything that is not a hex colour as it is")

## Flows

```mermaid
sequenceDiagram
    participant B as Browser
    participant H as index.html head
    participant J as theme-init.js
    participant S as ghd:head block (server)
    participant M as main module (React)
    participant C as ThemeController
    B->>H: parse head
    H->>J: classic script, render-blocking
    J->>B: read ghd.theme, add class dark if needed, set metas
    H->>S: parse the block the server wrote (icon links, second theme-color meta only with an icon)
    B->>B: first paint, correct theme
    H->>M: module script (end of body)
    M->>C: mount
    C->>C: setSystemDark, adoptServer(user.theme)
```

Caption: the order in which the theme is set before first paint, then taken over by React. The script runs before the server's block, so the second `theme-color` meta does not exist yet when it runs (rule 20). (spec: DESIGN.md, section "No flash of the wrong theme") (src: frontend/src/components/theme/ThemeController.tsx#ThemeController)

## Interfaces

### REST

`PATCH /me/appearance` (`updateAppearance`, `frontend/src/api/preferences.ts`) saves the choice with body `{ "theme": <value> }` and resolves to the saved user. The user object carries `theme` (`frontend/src/api/types.ts#User`). The server's validation and answers are in [[appearance-dark-mode]]. See [[route-map]]. (src: frontend/src/api/preferences.ts#updateAppearance) (test: frontend/src/api/preferences.test.ts#"sends the one value, as {theme}, to the appearance endpoint")

`GET /theme-init.js` is served by the SPA handler (rule 21), not by an API route.

### MCP tools

Not applicable.

### UI

- `frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch`: the switch, with `variant` `icons` or `labelled` and an optional `className`.
- `frontend/src/components/theme/RootShell.tsx#RootShell`: the root layout, which places the icon form on public pages.
- `frontend/src/components/theme/ThemeController.tsx#ThemeController`: the wiring, mounted in `App`.
- `frontend/src/components/AppearanceSection.tsx#AppearanceSection`: the account page's "Appearance" section, the labelled form.
- `frontend/src/lib/theme.ts`: `THEME_KEY`, `THEME_COLOR`, `isPreference`, `readStored`, `writeStored`, `systemPrefersDark`, `resolve`, `initialPreference`, `applyTheme`, `withLightTheme`.
- `frontend/src/lib/statusColor.ts#readableStatusColor`: the dark-theme status ink.
- `frontend/public/theme-init.js`: the early script.

## Configuration

Settings keys: none. The DESIGN says there is no administrator switch and no instance default ("Appearance (dark mode) (#709, 1.3.0)"). Environment variables: none. See [[settings-keys]] and [[env-vars]].

## Events and audit

Not applicable: the theme is not audited. DESIGN.md, section "The choice and where it is stored", says the change is "Not audited"; the test that pins it is named in [[appearance-dark-mode]].

## Security notes

- The early script reads only `ghd.theme`, and it accepts only the three values (any other value is `device`), so a value written by another script cannot change the page's markup.
- The script is a file, served by the same origin, so the Content-Security-Policy's `script-src 'self'` allows it. The test pins the policy and `nosniff` on its answer. See [[headers-and-csp]]. (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit)
- A build without the script answers `404`, so the browser is never handed HTML to run as a script (rule 21).
- The theme value is data. It sets a class and two meta tags, nothing more.

## Tests that pin it

- `frontend/src/lib/theme.test.ts`: the pure rules, storage helpers, `applyTheme` and `withLightTheme`.
- `frontend/src/lib/theme-init.test.ts`: the early script's behaviour, compared with the rules for each of 13 pairs of inputs, the two-meta case, and its size.
- `frontend/src/store/theme.test.tsx`: precedence, saves, the system follow and other tabs (listed in [[state-stores]]).
- `frontend/src/components/theme/ThemeSwitch.test.tsx`: the switch's names, keyboard, error and saved messages, sizes and group names.
- `frontend/src/components/theme/RootShell.test.tsx`: where the icon form is shown, its corner position (`top-3`, `right-3`, `z-30`), `isPublicPath`, and that the router uses the root shell.
- `frontend/src/components/AppearanceSection.test.tsx`: the account section for each role, no Save button, a good and a failed save.
- `frontend/src/components/Layout.theme-switch.test.tsx`: the switch in the sidebar footer for each role, in the Sign out row, after it.
- `frontend/src/lib/statusColor.test.ts`: the status colour in light and dark.
- `frontend/src/components/reports/exportElement.test.ts`: the image export reads the page in the light theme.
- `frontend/src/api/preferences.test.ts`: the save call.
- `frontend/src/index-html.test.ts`: the head markers and what may sit between them.
- `frontend/e2e/theme.spec.ts`: the browser checks, including the class on `<html>` by `DOMContentLoaded`, the order of requests, `"the metas follow the theme"`, tabs, storage that refuses, and sign-in and sign-out.
- `frontend/e2e/theme-pages.spec.ts`: the drawer's switch, a touch screen with the desktop sidebar, a status colour an administrator chose, the account page's failed and good saves, and every main page in dark with no light card.
- `frontend/e2e/axe-theme.spec.ts`: the accessibility audit in both themes (see [[accessibility]]).
- `backend/internal/server/spa_theme_init_test.go`: the server's answer for the script (`TestSPAHandler_ServesThemeInit`, `TestSPAHandler_ThemeInitRevalidates`, `TestSPAHandler_MissingThemeInitIsNotFound`). Vitest and Playwright were not run for this refresh; the tests were read.

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 Not applicable: no routes of its own; the save route is named above, and `/theme-init.js` is served by the SPA handler.
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: no settings or env vars.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries (the theme is not audited).
- [x] C7 Components and scripts named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none.
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the three values and the key; the two rule sets (the TypeScript and the early script) and the 13-pair parity test; the head order in `index.html` and the server's file answer; the document changes (class, two metas, transition switch-off); `withLightTheme` for the export; `@custom-variant dark`, the `:root` and `.dark` token blocks and `@theme inline`; the switch's two forms, sizes, message line and places; the status colour rule.

## Open questions

> [!question] DESIGN.md, section "Which theme a page uses (precedence)", says: "If the request fails, the previous value is put back (on screen and in `ghd.theme`) and the switch says "Couldn't save your appearance. Try again." in a polite live region." The code's comment in `frontend/src/store/theme.ts` says: "Put back what the server last confirmed (never a value that was only clicked, as `prev` may be), unless a newer choice has been made since: that one has its own save and says what the person wants." The code puts back `user.theme` from the auth store, and uses the value before the click only when there is no user (rule 8).

> [!question] DESIGN.md, section "The switch", says: "Targets are 28 px (44 px on a coarse pointer, as elsewhere in the sidebar)." The code comment in `ThemeSwitch.tsx` says in full: "The checked option is told apart by colour and a border, not by a fill alone (a gray on white is 1.1:1, under the 3:1 WCAG asks of a state indicator). 32px wide on a coarse pointer: three of them and Sign out fit the sidebar's row; the height stays 44px." The classes are `h-7 w-7` at rest and `pointer-coarse:h-11 pointer-coarse:w-8` on a touch screen (rule 27).

> [!question] DESIGN.md, section "The switch", says: "The same icon switch in the top right corner of every page that has no sidebar: login, setup, sign-up, email verification, forgot password, reset password, and the guest submit, track and ticket pages." That names nine pages. `PUBLIC_PATHS` in `frontend/src/lib/publicPaths.ts` has eleven entries; the tenth is `/connect` and the eleventh `/mfa-cleanup` (rule 31).

> [!question] The comment above `RootShell` in `frontend/src/components/theme/RootShell.tsx` says: "The root route's component (#709): the page, plus the appearance switch in the top right corner of every page that has no sidebar to hold it. Absolute, so it stays at the top of a long page (a guest's thread) instead of floating over the text. Mounted once here so the nine page files do not each have to remember it." The list it reads has eleven entries, not nine (rule 31).

---
title: Theme and no flash of the wrong theme
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - frontend/src/lib/theme.ts
  - frontend/public/theme-init.js
  - frontend/index.html
  - frontend/src/store/theme.ts
  - frontend/src/components/theme/**
  - frontend/src/components/AppearanceSection.tsx
  - frontend/src/lib/statusColor.ts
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

Each person chooses light, dark or "match my device". The choice belongs to the account and is saved with `PATCH /me/appearance`. The browser also keeps a copy in `localStorage`, so the pages before sign-in (and the first paint of every page) use the right colours. A script in the head sets the theme before the first paint, and React then takes over. This note covers the theme's pure rules, the early script, the switch component, and how the page applies the theme to the document. The store's save and sign-in rules are in [[state-stores]].

**Spec:** `DESIGN.md`, section "Appearance (dark mode) (#709, 1.3.0)" and its sections "Which theme a page uses (precedence)", "No flash of the wrong theme", "The switch" and "Colours: tokens, not palette classes". The code and its tests are cited below. DESIGN.md wins on conflict.

## Scope

In: the three values, the storage key, the precedence rules as the code keeps them, the early script and its copy of the rules, the document changes (the `dark` class, the two meta tags, the transition switch-off), the export in the light theme, the switch component, and the admin status colours that read the resolved theme.
Out: the store's save and sign-in rules ([[state-stores]]); the colour tokens and their contrast tests ([[accessibility]]); the account page's section ([[fe-components]]); the server's `theme` field and its `CHECK` constraint ([[appearance-dark-mode]]).

## Concepts

- **Preference**: what the person chose: `light`, `dark` or `device`. See [[glossary]].
- **Resolved theme**: what the page shows: `light` or `dark`. `device` resolves through `prefers-color-scheme`.
- **Early script**: `frontend/public/theme-init.js`, a classic script in the head that runs before the stylesheet and the module.

## Data

Not applicable: the account's `theme` column is in [[appearance-dark-mode]]. The browser keeps one value (`ghd.theme`), listed in [[state-stores]].

## Rules

1. The three preference values are `light`, `dark` and `device`. Any other value is not a preference. (src: frontend/src/lib/theme.ts#isPreference) (test: frontend/src/lib/theme.test.ts#"accepts exactly the three values")
2. The browser's copy of the choice is the key `ghd.theme` in `localStorage`. A value that is not one of the three reads as no choice. (src: frontend/src/lib/theme.ts#readStored) (src: frontend/src/lib/theme.ts#THEME_KEY) (test: frontend/src/lib/theme.test.ts#"uses the key ghd.theme")
3. When nothing is stored, the preference is `device`. (src: frontend/src/lib/theme.ts#initialPreference) (test: frontend/src/lib/theme.test.ts#"is the stored value, else device")
4. A resolved theme is `dark` when the preference is `dark`, or when it is `device` and the browser prefers dark. Otherwise it is `light`. (src: frontend/src/lib/theme.ts#resolve) (spec: DESIGN.md, section "Which theme a page uses (precedence)")
5. The browser prefers dark when `matchMedia('(prefers-color-scheme: dark)')` matches. A browser with no `matchMedia` is light. (src: frontend/src/lib/theme.ts#systemPrefersDark) (test: frontend/src/lib/theme.test.ts#"is light when the browser has no matchMedia")
6. `applyTheme` adds or removes the `dark` class on the root element, sets the `color-scheme` meta to the resolved theme, and sets the first `theme-color` meta to the theme's browser colour. (src: frontend/src/lib/theme.ts#applyTheme) (test: frontend/src/lib/theme.test.ts#"puts dark on <html> and takes it off again")
7. When a page has two `theme-color` metas (the second is the uploaded icon's colour), `applyTheme` keeps the second one as the light colour and drives the first. (src: frontend/src/lib/theme.ts#applyTheme)
8. The browser chrome colours are `#ffffff` for light and `#101828` for dark. (src: frontend/src/lib/theme.ts#THEME_COLOR) (test: frontend/src/lib/theme.test.ts#"uses the same colours as public/theme-init.js")
9. When the theme changes, `applyTheme` sets `data-theme-switching` on the root element, reads the computed style, and removes the attribute on the next animation frame, so no transition runs for that frame. (src: frontend/src/lib/theme.ts#applyTheme) (test: frontend/src/lib/theme.test.ts#"turns transitions off for the switch, and back on a frame later")
10. `withLightTheme` runs a function with the `dark` class removed and puts the class back afterwards, even when the function throws. The chart and report image export uses it, so an exported image is the same in either theme. (src: frontend/src/lib/theme.ts#withLightTheme) (src: frontend/src/components/reports/exportElement.ts#exportElement) (test: frontend/src/lib/theme.test.ts#"runs with the dark class off and puts it back") (test: frontend/src/lib/theme.test.ts#"puts it back when the function throws")
11. `public/theme-init.js` applies the same rules as `lib/theme.ts` before any module loads: it reads `ghd.theme` in a `try`, treats any other value as `device`, adds the `dark` class to the root element, and sets the two metas. It is a file, not an inline script, because the Content-Security-Policy allows scripts from the same origin only. (test: frontend/src/lib/theme-init.test.ts#"needs no imports and stays small")
12. The early script and `lib/theme.ts` are kept in step by a test that reads the script's source and runs it against a throwaway document, for each of 13 pairs of stored value and system preference. Each pair must give the same class, `color-scheme` and colour as `lib/theme.ts`. (test: frontend/src/lib/theme-init.test.ts#"stored %j, system dark = %s: the same answer as lib/theme.ts")
13. The page's `index.html` loads `/theme-init.js` in the head, before the module script and before the `ghd:head` block. The server writes its second `theme-color` meta (the uploaded icon's background) inside that block, so the script runs before it exists and sees one meta. In light, with an uploaded icon, the first meta therefore stays `#ffffff` until `ThemeController` mounts and `applyTheme` runs. (src: backend/internal/server/handler_site_icon.go#shellHeadBlock) The two theme metas ship as `light dark` and `#ffffff`, and the early script narrows them. (spec: DESIGN.md, section "No flash of the wrong theme")
14. The server serves `/theme-init.js` as a file with a content ETag and `no-cache`, so an upgrade replaces it. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ThemeInitRevalidates)
15. The switch is a native radio group in a `fieldset` with the legend "Appearance". Its three options are labelled "Light", "Dark" and "Match my device". Each switch on a page has its own radio group name. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"is a group named Appearance with three radios named Light, Dark and Match my device") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"do not share a radio group")
16. The switch has two forms. `icons` shows three icon buttons with the words in the accessible name only; it is used in the sidebar footer and in the corner of public pages. `labelled` shows the words and is used on the account page. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (src: frontend/src/components/AppearanceSection.tsx#AppearanceSection)
17. The icon form keeps the three options 32 px wide and 44 px tall on a coarse pointer, so the sign-out button fits the sidebar's row. (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"keeps its segments narrow enough on a coarse pointer for Sign out to share the row")
18. The checked option is marked by a border and a fill, not by a fill alone. (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"marks the checked option by more than a fill: the selected colours and a ring-coloured border")
19. A failed save shows in the labelled form as text in a polite live region. In the icon form it shows as a tooltip and a red frame, and the icon form stays quiet for screen readers when a labelled switch is also on the page. (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"says the error in a polite live region when a save fails, and is quiet before that") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"shows a failed save as a tooltip and a red frame, without growing the row") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"leaves the announcing to the labelled switch when both are on the page")
20. The labelled form says "Saved." for 3 seconds after a save (`SAVED_FOR_MS` is 3000). (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch)
21. The sidebar footer, the public-page corner and the account page each render the switch with the variant the page needs (see [[ui-components]]). The root shell shows the icon form on public pages only. The cleanup screen (`/mfa-cleanup`) is in the public list, so the root shell shows the corner switch there too. (src: frontend/src/components/theme/RootShell.tsx#RootShell) (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS)
22. The admin status colours are read against the resolved theme, so a colour chosen in the light theme stays readable in the dark theme. (src: frontend/src/lib/statusColor.ts#readableStatusColor) (src: frontend/src/store/theme.ts#useResolvedTheme) (test: frontend/src/lib/statusColor.test.ts#"makes a dark navy readable on the dark card")

## Edge cases

1. The operating system switches to dark while the preference is `device`: the page follows without a reload. (test: frontend/src/store/theme.test.tsx#"follows the system live while the preference is device")
2. The operating system switches while the choice is `light` or `dark`: nothing changes. (test: frontend/src/store/theme.test.tsx#"does not follow the system when the choice is light or dark")
3. The browser has no `matchMedia`: the page is light. (test: frontend/src/store/theme.test.tsx#"is light in a browser without matchMedia")
4. The browser refuses storage: the page follows the device, and a signed-in page follows the account. (src: frontend/src/lib/theme.ts#readStored) (src: frontend/src/lib/theme.ts#writeStored)
5. A stored value that is not one of the three is treated as `device`. The cases `auto` and `Dark` are in the comparison table. (test: frontend/src/lib/theme-init.test.ts#"stored %j, system dark = %s: the same answer as lib/theme.ts")
6. The early script runs with no `matchMedia` and a stored `dark`: the page is dark. (test: frontend/src/lib/theme-init.test.ts#"still honours a stored dark with no matchMedia")
7. A theme change while an element has a colour transition: the transition does not run for that frame. (test: frontend/src/lib/theme.test.ts#"turns transitions off for the switch, and back on a frame later")
8. A chart exported while the page is dark is drawn in the light theme. (src: frontend/src/lib/theme.ts#withLightTheme) No test pins the chart export's theme directly; `withLightTheme` is pinned by the tests in rule 10.

## Flows

```mermaid
sequenceDiagram
    participant B as Browser
    participant H as index.html head
    participant J as theme-init.js
    participant M as main module (React)
    participant C as ThemeController
    B->>H: parse head
    H->>J: classic script, render-blocking
    J->>B: read ghd.theme, add class dark if needed, set metas
    B->>B: first paint, correct theme
    H->>M: module script
    M->>C: mount
    C->>C: setSystemDark, adoptServer(user.theme)
```

Caption: the order in which the theme is set before first paint, then taken over by React. (spec: DESIGN.md, section "No flash of the wrong theme") (src: frontend/src/components/theme/ThemeController.tsx#ThemeController)

## Interfaces

### REST

`PATCH /me/appearance` (`updateAppearance`, `frontend/src/api/preferences.ts`) saves the choice. The user object carries `theme` (`frontend/src/api/types.ts#User`). See [[route-map]].

### MCP tools

Not applicable.

### UI

- `frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch`: the switch.
- `frontend/src/components/theme/RootShell.tsx#RootShell`: the root layout, which places the icon form on public pages.
- `frontend/src/components/theme/ThemeController.tsx#ThemeController`: the wiring.
- `frontend/src/components/AppearanceSection.tsx#AppearanceSection`: the account page's "Appearance" section, the labelled form.
- `frontend/public/theme-init.js`: the early script.

## Configuration

Settings keys: none. The DESIGN says there is no administrator switch and no instance default ("Appearance (dark mode) (#709, 1.3.0)"). Environment variables: none. See [[settings-keys]] and [[env-vars]].

## Events and audit

Not applicable: the theme is not audited. DESIGN.md, section "The choice and where it is stored", says the change is "Not audited".

## Security notes

- The early script reads only `ghd.theme`, and it accepts only the three values. Anything else is `device`, so a value written by another script cannot change the page's markup.
- The script is a file, served by the same origin, so the Content-Security-Policy's `script-src 'self'` allows it. See [[headers-and-csp]].
- The theme value is data. It sets a class and two meta tags, nothing more.

## Tests that pin it

- `frontend/src/lib/theme.test.ts`: the pure rules, storage helpers, `applyTheme` and `withLightTheme`.
- `frontend/src/lib/theme-init.test.ts`: the early script's behaviour, compared with the rules for each pair of inputs, and its size.
- `frontend/src/store/theme.test.tsx`: precedence, saves, the system follow and other tabs (listed in [[state-stores]]).
- `frontend/src/components/theme/ThemeSwitch.test.tsx`: the switch's names, keyboard, error and saved messages.
- `frontend/src/components/theme/RootShell.test.tsx`: where the icon form is shown.
- `frontend/e2e/theme.spec.ts`: the browser checks, including `"the metas follow the theme"`.
- `backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit`: the server's answer for the script.

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 Not applicable: no routes of its own; the save route is named above.
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: no settings or env vars.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries (the theme is not audited).
- [x] C7 Components and scripts named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none.
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the three values, the two rule sets (the TypeScript and the early script), the document changes, and the switch's forms.

## Open questions

> [!question] The rules exist twice: in `frontend/src/lib/theme.ts` and in `frontend/public/theme-init.js`. The comment in each file says they must match, and the colours are tested against each other. A test runs both on the same 13 inputs and compares them (rule 12), so a drift in the rules fails the suite. An input outside those 13 is not compared. A reader who changes one should change the other.

> [!question] DESIGN.md, section "Which theme a page uses (precedence)", says the switch on a failed save puts back "the previous value". The code puts back the account's saved value. See [[state-stores]], rule 7, for the detail.

> [!question] The `ThemeSwitch` and `ThemeController` comments say the switch is in "the sidebar footer", "the pre-sign-in corner" and "Your account". The code matches these three places. `frontend/src/components/Layout.theme-switch.test.tsx` pins the sidebar placement (the switch is in the Sign out row, after it), and `RootShell.test.tsx` pins the public-page corner. Whether the placement is part of the contract is for the owner to say.

> [!question] DESIGN.md, section "The switch", gives the switch's targets as 28 px, and 44 px on a coarse pointer, and says the corner switch appears on nine pre-sign-in pages. The code agrees on a fine pointer (28 px square). On a coarse pointer it makes the icon option 44 px tall but 32 px wide (rule 17), and `PUBLIC_PATHS` in `frontend/src/lib/publicPaths.ts` has eleven entries, the tenth being `/connect` and the eleventh `/mfa-cleanup`, the cleanup screen of S1. The note states the code. Which is meant is for the owner to say.

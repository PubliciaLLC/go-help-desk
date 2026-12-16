---
title: Accessibility
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - frontend/e2e/axe-theme.spec.ts
  - frontend/e2e/connect.spec.ts
  - frontend/e2e/connected-apps.spec.ts
  - frontend/e2e/reauth-dialog.spec.ts
  - frontend/e2e/theme-pages.spec.ts
  - frontend/e2e/copy-recipients.spec.ts
  - frontend/src/test/theme-contrast.test.ts
  - frontend/src/test/theme-colours.test.ts
  - frontend/src/lint-bans.test.ts
  - frontend/eslint.config.js
  - frontend/index.html
  - frontend/src/index.css
  - frontend/src/styles/markdown.css
  - frontend/src/components/theme/ThemeSwitch.tsx
  - frontend/src/components/ticket/CCChips.tsx
  - frontend/src/components/ticket/CanReplyBox.tsx
  - frontend/src/components/ticket/CopiedOnCard.tsx
  - frontend/src/components/ticket/RelationPicker.tsx
  - frontend/src/components/ticket/FilterDialog.tsx
  - frontend/src/components/ticket/StatusDot.tsx
  - frontend/src/components/ui/button.tsx
  - frontend/src/components/ui/confirm-dialog.tsx
  - frontend/src/components/ui/input.tsx
  - frontend/src/components/ui/select.tsx
  - frontend/src/components/ui/spinner.tsx
  - frontend/src/components/ReauthDialog.tsx
  - frontend/src/components/charts/AreaChart.tsx
  - frontend/src/components/charts/BarChart.tsx
  - frontend/src/components/TicketText.tsx
  - frontend/src/components/TextLimit.tsx
  - frontend/src/components/Layout.tsx
  - frontend/src/components/LinkTabs.tsx
  - frontend/src/components/admin/touchTargets.ts
  - frontend/src/lib/adminNav.tsx
  - frontend/src/pages/admin/WebhookLayoutFields.tsx
  - frontend/e2e/admin-hubs.spec.ts
  - frontend/src/pages/admin/WebhooksPage.layout.test.tsx
  - frontend/src/pages/GuestTicketViewPage.tsx
  - frontend/src/pages/admin/settings/sections/IconSection.tsx
  - frontend/src/lib/markdownComponents.tsx
  - frontend/src/lib/statusColor.ts
  - frontend/src/lib/theme.ts
  - frontend/src/lib/branding.ts
  - frontend/src/hooks/useSiteBranding.ts
design_sections:
  - "Colours: tokens, not palette classes"
  - Small screens
  - The switch
  - No flash of the wrong theme
migrations: []
openapi_tags: []
aliases: [a11y, axe, contrast, keyboard]
---
# Accessibility

The page's accessibility is checked in five ways: by unit tests of the colour tokens and of the controls; by `axe-core` runs inside component unit tests (nine call sites, mostly for the copy-recipient controls); by an automated browser audit (axe through `@axe-core/playwright`) of the main pages in both themes and of three more flows at phone width; by two lint-style guards (the colour guard and the raw-HTML bans); and by the way the components are written (native controls, live regions, visually hidden tables for charts). This note lists what each check covers, what the code does for keyboard and screen-reader users, and what is not checked. It does not claim conformance with any standard; the audits and the tests are the evidence.

**Spec:** `DESIGN.md` sections "Colours: tokens, not palette classes", "The switch" and "No flash of the wrong theme" describe the theme and its accessibility. The "Small screens" section covers touch sizes. The rules here are the code's. DESIGN.md wins on conflict.

## Scope

In: the automated audits (axe in the browser, axe in unit tests, the contrast test, the colour guard, the lint bans), the controls' keyboard and screen-reader behaviour as the code writes it (including the copy-recipient controls), the page language, viewport and title, and the touch sizes.
Out: the layout at phone size ([[small-screens]]); the theme's behaviour and the no-flash script ([[theme-and-no-flash]]); the ticket text's renderer ([[markdown-pipeline]]); what copy recipients are and what they may do ([[copy-recipients]]); the guest link's rules ([[guest-access]]).

See also [[admin-hubs]] for the admin hub links and tab bar.

## Concepts

- **axe**: an automated accessibility rule engine. The browser audit runs it through `@axe-core/playwright` (version range `^4.10.2`); component unit tests call `axe.run` from `axe-core` (`^4.14.1`). Both are dev dependencies. (src: frontend/package.json:57) (src: frontend/package.json:70) See [[glossary]].
- **Contrast pair**: a text token and the surface it sits on, with the ratio it must reach.
- **Live region**: an element announced by a screen reader when its text changes (`aria-live`, `role="status"` or `role="alert"`).
- **Labelled switch and icon switch**: the two forms of the appearance switch (`variant="labelled"` on the account page; `variant="icons"` in the sidebar, the drawer and the pre-sign-in pages). (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch)
- **Copy recipient**: a person copied on a ticket by address. See [[copy-recipients]].

## Data

Not applicable: no tables.

## Rules

### The page

1. The page title is the instance's site name (the default is `Go Help Desk`, also used when the configured name is empty or only spaces), set once the app loads and kept in step with the site config. The page language is fixed in `frontend/index.html` as `lang="en"` on the `html` element; no code changes it (a search of `frontend/src` for `documentElement.lang`, `setAttribute('lang'` and `.lang =` finds nothing). The viewport meta is `width=device-width, initial-scale=1.0`, with no zoom limit. (src: frontend/src/hooks/useSiteBranding.ts#useSiteBranding) (src: frontend/src/lib/branding.ts#siteTitle)

### The browser audit (axe)

2. The audit runs 26 axe rules, listed in one array (`RULES`), on 18 page cases in both themes at 1280 by 900 pixels, and on the login and ticket-list cases at 375 by 800 pixels: 40 tests in all. Five of the 18 cases are hub pages (`admin: users`, `admin: categories`, `admin: statuses`, `admin: routing` and `admin: webhooks`), so the hub tab bar is audited in both themes; `admin: routing` was added for it. The rules are `color-contrast`, `label`, `button-name`, `link-name`, `select-name` and 21 `aria-*` rules. The spec has no browser check, so it runs in two of the three Playwright projects, `chromium` and `webkit`; each ignores only `markdown-dos.spec.ts`, which the third project, `markdown-dos`, runs alone. (src: frontend/e2e/axe-theme.spec.ts#RULES) (src: frontend/e2e/axe-theme.spec.ts#CASES) (test: frontend/e2e/axe-theme.spec.ts#"login")

   > [!question] The header comment of `axe-theme.spec.ts` reads: "#709: the token contrast test proves the palette; this proves the pages use it. A token on the wrong surface (text-fg-faint on bg-muted-strong), a light-only colour that slipped past the guard, an icon button with no name: axe sees what the page really paints. Every key page, in both themes, against the mocked API. Chromium only (axe results do not differ by engine). Rules: colour contrast, form labels, button names and every aria-* rule. A violation is fixed at the token or in the component, never silenced here; the only entry in KNOWN is a design trade-off that is reported instead." The `webkit` project in `playwright.config.ts` has `testIgnore: /markdown-dos\.spec\.ts/` and no other filter, and the spec has no browser check. See also [[end-to-end-and-csp-tests]].
3. A page case fails on any violation the rules find, except the entries in `KNOWN`. `KNOWN` is empty (`const KNOWN: string[] = []`). An entry is compared for exact equality with `"<case name> <theme> <rule> <target>"`, where the target is axe's selector list joined with spaces; the comment above the array calls it a selector fragment and reads: "A violation that is a design trade-off, not a defect: "<page> <theme> <rule> <selector fragment>". Empty on purpose; an entry needs a reason next to it." (src: frontend/e2e/axe-theme.spec.ts#KNOWN) (src: frontend/e2e/axe-theme.spec.ts#violationsOn)

4. Before the rules run, the audit sets `ghd.theme` in `localStorage` to the theme under test, answers `GET /api/v1/me` with that theme for signed-in cases (the account's own value wins on sign-in), waits for the page's own readiness check and for network idle, and then asserts that the `html` element has the class `dark` exactly when the theme under test is dark. A case that is not in the theme it claims fails before axe runs. (src: frontend/e2e/axe-theme.spec.ts#violationsOn)
5. The audit replaces the status list with three colours that pass AA on white (`#1d4ed8`, `#15803d`, `#4b5563`). An administrator's own status colour is drawn as chosen in light and a pale choice can fail AA there; the audit does not judge that. (src: frontend/e2e/axe-theme.spec.ts#READABLE_STATUSES)
6. Three more specs run axe at phone width in both themes, each with its own rule list. The consent page spec (`connect.spec.ts`) runs 16 rules on 4 states at 320 px: 8 tests. The connected-apps spec (`connected-apps.spec.ts`) runs 20 rules on 8 states at 320 px (the account's Connected apps section, its Disconnect dialog, the Sign out everywhere dialog with its box, four states of the authentication settings, and an administrator's page for one person, judged only inside `#user-connected-apps`): 16 tests. The step-up dialog spec (`reauth-dialog.spec.ts`) runs 6 inline rules (`color-contrast`, `label`, `button-name`, `aria-dialog-name`, `aria-hidden-focus`, `aria-valid-attr-value`) on the password flow and on four variants (authenticator code; passkey and single sign-on; every method; no way to confirm) at 320 px: 10 tests. Every rule in the 16-rule and 20-rule lists is also in the 26-rule list. (src: frontend/e2e/connect.spec.ts#RULES) (src: frontend/e2e/connected-apps.spec.ts#RULES) (test: frontend/e2e/connect.spec.ts#"requester, with older connections") (test: frontend/e2e/connected-apps.spec.ts#"Account, connected apps") (test: frontend/e2e/connected-apps.spec.ts#"Authentication, Disconnect everyone dialog") (test: frontend/e2e/reauth-dialog.spec.ts#"opens on 403, fits, passes axe, and sends the request again after the password")

   > [!question] The comment above `RULES` in `connect.spec.ts` reads: "The same rules as axe-theme.spec.ts: contrast, labels, names and every aria-* rule." The array under it has 16 entries; the array in `axe-theme.spec.ts` has 26. The ten missing from the consent page's list are `select-name`, `aria-command-name`, `aria-dialog-name`, `aria-meter-name`, `aria-progressbar-name`, `aria-roledescription`, `aria-text`, `aria-toggle-field-name`, `aria-tooltip-name` and `aria-treeitem-name`.
7. `axe.run` is also called from nine places in nine unit-test files (the Copied on card's call runs once for each of its three views), each asserting `result.violations` is empty, with the default rule set except that the admin copy-recipients section test turns `region` off (a section rendered alone has no landmark). The calls cover: the chips, the Can reply box (through the Copied on card), the Copied on card in its three views, the relation picker, the after-upgrade wizard's copy step, the guest page's copy notice, the admin copy-recipients switch, the guest-position group and the webhook message layout editor with one event customised (rule 38). (test: frontend/src/components/ticket/CCChips.test.tsx#"has no axe violations with a marked chip") (test: frontend/src/components/ticket/CanReplyBox.test.tsx#"has no axe violations") (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"has no axe violations as %s") (test: frontend/src/components/ticket/RelationPicker.test.tsx#"has no axe violations") (test: frontend/src/pages/after-upgrade.test.tsx#"the copy step has no axe violations") (test: frontend/src/pages/guest-cc-link.test.tsx#"notice: the copy notice has no axe violations") (test: frontend/src/pages/admin/settings/sections/TicketsSection.cc.test.tsx#"has no axe violations in the copy recipients section") (test: frontend/src/pages/admin/settings/sections/SubmissionsSection.positions.test.tsx#"the group has no axe violations") (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"is keyboard operable and has no axe violations with an editor open")

### Colour

8. The colour tokens are tested for contrast. The test builds 100 pairs: each of 11 text tokens on each of 4 surfaces (`canvas`, `card`, `subtle`, `muted`), five text tokens on `popover` and `background`, the shadcn foreground pairs, the selected, family, solid-fill and highlight pairs, all at 4.5:1; and the focus ring and the five chart colours (`chart-blue`, `chart-green`, `chart-amber`, `chart-red`, `chart-gray`) against `card` and `canvas` at 3:1 (12 pairs). Dark checks all 100, light checks 96. The test reads the token values from `index.css` (the `:root` block for light, the `.dark` block over it for dark) and Tailwind's palette from `node_modules/tailwindcss/theme.css`, resolves `var()` and `color-mix()` itself, and computes the ratios itself. (src: frontend/src/test/theme-contrast.test.ts#PAIRS) (test: frontend/src/test/theme-contrast.test.ts#"%s on %s is at least %d:1") (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined")
9. The contrast test checks its own colour engine against known values before it relies on it: black on white is 21:1, `#767676` on white is 4.54:1, and `oklch(55.1% 0.027 264.364)` is `[106, 114, 130]`. A second test requires every token defined in `.dark` to be defined in `:root`. (test: frontend/src/test/theme-contrast.test.ts#"the engine agrees with known values") (test: frontend/src/test/theme-contrast.test.ts#"define the same names in both themes, or inherit them")
10. Syntax-highlighting colours in rendered code blocks are tested too: each `hljs-*` class that `markdown.css` colours must reach 4.5:1 on the code box (the `muted` surface, or the class's own background) in each theme, and every class coloured in light must have a dark colour. (src: frontend/src/test/theme-contrast.test.ts#hljsRules) (test: frontend/src/test/theme-contrast.test.ts#"has a dark set for every class the light set colours")
11. A colour guard fails the unit tests on any Tailwind palette class, arbitrary colour value or colour literal in a `.ts` or `.tsx` file under `frontend/src` (test files and the `src/test/` folder excepted), on a palette utility or literal colour in a stylesheet outside its token blocks, and on a class string that puts `fg-faint`, `danger-fg` or `success-fg` on `muted` or `muted-strong`, or `fg-faint` on `selected` or `selected-strong`. A line that must keep a literal because it is data says why on the line (`theme-ok:` with a reason of at least 10 characters); the number of such lines is capped by `MAX_THEME_OK`, which is 8. (src: frontend/src/test/theme-colours.test.ts#MAX_THEME_OK) (test: frontend/src/test/theme-colours.test.ts#"finds no palette class, arbitrary colour or colour literal") (test: frontend/src/test/theme-colours.test.ts#"honours theme-ok: with a reason of at least 10 characters, and only then") (test: frontend/src/test/theme-colours.test.ts#"flags %s")
12. An administrator's own status colour is shown as chosen in light. In dark, a status colour that already reaches 4.5:1 against the dark card (`#101828`) is kept; otherwise the text and border colour is mixed toward white in OKLab in 10 percent steps (at most ten, the last being white) until it does. A value that is not a hex colour is returned as it was. The status dot keeps the raw colour in both themes and has a hairline ring in a border colour instead. (src: frontend/src/lib/statusColor.ts#readableStatusColor) (src: frontend/src/components/ticket/StatusDot.tsx#StatusDot) (test: frontend/src/lib/statusColor.test.ts#"makes a dark navy readable on the dark card") (test: frontend/e2e/theme-pages.spec.ts#"is lightened in dark until it reads on the card, and its dot keeps the colour inside a ring")
13. The lint configuration bans the raw-HTML escape hatches (`dangerouslySetInnerHTML` by any spelling, `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, `document.writeln`, `rehype-raw`, `hast-util-raw` and `allowDangerousHtml`), so a page cannot put markup in the DOM outside React. These bans are not accessibility rules as such, but they keep the renderer's output to the elements the page builds. In test files (`**/*.test.{ts,tsx}`) and in `e2e/**/*.ts` the `no-restricted-properties` rule is off (the DOM-string properties and `document.write` and `document.writeln`); the other bans stay on for them. (src: frontend/eslint.config.js#banHtml) (test: frontend/src/lint-bans.test.ts#"%s is refused") (test: frontend/src/lint-bans.test.ts#"test files may read innerHTML")

### The appearance switch

14. The appearance switch is a native radio group: a `fieldset` whose `legend` ("Appearance") is visually hidden, with one radio per option. Tab reaches it once, the arrow keys move between the options and select, and Space selects. Each option has an accessible name ("Light", "Dark", "Match my device") and the same words as a `title` tooltip. The icon is `aria-hidden`; in the icon form the option's words are visually hidden (`sr-only`), and in the labelled form they are shown. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"is one tab stop, and the arrow keys move and select") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"is a group named Appearance with three radios named Light, Dark and Match my device") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"has the tooltip words on each option")
15. The checked option is not told apart by colour alone: it takes the selected fill and text colours and a ring-coloured border. The focus ring is `has-[:focus-visible]:ring-2` in the shared `ring` colour. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"marks the checked option by more than a fill: the selected colours and a ring-coloured border")
16. The switch has one message span that is always rendered, so a screen reader hears the text when it appears. The span carries `aria-live="polite"` when the switch is the labelled form, or when no labelled switch is mounted; when a labelled switch is on the page (the store counts them in `labelledSwitches`), the icon form's span has no `aria-live`, so the same failure is not announced twice. The icon form also shows a failed save as a tooltip and a red frame. The labelled form says "Saved." for three seconds after a save lands. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"says the error in a polite live region when a save fails, and is quiet before that") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"leaves the announcing to the labelled switch when both are on the page") (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"shows a failed save as a tooltip and a red frame, without growing the row")
17. Two switches are on screen at once (the desktop sidebar and the drawer), so each takes its own radio-group name from `useId`; choosing in one does not uncheck the other, and both follow the theme store. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"do not share a radio group") (test: frontend/e2e/theme-pages.spec.ts#"has its own working switch, independent of the hidden sidebar one")
18. On a coarse pointer the icon form's options are 44 px high and 32 px wide (28 px square on a fine pointer), so three of them and Sign out fit the sidebar's row. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"keeps its segments narrow enough on a coarse pointer for Sign out to share the row")

   > [!question] DESIGN.md, section "The switch", says: "Targets are 28 px (44 px on a coarse pointer, as elsewhere in the sidebar)." The code classes are `h-7 w-7` and `pointer-coarse:h-11 pointer-coarse:w-8`, and the comment above them reads: "The checked option is told apart by colour and a border, not by a fill alone (a gray on white is 1.1:1, under the 3:1 WCAG asks of a state indicator). 32px wide on a coarse pointer: three of them and Sign out fit the sidebar's row; the height stays 44px."

### Text, charts and counters

19. The ticket text's "Show formatted" or "Plain text" toggle is a button with `aria-pressed` and can be operated from the keyboard. A post whose `text.length` is over 50,000 UTF-16 units (`MAX_FORMATTED_CHARS`) is shown collapsed: its first 5,000 UTF-16 units (never ending in half of a surrogate pair), a paragraph with `role="note"` saying how many real characters (an emoji counts as one) of how many are shown, and a button with `aria-expanded` ("Show full text (<size>)", then "Show only the start"). The collapsed view has no plain/formatted toggle. (src: frontend/src/components/TicketText.tsx#FullText) (src: frontend/src/components/TicketText.tsx#TicketText) (test: frontend/src/components/TicketText.test.tsx#"the toggle is reachable and operable by keyboard") (test: frontend/src/components/TicketText.collapse.test.tsx#"%s: starts collapsed, with the start of the text and a note") (test: frontend/src/components/TicketText.collapse.test.tsx#"expands to the whole text in one block, exactly as stored") (test: frontend/src/components/TicketText.collapse.test.tsx#"shows no plain/formatted toggle while collapsed")
20. Code blocks and tables in a rendered post are keyboard-focusable (`tabIndex={0}`) and scroll inside their own box. (src: frontend/src/lib/markdownComponents.tsx#markdownComponents) (test: frontend/src/components/TicketText.test.tsx#"code and tables scroll inside their own box and are keyboard focusable")
21. A rendered link opens in a new tab with `rel="noopener noreferrer nofollow ugc"`, and the host beside a link whose text hides its destination is read in a left-to-right isolated span (`dir="ltr"`, `unicode-bidi: isolate`). (src: frontend/src/lib/markdownComponents.tsx#renderLink) (src: frontend/src/lib/markdownComponents.tsx#textIsExactDestination) (test: frontend/src/components/TicketText.xss.test.tsx#"links open in a new tab with a restrictive rel") (test: frontend/src/components/TicketText.spoofing.test.tsx#"the host label is forced left-to-right and is isolated from the text around it")
22. The two charts draw their marks as an SVG with `role="img"` and an `aria-label`, with no text inside the SVG, and carry every value in a visually hidden table (`sr-only`) inside a `relative overflow-hidden` figure. When the area chart has no labels or every value is 0, and when the bar chart's largest value is 0, they show their `emptyText` instead of the marks and render no table. (src: frontend/src/components/charts/AreaChart.tsx#AreaChart) (src: frontend/src/components/charts/BarChart.tsx#BarChart) (test: frontend/src/components/charts/AreaChart.test.tsx#"puts every value in a visually hidden table") (test: frontend/src/components/charts/BarChart.test.tsx#"carries every row in a visually hidden table") (test: frontend/src/components/charts/AreaChart.test.tsx#"has no text inside the svg") (test: frontend/src/components/charts/AreaChart.test.tsx#"shows emptyText instead of the marks when every value is 0")
23. The text-limit counter under a description or reply field keeps its visible count out of every live region. A polite status region (always in the page, empty until something is announced) says "Approaching the size limit" once when the text crosses 90 percent of 50,000 bytes, and "Back under the size limit" once on the way back; going over is announced once by an alert whose message does not change as the count does. (src: frontend/src/components/TextLimit.tsx#TextLimit) (test: frontend/src/components/TextLimit.test.tsx#"keeps the visible count out of every live region") (test: frontend/src/components/TextLimit.test.tsx#"announces "Approaching the size limit" once on crossing 90 percent, and not again as you type") (test: frontend/src/components/TextLimit.test.tsx#"going over is announced by the alert alone: one alert, a quiet status region, and a constant message") (test: frontend/src/components/TextLimit.test.tsx#"announces coming back under the limit once")

### Dialogs, alerts, navigation and focus

24. `role="alert"` marks an error the person must read. The confirm dialog's `error` is a `<p role="alert">` inside the open dialog, which stays open. `frontend/src` has 70 non-test files containing `role="alert"` (counted with `grep -rl 'role="alert"' frontend/src` and dropping names that contain `.test.`). The loading spinner is a `role="status"` element labelled "Loading". (src: frontend/src/components/ui/confirm-dialog.tsx#ConfirmDialog) (src: frontend/src/components/ui/spinner.tsx#Spinner) (test: frontend/src/components/ui/confirm-dialog.test.tsx#"shows a failure inside the open dialog")
25. The confirm dialog, the step-up dialog, the Filters dialog and the mobile drawer are Radix dialogs, so the focus trap and the Escape key come from the library. The step-up dialog ("Confirm it's you") puts the cursor in its first field when it opens, and when it opens over another dialog, focus goes to the top dialog and Escape closes only that one. (src: frontend/src/components/ui/confirm-dialog.tsx#ConfirmDialog) (src: frontend/src/components/ReauthDialog.tsx#ReauthDialog) (test: frontend/src/components/reauth-dialog.test.tsx#"puts the cursor in the first field") (test: frontend/e2e/reauth-dialog.spec.ts#"focus goes to the top dialog, and Escape closes only that one")
26. `ConfirmDialog` takes an optional `onCloseAutoFocus` and passes it to the dialog content; it renders no `Dialog.Trigger`. Of the 32 `<ConfirmDialog` uses in 23 non-test files, one passes `onCloseAutoFocus` (the icon settings section, which moves focus to Upload icon after a removal and back to Remove icon after Cancel). The Filters dialog on the ticket list is a separate `Dialog.Content` that sets focus back to the Filters button itself on Close, Show results and Escape. (src: frontend/src/components/ui/confirm-dialog.tsx#ConfirmDialog) (src: frontend/src/pages/admin/settings/sections/IconSection.tsx#IconSection) (src: frontend/src/components/ticket/FilterDialog.tsx#FilterDialog) (test: frontend/src/pages/ticket-list-filters.test.tsx#"closing the dialog with %s puts focus back on the Filters button") (test: frontend/src/pages/admin/settings/sections/IconSection.test.tsx#"after a removal focus lands on Upload icon, not on the page body")

   > [!question] The prop comment in `confirm-dialog.tsx` reads: "Called as the dialog closes, before focus goes back to what opened it. preventDefault() stops that, for a caller whose opener is gone by then." The comment above `afterDialog` in `IconSection.tsx` reads: "The dialog has no trigger element of its own, so left alone it would give focus back to nothing. After a removal that is Upload icon; after Cancel it is the Remove icon button that opened it."
27. The mobile drawer is a Radix dialog opened by a button with the accessible name "Open navigation menu". (src: frontend/src/components/Layout.tsx#Layout) (test: frontend/src/components/Layout.ticket-views.test.tsx#"lists the same links as the permanent sidebar, and following one closes the drawer")
28. The sidebar's current link carries `aria-current="page"` for the ticket views, which sit in a `role="group"` labelled by the "Tickets" label. Admin and System are buttons with `aria-expanded` and `aria-controls` pointing at their panels; a closed panel stays in the document, hidden, so `aria-controls` always resolves, and its links are out of the tab order. People, Tickets and Integrations are links inside Admin's panel (after #594), with `aria-current="page"` on the hub's own first address and `"true"` on the hub's other pages. Tab reaches Admin, then the three hub links, then System, and Enter and Space toggle the two buttons. After #594 a hub page also has a `nav` named "<Hub> pages" above its heading whose tabs are links, not `role="tab"`: Tab and Shift+Tab move between them and Enter follows one, the current tab has `aria-current="page"` (`"true"` on a user's page, under Users), and following a tab leaves the focus on the next page's tab bar. The page list behind both the sidebar and the bar is `ADMIN_HUBS` and `SYSTEM_SECTION` in `frontend/src/lib/adminNav.tsx`, so a page cannot be in one and not the other. The bar is `LinkTabs`: it sets `history.state.focusTab` on each tab link, and the bar that mounts with the next page puts the focus on its current tab on arrival only, so a page opened by its address or by another route takes no focus. (spec: DESIGN.md, section "Admin hubs (#594)") (src: frontend/src/lib/adminNav.tsx#ADMIN_HUBS) (src: frontend/src/components/LinkTabs.tsx#LinkTabs) (test: frontend/src/components/LinkTabs.test.tsx#"following a tab focuses the current tab on the next page") (test: frontend/src/components/LinkTabs.test.tsx#"a page opened first, by its address, does not take focus") (test: frontend/src/components/AdminNavSections.test.tsx#"reaches Admin, then the three hub links, then System with Tab, and Enter and Space toggle them") (test: frontend/e2e/admin-hubs.spec.ts#"following a tab with Enter keeps focus on the tab bar, and Tab reaches the next tab") (src: frontend/src/components/Layout.tsx#TicketViewsNav) (src: frontend/src/components/Layout.tsx#AdminSections) (test: frontend/src/components/Layout.ticket-views.test.tsx#"is the %s view when the address names it") (test: frontend/src/components/AdminNavSections.test.tsx#"does not put a closed panel's links in the tab order")
29. Controls that take keyboard focus show a visible indicator: the shared `Button`, `Input` and `Textarea` use `focus-visible:ring-2`; the native `Select` uses an outline, because WebKit drops a box-shadow on a native select (#561); the ticket text's toggles use an outline; the appearance switch uses `has-[:focus-visible]:ring-2`. 19 non-test files in `frontend/src` contain `focus-visible` (counted with `grep -rl focus-visible frontend/src`, dropping names that contain `.test.`). (src: frontend/src/components/ui/button.tsx#buttonVariants) (src: frontend/src/components/ui/select.tsx#Select) (src: frontend/src/components/ui/input.tsx#Input) (test: frontend/e2e/select.spec.ts#"#561: a select focused from the keyboard shows a ring outside its border")
30. On a coarse pointer the row actions are 44 px square (the three drag handles of the category tree, `DRAG_HANDLE`, and the Remove group and Remove assignment buttons among them, pinned at 320 and 375 px by `frontend/e2e/categories-touch-targets.spec.ts`) and the admin toggle, the System heading, the hub links and the ticket view links are at least 44 px high (`pointer-coarse:min-h-11`). The other navigation links compute to 36 px high on a coarse pointer, by the classes (see the touch-size table in [[small-screens]], under Touch sizes after its rule 11). (src: frontend/src/components/admin/touchTargets.ts#TOUCH_SIZE) (src: frontend/src/components/admin/touchTargets.ts#DRAG_HANDLE) (src: frontend/src/components/Layout.tsx#AdminSections) (test: frontend/src/components/Layout.ticket-views.test.tsx#"are at least 44 px tall on a coarse pointer")
31. The page does not read `prefers-reduced-motion`, and has no skip link. A case-insensitive search of `frontend/src`, `frontend/public`, `frontend/index.html` and `frontend/e2e` for `reduced-motion`, `prefers-reduced`, `motion-reduce`, `motion-safe`, `skip to`, `skip link` and `skip-link` finds nothing. The theme change has its own switch-off for one frame (see [[theme-and-no-flash]]). (src: frontend/src/lib/theme.ts#applyTheme)

### Copy-recipient controls

The copy-recipient controls are the newest components in the app. See [[copy-recipients]] for what they do and who may use them; this section is what the code does for keyboard and screen-reader users.

32. The "Copy recipients" chips on the new-ticket form: a `Label` tied to the input, a `ul` of chips, each an `li` with the address and a button named `Remove <address>` (its text is "×"). A help paragraph ("Type an address, then press Enter or comma. Each person is sent the ticket's updates." plus " Up to <max> addresses." when the site config gives a maximum) is linked to the input with `aria-describedby`, as is the "No more than <max> addresses on one ticket." note when it shows. Enter or a comma adds the address (and stops Enter submitting the form), the input losing focus adds it too, and an address already on the list, compared case-insensitively, is not added twice. The input is disabled while the list holds the maximum. (src: frontend/src/components/ticket/CCChips.tsx#CCChips) (test: frontend/src/components/ticket/CCChips.test.tsx#"adds on Enter, refuses a duplicate, and removes by name")
33. When a refused create names `cc[n]`, chip n (and no other) gets `data-invalid="true"` and a danger border, and the message is a `<p role="alert">` that the marked chip's remove button describes with `aria-describedby`, so a screen reader reaches the reason from the chip. (src: frontend/src/components/ticket/CCChips.tsx#CCChips) (test: frontend/src/components/ticket/CCChips.test.tsx#"marksFieldError: the chip the server names is marked, and the others are not")
34. The "Can reply" box is a native checkbox inside its `label`, unticked by default, described by the help text "People without an account can read the conversation. Tick to let them reply and attach files too. Ignored for people who have an account." Only the staff view of the Copied on card shows it, and only with the add form. (src: frontend/src/components/ticket/CanReplyBox.tsx#CanReplyBox) (src: frontend/src/components/ticket/CanReplyBox.tsx#CAN_REPLY_HELP) (test: frontend/src/components/ticket/CanReplyBox.test.tsx#"is unticked by default and says who it applies to") (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"has no Can reply box, and sends an add as exactly {emails}")
35. The Copied on card has three views (staff, requester, copy). In the staff and requester views every Remove button is named for its address (`Remove <address>`, never a bare "Remove"); the requester sees Remove only on the rows the server marks removable, and no account state. A visually hidden `role="status"` paragraph says "Added <address>" or "Removed <address>" after a successful add or remove, without moving focus. A failed add or remove shows a `role="alert"` paragraph in the danger foreground colour (`text-danger-fg`, which holds contrast in dark), and the add input points at it with `aria-describedby`. In the staff and requester views a failed load shows "Could not load who is copied." as an alert. (src: frontend/src/components/ticket/CopiedOnCard.tsx#CopiedOnCard) (src: frontend/src/components/ticket/CopiedOnCard.tsx#CopyRow) (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"names each Remove for its address") (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"announces a successful add and a successful remove") (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"ties an add error to its input") (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"shows errors in the danger foreground colour, which holds contrast in dark mode") (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"offers Remove only on the rows the server marks removable")
36. The relation picker on the requester's ticket list is a `radiogroup` named "Which tickets" whose options ("All", "My requests", "Copied to me") are buttons with `role="radio"` and `aria-checked`. Only the checked option is in the tab order; the arrow keys (Right and Down forward, Left and Up back) move and select, wrapping at the ends, and Home and End go to the first and last option. The checked option is marked by a border and bold text. (src: frontend/src/components/ticket/RelationPicker.tsx#RelationPicker) (test: frontend/src/components/ticket/RelationPicker.test.tsx#"keyboard: arrows, Home and End move the selection and the focus") (test: frontend/src/components/ticket/RelationPicker.test.tsx#"keyboard: the checked option is the only one in the tab order")
37. On the guest link, a copy sees a `section` labelled by its `h2` ("You were copied on this ticket") with the access it has, a "Remove me" button that asks first ("Yes, remove me" or "Keep me copied"), a `role="alert"` line when the removal fails, and a `role="status"` line once removed. A read-only copy gets no reply form. The reply field is named "Add a reply" by a visually hidden label. (src: frontend/src/pages/GuestTicketViewPage.tsx#GuestTicketViewPage) (test: frontend/src/pages/guest-cc-link.test.tsx#"notice: Remove me asks first, then removes the copy and says so") (test: frontend/src/pages/guest-cc-link.test.tsx#"notice: a read-only copy gets no reply box and no attach") (test: frontend/e2e/copy-recipients.spec.ts#"a copy's own link: the notice, a reply by the link, and Remove me asks first")

### The webhook message layout editor

38. The Message layout editor on the webhook form is a `fieldset` with the legend "Message layout", one row per subscribed event showing the event name, a "Default" or "Custom" badge and a button named `Customise <event>` or `Reset to default <event>`. A customised row opens a `group` named `Layout for <event>` holding a checkbox "Subject on the first line" and one checkbox per offered line, each in its own `label`, with two buttons for each line named `Move up <label>` and `Move down <label>`; the buttons are disabled for an unticked line, for the first line's Move up and for the last line's Move down. Every control is a native button or checkbox, so Tab, Space and Enter work, and a failed load of the field list says "The message fields could not be loaded." in text. (src: frontend/src/pages/admin/WebhookLayoutFields.tsx#WebhookLayoutFields) (src: frontend/src/pages/admin/WebhookLayoutFields.tsx#LayoutEditor) (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"is keyboard operable and has no axe violations with an editor open") (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"cannot move the first line up, the last down, or an unticked line")

## Edge cases

1. With both switches on the page (the account page), a failed theme save is announced once, by the labelled switch; the icon switch's text stays in the page for a screen reader to read but is not in a live region. (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"leaves the announcing to the labelled switch when both are on the page")
2. Each contrast pair is tested in dark, and all but four in light. The four (`fg-faint`, `danger-fg` and `success-fg` on `muted`, and `fg-faint` on `selected`) measure 4.39, 4.33, 4.49 and 4.44 in light, just under 4.5:1 (the numbers are from the test's own comment). They are listed in `NOT_IN_LIGHT`, and the colour guard fails a class string that uses them together. (src: frontend/src/test/theme-contrast.test.ts#NOT_IN_LIGHT) (test: frontend/src/test/theme-colours.test.ts#"flags %s")
3. A checked switch option in the icon form is still visible without its colour. (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"marks the checked option by more than a fill: the selected colours and a ring-coloured border")
4. The sidebar and the drawer each have a switch, in two radio groups, so the page holds two groups named "Appearance". (test: frontend/e2e/theme-pages.spec.ts#"has its own working switch, independent of the hidden sidebar one")
5. A text of exactly 50,000 UTF-16 units is not collapsed. (test: frontend/src/components/TicketText.collapse.test.tsx#"a post at the limit is not collapsed")
6. A chip typed twice is added once, and the refused address is cleared from the input, so the next address is typed into an empty field. (test: frontend/src/components/ticket/CCChips.test.tsx#"adds on Enter, refuses a duplicate, and removes by name")
6a. The draft is also cleared after an address is added, so a second address typed straight after the first becomes its own chip. (src: frontend/src/components/ticket/CCChips.tsx#CCChips) (test: frontend/src/pages/new-ticket-cc.test.tsx#"is offered to a requester while copy recipients are on, and sends the addresses")
6b. The comparison ignores letter case. The tests type the same case both times. (src: frontend/src/components/ticket/CCChips.tsx#CCChips)

   > [!question] No test pins this.
7. A comma or leaving the chips input adds the address. A full list disables the input; if a commit runs with a draft while the list is full, the draft is cleared and the note "No more than <max> addresses on one ticket." shows. (src: frontend/src/components/ticket/CCChips.tsx#CCChips)

   > [!question] No test pins this.
8. The relation picker wraps: Right on the last option goes to the first, and Left on the first goes to the last. (src: frontend/src/components/ticket/RelationPicker.tsx#RelationPicker)

   > [!question] No test pins this.
9. When copy recipients are switched off (`canAdd` false), the Copied on card still lists the copies for clearing and shows no add form. (src: frontend/src/components/ticket/CopiedOnCard.tsx#CopiedOnCard) (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"lists the copies for clearing, and offers no add form")
10. With `canAdd` false, a failed removal still shows its error as a `role="alert"` paragraph. (src: frontend/src/components/ticket/CopiedOnCard.tsx#CopiedOnCard)

    > [!question] No test pins this.
11. The mobile drawer has a visually hidden `Dialog.Title`, "Navigation", which gives it its accessible name. (src: frontend/src/components/Layout.tsx#Layout)

    > [!question] No test pins this.
12. In the copy view the Copied on card shows the viewer's own row only, as the sentence "You were copied on this ticket". (src: frontend/src/components/ticket/CopiedOnCard.tsx#CopiedOnCard) (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"has no axe violations as %s") (test: frontend/src/pages/ticket-detail-copy.test.tsx#"gives a read-only copy no reply composer, and says why")
13. In the copy view, when the list holds the viewer's own row, the card also shows the access line and a "Remove me" button, and the button is disabled while the removal is pending. (src: frontend/src/components/ticket/CopiedOnCard.tsx#CopiedOnCard)

    > [!question] No test pins this.

## Flows

```mermaid
flowchart TD
    S[Spec starts: ghd.theme set in localStorage, mocks routed] --> G[page.goto the case URL]
    G --> R[case ready check, then network idle]
    R --> C{html class dark matches the theme?}
    C -- no --> X[case fails before axe runs]
    C -- yes --> A[axe runs the RULES array]
    A --> K[entries in KNOWN are dropped]
    K --> V{any violation left?}
    V -- yes --> F[case fails, violations printed]
    V -- no --> OK[case passes]
```

Caption: how each page case of the browser audit runs, once per theme. (src: frontend/e2e/axe-theme.spec.ts#violationsOn)

## Interfaces

### REST

Not applicable.

### MCP tools

Not applicable.

### UI

The 17 audit cases are: login, signup, guest submit, dashboard, ticket list, ticket detail, new ticket, reports (it waits for the Workload region), the cleanup screen (`/mfa-cleanup`, with a mocked `GET /me` that sets `mfa_cleanup_required` and the reauth methods, which waits for its heading), your account, and the admin pages for general settings, branding, authentication, categories, users, statuses and webhooks. The two narrow cases at 375 pixels are login and ticket list. The audit's own header comment describes the list as every key page; the guest ticket view, the account's passkeys section and the reports page's filters are not in it. (src: frontend/e2e/axe-theme.spec.ts#CASES)

## Configuration

Settings keys: none. Environment variables: none. The audits run against mocked API responses from `frontend/e2e/mock.ts`. See [[env-vars]] and [[end-to-end-and-csp-tests]].

## Events and audit

Not applicable.

## Security notes

Not applicable: accessibility is not a security control. The lint bans in rule 13 are the security part and are described in [[frontend-architecture]].

## Tests that pin it

- `frontend/e2e/axe-theme.spec.ts`: the browser audit, one test per case and theme (38 tests).
- `frontend/e2e/connect.spec.ts`, `frontend/e2e/connected-apps.spec.ts` and `frontend/e2e/reauth-dialog.spec.ts`: three more axe runs at 320 px, each with its own rule list (rule 6).
- `frontend/e2e/theme-pages.spec.ts`: the drawer's own switch, the status colour in both themes, the failed-save message on the account page.
- `frontend/e2e/copy-recipients.spec.ts`: the copy-recipient flows, found through accessible names (the "Can reply" checkbox, `Remove <address>`, the "Copied to me" radio, "Remove me"). It runs no axe.
- `frontend/src/test/theme-contrast.test.ts` and `frontend/src/test/theme-colours.test.ts`: the contrast pairs and the colour guard.
- `frontend/src/components/theme/ThemeSwitch.test.tsx`: the switch's group, keyboard, error and checked-state rules.
- `frontend/src/components/TicketText.test.tsx`, `TicketText.collapse.test.tsx`, `TicketText.xss.test.tsx` and `TicketText.spoofing.test.tsx`: the toggle, the collapse, the links and the code blocks.
- `frontend/src/components/charts/*.test.tsx`: the hidden tables.
- `frontend/src/components/TextLimit.test.tsx`: the counter's announcements.
- `frontend/src/components/ticket/CCChips.test.tsx`, `CanReplyBox.test.tsx`, `CopiedOnCard.views.test.tsx`, `CopiedOnCard.staff.test.tsx` and `RelationPicker.test.tsx`: the copy-recipient controls, including their axe runs.
- `frontend/src/lint-bans.test.ts`: the raw-HTML bans.

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 Not applicable: no routes.
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: no settings or env vars.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 Audit, contrast and component files named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none.
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the audit's rule list and its page cases, the contrast pairs, and the control behaviour the tests pin.

To rebuild: run an axe audit with the 26-rule list in rule 2 on the 17 cases in both themes (and the two narrow cases), failing the case on any violation; write the contrast test over the token table with the pairs in rule 8; add the colour guard of rule 11; use native radio groups for the switch and native controls elsewhere; give every chart a hidden table; name every copy-recipient button for its address; run `axe.run` in the unit tests of the copy-recipient controls. The proof is the tests named above.

## Open questions

The disagreements between code and comments or DESIGN.md are the callouts under rules 2, 6, 18 and 26. The page not reading `prefers-reduced-motion` and having no skip link (rule 31) is stated as a fact; whether either is wanted is not recorded in DESIGN.md's text that was read for this note.

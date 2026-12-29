---
title: Small screens
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - frontend/index.html
  - frontend/playwright.config.ts
  - frontend/src/components/Layout.tsx
  - frontend/src/components/LinkTabs.tsx
  - frontend/src/components/BrandLogo.tsx
  - frontend/src/components/ServerNoticeBar.tsx
  - frontend/src/components/admin/touchTargets.ts
  - frontend/src/lib/adminNav.tsx
  - frontend/e2e/admin-hubs.spec.ts
  - frontend/e2e/categories-touch-targets.spec.ts
  - frontend/src/lib/copyPosition.ts
  - frontend/src/components/theme/ThemeSwitch.tsx
  - frontend/src/components/ticket/FilterDialog.tsx
  - frontend/src/components/ticket/RelationPicker.tsx
  - frontend/src/lib/useMediaQuery.ts
  - frontend/src/pages/TicketListPage.tsx
  - frontend/src/pages/TicketDetailPage.tsx
  - frontend/src/pages/AfterUpgradePage.tsx
  - frontend/src/pages/GuestTicketViewPage.tsx
  - frontend/src/test/setup.ts
  - frontend/e2e/mobile-layout.spec.ts
  - frontend/e2e/after-upgrade.spec.ts
  - frontend/e2e/admin-nav-sections.spec.ts
  - frontend/e2e/ticket-filters.spec.ts
  - frontend/e2e/ticket-views.spec.ts
design_sections:
  - Small screens
  - Phone layout
migrations: []
openapi_tags: []
aliases: [phone layout, drawer, 320px, touch targets, mobile]
---
# Small screens

The help desk is built to be used on a phone by two people: a staff member triaging away from a desk, and a requester filing and following a request. Below the medium breakpoint the sidebar becomes a drawer, the ticket list becomes cards, and the controls grow towards a thumb's size on a touch screen. The admin pages are not redesigned for a phone; they are required only to fit it, with no sideways scroll at 320 pixels. This note covers the breakpoint, the drawer, the touch sizes, the list and detail layouts, the pages outside the shell, the checks that pin them, and the screenshots taken at phone size.

**Spec:** `DESIGN.md`, section "Small screens" and its sub-section "Phone layout" (the settings pages). The rules here are the code's, and the tests that check them. DESIGN.md wins on conflict.

## Scope

In: the breakpoint, the drawer and the top bar, the touch-target classes, the ticket list and detail layouts below the breakpoint, the server warnings bar at phone width, the after-upgrade wizard and the guest ticket page at phone width, the 320-pixel and 390-pixel checks, and the phone screenshots.
Out: the sidebar's contents and the Admin menu's remembered state ([[fe-components]]); the settings pages' own phone layout beyond the rules in "Phone layout" ([[settings-shell-and-drafts]]); the ticket list's filters and views ([[ticket-list-views-and-filters]]); the accessibility checks ([[accessibility]]); what copy recipients are and may do ([[copy-recipients]]); the theme switch's behaviour ([[theme-and-no-flash]]).

See also [[admin-hubs]] for the admin hub links and tab bar.

## Concepts

- **Medium breakpoint (`md`)**: the width at which the permanent sidebar appears. The CSS uses Tailwind's `md:` variant, which is `48rem`: 768 px when the browser's default font size is 16 px. Two places read the width in script, and they write it differently: the shell as `(min-width: 48rem)` and the ticket list as `(min-width: 768px)`. See [[glossary]].
- **Coarse pointer**: a touch screen. Tailwind's `pointer-coarse:` variant applies to it, and the touch sizes in this note use it. The Playwright checks that need it turn it on with `hasTouch: true, isMobile: true`.
- **Drawer**: the navigation panel below `md`, opened from the top bar's button.
- **The phone widths the checks use**: 390 x 844 (the default of `mobile-layout.spec.ts`), 320, 360, 375, 414 and 767 (the last stacked width below `md`).
- **The viewport meta tag**: `frontend/index.html` carries `<meta name="viewport" content="width=device-width, initial-scale=1.0" />`. A rebuild without it would show every page at desktop width on a phone.

## Data

Not applicable: no tables. The screens read the same data as the desktop pages. The state the layout keeps lives in the browser: whether the drawer is open (`Layout`, closed on load), the selected ticket ids and whether the filters are open (`TicketListPage`), and the wizard's step and draft (`AfterUpgradePage`).

## Rules

### The shell

1. The shell is a column `h-dvh` high. At the top is the server warnings bar (administrators only), then a top bar that is `md:hidden`, then a row holding the permanent sidebar and `<main>`. `<main>` is `relative flex-1 overflow-auto` and holds a box `mx-auto max-w-5xl p-4 md:p-6`. The row is `overflow-hidden`, so what overflows inside `<main>` cannot widen the document; that is why the page checks measure `<main>`'s own box. The warnings bar is above that row, so it can widen the document, and its check measures the document (rule 29). (src: frontend/src/components/Layout.tsx#Layout) (test: frontend/e2e/mobile-layout.spec.ts#"shell + pages fit at 390 CSS pixels")
2. The permanent sidebar is `hidden w-60 ... md:flex`: 240 px wide from `md` up, absent below it. (src: frontend/src/components/Layout.tsx#Layout) (spec: DESIGN.md, section "Small screens")
3. The top bar is `h-14 shrink-0` and `md:hidden`. It holds a button labelled "Open navigation menu", `h-10 w-10` (40 px, with no coarse-pointer class), and the site brand: the logo image at `h-7 max-w-[140px]`, or the site name in a `truncate` span with the name in its `title` when there is no logo or the logo fails to load. (src: frontend/src/components/Layout.tsx#Layout) (src: frontend/src/components/BrandLogo.tsx#BrandLogo) (test: frontend/e2e/mobile-layout.spec.ts#"a drawer trigger opens the navigation, and it closes again")
4. The drawer is a Radix dialog, closed on load and opened by the top bar's button. Its overlay is `fixed inset-0 z-40 bg-overlay md:hidden`; its panel is `fixed inset-y-0 left-0 z-50 flex w-72 max-w-[85vw] flex-col bg-card shadow-lg outline-none md:hidden`, so it is 18 rem wide and at most 85% of the viewport. It has a screen-reader-only title, "Navigation", as its accessible name. Escape closes it. (src: frontend/src/components/Layout.tsx#Layout) (test: frontend/e2e/mobile-layout.spec.ts#"a drawer trigger opens the navigation, and it closes again")
5. The permanent sidebar and the drawer render the same `SidebarContent`, so their links cannot drift. Every link in it (the `NavItem` links, the ticket view links and the admin section links) receives `onNavigate`, and in the drawer that closes it. The Sign out button takes no `onNavigate`; it calls the logout request, then loads `/login` as a new page. (src: frontend/src/components/Layout.tsx#SidebarContent) (src: frontend/src/components/Layout.tsx#NavItem) (test: frontend/src/components/Layout.ticket-views.test.tsx#"lists the same links as the permanent sidebar, and following one closes the drawer")
6. Resizing to `md` or wider closes an open drawer. An effect in `Layout` reads `window.matchMedia('(min-width: 48rem)')`, runs the check once when the shell mounts and again on every `change`, and only ever closes the drawer: it never reopens it. (src: frontend/src/components/Layout.tsx#Layout) (test: frontend/e2e/mobile-layout.spec.ts#"resizing past md closes an open drawer instead of leaving it trapped behind the sidebar")
7. The Admin menu's open state (Admin and System) is held in `Layout`, above both copies of the sidebar, and each copy builds its element ids from `useId`. The permanent sidebar and the open drawer are both in the document at phone width, so fixed ids would collide and `aria-controls` would point at the wrong copy. (src: frontend/src/components/Layout.tsx#useAdminNav) (src: frontend/src/components/Layout.tsx#AdminSections)

7a. After #594 a hub page (People, Tickets, Integrations) has a tab bar above its heading, drawn by `Layout`. The bar is a `nav` with `overflow-x-auto` and tabs that do not wrap, so a bar wider than the screen scrolls inside its own row and the page does not scroll sideways; on arrival the current tab is scrolled into view, so Routing is visible when it is open at 320 px. On a coarse pointer each tab is at least 44 px tall and 44 px wide (`pointer-coarse:min-h-11 pointer-coarse:min-w-11`), with its text at the bottom so the border stays on the bar's edge. In the drawer, Admin holds the three hub links (each at least 44 px high on a coarse pointer, and following one closes the drawer) and the System toggle, so moving between the pages of a hub on a phone is done with the bar and does not need the drawer. (spec: DESIGN.md, section "Small screens") (src: frontend/src/components/Layout.tsx#Layout) The bar is drawn by `LinkTabs` and sits inside `<main>`'s box, above the page's own content (`Layout` renders it when `hubOfPath` names a hub for the address); the pages of each hub and of the System section are defined once in `frontend/src/lib/adminNav.tsx`, which the sidebar and the bar both read. (src: frontend/src/components/LinkTabs.tsx#LinkTabs) (src: frontend/src/lib/adminNav.tsx#hubOfPath) (test: frontend/e2e/admin-hubs.spec.ts#"the bar scrolls inside its row, Routing is in view when open, tabs are 44 px") (test: frontend/src/components/LinkTabs.test.tsx#"scrolls the current tab into view on arrival")

### Touch sizes

8. A control's size on a coarse pointer is set by its own `pointer-coarse:` class. The table below lists the controls this note covers, as computed from the classes. Where a test measures a size, it is named; a size marked "computed" is not measured. (src: frontend/src/components/Layout.tsx#NavItem) (src: frontend/src/components/Layout.tsx#AdminSections) (src: frontend/src/components/Layout.tsx#TicketViewsNav) (spec: DESIGN.md, section "Small screens")
9. Row actions that a mouse reveals on hover are always shown on a coarse pointer and are at least 44 px square there: `TOUCH_SIZE` adds `pointer-coarse:min-h-11 pointer-coarse:min-w-11`, and `ROW_BTN` adds `pointer-coarse:opacity-100` as well. On the Categories page the Remove group button uses `TOUCH_SIZE`, Remove assignment uses `ROW_BTN` (so it shows without hover on a touch screen and stays hidden until hover or focus on a mouse), and the three reorder handles of the tree are those of `SortableList` (`TOUCH_SIZE`), given `pointer-coarse:-mx-2` by the page so the 44 px square is pulled 8 px into the row's padding and the name column keeps its width. (src: frontend/src/components/admin/touchTargets.ts#TOUCH_SIZE) (src: frontend/src/components/admin/touchTargets.ts#ROW_BTN) (src: frontend/src/components/admin/touchTargets.ts#DRAG_HANDLE) (test: frontend/src/pages/admin/categories-archive.test.tsx#"every row action is always visible and 44px on a coarse pointer") (test: frontend/e2e/categories-touch-targets.spec.ts#"on a mouse Remove assignment is hidden until the row is hovered or focused")
10. The theme switch in the sidebar footer shares a row with Sign out. Each of its three segments is `h-7 w-7` at rest and `pointer-coarse:h-11 pointer-coarse:w-8` on a touch screen (44 px tall, 32 px wide), so that Sign out still fits beside them; the row wraps if it cannot. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (src: frontend/src/components/Layout.tsx#SidebarContent) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"keeps its segments narrow enough on a coarse pointer for Sign out to share the row")
11. The end-to-end check that every control on a ticket is big enough measures a floor of 24 by 24 px on every `button`, `a[href]`, checkbox (through its label) and `role="button"` on the ticket page at 390 px, once every panel is populated. It does not emulate a touch screen, so it does not measure the 44 px sizes. (test: frontend/e2e/mobile-layout.spec.ts#"ticket detail: every control, once every panel actually renders")

| Control | Classes | Size on a coarse pointer | Pinned by |
|---|---|---|---|
| Open navigation menu button | `h-10 w-10` | 40 px, no coarse class | the 24 px floor of the drawer test |
| Admin toggle, each hub link (People, Tickets, Integrations; #594), the System heading | `pointer-coarse:min-h-11` | at least 44 px | (test: frontend/e2e/admin-nav-sections.spec.ts#"the drawer holds Admin, the three hub links and System, their rows are 44px, and choosing a page closes it") measures height |
| The ticket view links (Assigned to Me and the others) | `pointer-coarse:min-h-11` | at least 44 px | (test: frontend/src/components/Layout.ticket-views.test.tsx#"are at least 44 px tall on a coarse pointer") reads the class |
| `NavItem` in an admin section, Dashboard, Reports, Your account | `py-1 pointer-coarse:py-2` | 36 px, computed | measured only as at least 24 px (a Webhooks link in the drawer) |
| `NavItem` for a requester's Tickets link | `py-2` | 36 px, computed | none |
| Sign out | `h-7 pointer-coarse:h-8` | 32 px, computed | none |
| Theme switch segment | `h-7 w-7 pointer-coarse:h-11 pointer-coarse:w-8` | 44 px by 32 px | reads the class |
| Server warnings bar: Hide | `pointer-coarse:min-h-11 pointer-coarse:min-w-11` | at least 44 px each way | measured in the end-to-end check (rule 29) |
| Server warnings bar: Details | none | its padding only | none |
| Ticket list: the Filters button, the two checkbox labels, the My Group's Tickets choice, the Sort by select and its reverse button, "Clear all" and "Hide filters" | `pointer-coarse:min-h-11`, `pointer-coarse:h-11`, `pointer-coarse:w-11` | 44 px | the My Group's Tickets choice by (test: frontend/src/pages/ticket-list-views.test.tsx#"wraps, and is 44 px tall on a coarse pointer"); the others none |
| Ticket list: Jump to ticket, Previous, Next | no coarse class | not enlarged | none |
| Filters dialog: Close (`h-11 w-11`), Clear all and Show results (`h-11`) | `h-11`, `w-11` | 44 px | the controls inside the dialog are measured by (test: frontend/e2e/ticket-filters.spec.ts#"every control in the dialog is at least 44 px tall") |
| Requester's relation picker buttons | `px-3 py-1.5` | about 34 px, computed (two 6 px paddings, a 20 px line, two 1 px borders), no coarse class | none |
| Copy components: the chips, the Copied on card, the Can reply box | no coarse class in the source | not enlarged | none |

### The ticket list

12. The ticket list renders a table and a list of cards, both in the page, and CSS picks one: the table's box is `hidden ... md:block`, the card list is `md:hidden`. Script does not decide this, so a rebuild must not remove either from the page for a resize to work. Each card is one link to the ticket holding the tracking number, the status chip, the subject (`wrap-anywhere`), a reply match line, the priority badge, the staff badges (reopened and quarantined), the SLA indicator when the SLA column is shown, and, for staff only, "Updated" with the short date. (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (spec: DESIGN.md, section "Small screens") (test: frontend/e2e/mobile-layout.spec.ts#"shell + pages fit at 390 CSS pixels") (test: frontend/src/pages/ticket-list-filters.test.tsx#"a staff card on a phone says when the ticket was last updated; a requester card does not")
13. Bulk selection exists only in the table. The selection column and its checkboxes are in the table, and the bulk bar (the count, "Change status…", Apply, "Clear selection") sits in a wrapper that is `hidden ... md:block`. The page keeps its selected ids in state and nothing clears them when the window narrows. (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (spec: DESIGN.md, section "Small screens") (test: frontend/e2e/mobile-layout.spec.ts#"a selection made at desktop width does not survive into the mobile card view")
14. The filters take one of two forms, chosen in script. The page calls `useMediaQuery('(min-width: 768px)', true)`. When it matches, the filters open as a panel under the toolbar (a section labelled "Filters") and each change applies at once. When it does not, the filters are `FilterDialog`: a full-screen Radix dialog (`fixed inset-0 z-50`), whose changes are held as a draft and applied together by "Show results"; closing it any other way throws the draft away; and focus returns to the Filters button on every close. (src: frontend/src/lib/useMediaQuery.ts#useMediaQuery) (src: frontend/src/components/ticket/FilterDialog.tsx#FilterDialog) (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (test: frontend/src/pages/ticket-list-filters.test.tsx#"opens a full-screen dialog and applies the draft together") (test: frontend/src/pages/ticket-list-filters.test.tsx#"closing the dialog with %s puts focus back on the Filters button") (test: frontend/e2e/ticket-filters.spec.ts#"the filters are a full-screen dialog applied with Show results")
15. `useMediaQuery(query, fallback)` reads `window.matchMedia(query).matches` and subscribes to its `change` event through `useSyncExternalStore`. It answers `fallback` when there is no `window.matchMedia` and for the server snapshot. The list passes `true`, the desktop layout. (src: frontend/src/lib/useMediaQuery.ts#useMediaQuery)
16. Under the unit tests `window.matchMedia` exists, because `src/test/setup.ts` installs a stub that always reports no match. So `useMediaQuery` answers false there, and the list shows the phone form of the filters unless the test stubs `matchMedia` itself. The ticket list tests do, with a function that matches only when the query contains `min-width: 768px`. `Layout` calls `window.matchMedia` without checking that it exists, so every test that mounts `Layout` needs the stub. (src: frontend/src/components/Layout.tsx#Layout) (test: frontend/src/pages/ticket-list-filters.test.tsx#"opens a full-screen dialog and applies the draft together")
17. The toolbar is a flex row with `flex-wrap`. The search box is `relative w-full md:flex-1 md:max-w-lg`: a row of its own below `md`, and from `md` up it shrinks to share the row with the Filters button and, for staff, "Jump to ticket". "Include closed" and "Search replies" are in a `w-full` row of their own at every width. At 390 px the search box is at least 300 px wide. (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (test: frontend/e2e/mobile-layout.spec.ts#"#414: the ticket list toolbar stacks instead of squeezing the search box")
18. The My Group's Tickets choice is a `flex flex-wrap gap-2` group of four buttons, so it wraps at 320 px. (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (test: frontend/e2e/ticket-views.spec.ts#"My Group's Tickets toolbar wraps at 320px without horizontal scroll") (test: frontend/src/pages/ticket-list-views.test.tsx#"wraps, and is 44 px tall on a coarse pointer")
19. A phone has a sort control that the cards lack as headings: a "Sort by" select with a button that reverses the order, shown below `2xl` (`2xl:hidden`). The table's own sort headings stay in the table. (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (test: frontend/e2e/ticket-filters.spec.ts#"results are cards, the sort has a control, and chips wrap")
20. A requester sees a relation picker above the toolbar ("All", "My requests", "Copied to me") only where a copy can reach a ticket: copy recipients are on and the guest position is not Off (`mayAddCopies(site, false)`). In Off the server answers the caller's own tickets for every relation, so the picker would offer a list it cannot show. It is an `inline-flex flex-wrap gap-2` radio group. See [[copy-recipients]] for what each choice lists. (src: frontend/src/components/ticket/RelationPicker.tsx#RelationPicker) (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (src: frontend/src/lib/copyPosition.ts#mayAddCopies)

### The ticket detail

21. Below `md` the header is a column: the title block, then the action buttons on their own row (`flex flex-col gap-4 md:flex-row md:items-start md:justify-between`; the actions are `flex flex-wrap gap-2 md:shrink-0`). From `md` up the actions sit beside the title, at the right. The title block is `min-w-0`. (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage) (spec: DESIGN.md, section "Small screens") (test: frontend/e2e/mobile-layout.spec.ts#"#480: header actions get their own row below md")
22. The tracking number is `whitespace-nowrap` and never breaks inside itself. The meta row (number, "·", "Opened ...", the source channel for staff) is `flex flex-wrap items-center gap-x-2`, so "Opened ..." drops under the number and takes at most two lines (pinned by the describe block whose title begins `#414:` and names "Opened", at 390 and 320 px; its title holds double quotes, which a citation cannot carry). (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage) (test: frontend/e2e/mobile-layout.spec.ts#"#414: the tracking number never breaks inside itself")
23. The body is `grid grid-cols-1 gap-6 md:grid-cols-3`. The main column is `min-w-0 md:col-span-2` and holds the description, the timeline of replies and status changes, and the reply composer. The side column is a stack of cards. Below `md` the cards follow the main column at full width, in the order of the source: assignee and status (staff), custom fields, tags, linked tickets (staff), Copied on, followers (staff), activity (staff), attachments, classification, details. (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage) (spec: DESIGN.md, section "Small screens") (test: frontend/e2e/mobile-layout.spec.ts#"ticket detail")
24. The Copied on card is in the side column, after the linked tickets and before the followers. It is drawn when copy recipients are on, or the viewer is staff, or the viewer is themselves copied. A copy with the read-only tier gets a note in place of the reply composer. See [[copy-recipients]]. (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage) (src: frontend/src/components/ticket/CopiedOnCard.tsx#CopiedOnCard)
25. Text a person wrote wraps at the edge of its box with `overflow-wrap: anywhere` (Tailwind `wrap-anywhere`) down to 320 px; DESIGN.md adds that plain-format text is never cut, rewritten or linkified. The subject heading, the requester line, the status chip's name, the reply author's name and the guest page's subject carry `wrap-anywhere`. (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage) (src: frontend/src/pages/GuestTicketViewPage.tsx#GuestTicketViewPage) (spec: DESIGN.md, section "Small screens") (test: frontend/e2e/mobile-layout.spec.ts#"#426: prose wraps at word boundaries; an unbroken URL still wraps") (test: frontend/e2e/mobile-layout.spec.ts#"#479: long URLs wrap on a phone")
26. Ellipsis is allowed only in compact rows and chips, and only where the full text is still reachable. The code comment above the check says it in full: "Ellipsis is allowed only in compact rows and chips, and only where the full text is still reachable: a title attribute (hover, long-press) and a click through to where it is shown in full. Ticket content itself always wraps." One test finds every `.truncate` element on a ticket page at 1024 px, requires at least four of them, and requires each one's `title` to equal its text. (test: frontend/e2e/mobile-layout.spec.ts#"linked ticket line and the desktop-only truncations") (spec: DESIGN.md, section "Small screens")

### Pages outside the shell and the warnings bar

27. The guest ticket page has no shell and no `<main>`: it is a centred card (`min-h-screen ... p-4`, with a `max-w-2xl w-full` box) whose header row wraps (`flex ... flex-wrap`). Its end-to-end check therefore measures the document's scroll width at 320, 375 and 414 px. (src: frontend/src/pages/GuestTicketViewPage.tsx#GuestTicketViewPage) (test: frontend/e2e/mobile-layout.spec.ts#"#479: long URLs wrap on a phone")
28. The sign-in page fits 320 px with a 300-character site name, whether the name is an unbroken word or a long URL. (spec: DESIGN.md, section "Small screens") (test: frontend/e2e/mobile-layout.spec.ts#"#517 round 4: sign-in page with a long site name")
29. The administrator's server warnings bar is one slim bar above the page. Its section is `min-w-0 max-w-full [overflow-wrap:anywhere]`; its summary line is `truncate`; its list of notices is `max-h-[60dvh] overflow-y-auto`; each notice has a Hide button that is `pointer-coarse:min-h-11 pointer-coarse:min-w-11`. It sits above `<main>`, so its check measures the document and every element's right edge against the viewport, not `<main>`. It is measured collapsed and expanded, at 320 and 375 px, on the dashboard and on an admin page, and its Hide button is measured at 44 px or more on a touch screen. (src: frontend/src/components/ServerNoticeBar.tsx#ServerNoticeBar) (src: frontend/src/components/Layout.tsx#Layout) (spec: DESIGN.md, section "Small screens") (test: frontend/e2e/mobile-layout.spec.ts#"server warnings fit a phone, collapsed and expanded") (test: frontend/e2e/mobile-layout.spec.ts#"375px")
30. The admin pages fit a phone at 320 and 375 px with long data and with short data. The end-to-end check opens 46 entries (each admin page, short-data variants, and expanded rows, open forms and each settings page) at each of the two widths, and fails when `<main>` scrolls sideways, when the document scrolls sideways, or when an element sticks out past `<main>`'s right edge with no `overflow-x: auto` or `scroll` box between it and `<main>`. DESIGN.md says the wide tables sit in `overflow-x-auto` boxes and scroll inside them; the third check is what enforces that. (spec: DESIGN.md, section "Small screens") (spec: DESIGN.md, section "Phone layout") (test: frontend/e2e/mobile-layout.spec.ts#"#522: admin pages fit a phone")
31. The after-upgrade wizard is a page without the shell: a card `w-full max-w-lg` in a box `flex min-h-dvh items-start justify-center p-4`, with the Back, Skip and Next buttons in `flex flex-wrap` rows. It has seven steps, and the last, "Guest file uploads", is part of the wizard only while guest submission or copy-recipients-only guest links are on, so the step count reads "Step 1 of 7" or "Step 1 of 6". Its end-to-end checks run at 320 x 640, measure the document's scroll width and fail if any button, input, select or link lies outside the viewport. (src: frontend/src/pages/AfterUpgradePage.tsx#STEPS) (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (test: frontend/e2e/after-upgrade.spec.ts#"an upgraded install is walked through the wizard once, at 320px") (test: frontend/e2e/after-upgrade.spec.ts#"with guest submission on, the guest uploads step fits at 320px and saves") (test: frontend/e2e/after-upgrade.spec.ts#"with guest submission off there is no guest step, and the wizard says why")

## Edge cases

1. A phone rotated to landscape and back past `md` leaves no drawer open, and the drawer does not reopen on the way back. (test: frontend/e2e/mobile-layout.spec.ts#"resizing past md closes an open drawer instead of leaving it trapped behind the sidebar")
2. A long site name in the drawer brand wraps and does not run off a 320 px screen. (test: frontend/e2e/mobile-layout.spec.ts#"the drawer sidebar brand wraps")
3. A long URL in a reply, a description, a linked ticket, a tag or an author name wraps and does not widen the page. (test: frontend/e2e/mobile-layout.spec.ts#"#479: long URLs wrap on a phone")
4. A truncated text keeps its full text in a `title`. The SAML certificate line carries the whole PEM; the private key line has no `title` on purpose, because its full text is the secret. Touch browsers do not show a `title`, so DESIGN.md says the two ticket rows also open the ticket, where the text wraps in full. (test: frontend/e2e/mobile-layout.spec.ts#"linked ticket line and the desktop-only truncations") (test: frontend/e2e/mobile-layout.spec.ts#"title holds the whole PEM") (test: frontend/e2e/mobile-layout.spec.ts#"the private key line has no title") (spec: DESIGN.md, section "Small screens")
5. A ticket selected at desktop width, then the window narrowed: the bulk bar disappears and the page does not overflow. (test: frontend/e2e/mobile-layout.spec.ts#"a selection made at desktop width does not survive into the mobile card view")
6. The window narrowed and widened again: the selected ids are still in the page's state, so the code shows the bulk bar again with the same count, unless something else has cleared the selection. (src: frontend/src/pages/TicketListPage.tsx#TicketListPage)
   > [!question] No test pins this.
7. The copy pieces on the list and the detail page (the relation picker, the Copied on card, the chips and the Can reply box) have no phone-width check. `copy-recipients.spec.ts` sets no viewport, so it runs at the Desktop Chrome and Desktop Safari defaults. The only phone-width test that reaches a copy screen is the after-upgrade wizard's copy step (rule 31). (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage) (src: frontend/src/components/ticket/RelationPicker.tsx#RelationPicker)
   > [!question] No test pins this.
8. A tracking number in a column narrower than itself does not break: the computed `white-space` is `nowrap`, from 320 px up to the last stacked width, 767 px. (test: frontend/e2e/mobile-layout.spec.ts#"#480: header actions get their own row below md")
9. A wizard started with guest submission off drops the guest step and says why on the last step. (test: frontend/e2e/after-upgrade.spec.ts#"with guest submission off there is no guest step, and the wizard says why")
10. On a touch screen the row actions on the admin Categories page are visible without hover. (test: frontend/src/pages/admin/categories-archive.test.tsx#"every row action is always visible and 44px on a coarse pointer")

## Flows

```mermaid
flowchart LR
    W[viewport width] --> C{CSS: at least 48rem?}
    C -- yes --> S[permanent sidebar, table, bulk bar]
    C -- no --> T[top bar button, drawer, one card per ticket]
    W --> J{script: at least 768px?}
    J -- yes --> P[filters as a panel, applied at once]
    J -- no --> D[filters as a full-screen dialog, applied by Show results]
    W --> R{script: at least 48rem?}
    R -- yes --> X[an open drawer is closed]
    T --> L[link followed: drawer closes]
```

Caption: what changes at the breakpoint, and which part is decided by CSS and which by script. (src: frontend/src/components/Layout.tsx#Layout) (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (src: frontend/src/lib/useMediaQuery.ts#useMediaQuery)

## Interfaces

### REST

Not applicable: the layout reads no endpoint that the desktop layout does not. The pages it draws are in [[fe-pages]].

### MCP tools

Not applicable.

### UI

- `frontend/src/components/Layout.tsx#Layout`: the shell, the top bar and the drawer.
- `frontend/src/components/Layout.tsx#SidebarContent`: the sidebar that both forms share.
- `frontend/src/components/admin/touchTargets.ts`: the touch-size classes.
- `frontend/src/pages/TicketListPage.tsx#TicketListPage` and `frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage`: the list and detail layouts.
- `frontend/src/components/ticket/FilterDialog.tsx#FilterDialog`: the phone's filters.
- `frontend/src/components/ServerNoticeBar.tsx#ServerNoticeBar`: the warnings bar.
- `frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage` and `frontend/src/pages/GuestTicketViewPage.tsx#GuestTicketViewPage`: the two pages outside the shell that have their own phone checks.

The phone screenshots below are the 11 files in `assets/screenshots/` whose names contain `mobile`, in the order of the screens they show. The first four show the drawer, the list, the detail and the filters. The other seven show the setup, sign-up, new-ticket, categories, search, dashboard and followers screens on a phone. They were captured at `886631b18f9b`, which is before copy recipients (#737) and group archiving (#748) were merged. Since then the ticket detail page has gained the Copied on card for staff (rule 24) and the requester's ticket list has gained the relation picker (rule 20), so the detail picture does not show the card.

![Navigation drawer on a phone, opened from the top bar, over the dashboard](../assets/screenshots/25-mobile-nav-drawer.png)

*Screen: navigation drawer on a phone, signed in as Jordan Blake (staff), main seed. Shot 25-mobile-nav-drawer.png, captured at 7ca7e671078d.*

![Ticket list on a phone, the search view, as one card per ticket](../assets/screenshots/23-mobile-ticket-list.png)

*Screen: ticket list on a phone, search view, signed in as Jordan Blake (staff), main seed. Shot 23-mobile-ticket-list.png, captured at 7ca7e671078d.*

![Ticket detail on a phone, the header with its action buttons on their own row](../assets/screenshots/24-mobile-ticket-detail.png)

*Screen: ticket detail on a phone, signed in as Jordan Blake (staff), main seed. Shot 24-mobile-ticket-detail.png, captured at 7ca7e671078d.*

![Ticket filters on a phone, opened from the ticket list in the search view](../assets/screenshots/46-mobile-ticket-filters.png)

*Screen: ticket filters on a phone, signed in as Jordan Blake (staff), extras seed. Shot 46-mobile-ticket-filters.png, captured at 7ca7e671078d.*

![First-run setup on a phone: the administrator's full name and email filled in, the password fields, the first category and the Create admin account button](../assets/screenshots/15-setup-mobile.png)

*Screen: first-run setup on a phone, signed out, empty instance. Shot 15-setup-mobile.png, captured at 7ca7e671078d.*

![Finish creating an account on a phone: the email and display name of the person signing up, the password fields and the Create account button](../assets/screenshots/21-verify-email-mobile.png)

*Screen: finish creating an account on a phone, signed out, main seed. Shot 21-verify-email-mobile.png, captured at 7ca7e671078d.*

![New ticket form on a phone: subject, description editor, category, type, attachments and the submit and cancel buttons](../assets/screenshots/26-mobile-new-ticket.png)

*Screen: new ticket on a phone, signed in as Morgan Diaz (user), main seed. Shot 26-mobile-new-ticket.png, captured at 7ca7e671078d.*

![Categories page on a phone: six categories, each with an edit, archive and delete control, and Desk phones marked Archived](../assets/screenshots/33-admin-categories-archive-mobile.png)

*Screen: categories with an archived category on a phone, signed in as Alex Rivera (admin), extras seed. Shot 33-admin-categories-archive-mobile.png, captured at 7ca7e671078d.*

![Ticket search on a phone for the word fuser: two reply matches shown as cards, with the word highlighted in each excerpt](../assets/screenshots/47-mobile-ticket-reply-match.png)

*Screen: ticket search on a phone with reply matches, signed in as Jordan Blake (staff), extras seed. Shot 47-mobile-ticket-reply-match.png, captured at 7ca7e671078d.*

![Dashboard on a phone: the queue counts, the counts by status and the Needs attention list](../assets/screenshots/51-mobile-dashboard.png)

*Screen: dashboard on a phone, signed in as Jordan Blake (staff), extras seed. Shot 51-mobile-dashboard.png, captured at 7ca7e671078d.*

![Ticket followers, activity and classification panels on a phone, with Jordan Blake and Alex Rivera listed as followers](../assets/screenshots/53-ticket-followers-mobile.png)

*Screen: ticket followers on a phone, signed in as Jordan Blake (staff), extras seed. Shot 53-ticket-followers-mobile.png, captured at 7ca7e671078d.*

## Configuration

Settings keys: none. Environment variables: none. The breakpoint is a fixed value in code, not a setting. The end-to-end run reads `PW_PORT` (the preview server's port, default 5183), `PW_DEV` and `PW_REUSE`. (src: frontend/playwright.config.ts#port)

## Events and audit

Not applicable: no events or audit entries.

## Security notes

Not applicable: the phone layout reads no endpoint that the desktop layout does not, so it adds no data to what a viewer may see. The security of that data is in [[ticket-lifecycle]] and [[requester-view-and-visibility]]. One layout rule has a security reason: the SAML private key line has no `title`, so that the secret is not placed in an attribute (edge case 4).

## Tests that pin it

- `frontend/e2e/mobile-layout.spec.ts`: the 390 px page checks, the drawer, the 24 px floor, the long text, the 320 px checks, the admin pages and the warnings bar. It has 44 `test(` call sites in 21 `test.describe` blocks (counted by script). The loops expand them: `#479` runs five tests at three widths, `#522` runs 46 admin entries at two widths (92 tests), `#480` runs five widths and two more, and so on. Adding up every loop by hand from the source gives 170 tests per browser project. `playwright.config.ts` runs this spec in two projects, `chromium` (Desktop Chrome) and `webkit` (Desktop Safari), so a full run executes it 340 times. The 170 is a hand count; `npx playwright test --list` is the authoritative one.
- `frontend/e2e/after-upgrade.spec.ts`: the wizard at 320 px (three tests).
- `frontend/e2e/admin-nav-sections.spec.ts` (the describe "on a phone"), `frontend/e2e/ticket-filters.spec.ts` (the describes "phone, 390x844" and "nothing scrolls sideways at 320 px") and `frontend/e2e/ticket-views.spec.ts`: the drawer's Admin item (the hub links, then System), the filters dialog and the cards, and the drawer's views at 320 px.
- Twenty-five spec files other than `mobile-layout.spec.ts` set a phone-width viewport (320 to 390 px) for their own screens: `admin-hubs`, `admin-nav-sections`, `after-upgrade`, `axe-theme`, `branding-icon`, `categories-archive`, `categories-touch-targets`, `connect`, `connected-apps`, `cti-choice`, `cti-description`, `custom-fields`, `dashboard`, `email-templates`, `guest-attach`, `lazy-layout`, `markdown`, `reauth-dialog`, `reports`, `saml-server-problem`, `saml-settings`, `theme-pages`, `ticket-filters`, `ticket-followers` and `ticket-views`. The four named above (`after-upgrade`, `admin-nav-sections`, `ticket-filters` and `ticket-views`) are among them. What each asserts belongs to the note for its screen.
- `frontend/src/components/Layout.ticket-views.test.tsx`: the drawer's links and the ticket view links' coarse class. `frontend/src/components/theme/ThemeSwitch.test.tsx`: the switch's coarse-pointer sizes. `frontend/src/pages/ticket-list-filters.test.tsx` and `frontend/src/pages/ticket-list-views.test.tsx`: the phone form of the filters and the My Group's Tickets choice. `frontend/src/pages/admin/categories-archive.test.tsx`: the row actions on a touch screen.

jsdom computes no layout and applies no media queries, so the unit tests read class names and stub `matchMedia`; the sizes and the overflow are measured only in the Playwright specs.

No unit test pins the drawer's open and closed state beyond the one that follows a link; the end-to-end tests are the check.

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 Not applicable: no routes of its own.
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: no settings or env vars.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 Layout, touch helper and pages named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none.
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the breakpoint, the drawer, the touch sizes, the list and detail layouts, the pages outside the shell, the 320 px and 390 px checks, and the phone screenshots.

To rebuild:

1. Put the viewport meta tag in the page (`width=device-width, initial-scale=1.0`).
2. Build one `SidebarContent` and render it twice: in a permanent `aside` that is `hidden md:flex` and `w-60`, and in a Radix dialog that is `md:hidden`, `w-72 max-w-[85vw]`, with a screen-reader title. Hold the Admin menu's state above both copies and make element ids with `useId`.
3. Add a top bar (`h-14 md:hidden`) with a button labelled "Open navigation menu", and a media-query effect on `(min-width: 48rem)` that closes the drawer.
4. Put the pages in `<main class="relative flex-1 overflow-auto">` inside an `overflow-hidden` row, with `p-4 md:p-6`.
5. Render both the table (`hidden md:block`) and the cards (`md:hidden`) in the ticket list; keep the bulk bar and the selection column in the table's side of the split. Choose the filters' panel or dialog with `useMediaQuery('(min-width: 768px)', true)`.
6. Add the `pointer-coarse:` sizes in the table after rule 11, and the row-action helper from `touchTargets.ts`.
7. Stack the ticket header below `md`, keep the tracking number `whitespace-nowrap`, and use `wrap-anywhere` on every person's text.
8. Stub `matchMedia` in the unit test setup, and write the Playwright checks named in "Tests that pin it", with the Chromium and WebKit projects.

## Open questions

> [!question] DESIGN.md and the code differ in what they say about the height of the ordinary sidebar links on a coarse pointer. DESIGN.md, section "Sidebar", says: "The link rows are not made any denser. A finger needs their height, and so does the 44 px coarse-pointer rule." Section "The switch" says: "Targets are 28 px (44 px on a coarse pointer, as elsewhere in the sidebar)." Section "Phone layout" says: "Below `md` the System links are in the navigation drawer, which is the same `SidebarContent`. They are full height on a coarse pointer and close the drawer when followed." Section "Ticket list views" says: "The views are in the navigation drawer below `md`, the same `SidebarContent` as the desktop sidebar, so the two cannot drift; each link is at least 44 px tall on a coarse pointer and closes the drawer when followed." The code gives the ticket view links `pointer-coarse:min-h-11` (44 px) and the admin toggle and section headings `pointer-coarse:min-h-11`, but `NavItem` is `dense ? 'py-1 pointer-coarse:py-2' : 'py-2'`, which computes to 36 px on a coarse pointer (8 px of padding above and below a 20 px line), and the drawer test that measures one of those links (Webhooks) requires only at least 24 px. The code comment on `dense` says: "The links inside an Admin section: a little shorter, so a nine-link section (System, #674) and the Admin headings still fit a laptop screen. Back to full height for a finger. At 768 and at 800 pixels high System's nine links can still run past the bottom of the nav; the nav then scrolls, and NavItem brings the current link into view (admin-nav-sections.spec.ts)." The note records both sides and decides nothing (rule 8).

> [!question] The comment above the "Sort by" select in `TicketListPage` says: "Created and Updated headings appear from xl and 2xl, where the table has room for them, and below md it is cards with no headings to click. This reaches every column in between." The code gives both the Created and the Updated heading `className="hidden xl:table-cell"`, and the "Sort by" wrapper `className="flex items-center gap-2 2xl:hidden"`. The comment names two breakpoints for two headings; the code uses `xl` for both headings and `2xl` only for hiding the select (rule 19).

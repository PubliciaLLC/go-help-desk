---
title: Small screens
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - frontend/src/components/Layout.tsx
  - frontend/src/components/admin/touchTargets.ts
  - frontend/src/lib/useMediaQuery.ts
  - frontend/src/pages/TicketListPage.tsx
  - frontend/src/pages/TicketDetailPage.tsx
  - frontend/e2e/mobile-layout.spec.ts
  - frontend/e2e/after-upgrade.spec.ts
  - frontend/src/index.css
design_sections:
  - Small screens
  - Phone layout
migrations: []
openapi_tags: []
aliases: [phone layout, drawer, 320px, touch targets, mobile]
---
# Small screens

The help desk is built to be used on a phone by two people: a staff member triaging away from a desk, and a requester filing and following a request. Below the medium breakpoint the sidebar becomes a drawer, the ticket list becomes cards, and the controls grow to a thumb's size on a touch screen. The admin pages are not redesigned for a phone; they are required only to fit it, with no sideways scroll at 320 pixels. This note covers the breakpoint, the drawer, the touch sizes, the list and detail layouts, the checks that pin them, and the screenshots taken at phone size.

**Spec:** `DESIGN.md`, section "Small screens" and its sub-section "Phone layout" (the settings pages). The rules here are the code's, and the tests that check them. DESIGN.md wins on conflict.

## Scope

In: the breakpoint, the drawer and the top bar, the touch-target classes, the ticket list and detail layouts below the breakpoint, the 320-pixel and 390-pixel checks, and the phone screenshots.
Out: the sidebar's contents ([[fe-components]]); the settings pages' own phone layout beyond the rules in "Phone layout" ([[settings-shell-and-drafts]]); the ticket list's filters ([[ticket-list-views-and-filters]]); the accessibility checks ([[accessibility]]).

## Concepts

- **Medium breakpoint (`md`)**: the width at which the permanent sidebar appears. The page uses `48rem`, which is 768 px at the default root size. See [[glossary]].
- **Coarse pointer**: a touch screen. Tailwind's `pointer-coarse:` variant applies to it, and the touch sizes in this note use it.
- **Drawer**: the navigation panel below `md`, opened from the top bar's button.

## Data

Not applicable: no tables. The screens read the same data as the desktop pages.

## Rules

1. The sidebar is permanent from `md` up (`48rem`, 768 px). Below it the same sidebar content is shown inside a drawer, and the top bar holds the button that opens it. (src: frontend/src/components/Layout.tsx#Layout) (src: frontend/src/components/Layout.tsx#SidebarContent)
2. The drawer's panel is 18rem wide (`w-72`) and at most 85% of the viewport wide, and it covers the page with an overlay. (src: frontend/src/components/Layout.tsx#Layout)
3. The drawer's top bar button is labelled "Open navigation menu". (src: frontend/src/components/Layout.tsx#Layout)
4. A link in the drawer closes the drawer when it is followed. The same sidebar links are used in the drawer and the permanent sidebar, so the two cannot drift apart. (src: frontend/src/components/Layout.tsx#NavItem) (src: frontend/src/components/Layout.tsx#SidebarContent) (test: frontend/e2e/mobile-layout.spec.ts#"a drawer trigger opens the navigation, and it closes again")
5. Resizing past `md` with the drawer open closes the drawer, so it does not stay open behind the permanent sidebar. (src: frontend/src/components/Layout.tsx#Layout) (test: frontend/e2e/mobile-layout.spec.ts#"resizing past md closes an open drawer instead of leaving it trapped behind the sidebar")
6. On a coarse pointer, the admin section buttons and the ticket view links are at least 44 px tall (`pointer-coarse:min-h-11`). The other navigation links (`NavItem`) get `pointer-coarse:py-2`, which, with `py-2` or `py-1` at rest, gives 8 px of padding above and below a 20 px text line: 36 px in total, by computing the classes. It is not measured. (src: frontend/src/components/Layout.tsx#NavItem) (src: frontend/src/components/Layout.tsx#AdminSections)
7. Row actions that are hidden with a mouse are always shown on a coarse pointer, and are 44 px square there. (src: frontend/src/components/admin/touchTargets.ts#TOUCH_SIZE) (src: frontend/src/components/admin/touchTargets.ts#ROW_BTN)
8. The theme switch in the sidebar is 44 px tall on a coarse pointer, and its three segments are 32 px wide, so the sign-out button shares the row. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"keeps its segments narrow enough on a coarse pointer for Sign out to share the row")
9. The ticket list is a table at `md` and up, and one card per ticket below it. The bulk-action bar and the row checkboxes exist only at `md` and up. (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (test: frontend/e2e/mobile-layout.spec.ts#"a selection made at desktop width does not survive into the mobile card view")
10. The ticket list reads the width with `matchMedia('(min-width: 768px)')` and defaults to wide when there is no `matchMedia`. (src: frontend/src/lib/useMediaQuery.ts#useMediaQuery) (src: frontend/src/pages/TicketListPage.tsx#TicketListPage)
11. The shell and the dashboard, ticket list, ticket detail and new-ticket pages fit a 390 CSS-pixel phone with no sideways scroll. (test: frontend/e2e/mobile-layout.spec.ts#"dashboard") (test: frontend/e2e/mobile-layout.spec.ts#"ticket detail")
12. The ticket list's toolbar stacks below `md`, so the search box has its own row. The e2e check for this is generated per control set and width (its describe is `#414: the ticket list toolbar stacks instead of squeezing the search box`). (src: frontend/src/pages/TicketListPage.tsx#TicketListPage)
13. On a ticket, the header's action buttons sit on their own row below `md`. The e2e check is generated per width (describe `#480: header actions get their own row below md`). (src: frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage)
14. Long text wraps at any width down to 320 px, and a tracking number never breaks inside itself. (test: frontend/e2e/mobile-layout.spec.ts#"ticket detail header")
15. The admin pages fit a phone at 320 and 375 px. The end-to-end check, generated per page and width (describe `#522: admin pages fit a phone`), opens each admin page with long and short data and fails when the page or `main` scrolls sideways. (spec: DESIGN.md, section "Small screens") (test: frontend/e2e/mobile-layout.spec.ts#"admin audit page: a diff value with a long URL and a long word")
16. The administrator's server warnings bar fits a phone collapsed and expanded, and its Hide button is a touch-sized target. The touch check is the test named `375px` in the describe `server warnings: Hide is a thumb-sized target on a touch screen`. (test: frontend/e2e/mobile-layout.spec.ts#"375px")
17. The after-upgrade wizard fits a 320 px phone, and each step is usable there. (test: frontend/e2e/after-upgrade.spec.ts#"an upgraded install is walked through the wizard once, at 320px")
18. Bulk ticket selection exists only at `md` and up. (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (test: frontend/e2e/mobile-layout.spec.ts#"a selection made at desktop width does not survive into the mobile card view")
19. Ticket text wraps at the edge of its box with `overflow-wrap: anywhere` (Tailwind `wrap-anywhere`), down to 320 px. The e2e checks are generated per control and width (describe `#426: prose wraps at word boundaries; an unbroken URL still wraps`). (spec: DESIGN.md, section "Small screens")

## Edge cases

1. A phone rotated to landscape and back past `md` leaves no drawer open. (test: frontend/e2e/mobile-layout.spec.ts#"resizing past md closes an open drawer instead of leaving it trapped behind the sidebar")
2. A long site name in the drawer brand wraps. (test: frontend/e2e/mobile-layout.spec.ts#"the drawer sidebar brand wraps")
3. A long URL in a reply wraps and does not widen the page. The e2e checks are generated per page and width (describe `#479: long URLs wrap on a phone`). (spec: DESIGN.md, section "Small screens")
4. A truncated text keeps its full text in a `title` on desktop. Touch browsers do not show a `title`, so the ticket rows open the ticket instead. (test: frontend/e2e/mobile-layout.spec.ts#"linked ticket line and the desktop-only truncations")

## Flows

```mermaid
flowchart LR
    W[viewport width] --> Q{at least 48rem?}
    Q -- yes --> S[permanent sidebar, table, bulk bar]
    Q -- no --> T[top bar button]
    T --> D[drawer with the same sidebar]
    D -->|link followed| C[drawer closes]
    D -->|resize past md| C
    Q -- no --> K[ticket list: one card per ticket]
```

Caption: what changes at the breakpoint, and how the drawer closes. (src: frontend/src/components/Layout.tsx#Layout) (src: frontend/src/pages/TicketListPage.tsx#TicketListPage)

## Interfaces

### REST

Not applicable: the layout reads no endpoint of its own. The pages it draws are in [[fe-pages]].

### MCP tools

Not applicable.

### UI

- `frontend/src/components/Layout.tsx#Layout`: the shell, the top bar and the drawer.
- `frontend/src/components/Layout.tsx#SidebarContent`: the sidebar that both forms share.
- `frontend/src/components/admin/touchTargets.ts`: the touch-size classes.
- `frontend/src/pages/TicketListPage.tsx#TicketListPage` and `frontend/src/pages/TicketDetailPage.tsx#TicketDetailPage`: the list and detail layouts.

The phone screenshots below are the 11 files in `assets/screenshots/` whose names contain `mobile`, in the order of the screens they show. The first four show the drawer, the list, the detail and the filters. The other seven show the setup, sign-up, new-ticket, categories, search, dashboard and followers screens on a phone.

![Navigation drawer on a phone, opened from the top bar, over the dashboard](../assets/screenshots/25-mobile-nav-drawer.png)

*Screen: navigation drawer on a phone, signed in as Jordan Blake (staff), main seed. Shot 25-mobile-nav-drawer.png, captured at 886631b18f9b.*

![Ticket list on a phone, the search view, as one card per ticket](../assets/screenshots/23-mobile-ticket-list.png)

*Screen: ticket list on a phone, search view, signed in as Jordan Blake (staff), main seed. Shot 23-mobile-ticket-list.png, captured at 886631b18f9b.*

![Ticket detail on a phone, the header with its action buttons on their own row](../assets/screenshots/24-mobile-ticket-detail.png)

*Screen: ticket detail on a phone, signed in as Jordan Blake (staff), main seed. Shot 24-mobile-ticket-detail.png, captured at 886631b18f9b.*

![Ticket filters on a phone, opened from the ticket list in the search view](../assets/screenshots/46-mobile-ticket-filters.png)

*Screen: ticket filters on a phone, signed in as Jordan Blake (staff), extras seed. Shot 46-mobile-ticket-filters.png, captured at 886631b18f9b.*

![First-run setup on a phone: the administrator's full name and email filled in, the password fields, the first category and the Create admin account button](../assets/screenshots/15-setup-mobile.png)

*Screen: first-run setup on a phone, signed out, empty instance. Shot 15-setup-mobile.png, captured at 886631b18f9b.*

![Finish creating an account on a phone: the email and display name of the person signing up, the password fields and the Create account button](../assets/screenshots/21-verify-email-mobile.png)

*Screen: finish creating an account on a phone, signed out, main seed. Shot 21-verify-email-mobile.png, captured at 886631b18f9b.*

![New ticket form on a phone: subject, description editor, category, type, attachments and the submit and cancel buttons](../assets/screenshots/26-mobile-new-ticket.png)

*Screen: new ticket on a phone, signed in as Morgan Diaz (user), main seed. Shot 26-mobile-new-ticket.png, captured at 886631b18f9b.*

![Categories page on a phone: six categories, each with an edit, archive and delete control, and Desk phones marked Archived](../assets/screenshots/33-admin-categories-archive-mobile.png)

*Screen: categories with an archived category on a phone, signed in as Alex Rivera (admin), extras seed. Shot 33-admin-categories-archive-mobile.png, captured at 886631b18f9b.*

![Ticket search on a phone for the word fuser: two reply matches shown as cards, with the word highlighted in each excerpt](../assets/screenshots/47-mobile-ticket-reply-match.png)

*Screen: ticket search on a phone with reply matches, signed in as Jordan Blake (staff), extras seed. Shot 47-mobile-ticket-reply-match.png, captured at 886631b18f9b.*

![Dashboard on a phone: the queue counts, the counts by status and the Needs attention list](../assets/screenshots/51-mobile-dashboard.png)

*Screen: dashboard on a phone, signed in as Jordan Blake (staff), extras seed. Shot 51-mobile-dashboard.png, captured at 886631b18f9b.*

![Ticket followers, activity and classification panels on a phone, with Jordan Blake and Alex Rivera listed as followers](../assets/screenshots/53-ticket-followers-mobile.png)

*Screen: ticket followers on a phone, signed in as Jordan Blake (staff), extras seed. Shot 53-ticket-followers-mobile.png, captured at 886631b18f9b.*

## Configuration

Settings keys: none. Environment variables: none. The breakpoint is a fixed value in code, not a setting.

## Events and audit

Not applicable: no events or audit entries.

## Security notes

Not applicable: the layout shows the same data as the desktop pages, and the security of that data is in [[ticket-lifecycle]] and [[requester-view-and-visibility]].

## Tests that pin it

- `frontend/e2e/mobile-layout.spec.ts`: the 390 px page checks, the drawer, the touch targets, the long text, the 320 px checks, the admin pages and the warnings bar. Its test titles are named in the rules above.
- `frontend/e2e/after-upgrade.spec.ts`: the wizard at 320 px.
- `frontend/src/components/theme/ThemeSwitch.test.tsx`: the switch's coarse-pointer sizes.

No unit test pins the drawer's open and closed state; the e2e tests are the check.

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
- [x] Feature-specific: the breakpoint, the drawer, the touch sizes, the 320 px and 390 px checks, and the phone screenshots.

To rebuild: use one sidebar component in two places (a permanent column from `md` and a drawer below), a top bar with a 40-pixel button below `md`, cards for the list below `md`, and the touch-size classes from rule 7. The checks are the e2e tests named above.

## Open questions

> [!question] DESIGN.md, section "Ticket list views" (the paragraph "Small screens."), says each ticket view link is at least 44 px tall on a coarse pointer, and the code agrees (`pointer-coarse:min-h-11`). For the other sidebar links DESIGN.md gives no figure of their own, but it treats 44 px on a coarse pointer as the sidebar's rule: section "The switch" says the switch's targets are "44 px on a coarse pointer, as elsewhere in the sidebar", section "Sidebar" names "the 44 px coarse-pointer rule" as a reason not to make the link rows denser, and section "Phone layout" says the System links "are full height on a coarse pointer". The code and DESIGN.md therefore differ for those links. By computing the classes, the ordinary drawer links (`NavItem`, the Dashboard, Tickets, Reports and admin links) are 36 px on a coarse pointer, and only the admin section buttons and the ticket view links reach 44 px (rule 6). No test measures a navigation link. The drawer's own button that opens the menu is `h-10 w-10` (40 px) with no coarse-pointer size. Which is meant is for the owner to say.

> [!question] This note shows all 11 mobile screenshots. The writing rule in [[conventions#Screenshots]] is at most four per note, and that rule is not checked; the seven extra shots (`15-setup-mobile`, `21-verify-email-mobile`, `26-mobile-new-ticket`, `33-admin-categories-archive-mobile`, `47-mobile-ticket-reply-match`, `51-mobile-dashboard`, `53-ticket-followers-mobile`) sit here because the handbook brief asks for every phone shot to be referenced from this note. Whether each one moves to the note that owns its screen is for the owner to decide.

> [!question] The screenshots in `docs/handbook/assets/screenshots/` were taken at product commit `4109143aecad` (the first twelve characters of the sha in `capture.txt`). That commit is an ancestor of the pinned `e732b69b`, so the pictures may show an earlier screen than this note describes. The checker's staleness warning covers UI changes since the capture.

> [!question] DESIGN.md says the view links close the drawer when followed (section "Ticket list views") and that the ticket list is "one card per ticket" below `md` (section "Small screens"). The code matches both. No unit test pins the card layout; the e2e test "a selection made at desktop width does not survive into the mobile card view" is the only check of it.

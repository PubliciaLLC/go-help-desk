---
title: Admin hubs
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - frontend/src/lib/adminNav.tsx
  - frontend/src/components/Layout.tsx
  - frontend/src/components/LinkTabs.tsx
  - frontend/src/pages/admin/settings/SettingsTabs.tsx
design_sections:
  - "Admin hubs (#594)"
migrations: []
openapi_tags: []
aliases: [hubs, hub tabs, People Tickets Integrations, adminNav, LinkTabs, admin sidebar]
---
# Admin hubs

The administrator's pages are grouped into three hubs, People, Tickets and Integrations. A hub has no address of its own. Each page of a hub shows the hub's tabs above its own heading, and the sidebar holds one link per hub instead of one long list of pages. A fourth group, System, is not a hub: its pages keep one sidebar link each. The whole structure is data in one module that both the sidebar and the tab bar read, so a page cannot be in one and missing from the other (#594).

**Spec:** `DESIGN.md`, section "Admin hubs (#594)". This note states what the code does so a team can rebuild the sidebar and the tab bar. DESIGN.md wins on conflict. The sidebar as a whole (Dashboard, Tickets views, Reports, the footer) is in [[fe-components]]; the settings pages under System and their own tabs are in [[settings-shell-and-drafts]].

## Scope

In: the hub data module; the sidebar's Admin item (hub links and the System section) and the state it remembers; the tab bar component and its focus rule; where the bar is drawn; which paths belong to a hub; the routes and the guard; the phone layout and the accessibility of the bar and of the hub links; the tests.

Out: the contents of any admin page; the System settings pages ([[settings-shell-and-drafts]]); the rest of the sidebar and the drawer ([[fe-components]], [[small-screens]]); the route table as a whole ([[routing-and-guards]]); the server's authorisation of the admin routes ([[route-map]]).

## Concepts

- **Hub**: a group of admin pages whose pages are tabs on each of its own pages. Three exist: People, Tickets and Integrations. A hub is not a route. (src: frontend/src/lib/adminNav.tsx#AdminHub)
- **Tab**: one page of a hub, drawn as a link in the bar. (src: frontend/src/components/LinkTabs.tsx#LinkTab)
- **System section**: the one non-hub group in the Admin item, nine links, collapsible. (src: frontend/src/lib/adminNav.tsx#SYSTEM_SECTION)
- **Current set**: the hub's pages as a whole. A hub link and a tab mark the set as current with `aria-current="true"` when the page is below one of the hub's addresses (a user's page), and the page itself with `aria-current="page"`.
- **Remembered state**: what the visitor last left open in the Admin menu, kept in the browser. (src: frontend/src/components/Layout.tsx#ADMIN_NAV_KEY)

## Data

The note holds no database table and calls no route of its own. The structure is two constants in `frontend/src/lib/adminNav.tsx`.

### The hubs, in order

| Hub (`id`, label, icon) | Pages in tab order (label, address) | First tab, opened by the sidebar link |
|---|---|---|
| `people`, People, `UsersIcon` | Users `/admin/users`; Groups `/admin/groups`; Roles `/admin/roles` | `/admin/users` |
| `tickets`, Tickets, `FolderIcon` | Categories `/admin/categories`; Statuses `/admin/statuses`; Tags `/admin/tags`; Custom Fields `/admin/custom-fields`; Canned Responses `/admin/canned-responses`; Routing `/admin/routing` | `/admin/categories` |
| `integrations`, Integrations, `PlugIcon` | API Keys `/admin/api-keys`; OAuth Clients `/admin/oauth-clients`; Webhooks `/admin/webhooks` | `/admin/api-keys` |

(src: frontend/src/lib/adminNav.tsx#ADMIN_HUBS) (test: frontend/src/lib/adminNav.test.ts#"puts the hubs and their tabs in the DESIGN.md order")

### The System section

`SYSTEM_SECTION` (`id` `system`, label System) has nine pages, in order: General `/admin/settings/general`, Features `/admin/settings/features`, Branding `/admin/settings/branding`, Email `/admin/settings/email`, File Attachments `/admin/settings/attachments`, Guest Access `/admin/settings/guest-access`, Authentication `/admin/settings/authentication`, Privacy `/admin/settings/privacy`, Audit Log `/admin/audit`. Email Templates has no link: it is the Templates tab of the Email settings page. (src: frontend/src/lib/adminNav.tsx#SYSTEM_SECTION) (test: frontend/src/lib/adminNav.test.ts#"keeps System as the nine links #674 gave it")

Together the hubs and System hold 21 pages (3 + 6 + 3 + 9), each once, each at the address it had before #594. (test: frontend/src/lib/adminNav.test.ts#"lists every admin page once, at the address it has today")

### The browser's state

| Store | Key | Value |
|---|---|---|
| `localStorage` | `ghd.admin-nav-open` | A JSON array of ids: `admin` when the Admin item was left open and `system` when System was. |

(src: frontend/src/components/Layout.tsx#ADMIN_NAV_KEY) (src: frontend/src/components/Layout.tsx#writeRemembered)

## Rules

### The data and the address rules

1. The administrator's navigation is one list. `ADMIN_HUBS` (the three hubs) and `SYSTEM_SECTION` are read by the sidebar and by the tab bar, so the two cannot disagree. The order in the list is the order on screen. (src: frontend/src/lib/adminNav.tsx#ADMIN_HUBS) (src: frontend/src/components/Layout.tsx#AdminSections) (spec: DESIGN.md, section "Admin hubs (#594)")
2. A hub has no address. Its sidebar link opens the hub's first page, and no route, redirect or `<Outlet>` stands for the hub. Every admin address is unchanged by the hubs, so every bookmark and link made before #594 opens the same page, now with its hub's tabs above it. (src: frontend/src/components/Layout.tsx#AdminSections) (test: frontend/src/components/AdminNavSections.test.tsx#"keeps every admin page at the same URL, once each") (spec: DESIGN.md, section "Admin hubs (#594)")
3. A path belongs to a page when it is the page's address or is below it: `pathMatches(pathname, to)` is true when `pathname === to` or `pathname` starts with `to + '/'`. The `/` is what keeps `/admin/users-archive` out of Users. (src: frontend/src/lib/adminNav.tsx#pathMatches) (test: frontend/src/lib/adminNav.test.ts#"pathMatches")
4. `hubOfPath(pathname)` is the first hub that has a page the path matches, or null. A user's page `/admin/users/<id>` is People. No System page, the Audit Log, `/admin` and no page outside Admin has a hub. (src: frontend/src/lib/adminNav.tsx#hubOfPath) (test: frontend/src/lib/adminNav.test.ts#"hubOfPath")
5. A query on an address is kept, because the address is. `/admin/custom-fields?field=<id>` shows Tickets with Custom Fields current and keeps the `field` query. The one redirect is older: `/admin/email-templates` redirects, keeping its query, to `/admin/settings/email/templates` (#674). (src: frontend/src/router.tsx#adminEmailTemplatesRoute) (test: frontend/e2e/admin-hubs.spec.ts#"/admin/custom-fields?field=<id> keeps the query and shows Tickets")

### Who sees what

6. Every hub and every tab is for administrators only. The sidebar draws the Admin item only for a user whose role is `admin`, and each admin route keeps `requireAdmin`, which sends a signed-in non-administrator to `/dashboard` (and a signed-out visitor to sign-in, through `requireAuth`). No tab is shown or hidden by role. (src: frontend/src/components/Layout.tsx#Layout) (src: frontend/src/router.tsx#requireAdmin) (test: frontend/src/components/AdminNavSections.test.tsx#"staff on the Audit Log page see no Admin menu either") (spec: DESIGN.md, section "Admin hubs (#594)")
7. The Audit Log stays administrator-only and stays under System, not in a hub. (src: frontend/src/lib/adminNav.tsx#SYSTEM_SECTION) (src: frontend/src/router.tsx#adminAuditRoute)

### The sidebar

8. The Admin item is one button, "Admin" (`aria-expanded`, `aria-controls` its panel), over a panel that holds, in order, three hub links (People, Tickets, Integrations) and then the System section. The panel stays in the document when closed, with `hidden`, so `aria-controls` always resolves and its links leave the tab order. (src: frontend/src/components/Layout.tsx#AdminSections) (test: frontend/src/components/AdminNavSections.test.tsx#"holds People, Tickets and Integrations as links, then the System section") (test: frontend/src/components/AdminNavSections.test.tsx#"does not put a closed panel's links in the tab order")
9. A hub link is a dense row whose target is the hub's first page and whose `match` list is every address of the hub's pages. It is drawn as current (the selected colours) on any page of the hub. (src: frontend/src/components/Layout.tsx#NavItem) (test: frontend/src/components/Layout.hub-tabs.test.tsx#"opens the hub\'s first tab")
10. A hub link has `aria-current="page"` only on its own address (the first tab) and `aria-current="true"` on the hub's other pages and below any of them (a user's page). It carries `activeOptions: { exact: true, includeSearch: false }` so the router's own prefix rule, which would say `page` on a user's page, is not used. A link of another hub, and any link when the page is outside the hub, has no `aria-current`. (src: frontend/src/components/Layout.tsx#NavItem) (test: frontend/src/components/AdminNavSections.test.tsx#"is current for People on a user's page")
11. On a coarse pointer a hub link, the Admin button and the System heading are at least 44 px high (`pointer-coarse:min-h-11`); System's links stay dense (28 px on a fine pointer, 36 px on a coarse one by their classes). (src: frontend/src/components/Layout.tsx#NavItem) (test: frontend/e2e/admin-nav-sections.spec.ts#"the drawer holds Admin, the three hub links and System, their rows are 44px, and choosing a page closes it")
12. A link that becomes the current page is scrolled into view with `block: 'nearest'`, so the current page's link is never out of sight on arrival. (src: frontend/src/components/Layout.tsx#NavItem) (test: frontend/src/components/AdminNavSections.test.tsx#"brings the hub link into view when navigation moves to its hub")
13. In the drawer, following a hub link closes the drawer. The drawer and the permanent sidebar render the same content, and the open state lives above both, so toggling in one is seen in the other. (src: frontend/src/components/Layout.tsx#Layout) (test: frontend/e2e/admin-nav-sections.spec.ts#"the drawer holds Admin, the three hub links and System, their rows are 44px, and choosing a page closes it")

### What is open

14. The menu state is `{ admin: boolean, section: string | null }`: Admin itself, and System as the one section. On a System page (any path matching a `SYSTEM_SECTION` page) the menu shows Admin open and System open. On a hub page it shows Admin open and System closed, because the page's own tabs are the hub's pages. On any other page it shows what the visitor last left open by hand. (src: frontend/src/components/Layout.tsx#stateOfPath) (src: frontend/src/components/Layout.tsx#useAdminNav) (test: frontend/src/components/AdminNavSections.test.tsx#"closes System, which the visitor opened, when navigation lands on a hub page") (test: frontend/src/components/AdminNavSections.test.tsx#"lets a hub page win over the remembered System: Admin is open and System is closed there")
15. Only choices made by hand are stored. What a page opened for itself is not written, because storing it would leave every section ever visited open and bring the flat list back. A by-hand close lasts until the next navigation, and a navigation to an admin page shows that page's state again. (src: frontend/src/components/Layout.tsx#useAdminNav) (test: frontend/src/components/AdminNavSections.test.tsx#"lets the visitor close the current section, and leaves it closed until the next navigation") (test: frontend/src/components/AdminNavSections.test.tsx#"opens Admin again on navigation when the visitor had closed it")
16. The remembered value is read once at start. An unrecognised stored value (not JSON, not an array, an array of other things) reads as nothing remembered. The ids `people`, `tickets` and `integrations`, which earlier builds stored when those were sections, are ignored, and `admin` and `system` in the same list are kept. Any other unknown id is ignored. Every storage access is guarded, so blocked storage costs only the memory. (src: frontend/src/components/Layout.tsx#readRemembered) (test: frontend/src/components/AdminNavSections.test.tsx#"ignores a remembered entry that no longer exists") (test: frontend/src/components/AdminNavSections.test.tsx#"still works when storage cannot be read or written") (spec: DESIGN.md, section "Admin hubs (#594)")
17. System is the only section, so no section closes another. The accordion code remains, and nothing special-cases the missing second section. (src: frontend/src/components/Layout.tsx#useAdminNav) (spec: DESIGN.md, section "Admin hubs (#594)")

### The tab bar

18. `Layout` draws the tab bar for any path that belongs to a hub: inside `main`, above `children`, so the bar is there while a page shows its spinner and no page file draws it. The bar is `LinkTabs` with the label `<Hub> pages`, the hub's pages as tabs and `match="prefix"`. (src: frontend/src/components/Layout.tsx#Layout) (test: frontend/src/components/Layout.hub-tabs.test.tsx#"is there while the page shows its spinner") (test: frontend/src/components/Layout.hub-tabs.test.tsx#"is a nav named '<Hub> pages' that comes before the page's h1")
19. The bar is a `nav` of router links, not `role="tab"` buttons. Each tab is a page with its own address, so Back moves between them and a notice can link straight to one. Tab and Shift+Tab move between tabs; Enter follows one. (src: frontend/src/components/LinkTabs.tsx#LinkTabs) (spec: DESIGN.md, section "Admin hubs (#594)")
20. A tab is current when the pathname equals its address (`aria-current="page"`). In prefix mode a page below the address also counts, with `aria-current="true"`, so a user's page keeps Users current. `/admin/users-archive` does not count for Users. In exact mode only the address counts (the settings tabs use it, so Notifications is not current on Templates). (src: frontend/src/components/LinkTabs.tsx#LinkTabs) (test: frontend/src/components/LinkTabs.test.tsx#"marks Users current on a user's page in prefix mode, with aria-current=true") (test: frontend/src/components/LinkTabs.test.tsx#"does not take /admin/users-archive for Users in prefix mode") (test: frontend/src/components/LinkTabs.test.tsx#"marks only the exact address current in exact mode")
21. Exactly one tab is marked current on a hub page. A tab is rendered once, however many times the sidebar names the same page. (src: frontend/src/components/LinkTabs.tsx#LinkTabs) (test: frontend/src/components/Layout.hub-tabs.test.tsx#"renders each tab once, however many times the sidebar names the same page")
22. The page's own `h1` stays under the bar, unchanged (Users, Ticket Statuses, ...). The hub name is not a heading. (src: frontend/src/components/Layout.tsx#Layout) (test: frontend/e2e/admin-hubs.spec.ts#"every hub page shows its tabs and every tab opens its page")
23. No bar appears on a System page, the Audit Log, a settings page or any page outside Admin. (src: frontend/src/lib/adminNav.tsx#hubOfPath) (test: frontend/src/lib/adminNav.test.ts#"hubOfPath")
24. Focus rule. Every page renders its own `Layout`, so following a tab remounts the bar and the browser's focus falls back to `<body>`. A tab link carries history state `focusTab: true`, and the bar that mounts with it focuses its current tab (without scrolling). Back and Forward restore the entry's state and do the same. A page opened any other way, such as typing its address, does not move focus. The effect runs on arrival only, so a later render of the same page does not pull focus back. (src: frontend/src/components/LinkTabs.tsx#LinkTabs) (test: frontend/src/components/LinkTabs.test.tsx#"following a tab focuses the current tab on the next page") (test: frontend/src/components/LinkTabs.test.tsx#"a page opened first, by its address, does not take focus") (test: frontend/e2e/admin-hubs.spec.ts#"Back returns to the previous tab with focus on the bar")
25. On arrival the current tab is scrolled into view inside the bar (`block: 'nearest'`, `inline: 'nearest'`), so on a phone the current tab is not cut off. (src: frontend/src/components/LinkTabs.tsx#LinkTabs) (test: frontend/src/components/LinkTabs.test.tsx#"scrolls the current tab into view on arrival")
26. The bar scrolls sideways inside its own row (`overflow-x-auto`, tabs that do not wrap); the page does not. On a coarse pointer each tab is at least 44 px tall and 44 px wide. (src: frontend/src/components/LinkTabs.tsx#LinkTabs) (test: frontend/e2e/admin-hubs.spec.ts#"the bar scrolls inside its row, Routing is in view when open, tabs are 44 px")
27. `LinkTabs` is shared. The System settings pages use it in exact mode, labelled `<page> sections` (`SettingsTabs`, the Email page's Notifications and Templates tabs). The same focus rule applies to them. (src: frontend/src/pages/admin/settings/SettingsTabs.tsx#SettingsTabs) (src: frontend/src/components/LinkTabs.tsx#LinkTabs)

## Edge cases

1. A user's page `/admin/users/<id>` shows People's bar with Users current and `aria-current="true"` on Users; the sidebar's People link also says `true`. (test: frontend/e2e/admin-hubs.spec.ts#"a user's page is under People, with Users current") (test: frontend/src/components/AdminNavSections.test.tsx#"is current for People on a user's page")
2. The server notice's "Open OAuth clients" link goes to `/admin/oauth-clients`, which opens Integrations with OAuth Clients current. (test: frontend/e2e/admin-hubs.spec.ts#"the server notice's Open OAuth clients opens Integrations with OAuth Clients current")
3. A page opened by typing its address has its tab marked current but not focused. (test: frontend/e2e/admin-hubs.spec.ts#"a page opened by typing its address does not take focus")
4. Following the Groups tab with Enter lands on `/admin/groups` with focus on the Groups tab, and the next Tab reaches Roles. (test: frontend/e2e/admin-hubs.spec.ts#"following a tab with Enter keeps focus on the tab bar, and Tab reaches the next tab")
5. A visitor who opened System by hand on a hub page finds it closed after the next navigation to a hub page, and Admin stays open. (test: frontend/src/components/AdminNavSections.test.tsx#"closes System, which the visitor opened, when navigation lands on a hub page")
6. With Routing open at 320 px, the six Tickets tabs do not fit, the bar scrolls, the page does not, and Routing is in view. (test: frontend/e2e/admin-hubs.spec.ts#"the bar scrolls inside its row, Routing is in view when open, tabs are 44 px")
7. Storage that throws on read or write leaves the sidebar working; only the memory is lost. (test: frontend/src/components/AdminNavSections.test.tsx#"still works when storage cannot be read or written")
8. A staff member or requester sees no Admin menu, and a staff member on the Audit Log page sees none either. (test: frontend/src/components/AdminNavSections.test.tsx#"staff on the Audit Log page see no Admin menu either")

## Flows

```mermaid
flowchart TD
    P[path] --> S{matches a System page?}
    S -- yes --> OS[Admin open, System open; no bar]
    S -- no --> H{hubOfPath returns a hub?}
    H -- yes --> OH[Admin open, System closed; bar named Hub pages, tab current]
    H -- no --> R[show what the visitor left open by hand; no bar]
```

Caption: what the sidebar opens and whether the bar is drawn, for a path. (src: frontend/src/components/Layout.tsx#stateOfPath) (src: frontend/src/lib/adminNav.tsx#hubOfPath)

## Interfaces

### REST

Not applicable: the hubs call no route. The pages inside them do, and each is in its feature note.

### MCP tools

Not applicable: no MCP tool.

### UI

| Piece | Path |
|---|---|
| Hub data, `hubOfPath`, `pathMatches` | `frontend/src/lib/adminNav.tsx` |
| Sidebar Admin item, remembered state, tab bar placement | `frontend/src/components/Layout.tsx` (`AdminSections`, `NavItem`, `useAdminNav`, `Layout`) |
| The tab bar | `frontend/src/components/LinkTabs.tsx` |
| The settings tab bar | `frontend/src/pages/admin/settings/SettingsTabs.tsx` |

The pages of the hubs are `frontend/src/pages/admin/*`, listed in [[fe-pages-admin]]. The code map for the shell is [[fe-components]] (its rules 3, 3a, 4 and 5 are the short form of rules 8 to 20 here) and for the data module [[fe-lib]].

Routes: each hub page and each page of System is one flat route with `beforeLoad: requireAdmin` (no layout route, no `<Outlet>`), and each page renders its own `<Layout>`. The routes are `/admin/users`, `/admin/users/$id`, `/admin/groups`, `/admin/roles`, `/admin/categories`, `/admin/statuses`, `/admin/tags`, `/admin/custom-fields`, `/admin/canned-responses`, `/admin/routing`, `/admin/api-keys`, `/admin/oauth-clients` and `/admin/webhooks`. `/admin/settings` redirects to `/admin/settings/general`. (src: frontend/src/router.tsx#adminUsersRoute) (src: frontend/src/router.tsx#adminUserDetailRoute) (src: frontend/src/router.tsx#adminRoutingRoute) (src: frontend/src/router.tsx#adminWebhooksRoute) (src: frontend/src/router.tsx#adminSettingsRoute)

Sidebar structure, top to bottom, inside Admin's panel: People, Tickets, Integrations (hub links, icons `UsersIcon`, `FolderIcon`, `PlugIcon`), then the System heading (a button, `aria-expanded`) over a `role="group"` of nine links. The sidebar's own Tickets views group, above Admin, is not the Tickets hub.

Screenshots: the capture set was taken before the hubs and shows the old sidebar and no tab bar on its admin pages. DESIGN.md says the admin screenshots are retaken in the next screenshot pass, so none is shown here. (spec: DESIGN.md, section "Admin hubs (#594)")

## Configuration

None. No settings key and no environment variable. The only stored state is the browser's `ghd.admin-nav-open` ([[state-stores]] lists the other browser keys).

## Events and audit

Not applicable: navigation raises no event and writes no audit entry.

## Security notes

- The hubs are navigation, not authorisation. An administrator-only page is protected by the route guard on the client and, for its data, by the server's route table ([[route-map]]). Hiding or showing a tab is never the control. (src: frontend/src/router.tsx#requireAdmin)
- A hub link and a tab are links to addresses that already existed, so no new address and no new redirect was added by #594. (src: frontend/src/lib/adminNav.tsx#ADMIN_HUBS)
- The remembered state holds only the ids `admin` and `system`. Nothing about the account or the instance is stored. (src: frontend/src/components/Layout.tsx#writeRemembered)

## Accessibility

- Admin and System are buttons with `aria-expanded` and `aria-controls`. People, Tickets and Integrations are links with `aria-current` as in rule 10. Tab reaches Admin, then the three hub links, then System; Enter and Space toggle the two buttons. (test: frontend/src/components/AdminNavSections.test.tsx#"reaches Admin, then the three hub links, then System with Tab, and Enter and Space toggle them")
- The bar is a `nav` with an accessible name, `<Hub> pages`, above the page's `h1`. The tabs are links, so assistive technology announces them as links with their current state, and the keyboard model is that of any navigation. (test: frontend/src/components/Layout.hub-tabs.test.tsx#"is a nav named '<Hub> pages' that comes before the page's h1")
- Following a tab keeps keyboard focus on the bar (rule 24), so a keyboard user can move through the tabs without being sent back to the top of the page.
- The sizes on a coarse pointer are in rules 11 and 26. See also [[accessibility]] (its rule on the sidebar) and [[small-screens]].
- No test in the hub test files runs an automated accessibility scan of the bar or of the Admin item.

## Tests that pin it

- `frontend/src/lib/adminNav.test.ts`: the 21 pages, once each, at their old addresses; the hub order; System's nine links; `hubOfPath` and `pathMatches`.
- `frontend/src/components/Layout.hub-tabs.test.tsx`: under the real router, for every hub page the tabs in order with the right one current (`aria-current` is `true` on a user's page), the bar before the `h1`, present while a page loads, one bar per page, no bar on System, the Audit Log, the dashboard, tickets, reports or the account page, and the sidebar hub link's `aria-current` on its own address, on another page of the hub, on a user's page and on no other hub.
- `frontend/src/components/LinkTabs.test.tsx`: the nav, exact and prefix modes, `/admin/users-archive`, the focus rule (following a tab, a page opened without the state, a page opened first) and the scroll into view.
- `frontend/src/components/AdminNavSections.test.tsx`: the sidebar structure, the hub links' targets and current state, what is open for each kind of page, the keyboard, who sees Admin, the remembered state and its junk values, and blocked storage.
- `frontend/src/components/Layout.routing-nav.test.tsx` and `Layout.webhooks-nav.test.tsx`: Routing is a tab of the Tickets bar and Webhooks a tab of the Integrations bar; each hub link opens the hub's first tab.
- `frontend/e2e/admin-hubs.spec.ts` (browser): every hub's tabs and pages, the bar above the heading, a user's page, no bar on the Audit Log, the keyboard and Back, the deep links, and the 320 px phone case.
- `frontend/e2e/admin-nav-sections.spec.ts` (browser): the headings and hub links fit with 24 px of headroom at 1440 by 768, 800 and 900 with the notice bar showing, on a page of each hub and of System; no sidebar label wraps (a row is at most 28 px); every admin page is reachable through its hub link and tab or its System link; the keyboard; staff and requesters have no Admin menu; the phone drawer.

## Rebuild checklist

- [ ] C1 tables: n/a, no data stored on the server
- [ ] C2 routes: n/a, no route; the router table is in [[routing-and-guards]]
- [ ] C3 MCP twins: n/a
- [ ] C4 settings and environment: n/a
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit: n/a
- [ ] C7 UI components named by path
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: none
- [ ] C10 open questions flagged
- [ ] C11 facts stated here: the three hubs and their pages in order, the System section, the rules for `hubOfPath`, `aria-current`, the remembered state, the focus rule
- [ ] Feature-specific: 21 admin pages each once at its old address; a hub link opens the first tab and is current across the hub; `aria-current` is `page` on the hub link's own address and `true` elsewhere in the hub; the tab bar is drawn by `Layout`, above the page's `h1`; the focus rule rides on history state `focusTab`

## Open questions

> [!question] DESIGN.md section "Admin hubs (#594)" gives the sidebar heights as 388 px on a System page and 136 px on a hub page, and says the fit test keeps 24 px of headroom. The code and the browser test agree on the 24 px headroom (`HEADROOM` in `admin-nav-sections.spec.ts`) and on the rows being at most 28 px high on a fine pointer. The two pixel totals are not asserted anywhere I could find, so this note does not restate them. (test: frontend/e2e/admin-nav-sections.spec.ts#"the headings fit with headroom to spare, notice bar showing")

---
title: Frontend
type: moc
area: frontend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: []
---
# Frontend

The React single-page application: how it starts, routes, fetches data, keeps state, renders markdown and themes, and how the settings pages work.

Every note below is listed in [[note-inventory]], which gives each note's status.

## Notes

- [[frontend-architecture]]: Bootstrap, build helpers, embedding in the Go binary.
- [[routing-and-guards]]: Router, public paths, returnTo, redirect allow-list.
- [[api-client-and-data]]: API client, error mapping, TanStack Query conventions.
- [[state-stores]]: The auth and theme stores.
- [[theme-and-no-flash]]: Theme application without a flash of the wrong theme.
- [[markdown-pipeline]]: Worker, allow-list, limits, in-thread fallback, CSP.
- [[settings-shell-and-drafts]]: Settings page shell, drafts, leave guard.
- [[ui-components]]: shadcn/ui, shared components, charts.
- [[small-screens]]: Small-screen layouts.
- [[admin-hubs]]: The People, Tickets and Integrations hubs of the admin sidebar: one data module read by the sidebar and the tab bar, the hub link and tab rules (aria-current, focus, remembered state), the addresses that did not change, the phone layout and the tests.
- [[accessibility]]: Automated accessibility checks, keyboard, contrast.

## Related DESIGN.md sections

Plain-text references; DESIGN.md is outside this vault. [[design-map]] maps every heading to a note.

- DESIGN.md, section "Small screens"
- DESIGN.md, section "Appearance (dark mode) (#709, 1.3.0)"
- DESIGN.md, section "Settings pages under System (#674)"
- DESIGN.md, section "Ticket text formatting"

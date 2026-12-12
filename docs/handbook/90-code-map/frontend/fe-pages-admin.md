---
title: "Code map: frontend/src/pages/admin"
type: package
area: code-map
owner_area: frontend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - frontend/src/pages/admin/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [fe-pages-admin, admin pages code map]
---
# Code map: frontend/src/pages/admin

`frontend/src/pages/admin` (fifteen page files, and the `settings` folder with the settings pages)

## Responsibility

This folder holds the administrator's pages: users and their detail pages, groups, roles, categories, statuses, tags, canned responses, custom fields, API keys, OAuth clients, webhooks, routing, the audit log, and the settings pages. The router guards every administrator page route with `requireAdmin` (the two redirect routes excepted, see below); this note did not search the pages for role checks. The settings pages share a draft model and a leave guard so that an unsaved change is not lost by accident.

The router (`frontend/src/router.tsx`) and the route guards are described in [[fe-pages]]. This note covers what is in the folder.

## Imports

- Allowed: the API folder (`frontend/src/api/admin.ts` and the other modules), the helpers, the stores, the hooks, and the components, including `frontend/src/components/admin`.
- Forbidden: the top-level pages (`frontend/src/pages/*.tsx`) are not imported from here. Not checked by a tool.

## Files

Top level of `frontend/src/pages/admin` (non-test, `ls` at the pinned sha): `AdminAuditPage.tsx`, `APIKeysPage.tsx`, `CannedResponsesPage.tsx`, `CategoriesPage.tsx`, `CustomFieldsPage.tsx`, `FieldFormHint.tsx`, `GroupsPage.tsx`, `OAuthClientsPage.tsx`, `RolesPage.tsx`, `RoutingPage.tsx`, `StatusesPage.tsx`, `TagsPage.tsx`, `UserDetailPage.tsx`, `UsersPage.tsx` and `WebhooksPage.tsx`. That is fifteen files.

The `settings` folder holds the settings pages and their helpers (`ls`, non-test): `AttachmentSettingsPage.tsx`, `AuthenticationSettingsPage.tsx`, `BrandingSettingsPage.tsx`, `EmailSettingsPage.tsx`, `EmailTemplatesSettingsPage.tsx`, `EmailTemplatesTab.tsx`, `FeaturesSettingsPage.tsx`, `GeneralSettingsPage.tsx`, `GuestAccessSettingsPage.tsx`, `PrivacySettingsPage.tsx`, `SettingsPageShell.tsx`, `SettingsTabs.tsx`, `ConnectionsSwitchOff.tsx`, `primitives.tsx`, `emailTabs.ts`, `buildSettingsPatch.ts`, `useSettingsDraft.ts`, `useLeaveGuard.tsx`, and a `sections` subfolder. Forty-five non-test files in all, counted with `find`.

## Settings draft and the leave guard

- `useSettingsDraft.ts` holds the page's draft of the settings (`frontend/src/pages/admin/settings/useSettingsDraft.ts`). Each settings page has one draft. A key's value is the first of four layers that has it: the operator's edits, the keys a save in flight carries, what an earlier save wrote when the fresh settings could not be fetched, and the settings as last fetched. An edit equal to the value under it is not a change. `dirty` is true when the patch a save would send is not empty. Write-only values (the three reputation API keys) are held apart from the draft.
- `buildSettingsPatch.ts` turns the changed draft into the body of the settings `PATCH` (`frontend/src/pages/admin/settings/buildSettingsPatch.ts`). The server's rules for the body are in the settings chapter ([[settings-keys]]). A key is sent only when it differs from the dump (a key absent from the dump is always sent). A key ending `_set` is never sent. A cleared write-only key is sent as an empty string, and a typed one is sent trimmed.
- `sections/MFASection.tsx` is the Authentication page's second-step section, with the toggle labelled "Require a second step". It reads `getPostUpgrade` for the number of people who hold an authenticator app or a passkey, by role, and shows the total and the three role counts (an answer without the split counts as nobody). When the stored `mfa_enabled` is on and the draft turns it off, a notice says that people who have a second step are still asked for it (src: frontend/src/pages/admin/settings/sections/MFASection.tsx#MFASection) (src: frontend/src/api/admin.ts#getPostUpgrade).
- `useLeaveGuard.tsx` asks before a page whose draft is dirty is left. It covers every router navigation (sidebar, tab links, Back) and, through the browser's before-unload prompt, closing or reloading the tab. The dialog offers "Stay" and "Leave without saving" (`frontend/src/pages/admin/settings/useLeaveGuard.tsx`).
- `SettingsTabs.tsx` and `SettingsPageShell.tsx` are the shared frame for the settings pages.
- `ConnectionsSwitchOff.tsx` is a settings helper for the MCP connections switch (`frontend/src/pages/admin/settings/ConnectionsSwitchOff.tsx`). When a save turns `mcp_connections_enabled` from on to off, it first asks "Also disconnect all N connections?" (other wordings for one connection or an unknown count). "Yes" ends them all and then saves the switch; "No, keep them" saves the switch and ends nothing; "Cancel" sends nothing. If the disconnect fails, nothing is saved.

## Who calls it

- `frontend/src/router.tsx` mounts each page, and each page route has `requireAdmin`. The two redirect routes, `/admin/settings` and `/admin/email-templates`, check nothing themselves; the page they land on does (see [[fe-pages]] for the table).
- The pages call `frontend/src/api/admin.ts` and the other API modules ([[fe-api]]).

## Tests

Most pages have tests beside them, some named for the page and some for a behaviour (`categories-*.test.tsx`, `apikeys-*.test.tsx`, `user-*.test.tsx`). `CannedResponsesPage.tsx`, `StatusesPage.tsx` and `TagsPage.tsx` have no unit test. Names only; the bodies were not read:

- `frontend/src/pages/admin/UsersPage.test.tsx`, `frontend/src/pages/admin/GroupsPage.test.tsx`, `frontend/src/pages/admin/RolesPage.test.tsx`, `frontend/src/pages/admin/RoutingPage.test.tsx`, and the `oauth-clients-*.test.tsx` files for `OAuthClientsPage.tsx`.
- `frontend/src/pages/admin/WebhooksPage.*.test.tsx` (the history, the paused state, the masked URL, the opt-in and the event types).
- `frontend/src/pages/admin/AdminAuditPage.*.test.tsx` (actor, connections and provenance).
- `frontend/src/pages/admin/settings/` has eight test files: `buildSettingsPatch.test.ts`, `ConnectionsSwitchOff.test.tsx`, `EmailTemplatesTab.preview-safety.test.ts`, `primitives.test.tsx`, `settings-pages.test.tsx` (each page's sections, what each page saves, the leave guard), `settings-mfa-holders.test.tsx` (the holders count on the Authentication page), `settings-step-up.test.tsx` and `useSettingsDraft.test.tsx`.

No test was run for this note.

## Chapters it serves

- [[users-and-user-management]], [[groups-and-scope]], [[capability-table]] (roles).
- [[ticket-model-and-statuses]], [[tags]], [[canned-responses]], [[custom-fields]], [[cti-classification]] (catalogue, tags, responses and fields).
- [[api-keys]], [[oauth-clients-and-service-users]], [[mcp-connections]] (credentials and connections).
- [[webhooks]] and [[email-templates]] (the webhook and template pages), and [[notifications-and-email]] (the staff email settings).
- [[audit]] (the audit log page).
- [[settings]] and [[settings-keys]] (the settings pages), [[branding-and-site-icon]], [[attachment-scanning]], [[guest-access]], and [[saml]] (the SAML settings).
- [[moc-frontend]].

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every page and settings page is named by path (C7)
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] Each settings page's keys are listed in [[settings-keys]] (C4)

## Open questions

> [!question] This note lists the files and the shared settings helpers. It does not list each settings page's fields; the server's settings rules are in [[settings-keys]], and a per-page table is not in the vault yet.

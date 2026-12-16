---
title: "Code map: frontend/src/pages/admin"
type: package
area: code-map
owner_area: frontend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - frontend/src/pages/admin/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [fe-pages-admin, admin pages code map]
---
# Code map: frontend/src/pages/admin

`frontend/src/pages/admin` (fifteen page files, and the `settings` folder with the nine settings pages, their sections and their helpers)

## Responsibility

This folder holds the administrator's pages: users and their detail pages, groups, roles, categories, statuses, tags, canned responses, custom fields, API keys, OAuth clients, webhooks, routing, the audit log, and the nine settings pages. The router guards every administrator page route with `requireAdmin`, the two redirect routes excepted. No page in the folder checks the signed-in person's role itself. The settings pages share a draft model, a save bar and a leave guard so that an unsaved change is not lost by accident.

The router (`frontend/src/router.tsx`) and the route guards are described in [[fe-pages]] and [[routing-and-guards]]. The settings draft, the shell and the leave guard are described in full in [[settings-shell-and-drafts]]. This note is the map of what is in the folder, and it is the one place that lists each settings section and the keys it edits.

See also [[webhook-message-layouts]] for the per-event message layouts of Slack, Teams and Discord webhooks; [[admin-hubs]] for the admin hub links and tab bar; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Counts

Recomputed with `find` and `grep` at the pinned sha. Nothing was run.

| Part | Non-test files | Test files |
|---|---|---|
| `frontend/src/pages/admin` (top level) | 15 | 73 |
| `frontend/src/pages/admin/settings` (pages, shell and helpers) | 20 | 10 |
| `frontend/src/pages/admin/settings/sections` | 27 | 7 |
| Total | 62 | 90 (86 `.test.tsx`, 4 `.test.ts`) |

The 90 test files hold 864 `it` and `test` call sites counted by `grep`; 30 of those are `it.each` tables, which run once for each row. The 62 non-test files add up to 15 pages plus 47 files under `settings`. Nine of the 20 files at the top of `settings` are the pages themselves. The routes of the administrator pages are 23 page routes with `requireAdmin` and 2 redirect routes, 25 `path: '/admin/...'` entries in all.

## Imports

- Allowed, and all that non-test code in the folder uses: `@/components/ui`, `@/components/admin`, `@/components/Layout`, `@/components/AuditDiff` and `@/components/AuditProvenance`; `@/api/admin`, `@/api/client`, `@/api/types`, `@/api/settingsPolicy`, `@/api/connections` and (a type only) `@/api/passkeys`; a handful of `@/lib/*` helpers; `@/store/auth` (two reads, see rule 2); `@/hooks/useLinkedRow`; `@tanstack/react-query`, `@tanstack/react-router`, `@dnd-kit/*`, `@radix-ui/react-dialog` and `lucide-react`. (src: frontend/src/pages/admin/UserDetailPage.tsx#UserDetailPage)
- No page here calls the HTTP client directly: a search of the 62 non-test files for `api.get`, `api.post`, `api.put`, `api.patch`, `api.delete`, `axios` and `fetch(` finds only a `refetch()` call in `IconSection.tsx`.
- Forbidden: a page here does not import a top-level page (`frontend/src/pages/*.tsx`). A search of the non-test imports finds only `@/pages/admin/...` paths. Not checked by a tool.
- Used from outside the folder by `frontend/src/router.tsx` (the 23 pages) and by the after-upgrade wizard page, which imports `GuestPositionGroup` and `guestPosition` from here (see "Who calls it").

## Files

### The fifteen top-level files

| File | Route | What it holds |
|---|---|---|
| `UsersPage.tsx` | `/admin/users` | The account list: 50 a page (`USERS_PER_PAGE`), a "Show" select (All accounts, People, Service accounts; sent as `serviceAccount` unset, false or true), a name or email search that is applied on submit, a role filter, an "Add User" form (email, display name, role, password) and a "Showing a-b of N" pager. A row opens `/admin/users/$id`. A "Service" and a "Disabled" badge mark those rows. Calls `listUsersPage` and `createUser`. |
| `UserDetailPage.tsx` | `/admin/users/$id` | One account. A Profile card (display name, email, role), an Account card (member since, login type, MFA state, status, the passkey list, Reset MFA, Enable or Disable, Reset password), a connected-apps card (`UserConnectionsCard`), a Groups card, and a Danger zone with Delete user. Calls `getUser`, `updateUser`, `adminResetPassword`, `deleteUser`, `listGroups`, `addGroupMember`, `removeGroupMember`, `listUserPasskeys`, `removeUserPasskey` and `listAPIKeys`. |
| `GroupsPage.tsx` | `/admin/groups` | Groups as cards: create, inline rename, a Members panel, Archive or Restore, and Delete. Calls `listGroups`, `createGroup`, `updateGroup`, `deleteGroup`, `listGroupMembers`, `addGroupMember`, `removeGroupMember` and `listAllUsers`. |
| `RolesPage.tsx` | `/admin/roles` | Three role cards (Admin, Staff, User), each with its description and the accounts in that role, and a select that changes a role. Reads 200 accounts a page (`ROLES_PER_PAGE`). Calls `listUsersPage` and `updateUser`. |
| `CategoriesPage.tsx` | `/admin/categories` | The Category, Type and Item tree. Categories, types and items are drag-sortable rows. Each node has an inline name, a description editor, Archive and Restore, a Groups subsection and a Fields subsection. Calls the category, type, item, group-scope and field-assignment functions of `frontend/src/api/admin.ts`. |
| `StatusesPage.tsx` | `/admin/statuses` | The status table (colour dot, name, kind, sort order, ticket count, actions). Calls `listStatuses`, `createStatus`, `updateStatus` and `deleteStatus`. |
| `TagsPage.tsx` | `/admin/tags` | The tag list, with create, deactivate and restore. Calls `listAllTags`, `createTag`, `deleteTag` and `restoreTag`. |
| `CannedResponsesPage.tsx` | `/admin/canned-responses` | The canned-response table with an add form and inline edit. Calls `listCannedResponses`, `createCannedResponse`, `updateCannedResponse`, `deleteCannedResponse`, `listCategories` and `listTypes`. |
| `CustomFieldsPage.tsx` | `/admin/custom-fields` | The field definitions, each with its details, its options, and the places it appears (a category, a type or an item). Opens a field named in `?field=`. Calls the field-definition and place functions of `frontend/src/api/admin.ts`. |
| `FieldFormHint.tsx` | none | One paragraph, used by `CategoriesPage.tsx` and `CustomFieldsPage.tsx` where an administrator decides whether a field is on the new-ticket form. |
| `APIKeysPage.tsx` | `/admin/api-keys` | All API keys, a create form (name, owner, limits, scopes, expiry) and a delete. Calls `listAPIKeys`, `createAPIKey`, `deleteAPIKey`, `listScopes` and `listUsersPage`. |
| `OAuthClientsPage.tsx` | `/admin/oauth-clients` | OAuth clients, a create form (name, scopes), secret rotation and delete. Calls `listOAuthClients`, `createOAuthClient`, `deleteOAuthClient`, `rotateOAuthClientSecret` and `listScopes`. |
| `WebhooksPage.tsx` | `/admin/webhooks` | Webhooks: a create form, a row per hook (enable or disable, edit, History, Re-approve, delete) and a delivery history. Calls `listWebhooks`, `createWebhook`, `updateWebhook`, `deleteWebhook`, `reapproveWebhook`, `listWebhookDeliveries`, `redeliverWebhook`, `listCategories`, `listGroups`, `listTypes`, `listItems` and, through `WebhookLayoutFields.tsx`, `getWebhookMessageFields`. |
| `AdminAuditPage.tsx` | `/admin/audit` | The administrator's audit log: filters, a table and a pager. Calls `listAdminAudit` and `listUsersPage`. |
| `RoutingPage.tsx` | `/admin/routing` | The catch-all group and the round-robin staff list. Calls `getSettings`, `updateSettings`, `listGroups` and `listAssignableStaff`. It keeps its own draft and does not use `useSettingsDraft`. |

The nine settings pages are routes of their own and are listed with their sections below. The page at `/admin/email-templates` and the page at `/admin/settings` are redirect routes, not files (see rule 1).

### Page notes

- **UserDetailPage.** The MFA line reads "Enrolled" when `mfa_enabled` (the TOTP flag) is set or `passkey_count` is above zero, and is not shown for a service account. A service account's role select offers only staff and user (`SERVICE_ROLES`), and its email is neither shown nor sent. Reset password is shown only when `has_password` is true and the account is not a service account. Its "Also revoke this person's API keys" box starts unticked each time. The page text for Reset MFA reads "Clears the authenticator and every passkey, and signs them out everywhere. If their role requires a second step, they set up a new one at their next sign-in; otherwise they sign in with a password." (src: frontend/src/pages/admin/UserDetailPage.tsx#UserDetailPage)
- **GroupsPage.** The Members picker offers every staff member and administrator: it reads all pages for those two roles with `listAllUsers`, not the first page only. (src: frontend/src/pages/admin/GroupsPage.tsx#GroupsPage)
- **CategoriesPage.** `ArchiveControl` asks before it archives and does not ask before it restores. A delete refused with `category_in_use`, `type_in_use` or `item_in_use` is shown with ". Archive it instead to keep the tickets and hide it from new ones." added (`deleteErrorText`). (src: frontend/src/pages/admin/CategoriesPage.tsx#ArchiveControl) (src: frontend/src/pages/admin/CategoriesPage.tsx#deleteErrorText)
- **StatusesPage.** A new status is created with the name trimmed, a colour that starts at `#6b7280` and a sort order that starts at 10. A `system` status shows a lock ("System status — cannot be modified") and no buttons. A custom status shows Deactivate, or, once inactive, Reactivate, and Delete only when it is inactive and `ticket_count` is 0. (src: frontend/src/pages/admin/StatusesPage.tsx#StatusesPage)
- **TagsPage.** The create box says tag names are stored lowercase. The page lists tags with `deleted_at` set as deactivated, with Restore. "Deactivate" asks first: the tag stays on tickets that use it and cannot be added to new ones. (src: frontend/src/pages/admin/TagsPage.tsx#TagsPage)
- **CannedResponsesPage.** A response's scope reads "Global", the category name, or "category > type". The table shows the first 80 characters of the body on one line. Type names are fetched only for the categories that a category-and-type response names. (src: frontend/src/pages/admin/CannedResponsesPage.tsx#CannedResponsesPage)
- **APIKeysPage.** The longest expiry the form offers comes from `api_key_max_lifetime_years` on the signed-in user (2 years when the user record does not carry it, `DEFAULT_MAX_YEARS`; -1 means no limit and an empty expiry is then allowed). The owner picker issues a key for another account, and the scopes offered are those of that owner's role (staff scopes when an owner is picked, all scopes otherwise). (src: frontend/src/pages/admin/APIKeysPage.tsx#APIKeysPage) (src: frontend/src/lib/expiry.ts#DEFAULT_MAX_YEARS)
- **OAuthClientsPage.** Only the scopes a staff account can use are offered, because a client acts as a staff service user. A new or rotated secret is shown in a banner with the client id; a rotation clears a creation banner that is still on screen. (src: frontend/src/pages/admin/OAuthClientsPage.tsx#OAuthClientsPage)
- **WebhooksPage.** The form offers 15 ordinary events (`EVENTS`) and 2 opt-in events, `ticket.followed` and `ticket.unfollowed` (`OPT_IN_EVENTS`), which "All events" does not cover; that is 17 events, the same number as `WebhookEvents` in `backend/internal/domain/notification/channels.go`. The formats are Raw JSON, Slack, Microsoft Teams, Discord and Jira Automation (`FORMATS`), five as in `notify.Formats`. A hook may carry a ticket filter of categories, types, items, priorities and groups, with an invert switch. For a Slack, Teams or Discord hook it also has a message layout for each event the hook gets (`WebhookLayoutFields.tsx`): the lines come from `GET /admin/webhooks/message-fields`, none is hard-coded. The history shows the last 25 deliveries, outcomes only, with Redeliver. A hook with `paused` set shows "Paused" and a Re-approve button. The URL column shows `url` or, when the API sends none, `url_masked`. (src: frontend/src/pages/admin/WebhooksPage.tsx#EVENTS) (src: frontend/src/pages/admin/WebhooksPage.tsx#OPT_IN_EVENTS) (src: frontend/src/pages/admin/WebhooksPage.tsx#FORMATS) (src: backend/internal/domain/notification/channels.go#WebhookEvents) (src: backend/internal/server/notify/format.go#Formats)
- **AdminAuditPage.** Filters are entity type, action, actor (a search of accounts, two characters at least, ten hits), From, To, Door, Search, a "Hide replies and notes" box, and a credential id that arrives in `?credential_id=` and is cleared with a button. The page size is 50. The table has When, Entity, Action and Actor columns; a masked requester shows as "Requester (name hidden)". Per-entity context lines come from `CustomFieldAuditContext`, `CredentialAuditContext` and `CatalogueAuditContext`. (src: frontend/src/pages/admin/AdminAuditPage.tsx#AdminAuditPage)
- **RoutingPage.** It lists the four routing rules in order and edits the two that are settings: `auto_assign_group_id` and `auto_assign_user_ids`. A saved person who cannot take work stays in the list, ticked and labelled, so that the administrator can untick them. A saved id that names nobody is left out of what is sent, and the page says how many. (src: frontend/src/pages/admin/RoutingPage.tsx#RoutingPage)

### The settings pages

Nine pages, each at its own route, all in `frontend/src/pages/admin/settings`. Title, description and tabs are in [[settings-shell-and-drafts]]; the sections in the order each page draws them, which `settings-pages.test.tsx` holds as the `h2` list of each page, are:

| Route | Page file | Sections (`h2`) |
|---|---|---|
| `/admin/settings/general` | `GeneralSettingsPage.tsx` | Tickets, Ticket lifecycle, Updates |
| `/admin/settings/features` | `FeaturesSettingsPage.tsx` | SLA |
| `/admin/settings/branding` | `BrandingSettingsPage.tsx` | Identity, Icon |
| `/admin/settings/email` | `EmailSettingsPage.tsx` | Staff email about tickets, SLA alerts |
| `/admin/settings/email/templates` | `EmailTemplatesSettingsPage.tsx` | Email templates (no draft, no save bar) |
| `/admin/settings/attachments` | `AttachmentSettingsPage.tsx` | Uploads, File size, Malware scanning, Reputation lookup |
| `/admin/settings/guest-access` | `GuestAccessSettingsPage.tsx` | Submissions |
| `/admin/settings/authentication` | `AuthenticationSettingsPage.tsx` | SAML, OIDC / OpenID Connect, Multi-factor authentication, Passwords, API keys, Registration, AI assistants (MCP), AI assistant connections, Connected apps across the help desk |
| `/admin/settings/privacy` | `PrivacySettingsPage.tsx` | Ticket visibility, Available queue, Audit log, Privacy |

(src: frontend/src/pages/admin/settings/settings-pages.test.tsx#PAGES) (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"Features has one tab, SLA") (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"Templates holds the template list under the h2")

Every page except Email templates calls `useSettingsDraft` and `useLeaveGuard` and draws a `SaveBar`. The Available queue section is `frontend/src/components/admin/AvailableQueueSection.tsx` and has its own save; the File size section is `frontend/src/components/admin/AttachmentSizeLimitSection.tsx`, fed by `AttachmentSizeSection.tsx`. The Authentication page sends its save bar through `useConnectionsSwitchOff` and so can ask a question before it saves.

### The settings sections

One row for each file in `frontend/src/pages/admin/settings/sections` that draws a section, with the keys it reads from the draft or edits. Defaults and meaning of each key are in [[settings-keys]].

| File | Keys, and what the section does |
|---|---|
| `TicketsSection.tsx` | `ticket_prefix` (shown as `GHD` when unset, upper-cased as typed, at most 8 characters), `users_show_items`, then copy recipients: `ticket_cc_enabled`; `ticket_cc_attachments_enabled` (the row appears only while `ticket_cc_enabled` is on); and four limits, each showing its default when nothing is stored: `ticket_cc_max_per_ticket` (1 to 25, default 10), `ticket_cc_adds_per_hour` (1 to 50, default 10), `ticket_cc_new_per_address_per_day` (1 to 20, default 3) and `ticket_cc_guest_adds_per_day` (4 to 1000, default 100). See [[copy-recipients]]. |
| `TicketLifecycleSection.tsx` | `reopen_window_days` (0 or more), `closed_reopen_policy` (Off, Admins only, Staff and admins; the select shows Off when unset) and `reopen_target_status_name` (the active, non-system statuses read with `listStatuses`). |
| `UpdatesSection.tsx` | `update_check_enabled`, with the label and detail from `@/lib/updateCheck`. |
| `SLASection.tsx` | `sla_enabled`; while it is on, `SLAPoliciesSection.tsx` is shown below the switch. |
| `SLAPoliciesSection.tsx` | The SLA policy list and its add and edit form (name, priority, category, response and resolution targets in minutes; a new form starts at priority medium, 480 and 2880). It has its own requests (`listSLAPolicies`, `createSLAPolicy`, `updateSLAPolicy`, `deleteSLAPolicy`) and reads no draft key. |
| `IdentitySection.tsx` | `site_name`, `site_short_name` (the home screen name; at most 30 characters counted as code points after trimming, with a note past 12), and the logo, which uploads and deletes at once (`uploadLogo`, `deleteLogo`). |
| `IconSection.tsx` | The site icon: upload, change the background colour, remove. Each action is its own request and takes effect at once; it reads no draft key. |
| `StaffEmailSection.tsx` | The four administrator overrides `staff_email_assigned_override`, `staff_email_activity_override`, `staff_email_group_override` and `staff_email_sla_override`, each a select of "Use each person's choice" (`user`, shown when unset), "On for everyone" (`on`) and "Off for everyone" (`off`). The list `STAFF_EMAIL_SWITCHES` is exported so a test can pin its names to the profile labels. |
| `SLAAlertsSection.tsx` | `sla_alerts_enabled`. |
| `UploadsSection.tsx` | `attachment_allowed_types` (a textarea, one extension per line, lower-cased as typed; the built-in nine-extension default is shown, and not saved, while the key has never been set) and `attachment_mismatch_handling` (`refuse`, shown when unset, or `wrap`). |
| `AttachmentSizeSection.tsx`, `attachmentLimits.ts` | `attachment_max_mb` and `guest_attachment_max_mb`. `attachmentLimits` gives the page-wide limit as the draft when it is an integer from 1 to 100 and 25 otherwise, and an unsaved guest figure as the smaller of the draft and that limit. The guest reader's rule is none, or outside 1 to 100, is 5. |
| `MalwareScanningSection.tsx` | A read-only scanner status (policy, configured, reachable, effect, from `getSecurityWarnings`), `attachment_scan_address`, `attachment_scan_policy` (Do not scan, Scan and refuse while the scanner is down, Scan and accept while it is down; a disabled "Not set" option while the key is absent) and `attachment_infected_handling` (`refuse` or `quarantine`). |
| `ReputationSection.tsx` | Four provider toggles (`attachment_reputation_virustotal_enabled`, `attachment_reputation_metadefender_enabled`, `attachment_reputation_polyswarm_enabled`, `attachment_reputation_circl_enabled`), three write-only keys held outside the draft (`attachment_reputation_virustotal_key`, `attachment_reputation_metadefender_key`, `attachment_reputation_polyswarm_key`; CIRCL has none) and `attachment_reputation_refresh` (weekly, biweekly, monthly, quarterly or never; shown as biweekly when unset). See [[attachment-reputation]]. |
| `SubmissionsSection.tsx` | The guest position radio group (`GuestPositionGroup`), `guest_attachments_enabled`, `guests_show_types`, `guests_show_items`, `guest_attachment_max_mb`, `guest_attachment_max_per_ticket` (1 to 50, shown as 5 when unset) and `guest_attachment_uploads_per_hour` (1 to 30, shown as 3 when unset). It also reads `ticket_cc_enabled` and `ticket_cc_attachments_enabled` to decide when the three upload limits are usable. See [[guest-access]] and [[copy-recipients]]. |
| `SAMLSettingsSection.tsx` | `saml_enabled` ("Require SAML for staff and users", saved by Save changes) and the SAML form, which has its own query and save (`getSAMLConfig`, `saveSAMLConfig`), takes metadata as a URL or as XML (never both), and can regenerate the service provider certificate. See [[saml]]. |
| `OIDCSettingsSection.tsx` | The OIDC form: enabled, issuer URL, client id and client secret, with its own query and save (`getOIDCConfig`, `saveOIDCConfig`); the secret box is emptied after a save. It reads nothing from the draft. See [[oidc]]. |
| `MFASection.tsx` | `mfa_enabled`, `mfa_enforced_roles` and `passkey_required_roles`; the two role lists appear only while `mfa_enabled` is on. See below. |
| `PasswordsSection.tsx` | `password_rehash_grace_days` (1 to 365, shown as 30 when unset). |
| `APIKeysSettingsSection.tsx` | `staff_can_create_api_keys` and `api_key_max_lifetime_years` (a `LifetimeSlider`, with a step-up lock beside its heading). |
| `RegistrationSection.tsx` | `self_signup_enabled`; while it is on, `allowed_email_domains` (one a line, committed when the box loses focus) and `open_registration_enabled` (asks first; its description asks for the domain list to be cleared when a domain is listed). |
| `MCPSection.tsx` | `mcp_enabled`, shown on when the dump has no row for it. |
| `MCPConnectionsSection.tsx` | `mcp_connections_enabled` (off until saved on; it cannot be turned on while MCP is off or while the server says `BASE_URL` is not usable, but turning it off is never blocked) and `mcp_connection_redirect_hosts`, a list of places an app may return to, with four suggestion buttons. See [[mcp-connections]]. |
| `ConnectedAppsOrgSection.tsx` | Every connection across the help desk, grouped by app, with "Disconnect everyone from this app" (shown only for an app that has an id) and "Disconnect all connections". It reads no draft key, and works while the switch is off. |
| `TicketVisibilitySection.tsx` | `ticket_scope_enforced`. |
| `AuditLogSettingsSection.tsx` | `staff_can_view_ticket_change_history`, `staff_can_view_follow_audit` and `audit_retention_days` (0 when unset, 0 means keep everything). |
| `PrivacyMaskSection.tsx` | `audit_mask_requester_names` (`admin_log`, `ticket_log` or `everywhere`; shown as everywhere when unset). |

`EmailTemplatesTab.tsx` (570 lines, in `settings`, not `sections`) is the template list and editor on the Email page's Templates tab. The draft is checked by the server 400 ms after the last keystroke (`CHECK_DELAY_MS`), the open template is kept in the address as `?t=name`, and the HTML preview is an iframe with an empty `sandbox`. See [[email-templates]].

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `useSettingsDraft` | function | One settings page's draft and its save. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) |
| `SettingsDraft` | interface | What the hook returns: `isLoading`, `stored`, the readers `bool`, `num`, `str`, `strArr` and `has`, the writers `setBool`, `setNum`, `setStr`, `setStrArr` and `toggleStrArr`, the write-only `secret`, `setSecret`, `secretCleared` and `setSecretCleared`, `dirty`, `save`, `isPending`, `error`, `saved` and `warning`. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#SettingsDraft) |
| `buildSettingsPatch` | function | The body of one `PATCH /admin/settings`. (src: frontend/src/pages/admin/settings/buildSettingsPatch.ts#buildSettingsPatch) |
| `SettingsPageShell` | function | The layout, heading, description, tab bar and save warning around a page. (src: frontend/src/pages/admin/settings/SettingsPageShell.tsx#SettingsPageShell) |
| `SettingsTabs` | function | The tab bar of a page that has more than one address; after #594 a wrapper over the shared `LinkTabs` in `frontend/src/components/LinkTabs.tsx`. (src: frontend/src/pages/admin/settings/SettingsTabs.tsx#SettingsTabs) |
| `useLeaveGuard` | function | The "Leave without saving?" dialog. (src: frontend/src/pages/admin/settings/useLeaveGuard.tsx#useLeaveGuard) |
| `useConnectionsSwitchOff` | function | The "Also disconnect all N connections?" question. (src: frontend/src/pages/admin/settings/ConnectionsSwitchOff.tsx#useConnectionsSwitchOff) |
| `Toggle`, `SettingRow`, `SaveBar`, `StepUpLock`, `EmailStatusNote` | functions | The shared controls. (src: frontend/src/pages/admin/settings/primitives.tsx#SettingRow) (src: frontend/src/pages/admin/settings/primitives.tsx#StepUpLock) |
| `GuestPosition`, `guestPositionOf`, `guestLinksAllowed`, `guestPositionWrites` | type and functions | The guest position and the two keys behind it. (src: frontend/src/pages/admin/settings/guestPosition.ts#guestPositionWrites) |
| `GuestPositionGroup` | function | The three-radio group. (src: frontend/src/pages/admin/settings/GuestPositionGroup.tsx#GuestPositionGroup) |
| `attachmentLimits` | function | The overall and guest size limits as the pages show them. (src: frontend/src/pages/admin/settings/sections/attachmentLimits.ts#attachmentLimits) |

## Rules

1. Every administrator page route in the router has `beforeLoad: requireAdmin`, which sends anyone who is not an administrator to `/dashboard`: the 23 page routes of this folder. The two redirect routes, `/admin/settings` (to `/admin/settings/general`) and `/admin/email-templates` (to `/admin/settings/email/templates`, keeping the query), check nothing; the page they land on does. (src: frontend/src/router.tsx#requireAdmin) (test: frontend/src/router.settings-pages.test.tsx#"does not look at who is signed in: the page they land on does")
2. No page in the folder reads the signed-in person's role. The only two reads of `@/store/auth` are `UserDetailPage.tsx`, which compares the signed-in user's id with the page's id (`isOwnAccount`), and `APIKeysPage.tsx`, which reads `api_key_max_lifetime_years`. (src: frontend/src/pages/admin/UserDetailPage.tsx#UserDetailPage) (src: frontend/src/pages/admin/APIKeysPage.tsx#APIKeysPage)
3. A settings page edits a draft and saves one `PATCH` of what changed. A key's value is the first of four layers that has it: the operator's edits, the keys a save in flight carries, what an earlier save wrote when the fresh settings could not be fetched, and the settings as last fetched. An edit equal to the value under it is not a change. `dirty` is true when the patch a save would send is not empty, and is false while a save is pending. A second click on Save while one is in flight is ignored. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"ignores a second Save while one is in flight, and loses nothing")
4. `buildSettingsPatch` sends a key only when it differs from the dump (a key absent from the dump is always sent, and with no dump every key is sent). A key ending `_set` is never sent. A guest attachment limit above the page's per-file limit is sent held to it. A cleared write-only key is sent as an empty string and wins over a typed one; a typed one is sent trimmed; a blank typed one is not sent. (src: frontend/src/pages/admin/settings/buildSettingsPatch.ts#buildSettingsPatch) (test: frontend/src/pages/admin/settings/buildSettingsPatch.test.ts#"a cleared secret wins over a typed one")
5. The write-only keys the draft holds apart are the three reputation API keys. The OIDC client secret and the SAML key are not in the draft: the OIDC and SAML forms have their own save. (src: frontend/src/pages/admin/settings/sections/ReputationSection.tsx#ReputationSection) (src: frontend/src/pages/admin/settings/sections/OIDCSettingsSection.tsx#OIDCSettingsSection)
6. `useLeaveGuard` asks before a page whose draft is dirty is left. It covers every router navigation (sidebar, tab links, Back) and, through the browser's before-unload prompt, closing or reloading the tab. The dialog offers "Stay" and "Leave without saving". (src: frontend/src/pages/admin/settings/useLeaveGuard.tsx#useLeaveGuard) (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"prompts after an edit; Stay keeps the edit and the address")
7. The padlock beside a setting is shown when the key is in the `step_up` list that `GET /admin/settings/policy` returns. A policy that cannot be read, or is not the expected shape, means no padlocks and no failure. The policy is read once and kept (`staleTime: Infinity`). (src: frontend/src/pages/admin/settings/primitives.tsx#StepUpLock) (test: frontend/src/pages/admin/settings/settings-step-up.test.tsx#"shows no lock, and does not fail, when the policy cannot be read")
8. `MFASection` reads `getPostUpgrade` for the number of people who hold an authenticator app or a passkey, by role, and shows the total and the three role counts when the total is above zero (an answer without the split counts as nobody). When the stored `mfa_enabled` is on and the draft turns it off, a notice says that people who have a second step are still asked for it. A role that must use a passkey is shown ticked and dimmed under "Require MFA for roles" and its stored entry is not changed. (src: frontend/src/pages/admin/settings/sections/MFASection.tsx#MFASection) (src: frontend/src/api/admin.ts#getPostUpgrade) (test: frontend/src/pages/admin/settings/settings-mfa-holders.test.tsx#"with the setting off and three holders, says so and gives the split by role")
9. When a save turns `mcp_connections_enabled` from stored on to off, `useConnectionsSwitchOff` asks "Also disconnect all N connections?" (other wordings for one connection or an unknown count). "Yes" ends them all and then saves the switch; "No, keep them" saves the switch and ends nothing; "Cancel" sends nothing. If the disconnect fails, nothing is saved. With no connection to lose, or when the switch is not going from on to off, it saves at once. (src: frontend/src/pages/admin/settings/ConnectionsSwitchOff.tsx#useConnectionsSwitchOff) (test: frontend/src/pages/admin/settings-mcp-connections.test.tsx#"on No, saves the switch off and ends nothing") (test: frontend/src/pages/admin/settings-mcp-connections.test.tsx#"a failed disconnect is said in the dialog, and nothing is saved")
10. The guest position is read from two stored (or drafted) booleans: guest submission on is `submission`, else guest copies on is `cc`, else `off`. Choosing Off writes both keys false, Copy recipients only writes submission false and guest copies true, and Guest submission writes only `guest_submission_enabled` true and leaves `guest_cc_enabled` as it was. The group is a `fieldset` with three native radios, each described by its own text. (src: frontend/src/pages/admin/settings/guestPosition.ts#guestPositionOf) (src: frontend/src/pages/admin/settings/guestPosition.ts#guestPositionWrites) (test: frontend/src/pages/admin/settings/sections/SubmissionsSection.positions.test.tsx#"Copy recipients only writes guest submission false and guest copies true") (test: frontend/src/pages/admin/settings/guestPosition.test.ts#"guest submission leaves guest_cc_enabled out of the write")
11. "Guests may attach files" is unavailable outside the Guest submission position, and the three upload limits (size, files a ticket, uploads an hour) are usable while the guest upload switch is effective in that position, or `ticket_cc_enabled` and `ticket_cc_attachments_enabled` are both on. The limits' text says they also cover files a copy recipient uploads through its link. See [[copy-recipients]]. (src: frontend/src/pages/admin/settings/sections/SubmissionsSection.tsx#SubmissionsSection) (test: frontend/src/pages/admin/settings/sections/SubmissionsSection.positions.test.tsx#"the limits say they also cover files a copy recipient uploads through its link")
12. The Tickets section shows each copy-recipient limit at its default when nothing is stored (10, 10, 3 and 100) and saves a changed one under its own key. The ranges its inputs allow match the backend's bounds. See [[copy-recipients]]. (src: frontend/src/pages/admin/settings/sections/TicketsSection.tsx#TicketsSection) (src: backend/internal/domain/admin/settings.go#ValidTicketCCGuestAddsPerDay) (test: frontend/src/pages/admin/settings/sections/TicketsSection.cc.test.tsx#"shows the limits at their defaults when nothing is stored")
13. The copy uploads switch ("Allow file uploads from copy recipients") is shown only while "Allow copy recipients on tickets" is on, and is off until saved on. (src: frontend/src/pages/admin/settings/sections/TicketsSection.tsx#TicketsSection) (test: frontend/src/pages/admin/settings/sections/TicketsSection.cc.test.tsx#"hides the copy uploads switch while copy recipients are off")
14. A group can be archived and restored from the Groups page. Archiving asks first, with a dialog that says the group "can no longer be given new tickets, and new tickets are no longer routed to it", and sends `active: false`; restoring does not ask and sends `active: true`. An archived group is greyed and labelled "Archived". (src: frontend/src/pages/admin/GroupsPage.tsx#GroupRow) (test: frontend/src/pages/admin/groups-archive.test.tsx#"asks first, then sends active false") (test: frontend/src/pages/admin/groups-archive.test.tsx#"greys an archived group, labels it, and restores it without a dialog")
15. A group a ticket holds is refused deletion with `409 group_in_use`; the delete dialog then says tickets hold it and offers "Archive instead", which hands over to the archive dialog. Without that refusal the dialog says only a group that no ticket holds can be deleted, and its members and category links go with it. (src: frontend/src/pages/admin/GroupsPage.tsx#GroupsPage) (src: backend/internal/server/respond.go#handleError) (test: frontend/src/pages/admin/groups-archive.test.tsx#"a group a ticket holds is refused, and the dialog offers to archive it instead")
16. The category page's add-group picker offers active groups only; an archived group already in a node's scope stays listed, labelled "(archived)". The routing page's catch-all picker offers active groups only, plus the saved catch-all when it is archived, labelled "(archived)". (src: frontend/src/pages/admin/CategoriesPage.tsx#GroupsSubsection) (src: frontend/src/pages/admin/RoutingPage.tsx#RoutingPage) (test: frontend/src/pages/admin/categories-archived-group.test.tsx#"offers active groups only") (test: frontend/src/pages/admin/routing-archived-group.test.tsx#"names an archived catch-all, so the saved value is shown")
17. The audit page's entity-type dropdown offers the twelve entries of `ENTITY_TYPES`: ticket, user, group, sla_policy, category, type, item, custom_field, oauth_client, webhook, oauth_grant and oauth_connections. The entity type is chosen from that dropdown only; the page has no other input for it. (src: frontend/src/pages/admin/AdminAuditPage.tsx#ENTITY_TYPES) (test: frontend/src/pages/admin/AdminAuditPage.connections.test.tsx#"offers oauth_grant and oauth_connections as entity types, after the older ones") The test reads the options of the "Entity type" select and pins that the last two are `oauth_grant` and `oauth_connections`, and that choosing `oauth_grant` sends `entity_type: 'oauth_grant'`. No test pins the other ten entries, the count of twelve, or that the page has no other input for the entity type.
    > [!question] No test pins this.

    > [!question] The comment above `ENTITY_TYPES` reads `// Known entity types an audit entry can name today (audit.Entry.EntityType's own comment: "ticket", "user", "group", etc.) — a starting set, not an enum the server enforces. The filter still accepts any string typed directly; this is only what the dropdown offers.` The entity-type filter in the code is a `Select` whose options are the entries of `ENTITY_TYPES`, and no input in the page accepts a typed entity type.
18. A text search on the audit page says, when the server skipped the change details, to pick a date range of up to `DETAILS_SEARCH_MAX_DAYS` (90) days. The constant mirrors `DetailsSearchMaxDays` (90) in `backend/internal/domain/audit/audit.go`; the page's comment says a change to the server's value must be made here too. A `date_range_too_long` or `invalid_date_range` answer is shown as an alert in the filter panel. (src: frontend/src/pages/admin/AdminAuditPage.tsx#DETAILS_SEARCH_MAX_DAYS) (src: backend/internal/domain/audit/audit.go#DetailsSearchMaxDays) (test: frontend/src/pages/admin/AdminAuditPage.test.tsx#"asks for a date range when there is text and no range, and the server left the details out")
19. Disabling a person asks first and, once the owner's API keys are counted, says how many are deleted. Enabling asks nothing. (src: frontend/src/pages/admin/UserDetailPage.tsx#UserDetailPage) (test: frontend/src/pages/admin/user-disable-confirm.test.tsx#"asks first, and names how many keys go") (test: frontend/src/pages/admin/user-disable-confirm.test.tsx#"enabling needs no question")

## Edge cases

1. On the administrator's own account page the passkey list and Reset MFA are not offered, and the page points to the Account page, because the server refuses removing your own key or resetting your own MFA here (`409 own_account`). (src: frontend/src/pages/admin/UserDetailPage.tsx#UserDetailPage) (test: frontend/src/pages/admin/user-passkeys.test.tsx#"offers nothing on your own account, and points to the Account page")
2. A service account's page offers no password, MFA or passkey controls, hides the email field, can be set to staff or user and never admin, and deleting it shows the `service_account` refusal with a link to the OAuth clients page. (src: frontend/src/pages/admin/UserDetailPage.tsx#UserDetailPage) (test: frontend/src/pages/admin/user-detail-service-account.test.tsx#"offers no password, MFA or passkey controls") (test: frontend/src/pages/admin/user-detail-service-account.test.tsx#"hides the email field, which the system made") (test: frontend/src/pages/admin/user-detail-service-account.test.tsx#"can be set to staff or user, never admin") (test: frontend/src/pages/admin/user-detail-service-account.test.tsx#"shows the 409 message on delete, with a link to the OAuth clients page")
3. The Roles page disables the role select of every administrator row. `currentUserRole` is computed as `users.find((u) => u.role === 'admin')?.role ?? 'admin'`, which is `'admin'` whether or not an administrator is on the page, and `isCurrentAdmin` is `user.role === 'admin' && currentUserRole === 'admin'`. An administrator's role is changed from the user detail page, whose Role select is not disabled for an administrator. (src: frontend/src/pages/admin/RolesPage.tsx#RoleRow) (src: frontend/src/pages/admin/RolesPage.tsx#RolesPage)
   > [!question] No test pins this.

   > [!question] The comment above `isCurrentAdmin` reads `// Prevent the sole admin from demoting themselves via this UI.` The comment above `currentUserRole` reads `// Determine the currently logged-in user's role by finding the admin user with the most recently created account (rough heuristic — only used to protect the "sole admin" guard in RoleRow).` In the code the select is disabled for every administrator row, not only for a sole administrator, and the value `currentUserRole` yields is `'admin'` in every case.
4. A service account's role select on the Roles page does not offer `admin`. (src: frontend/src/pages/admin/RolesPage.tsx#RoleRow) (test: frontend/src/pages/admin/RolesPage.test.tsx#"does not offer a service user the admin role")
5. The Routing page offers only people who can be given work, unless they are already in the saved list; a saved person who cannot take work shows as ticked and labelled and can be unticked. A saved id that names nobody is dropped on save and the page says so. (src: frontend/src/pages/admin/RoutingPage.tsx#RoutingPage) (test: frontend/src/pages/admin/RoutingPage.test.tsx#"sends a suspended person back unchanged, and drops one who no longer exists, saying so")
6. When the settings read fails the page renders with an empty draft rather than failing. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"renders with an empty draft when the read fails")
7. A save refused with `email_required` says what an administrator can do: "Email is not set up, so signup and guest submission cannot be turned on: both send an email the person needs. Set SMTP_HOST and SMTP_FROM in docker/.env, restart the server, then try again." (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"says what an admin can do when email is not set up")
8. A refused save leaves every edit where it was, including a write-only key typed but not yet accepted. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"keeps every edit, and stays dirty, when the save is refused")
9. A service account's Disable control carries the text "Stops the OAuth client: its requests are refused until this is enabled again." (src: frontend/src/pages/admin/UserDetailPage.tsx#UserDetailPage) (test: frontend/src/pages/admin/user-detail-service-account.test.tsx#"can still be disabled")
9a. Disabling a service account asks nothing: the dialog that counts API keys is only for a person, and a service account is stopped or restarted at once. (src: frontend/src/pages/admin/UserDetailPage.tsx#UserDetailPage)
   > [!question] No test pins this.

## What is not in this folder

- The passkey click flow for adding a passkey after a fresh proof (#750) is on the Account page and in `frontend/src/api/passkeys.ts`, not here. This folder only lists and removes another person's passkeys (`UserDetailPage.tsx`). See [[fe-pages]] and [[fe-api]].
- The copy-recipient components (`CCChips`, `CopiedOnCard`, `CanReplyBox`) and the guest ticket page (`GuestTicketViewPage`) are not here. They are in `frontend/src/components/ticket` and `frontend/src/pages`; see [[fe-components]], [[fe-pages]] and [[copy-recipients]]. What this folder holds of copies is the settings that switch them on and limit them (rules 10 to 13).
- The `frontend/e2e/copy-recipients.spec.ts` specification does not open any administrator page; a search of it for `admin` and `settings` finds nothing.

## Who calls it

- `frontend/src/router.tsx` mounts each of the 23 pages, each with `requireAdmin`; the two redirect routes check nothing themselves (see [[fe-pages]] for the table). (src: frontend/src/router.tsx#requireAdmin)
- `frontend/src/pages/AfterUpgradePage.tsx` imports `GuestPositionGroup` and `guestPositionOf` and `guestLinksAllowed`, so the wizard reads and writes the guest pair the same way as the Guest Access page. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
- The pages call `frontend/src/api/admin.ts` and the other API modules ([[fe-api]]).

## Tests

Counted by script (see "Counts"): 90 test files under the folder, 864 `it` and `test` call sites, none skipped (a search for `.skip`, `.only`, `.todo` and `.fails` finds none). Nothing was run for this note. The test titles cited above were opened and read.

- Pages: `UsersPage.test.tsx`, `users-service-accounts.test.tsx`, `GroupsPage.test.tsx`, `groups-archive.test.tsx`, `RolesPage.test.tsx`, `RoutingPage.test.tsx`, `routing-archived-group.test.tsx`, `CustomFieldsPage.test.tsx` (75 call sites), `custom-field-editor-hint.test.tsx`, and the `user-*.test.tsx` files and `admin-user-connections.test.tsx` for the user detail page.
- Categories: `categories-archive.test.tsx`, `categories-archived-group.test.tsx`, `categories-description.test.tsx`, `categories-field-labels.test.tsx`, `categories-field-link.test.tsx`, `categories-fields-errors.test.tsx`, `categories-fields-invalidation.test.tsx` and `categories-guest-fields.test.tsx`.
- Credentials and webhooks: `apikeys-*.test.tsx`, `api-keys-setting.test.tsx`, `api-key-lifetime-setting.test.tsx`, `oauth-clients-*.test.tsx`, `credential-forms.test.tsx`, `delete-already-gone.test.tsx` and `WebhooksPage.*.test.tsx` (the history, the paused state, the masked URL, the opt-in, the event types and the SLA events).
- Audit: `AdminAuditPage.test.tsx` (39 call sites), `AdminAuditPage.actor.test.tsx`, `AdminAuditPage.connections.test.tsx`, `AdminAuditPage.provenance.test.tsx`, `admin-audit-follow.test.tsx`, `audit-settings.test.tsx` and `audit-follow-setting.test.tsx`.
- No unit test imports `CannedResponsesPage.tsx`, `StatusesPage.tsx` or `TagsPage.tsx`. The Statuses page is opened by `frontend/e2e/axe-theme.spec.ts` ("admin: statuses"), and the Tags and Canned Responses pages are opened by `frontend/e2e/mobile-layout.spec.ts` and linked from `frontend/e2e/admin-nav-sections.spec.ts`.
- Settings, helpers: in `settings/`, ten files: `buildSettingsPatch.test.ts`, `ConnectionsSwitchOff.test.tsx`, `EmailTemplatesTab.preview-safety.test.ts`, `guestPosition.test.ts`, `GuestPositionGroup.test.tsx`, `primitives.test.tsx`, `settings-mfa-holders.test.tsx`, `settings-pages.test.tsx` (each page's sections, what each page saves, the leave guard), `settings-step-up.test.tsx` and `useSettingsDraft.test.tsx` (the draft layers). The email template editor is tested by `frontend/src/pages/admin/EmailTemplatesPage.test.tsx`, which has no page of that name beside it.
- Settings, sections: in `settings/sections/`, seven files: `ConnectedAppsOrgSection.test.tsx`, `IconSection.test.tsx`, `MCPConnectionsSection.test.tsx`, `MCPSection.test.tsx`, `staff-email-mirror.test.ts`, `SubmissionsSection.positions.test.tsx` and `TicketsSection.cc.test.tsx`. The other sections are tested from the top of the folder by behaviour-named files: `settings-*.test.tsx`, `saml-*.test.tsx`, `attachment-security-settings.test.tsx`, `guest-attachments-setting.test.tsx`, `password-grace-settings.test.tsx`, `home-screen-name.test.tsx`, `logo-uploader.test.tsx`, `scanner-status.test.tsx`, `sla-policy-form.test.tsx` and `cti-choice-settings.test.tsx`.
- Router guards for these pages: `frontend/src/router.settings-pages.test.tsx` (the nine settings pages and the two old addresses), `frontend/src/router.audit-guard.test.tsx`, `frontend/src/router.webhooks-guard.test.tsx` and `frontend/src/router.email-templates-guard.test.tsx`. Of the other administrator pages, only `/admin/users` is compared, through the audit guard test. A search of the router tests finds no guard test for `/admin/users/$id`, `/admin/groups`, `/admin/roles`, `/admin/categories`, `/admin/statuses`, `/admin/tags`, `/admin/canned-responses`, `/admin/custom-fields`, `/admin/api-keys`, `/admin/oauth-clients` and `/admin/routing`.
- Playwright specs that open administrator pages (from a search for `/admin/` in `frontend/e2e`): `admin-nav-sections.spec.ts`, `after-upgrade.spec.ts`, `axe-theme.spec.ts`, `branding-icon.spec.ts`, `categories-archive.spec.ts`, `connected-apps.spec.ts`, `cti-choice.spec.ts`, `cti-description.spec.ts`, `custom-fields.spec.ts`, `email-templates.spec.ts`, `mobile-layout.spec.ts`, `saml-server-problem.spec.ts` and `saml-settings.spec.ts`. These are described in [[end-to-end-and-csp-tests]].

## Chapters it serves

- [[users-and-user-management]], [[groups-and-scope]], [[capability-table]] (roles).
- [[ticket-model-and-statuses]], [[tags]], [[canned-responses]], [[custom-fields]], [[cti-classification]] (catalogue, tags, responses and fields).
- [[api-keys]], [[oauth-clients-and-service-users]], [[mcp-connections]] (credentials and connections).
- [[webhooks]] and [[email-templates]] (the webhook and template pages), and [[notifications-and-email]] (the staff email settings).
- [[audit]] (the audit log page).
- [[copy-recipients]] (the settings that switch copies on and limit them).
- [[settings]] and [[settings-keys]] (the settings pages), [[settings-shell-and-drafts]], [[branding-and-site-icon]], [[attachment-scanning]], [[attachment-reputation]], [[guest-access]], [[saml]] (the SAML settings) and [[oidc]].
- [[moc-frontend]].

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every page and settings page is named by path (C7)
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] Each settings page's keys are listed in the sections table and in [[settings-keys]] (C4)
- [ ] Twenty-three page routes guarded with `requireAdmin`; the two old addresses redirect without a check
- [ ] A settings page edits a draft, saves only what changed, and asks before it is left dirty
- [ ] Archive and restore on groups, with the `group_in_use` route to "Archive instead", and archived groups kept out of the catalogue and routing pickers

## Open questions

None recorded for this note beyond the two callouts under rule 17 and edge case 3.

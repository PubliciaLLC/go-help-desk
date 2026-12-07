---
title: "Review: fe-pages-admin (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: fe-pages-admin (recheck)

Second-pass accuracy review of [[fe-pages-admin]] at the pinned commit, after the fixes for the first review ([[fe-pages-admin-review]]). Reviewer: Fable. Not a zero-tolerance area; the one authorisation claim (the route guard) was held to zero tolerance.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Both first-round fixes are applied and true in `router.tsx` and in the folder. One example in the Tests section is IMPRECISE.

The accuracy bar is met. The rebuild bar is not, and this is said plainly: none of the five first-round gaps was filled. The note still says of `useSettingsDraft.ts` "Its body was not read in full" and of `ConnectionsSwitchOff.tsx` "Its behaviour was not read", and the 27 files under `settings/sections` are still not listed. The draft model is the one piece of behaviour this folder owns. The fixes below give text for it, read from the code, so the next pass can close the gap without a rewrite.

Counts: 19 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Method: files read at the worktree HEAD (the pinned commit). Counts redone with `find`, `ls` and `wc -l`. Files opened: `frontend/src/router.tsx` (every `/admin` route and its `beforeLoad`), `useLeaveGuard.tsx` and `buildSettingsPatch.ts` (whole), `useSettingsDraft.ts` (the interface and the layers comment), `ConnectionsSwitchOff.tsx` (the header and `save`), the test names of `settings-pages.test.tsx`. No test was run.

## First-round findings

| # | First-round finding | Fixed | Evidence in code |
|---|---|---|---|
| 1 | Not every `/admin` route has `requireAdmin`: the two redirects do not | yes, in both sentences | 25 `/admin` routes; 23 have `beforeLoad: requireAdmin`; `/admin/settings` and `/admin/email-templates` have a `beforeLoad` that only throws a redirect; router comment: "redirect does not check the user: the page it lands on does" |
| 2 | Not every page has a unit test | yes | `CannedResponsesPage`, `StatusesPage` and `TagsPage` appear in no file under `frontend/src` or `frontend/e2e` except their own source and `router.tsx` |

## Claims (new sample)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Fifteen non-test files at the top level, as named | TRUE | `find -maxdepth 1`: 15, same names. `FieldFormHint.tsx` is a helper, so "fifteen page files" in the line under the title is loose; the Files section says "fifteen files" | none |
| 2 | Eighteen named files in `settings` and a `sections` subfolder | TRUE | `ls`: the same 18 non-test names | none |
| 3 | Forty-five non-test files in the settings folder | TRUE | `find`: 45 (18 and 27) | none |
| 4 | Every administrator page route has `requireAdmin` (Responsibility, added text) | TRUE | the 23 routes: users, user detail, groups, roles, categories, statuses, nine settings pages, audit, tags, canned responses, custom fields, API keys, OAuth clients, webhooks, routing | none |
| 5 | `requireAdmin` is a role check | TRUE | `requireAuth`, then a redirect to `/dashboard` unless `user.role` is `admin` | none |
| 6 | The two redirect routes are `/admin/settings` and `/admin/email-templates` (added text) | TRUE | they redirect to `/admin/settings/general` and `/admin/settings/email/templates` | none |
| 7 | The settings pages share a draft model and a leave guard (Responsibility) | TRUE | now read: `useSettingsDraft` returns one `SettingsDraft` per page; `useLeaveGuard` takes its `dirty` flag | none |
| 8 | `useLeaveGuard.tsx` warns before a page is left with unsaved changes | TRUE | `useBlocker` with `shouldBlockFn: () => draft.dirty` and `enableBeforeUnload`; a "Leave without saving?" dialog | none |
| 9 | `buildSettingsPatch.ts` turns the changed draft into the body of the `PATCH` | TRUE | only keys whose value differs from the stored dump are sent | none |
| 10 | `ConnectionsSwitchOff.tsx` is a helper for the MCP connections switch | TRUE | key `mcp_connections_enabled`; it asks whether to disconnect all connections when the switch goes off | none |
| 11 | `SettingsTabs.tsx` and `SettingsPageShell.tsx` exist as the shared frame | TRUE | both present (44 and 60 lines); bodies not read | none |
| 12 | The pages call `frontend/src/api/admin.ts` | TRUE | 14 of the 15 top-level files import `@/api/admin` | none |
| 13 | The top-level pages are not imported from here (Imports) | TRUE | grep for `@/pages/<Name>` in non-test files of the folder: none | none |
| 14 | Behaviour-named tests: `categories-*`, `apikeys-*`, `user-*` (Tests, added text) | TRUE | seven `categories-*`, three `apikeys-*`, six `user-*` files | none |
| 15 | `UsersPage.test.tsx`, `GroupsPage.test.tsx`, `RolesPage.test.tsx`, `RoutingPage.test.tsx` | TRUE | present | none |
| 16 | Five `oauth-clients-*.test.tsx` files | TRUE | audit-link, last-used, rotate, scope-picker, service-user | none |
| 17 | `AdminAuditPage.*.test.tsx`: actor, connections, provenance | TRUE | three, and the plain one | none |
| 18 | "`settings/` has its own tests, for example the Email and Authentication settings" (Tests) | IMPRECISE | the folder's seven test files are `buildSettingsPatch.test.ts`, `ConnectionsSwitchOff.test.tsx`, `EmailTemplatesTab.preview-safety.test.ts`, `primitives.test.tsx`, `settings-pages.test.tsx`, `settings-step-up.test.tsx` and `useSettingsDraft.test.tsx`. None is named for the Authentication settings; `settings-pages.test.tsx` covers the Email tabs among others | see fix 1 |
| 19 | The page list in Responsibility | TRUE | fourteen pages match the fifteen files less `FieldFormHint.tsx` | none |

## Gaps

Still open from the first review:

- The draft model. See fix 2.
- The leave guard's reach. See fix 3.
- `ConnectionsSwitchOff.tsx`. See fix 4.
- The 27 files under `settings/sections` are not listed. Non-test names at the pinned commit: `APIKeysSettingsSection.tsx`, `attachmentLimits.ts`, `AttachmentSizeSection.tsx`, `AuditLogSettingsSection.tsx`, `ConnectedAppsOrgSection.tsx`, `IconSection.tsx`, `IdentitySection.tsx`, `MalwareScanningSection.tsx`, `MCPConnectionsSection.tsx`, `MCPSection.tsx`, `MFASection.tsx`, `OIDCSettingsSection.tsx`, `PasswordsSection.tsx`, `PrivacyMaskSection.tsx`, `RegistrationSection.tsx`, `ReputationSection.tsx`, `SAMLSettingsSection.tsx`, `SLAAlertsSection.tsx`, `SLAPoliciesSection.tsx`, `SLASection.tsx`, `StaffEmailSection.tsx`, `SubmissionsSection.tsx`, `TicketLifecycleSection.tsx`, `TicketsSection.tsx`, `TicketVisibilitySection.tsx`, `UpdatesSection.tsx`, `UploadsSection.tsx`.
- No rule or edge case is stated. The note is an index of file names.

New:

- The SLA sections (`SLASection.tsx`, `SLAPoliciesSection.tsx`, `SLAAlertsSection.tsx`) and the OIDC section live here; "Chapters it serves" names neither [[sla-tracking]] nor [[oidc]].
- Many top-level test files are named for a setting, not a page (`settings-*.test.tsx`, `saml-*.test.tsx`, `EmailTemplatesPage.test.tsx`). The Tests section does not say so.

## Diagram check

No diagram in the note.

## Required fixes

1. Tests, last bullet.

   Old text:

   ````text
   - `frontend/src/pages/admin/settings/` has its own tests, for example the Email and Authentication settings (not listed).
   ````

   New text:

   ````text
   - `frontend/src/pages/admin/settings/` has seven test files: `buildSettingsPatch.test.ts`, `ConnectionsSwitchOff.test.tsx`, `EmailTemplatesTab.preview-safety.test.ts`, `primitives.test.tsx`, `settings-pages.test.tsx` (each page's sections, what each page saves, the leave guard), `settings-step-up.test.tsx` and `useSettingsDraft.test.tsx`.
   ````

2. Settings draft, first bullet.

   Old text:

   ````text
   Its body was not read in full for this note.
   ````

   New text:

   ````text
   Each settings page has one draft. A key's value is the first of four layers that has it: the operator's edits, the keys a save in flight carries, what an earlier save wrote when the fresh settings could not be fetched, and the settings as last fetched. An edit equal to the value under it is not a change. `dirty` is true when the patch a save would send is not empty. Write-only values (the three reputation API keys) are held apart from the draft.
   ````

3. Settings draft, `useLeaveGuard.tsx` bullet.

   Old text:

   ````text
   `useLeaveGuard.tsx` warns before a page is left with unsaved changes
   ````

   New text:

   ````text
   `useLeaveGuard.tsx` asks before a page whose draft is dirty is left. It covers every router navigation (sidebar, tab links, Back) and, through the browser's before-unload prompt, closing or reloading the tab. The dialog offers "Stay" and "Leave without saving"
   ````

4. Settings draft, `ConnectionsSwitchOff.tsx` bullet.

   Old text:

   ````text
   Its behaviour was not read.
   ````

   New text:

   ````text
   When a save turns `mcp_connections_enabled` from on to off, it first asks "Also disconnect all N connections?". Yes ends them all and then saves the switch; No saves the switch and ends nothing; Cancel sends nothing. If the disconnect fails, nothing is saved.
   ````

   Also add to the `buildSettingsPatch.ts` bullet: "Only changed keys are sent. A key ending `_set` is never sent. A cleared write-only key is sent as an empty string, and a typed one is sent trimmed."

## Not checked

- No test was run. No page body was read. The bodies of `SettingsTabs.tsx`, `SettingsPageShell.tsx` and the section files were not read. The second half of `useSettingsDraft.ts` (the save mutation) was read only for the names of the queries it invalidates.

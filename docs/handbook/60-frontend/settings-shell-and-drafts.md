---
title: Settings shell, drafts and the leave guard
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - frontend/src/pages/admin/settings/**
  - frontend/src/api/settingsPolicy.ts
  - frontend/src/api/admin.ts
  - frontend/src/lib/attachmentLimit.ts
  - frontend/src/router.tsx
design_sections:
  - Settings pages under System (#674)
  - The page shell and tabs
  - "State: one draft per page"
migrations: []
openapi_tags: []
aliases: [settings draft, leave guard, PATCH admin settings]
---
# Settings shell, drafts and the leave guard

The System settings are split across nine pages, each at its own address. All of them read the one settings dump, keep one draft of the edits, and save with one `PATCH /admin/settings`. The shell draws the layout and the save warning. A leave guard asks before a page with unsaved edits is left. This note covers the shell, the draft's layers and rules, the patch that is sent, the write-only secrets, the step-up lock, and the leave guard. The server side of the settings table is in [[settings-keys]] and [[adr-0019-settings-one-table]].

**Spec:** `DESIGN.md`, section "Settings pages under System (#674)" and its sub-sections "Sidebar", "The page shell and tabs", "State: one draft per page" and "Phone layout". The rules here come from the code. DESIGN.md wins on conflict.

## Scope

In: the nine settings pages and their shell, the tab bar, the settings draft hook, the patch builder, the write-only secrets, the step-up lock, the save warning, and the leave guard.
Out: the sections that draw each setting's controls (`pages/admin/settings/sections/*`, see [[fe-pages-admin]]); the settings' meaning and defaults ([[settings-keys]]); the server's policy table, which decides which keys need a fresh proof ([[fresh-proof-reauth]]); the routes ([[routing-and-guards]]).

## Concepts

- **Settings dump**: the object `GET /admin/settings` returns. It holds the value of every setting that is set (an unset setting is absent from it), and a `<key>_set` entry for each write-only secret. For a machine credential the single sign-on rows are left out (rule 33).
- **Draft**: the values the page shows: the dump, with the layers in rule 3 applied over it.
- **Write-only secret**: a setting whose value the server never returns. The page sends it only when the person types one or asks for it to be removed. See [[glossary#Write-only secret]].
- **Step-up key**: a setting whose save asks the person to confirm it is them. See [[glossary#Step-up]].

## Data

Not applicable: the page holds no tables. The settings table is in [[data-instance-and-misc]].

## Rules

1. Each settings page renders `SettingsPageShell`, which draws the layout, the title as an `h1`, one description line, the line "Changes here need a signed-in browser session; an API key or OAuth client cannot make them.", the tab bar when the page has tabs, the save warning, and the children. (src: frontend/src/pages/admin/settings/SettingsPageShell.tsx#SettingsPageShell)
2. While the draft is loading, the shell shows a spinner in place of the warning and the children, so no section mounts on an empty draft. (src: frontend/src/pages/admin/settings/SettingsPageShell.tsx#SettingsPageShell) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"is still loading in the render where the data first appears, when nothing was cached")
3. The draft's value for a key is the first layer that has it, in this order: the operator's edits; the save in flight (`sent`); the values a save wrote when its fresh settings could not be fetched (`saved`); the settings dump. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#baseValue)
4. An edit that equals the value under it is not an edit. Setting a key back to its base value removes the edit, so the key is no longer held. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#withoutNoopEdits) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"does not hold an edit that was put back, so another change to that key is followed")
5. While a save is in flight, every key it carries is held as an edit, whatever its value, because the save may be refused. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#inFlightKey) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"keeps an edit made while a save is pending, and stays dirty for it")
6. A key that the operator did not edit follows a refetched dump. A key that the operator did edit keeps its edit. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"keeps an unsaved edit when the dump is refetched") (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"lets a key that was not edited follow a refetch")
7. `dirty` is true when the patch the page would send is not empty and no save is pending. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"is dirty after an edit, and again clean when the edit is put back") (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"is not dirty while the save is pending, nor after the save and the refetch")
8. `save()` sends one patch at a time. A second call while one is in flight does nothing. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"ignores a second Save while one is in flight, and loses nothing")
9. `buildSettingsPatch` sends only the keys whose JSON value differs from the dump. A key absent from the dump is always sent. Keys ending in `_set` are never sent. (src: frontend/src/pages/admin/settings/buildSettingsPatch.ts#buildSettingsPatch) (test: frontend/src/pages/admin/settings/buildSettingsPatch.test.ts#"an unchanged key is not sent") (test: frontend/src/pages/admin/settings/buildSettingsPatch.test.ts#"*_set keys are never sent") (test: frontend/src/pages/admin/settings/buildSettingsPatch.test.ts#"a key absent from the dump is sent")
10. An array is compared by its JSON text, so an array set again to the same entries is not sent. (test: frontend/src/pages/admin/settings/buildSettingsPatch.test.ts#"an array equal to the dump under JSON.stringify is not sent")
11. A typed write-only secret is sent trimmed. A blank one is not sent. A cleared one is sent as the empty string, and a cleared secret wins over a typed one. (src: frontend/src/pages/admin/settings/buildSettingsPatch.ts#buildSettingsPatch) (test: frontend/src/pages/admin/settings/buildSettingsPatch.test.ts#"a typed secret is sent trimmed") (test: frontend/src/pages/admin/settings/buildSettingsPatch.test.ts#"a cleared secret wins over a typed one")
12. Write-only secrets are not in the draft. They are held by setting key in two maps, the typed values and the cleared flags, so one field cannot paste a value into another setting. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"keeps a write-only key typed while a save was in flight, if the save did not carry it")
13. After a save, a write-only key the save carried is cleared from the field, unless the person typed it again since. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"clears the write-only key the save carried, but not what was typed over it afterwards")
14. A guest attachment figure above the per-file limit is sent held to that limit (`shownAttachmentMaxMB`). The server would otherwise refuse the whole figure. (src: frontend/src/pages/admin/settings/buildSettingsPatch.ts#buildSettingsPatch) (src: frontend/src/lib/attachmentLimit.ts#shownAttachmentMaxMB) (test: frontend/src/pages/admin/settings/buildSettingsPatch.test.ts#"a guest figure above the overall limit is sent as the overall limit")
15. A refused save leaves every edit where it was, and the keys it carried go back to edits with the values sent. The error text is shown. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"keeps every edit, and stays dirty, when the save is refused")
16. When a save is refused with `email_required`, the message says that email is not set up, names `SMTP_HOST` and `SMTP_FROM`, and says to set them in `docker/.env` and restart the server. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"says what an admin can do when email is not set up")
17. A saved change clears the edits it carried, then the page asks for the settings again and waits for the answer before the save counts as done. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"clears the edited marks after a successful save, so the next refetch is followed")
18. A save that went through, whose fresh settings could not be fetched, keeps showing what was saved. The page is not dirty over it, and the next dump takes over. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"still shows what was saved, is not dirty, and is taken over by the next fetch")
19. After a successful save, the page invalidates the query keys `site-config`, `security-warnings` and `me`, and the settings key. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (see [[api-client-and-data]], rule 26)
20. A warning that the server returns with a successful save (the PATCH answers `200` with a warning instead of `204`) stays on the page until the next save. When the save turned ticket scope on, the warning links to the OAuth clients page. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (src: frontend/src/pages/admin/settings/SettingsPageShell.tsx#SettingsPageShell)
21. The step-up lock is shown beside a setting whose key is in the server's `step_up` list. The list comes from `GET /admin/settings/policy`, is read once and kept (`staleTime: Infinity`, no retry). A policy that cannot be read, or is not the shape asked for, gives no locks. (src: frontend/src/pages/admin/settings/primitives.tsx#useStepUpKeys) (src: frontend/src/pages/admin/settings/primitives.tsx#StepUpLock) (src: frontend/src/api/settingsPolicy.ts#getSettingsPolicy) (test: frontend/src/pages/admin/settings/settings-step-up.test.tsx#"marks the fields whose key the server lists, and only those")
22. The lock reads "Saving this asks you to confirm it's you if it has been more than 15 minutes since you last did" in its tooltip and accessible name. (src: frontend/src/pages/admin/settings/primitives.tsx#StepUpLock) (test: frontend/src/pages/admin/settings/settings-step-up.test.tsx#"explains itself to a pointer as well as to a screen reader")
23. `useLeaveGuard` blocks every router navigation while the draft is dirty, and sets the browser's `beforeunload` prompt for closing or reloading the tab. It shows the dialog "Leave without saving?" with the buttons "Stay" and "Leave without saving". (src: frontend/src/pages/admin/settings/useLeaveGuard.tsx#useLeaveGuard) (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"prompts after an edit; Stay keeps the edit and the address")
24. Leaving with the dialog's confirm button goes on to the address that was asked for. (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"Leave navigates")
25. Moving between two settings pages with unsaved edits prompts, and after Leave the next page shows the stored value. (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"Notifications to Templates prompts; after Leave, Notifications shows the stored value")
26. No prompt is shown when there are no edits. (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"does not prompt with no edits")
27. The tab bar's links are real links, one address per tab, with the current tab marked `aria-current="page"`. A tab is current when the pathname is exactly its address, and the query string is ignored. (src: frontend/src/pages/admin/settings/SettingsTabs.tsx#SettingsTabs) No test pins `aria-current` or the exact-match rule.
28. The Email and Email Templates pages pass one shared list, `EMAIL_TABS`, to the shell's tab bar. (src: frontend/src/pages/admin/settings/emailTabs.ts#EMAIL_TABS)
29. The nine settings routes are `/admin/settings/general`, `features`, `branding`, `email`, `email/templates`, `attachments`, `guest-access`, `authentication` and `privacy`. Each is admin-only. `/admin/settings` redirects to General. (src: frontend/src/router.tsx#adminSettingsGeneralRoute) (see [[routing-and-guards]], rules 11 and 12)
30. Eight of the nine pages use `useSettingsDraft` and `useLeaveGuard`. The Email Templates page uses the shell only, so it has no draft and no leave guard. (src: frontend/src/pages/admin/settings/EmailTemplatesSettingsPage.tsx#EmailTemplatesSettingsPage) (src: frontend/src/pages/admin/settings/useLeaveGuard.tsx#useLeaveGuard)

31. The `saved` flag is true after a successful save and false again after 2,500 ms. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft)
32. The draft's accessors read the layered draft as follows. `bool` is `Boolean(value)`. `num` is `Number(value ?? 0)`. `str` is `String(value ?? '')`. `strArr` returns an array as it is, splits a non-empty string on commas (an older store wrote a comma list), and returns `[]` otherwise. `has` is true when the key is present in the draft, whatever its value. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#asStrArr)
33. The dump is the session's read. A machine credential (an API key or an OAuth client) does not get the session-only rows, which are the SAML and OIDC configuration keys, and it does not get their `<key>_set` flags either. The server filters them in `handleGetSettings`, using the `SessionRead` flag of each policy row. The page itself is always read in a session, so the draft never lacks these keys; the filter matters only to a machine credential calling the route directly. The REST parity golden pins it: the key list of `GET /api/v1/admin/settings` for the caller `admin_key:settings:read` holds no `saml_` or `oidc_` key, while the administrator's holds them, and `TestParityMatrix_REST` compares the key list. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings) (src: backend/internal/domain/admin/settings.go#SettingPolicy) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)

## Edge cases

1. A page opened while the dump is already cached is seeded in its first render. (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"is seeded in the first render when the dump was already cached")
2. A read that fails renders an empty draft. (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"renders with an empty draft when the read fails")
3. A key set to a new value during a save, and then back to its value before the save, is the last word and is saved next. (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"a key set back to its pre-save value during the save is the last word, and saves next")
4. An edit made during a save that equals what was sent is not an edit. (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"an edit made equal to what was sent, during the save, is not an edit")
5. A refused save after one whose fetch failed keeps only what it sent as unsaved. What the earlier save wrote is not an edit. (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"keeps only what it sent as unsaved; what the earlier save wrote is not an edit")
6. A removal save also discards the write-only key typed under it, and an unrelated Save then sends nothing for it. (test: frontend/src/pages/admin/settings/useSettingsDraft.test.tsx#"a removal save also discards the key typed under it, and an unrelated Save then sends nothing for it")
7. The General page sends exactly the edited key. (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"General sends exactly the edited key")
8. Saving one edit on the Uploads page does not send the list of another. (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"saving another Uploads edit does not send the list")
9. When the policy cannot be read, no lock is shown and the page does not fail. (test: frontend/src/pages/admin/settings/settings-step-up.test.tsx#"shows no lock, and does not fail, when the policy cannot be read")
10. The Templates list is on the Email Templates page's heading level 2. (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"Templates holds the template list under the h2")

## Flows

```mermaid
sequenceDiagram
    participant P as Settings page
    participant D as useSettingsDraft
    participant Q as Query cache
    participant S as PATCH /admin/settings
    P->>D: save()
    D->>D: buildSettingsPatch(base, draft, secrets, cleared)
    D->>D: layer sent = keys in patch that are edits
    D->>S: updateSettings(patch)
    alt 2xx
        S-->>D: ok (maybe a warning)
        D->>Q: invalidate site-config, security-warnings, me
        D->>Q: refetch admin settings (awaited)
        Q-->>D: fresh dump, or fetch failure
        D->>D: edits without sent; sent cleared; saved layer if fetch failed
    else refused
        S-->>D: error
        D->>D: sent keys go back to edits; error text shown
    end
```

Caption: one save from the page's button to the refetch, and the two outcomes. (src: frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft) (src: frontend/src/pages/admin/settings/buildSettingsPatch.ts#buildSettingsPatch)

## Interfaces

### REST

- `GET /admin/settings` (`getSettings`) and `PATCH /admin/settings` (`updateSettings`), in `frontend/src/api/admin.ts`. The PATCH body is the object `buildSettingsPatch` returns. See [[route-map]] for the operation IDs.
- `GET /admin/settings/policy` (`getSettingsPolicy`), in `frontend/src/api/settingsPolicy.ts`.

### MCP tools

Not applicable: the settings pages are not reachable through MCP. Changes need a signed-in browser session, as the shell's line says.

### UI

- `frontend/src/pages/admin/settings/SettingsPageShell.tsx#SettingsPageShell`: the shell.
- `frontend/src/pages/admin/settings/SettingsTabs.tsx#SettingsTabs`: the tab bar.
- `frontend/src/pages/admin/settings/useSettingsDraft.ts#useSettingsDraft`: the draft.
- `frontend/src/pages/admin/settings/useLeaveGuard.tsx#useLeaveGuard`: the leave guard and its dialog.
- `frontend/src/pages/admin/settings/primitives.tsx#SettingRow`, `#SaveBar`, `#StepUpLock`: the shared row, save bar and lock.
- The nine pages: `GeneralSettingsPage`, `FeaturesSettingsPage`, `BrandingSettingsPage`, `EmailSettingsPage`, `EmailTemplatesSettingsPage`, `AttachmentSettingsPage`, `GuestAccessSettingsPage`, `AuthenticationSettingsPage` and `PrivacySettingsPage`, in `frontend/src/pages/admin/settings/`.

## Configuration

Settings keys: the keys each section writes are in `frontend/src/pages/admin/settings/sections/`. The keys and their defaults are in [[settings-keys]]. The guest figure clamp is the per-file limit (rule 14). Environment variables: none read by the page, but the `email_required` message names `SMTP_HOST` and `SMTP_FROM` (rule 16). See [[env-vars]].

## Events and audit

Not applicable: the page raises no events. Whether the server audits a `PATCH /admin/settings` is decided server-side and is not checked in this note; see [[audit]].

## Security notes

- Write-only secrets are not in the draft or the dump. The hook holds the typed values and the removal flags in its state until a save, and sends them only when typed or removed (rules 11 and 12).
- The shell's line says an API key or an OAuth client cannot make these changes. The server enforces that; the line is text, and no test in the frontend pins the server refusal. See [[capability-table]].
- The step-up lock is a hint. The server decides whether the proof is needed (see [[fresh-proof-reauth]]).

## Tests that pin it

- `frontend/src/pages/admin/settings/useSettingsDraft.test.tsx`: the draft's layers, the save and its refusals, the write-only keys, and the refetch.
- `frontend/src/pages/admin/settings/buildSettingsPatch.test.ts`: the patch rules, one case per row of its table.
- `frontend/src/pages/admin/settings/settings-pages.test.tsx`: the pages, the tabs and the leave prompt.
- `frontend/src/pages/admin/settings/settings-step-up.test.tsx`: the lock.

## Rebuild checklist

- [ ] C1 Not applicable: no tables; the settings table is in [[data-instance-and-misc]].
- [x] C2 Routes listed in rule 29 and [[routing-and-guards]]; the REST calls are named above.
- [ ] C3 Not applicable: no MCP tools.
- [x] C4 Settings and env vars named in Configuration.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events raised by the page.
- [x] C7 Shell, draft, guard and pages named by path.
- [x] C8 Tests named above.
- [x] C9 Related ADR: [[adr-0019-settings-one-table]].
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the four layers and their rules, the patch rules, the write-only secret rules, the save sequence, and the leave guard.

## Open questions

> [!question] The hook has one `eslint-disable` and `eslint-enable` pair for `react-hooks/set-state-in-effect`, around the effect that drops edits equal to a new dump. The comment says the rule was suppressed, not refactored, so the lint gate would not change how the forms behave. A rebuilder should read that comment before removing the pair.

> [!question] The settings pages do not show the server's `warning` after a save except in the shell's banner (rule 20). Whether a warning should also appear on the page that does not own the field is for the owner to say.

> [!question] DESIGN.md, section "State: one draft per page", says that after #674 "each page has its own draft" and a Save "sends only what was edited on that page". The code agrees: leaving a page discards its draft, and the leave guard makes the person choose first (rules 23 to 25). The note states this so that a rebuilder does not add a shared cache across pages.

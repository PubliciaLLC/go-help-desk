---
title: Post-upgrade wizard
type: chapter
area: features
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - frontend/src/pages/AfterUpgradePage.tsx
  - frontend/src/pages/admin/settings/GuestPositionGroup.tsx
  - frontend/src/pages/admin/settings/guestPosition.ts
  - frontend/src/lib/afterUpgrade.ts
  - frontend/src/router.tsx
  - backend/internal/server/handler_post_upgrade.go
  - backend/internal/database/setupstore/setupstore.go
  - backend/queries/users.sql
design_sections:
  - "Post-upgrade wizard (1.3.0)"
migrations: ["000044", "000052", "000067", "000079"]
openapi_tags: ['Admin: Settings']
aliases: [after-upgrade wizard, after upgrading to 1.3.0, post_upgrade_130_seen]
---
# Post-upgrade wizard

An install upgraded to 1.3.0 was never asked about the choices 1.3.0 added. The first
administrator who lands on the dashboard is sent to `/after-upgrade`, a short wizard with one
step per question. Each step shows today's setting, says what changed and lets the administrator
change it through the ordinary settings API. Finishing or skipping the last step records the
wizard as seen, and it does not show again. A fresh install never sees it, because setup records
it as seen.

**Spec:** `DESIGN.md`, section "Post-upgrade wizard (1.3.0)". This note maps the spec to the
code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the `post_upgrade_130_seen` flag, the dashboard redirect, the `/after-upgrade` route and
page, its steps and how each saves, and `GET /api/v1/admin/post-upgrade`.
Out: what each setting does once saved (linked per step below); the settings registry and PATCH
validation ([[settings]], [[settings-keys]]); setup, which writes the flag on a fresh install
([[setup-and-first-run]]); copy recipients themselves ([[copy-recipients]]); the guest position
and guest links ([[guest-access]]).

DESIGN's section describes the wizard and not `GET /admin/post-upgrade`, which the OpenAPI file
and the code carry (see Interfaces).

## Concepts

- **Seen flag**: the boolean setting `post_upgrade_130_seen`. The wizard is wanted while it is
  not exactly `true`. See [[settings-keys#post_upgrade_130_seen]].
- **Step**: a title, the setting keys it owns, an optional condition `when`, and a body. The
  step list is one array, `STEPS`, of seven entries. (src: frontend/src/pages/AfterUpgradePage.tsx#STEPS)
- **Draft**: the wizard's unsaved edits, one map across all steps, keyed by setting key. The
  value a step shows and the value `when` reads is `get(key)`: the draft's value if the key is in
  the draft, else the stored one. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
- **Steps in order.** The page filters `STEPS` by `when` on every render, so the count in
  "Step N of M" is the length of the filtered list.

| # | Title (the `h2`) | Keys the step owns | In the list |
|---|---|---|---|
| 1 | Weekly check for new releases | `update_check_enabled` | always |
| 2 | Staff email notifications | `staff_email_assigned_override`, `staff_email_activity_override`, `staff_email_group_override`, `staff_email_sla_override` | always |
| 3 | Staff API keys | `staff_can_create_api_keys`, `api_key_max_lifetime_years` | always |
| 4 | AI assistant connections | `mcp_connections_enabled` | always |
| 5 | Reset window for old passwords | `password_rehash_grace_days` | always |
| 6 | Copy recipients | `ticket_cc_enabled`, `guest_submission_enabled`, `guest_cc_enabled` | always |
| 7 | Guest file uploads | `guest_attachments_enabled`, `guest_attachment_max_mb`, `guest_attachment_max_per_ticket`, `guest_attachment_uploads_per_hour` | while `guest_submission_enabled` or `guest_cc_enabled` is `true` in `get` |

(src: frontend/src/pages/AfterUpgradePage.tsx#STEPS) (src: frontend/src/pages/AfterUpgradePage.tsx#COPY_KEYS) (src: frontend/src/pages/AfterUpgradePage.tsx#GUEST_UPLOAD_KEYS) (src: frontend/src/pages/AfterUpgradePage.tsx#STAFF_EMAIL_KEYS) (test: frontend/src/pages/after-upgrade.test.tsx#"has one h1, then one h2 per step, in the agreed order")

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `settings` | reads the dump; writes the keys of the step being saved and `post_upgrade_130_seen` (through `PATCH /admin/settings`) | [[data-instance-and-misc#settings]] |
| `users` | counted by `GET /admin/post-upgrade` (`role`, `disabled`, `deleted_at`, `service_account`, `password_hash`, `mfa_enabled`) | [[data-identity-and-sessions#users]] |
| `webauthn_credentials` | read by `GET /admin/post-upgrade` for the factor-holder count (whether an account holds any row) | [[data-identity-and-sessions#webauthn_credentials]] |

The migrations that make the wizard worth asking: 000052 turns the three staff-email overrides
`off` and 000067 the fourth (`staff_email_sla_override`), each only when a person (a user that
is not a service account) already exists; 000044 records `password_rehash_started_at`, the start
of the old-password window ([[settings-keys]]); 000079 creates the copy-recipient tables (`ticket_ccs`, `ticket_cc_optouts`) and their columns
and writes no settings row, so `ticket_cc_enabled` is absent, which reads as off, on an upgraded
install ([[copy-recipients]]). (src: backend/internal/database/migrations/000052_staff_email_off_on_upgrade.up.sql:1) (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:1) (src: backend/internal/database/migrations/000044_password_rehash_started.up.sql:1) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:5)

## Rules

1. The wizard is wanted while `post_upgrade_130_seen` is not exactly the JSON boolean `true` in the settings dump: absent, `false` and the string `"true"` all count as not seen. No migration and no version comparison is involved. (src: frontend/src/lib/afterUpgrade.ts#needsAfterUpgrade) (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (test: frontend/src/router.after-upgrade.test.tsx#"does not once the wizard has been finished or skipped")
2. Setup writes the flag `true` on a fresh install, in the same transaction that creates the first administrator, together with `update_check_enabled` (the form's choice), `mcp_connections_enabled` (on when `BASE_URL` is usable) and, only when email is configured, `ticket_cc_enabled` and `guest_cc_enabled` both `true`. An upgraded install never ran 1.3.0's setup and has no row. (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (test: backend/internal/server/update_check_test.go#TestSetup_StoresTheUpdateCheckChoice) (test: backend/internal/server/update_check_test.go#TestUpgradedInstall_HasNotBeenAsked) (test: backend/internal/server/setup_cc_switches_test.go#TestSetup_WritesCCSwitchesOnlyWithEmail)
3. Only the dashboard route redirects to the wizard: its guard first runs `requireAuth` (which sends a restricted session, one whose `GET /me` says `mfa_cleanup_required`, to `/mfa-cleanup`; see [[mfa-totp]]), then honours a stored return address (`takeReturnTo`, which sends the person back to where an interrupted sign-in was going before the wizard is asked), then, for an administrator only, reads `GET /admin/settings` and sends them to `/after-upgrade` when the wizard is wanted. A failed settings read lets them through. Staff and requesters are never redirected and their settings are not read. (src: frontend/src/router.tsx#dashboardGuard) (test: frontend/src/router.after-upgrade.test.tsx#"sends an administrator on an upgraded install to the wizard") (test: frontend/src/router.after-upgrade.test.tsx#"lets an administrator through if the settings cannot be read") (test: frontend/src/router.after-upgrade.test.tsx#"never asks a %s, or even reads the settings") (test: frontend/src/router.mfa-cleanup.test.tsx#"a signed-in page with no user loaded goes to the cleanup screen when /me says so")
4. The `/after-upgrade` route runs `requireAdmin` (signed out → `/login`, a restricted session → `/mfa-cleanup`, not an administrator → `/dashboard`), then sends an administrator for whom the wizard is not wanted to `/dashboard`. (src: frontend/src/router.tsx#afterUpgradeRoute) (src: frontend/src/router.tsx#requireAdmin) (test: frontend/src/router.after-upgrade.test.tsx#"turns an administrator who has answered back to the dashboard") (test: frontend/src/router.after-upgrade.test.tsx#"turns a %s away")
5. The steps are the seven in the table under Concepts, in that order: each step's text says what 1.3.0 changed and shows the stored value as "Currently: …". Step 1 reuses `UPDATE_CHECK_LABEL` and `UPDATE_CHECK_DETAIL`. Step 3 shows the stored lifetime (2 years when the dump has none; -1 reads "any length of time") and reuses `LifetimeSlider`, whose six stops are 1, 2, 3, 4, 5 years and Never (-1). (src: frontend/src/pages/AfterUpgradePage.tsx#STEPS) (src: frontend/src/components/admin/LifetimeSlider.tsx#LifetimeSlider) (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (test: frontend/src/pages/after-upgrade.test.tsx#"has one h1, then one h2 per step, in the agreed order") (test: frontend/src/pages/after-upgrade.test.tsx#"step 1 shows today’s setting, unchecked, and saves a ticked box")
6. The guest file uploads step is in the list while `guestLinksAllowed(get)` is true: the draft-or-stored `guest_submission_enabled` is `true` or the draft-or-stored `guest_cc_enabled` is `true`. Because it reads the draft, choosing a guest position on step 6 brings step 7 in after Next, and the count becomes "of 7". While it is out, the last step (step 6) carries an extra paragraph saying guest uploads stay off. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (src: frontend/src/pages/admin/settings/guestPosition.ts#guestLinksAllowed) (test: frontend/src/pages/after-upgrade.test.tsx#"choosing Copy recipients only on that step brings the uploads step in, after it") (test: frontend/src/pages/after-upgrade.test.tsx#"does not mention it when guest submission is on") (test: frontend/e2e/after-upgrade.spec.ts#"with guest submission off there is no guest step, and the wizard says why")
7. Next sends one `PATCH /admin/settings` holding only the current step's keys that are in the draft; a step with no edits sends nothing, except on the last step. After a successful save the settings query is invalidated, so "Currently" follows, and the draft is not cleared. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (test: frontend/src/pages/after-upgrade.test.tsx#"step 3 saves the staff-keys switch and the lifetime")
8. Skip sends none of the step's keys and removes them from the draft, so a later save cannot carry them. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (test: frontend/src/pages/after-upgrade.test.tsx#"Skip leaves a step alone even after it was edited")
9. On the last step, Finish or Skip adds `post_upgrade_130_seen: true` to the same request as that step's keys (Skip adds the flag alone), then navigates to `/dashboard`. "Last" means the last entry of the list as it stands when the button is pressed, draft included. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (test: frontend/src/pages/after-upgrade.test.tsx#"skipping every step changes nothing but records the wizard as seen") (test: frontend/src/pages/after-upgrade.test.tsx#"step 5 shows the count and email status, and saves the window")
10. A refused save shows the server's message (`extractError`) in a `role="alert"` paragraph and keeps the administrator on the step. Back, Skip and Next are disabled while a save is pending, and Back clears the message. The server applies every validation and writer rule of the PATCH unchanged; the answers a wizard save can meet are listed under Edge cases. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (test: frontend/src/pages/after-upgrade.test.tsx#"keeps the administrator on the step and says why when the server refuses")
11. The staff email step has one select whose choices are "Leave as it is", "Let each person choose", "On for everyone" and "Off for everyone"; any choice but the first sets all four overrides to `user`, `on` or `off` together, and "Leave as it is" removes the four from the draft. The select shows "Leave as it is" until the step is edited, whatever is stored. "Currently" says the one value the four share ("Each person chooses", "On for everyone", "Off for everyone") or "a mix of settings"; a key with no stored string counts as `user`. The server refuses any other value with `invalid_staff_email_override`. (src: frontend/src/pages/AfterUpgradePage.tsx#StaffEmailStep) (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (test: frontend/src/pages/after-upgrade.test.tsx#"step 2 says what 1.3.0 did, shows today’s value and saves all four overrides") (test: frontend/src/pages/after-upgrade.test.tsx#"step 2 explains the fourth switch, SLA alerts, and that it follows the same choice")
12. The connections box cannot be ticked while `mcp_enabled` is stored `false` (the step says to turn on "AI assistants may use this help desk" under System, Authentication first) or `GET /admin/settings/policy` says `connections_base_url.usable` is false (the step shows the server's `reason`); a box already on can always be unticked. `usableBaseURL` refuses a `BASE_URL` that is not a web address, has an invalid host or port, carries a path, query or fragment, or is `http` on a non-loopback host. (src: frontend/src/pages/AfterUpgradePage.tsx#ConnectionsStep) (src: backend/internal/server/connections.go#usableBaseURL) (test: frontend/src/pages/after-upgrade.test.tsx#"is disabled, with the reason, while BASE_URL is not usable") (test: frontend/src/pages/after-upgrade.test.tsx#"is disabled, with the reason, while MCP itself is off") (test: frontend/src/pages/after-upgrade.test.tsx#"does not disable a box that is on, so it can be turned off")
13. The password step shows how many accounts would have to reset (`GET /admin/post-upgrade`) and whether email can carry reset links (`email.enabled` from `GET /admin/security-warnings`); the count line is left out while that read has no answer. The input is `type="number"` with `min` 1 and `max` 365; the server's range is 1 to 365 days (`bad_request`, "password reset grace period must be between 1 and 365 days"). (src: frontend/src/pages/AfterUpgradePage.tsx#PasswordsStep) (src: backend/internal/domain/admin/settings.go#PasswordRehashGraceMin) (test: frontend/src/pages/after-upgrade.test.tsx#"step 5 shows the count and email status, and saves the window") (test: frontend/src/pages/after-upgrade.test.tsx#"step 5 says reset links can be mailed when email is set up")
14. `GET /admin/post-upgrade` returns `{"old_password_accounts": n, "factor_holders": {"admin": a, "staff": s, "user": u}}`. `old_password_accounts` counts accounts that are not deleted, not disabled, not service accounts, not administrators, whose hash matches `^\$2[abxy]\$[0-9]{2}\$` with a bcrypt cost below the service's hash cost (`ProductionBcryptCost`, 12, unless `WithBcryptCost` set another); an empty hash (SSO-only) or one bcrypt cannot read is not counted. `factor_holders` counts, per role, accounts that are not deleted, not disabled and not service accounts and that hold an authenticator app (`mfa_enabled`) or at least one passkey; administrators are counted here, and all three roles are present, zero included. A failure of either read answers through `handleError`. The wizard reads only `old_password_accounts`; the settings page's MFA section shows `factor_holders` ([[settings]]). (src: backend/internal/server/handler_post_upgrade.go#Server.handlePostUpgrade) (src: backend/internal/domain/user/service.go#Service.AccountsOnOldPasswordHash) (src: backend/internal/domain/user/service.go#ProductionBcryptCost) (src: backend/queries/users.sql:1158) (src: backend/queries/users.sql:1170) (src: backend/internal/database/userstore/userstore.go#Store.FactorHoldersByRole) (test: backend/internal/server/update_check_test.go#TestPostUpgrade_CountsAccountsThatWouldNeedAReset) (test: backend/internal/server/update_check_test.go#TestPostUpgrade_ReportsFactorHoldersByRole)
15. The wizard's extra reads (security warnings, post-upgrade count, settings policy) are not needed to answer a step; each is read with `retry: false`, and a failure leaves out the note that uses them. The settings dump itself is needed: until it has data the page shows only "Loading…". (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
    > [!question] No test pins this.
16. Each step has one `h2`; focus moves to it when the step (or the settings data) changes, and "Step N of M" sits in an `aria-live="polite"` paragraph. The page has one `h1`, "After upgrading to 1.3.0". (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (test: frontend/src/pages/after-upgrade.test.tsx#"moves focus to the new step’s heading so a screen reader announces it")
17. The copy recipients step has a box "Allow copy recipients on tickets" (`ticket_cc_enabled`, "Currently: copy recipients are on|off" from the stored value) and the shared guest radio group from the Guest Access settings, with the three choices Off, Copy recipients only and Guest submission. Each choice carries its own sentence; Off says that only people with an account can file tickets and that copies are paused: staff can still add them, but a copy reaches no ticket and is emailed nothing, while a requester can copy people in the other two positions. The group reads the position from the pair `guest_submission_enabled` / `guest_cc_enabled` (submission wins, then copy only, else off) and a choice writes: Off, `guest_submission_enabled: false` and `guest_cc_enabled: false`; Copy recipients only, `guest_submission_enabled: false` and `guest_cc_enabled: true`; Guest submission, `guest_submission_enabled: true` and nothing for `guest_cc_enabled`. A closing paragraph says uploads from copied people are a separate switch (`ticket_cc_attachments_enabled`, off by default), is not on this page and is turned on under System, General, Tickets once copy recipients are on; the wizard never sends `ticket_cc_attachments_enabled`. (src: frontend/src/pages/AfterUpgradePage.tsx#CopyRecipientsStep) (src: frontend/src/pages/admin/settings/guestPosition.ts#guestPositionWrites) (src: frontend/src/pages/admin/settings/guestPosition.ts#guestPositionOf) (src: frontend/src/pages/admin/settings/GuestPositionGroup.tsx#GuestPositionGroup) (test: frontend/src/pages/after-upgrade.test.tsx#"choosing Copy recipients only on that step brings the uploads step in, after it") (test: frontend/src/pages/after-upgrade.test.tsx#"the copy step says where uploads from copied people are switched on") (test: frontend/src/pages/after-upgrade.test.tsx#"the copy step has no axe violations")
18. In the guest file uploads step the guest's own box ("Guests may attach files") is disabled unless the draft-or-stored `guest_submission_enabled` is `true`, and then the step says "Available with guest submission only" and that copied people's uploads are switched on separately. The three limits (size slider, per-ticket input, per-hour input) are enabled while the guest's switch is effective (submission on and the box ticked) or while `ticket_cc_enabled` and `ticket_cc_attachments_enabled` are both `true` in `get`. The size slider tops out at the stored `attachment_max_mb` (25 when none is stored or it is outside 1 to 100); the per-ticket input is 1 to 50 (default 5) and the per-hour input 1 to 30 (default 3); typed values are held in range by `BoundedNumberInput`, and the server refuses a value outside the range with `bad_request`. (src: frontend/src/pages/AfterUpgradePage.tsx#GuestUploadsStep) (src: frontend/src/lib/attachmentLimit.ts#shownAttachmentMaxMB) (src: frontend/src/components/admin/BoundedNumberInput.tsx#BoundedNumberInput) (src: backend/internal/domain/admin/settings.go#GuestAttachmentMaxPerTicketMax) (test: frontend/src/pages/after-upgrade.test.tsx#"saves the switch, size, per-ticket and per-hour limits through the settings API") (test: frontend/src/pages/after-upgrade.test.tsx#"in Copy recipients only the guest switch is unavailable, and the limits follow %s")

## Edge cases

1. An administrator skips all six steps of a six-step wizard: one request, `{"post_upgrade_130_seen": true}`, then the dashboard. (test: frontend/src/pages/after-upgrade.test.tsx#"skipping every step changes nothing but records the wizard as seen")
2. The administrator ticks the guest uploads box on the last step, then presses Skip: only the seen flag is sent, so uploads stay off. (test: frontend/src/pages/after-upgrade.test.tsx#"Skip leaves uploads off: nothing but the seen flag is sent")
3. The administrator closes the tab after saving two steps: the flag is unset, so the wizard returns at the next dashboard landing, showing the saved values as today's. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
   > [!question] No test pins this.
4. A fresh install: setup wrote the flag, so the dashboard does not redirect. (test: frontend/src/router.after-upgrade.test.tsx#"does not on a fresh install, where setup recorded the answer")
5. At 320 px wide the whole wizard has no element past the viewport edge, and a run with guest links off sends exactly `update_check_enabled: true`, `mcp_connections_enabled: true`, then `post_upgrade_130_seen: true` (the copy step is the last step and is finished without edits). With guest submission on the wizard has seven steps and a run that ticks the uploads box and sets the per-hour limit to 5 sends one request holding those two keys and the seen flag. (test: frontend/e2e/after-upgrade.spec.ts#"an upgraded install is walked through the wizard once, at 320px") (test: frontend/e2e/after-upgrade.spec.ts#"with guest submission on, the guest uploads step fits at 320px and saves")
6. A step whose keys are step-up (`staff_can_create_api_keys`, `api_key_max_lifetime_years`, `mcp_connections_enabled`, `password_rehash_grace_days`) on a session whose proof is older than 15 minutes: the PATCH answers `403 reauth_required` before any value is validated and nothing is written, and the shared API client asks the person to confirm it is them and sends the request again once. All other wizard keys are session writes and never ask. (src: frontend/src/api/client.ts#api) (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk) (test: backend/internal/server/handler_admin_settings_connections_test.go#TestSettings_ConnectionKeysAreStepUp) (test: frontend/src/api/client.reauth.test.ts#"opens the dialog, and sends the request again once the person has proved it")
7. The `/after-upgrade` guard cannot read the settings: the guard has no `try`, so the rejection leaves `beforeLoad`, unlike the dashboard guard, which lets the person through. (src: frontend/src/router.tsx#afterUpgradeRoute)
   The dashboard guard's side is pinned: it lets an administrator through when the settings cannot be read. (test: frontend/src/router.after-upgrade.test.tsx#"lets an administrator through if the settings cannot be read") The `/after-upgrade` guard's rejection is not.
   > [!question] No test pins this.
8. Email is not configured and the administrator ticks "Allow copy recipients on tickets", or chooses Copy recipients only or Guest submission, on step 6: the PATCH is refused `400 email_required` ("`<key>` cannot be turned on while email is not configured: it sends an email the person needs. Set SMTP_HOST and SMTP_FROM first"), nothing in that body is written, the message shows on the step and the administrator stays. The check compares with the stored value, so a switch already on does not refuse. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_cc_settings_test.go#TestTicketCCEnabled_RefusedWithoutEmail) (test: backend/internal/server/handler_cc_settings_test.go#TestGuestCCEnabled_RefusedWithoutEmail) (test: backend/internal/server/handler_email_honesty_test.go#TestUpdateSettings_EmailOff_RefusalWritesNothing)
9. `BASE_URL` is not usable and a client (not the wizard, which disables the box) sends `mcp_connections_enabled: true`: the PATCH answers `400 https_required`. The reasons `usableBaseURL` gives are "BASE_URL is not a web address: it must look like https://help.example.com", "BASE_URL is not a valid address: check the host and the port", "BASE_URL must be the address of the help desk alone, with no path, query or fragment" and "BASE_URL must use https: plain http is accepted only for localhost". (src: backend/internal/server/handler_admin_settings_connections.go#Server.refuseConnectionSettings) (src: backend/internal/server/connections.go#usableBaseURL) (test: backend/internal/server/handler_admin_settings_connections_test.go#TestSettings_HTTPSRequired)
10. The server validates the whole body before the first write, then writes the keys one at a time in map order (a `SetRaw` call each, except `audit_mask_requester_names`, which goes through `saveAuditMask`). A refusal therefore writes nothing from that request; a write failure part-way can leave some of the step's keys, and the seen flag, written. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_email_honesty_test.go#TestUpdateSettings_EmailOff_RefusalWritesNothing) (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_UnknownKeyRefusesTheWholeBody) The refusal is pinned; the part-way write failure is not.
11. The administrator saved a step, pressed Back, and presses Next again: the draft was not cleared by the first save, so the same keys are sent again. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
    > [!question] No test pins this.
12. The stored guest position is "Copy recipients only" (or submission), so the wizard has seven steps; on step 6 the administrator chooses Off and presses Skip. The list as rendered holds six entries, so step 6 is the last: Skip sends `{"post_upgrade_130_seen": true}` and goes to the dashboard, and the uploads step is not shown. (test: frontend/src/pages/after-upgrade.test.tsx#"Skip on the copy step leaves both keys and the uploads step as they were")
13. The stored guest position is Off (six steps) and on step 6 the administrator chooses Copy recipients only or Guest submission, then presses Skip: `last` is false (the list as rendered has seven entries), nothing is sent, `setIndex` moves to index 6 and the draft's step keys are removed in the same update, so the list is six long again and `steps[6]` is `undefined` where the page reads `step.title`. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
    > [!question] No test pins this.
14. The administrator types a number into the reset-window input: the value held in the draft is limited to 0 to 365 while typing (an empty or non-numeric entry is 0), set to 1 when the field loses focus with a value below 1, and set to 1 again at send time if it is still below 1, so the request never carries 0. (src: frontend/src/pages/AfterUpgradePage.tsx#PasswordsStep) (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
    > [!question] No test pins this.

## Flows

```mermaid
stateDiagram-v2
    [*] --> Dashboard: sign-in lands on /dashboard
    Dashboard --> Wizard: admin and seen flag not true
    Dashboard --> [*]: not admin, flag true, or read fails
    state Wizard {
        [*] --> Step
        Step --> Step: Next (PATCH step keys if edited) or Skip
        Step --> Step: Back
        Step --> Step: PATCH refused (error shown)
        Step --> Done: last step Finish or Skip (PATCH with seen flag)
    }
    Wizard --> Dashboard: Done
```

Caption: how an administrator reaches the wizard and leaves it, as the dashboard guard and
`move` in the page decide. The list of steps is recomputed from the draft on every render
(rule 6), so which step is last can change while the administrator is on step 6. (src: frontend/src/router.tsx#dashboardGuard) (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/admin/post-upgrade` | `getPostUpgrade` | `admin.settings.read`: administrator only (session, or an API key with `settings:read`), second factor required |
| GET | `/api/v1/admin/settings` | `getSettings` | `admin.settings.read` |
| GET | `/api/v1/admin/settings/policy` | `getSettingsPolicy` | `admin.settings.read` |
| GET | `/api/v1/admin/security-warnings` | `getSecurityWarnings` | `admin.settings.read` |
| PATCH | `/api/v1/admin/settings` | `updateSettings` | `admin.settings.write`: administrator session only |

(src: backend/internal/domain/capability/routes.go#RouteCaps) (src: docs/api/openapi.yaml#getPostUpgrade) (src: docs/api/openapi.yaml#updateSettings)

### MCP tools

Not applicable: the wizard is a browser page; no MCP tool reads the count or the flag.

### UI

- `frontend/src/pages/AfterUpgradePage.tsx`: the page. One `h1` "After upgrading to 1.3.0", a
  card of at most `max-w-lg`, Back (disabled on the first step), Skip, and Next (Finish on the
  last step); buttons wrap. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
- The update step reuses `UPDATE_CHECK_LABEL` and `UPDATE_CHECK_DETAIL`
  ([[update-check]]); the API keys step reuses `LifetimeSlider`; the copy step reuses
  `GuestPositionGroup` and `guestPositionOf` from the Guest Access settings; the guest step
  reuses `GuestSizeSlider` (top = the stored per-file limit) and `BoundedNumberInput` (1 to 50,
  1 to 30).
- `frontend/src/router.tsx`: `dashboardGuard` and `afterUpgradeRoute`.

![After-upgrade wizard at step 1 of 6, asking whether to check for new releases, with Back, Skip and Next buttons](../../assets/screenshots/37-after-upgrade-wizard.png)

*Screen: after-upgrade wizard, step 1, signed in as Alex Rivera (admin), extras seed. Shot 37-after-upgrade-wizard.png, captured at 886631b18f9b.*

The shot reads "Step 1 of 6"; the page today counts six while no guest link is allowed and seven while one is.

## Configuration

Keys the wizard reads or writes: [[settings-keys#post_upgrade_130_seen]],
[[settings-keys#update_check_enabled]], [[settings-keys#staff_email_assigned_override]],
[[settings-keys#staff_email_activity_override]], [[settings-keys#staff_email_group_override]],
[[settings-keys#staff_email_sla_override]], [[settings-keys#staff_can_create_api_keys]],
[[settings-keys#api_key_max_lifetime_years]], [[settings-keys#mcp_connections_enabled]],
[[settings-keys#mcp_enabled]], [[settings-keys#password_rehash_grace_days]],
[[settings-keys#ticket_cc_enabled]], [[settings-keys#guest_cc_enabled]],
[[settings-keys#guest_submission_enabled]], [[settings-keys#guest_attachments_enabled]],
[[settings-keys#guest_attachment_max_mb]], [[settings-keys#guest_attachment_max_per_ticket]],
[[settings-keys#guest_attachment_uploads_per_hour]], [[settings-keys#attachment_max_mb]]. It
reads `ticket_cc_attachments_enabled` to enable the guest-step limits and never writes it
([[settings-keys#ticket_cc_attachments_enabled]]).
The step texts show a default of 2 years for the key lifetime and 30 days for the window when the
dump has no value. No environment variable is read by the page; `BASE_URL` reaches it through the
policy endpoint ([[env-vars#BASE_URL]]), and whether email is configured (`SMTP_HOST`,
`SMTP_FROM`) decides the copy step's refusal and the password step's email sentence
([[env-vars]]).

## Events and audit

The wizard raises no event and writes no audit entry of its own. Its saves go through
`PATCH /admin/settings`, which audits only an `audit_mask_requester_names` change (the write
loop calls `saveAuditMask` for that key and `SetRaw` for the rest), a key the wizard never sends
([[settings]]). (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)

## Security notes

- **No bypass of the settings rules.** The wizard writes through the ordinary PATCH, so the
  writer classes, step-up and validation apply ([[adr-0019-settings-one-table]]).
- **Safe defaults survive a skip.** Skipping leaves the upgrade's state: update check off, staff
  email overrides off, connections off, copy recipients off (an absent value reads as off), guest
  uploads off ([[adr-0014-fail-closed-defaults]]).
- **A machine cannot dismiss it.** `post_upgrade_130_seen` is a session write, and the handler
  refuses every machine credential before it reads the body: a key stored with the
  legacy `settings:write` scope gets `403 session_required`, any other administrator's key gets
  `403 insufficient_scope`, and a staff member's key or an OAuth client gets `403 forbidden` ([[settings-keys]]). (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_MachineRefusedEveryKey)
- **The count is for administrators.** `GET /admin/post-upgrade` sits behind the settings
  resource and the administrator role; a requester gets `403`. An API key holding `settings:read`
  may read it. (test: backend/internal/server/update_check_test.go#TestPostUpgrade_CountsAccountsThatWouldNeedAReset)

## Tests that pin it

- `frontend/src/pages/after-upgrade.test.tsx#"has one h1, then one h2 per step, in the agreed order"`: the order of the six steps with guest links off.
- `frontend/src/pages/after-upgrade.test.tsx#"Skip leaves a step alone even after it was edited"`: Skip.
- `frontend/src/pages/after-upgrade.test.tsx#"skipping every step changes nothing but records the wizard as seen"`: the seen flag.
- `frontend/src/pages/after-upgrade.test.tsx#"choosing Copy recipients only on that step brings the uploads step in, after it"`: the copy step's writes and the seventh step.
- `frontend/src/pages/after-upgrade.test.tsx#"Skip on the copy step leaves both keys and the uploads step as they were"`: the last step moving with the draft.
- `frontend/src/router.after-upgrade.test.tsx#"sends an administrator on an upgraded install to the wizard"`: the redirect.
- `frontend/e2e/after-upgrade.spec.ts#"an upgraded install is walked through the wizard once, at 320px"`: phone width and the exact requests.
- `backend/internal/server/update_check_test.go#TestPostUpgrade_CountsAccountsThatWouldNeedAReset`: the count and its refusal to a requester.
- `backend/internal/server/update_check_test.go#TestPostUpgrade_ReportsFactorHoldersByRole`: the factor holders by role.
- `backend/internal/server/update_check_test.go#TestSettings_SeenFlagAndCheckRoundTrip`: the flag saves and reads back.
- `backend/internal/server/setup_cc_switches_test.go#TestSetup_WritesCCSwitchesOnlyWithEmail`: setup's copy switches.

## Rebuild checklist

- [x] C1 tables listed and linked
- [x] C2 routes listed with operationId and capability cell
- [x] C3 MCP twins listed (none)
- [x] C4 settings keys and environment variables linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit actions listed (none)
- [x] C7 UI pages and components named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked
- [x] C10 open questions flagged, not guessed
- [x] C11 every fact a rebuilder needs is stated here, not only cited
- [x] Feature-specific: the step order and what each step sends (Concepts table, rules 5 to 9, 17 and 18)

## Open questions

> [!question] DESIGN.md and the code differ on what the copy recipients step offers. DESIGN, "Post-upgrade wizard (1.3.0)", says: "Copy recipients (#696) is the sixth step, shown before Guest file uploads: it offers `ticket_cc_enabled` (absent after the upgrade, so off; migration 000079 writes no row for it) with the three limits (`ticket_cc_max_per_ticket`, `ticket_cc_adds_per_hour`, `ticket_cc_new_per_address_per_day`), reusing the Settings controls. Skipping it leaves CCs off." The code's step owns `COPY_KEYS`, `['ticket_cc_enabled', 'guest_submission_enabled', 'guest_cc_enabled']`, and its body is the box "Allow copy recipients on tickets", the guest radio group and a paragraph about uploads; it has no input for any of the three limits. The comment above the step reads: "Off after an upgrade, like the connections switch: nothing here turns it on unless the box is ticked and Next is pressed. Copy recipients are mailed, so the server refuses either switch while email is not set up, and says so."

> [!question] DESIGN.md and the page's own text differ on why the last step says guest uploads stay off. DESIGN says: "With neither guest submission nor copy-only guest links the step is not part of the wizard, and the final step says guest uploads stay off because they need a guest link." The page prints: "Guest file uploads stay off. They need guest submission, and it is off; turn it on under System, Guest Access, and the upload switch appears there." A test pins the page's words (`/need guest submission/`).

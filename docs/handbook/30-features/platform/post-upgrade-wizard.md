---
title: Post-upgrade wizard
type: chapter
area: features
owner_area: frontend
status: draft
verified_at: f214aec8e7221b64a4d263775b059bbeebf9ad4b
reviewed_by: ""
code_sources:
  - frontend/src/pages/AfterUpgradePage.tsx
  - frontend/src/lib/afterUpgrade.ts
  - frontend/src/router.tsx
  - backend/internal/server/handler_post_upgrade.go
  - backend/queries/users.sql
design_sections:
  - "Post-upgrade wizard (1.3.0)"
migrations: ["000044", "000052", "000067"]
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
([[setup-and-first-run]]).

## Concepts

- **Seen flag**: the boolean setting `post_upgrade_130_seen`. The wizard is wanted while it is
  not exactly `true`. See [[settings-keys#post_upgrade_130_seen]].
- **Step**: a title, the setting keys it owns, an optional condition on the stored settings,
  and a body. The step list is one array, `STEPS`.
- **Draft**: the wizard's unsaved edits, one map across all steps, keyed by setting key.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `settings` | reads the dump; writes the keys of the step being saved and `post_upgrade_130_seen` (through `PATCH /admin/settings`) | [[data-instance-and-misc#settings]] |
| `users` | counted by `GET /admin/post-upgrade` (`role`, `disabled`, `deleted_at`, `service_account`, `password_hash`, `mfa_enabled`) | [[data-identity-and-sessions#users]] |
| `webauthn_credentials` | read by `GET /admin/post-upgrade` for the factor-holder count (whether an account holds any row) | [[data-identity-and-sessions#webauthn_credentials]] |

The migrations that make the wizard worth asking: 000052 and 000067 turn the four staff-email
overrides `off` on an upgraded install, and 000044 records `password_rehash_started_at`, the
start of the old-password window ([[settings-keys]]).

## Rules

1. The wizard is wanted while `post_upgrade_130_seen` is not exactly the JSON boolean `true` in the settings dump: absent, `false` and the string `"true"` all count as not seen. No migration and no version comparison is involved. (src: frontend/src/lib/afterUpgrade.ts#needsAfterUpgrade) (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (test: frontend/src/router.after-upgrade.test.tsx#"does not once the wizard has been finished or skipped")
2. Setup writes the flag `true` on a fresh install; an upgraded install never ran 1.3.0's setup and has no row. (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (test: backend/internal/server/update_check_test.go#TestSetup_StoresTheUpdateCheckChoice) (test: backend/internal/server/update_check_test.go#TestUpgradedInstall_HasNotBeenAsked)
3. Only the dashboard route redirects to the wizard: its guard first runs `requireAuth` (which sends a restricted session, one whose `GET /me` says `mfa_cleanup_required`, to `/mfa-cleanup`; see [[mfa-totp]]), then honours a stored return address, then, for an administrator only, reads `GET /admin/settings` and sends them to `/after-upgrade` when the wizard is wanted. A failed settings read lets them through. Staff and requesters are never redirected and their settings are not read. (src: frontend/src/router.tsx#dashboardGuard) (test: frontend/src/router.after-upgrade.test.tsx#"sends an administrator on an upgraded install to the wizard") (test: frontend/src/router.after-upgrade.test.tsx#"lets an administrator through if the settings cannot be read") (test: frontend/src/router.mfa-cleanup.test.tsx#"a signed-in page with no user loaded goes to the cleanup screen when /me says so")
4. The `/after-upgrade` route runs `requireAdmin` (signed out → `/login`, a restricted session → `/mfa-cleanup`, not an administrator → `/dashboard`), then sends an administrator for whom the wizard is not wanted to `/dashboard`. (src: frontend/src/router.tsx#afterUpgradeRoute) (src: frontend/src/router.tsx#requireAdmin) (test: frontend/src/router.after-upgrade.test.tsx#"turns an administrator who has answered back to the dashboard")
5. The steps, in order: weekly update check (`update_check_enabled`); staff email notifications (the four `staff_email_*_override` keys); staff API keys (`staff_can_create_api_keys`, `api_key_max_lifetime_years`); AI assistant connections (`mcp_connections_enabled`); reset window for old passwords (`password_rehash_grace_days`); copy recipients (`ticket_cc_enabled`, with the guest position keys `guest_submission_enabled` and `guest_cc_enabled`; a line says where the copy uploads switch `ticket_cc_attachments_enabled` is set, and the wizard does not set it); guest file uploads (`guest_attachments_enabled`, unavailable outside guest submission, and `guest_attachment_max_mb`, `guest_attachment_max_per_ticket`, `guest_attachment_uploads_per_hour`, enabled while either upload switch is on). (src: frontend/src/pages/AfterUpgradePage.tsx#STEPS) (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (test: frontend/src/pages/after-upgrade.test.tsx#"has one h1, then one h2 per step, in the agreed order")
6. The guest file uploads step is part of the wizard only while the stored `guest_submission_enabled` is `true`; without it the last step says guest uploads stay off because they need guest submission. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (test: frontend/src/pages/after-upgrade.test.tsx#"does not mention it when guest submission is on") (test: frontend/e2e/after-upgrade.spec.ts#"with guest submission off there is no guest step, and the wizard says why")
7. Next sends one `PATCH /admin/settings` holding only the current step's keys that are in the draft; a step with no edits sends nothing, except on the last step. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (test: frontend/src/pages/after-upgrade.test.tsx#"step 3 saves the staff-keys switch and the lifetime")
8. Skip sends none of the step's keys and removes them from the draft, so a later save cannot carry them. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (test: frontend/src/pages/after-upgrade.test.tsx#"Skip leaves a step alone even after it was edited")
9. On the last step, Finish or Skip adds `post_upgrade_130_seen: true` to the same request as that step's keys, then navigates to `/dashboard`. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (test: frontend/src/pages/after-upgrade.test.tsx#"skipping every step changes nothing but records the wizard as seen")
10. A refused save shows the server's message in a `role="alert"` paragraph and keeps the administrator on the step; the server applies every validation and writer rule of the PATCH unchanged. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (test: frontend/src/pages/after-upgrade.test.tsx#"keeps the administrator on the step and says why when the server refuses")
11. The staff email step has one select whose choices are "Leave as it is", "Let each person choose", "On for everyone" and "Off for everyone"; any choice but the first sets all four overrides to `user`, `on` or `off` together. (src: frontend/src/pages/AfterUpgradePage.tsx#StaffEmailStep) (test: frontend/src/pages/after-upgrade.test.tsx#"step 2 says what 1.3.0 did, shows today’s value and saves all four overrides")
12. The connections box cannot be ticked while `mcp_enabled` is stored `false` or `BASE_URL` is not usable (from `GET /admin/settings/policy`, `connections_base_url`); a box already on can always be unticked. (src: frontend/src/pages/AfterUpgradePage.tsx#ConnectionsStep) (test: frontend/src/pages/after-upgrade.test.tsx#"is disabled, with the reason, while BASE_URL is not usable") (test: frontend/src/pages/after-upgrade.test.tsx#"does not disable a box that is on, so it can be turned off")
13. The password step shows how many accounts would have to reset (`GET /admin/post-upgrade`) and whether email can carry reset links (`email.enabled` from `GET /admin/security-warnings`); a typed value is held to 0 to 365 while typing and a value below 1 is sent as 1. (src: frontend/src/pages/AfterUpgradePage.tsx#PasswordsStep) (test: frontend/src/pages/after-upgrade.test.tsx#"step 5 shows the count and email status, and saves the window")
14. `GET /admin/post-upgrade` returns `{"old_password_accounts": n, "factor_holders": {"admin": a, "staff": s, "user": u}}`. `old_password_accounts` counts accounts that are not deleted, not disabled, not service accounts, not administrators, whose hash matches `^\$2[abxy]\$[0-9]{2}\$` with a bcrypt cost below the current one. `factor_holders` counts, per role, accounts that are not deleted, not disabled and not service accounts and that hold an authenticator app (`mfa_enabled`) or at least one passkey; administrators are counted here, and all three roles are present, zero included. A failure of either read answers through `handleError`. The wizard reads only `old_password_accounts`; the settings page's MFA section shows `factor_holders` ([[settings]]). (src: backend/internal/server/handler_post_upgrade.go#Server.handlePostUpgrade) (src: backend/internal/domain/user/service.go#Service.AccountsOnOldPasswordHash) (src: backend/queries/users.sql:1034) (src: backend/queries/users.sql:1046) (src: backend/internal/database/userstore/userstore.go#Store.FactorHoldersByRole) (test: backend/internal/server/update_check_test.go#TestPostUpgrade_CountsAccountsThatWouldNeedAReset) (test: backend/internal/server/update_check_test.go#TestPostUpgrade_ReportsFactorHoldersByRole)
15. The wizard's extra reads (security warnings, post-upgrade count, settings policy) are not needed to answer a step; a failure leaves out the note that uses them. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
16. Each step has one `h2`; focus moves to it when the step changes, and "Step N of M" sits in an `aria-live="polite"` paragraph. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage) (spec: DESIGN.md, section "Post-upgrade wizard (1.3.0)") (test: frontend/src/pages/after-upgrade.test.tsx#"moves focus to the new step’s heading so a screen reader announces it")

## Edge cases

1. An administrator skips all five steps: one request, `{"post_upgrade_130_seen": true}`, then the dashboard. (test: frontend/src/pages/after-upgrade.test.tsx#"skipping every step changes nothing but records the wizard as seen")
2. The administrator ticks the guest uploads box on the last step, then presses Skip: only the seen flag is sent, so uploads stay off. (test: frontend/src/pages/after-upgrade.test.tsx#"Skip leaves uploads off: nothing but the seen flag is sent")
3. The administrator closes the tab after saving two steps: the flag is unset, so the wizard returns at the next dashboard landing, showing the saved values as today's. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
   > [!question] No test pins the return after a partial run.
4. A fresh install: setup wrote the flag, so the dashboard does not redirect. (test: frontend/src/router.after-upgrade.test.tsx#"does not on a fresh install, where setup recorded the answer")
5. At 320 px wide the whole wizard has no element past the viewport edge, and the run sends exactly `update_check_enabled: true`, `mcp_connections_enabled: true`, then `post_upgrade_130_seen: true`. (test: frontend/e2e/after-upgrade.spec.ts#"an upgraded install is walked through the wizard once, at 320px")
6. A step whose keys are step-up (`staff_can_create_api_keys`, `api_key_max_lifetime_years`, `mcp_connections_enabled`, `password_rehash_grace_days`) on a session older than 15 minutes: the PATCH answers `403 reauth_required`, and the shared API client asks the person to confirm it is them and retries once. (src: frontend/src/api/client.ts#api) (src: backend/internal/domain/admin/settings.go#settingPolicy)
   > [!question] No wizard test pins the step-up retry; the retry belongs to the API client ([[fresh-proof-reauth]]).
7. The `/after-upgrade` guard cannot read the settings: the guard throws, unlike the dashboard guard, which lets the person through. (src: frontend/src/router.tsx#afterUpgradeRoute)
   > [!question] No test pins this, and DESIGN only says the dashboard lets a failed read through.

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
`move` in the page decide. (src: frontend/src/router.tsx#dashboardGuard) (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/admin/post-upgrade` | `getPostUpgrade` | `admin.settings.read`: administrator only (session, or an API key with `settings:read`), second factor required |
| GET | `/api/v1/admin/settings` | `getSettings` | `admin.settings.read` |
| GET | `/api/v1/admin/settings/policy` | `getSettingsPolicy` | `admin.settings.read` |
| GET | `/api/v1/admin/security-warnings` | `getSecurityWarnings` | `admin.settings.read` |
| PATCH | `/api/v1/admin/settings` | `updateSettings` | `admin.settings.write`: administrator session only |

(src: backend/internal/domain/capability/routes.go#RouteCaps) (src: docs/api/openapi.yaml#getPostUpgrade)

### MCP tools

Not applicable: the wizard is a browser page; no MCP tool reads the count or the flag.

### UI

- `frontend/src/pages/AfterUpgradePage.tsx`: the page. One `h1` "After upgrading to 1.3.0", a
  card of at most `max-w-lg`, Back (disabled on the first step), Skip, and Next (Finish on the
  last step); buttons wrap. (src: frontend/src/pages/AfterUpgradePage.tsx#AfterUpgradePage)
- The update step reuses `UPDATE_CHECK_LABEL` and `UPDATE_CHECK_DETAIL`
  ([[update-check]]); the API keys step reuses `LifetimeSlider`; the guest step reuses
  `GuestSizeSlider` (top = the stored per-file limit) and `BoundedNumberInput` (1 to 50, 1 to 30).
- `frontend/src/router.tsx`: `dashboardGuard` and `afterUpgradeRoute`.

![After-upgrade wizard at step 1 of 6, asking whether to check for new releases, with Back, Skip and Next buttons](../../assets/screenshots/37-after-upgrade-wizard.png)

*Screen: after-upgrade wizard, step 1, signed in as Alex Rivera (admin), extras seed. Shot 37-after-upgrade-wizard.png, captured at 886631b18f9b.*

## Configuration

Keys the wizard reads or writes: [[settings-keys#post_upgrade_130_seen]],
[[settings-keys#update_check_enabled]], [[settings-keys#staff_email_assigned_override]],
[[settings-keys#staff_email_activity_override]], [[settings-keys#staff_email_group_override]],
[[settings-keys#staff_email_sla_override]], [[settings-keys#staff_can_create_api_keys]],
[[settings-keys#api_key_max_lifetime_years]], [[settings-keys#mcp_connections_enabled]],
[[settings-keys#mcp_enabled]], [[settings-keys#password_rehash_grace_days]],
[[settings-keys#guest_submission_enabled]], [[settings-keys#guest_attachments_enabled]],
[[settings-keys#guest_attachment_max_mb]], [[settings-keys#guest_attachment_max_per_ticket]],
[[settings-keys#guest_attachment_uploads_per_hour]], [[settings-keys#attachment_max_mb]].
The step texts show a default of 2 years for the key lifetime and 30 days for the window when the
dump has no value. No environment variable is read by the page; `BASE_URL` reaches it through the
policy endpoint ([[env-vars#BASE_URL]]).

## Events and audit

The wizard raises no event and writes no audit entry of its own. Its saves go through
`PATCH /admin/settings`, which audits only an `audit_mask_requester_names` change, a key the
wizard never sends ([[settings]]).

## Security notes

- **No bypass of the settings rules.** The wizard writes through the ordinary PATCH, so the
  writer classes, step-up and validation apply ([[adr-0019-settings-one-table]]).
- **Safe defaults survive a skip.** Skipping leaves the upgrade's state: update check off, staff
  email overrides off, connections off, guest uploads off ([[adr-0014-fail-closed-defaults]]).
- **A machine cannot dismiss it.** `post_upgrade_130_seen` is a session write; an API key gets
  `403 session_required` ([[settings-keys]]).

## Tests that pin it

- `frontend/src/pages/after-upgrade.test.tsx#"has one h1, then one h2 per step, in the agreed order"`: the order.
- `frontend/src/pages/after-upgrade.test.tsx#"Skip leaves a step alone even after it was edited"`: Skip.
- `frontend/src/pages/after-upgrade.test.tsx#"skipping every step changes nothing but records the wizard as seen"`: the seen flag.
- `frontend/src/router.after-upgrade.test.tsx#"sends an administrator on an upgraded install to the wizard"`: the redirect.
- `frontend/e2e/after-upgrade.spec.ts#"an upgraded install is walked through the wizard once, at 320px"`: phone width and the exact requests.
- `backend/internal/server/update_check_test.go#TestPostUpgrade_CountsAccountsThatWouldNeedAReset`: the count and its refusal to a requester.
- `backend/internal/server/update_check_test.go#TestPostUpgrade_ReportsFactorHoldersByRole`: the factor holders by role.
- `backend/internal/server/update_check_test.go#TestSettings_SeenFlagAndCheckRoundTrip`: the flag saves and reads back.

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
- [x] Feature-specific: the step order and what each step sends (rules 5 to 9)

## Open questions

> [!question] The `/after-upgrade` guard does not catch a failed settings read (edge case 7). Is
> the router's error page acceptable there, or should it send the administrator to the dashboard
> as the dashboard guard does?

> [!question] The draft is kept after a step is saved, so Back and then Next on a saved step sends
> the same keys again. Harmless, but not stated in DESIGN.

> [!question] DESIGN.md does not describe `GET /admin/post-upgrade` or its `factor_holders` member (the per-role count the settings page's Multi-factor authentication section shows, added with S1). The code and the OpenAPI file carry it; DESIGN's "Post-upgrade wizard (1.3.0)" section names neither. Should DESIGN say where the count comes from?

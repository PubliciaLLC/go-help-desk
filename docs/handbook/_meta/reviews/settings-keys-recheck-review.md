---
title: "Review: settings-keys (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: settings-keys (recheck)

Second-pass accuracy review of [[settings-keys]] at the pinned commit, after the fixes for the
first review ([[settings-keys-review]]). Zero-tolerance area (data model; the 73-key table was
named zero tolerance by the brief).

## Summary verdict

**PASS.** No WRONG claim and no imprecise claim in the sample. All twelve WRONG and nine imprecise
claims of the first review are fixed, and each fix was checked against the code. The note gained
three large pieces of new text (the SSO guard, the per-key check order with 35 steps, and the
"keys the PATCH does not type-check" list); all three were read against `handleUpdateSettings`
line by line and hold.

Counts: 262 claims checked (73 writer and dump classes in the catalogue, 73 in the Key index,
40 catalogue rows re-verified for value check, default and reader, 35 steps of the check order,
41 others), 0 wrong, 0 imprecise, 1 unverifiable.

Method:

- Parsed `backend/internal/domain/admin/settings.go` by script: 73 `Key*` constants (72 in the
  block, `KeyPasskeyRequiredRoles` on its own line) and 73 rows of `settingPolicy()`. Compared the
  class of every key with its catalogue row and with its Key index entry, and the owner of every
  index entry with its catalogue row. No difference. The split is 38 session shown, 25 step-up
  shown, 5 session flag, 3 server hidden, 2 step-up flag.
- Drew 28 keys at random across the six groups (Python `random.sample`, seed 20261204):
  `saml_enabled`, `saml_metadata_url`, `saml_key_pem`, `mfa_enabled`, `mfa_enforced_roles`,
  `passkey_required_roles`, `mcp_connections_enabled`, `mcp_connection_redirect_hosts`,
  `guest_submission_enabled`, `guest_attachments_enabled`, `guest_attachment_max_per_ticket`,
  `guests_show_types`, `staff_can_view_ticket_change_history`, `attachment_max_mb`,
  `attachment_scan_policy`, `attachment_mismatch_handling`,
  `attachment_reputation_virustotal_enabled`, `attachment_reputation_circl_enabled`,
  `attachment_reputation_virustotal_key`, `attachment_reputation_polyswarm_key`,
  `closed_reopen_policy`, `reopen_target_status_name`, `sla_enabled`, `staff_email_sla_override`,
  `site_name`, `site_short_name`, `update_check_result`, `post_upgrade_130_seen`. For each, read
  the reader in `service.go`, the default constant, and the check in the handler. Twelve more rows
  were verified while reading the same code: `guest_attachment_max_mb`,
  `guest_attachment_uploads_per_hour`, `users_show_items`, `guests_show_items`,
  `staff_can_view_follow_audit`, `staff_can_create_api_keys`, `mcp_enabled`, `sla_alerts_enabled`,
  `reopen_window_days`, `attachment_reputation_refresh`, `site_logo_url`, `update_check_enabled`.
- Read `handleUpdateSettings` (lines 266 to 926) in order, with `refuseChoice`, `choiceSettings`,
  `refuseConnectionSettings`, `validateReputationConfig`, `validateAutoAssign`,
  `ssoSettingsWarning`, `touchesSAML`, `refusePasskeySelfLockout`, `hasSecretValue`,
  `handleGetSettingsPolicy` and `readJSON`.
- Scratch database `hb_rev2_scratch` built from all 75 up files; `settings` holds 20 rows; dropped
  at the end of the run.
- Read the parity golden file for the three routes.

## First-round findings

| First-round claim | State now | Is the fix true? |
|---|---|---|
| 3 to 7: five SSO rows "not checked by the PATCH" (WRONG) | each row says a null or wrong type is refused and points to "The SSO guard" | yes: `ssoSettingsWarning` type-checks `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem`, `saml_key_pem`, `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret` with `unmarshalSetting`; it runs when `touchesSAML(body)` (the four SAML keys) or one of the four OIDC keys is named; `oidc_redirect_url` and `saml_enabled` do not trigger it |
| 9: `000016` seed list lacks `oidc_redirect_url` (WRONG) | added; the catalogue row says "seeded by 000016" | yes: five rows in `000016` |
| 11, 12: deprecated keys counted wrongly (WRONG) | "Four keys are deprecated", named | yes |
| 13, 14: machine credentials cannot read (WRONG) | text and REST table say an administrator's API key with `settings:read` may call the two GET routes | yes: `rest.golden` has `GET /api/v1/admin/settings` and `/policy` answered `2xx` for `admin`, `admin_key:settings:read` and `admin_stale`; `AdminSettingsRead` has the admin cell `y`, `AdminSettingsWrite` has `sess` |
| 15: the page sends the whole dump (WRONG) | "only the keys that changed, and never a key ending in `_set`"; "a key absent from the stored dump is always sent" | yes: `buildSettingsPatch.ts` lines 10, 23 to 25 |
| 16, 17: null refused "by its own code" (WRONG, IMPRECISE) | rule 13 and edge case 3 split the cases | yes: `refuseChoice` answers the setting's own code for a null, a wrong type and an unknown value, for the ten keys of `choiceSettings`; `validateReputationConfig` errors become `invalid_reputation_config`; other keys go through `unmarshalSetting` and `handleError` |
| 18: `session_required` and the route layer | rule 6 says which layer answers which caller | yes: the handler's first statement is the `isMachine` refusal; the golden file shows `403 insufficient_scope` for scoped keys and `403 forbidden` for others on PATCH |
| 19: reader exceptions | rule 20 lists them | yes: `SLAEnabled` and `SLAAlertsEnabled` return `GetBool` as is; `MCPEnabled` returns true on not found; `ReadMCPConnectionsEnabled` false on not found, error otherwise; `MCPConnectionRedirectHosts` returns an error on a read fault; `scopeEnforcedFrom` reads a non-boolean as true; `AttachmentScanPolicy` derives its default from the address |
| 20: `oidc_enabled` | row extended | yes: `errIncompleteOIDCConfig` and `refuseIfOrphaning` |
| 21: `allowed_email_domains` | row says the check runs only for an array of strings; Open question added | yes: handler lines 573 to 581 of the function |
| 22: `auto_assign_user_ids` | row lists the four refusals; a disabled account is accepted; null or `[]` clears; a string is refused | yes: `validateAutoAssign`, read whole |
| 23: `attachment_scan_address` | two cases split | yes: `refuseNullSetting`, then "must be a string" as `bad_request`, then `invalid_scanner_address` |
| 24: `site_name` | edge case 4 reworded with the code | yes: `refuseSiteNameTooLongForEmail` is the only check on the key |
| 25: citation for 0 and 6 | `TestAPIKeyMaxLifetimeSetting` | yes: the test exists; `ValidAPIKeyMaxLifetime` accepts -1 and 1 to 5 |
| Gap 1: per-key order | 35 numbered steps under Flows | yes, see claim 3 below |
| Gap 2: codes | given per step | yes |
| Gap 3: writes are not one transaction | stated | yes: one `SetRaw` per key in a `range` over the body map |
| Gap 4: what produces a warning | stated | yes: `ssoSettingsWarning`, `scopeEnforcementWarning`, `reloadSSOAfterSettings`, `samlRequiredButNotLoadedWarning` |
| Gap 5: keys not type-checked | listed | yes |
| Gap 6: passkey self-lockout rule | in the row | yes: `refusePasskeySelfLockout` returns nil unless the new list names the saver's role, the stored list does not, and the saver has no passkey |
| Gap 7: policy endpoint fields | `step_up`, `server_kept`, `connections_base_url` with `usable` and `reason` | yes: `handleGetSettingsPolicy` |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | Writer and dump of all 73 keys, in the catalogue and in the Key index | Key catalogue, Key index | TRUE (146 of 146) | script against `settingPolicy()` |
| 2 | Group sizes 18, 5, 12, 18, 14, 6 | Key catalogue | TRUE | rows counted under each heading; sum 73 |
| 3 | The 35 steps of the per-key check order, and the code each step answers | Flows | TRUE (35 of 35) | the handler body in source order: `site_name`; `site_short_name`; `guest_submission_enabled`; the email check for `self_signup_enabled` then `guest_submission_enabled`; `ticket_prefix`; `audit_retention_days`; `password_rehash_grace_days`; two `refuseChoice`; three staff booleans; the seven-key boolean loop; `refuseConnectionSettings`; the six-key boolean loop; `reopen_window_days`; `mfa_enforced_roles`; `passkey_required_roles`; `available_queue_roles`; `reopen_target_status_name`; `api_key_max_lifetime_years`; `attachment_max_mb`; `guest_attachment_max_mb`; the two guest counters; `guest_attachments_enabled`; scan policy; scan address; infected; mismatch; `validateReputationConfig`; refresh; four overrides; allowed types; email domains; auto-assign; the SSO guard; the scope warning |
| 4 | Order of the first checks: machine, body decode, read-only and `_set`, unknown (first in sorted order), step-up | Rules 3 to 6, flowchart | TRUE | handler lines 1 to 85 of the function; `slices.Sort(unknown)`; `415 unsupported_media_type` in `readJSON` |
| 5 | The 28 randomly drawn rows: value check, "absent reads as", reader | Key catalogue | TRUE (28 of 28) | readers and constants read; for example `GuestAttachmentMaxPerTicket` 1 to 50 default 5, `AttachmentMaxMB` 1 to 100 default 25, `SiteShortNameMaxRunes = 30` with `Cf`, `Zl`, `Zp` and control characters refused, `ReopenTargetStatusName` "New", `ClosedReopenPolicy` "off", `overrideMode` "user", `MismatchHandling` reads only `wrap` as wrap, `ReputationKey` trimmed |
| 6 | The 12 further rows named under Method | Key catalogue | TRUE (12 of 12) | same reading; refresh intervals 7, 14, 30, 90 days and 0 |
| 7 | Seeds per migration and "20 rows after every migration on an empty database" | Data | TRUE | migrations read; scratch database count is 20 |
| 8 | `000016` has no conflict clause | Data | TRUE | plain `INSERT INTO settings(key,value) VALUES ...` |
| 9 | Rule 9: a whitespace-only secret reads as not set; a non-string reads as set | Rules | TRUE | `hasSecretValue` |
| 10 | Rule 16: `ticket_scope_enforced` | Rules | TRUE | `TicketScopeEnforced` returns false on a read error; `scopeEnforcedFrom` returns true for a non-boolean or null |
| 11 | Rule 15: a provider that is on needs a key, saved in the same write or stored; CIRCL needs none | Rules | TRUE | `validateReputationConfig` |
| 12 | `mcp_connection_redirect_hosts`: at most 50 entries | catalogue, edge case 16 | TRUE | `MaxAllowListEntries = 50`; `checkRedirectHosts` |
| 13 | `https_required` only when turning the switch on from off | catalogue, step 12 | TRUE | `want && !s.adminSvc.MCPConnectionsEnabled(...)` then `usableBaseURL` |
| 14 | Setup writes `update_check_enabled`, `post_upgrade_130_seen` (true) and `mcp_connections_enabled` | catalogue | TRUE | `setupstore.go` lines 90 to 96 |
| 15 | `SLA_ENABLED` sets `sla_enabled` true at start and never turns it off | Configuration | TRUE | `main.go` lines 331 and 332 |
| 16 | `auth.RecentAuthWindow` is 15 minutes | Counts, rule 5 | TRUE | `session.go:182` |
| 17 | The mask change is audited as `audit_mask_changed`; `Store.Set` writes no audit entry | Events | TRUE | `handler_admin_audit.go:357`; `adminstore.Store.Set` has no audit call |
| 18 | The three operationIds | Interfaces | TRUE | `openapi.yaml` lines 7827, 7893, 8134 |
| 19 | `update_check_result` is `{checked_at, latest}` | catalogue | TRUE | `updatecheck.go` lines 53 and 56 |
| 20 | `post_upgrade_130_seen` is read by the frontend | catalogue | TRUE | `frontend/src/lib/afterUpgrade.ts:7`: `settings.post_upgrade_130_seen !== true` |
| 21 | All 39 tests named in the rules, edge cases and "Tests that pin it" | several | TRUE by name | every function exists |
| 22 | Rule 12: a damaged choice setting does not block other saves | Rules | UNVERIFIABLE here | follows from `inForce` and the page sending only changed keys; the test exists and was not run |

## Gaps

- Rule 6 says "a call that reaches the handler with an administrator's API key gets
  [`session_required`]". The parity golden file shows no caller that reaches the handler that way
  (every key is answered by the route first). The sentence is conditional and true of the code;
  saying "no current credential reaches it" would stop a reader looking for the case.

## Diagram check

One flowchart. Its order matches the handler: machine check, body decode, read-only, unknown,
step-up, per-key checks, SSO guard, writes, reload, warning or 204. The decode box and the SSO
guard box asked for by the first review are both present.

## Required fixes

None.

## What I could not check

- No Go test was run.
- The owner note of each key (last column) was not checked; most of those notes are planned.
- Of the 73 rows, 33 were not re-read for value check and default this round (their writer and
  dump class were checked by script). The first review read all 73.

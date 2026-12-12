---
title: Review of settings-keys
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of settings-keys

Accuracy review of [[settings-keys]] at the pinned commit. Reviewer: Fable. The note is in a
zero-tolerance area (data model, and the 73-key table was named zero tolerance by the brief).

## Summary verdict

**FAIL.** The note goes back to its writer.

What holds, checked for every key by script and by reading the code:

- The key count is 73. `settings.go` declares 72 `Key*` constants in the indented block and
  `KeyPasskeyRequiredRoles` on its own line. `settingPolicy()` has 73 rows and no constant is
  missing from it.
- The writer and dump class of **all 73 keys** in the catalogue tables matches `settingPolicy()`.
  The same holds for all 73 entries of the Key index. No mismatch.
- The split is 27 step-up, 3 server, 43 session; 25 step-up shown, 2 step-up flag, 3 server
  hidden, 38 session shown, 5 session flag. DESIGN.md says the same (73: 27, 3, 43).
- The group headings (18, 5, 12, 18, 14, 6) match the rows under them and sum to 73.
- The "Absent reads as" value of all 73 keys matches the reader in `service.go` (or the absence of
  a reader for the four deprecated keys and the two server-written keys).
- The order of the first four PATCH checks (machine, read-only and `_set`, unknown, step-up) matches
  `handleUpdateSettings`.
- A scratch database built from the 75 up migrations holds 20 `settings` rows.

What fails:

- Five rows of the 73-key table say "not checked by the PATCH" for keys the PATCH does check.
- The seed table omits a key that migration 000016 seeds.
- Two statements count the deprecated keys wrongly.
- The note says machine credentials cannot read settings. An administrator's API key with the
  `settings:read` scope can.
- The note says the settings page sends the whole dump back. It sends only what changed.

Counts: about 204 claims checked (73 catalogue rows, 73 index entries, 58 others). 12 wrong,
9 imprecise, 2 not verifiable.

## Method

- Parsed `backend/internal/domain/admin/settings.go` by script: every `Key*` constant and every row
  of `settingPolicy()`. Compared the class of each key with the catalogue row and the index entry.
- Read every reader in `backend/internal/domain/admin/service.go` and compared it with the
  "Absent reads as" column, key by key.
- Read `handleUpdateSettings`, `refuseConnectionSettings`, `ssoSettingsWarning`,
  `validateReputationConfig`, `validateAutoAssign`, `refuseSiteNameTooLongForEmail`,
  `handleGetSettings`, `hasSecretValue` and `choiceSettings`.
- Built scratch database `hb_rev_r3` from every up migration, read `settings`, dropped it.
- Read the parity golden file `backend/internal/server/testdata/parity/rest.golden` for who may
  call the three routes.

## Claims table

Only claims that are wrong, imprecise or notable are listed one by one. Everything else in the
catalogue was checked and is TRUE (see the summary).

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 73 keys; 72 in the block plus one | Counts | TRUE | script over `settings.go`: 73 constants, 73 policy rows | none |
| 2 | Writer and dump of every key | Key catalogue, Key index | TRUE (73 of 73, twice) | `settings.go#settingPolicy` | none |
| 3 | `saml_metadata_url`: "string; not checked by the PATCH" | catalogue, Sign-in | WRONG | `ssoSettingsWarning` runs when the body names any of the four SAML keys (`touchesSAML`). It refuses null and a wrong type (`unmarshalSetting`), refuses a URL and XML together (`samlSettings.metadataRefusal`), and runs the lockout guard (`refuseIfOrphaning`). All answer `400 bad_request` | see Required fixes 1 |
| 4 | `saml_metadata_xml`: "string; not checked by the PATCH" | catalogue | WRONG | same; the XML is also parsed (`auth.ParseIdPMetadataXML`) and refused when invalid or too large | fix 1 |
| 5 | `saml_cert_pem`: "string; not checked by the PATCH" | catalogue | WRONG | same; null and a wrong type are refused | fix 1 |
| 6 | `oidc_issuer_url`: "string; not checked by the PATCH" | catalogue | WRONG | `ssoSettingsWarning` type-checks it, and refuses the write when OIDC ends up enabled with a blank issuer, client id or secret (`errIncompleteOIDCConfig`) | fix 1 |
| 7 | `oidc_client_id`: "string; not checked by the PATCH" | catalogue | WRONG | same | fix 1 |
| 8 | `oidc_redirect_url`: "string; not checked by the PATCH" | catalogue | TRUE | it is not in the key list of `ssoSettingsWarning`; nothing reads it before `SetRaw` | none |
| 9 | 000016 seeds `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret` | Data, seed table | WRONG | `000016_oidc_settings.up.sql` seeds five rows; the fifth is `oidc_redirect_url` as `""`. The scratch database shows the row | fix 2 |
| 10 | 20 rows after every migration on an empty database | Data | TRUE | scratch database: 20 rows (7 + 3 + 2 + 5 + 1 + 1 + 1). The note's own seed table adds up to 19, because of claim 9 | none |
| 11 | "The three deprecated attachment reputation keys and the deprecated VirusTotal pair" | Rules, rule 17 | WRONG | there are four deprecated keys in two pairs: `attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider`, `attachment_reputation_api_key` | fix 3 |
| 12 | "The four deprecated attachment reputation keys and the VirusTotal pair" | Security notes | WRONG | same four keys; this sentence counts six | fix 3 |
| 13 | "Staff, requesters and every machine credential are refused" (said of the routes that read and write) | Who may write | WRONG for the two GET routes | `capability/table.go`: `AdminSettingsRead` has the admin cell `y`, not `sess`. `rest.golden`: `GET /api/v1/admin/settings` and `GET /api/v1/admin/settings/policy` answer 2xx to `admin_key:settings:read` | fix 4 |
| 14 | GET rows: "administrator, session" | Interfaces, REST | WRONG | same evidence | fix 4 |
| 15 | "They send the whole dump back on save" | Interfaces, UI | WRONG | `frontend/src/pages/admin/settings/buildSettingsPatch.ts`: "Only what changed is sent", and keys ending `_set` are never sent. The comment in `choiceSettings` says the page sent the dump back "until #394" | fix 5 |
| 16 | "A boolean key given a null is refused by its own code" | Edge cases, 3 | WRONG | the cited test expects `invalid_reputation_config` for the four reputation toggles and `bad_request` for the others. Every other boolean key goes through `unmarshalSetting` and `handleError`, which answers `400 bad_request`. No boolean key has a code of its own | fix 6 |
| 17 | "A null, a wrong JSON type, or a value outside the list gets the setting's own error code" | Rules, rule 13 | IMPRECISE | true for the ten choice settings only (`refuseChoice`). For every other key a null or wrong type is `400 bad_request` | fix 6 |
| 18 | Machine credential refused "with `403 session_required`" | Rules, rule 6 | IMPRECISE | the handler answers `session_required` and the cited test pins it. But `rest.golden` shows scoped administrator keys answered `403 insufficient_scope` and an OAuth client `403 forbidden` on the same route, because the route layer answers first | say which layer answers which credential |
| 19 | Reader exceptions are `sla_enabled`, `sla_alerts_enabled`, `mcp_enabled` | Rules, rule 20 | IMPRECISE | the list is not complete. `ReadMCPConnectionsEnabled` returns an error for a stored non-boolean. `MCPConnectionRedirectHosts` returns an error on a read fault. `ticket_scope_enforced` reads a non-boolean as on, not as its default. `attachment_scan_policy` has a derived default, not a fixed one | list all of them, or say "see each row" |
| 20 | `oidc_enabled`: "boolean" | catalogue | IMPRECISE | also refused when it would be on with a blank issuer, client id or secret, and when the change would leave no way to sign in | add both |
| 21 | `allowed_email_domains`: "JSON array of strings; each must be ASCII" | catalogue | IMPRECISE | the ASCII check runs only when the value decodes as an array of strings. A null, a string or a number is stored as sent (`json.Unmarshal` error is ignored) | say so; it is a gap in the code worth a question callout |
| 22 | `auto_assign_user_ids`: "a service user is refused" | catalogue | IMPRECISE | `validateAutoAssign` also refuses an id that is not a UUID, an unknown user, and a user who is not staff or administrator. Null, `""` and `[]` clear the setting. A disabled account is accepted | add |
| 23 | `attachment_scan_address`: "anything else is refused `invalid_scanner_address`" | catalogue | IMPRECISE | a null or a non-string is `400 bad_request`. Only a string in a wrong form is `invalid_scanner_address`. `validScannerAddr` accepts any non-empty text after `unix://` | split the two cases |
| 24 | "`site_name` longer than the email size limit is refused" | Edge cases, 4 | IMPRECISE | `refuseSiteNameTooLongForEmail` refuses only when a stored email template's HTML part would newly pass 100 KiB with the new name. There is no length limit on the name itself. The code is `site_name_too_long_for_email`. A non-string value is not refused | reword; give the code |
| 25 | `api_key_max_lifetime_years` 0 or 6 refused, cited to `TestAPIKeyLifetime_FollowsTheSetting` | Edge cases, 7 | IMPRECISE (citation) | the sentence is true (`ValidAPIKeyMaxLifetime`). The cited test does not send 0 or 6. `TestAPIKeyMaxLifetimeSetting` in the same file does | change the citation |
| 26 | Order: machine, read-only or `_set`, unknown, step-up, per-key | Flows, diagram | TRUE | `handleUpdateSettings`, in that order. The read-only loop runs before the unknown-key loop | none |
| 27 | Step-up asks before any value is read | Rules, rule 5 | TRUE | `bodyNamesAny(body, admin.StepUpKeys()) && !authmw.RecentAuthOrRefuse(...)` precedes every per-key check; `RecentAuthWindow` is 15 minutes; code `reauth_required`, 403 | none |
| 28 | Dump is an allow-list; hidden and unknown rows are left out | Rules, rule 7 | TRUE | `handleGetSettings` | none |
| 29 | Every secret gets a `_set` flag even with no row; whitespace reads as not set; a non-string reads as set | Rules, 8 and 9 | TRUE | `handleGetSettings`, `hasSecretValue` | none |
| 30 | Choice keys report the value in force | Rules, rule 11 | TRUE | `choiceSetting.inForce`; `attachment_scan_policy` has no fallback and is left out when damaged | none |
| 31 | Signup and guest submission cannot be turned on while email is off; compared with the stored value | Rules, rule 14 | TRUE | `handleUpdateSettings`, code `email_required` | state the code in the note |
| 32 | Reputation provider needs its key; CIRCL never refused for that | Rules, rule 15 | TRUE | `validateReputationConfig` | none |
| 33 | Only the mask change is audited, as `audit_mask_changed` | Rules, rule 18 | TRUE | `saveAuditMask`, `auditMaskChange`; the entry is skipped when the value did not change | none |
| 34 | Retention clamped to 36525 on read | Rules, rule 19 | TRUE | `Service.AuditRetentionDays` | none |
| 35 | `SLA_ENABLED` sets `sla_enabled` to true at start | catalogue and Configuration | TRUE | `backend/cmd/server/main.go` calls `SetBool(ctx, admin.KeySLAEnabled, true)` | none |
| 36 | Setup writes `update_check_enabled`, `post_upgrade_130_seen` and `mcp_connections_enabled` | catalogue | TRUE | `setupstore.go#Store.Run` | none |
| 37 | The four deprecated keys are read by nothing | catalogue | TRUE | no non-test Go file outside `settings.go` names them | none |
| 38 | Secrets are stored as plain JSON text | Security notes | TRUE | `adminstore.go#Store.Set`; no encryption step | none |
| 39 | `post_upgrade_130_seen` is read by the frontend in `afterUpgrade.ts` | catalogue | UNVERIFIABLE here | the file names the key; I did not read how it uses it | none |
| 40 | A damaged choice setting does not block other saves | Rules, rule 12 | UNVERIFIABLE here | follows from `inForce` and from the page sending only changed keys; the test was not run | none |

## Gap list (what a rebuilder would have to guess)

1. **The per-key order.** Edge case 1 says the order is part of the response, but the note never
   gives it. The order in `handleUpdateSettings` is: `site_name`; `site_short_name`;
   `guest_submission_enabled` (type); the email check for `self_signup_enabled` then
   `guest_submission_enabled`; `ticket_prefix`; `audit_retention_days`;
   `password_rehash_grace_days`; `closed_reopen_policy`; `audit_mask_requester_names`;
   `staff_can_view_ticket_change_history`; `staff_can_view_follow_audit`;
   `staff_can_create_api_keys`; `update_check_enabled`, `post_upgrade_130_seen`,
   `sla_alerts_enabled`, `users_show_items`, `guests_show_types`, `guests_show_items`,
   `mcp_enabled`; `mcp_connections_enabled`, `mcp_connection_redirect_hosts`; `mfa_enabled`,
   `ticket_scope_enforced`, `sla_enabled`, `self_signup_enabled`, `open_registration_enabled`,
   `saml_enabled`; `reopen_window_days`; `mfa_enforced_roles`; `passkey_required_roles`;
   `available_queue_roles`; `reopen_target_status_name`; `api_key_max_lifetime_years`;
   `attachment_max_mb`; `guest_attachment_max_mb`; `guest_attachment_max_per_ticket`;
   `guest_attachment_uploads_per_hour`; `guest_attachments_enabled`; `attachment_scan_policy`;
   `attachment_scan_address`; `attachment_infected_handling`; `attachment_mismatch_handling`; the
   reputation providers in the order virustotal, metadefender, polyswarm, circl;
   `attachment_reputation_refresh`; the four staff email overrides (assigned, activity, group,
   SLA); `attachment_allowed_types`; `allowed_email_domains`; the two auto-assign keys; the SSO
   guard; the scope warning. Then the writes.
2. **The error code of each refusal.** The table gives a code for some keys and none for most.
   A rebuilder needs: `bad_request` for a null, a wrong type and every range check; and the named
   codes `readonly_setting`, `unknown_setting`, `reauth_required`, `session_required`,
   `email_required`, `https_required`, `invalid_site_short_name`, `site_name_too_long_for_email`,
   `invalid_ticket_prefix`, `invalid_closed_reopen_policy`, `invalid_audit_mask_requester_names`,
   `invalid_scan_policy`, `invalid_scanner_address`, `invalid_infected_handling`,
   `invalid_mismatch_handling`, `invalid_reputation_config`, `invalid_reputation_refresh`,
   `invalid_staff_email_override`, `invalid_allowed_types`, `invalid_allowed_email_domains`,
   `invalid_auto_assign`.
3. **The writes are not one transaction.** The loop calls `SetRaw` once per key, in map order. A
   failure part way leaves earlier keys written. The note says "the first refusal ends the request
   with nothing written", which is true of refusals and not of a store fault.
4. **The success response.** `204` with no body, or `200` with `{"warning": "..."}`. The note's
   diagram shows it; the text does not say what produces a warning (the SSO guard, turning scope on
   with OAuth clients in no group, the SSO reload, `saml_enabled` on while SAML is not loaded).
5. **The keys the PATCH does not type-check at all**: `site_name` (a number is stored),
   `oidc_redirect_url`, `allowed_email_domains` when it is not an array, the two deprecated
   non-secret keys, the two deprecated secret keys, and the three live reputation keys when their
   provider is off.
6. **`passkey_required_roles` self-lockout rule**: refused only when the save newly lists the
   saver's own role and the saver holds no passkey. The table says "a write that locks the saver
   out", which does not give the rule.
7. **The policy endpoint's third field**: `connections_base_url` with `usable` and `reason`. The
   note mentions it without the field names.

## Diagram check

One flowchart. Its order matches the code (claim 26). Two details it leaves out: the body is
decoded between the machine check and the read-only check (a body that is not a JSON object is
refused there), and the SSO guard can refuse after the per-key checks with `400 bad_request`. The
box "Write each key, audit the mask change" is right.

## Open questions in the note

- `ticket_cc_*` keys: real. DESIGN.md lists them as planned; the code has no row.
- `mfa_enforced_roles` names are not checked: real, confirmed in the handler.
- Secrets stored as plain text: real.
- "Whether a generic audit entry is written by some other layer": can be closed. `Store.Set` in the
  admin store writes no audit entry, and the handler calls nothing else. The answer is no.
- "No test pins `site_short_name` or the extension pattern": not re-checked.

## Required fixes

1. Catalogue rows `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem`, `oidc_issuer_url`,
   `oidc_client_id`. Old text: `string; not checked by the PATCH`. New text:
   `string; a null or a wrong type is refused (bad_request). The SSO guard also runs: see the note under the table`.
   Add under the table: "A body that names any of the four SAML keys, or `oidc_enabled`,
   `oidc_issuer_url`, `oidc_client_id` or `oidc_client_secret`, goes through `ssoSettingsWarning`.
   It refuses a metadata URL and metadata XML together, refuses XML that does not parse or is too
   large, refuses OIDC enabled with a blank issuer, client id or secret, and refuses a change that
   would leave no way to sign in. Each is `400 bad_request`." Keep `oidc_redirect_url` as it is.
2. Seed table, row 000016. Old text: `` `oidc_enabled` false, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret` as "" ``.
   New text: `` `oidc_enabled` false, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret`, `oidc_redirect_url` as "" ``.
   In the catalogue row for `oidc_redirect_url`, change `""` to `"" (seeded)`.
3. Rule 17. Old text: `The three deprecated attachment reputation keys and the deprecated VirusTotal pair`.
   New text: `The four deprecated keys (the VirusTotal pair and the single-provider pair)`.
   Security notes. Old text: `The four deprecated attachment reputation keys and the VirusTotal pair are still writable.`
   New text: `The four deprecated keys are still writable.`
4. "Who may write". Old text: `Staff, requesters and every machine credential are refused.`
   New text: `Staff and requesters are refused. A machine credential is refused every write. An administrator's API key that holds the settings:read scope may call the two GET routes; an OAuth client may not.`
   In the REST table, change the two GET rows from `administrator, session` to
   `administrator: a session, or an API key with settings:read`.
5. UI. Old text: `They send the whole dump back on save, which is why server-kept keys are hidden from the dump`.
   New text: `They send only the keys that changed, and never a key ending in _set. Server-kept keys are hidden from the dump because an older page sent the whole dump back`.
   Cite `frontend/src/pages/admin/settings/buildSettingsPatch.ts`.
6. Edge case 3. Old text: `A boolean key given a null is refused by its own code.`
   New text: `A null is refused for every checked key: bad_request for a boolean, the scanner address and the allowed types; invalid_reputation_config for a reputation toggle; the setting's own code for a choice key.`
   Rule 13: limit the sentence about "the setting's own error code" to the choice settings.
7. Fix the imprecise claims 18 to 25 as the table says.
8. Add the per-key order and the error codes (gaps 1 and 2).

## What I could not check

- I ran no Go test. Test citations were checked by reading the test, for the ones in the table.
- I did not read the frontend beyond `buildSettingsPatch.ts`.
- I did not verify the owner note of each key (the last column); those notes are mostly planned.
- Edge cases 5, 6, 8 to 17 were checked against the handler code, not against their cited tests.

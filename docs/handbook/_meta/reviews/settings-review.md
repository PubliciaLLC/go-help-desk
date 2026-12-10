---
title: Review of settings
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of settings

Accuracy review of [[settings]] at the pinned commit. Reviewer: Fable. The brief named the
settings write rules zero tolerance, so every numbered rule and every edge case was checked, not
a sample.

## Summary verdict

**FAIL (one WRONG claim in a zero-tolerance write rule; the fix is one sentence).** Rule 15 says
that a checked boolean, integer or string is decoded with `unmarshalSetting` and answers
`400 bad_request` for a null or a wrong type. That is false for `site_short_name`,
`ticket_prefix`, the reputation toggles and keys and the two auto-assign keys, and it disagrees
with [[settings-keys#Rules]] rule 13, which has it right. Everything else about who may write,
the order of the outer checks, the classes and the counts is true.

Counts: 47 claims checked (26 rules, 7 edge cases, 1 data paragraph, 3 REST rows, 2 UI claims,
1 events paragraph, 4 security notes, 3 open questions), 1 wrong, 4 imprecise, 1 unverifiable.

Method:

- Counted the keys by script (Python over `backend/internal/domain/admin/settings.go`): 73
  `Key*` string constants, 73 rows of `settingPolicy()`, the two sets equal. Classes: 25 step-up
  shown, 2 step-up flag, 3 server hidden, 38 session shown, 5 session flag. So 27 step-up (2
  secrets), 3 server, 43 session (5 secrets): rule 3 holds. No constant ends in `_set`.
- Ran the tests that need no database:
  `go test -run 'TestSettingPolicy|TestKnownKeys|TestIsKnownKey|TestUpdateCheckKeys' ./internal/domain/admin/`
  passed. Database-backed server tests were read, not run (another agent held the shared database).
- Read `handleUpdateSettings`, `handleGetSettings`, `handleGetSettingsPolicy`, `refuseChoice`,
  `unmarshalSetting`, `refuseNullSetting`, `hasSecretValue`, `saveAuditMask`, `auditMaskChange`,
  `RecentAuthOrRefuse`, `RecentAuth`, `readJSON`, the admin router, `Service.GetBool`,
  `Service.Snapshot`, `Service.TicketScopeEnforced`, `adminstore.Store`, `queries/settings.sql`,
  the frontend router and the nine page components.
- Read the DESIGN.md sections "Settings: one table (C-04, DE-9, C-20)" and "The pages".

## Claims

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Rule 1: one constant plus one policy row; six lists derived from the map | TRUE | `settings.go#settingPolicy`, `keysWhere`, `KnownKeys`, `IsServerKeptKey`, `StepUpKeys`, `ServerKeptKeys`, `SecretKeys` | none |
| 2 | Rule 2: a test parses the source and fails for a constant without a row or a row without a constant | TRUE | `settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow` checks both directions | none |
| 3 | Rule 3: 73 rows, 27/3/43, 2 and 5 secrets; lists pinned by name, session by count | TRUE | script count; `TestSettingPolicy_TheDecisions` (`require.Equal(t, 43, sessionKeys)`) | none |
| 4 | Rule 4: sign-in keys are step-up | TRUE | `TestSettingPolicy_AuthKeysAreStepUp`, seven name prefixes | none |
| 5 | Rule 5: secret-looking names are flag or hidden, five exemptions | TRUE | `TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt`, stems and the five keys match | none |
| 6 | Rule 6: hidden if and only if server-written | TRUE | last loop of `TestSettingPolicy_TheDecisions` | none |
| 7 | Rule 7: no key ends `_set`; PATCH refuses the suffix as `readonly_setting` | IMPRECISE (citation) | True in code and by script. `TestIsKnownKey` only shows that `oidc_client_secret_set` is not a known key; it pins neither the refusal code nor that no declared key ends `_set` | Cite `handler_admin_secret_flag_test.go#TestSettings_RefuseAWriteToASecretPresenceFlag` for the refusal and add a question callout: no test pins that no declared key ends `_set` |
| 8 | Rule 8: migration-seeded and page-sent keys are known | TRUE | both tests read; the page test also reads the `enabledSetting`, `keySetting` and `key:` table entries | none |
| 9 | Rule 9: secret keys read `[redacted]` in an audit diff | TRUE | `audit.go#redactedPlaceholder`, `redactMap` | none |
| 10 | Rule 10: admin role, second factor, settings resource, `DenyMachineCredentials` on PATCH | TRUE | `routes.go#Server.adminRouter` lines for `/settings` | none |
| 11 | Rule 11: handler refuses a machine before reading the body | TRUE | first statement of `handleUpdateSettings`; `TestSettingsHandler_RefusesAMachineWithoutTheRouter` mounts the handler bare | none |
| 12 | Rule 12: no machine writer class | TRUE | `Writer` has three values | none |
| 13 | Rule 13: order machine, decode, read-only or `_set`, unknown (first in sorted order), step-up, per-key, SSO guard | TRUE | read in order; `TestSettingsPatch_StepUpKeysAsk` subtest "an unknown or read-only key is answered before the proof is asked for" | none |
| 14 | Rule 14: one bad key refuses the whole body | TRUE | every refusal returns before the write loop; test read | none |
| 15 | Rule 15: a checked boolean, integer or string is decoded with `unmarshalSetting` and answers `400 bad_request` | **WRONG** | `site_short_name` uses `unmarshalSetting` and answers `invalid_site_short_name` (handler line 365). `ticket_prefix` uses bare `json.Unmarshal`: a non-string is `bad_request`, a null decodes to `""` and answers `invalid_ticket_prefix`. Reputation toggles and keys answer `invalid_reputation_config`; auto-assign keys `invalid_auto_assign`. Role lists (arrays) also go through `unmarshalSetting` | see Required fixes 1 |
| 16 | Rule 16: writes are not one transaction; one `SetRaw` per key in map order | TRUE | write loop; `audit_mask_requester_names` goes through `saveAuditMask`, which also calls `SetRaw` | none |
| 17 | Rule 17: `204`, or `200 {"warning"}` from four sources | TRUE | `ssoSettingsWarning`, `scopeEnforcementWarning`, `reloadSSOAfterSettings`, `samlRequiredButNotLoadedWarning` | none |
| 18 | Rule 18: no defaults table; generic getters return errors | TRUE | `Service.GetBool`, `GetInt`, `GetString`, `ReopenWindowDays` (7) | none |
| 19 | Rule 19: readers that differ are listed in settings-keys rule 20 | TRUE | `Service.MCPEnabled` returns an error; `scopeEnforcedFrom` reads a non-boolean as on | none |
| 20 | Rule 20: seeded values are starting values | TRUE | `000001_init.up.sql` line 297 is the `INSERT INTO settings` | none |
| 21 | Rule 21: the dump is an allow-list; flag is true "when a non-blank value is stored" | IMPRECISE | `hasSecretValue`: a JSON string must be non-blank after trimming, but a stored value that is not a string counts as present whenever it has any bytes | see Required fixes 3 |
| 22 | Rule 22: policy route returns `step_up`, `server_kept`, `connections_base_url` | TRUE | `handleGetSettingsPolicy`, `nonNil` | none |
| 23 | Rule 23: nine flat routes with `requireAdmin` | TRUE | `router.tsx` lines 251 to 299; `requireAdmin` | none |
| 24 | Rule 24: two redirects, `replace: true`, no user check | TRUE | `adminSettingsRoute`, `adminEmailTemplatesRoute` | none |
| 25 | Rule 25: a page sends only edited keys | TRUE (test not run) | `buildSettingsPatch.ts` exists; test title present | none |
| 26 | Rule 26: the two texts | TRUE | `SettingsPageShell.tsx` line 31; `primitives.tsx#LOCK_TEXT` begins with the quoted words | none |
| 27 | Edge case 1: typo, wrong case, unknown beside valid | TRUE | four cases of `TestUpdateSettings_UnknownKeyRefusesTheWholeBody` | none |
| 28 | Edge case 2: `_set` flag sent back | TRUE | `TestSettings_RefuseAWriteToASecretPresenceFlag` | none |
| 29 | Edge case 3: stale session, step-up key with a bad value; session key alone is written | TRUE | subtests one and three of `TestSettingsPatch_StepUpKeysAsk` | none |
| 30 | Edge case 4: unknown or read-only wins over step-up | TRUE | subtest four | none |
| 31 | Edge case 5: API key, any known key, even null | TRUE | `TestSettingsPatch_MachineRefusedEveryKey` sends `{k: nil}` for every known key | none |
| 32 | Edge case 6: stray row left out | TRUE | `handleGetSettings` skips a key with no policy | none |
| 33 | Edge case 7: damaged choice setting | TRUE | `choiceSetting.inForce`; empty fallback for `attachment_scan_policy` | none |
| 34 | Data: "The store has four operations" | IMPRECISE | `queries/settings.sql` has five statements; `SetSettingIfEmpty` (line 8) is left out. The store type also has `GetMany` and `SetSAMLSPPair` | see Required fixes 2 |
| 35 | REST: three routes, capabilities and cells | TRUE | `capability/routes.go` rows 262, 263; `table.go` rows 221, 222 | none |
| 36 | REST: security-warnings and post-upgrade share the resource and capability | TRUE | `routes.go` groups; `RouteCaps` rows 257, 261 | none |
| 37 | UI table: pages and components | TRUE | nine imports and nine routes | none |
| 38 | UI table: sections in order | IMPRECISE | Authentication heading is "OIDC / OpenID Connect", not "OIDC"; the three MCP sections are headed "AI assistants (MCP)", "AI assistant connections" and "Connected apps across the help desk". Order is right | see Required fixes 4 |
| 39 | UI: "File size" heading | UNVERIFIABLE | the heading is in `components/admin/AttachmentSizeLimitSection`, which was not opened; DESIGN "The pages" says "File size" | none |
| 40 | Events: only a change of `audit_mask_requester_names` is audited | TRUE | `auditMaskChange` returns when `after == before`; no other audit call in the handler | none |
| 41 to 44 | Security notes (four) | TRUE | covered by rules 10 to 14 and 21; secrets are plain JSON in `settings.value` | none |
| 45 | Open question: writes are not a transaction | REAL | rule 16 | none |
| 46 | Open question: Authentication page also renders the MCP sections | REAL | `AuthenticationSettingsPage.tsx` lines 34 to 36; DESIGN "The pages" row lists six | none |
| 47 | Open question: OpenAPI `SettingsValues` omits some keys | REAL (test comment read, test not run) | `openapi_settings_values_test.go` | none |

## Gaps (what a rebuilder would have to guess)

1. The `readonly_setting` loop walks a Go map, so when a body holds several read-only or `_set`
   keys the one named is not fixed (unlike `unknown_setting`, which is sorted). Not stated.
2. `RecentAuthOrRefuse` treats a proof more than `auth.ProofClockSkew` in the future as no proof,
   and a zero `ProvedAt` as stale. Rule 13 gives only "older than 15 minutes". Link
   [[fresh-proof-reauth]] from the rule or state it.
3. The two refusal messages for `readonly_setting` differ (server-kept key versus presence flag);
   neither text is given.
4. The dump's `Content` shape: a flat JSON object, raw stored JSON per shown key. Stated only by
   implication.
5. The policy response is `connections_base_url: {usable, reason}`; the reasons are four fixed
   sentences in `usableBaseURL` and are not given here (they are behaviour the pages show).
6. Rule 16 does not say that the reload of SSO and the mask audit run on a context detached from
   the request (`context.WithoutCancel`).

## Disagreements between DESIGN.md and the code

Confirmed from the writer's open questions:

- DESIGN "The pages" lists six sections for Authentication; the page renders nine.

Not flagged by the writer, found in this review:

- DESIGN "Settings: one table" says the policy route returns `{"step_up": [...], "server_kept":
  [...]}`. The code also returns `connections_base_url`. The note states the code; add a question
  callout.
- DESIGN says "the eleven keys a key could change until now" and names eleven (four staff-email
  overrides among them). The code comment above `settingPolicy` and the tests say nine
  (`TestSettingPolicy_TheDecisions` lists nine, with `mcp_enabled` and one override;
  `TestSettingsPatch_MachineRefusedEveryKey` has "the nine regression keys", with
  `site_logo_url`). The three lists differ. No behaviour depends on it.
- DESIGN's table of rows lists four `ticket_cc_*` keys as planned. None exists at the pinned
  commit, and the note rightly does not mention them.

## Diagram check

The flowchart matches the router and the handler: role and second factor, resource and
`DenyMachineCredentials`, the handler's own machine check, decode, read-only, unknown, step-up,
per-key and SSO guard, write, answer. One label is loose: "400 with the key's code" for a per-key
refusal, when a failed lookup inside a check (auto-assign, passkey count, the SSO guard's reads)
answers `500`. Suggest "refused (400) or a store fault (500)".

## Required fixes

1. Rule 15, old text: "A checked boolean, integer or string is decoded with `unmarshalSetting`,
   which refuses a JSON `null` and a wrong type as `400 bad_request`; a choice setting is refused
   with its own code (`refuseChoice`, table `choiceSettings`). Some keys have no type check;
   [[settings-keys#Flows]] lists them."
   New text: "Most checked booleans, integers, strings and role lists are decoded with
   `unmarshalSetting`, which refuses a JSON `null` and a wrong type, and the handler answers
   `400 bad_request`. Five groups answer with another code: a choice setting uses its own code
   (`refuseChoice`, table `choiceSettings`); `site_short_name` answers `invalid_site_short_name`
   for a null, a wrong type or an invalid value; `ticket_prefix` is decoded with a bare
   `json.Unmarshal`, so a non-string is `bad_request` and a null or an invalid string is
   `invalid_ticket_prefix`; a reputation toggle or key answers `invalid_reputation_config`; the
   two auto-assign keys answer `invalid_auto_assign`. Some keys have no type check;
   [[settings-keys#Flows]] lists them, and [[settings-keys#Rules]] rule 13 lists the codes."
2. Data, old text: "The store has four operations: `GetSetting` ... and `SetSetting` (insert, or
   update the value on conflict)." New text: "The queries file has five statements: `GetSetting`
   ..., `SetSetting` (insert, or update the value on conflict) and `SetSettingIfEmpty` (the same
   upsert, but it updates only while the stored value is the empty string; it reports the rows
   affected). Only `Store.SetSAMLSPPair` uses the last one ([[saml]])." Add the line citation
   for line 12 of `backend/queries/settings.sql`.
3. Rule 21, old text: "(true when a non-blank value is stored)". New text: "(true when the
   stored value is a JSON string that is not blank after trimming, or is any JSON value that is
   not a string)". Add a citation of `hasSecretValue`.
4. UI table, Authentication row, old text: "SAML, OIDC, Multi-factor authentication, Passwords,
   API keys, Registration, then the MCP sections". New text: "SAML, OIDC / OpenID Connect,
   Multi-factor authentication, Passwords, API keys, Registration, AI assistants (MCP), AI
   assistant connections, Connected apps across the help desk".
5. Rule 7: replace the `TestIsKnownKey` citation as the claims table says.
6. Add the two question callouts under "Disagreements" (policy response shape; eleven versus
   nine keys).

## What I could not check

- No database-backed test was run. The server tests cited were read in full where a verdict
  rests on them.
- No frontend test was run; titles were matched by text and the components read.
- The `File size` heading (claim 39).
- The per-key check order is owned by [[settings-keys]] and was reviewed there
  ([[settings-keys-recheck-review]]); here only the outer order was traced.

---
title: "Review: settings (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: settings (recheck)

Second-pass accuracy review of [[settings]] at the pinned commit, after the note failed its first
review ([[settings-review]]) and a fixer applied the findings. Reviewer: Fable. The settings write
rules are zero tolerance. Each first-round finding was checked in the code, not in the first
review, and a new sample was drawn, weighted to the text the fixer added.

## Summary verdict

**PASS WITH FIXES. The note does not fail a second time.**

The WRONG claim of the first round (rule 15) is now true, group by group. Five of the six
first-round fixes are true as applied. The sixth added two question callouts, and one of them
reports a disagreement between DESIGN.md and the code that does not exist: it follows the first
review, which was wrong on this point. That callout and one omission in rule 15 are IMPRECISE.
Neither is a statement about who may write a setting or about the table.

Counts: 22 new claims checked, 0 wrong, 2 imprecise, 0 unverifiable. First-round findings: 6 of
6 applied; 5 true as applied, 1 (fix 6) half true.

The margin is small: 2 of 22 is 9%, and the limit for a FAIL outside the zero-tolerance rules is
more than 10%. Both replacement texts are below.

Method: code read at the worktree HEAD. No Go test was run (the shared Postgres is in use by
another agent). Files opened: `handler_admin_settings.go` (`handleUpdateSettings` whole,
`refuseChoice`, `handleGetSettings`, `handleGetSettingsPolicy`, `unmarshalSetting`,
`refuseNullSetting`, `hasSecretValue`, `validateReputationConfig`, `validateAutoAssign`),
`handler_admin_audit.go` (`saveAuditMask`, `auditMaskChange`), `middleware/reauth.go`,
`domain/auth/session.go`, `connections.go` (`usableBaseURL`, `loopbackHost`), `respond.go`
(`handleError`), `queries/settings.sql`, `domain/admin/settings.go` (`keysWhere`, the comment
above `settingPolicy`), `domain/ticket/ticket.go` (`trackingPrefixPattern`), the nine page
components and their section titles, and DESIGN.md lines 7013, 7052 and 8488 to 8499.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Rule 15 said every checked value answers `400 bad_request` (WRONG) | rewritten | Yes. `unmarshalSetting` errors wrap `user.ErrValidation`, which `handleError` answers `400 bad_request`. `refuseChoice` answers the setting's own code for null and a wrong type in both the strict and the bare branch. `site_short_name` answers `invalid_site_short_name` for any `unmarshalSetting` or `ValidSiteShortName` failure. `ticket_prefix` uses bare `json.Unmarshal` (`bad_request` for a non-string) and `ValidateTrackingPrefix`, whose pattern `^[A-Z0-9]{1,8}$` refuses the empty string a null decodes to. `validateReputationConfig` errors answer `invalid_reputation_config`. One omission, see N10 |
| 2 | Data: "four operations" | rewritten | Yes. `settings.sql` has five statements; `SetSettingIfEmpty` updates only `WHERE settings.value = '""'::jsonb` and is `:execrows`. The five line citations land on the statement or its name line |
| 3 | Rule 21: when a flag is true | reworded | Yes. `hasSecretValue`: a string must be non-blank after trimming; a value that is not a string is present when it has any bytes |
| 4 | UI table, Authentication row | reworded | Yes. The nine section titles are "SAML", "OIDC / OpenID Connect", "Multi-factor authentication", "Passwords", "API keys", "Registration", "AI assistants (MCP)", "AI assistant connections", "Connected apps across the help desk", in the page's order |
| 5 | Rule 7 citation | replaced, callout added | Yes. `TestIsKnownKey` only asserts that `oidc_client_secret_set` is not a known key |
| 6 | Two question callouts (policy response shape; eleven versus nine keys) | added | Half. Eleven versus nine: true (DESIGN.md line 7013 says "the eleven keys"; the comment above `settingPolicy` says "nine keys"). Policy response shape: not a disagreement, see N20 |

Gap items of the first review that the fixer also applied: the map-walk naming of
`readonly_setting`, the three stale-proof conditions, the two refusal messages, the flat dump
shape, the four `reason` sentences and the detached context. All are in the new sample.

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | With several read-only keys the one named is not fixed (rule 13) | TRUE | `for k := range body` over a map, first hit returns |
| N2 | The two `readonly_setting` messages (rule 13) | TRUE | both strings match the handler, character for character |
| N3 | Stale means older than 15 minutes, no time, or more than the skew ahead (rule 13) | TRUE | `RecentAuth`: `ProvedAt.IsZero()`, `age < -auth.ProofClockSkew` (one minute), `age <= auth.RecentAuthWindow` (15 minutes) |
| N4 | The unknown key named is the first in sorted order (rule 13) | TRUE | `slices.Sort(unknown)`, `unknown[0]` |
| N5 | Step-up is asked after read-only and unknown, before any value is read (rule 13) | TRUE | order of the handler |
| N6 | `unmarshalSetting` refusals answer `400 bad_request` (rule 15) | TRUE | `handleError`, the `user.ErrValidation` arm |
| N7 | A choice setting answers its own code for null and a wrong type (rule 15) | TRUE | `refuseChoice`, both branches |
| N8 | `ticket_prefix`: `bad_request` for a non-string, `invalid_ticket_prefix` for null (rule 15) | TRUE | bare `json.Unmarshal`; the pattern needs one to eight characters |
| N9 | Role lists go through `unmarshalSetting` (rule 15) | TRUE | `mfa_enforced_roles`, `passkey_required_roles` |
| N10 | "the two auto-assign keys with `invalid_auto_assign` for a wrong type or an unknown id" (rule 15) | IMPRECISE (omission) | `validateAutoAssign` also refuses an id that is not a UUID, a user who is a service account, and a user who is not staff or administrator, all as `invalid_auto_assign`. It skips a JSON `null` (`!isJSONNull(raw)`), so null is accepted and stored, unlike every other group in this rule. A failed lookup is `500` |
| N11 | The mask save and the SSO reload run detached (rule 16) | TRUE | `saveAuditMask`: `ctx = context.WithoutCancel(ctx)`; `reloadSSOAfterSettings(context.WithoutCancel(...))`. The mask save is detached whenever the key is in the body, changed or not; "of a changed" is loose but harmless |
| N12 | Writes are one `SetRaw` per key in map order, not a transaction (rule 16) | TRUE | the write loop |
| N13 | The dump is one flat object; `_set` entries are booleans; every secret has one (rule 21) | TRUE | `handleGetSettings` |
| N14 | `usable`: the conditions (rule 22) | TRUE | `usableBaseURL`, `loopbackHost` (`localhost` or a loopback IP) |
| N15 | The four `reason` sentences and their order (rule 22) | TRUE | same function, in that order |
| N16 | `step_up` and `server_kept` are sorted and never null (rule 22) | TRUE | `keysWhere` sorts; `nonNil` |
| N17 | `204`, or `200 {"warning"}` (rule 17) | TRUE | tail of the handler |
| N18 | "File size" heading on the attachments page (UI table) | TRUE | `components/admin/AttachmentSizeLimitSection.tsx`; unverifiable in the first round |
| N19 | Only `Store.SetSAMLSPPair` uses `SetSettingIfEmpty` (Data) | TRUE | `adminstore.go` |
| N20 | "DESIGN's policy route is described as returning `{"step_up": [...], "server_kept": [...]}`. The code also returns `connections_base_url`" (Open questions) | IMPRECISE | True of the section "Settings: one table (C-04, DE-9, C-20)" (line 7052). But DESIGN.md, section "The person's controls and the administrator's" (line 8496), says the page "learns why from `GET /admin/settings/policy`, which gains `connections_base_url: {"usable": bool, "reason": "…"}`". DESIGN and the code agree; the callout reports a difference that is not there |
| N21 | Eleven keys in DESIGN, nine in the code comment (Open questions) | TRUE | lines quoted above |
| N22 | Flow: "400 with the key's code; 500 if a lookup in a check fails" | TRUE | `validateAutoAssign` and `ssoSettingsWarning` errors go to `handleError` |

## Gap list

1. Rule 15 does not say that a JSON `null` for an auto-assign key is accepted (N10).
2. Rule 15 does not name the `500` a failed lookup inside a check answers; the flow diagram does.
3. A body sent with a content type other than `application/json` is `415`; rule 13 gives the
   status and not the code (`unsupported_media_type`). Minor: [[errors-and-envelope]] owns it.

## Diagram check

The flowchart matches the router and the handler, and its per-key box now names the `500`. The
step-up box still says "proof older than 15 min" only; rule 13 has the full condition. Acceptable.

## Required fixes

1. Open questions, old text: "> [!question] DESIGN's policy route is described as returning
   `{"step_up": [...], "server_kept": [...]}`. The code also returns `connections_base_url` (rule
   22). The note states the code."
   New text: "> [!question] DESIGN describes the policy response in two places. The section
   "Settings: one table (C-04, DE-9, C-20)" gives `{"step_up": [...], "server_kept": [...]}`; the
   section "The person's controls and the administrator's" says the route gains
   `connections_base_url: {"usable": bool, "reason": "…"}`. The code returns all three (rule 22),
   so DESIGN and the code agree; only the first section is out of date."
2. Rule 15, old text: "the two auto-assign keys with `invalid_auto_assign` for a wrong type or an
   unknown id."
   New text: "the two auto-assign keys with `invalid_auto_assign` for a wrong type, a value that
   is not a UUID, an id that names nothing, and (for `auto_assign_user_ids`) a service account or
   a user who is not staff or an administrator; a JSON `null` for either key is accepted and
   stored, and a failed lookup is `500`."

## What I could not check

- No Go test was run, database-backed or not; the tests cited by the changed rules were matched
  by name through the checker and their bodies were not re-read in this round.
- No frontend test was run.
- The per-key check order belongs to [[settings-keys]] ([[settings-keys-recheck-review]]).

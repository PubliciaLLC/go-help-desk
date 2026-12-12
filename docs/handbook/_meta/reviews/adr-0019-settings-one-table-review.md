---
title: "Review: adr-0019-settings-one-table"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0019-settings-one-table

Accuracy review of [[adr-0019-settings-one-table]] at the pinned commit. Security area; every number was recounted.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Every count is right. One imprecise ordering, and one place where the code comment and DESIGN.md disagree and the note quotes only the comment.

Counts: 17 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Recount of the `settingPolicy()` map literal in `backend/internal/domain/admin/settings.go`:

- **73 keys**, none twice.
- **27 step-up**: 25 plain plus 2 secret (`KeySAMLKeyPEM`, `KeyOIDCClientSecret`).
- **3 server**: `KeyPasswordRehashStartedAt`, `KeyUpdateCheckResult`, `KeySiteLogoURL`.
- **43 session**: 38 plain plus 5 secret (the VT key, the reputation API key, the VirusTotal, MetaDefender and PolySwarm keys).
- DESIGN's table header says "73: 27 step-up, 3 server, 43 session".

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | One row per key with two fields | Decision | TRUE | `SettingPolicy{Writer, Dump}` | none |
| 2 | Three writers: session, step-up, server | Decision | TRUE | `WriterSession`, `WriterStepUp`, `WriterServer` | none |
| 3 | Three dump values: shown, flag (`<key>_set`), hidden | Decision | TRUE | `DumpShown`, `DumpFlag`, `DumpHidden` | none |
| 4 | 73 keys; 27 step-up (25 + 2); 3 server; 43 session (38 + 5) | Decision | TRUE | recount above | none |
| 5 | No key is writable by a machine credential | Decision | TRUE | no machine writer exists; the handler refuses `isMachine(r)` first | none |
| 6 | "The code comment says the review found nine keys" | Decision | IMPRECISE | The comment does say nine. DESIGN, section "Settings: one table (C-04, DE-9, C-20)", says "the eleven keys a key could change until now" and lists eleven | Keep the quote and add a question callout: the comment says nine, DESIGN lists eleven |
| 7 | Step 1: the route class is `session` | PATCH steps | TRUE | `routePolicy`: `PATCH /api/v1/admin/settings` is `classSession`, `stepUpConditional` | none |
| 8 | Step 2: the handler refuses a machine with `403 session_required` before reading the body | PATCH steps | TRUE | `isMachine(r)` check precedes `decodeJSON` | none |
| 9 | Steps 3 and 4, in that order: unknown key `400 unknown_setting`, then server-kept or `_set` key `400 readonly_setting` | PATCH steps | IMPRECISE | The handler checks `IsServerKeptKey` and the `_set` suffix first, then unknown keys. A body with one of each is answered `readonly_setting`. Each fact is right; the numbered order is not the code's | Swap steps 3 and 4 |
| 10 | The whole body is refused and nothing is written | PATCH steps | TRUE | unknown check runs before any validation or write; the first unknown key, sorted, is named | none |
| 11 | Step 5: a body naming a step-up key needs a recent proof | PATCH steps | TRUE | `bodyNamesAny(body, admin.StepUpKeys()) && !authmw.RecentAuthOrRefuse(...)` | none |
| 12 | `audit_retention_days` is step-up, "the one setting that destroys evidence" | Decision | TRUE | comment in the map, and DESIGN | none |
| 13 | A machine credential can read settings with the scope | Consequences | TRUE | `GET /api/v1/admin/settings` is `classMachine` with `settings:read` | none |
| 14 | `TestSettingPolicy_EveryKeyConstantIsARow` | Tests | TRUE | every `Key*` constant has a row with a writer and a dump; every row has a constant | none |
| 15 | `TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt` | Tests | TRUE | stems `key`, `secret`, `token`, `pass`, `pem`; five exemptions, each with a reason | none |
| 16 | `TestSettingPolicy_AuthKeysAreStepUp` and `TestSettingPolicy_TheDecisions` | Tests | TRUE | prefix scan requires step-up; the step-up list (27 names) and the server list are pinned by name | none |
| 17 | Date 2026-11-28, commit 0eae6ddd; decider not recorded | header | TRUE | `git log` | none |

## Gaps

1. The body is decoded into a map, so the decoder's `unknown_field` never applies; the unknown key is answered by name as `unknown_setting`. One line would stop a rebuilder using a struct.
2. `GET /admin/settings/policy` returns the step-up and server-kept lists from the table (DESIGN). Not mentioned.
3. A stored row with no table entry is omitted from the dump, not echoed (DESIGN, "The dump is an allow-list"). The "Do not fix" section mentions it; the Decision does not.
4. The list of step-up keys is not in the note. A rebuilder must read the code or DESIGN for the 27 names.
5. The four planned `ticket_cc_*` keys DESIGN lists are not rows at the pin. Worth a line so nobody "adds the missing rows".

## Diagram check

No diagram in the note.

## Required fixes

1. Swap PATCH steps 3 and 4 (claim 9).
2. Add the nine-versus-eleven question callout (claim 6).

## Could not check

- The third list `TestSettingPolicy_TheDecisions` pins was read only as far as the server list. The ADR says "three lists"; two were read.
- No Go test was run.

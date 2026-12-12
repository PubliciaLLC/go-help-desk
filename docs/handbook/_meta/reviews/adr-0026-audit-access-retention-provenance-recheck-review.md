---
title: "Review: adr-0026-audit-access-retention-provenance (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0026-audit-access-retention-provenance (recheck)

Second-pass accuracy review of [[adr-0026-audit-access-retention-provenance]] at the pinned commit, after the note failed its first review ([[adr-0026-audit-access-retention-provenance-review]]). Reviewer: Fable. Zero-tolerance area (audit).

## Verdict

**PASS WITH FIXES.** Every first-round finding is fixed, and each fix is true in the code and in DESIGN.md. 26 new claims checked: 0 wrong, 1 imprecise, 0 unverifiable. The one imprecise sentence is a wording gap that matters to a rebuilder (the allow-list is applied when an entry is served, not when it is stored). All eleven cited test bodies were opened and pin what the note says.

## First-round findings

| # | First-round finding | Fixed | Is the fix true | Evidence |
|---|---|---|---|---|
| 24 (WRONG) | "The access rule and the default are both recorded as owner decisions in DESIGN" | yes | TRUE | The note now says the access rule is the owner's (Erik, 2026-11-03) and the retention default has no recorded decider. DESIGN, "Admin-Wide Audit View": "**Administrators only** (Erik, 2026-11-03 ...)" and "The default is deliberate", with no name |
| 15 (IMPRECISE) | "for a key or client" left out the connection token | yes | TRUE | The note now names an API key, an OAuth client or an MCP connection token, and the three kinds. `provenance.go`: `CredentialAPIKey`, `CredentialOAuthClient`, `CredentialOAuthToken` ("an MCP connection's token") |
| 19 (IMPRECISE) | The archive-table alternative was cited to DESIGN as considered | yes | TRUE | Now marked "Inferred, not recorded as considered". The quoted words "hard-deletes anything older, with no archive table" are DESIGN's exact text |
| 20 (IMPRECISE) | "an administrator's key cannot be used by a staff account" | yes | TRUE | Now: a staff-owned key cannot carry `audit:read` (`WithinRole` over `ScopesForRole("staff")`), and the admin router refuses a staff-role credential (`RequireRole(user.RoleAdmin)` in `adminRouter`) |
| Citation | Sources listed `.claude/CLAUDE.md` | yes | TRUE | The line is gone |
| Citation | `design_sections` listed "Decisions taken without the owner" | yes | TRUE | The frontmatter now lists "Admin-Wide Audit View" and "MCP hardening (1.3.0)" only; both headings exist and both are used |
| Gap 1 | Sweep timing, batch size, order, locking, shutdown | yes | TRUE | See new claims 8 to 11 |
| Gap 2 | The settings endpoint refuses above the cap; the reader clamps | yes | TRUE | See new claims 6 and 7 |
| Gap 3 | `cli` as the sixth door; an entry may name its own `via` | yes | TRUE | See new claims 13 and 14 |
| Gap 4 | Out-of-set values stored as null | yes | TRUE | See new claim 16 |
| Gap 5 | Missing tests | yes | TRUE | Seven tests added; see new claims 20 to 26 |
| Gap 6 | The allow-list's contents are not in the note | no | n/a | Still a gap; see Gaps |
| Gap 7 | `credential_id` is sent only by the admin-wide view | yes | TRUE | DESIGN: "this view also sends `credential_id` ... which is not a secret"; "The per-ticket feed sends `via` and `credential_kind` but not the id" |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | DESIGN says the view is built not to display PII or data under FERPA, HIPAA, SOX or PCI-DSS (Context) | TRUE | DESIGN, "Admin-Wide Audit View", second paragraph, same list | none |
| 2 | The route is `GET /api/v1/admin/audit` under the admin router (Decision, Access) | TRUE | `server.go`: `r.Route("/api/v1", ...)` and `r.Mount("/admin", s.adminRouter())`; `routes.go`: `r.With(authmw.RequireResource(auth.ResourceAudit)).Get("/audit", s.handleListAdminAudit)` | none |
| 3 | A machine credential also needs `audit:read`; a session needs none (Decision, Access) | TRUE | `RequireResource` maps GET to the read action; comment above the route; `TestAdminAudit_MachineCredentialsNeedAuditRead` | none |
| 4 | "Every before and after diff passes through `audit.Redact`" (Decision, Allow-list) | IMPRECISE | True of what is served: `audit.Redact` is called in `handler_admin_audit.go` and `handler_tickets.go` only. It is not applied on write: `auditstore.Store.Create` marshals `e.Before` and `e.After` as given. The note says the mask is applied at serving, but never says so of the allow-list, and a rebuilder could redact at write and lose the stored trail | "Every before and after diff is passed through `audit.Redact` when it is served, in both the admin-wide view and a ticket's own feed. The stored entry is not redacted." |
| 5 | A secret-looking key is shown as `[redacted]` (Decision, Allow-list) | TRUE | `redactMap`: `isSensitive(k)` first, `redactedPlaceholder = "[redacted]"` | none |
| 6 | The settings endpoint refuses a value above 36,525 days (Decision, Retention) | TRUE | `handler_admin_settings.go`: `if days > admin.AuditRetentionMaxDays` returns an error; `AuditRetentionMaxDays = 36525` | none |
| 7 | The reader clamps a stored value above that to 36,525 (Decision, Retention) | TRUE | `Service.AuditRetentionDays`: `if v > AuditRetentionMaxDays { return AuditRetentionMaxDays }` | none |
| 8 | The sweep runs two minutes after start and then every 24 hours (Decision, Retention) | TRUE | `auditRetentionFirstRun = 2 * time.Minute`, `auditRetentionEvery = 24 * time.Hour`, both passed in `main.go`. The ticker starts with the process, so the later runs are 24, 48, ... hours after start | none |
| 9 | Batches of 5,000 (Decision, Retention) | TRUE | `purgeBatchSize = 5000` in `auditstore.go` | none |
| 10 | Oldest first, with `FOR UPDATE SKIP LOCKED`; hard delete, no archive table (Decision, Retention) | TRUE | `queries/audit.sql`, `DeleteAuditLogBatch`: `ORDER BY old.created_at LIMIT ... FOR UPDATE SKIP LOCKED`, then `DELETE` | none |
| 11 | A shutdown stops the sweep between batches (Decision, Retention) | TRUE | `DeleteOlderThan` checks `ctx.Err()` at the top of each loop; the sweep's context is the scheduler context | none |
| 12 | The six doors are web, api, mcp, guest, system and cli (Decision, Provenance) | TRUE | `audit.Vias()`; the CHECK `audit_log_via_check` in migration 000075 | none |
| 13 | The `cli` door is set by the server-console commands (Decision, Provenance) | TRUE | `cmd/server/unlock.go` and `cmd/server/resetfactors.go` set `Provenance{Via: audit.ViaCLI}`; no other non-test use | none |
| 14 | The store fills provenance from the context when the entry does not name its own `via` (Decision, Provenance) | TRUE | `Store.Create`: `if e.Via == "" { p, _ = audit.ProvenanceFrom(ctx) }` | none |
| 15 | An entry with no provenance is stored with nulls, never as `system` (Decision, Provenance) | TRUE | `provenanceColumns` makes `via` invalid for ""; `TestAuditProvenance_NoneIsNull` | none |
| 16 | A value outside the closed sets is stored as null, not refused, pinned by `TestAuditProvenance_UnknownValuesAreStoredNull` (Decision, Provenance) | TRUE | Test body: door "browser" gives a null `via` with the credential kept; kind "session" gives null kind and id with the door kept | none |
| 17 | The scheduler sets `system` on the context it creates, and only its roots carry it (Decision, Provenance) | TRUE | `schedulerContext` in `cmd/server/main.go` is the only non-test use of `audit.ViaSystem` | none |
| 18 | Provenance shipped in 1.3.0 with migration 000075 (header) | TRUE | DESIGN: "**Which door, which credential** (1.3.0; migration 000075)"; the migration file adds three columns, three CHECKs and one partial index | none |
| 19 | Alternative: a default retention period, "including the 365-day figure" | TRUE | DESIGN: "a 365-day default would delete the first year of history ..." | none |
| 20 | `TestAuditProvenance_StoreFillsFromTheContext` (Tests) | TRUE | Asserts `api`, `api_key` and the id from the context; a session stores a door and no credential; an entry's own `via` wins | none |
| 21 | `TestAuditProvenance_ConstantsMatchTheMigration` (Tests) | TRUE | Parses both `IN (...)` lists from the 000075 up file and compares them with `audit.Vias()` and `audit.CredentialKinds()` | none |
| 22 | `TestMigration075_AuditProvenance` creates the columns, the CHECKs and the index "on a test database" (Tests) | TRUE | It runs the up file against a temporary stand-in `audit_log` in the test database and counts 3 columns, 3 constraints and the index, then runs down and up again | none |
| 23 | `TestAdminAudit_RefusesStaffOnEveryCredential`: staff get 403 with every credential (Tests) | TRUE | Five cases (session, key, key carrying `audit:read`, OAuth client with and without `audit:read`), all 403 | none |
| 24 | `TestAdminAudit_MachineCredentialsNeedAuditRead` (Tests) | TRUE | `tickets:read` and `tickets:write` give 403, `audit:read` gives 200, an administrator session gives 200 | none |
| 25 | `TestAuditSettings_Validation` refuses a retention above 36,525 days (Tests) | TRUE | Case "retention just over the cap" (`AuditRetentionMaxDays + 1`) expects 400; the cap itself expects 204 | none |
| 26 | `TestProvenance_ContextRoundTrip`, `TestRunAuditRetention_NeverPurgesWhenRetentionIsForever`, `TestRedact_FreeTextAndUndecidedFieldsAreLeftOut`, `TestParityMatrix_TheAuditMaskIsSeen` (Tests) | TRUE | Bodies re-read: round trip incl. `context.WithoutCancel`; forever, 0 and -1 never call purge; only `status_id` survives; staff and admin over three profiles for the ticket feeds, admin for the admin log | none |

## Number recounts

- Retention cap: 36,525 (`AuditRetentionMaxDays = 36525`). Batch: 5,000. First run: 2 minutes. Interval: 24 hours.
- Doors: six. Credential kinds: three. Migration 000075: three columns, three CHECK constraints, one index.
- Tests cited: eleven; all eleven exist and were opened.

## Gaps

1. The allow-list's contents are still not in the note, and the note does not say which note holds them. Acceptable for an ADR if the audit chapter lists them; say where.
2. No test is cited for the reader's clamp (a stored value above the cap read as the cap). The endpoint refusal is cited.
3. The sweep runs on its timer whether or not a window is set, and reads the setting on each run, so turning retention on needs no restart. The note says "When a window is set, the sweep runs ..."; a rebuilder could start the goroutine only when a window is set at boot.

## Diagram check

No diagram in the note.

## Required fixes

1. Decision, Allow-list. Old: `Every before and after diff passes through `audit.Redact`, which keeps only keys on an allow-list.` New: `Every before and after diff is passed through `audit.Redact` when it is served, in both the admin-wide view and a ticket's own feed. It keeps only keys on an allow-list. The stored entry is not redacted.`
2. Optional: add the live-setting sentence of gap 3.

## Could not check

- No Go test was run and no scratch database was built; the migration and the tests were read.
- The contents of `shownKeys` were not compared with any note, because this note does not list them.

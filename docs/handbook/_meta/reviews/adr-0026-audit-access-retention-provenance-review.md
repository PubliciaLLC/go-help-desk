---
title: "Review: adr-0026-audit-access-retention-provenance"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0026-audit-access-retention-provenance

Accuracy review of [[adr-0026-audit-access-retention-provenance]] at the pinned commit. Zero-tolerance area (audit).

## Summary verdict

**FAIL.** One WRONG claim in a zero-tolerance note: "What would reverse it" says DESIGN.md records the retention default as an owner decision. It does not, and the ADR's own header says the decider of the default is not recorded. Three imprecise statements. The four decisions themselves (access, allow-list, retention, provenance) match the code.

Counts: 24 claims checked, 1 wrong, 3 imprecise, 0 unverifiable.

Recounts: the retention cap is **36,525** days (`AuditRetentionMaxDays = 36525`). There are **six** doors (`Vias()`: web, api, mcp, guest, system, cli) and **three** credential kinds (`api_key`, `oauth_client`, `oauth_token`). Migration `000075_audit_provenance.up.sql` alters `audit_log`, adds three CHECK constraints and one index on `credential_id`.

Method: read `audit.Redact` and `redactMap`, `provenance.go` (whole file), `auditstore.Store.Create` and `DeleteOlderThan`, `admin.Service.AuditRetentionDays`, `runAuditRetention`, `schedulerContext` and every use of `ViaSystem` and `ViaCLI`, `auth.ScopesForRole` and `WithinRole`, the audit line of `adminRouter`, the four cited test bodies, and DESIGN.md sections "Admin-Wide Audit View" (in full), "Decisions taken without the owner" and the "Who did it, through what" paragraph of "MCP hardening (1.3.0)".

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Access rule dated 2026-11-03, "Erik, 2026-11-03" | header | TRUE | DESIGN: "**Administrators only** (Erik, 2026-11-03: staff \"can see the history on a ticket but not the whole audit log\")" | none |
| 2 | Decider not recorded for the retention default and the provenance rule | header | TRUE | DESIGN says "The default is deliberate" and names nobody; the provenance paragraph names nobody | none |
| 3 | In the 1.3.0 betas the view was open to staff, narrowed to their scope; the narrowing and its SQL were removed | Context | TRUE | DESIGN, same paragraph | none |
| 4 | A default period would delete the first year of history a day after an upgrade | Context | TRUE | DESIGN, "Retention is opt-in and off by default" | none |
| 5 | `GET /api/v1/admin/audit` is administrators only, under the admin router, for every credential | Decision, Access | TRUE | `adminRouter` uses `RequireRole(user.RoleAdmin)`; the audit route is registered there | none |
| 6 | A machine credential also needs `audit:read` | Decision, Access | TRUE | `r.With(authmw.RequireResource(auth.ResourceAudit)).Get("/audit", ...)`; `routePolicy` row is machine with `audit:read` | none |
| 7 | No staff role holds that scope and `WithinRole` refuses it for a staff-owned key | Decision, Access | TRUE | `ScopesForRole("staff")` is four scopes with the comment "No audit:read"; `WithinRole` errors on a scope outside the role's list | none |
| 8 | Staff read a ticket's history through `tickets:read` on the ticket's own audit route | Decision, Access | TRUE | `routes.go`: `r.Get("/audit", s.handleListTicketAudit)` in the ticket router; DESIGN | none |
| 9 | `Redact` keeps only allow-listed keys; free text, nested values and unlisted fields are left out | Decision, Allow-list | TRUE | `redactMap`: `shownKeys[normaliseKey(k)] && !isContainer(v)` | none |
| 10 | A secret-looking key is shown as `[redacted]` | Decision, Allow-list | TRUE | `isSensitive(k)` gives `redactedPlaceholder`; `TestRedact_SecretNamedFieldsShowAsRedacted` | none |
| 11 | `audit_retention_days` is a step-up setting | Decision, Retention | TRUE | `settingPolicy`: `KeyAuditRetentionDays: stepUp` | none |
| 12 | Unset, zero, negative or unreadable means keep forever | Decision, Retention | TRUE | `AuditRetentionDays`: `err != nil or v <= 0` returns `AuditRetentionForever` | none |
| 13 | A value above 36,525 days is clamped | Decision, Retention | TRUE | `if v > AuditRetentionMaxDays { return AuditRetentionMaxDays }` | none |
| 14 | A daily sweep hard-deletes older rows in batches, with no archive table | Decision, Retention | TRUE | `auditRetentionEvery = 24 * time.Hour`; `DeleteOlderThan` loops `DeleteAuditLogBatch` | see gap 1 |
| 15 | Each entry names its door and, "for a key or client", the credential kind and id | Decision, Provenance | IMPRECISE | There is a third kind: `oauth_token`, an MCP connection's token, whose id is the connection's | "for a key, an OAuth client or an MCP connection token" |
| 16 | The store fills provenance from the context when the entry does not name its own `via` | Decision, Provenance | TRUE | `Store.Create`: `if e.Via == "" { p, _ = audit.ProvenanceFrom(ctx) }` | none |
| 17 | An entry with no provenance is stored with nulls, never as `system` | Decision, Provenance | TRUE | `WithProvenance` comment; `provenanceColumns`; `TestAuditProvenance_NoneIsNull` exists | Cite that test |
| 18 | `system` is a value only the scheduler's roots carry | Decision, Provenance | TRUE | the only non-test use of `ViaSystem` is `schedulerContext` in `cmd/server/main.go` | see gap 3 |
| 19 | Alternative: "An archive table before a hard delete", cited to DESIGN | Alternatives rejected | IMPRECISE | DESIGN states the fact ("hard-deletes anything older, with no archive table"). It does not say an archive table was considered and rejected | Mark as inferred, or move it to Consequences |
| 20 | "an administrator's key cannot be used by a staff account, because staff hold no `audit:read`" | Consequences | IMPRECISE | The sentence does not say what the code does. A key acts as its owner. What holds is: a key owned by a staff account cannot carry `audit:read`, and the admin router refuses the staff role whatever the scope | "A staff-owned key cannot carry `audit:read`, and the admin router refuses a staff-role credential in any case." |
| 21 | The requester-name mask is applied when an entry is served, not when stored | Consequences | TRUE | DESIGN, "Actor names": "**The mask is not a protection against the database.** It is applied when an entry is served, not when it is stored: the names are in the `users` table and the `actor_id` on every entry points at them" | none |
| 22 | The four pinning tests do what the bullets say | Tests | TRUE | `TestRedact_FreeTextAndUndecidedFieldsAreLeftOut` (only `status_id` survives); `TestRunAuditRetention_NeverPurgesWhenRetentionIsForever` (forever, 0 and -1 never call purge); `TestProvenance_ContextRoundTrip`; `TestParityMatrix_TheAuditMaskIsSeen` (staff and admin, three profiles) | none |
| 23 | Provenance is null on rows written before migration 000075 | Consequences | TRUE | DESIGN: "Entries written before 1.3.0 have nulls" | none |
| 24 | "The access rule and the default are both recorded as owner decisions in DESIGN" | What would reverse it | **WRONG** | Only the access rule carries the owner's name and a date. DESIGN says of the default "The default is deliberate" and names no decider. The ADR's header says the same: "not recorded for the retention default" | "The access rule is recorded as an owner decision in DESIGN, so changing it needs the owner. The retention default has no recorded decider; this ADR proposes that the owner decide it too." |

## Citation check

The Sources list ends with `.claude/CLAUDE.md`, section "Recorded architecture decisions". No bullet there is about the audit view, retention or provenance (the `writeAuditEntry` bullet is [[adr-0005-account-audit-best-effort]]). Remove the line.

`design_sections` lists "Decisions taken without the owner". That section's audit bullet ("Audit Log stays administrator-only") is about the settings page move, and it is listed as taken **without** the owner. The ADR body never uses it. Either explain it or drop it from the frontmatter and Sources: as it stands it invites the reading that the access rule was not the owner's.

## Gaps

1. The sweep: first run two minutes after start, then every 24 hours; batches of 5,000, oldest first, with `FOR UPDATE SKIP LOCKED`; a shutdown stops it between batches. The ADR says "daily" and "in batches".
2. The settings endpoint refuses a value above 36,525; the reader clamps a stored one. The ADR gives only the clamp.
3. `cli` is the sixth door, set by the two server-console commands (`unlock.go`, `resetfactors.go`). The ADR explains `system` and not `cli`. An entry may also name its own `via`, which the store then keeps.
4. A provenance value outside the closed sets is stored as null, not refused (`TestAuditProvenance_UnknownValuesAreStoredNull`).
5. Tests that pin the decisions and are not cited: `TestAuditProvenance_StoreFillsFromTheContext`, `TestAuditProvenance_NoneIsNull`, `TestAuditProvenance_ConstantsMatchTheMigration`, `TestMigration075_AuditProvenance`. No test is cited for the access rule (staff get 403 on every credential) or for the 36,525 clamp.
6. The allow-list's contents are not in the note. That is acceptable for an ADR if the audit chapter holds them; say where.
7. `credential_id` is sent only by the admin-wide view (DESIGN). Not mentioned.

## Diagram check

No diagram in the note.

## Required fixes

1. Rewrite the last sentence of "What would reverse it" (claim 24).
2. Add the connection token to the provenance sentence (claim 15).
3. Rewrite the first Consequences bullet (claim 20).
4. Mark the archive-table alternative as inferred (claim 19).
5. Remove the CLAUDE.md source line; resolve "Decisions taken without the owner".

## Could not check

- No scratch database was built: the three CHECK constraints of migration 000075 were read in the file, not probed.
- No Go test was run.

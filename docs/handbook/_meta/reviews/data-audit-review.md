---
title: "Review: data-audit"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-audit

Accuracy review of [[data-audit]] at the pinned commit. Zero-tolerance area (data model). Every
numbered rule was checked.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Two imprecise items: the list of audit writers outside the
audit store is incomplete, and the `000072` entry is described without its JSON key names. The
column table, the five indexes, the foreign key and the three CHECKs match the database. Both
data-repair writes were run against seeded rows and behave as the note says.

Counts: 27 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Method: scratch database built from all 75 up files; catalogue read for `audit_log`. Probes, each
inside a transaction that was rolled back:

- CHECK probes: `via = 'email'` refused by `audit_log_via_check`; `credential_kind = 'session'`
  refused by `audit_log_credential_kind_check`; a kind with no id, and an id with no kind, both
  refused by `audit_log_credential_pair_check`; `via = 'cli'` with kind `oauth_token` and an id
  accepted.
- `000053` re-run over seeded rows: an open ticket assigned to a soft-deleted user was unassigned
  and got one entry (`actor_id` NULL, entity `ticket`, action `unassigned`, `before`
  `{"assignee_user_id": "<user id>"}`, `after` `{"assignee_user_id": null}`, provenance all NULL). A
  resolved ticket of the same user, and an open ticket of a disabled user, were left alone and got
  no entry.
- `000072` re-run over seeded rows: keys of a deleted user (2), a disabled user (1) and a `user`
  role account (1) were deleted, an active staff key was kept, and one entry per account was
  written (`actor_id` NULL, entity `user`, action `api_keys_revoked`, `before` NULL, `after`
  `{"keys_revoked": N, "key_revocation_reason": "upgrade"}`, provenance all NULL).

Code read in `backend/internal/database/auditstore/auditstore.go`, `backend/queries/audit.sql`,
`backend/cmd/server/auditretention.go`, `backend/internal/domain/admin/service.go` and `settings.go`,
`backend/internal/server/handler_admin_audit.go`.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Column table (11 columns): types, nulls, defaults | audit_log | TRUE | catalogue | none |
| 2 | Five indexes besides the key, with the two partial predicates and `(credential_id, created_at DESC)` | Indexes | TRUE | `pg_indexes` | none |
| 3 | No index on `via` | Indexes | TRUE | `pg_indexes` | none |
| 4 | One foreign key, `actor_id` to `users(id)`, SET NULL | Foreign keys, Rule 4 | TRUE | `pg_constraint` | none |
| 5 | `audit_log_via_check`: NULL or one of six doors | CHECK, Rule 2 | TRUE | `pg_get_constraintdef`; probe | none |
| 6 | `audit_log_credential_kind_check`: NULL or one of three kinds; a session is not a kind | CHECK, Rule 2 | TRUE | `pg_get_constraintdef`; probe | none |
| 7 | `audit_log_credential_pair_check`: `(credential_kind IS NULL) = (credential_id IS NULL)` | CHECK, Rule 3 | TRUE | `pg_get_constraintdef`; both halves probed | none |
| 8 | Rule 1: id, entity type, entity id, action and creation time are required | Rule 1 | TRUE | `attnotnull` on the five columns | none |
| 9 | Rule 5: no foreign key on `entity_id` or `credential_id` | Rule 5 | TRUE | `pg_constraint` | none |
| 10 | `000053` writes one `unassigned` entry per ticket it cleared, no actor, assignee id in `before` and `after` | Data-repair | TRUE | probe above | none |
| 11 | `000072` writes one `api_keys_revoked` entry per account, entity `user`, no actor, `after` holding the count and the reason `upgrade` | Data-repair | TRUE, key names missing | probe above; the keys are `keys_revoked` and `key_revocation_reason` | IMPRECISE for a rebuilder: name the two keys |
| 12 | Neither migration sets provenance | Data-repair | TRUE | probe: `via`, `credential_kind`, `credential_id` NULL | none |
| 13 | Rule 6: the store sets `created_at` from the Go clock | Rule 6 | TRUE | `Store.Create` passes `CreatedAt: time.Now()` | none |
| 14 | Rule 7: an empty `Via` takes the context's provenance | Rule 7 | TRUE | `if e.Via == "" { p, _ = audit.ProvenanceFrom(ctx) }` | none |
| 15 | Rule 8: an unknown door or kind is stored as NULL, not refused | Rule 8 | TRUE | `provenanceColumns` uses `audit.ValidVia` and `audit.ValidCredentialKind` | none |
| 16 | Rule 9: a kind with a zero id stores no credential and keeps the door | Rule 9 | TRUE | `p.CredentialID == uuid.Nil` returns the door with empty kind and id | none |
| 17 | Rule 10: no query updates a row | Rule 10 | TRUE | no `UPDATE audit_log` in `queries/` or the stores | none |
| 18 | Rule 11: the only delete is the retention sweep | Rule 11 | TRUE | the only `DELETE FROM audit_log` outside migrations is `DeleteAuditLogBatch` | none |
| 19 | Rule 12: unset, zero, negative or unreadable keeps everything; above 36,525 reads as 36,525 | Rule 12 | TRUE | `Service.AuditRetentionDays`; `AuditRetentionMaxDays = 36525` | none |
| 20 | Rule 13: first pass after two minutes, then every 24 hours | Rule 13 | TRUE | `auditRetentionFirstRun = 2 * time.Minute`, `auditRetentionEvery = 24 * time.Hour` | none |
| 21 | Rule 14: batches of 5,000, oldest first, SKIP LOCKED, stop at the first short batch and on a cancelled context | Rule 14 | TRUE | `purgeBatchSize = 5000`; `DeleteOlderThan` loop; the query comment | none |
| 22 | Rule 15: a setting's entity id is `uuid.NewSHA1(uuid.NameSpaceOID, "setting:"+key)` | Rule 15, column table | TRUE | `handler_admin_audit.go#settingEntityID` | none |
| 23 | `audit_retention_days` is a step-up setting | Configuration | TRUE | `settings.go`: `KeyAuditRetentionDays: stepUp`; `WriterStepUp` is "a session that proved itself in the last 15 minutes" | none |
| 24 | The sweep logs `purged expired audit entries` with the count and the retention days | Events and audit | TRUE | `auditretention.go` | none |
| 25 | The store discards the marshal error of `before` and `after` | Open questions | TRUE | `before, _ := marshalMap(e.Before)` | none |
| 26 | Queries: `audit.sql` (six names) and `audit_feed.sql` (`ListAuditByEntityActions`) | Queries | TRUE for those files, incomplete | `backend/queries/categories.sql` holds three more `INSERT INTO audit_log` statements, inside `DeleteCategory`, `DeleteType` and `DeleteItem` (the `custom_field_detached` entries). They are the only audit inserts that do not go through the audit store | IMPRECISE: add them |
| 27 | "Written by other stores in the same transaction: `ticket.Atomic`, `adminstore.SetSAMLSPPair`, and the site-icon store" | audit_log | TRUE for the three named, incomplete (counted with row 26) | `auditstore.New` or `CreateAuditEntry` is also used by `authstore`, `connectionstore`, `customfieldstore`, `emailtemplatestore`, `passwordresetstore` and `userstore` | list them, or say "among others" and link the notes |

## Diagram check

- **erDiagram**: one solid edge (`users`, SET NULL) and three dotted credential references. Matches
  `pg_constraint` and the `000075` comment. The eleven attributes match the catalogue. Pass.
- **sequenceDiagram** (retention sweep): two-minute first pass, 24-hour tick, `AuditRetentionDays`,
  cap 36,525, `DeleteOlderThan`, loop until a short batch, the log line. Matches the code. Pass.

## Gaps a rebuilder would have to guess

1. The JSON keys of the `000072` entry (`keys_revoked`, `key_revocation_reason`) and which accounts
   it covers (deleted, disabled, or role `user`). The second belongs in [[data-credentials]]; the
   first belongs here.
2. That a categories delete writes audit rows with its own INSERT, taking provenance as statement
   arguments (row 26).
3. The rebuild checklist is entirely unticked although the note holds the content.

## Open questions in the note

Both are real. The paragraph before them (which id `credential_id` holds for an OAuth connection)
is an answered statement, not a question; it reads correctly against the `000075` comment.

## Required fixes

1. `audit_log`, Queries and "Written by other stores": add the three inline inserts in
   `backend/queries/categories.sql` and the other stores that write entries.
2. Data-repair, `000072`: "`after` holding the count and the reason `upgrade`" becomes "`after`
   holding `keys_revoked` (the count) and `key_revocation_reason` `upgrade`".
3. Tick the rebuild checklist or say what is missing.

## What I could not check

- `clientRevokedEntry` writing `oauth_grants.id` as the credential id was taken from the note and
  the migration comment; I did not read `connection/entries.go`.
- I did not run the named tests. Each named test function exists.

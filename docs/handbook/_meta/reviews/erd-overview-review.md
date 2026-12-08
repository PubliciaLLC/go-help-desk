---
title: "Review: erd-overview"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: erd-overview

Accuracy review of [[erd-overview]] at the pinned commit. Zero-tolerance area (data model).

## Summary verdict

**FAIL**, on one WRONG claim in a diagram: `users ||--o{ sessions` says every session has exactly
one user, but `sessions.user_id` is nullable. The foreign key table itself is exact: all 55 rows
match `pg_constraint` on child, columns, target, ON DELETE and constraint name, and every "Since"
migration is right. Two more claims are imprecise and two citations do not support their sentence.
The three corrections from the writers' cross-check are all in place and true.

Counts: 78 claims checked (55 foreign key rows, 23 others), 1 wrong, 3 imprecise, 0 unverifiable.

Method: scratch database `hb_rev_dm1` built from all 75 up files on PostgreSQL 16.16, then
dropped. The foreign key table was parsed from the note and compared by script with
`pg_constraint` (zero differences). Diagram edges were compared with the same rows and with
`attnotnull` of each child column. Deletes were probed in a rolled-back transaction.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 55 foreign keys; each row's child, columns, target, ON DELETE and constraint name | Every foreign key (55 rows) | TRUE | script diff of the note's table against `pg_constraint`: identical | none |
| 2 | "Since" migration of each of the 55 | Every foreign key | TRUE | every `REFERENCES` and `FOREIGN KEY` in the up files is in the migration named; `oauth_clients_user_id_fkey` is `000041`, `api_keys_created_by_fkey` is `000050`, the three composite keys are `000013`; `sla_records_ticket_id_fkey` survives `000043` unchanged | none |
| 3 | The 17 tables with no foreign key of their own | after the table | TRUE | catalogue query returns the same 17 names | none |
| 4 | `users \|\|--o{ sessions : "user_id CASCADE"` | Diagram 1 | **WRONG** | `sessions.user_id` is nullable (`000020` line 20, "NULL until the session belongs to someone"); the note's own legend says `\|\|` is "exactly one". The line must be `users \|o--o{ sessions` | see Required fixes |
| 5 | All other diagram edges: parent, child, cardinality, action | Diagrams 1 to 6 | TRUE | 55 edges counted across the six diagrams (the three composite keys are folded into the "+ composite" labels); every `\|o` is on a nullable column and every other `\|\|` on a NOT NULL one; `o\|` only on `password_reset_tokens` (PK) and `oauth_clients` (unique) | none |
| 6 | A user who is the reporter of a ticket with no guest email cannot be hard-deleted | Diagram 4 text | TRUE | probe: `DELETE FROM users` fails on `ticket_reporter_or_guest` | none |
| 7 | Assignee references clear normally; a deleted group leaves the ticket with the group cleared | Diagram 4 text, edge case 2 | TRUE | probe: both columns become NULL | none |
| 8 | No query deletes a ticket | Diagram 5 text | TRUE | no `DELETE FROM tickets` in `backend/queries` or in non-test Go | none |
| 9 | Rule 1: `sla_records.ticket_id` was the primary key until `000043`; now a partial unique index | Rules | TRUE | `000043` drops `sla_records_pkey`, adds `id`; `sla_records_current_idx` at line 30 | none |
| 10 | Rule 2: `oauth_clients.user_id` is unique and RESTRICT; "the client row is deleted before its user is soft-deleted" | Rules | IMPRECISE (minor) | constraint is right. `DeleteOAuthClient` (`backend/queries/auth.sql:124`) does both in ONE statement (a CTE soft-deletes the user, the main statement deletes the client); there is no "before" | "the client row is deleted and its user soft-deleted in one statement" |
| 11 | Rule 3: a category, type or item a ticket names cannot be deleted; "deleting a category cascades to its types, items, group scopes, canned responses and SLA policies" | Rules | IMPRECISE (material) | the cascade is real (probe: all five gone). But the cascade to `sla_policies` is refused when any `sla_records` row names one of those policies (`sla_records_policy_id_fkey` is RESTRICT), even when no ticket is left in the category. Probe: the category delete fails on `sla_records_policy_id_fkey`. [[data-catalogue-and-groups]] states this; this rule does not | add: "The category delete is refused while an SLA record names one of its policies (rule 5)." |
| 12 | Rule 3 cites `TestGroupStore_ForeignKeyViolations` | Rules | IMPRECISE (citation) | that test covers `AddMember` and `AddScope` with unknown ids. It deletes nothing | cite `backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_DeleteCategory_BlockedBySLARecord` and `#TestAdminCTI_InUseMessageCarriesTheCount`, or drop the test citation |
| 13 | Rule 4: a field definition with values cannot be deleted; its assignments cascade | Rules | TRUE | `000009` lines 15 and 27 | none |
| 14 | Rule 5: an SLA policy with a record cannot be deleted | Rules | TRUE | RESTRICT; the test exists | none |
| 15 | Edge case 1: `ticket_status_history.changed_by_user_id` is NO ACTION; the `down` of `000041` clears it | Edge cases | TRUE | `000008` line 6 has no ON DELETE; `000041` down line 6 | none |
| 16 | Edge case 2: `000053` needed no group repair | Edge cases | TRUE | `000053` touches `assignee_user_id` only | none |
| 17 | `audit_log.credential_id` points at `api_keys.id`, `oauth_clients.id` or `oauth_grants.id` (correction 1) | Unenforced references | TRUE | `backend/internal/domain/connection/entries.go` sets `CredentialID: &g.ID` with kind `oauth_token` | none |
| 18 | `custom_field_assignments` rows are removed in the same SQL statement as the node (correction 3) | Unenforced references | TRUE | `DeleteCategory`, `DeleteType`, `DeleteItem` in `backend/queries/categories.sql` each start with a `gone` CTE that deletes the assignments | none |
| 19 | `webhook_configs.api_key_id` deliberately has no foreign key | Unenforced references | TRUE | `000050` lines 17 to 25 say so | none |
| 20 | `tickets.item_id` is not tied to `type_id` by the schema | Unenforced references | TRUE | probe: a ticket took an item of another type | none |
| 21 | `sessions.account_epoch` is compared by value with `users.session_epoch` | Unenforced references | TRUE | `GetSession` in `backend/queries/sessions.sql` | none |
| 22 | CASCADE from `users` removes sessions, passkeys, reset tokens, API keys, connections and group memberships | Security notes | TRUE | catalogue; the list leaves out `ticket_followers` and pending `oauth_authorization_requests`, which also cascade | add the two |
| 23 | `pending_registrations` and `spent_saml_handovers` have no foreign key, cited to `000041` line 43 | Diagram 1 caption | TRUE, citation does not support it | line 43 is the `oauth_clients` foreign key | cite `000011` line 1 and `000035` line 14, and keep `000041:43` for the `oauth_clients` line |

## Gaps

- The heading of "References the schema does not enforce" says "A rebuilder must keep these in
  Go". The `custom_field_assignments` row is kept in SQL (the note says so in the row). Say "in
  the application (Go or SQL)".
- The note says a hard delete of a user "cascades" several tables. In practice a hard delete is
  refused for any user who reported a ticket without guest email, changed a ticket status, or is
  a service user with a client. One sentence listing the three blockers together would help a
  rebuilder who writes an account-purge tool.

## Diagram check

- Six `erDiagram` blocks. 55 solid edges in total, equal to the 55 foreign keys. Dotted edges
  match the "not enforced" table.
- One wrong cardinality (claim 4). All other cardinalities match `attnotnull` and the unique
  constraints.

## Required fixes

1. Diagram 1: `users ||--o{ sessions : "user_id CASCADE"` becomes
   `users |o--o{ sessions : "user_id CASCADE"`. (The same line is in
   [[data-identity-and-sessions]]; fix both.)
2. Rule 3: add the SLA-record refusal and replace the test citation (claims 11 and 12).
3. Rule 2: "is deleted before" becomes "is deleted in the same statement that soft-deletes".
4. Diagram 1 caption: fix the citation (claim 23).

## What I could not check

- Postgres 17 behaviour: the scratch server is 16.16. None of the claims depends on a 17 feature.
- The "Open question" about NO ACTION on `ticket_status_history` is a real question; the code
  gives no reason.

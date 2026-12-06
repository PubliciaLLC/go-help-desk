---
title: "Review: schema-conventions"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: schema-conventions

Accuracy review of [[schema-conventions]] at the pinned commit. Zero-tolerance area (data model):
every numbered rule was checked.

## Summary verdict

**FAIL**, on one WRONG sentence in rule 23: "The OAuth scope arrays from `000076` carry a CHECK
that they are non-empty and contained in `{'tickets:read','tickets:write'}`." Two of the three do.
`oauth_authorization_requests.scopes` has no CHECK and is nullable; a probe stored
`{bogus:scope}` in it. All the catalogue counts in the Data section are exact, the other 32 rules
hold, and corrections 4, 5 and 6 from the writers' cross-check are in place and true.

Counts: 52 claims checked (33 rules, 4 edge cases, 15 others), 1 wrong, 3 imprecise,
0 unverifiable.

Method: scratch database `hb_rev_dm1` built from all 75 up files on PostgreSQL 16.16, then
dropped. Counts read from `pg_class`, `pg_attribute`, `pg_constraint`, `pg_index`, `pg_trigger`,
`pg_proc`, `pg_extension`, `pg_type`. Every cited line opened. `DELETE FROM` counted per table
over `backend/queries/*.sql`. The store map was re-derived by matching each store package's
`dbgen` method calls to the query file that declares the method.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 46 tables, 356 columns, 1 sequence, `pg_trgm`, 1 trigger function, 1 trigger, 0 views, 0 enum or domain types, 44 primary keys, 55 foreign keys, 69 CHECKs, 121 indexes | Data | TRUE | catalogue: 46, 356, `ticket_seq`, `pg_trgm` (plus the built-in `plpgsql`), `ticket_replies_body_tsv`, `ticket_replies_body_tsv_trg`, 0, 0, 44, 55, 69, 121 | none |
| 2 | Column types: text 113, uuid 84, timestamptz 74, boolean 29, integer 20, text[] 10, bigint 9, jsonb 8, bytea 7, tsvector 2 | Data | TRUE | `pg_attribute` grouped by type: the same ten numbers | none |
| 3 | Rule 1: naming | Rules | TRUE | all 46 names | none |
| 4 | Rule 2: only `public` and `pg_trgm` (`000021`); Postgres 17 in compose | Rules | TRUE | `000021` line 17; `docker/docker-compose.yml` line 9 `postgres:17-alpine` | none |
| 5 | Rule 3: `text` never `varchar`; 500-character CHECK on the three description columns | Rules | TRUE | no `character varying` column; `000069` lines 19 to 24 | none |
| 6 | Rule 4: every timestamp is `timestamptz`; two columns default to `clock_timestamp()` | Rules | TRUE | 74 columns, all `timestamp with time zone`; exactly `instance_secrets.created_at` and `spent_saml_handovers.spent_at` | none |
| 7 | Rule 5: no trigger maintains `updated_at`; `SoftDeleteUser` leaves it | Rules | TRUE | one trigger in the schema; `users.sql` line 73 | none |
| 8 | Rule 6: durations are `bigint` columns "named `*_seconds`" or `integer` columns named `*_min` | Rules | IMPRECISE (minor) | types are right. Two of the five seconds columns do not end in `_seconds`: `tickets.paused_seconds_at_last_reopen` and `sla_records.paused_seconds_at_start` | "named with `_seconds`" |
| 9 | Rule 7: entity tables have `id uuid PRIMARY KEY DEFAULT gen_random_uuid()` | Rules | TRUE | catalogue | none |
| 10 | Rule 8: exactly three uuid keys have no default | Rules | TRUE | `id` without default and of type uuid: `notification_outbox`, `webhook_deliveries`, `guest_access_tokens` | none |
| 11 | Rule 9: the nine natural keys | Rules | TRUE | `pg_constraint` primary keys | none |
| 12 | Rule 10: composite keys on the four join tables; `attachment_reputation (sha256, provider)` | Rules | TRUE | catalogue | none |
| 13 | Rule 11: `ticket_links` and `group_scopes` have no primary key | Rules | TRUE | the only two tables without a `p` constraint | none |
| 14 | Rule 12: `site_icon` single row | Rules | TRUE | `000070` line 5; `site_icon_id_check` | none |
| 15 | Rule 13: tracking number format, default prefix, unique | Rules | TRUE | `GenerateTrackingNumber`: `%s-%d-%06d`; `tickets_tracking_number_key` | none |
| 16 | Rule 14: enumerations are text with a CHECK; `000051` re-adds one | Rules | TRUE | 0 enum types; `000051` lines 9 to 12 | none |
| 17 | Rule 15: `active` on exactly five tables | Rules | TRUE | `categories`, `types`, `items`, `statuses`, `custom_field_defs` | none |
| 18 | Rule 16: `deleted_at` on exactly `users` and `tags`; no query deletes either | Rules | TRUE | catalogue; no `DELETE FROM users` or `tags` in queries or non-test Go | none |
| 19 | Rule 17: no query deletes `tickets`, `ticket_replies`, `ticket_status_history`, `custom_field_defs`, `sla_records`; `audit_log` only by the retention sweep | Rules | TRUE | per-table count of `DELETE FROM` over the query files: none for the five; one for `audit_log` (`audit.sql:194`) | none |
| 20 | Rule 18: no ON DELETE clause is NO ACTION; the `000001` comment says RESTRICT; nothing is deferrable | Rules | TRUE | `confdeltype = 'a'` on seven keys; `000001` line 4; 0 deferrable constraints | none |
| 21 | Rule 19: emails are text, lower-cased in Go; `pending_registrations` unique on `lower(email)` | Rules | TRUE | `ValidateEmail` uses `strings.ToLower`; `pending_registrations_email_idx` | none |
| 22 | Rule 20, first part: hash columns listed are unique; raw `pending_registrations.token` exception, read only without a hash, delete after 2027-01-31 (correction 4) | Rules | TRUE | unique constraints or indexes on all seven columns; `pending_registrations.sql` lines 28 to 32 | none |
| 23 | Rule 20, second part: the hex CHECK is on `site_icon.source_sha256` and five `oauth_*` columns, and absent from the six listed (correction 4) | Rules | TRUE | `pg_constraint`: exactly those six CHECKs match `^[0-9a-f]{64}$`; none on the six listed columns | none |
| 24 | Rule 21: the seven `bytea` columns; 32-byte minimum and exact length CHECKs | Rules | TRUE | catalogue | none |
| 25 | Rule 22: the eight JSONB columns; only `ticket_filter` is constrained | Rules | TRUE | catalogue: eight `jsonb` columns, one CHECK | none |
| 26 | Rule 23: "Small sets are `text[] NOT NULL DEFAULT '{}'`"; "The OAuth scope arrays from `000076` carry a CHECK that they are non-empty and contained in `{'tickets:read','tickets:write'}`" | Rules | **WRONG** | `oauth_grants.scopes` and `oauth_tokens.scopes` have the CHECK. `oauth_authorization_requests.scopes` is `TEXT[] NULL` with no CHECK (`000076` line 63); probe: an insert with `ARRAY['bogus:scope']` succeeded. Also the four `000076` arrays have no default, and the rule's citation (`000076:25`) is the `CREATE TABLE oauth_grants` line | see Required fixes |
| 27 | Rule 24: generated `search_vector`; the one trigger; first 50,000 characters | Rules | TRUE | `000014`; `000062` lines 36 to 46 | none |
| 28 | Rule 25: composite key on three tables, skipped when `type_id` is NULL | Rules | TRUE | three `*_type_category_fk` constraints, MATCH SIMPLE | none |
| 29 | Rule 26: the two backstop CHECKs | Rules | TRUE | catalogue; the test exists | none |
| 30 | Rule 27: default dropped after backfill on three columns | Rules | TRUE | `000055` lines 16 and 20; `000056` line 21 | none |
| 31 | Rule 28: sqlc v1.31.1, 31 query files, the options and overrides | Rules | TRUE | `backend/internal/dbgen/db.go` header; `ls backend/queries` is 31; `backend/sqlc.yaml` | none |
| 32 | Rule 29: never hand-edit `dbgen` | Rules | TRUE | CONTRIBUTING, "Schema changes" step 3 | none |
| 33 | Rule 30: headers are `:one`, `:many`, `:exec` or `:execrows` | Rules | TRUE | 369 headers: 144, 86, 88, 51; no other kind | none |
| 34 | Rule 31: `New(q)` and `NewWithDB(q, db)`; domain never imports `dbgen` | Rules | TRUE | store constructors | none |
| 35 | Rule 32: "The server opens one `pgxpool` and wraps it ... with `stdlib.OpenDBFromPool`", cited to `db.go#New` | Rules | IMPRECISE (citation) | `database.New` only opens the pool. `OpenDBFromPool` is called in `backend/cmd/server` (`resetfactors.go`, `unlock.go`, `prepare_reply_search.go` and the server start) | cite the caller in `backend/cmd/server/main.go#run` for the wrap |
| 36 | Rule 33: `InTx`, `InSnapshot`, the nil-DB path | Rules | TRUE | `backend/internal/database/tx.go` | none |
| 37 | Edge case 1: wrong-category type fails on `tickets_type_category_fk` | Edge cases | TRUE | probe | none |
| 38 | Edge case 2: a duplicate group scope writes nothing and reports no error (correction 5) | Edge cases | TRUE | `groups.sql` lines 47 to 49 `ON CONFLICT DO NOTHING`; a raw duplicate insert without it fails on `group_scopes_unique` (probe) | none |
| 39 | Edge cases 3 and 4 | Edge cases | TRUE | both tests exist; `webhook_configs_ticket_filter_check` | none |
| 40 | Store map: query files per store | Store map | IMPRECISE (minor) | the listed files are right. Not listed: `categorystore` also calls `sla.sql` (`CountSLARecordsByCategory`); `setupstore` also calls `users.sql`, `settings.sql` and `categories.sql`; `connectionstore`, `passwordresetstore` and `webauthnstore` also call one `users.sql` query each; `sessionstore` calls one `oauth_connections.sql` query | add the files |
| 41 | `plugins.sql` serves `plugins` | after the store map | TRUE | five queries; called from `handler_admin_plugins.go` | none |

## Gaps

- Rule 23 does not say that `oauth_public_clients.redirect_uris` is also a `text[]` from
  `000076`, with a count CHECK (1 to 10) and no default.
- The DDL checks were run on PostgreSQL 16.16, not 17 (correction 6). The note does not say on
  which version its own catalogue numbers were read. Nothing differs, but say it.
- A rebuilder is not told that `plpgsql` is needed (the trigger function is written in it). It is
  built in, so this is a note, not a defect.

## Diagram check

No diagram.

## Required fixes

1. Rule 23, old text: "The OAuth scope arrays from `000076` carry a CHECK that they are non-empty
   and contained in `{'tickets:read','tickets:write'}`."
   New text: "`oauth_grants.scopes` and `oauth_tokens.scopes` (`000076`) are `NOT NULL`, have no
   default, and carry a CHECK that they are non-empty and contained in
   `{'tickets:read','tickets:write'}`. `oauth_authorization_requests.scopes` is nullable and has
   no CHECK: the application validates it. `oauth_public_clients.redirect_uris` has a CHECK of 1 to
   10 entries." Cite `000076` lines 29, 63 and 92.
2. Rule 6: "named `*_seconds`" becomes "named with `_seconds`".
3. Rule 32: move the `OpenDBFromPool` citation to the caller.

## What I could not check

- Whether every store converts every row type (rule 31) was sampled, not exhausted.
- The two Open questions are real: nothing in code or DESIGN.md answers them.

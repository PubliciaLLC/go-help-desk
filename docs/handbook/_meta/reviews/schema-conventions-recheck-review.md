---
title: "Review: schema-conventions (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: schema-conventions (recheck)

Second-pass accuracy review of [[schema-conventions]] at the pinned commit, after the fixes for the
first review ([[schema-conventions-review]]). Zero-tolerance area (data model).

## Summary verdict

**FAIL**, on two WRONG cells in the store map. Both are in the "Query files" column, and one of
them was introduced by the fix for the first review.

1. `sessionstore` is listed with `users.sql`. It calls no query of that file.
2. `userstore` is listed with `password_reset.sql` and `sessions.sql`. It calls no query of either.

Everything else holds. The three required fixes of the first review (rules 6, 23 and 32) are in
place and true. All 33 rules, the four edge cases and every catalogue count in the Data section
were checked again and are right. The error is small and a two-cell edit removes it; it is a FAIL
only because the area is zero tolerance.

Counts: 75 claims checked (33 rules, 4 edge cases, 14 catalogue counts, 24 store map rows),
2 wrong, 1 imprecise, 0 unverifiable.

Method: scratch database `hb_rev2_scratch` built from all 75 up files, dropped at the end of the
run. Counts read from `pg_class`, `pg_attribute`, `pg_constraint`, `pg_indexes`, `pg_trigger`,
`pg_proc`, `pg_extension`, `pg_type`. Every cited line opened. The store map was re-derived by
script: every `-- name:` in `backend/queries/*.sql` (369) was mapped to its file, and every
`.Method(` call in the non-test Go files of each store package was looked up in that map.

## First-round findings

| First-round claim | Fix asked | State now | Is the fix true? |
|---|---|---|---|
| 26: rule 23, OAuth scope arrays (WRONG) | name the two arrays that have the CHECK, the one that has none, and `redirect_uris` | done, with citations to `000076` lines 29, 63, 92 and 12 | yes: `oauth_grants_scopes_check` and `oauth_tokens_scopes_check` exist; `oauth_authorization_requests.scopes` is nullable with no CHECK; `oauth_public_clients_redirect_uris_check` is 1 to 10; none of the four has a default |
| 8: rule 6 "named `*_seconds`" | "named with `_seconds`" | done, and the two exceptions are named | yes: five `bigint` seconds columns, two with the word in the middle |
| 35: rule 32 citation | cite the caller | cites `backend/cmd/server/main.go#run` | yes: `stdlib.OpenDBFromPool(pool)` is at `main.go:232`, inside `run` (starts at 171) |
| 40: store map files incomplete | add the missing files | added, but see claims 1 and 2 below | partly: `categorystore` + `sla.sql`, `setupstore`, `connectionstore`, `passwordresetstore`, `webauthnstore` and `sessionstore` + `oauth_connections.sql` are right. `sessionstore` + `users.sql` is wrong |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `sessionstore`: `sessions.sql`, `users.sql`, `oauth_connections.sql` | Store map | **WRONG** | `backend/internal/database/sessionstore/sessionstore.go` calls seven `sessions.sql` queries and `EndSessionsOfUser` (`oauth_connections.sql`). It calls no query declared in `users.sql`. [[search-and-indexes]] agrees: its row for `users.sql` does not list `sessionstore` | remove `users.sql` |
| 2 | `userstore`: `users.sql`, `webauthn.sql`, `auth.sql`, `password_reset.sql`, `sessions.sql` | Store map | **WRONG** | `userstore.go` calls 54 `users.sql` queries, `CountWebAuthnCredentialsForUser` and `RemoveUserPasskey` (`webauthn.sql`) and `DeleteAllAPIKeysForUser` (`auth.sql`). None of the three `password_reset.sql` queries and none of the seven `sessions.sql` queries is called from the package. [[search-and-indexes]] agrees (`password_reset.sql`: other callers none; `sessions.sql`: other callers `internal/server` only) | remove `password_reset.sql` and `sessions.sql` |
| 3 | `siteiconstore`: `site_icon.sql`, `audit.sql` | Store map | IMPRECISE (minor) | the package calls only `site_icon.sql` queries itself. It writes the audit entry through the `auditstore` package (`siteiconstore.go` line 187, `record`), which is what calls `audit.sql` | "`site_icon.sql` (and `audit.sql` through `auditstore`)" |
| 4 | The other 21 store map rows | Store map | TRUE | script: `adminstore`, `auditstore`, `authstore`, `cannedresponsestore`, `categorystore`, `connectionstore`, `customfieldstore`, `emailtemplatestore`, `groupstore`, `outboxstore`, `passwordresetstore`, `ratelimitstore`, `registrationstore`, `replyindex`, `reputationstore`, `setupstore`, `slastore`, `tagstore`, `ticketstore` (eight files), `webauthnstore`, `secretstore.go` | none |
| 5 | 46 tables, 356 columns, 1 sequence, 1 trigger function, 1 trigger, 0 views, 0 enum or domain types, 44 primary keys, 55 foreign keys, 69 CHECKs, 121 indexes | Data | TRUE | catalogue |
| 6 | Column types: `text` 113, `uuid` 84, `timestamptz` 74, `boolean` 29, `integer` 20, `text[]` 10, `bigint` 9, `jsonb` 8, `bytea` 7, `tsvector` 2 | Data | TRUE | `format_type` grouped; sums to 356 |
| 7 | Rule 4: only two columns default to `clock_timestamp()` | Rules | TRUE | `instance_secrets.created_at`, `spent_saml_handovers.spent_at` |
| 8 | Rule 5: soft delete leaves `updated_at` | Rules | TRUE | `users.sql:73` `UPDATE users SET deleted_at = now()`; every `updated_at` column has a default |
| 9 | Rule 8: three uuid keys with no default; Go supplies the id | Rules | TRUE | `guest_access_tokens.id`, `notification_outbox.id`, `webhook_deliveries.id`; `uuid.New()` in `outbox.go:104` and `guesttoken.go:77` |
| 10 | Rules 9, 10, 11: natural keys, composite keys, the two tables with no primary key | Rules | TRUE | `pg_constraint`; only `ticket_links` and `group_scopes` lack a primary key |
| 11 | Rule 13: tracking number format, default prefix `GHD` | Rules | TRUE | `GenerateTrackingNumber`: `%s-%d-%06d`; `DefaultTrackingPrefix` |
| 12 | Rule 15: `active` on five tables, NOT NULL DEFAULT true | Rules | TRUE | catalogue |
| 13 | Rule 16: `deleted_at` on exactly `users` and `tags`; no query deletes either | Rules | TRUE | catalogue; no `DELETE FROM users` or `DELETE FROM tags` in `backend/queries` |
| 14 | Rule 17: no query deletes tickets, replies, history, field definitions or SLA records; audit rows only by the sweep | Rules | TRUE | the only match is `audit.sql:194` |
| 15 | Rule 18: no constraint is deferrable | Rules | TRUE | `count(*) where condeferrable` is 0 |
| 16 | Rule 20: which hash columns carry the hex CHECK and which do not | Rules | TRUE | CHECK present on `site_icon.source_sha256` and the five `oauth_*` hash columns; absent on the six listed |
| 17 | Rule 21: the seven `bytea` columns and their length CHECKs | Rules | TRUE | catalogue |
| 18 | Rule 22: eight `jsonb` columns; only `ticket_filter` is constrained | Rules | TRUE | catalogue |
| 19 | Rule 24: the generated column and the one trigger, 50,000 characters | Rules | TRUE | `pg_trigger`; `000062:39` |
| 20 | Rule 27: three columns whose default was dropped | Rules | TRUE | no default on `tickets.description_format`, `tickets.source_channel`, `ticket_replies.body_format` |
| 21 | Rule 28: sqlc v1.31.1, 31 query files, the three emit flags and the overrides | Rules | TRUE | `backend/sqlc.yaml`; `dbgen/db.go` line 3 |
| 22 | Rule 33: `InTx`, `InSnapshot` read-only `REPEATABLE READ` | Rules | TRUE | `tx.go:51` |
| 23 | Edge cases 1 to 4 | Edge cases | TRUE | the three tests exist; `groups.sql:47` is `ON CONFLICT DO NOTHING`; probe: a second whole-category scope fails on `group_scopes_unique` without it |

## Gaps

- The package `backend/internal/database/txrunner` calls one `outbox.sql` query and has no row in
  the store map. It is not a store; one clause would say so.

## Diagram check

No diagram.

## Required fixes

1. Store map, row `sessionstore`. Old: `` `sessions.sql`, `users.sql`, `oauth_connections.sql` ``.
   New: `` `sessions.sql`, `oauth_connections.sql` ``.
2. Store map, row `userstore`. Old: `` `users.sql`, `webauthn.sql`, `auth.sql`, `password_reset.sql`, `sessions.sql` ``.
   New: `` `users.sql`, `webauthn.sql`, `auth.sql` ``. (Statements in `users.sql` do delete rows of
   `sessions` and `password_reset_tokens`; that is a table touched, not a query file called.)
3. Store map, row `siteiconstore`: say that `audit.sql` is reached through `auditstore`.

## What I could not check

- Whether every store converts every row type (rule 31) was sampled, not exhausted.
- No Go test was run for this note.

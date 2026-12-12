---
title: "Review: migration-history"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: migration-history

Accuracy review of [[migration-history]] at the pinned commit. Zero-tolerance area (data model):
every migration row, every rule and every numbering statement was checked.

## Summary verdict

**FAIL**, on one WRONG claim under "Numbering gotchas": "`000067` (SLA alerts), `000068`
(dashboard index, written as `000066`), `000069` and `000071` were renumbered when merged; their
headers say so." `git log --follow` shows `000067` and `000069` were added under those numbers
and never renamed, and their headers do not say they were renumbered. `000070` WAS renumbered
(from `000071`) and is not in the list. The 75 rows of the migration table are all true, as are
the destructive list, the lossy `down` entries, the runner rules and corrections 7 and 8.

Counts: 112 claims checked (75 migration rows, 12 rules, 7 edge cases, 18 others), 1 wrong,
4 imprecise, 1 unverifiable.

Method: every up file and every down file read with comments stripped (the 970-line `000028` was
read for its lock, its guard and its header only); scratch database `hb_rev_dm1` built from all
75 up files on PostgreSQL 16.16, then dropped; `git log --follow --name-status` on every up file;
`git ls-tree` of the five release tags; `migrate.go`, `migrationcheck.go` and `replyindex.go` read.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The "Effect" of each of the 75 migrations | The migrations in order | TRUE | each up file read. Checked in full: tables created, columns added, indexes, seeds, backfills. `000001` creates the 20 tables listed and seeds five statuses and seven settings; `000021` creates five indexes and drops three; `000041`, `000043`, `000051`, `000065`, `000067`, `000073`, `000075`, `000076` match line for line | none |
| 2 | The "Down" of each of the 75 | The migrations in order | TRUE, one entry imprecise | each down file read. `000019`, `000032`, `000033`, `000043`, `000051`, `000065` (2,600 octets, 650 characters), `000073` are lossy exactly as stated; `000028` is comments only; `000039`, `000052`, `000053`, `000072` are `SELECT 1`; `000067` leaves the two settings rows; `000076` deletes epoch-ended sessions first | see 3 |
| 3 | `000021` down: "Reverses" | The migrations in order | IMPRECISE (minor) | the down drops the five indexes and re-creates the three it dropped, but it does not `DROP EXTENSION pg_trgm` | "Reverses the indexes; the `pg_trgm` extension stays" |
| 4 | `000041` down: "Lossy: deletes service users and what cascades from them" | The migrations in order | IMPRECISE (minor) | it also drops `oauth_clients.user_id`, sets `ticket_status_history.changed_by_user_id` to NULL for service users, and turns tickets a service user reported into guest tickets with `guest_email = ''` before the delete. [[data-credentials]] says this; this row does not | add "after clearing their status-history rows and turning the tickets they reported into guest tickets" |
| 5 | Releases: 1.0.0 to `000010`, 1.1.0 to `000011`, 1.1.1 to `000017`, 1.2.0 to `000021` | above the table | TRUE | `git ls-tree` of `v1.0.0`, `v1.1.0`, `v1.1.1`, `v1.2.0` | none |
| 6 | Rules 1 to 3: start-up, embed, golang-migrate v4 with `pgx/v5`, `MigrateURL` | Rules | TRUE | `main.go` line 219 to 221 (`running migrations: %w`); `migrate.go` | none |
| 7 | Rules 4 to 7: one file one transaction; advisory lock; dirty refusal; the two log lines | Rules | TRUE | `Migration.String`; the four tests exist under the names cited | none |
| 8 | Rule 8: a lower number merged later is skipped for good | Rules | TRUE | `000068` header lines 7 and 8; upgrade notes "Migrations" | none |
| 9 | Rules 9 and 10: the test checksum table and its lock | Rules | TRUE | `migrationcheck.go` lines 39 to 45. The real columns are `file TEXT NOT NULL, sha256 TEXT NOT NULL` | add NOT NULL |
| 10 | Rule 11: `ReplySearchSchemaSQL`; every statement idempotent | Rules | TRUE | `ADD COLUMN IF NOT EXISTS`, `CREATE OR REPLACE FUNCTION`, `DROP TRIGGER IF EXISTS` then `CREATE TRIGGER` | none |
| 11 | Rule 12: two indexes built outside migrations, lock `0x47484452504C59` | Rules | TRUE | `replyindex.go` lines 40, 44, 49, 55, 56 | none |
| 12 | Edge cases 1 and 2: no `000048`; `000050` uses `IF NOT EXISTS` | Edge cases | TRUE | 75 files; `000050` lines 12 to 15 | none |
| 13 | Edge case 3: `000028` aborts with `RAISE EXCEPTION` on a renamed system status, cited to line 78 | Edge cases | TRUE, citation off | the three `RAISE EXCEPTION` are at lines 86, 91 and 96; line 78 is `LOCK TABLE statuses IN SHARE MODE` | cite line 86 here and keep 78 for the lock |
| 14 | Edge cases 4 to 7 | Edge cases | TRUE | the tests exist; `000067` line 33; `000076` down line 6 | none |
| 15 | Destructive list: `000022`, `000028`, `000032`, `000033`, `000039`, `000053`, `000072` | Destructive | TRUE | these are the only up files that drop a column, clear values or delete rows without an inverse. `000021` drops three indexes its down re-creates | none |
| 16 | `000055` and `000056` drop a default, so an old server cannot insert | Destructive | TRUE | `000055` lines 16 and 20; `000056` line 21 | none |
| 17 | "No `000048`": planned for #450, `000049` merged first, the number was retired | Numbering | TRUE in part, UNVERIFIABLE in part | `000050` header says it "was first numbered 000048"; `000049` was committed 2026-10-16 and `000050` on 2026-10-17; the upgrade notes say the number "was retired ... so that no pre-release database could skip a migration". Nothing in the repository says `000049` "merged first" as the cause | none |
| 18 | "`000067` (SLA alerts), `000068` (dashboard index, written as `000066`), `000069` and `000071` were renumbered when merged; their headers say so." | Numbering | **WRONG** | `git log --follow --name-status`: `000067_sla_alerts` was added as `000067` (ba0967d4) and never renamed; its header says only that it "sits between" `000066` and `000068`. `000069_cti_description` was added as `000069` (8496b558); its header says it "was the next free number". `000068` was renamed from `000066` (8edcfadd): true. `000071_user_theme` was renamed from `000072` (d98f85fa): true. `000070_site_icon` was renamed from `000071` (4eec1662) and is missing from the list; its header does not mention it | see Required fixes |
| 19 | "Edited in place": `000001`, `000003`, `000024`, `000027`, `000028`, `000067`, `000075`, `000076` (ten commits) | Numbering | IMPRECISE | commit counts per up file: `000001` 2, `000003` 2, `000024` 2, `000027` 7, `000028` 14, `000067` 3, `000075` 2, `000076` 10. Also changed after first commit: `000068` (R077, text changed in the rename commit) and `000071` (R074). `000070` was renamed with no text change (R100) | add `000068` and `000071`, "text changed in the rename commit" |
| 20 | The `000001` status seed comment says ids are fixed; they are random (correction 8) | Numbering | TRUE | `000001` line 95 comment; the INSERT at line 96 names no id; `id` defaults to `gen_random_uuid()` | none |
| 21 | Seeds: seven keys in `000001`; three in `000002`; two in `000003`; five in `000016`; one in `000044`; and "Every later seed uses `ON CONFLICT DO NOTHING` except `000016`" (correction 7) | Settings rows | TRUE | the INSERTs of `000002`, `000003`, `000044`, `000052`, `000066`, `000067` all carry the clause; `000016` does not | none |
| 22 | `000053` and `000072` write audit entries with no actor | Events and audit | TRUE | `000053` inserts `actor_id` NULL; `000072` names no `actor_id` | none |
| 23 | Open question 2 lists the edited files as "`000024`-`000028`, `000067`, `000075`, `000076`" | Open questions | IMPRECISE (minor) | `000025` and `000026` have one commit each; the list in "Numbering gotchas" is the right one | "`000024`, `000027`, `000028`, ..." |

## Gaps

- The table does not say which migrations take a long lock on a large table (`000075` validates
  three CHECKs on `audit_log`; `000028` locks `statuses`; `000065` rebuilds `idx_cfv_field_def`).
  The upgrade notes say it for `000075` and `000076`. A rebuilder does not need it; an operator does.
- `000053` also sets `tickets.updated_at = now()` on the rows it unassigns. Not stated.
- The numbering section gives the rule ("the second one to merge renumbers") but not what
  happened to a database that ran `000066_tickets_done_at_index`, `000071_site_icon` or
  `000072_user_theme` under the old number. The upgrade notes say to rebuild it; say so here.

## Diagram check

No diagram.

## Required fixes

1. Numbering gotchas, "Renumbered on merge". Old text: "`000067` (SLA alerts), `000068`
   (dashboard index, written as `000066`), `000069` and `000071` were renumbered when merged;
   their headers say so."
   New text: "Three files were renamed when merged: `000068` (dashboard index, written as
   `000066`), `000070` (site icon, written as `000071`) and `000071` (user theme, written as
   `000072`). The headers of `000068` and `000071` say so; the header of `000070` does not.
   `000067` and `000069` were written under their final numbers; their headers explain the
   order (`000067` must land between `000066` and `000068`) and the rule (`000069`)."
2. "Edited in place": add `000068` and `000071` (claim 19).
3. Edge case 3: cite line 86 (claim 13).
4. `000021` and `000041` down entries (claims 3 and 4).
5. Open question 2: fix the range (claim 23).

## What I could not check

- `000028` body (lines 100 to 970) was not read statement by statement; its effect line was
  checked against its header and its test names only.
- Rule 4's claim about how golang-migrate sends a file rests on the cited test, which I did not run.
- Whether the three renamed files were ever applied by a beta database under the old number.

---
title: "Review: migration-history (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: migration-history (recheck)

Second-pass accuracy review of [[migration-history]] at the pinned commit, after the fixes for the
first review ([[migration-history-review]]). Zero-tolerance area (data model).

## Summary verdict

**PASS.** No WRONG claim. The one WRONG claim of the first review (which files were renumbered) is
rewritten and the new text matches `git log --follow` file by file. The four imprecise items are
fixed. One citation supports its sentence only loosely (claim 12); one statement stays
unverifiable, as in the first review.

Counts: 58 claims checked (28 migration rows re-read, 12 rules, 7 edge cases, 11 others), 0 wrong,
1 imprecise, 1 unverifiable.

Method: `git log --oneline --follow` and `--name-status` on all 75 up files; `git ls-tree` of the
five release tags; the up and down files of the sampled migrations read with comments stripped;
`migrate.go`, `migrationcheck.go` and the constants of `replyindex.go` read; scratch database
`hb_rev2_scratch` built from all 75 up files (which itself confirms the order applies cleanly),
dropped at the end of the run.

## First-round findings

| First-round claim | Fix asked | State now | Is the fix true? |
|---|---|---|---|
| 18: renumbered files (WRONG) | three renames: `000068`, `000070`, `000071`; `000067` and `000069` written under their numbers | rewritten as asked | yes: `git log --follow --name-status` shows R077 `000066 -> 000068`, R100 `000071 -> 000070`, R074 `000072 -> 000071`, and no rename for `000067` or `000069`. The headers of `000068` (lines 7 and 8) and `000071` (lines 5 and 6) say so; `000070` has no such line; `000067` lines 3 to 5 give the order; `000069` lines 6 to 8 give the rule |
| 19: "Edited in place" list | add `000068` and `000071` | added | yes: commit counts are `000001` 2, `000003` 2, `000024` 2, `000027` 7, `000028` 14, `000067` 3, `000075` 2, `000076` 10, and the two renames changed text (R077, R074) |
| 13: edge case 3 citation | line 86 | cites `000028:86` | yes: the first `RAISE EXCEPTION` |
| 3: `000021` down | the extension stays | "Reverses the indexes; the `pg_trgm` extension stays" | yes: the down file has no `DROP EXTENSION` |
| 4: `000041` down | name the two repairs before the delete | added | yes: the down file clears `changed_by_user_id` and turns reported tickets into guest tickets before `DELETE FROM users WHERE service_account` |
| 23: Open question 2 range | list the files | lists the eight files | yes, the same eight as above without `000001` and `000003`, which shipped |
| Gap: what a beta database that ran a renamed file must do | say it | added, citing the upgrade notes | yes: `docs/upgrade-notes-1.3.0.md` line 303: "rebuild or restore that database" |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | Releases: 1.0.0 `000001`-`000010`, 1.1.0 to `000011`, 1.1.1 to `000017`, 1.2.0 to `000021` | The migrations in order | TRUE | `git ls-tree` of `v1.0.0`, `v1.1.0`, `v1.1.1`, `v1.2.0` |
| 2 | Rows `000019`, `000032`, `000033`, `000043`, `000051`, `000073`: lossy downs as stated | table | TRUE | each down file read |
| 3 | Row `000065`: values over 2,600 bytes cut to 650 characters | table | TRUE | down: `left(value, 650) WHERE octet_length(value) > 2600` |
| 4 | Rows `000040`, `000044`, `000060`, `000061`, `000064`, `000074` | table | TRUE | up files read; `000044` writes UTC with `to_char` |
| 5 | Rows `000022` and `000062` downs | table | TRUE | `000022` down re-adds `guest_token`; `000062` down drops the two server-built indexes |
| 6 | Row `000072`: deleted, disabled and requester-role owners; one `api_keys_revoked` entry per account | table, Events | TRUE | `000072` lines 20 to 30 |
| 7 | Row `000053`: open tickets only, one `unassigned` entry each, no actor | table | TRUE | `resolved_at IS NULL AND closed_at IS NULL`; `actor_id` NULL |
| 8 | Rule 1: start-up failure prefix `running migrations:` | Rules | TRUE | `main.go:221` |
| 9 | Rule 3: `pgx5://` for both URL schemes | Rules | TRUE | `migrate.go` lines 21 to 26 |
| 10 | Rule 7: the two log lines | Rules | TRUE | `migrate.go` lines 42 and 44 |
| 11 | Rules 9 and 10: checksum table definition and the advisory lock text | Rules | TRUE | `migrationcheck.go` lines 39 to 45 |
| 12 | Rule 8: the runner never applies a lower version, cited to `000068:7` | Rules | IMPRECISE (citation) | line 7 of `000068` says the file was renumbered. The sentence "the runner never applies a version below the one a database is already at" is in `000067` lines 4 and 5. The second citation (the upgrade notes) does support it |
| 13 | Rule 12: the two index names, their definitions, the lock key `0x47484452504C59` | Rules | TRUE | `replyindex.go` lines 40 to 56 |
| 14 | Edge case 2: `ADD COLUMN IF NOT EXISTS` because of the first number `000048` | Edge cases | TRUE | `000050` lines 12 to 15 |
| 15 | Edge case 5: `000067` seeds `sla_alerts_enabled` from "no non-service user" | Edge cases | TRUE | `000067` lines 33 to 35 |
| 16 | Edge case 7: `000076` down deletes epoch-ended sessions first | Edge cases | TRUE | down line 6 |
| 17 | `000056` drops the default after the backfill | Destructive section | TRUE | `000056:21` |
| 18 | "Every later seed uses `ON CONFLICT DO NOTHING` except `000016`" | Settings rows | TRUE | `000002`, `000003`, `000044`, `000052`, `000066`, `000067` have the clause; `000016` is a plain `INSERT` |
| 19 | The seven keys and values `000001` seeds | Settings rows | TRUE | `000001` lines 297 to 304 |
| 20 | Status seed comment is wrong: ids are random | Numbering | TRUE | the comment is at `000001:95`, the insert at line 96 names no id |
| 21 | "No `000048`": planned for #450, `000049` merged first | Numbering | UNVERIFIABLE in part | `000050` says it "was first numbered 000048". Nothing in the repository states that `000049` merging first was the cause |
| 22 | The eleven test names cited | Rules, Edge cases, Tests | TRUE | every function exists |

## Gaps

- `000053` also sets `tickets.updated_at = now()` on the rows it unassigns. Still not stated. Minor.
- Which migrations take a long lock (`000075`, `000028`, `000065`) is still not in the table. An
  operator needs it more than a rebuilder does.

## Diagram check

No diagram.

## Required fixes

None required. Optional: rule 8, cite `000067` line 4 in place of `000068` line 7.

## What I could not check

- The body of `000028` (lines 100 to 970) was not read statement by statement.
- No Go test was run.

---
title: Review of moc-operations
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of moc-operations

Accuracy review of the map of content `moc-operations` (folder `70-operations`), read against the
eight notes it lists, `_meta/note-inventory.md` and `docs/DESIGN.md` at the pinned commit.
Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 12 claims checked: 0 wrong, 2 imprecise, 0 unverifiable.

A map of content holds no rules, so the sample is every statement it makes: eight list lines,
the introduction, the inventory sentence, the status and the DESIGN.md reference. Fewer than 12
falsifiable claims exist; all were checked.

## Claims

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `env-vars`: "type, default, required, effect, since" | IMPRECISE (A) | the note gives a "Since" line for 7 of 22 variables (one of them says "not stated") | see A |
| 2 | `docker-and-compose`: stages, compose files, services, profiles, volumes | TRUE | the note has each | none |
| 3 | `cli-subcommands`: three commands and the refusal | TRUE | the note's rules 1 to 22 | none |
| 4 | `schema-changes`: migration, sqlc, the migration check | TRUE | the note's rules | none |
| 5 | `upgrade-and-rollback`: general procedure | TRUE | the note | none |
| 6 | `release-process`: "Release workflow, image tags, version stamping" | TRUE | the note; the version is a value in the code, and nothing stamps it at build time, which the note says | none |
| 7 | `ci-pipelines`: "The four workflows, their jobs, what blocks a merge" | TRUE | four workflow files at the pin; the note says the required checks are not in the repository | none |
| 8 | `website-and-openapi-sync`: how the copy is published | TRUE | the note | none |
| 9 | Every note below is listed in the inventory | TRUE | inventory rows 160 to 167, all `draft` | none |
| 10 | All eight files exist in the folder and no other note is there | TRUE | `ls docs/handbook/70-operations` | none |
| 11 | `status: planned` | IMPRECISE (B) | all eight listed notes are written; the conventions use `planned` for a stub | see B |
| 12 | Related section: "Tech Stack" | TRUE | the heading exists; `docker-and-compose` cites it | none |

- **A.** Either drop "since" from the line, or add the missing "Since" lines to `env-vars` (see
  that note's review, gap 4).
- **B.** The map is complete. `draft` is the status the conventions give a written note.

## Gap list

1. Related DESIGN.md sections lists one heading. The eight notes cite five more:
   "Settings: one table (C-04, DE-9, C-20)", "Rate limits and client addresses (C-05)",
   "Rate limits (#621)", "SLA Tracking (v1)" (all `env-vars`), "Passkeys (WebAuthn)"
   (`cli-subcommands`) and "What an existing install or script sees" (`upgrade-and-rollback`).
2. No reading order or one-line guidance on which note an operator, a developer and a release
   engineer starts with. The notes' own leads say it; the map could.

## Diagram check

No diagram.

## Required fixes

1. Frontmatter. Old: `status: planned` New: `status: draft` (and the inventory row to match).
2. Add the headings of gap 1 under "Related DESIGN.md sections".

## What I could not check

Nothing. The map is short and every line was checked.

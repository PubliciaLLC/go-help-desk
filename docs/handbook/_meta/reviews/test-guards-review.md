---
title: Review of test-guards
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of test-guards

Accuracy review of the note `test-guards` (folder `80-testing`), read against
`scripts/check-test-coverage.sh` and `scripts/check-test-coverage-test.sh` as committed at the pin
(`git show e732b69b:...`), `.github/workflows/pr-test-guard.yml`, `ci.yml`, `release.yml`,
`CONTRIBUTING.md` and `.claude/CLAUDE.md` as tracked at the pin. Reviewer: Fable. The note was not
edited.

## Summary verdict

**PASS WITH FIXES.** 33 claims checked: 1 wrong, 1 imprecise, 0 unverifiable (6%).

All 16 rules were read against the script, line by line, and all 16 are true. The exemption list
has nine patterns at the pin, as the note says. The working tree's copy of the script has a tenth
(`^tools/handbookcheck/testdata/`), added by the handbook work and not committed; the note is
right to describe the pin, and should be updated when that line lands. The two security notes are
true.

The wrong claim is in the open questions: "CLAUDE.md is not versioned at the pinned sha, so this
note cannot cite it". `.claude/CLAUDE.md` is tracked at `e732b69b`.

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Pull requests only; base `origin/<base_ref>` against `HEAD` | Rule 1 | TRUE | workflow lines 27 to 28, 55 to 60 | none |
| 2 | The self-test runs first | Rule 2 | TRUE | line 51 | none |
| 3 | A changed Go package with no test file blocks; store packages may be tested from `backend/internal/database` | Rule 3 | TRUE | script lines 215 to 221, 309 to 317 | none |
| 4 | TypeScript directory with no tests warns | Rule 4 | TRUE | lines 79 to 86, 318 to 322 | none |
| 5 | A new file blocks unless a sibling test exists, a test in the package changed, or the package is a pure reorganisation | Rule 5 | TRUE | lines 327 to 346 | none |
| 6 | Pure reorganisation: at least one declaration at the base, none new at the head | Rule 6 | TRUE | `pkg_is_pure_reorganisation`: `[[ -n "$before" ]]`, `comm -13` | none |
| 7 | A modified file with no test change warns | Rule 7 | TRUE | lines 349 to 353 | none |
| 8 | Deleted files and files that only lose lines are ignored | Rule 8 | TRUE | `--diff-filter=ACMR`; `added_lines` equal to `0` | none |
| 9 | A change `git diff -w` erases is ignored | Rule 9 | TRUE | `is_whitespace_only` | none |
| 10 | Nine exempt patterns: five prefixes and four frontend files | Rule 10 | TRUE | `EXEMPT_PATHS` at the pin, nine entries | none |
| 11 | Exit 1 with `FAIL` and the count; exit 2 for a bad ref or no repository | Rule 11 | TRUE | lines 90 to 100, 387 to 391 | none |
| 12 | gofmt job on push and pull request; `gofmt -l`; `dbgen` excluded | Rule 12 | TRUE | `ci.yml` lines 208 to 252 | none |
| 13 | gofmt skips with success when the base cannot be resolved | Rule 13 | TRUE | lines 232 to 235 | none |
| 14 | `go mod tidy` drift fails | Rule 14 | TRUE | lines 146 to 154 | none |
| 15 | Coverage is advisory | Rule 15 | TRUE | lines 187 to 206 | none |
| 16 | `image-tags-test.sh` before the login and any push | Rule 16 | TRUE | `release.yml` lines 13, 42, 145 | none |
| 17-21 | Edge cases 1 to 5 | Edge cases | TRUE | "nothing to check" at line 179; `is_whitespace_only`; lines 341 to 346; `pkg_has_any_test` reads the listing into a variable; `^backend/cmd/` | none |
| 22 | Flowchart | Flows | IMPRECISE (A) | the order is right, but a new file in a pure reorganisation leaves the loop with no warning (`continue` at line 339); the diagram sends every "otherwise" to the test-changed check | see A |
| 23-25 | `RUNS` default 50, `FILES` default 4000, the two runner variables | Configuration | TRUE | self-test lines 29 to 30; `in_actions` | none |
| 26-27 | Security notes | Security notes | TRUE | workflow lines 21 to 25, 34 to 35 | none |
| 28 | The self-test: 50 runs, 4,000 padded files, both directions | Tests that pin it | TRUE | the `miss` and `lost` counters | none |
| 29 | No Go test covers the guard | Tests that pin it | TRUE | none found | none |
| 30 | CONTRIBUTING.md says the guard blocks "a new `.go` file with no test accompanying it" | Open question 1 | TRUE | `CONTRIBUTING.md` line 209 | none |
| 31 | The self-test covers only the #478 race | Open question 2 | TRUE | self-test header | none |
| 32 | "CLAUDE.md is not versioned at the pinned sha, so this note cannot cite it" | Open question 3 | WRONG | `git ls-tree -r --name-only e732b69b` lists `.claude/CLAUDE.md`; its "No magic" section holds "If wiring is verbose, that's fine" | see fixes |
| 33 | Four checks, as the lead counts them | Lead | TRUE | guard, gofmt, tidy, self-test | none |

## Gap list

1. The guard's default refs: `origin/main` and `HEAD` when run with no arguments. The checklist
   gives the command with arguments; the default is not stated.
2. The output: annotations of the form `::error file=<path>::<message>` in Actions and
   `[error] <path>: <message>` outside; the four-line summary on standard error; the job summary
   table. A rebuilder would have to guess the texts the self-test greps for
   (`'<pkg>' has no test files at all`).
3. The reorganisation exemption is Go only. `pkg_decls` reads Go top-level declarations, so a
   TypeScript file split is never exempted. Rule 6 says "top-level Go declaration" and does not
   draw the consequence.
4. A binary file: `git diff --numstat` prints `-`, which is not `0`, so the file is checked.
5. The gofmt job's base: `origin/<base_ref>` on a pull request, `github.event.before` on a push,
   and `--diff-filter=ACMR`.
6. The concurrency group of the guard workflow (`test-guard-<ref>`, cancel in progress).
7. The lead says "Four checks". The Scope adds a fifth, the image-tags self-test (Rule 16). Pick
   one count.

## Diagram check

One flowchart, twelve nodes. The decisions are in the script's order. One path is missing (claim
22). `BLOCK` goes straight to `FAIL`; in the script the loop finishes first and the exit follows
the report, which the caption could say.

## Open questions check

Questions 1 and 2 are real. Question 3 is real in substance (the exemption does cover every file
under `backend/cmd/`, including a new command package) and wrong about the citation.

## Required fixes

1. Open question 3. Old: `CLAUDE.md is not versioned at the pinned sha, so this note cannot cite it.`
   New: `The comment refers to .claude/CLAUDE.md, section "No magic" ("If wiring is verbose, that's fine"), which is tracked at the pin.`
   Change the Spec line and the lead the same way where they say the rule cannot be cited.
2. Diagram: add an edge from `NEW` for "yes, pure reorganisation" back to `EACH`.
3. Lead: `Four checks` or five; make the lead and the Scope agree.
4. When the uncommitted tenth exemption (`^tools/handbookcheck/testdata/`) is committed, Rule 10
   becomes ten patterns.

## What I could not check

- Neither script was run. Running the self-test builds a 4,000-file repository 50 times.
- Whether any check here is required by branch protection.

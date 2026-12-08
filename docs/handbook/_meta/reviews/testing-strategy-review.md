---
title: Review of testing-strategy
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of testing-strategy

Accuracy review of the note `testing-strategy` (folder `80-testing`), read against
`.github/workflows/ci.yml`, `.github/workflows/pr-test-guard.yml`, `scripts/check-test-coverage.sh`
(as committed at the pin; the working tree has one uncommitted line in it),
`backend/internal/testutil/`, `frontend/package.json`, `frontend/vite.config.ts`, the two Playwright
configurations, `.claude/CLAUDE.md` as tracked at the pin, and a recount of the test files.
Reviewer: Fable. The note was not edited.

## Summary verdict

**FAIL.** 34 claims checked: 4 wrong, 1 imprecise, 1 unverifiable (15% wrong or imprecise; the
line is 10%).

The ten rules and three edge cases are all true, and so are the security notes. The errors are in
the Counts section, the diagram and the open questions:

1. The note says `CLAUDE.md` "is not versioned at the pinned sha, so it cannot be cited". It is:
   `.claude/CLAUDE.md` is tracked at `e732b69b` (`git ls-tree -r e732b69b`).
2. The note says `CLAUDE.md` recommends `docker-compose ... --profile test run --rm test`. The
   tracked file at the pin recommends `./scripts/test-db.sh test` and does not contain the words
   `profile test`. The author read a different copy of the file.
3. "about 300 `test(` call sites across the 32 Playwright files" counts `test.describe(` as well.
   `test(` alone is 213 at the start of a line (218 anywhere on a line).
4. The diagram draws an edge from the PR test guard to the Go unit tests. They are different
   workflows with no dependency.

## Recount

At the pinned commit, with the note's own commands where it gives one.

| Count | Note | Recount | Verdict |
|---|---|---|---|
| Go test files under `backend` | 984 | 984 | TRUE |
| `^func Test[A-Z0-9_]` | 5,253 | 5,253 | IMPRECISE: one of them is `TestMain`, which is not a test |
| Fuzz, Benchmark, Example | 3, 0, 0 | 3, 0, 0 | TRUE |
| Test functions naming a database helper | 2,598 | 2,555 to 2,891 by two guesses at the pattern | UNVERIFIABLE: the note does not list the "harness constructor" names |
| Files importing testify | 897 of 984 | 897 | TRUE |
| Vitest files | 313 (251 `.tsx`, 62 `.ts`) | 313 (251, 62) | TRUE |
| Playwright spec files | 28 and 4 | 28 and 4 | TRUE |
| Vitest `it(`/`test(` call sites | 2,922 | 2,922 = 2,728 `it(` + 194 `it.each(` | TRUE |
| Playwright `test(` call sites | about 300 | 213 `test(` at the start of a line, 218 anywhere on a line; 303 only when the 85 `test.describe(` are added | WRONG |
| `internal/server` test files | 463 | 463 | TRUE |

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Tests first; DESIGN defers to CLAUDE.md | Rule 1 | TRUE | DESIGN.md "9. Tests": "Test-first, as CLAUDE.md requires" | none |
| 2 | The guard: Go package with no test blocks; a new Go file with no test blocks; TypeScript blocks only a new file in a tested directory | Rule 2 | TRUE | script lines 309 to 353, `needs_test_to_exist` | none |
| 3 | Unit tests run before the database starts | Rule 3 | TRUE | `ci.yml` line 173 precedes 176 | none |
| 4 | Compose test file, then `go test -race -timeout 20m ./...` | Rule 4 | TRUE | lines 176, 185 | none |
| 5 | Integration tests skip when `TEST_DATABASE_URL` is unset | Rule 5 | TRUE | `NewDB`: `t.Skip` | none |
| 6 | Frontend job: lint, `vitest run`, e2e | Rule 6 | TRUE | lines 69, 72, 80; `package.json` line 10 | none |
| 7 | The build job is the type check; backend waits for it | Rule 7 | TRUE | `"build": "tsc -b && vite build"`; line 118 | none |
| 8 | `NewDB` gives a real pool and applies the migrations | Rule 8 | TRUE | `NewDB` | none |
| 9 | Playwright retries nothing | Rule 9 | TRUE | `retries: 0` | none |
| 10 | Vitest in jsdom, with a setup file that unmounts | Rule 10 | TRUE | `environment: 'jsdom'`; `afterEach(cleanup)` | none |
| 11-13 | Edge cases 1 to 3 | Edge cases | TRUE | `NewDB`; `migrateAndVerify`; script | none |
| 14 | Diagram edge `G1 --> B2` (PR test guard to Go unit tests) | Flows | WRONG | `pr-test-guard.yml` is its own workflow; no job of `ci.yml` needs it | see fixes |
| 15 | Diagram: `F1 --> B1`, `B1 --> B2 --> B3 --> B4`, `F2 --> F3 --> F4` | Flows | TRUE | `needs` and step order | none |
| 16-18 | Security notes: fixed role, loopback, tmpfs, CSP copy guarded | Security notes | TRUE | test compose lines 30, 39, 43; `TestFrontendCSPServerCopiesTheRealPolicy` exists | none |
| 19-21 | Three tests named | Tests that pin it | TRUE | all three exist | none |
| 22-31 | Ten counts | Counts | 7 TRUE, 1 WRONG, 1 IMPRECISE, 1 UNVERIFIABLE | table above | see fixes |
| 32 | `CLAUDE.md` recommends the `--profile test` command; "CLAUDE.md is not versioned at the pinned sha" | Open question 1 | WRONG (two claims, counted as 32 and 33) | `git show e732b69b:.claude/CLAUDE.md`, section "Integration tests (require Postgres)": `./scripts/test-db.sh test`, marked "(recommended)" | see fixes |
| 34 | CLAUDE.md asks for stdlib `testing`; integration tests in `server_test.go` or `database_test.go` | Open questions 2, 3 | TRUE | `.claude/CLAUDE.md` at the pin, "Test style" and "Test location" | none |

## Gap list

1. How to run each layer in one place. The checklist's last item sends the reader to the child
   notes. The commands are short enough to state: `./scripts/test-db.sh test`,
   `cd frontend && npm test`, `npm run test:e2e`, `npm run test:e2e:csp`.
2. The parity goldens are named in the lead ("the parity golden files still match the capability
   table") and no rule covers them. One rule with a link to `parity-harness` would close it.
3. "the frontend keeps its colour and markup rules" in the lead has no rule either.
4. The gofmt job and the `go mod tidy` step are in the diagram and in no rule.
5. `-race` costs about eight times (the comment in `ci.yml` gives 16.9 s against 142.4 s for
   `internal/server`). It explains why the unit step runs without it and is not stated.
6. The target branch splits the server tests three ways (see `ci-pipelines`). Rule 4 is true at
   the pin only, and the note does not say so.

## Diagram check

One flowchart, ten nodes in three groups. One edge is wrong (claim 14). The rest follow the
`needs` edge and the step order. The caption cites `ci.yml` only, which is one more sign that the
guard, a different workflow, does not belong on an arrow.

## Open questions check

Question 1 is false at the pin, in both halves. Questions 2 and 3 are real: the tracked
`CLAUDE.md` does say stdlib `testing` and does name the two files, while 897 of 984 test files
import testify and `internal/server` has 463 test files. They can now cite the file. Question 4
is real and I confirm it: DESIGN.md "KPI reports" says a CSP that blocks the `data:` image "fails
the build", and no workflow at the pin or on `origin/v1.3.0-beta` runs `test:e2e:csp`.

## Required fixes

1. Open question 1: delete it. Old: `CLAUDE.md, the project instruction file, says docker-compose -f docker/docker-compose.yml --profile test run --rm test is the recommended way to run the suite. ... CLAUDE.md is not versioned at the pinned sha, so it cannot be cited.`
   New: nothing. At the pin `.claude/CLAUDE.md` recommends `./scripts/test-db.sh test`, which is
   what the code supports.
2. Open questions 2 and 3: cite the file, as
   `(doc: .claude/CLAUDE.md, section "Test style")` and `(doc: .claude/CLAUDE.md, section "Test location")`.
3. Counts. Old: `about 300 test( call sites across the 32 Playwright files` New:
   `213 test( call sites and 85 test.describe( call sites across the 32 Playwright files`
4. Counts. Old: `Go top-level test functions: 5,253 func Test...` New:
   `Go top-level test functions: 5,252, plus one TestMain (5,253 matches of the pattern)`
5. Counts, the 2,598 line: give the exact pattern, or drop the line.
6. Diagram: remove `G1 --> B2`. Leave `G1` and `G2` unconnected, as jobs that start with the
   pull request.

## What I could not check

- The 2,598 figure (see the recount table).
- No suite was run for this note. The rules were checked against the workflow and the helpers.

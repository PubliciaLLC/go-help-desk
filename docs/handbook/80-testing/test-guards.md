---
title: Test guards
type: note
area: testing
owner_area: ops
status: draft
verified_at: 7645012de1483ffa9bea47231cbd6ed6a617e754
reviewed_by: ""
code_sources:
  - .github/workflows/pr-test-guard.yml
  - .github/workflows/ci.yml
  - .github/workflows/release.yml
  - scripts/check-test-coverage.sh
  - scripts/check-test-coverage-test.sh
  - scripts/image-tags-test.sh
design_sections:
  - "9. Tests"
migrations: []
openapi_tags: []
aliases: [PR test guard, check-test-coverage, gofmt job]
---
# Test guards

Four checks fail a change for reasons other than a failing assertion. The PR test guard fails a
pull request that adds or changes Go or TypeScript code with no test that plausibly exists for
it. The gofmt job fails a pull request whose changed Go files are not formatted. The `go mod
tidy` step fails a backend job whose module files are not tidy. A shell self-test checks that
the guard itself does not misreport. Each check is described here with its inputs, its
blocking rules and what it cannot see. The test layers the guards sit on are in
[[testing-strategy]].

**Spec:** `DESIGN.md`, section "9. Tests", and the rule that tests come first, which DESIGN.md gives as a reference to CLAUDE.md. This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

**Citation note.** The checker can cite a shell script only by a quoted substring that the script contains. Rules about `scripts/check-test-coverage.sh` are therefore cited to the workflow line that runs it and to a quoted substring of the script. The script's own logic is stated in prose.

## Scope

In: the PR test guard workflow and its script; the self-test of the guard; the gofmt job; the `go mod tidy` step. Also in, though it is not one of the four checks: the image-tags self-test that runs before a release (Rule 16).
Out: the test suites themselves ([[testing-strategy]], [[backend-integration-tests]], [[parity-harness]], [[frontend-unit-tests]], [[end-to-end-and-csp-tests]]); the full CI job list ([[ci-pipelines]]).

## Concepts

- Blocking finding: a guard result that fails the job. A warning prints and does not fail it.
- Sibling test: the test file that has the source file's name with `_test.go` or `.test.ts(x)` in place of its extension.
- Reorganisation: a change to a package that adds files and declares nothing new. The guard does not ask for a test for it.

## Data

Not applicable: the guards read git history and the working tree. They store nothing.

## Rules

1. The guard runs on `pull_request` only. It uses the base branch `origin/<base_ref>` and compares it with `HEAD`. (src: .github/workflows/pr-test-guard.yml:27) (src: .github/workflows/pr-test-guard.yml:60)
2. The guard checks its own script first: `scripts/check-test-coverage-test.sh` runs before the guard runs on the pull request. (src: .github/workflows/pr-test-guard.yml:51)
3. The guard fails with a blocking finding when a changed Go package has no test file at all, in the package's own directory or, for a database store package, in `backend/internal/database`. (src: scripts/check-test-coverage.sh#"has no test files at all")
4. For TypeScript, a changed directory with no test files produces a warning and does not block. The script's comment says this is a temporary setting, to be tightened when the frontend has meaningful coverage. (src: scripts/check-test-coverage.sh#"Not blocking for TypeScript yet")
5. A new source file in a package that has tests blocks unless one of these holds: its sibling test exists, a test file in the package changed in this pull request, or the package is a pure reorganisation. (src: scripts/check-test-coverage.sh#"New file with no tests")
6. A package is a pure reorganisation when it had at least one top-level Go declaration at the base and every top-level declaration at the head was already present at the base. The check compares declarations, not git's rename detection. (src: scripts/check-test-coverage.sh#"pkg_is_pure_reorganisation")
7. A modified source file in a package whose test files did not change produces a warning and does not block. (src: scripts/check-test-coverage.sh#"Modified without any test change")
8. The guard ignores files that are deleted, and files that only lose lines. Git records a file that only loses lines as modified, and the script counts added lines to tell them apart. (src: scripts/check-test-coverage.sh#"added_lines")
9. The guard ignores a change that `git diff -w` erases entirely. Such a change is indentation or alignment only. (src: scripts/check-test-coverage.sh#"git diff -w")
10. The guard exempts these path prefixes: `backend/internal/dbgen/`, `backend/internal/testutil/`, `backend/internal/ui/`, `backend/internal/version/`, `backend/cmd/`, `tools/handbookcheck/testdata/` (the handbook checker's fixture repository: Go files without tests by design), and four frontend files: `frontend/src/api/types.ts`, `frontend/src/main.tsx`, `frontend/src/vite-env.d.ts` and `frontend/src/routeTree.gen.ts`. The list has ten patterns. (src: scripts/check-test-coverage.sh#"backend/internal/testutil/") (src: scripts/check-test-coverage.sh#"tools/handbookcheck/testdata/")
11. The guard exits 1 when it has a blocking finding, and prints `FAIL` with the count. It exits 2 for a bad ref or a directory that is not a git repository. (src: scripts/check-test-coverage.sh#"land without tests")
12. The gofmt job (`formatting` in `ci.yml`) runs on `push` and `pull_request`. It checks each changed `*.go` file in the repository with `gofmt -l`, except files under `backend/internal/dbgen/`, and fails when any is listed. (src: .github/workflows/ci.yml:402) (src: .github/workflows/ci.yml:431) (src: .github/workflows/ci.yml:439)
13. The gofmt job skips with success when the base ref cannot be resolved. (src: .github/workflows/ci.yml:427)
14. The `backend` job runs `go mod tidy` and fails if `backend/go.mod` or `backend/go.sum` changes. (src: .github/workflows/ci.yml:154) (src: .github/workflows/ci.yml:157)
15. The coverage report is advisory. It runs in the `coverage` job, which has `continue-on-error: true`, and it writes to the job summary. No job waits for it, and the `backend-gate` job does not list it. (src: .github/workflows/ci.yml:321) (src: .github/workflows/ci.yml:361) (src: .github/workflows/ci.yml:379)
16. The release workflow runs `scripts/image-tags-test.sh` before the registry login and before any image is pushed. (src: .github/workflows/release.yml:42) (src: .github/workflows/release.yml:13)

## Edge cases

1. A pull request changes only `_test.go` or `.test.ts` files. No source file is in scope, so the guard reports nothing to check and exits 0. (src: scripts/check-test-coverage.sh#"nothing to check") > [!question] No test pins this.
2. A Go file is reformatted and nothing else changes. The whitespace-only check skips it. (src: scripts/check-test-coverage.sh#"git diff -w") > [!question] No test pins this. The self-test covers only the race described in the Tests section.
3. A new Go file is added to a package that has tests, and no test changed. The guard blocks, unless the change is a pure reorganisation. (src: scripts/check-test-coverage.sh#"New file with no tests") > [!question] No test pins this.
4. The guard runs while git is still writing a long directory listing. The listing is read into a variable before grep searches it, so a package with tests is not reported as having none. (src: scripts/check-test-coverage.sh#"pkg_has_any_test") (src: scripts/check-test-coverage-test.sh#"a package with tests is never reported as having none")
5. A change adds a package under `backend/cmd/`. The path is exempt. (src: scripts/check-test-coverage.sh#"backend/cmd/")

## Flows

```mermaid
flowchart TD
    PR[pull request opened or updated] --> SELF[check-test-coverage-test.sh]
    SELF -->|fails| STOP[job fails: the guard is unreliable]
    SELF -->|passes| CHANGED[list changed Go and TS files, minus exempt paths]
    CHANGED --> EMPTY{any source change?}
    EMPTY -->|no| OK[exit 0]
    EMPTY -->|yes| EACH[for each file]
    EACH --> NOTEST{package has a test file?}
    NOTEST -->|no, Go| BLOCK[blocking]
    NOTEST -->|no, TypeScript| WARN[warning]
    NOTEST -->|yes| NEW{new file?}
    NEW -->|yes, no sibling test and no test changed| BLOCK
    NEW -->|yes, pure reorganisation| EACH
    NEW -->|otherwise| MOD{test changed in package?}
    MOD -->|no| WARN
    MOD -->|yes| EACH
    BLOCK --> FAIL[exit 1]
```

Caption: the decisions of the PR test guard, in the order the script makes them. The workflow line runs the script, and the script's failure message is cited by a quoted substring, because the checker cannot cite a shell script by symbol. (src: .github/workflows/pr-test-guard.yml:60) (src: scripts/check-test-coverage.sh#"land without tests")

## Interfaces

### REST

Not applicable: the guards define no route.

### MCP tools

Not applicable: no tool.

### UI

Not applicable: the guards write annotations on the pull request's Files changed tab and a job summary. They have no page.

## Configuration

- `RUNS` (environment, read by the self-test): number of guard runs, default 50. (src: scripts/check-test-coverage-test.sh#"RUNS:-50")
- `FILES` (environment, read by the self-test): padding files per directory, default 4000. (src: scripts/check-test-coverage-test.sh#"FILES:-4000")
- `GITHUB_ACTIONS` and `GITHUB_STEP_SUMMARY` (set by the runner): switch the guard's output to annotations and a job summary. (src: scripts/check-test-coverage.sh#"in_actions")

None of these is read by the application or listed in [[env-vars]].

## Events and audit

Not applicable: the guards raise no event.

## Security notes

- The guard runs with `pull_request`, not `pull_request_target`. A fork's pull request therefore gets a read-only token and no secrets. The workflow's comment says why. (src: .github/workflows/pr-test-guard.yml:21) (src: .github/workflows/pr-test-guard.yml:28)
- The guard uses annotations and a job summary and does not comment on the pull request, so it needs no write permission. (src: .github/workflows/pr-test-guard.yml:22)

## Tests that pin it

- `scripts/check-test-coverage-test.sh`: runs the guard 50 times on a generated repository with 4,000 padded files per directory, and fails if a package with tests is ever reported as having none, or a package without tests is ever not reported. It tests the race behind issue #478 only. (src: scripts/check-test-coverage-test.sh#"a package with tests is never reported as having none")
- No Go test covers the guard. No test pins the exemption list, the whitespace rule, the reorganisation rule or the deletion rule. See Edge cases 1 to 3.
- The `go mod tidy` and gofmt checks have no test of their own.

## Rebuild checklist

- [ ] C1 Not applicable: no table.
- [ ] C2 Not applicable: no route.
- [ ] C3 Not applicable: no tool.
- [ ] C4 Not applicable: no setting. Test-tool variables are in Configuration.
- [ ] C5 Rules and edge cases are numbered and cited.
- [ ] C6 Not applicable: no event.
- [ ] C7 Not applicable: no UI.
- [ ] C8 The one self-test is named above.
- [ ] C9 Related ADR: none.
- [ ] C10 Open questions below.
- [ ] C11 Facts stated above.
- [ ] Feature-specific: a rebuilder can run `scripts/check-test-coverage.sh origin/main HEAD` locally and get the same findings.

## Open questions

> [!question] CONTRIBUTING.md says the guard blocks "a new `.go` file with no test accompanying it". The script accepts any changed test file in the same package as a test for the new file (Rule 5). Which is the rule?

> [!question] The guard's self-test covers only the race of issue #478. The exemption list, the whitespace rule, the reorganisation rule and the deletion rule have no test. Should they?

> [!question] The guard exempts `backend/cmd/` (Rule 10), and the script's comment cites CLAUDE.md for accepting untested wiring. The comment refers to `.claude/CLAUDE.md`, section "No magic" ("If wiring is verbose, that's fine"), which is tracked at the pin. The exemption covers every file under `backend/cmd/`, including any new command package.

---
title: Test guards
type: note
area: testing
owner_area: ops
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - .github/workflows/pr-test-guard.yml
  - .github/workflows/ci.yml
  - .github/workflows/release.yml
  - .github/workflows/site-openapi.yml
  - scripts/check-test-coverage.sh
  - scripts/check-test-coverage-test.sh
  - scripts/image-tags-test.sh
  - scripts/ci/server-shards.sh
  - scripts/ci/server-shards-test.sh
  - backend/internal/testutil/dbenv/**
design_sections:
  - "9. Tests"
migrations: []
openapi_tags: []
aliases: [PR test guard, check-test-coverage, gofmt job, TEST_DATABASE_OPTIONAL, dbenv, database guard, shard check]
---
# Test guards

A guard is a check that fails a change for a reason other than a failing assertion. This note
describes eight. Four act on a pull request: the PR test guard (a pull request that adds or
changes Go or TypeScript code with no test that plausibly exists for it), the shell self-test that
decides whether that guard can be trusted, the gofmt job (changed Go files that are not formatted)
and the `go mod tidy` step (module files that are not tidy). Two act on a test run: the database
guard (`dbenv`), which makes a database test fail instead of skip in a CI job that was meant to
have a database, and the shard check, which fails a backend job when the three-way split of
`internal/server` would lose or repeat a test. Two act on a release: the image-tags self-test and
the placeholder check for the advisory link. Each is described with its inputs, its blocking rules
and what it cannot see. The test layers the guards sit on are in [[testing-strategy]]; the job list
is in [[ci-pipelines]].

**Spec:** `DESIGN.md` has no section on these guards. Its section "9. Tests" opens with "Test-first, as CLAUDE.md requires", which is the rule the PR test guard backs; the rest of that section lists the tests of another feature. The workflow files, the scripts and their comments are the authority for everything below. DESIGN.md wins on conflict. (spec: DESIGN.md, section "9. Tests")

**Citation note.** The checker can cite a shell script only by a quoted substring that the script contains. Rules about the shell scripts are therefore cited to a quoted substring of the script, and to the workflow line that runs it. The script's own logic is stated in prose.

## Scope

In: the PR test guard workflow and its script; the self-test of the guard; the gofmt job; the `go mod tidy` step; the database guard `dbenv` and the CI steps that set `TEST_DATABASE_OPTIONAL`; the shard check and its self-test; the tag-fetch step that lets the version test run; the release-time checks (`scripts/image-tags-test.sh`, the advisory placeholder step).
Out: the test suites themselves ([[testing-strategy]], [[backend-integration-tests]], [[parity-harness]], [[frontend-unit-tests]], [[end-to-end-and-csp-tests]]); the full CI job list and the other self-tests ([[ci-pipelines]]); the tag scheme and the publish steps ([[release-process]]); the site workflow ([[website-and-openapi-sync]]).

See also [[pkg-attempt]] for the attempt package that holds the counted-attempt outcome type.

## Concepts

- Blocking finding: a guard result that fails the job. A warning prints and does not fail it.
- Package: for the PR test guard, the directory of a changed file (`dirname`). A TypeScript "package" is a directory too.
- Sibling test: the test file that has the source file's name with `_test.go` or `.test.ts`/`.test.tsx` in place of its extension. A `.tsx` source file's sibling is `.test.tsx`, a `.ts` file's is `.test.ts`.
- Test file: for Go, a name ending `_test.go`; for TypeScript, a name ending `.test.ts` or `.test.tsx`. A `.spec.ts` file is not a test file to the guard. (src: scripts/check-test-coverage.sh#"test_file_pattern")
- Reorganisation: a change to a package that adds files and declares nothing new. The guard does not ask for a test for a new file in it.
- Database test: a Go test that gets its database URL from `dbenv.URL(t)`. See [[backend-integration-tests]].

## Data

Not applicable: the guards read git history, the working tree, the process environment and the list of Go tests. They store nothing.

## Rules

### The PR test guard: workflow

1. The `guard` job of `pr-test-guard.yml` (display name `Tests accompany code changes`) runs on `pull_request` and on no other event. It checks out with `fetch-depth: 0` (the comment: the guard diffs against the base branch, so it needs real history). A second run on the same ref cancels the first (concurrency group `test-guard-${{ github.ref }}`, `cancel-in-progress: true`). (src: .github/workflows/pr-test-guard.yml:27) (src: .github/workflows/pr-test-guard.yml:30) (src: .github/workflows/pr-test-guard.yml:46)
2. The guard checks its own script first. The step "Check the guard itself" runs `./scripts/check-test-coverage-test.sh`, and the next step, which runs the guard on the pull request, has no `if:` condition. (src: .github/workflows/pr-test-guard.yml:50) (src: .github/workflows/pr-test-guard.yml:51) (src: .github/workflows/pr-test-guard.yml:53)
3. The guard step resolves `origin/<base_ref>`. When it cannot, the job fails with `::error::Cannot resolve base ref '<base>'.` and exit 1; otherwise it runs `scripts/check-test-coverage.sh "$base" HEAD`. The script's own answer to an unresolvable ref is different: it prints `error: cannot resolve ref '<ref>'` and exits 2 (Rule 15). (src: .github/workflows/pr-test-guard.yml:55) (src: .github/workflows/pr-test-guard.yml:57) (src: .github/workflows/pr-test-guard.yml:60) (src: scripts/check-test-coverage.sh#"cannot resolve ref")
4. The guard uses `pull_request`, not `pull_request_target`, so a fork's pull request gets a read-only token and no secrets. It writes annotations and a job summary and posts no comment, so it needs no write permission (`permissions: contents: read`). The workflow's comment gives both reasons. (src: .github/workflows/pr-test-guard.yml:21) (src: .github/workflows/pr-test-guard.yml:34)

### The PR test guard: which files it looks at

5. The script takes two arguments, the base ref (default `origin/main`) and the head ref (default `HEAD`), and diffs `base...head` with three dots, that is from the merge base. It lists files with status Added, Copied, Modified or Renamed (`--diff-filter=ACMR`) whose names end `.go`, `.ts` or `.tsx`, and removes test files. A deleted file is never listed. (src: scripts/check-test-coverage.sh#"--diff-filter=ACMR") (src: scripts/check-test-coverage.sh#"origin/main")
6. The guard exempts ten path patterns, matched against the repository-relative path: `backend/internal/dbgen/` (generated), `backend/internal/testutil/` (test helpers, which includes `dbenv`), `backend/internal/ui/` (the embed wrapper), `backend/internal/version/` (build-stamped constants), `backend/cmd/` (process wiring), `tools/handbookcheck/testdata/` (the handbook checker's fixture repository: Go files without tests by design), and four frontend files: `frontend/src/api/types.ts`, `frontend/src/main.tsx`, `frontend/src/vite-env.d.ts` and `frontend/src/routeTree.gen.ts`. The script's comment says to keep the list short and justified, because every entry is a place where an untested change is not flagged. (src: scripts/check-test-coverage.sh#"backend/internal/testutil/") (src: scripts/check-test-coverage.sh#"tools/handbookcheck/testdata/") (src: scripts/check-test-coverage.sh#"EXEMPT_PATHS")
7. The guard ignores a file that adds no lines. It reads the first column of `git diff --numstat` and skips the file when it is `0`; git records a file that only loses lines as modified, and the script counts added lines to tell it from a real change. A binary file shows `-` and is checked. (src: scripts/check-test-coverage.sh#"added_lines")
8. The guard ignores a file whose change `git diff -w` erases entirely: indentation, alignment or trailing-comment columns, which is what gofmt produces. This runs before the untested-package rule, so a reformat of a package with no tests is not blocked. (src: scripts/check-test-coverage.sh#"is_whitespace_only")
9. When nothing is left after Rules 6 to 8, the script prints `No non-exempt Go or TypeScript source changes between <base> and <head>; nothing to check.` and exits 0. (src: scripts/check-test-coverage.sh#"nothing to check")

### The PR test guard: what blocks and what warns

10. A package has tests when `git ls-tree --name-only <head> <dir>/` lists at least one test file, in the directory itself and not below it. The directories that may hold the tests of a package are the package directory and, for a package matching `backend/internal/database/<name>store` (the name is lower-case letters only; 23 directories match at `verified_at`), also `backend/internal/database`, where the shared integration tests live. A store package therefore counts as tested whenever that directory holds a test file, which it does at `verified_at`. The listing is read into a variable before it is searched, so a long listing cannot make `grep -q` exit early and fail the pipeline (issue #478). (src: scripts/check-test-coverage.sh#"pkg_test_dirs") (src: scripts/check-test-coverage.sh#"pkg_has_any_test")
11. A changed Go package with no test file at all blocks, once per directory: `'<pkg>' has no test files at all, and this change modifies it. CLAUDE.md requires a test before an implementation. Add <name>_test.go or another test in <pkg>.` A changed TypeScript directory with no test file produces a warning, once per directory, and does not block. The script's comment says this is a temporary setting: "Tighten this to `yes` once the frontend has meaningful coverage." (src: scripts/check-test-coverage.sh#"has no test files at all") (src: scripts/check-test-coverage.sh#"Not blocking for TypeScript yet") (src: scripts/check-test-coverage.sh#"needs_test_to_exist")
12. A new file (status Added) in a package that has tests blocks with `New file with no tests: neither <sibling> exists nor does this change touch any test in <pkg>` unless one of three things holds: the package is a pure reorganisation (Rule 13), the sibling test exists at the head, or a test file in one of the package's test directories changed in this pull request. Go and TypeScript follow the same rule. (src: scripts/check-test-coverage.sh#"New file with no tests") (src: scripts/check-test-coverage.sh#"has_sibling_test") (src: scripts/check-test-coverage.sh#"pkg_test_was_changed")
13. A package is a pure reorganisation when it had at least one top-level declaration at the base and every top-level declaration at the head was already present at the base. A declaration here is a whole line that starts, in column 0, with `func `, `type `, `var ` or `const ` in a non-test `.go` file directly in the package directory; the two sorted lists are compared with `comm -13`, line for line. The check compares declarations, not git's rename detection. It exempts only the new-file rule: a reorganised package's new file passes with no warning either, and a modified file is never exempted by it. A TypeScript directory has no `.go` file, so it is never a reorganisation. (src: scripts/check-test-coverage.sh#"pkg_is_pure_reorganisation") (src: scripts/check-test-coverage.sh#"pkg_decls")
14. A file in a package that has tests, that Rule 12 does not block and that is not a new file of a reorganised package (Rule 13), produces a warning when no test changed in its package: `Modified without any test change in <pkg>. If this changes behaviour, a test should change with it.` (src: scripts/check-test-coverage.sh#"Modified without any test change")
15. The script prints a summary to standard error (source files changed, test files changed, blocking findings, warnings). Under GitHub Actions (`GITHUB_ACTIONS` set) each finding is an annotation `::error file=<path>::<message>` or `::warning ...`, and the summary is also written as a table to the file named by `GITHUB_STEP_SUMMARY`; elsewhere a finding is a line `[error] <path>: <message>` or `[warning] ...`. It ends with `PASS` and exit 0, or with `FAIL: <n> change(s) land without tests.` and exit 1 when at least one finding is blocking. It exits 2 for a directory that is not a git repository or a ref that does not resolve. (src: scripts/check-test-coverage.sh#"in_actions") (src: scripts/check-test-coverage.sh#"land without tests") (src: scripts/check-test-coverage.sh#"not a git repository")
16. The script uses `mapfile` and `declare -A`, so it needs bash 4 or newer. Under the bash 3.2 that macOS ships, it stops at the first `mapfile` with `command not found` and exit 127. (src: scripts/check-test-coverage.sh#"mapfile -t changed")

### The guard's self-test

17. `scripts/check-test-coverage-test.sh` builds a scratch git repository with two Go packages, `tested` and `untested`, each holding `FILES` (default 4,000) padded one-line files plus a `handler.go`; `tested` also holds two test files, one that sorts before every other name and one that sorts after. It commits that as `base`, appends a function to both `handler.go` files, commits again and runs the guard `RUNS` times (default 50). It fails when the guard ever reports `tested` as having no test files, or ever fails to report `untested`, and then prints `check-test-coverage.sh is unreliable` with exit 1; otherwise it prints `check-test-coverage.sh is reliable`. It exists because the guard once reported a tested package as untested at random (#478). (src: scripts/check-test-coverage-test.sh#"a package with tests is never reported as having none") (src: scripts/check-test-coverage-test.sh#"a package without tests is still reported") (src: scripts/check-test-coverage-test.sh#"RUNS:-50") (src: scripts/check-test-coverage-test.sh#"FILES:-4000")

### The gofmt job and the module tidy step

18. The `formatting` job (display name `gofmt (changed files)`) runs on every event that triggers `ci.yml`: a push to `main`, `development` or `v1.3.0-beta`, and every pull request. It checks out with `fetch-depth: 0`. (src: .github/workflows/ci.yml:26) (src: .github/workflows/ci.yml:418) (src: .github/workflows/ci.yml:426)
19. The base is `origin/<base_ref>` on a pull request and `github.event.before` on a push. The job lists the changed `*.go` files with status Added, Copied, Modified or Renamed (`git diff --diff-filter=ACMR <base>...HEAD`), leaves out those under `backend/internal/dbgen/`, runs `gofmt -l` on the rest, and fails with `::error::These changed files are not gofmt-clean:` and the file names when any is listed. Test files are included; there is no other exemption. The comment says the check is scoped to changed files so that a pre-existing unformatted file does not fail an unrelated pull request. (src: .github/workflows/ci.yml:433) (src: .github/workflows/ci.yml:437) (src: .github/workflows/ci.yml:447) (src: .github/workflows/ci.yml:455) (src: .github/workflows/ci.yml:456)
20. When the base cannot be resolved the job prints `Cannot resolve base ref '<base>'; skipping.` and passes. When no Go file changed it prints `No Go files changed.` and passes. (src: .github/workflows/ci.yml:442) (src: .github/workflows/ci.yml:450)
21. The `backend` job (display name `Backend packages except internal/server`) runs `go mod tidy` in `backend/` and fails with `go.mod/go.sum are not tidy. Run 'go mod tidy' in backend/ and commit the result.` when `git diff --quiet -- go.mod go.sum` then reports a difference. The step comes after `go mod download` and before the build, so a tidy failure stops the job before any test runs. (src: .github/workflows/ci.yml:118) (src: .github/workflows/ci.yml:160) (src: .github/workflows/ci.yml:163) (src: .github/workflows/ci.yml:164)

### The database guard

22. A database test asks `dbenv.URL(t)` for its database. With `TEST_DATABASE_URL` set, the test runs. With it empty, the test fails (`t.Fatal`) when the environment variable `CI` is exactly `true` and `TEST_DATABASE_OPTIONAL` is not exactly `1`; in every other case it skips. `TEST_DATABASE_OPTIONAL=0` does not count as optional. (src: backend/internal/testutil/dbenv/dbenv.go#decide) (src: backend/internal/testutil/dbenv/dbenv.go#URL) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)
23. The skip message is `TEST_DATABASE_URL not set — skipping integration test`. The failure message is `TEST_DATABASE_URL is not set and CI=true: this job was meant to have a database.` followed by a new line and `Set TEST_DATABASE_URL, or TEST_DATABASE_OPTIONAL=1 for a job that runs without one on purpose.` (src: backend/internal/testutil/dbenv/dbenv.go#URL)
24. Only `dbenv` reads `TEST_DATABASE_URL` from the environment. A test walks every `.go` file under `backend/` outside the `dbenv` directory and fails on any line that matches `os.Getenv("TEST_DATABASE_URL")` or `os.LookupEnv("TEST_DATABASE_URL")`, with the message `reads TEST_DATABASE_URL directly; use dbenv.URL(t)`. The match is a regular expression on one line, so it does not see another way of reading the variable. At `verified_at` `dbenv.URL` has thirteen call sites in thirteen files, among them `testutil.NewDB` and `testutil.NewIsolatedDB`. (src: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL) (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL)
25. Two CI steps run with no database on purpose and set `TEST_DATABASE_OPTIONAL: "1"`: the `Unit tests` step of the `backend` job (`go test ./...` with no `-race`; the comment says what that step uniquely proves is that the suite passes with no database configured) and the `Spec tests` step of `site-openapi.yml`. Every other test step in `ci.yml` that runs database tests sets `TEST_DATABASE_URL` to the compose test database. The workflows do not set `CI`; the rule relies on the hosted runner setting it, which this repository does not show. (src: .github/workflows/ci.yml:178) (src: .github/workflows/ci.yml:183) (src: .github/workflows/ci.yml:191) (src: .github/workflows/site-openapi.yml:145)
26. The `backend` and `coverage` jobs fetch the release tags (`git fetch --no-tags --depth=1 origin "+refs/tags/v*:refs/tags/v*"`) before they test, because `TestVersion_MatchesTheLatestTag` skips when the checkout has no release tag, and `actions/checkout` fetches none. The test fails when the newest `vX.Y.Z` tag is ahead of `version.Version`, and stays quiet when the constant is ahead of the tags; a prerelease tag never decides. The `server` legs do not fetch tags and do not run that package. (src: .github/workflows/ci.yml:138) (src: .github/workflows/ci.yml:142) (src: .github/workflows/ci.yml:337) (src: .github/workflows/ci.yml:341) (src: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag) (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag) (test: backend/internal/version/version_test.go#TestLatestRelease)

### The shard check

27. Each of the three `server` legs (`parity`, `a`, `b`) runs `scripts/ci/server-shards.sh check` before it starts the database. The script takes the top-level `Test`, `Fuzz` and `Example` names from `go test -race -list '.*' ./internal/server/`, puts every name containing `Parity` or `RoutePolicy` in `parity`, and deals the rest round-robin in name order to `a` and `b`. `check` exits 1 with a message beginning `server-shards:` unless the list is not empty, every name is a plain identifier and appears once, every name is assigned exactly once, each leg's `-run` pattern selects exactly the tests assigned to it, the three patterns together select every test once, and the `parity` shard is exactly the pinned tests. (src: .github/workflows/ci.yml:281) (src: .github/workflows/ci.yml:282) (src: scripts/ci/server-shards.sh#"the three -run patterns together do not select each test exactly once") (src: scripts/ci/server-shards.sh#"the parity shard is not exactly the tests matching")
28. The `backend` job runs `scripts/ci/server-shards-test.sh` against a fixture list. It asserts that the check passes on a clean list and refuses each of these: a test dropped from the assignment, a test assigned to two shards, a test assigned twice to one shard, a test missing from a stale assignment, a pinned test moved out of `parity`, an unknown shard label, a list that names a test twice, an empty list; and that the list is taken with `-race`, the flag the test runs use. (src: .github/workflows/ci.yml:193) (src: .github/workflows/ci.yml:197) (src: scripts/ci/server-shards-test.sh#"a test dropped from the assignment") (src: scripts/ci/server-shards-test.sh#"the test list is taken with -race, as the test runs are")
29. The coverage report is advisory. It runs in the `coverage` job, which has `continue-on-error: true`, writes to the job summary, and is not listed by the `backend-gate` job, which requires `frontend-build`, `backend` and `server` to have succeeded. No job has `needs: coverage`. (src: .github/workflows/ci.yml:327) (src: .github/workflows/ci.yml:331) (src: .github/workflows/ci.yml:377) (src: .github/workflows/ci.yml:398)

### Release-time checks

30. The release workflow runs `scripts/image-tags-test.sh` as its first step after checkout, before the registry login and before any push. The script feeds `scripts/image-tags.sh` eleven well-formed inputs and asserts the tags each publishes: `v1.3.0` gives `1.3.0`, `1.3` and `latest`; `v1.2.4` gives `1.2.4`, `1.2` and `latest`; a patch to an older line gives no `latest`, a re-run of an old release or a call with no tag list gives the exact version only, two-digit versions compare as numbers, and a newer prerelease does not hold `latest` back (in `scripts/image-tags-test.sh`, added after this note's `verified_at`); `v1.3.0-beta` gives `1.3.0-beta` only; `v2.0.0-rc.1` gives `2.0.0-rc.1` only; a push to branch `v1.3.0-beta` and one to `v1.4.0-beta` give `edge` only. It asserts that eight branch names publish nothing (`main`, `master`, `develop`, `v1.3.0`, `beta`, `v-beta`, `feature/v1.3.0-beta`, `v1/x-beta`), that seven malformed tags are refused (`v1.4.0rc1`, `vHotfix`, `vFoo`, `v1.3.0+build.5`, `v1.3`, `v1.3.0.1`, `v1.3.0-`), and that no prerelease or unrecognised tag ever prints a `:latest` tag. It prints `image tag logic correct`, or `image tag logic is wrong` with exit 1. (src: .github/workflows/release.yml:41) (src: .github/workflows/release.yml:42) (src: .github/workflows/release.yml:145) (src: .github/workflows/release.yml:157) (src: scripts/image-tags-test.sh#"image tag logic correct") (src: scripts/image-tags-test.sh#"a prerelease must not move :latest")
31. On a tag push the release workflow fails with an `::error::` line naming the placeholder when `git grep` finds the placeholder advisory identifier (the string `GHSA-` immediately followed by `TODO`) in `docs` or `SECURITY.md`; a note that wrote the placeholder out in full would fail the tag run itself (see [[release-process]] rule 4). The step has the condition `startsWith(github.ref, 'refs/tags/v')`, so a branch push does not run it. The comment says the upgrade notes carry a placeholder advisory link until the advisory exists. (src: .github/workflows/release.yml:46) (src: .github/workflows/release.yml:47) (src: .github/workflows/release.yml:49)

## Edge cases

1. A pull request changes only `_test.go` or `.test.ts(x)` files. No source file is in scope, so the guard prints `nothing to check` and exits 0. (src: scripts/check-test-coverage.sh#"nothing to check")

> [!question] No test pins this.

2. A Go file only loses lines (dead code removed), or is deleted. The guard ignores it. (src: scripts/check-test-coverage.sh#"added_lines")

> [!question] No test pins this.

3. A Go file is re-indented and nothing else changes. The whitespace check skips it. A change that moves a brace onto its own line is not whitespace-only, because the line count changes; the guard checks it as a modification and, with no changed test in the package, warns. (src: scripts/check-test-coverage.sh#"is_whitespace_only")

> [!question] No test pins this.

4. A new Go file declaring a new function is added to a package that has tests, and no test changed. The guard blocks. If every `func `, `type `, `var ` or `const ` line the package declares at the head was already declared in it at the base (a split that moves existing declarations out of another file, unchanged), the package is a pure reorganisation and the guard reports nothing for the new file. (src: scripts/check-test-coverage.sh#"New file with no tests") (src: scripts/check-test-coverage.sh#"pkg_is_pure_reorganisation")

> [!question] No test pins this.

5. A change moves a function and also changes its signature line, or adds any function. The signature line is a new whole-line declaration, so the package is not a reorganisation and every new file in it needs a test signal. (src: scripts/check-test-coverage.sh#"pkg_decls")

> [!question] No test pins this.

6. The guard runs while git is still writing a long directory listing. The listing is read into a variable before grep searches it, so a package with tests is not reported as having none. (src: scripts/check-test-coverage.sh#"pkg_has_any_test") (src: scripts/check-test-coverage-test.sh#"a package with tests is never reported as having none")

7. A change adds a package under `backend/cmd/`. The path is exempt, whether or not the package has tests. (src: scripts/check-test-coverage.sh#"backend/cmd/")

> [!question] No test pins this.

8. A new Go package, with no test file, is added with a new `.go` file. The package has no test files at all, so the guard blocks; adding a sibling test, or any `_test.go` in the directory, clears it. The self-test pins the report of a package with no test files and the absence of that report for a package with tests; its changed file is an existing file with a line appended, not a new file. (src: scripts/check-test-coverage.sh#"has no test files at all") (src: scripts/check-test-coverage-test.sh#"a package without tests is still reported") (src: scripts/check-test-coverage-test.sh#"a package with tests is never reported as having none")

9. A new file is added to a store package (`backend/internal/database/<name>store`) and the only changed test is in `backend/internal/database`. That test counts, so the guard does not block. If no test changed in either directory and the sibling test does not exist, it blocks. (src: scripts/check-test-coverage.sh#"pkg_test_dirs")

> [!question] No test pins this.

10. A new file is added to a TypeScript directory that has `.test.ts` files and no test changed. The guard blocks, the same as for Go. A new `.spec.ts` or `mock.ts` file in `frontend/e2e/` is a TypeScript source file to the guard (it is not a `.test.ts` or `.test.tsx` file), and that directory holds no `.test.ts` file at `verified_at`, so the guard only warns there. (src: scripts/check-test-coverage.sh#"lang_of") (src: scripts/check-test-coverage.sh#"Not blocking for TypeScript yet")

> [!question] No test pins this.

11. A changed Go file has a syntax error. The `formatting` job runs `gofmt -l` with its standard error discarded and `|| true`, so gofmt's error is not shown and the file is not listed; the job passes for that file, and the build and vet steps are what fail. (src: .github/workflows/ci.yml:455)

> [!question] No test pins this.

12. A push whose `github.event.before` is not a commit that exists in the clone makes the `formatting` job skip with success. (src: .github/workflows/ci.yml:440) (src: .github/workflows/ci.yml:442)

> [!question] No test pins this.

13. A job runs database tests with no `TEST_DATABASE_URL` and `CI=true`: the tests fail with the `dbenv` message instead of reporting `ok`. With `CI` unset or `false` they skip; with `TEST_DATABASE_OPTIONAL=1` they skip. (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)

## Flows

```mermaid
flowchart TD
    PR[pull request opened or updated] --> SELF[check-test-coverage-test.sh]
    SELF -->|fails| STOP[job fails: the guard is unreliable]
    SELF -->|passes| LIST[changed .go .ts .tsx files, status A C M R, minus test files]
    LIST --> FILTER[drop exempt paths, files that add no lines, whitespace-only changes]
    FILTER --> EMPTY{any file left?}
    EMPTY -->|no| OK[exit 0]
    EMPTY -->|yes| EACH[next file]
    EACH --> NOTEST{any test file in the package directories?}
    NOTEST -->|no, Go| BLOCK[blocking, once per directory]
    NOTEST -->|no, TypeScript| WARN[warning, once per directory]
    NOTEST -->|yes| NEW{new file?}
    NEW -->|yes| REORG{package only redistributes declarations?}
    REORG -->|yes| EACH
    REORG -->|no| SIB{sibling test exists, or a test in the package changed?}
    SIB -->|no| BLOCK
    SIB -->|yes| MOD
    NEW -->|no| MOD{a test in the package changed?}
    MOD -->|no| WARN
    MOD -->|yes| EACH
    BLOCK --> FAIL[exit 1 at the end]
```

Caption: the decisions of the PR test guard in the order the script makes them; a warning or a pass moves on to the next file, and a blocking finding is counted and decides the exit status at the end. The workflow line runs the script, and the script's failure message is cited by a quoted substring, because the checker cannot cite a shell script by symbol. (src: .github/workflows/pr-test-guard.yml:60) (src: scripts/check-test-coverage.sh#"land without tests")

```mermaid
flowchart TD
    T[database test calls dbenv.URL] --> U{TEST_DATABASE_URL set?}
    U -->|yes| RUN[test runs]
    U -->|no| C{CI is exactly true and TEST_DATABASE_OPTIONAL is not exactly 1?}
    C -->|yes| FAIL[t.Fatal: this job was meant to have a database]
    C -->|no| SKIP[t.Skip: TEST_DATABASE_URL not set]
```

Caption: what a database test does for each setting of the three variables. (src: backend/internal/testutil/dbenv/dbenv.go#decide)

## Interfaces

### REST

Not applicable: the guards define no route.

### MCP tools

Not applicable: no tool.

### UI

Not applicable: the guards write annotations on the pull request's Files changed tab and a job summary. They have no page.

## Configuration

- `RUNS` (environment, read by the guard's self-test): number of guard runs, default 50. (src: scripts/check-test-coverage-test.sh#"RUNS:-50")
- `FILES` (environment, read by the guard's self-test): padding files per directory, default 4000. (src: scripts/check-test-coverage-test.sh#"FILES:-4000")
- `GITHUB_ACTIONS` and `GITHUB_STEP_SUMMARY` (set by the runner): switch the guard's output to annotations and a job summary. (src: scripts/check-test-coverage.sh#"in_actions")
- `TEST_DATABASE_URL`, `CI`, `TEST_DATABASE_OPTIONAL` (environment, read by `dbenv.URL` only): the database guard of Rules 22 to 25. (src: backend/internal/testutil/dbenv/dbenv.go#URL)

None of these is read by the application or is a server setting; see [[env-vars]] for the variables the server reads.

## Events and audit

Not applicable: the guards raise no event.

## Security notes

- The PR test guard and the `formatting` job run on `pull_request`, not `pull_request_target`, so contributor code runs with a read-only token and no secrets (Rule 4). `ci.yml` says the same in its header comment. (src: .github/workflows/pr-test-guard.yml:21) (src: .github/workflows/ci.yml:5)
- The release workflow, which holds `packages: write`, has no pull request trigger and runs the tag self-test before it authenticates (Rule 30). (src: .github/workflows/release.yml:29) (src: .github/workflows/release.yml:15)
- The PR test guard checks that a test plausibly exists. Its workflow says it cannot tell a real test from a line that only makes a fake satisfy a new interface, so reviewers still have to read the tests. (src: .github/workflows/pr-test-guard.yml:17)

## Tests that pin it

- `scripts/check-test-coverage-test.sh`: runs the PR test guard 50 times on a generated repository with 4,000 padded files per directory, and fails if a package with tests is ever reported as having none, or a package without tests is ever not reported. It pins the race behind issue #478 only. (src: scripts/check-test-coverage-test.sh#"a package with tests is never reported as having none")
- `scripts/ci/server-shards-test.sh`: pins the shard check (Rule 28), run by the `backend` job. (src: scripts/ci/server-shards-test.sh#"a pinned test moved out of parity")
- `scripts/image-tags-test.sh`: pins the release tag scheme (Rule 30). (src: scripts/image-tags-test.sh#"image tag logic correct")
- Go: `TestDecide` pins the skip-or-fail decision of the database guard (seven cases); `TestOnlyDbenvReadsTheDatabaseURL` pins that no other file reads the variable; `TestVersion_MatchesTheLatestTag` and `TestLatestRelease` pin the version check that the tag fetch exists for. (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL) (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag) (test: backend/internal/version/version_test.go#TestLatestRelease)
- No test of any kind covers the PR test guard's decisions (Rules 5 to 14): no test reads the exemption list, the whitespace rule, the reorganisation rule, the deletion rule or the new-file rule. No Go test mentions `check-test-coverage`. At verification the guard was run by hand against a scratch repository, case by case, with bash 5; that run is not in the repository.
- The gofmt job, the `go mod tidy` step, the advisory-placeholder step and the tag-fetch step have no test of their own.

## Rebuild checklist

- [ ] C1 Not applicable: no table.
- [ ] C2 Not applicable: no route.
- [ ] C3 Not applicable: no tool.
- [ ] C4 Not applicable: no setting. Test-tool variables are in Configuration.
- [ ] C5 Rules and edge cases are numbered and cited.
- [ ] C6 Not applicable: no event.
- [ ] C7 Not applicable: no UI.
- [ ] C8 The three shell self-tests and the Go tests are named under "Tests that pin it".
- [ ] C9 Related ADR: none.
- [ ] C10 Open questions below.
- [ ] C11 Facts stated above.
- [ ] Feature-specific, PR test guard: with bash 4 or newer, `scripts/check-test-coverage.sh origin/main HEAD` gives the findings of Rules 5 to 15, and `scripts/check-test-coverage-test.sh` prints `check-test-coverage.sh is reliable`.
- [ ] Feature-specific, database guard: a Go test that needs Postgres gets its URL only from `dbenv.URL`; with the URL empty and `CI=true` it fails, and with `TEST_DATABASE_OPTIONAL=1` it skips (Rules 22 to 25).
- [ ] Feature-specific, shard check: `scripts/ci/server-shards.sh check` fails when a `internal/server` test is dropped, repeated or moved out of `parity` (Rules 27 and 28).
- [ ] Feature-specific, workflow: a pull request with an unformatted changed Go file turns `formatting` red, one with untidy `go.mod` turns `backend` red, and a release run with a wrong tag scheme fails before the registry login.

## Open questions

- Which of the guards branch protection requires is not in the repository, so this note does not say. [[ci-pipelines]] records the same gap for the CI jobs.
- Whether the hosted runner sets `CI=true` is platform behaviour that no file in the repository shows. The database guard (Rule 22) depends on it.

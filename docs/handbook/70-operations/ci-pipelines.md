---
title: CI pipelines
type: note
area: operations
owner_area: ops
status: draft
verified_at: 7a18811f2aaa8bf45d89f06aa33a0b9e4108cc9f
reviewed_by: ""
code_sources:
  - .github/workflows/ci.yml
  - .github/workflows/pr-test-guard.yml
  - .github/workflows/release.yml
  - .github/workflows/site-openapi.yml
  - .github/workflows/handbook.yml
  - .github/workflows/dependencies.yml
  - scripts/ci/server-shards.sh
  - scripts/ci/server-shards-test.sh
  - scripts/ci/show-failures-test.sh
  - scripts/ci/show-failures.sh
  - scripts/ci/start-smoke-postgres.sh
  - scripts/check-test-coverage.sh
  - scripts/check-test-coverage-test.sh
  - scripts/check-compose-attachments.sh
  - docker/docker-compose.test.yml
  - backend/internal/testutil/dbenv/dbenv.go
design_sections: []
migrations: []
openapi_tags: []
aliases: [CI, workflows, GitHub Actions, required checks, TEST_DATABASE_OPTIONAL]
---
# CI pipelines

What runs on GitHub Actions for this repository at `verified_at`, which jobs a merge can depend on,
and what each job proves. There are six workflow files and sixteen job definitions. `ci.yml` has
eight jobs: two frontend jobs, the backend tests split into a `backend` job and a three-leg `server`
job, an advisory coverage job, a gate job that keeps the check name `Backend (build, vet, test)`, a
formatting job and the Docker image job (two legs). `pr-test-guard.yml`, `handbook.yml`,
`release.yml`, `site-openapi.yml` and `dependencies.yml` hold the rest.

**Spec:** `DESIGN.md` has no CI section. The workflow files, the scripts they call and their
comments are the authority. DESIGN.md wins on conflict.

## Scope

In: the six workflow files (`ci.yml`, `pr-test-guard.yml`, `handbook.yml`,
`release.yml`, `site-openapi.yml`, and `dependencies.yml`, added after this note's `verified_at`), their jobs and steps; the test database they start
(`docker/docker-compose.test.yml`); the shard script and the two self-tests that `ci.yml` calls
(`scripts/ci/server-shards.sh`, `scripts/ci/server-shards-test.sh`, `scripts/ci/show-failures-test.sh`);
the two scripts that workflow steps run (`scripts/ci/show-failures.sh` and `scripts/ci/start-smoke-postgres.sh`, both added after this note's `verified_at`);
the guard script and its self-test (`scripts/check-test-coverage.sh`, `scripts/check-test-coverage-test.sh`);
the attachments-directory check (`scripts/check-compose-attachments.sh`); and the rule that decides
whether a database test skips or fails when there is no database (`backend/internal/testutil/dbenv`),
because two CI steps set `TEST_DATABASE_OPTIONAL` for it.

Out: the release publish steps and the tag rules ([[release-process]]); the OpenAPI publish
([[website-and-openapi-sync]]); the test suites themselves ([[testing-strategy]],
[[backend-integration-tests]], [[parity-harness]]); the full rule set of the PR test guard
([[test-guards]]); the Compose file that runs the application ([[docker-and-compose]]); the handbook
checker's own rules ([[conventions]]). `.github/dependabot.yml` is also out: it asks for weekly
update pull requests for Go, npm, Docker and Actions against `v1.3.0-beta`, GitHub reads it from
the default branch `main` only, and this note does not describe what GitHub does with it.

## Concepts

- **Required check**: a job whose name GitHub's branch protection requires before a merge. The repository does not contain the branch protection settings, so which checks are required is not verified here.
- **Job name as check context**: the display name of a job is what branch protection matches. The `image` job's comment says its names are the required-check contexts and must not be renamed without updating branch protection. The `backend-gate` job's comment says that branch protection may name its check. (src: .github/workflows/ci.yml:391) (src: .github/workflows/ci.yml:468)
- **Advisory**: a job that reports but cannot fail the run. The `coverage` job is advisory.
- **Shard**: a subset of the `internal/server` package's top-level tests, run as one leg of the `server` matrix job. The three shards are `parity`, `a` and `b`.
- **Pinned tests**: the tests whose name contains `Parity` or `RoutePolicy`. The shard script keeps them together in the `parity` shard. (src: scripts/ci/server-shards.sh#"pin='Parity|RoutePolicy'")
- **Optional database**: a job that runs database tests with no database on purpose. It says so with `TEST_DATABASE_OPTIONAL=1`.

## Data

Not applicable: CI writes nothing to the application database. The backend jobs start a throwaway
Postgres 17 container from `docker/docker-compose.test.yml`; its data directory is a `tmpfs` mount, so
nothing survives the container. The image job starts its own `postgres:17-alpine` container. See
[[docker-and-compose]].

## Rules

### Triggers, permissions and shared settings

1. `ci.yml` runs on pushes to `main`, `development`, branches matching `v[0-9]*-beta` and `release/**` (the last two patterns in `ci.yml`, added after this note's `verified_at`), and on every pull request. The comment above the branch list says the release line was added because a direct push to it ran no CI before. (src: .github/workflows/ci.yml:27) (src: .github/workflows/ci.yml:32) (src: .github/workflows/ci.yml:33)
2. `ci.yml`, `pr-test-guard.yml` and `handbook.yml` run on `pull_request` and not on `pull_request_target`, so a pull request from a fork runs with a read-only token and no secrets. Each file's comment gives this reason. `pr-test-guard.yml` and `handbook.yml` have no push trigger. (src: .github/workflows/ci.yml:5) (src: .github/workflows/ci.yml:33) (src: .github/workflows/pr-test-guard.yml:21) (src: .github/workflows/pr-test-guard.yml:27) (src: .github/workflows/handbook.yml:10) (src: .github/workflows/handbook.yml:12)
3. A new push to the same ref cancels the run in progress for `ci.yml` (group `ci-${{ github.workflow }}-${{ github.ref }}`), `pr-test-guard.yml` (group `test-guard-${{ github.ref }}`) and `handbook.yml` (group `handbook-${{ github.workflow }}-${{ github.ref }}`). `release.yml` queues instead of cancelling (group `release-${{ github.ref }}`, `cancel-in-progress: false`). `site-openapi.yml` has no concurrency group, on purpose; its comment explains that racing publishes converge on the newest commit. (src: .github/workflows/ci.yml:37) (src: .github/workflows/pr-test-guard.yml:30) (src: .github/workflows/handbook.yml:15) (src: .github/workflows/release.yml:25) (src: .github/workflows/site-openapi.yml:54)
4. `ci.yml`, `pr-test-guard.yml`, `handbook.yml` and `site-openapi.yml` grant `contents: read` at the workflow level. `site-openapi.yml`'s `publish` job raises that to `contents: write`. `release.yml` grants `contents: read`, `packages: write` and `actions: read` (the last (in `release.yml`, added after this note's `verified_at`)). (src: .github/workflows/ci.yml:41) (src: .github/workflows/pr-test-guard.yml:34) (src: .github/workflows/handbook.yml:19) (src: .github/workflows/site-openapi.yml:64) (src: .github/workflows/site-openapi.yml:152) (src: .github/workflows/release.yml:29)
5. `ci.yml` has eight jobs: `frontend-lint-test` (line 45), `frontend-build` (82), `backend` (118), `server` (252), `coverage` (327), `backend-gate` (395), `formatting` (418) and `image` (464). Method: an `awk` pass over the two-space keys under `jobs:` of the file, which prints exactly these eight. The other five workflows hold eight: `guard` (`pr-test-guard.yml`), `handbook` (`handbook.yml`), `publish` (`release.yml`), `gate`, `verify`, `publish` (`site-openapi.yml`) and `go`, `npm` (`dependencies.yml`, added after this note's `verified_at`). (src: .github/workflows/ci.yml:45) (src: .github/workflows/ci.yml:82) (src: .github/workflows/ci.yml:118) (src: .github/workflows/ci.yml:252) (src: .github/workflows/ci.yml:327) (src: .github/workflows/ci.yml:395) (src: .github/workflows/ci.yml:418) (src: .github/workflows/ci.yml:464) Every job in the six files runs on `ubuntu-latest` except the arm64 leg of `image` (rule 28). (src: .github/workflows/ci.yml:47) (src: .github/workflows/ci.yml:489) (src: .github/workflows/release.yml:35)
6. Action versions in `ci.yml`: `actions/checkout@v4`, `actions/setup-go@v5`, `actions/setup-node@v4`, `actions/upload-artifact@v4`, `actions/download-artifact@v4`, `docker/setup-qemu-action@v3`, `docker/setup-buildx-action@v3` and `docker/build-push-action@v6`. (src: .github/workflows/ci.yml:54) (src: .github/workflows/ci.yml:56) (src: .github/workflows/ci.yml:106) (src: .github/workflows/ci.yml:144) (src: .github/workflows/ci.yml:151) (src: .github/workflows/ci.yml:509) (src: .github/workflows/ci.yml:513) (src: .github/workflows/ci.yml:516)
7. The Go jobs take the toolchain version from `backend/go.mod` (`go-version-file`) with `backend/go.sum` as the cache key; the `formatting` job uses `go-version-file` without a cache key. The Node jobs use Node 24 and cache npm on `frontend/package-lock.json`. The comment on the Node version says 24 matches `backend/Dockerfile`. (src: .github/workflows/ci.yml:56) (src: .github/workflows/ci.yml:61) (src: .github/workflows/ci.yml:144) (src: .github/workflows/ci.yml:428)

### Frontend jobs and the artifact hand-off

8. `frontend-lint-test` (display name `Frontend (lint, test, e2e)`) runs `npm ci`, `npm run lint` (`eslint .`), `npm test` (`vitest run`), `npx playwright install --with-deps chromium webkit` and `npm run test:e2e` (`playwright test`, the whole Playwright suite; the step keeps the name "E2E (mobile layout — #296)"). The comment says the Playwright config builds the frontend and serves that production build. It has no `needs`. (src: .github/workflows/ci.yml:45) (src: .github/workflows/ci.yml:66) (src: .github/workflows/ci.yml:69) (src: .github/workflows/ci.yml:72) (src: .github/workflows/ci.yml:75) (src: .github/workflows/ci.yml:79) (src: frontend/package.json:9) (src: frontend/package.json:10) (src: frontend/package.json:12)
9. `frontend-build` (display name `Frontend (build)`) runs `npm ci` and `npm run build` (`tsc -b && vite build`, so it is also the type-check), then uploads `frontend/dist` as the artifact `frontend-dist` with `retention-days: 1` and `if-no-files-found: error`. It does not run Playwright. No job in any workflow runs `npm run test:e2e:csp`. (src: .github/workflows/ci.yml:82) (src: .github/workflows/ci.yml:103) (src: .github/workflows/ci.yml:105) (src: .github/workflows/ci.yml:110) (src: .github/workflows/ci.yml:111) (src: frontend/package.json:8)
10. The backend needs the built frontend because `internal/ui` embeds `dist` with `//go:embed dist`, and `go build ./...` fails without that directory. The `backend` job, each `server` leg and the `coverage` job each download `frontend-dist` into `backend/internal/ui/dist`. `site-openapi.yml`'s `verify` job needs no download because `internal/ui/dist/index.html` is tracked in git. (src: .github/workflows/ci.yml:10) (src: .github/workflows/ci.yml:150) (src: .github/workflows/ci.yml:271) (src: .github/workflows/ci.yml:348) (src: .github/workflows/site-openapi.yml:127)
11. `backend`, `server` and `coverage` each need only `frontend-build`. None of them needs `frontend-lint-test`, so a lint, unit-test or Playwright failure does not stop the backend jobs; the file's opening comment says this is the point of the split (#295). (src: .github/workflows/ci.yml:15) (src: .github/workflows/ci.yml:123) (src: .github/workflows/ci.yml:255) (src: .github/workflows/ci.yml:330)

### Backend jobs

12. The `backend` job (display name `Backend packages except internal/server`, timeout 45 minutes) runs these steps in order: checkout; "Fetch the release tags"; `setup-go`; download `frontend-dist`; `go mod download`; "Verify go.mod and go.sum are tidy"; `go build ./...`; `go vet ./...`; "Unit tests"; "Shard script self-test"; "Failure-output step self-test"; "Start test database"; "Integration tests, packages except internal/server (Postgres)"; "Show output of failing tests" (`if: failure()`); "Upload test results (JSON)" (`if: always()`). (src: .github/workflows/ci.yml:119) (src: .github/workflows/ci.yml:126) (src: .github/workflows/ci.yml:138) (src: .github/workflows/ci.yml:160) (src: .github/workflows/ci.yml:170) (src: .github/workflows/ci.yml:174) (src: .github/workflows/ci.yml:178) (src: .github/workflows/ci.yml:193) (src: .github/workflows/ci.yml:199) (src: .github/workflows/ci.yml:204) (src: .github/workflows/ci.yml:207) (src: .github/workflows/ci.yml:219) (src: .github/workflows/ci.yml:236)
13. The `backend` job fails when `go mod tidy` changes `go.mod` or `go.sum`: it runs `go mod tidy`, then `git diff --quiet -- go.mod go.sum`, and on a difference prints `::error::go.mod/go.sum are not tidy. Run 'go mod tidy' in backend/ and commit the result.`, shows the diff and exits 1. (src: .github/workflows/ci.yml:160) (src: .github/workflows/ci.yml:163) (src: .github/workflows/ci.yml:164) (src: .github/workflows/ci.yml:165)
14. The `backend` and `coverage` jobs run the step "Fetch the release tags", `git fetch --no-tags --depth=1 origin "+refs/tags/v*:refs/tags/v*"`, because `actions/checkout` fetches no tags and `TestVersion_MatchesTheLatestTag` needs them. Without a `vX.Y.Z` release tag that test skips with a message; a tag set that is ahead of the version constant fails it everywhere. The `server` legs do not fetch tags, and the version package is not in their shard. (src: .github/workflows/ci.yml:138) (src: .github/workflows/ci.yml:142) (src: .github/workflows/ci.yml:337) (src: .github/workflows/ci.yml:341) (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag) (test: backend/internal/version/version_test.go#TestLatestRelease)
15. The "Unit tests" step runs `go test ./...` over every package, `internal/server` included, in `backend/`, with no `TEST_DATABASE_URL` and without `-race`, and sets `TEST_DATABASE_OPTIONAL: "1"`. Database tests therefore skip (see rule 25), and what the step proves that no other step does is that the suite passes with no database configured. The comment says the race detector costs roughly 8 times on this suite, so the race run is left to the integration step. (src: .github/workflows/ci.yml:178) (src: .github/workflows/ci.yml:183) (src: .github/workflows/ci.yml:186) (src: .github/workflows/ci.yml:191)
16. The `backend` integration step starts `docker compose -f docker/docker-compose.test.yml up -d --wait`, sets `TEST_DATABASE_URL` to `postgres://helpdesk:helpdesk@127.0.0.1:5433/helpdesk_test?sslmode=disable`, and under `set -euo pipefail` runs `go test -race -timeout 20m -json` over `go list ./... | grep -v '/internal/server$'`, writing `test.json`. The pattern removes only the `internal/server` package itself, so its subpackages (for example `internal/server/notify`) run in this job. The comment says `-timeout 20m` replaces `go test`'s own limit of ten minutes a package. (src: .github/workflows/ci.yml:204) (src: .github/workflows/ci.yml:205) (src: .github/workflows/ci.yml:210) (src: .github/workflows/ci.yml:211) (src: .github/workflows/ci.yml:214) (src: .github/workflows/ci.yml:216) (src: .github/workflows/ci.yml:217)
17. The `server` job (display name `Backend server tests (${{ matrix.shard }})`, timeout 35 minutes) runs the `internal/server` package as three matrix legs, `shard: [parity, a, b]`, with `fail-fast: false`. Each leg is its own runner with its own Postgres, because shards that share one database deadlock on the seed inserts (SQLSTATE 40P01); the job comment gives this reason. Each leg runs `scripts/ci/server-shards.sh check`, starts the test database, and runs `go test -race -timeout 20m -json -run "$run_re" ./internal/server/` where `run_re` is the output of `../scripts/ci/server-shards.sh regex "$SHARD"`. (src: .github/workflows/ci.yml:245) (src: .github/workflows/ci.yml:253) (src: .github/workflows/ci.yml:256) (src: .github/workflows/ci.yml:258) (src: .github/workflows/ci.yml:281) (src: .github/workflows/ci.yml:284) (src: .github/workflows/ci.yml:287) (src: .github/workflows/ci.yml:295) (src: .github/workflows/ci.yml:296)
18. `scripts/ci/server-shards.sh` builds the test list with `go test -race -list '.*' ./internal/server/` in `backend/`, keeps the lines that start with `Test`, `Fuzz` or `Example`, and sorts them with `LC_ALL=C`. Every name that contains `Parity` or `RoutePolicy` goes to `parity`; the rest are dealt round-robin in sorted order, even positions to `a` and odd positions to `b`. `regex SHARD` prints the anchored pattern `^(name|name|...)$` for the shard and exits 1 when the shard has no tests, and 2 for an unknown shard name. The list is taken with `-race` so a test in a race-tagged file gets a shard. The script's comment gives the reason the parity tests stay together: the parity REST record is computed once per process. (src: scripts/ci/server-shards.sh#"go test -race -list '.*' ./internal/server/") (src: scripts/ci/server-shards.sh#"Fuzz|Example") (src: scripts/ci/server-shards.sh#"i % 2 == 0") (src: scripts/ci/server-shards.sh#"unknown shard") (src: scripts/ci/server-shards.sh#"has no tests") (src: scripts/ci/server-shards-test.sh#"a pattern is the even round-robin positions")
19. `server-shards.sh check` exits 1, printing a line that starts `server-shards: `, unless all of these hold: the list is not empty; every name is a plain identifier; no name is listed twice; every assignment line is `parity`, `a` or `b`, a tab and a name; every listed name is assigned exactly once; each shard's pattern selects exactly the tests assigned to it and the three patterns together select every test once; no shard is empty; and the `parity` shard is exactly the set of names matching `Parity|RoutePolicy`. On success it prints the counts. Run at `verified_at` it printed `2932 tests, parity=65 a=1434 b=1433`. Exit status 2 means wrong usage. (src: scripts/ci/server-shards.sh#"go test -list named no tests") (src: scripts/ci/server-shards.sh#"test names that are not plain identifiers") (src: scripts/ci/server-shards.sh#"does not name each test exactly once") (src: scripts/ci/server-shards.sh#"the parity shard is not exactly the tests matching") (src: scripts/ci/server-shards.sh#"every test in exactly one shard")
20. Both integration steps run with `-json` and write `test.json`; the step "Show output of failing tests" (`if: failure()`) runs `scripts/ci/show-failures.sh`, a `jq` program over it that prints `Failed or unfinished tests:` and the names, then the output lines of each failed package (a package with a package-level `fail` event) that do not belong to a test that passed or was skipped, then the build output. It exits 0 when `test.json` is absent (for example when the database never started). The `backend` job and the `server` job both call the script. The step "Upload test results (JSON)" (`if: always()`) uploads `test.json` as `go-test-json-backend`, `go-test-json-server-<shard>` or `go-test-json-coverage` with `retention-days: 14` and `if-no-files-found: warn`. (src: .github/workflows/ci.yml:219) (src: .github/workflows/ci.yml:225) (src: .github/workflows/ci.yml:226) (src: .github/workflows/ci.yml:236) (src: .github/workflows/ci.yml:240) (src: .github/workflows/ci.yml:242) (src: .github/workflows/ci.yml:243) (src: .github/workflows/ci.yml:298) (src: .github/workflows/ci.yml:305) (src: .github/workflows/ci.yml:319) (src: .github/workflows/ci.yml:386)
21. The `coverage` job (display name `Coverage report (advisory)`, timeout 30 minutes) is advisory: it has `continue-on-error: true` and nothing needs it. It starts the test database and runs `go test -timeout 20m -json -coverprofile=coverage.out ./...` without `-race`, with `TEST_DATABASE_URL` set and standard error discarded. When that command succeeds and `coverage.out` exists it appends the `go tool cover -func` total and the first 20 lines of `go tool cover -func=coverage.out | sort -t$'\t' -k3 -n` (the heading it writes says "least-covered packages"; `go tool cover -func` pads its columns with tabs, so for most lines tab field 3 is empty rather than the percentage, and the 20 lines are not ordered by percentage) to `$GITHUB_STEP_SUMMARY`; otherwise it appends `Coverage profile unavailable; skipping report.` and the step still passes. (src: .github/workflows/ci.yml:328) (src: .github/workflows/ci.yml:331) (src: .github/workflows/ci.yml:332) (src: .github/workflows/ci.yml:358) (src: .github/workflows/ci.yml:366) (src: .github/workflows/ci.yml:368) (src: .github/workflows/ci.yml:373) (src: .github/workflows/ci.yml:375) (src: .github/workflows/ci.yml:379)
22. The `backend-gate` job (display name `Backend (build, vet, test)`, timeout 5 minutes) needs `frontend-build`, `backend` and `server`, and runs under `if: always()` so that it reports a failure instead of being skipped. It copies each of the three results into an environment variable and, for each one that is not `success`, prints `::error::job <name> finished '<result>', not 'success'`; it exits 1 if any did. `coverage`, `frontend-lint-test`, `formatting` and `image` are not in its list. The check name `Backend (build, vet, test)` that the workflow says branch protection may name belongs to this job; the `backend` job has the different name `Backend packages except internal/server`. (src: .github/workflows/ci.yml:391) (src: .github/workflows/ci.yml:396) (src: .github/workflows/ci.yml:398) (src: .github/workflows/ci.yml:399) (src: .github/workflows/ci.yml:400) (src: .github/workflows/ci.yml:405) (src: .github/workflows/ci.yml:410) (src: .github/workflows/ci.yml:412)
23. The `formatting` job (display name `gofmt (changed files)`) checks only the Go files a change touches: it fetches full history (`fetch-depth: 0`), takes `origin/<base_ref>` as the base on a pull request and `github.event.before` on a push, lists `git diff --name-only --diff-filter=ACMR "$base"...HEAD -- '*.go'` minus `backend/internal/dbgen/`, and fails with `::error::These changed files are not gofmt-clean:` when `gofmt -l` names any. When the base cannot be resolved it prints `Cannot resolve base ref '<base>'; skipping.` and passes; with no changed Go files it passes. (src: .github/workflows/ci.yml:419) (src: .github/workflows/ci.yml:426) (src: .github/workflows/ci.yml:437) (src: .github/workflows/ci.yml:442) (src: .github/workflows/ci.yml:447) (src: .github/workflows/ci.yml:448) (src: .github/workflows/ci.yml:455) (src: .github/workflows/ci.yml:457)

### The test database and the database-optional rule

24. `docker/docker-compose.test.yml` (compose project `ghd-test`, one service `testdb`) runs `postgres:17-alpine` with `POSTGRES_DB=helpdesk_test`, `POSTGRES_USER=helpdesk`, `POSTGRES_PASSWORD=helpdesk` and `POSTGRES_INITDB_ARGS=--no-sync`, publishes container port 5432 on `127.0.0.1:${GHD_TEST_PORT:-5433}`, keeps `/var/lib/postgresql/data` on `tmpfs`, and starts `postgres` with `fsync=off`, `synchronous_commit=off`, `full_page_writes=off` and `max_connections=200`. Its health check is `pg_isready -U helpdesk -d helpdesk_test` every 1 second (timeout 3 seconds, 30 retries, 2-second start period), which is what `up -d --wait` waits for. It has no restart policy. CI does not set `GHD_TEST_PORT`, so the port is 5433. (src: docker/docker-compose.test.yml:21) (src: docker/docker-compose.test.yml:25) (src: docker/docker-compose.test.yml:27) (src: docker/docker-compose.test.yml:39) (src: docker/docker-compose.test.yml:43) (src: docker/docker-compose.test.yml:51) (src: docker/docker-compose.test.yml:59)
25. A database test asks `dbenv.URL(t)` for its URL. With `TEST_DATABASE_URL` set the test runs. With it empty, the test calls `t.Fatal` when the environment variable `CI` is exactly `true` and `TEST_DATABASE_OPTIONAL` is not exactly `1`; in every other case it skips with `TEST_DATABASE_URL not set — skipping integration test`. The fatal message says `Set TEST_DATABASE_URL, or TEST_DATABASE_OPTIONAL=1 for a job that runs without one on purpose.` The workflows do not set `CI`; the rule relies on the GitHub-hosted runner setting it (platform behaviour, not shown in this repository). (src: backend/internal/testutil/dbenv/dbenv.go#decide) (src: backend/internal/testutil/dbenv/dbenv.go#URL) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)
26. Two CI steps set `TEST_DATABASE_OPTIONAL: "1"` and run with no database on purpose: the `backend` job's "Unit tests" step and the `Spec tests` step of `site-openapi.yml`'s `verify` job. A step that is meant to have a database and loses its `TEST_DATABASE_URL` therefore fails its database tests instead of reporting `ok`. (src: .github/workflows/ci.yml:183) (src: .github/workflows/site-openapi.yml:145)
27. Every Go file under `backend/` outside the `dbenv` directory reads the database URL through `dbenv.URL`: a test walks the tree and fails on any line that matches `os.Getenv("TEST_DATABASE_URL")` or `os.LookupEnv("TEST_DATABASE_URL")`. (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL)

### The image jobs

28. The `image` job (display name from the matrix) runs on two runners: `ubuntu-latest` for `amd64` (name `Docker image (build + run)`, cache scope `buildkit`) and `ubuntu-24.04-arm` for `arm64` (name `Docker image, arm64 (build + run)`, cache scope `buildkit-arm64`), with `fail-fast: false`. The arm64 leg builds and runs the image natively, with no QEMU; the ClamAV Compose profile is amd64-only, so neither leg starts ClamAV. (src: .github/workflows/ci.yml:465) (src: .github/workflows/ci.yml:472) (src: .github/workflows/ci.yml:475) (src: .github/workflows/ci.yml:478) (src: .github/workflows/ci.yml:482) (src: .github/workflows/ci.yml:487)
29. The `image` job builds `backend/Dockerfile` with the context at the repository root, `push: false`, `load: true` and the tag `ghd:ci`. On the amd64 leg only (QEMU is set up only there), a second build-push step cross-builds `linux/amd64,linux/arm64` without loading. The comment says the Dockerfile asserts its own `GOARCH`, so a wrong-architecture binary fails the build. (src: .github/workflows/ci.yml:515) (src: .github/workflows/ci.yml:518) (src: .github/workflows/ci.yml:519) (src: .github/workflows/ci.yml:520) (src: .github/workflows/ci.yml:523) (src: .github/workflows/ci.yml:524) (src: .github/workflows/ci.yml:541) (src: .github/workflows/ci.yml:542) (src: .github/workflows/ci.yml:548) (src: backend/Dockerfile:90)
30. The step "Compose makes the attachments directory writable" runs `IMAGE=ghd:ci scripts/check-compose-attachments.sh`. The script reads the `attachments-init` service out of `docker compose config` and asserts that it runs as root, has `restart: no`, no network and no ports, drops `ALL` capabilities and adds back no more than `CHOWN` and `DAC_READ_SEARCH`, mounts only `/data/attachments`, uses the same image as `app`, mentions the owner `uid:gid` that `backend/Dockerfile` pins, and that `app` waits for it with `service_completed_successfully`. It then runs a control (a root-owned empty directory with no service, where the app user must fail to write) and runs that service's own entrypoint and command against named volumes in seven states: a root-owned empty directory, a missing directory, a root-owned directory holding files, a directory owned by another uid with mode 700, a symlink in the directory (its target must stay untouched), a directory already owned by the app user (nothing may change, not even `ctime`) and a second run on a fixed directory. (src: .github/workflows/ci.yml:555) (src: .github/workflows/ci.yml:556) (src: scripts/check-compose-attachments.sh#"attachments-init") (src: scripts/check-compose-attachments.sh#"service_completed_successfully") (src: scripts/check-compose-attachments.sh#"control: the bug, without the service")
31. The step "Start Postgres for the smoke test" runs `scripts/ci/start-smoke-postgres.sh ghd-ci`, which creates the network `ghd-ci` and starts `postgres:17-alpine` as `ghd-ci-db` with database, user and password all `helpdesk`. It then runs `SELECT 1` through `psql` up to 90 times, one second apart, and passes only after three successes in a row; a failure resets the streak. After 90 tries without a streak of three it prints `::error::postgres never became reliably ready`, shows the container log and exits 1. The script's comment says `pg_isready` alone is not enough because it answers for the temporary server that `initdb` runs. (src: .github/workflows/ci.yml:562) (src: .github/workflows/ci.yml:565) (src: .github/workflows/ci.yml:566) (src: .github/workflows/ci.yml:570) (src: .github/workflows/ci.yml:580) (src: .github/workflows/ci.yml:583) (src: .github/workflows/ci.yml:588) (src: .github/workflows/ci.yml:593)
32. The step "Run the image and smoke-test it" starts `ghd:ci` as `ghd-ci-app` on the network with `-p 8088:8080` and the variables `DATABASE_URL` (the `ghd-ci-db` database, `sslmode=disable`), `BASE_URL=http://localhost:8088`, `SESSION_SECRET` and `JWT_SECRET` (fixed throwaway values of at least 32 characters). It polls `http://127.0.0.1:8088/health` up to 60 times, one second apart, and fails with the container log if the container stops first or `/health` never answers. Then `GET /health`, `/api/v1/site` and `/` must each answer 200, and `GET /mcp/sse` and `/mcp` must each answer 401 with no credential. (src: .github/workflows/ci.yml:598) (src: .github/workflows/ci.yml:602) (src: .github/workflows/ci.yml:603) (src: .github/workflows/ci.yml:605) (src: .github/workflows/ci.yml:606) (src: .github/workflows/ci.yml:610) (src: .github/workflows/ci.yml:637) (src: .github/workflows/ci.yml:644) (src: .github/workflows/ci.yml:647)
33. The same step sends requests with an `Origin` header against the container's `BASE_URL`. A foreign origin (`https://evil.example`) must get 403 on `/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message` and `/api/v1/site`. The origin `http://localhost:8088` must get 401 (it reaches authentication) on `/mcp`, `/mcp/sse` and `/mcp/message`; the own-origin request is not sent to `/mcp/` or `/api/v1/site`. The comment says Go tests build their own `Config`, so this is the only place the shipped binary's `BASE_URL` meets the check. (src: .github/workflows/ci.yml:649) (src: .github/workflows/ci.yml:656) (src: .github/workflows/ci.yml:665) (src: .github/workflows/ci.yml:666) (src: .github/workflows/ci.yml:667) (src: .github/workflows/ci.yml:670) (src: .github/workflows/ci.yml:671) (src: .github/workflows/ci.yml:672) (src: .github/workflows/ci.yml:673) (src: .github/workflows/ci.yml:676)
34. The embedded SPA must be the built one: the step fetches `/` to a file, fails when it contains `Frontend not built` (the placeholder), and fails when it has no `<div id="root"` mount point. It fetches to a file first because a pipe from `curl` into `grep` passes when `curl` fails. (src: .github/workflows/ci.yml:678) (src: .github/workflows/ci.yml:684) (src: .github/workflows/ci.yml:689) (src: .github/workflows/ci.yml:693)
35. The step "Reject a short SESSION_SECRET" runs `ghd:ci` once in the foreground with `SESSION_SECRET=too-short` and passes only when the output contains `SESSION_SECRET must be at least 32 characters` and a `"level":"ERROR"` log line. The comment says the likeliest upgrade failure is an old example value of 24 characters. (src: .github/workflows/ci.yml:700) (src: .github/workflows/ci.yml:703) (src: .github/workflows/ci.yml:709) (src: .github/workflows/ci.yml:713) (src: .github/workflows/ci.yml:717) (src: backend/internal/atrest/atrest.go#ErrSecretTooShort)
36. The step "Exercise the running container for 30 seconds" drives the shipped image end to end: `POST /api/v1/setup` with a fixed CI admin address and password must answer a body containing `"role":"admin"`; `GET /api/v1/setup/status` must answer 200 with `"needed":false`; `POST /api/v1/auth/local/login` must answer 200 (the step keeps the session cookie); `POST /api/v1/admin/categories` creates a category and `POST /api/v1/tickets` a ticket (the step needs an `id` and a `tracking_number` back); `GET /api/v1/tickets/{id}` must contain the subject; `GET /api/v1/admin/security-warnings` must contain `insecure_secrets`. It then loops 30 times, one second apart, requiring the container to be `running`, `/health` 200, `/api/v1/tickets` 401, `/mcp/sse` 401 and `/mcp` 401, and finishes with an authenticated `GET /api/v1/me`. (src: .github/workflows/ci.yml:729) (src: .github/workflows/ci.yml:740) (src: .github/workflows/ci.yml:746) (src: .github/workflows/ci.yml:751) (src: .github/workflows/ci.yml:758) (src: .github/workflows/ci.yml:763) (src: .github/workflows/ci.yml:773) (src: .github/workflows/ci.yml:779) (src: .github/workflows/ci.yml:783) (src: .github/workflows/ci.yml:797)
37. The step "Warn when running on the example env file" starts a second container, `ghd-ci-example`, on the same database with `BASE_URL=http://localhost:8099` and `SESSION_SECRET` read from `docker/.env`. When `docker/.env` is absent the step emits a `::warning::` and copies `docker/.env.example` to `docker/.env` first. After 10 seconds the container must be `running` and its log must contain `INSECURE CONFIGURATION` and a `"level":"ERROR"` line: the example secret is 47 characters, so it clears the 32-character minimum, and the application starts but says it is insecure. (src: .github/workflows/ci.yml:805) (src: .github/workflows/ci.yml:809) (src: .github/workflows/ci.yml:814) (src: .github/workflows/ci.yml:819) (src: .github/workflows/ci.yml:825) (src: .github/workflows/ci.yml:829) (src: .github/workflows/ci.yml:833) (src: backend/cmd/server/main.go#run)
38. The step "Container logs" (`if: always()`) prints the last 40 lines of `ghd-ci-app`'s log; the step "Tear down" (`if: always()`) removes `ghd-ci-app`, `ghd-ci-db` and `ghd-ci-example` and the network `ghd-ci`. (src: .github/workflows/ci.yml:839) (src: .github/workflows/ci.yml:841) (src: .github/workflows/ci.yml:843) (src: .github/workflows/ci.yml:846)

### The other workflows

39. `pr-test-guard.yml` (job `guard`, display name `Tests accompany code changes`) checks out with full history, runs `./scripts/check-test-coverage-test.sh` first ("Check the guard itself"), then resolves `origin/<base_ref>` (error `Cannot resolve base ref` and exit 1 when it cannot) and runs `scripts/check-test-coverage.sh "$base" HEAD`. (src: .github/workflows/pr-test-guard.yml:39) (src: .github/workflows/pr-test-guard.yml:46) (src: .github/workflows/pr-test-guard.yml:50) (src: .github/workflows/pr-test-guard.yml:51) (src: .github/workflows/pr-test-guard.yml:56) (src: .github/workflows/pr-test-guard.yml:60)
40. The guard script compares `base...head` (three dots) over `*.go`, `*.ts` and `*.tsx`, ignores test files, deleted files, files that only lose lines and files whose change disappears under `git diff -w`, and ignores ten exempt path patterns: `backend/internal/dbgen/`, `backend/internal/testutil/`, `backend/internal/ui/`, `backend/internal/version/`, `backend/cmd/`, `frontend/src/api/types.ts`, `frontend/src/main.tsx`, `frontend/src/vite-env.d.ts`, `frontend/src/routeTree.gen.ts` and `tools/handbookcheck/testdata/`. (src: scripts/check-test-coverage.sh#"EXEMPT_PATHS") (src: scripts/check-test-coverage.sh#"is_whitespace_only") (src: scripts/check-test-coverage.sh#"added_lines") (src: scripts/check-test-coverage.sh#"--diff-filter=ACMR")
41. The guard blocks (exit 1, one `::error` annotation per finding) in two cases: a changed Go package that has no test file at all (the test files may also sit in `backend/internal/database` for a `backend/internal/database/<name>store` package), and a new source file, Go or TypeScript, in a package that has tests, when it has no sibling test file and the change touches no test file in the package, unless the package only redistributes declarations it already had. It warns and does not block when a TypeScript directory has no tests at all, and when a modified file's package has no changed test. It exits 2 for a bad ref or outside a git repository. The full rule set is in [[test-guards]]. (src: scripts/check-test-coverage.sh#"has no test files at all") (src: scripts/check-test-coverage.sh#"New file with no tests") (src: scripts/check-test-coverage.sh#"Modified without any test change") (src: scripts/check-test-coverage.sh#"needs_test_to_exist") (src: scripts/check-test-coverage.sh#"pkg_is_pure_reorganisation") (src: scripts/check-test-coverage.sh#"cannot resolve ref")
42. The guard script uses `mapfile` and `declare -A`, so it needs bash 4 or newer. On macOS's bash 3.2 its self-test reports `a package without tests went unreported in 50 of 50 runs`, because `mapfile` is missing (observed when this note was verified; the Ubuntu runner has a newer bash). (src: scripts/check-test-coverage.sh#"mapfile -t changed") (src: scripts/check-test-coverage-test.sh#"a package without tests went unreported")
43. `handbook.yml` (job `handbook`, display name `Handbook (links, citations, inventory, coverage)`) runs on every pull request, not only those that touch the handbook, because a code change is what makes a note stale. It checks out with `fetch-depth: 0` and `persist-credentials: false`, takes the Go version from `tools/handbookcheck/go.mod`, runs `go vet ./...` and `go test ./...` in `tools/handbookcheck`, then `go run . -root ../../docs/handbook -repo ../.. -base "origin/$BASE_REF" -changed-from "origin/$BASE_REF" -summary "$GITHUB_STEP_SUMMARY" -errors structural,coverage`. Structural and coverage findings fail the job; the comment says staleness and the pull request prompt are warnings. (src: .github/workflows/handbook.yml:3) (src: .github/workflows/handbook.yml:24) (src: .github/workflows/handbook.yml:34) (src: .github/workflows/handbook.yml:35) (src: .github/workflows/handbook.yml:39) (src: .github/workflows/handbook.yml:41) (src: .github/workflows/handbook.yml:47) (src: .github/workflows/handbook.yml:51)
44. `release.yml` (job `publish`) runs on pushes to branches matching `v[0-9]*-beta` and to tags matching `v*`, never on a pull request, and does not wait for `ci.yml`: it has no `workflow_run` trigger and its one job has no `needs`. In order: the tag-logic self-test (`scripts/image-tags-test.sh`), on a tag a check that `ci.yml` has a successful push run for the commit and a check that the tag equals the version in `version.go` (both (in `release.yml`, added after this note's `verified_at`)), on a tag a check that the placeholder advisory identifier (`GHSA-` immediately followed by `TODO`) is absent from `docs` and `SECURITY.md`, the tag list from `scripts/image-tags.sh`, QEMU and Buildx, a single-architecture smoke build tagged `ghd:release-smoke`, Postgres with the same three-in-a-row readiness wait, a smoke start that needs only `/health` to answer, the registry login (the last step before publishing, so a failure above uses no credential), the multi-architecture build and push of `linux/amd64,linux/arm64`, and a report of what was published. The tag rules and the publish are in [[release-process]]. (src: .github/workflows/release.yml:15) (src: .github/workflows/release.yml:25) (src: .github/workflows/release.yml:41) (src: .github/workflows/release.yml:46) (src: .github/workflows/release.yml:54) (src: .github/workflows/release.yml:75) (src: .github/workflows/release.yml:86) (src: .github/workflows/release.yml:114) (src: .github/workflows/release.yml:145) (src: .github/workflows/release.yml:152) (src: .github/workflows/release.yml:163)
45. `site-openapi.yml` runs on pushes to `main` and to `v[0-9]*-beta` branches that touch `docs/api/openapi.yaml` or the workflow file, on tags `v[0-9]*` except `v*-*`, and by hand (`workflow_dispatch`); the comment says a tag push ignores the `paths` filter. Its `gate` job reads the repository variables `SITE_OPENAPI_SOURCE` and `SITE_OPENAPI_BRANCH`, skips with a notice when either is unset, publishes a branch push only from the source branch, and publishes a tag only when it is `v<line>.<n>` for the release line of the source branch with its commit on that branch. The `verify` job runs `go test -count=1 -run 'TestOpenAPISpec|TestDiffRoutes|TestCallerSentence' ./internal/server`; the `publish` job needs `gate` and `verify`. It never runs on a pull request. (src: .github/workflows/site-openapi.yml:43) (src: .github/workflows/site-openapi.yml:71) (src: .github/workflows/site-openapi.yml:92) (src: .github/workflows/site-openapi.yml:130) (src: .github/workflows/site-openapi.yml:146) (src: .github/workflows/site-openapi.yml:148) (test: backend/internal/server/openapi_spec_test.go#TestDiffRoutes) (test: backend/internal/server/openapi_spec_test.go#TestCallerSentence)
46. `dependencies.yml` (jobs `go` and `npm`) looks the shipped dependencies up in the public advisory databases: `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...` in `backend/`, and `npm audit --omit=dev` in `frontend/`. It runs on pushes to `main`, `v[0-9]*-beta` and `release/**`, and on a pull request only when `backend/go.mod`, `backend/go.sum`, `frontend/package.json`, `frontend/package-lock.json` or the workflow file changes. It grants `contents: read`. It is not part of `ci.yml`, so an advisory published after a commit does not fail that commit's `ci.yml` run, which a release waits for; red here means update a dependency. (in `.github/workflows/dependencies.yml`, added after this note's `verified_at`) (src: backend/go.mod#"module ") (src: frontend/package.json#"dependencies")

## Edge cases

1. A direct push to `v1.3.0-beta` runs `ci.yml` and `release.yml` at the same time. The release workflow builds and smoke-tests its own image and does not wait for the CI run. `pr-test-guard.yml` and `handbook.yml` do not run, because they have no push trigger. (src: .github/workflows/ci.yml:32) (src: .github/workflows/release.yml:19) (src: .github/workflows/pr-test-guard.yml:27)

> [!question] No test pins this.

2. `frontend-build` fails: `backend`, `server` and `coverage` are skipped because each needs it, and `backend-gate` still runs under `if: always()` and fails on `frontend-build`. A failure in `frontend-lint-test` skips none of them. (src: .github/workflows/ci.yml:123) (src: .github/workflows/ci.yml:255) (src: .github/workflows/ci.yml:330) (src: .github/workflows/ci.yml:399)

> [!question] No test pins this.

3. The test database does not start in the `backend` job: "Start test database" fails, the integration step does not run, no `test.json` exists, and "Show output of failing tests" exits 0 and prints nothing. "Upload test results (JSON)" still runs and only warns about the missing file. (src: scripts/ci/show-failures-test.sh#"without test.json the step exits 0 and prints nothing")
4. One `server` leg fails: the other two legs still run (`fail-fast: false`), and `backend-gate` fails because `needs.server.result` is not `success`. (src: .github/workflows/ci.yml:258) (src: .github/workflows/ci.yml:407)

> [!question] No test pins this.

5. A new top-level test in `internal/server` is assigned to a shard by the next run with no edit to any file: the list comes from `go test -list` each time. A test that the split would lose, a test assigned twice, a pinned test moved out of `parity`, an unknown shard label, a test listed twice and an empty list each make `check` exit 1. (src: scripts/ci/server-shards-test.sh#"a test dropped from the assignment") (src: scripts/ci/server-shards-test.sh#"a test assigned to two shards") (src: scripts/ci/server-shards-test.sh#"a pinned test moved out of parity") (src: scripts/ci/server-shards-test.sh#"an empty list is refused with its message")
6. The `jq` step reports a failure with its output and none of the passing tests' output, for each of seven recorded `go test -race -json` streams: an early failure, a failing subtest, a panic, a data race, a build error (the compiler message, since no test ran), a hang that hits the timeout, and a `TestMain` that cannot start. (src: scripts/ci/show-failures-test.sh#"expect early") (src: scripts/ci/show-failures-test.sh#"expect subtest") (src: scripts/ci/show-failures-test.sh#"expect panic") (src: scripts/ci/show-failures-test.sh#"expect race") (src: scripts/ci/show-failures-test.sh#"expect builderr") (src: scripts/ci/show-failures-test.sh#"expect hang") (src: scripts/ci/show-failures-test.sh#"expect testmain")
7. A database test runs where `TEST_DATABASE_URL` is empty and `CI` is `true`: it fails unless `TEST_DATABASE_OPTIONAL` is exactly `1`; `TEST_DATABASE_OPTIONAL=0` still fails; with `CI` unset or `false` it skips. (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)
8. A checkout with no `vX.Y.Z` release tag runs `TestVersion_MatchesTheLatestTag` and skips it with `no release tags in this checkout: fetch them (git fetch --tags) to run this check`. A prerelease tag such as `v1.3.0-rc.1` never decides the comparison. (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag) (test: backend/internal/version/version_test.go#TestLatestRelease)
9. The `formatting` job cannot resolve its base (for example a push whose `github.event.before` is not in the clone): it passes with `Cannot resolve base ref '<base>'; skipping.` and checks nothing. (src: .github/workflows/ci.yml:442)

> [!question] No test pins this.

10. A pull request changes a Go package that has no test file at all: `pr-test-guard.yml` fails with `'<package>' has no test files at all, and this change modifies it.` A package that has tests but whose directory listing is far larger than a pipe buffer is never reported as untested (the race fixed in #478), and an untested one is still reported. (src: scripts/check-test-coverage-test.sh#"a package with tests is never reported as having none")

## Flows

The workflows that a pull request starts, and the ones a push starts, at `verified_at`:

| Workflow | Pull request | Push | Other |
|---|---|---|---|
| `ci.yml` | yes, every pull request | `main`, `development`, `v[0-9]*-beta`, `release/**` | none |
| `pr-test-guard.yml` | yes | no | none |
| `handbook.yml` | yes | no | none |
| `release.yml` | no | branches `v[0-9]*-beta`, tags `v*` | none |
| `dependencies.yml` | yes, when a dependency file changes | `main`, `v[0-9]*-beta`, `release/**` | none |
| `site-openapi.yml` | no | `main` and `v[0-9]*-beta` (with the path filter), tags `v[0-9]*` except `v*-*` | `workflow_dispatch` |

(src: .github/workflows/ci.yml:27) (src: .github/workflows/pr-test-guard.yml:27) (src: .github/workflows/handbook.yml:12) (src: .github/workflows/release.yml:15) (src: .github/workflows/site-openapi.yml:43)

```mermaid
flowchart LR
    FB["frontend-build"] --> BE["backend: build, vet, unit, integration (not internal/server)"]
    FB --> SV["server: parity, a, b"]
    FB --> CV["coverage (advisory)"]
    BE --> G["backend-gate: Backend (build, vet, test)"]
    SV --> G
    FB --> G
    FL["frontend-lint-test (no needs)"]
    FM["formatting (no needs)"]
    IM["image, amd64 and arm64 (no needs)"]
```

The `needs` edges of `ci.yml` at `verified_at`. `frontend-lint-test`, `formatting` and `image` have no `needs`, so they start with the workflow. The gate reads the results of `frontend-build`, `backend` and `server`. (src: .github/workflows/ci.yml:123) (src: .github/workflows/ci.yml:255) (src: .github/workflows/ci.yml:330) (src: .github/workflows/ci.yml:398)

```mermaid
flowchart TB
    A["QEMU (amd64 leg only)"] --> B["Buildx"]
    B --> C["Build ghd:ci, load"]
    C --> D["Cross-build amd64 + arm64 (amd64 leg only)"]
    D --> E["check-compose-attachments.sh"]
    E --> F["Start Postgres, wait 3 good queries"]
    F --> G["Run image, check status codes, Origin, SPA"]
    G --> H["Short SESSION_SECRET is refused"]
    H --> I["Exercise 30 s: setup, login, write, read"]
    I --> J["Example env file: starts, logs INSECURE CONFIGURATION"]
    J --> K["Container logs, Tear down (always)"]
```

The steps of the `image` job in file order; a failing step stops the ones after it, except the two `if: always()` steps. (src: .github/workflows/ci.yml:509) (src: .github/workflows/ci.yml:515) (src: .github/workflows/ci.yml:541) (src: .github/workflows/ci.yml:555) (src: .github/workflows/ci.yml:562) (src: .github/workflows/ci.yml:598) (src: .github/workflows/ci.yml:703) (src: .github/workflows/ci.yml:729) (src: .github/workflows/ci.yml:805) (src: .github/workflows/ci.yml:839) (src: .github/workflows/ci.yml:843)

## Interfaces

### REST

Not applicable. The image job calls the running application's routes as a client (rule 32 and rule 36) and defines none.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

Variables the workflows and scripts read or set. The application's own variables are in [[env-vars]].

| Name | Set or read by | Value or meaning |
|---|---|---|
| `TEST_DATABASE_URL` | `backend` integration step, each `server` leg, `coverage` | `postgres://helpdesk:helpdesk@127.0.0.1:5433/helpdesk_test?sslmode=disable`, fixed in the workflow. (src: .github/workflows/ci.yml:210) (src: .github/workflows/ci.yml:290) (src: .github/workflows/ci.yml:366) |
| `TEST_DATABASE_OPTIONAL` | "Unit tests" step; `site-openapi.yml` "Spec tests" | `"1"`: this step runs with no database on purpose (rules 25 and 26). (src: .github/workflows/ci.yml:183) (src: .github/workflows/site-openapi.yml:145) |
| `CI` | read by `dbenv`; set by the GitHub runner | `true` makes a database test with no URL fail unless `TEST_DATABASE_OPTIONAL=1`. (src: backend/internal/testutil/dbenv/dbenv.go#decide) |
| `SHARD` | each `server` leg | `${{ matrix.shard }}`: `parity`, `a` or `b`. (src: .github/workflows/ci.yml:291) |
| `GHD_TEST_PORT` | `docker/docker-compose.test.yml` | Host port of the test database; default 5433; CI leaves it unset. (src: docker/docker-compose.test.yml:39) |
| `IMAGE` | `scripts/check-compose-attachments.sh` | The image to test; the job passes `ghd:ci`; unset builds `backend/Dockerfile`. (src: .github/workflows/ci.yml:556) (src: scripts/check-compose-attachments.sh#"IMAGE=ghd-check-compose:local") |
| `DATABASE_URL`, `BASE_URL`, `SESSION_SECRET`, `JWT_SECRET` | image smoke test and release smoke test | Fixed throwaway values in the workflow; see [[env-vars]]. (src: .github/workflows/ci.yml:603) (src: .github/workflows/release.yml:118) |
| `DATABASE_URL`, `BASE_URL`, `SESSION_SECRET` | example-env step | `DATABASE_URL` and `BASE_URL` are fixed values in the step; `SESSION_SECRET` is read from `docker/.env`, which the step copies from `docker/.env.example` when absent. The step sets no `JWT_SECRET`. (src: .github/workflows/ci.yml:809) (src: .github/workflows/ci.yml:811) (src: .github/workflows/ci.yml:815) (src: .github/workflows/ci.yml:816) (src: .github/workflows/ci.yml:817) |
| `SITE_OPENAPI_SOURCE`, `SITE_OPENAPI_BRANCH` | `site-openapi.yml` (repository variables) | Which code branch feeds which site branch; both must be set. (src: .github/workflows/site-openapi.yml:76) (src: .github/workflows/site-openapi.yml:77) |
| `BASE_REF` | `handbook.yml` | `${{ github.base_ref }}`. (src: .github/workflows/handbook.yml:27) |

## Events and audit

Not applicable.

## Security notes

- Pull requests run with read-only permissions and no secrets, so contributor code cannot use a credential. (src: .github/workflows/ci.yml:5) (src: .github/workflows/ci.yml:33)
- The `release.yml` workflow holds `packages: write`, runs only on refs a maintainer pushes, and logs in to the registry as its last step before publishing. The `site-openapi.yml` `publish` job holds `contents: write` and runs only after `gate` and `verify`. (src: .github/workflows/release.yml:29) (src: .github/workflows/release.yml:145) (src: .github/workflows/site-openapi.yml:152)
- The image job proves that an instance started on the example env file says so at ERROR (`INSECURE CONFIGURATION`), and that a `SESSION_SECRET` under 32 characters stops the start. The secrets in the smoke tests are throwaway literals in the workflow files. (src: .github/workflows/ci.yml:713) (src: .github/workflows/ci.yml:829)

## Tests that pin it

The workflows are checked by scripts and by a few Go tests, not by tests of the YAML:

- `scripts/ci/server-shards-test.sh`: run by the `backend` job against a fixture list; it includes the cases where the split must refuse a dropped or duplicated test and a pinned test moved out of `parity`. (src: .github/workflows/ci.yml:193) (src: .github/workflows/ci.yml:197) (src: scripts/ci/server-shards-test.sh#"a test assigned to two shards")
- `scripts/ci/show-failures-test.sh`: run by the `backend` job against seven recorded test streams, and with no argument from a directory with and without `test.json`; it runs `scripts/ci/show-failures.sh` and does not read the workflow, so nothing checks that the two show steps call it. (src: .github/workflows/ci.yml:199) (src: .github/workflows/ci.yml:202)
- `scripts/check-test-coverage-test.sh`: run by `pr-test-guard.yml` before the guard; it builds a package with a listing larger than a pipe buffer and runs the guard 50 times. (src: .github/workflows/pr-test-guard.yml:51) (src: scripts/check-test-coverage-test.sh#"64 KiB pipe buffer")
- `scripts/check-compose-attachments.sh`: run by the `image` job. (src: .github/workflows/ci.yml:556)
- `scripts/image-tags-test.sh`: run by `release.yml`. See [[release-process]]. (src: .github/workflows/release.yml:42)
- Go: `TestDecide` and `TestOnlyDbenvReadsTheDatabaseURL` pin the skip-or-fail rule; `TestVersion_MatchesTheLatestTag` and `TestLatestRelease` pin the release-tag check that the tag fetch exists for. (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL) (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag) (test: backend/internal/version/version_test.go#TestLatestRelease)
- The spec tests that `site-openapi.yml` runs: `TestOpenAPISpec_*`, `TestDiffRoutes` and `TestCallerSentence`. See [[website-and-openapi-sync]].
- `tools/handbookcheck`'s own tests, run by `handbook.yml` before the checker. (src: .github/workflows/handbook.yml:41)

## Rebuild checklist

- [x] C1 Not applicable.
- [x] C2 Not applicable.
- [x] C3 Not applicable.
- [x] C4 The variables a workflow reads or sets are in the Configuration table; the application's own variables are in [[env-vars]].
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Not applicable.
- [x] C7 Not applicable.
- [x] C8 Tests and scripts named.
- [x] C9 Not applicable.
- [x] C10 Open questions listed.
- [x] C11 Each job's steps are stated.
- [x] Feature-specific: the six workflow files and their triggers; the eight jobs of `ci.yml`; the shard split and its `check`; the image smoke test; the database-optional rule; the guard and its self-test; the artifact hand-off. A rebuild passes when a pull request that breaks a test, a format, a shard assignment, `go.mod` tidiness or the image start turns the matching job red, and a clean one turns every job green.

## Open questions

- Which checks branch protection requires on `v1.3.0-beta` is not in the repository, so this note does not say. At `verified_at`, `frontend-lint-test`, `formatting`, `image`, `guard` and `handbook` are not in `backend-gate`'s list. The owner can say which of them are required.

> [!question] The comment above the `server` job (`.github/workflows/ci.yml`, lines 245 to 251) reads: "internal/server is about 2,400 top-level tests. Under -race it took 425 to 1,015 s on one runner, against a 20 m limit, so it is split three ways by scripts/ci/server-shards.sh: the parity matrix on its own, and the rest in two halves. Each leg is its own runner with its own Postgres, which matters: shards that share one database deadlock on the seed inserts (SQLSTATE 40P01). Every leg starts with `check`, so a test that the split would lose fails the job before any test runs." At `verified_at`, `scripts/ci/server-shards.sh check` prints "server-shards: 2932 tests, parity=65 a=1434 b=1433; every test in exactly one shard".

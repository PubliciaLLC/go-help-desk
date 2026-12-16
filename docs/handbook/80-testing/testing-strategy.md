---
title: Testing strategy
type: note
area: testing
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/testutil/**
  - backend/internal/server/security_headers_worker_test.go
  - backend/internal/version/version_test.go
  - docker/docker-compose.test.yml
  - scripts/test-db.sh
  - scripts/check-test-coverage.sh
  - scripts/ci/server-shards.sh
  - .github/workflows/ci.yml
  - .github/workflows/pr-test-guard.yml
  - frontend/package.json
  - frontend/vite.config.ts
  - frontend/playwright.config.ts
  - frontend/playwright.csp.config.ts
  - frontend/scripts/csp-server.mjs
  - frontend/src/test/**
  - frontend/e2e/**
  - frontend/e2e-csp/**
design_sections:
  - "9. Tests"
  - Tests that define done
  - The capability table and the parity matrix (1.3.0)
migrations: []
openapi_tags: []
aliases: [test strategy, test pyramid]
---
# Testing strategy

The project has four kinds of automated test and a set of guards. Go unit tests need no
database. Go integration tests run against a real PostgreSQL 17 database. Without one, such a test
skips, except that it fails when the variable `CI` is `true`, unless the step says it has no
database on purpose. Frontend unit tests run Vitest in jsdom. Browser tests run Playwright against the
production build with the backend mocked. The guards check that changed code arrives with tests,
that the three-way split of the server tests loses none, that the parity golden files still match
the capability table, and that the frontend keeps its colour and markup rules. This note sets out
the layers, how each one runs on a developer machine and in CI, and the rules that hold across
them. Each layer has its own note.

**Spec:** `DESIGN.md`, sections "9. Tests", "Tests that define done" and "The capability table and the parity matrix (1.3.0)". The first opens with "Test-first, as CLAUDE.md requires." and then lists the tests of one feature; the other two list the tests of the features they name. None of them describes the layers, so this note maps the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the layers, their runners and their CI jobs; the test-first rule; what is mocked and what is not; the test database and the rule that decides skip or fail; the guards that run on pull requests, as a list.
Out: the database harness ([[backend-integration-tests]]); the parity matrix ([[parity-harness]]); the guard scripts, the gofmt job and the shard check ([[test-guards]]); Vitest conventions ([[frontend-unit-tests]]); Playwright and the CSP suite ([[end-to-end-and-csp-tests]]). The CI jobs as a whole, including the Docker image job, are in [[ci-pipelines]].

See also [[pkg-attempt]] for the attempt package that holds the counted-attempt outcome type.

## Concepts

- Integration test: a Go test that runs against Postgres. See [[glossary#Parity matrix]] for the largest one.
- Golden file: a checked-in record of what the server answers, compared on every run. See [[glossary#Golden file]].
- Persona: a column of the capability table that a caller is read as. See [[glossary#Persona]] and [[capability-table]].
- Guard: a test or script that fails a change for a reason other than a failing assertion, for example a package with no tests. [[test-guards]] describes eight.
- Optional database: a CI step that runs database tests with no database on purpose and says so with `TEST_DATABASE_OPTIONAL=1`.
- Shard: one third of the `internal/server` tests, run as one leg of the `server` job. See [[ci-pipelines]].

## Data

The tests own no application table. The one table the test tooling creates is `testutil_migration_checksums` (`version BIGINT PRIMARY KEY`, `file TEXT NOT NULL`, `sha256 TEXT NOT NULL`), created with `CREATE TABLE IF NOT EXISTS` inside the test database by the Go suite, not by a migration. It is described in [[backend-integration-tests]]. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify)

A test that writes through `testutil.TxQueries` or `testutil.TxQueriesTx` writes inside a transaction that the test rolls back. A test that opens `testutil.NewIsolatedDB` writes into a database of its own that its closer drops. A test that opens `testutil.NewDB` and writes through the pool, with neither, commits into the shared test database and nothing removes the rows. (src: backend/internal/testutil/testdb.go#TxQueriesTx) (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB)

## Rules

### The layers

| Layer | Runner | Needs a database | Command | Where it runs in CI |
|---|---|---|---|---|
| Go unit tests | `go test` | no: a database test skips (outside CI) | `cd backend && go test ./...` with no `TEST_DATABASE_URL` | `backend` job, step "Unit tests" |
| Go integration tests | `go test` | yes: PostgreSQL 17 from `docker/docker-compose.test.yml` | `./scripts/test-db.sh test` | `backend` job (every package except `internal/server`), three `server` legs, advisory `coverage` job |
| Frontend unit tests | Vitest 5, jsdom | no | `cd frontend && npm test` | `frontend-lint-test` job |
| Browser tests | Playwright, Chromium and WebKit, against `vite preview` of a production build | no: every backend call is mocked | `cd frontend && npm run test:e2e` | `frontend-lint-test` job |
| CSP browser tests | Playwright, Chromium, against `frontend/scripts/csp-server.mjs` serving `dist` | no | `cd frontend && npm run test:e2e:csp` | not run by any workflow |

(src: .github/workflows/ci.yml:191) (src: .github/workflows/ci.yml:217) (src: .github/workflows/ci.yml:296) (src: .github/workflows/ci.yml:72) (src: .github/workflows/ci.yml:80) (src: frontend/package.json:10) (src: frontend/package.json:12) (src: frontend/package.json:14) (src: scripts/test-db.sh#"start it, run the suite, leave it running") (src: frontend/playwright.csp.config.ts#"node scripts/csp-server.mjs dist 5199")

### The rule across layers

1. Tests are written first. DESIGN says so in its test section, which defers to CLAUDE.md for the rule. (spec: DESIGN.md, section "9. Tests")
2. The pull request guard runs on every pull request (`pr-test-guard.yml`, job `Tests accompany code changes`). For Go it blocks a change to a file in a package that has no test file at all, and a new Go file in a package that has tests when neither a sibling test exists nor a test in the package changed (a pure reorganisation is exempt). For TypeScript it blocks only that second case and warns in the first. It checks that a test plausibly exists, not that the test asserts anything. Ten path patterns are exempt, among them `backend/internal/testutil/` and `backend/cmd/`. (src: .github/workflows/pr-test-guard.yml:60) See [[test-guards]] for the full rule set.
3. The Go tests run with `go test`'s own limit of 10 minutes a package where CI does not set one. The `backend` job's race run and each `server` leg set `-timeout 20m`, and the coverage run sets it too. The workflow comment says: "-timeout 20m: go test's own limit is 10 minutes a package." The unit step sets none. (src: .github/workflows/ci.yml:211) (src: .github/workflows/ci.yml:217) (src: .github/workflows/ci.yml:296) (src: .github/workflows/ci.yml:368)

### How a database test finds its database

4. A Go database test asks `dbenv.URL(t)` for `TEST_DATABASE_URL`. A non-empty value runs the test. With no value, the test fails (`t.Fatal`) when the variable `CI` is exactly `true` and `TEST_DATABASE_OPTIONAL` is not exactly `1`, and is skipped (`t.Skip`) in every other case. `TEST_DATABASE_OPTIONAL=0` does not count as optional. The pure rule is `decide(url, ci, optional)`. (src: backend/internal/testutil/dbenv/dbenv.go#URL) (src: backend/internal/testutil/dbenv/dbenv.go#decide) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)
5. Only `dbenv` reads `TEST_DATABASE_URL` from the environment: a test walks every `.go` file under `backend/` outside `testutil/dbenv` and fails on a line that calls `os.Getenv` or `os.LookupEnv` with that name. The scan reads Go files only, so it does not see the script or the workflows. (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL)
6. No file in the repository sets `CI`. The rule in item 4 relies on the runner's environment having `CI` set to `true`; this repository does not show that. The `Unit tests` step of the `backend` job sets `TEST_DATABASE_OPTIONAL: "1"` because it runs without a database on purpose, and so does the `Spec tests` step of `site-openapi.yml`. Every other step of `ci.yml` that runs the backend's database tests sets `TEST_DATABASE_URL`. (src: .github/workflows/ci.yml:183) (src: .github/workflows/site-openapi.yml:145) (src: .github/workflows/ci.yml:210) (src: .github/workflows/ci.yml:290) (src: .github/workflows/ci.yml:366)
7. A Go test that calls `testutil.NewDB` gets a real pool to the database, and the suite applies the migrations to it first; the test is skipped or failed by item 4 before that. (src: backend/internal/testutil/testdb.go#NewDB)

### The test database

8. The test database is `postgres:17-alpine` from `docker/docker-compose.test.yml` (Compose project `ghd-test`, service `testdb`), with database `helpdesk_test`, user `helpdesk` and password `helpdesk`. It starts postgres with `fsync=off`, `synchronous_commit=off`, `full_page_writes=off` and `max_connections=200`, initialises with `--no-sync`, keeps its data directory on a `tmpfs`, and has a healthcheck of `pg_isready -U helpdesk -d helpdesk_test` every 1 s, 3 s timeout, 30 retries, after a 2 s start period. It has no restart policy. (src: docker/docker-compose.test.yml:21) (src: docker/docker-compose.test.yml:25) (src: docker/docker-compose.test.yml:27) (src: docker/docker-compose.test.yml:43) (src: docker/docker-compose.test.yml:51) (src: docker/docker-compose.test.yml:59)
9. It publishes container port 5432 on host `127.0.0.1` only, at port `${GHD_TEST_PORT:-5433}`: port 5433 by default. The Compose file's comment gives the reason for 5433: "the dev stack may already hold 5432, and a test run must never silently connect to the development database." CI uses `postgres://helpdesk:helpdesk@127.0.0.1:5433/helpdesk_test?sslmode=disable`. (src: docker/docker-compose.test.yml:39) (src: .github/workflows/ci.yml:210)
10. On a developer machine, `scripts/test-db.sh` has six commands: `up`, `down`, `test [args]`, `once [args]`, `url` and `psql`. `test` starts the database and runs `go test` in `backend/` (default argument `./...`) with `TEST_DATABASE_URL` exported and leaves the database running; `once` does the same and tears everything down at the end, even when the suite fails; `down` removes it. Setting `GHD_TEST_INSTANCE` (lower-case letters, digits and dashes, at most 41 characters, starting with a letter or digit) gives each name its own Compose project and its own free port, so worktrees do not tear down each other's database. The script refuses port 5432. (src: scripts/test-db.sh#"up|down|test|once|url|psql") (src: scripts/test-db.sh#"^[a-z0-9][a-z0-9-]{0,40}$") (src: scripts/test-db.sh#"GHD_TEST_PORT=5432 is the dev stack's port; pick another") (src: scripts/test-db.sh#"Tear down even if the suite fails or the run is interrupted")
11. The suite refuses to share a test database between two source trees that disagree about a migration, and it refuses a tree that has a migration numbered below the highest one another tree already recorded while the database is at or past that number, because golang-migrate would skip it for good (#545). See [[backend-integration-tests]] for the checksum check and that guard. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded)

### CI: frontend jobs

12. The `frontend-lint-test` job (display name `Frontend (lint, test, e2e)`) uses Node 24 and runs, in this order, `npm ci`, `npm run lint` (`eslint .`), `npm test` (`vitest run`), `npx playwright install --with-deps chromium webkit` and `npm run test:e2e` (`playwright test`). The workflow comment gives the reason for 24: it matches `backend/Dockerfile`. (src: .github/workflows/ci.yml:61) (src: .github/workflows/ci.yml:66) (src: .github/workflows/ci.yml:69) (src: .github/workflows/ci.yml:72) (src: .github/workflows/ci.yml:75) (src: .github/workflows/ci.yml:80) (src: frontend/package.json:9) (src: frontend/package.json:10) (src: frontend/package.json:12)
13. A separate `frontend-build` job (display name `Frontend (build)`) runs `npm ci` and `npm run build`, which is `tsc -b && vite build`, so it is also the type check. It uploads `frontend/dist` as the artifact `frontend-dist` with a one-day retention. The `backend`, `server` and `coverage` jobs each `needs: frontend-build`, not the lint-and-test job, and download the artifact into `backend/internal/ui/dist` because `internal/ui` embeds it with `//go:embed dist`. The workflow comment says why the two are separate: a lint or test failure must not stop the backend jobs, which need only the build output. (src: .github/workflows/ci.yml:10) (src: .github/workflows/ci.yml:103) (src: .github/workflows/ci.yml:106) (src: .github/workflows/ci.yml:110) (src: .github/workflows/ci.yml:123) (src: .github/workflows/ci.yml:154) (src: .github/workflows/ci.yml:255) (src: .github/workflows/ci.yml:330) (src: frontend/package.json:8)

### CI: backend jobs

14. The `backend` job (display name `Backend packages except internal/server`, `timeout-minutes: 45`) runs these steps in order: fetch the release tags; `go mod download`; `go mod tidy` and fail if `go.mod` or `go.sum` changed; `go build ./...`; `go vet ./...`; `go test ./...` with `TEST_DATABASE_OPTIONAL: "1"`, no database and no `-race`; two self-tests of CI scripts (`scripts/ci/server-shards-test.sh` and `scripts/ci/show-failures-test.sh`); start the test database with `docker compose -f docker/docker-compose.test.yml up -d --wait`; and `go test -race -timeout 20m -json` over every package from `go list ./...` except `internal/server` (the subpackages of `internal/server` are included). The unit step has no `-race` on purpose: its comment says the race detector costs roughly 8x on this suite, and what the step uniquely proves is that the suite passes with no database configured. (src: .github/workflows/ci.yml:118) (src: .github/workflows/ci.yml:126) (src: .github/workflows/ci.yml:142) (src: .github/workflows/ci.yml:158) (src: .github/workflows/ci.yml:163) (src: .github/workflows/ci.yml:172) (src: .github/workflows/ci.yml:176) (src: .github/workflows/ci.yml:191) (src: .github/workflows/ci.yml:197) (src: .github/workflows/ci.yml:202) (src: .github/workflows/ci.yml:205) (src: .github/workflows/ci.yml:216) (src: .github/workflows/ci.yml:217)
15. The `server` job (display name `Backend server tests (<shard>)`, `timeout-minutes: 35`, `fail-fast: false`) has a matrix of three legs, `parity`, `a` and `b`. Each leg is its own runner with its own Postgres container; the workflow comment says shards that share one database deadlock on the seed inserts (SQLSTATE 40P01). Each leg runs `scripts/ci/server-shards.sh check`, starts the test database, and runs `go test -race -timeout 20m -json -run "<pattern>" ./internal/server/` where the pattern comes from `scripts/ci/server-shards.sh regex <shard>`. The `parity` shard holds every test whose name contains `Parity` or `RoutePolicy`; the rest are dealt round-robin, in name order, to `a` and `b`. Nothing is listed per test: a new test is assigned by name. (src: .github/workflows/ci.yml:252) (src: .github/workflows/ci.yml:256) (src: .github/workflows/ci.yml:259) (src: .github/workflows/ci.yml:261) (src: .github/workflows/ci.yml:282) (src: .github/workflows/ci.yml:285) (src: .github/workflows/ci.yml:295) (src: .github/workflows/ci.yml:296) (src: scripts/ci/server-shards.sh#"pin='Parity|RoutePolicy'"). See [[test-guards]] and [[parity-harness]].
16. The `coverage` job (display name `Coverage report (advisory)`) has `continue-on-error: true` and `timeout-minutes: 30`. It starts the test database and runs `go test -timeout 20m -json -coverprofile=coverage.out ./...` with `TEST_DATABASE_URL` set and no `-race`, then writes the total and the first twenty lines of `go tool cover -func` piped through `sort -t$'\t' -k3 -n` to the job summary; because `go tool cover -func` pads its columns with tabs, for most lines tab field 3 is empty rather than the coverage, and the twenty lines are not ordered by coverage (see [[ci-pipelines]] rule 21). Nothing waits for it. (src: .github/workflows/ci.yml:327) (src: .github/workflows/ci.yml:331) (src: .github/workflows/ci.yml:332) (src: .github/workflows/ci.yml:359) (src: .github/workflows/ci.yml:368) (src: .github/workflows/ci.yml:394)
17. The `backend-gate` job (display name `Backend (build, vet, test)`) needs `frontend-build`, `backend` and `server`, runs with `if: always()`, and fails unless each of the three finished `success`. Its comment says it keeps the name branch protection may name, and that coverage is not in its list. (src: .github/workflows/ci.yml:391) (src: .github/workflows/ci.yml:398) (src: .github/workflows/ci.yml:399) (src: .github/workflows/ci.yml:410)
18. Each Go test run in CI writes its `-json` stream to `backend/test.json` and uploads it with `if: always()` as `go-test-json-backend`, `go-test-json-server-<shard>` or `go-test-json-coverage`, retained 14 days. In the `backend` job and in each `server` leg, a step that runs when the job has failed prints the names of the failed or unfinished tests and their output; the `coverage` job has no such step. (src: .github/workflows/ci.yml:219) (src: .github/workflows/ci.yml:298) (src: .github/workflows/ci.yml:236) (src: .github/workflows/ci.yml:240) (src: .github/workflows/ci.yml:319) (src: .github/workflows/ci.yml:386)
19. The `backend` and `coverage` jobs fetch the release tags before testing, so that `TestVersion_MatchesTheLatestTag` runs. A checkout with no release tag skips that test. The `server` legs do not fetch tags and do not run that package. (src: .github/workflows/ci.yml:142) (src: .github/workflows/ci.yml:341) (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag)
20. The `image` job (two legs, `amd64` and `arm64`) has no `needs`. It builds the runtime image and runs it against a `postgres:17-alpine` container, and its step "Exercise the running container for 30 seconds" runs first-run setup, a sign-in and a ticket write against it. The workflow comment says: "This is the only place anything drives the shipped artifact end to end: real migrations, real auth, real ticket write, against the binary and the embedded SPA that actually ship." [[ci-pipelines]] describes it. (src: .github/workflows/ci.yml:464) (src: .github/workflows/ci.yml:729)

### Browser and frontend unit runners

21. Vitest runs files matching `src/**/*.test.ts` and `src/**/*.test.tsx`, in the jsdom environment, with `restoreMocks` on, a 15000 ms test timeout and a setup file that unmounts each test's DOM after the test (`afterEach(cleanup)`) and sets the async query timeout to 5000 ms. (src: frontend/vite.config.ts#"include: ['src/**/*.test.ts', 'src/**/*.test.tsx']") (src: frontend/vite.config.ts#"environment: 'jsdom'") (src: frontend/vite.config.ts#"restoreMocks: true") (src: frontend/vite.config.ts#"testTimeout: 15000") (src: frontend/src/test/setup.ts#"import { cleanup, configure }") (src: frontend/src/test/setup.ts#"asyncUtilTimeout: 5000")
22. Playwright retries nothing, on a developer machine or in CI: `retries: 0`. A test that fails once fails the run. `forbidOnly` is `!!process.env.CI`, so it is on whenever `CI` is non-empty. A failing test keeps its trace (`trace: 'retain-on-failure'`). (src: frontend/playwright.config.ts#"retries: 0") (src: frontend/playwright.config.ts#"forbidOnly: !!process.env.CI") (src: frontend/playwright.config.ts#"trace: 'retain-on-failure'")
23. The browser suite has three Playwright projects: `chromium` and `webkit` run every spec except `markdown-dos.spec.ts`, and `markdown-dos` runs only that file, after `chromium`, one test at a time, because its tests assert wall-clock bounds (the config's comment: "They run after every other test and one at a time, so another worker's CPU load cannot make them fail"). The web server for the suite is a production build, `npx vite build --outDir dist-e2e-<port> --emptyOutDir` followed by `npx vite preview` on `127.0.0.1`, at port `PW_PORT` (default 5183, refused outside 1 to 65535). `PW_DEV=1` uses the dev server instead and `PW_REUSE=1` reuses a running server on that port. (src: frontend/playwright.config.ts#"name: 'markdown-dos'") (src: frontend/playwright.config.ts#"dependencies: ['chromium']") (src: frontend/playwright.config.ts#"process.env.PW_PORT ?? 5183") (src: frontend/playwright.config.ts#"npx vite build --outDir ${outDir} --emptyOutDir") (src: frontend/playwright.config.ts#"reuseExistingServer: process.env.PW_REUSE === '1'")
24. The CSP suite serves `dist` (the output of `npm run build`) through `node scripts/csp-server.mjs dist 5199`, in Chromium only. `npm run test:e2e:csp` builds first. A Go test fails if the script does not contain the backend's `defaultCSP` string. (src: frontend/package.json:14) (src: frontend/playwright.csp.config.ts#"testDir: './e2e-csp'") (test: backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy)

## Edge cases

1. A developer runs `go test ./...` with no `TEST_DATABASE_URL` and `CI` unset. Database tests skip and the package reports `ok`; without `-v` the run does not say how many tests were skipped. (src: backend/internal/testutil/dbenv/dbenv.go#URL) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)
2. A CI step runs database tests with no `TEST_DATABASE_URL`, `CI=true` and no `TEST_DATABASE_OPTIONAL`. Each database test fails with `TEST_DATABASE_URL is not set and CI=true: this job was meant to have a database.` and a second line naming the remedy. A job that lost its database cannot pass. `TEST_DATABASE_OPTIONAL=0` still fails. (src: backend/internal/testutil/dbenv/dbenv.go#URL) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)
3. A developer points `TEST_DATABASE_URL` at the development database. The suite creates `testutil_migration_checksums` there and applies any pending migrations to it; `NewIsolatedDB` creates and drops databases named `ghd_iso_<11 hex>` on that server. Nothing in `testutil` inspects the name or the host of the database it is given. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB)

> [!question] No test pins this.
4. Two worktrees run `scripts/test-db.sh once` with no `GHD_TEST_INSTANCE`. They share one database; the first to finish runs `down -v` under the other. The script's header comment says so and tells worktrees and parallel agents to name an instance. (src: scripts/test-db.sh#"Worktrees and parallel")
5. The frontend has no Go-style "untested package" block. A TypeScript directory with no test files produces a warning; a new file in a directory that has tests must come with a test. (src: scripts/check-test-coverage.sh#"needs_test_to_exist") See [[test-guards]].
6. A test is added to `internal/server`. It joins shard `a`, `b` or `parity` by its name, and adding it can move other tests between `a` and `b`, because they are dealt round-robin in name order. `server-shards.sh check` fails the leg when the three patterns together would run a test twice or not at all. (src: scripts/ci/server-shards.sh#"the three -run patterns together do not select each test exactly once")

## Flows

```mermaid
flowchart LR
    subgraph Alone[No dependencies]
        G1[PR test guard]
        G2[gofmt on changed files]
        FL[frontend-lint-test: lint, Vitest, Playwright]
        IM[image: build and run, two legs]
    end
    FB[frontend-build: npm run build]
    subgraph backend job
        B1[tidy, build, vet] --> B2[go test ./..., no database] --> B3[script self-tests] --> B4[start test database] --> B5[go test -race, all packages but internal/server]
    end
    subgraph server job, three legs
        S1[shard check] --> S2[start test database] --> S3[go test -race, one shard]
    end
    FB --> B1
    FB --> S1
    FB --> C[coverage, advisory]
    B5 --> GATE[backend-gate]
    S3 --> GATE
    FB --> GATE
```

Caption: the jobs of the CI workflow that run tests, and their order of dependency. The two guards, the frontend lint-and-test job and the image job have no `needs`, so they start with the pull request and have no edge to the backend jobs. The backend jobs (`backend`, `server` and `coverage`) need only the frontend build, so a lint or test failure in the frontend does not stop them. `backend-gate` needs `frontend-build`, `backend` and `server` and is the one job that reports their combined result. (src: .github/workflows/ci.yml:45) (src: .github/workflows/ci.yml:123) (src: .github/workflows/ci.yml:255) (src: .github/workflows/ci.yml:330) (src: .github/workflows/ci.yml:398)

## Interfaces

### REST

Not applicable: testing does not add a route.

### MCP tools

Not applicable: testing does not add a tool.

### UI

Not applicable: test pages are under `frontend/e2e/` and `frontend/src/**/*.test.tsx`. See [[frontend-unit-tests]] and [[end-to-end-and-csp-tests]].

## Configuration

No test variable is read by `backend/internal/config`, so none is a server setting. The test tooling reads these. The rules for the server's own variables are in [[env-vars]], which lists the same test names in its test-only section.

| Variable | Read by | Meaning |
|---|---|---|
| `TEST_DATABASE_URL` | `dbenv.URL`, and `scripts/test-db.sh` sets it | The test database. Empty: skip or fail by item 4 of the rules. |
| `CI` | `dbenv.URL`; `frontend/playwright.config.ts` | Exactly `true` turns a missing database into a failure. Any non-empty value turns on Playwright's `forbidOnly`. |
| `TEST_DATABASE_OPTIONAL` | `dbenv.URL` | Exactly `1` lets a CI step run database tests with no database. |
| `GHD_TEST_INSTANCE`, `GHD_TEST_PORT` | `scripts/test-db.sh`, `docker/docker-compose.test.yml` | An instance name and the host port of the test database (default 5433). |
| `PW_PORT`, `PW_DEV`, `PW_REUSE` | `frontend/playwright.config.ts` | The browser suite's port, dev-server switch and server reuse. |

(src: backend/internal/testutil/dbenv/dbenv.go#URL) (src: scripts/test-db.sh#"GHD_TEST_INSTANCE") (src: docker/docker-compose.test.yml:39) (src: frontend/playwright.config.ts#"process.env.PW_DEV") See [[backend-integration-tests]] and [[end-to-end-and-csp-tests]] for the rest.

## Events and audit

Not applicable: the tests write no events or audit rows of their own. Rows that a test creates are rolled back, sit in a database that is dropped, or stay in the shared test database, by the three cases in the Data section.

## Security notes

- The test database uses a fixed role and password (`helpdesk`) and publishes its port on `127.0.0.1` only, so it is not reachable from another host. (src: docker/docker-compose.test.yml:39)
- The test database holds no persistent data. Its data directory is a `tmpfs`. (src: docker/docker-compose.test.yml:43)
- `ci.yml` runs on `pull_request`, not `pull_request_target`, so a pull request from a fork runs contributor code with a read-only token and no secrets. (src: .github/workflows/ci.yml:5) (src: .github/workflows/ci.yml:33)
- The CSP that the CSP suite serves is a copy of the backend's policy, and a Go test fails if the copy drifts from the real one. The main browser suite does not serve that copy. (test: backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy)

## Tests that pin it

- `backend/internal/testutil/dbenv/dbenv_test.go#TestDecide`: the run, skip or fail verdict for seven combinations of URL, `CI` and `TEST_DATABASE_OPTIONAL`, including `TEST_DATABASE_OPTIONAL=0`.
- `backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL`: no Go file outside `dbenv` reads `TEST_DATABASE_URL` directly.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify`: a recorded migration whose file changed, or another tree's file under the same number, is named in the error.
- `backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag`: `version.Version` is not behind the newest `vX.Y.Z` tag.
- `backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy`: the CSP server script contains the backend's `defaultCSP` string.
- `backend/internal/server/security_headers_worker_test.go#TestDefaultCSP_AllowsTheSameOriginMarkdownWorker`: in the policy, `script-src` is `'self'`, a `worker-src` if present admits `'self'`, and neither `blob:` nor `unsafe-eval` appears.
- `backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_NoSinkAndNoEventsAreNotErrors`: the test-only transaction runner accepts a nil sink and a change with no events, and needs no database.
- `backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_ASinkErrorFailsTheChange`: a sink error fails the change, as a failed outbox write fails the production change. It needs no database.
- The job list, the job dependencies, the `-race` flags and the timeouts of `ci.yml` are pinned by no test; the workflow file is the only record.

> [!question] No test pins this.

## Counts

Counted at verified_at (075d1109ff3d) by script, with the method in each line. These are counts of the files and functions, not of the tests that run.

- Go test files: 1,258, from `find backend -name '*_test.go' | wc -l`. Of these, 580 sit directly in `backend/internal/server` and 626 in it and its subdirectories.
- Go test functions: 6,471 matches of `grep -rhE '^func Test[A-Z0-9_]' --include='*_test.go' backend | wc -l`. One of those matches is `TestMain` (in `backend/internal/database/sessionstore/sessionstore_test.go`; `TestMainRefusesAStrayArgument` in `backend/cmd/server/args_test.go` is an ordinary test), so 6,470 are `func Test...` test functions. Fuzz functions: 4. Benchmark and Example functions: 0.
- Top-level `Test`, `Fuzz` and `Example` functions in the files directly in `backend/internal/server`: 2,932, from `grep -hE '^func (Test|Fuzz|Example)' backend/internal/server/*_test.go | wc -l`. These are matches of a line regex, not the list that `go test -list` returns.
- Go test files that import `github.com/stretchr/testify`: 1,139 of 1,258, from `grep -rl 'github.com/stretchr/testify' --include='*_test.go' backend`.
- Vitest files under `frontend/src`: 370 (295 `.tsx`, 75 `.ts`), from `find frontend/src -name '*.test.ts*' | wc -l`.
- Playwright spec files: 33 under `frontend/e2e`, and 4 under `frontend/e2e-csp`.
- Playwright and Vitest call sites: 238 `test(` call sites that open a line after indentation (`^\s*test\(`) (243 anywhere on a line) and 91 `test.describe(` call sites across the 37 Playwright files that call `test(`, and 3,376 `it(`/`test(` call sites across the Vitest files (line pattern `^\s*(it|test)(\.\w+)?\(`), all counted by a line regex. A call inside a loop or an `.each` counts once here, so these are not test runs.

## Rebuild checklist

- [ ] C1 The tests own no application table; the suite creates `testutil_migration_checksums` ([[backend-integration-tests]]).
- [ ] C2 Not applicable: no route.
- [ ] C3 Not applicable: no MCP tool.
- [ ] C4 Test variables are in the Configuration table above and in the child notes.
- [ ] C5 Rules above are numbered and cited.
- [ ] C6 Not applicable: no events or audit rows.
- [ ] C7 Test pages are named in [[frontend-unit-tests]] and [[end-to-end-and-csp-tests]].
- [ ] C8 Tests that pin this layer are named above and in each child note.
- [ ] C9 Related ADRs: none governs the test layers. The parity contract is in [[adr-0016-parity-matrix-contract]].
- [ ] C10 Open questions below.
- [ ] C11 Every fact a rebuilder needs is stated above.
- [ ] Feature-specific: `dbenv.URL` with the skip-or-fail rule (Rules 4 to 6); `NewDB`, `TxQueries`, `NewIsolatedDB` and the checksum check; the test Compose file and `scripts/test-db.sh` (Rules 8 to 10); the `ci.yml` jobs and their dependencies (Rules 12 to 20); the Vitest and both Playwright configurations (Rules 21 to 24). Observable behaviour that proves it: `go test ./...` with no database skips outside CI and fails with `CI=true`; `TestDecide` and `TestOnlyDbenvReadsTheDatabaseURL` pass; the three `server` legs together run every `internal/server` test once; a new engineer can run each suite from the child notes alone.

## Open questions

- `.claude/CLAUDE.md` says: "Use Go's stdlib `testing` package and table-driven tests." (doc: .claude/CLAUDE.md, section "Test style"). At verified_at, 1,139 of 1,258 Go test files import `github.com/stretchr/testify`. Both are quoted; this note decides nothing.
- `.claude/CLAUDE.md` says: "Integration tests (DB, HTTP) go in `internal/server/server_test.go` or `internal/database/database_test.go`." (doc: .claude/CLAUDE.md, section "Test location"). At verified_at, the pattern `newHarness|newIsolatedHarness|newCommittedHarness|newBareHarness|newSoleAdminHarness` matches 459 test files directly in `backend/internal/server`, and 167 test files under `backend/internal/database` (93 directly in it, 74 in store subpackages) match `testutil.NewDB|testutil.NewIsolatedDB|dbenv.URL`. Both are quoted; this note decides nothing.
- `.claude/CLAUDE.md` says: "Integration tests are skipped automatically when `TEST_DATABASE_URL` is unset." (doc: .claude/CLAUDE.md, section "Integration tests (require Postgres)"). The comment above `decide` in `backend/internal/testutil/dbenv/dbenv.go` says: "decide returns what a test that needs a database does. A non-empty URL runs it. With no URL, CI=true means the job was meant to have a database and the test fails, unless the job says it runs without one on purpose (TEST_DATABASE_OPTIONAL=1). Anywhere else the test is skipped." Both are quoted; this note decides nothing.

> [!question] DESIGN.md, section "KPI reports", says: "*e2e*: Reports at 375 px and 1280 px for an administrator and a staff member, with a 120-character category name: no horizontal scroll, buttons at least 44 px on a touch profile; **Download image** for one card and for the board in Chromium yields a PNG (signature checked, and its width twice the card's or the board's on-screen width, so the image is the screen's layout) and **Download CSV** a file whose header row is as specified; the same image download under the production CSP (`e2e-csp`), so a CSP that blocks the `data:` image fails the build." `frontend/package.json` defines `test:e2e:csp` as "npm run build && playwright test -c playwright.csp.config.ts", the `frontend-lint-test` job runs `npm run test:e2e`, and no workflow file runs `test:e2e:csp`. Both are quoted; this note decides nothing. See [[end-to-end-and-csp-tests]].

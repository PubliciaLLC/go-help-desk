---
title: Testing strategy
type: note
area: testing
owner_area: backend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/internal/testutil/**
  - backend/internal/server/parity_*_test.go
  - backend/internal/server/server_test.go
  - backend/internal/database/database_test.go
  - docker/docker-compose.test.yml
  - scripts/test-db.sh
  - scripts/check-test-coverage.sh
  - .github/workflows/ci.yml
  - .github/workflows/pr-test-guard.yml
  - frontend/package.json
  - frontend/vite.config.ts
  - frontend/playwright.config.ts
  - frontend/playwright.csp.config.ts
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

The project has four kinds of automated test and two kinds of guard. Go unit tests need no
database. Go integration tests run against a real PostgreSQL 17 database and skip when
`TEST_DATABASE_URL` is unset. Frontend unit tests run Vitest in jsdom. Browser tests run
Playwright against the production build with the backend mocked. A set of guards checks that
changed code arrives with tests, that the parity golden files still match the capability table,
and that the frontend keeps its colour and markup rules. This note sets out the layers and the
rules that hold across them. Each layer has its own note.

**Spec:** `DESIGN.md`, sections "9. Tests", "Tests that define done" and "The capability table and the parity matrix (1.3.0)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the layers, their runners and their CI jobs; the test-first rule; what is mocked and what is not; the guards that run on pull requests.
Out: the database harness ([[backend-integration-tests]]); the parity matrix ([[parity-harness]]); the guard scripts and the gofmt job ([[test-guards]]); Vitest conventions ([[frontend-unit-tests]]); Playwright and the CSP suite ([[end-to-end-and-csp-tests]]). The CI jobs as a whole are in [[ci-pipelines]].

## Concepts

- Integration test: a Go test that runs against Postgres. See [[glossary#Parity matrix]] for the largest one.
- Golden file: a checked-in record of what the server answers, compared on every run. See [[glossary#Golden file]].
- Persona: a column of the capability table that a caller is read as. See [[glossary#Persona]] and [[capability-table]].
- Guard: a test or script that fails a change for a reason other than a failing assertion, for example a package with no tests.

## Data

Not applicable: the tests own no tables. Tests write through the stores into a throwaway database, which is described in [[backend-integration-tests]].

## Rules

1. Tests are written first. DESIGN says so in its test section, which defers to CLAUDE.md for the rule. (spec: DESIGN.md, section "9. Tests")
2. The pull request guard runs on every pull request. It blocks a Go change that lands in a package with no test file, and a new Go file with no test accompanying it. For TypeScript it blocks only a new file in a directory that has tests, and warns in the other cases. It checks that a test exists, not that the test asserts anything. (src: .github/workflows/pr-test-guard.yml:60) See [[test-guards]].
3. The `backend` job runs the Go unit tests (`go test ./...`, no database, no `-race`) before it starts the database, so the no-database run is a separate, first step of that job. (src: .github/workflows/ci.yml:181) (src: .github/workflows/ci.yml:194)
4. The test database is started with `docker compose -f docker/docker-compose.test.yml up -d --wait` in the `backend` job, in each `server` leg and in the `coverage` job. The `backend` job then runs `go test -race -timeout 20m -json` over every package except `./internal/server`. Each `server` leg runs its own shard of `./internal/server` with `-race`, so the server tests run as three sharded jobs (see [[ci-pipelines]]). (src: .github/workflows/ci.yml:195) (src: .github/workflows/ci.yml:207) (src: .github/workflows/ci.yml:275) (src: .github/workflows/ci.yml:286)
5. Go integration tests skip, and do not fail, when `TEST_DATABASE_URL` is unset. The skip is in the shared helper. Under `CI=true` the same test fails instead when the job has no URL, unless the job sets `TEST_DATABASE_OPTIONAL=1` (the unit-test step does, on purpose). (src: backend/internal/testutil/testdb.go#NewDB)
6. The frontend job runs `npm run lint`, `npm test` (which is `vitest run`) and `npm run test:e2e`. (src: .github/workflows/ci.yml:68) (src: .github/workflows/ci.yml:71) (src: .github/workflows/ci.yml:80) (src: frontend/package.json:10) (src: frontend/package.json:12)
7. A separate frontend build job runs `npm run build`, which runs `tsc -b` before `vite build`, so it is also the type check. The `backend`, `server` and `coverage` jobs wait for that build, not for the frontend tests. (src: .github/workflows/ci.yml:103) (src: .github/workflows/ci.yml:123)
8. A Go test that calls `testutil.NewDB` gets a real pool to a PostgreSQL database, and the suite applies the migrations to it. (src: backend/internal/testutil/testdb.go#NewDB)
9. Playwright retries nothing, on a developer machine or in CI. A test that fails once fails the run. (src: frontend/playwright.config.ts#"retries: 0")
10. Vitest runs in the jsdom environment, with a setup file that unmounts each test's DOM after it ends. (src: frontend/vite.config.ts#"environment: 'jsdom'") (src: frontend/src/test/setup.ts#"import { cleanup, configure }")

## Edge cases

1. A developer runs `go test ./...` with no `TEST_DATABASE_URL`. Database tests skip and the package reports `ok`. The run does not say how many tests were skipped. Under `CI=true` the same run fails, because a job that lost its database must not pass; the unit-test step sets `TEST_DATABASE_OPTIONAL=1` because it runs without a database on purpose. (src: backend/internal/testutil/testdb.go#NewDB)
2. A developer points `TEST_DATABASE_URL` at the development database. The suite creates the checksum table `testutil_migration_checksums` there and applies any pending migrations to it. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify) > [!question] The test pins the checksum behaviour, not the choice of database. No test pins that the development database is refused.
3. The frontend has no Go-style "untested package" rule. A TypeScript directory with no test files produces a warning, and a new file in a directory that has tests is required to have a test. (src: scripts/check-test-coverage.sh#"needs_test_to_exist") See [[test-guards]].

## Flows

```mermaid
flowchart LR
    subgraph Guards
        G1[PR test guard]
        G2[gofmt on changed files]
    end
    subgraph Backend
        B1[go build, go vet, go mod tidy check]
        B2[Go unit tests, no database]
        B3[Postgres started by compose]
        B4[Go tests with -race, DB]
    end
    subgraph Frontend
        F1[npm run build, tsc -b]
        F2[npm run lint]
        F3[npm test, Vitest]
        F4[npm run test:e2e, Playwright]
    end
    F1 --> B1
    B1 --> B2 --> B3 --> B4
    F2 --> F3 --> F4
```

Caption: the jobs in the CI workflow that run tests, and their order of dependency. The two guards are separate workflows or jobs that start with the pull request and have no edge to the backend tests. The backend jobs (`backend`, `server` and `coverage`) need only the frontend build, so a lint or test failure in the frontend does not stop them. (src: .github/workflows/ci.yml:45) (src: .github/workflows/ci.yml:118) (src: .github/workflows/ci.yml:123)

## Interfaces

### REST

Not applicable: testing does not add a route.

### MCP tools

Not applicable: testing does not add a tool.

### UI

Not applicable: test pages are under `frontend/e2e/` and `frontend/src/**/*.test.tsx`. See [[frontend-unit-tests]] and [[end-to-end-and-csp-tests]].

## Configuration

Not applicable to the application: no test variable is read by `backend/internal/config`. The variables that the test tooling reads are listed in the Configuration section of [[backend-integration-tests]] and [[end-to-end-and-csp-tests]]. They are not in [[env-vars]].

## Events and audit

Not applicable: the tests write no events or audit rows of their own. Rows that a test creates are rolled back, or sit in a database that is dropped.

## Security notes

- The test database uses a fixed role and password (`helpdesk`), and publishes its port on `127.0.0.1` only, so it is not reachable from another host. (src: docker/docker-compose.test.yml:39)
- The test database holds no persistent data. Its data directory is a tmpfs. (src: docker/docker-compose.test.yml:43)
- The CSP that the browser tests serve is a copy of the backend's policy. A guard test fails if the copy drifts from the real one. (test: backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy)

## Tests that pin it

- `backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy`: the CSP server script contains the backend's `defaultCSP` string.
- `backend/internal/server/security_headers_worker_test.go#TestDefaultCSP_AllowsTheSameOriginMarkdownWorker`: the policy still admits the same-origin worker that the browser tests load.
- `backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_NoSinkAndNoEventsAreNotErrors`: the test-only transaction runner accepts a nil sink and a change with no events, and needs no database.

## Counts

Counted at verified_at (77ea943e4f5d) by script, with the method in each line. These are counts of the files and functions, not of the tests that run.

- Go test files: 1,051, from `find backend -name '*_test.go' | wc -l`.
- Go test functions: 5,554 matches of `grep -rhE '^func Test[A-Z0-9_]' --include='*_test.go' backend | wc -l`. One of those matches is `TestMain` (in `backend/internal/database/sessionstore/sessionstore_test.go`; `TestMainRefusesAStrayArgument` in `backend/cmd/server/args_test.go` is an ordinary test), so 5,553 are `func Test...` test functions. Fuzz functions: 3. Benchmark and Example functions: 0.
- Go test files that import `github.com/stretchr/testify`: 957 of 1,051, from `grep -rl 'github.com/stretchr/testify' --include='*_test.go' backend`.
- Vitest files under `frontend/src`: 324 (256 `.tsx`, 68 `.ts`), from `find frontend/src -name '*.test.ts*' | wc -l`.
- Playwright spec files: 28 under `frontend/e2e`, and 4 under `frontend/e2e-csp`.
- Playwright and Vitest call sites: 213 `test(` call sites at the start of a line (218 anywhere on a line) and 85 `test.describe(` call sites across the 32 Playwright files that call `test(`, and 3,053 `it(`/`test(` call sites across the Vitest files (line pattern `^\s*(it|test)(\.\w+)?\(`), all counted by a line regex. A call inside a loop or an `.each` counts once here, so these are not test runs.

## Rebuild checklist

- [ ] C1 Not applicable: the tests own no tables.
- [ ] C2 Not applicable: no route.
- [ ] C3 Not applicable: no MCP tool.
- [ ] C4 Test variables are listed in the Configuration sections of the child notes.
- [ ] C5 Rules above are numbered and cited.
- [ ] C6 Not applicable: no events or audit rows.
- [ ] C7 Test pages are named in [[frontend-unit-tests]] and [[end-to-end-and-csp-tests]].
- [ ] C8 Tests that pin this layer are named in each child note.
- [ ] C9 Related ADRs: none governs the test layers. The parity contract is in [[adr-0016-parity-matrix-contract]].
- [ ] C10 Open questions below.
- [ ] C11 Every fact a rebuilder needs is stated above.
- [ ] Feature-specific: a new engineer can run each suite from the child notes alone.

## Open questions

> [!question] `.claude/CLAUDE.md` asks for Go's standard `testing` package and table-driven tests (doc: .claude/CLAUDE.md, section "Test style"). 957 of 1,051 test files import testify's `require`. The code is the majority practice. Which one is the rule?

> [!question] `.claude/CLAUDE.md` says integration tests go in `internal/server/server_test.go` or `internal/database/database_test.go` (doc: .claude/CLAUDE.md, section "Test location"). The `internal/server` package has 486 test files in its own directory (526 with its subdirectories), and most integration tests sit beside the code they test. Which is the rule?

> [!question] DESIGN.md, section "KPI reports", says the image download under the production CSP is checked in `e2e-csp`, "so a CSP that blocks the `data:` image fails the build". CI runs `npm run test:e2e`, not `npm run test:e2e:csp` (src: frontend/package.json:14), and no workflow at verified_at runs the CSP suite. Which is meant? See [[end-to-end-and-csp-tests]].

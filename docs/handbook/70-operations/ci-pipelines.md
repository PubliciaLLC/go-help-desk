---
title: CI pipelines
type: note
area: operations
owner_area: ops
status: draft
verified_at: 7645012de1483ffa9bea47231cbd6ed6a617e754
reviewed_by: ""
code_sources:
  - .github/workflows/ci.yml
  - .github/workflows/pr-test-guard.yml
  - .github/workflows/release.yml
  - .github/workflows/site-openapi.yml
  - scripts/check-test-coverage.sh
  - scripts/check-test-coverage-test.sh
  - scripts/check-compose-attachments.sh
design_sections: []
migrations: []
openapi_tags: []
aliases: [CI, workflows, GitHub Actions, required checks]
---
# CI pipelines

What runs on GitHub Actions for this repository at `verified_at`, which jobs block a merge, and
what each job proves. There are four workflow files. `ci.yml` has eight jobs: the frontend jobs, the
backend tests split into three jobs, an advisory coverage job, a gate job that keeps the name
`Backend (build, vet, test)`, a formatting job and the Docker image job.

**Spec:** `DESIGN.md` has no CI section. The workflow files and their comments are the authority.
DESIGN.md wins on conflict.

## Scope

In: the four workflow files at `886631b1` (`ci.yml`, `pr-test-guard.yml`, `release.yml`,
`site-openapi.yml`), their jobs and steps, and the test database they start. The shard scripts that
`ci.yml` calls (`scripts/ci/server-shards.sh`, `scripts/ci/server-shards-test.sh`,
`scripts/ci/show-failures-test.sh`) are named here and are not described line by line.

Out: the release publish steps ([[release-process]]); the OpenAPI publish ([[website-and-openapi-sync]]);
the test suites themselves ([[testing-strategy]]); the Compose file ([[docker-and-compose]]).

## Concepts

- **Required check**: a job whose name GitHub's branch protection requires before a merge. The repository does not contain the branch protection settings, so which checks are required is not verified here.
- **Job name as check context**: the display name of a job is what branch protection matches. The `image` job's comment says its names are the required-check contexts. The `backend-gate` job's comment says that branch protection may name its check.
- **Advisory**: a job or step that reports but cannot fail the run. The `coverage` job is advisory.
- **Shard**: a subset of the `internal/server` package's tests, run as one leg of the `server` matrix job. The three shards are `parity`, `a` and `b`.

## Data

Not applicable: CI writes nothing to the application database. The jobs start a throwaway Postgres 17
container from `docker/docker-compose.test.yml`, which holds no data after it stops. See
[[docker-and-compose]].

## Rules

1. `ci.yml` runs on pushes to `main`, `development` and `v1.3.0-beta`, and on every pull request. (src: .github/workflows/ci.yml:27) (src: .github/workflows/ci.yml:32) (src: .github/workflows/ci.yml:33)
2. `ci.yml` uses `pull_request`, not `pull_request_target`, so a fork's pull request runs with a read-only token and no secrets. (src: .github/workflows/ci.yml:5) (src: .github/workflows/ci.yml:33)
3. `ci.yml` cancels a superseded run for the same workflow and ref. (src: .github/workflows/ci.yml:37) (src: .github/workflows/ci.yml:39)
4. `ci.yml` grants `contents: read` only. (src: .github/workflows/ci.yml:41) (src: .github/workflows/ci.yml:42)
5. `ci.yml` has eight jobs: `frontend-lint-test` (line 45), `frontend-build` (82), `backend` (118), `server` (242), `coverage` (317), `backend-gate` (379), `formatting` (402) and `image` (448). (method: `awk` over the `jobs:` block of the file for two-space keys; the eight names above.) (src: .github/workflows/ci.yml:45) (src: .github/workflows/ci.yml:82) (src: .github/workflows/ci.yml:118) (src: .github/workflows/ci.yml:242) (src: .github/workflows/ci.yml:317) (src: .github/workflows/ci.yml:379) (src: .github/workflows/ci.yml:402) (src: .github/workflows/ci.yml:448) Job timeouts: `backend` 45 minutes (src: .github/workflows/ci.yml:126), each `server` leg 35 (src: .github/workflows/ci.yml:246), `coverage` 30 (src: .github/workflows/ci.yml:322), `backend-gate` 5 (src: .github/workflows/ci.yml:384).
6. `backend` (display name `Backend packages except internal/server`), `server` and `coverage` each need only `frontend-build`. None of them needs `frontend-lint-test`, so a lint or unit-test failure in the frontend does not stop the backend jobs from running. (src: .github/workflows/ci.yml:123) (src: .github/workflows/ci.yml:245) (src: .github/workflows/ci.yml:320)
7. The backend test jobs embed the built frontend by downloading the `frontend-dist` artifact into `backend/internal/ui/dist`. The `backend` job, each `server` leg and the `coverage` job do this. (src: .github/workflows/ci.yml:147) (src: .github/workflows/ci.yml:264) (src: .github/workflows/ci.yml:335)
8. The `backend` job fails when `go mod tidy` changes `go.mod` or `go.sum`. (src: .github/workflows/ci.yml:154) (src: .github/workflows/ci.yml:159)
9. The `backend` job runs `go build ./...` and `go vet ./...`. Before its tests, the `backend` job runs the "Fetch the release tags" step, `git fetch --no-tags --depth=1 origin "+refs/tags/v*:refs/tags/v*"`, because `actions/checkout` fetches no tags and `TestVersion_MatchesTheLatestTag` needs them. The `coverage` job runs the same step. Without the tags that test skips with a message. (src: .github/workflows/ci.yml:166) (src: .github/workflows/ci.yml:170) (src: .github/workflows/ci.yml:142) (src: .github/workflows/ci.yml:341)
10. The unit-test step runs `go test ./...` with no database configured and without `-race`. The integration packages skip themselves when `TEST_DATABASE_URL` is unset, so this step checks the pure-logic tests and that the suite passes with no database. The step sets `TEST_DATABASE_OPTIONAL=1`: under `CI=true` a database test with no URL otherwise fails, which is how a dropped `env:` block in an integration step is caught. The comment above the step says the integration step runs the same packages with `-race`. (src: .github/workflows/ci.yml:181)
11. The integration step of `backend` starts `docker/docker-compose.test.yml`, sets `TEST_DATABASE_URL` to `127.0.0.1:5433`, and runs `go test -race -timeout 20m -json` over every package except `./internal/server`. The package list is `go list ./... | grep -v '/internal/server$'`. (src: .github/workflows/ci.yml:195) (src: .github/workflows/ci.yml:200) (src: .github/workflows/ci.yml:206) (src: .github/workflows/ci.yml:207)
12. The `coverage` job is advisory. It has `continue-on-error: true`, and it writes a coverage summary to the step summary. Its test command sits in an `if`; when that command fails, the `else` branch writes "Coverage profile unavailable" and the step still passes. Nothing waits for this job. (src: .github/workflows/ci.yml:321) (src: .github/workflows/ci.yml:352) (src: .github/workflows/ci.yml:363)
13. The `image` job runs on two runners: `ubuntu-latest` for `amd64` (name `Docker image (build + run)`) and `ubuntu-24.04-arm` for `arm64` (name `Docker image, arm64 (build + run)`). The comment says those names are the required-check contexts. (src: .github/workflows/ci.yml:453) (src: .github/workflows/ci.yml:467) (src: .github/workflows/ci.yml:472) (src: .github/workflows/ci.yml:473)
14. The `image` job builds `backend/Dockerfile` with the context at the repository root and loads it as `ghd:ci`. It does not push. (src: .github/workflows/ci.yml:504) (src: .github/workflows/ci.yml:508)
15. The `image` job cross-builds `linux/amd64,linux/arm64` on the amd64 leg only, without loading the result. The arm64 leg builds and runs natively on its own runner, and QEMU is set up on the amd64 leg only. (src: .github/workflows/ci.yml:495) (src: .github/workflows/ci.yml:526) (src: .github/workflows/ci.yml:532)
16. The `image` job runs `scripts/check-compose-attachments.sh` against the built image. (src: .github/workflows/ci.yml:540)
17. The `image` job starts the image against Postgres, rejects a short `SESSION_SECRET`, and exercises the running container for 30 seconds. The exercise calls first-run setup and then signs in. (src: .github/workflows/ci.yml:687) (src: .github/workflows/ci.yml:713) (src: .github/workflows/ci.yml:724) (src: .github/workflows/ci.yml:735)
18. The `image` job starts a second container, `ghd-ci-example`, with `SESSION_SECRET` read from `docker/.env` (copied from `docker/.env.example` when `docker/.env` is absent). The step fails unless that container is running and its log contains `INSECURE CONFIGURATION` at ERROR. The image job also always prints the logs of the main container (`ghd-ci-app`) and removes all three containers and the network. (src: .github/workflows/ci.yml:789) (src: .github/workflows/ci.yml:798) (src: .github/workflows/ci.yml:813) (src: .github/workflows/ci.yml:824) (src: .github/workflows/ci.yml:830)
19. The `formatting` job checks gofmt on the Go files a pull request or a push changes, except those under `backend/internal/dbgen/`. It fetches full history and diffs against `origin/<base_ref>` on a pull request, and against `github.event.before` on a push. (src: .github/workflows/ci.yml:402) (src: .github/workflows/ci.yml:410) (src: .github/workflows/ci.yml:416) (src: .github/workflows/ci.yml:422) (src: .github/workflows/ci.yml:431)
20. `pr-test-guard.yml` runs on pull requests only. It first runs the guard's own test, then the guard against the base branch. (src: .github/workflows/pr-test-guard.yml:27) (src: .github/workflows/pr-test-guard.yml:51) (src: .github/workflows/pr-test-guard.yml:60)
21. The guard blocks a Go package that changes without a test, and only warns for a TypeScript directory. The workflow's comment gives the reason. (src: .github/workflows/pr-test-guard.yml:11)
22. `release.yml` runs on release branches and tags only, never on a pull request, and holds `packages: write`. The workflow's comment gives the reason. (src: .github/workflows/release.yml:5)
23. `site-openapi.yml` is triggered by pushes to `main` and to `v[0-9]*-beta` branches that touch `docs/api/openapi.yaml` or the workflow file, by release tags, and by hand (`workflow_dispatch`). Its `gate` job lets only the source branch and its release tags publish, and it never runs on a pull request. It runs the spec tests before it publishes. (src: .github/workflows/site-openapi.yml:43) (src: .github/workflows/site-openapi.yml:52) (src: .github/workflows/site-openapi.yml:71) (src: .github/workflows/site-openapi.yml:130)
24. The `frontend-lint-test` job (display name `Frontend (lint, test, e2e)`) runs on Node 24: `npm ci`, `npm run lint`, `npm test`, `npx playwright install --with-deps chromium webkit`, and `npm run test:e2e` (the whole Playwright suite; the step is still named "E2E (mobile layout — #296)"). This job runs the Playwright suite; `frontend-build` does not. (src: .github/workflows/ci.yml:45) (src: .github/workflows/ci.yml:68) (src: .github/workflows/ci.yml:71) (src: .github/workflows/ci.yml:74) (src: .github/workflows/ci.yml:79)
25. The `frontend-build` job (display name `Frontend (build)`) runs `npm run build`, which also type-checks through `tsc -b`, and uploads `frontend/dist` as the artifact `frontend-dist` with one day of retention and `if-no-files-found: error`. (src: .github/workflows/ci.yml:82) (src: .github/workflows/ci.yml:102) (src: .github/workflows/ci.yml:105)
26. The `image` job's status checks run against the started container. `/health`, `/api/v1/site` and `/` must answer 200, and `/mcp` and `/mcp/sse` must answer 401 with no credential. A foreign `Origin` must get 403 on `/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message` and `/api/v1/site`, and the instance's own `BASE_URL` origin must reach authentication (401) on the MCP routes. The embedded SPA must be the built one, not the placeholder. (src: .github/workflows/ci.yml:621) (src: .github/workflows/ci.yml:631) (src: .github/workflows/ci.yml:650) (src: .github/workflows/ci.yml:674)
27. The `server` job runs the `internal/server` package as three matrix legs, `shard: [parity, a, b]`, with `fail-fast: false`. Each leg first runs `scripts/ci/server-shards.sh check`, which fails the leg when the three shards do not cover every test. Each leg then starts its own Postgres and runs its own share of the tests with `go test -race -timeout 20m -json -run` and a pattern from `scripts/ci/server-shards.sh regex`. (src: .github/workflows/ci.yml:251) (src: .github/workflows/ci.yml:272) (src: .github/workflows/ci.yml:274) (src: .github/workflows/ci.yml:285) (src: .github/workflows/ci.yml:286)
28. Each `server` leg has its own database because shards that share one database deadlock on the seed inserts (SQLSTATE 40P01). The job comment gives this reason. (src: .github/workflows/ci.yml:242)
29. The `backend-gate` job (display name `Backend (build, vet, test)`) needs `frontend-build`, `backend` and `server`, and it runs under `if: always()`. It fails unless each of the three finished with `success`. `coverage` and `frontend-lint-test` are not in its list. (src: .github/workflows/ci.yml:379) (src: .github/workflows/ci.yml:382) (src: .github/workflows/ci.yml:383) (src: .github/workflows/ci.yml:387)
30. The check name `Backend (build, vet, test)`, which the workflow says branch protection may require, now belongs to `backend-gate`, not to the `backend` job. The `backend` job is named `Backend packages except internal/server`. (src: .github/workflows/ci.yml:119) (src: .github/workflows/ci.yml:379)

## Edge cases

1. A push to `v1.3.0-beta` runs `ci.yml`: the push trigger lists the branch. (src: .github/workflows/ci.yml:32)
2. A new push to the same branch while a run is in progress cancels the older run. (src: .github/workflows/ci.yml:37) (src: .github/workflows/ci.yml:39)
3. A `frontend-build` failure skips `backend`, `server` and `coverage`, because each needs it. `backend-gate` still runs under `if: always()` and fails. A frontend lint or unit-test failure does not skip any of them. (src: .github/workflows/ci.yml:123) (src: .github/workflows/ci.yml:245) (src: .github/workflows/ci.yml:320) (src: .github/workflows/ci.yml:383)

> [!question] No test pins edge case 3. It follows from the `needs` edges and the `if: always()` of the gate. The claim about frontend lint is the workflow's own comment at the top of the file.

4. A test database that fails to start: the `Start test database` step of `backend` fails, and the integration-tests step after it does not run. The JSON upload step is `if: always()` and still runs. (src: .github/workflows/ci.yml:195) (src: .github/workflows/ci.yml:197) (src: .github/workflows/ci.yml:227)
5. One `server` leg fails: the other two legs still run (`fail-fast: false`), and `backend-gate` fails. (src: .github/workflows/ci.yml:251) (src: .github/workflows/ci.yml:387)

> [!question] No test pins edge cases 4 and 5. They follow from the step order, the matrix settings and the gate.

## Flows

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

The `needs` edges at `verified_at`. `frontend-lint-test`, `formatting` and `image` have no `needs`, so they start with the workflow. The gate reads the results of `frontend-build`, `backend` and `server`. (src: .github/workflows/ci.yml:123) (src: .github/workflows/ci.yml:245) (src: .github/workflows/ci.yml:320) (src: .github/workflows/ci.yml:382)

## Interfaces

### REST

Not applicable.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

- The test database URL is fixed in each test job: `postgres://helpdesk:helpdesk@127.0.0.1:5433/helpdesk_test?sslmode=disable` in `backend`, in each `server` leg, and in `coverage`. (src: .github/workflows/ci.yml:200) (src: .github/workflows/ci.yml:280) (src: .github/workflows/ci.yml:350)
- The Go toolchain version comes from `backend/go.mod`, through `go-version-file`. (src: .github/workflows/ci.yml:141)

## Events and audit

Not applicable.

## Security notes

- Pull requests run with read-only permissions and no secrets, so contributor code cannot use a credential. (src: .github/workflows/ci.yml:5) (src: .github/workflows/ci.yml:33)
- The release and site workflows hold write permissions, and they run only on refs a maintainer pushes. (src: .github/workflows/release.yml:5) (src: .github/workflows/site-openapi.yml:40)

## Tests that pin it

The workflows are checked by scripts, not by Go tests:

- `scripts/check-test-coverage-test.sh`: run by `pr-test-guard.yml` before the guard. (src: .github/workflows/pr-test-guard.yml:51)
- `scripts/check-compose-attachments.sh`: run by the `image` job. (src: .github/workflows/ci.yml:540)
- `scripts/ci/server-shards-test.sh`: run by the `backend` job, against a fixture list that includes the cases where the split must refuse a dropped or duplicated test. (src: .github/workflows/ci.yml:187)
- `scripts/ci/show-failures-test.sh`: run by the `backend` job, against recorded test streams. The jq program in the "Show output of failing tests" steps is the one under test. (src: .github/workflows/ci.yml:192)
- `scripts/image-tags-test.sh`: run by `release.yml`. See [[release-process]].
- The spec tests that `site-openapi.yml` runs: `TestOpenAPISpec_*`, `TestDiffRoutes` and `TestCallerSentence`. See [[website-and-openapi-sync]].

## Rebuild checklist

- [x] C1 Not applicable.
- [x] C2 Not applicable.
- [x] C3 Not applicable.
- [x] C4 Not applicable: the only variable is `TEST_DATABASE_URL`, fixed in the workflow.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Not applicable.
- [x] C7 Not applicable.
- [x] C8 Tests and scripts named.
- [x] C9 Not applicable.
- [x] C10 Open questions flagged.
- [x] C11 Each job's steps are stated.
- [x] Feature-specific: the eight jobs of `ci.yml`, the three backend test jobs and the gate, the jobs that block a merge, and the four workflows.

## Open questions

> [!question] At `verified_at`, `frontend-lint-test` is not in the gate. If the branch protection requires it, the gate does not show that. Is it required in branch protection, and is it meant to be left out of the gate?

> [!question] The repository's branch protection is not in the repository. Which checks are required on `v1.3.0-beta` is unverified.

> [!question] HEAD adds `.github/workflows/handbook.yml` after `verified_at`. That file is not at `verified_at` and is not described here.

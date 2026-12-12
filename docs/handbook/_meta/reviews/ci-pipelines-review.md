---
title: Review of ci-pipelines
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of ci-pipelines

Accuracy review of the note `ci-pipelines` (folder `70-operations`), read against the four
workflow files at the pinned commit (`ci.yml`, `pr-test-guard.yml`, `release.yml`,
`site-openapi.yml`) and, for the section on the sharded CI, against
`git show origin/v1.3.0-beta:.github/workflows/ci.yml` (commit `203c9bd1`, #722). Reviewer: Fable.
The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 46 claims checked: 0 wrong, 4 imprecise, 0 unverifiable (9%).

The note keeps the two states apart and is right about both. At the pin `ci.yml` has five jobs,
one `backend` job, no shards and no gate. On `origin/v1.3.0-beta` it has eight jobs, a three-way
`server` matrix and a `backend-gate` job that carries the old check name. The note says which
state each sentence describes. The worktree's `ci.yml` is byte-identical to the pinned one
(compared with `diff`). All security claims are true.

The four imprecise claims are small. The larger problem is completeness: the checklist says each
job's steps are stated, and the two frontend jobs' steps and the image job's security checks are
not.

## Recount of jobs

| State | Jobs | Count |
|---|---|---|
| Pin `e732b69b` | `frontend-lint-test`, `frontend-build`, `backend`, `formatting`, `image` | 5 |
| `origin/v1.3.0-beta` | `frontend-lint-test`, `frontend-build`, `backend`, `server`, `coverage`, `backend-gate`, `formatting`, `image` | 8 |

Method: `grep -nE '^  [a-z-]+:$'` under `jobs:` in each file. Workflow files at the pin: 4.
`.github/workflows/handbook.yml` is in the working tree and untracked; the note says so.

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Pushes to `main`, `development`, `v1.3.0-beta`; every pull request | Rule 1 | TRUE | lines 27 to 33 | none |
| 2 | `pull_request`, not `pull_request_target` | Rule 2 | TRUE | lines 5 to 8, 33 | none |
| 3 | Superseded runs are cancelled | Rule 3 | TRUE | lines 37 to 39 | none |
| 4 | `contents: read` only | Rule 4 | TRUE | lines 41 to 42 | none |
| 5 | Five jobs at the pin, at lines 45, 82, 113, 208, 254 | Rule 5 | TRUE | recount | none |
| 6 | `backend` needs only `frontend-build` | Rule 6 | TRUE | line 118 | none |
| 7 | `frontend-dist` is downloaded into `internal/ui/dist` | Rule 7 | TRUE | lines 136 to 140 | none |
| 8 | `go mod tidy` drift fails | Rule 8 | TRUE | lines 146 to 154 | none |
| 9 | `go build ./...`, `go vet ./...` | Rule 9 | TRUE | lines 158, 162 | none |
| 10 | Unit step: `go test ./...`, no database, no `-race` | Rule 10 | TRUE | lines 164 to 173 | none |
| 11 | Integration step: compose test file, port 5433, `go test -race -timeout 20m ./...` | Rule 11 | TRUE | lines 175 to 185 | none |
| 12 | Coverage is advisory and cannot fail the job | Rule 12 | TRUE | lines 187 to 206: the `if ... else` writes a summary either way | none |
| 13 | Two runners, the two check names | Rule 13 | TRUE | lines 270 to 282 | none |
| 14 | Builds and loads `ghd:ci`, no push | Rule 14 | TRUE | lines 305 to 316 | none |
| 15 | Cross-build on the amd64 leg only | Rule 15 | TRUE | lines 331 to 340 | none |
| 16 | Runs `check-compose-attachments.sh` | Rule 16 | TRUE | line 346 | none |
| 17 | Starts the image, rejects a short `SESSION_SECRET`, 30-second exercise with setup then sign-in | Rule 17 | TRUE | lines 388, 493, 519 to 589 | none |
| 18 | "warns when the example env file is in use" | Rule 18 | IMPRECISE (A) | lines 595 to 627: the step **fails the job** unless the container is running and its log has `INSECURE CONFIGURATION` at ERROR | see A |
| 19 | gofmt "on the Go files changed in a pull request" | Rule 19 | IMPRECISE (B) | lines 227 to 231: on a push it diffs against `github.event.before`; files under `backend/internal/dbgen/` are excluded | see B |
| 20 | `pr-test-guard.yml`: pull requests only, self-test first, then the guard | Rule 20 | TRUE | lines 27, 51, 60 | none |
| 21 | Go blocks, TypeScript warns | Rule 21 | TRUE | lines 11 to 15 | none |
| 22 | `release.yml` never on a pull request; `packages: write` | Rule 22 | TRUE | `release.yml` lines 5 to 31 | none |
| 23 | `site-openapi.yml` "runs on pushes to the source branch and to release tags" | Rule 23 | IMPRECISE (C) | it triggers on pushes to `main` and `v[0-9]*-beta` (with a `paths` filter), on tags, and on `workflow_dispatch`; the `gate` job then skips all but the source branch | see C |
| 24-27 | Edge cases 1 to 4 | Edge cases | TRUE | lines 32, 37, 118, 15 to 24, 175 | none |
| 28 | Flowchart | Flows | TRUE | `needs` edges | none |
| 29 | Test database URL | Configuration | TRUE | line 181 (the note cites 178, the step's first line) | none |
| 30 | Go version from `backend/go.mod` | Configuration | IMPRECISE (D) | true; the cited line 131 is `with:`, the key is line 133 | see D |
| 31-32 | Security notes | Security notes | TRUE | comments at the top of each file; `site-openapi.yml` gives `contents: write` to the `publish` job only | none |
| 33-36 | Four script checks | Tests that pin it | TRUE | lines read in each workflow | none |
| 37 | Target is two commits ahead: `bb366a97` (#721) and `203c9bd1` (#722) | Target branch | TRUE | `git log e732b69b..origin/v1.3.0-beta`: exactly those two | none |
| 38 | Eight jobs at the target | Target branch | TRUE | recount | none |
| 39 | `backend`: display name, two script self-tests, every package except `./internal/server`, `-race -timeout 20m -json`, 45-minute timeout | Target branch | TRUE | target lines 118 to 207 | none |
| 40 | `server`: matrix `[parity, a, b]`, `server-shards.sh check`, its own Postgres, `-race` | Target branch | TRUE | target lines 242 to 286 | none |
| 41 | The comment gives SQLSTATE 40P01 as the reason for separate databases | Target branch | TRUE | target lines 235 to 241 | none |
| 42 | `coverage`: `continue-on-error: true` | Target branch | TRUE | target line 321 | none |
| 43 | `backend-gate`: the old display name, needs three jobs, `if: always()`, fails unless each is `success` | Target branch | TRUE | target lines 379 to 400 | none |
| 44 | `coverage` and `frontend-lint-test` are not in the gate | Target branch | TRUE | `needs: [frontend-build, backend, server]` | none |
| 45 | A required-check context matching the name keeps matching | Target branch | TRUE | same string, `Backend (build, vet, test)` | none |
| 46 | Four workflow files at the pin | Lead | TRUE | `ls .github/workflows` minus the untracked file | none |

## Gap list

The checklist ticks "C11 Each job's steps are stated". These are not:

1. `frontend-lint-test` (display name `Frontend (lint, test, e2e)`): Node 24, `npm ci`,
   `npm run lint`, `npm test`, `npx playwright install --with-deps chromium webkit`,
   `npm run test:e2e`. The note never says this job runs the Playwright suite.
2. `frontend-build` (display name `Frontend (build)`): `npm run build` (which is also the type
   check), then uploads `frontend/dist` as `frontend-dist` with one day of retention and
   `if-no-files-found: error`.
3. The image job's status checks, which are security regression guards: `/health`, `/api/v1/site`
   and `/` answer 200; `/mcp` and `/mcp/sse` answer 401 with no credential; a foreign `Origin` is
   answered 403 on `/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message` and `/api/v1/site`, and the
   instance's own origin reaches 401; the SPA is the built one, not the placeholder.
4. The short-secret step also requires `"level":"ERROR"` in the output.
5. The 30-second exercise also creates a category and a ticket, reads the ticket back, calls
   `/api/v1/admin/security-warnings`, and each second requires `/api/v1/tickets`, `/mcp/sse` and
   `/mcp` to answer 401.
6. The image job: `fail-fast: false`, the two cache scopes, QEMU only on the amd64 leg.
7. At the target: the `server` job's 35-minute timeout, the JSON artifacts
   (`go-test-json-backend`, `go-test-json-server-<shard>`, `go-test-json-coverage`, 14 days), and
   the "Show output of failing tests" step.
8. Neither state runs `npm run test:e2e:csp`. `end-to-end-and-csp-tests` says so; this note,
   which lists what CI runs, should too.

## Diagram check

One flowchart, five nodes plus a label node. `frontend-build` to `backend` is the only `needs`
edge at the pin, and the diagram shows only that one. `image` and `formatting` stand alone.
Correct for the pin. No diagram shows the target; the prose does.

## Open questions check

All real. Branch protection is not in the repository. `handbook.yml` is untracked. The last
question (the assignment described the target, not the pin) is a note to the coordinator and is
accurate.

## Required fixes

1. Rule 18. Old: `The image job warns when the example env file is in use` New:
   `The image job starts a second container on the example env file's SESSION_SECRET and fails unless it is running and has logged INSECURE CONFIGURATION at ERROR`
2. Rule 19. Old: `checks gofmt on the Go files changed in a pull request` New:
   `checks gofmt on the Go files a pull request or a push changes, except those under backend/internal/dbgen/`
3. Rule 23. Old: `runs on pushes to the source branch and to release tags, and never on a pull request`
   New: `is triggered by pushes to main and to v[0-9]*-beta branches that touch the spec or the workflow file, by release tags, and by hand; its gate job lets only the source branch and its release tags publish. It never runs on a pull request`
4. Configuration: cite `ci.yml` line 133 for `go-version-file`.
5. Add gaps 1, 2 and 3 as rules.

## What I could not check

- No workflow was run. Which checks branch protection requires is not in the repository.
- `scripts/ci/server-shards.sh` exists only on the target branch and was not read.

---
title: "Review: ci-pipelines (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: ci-pipelines (recheck)

Second-pass accuracy review of the note `ci-pipelines` (folder `70-operations`), after the fixes
for the first review (`ci-pipelines-review`, PASS WITH FIXES). The note describes two states and
says which is which: the pinned commit `e732b69b` in its numbered rules, and `origin/v1.3.0-beta`
(commit `203c9bd1`, #722, the sharded CI) in the section "Target branch: the sharded CI". Each was
checked against its own file: the worktree's `.github/workflows/ci.yml` for the pin, and
`git show origin/v1.3.0-beta:.github/workflows/ci.yml` for the target. Also read:
`pr-test-guard.yml`, `release.yml`, `site-openapi.yml`. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 28 claims checked: 0 wrong, 2 imprecise (minor), 0 unverifiable.

The four imprecise claims of the first review are fixed and true. The three rules the fixer added
(24, 25, 26) are true line by line. No sentence describes the sharded CI as being at the pin.

## Recount of jobs

| State | Jobs | Count |
|---|---|---|
| Pin | `frontend-lint-test` (45), `frontend-build` (82), `backend` (113), `formatting` (208), `image` (254) | 5 |
| `origin/v1.3.0-beta` | `frontend-lint-test`, `frontend-build`, `backend`, `server`, `coverage`, `backend-gate`, `formatting`, `image` | 8 |

## First-round findings

| First-round finding | State now | Is the fix true? |
|---|---|---|
| Rule 18: "warns" (IMPRECISE) | second container `ghd-ci-example`; fails unless running and `INSECURE CONFIGURATION` at ERROR | yes. Lines 595 to 627; `SESSION_SECRET` from `docker/.env`, copied from the example when absent |
| Rule 19: gofmt scope (IMPRECISE) | pull request or push; `dbgen` excluded; the two bases | yes. Lines 227 to 238 |
| Rule 23: `site-openapi.yml` triggers (IMPRECISE) | `main` and `v[0-9]*-beta` with a `paths` filter, release tags, `workflow_dispatch`; the gate decides | yes. Lines 43 to 52, 71, 130 |
| Configuration: line 131 (IMPRECISE) | cites line 133 | yes: `go-version-file: backend/go.mod` |
| Gaps 1, 2, 3 | Rules 24, 25, 26 | yes, see the sample |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | Node 24, `npm ci`, lint, `npm test`, `npx playwright install --with-deps chromium webkit`, `npm run test:e2e` | Rule 24 | TRUE | lines 61 to 80 |
| 2 | "`npm run test:e2e` (the mobile-layout suite, #296)" | Rule 24 | IMPRECISE (A) | the step is named "E2E (mobile layout — #296)", but the command runs every spec in `frontend/e2e` (28 files). The next sentence of the rule says "the Playwright suite", which is right |
| 3 | `frontend-build`: `npm run build`, artifact `frontend-dist`, one day, `if-no-files-found: error` | Rule 25 | TRUE | lines 103 to 111 |
| 4 | `/health`, `/api/v1/site`, `/` answer 200 | Rule 26 | TRUE | lines 427 to 429 |
| 5 | `/mcp` and `/mcp/sse` answer 401 with no credential | Rule 26 | TRUE | lines 434, 437 |
| 6 | A foreign `Origin` gets 403 on `/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message`, `/api/v1/site` | Rule 26 | TRUE | lines 456, 457, 461, 463, 466 |
| 7 | The instance's own origin reaches 401 on the MCP routes | Rule 26 | TRUE | lines 455, 460, 462 (`/mcp`, `/mcp/sse`, `/mcp/message`; not `/mcp/`) |
| 8 | The SPA must be the built one | Rule 26 | TRUE | lines 468 to 488 |
| 9 | The step fails unless the example container runs and logs `INSECURE CONFIGURATION` at ERROR | Rule 18 | TRUE | three checks, lines 615 to 626 |
| 10 | "always prints the container logs and tears the container down" | Rule 18 | IMPRECISE (B) | both steps are `if: always()`. The logs printed are those of `ghd-ci-app`, the main container; the teardown removes all three containers and the network |
| 11 | gofmt: `origin/<base_ref>` on a pull request, `github.event.before` on a push | Rule 19 | TRUE | lines 227 to 231 |
| 12 | Files under `backend/internal/dbgen/` are excluded | Rule 19 | TRUE | line 238 |
| 13 | `release.yml`: release branches and tags, never a pull request, `packages: write` | Rule 22 | TRUE | lines 19, 20, 31 |
| 14 | `site-openapi.yml` never runs on a pull request; spec tests before publishing | Rule 23 | TRUE | no `pull_request` trigger; `verify` needs `gate` |
| 15 | Two runners and the two names | Rule 13 | TRUE | lines 272 to 279 |
| 16 | Short `SESSION_SECRET` rejected | Rule 17 | TRUE | lines 493 to 510 |
| 17 | Target: two commits ahead, `bb366a97` and `203c9bd1` | Target branch | TRUE | `git log e732b69b..origin/v1.3.0-beta` |
| 18 | Target `backend`: display name, two self-tests, every package except `./internal/server`, `-race -timeout 20m -json`, 45 minutes | Target branch | TRUE | target lines 119, 126, 187, 192, 206, 207 |
| 19 | Target `server`: `shard: [parity, a, b]`, `server-shards.sh check`, own Postgres, `-race` | Target branch | TRUE | target lines 251, 272, 275, 286 |
| 20 | The 40P01 reason | Target branch | TRUE | target lines 238 to 240 |
| 21 | Target `coverage`: `continue-on-error: true` | Target branch | TRUE | target line 321 |
| 22 | Target `backend-gate`: old display name, needs three, `if: always()`, fails unless each is `success` | Target branch | TRUE | target lines 379 to 400 |
| 23 | `coverage` and `frontend-lint-test` are not in the gate | Target branch | TRUE | `needs: [frontend-build, backend, server]` |
| 24 | Eight jobs at the target | Target branch | TRUE | recount |
| 25 | At the pin, one `backend` job, no shards, no gate | Open questions | TRUE | pin file |
| 26 | Five jobs at the pin and their lines | Rule 5 | TRUE | recount |
| 27 | `needs: frontend-build` at line 118 | Rule 6 | TRUE | line 118 |
| 28 | The test database URL | Configuration | TRUE | line 181 (the note cites 178, the step's first line) |

## Gap list

1. Neither state runs `npm run test:e2e:csp`. Still not said here (first review, gap 8).
2. Target: the `server` job's 35-minute timeout and the JSON artifacts are not stated (first review, gap 7).
3. The exercise step's other calls (first review, gap 5).

## Required fixes (wording)

1. Rule 24. Old: `npm run test:e2e (the mobile-layout suite, #296)` New:
   `npm run test:e2e (the whole Playwright suite; the step is still named "E2E (mobile layout — #296)")`
2. Rule 18. Old: `The image job also always prints the container logs and tears the container down.`
   New: `The image job also always prints the logs of the main container (ghd-ci-app) and removes all three containers and the network.`

## What I could not check

- No workflow was run. `scripts/ci/server-shards.sh` (target only) was not read.

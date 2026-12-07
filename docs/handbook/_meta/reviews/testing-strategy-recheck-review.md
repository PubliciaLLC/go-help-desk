---
title: "Review: testing-strategy (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: testing-strategy (recheck)

Second-pass accuracy review of the note `testing-strategy` (folder `80-testing`) at the pinned
commit, after the fixes for the first review (`testing-strategy-review`). Read against
`.github/workflows/ci.yml` (pin and `origin/v1.3.0-beta`), `.github/workflows/pr-test-guard.yml`,
`docker/docker-compose.test.yml`, `backend/internal/testutil/testdb.go`, `frontend/vite.config.ts`,
`frontend/src/test/setup.ts`, `frontend/package.json` and `.claude/CLAUDE.md` as tracked at the pin.
The note was not edited.

## Summary verdict

**PASS.** 24 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

The four wrong claims of the first review are gone. The note now says which CI it describes: Rule 4
is marked as the state at the pin, with one sentence on the three sharded jobs of
`origin/v1.3.0-beta`, which is true of that branch (`server` job, `matrix.shard: [parity, a, b]`).

## Recount

| Count | Note | Recount | Verdict |
|---|---|---|---|
| Go test files | 984 | 984 | TRUE |
| `func Test...` | 5,252 plus one `TestMain` (5,253 matches) | 5,253 matches, 1 `TestMain` | TRUE |
| Fuzz; Benchmark and Example | 3; 0 | 3; 0 | TRUE |
| Files importing testify | 897 of 984 | 897 (all 897 import `testify/require`) | TRUE |
| Vitest files | 313 (251, 62) | 313 (251 `.tsx`) | TRUE |
| Playwright spec files | 28 and 4 | 28 and 4 | TRUE |
| Playwright `test(` / `test.describe(` | 213 (218) / 85 | 213 (218) / 85 | TRUE |
| Vitest call sites | 2,922 | 2,922 | TRUE |
| `internal/server` test files | 463 | 463 | TRUE |

## First-round findings

| First-round finding | State now | Is the fix true? |
|---|---|---|
| Open question 1: CLAUDE.md not versioned, recommends `--profile test` (WRONG x2) | deleted | yes. `.claude/CLAUDE.md` at the pin has `./scripts/test-db.sh test` and no `profile test` |
| "about 300" Playwright call sites (WRONG) | 213 and 85 | yes |
| Diagram edge `G1 --> B2` (WRONG) | removed; the caption says the guards have no edge | yes. Edges left: `F1 --> B1`, `B1 --> B2 --> B3 --> B4`, `F2 --> F3 --> F4` |
| 5,253 includes `TestMain` (IMPRECISE) | split | yes |
| The 2,598 line (UNVERIFIABLE) | dropped | yes |
| Open questions 2 and 3 uncited | cite `.claude/CLAUDE.md`, sections "Test style" and "Test location" | yes; both headings exist at the pin (lines 181 and 177) |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | Unit tests at `ci.yml:173`, before the database | Rule 3 | TRUE | line 173 `go test ./...`; 176 starts the database |
| 2 | Lines 176 and 185 | Rule 4 | TRUE | compose `up -d --wait`; `go test -race -timeout 20m ./...` |
| 3 | On `origin/v1.3.0-beta` the server tests run as three sharded jobs | Rule 4 | TRUE | target `ci.yml` lines 242 to 251 |
| 4 | Lines 69, 72, 80; `package.json:10` | Rule 6 | TRUE | `npm run lint`, `npm test`, `npm run test:e2e`; `"test": "vitest run"` |
| 5 | Lines 103 and 118 | Rule 7 | TRUE | `npm run build`; `needs: frontend-build` |
| 6 | The guard is called at `pr-test-guard.yml:60` | Rule 2 | TRUE | line 60 |
| 7 | The skip is in `NewDB` | Rule 5 | TRUE | `t.Skip(...)` at line 31 |
| 8 | `retries: 0` | Rule 9 | TRUE | config |
| 9 | jsdom, with a setup file that unmounts | Rule 10 | TRUE | `environment: 'jsdom'`; `afterEach(cleanup)` |
| 10 | PostgreSQL 17 | Lead | TRUE | `postgres:17-alpine` |
| 11 | Port on `127.0.0.1` only (line 39); tmpfs (line 43) | Security notes | TRUE | both lines |
| 12 | The caption: `ci.yml:45` and `:118` | Flows | TRUE | first job; `needs` |
| 13 | DESIGN.md "9. Tests" defers to CLAUDE.md | Rule 1 | TRUE | DESIGN.md line 10897 |
| 14 | 897 of 984 test files import testify's `require` | Open questions | TRUE | recount |
| 15 | No workflow at the pin runs the CSP suite | Open questions | TRUE | no `e2e:csp` in `.github/workflows` |

(The nine recount lines are the other nine claims.)

## Gap list

Unchanged from the first review and minor: the run commands are not in one place; the parity
goldens and the colour and markup guards named in the lead have no rule of their own; the cost of
`-race` is not stated.

## Required fixes

None.

## What I could not check

- No suite was run.

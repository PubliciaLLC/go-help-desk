---
title: Review of website-and-openapi-sync
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of website-and-openapi-sync

Accuracy review of the note `website-and-openapi-sync` (folder `70-operations`), read against
`.github/workflows/site-openapi.yml`, `CONTRIBUTING.md` (section "The website's copy of the API
description") and `backend/internal/server/openapi_spec_test.go` at the pinned commit. Reviewer:
Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 36 claims checked: 0 wrong, 2 imprecise, 0 unverifiable (6%).

The gate, the verify job and the publish loop are described as the workflow runs them. Every line
citation was opened. The spec tests the workflow runs were run without a database
(`go test -count=1 -run 'TestOpenAPISpec|TestDiffRoutes|TestCallerSentence' ./internal/server`)
and pass at the pin, as the note says. The security notes are true.

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Nothing happens unless both variables are set; the gate writes a notice | Rule 1 | TRUE | lines 11, 92 to 93, `skip()` | none |
| 2 | Triggers: `main` and `v[0-9]*-beta` with a `paths` filter; tags `v[0-9]*` without a hyphen; by hand | Rule 2 | TRUE | lines 44 to 52 | none |
| 3 | A branch push runs only for the source branch | Rule 3 | TRUE | lines 95 to 98 | none |
| 4 | A tag must be `v<line>.<n>` and an ancestor of `origin/<source>` | Rule 4 | TRUE | lines 99 to 119 | none |
| 5 | `verify` runs the three-pattern `go test`; `publish` needs it | Rule 5 | TRUE | lines 142, 145 | none |
| 6 | `publish` holds `contents: write`, checks out the site branch, needs `scripts/openapi-sync.sh` there | Rule 6 | IMPRECISE (A) | true; `contents: write` is line 149, the note cites 150 | see A |
| 7 | Up to three attempts, each from a fresh reset | Rule 7 | TRUE | lines 168 to 172, 213 to 216 | none |
| 8 | Skips when the pin already descends from this commit | Rule 8 | TRUE | line 175 | none |
| 9 | A tag pins only a descendant of the current pin | Rule 9 | TRUE | lines 182 to 186 | none |
| 10 | Commits as `github-actions[bot]`; message names the ref and eight characters | Rule 10 | TRUE | lines 166 to 167, 203 | none |
| 11 | "A tag always writes the commit that records the pin" | Rule 11 | IMPRECISE (B) | not when the site already serves the spec at that commit (line 189), nor when Rules 8 or 9 stop it | see B |
| 12 | No concurrency group, on purpose | Rule 12 | TRUE | lines 54 to 62 | none |
| 13 | Every `${{ }}` value goes through `env` | Rule 13 | TRUE | lines 40 to 42, 75 to 77, 150 to 151 | none |
| 14-18 | Edge cases 1 to 5 | Edge cases | TRUE | lines 96, 48, 101, 111, 119; `TestOpenAPISpec_CoversEveryRoute` exists | none |
| 19 | Flowchart | Flows | TRUE | see Diagram check | none |
| 20-23 | Concepts: source branch, site branch, pin, release line | Concepts | TRUE | lines 3 to 21, 105, 173 | none |
| 24 | Two variables, read in the gate | Configuration | TRUE | lines 76 to 77 | none |
| 25-27 | Three security notes | Security notes | TRUE | lines 31 to 34, 153 to 154 | none |
| 28 | `TestOpenAPISpec_CoversEveryRoute`: every route has an operation, wildcard routes must be listed, a route outside `/api/` and `/health` is reported | Tests | TRUE | test body | none |
| 29 | `TestOpenAPISpec_IsWellFormed` exists | Tests | TRUE | line 597 of the test file | none |
| 30 | `TestDiffRoutes`: method, path, handler name, renamed parameter | Tests | TRUE | the nine table cases | none |
| 31 | `TestCallerSentence` exists | Tests | TRUE | line 564 | none |
| 32 | The pattern also matches the other `TestOpenAPISpec_` tests "in the file" | Tests | TRUE | 14 in the file; it also matches 3 in two other files of the package (`openapi_settings_values_test.go`, `openapi_audit_provenance_test.go`) | none |
| 33 | The four pass without a database at the pin | Tests | TRUE | run by this review: `ok` | none |
| 34 | No test pins the gate's rules | Tests | TRUE | none found | none |
| 35 | `CONTRIBUTING.md` describes the process | Spec line | TRUE | section read | none |
| 36 | The served copy is `docs/openapi/openapi.yaml` on the site branch | Interfaces | TRUE | lines 3 to 6 | none |

## Gap list

1. Tag pushes ignore the `paths` filter, so every release tag starts the workflow (workflow lines
   36 to 38). Rule 2 reads as if the filter applied to tags too.
2. `workflow_dispatch` works only once the file is on the default branch, and a manual run from
   `main` is then skipped by the gate unless `main` is the source branch. Rule 2 says "from
   `main`" without the consequence.
3. How the release line is read: `sed` takes `major.minor` from a source name of the form
   `v<major>.<minor>.<anything>`; a source branch not of that form means no tag can pin.
4. The two calls the publish loop makes: `scripts/openapi-sync.sh pull "$GITHUB_SHA" "$GITHUB_REF_NAME"`,
   then `scripts/openapi-sync.sh check`. The diagram names them; no rule does.
5. The retry sleeps 5, 10 and 15 seconds.
6. The `verify` job needs no frontend build because `internal/ui/dist/index.html` is tracked
   (workflow lines 127 to 129). A rebuilder would otherwise expect the build to fail.
7. `CONTRIBUTING.md` says: at the start of each minor version, point both variables at the new
   branches. The note omits this maintenance step.

## Diagram check

One flowchart, ten nodes. Gate, verify, publish, the two stop conditions and the retry are in
the order of the file. The node "pin is newer" covers Rule 8; Rule 9 (a tag that does not descend
from the pin) is not drawn. Acceptable, but a line for it would be better.

## Open questions check

Both are real. `scripts/openapi-sync.sh` is not in this repository (`ls scripts` at the pin). The
gate has no test.

## Required fixes

1. Rule 11. Old: `A tag always writes the commit that records the pin.` New:
   `A tag writes a commit that moves the pin even when the spec is unchanged, unless the site already serves the spec at that commit or Rules 8 or 9 stop it.`
2. Rule 6: cite line 149 for `contents: write`.
3. Rule 2: add `Tag pushes ignore the paths filter, so every release tag starts the workflow.`

## What I could not check

- The site branch and its `scripts/openapi-sync.sh` are outside this repository.
- The workflow was not run.

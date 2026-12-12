---
title: Website and OpenAPI sync
type: note
area: operations
owner_area: ops
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - .github/workflows/site-openapi.yml
  - docs/api/openapi.yaml
  - backend/internal/server/openapi_spec_test.go
design_sections: []
migrations: []
openapi_tags: []
aliases: [site-openapi, openapi sync, website copy, API reference]
---
# Website and OpenAPI sync

How the API description in `docs/api/openapi.yaml` reaches the project website. The website keeps its
own byte-identical copy on a separate site branch, pinned to the app commit it came from. The
`site-openapi` workflow writes that copy. Nobody copies the file by hand.

**Spec:** `DESIGN.md` has no section on the website. The workflow file and `CONTRIBUTING.md`, section
"The website's copy of the API description", describe the process. DESIGN.md wins on conflict.

## Scope

In: the `site-openapi` workflow; the two repository variables that choose the branches; the release-tag
rule; the spec tests that gate the publish.

Out: the content of the OpenAPI file ([[api-conventions]] and the `50-api` notes); the site branch's own
files, which are not in this repository; the release workflow ([[release-process]]).

## Concepts

- **Source branch**: the code branch that feeds the site, set by the variable `SITE_OPENAPI_SOURCE`.
- **Site branch**: the branch the workflow commits to, set by `SITE_OPENAPI_BRANCH`. It serves `docs/openapi/openapi.yaml` and `docs/openapi/SOURCE`.
- **Pin**: the first line of `docs/openapi/SOURCE` on the site branch, which is the app commit the served spec came from.
- **Release line**: the `major.minor` of the source branch. For `v1.3.0-beta` it is `1.3`.

## Data

Not applicable: the workflow writes two files to the site branch, not to any database.

## Rules

1. The workflow does nothing unless both repository variables are set. The `gate` job then writes a notice to the run summary and skips the rest. (src: .github/workflows/site-openapi.yml:11) (src: .github/workflows/site-openapi.yml:92)
2. The workflow runs on pushes to `main` and to branches matching `v[0-9]*-beta`, when the spec or the workflow file changes, and on tags matching `v[0-9]*` that have no hyphen. Tag pushes ignore the `paths` filter, so every release tag starts the workflow. It can also be started by hand (`workflow_dispatch`), which works only once the file is on `main`; a manual run from a branch is then gated like a push, so it proceeds only when that branch is the source branch. (src: .github/workflows/site-openapi.yml:44) (src: .github/workflows/site-openapi.yml:36) (src: .github/workflows/site-openapi.yml:52) (src: .github/workflows/site-openapi.yml:95)
3. A branch push runs only when the branch is the source branch. Any other branch is skipped, so the 1.2 line on `main` cannot overwrite the 1.3 site. (src: .github/workflows/site-openapi.yml:96) (src: .github/workflows/site-openapi.yml:12)
4. A tag runs only when it has the form `v<line>.<n>`, where `<line>` is the source branch's `major.minor`, and only when its commit is an ancestor of `origin/<source>`. Pre-release tags are skipped. (src: .github/workflows/site-openapi.yml:99) (src: .github/workflows/site-openapi.yml:113) (src: .github/workflows/site-openapi.yml:118)
5. The `verify` job runs `go test -count=1 -run 'TestOpenAPISpec|TestDiffRoutes|TestCallerSentence' ./internal/server`, and the publish job needs it to pass. (src: .github/workflows/site-openapi.yml:142) (src: .github/workflows/site-openapi.yml:145)
6. The publish job holds `contents: write`, checks out the site branch, and requires `scripts/openapi-sync.sh` to exist on that branch. The script is not in this repository. (src: .github/workflows/site-openapi.yml:149) (src: .github/workflows/site-openapi.yml:162)
7. The publish job retries a rejected push up to three times, each time from a fresh reset to the site branch. (src: .github/workflows/site-openapi.yml:168) (src: .github/workflows/site-openapi.yml:214)
8. The publish job skips when the site branch is already pinned to a commit that descends from the current commit. Re-running an old run cannot move the site back. (src: .github/workflows/site-openapi.yml:175)
9. A tag publish moves the pin only forward: it runs only when the tag's commit descends from the current pin. (src: .github/workflows/site-openapi.yml:182)
10. The workflow commits as `github-actions[bot]`, and writes only the two files in `docs/openapi/`. The commit message names the ref and the first eight characters of the commit. (src: .github/workflows/site-openapi.yml:166) (src: .github/workflows/site-openapi.yml:202)
11. A branch push that changes only the workflow file, or merges `main` in, leaves the site branch as it is. A tag writes a commit that moves the pin even when the spec is unchanged, unless the site already serves the spec at that commit or Rules 8 or 9 stop it. (src: .github/workflows/site-openapi.yml:196)
12. The workflow has no concurrency group, on purpose. The comment says that a cancelled run could hold the spec change that would then wait for the next push. (src: .github/workflows/site-openapi.yml:54)
13. The workflow passes every `${{ }}` value to the shell through `env`, and runs only on refs maintainers push, so no untrusted input reaches the script text. (src: .github/workflows/site-openapi.yml:40)

## Edge cases

1. A branch push to a branch other than the source, for example `main` while the source is `v1.3.0-beta`: skipped with a notice. (src: .github/workflows/site-openapi.yml:96)

> [!question] No test pins edge case 1. The branch rule is in the workflow's own `skip` call.

2. A pre-release tag `v1.3.0-rc.1`: skipped, because the tag filter and the gate both exclude it. (src: .github/workflows/site-openapi.yml:48) (src: .github/workflows/site-openapi.yml:101)
3. A tag `v1.2.1` on a 1.3 source: skipped, because it is not on the `1.3` line. (src: .github/workflows/site-openapi.yml:111)
4. A release tag whose commit is not on the source branch: skipped. (src: .github/workflows/site-openapi.yml:119)
5. A spec that fails `TestOpenAPISpec_CoversEveryRoute`: `verify` fails, and nothing is published. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute)

## Flows

```mermaid
flowchart TD
    P["push: branch, tag, or manual run"] --> G{"gate: both variables set, and branch or tag is the one the site follows?"}
    G -->|no| S["notice in run summary, stop"]
    G -->|yes| V["verify: spec tests in internal/server"]
    V -->|fail| X["stop, nothing published"]
    V -->|pass| PB["publish: reset site branch, check pin"]
    PB -->|pin is newer| N["notice, stop"]
    PB -->|pin older| SY["openapi-sync.sh pull, then check"]
    SY --> C{"spec changed, or tag?"}
    C -->|no| N2["notice, stop"]
    C -->|yes| PU["commit to site branch and push, retry up to 3 times"]
```

The gate, the spec tests, and the publish on the site branch, in the order the workflow runs them. (src: .github/workflows/site-openapi.yml:71) (src: .github/workflows/site-openapi.yml:130) (src: .github/workflows/site-openapi.yml:144)

## Interfaces

### REST

The served copy is `docs/openapi/openapi.yaml` on the site branch. The source is `docs/api/openapi.yaml` in this repository, whose operations are named by `operationId`. The spec tests check it against the routes. (src: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute)

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

Repository variables, set in the repository's Actions settings. They are not in the repository:

| Variable | Meaning | Example |
|---|---|---|
| `SITE_OPENAPI_SOURCE` | the code branch that feeds the site | `v1.3.0-beta` |
| `SITE_OPENAPI_BRANCH` | the site branch the workflow writes | `v1.3.0-beta-web` |

Both are read in the gate job. Either one unset means nothing is written. (src: .github/workflows/site-openapi.yml:76)

## Events and audit

Not applicable: the workflow writes a commit to the site branch and a line to the run summary.

## Security notes

- The site branch is a staging branch. A commit made with `GITHUB_TOKEN` starts no workflow, so the site's own check does not run on it. The workflow runs that check itself before it pushes. (src: .github/workflows/site-openapi.yml:31)
- A production site is promoted by a human pull request, not by this workflow. (src: .github/workflows/site-openapi.yml:31)
- The workflow runs the site branch's `scripts/openapi-sync.sh`, which is not reviewed in this repository. The comment says the script is the site branch's own. (src: .github/workflows/site-openapi.yml:153)

## Tests that pin it

- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute`: every route on the router has a spec operation, except the listed wildcard routes; a route outside `/api/` and `/health` is reported.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_IsWellFormed`: the spec is well formed.
- `backend/internal/server/openapi_spec_test.go#TestDiffRoutes`: the router and the spec agree on method, path and handler name (`x-ghd-handler`), and a renamed path parameter is reported as a difference.
- `backend/internal/server/openapi_spec_test.go#TestCallerSentence`: the sentence the spec uses for a set of roles, with and without a second factor and for machine callers.

The workflow runs these four with the `-run` pattern `TestOpenAPISpec|TestDiffRoutes|TestCallerSentence`, which also matches the other `TestOpenAPISpec_` tests in the file. The bodies of the four are unchanged since the pin. At 638052e4bff7 the whole pattern passed in one `go test -count=1` run of `./internal/server`. The pattern also matches the test renamed since the pin, `TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes`, whose list gained one operation (`POST /api/v1/me/sessions/end-unverified`), and the test added since the pin, `TestOpenAPISpec_SettingsDumpRequiresOnlyWhatAKeyIsSent`, which checks that `GET /api/v1/admin/settings` requires no secret-flag key a machine credential is not sent (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_SettingsDumpRequiresOnlyWhatAKeyIsSent). No test pins the gate's branch and tag rules.

## Rebuild checklist

- [x] C1 Not applicable.
- [x] C2 Not applicable: the spec is described in the `50-api` notes.
- [x] C3 Not applicable.
- [x] C4 Repository variables listed under Configuration.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Not applicable.
- [x] C7 Not applicable.
- [x] C8 Tests named.
- [x] C9 Not applicable.
- [x] C10 Open questions flagged.
- [x] C11 The gate, verify and publish steps are stated here.

## Open questions

> [!question] The site branch's `scripts/openapi-sync.sh` is not in this repository, so the byte-identical copy cannot be checked from here. Where is it kept, and is it reviewed?

> [!question] The branch and tag rules in the gate have no test. Should the gate be tested, given that a wrong rule would publish an old spec?

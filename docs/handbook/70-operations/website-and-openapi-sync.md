---
title: Website and OpenAPI sync
type: note
area: operations
owner_area: ops
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - .github/workflows/site-openapi.yml
  - backend/internal/server/openapi*_test.go
  - backend/internal/testutil/dbenv/dbenv.go
  - backend/internal/version/version.go
design_sections: []
migrations: []
openapi_tags: []
aliases: [site-openapi, openapi sync, website copy, API reference]
---
# Website and OpenAPI sync

How the API description in `docs/api/openapi.yaml` reaches the project website. The website keeps its
own byte-identical copy on a separate site branch, pinned to the app commit it came from. The
`site-openapi` workflow writes that copy. Nobody copies the file by hand. The word "byte-identical" is
the workflow comment's and `CONTRIBUTING.md`'s; the script that writes the copy is not in this
repository (see Security notes), so the claim cannot be checked from here.

**Spec:** no section of `DESIGN.md` covers publishing the API description to the website. Its only website
heading, "Website screenshots", is about the colour scheme of the screenshots. The workflow's header
comment and `CONTRIBUTING.md` describe the process. (doc: CONTRIBUTING.md, section "The website's copy of the API description")

## Scope

In: the `site-openapi` workflow (three jobs: `gate`, `verify`, `publish`); the two repository variables
that choose the branches; the release-tag rule; the spec tests the `verify` job runs.

Out: the content of the OpenAPI file ([[api-conventions]], [[route-map]] and the `50-api` notes); the site
branch's own files, which are not in this repository; the release workflow ([[release-process]]); the
other CI workflows and the database guard those tests share ([[ci-pipelines]], [[test-guards]],
[[backend-integration-tests]]).

## Concepts

- **Source branch**: the code branch that feeds the site, set by the repository variable `SITE_OPENAPI_SOURCE` (example: `v1.3.0-beta`).
- **Site branch**: the branch the workflow commits to, set by `SITE_OPENAPI_BRANCH` (example: `v1.3.0-beta-web`). It serves `docs/openapi/openapi.yaml`, with `docs/openapi/SOURCE` beside it. (src: .github/workflows/site-openapi.yml:8) (src: .github/workflows/site-openapi.yml:10)
- **Pin**: the first line of `docs/openapi/SOURCE` on the site branch. It is the app commit the served spec came from. The publish job reads it with `sed -n 1p`. (src: .github/workflows/site-openapi.yml:5) (src: .github/workflows/site-openapi.yml:177)
- **Release line**: the `major.minor` of the source branch name. For `v1.3.0-beta` it is `1.3`. The gate reads it with `sed -n 's/^v\([0-9][0-9]*\.[0-9][0-9]*\)\..*/\1/p'`. (src: .github/workflows/site-openapi.yml:105)

## Data

Not applicable: the workflow writes files to the site branch, not to any database. The only state it keeps is the pin.

## Rules

1. The workflow does nothing unless both repository variables are non-empty. The `gate` job then calls its `skip` function. `skip` sets the job output `publish=false`, writes `::notice::site-openapi: nothing to do. <reason>` to the log and `site-openapi did nothing: <reason>` to the run summary, and exits 0, so the run is green and the later jobs are skipped. (src: .github/workflows/site-openapi.yml:86) (src: .github/workflows/site-openapi.yml:92) (src: .github/workflows/site-openapi.yml:132) (src: .github/workflows/site-openapi.yml:150)
2. The workflow starts on a push to `main` or to a branch matching `v[0-9]*-beta`, but only when the push changes `docs/api/openapi.yaml` or `.github/workflows/site-openapi.yml`; on a push of a tag matching `v[0-9]*` that does not match `v*-*`; and by hand (`workflow_dispatch`). The comment says the `paths` filter is not applied to tags, so every release tag starts it, and that a manual run works only once the file is on the default branch (`main`). A manual run on a branch or a tag is then judged by the gate exactly like a push of that ref. (src: .github/workflows/site-openapi.yml:43) (src: .github/workflows/site-openapi.yml:45) (src: .github/workflows/site-openapi.yml:48) (src: .github/workflows/site-openapi.yml:49) (src: .github/workflows/site-openapi.yml:52) (src: .github/workflows/site-openapi.yml:36)
3. For a branch ref, the gate proceeds only when `GITHUB_REF_NAME` equals `SITE_OPENAPI_SOURCE`. Any other branch is skipped with `<branch> is not the source branch (<source>).`, so the 1.2 line on `main` cannot overwrite the 1.3 site. (src: .github/workflows/site-openapi.yml:95) (src: .github/workflows/site-openapi.yml:12)
4. For a tag ref, the gate applies these checks in this order, and the first failure skips. (a) A tag name containing a hyphen is a pre-release tag: skip. (b) The release line must be readable from `SITE_OPENAPI_SOURCE` (it must start `v<major>.<minor>.`); otherwise no tag can pin the site and the gate says so. (c) The tag must start with `v<line>.`, for example `v1.3.`. (d) What follows the prefix must be only digits (`^[0-9]+$`), so `v1.3.0.1` is skipped and `v1.3.10` is accepted. (e) The tagged commit must be an ancestor of `origin/<source>` (`git merge-base --is-ancestor`). Then `publish=true`. The comment gives the reason for a rule instead of ancestry: this repository merges `main` forward into the release branch, so every older release tag is an ancestor of it, and ancestry cannot tell a v1.2.x hotfix from a 1.3 release. (src: .github/workflows/site-openapi.yml:99) (src: .github/workflows/site-openapi.yml:100) (src: .github/workflows/site-openapi.yml:105) (src: .github/workflows/site-openapi.yml:108) (src: .github/workflows/site-openapi.yml:113) (src: .github/workflows/site-openapi.yml:118) (src: .github/workflows/site-openapi.yml:15)
5. A ref that is neither a branch nor a tag is skipped with `unsupported ref type`. (src: .github/workflows/site-openapi.yml:121)
6. The `verify` job runs after `gate` and only when `publish` is `true`. It checks out the commit, sets up Go from `backend/go.mod`, and in `backend` runs `go test -count=1 -run 'TestOpenAPISpec|TestDiffRoutes|TestCallerSentence' ./internal/server`. The pattern is a substring match, so it selects 22 tests in three files (see Tests that pin it). The job sets `TEST_DATABASE_OPTIONAL: "1"` and starts no database. The comment gives the reason: none of the selected tests needs a database, and a future one must not break publishing. Neither a database nor a frontend build is needed because `backend/internal/ui/dist/index.html` is tracked in git, so the server package builds from a plain checkout. (src: .github/workflows/site-openapi.yml:130) (src: .github/workflows/site-openapi.yml:131) (src: .github/workflows/site-openapi.yml:132) (src: .github/workflows/site-openapi.yml:135) (src: .github/workflows/site-openapi.yml:136) (src: .github/workflows/site-openapi.yml:145) (src: .github/workflows/site-openapi.yml:146) (src: .github/workflows/site-openapi.yml:127)
7. The `publish` job runs after both `gate` and `verify` (`needs: [gate, verify]`) and only when `publish` is `true`, so a failed `verify` stops it. It holds `contents: write` (the workflow's default is `contents: read`), checks out the site branch with full history (`fetch-depth: 0`) and leaves the credentials persisted, because the push needs them. (src: .github/workflows/site-openapi.yml:64) (src: .github/workflows/site-openapi.yml:149) (src: .github/workflows/site-openapi.yml:152) (src: .github/workflows/site-openapi.yml:159) (src: .github/workflows/site-openapi.yml:157)
8. The publish job requires `scripts/openapi-sync.sh` on the site branch to be executable (`[ -x ... ]`). If it is not, the job fails (it does not skip) with `::error::<site branch> has no scripts/openapi-sync.sh; is SITE_OPENAPI_BRANCH a site branch?` The script is not in this repository. (src: .github/workflows/site-openapi.yml:166)
9. The job commits as `github-actions[bot]` with the address `41898282+github-actions[bot]@users.noreply.github.com`. (src: .github/workflows/site-openapi.yml:170) (src: .github/workflows/site-openapi.yml:171)
10. The job makes up to three attempts (`for attempt in 1 2 3`). Every attempt starts with `git fetch` of the site branch and `git reset --hard` to it, so a lost race is never a rebase conflict, and the guards in rules 11 and 12 are re-evaluated against the pin as it now stands. After a failed push it prints a message, sleeps `attempt * 5` seconds (5, 10, 15; the third sleep also happens before the error), and goes round again. After the third failure it prints `::error::could not push to <site branch> after 3 attempts` and exits 1. (src: .github/workflows/site-openapi.yml:172) (src: .github/workflows/site-openapi.yml:175) (src: .github/workflows/site-openapi.yml:176) (src: .github/workflows/site-openapi.yml:209) (src: .github/workflows/site-openapi.yml:216) (src: .github/workflows/site-openapi.yml:217) (src: .github/workflows/site-openapi.yml:219)
11. Newer-pin guard. The current pin `cur` is the first line of `docs/openapi/SOURCE`, or empty if the file cannot be read. When `cur` differs from `GITHUB_SHA` and `GITHUB_SHA` is an ancestor of `cur`, the site is already pinned to a newer commit: the job prints a notice and exits 0. So re-running an old run cannot move the site back. An empty `cur` makes `git merge-base --is-ancestor` fail ("Not a valid object name"), so an unreadable pin does not trigger this guard. (src: .github/workflows/site-openapi.yml:177) (src: .github/workflows/site-openapi.yml:179) (src: .github/workflows/site-openapi.yml:178)
12. Fast-forward guard for tags. When the ref is a tag, the pinned commit exists in the clone (`git cat-file -e "$cur^{commit}"`), and that pin is not an ancestor of `GITHUB_SHA`, the job prints a notice and exits 0. A tag therefore moves the pin only forward. A tag on the pinned commit itself passes (a commit is its own ancestor). With an empty or unknown pin the guard does not apply. This guard is not applied to branch pushes. (src: .github/workflows/site-openapi.yml:186) (src: .github/workflows/site-openapi.yml:183)
13. The job then runs `scripts/openapi-sync.sh pull "$GITHUB_SHA" "$GITHUB_REF_NAME"` and `scripts/openapi-sync.sh check`. With `set -eu`, a failure of either fails the job. The comment says `check` is the site's own `openapi-sync` check, which the site's workflow would have run if a commit made with `GITHUB_TOKEN` started a workflow. (src: .github/workflows/site-openapi.yml:191) (src: .github/workflows/site-openapi.yml:192) (src: .github/workflows/site-openapi.yml:31)
14. After `pull` and `check`, `git diff --quiet -- docs/openapi` decides what is written. (a) No difference in `docs/openapi`: the job prints `<site branch> already serves the spec at <sha>` and exits 0. (b) A branch push (the ref type is not `tag`) where `docs/openapi/openapi.yaml` is unchanged but the pin changed: the job restores `docs/openapi` with `git checkout`, prints `the spec is unchanged since the pin at <cur>; leaving <site branch> as it is`, and exits 0. So a push that only changed the workflow file, or merged `main` in, leaves the site branch alone. (c) Otherwise the job runs `git add docs/openapi` and commits. A tag therefore writes a commit that moves the pin even when the spec text is unchanged, unless (a), rule 11 or rule 12 stops it: the comment says a release tag is worth that commit because it records that the site is pinned to the release. (src: .github/workflows/site-openapi.yml:193) (src: .github/workflows/site-openapi.yml:200) (src: .github/workflows/site-openapi.yml:205) (src: .github/workflows/site-openapi.yml:197)
15. The commit message is `API reference: spec from <ref name> <first eight characters of the sha>`, with a second paragraph `Written by <server url>/<repository>/actions/runs/<run id>`. The job stages the whole directory `docs/openapi`; the comment says the bot writes only the two files in it, which the script decides and this repository cannot show. After a successful push the job appends `Pinned <site branch> to <sha> (<ref name>): <commit URL>` to the run summary. (src: .github/workflows/site-openapi.yml:205) (src: .github/workflows/site-openapi.yml:206) (src: .github/workflows/site-openapi.yml:209) (src: .github/workflows/site-openapi.yml:210) (src: .github/workflows/site-openapi.yml:174)
16. The workflow has no `concurrency` group, here or on the publish job, on purpose. The comment's reasons: GitHub keeps one running and one pending run per group and cancels an older pending one; runs queue in the order their `verify` jobs finish, not in commit order; so a newer pending run, or a tag run on an older commit, could cancel the run that carries a spec change, and the change would not reach the site until the next spec push. Racing publishes are safe without a group because of rules 10, 11 and 12: overlapping runs converge on the newest commit and nothing is cancelled. (src: .github/workflows/site-openapi.yml:54)
17. No `${{ }}` expression appears in a `run:` script at the pin. The expressions are in `env`, in job `outputs`, and in the `ref:` input of the checkout, and the scripts read environment variables. The workflow has no `pull_request` trigger. The comment states the consequence: no untrusted input reaches the script text. (src: .github/workflows/site-openapi.yml:40) (src: .github/workflows/site-openapi.yml:43) (src: .github/workflows/site-openapi.yml:76) (src: .github/workflows/site-openapi.yml:155) (src: .github/workflows/site-openapi.yml:161)

## Edge cases

1. A push to a branch other than the source, for example `main` while the source is `v1.3.0-beta`: the workflow starts (if the paths match) and the gate skips it with a notice. (src: .github/workflows/site-openapi.yml:96)
2. A source branch whose name does not match `main` or `v[0-9]*-beta` never starts the workflow on a push, because the `on.push.branches` filter is checked before the gate. A manual run on that branch can then publish. So can a release tag `v<line>.<n>` cut on it, when the branch name starts `v<major>.<minor>.` (rule 4): the tag trigger has no branch filter. (src: .github/workflows/site-openapi.yml:45)
3. A pre-release tag `v1.3.0-rc.1` never starts the workflow, because the tag filter excludes `v*-*`; if it did start (a manual run on the tag), the gate skips it. (src: .github/workflows/site-openapi.yml:48) (src: .github/workflows/site-openapi.yml:100)
4. A tag `v1.2.1` on a 1.3 source: skipped, because it does not start with `v1.3.`. A tag `v1.30.1` is skipped for the same reason (the prefix ends in a dot). (src: .github/workflows/site-openapi.yml:108) (src: .github/workflows/site-openapi.yml:109)
5. A release tag whose commit is not on the source branch: skipped with `cut release tags on the release branch`. (src: .github/workflows/site-openapi.yml:118)
6. `SITE_OPENAPI_SOURCE` that is not `v<major>.<minor>.*` (for example `main`): branch pushes to it still publish, and every tag is skipped with `cannot read a release line`. (src: .github/workflows/site-openapi.yml:106)
7. A spec for which any selected test fails (for example a route with no operation, see `TestOpenAPISpec_CoversEveryRoute`): `verify` fails and `publish` does not run, so the site keeps the previous spec. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute)
8. `info.version` in the spec differs from the application's version constant: `verify` fails. A release that bumps one must bump the other. At the pin both are `1.3.0`. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_FrameMatchesCode) (src: backend/internal/version/version.go#Version)
9. The site branch has no executable `scripts/openapi-sync.sh`: `publish` fails after `verify` passed (rule 8). (src: .github/workflows/site-openapi.yml:166)
10. Two runs overlap: the later one's guards read the pin the earlier one wrote (rule 10 re-resets each attempt) and stop with a notice if the pin is newer (rule 11). (src: .github/workflows/site-openapi.yml:176) (src: .github/workflows/site-openapi.yml:179)

## Flows

```mermaid
flowchart TD
    P["push (branch or tag) or manual run"] --> G{"gate: both variables set, and the ref is the source branch, or a v-line.n tag on the source?"}
    G -->|no| S["publish=false, notice and run summary, green run"]
    G -->|yes| V["verify: go test -run spec pattern, internal/server"]
    V -->|fail| X["publish does not run"]
    V -->|pass| E{"scripts/openapi-sync.sh executable on the site branch?"}
    E -->|no| ER["job fails with an error"]
    E -->|yes| L["attempt 1 to 3: fetch and reset to the site branch, read the pin"]
    L --> N{"pin newer than this commit?"}
    N -->|yes| N1["notice, exit 0"]
    N -->|no| T{"tag, and pin known, and pin not an ancestor of this commit?"}
    T -->|yes| N2["notice, exit 0"]
    T -->|no| SY["openapi-sync.sh pull, then check"]
    SY --> D{"anything changed in docs/openapi?"}
    D -->|no| N3["already serves it, exit 0"]
    D -->|yes| BR{"branch push and openapi.yaml unchanged?"}
    BR -->|yes| N4["restore docs/openapi, exit 0"]
    BR -->|no| C["git add docs/openapi, commit, push"]
    C -->|accepted| OK["summary line, exit 0"]
    C -->|rejected| R["sleep 5, 10 or 15 s, next attempt"]
    R -->|third attempt failed| F["error, exit 1"]
```

The gate, the spec tests and the publish on the site branch, in the order the workflow runs them. Rejected
pushes loop back to the fetch and reset (a lost race re-reads the pin). (src: .github/workflows/site-openapi.yml:71) (src: .github/workflows/site-openapi.yml:130) (src: .github/workflows/site-openapi.yml:148)

## Interfaces

### REST

None served. The served copy is `docs/openapi/openapi.yaml` on the site branch. The source is `docs/api/openapi.yaml` in this repository, whose operations are named by `operationId` (see [[api-conventions]]). The spec tests check it against the real router.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

Repository variables, set under the repository's Settings, Secrets and variables, Actions, Variables. They are not in the repository. (doc: CONTRIBUTING.md, section "The website's copy of the API description")

| Variable | Meaning | Example |
|---|---|---|
| `SITE_OPENAPI_SOURCE` | the code branch that feeds the site | `v1.3.0-beta` |
| `SITE_OPENAPI_BRANCH` | the site branch the workflow writes | `v1.3.0-beta-web` |

The gate reads both (`SOURCE` and `SITE_BRANCH` in its `env`); the publish job reads only `SITE_OPENAPI_BRANCH`. Either one empty means nothing is written. At the start of each minor version both are pointed at the new release branch and its site branch. (src: .github/workflows/site-openapi.yml:75) (src: .github/workflows/site-openapi.yml:154)

Other inputs: the workflow-level permission `contents: read`, and `contents: write` on `publish` only. The scripts read these variables that GitHub sets: `GITHUB_REF_TYPE`, `GITHUB_REF_NAME`, `GITHUB_SHA`, `GITHUB_OUTPUT`, `GITHUB_STEP_SUMMARY`, `GITHUB_SERVER_URL`, `GITHUB_REPOSITORY`, `GITHUB_RUN_ID`. The only variable the workflow sets for Go is `TEST_DATABASE_OPTIONAL=1` on the spec-test step. (src: .github/workflows/site-openapi.yml:64) (src: .github/workflows/site-openapi.yml:145)

## Events and audit

Not applicable: the workflow writes a commit to the site branch and lines to the run summary.

## Security notes

- The site branch is a staging branch. The comment says production is promoted by a human pull request, not by this workflow, and that a commit made with `GITHUB_TOKEN` starts no workflow, so the site's own check does not run on it. The workflow runs `scripts/openapi-sync.sh check` itself before it pushes. (src: .github/workflows/site-openapi.yml:31)
- The workflow runs the site branch's `scripts/openapi-sync.sh` with write credentials. That script is not reviewed in this repository; the comment says it is the site branch's own and that what runs with the credentials is not the source commit. `CONTRIBUTING.md` says the script documents the manual fallback (`pull`, `check`, `stale`). (src: .github/workflows/site-openapi.yml:157) (doc: CONTRIBUTING.md, section "The website's copy of the API description")
- The verify job holds `contents: read` only, runs no repository secret, and has no database. (src: .github/workflows/site-openapi.yml:64) (src: .github/workflows/site-openapi.yml:130)
- Untrusted input: see rule 17.

## Tests that pin it

The workflow's `-run` pattern `TestOpenAPISpec|TestDiffRoutes|TestCallerSentence` is an unanchored substring match. At the pin it selects 22 tests (counted by script over `internal/server/*_test.go`): 18 in `openapi_spec_test.go`, 3 in `openapi_settings_values_test.go`, 1 in `openapi_audit_provenance_test.go`. All 22 passed in one `go test -count=1` run with `CI=true`, no `TEST_DATABASE_URL` and no `TEST_DATABASE_OPTIONAL`, which also shows that none needs a database. A new test in the package whose name contains one of the three substrings joins the gate without a workflow change.

The tests, by what each guards:

- Routes against spec. `TestOpenAPISpec_CoversEveryRoute` builds the real router with `routeOnlyServer` (nil services), walks it, and compares it with the spec through `diffRoutes`: a served route with no operation fails; a spec operation the router does not serve fails; the spec's `x-ghd-handler` must equal the handler name the router uses; a wildcard route must be listed in `specExcludedRoutes` (empty at the pin); every route must be under `/api/` or be `/health`. The eight operations in `specOnlyRoutes` (`/.well-known/oauth-*`, `/oauth/register`, `/oauth/authorize`, `/oauth/token`, `/oauth/revoke`) are documented in the spec but served outside this router. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute)
- `TestOpenAPISpec_RootEndpointsAreWhatOAuthHandlerServes`: the operations in `specOnlyRoutes` are exactly the ones `OAuthHandler` serves, no more and no fewer. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RootEndpointsAreWhatOAuthHandlerServes)
- `TestDiffRoutes`: the comparison function `diffRoutes` itself, on small synthetic maps: agreement, a dropped operation, a dead path, a wrong method, a renamed path parameter (reported with the closest match), a wrong handler, a stale exclusion, an excluded but documented route, a stale spec-only entry, a spec-only but served route. (test: backend/internal/server/openapi_spec_test.go#TestDiffRoutes)
- `TestCallerSentence`: the helper `callerSentence` that builds the first sentence of an operation open to some roles only, with and without a second factor and for machine callers, and its answer for a name that is not a role. (test: backend/internal/server/openapi_spec_test.go#TestCallerSentence)
- `TestOpenAPISpec_IsWellFormed`: the document's own rules: `openapi` is 3.1.x, `info.title` and `info.version` are set, no top-level `security`, every `$ref` is local and resolves, no `nullable`, tags unique and described, `operationId` unique lowerCamelCase, one declared tag per operation, `x-ghd-handler` present, security stated, responses present, path parameters declared and required. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_IsWellFormed)
- `TestOpenAPISpec_FrameMatchesCode`: `info.version` equals `version.Version`, and the four security schemes (`sessionCookie`, `apiKey`, `oauthClient`, `guestToken`) match what the auth middleware implements. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_FrameMatchesCode)
- `TestOpenAPISpec_AuthMatchesRouter`: for each route, the spec's `security`, `x-ghd-roles`, `x-ghd-mfa`, caller sentence and `x-ghd-step-up` agree with what a probe measures the router admits. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_AuthMatchesRouter)
- The other topic tests in `openapi_spec_test.go`: `TestOpenAPISpec_WebhookEventEnumMatchesCode`, `TestOpenAPISpec_PasskeyRequiredIsDocumented`, `TestOpenAPISpec_SLAAlertsDocumented`, `TestOpenAPISpec_SAMLRequiredNotLoadedDocumented`, `TestOpenAPISpec_TicketListViews`, `TestOpenAPISpec_JSONBodiesListTheDecodersRefusals`, `TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes`, `TestOpenAPISpec_StepUpAndOriginAreInTheFrame`, `TestOpenAPISpec_AdminUserSummaryHasNoTheme`, `TestOpenAPISpec_SettingsDumpRequiresOnlyWhatAKeyIsSent` (a machine credential is not sent the SSO secret flags, so `GET /api/v1/admin/settings` must not require one) and `TestOpenAPISpec_IdempotencyKeyOnTheKeyedRoutesOnly` (the `Idempotency-Key` header is documented as one shared optional parameter, 1 to 128 visible ASCII characters, on `POST /api/v1/tickets` and `POST /api/v1/tickets/{id}/replies` only; their `201` carries the `Idempotent-Replayed` header, and their `400` and `422` descriptions name `invalid_idempotency_key` and `idempotency_key_reused`). Each pins a statement the spec makes against code. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_IdempotencyKeyOnTheKeyedRoutesOnly) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_SettingsDumpRequiresOnlyWhatAKeyIsSent) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes)
- `openapi_settings_values_test.go`: `TestOpenAPISpec_SettingsValuesDeclareTheChoiceSettings`, `TestOpenAPISpec_ItemVisibilityIsStated`, `TestOpenAPISpec_SettingsValuesDeclareTheCCSettings`. (test: backend/internal/server/openapi_settings_values_test.go#TestOpenAPISpec_SettingsValuesDeclareTheCCSettings) For the CC settings, see [[copy-recipients]].
- `openapi_audit_provenance_test.go`: `TestOpenAPISpec_AuditProvenanceDocumented`. (test: backend/internal/server/openapi_audit_provenance_test.go#TestOpenAPISpec_AuditProvenanceDocumented)
- The database guard that lets the step run with `CI=true` and no database: `dbenv.URL` fails a database test under `CI=true` unless `TEST_DATABASE_OPTIONAL=1`; the step sets it for any selected test that one day needs a database. (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide) (src: backend/internal/testutil/dbenv/dbenv.go#decide)
- The gate's branch and tag rules, and the publish job's guards, retry and commit rules (rules 1 to 5 and 8 to 15): nothing runs the workflow in a test.

> [!question] No test pins this.

> [!question] `specOAuthRoot`, the constant that gives the reason for the eight `specOnlyRoutes`, carries this comment in `openapi_spec_test.go`: "specOAuthRoot is why the MCP connection endpoints are specOnlyRoutes: they are served by OAuthHandler on the root mux (NewRootMux), beside /api and /mcp, and answer in the RFC 6749 error shape. TestOAuthHandler_RoutesAreTheSpec holds the two lists to each other." No function named `TestOAuthHandler_RoutesAreTheSpec` exists at the pin (a search of the repository finds only this comment). The comment above `TestOpenAPISpec_RootEndpointsAreWhatOAuthHandlerServes` reads: "The endpoints the spec documents outside /api are the ones OAuthHandler serves, no more and no fewer: specOnlyRoutes would otherwise let the spec describe a route that does not exist. The /mcp/ form of the protected resource metadata is the same document as /mcp's, which a path of the spec (no trailing slash) cannot spell, so both walk to one key."

## Rebuild checklist

To rebuild this, produce:

- [ ] A workflow `site-openapi` with triggers `push` (branches `main` and `v[0-9]*-beta`; tags `v[0-9]*` and `!v*-*`; paths the spec and the workflow file) and `workflow_dispatch`, workflow permission `contents: read`, no `concurrency` group, and no `pull_request` trigger.
- [ ] A `gate` job (full-depth checkout, `SOURCE` and `SITE_BRANCH` from the two repository variables) with the skip function and the checks of rules 1, 3, 4 and 5, and the output `publish`.
- [ ] A `verify` job that runs the spec-test command of rule 6 with `TEST_DATABASE_OPTIONAL=1`.
- [ ] A `publish` job with `contents: write`, a full-depth checkout of the site branch, the executable check, the bot identity, and the three-attempt loop of rules 10 to 15.
- [ ] On the site branch (outside this repository): `scripts/openapi-sync.sh` with `pull <sha> <ref>` and `check`, and `docs/openapi/SOURCE` whose first line is the pin.
- [ ] Two repository variables, `SITE_OPENAPI_SOURCE` and `SITE_OPENAPI_BRANCH`.

Observable behaviour that proves it:

- With either variable unset, a run is green, the log has `nothing to do`, and `verify` and `publish` are skipped.
- A push to a branch other than the source is skipped; a push to the source that changes the spec writes one commit to the site branch whose message starts `API reference: spec from <branch> <8 characters>`.
- Tags `v1.3.0` and `v1.3.10` pin (with source `v1.3.0-beta`, on that branch, descending from the pin); `v1.3.0-rc.1`, `v1.2.1`, `v1.30.1` and `v1.3.0.1` do not.
- Re-running an older run after a newer one pinned changes nothing.
- A spec with an operation the router does not serve, or a different `info.version`, publishes nothing.

## Open questions

- The site branch's `scripts/openapi-sync.sh` and its `docs/openapi/SOURCE` format are not in this repository at the pin, so this note cannot state what `pull` and `check` do, or check that the served copy is byte-identical.

---
title: Release process
type: note
area: operations
owner_area: ops
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - .github/workflows/release.yml
  - scripts/ci/start-smoke-postgres.sh
  - scripts/image-tags.sh
  - scripts/image-tags-test.sh
  - backend/internal/version/version.go
  - backend/internal/version/version_test.go
  - backend/Dockerfile
  - docker/docker-compose.yml
  - docker/docker-compose.build.yml
  - docker/.env.example
  - backend/internal/config/compose_env_test.go
design_sections: []
migrations: []
openapi_tags: []
aliases: [release, release workflow, image tags, ghcr]
---
# Release process

How a version becomes a published image. A push to a release branch or a tag runs the Release
workflow, which decides the tags, builds the image once for the runner and runs it against a fresh
Postgres, and only then logs in to GitHub Container Registry and publishes the image for two
architectures. The version the server reports is a package variable in the code, and nothing in the
release build overrides it.

**Spec:** `DESIGN.md` has no release section. The release facts here come from the workflow, its
scripts and the version package, which are the authority. DESIGN.md wins on conflict.

## Scope

In: the Release workflow (`.github/workflows/release.yml`), the tag rules in `scripts/image-tags.sh`
and their assertions in `scripts/image-tags-test.sh`, the version variable and its two tests, and the
places a maintainer must keep in step with the version.

Out: the CI jobs that build the image on pull requests ([[ci-pipelines]]); the Dockerfile stages and the
Compose files that pull the image ([[docker-and-compose]]); the OpenAPI copy the site workflow pins on
release tags ([[website-and-openapi-sync]]); the upgrade a person does ([[upgrade-and-rollback]]); the
opt-in check that tells an administrator a newer release exists ([[update-check]]); the package map of
the version package ([[pkg-version]]).

## Concepts

- **Release tag**: a git tag `vX.Y.Z` (a release) or `vX.Y.Z-identifier` (a prerelease), pushed by a maintainer.
- **Release branch**: a branch whose name matches `v[0-9]*-beta` and holds no slash (for example `v1.3.0-beta`). A push to it publishes the moving `:edge` tag. The branch is renamed each cycle (`v1.3.0-beta`, then `v1.4.0-beta`), so the rule is a pattern. `.github/dependabot.yml` names the branch itself in `target-branch`, four times: change it with the rename, on `main`, which is where GitHub reads the file.
- **Moving tag**: `:edge` and `:latest` are overwritten by each push that qualifies. A prerelease never moves `:latest`.
- **Smoke image**: the image `ghd:release-smoke`, built for the runner's own architecture, loaded into the runner's local Docker and started once. It is never pushed.
- **Published image**: the separate multi-architecture build that `docker/build-push-action` pushes after the login.

## Data

Not applicable: a release writes no database rows.

## Rules

1. The Release workflow (`name: Release image`, one job `publish` on `ubuntu-latest`) runs on pushes to branches matching `v[0-9]*-beta` and on tags matching `v*`, and on nothing else. It never runs for a pull request, which is why it may hold `packages: write` (the workflow-level permissions are `contents: read`, `packages: write` and `actions: read`; the last lets a tag run ask whether CI passed (in `release.yml`, added after this note's `verified_at`)). The header comment gives the reason: `ci.yml` runs on `pull_request` to test contributor code, so its token is read-only and it holds no secrets. (src: .github/workflows/release.yml:15) (src: .github/workflows/release.yml:29)
2. Concurrent runs for one ref queue and are not cancelled (`group: release-${{ github.ref }}`, `cancel-in-progress: false`), so a tag is never left half-updated. Runs for different refs have different groups and can run side by side. (src: .github/workflows/release.yml:25)
3. The steps run in this order: checkout; `scripts/image-tags-test.sh`; the CI check, the version check and the placeholder check (tags only); the tag decision; QEMU and Buildx setup; the smoke build; Postgres start; the smoke run; the registry login; the publish build; a log line of what was published. A failure before the login publishes nothing and uses no registry credential. The login step names `secrets.GITHUB_TOKEN`; the only other step that uses the token is the CI check, which passes `github.token` to `gh` (in `release.yml`, added after this note's `verified_at`). On a tag, "CI passed on this commit" fails unless `ci.yml` has a successful **push** run for the tagged commit (a pull request run tests the merge commit, so it does not count), and "The tag matches the version in the code" fails unless `version.go` holds the line `var Version = "<tag without v>"` (in `release.yml`, added after this note's `verified_at`). `ci.yml` cancels superseded runs, so a commit followed quickly by another has no successful push run until that run is re-run; re-run the release job afterwards. (src: .github/workflows/release.yml:41) (src: .github/workflows/release.yml:145)
4. On a tag ref (`startsWith(github.ref, 'refs/tags/v')`), the workflow runs `git grep -n` for a placeholder advisory identifier (the string `GHSA-` immediately followed by `TODO`) over the pathspec `docs SECURITY.md`, and fails with `::error::` text if any tracked file matches. The pathspec `docs` is the whole `docs` tree, so it includes `docs/handbook`: a handbook note that writes the placeholder out in full fails a tag run. The comment says the upgrade notes carry the placeholder link until the advisory exists. (src: .github/workflows/release.yml:46)
5. The image name is `ghcr.io/` plus the repository's owner and name in lower case (`tr '[:upper:]' '[:lower:]'` on `GITHUB_REPOSITORY`), because the registry rejects an uppercase path and the organisation name contains capitals. (src: .github/workflows/release.yml:60)
6. The tag list is `scripts/image-tags.sh <image> <GITHUB_REF_TYPE> <GITHUB_REF_NAME> <all tags>`, its lines joined with commas. The fourth argument is every tag of the repository, one per line, from `git ls-remote` (in `release.yml`, added after this note's `verified_at`). A branch push publishes only `<image>:edge`, and only when the branch name matches `v[0-9]*-beta`; a name containing `/` is refused first, because a shell `case` glob lets `*` match `/` and the workflow's branch filter does not. Any other branch exits 1 with `does not publish` on stderr and prints nothing. (src: .github/workflows/release.yml:61) (src: scripts/image-tags.sh#"only v*-beta owns :edge") (src: scripts/image-tags-test.sh#"feature/v1.3.0-beta v1/x-beta")
7. A release tag `vX.Y.Z` publishes `X.Y.Z`, plus `X.Y` (the version with its last component cut off) when it is the highest `X.Y.Z` tag of that line, plus `latest` when it is the highest `X.Y.Z` tag of all. The moving tags only move forward: a patch to an older line leaves `latest` alone, a re-run of an old release moves neither, and with no tag list neither moves. Versions compare as numbers and prereleases are ignored (in `scripts/image-tags.sh`, added after this note's `verified_at`). (src: scripts/image-tags.sh#"${image}:${version%.*}") (src: scripts/image-tags-test.sh#"a patch release moves major.minor and latest")
8. A prerelease tag `vX.Y.Z-identifier` publishes its own exact name only. It never moves `X.Y` or `latest`. The identifier may hold letters, digits, dots and hyphens and may not be empty. (src: scripts/image-tags.sh#"[0-9A-Za-z.-]+$") (src: scripts/image-tags-test.sh#"a beta publishes its own name and nothing else")
9. A tag whose version (the name without its leading `v`) is neither `X.Y.Z` nor `X.Y.Z-identifier` is refused: the script writes four lines to stderr starting `image-tags: refusing to publish for tag` and exits 1, the step fails, and nothing is published. The patterns are `^[0-9]+\.[0-9]+\.[0-9]+$` for a release and `^[0-9]+\.[0-9]+\.[0-9]+-[0-9A-Za-z.-]+$` for a prerelease. Build metadata (`+`) is refused, for two reasons given in the script's comment: `+` is not a legal Docker tag character, and `${version%.*}` would compute the `X.Y` tag from inside the metadata. (src: scripts/image-tags.sh#"refusing to publish for tag") (src: scripts/image-tags-test.sh#"build metadata is refused")
10. The smoke build is `docker/build-push-action` (pinned to a commit, v6.19.2) with `context: .` (the repository root), `file: backend/Dockerfile`, `push: false`, `load: true`, tag `ghd:release-smoke`, and the GitHub Actions cache (`cache-from: type=gha`, `cache-to: type=gha,mode=max`). With no `platforms:` it builds for the runner only, because a multi-platform build cannot be loaded into the local image store. The published image is a second build from the same Dockerfile and the same cache, so the two share every layer but are not the same build. The comment gives the reason for running it at all: publishing an image that has never been run is how a start-up failure reaches users instead of CI. (src: .github/workflows/release.yml:75)
11. The Postgres start runs `scripts/ci/start-smoke-postgres.sh ghd-rel` (shared with `ci.yml`, added after this note's `verified_at`), which creates the Docker network `ghd-rel` and runs `postgres:17-alpine` as `ghd-rel-db` with `POSTGRES_DB`, `POSTGRES_USER` and `POSTGRES_PASSWORD` all `helpdesk`. It then runs `psql -U helpdesk -d helpdesk -c 'SELECT 1'` through `docker exec` up to 90 times, one second apart, and counts consecutive successes: any failure resets the count to zero, and three in a row end the wait. If three in a row are never reached the step prints `::error::postgres never became reliably ready`, prints the container log and fails. The script's comment says `pg_isready` also answers for the temporary server `initdb` runs, so one success can be followed by the real server restarting and refusing connections. (src: .github/workflows/release.yml:86)
12. The smoke run starts `ghd:release-smoke` as `ghd-rel-app` on the `ghd-rel` network with host port 8088 mapped to container port 8080, and these variables: `DATABASE_URL` (`postgres://helpdesk:helpdesk@ghd-rel-db:5432/helpdesk?sslmode=disable`), `BASE_URL` (`http://localhost:8088`), `SESSION_SECRET` and `JWT_SECRET`. It polls `curl -fsS --max-time 2 http://127.0.0.1:8088/health` up to 60 times, one second apart. Each failed poll that finds the container no longer running prints `::error::the container exited before serving`, prints its log and fails. If 60 polls pass without an answer it prints `::error::the image never served /health`, prints the log and fails. Success is any answer curl accepts (`-f` fails on HTTP 400 and above), and the step prints `the image starts and serves`. (src: .github/workflows/release.yml:114)
13. A passing smoke run proves the image starts: the binary derives its secrets key, migrates the empty database, opens the pool and listens. `run` calls `secretsKey` and `database.MigrateReport` before it calls `ListenAndServe`, so an answer from `/health` means the migrations ran to the end against the empty database. It does not prove anything about a first-run setup, an upgrade from an older schema, the antivirus scanner or mail: the step makes no other request, starts no ClamAV and sets no `SMTP_*` variable. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#secretsKey) (src: backend/internal/server/server.go#Server.handleHealth)
14. The publish build runs after the login (`docker/login-action` to `ghcr.io`, username `github.actor`, password `secrets.GITHUB_TOKEN`). It is `docker/build-push-action` with `push: true`, `platforms: linux/amd64,linux/arm64` in one build, `tags` the comma-joined list from rule 6, and the same Dockerfile, context and cache settings as the smoke build. The last step prints the published tags. (src: .github/workflows/release.yml:145) (src: .github/workflows/release.yml:152)
15. The workflow creates no GitHub Release. It publishes images only, and no workflow in `.github/workflows` has a step that creates a release. The administrator-facing update check reads the repository's latest GitHub release, so that object is made by a person (see [[update-check]]). (src: .github/workflows/release.yml:33)
16. The version the server reports is the package variable `version.Version`, declared with `var` and set to the literal `1.3.0-beta.2`: until the change that precedes a release tag it carries a prerelease suffix, so a beta can be told from the release and its update check sees the release as newer. The Dockerfile's `go build` is `-trimpath -o /app ./cmd/server` with no `-ldflags`, and no workflow file contains `ldflags`, so the image reports the literal. `CONTRIBUTING.md` and `scripts/screenshots.sh` use an `-ldflags` override for local and screenshot builds; the release build never does. The doc comment on `Version` records why the release workflow refuses a tag that differs from the constant: v1.1.0 shipped reporting itself as 1.0.1. (src: backend/internal/version/version.go#Version) (src: backend/Dockerfile:84)
17. `version.Version` is read in three places: `GET /api/v1/site` (the `version` field, public), the MCP server's reported version (`mcpserver.NewMCPServer("go-help-desk", version.Version, ...)`), and the `current` field of `update` in `GET /api/v1/admin/security-warnings`. (src: backend/internal/server/server.go#Server.handleGetSiteConfig) (src: backend/internal/mcp/server.go#New) (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings)
18. `TestVersion_MatchesTheLatestTag` runs `git tag --list v* --sort=-v:refname`, takes the newest tag of the exact shape `vX.Y.Z` (a prerelease tag is never compared), and fails only when that release is newer than `version.Version`, comparing component by component as numbers so `1.10.0` beats `1.9.0`. A constant equal to or ahead of the newest release tag passes: ahead is the normal state between bumping and tagging. The test skips when `git` cannot run and when the checkout has no `vX.Y.Z` tag. (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag) (test: backend/internal/version/version_test.go#TestLatestRelease)
19. `ci.yml` fetches the release tags with `git fetch --no-tags --depth=1 origin "+refs/tags/v*:refs/tags/v*"` in the `backend` job and in the `coverage` job, because `actions/checkout` fetches no tags and the test would skip. (src: .github/workflows/ci.yml:142) (src: .github/workflows/ci.yml:341)
20. `TestVersion_IsNotAPlaceholder` fails when `version.Version` contains `dev` or equals `0.0.0`. (test: backend/internal/version/version_test.go#TestVersion_IsNotAPlaceholder)
21. A new version number appears as a literal in four more files, and nothing derives them from `version.Version`. `docs/api/openapi.yaml` has `info.version`, and `TestOpenAPISpec_FrameMatchesCode` fails when it differs from `version.Version`. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_FrameMatchesCode)
22. The other three files are `docker/docker-compose.yml`, `docker/docker-compose.build.yml` and `docker/.env.example`. The default `${GHD_VERSION:-1.3.0-beta}` is on two lines of `docker/docker-compose.yml` (the `attachments-init` and `app` services) and one line of `docker/docker-compose.build.yml`, and `docker/.env.example` names the default in a comment and in the commented line `#GHD_VERSION=1.3.0-beta`. The default is the beta tag while 1.3.0 is a pre-release, because the workflow publishes only `1.3.0-beta` for a beta tag. No test compares it with `version.Version`, which reads `1.3.0-beta.2`; `TestComposeDefaultImageTag` pins the literal on all three lines and in `.env.example`, so it fails until they agree. (in `backend/internal/config/compose_env_test.go`, added after this note's `verified_at`) (src: docker/docker-compose.yml:88) (src: docker/docker-compose.yml:128) (src: docker/docker-compose.build.yml:19) (src: docker/.env.example#"Not for running an instance on")
23. GA checklist, before tagging `v1.3.0`: in the change before the tag, set `version.Version` and `docs/api/openapi.yaml` `info.version` to `1.3.0`, or the workflow's version check refuses the tag (rule 3); the next beta tag, by contrast, is `v1.3.0-beta.2`, which matches the constant as it stands. Also flip the Compose default to the GA tag. Change `${GHD_VERSION:-1.3.0-beta}` to `${GHD_VERSION:-1.3.0}` on the three lines, the `#GHD_VERSION=` example and its comment in `docker/.env.example`, and `composeDefaultTag` in `compose_env_test.go`, in the same change. Nothing automatic does this, and a default left on the beta tag keeps new installs on the beta after the release. (in `backend/internal/config/compose_env_test.go`, added after this note's `verified_at`) (src: docker/docker-compose.yml:88) (src: docker/docker-compose.yml:128) (src: docker/docker-compose.build.yml:19)

> [!question] No test pins the flip itself: a default left on `1.3.0-beta` after GA passes `TestComposeDefaultImageTag` as long as the constant is left alone too.

## Edge cases

1. A tag `v1.4.0rc1` (the hyphen is missing): refused, so `:latest` does not move. (src: scripts/image-tags-test.sh#"a release candidate missing its hyphen is refused")
2. A tag `vHotfix` or `vFoo`: refused. The first version of the script decided "release" by "the string has no hyphen", so both moved `:latest`. (src: scripts/image-tags-test.sh#"a word instead of a version is refused") (src: scripts/image-tags-test.sh#"another word is refused")
3. A tag `v1.3.0+build.5`: refused. (src: scripts/image-tags-test.sh#"build metadata is refused")
4. A tag `v1.3` or `v1.3.0.1`: refused. (src: scripts/image-tags-test.sh#"a two-part version is refused") (src: scripts/image-tags-test.sh#"a four-part version is refused")
5. A tag `v1.3.0-` (empty identifier): refused. (src: scripts/image-tags-test.sh#"an empty prerelease identifier is refused")
6. A prerelease `v2.0.0-rc.1`: publishes `2.0.0-rc.1` only. A beta tag `v1.3.0-beta` publishes `1.3.0-beta` only. (src: scripts/image-tags-test.sh#"a release candidate likewise") (src: scripts/image-tags-test.sh#"a beta publishes its own name and nothing else")
7. A branch push to `v1.3.0-beta` or `v1.4.0-beta`: publishes `:edge` only. (src: scripts/image-tags-test.sh#"the next cycle's beta branch publishes edge too")
8. A branch `main`, `master`, `develop`, `v1.3.0`, `beta`, `v-beta`, `feature/v1.3.0-beta` or `v1/x-beta`: publishes nothing, and the script prints no tag while refusing. (src: scripts/image-tags-test.sh#"publishes nothing")
9. A tag set whose newest `vX.Y.Z` tag is behind the constant (for example newest release tag `1.2.0` and constant `1.3.0-beta.2`): `TestVersion_MatchesTheLatestTag` logs both and passes. A prerelease tag such as `v1.3.0-rc.1` is never the comparison target: `latestRelease` returns the newest release tag, and returns none when only prereleases exist. (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag) (test: backend/internal/version/version_test.go#TestLatestRelease)
10. A tag push on a tree where any file under `docs` or `SECURITY.md` contains the placeholder from rule 4: the run fails at that step, before any registry login. A pull request or a branch push does not run the step. Nothing in the repository's tests or CI runs the placeholder check on a branch, so the first run of it is the tag push. (src: .github/workflows/release.yml:46)

> [!question] No test pins this.

## Flows

```mermaid
flowchart TD
    T["push: branch v*-beta, or tag v*"] --> C["checkout"]
    C --> TT["image-tags-test.sh"]
    TT --> GH{"tag ref?"}
    GH -->|yes| CI["a successful ci.yml push run for this commit?"]
    CI --> V["tag equals version.go?"]
    V --> G["git grep for the advisory placeholder in docs and SECURITY.md"]
    GH -->|no| TG["image-tags.sh: decide tags"]
    G --> TG
    TG --> B1["build runner architecture, load ghd:release-smoke"]
    B1 --> PG["start Postgres 17, wait for three SELECT 1 in a row"]
    PG --> SM["run image, poll GET /health up to 60 times"]
    SM --> LI["log in to ghcr.io with GITHUB_TOKEN"]
    LI --> PU["build and push linux/amd64 and linux/arm64"]
    PU --> SAY["print the published tags"]
```

The order of the release workflow's steps. Nothing is pushed until the smoke test passes, and the login comes after it. (src: .github/workflows/release.yml:37)

## Interfaces

### REST

`GET /health` answers the smoke test with 200 and `{"status":"ok"}`. It reads no database and needs no credential. The route is registered on the server router and on the root mux, and the capability table lists it as public. (src: backend/internal/server/server.go#Server.handleHealth) (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/domain/capability/routes.go#RouteCaps)

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

The workflow reads no repository variable and one secret, the automatic `GITHUB_TOKEN` (also read as `github.token` by the CI check). It reads the context values `github.ref` and `github.actor`, and the runner's environment variables `GITHUB_REPOSITORY`, `GITHUB_REF_TYPE` and `GITHUB_REF_NAME`. (src: .github/workflows/release.yml:60) (src: .github/workflows/release.yml:149)

The smoke run sets `DATABASE_URL`, `BASE_URL` (`http://localhost:8088`), `SESSION_SECRET` (`release-smoke-test-session-secret`, 33 bytes) and `JWT_SECRET` (`release-smoke-test-jwt-secret-32ch`, 34 bytes). These are the three variables the server requires (`DATABASE_URL`, `BASE_URL`, `SESSION_SECRET`) plus the JWT key. `SESSION_SECRET` must be at least 32 bytes or the server stops before migrating with `SESSION_SECRET must be at least 32 characters`; the smoke value is one byte over. The JWT value is 32 bytes or more, so `ResolveJWTSecret` returns it as it is (source `environment`) instead of generating a random key and storing it in the database. `HTTP_PORT` and `ATTACHMENT_DIR` are left at their defaults (`8080`, `/data/attachments`, which the image creates owned by `ghd`). The values exist only in the workflow file. (src: .github/workflows/release.yml:117) (src: backend/internal/config/config.go#Config.SessionSecret) (src: backend/internal/config/config.go#Config.JWTSecret) (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/internal/atrest/atrest.go#ErrSecretTooShort) (src: backend/Dockerfile:139)

The version is the Go variable (rule 16). See [[env-vars]] for the runtime variables.

## Events and audit

Not applicable: a release writes no audit entry. The workflow's last step writes the published tags to its log.

## Security notes

- The workflow holds `packages: write` and runs only on refs maintainers push. A pull request cannot reach it. The comment at the top of the file says so. (src: .github/workflows/release.yml:5)
- The registry login happens only after every check passed, and the only other step that uses the token is the read-only CI check (in `release.yml`, added after this note's `verified_at`). (src: .github/workflows/release.yml:145)
- A prerelease cannot move `latest`, so an instance that tracks `latest` is not moved onto a beta by a tag push. (src: scripts/image-tags.sh#"A prerelease publishes under its own exact name and NOTHING else")
- The smoke secrets are fixed strings in a tracked file. They are not in the image. They protect a container that lives for one job on a private Docker network, with its port mapped on the runner.
- Every action in `release.yml` is pinned to a commit SHA, with its version in a comment, because the job can publish and a moved action tag must not reach the token (in `release.yml`, added after this note's `verified_at`).

## Tests that pin it

- `scripts/image-tags-test.sh`: shell, run by the workflow before any push and by no other workflow. It makes 11 `check` assertions (what is published for a release, a patch release, a patch to an older line, a re-run of an old release, two-digit versions, a release beside a newer prerelease, a release with no tag list, a beta, a release candidate, a branch push and the next cycle's branch), 8 branch refusals, 7 refused tags, and two silent loops that fail the script if a prerelease (3 names) or a malformed tag (6 names) ever prints a `:latest` line. Run by hand it prints 26 `ok` lines and `image tag logic correct`. (src: .github/workflows/release.yml:42) (src: scripts/image-tags-test.sh#"image tag logic correct")
- `backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag`: the constant is not behind the newest release tag.
- `backend/internal/version/version_test.go#TestLatestRelease`: four cases pin which tag counts (a prerelease never decides; no tags and prerelease-only both answer none).
- `backend/internal/version/version_test.go#TestVersion_IsNotAPlaceholder`: no development value ships.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_FrameMatchesCode`: `info.version` in the OpenAPI file equals the constant.

## Rebuild checklist

- [x] C1 Not applicable: no tables.
- [x] C2 `GET /health` listed under Interfaces, with the route.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 Variables linked to [[env-vars]]; the smoke run's variables are stated under Configuration.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Not applicable.
- [x] C7 Not applicable.
- [x] C8 Tests named.
- [x] C9 Not applicable: no ADR.
- [x] C10 Open questions flagged.
- [x] C11 The release steps, the tag rules and the version bump set are stated here.

To rebuild the release path: write `release.yml` (rules 1 to 3, 5, 10 to 15), `scripts/image-tags.sh` and `scripts/image-tags-test.sh` (rules 6 to 9 and edge cases 1 to 8, the test script passing with 26 `ok` lines), `backend/internal/version/version.go` and its tests (rules 16 to 20). To cut a release a maintainer puts the new number in `version.Version`, `docs/api/openapi.yaml` `info.version`, the three Compose defaults and the `.env.example` text (rules 21 and 22) in a change that merges before the tag (the comment in `version.go` says the constant carries a prerelease suffix until then), then pushes `vX.Y.Z` on a tree where the placeholder check (rule 4) finds nothing. The workflow creates no GitHub Release (rule 15).

## Open questions

No DESIGN-versus-code disagreement was found in this note. The two items marked "No test pins this" above (the Compose and `.env.example` tags against the constant, and the placeholder check) are the open points.

---
title: Release process
type: note
area: operations
owner_area: ops
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - .github/workflows/release.yml
  - scripts/image-tags.sh
  - scripts/image-tags-test.sh
  - backend/internal/version/version.go
  - backend/internal/version/version_test.go
  - backend/Dockerfile
design_sections: []
migrations: []
openapi_tags: []
aliases: [release, release workflow, image tags, ghcr]
---
# Release process

How a version becomes a published image. A push to a release branch or a tag runs the Release
workflow, which decides the tags, builds the image for each architecture, runs it once, and only then
publishes it to GitHub Container Registry. The version the server reports is a package variable in the
code, and nothing overrides it at build time.

**Spec:** `DESIGN.md` has no release section. The release facts here come from the workflow, its
scripts and the version package, which are the authority. DESIGN.md wins on conflict.

## Scope

In: the Release workflow (`.github/workflows/release.yml`), the tag rules in `scripts/image-tags.sh`,
the version constant and its test, and the one-image-per-version rule.

Out: the CI jobs that build the image on pull requests ([[ci-pipelines]]); the Compose file that pulls
the image ([[docker-and-compose]]); the OpenAPI copy published on release tags
([[website-and-openapi-sync]]); the upgrade a person does ([[upgrade-and-rollback]]).

## Concepts

- **Release tag**: a git tag `vX.Y.Z` (a release) or `vX.Y.Z-identifier` (a prerelease), pushed by a maintainer.
- **Release branch**: a branch whose name matches `v[0-9]*-beta` and holds no slash (for example `v1.3.0-beta`). A push to it publishes the moving `:edge` tag.
- **Moving tag**: `:edge` and `:latest` are overwritten by each push that qualifies. A prerelease never moves `:latest`.

## Data

Not applicable: a release writes no database rows.

## Rules

1. The Release workflow runs on pushes to branches matching `v[0-9]*-beta` and on tags matching `v*`. It never runs for a pull request, so it holds `packages: write` only for trusted refs. (src: .github/workflows/release.yml:15) (src: .github/workflows/release.yml:29)
2. Concurrent runs for one ref queue and are not cancelled, so a tag is never left half-updated. (src: .github/workflows/release.yml:25)
3. The workflow first runs `scripts/image-tags-test.sh`, then decides the tags, then builds, then logs in to the registry, and publishes last. A failure before the login publishes nothing and uses no registry credential. (src: .github/workflows/release.yml:41) (src: .github/workflows/release.yml:145)
4. On a tag, the workflow fails if `GHSA-TODO` appears in `docs` or `SECURITY.md`. (src: .github/workflows/release.yml:46)
5. The image name is the repository's owner and name in lower case, under `ghcr.io`. (src: .github/workflows/release.yml:60)
6. A branch push publishes only `:edge`, and only when the branch name matches `v*-beta` with no slash. Any other branch is refused. The rule is in `scripts/image-tags.sh` and is asserted by `scripts/image-tags-test.sh`; both are shell and cannot be cited by line to the checker. The workflow calls the script at (src: .github/workflows/release.yml:61) and the test at (src: .github/workflows/release.yml:42).
7. A release tag `X.Y.Z` publishes `X.Y.Z`, `X.Y` and `latest`. The rule is in `scripts/image-tags.sh`, asserted by `scripts/image-tags-test.sh`. (src: .github/workflows/release.yml:61) (src: .github/workflows/release.yml:42)
8. A prerelease tag `X.Y.Z-identifier` publishes its own name only. It never moves `X.Y` or `latest`. The rule is in `scripts/image-tags.sh`, asserted by `scripts/image-tags-test.sh`. (src: .github/workflows/release.yml:61) (src: .github/workflows/release.yml:42)
9. A tag whose version is neither `X.Y.Z` nor `X.Y.Z-identifier` is refused with a message, and no tag is published. Build metadata (`+`) is refused. The script's patterns are `^[0-9]+\.[0-9]+\.[0-9]+$` for a release and `^[0-9]+\.[0-9]+\.[0-9]+-[0-9A-Za-z.-]+$` for a prerelease (the identifier may hold letters, digits, dots and hyphens). The rule is in `scripts/image-tags.sh`, asserted by `scripts/image-tags-test.sh`. (src: .github/workflows/release.yml:61) (src: .github/workflows/release.yml:42)
10. Before any push, the workflow builds the image for the runner's architecture, starts it against a Postgres 17 container, waits for three successful queries in a row, and waits for `GET /health` to answer. The image it runs is a single-architecture build. The published image is a separate build from the same Dockerfile and the same cache, so the image that is run and the image that is published are built the same way but are not the same build. (src: .github/workflows/release.yml:75) (src: .github/workflows/release.yml:114) (src: backend/internal/server/server.go#Server.buildRouter)
11. The publish step builds and pushes `linux/amd64` and `linux/arm64` in one build, from the same Dockerfile and the same cache scope. (src: .github/workflows/release.yml:152)
12. The version the server reports is the package variable `version.Version` (declared with `var`), which is `1.3.0` at this pin. The Dockerfile's `go build` passes no `-ldflags`, and no workflow file contains `ldflags`. (src: backend/internal/version/version.go#Version) (src: backend/Dockerfile:84)

> [!question] The package comment of `version.go` describes an `-ldflags -X` override of `Version`, and the doc comment on `Version` says nothing uses it. Neither the Dockerfile nor the workflows pass that flag. Which is intended?
13. `TestVersion_MatchesTheLatestTag` compares the constant with the newest `v*` tag in the local git repository, and fails when the constant is behind. It skips when there are no tags. (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag)
14. `TestVersion_IsNotAPlaceholder` fails when the constant contains `dev` or is `0.0.0`. (test: backend/internal/version/version_test.go#TestVersion_IsNotAPlaceholder)
15. Compose's default image tag is the literal `1.3.0`, set in the Compose file and not read from the version constant. (src: docker/docker-compose.yml:128)

## Edge cases

1. A tag `v1.4.0rc1` (missing the hyphen): refused, so `:latest` does not move. Asserted in `scripts/image-tags-test.sh`. (src: .github/workflows/release.yml:42)
2. A tag `vHotfix` or `vFoo`: refused. Asserted in `scripts/image-tags-test.sh`. (src: .github/workflows/release.yml:42)
3. A tag `v1.3.0+build.5`: refused, because `+` is not a legal Docker tag character. Asserted in `scripts/image-tags-test.sh`. (src: .github/workflows/release.yml:42)
4. A branch `main` or `v1/x-beta`: publishes nothing. Asserted in `scripts/image-tags-test.sh`. (src: .github/workflows/release.yml:42)
5. A prerelease `v2.0.0-rc.1`: publishes `2.0.0-rc.1` only. Asserted in `scripts/image-tags-test.sh`. (src: .github/workflows/release.yml:42)

> [!question] The tag scripts are shell scripts, not Go tests. The release workflow runs `image-tags-test.sh` before every publish, so a regression fails the release, but no Go test runs it.

## Flows

```mermaid
flowchart TD
    T["push: branch v*-beta, or tag v*"] --> C["checkout"]
    C --> TT["image-tags-test.sh"]
    TT --> GH{"tag ref?"}
    GH -->|yes| G["grep GHSA-TODO in docs and SECURITY.md"]
    GH -->|no| TG["image-tags.sh: decide tags"]
    G --> TG
    TG --> B1["build runner architecture, load ghd:release-smoke"]
    B1 --> PG["start Postgres 17, wait for three SELECT 1"]
    PG --> SM["run image, wait for GET /health"]
    SM --> LI["log in to ghcr.io with GITHUB_TOKEN"]
    LI --> PU["build and push amd64 and arm64"]
```

The order of the release workflow's steps. Nothing is pushed until the smoke test passes, and the login comes after it. (src: .github/workflows/release.yml:37)

## Interfaces

### REST

`GET /health` answers the smoke test. The route is registered on the server router and on the root mux, and the capability table lists it with no credential required. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/domain/capability/routes.go#RouteCaps)

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

The workflow sets its own values for the smoke test: `DATABASE_URL`, `BASE_URL` set to `http://localhost:8088`, and fixed `SESSION_SECRET` and `JWT_SECRET` values that exist only in the workflow and are not in the published image. (src: .github/workflows/release.yml:117)

The version is the constant. See [[env-vars]] for the runtime variables.

## Events and audit

Not applicable: a release writes no audit entry. The workflow writes a summary of the tags it published to its log.

## Security notes

- The workflow holds `packages: write` and runs only on refs maintainers push. A pull request cannot reach it. The comment at the top of the file says so. (src: .github/workflows/release.yml:5)
- The registry login happens only after every check passed. (src: .github/workflows/release.yml:145)
- A prerelease cannot move `latest`, so a beta cannot be pulled by an instance that tracks `latest`. The rule is in `scripts/image-tags.sh`; the workflow calls it at (src: .github/workflows/release.yml:61).

## Tests that pin it

- `scripts/image-tags-test.sh` (shell; run by the workflow before any push): the tag and branch rules, including the refusals. (src: .github/workflows/release.yml:42)
- `backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag`: the constant is not behind the newest tag.
- `backend/internal/version/version_test.go#TestVersion_IsNotAPlaceholder`: no development value ships.

## Rebuild checklist

- [x] C1 Not applicable: no tables.
- [x] C2 `GET /health` listed under Interfaces, with the route.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 Variables linked to [[env-vars]].
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Not applicable.
- [x] C7 Not applicable.
- [x] C8 Tests named.
- [x] C9 Not applicable: no ADR.
- [x] C10 Open questions flagged.
- [x] C11 The release steps and tag rules are stated here.

## Open questions

> [!question] The repository has no written release procedure. The steps that a maintainer follows (bump `version.Version`, tag, replace `GHSA-TODO` in the upgrade notes, update the Compose default `GHD_VERSION`) are spread across comments in `release.yml`, `version.go`, and `docker-compose.yml`. Should one document hold them?

> [!question] The Compose default `GHD_VERSION` is `1.3.0` in a literal, and nothing checks it against `version.Version`. Is that intended?

> [!question] The smoke-test secrets in `release.yml` are fixed strings. They are not in the image, but they are in the repository. Is that acceptable for a container that is never reachable from outside the runner?

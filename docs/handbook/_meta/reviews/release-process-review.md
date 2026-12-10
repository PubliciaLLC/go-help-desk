---
title: Review of release-process
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of release-process

Accuracy review of the note `release-process` (folder `70-operations`), read against
`.github/workflows/release.yml`, `scripts/image-tags.sh`, `scripts/image-tags-test.sh`,
`backend/internal/version/version.go`, its test, `backend/Dockerfile` and the three places
`/health` is registered, at the pinned commit. Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 40 claims checked: 0 wrong, 2 imprecise, 0 unverifiable (5%).

Every rule matches the workflow, step for step and line for line. The tag rules were checked
against both the script and its test, including each refused shape. The three security notes are
true. The version tests were run (`go test -count=1 ./internal/version/`) and pass. The two
imprecise claims are a branch pattern that contradicts its own example, and "constant" for a
package variable.

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Runs on branches `v[0-9]*-beta` and tags `v*`; never on a pull request; `packages: write` | Rule 1 | TRUE | `release.yml` lines 15 to 31 | none |
| 2 | Concurrent runs queue, not cancel | Rule 2 | TRUE | lines 25 to 27, `cancel-in-progress: false` | none |
| 3 | Tag test, then tags, then build, then login, then publish | Rule 3 | TRUE | step order, lines 41 to 161 | none |
| 4 | On a tag, `GHSA-TODO` in `docs` or `SECURITY.md` fails | Rule 4 | TRUE | lines 46 to 52 | none |
| 5 | Image name is the lower-cased repository under `ghcr.io` | Rule 5 | TRUE | line 60 | none |
| 6 | A branch publishes only `:edge`, only for `v*-beta` with no slash | Rule 6 | TRUE | `image-tags.sh`: `*/*` refused first, then `v[0-9]*-beta` | none |
| 7 | `X.Y.Z` publishes `X.Y.Z`, `X.Y`, `latest` | Rule 7 | TRUE | script and the first two `check` lines of the test | none |
| 8 | A prerelease publishes its own name only | Rule 8 | TRUE | script; the loop over three prereleases asserts no `:latest` | none |
| 9 | Other shapes and build metadata are refused | Rule 9 | TRUE | `refuse`; seven `refused` cases | none |
| 10 | Smoke test: runner-architecture build, Postgres 17, three `SELECT 1` in a row, `GET /health`; the published image is a separate build | Rule 10 | TRUE | lines 75 to 141, 152 to 161 | none |
| 11 | Publishes `linux/amd64` and `linux/arm64` in one build | Rule 11 | TRUE | line 158 | none |
| 12 | "The version the server reports is the constant `version.Version`"; no `-ldflags` anywhere | Rule 12 | IMPRECISE (A) | `var Version = "1.3.0"`, a package variable; `grep -rn ldflags .github/workflows backend/Dockerfile` finds nothing | see A |
| 13 | `TestVersion_MatchesTheLatestTag` fails when the constant is behind; skips with no tags | Rule 13 | TRUE | test body; it also skips when `git` is unavailable | none |
| 14 | `TestVersion_IsNotAPlaceholder` | Rule 14 | TRUE | test body | none |
| 15 | Compose default tag is the literal `1.3.0` | Rule 15 | TRUE | `docker-compose.yml` line 128 | none |
| 16 | `v1.4.0rc1` refused | Edge case 1 | TRUE | `refused "a release candidate missing its hyphen is refused" v1.4.0rc1` | none |
| 17 | `vHotfix`, `vFoo` refused | Edge case 2 | TRUE | two `refused` lines | none |
| 18 | `v1.3.0+build.5` refused | Edge case 3 | TRUE | `refused` line | none |
| 19 | `main` and `v1/x-beta` publish nothing | Edge case 4 | TRUE | the branch loop: `main master develop v1.3.0 beta v-beta feature/v1.3.0-beta v1/x-beta` | none |
| 20 | `v2.0.0-rc.1` publishes `2.0.0-rc.1` only | Edge case 5 | TRUE | `check "a release candidate likewise"` | none |
| 21 | Release branch is "a branch named `v<major>.<minor>-beta` (for example `v1.3.0-beta`)" | Concepts | IMPRECISE (B) | the example has three numbers; the pattern in both files is `v[0-9]*-beta` | see B |
| 22 | A prerelease never moves `:latest` | Concepts | TRUE | script and test | none |
| 23 | Flowchart | Flows | TRUE | step order; see Diagram check | none |
| 24-26 | `/health` on the router, on the root mux, in the capability table | Interfaces | TRUE | `server.go` `r.Get("/health", ...)`; `rootmux.go` `mux.Handle("/health", srv)`; `routes.go` `"GET /health": {PublicSite}` | none |
| 27 | Smoke-test values: `BASE_URL` `http://localhost:8088`, fixed secrets | Configuration | TRUE | lines 117 to 122 | none |
| 28 | The workflow prints what it published | Events and audit | TRUE | lines 163 to 166 | none |
| 29-31 | Three security notes | Security notes | TRUE | lines 5 to 10, 143 to 150; script | none |
| 32-34 | Three tests | Tests that pin it | TRUE | all exist | none |
| 35-40 | Line citations 15, 29, 25, 41, 145, 46, 60, 61, 42, 75, 114, 152, 117, 5 (sampled six) | throughout | TRUE | each line read | none |

- **A.** `Version` is declared with `var`. The package comment of `version.go` still describes an
  `-ldflags -X` override, which needs a variable; the doc comment on `Version` says nothing uses
  it. "Constant" is how the comment speaks, so this is small, but a rebuilder who declares a Go
  `const` cannot be overridden by `-X`, and the two comments in the file disagree with each other.
- **B.** `v<major>.<minor>-beta` describes `v1.3-beta`. The branch is `v1.3.0-beta`.

## Gap list

1. The smoke-test limits: up to 90 one-second tries for Postgres, up to 60 for `/health`, and the
   early exit when the container stops running. Not stated.
2. The regular expressions the script uses: `^[0-9]+\.[0-9]+\.[0-9]+$` for a release and
   `^[0-9]+\.[0-9]+\.[0-9]+-[0-9A-Za-z.-]+$` for a prerelease. The note says "X.Y.Z" only, which
   leaves the identifier's alphabet to a guess.
3. The actions and their versions (`docker/setup-qemu-action@v3`, `setup-buildx-action@v3`,
   `build-push-action@v6`, `login-action@v3`) and the cache (`type=gha`, `mode=max`).
4. The login uses `github.actor` and `GITHUB_TOKEN`. The diagram says so; the rules do not.
5. What a maintainer does, in order. The note's first open question says no document holds it.
   That is true, and it is the main gap for a rebuilder; the question is correctly left open.
6. The image labels and the public-package setting, which decide whether `docker pull` works for
   anyone. In `docker-and-compose`'s gap list too.

## Diagram check

One flowchart, eleven nodes. Order checked against the steps. The `tag ref?` branch matches
`if: startsWith(github.ref, 'refs/tags/v')`. The two set-up steps (QEMU, buildx) are left out,
which is acceptable. Correct.

## Open questions check

All three are real. No release procedure document exists. Nothing ties `GHD_VERSION` to
`version.Version`. The smoke-test secrets are literals in the workflow.

## Required fixes

1. Concepts. Old: ``a branch named `v<major>.<minor>-beta` (for example `v1.3.0-beta`)`` New:
   ``a branch whose name matches `v[0-9]*-beta` and holds no slash (for example `v1.3.0-beta`)``
2. Rule 12. Old: `is the constant version.Version, which is 1.3.0 at this pin` New:
   `is the package variable version.Version (declared with var), which is 1.3.0 at this pin`
   Add a question callout: the package comment of `version.go` describes an `-ldflags` override
   that the doc comment on `Version` says does not exist.
3. Add gap 2 to Rules 7 to 9.

## What I could not check

- The workflow was not run. Its behaviour is read from the file.
- `scripts/image-tags-test.sh` was read, not run.

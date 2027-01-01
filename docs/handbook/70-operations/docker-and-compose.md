---
title: Docker and Compose
type: note
area: operations
owner_area: ops
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/Dockerfile
  - .dockerignore
  - docker/docker-compose.yml
  - docker/docker-compose.build.yml
  - docker/docker-compose.test.yml
  - docker/.env.example
  - scripts/test-db.sh
  - scripts/check-compose-attachments.sh
design_sections:
  - Tech Stack
  - Attachment scanning
  - Secrets at rest (1.3.0)
migrations: []
openapi_tags: []
aliases: [docker, compose, docker-compose, image]
---
# Docker and Compose

How the server ships and runs: the three-stage image, the Compose file that starts the app with its
database, the optional ClamAV service, the override that builds from source, and the separate file
that starts a throwaway test database. An operator uses the Compose file; a developer uses the test
file; a release engineer reads the Dockerfile.

**Spec:** `DESIGN.md`, section "Tech Stack" names Docker with `docker-compose` as the deployment
("Go app + Postgres"). The scanner opt-in is in section "Attachment scanning", and the init service
that makes the attachments directory writable is described in a paragraph under section
"Secrets at rest (1.3.0)". Everything else here is read from the files. DESIGN.md wins on conflict.

## Scope

In: `backend/Dockerfile`; the root `.dockerignore` that bounds its build context; the three Compose
files under `docker/`; the variables Compose forwards from `docker/.env` (each one is described in
[[env-vars]]); the volumes; the ports; the start order; `scripts/test-db.sh` as the wrapper around the
test Compose file.

Out: what the release workflow does with the image ([[release-process]]); the CI jobs that build it
([[ci-pipelines]]); the console subcommands run with `docker compose exec` or `docker run`
([[cli-subcommands]]); moving an existing install to a new version ([[upgrade-and-rollback]]); how the
test suite uses the test database ([[backend-integration-tests]], [[test-guards]],
[[testing-strategy]]).

## Concepts

- **Image**: one image, `ghcr.io/publiciallc/go-help-desk`, with the tag `GHD_VERSION`. The default tag is the literal `1.3.0-beta`, the only tag published while 1.3.0 is a beta (a prerelease tag never moves `latest` and publishes no `1.3` tag, so a default of `1.3.0` would make a clean `docker compose up -d` fail to pull), written on three lines: twice in `docker/docker-compose.yml` (the `attachments-init` and `app` services) and once in `docker/docker-compose.build.yml`. Both services use the same image. (src: docker/docker-compose.yml:88) (src: docker/docker-compose.yml:128) (src: docker/docker-compose.build.yml:19)
- **Service**: one container in a Compose file. `docker/docker-compose.yml` defines four: `db`, `clamav`, `attachments-init` and `app`. `docker/docker-compose.test.yml` defines one: `testdb`.
- **Profile**: a label that keeps a service from starting unless the profile is enabled. Only `clamav` has one, `antivirus`. (src: docker/docker-compose.yml:39)
- **Test database**: a separate Compose project, `ghd-test` (`ghd-test-<instance>` when `scripts/test-db.sh` is given `GHD_TEST_INSTANCE`), that holds nothing after it stops. See [[testing-strategy]].

## Data

Not applicable: Compose defines no tables. The Postgres data directory is the bind mount `./data/postgres`, which holds the database files; see [[erd-overview]] for what the database holds.

## Rules

### Image

1. The image is built in three stages: a Node stage (`node:24-alpine`) builds the frontend with `npm ci --prefer-offline` and `npm run build`; a Go stage (`golang:1.27-alpine`) compiles `./cmd/server`; an Alpine stage (`alpine:3.23.5`) runs the binary. The `go.mod`, `go.sum` and `package*.json` files are copied before the sources, so a source edit does not repeat `npm ci` or `go mod download`. (src: backend/Dockerfile:44) (src: backend/Dockerfile:47) (src: backend/Dockerfile:59) (src: backend/Dockerfile:63) (src: backend/Dockerfile:104)
2. The two build stages are pinned to `$BUILDPLATFORM` so they run natively; the runtime stage has no pin, so it is built for the target architecture. `ARG BUILDPLATFORM` is declared bare, with no default, on purpose: the file's comment says a default replaces the real value on every buildx build. The Go stage reads `TARGETOS` (default `linux`), `TARGETARCH` and `TARGETVARIANT` (with a leading `v` removed, passed as `GOARM`), and builds with `CGO_ENABLED=0` and `go build -trimpath -o /app ./cmd/server`. It passes no `-ldflags`, so the reported version is the `Version` variable in `backend/internal/version/version.go`. (src: backend/Dockerfile:36) (src: backend/Dockerfile:44) (src: backend/Dockerfile:59) (src: backend/Dockerfile:76) (src: backend/Dockerfile:80) (src: backend/internal/version/version.go#Version)
3. The Go stage embeds the built frontend by copying `/frontend/dist` from the Node stage to `internal/ui/dist` before `go build`; `//go:embed dist` in `internal/ui` then picks it up. The root `.dockerignore` removes the host's `backend/internal/ui/dist` (the committed placeholder), `frontend/dist`, every `node_modules`, `.git`, `.gitignore`, `.github`, `docker` and `docs` from the build context, so the image build uses only what its own stages produce. (src: backend/Dockerfile:69) (src: backend/internal/ui/ui.go#FS) (src: .dockerignore#"backend/internal/ui/dist") (src: .dockerignore#"**/node_modules")
4. A build checks that the binary's `GOARCH` (read with `go version -m`) equals `TARGETARCH`, or `go env GOARCH` when `TARGETARCH` is unset, and fails with `ERROR: built for GOARCH=<got> but this image targets <want>` otherwise. (src: backend/Dockerfile:89)
5. The runtime stage installs `ca-certificates` and nothing else. The Dockerfile comment gives the reason: the server makes outbound HTTPS calls to the identity provider for OIDC discovery and JWKS, and Alpine ships no root store for Go's TLS stack; and any other package would be reachable by an attacker who got execution in the container. (src: backend/Dockerfile:122)
6. The runtime user is `ghd`, uid 100 and gid 101, both pinned (the comment says they own the files in every existing deployment's bind-mounted attachments directory). The image creates `/data/attachments` owned by `ghd`, copies the binary to `/app/server`, and runs as `ghd`. (src: backend/Dockerfile:134) (src: backend/Dockerfile:137) (src: backend/Dockerfile:139) (src: backend/Dockerfile:141)
7. The image exposes port 8080 and its entrypoint is `["/app/server"]`, so the arguments of `docker run <image> ...` are arguments to the server binary; a word the binary does not know is refused instead of starting a server, including the repeated binary name. (src: backend/Dockerfile:143) (src: backend/Dockerfile:145) (src: backend/cmd/server/args.go#serverArgsProblem) (test: backend/cmd/server/args_test.go#TestServerArgsProblem) (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument)
8. The image carries three OCI labels: `org.opencontainers.image.source` (`https://github.com/PubliciaLLC/go-help-desk`, which the comment says lets the registry link the package to the repository), `org.opencontainers.image.description` and `org.opencontainers.image.licenses` (`AGPL-3.0-only`). (src: backend/Dockerfile:111)
9. The Dockerfile has no `HEALTHCHECK` instruction and the `app` service has no `healthcheck:`. `GET /health` answers `200` with `{"status":"ok"}`, and is what the CI image job and the release smoke test poll. (src: backend/Dockerfile:145) (src: docker/docker-compose.yml:113) (src: backend/internal/server/server.go#Server.handleHealth) (src: .github/workflows/ci.yml:611) (src: .github/workflows/release.yml:126)
10. The image has no migration step. The server runs the migrations itself at start, before it opens its connection pool. (src: backend/cmd/server/main.go#run) See [[schema-changes]] and [[upgrade-and-rollback]].

### Default stack

11. `app` starts only after `db` reports healthy and `attachments-init` has exited successfully. `app` does not depend on `clamav`. (src: docker/docker-compose.yml:130) (src: docker/docker-compose.yml:134) (src: docker/docker-compose.yml:39)
12. `app` publishes `${HTTP_BIND:-8080}:8080`; `HTTP_BIND` is a host port or `address:port`, and with it unset the port binds every interface of the host. `db` publishes `127.0.0.1:${DB_PORT:-5432}:5432`, so `DB_PORT` moves the host port and the database is not reachable from other addresses whatever it says. The Compose file runs no TLS terminator and no proxy. (src: docker/docker-compose.yml:139) (src: docker/docker-compose.yml:22) `TestComposePublishedPorts` pins both entries (in `backend/internal/config/compose_env_test.go`, added after this note's `verified_at`).
13. `db` is `postgres:17-alpine` with `POSTGRES_DB`, `POSTGRES_USER` and `POSTGRES_PASSWORD` all fixed in the file (`helpdesk`, `helpdesk`, `helpdesk`), and the data directory is the bind mount `./data/postgres`. `app` gets `DATABASE_URL` as the literal `postgres://helpdesk:helpdesk@db:5432/helpdesk?sslmode=disable` and `HTTP_PORT` as the literal `8080`; neither comes from `docker/.env`. The host port is changed with `HTTP_BIND` in `docker/.env`. (src: docker/docker-compose.yml:9) (src: docker/docker-compose.yml:12) (src: docker/docker-compose.yml:24) (src: docker/docker-compose.yml:138) (src: docker/docker-compose.yml:153)
14. `app` reads `SESSION_SECRET` from `docker/.env` with no default. When it is unset, Compose stops with `set SESSION_SECRET in docker/.env (min 32 chars) — copy docker/.env.example`. A plain `${VAR}` would substitute an empty string with a warning, so the app would start, fail the 32-character minimum and crash-loop under `restart: unless-stopped` with the reason buried in logs. The comment says there is deliberately no default: a secret that works out of the box is one everybody can read. (src: docker/docker-compose.yml:149)
15. `attachments-init` is the same image as `app`, run as `root` with the entrypoint replaced by `sh -c` and the script below. It keeps `cap_drop: ALL`, adds back `CHOWN` and `DAC_READ_SEARCH`, has `network_mode: none` and `restart: "no"`, and mounts only `./data/attachments` at `/data/attachments`. The `100:101` in the script must match the Dockerfile; `scripts/check-compose-attachments.sh` reads both and fails if they differ. (src: docker/docker-compose.yml:88) (src: docker/docker-compose.yml:89) (src: docker/docker-compose.yml:90) (src: docker/docker-compose.yml:99) (src: docker/docker-compose.yml:100) (src: docker/docker-compose.yml:101) (src: docker/docker-compose.yml:107) (src: docker/docker-compose.yml:110)

   ```sh
   set -eu
   mkdir -p /data/attachments
   if [ "$$(stat -c %u:%g /data/attachments)" != 100:101 ]; then
     find /data/attachments -depth -exec chown -h 100:101 {} +
   fi
   ```

16. The recursive `chown` runs only when the top directory is not already owned by `100:101`, so a restart on a large store walks no file. Children are changed before the directory itself, so an interrupted run is not taken for a finished one at the next start. `-h` changes a symlink itself, never what it points to. `DAC_READ_SEARCH` is there to enter a directory made with mode 700 by another user; neither capability gives write access to anything. (src: docker/docker-compose.yml:83) (src: docker/docker-compose.yml:103) (src: scripts/check-compose-attachments.sh#"already owned $owner: left alone") (src: scripts/check-compose-attachments.sh#"a symlink in the directory is not followed")
17. `clamav` runs only when the `antivirus` profile is enabled, uses `clamav/clamav:stable`, and is pinned to `linux/amd64` (the image is published for that platform only; the comment says an arm64 host runs it under emulation). Its signature database is the bind mount `./data/clamav`. (src: docker/docker-compose.yml:39) (src: docker/docker-compose.yml:41) (src: docker/docker-compose.yml:47) (src: docker/docker-compose.yml:50)
18. Two networks keep the database away from ClamAV: `db` is on `backend` only, `clamav` is on `antivirus` only, `app` is on both, and `attachments-init` has no network. The file's comment says the separation is so that `clamav` cannot reach the database. (src: docker/docker-compose.yml:1) (src: docker/docker-compose.yml:5) (src: docker/docker-compose.yml:31) (src: docker/docker-compose.yml:58) (src: docker/docker-compose.yml:191)
19. Health checks and restart policies in the default file. `db` runs `pg_isready -U helpdesk` every 5 s (timeout 5 s, 5 retries). `clamav` runs `clamdcheck.sh` every 30 s (timeout 10 s, 10 retries) with a 180 s start period, for the first signature download. `db`, `clamav` and `app` have `restart: unless-stopped`; `attachments-init` has `restart: "no"`. `app` sets `stop_grace_period: 30s`, because the server takes up to 15 seconds to stop and Docker's default is 10. (src: docker/docker-compose.yml:10) (src: docker/docker-compose.yml:25) (src: docker/docker-compose.yml:48) (src: docker/docker-compose.yml:51) (src: docker/docker-compose.yml:99) (src: docker/docker-compose.yml:129)

### Override and test files

20. `docker-compose.build.yml` adds a `build:` section to `app` (context `..`, the repository root, and `backend/Dockerfile`) and repeats the `image:` line so the built result is tagged. It is used as `docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build` and needs Docker's buildx plugin, because the Dockerfile's `BUILDPLATFORM` is set only by buildx. `scripts/check-compose-attachments.sh` asserts that, under the override, `attachments-init` and `app` still name one image. (src: docker/docker-compose.build.yml:17) (src: docker/docker-compose.build.yml:21) (src: scripts/check-compose-attachments.sh#"under docker-compose.build.yml init and app are the same image")
21. `docker-compose.test.yml` (project name `ghd-test`) starts one service, `testdb`: `postgres:17-alpine`, database `helpdesk_test`, user and password `helpdesk`, `POSTGRES_INITDB_ARGS=--no-sync`, the data directory on `tmpfs`, and `postgres -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c max_connections=200`. It publishes `127.0.0.1:${GHD_TEST_PORT:-5433}` to container port 5432 and has no restart policy. The file's comment says the durability settings are worth about 2 per cent and are kept because they are free for a throwaway database, not as a speed-up; the suite's real cost is `-race`. (src: docker/docker-compose.test.yml:21) (src: docker/docker-compose.test.yml:24) (src: docker/docker-compose.test.yml:27) (src: docker/docker-compose.test.yml:39) (src: docker/docker-compose.test.yml:43) (src: docker/docker-compose.test.yml:51)
22. The test database is kept apart from the development database on purpose: the test file names the database `helpdesk_test` and port 5433, the default file names `helpdesk` and port 5432. The comment gives the reason: a test run must never silently connect to the development database, and an earlier `test` profile in the default file migrated the database the developer was working on. The test health check is `pg_isready -U helpdesk -d helpdesk_test` every 1 s (timeout 3 s, 30 retries, 2 s start period). (src: docker/docker-compose.test.yml:28) (src: docker/docker-compose.test.yml:35) (src: docker/docker-compose.test.yml:59) (src: docker/docker-compose.yml:12)
23. `scripts/test-db.sh` takes one of `up`, `down`, `test`, `once`, `url`, `psql`; any other first word prints the script's header and exits 1. Before it runs a command it exports `TEST_DATABASE_URL=postgres://helpdesk:helpdesk@127.0.0.1:<port>/helpdesk_test?sslmode=disable`, which is how the Go integration tests find the database (see [[backend-integration-tests]]; the CI guard for a missing database is `dbenv`, in [[test-guards]]). (src: scripts/test-db.sh#"up|down|test|once|url|psql") (src: scripts/test-db.sh#"export TEST_DATABASE_URL") (src: backend/internal/testutil/dbenv/dbenv.go#URL)
24. The port rules of `scripts/test-db.sh`. `GHD_TEST_INSTANCE` must match `^[a-z0-9][a-z0-9-]{0,40}$` and names the Compose project `ghd-test-<instance>`. With an instance, a pinned `GHD_TEST_PORT` wins, else the port recorded in `${TMPDIR:-/tmp}/ghd-test-db-<instance>.port` by an earlier `up`, else `up`, `test` and `once` take a free port from `python3`, while `down` runs on any port and `url` and `psql` refuse. Without an instance the project is the shared `ghd-test` on 5433 and a set `GHD_TEST_PORT` is refused, because a different port would recreate the shared container under whoever is using it. Port 5432 is refused always, and a value that is not a port from 1 to 65535 is refused. (src: scripts/test-db.sh#"GHD_TEST_INSTANCE must be lowercase") (src: scripts/test-db.sh#"GHD_TEST_PORT needs GHD_TEST_INSTANCE") (src: scripts/test-db.sh#"GHD_TEST_PORT=5432 is the dev stack's port") (src: scripts/test-db.sh#"GHD_TEST_PORT must be a port number") (src: scripts/test-db.sh#"no test database is recorded for instance")
25. `up` runs `compose up -d --wait` (falling back to `compose up -d`), waits up to 60 s for `pg_isready`, then probes `127.0.0.1:<port>` with a Postgres SSLRequest up to 10 times to be sure the port reaches this database and not another program; it records the port file for an instance. `test` runs `go test ./...` in `backend/` unless arguments are given. `once` runs `test` and tears the database down on exit, interrupt or failure with `compose down -v --remove-orphans`. When no Docker daemon answers, the script starts colima if it is installed, and stops it again only if it started it. (src: scripts/test-db.sh#"does not reach this test database") (src: scripts/test-db.sh#"postgres did not become ready within 60s") (src: scripts/test-db.sh#"stopping colima") (src: scripts/test-db.sh#"down -v --remove-orphans")

### Build context

26. `.dockerignore` sits at the repository root because the build context is the repository root. Besides the entries in rule 3 it excludes local tooling directories (`.claude`, `.claire`, `.security`, `.remember`, `.vscode`, `.idea`), `.DS_Store`, `frontend/dist-e2e-*`, and `**/coverage.out` and `**/*.test` test output. The comment gives the reason: without it the host's `node_modules` landed on top of the one installed in the container, putting darwin-arm64 binaries inside a Linux image. (src: .dockerignore#"frontend/dist-e2e-*") (src: .dockerignore#"**/coverage.out") (src: .dockerignore#"darwin-arm64 binaries")

## Edge cases

1. `docker compose up` with no `docker/.env` (so `SESSION_SECRET` is unset): Compose stops with the message in rule 14. The comment says Compose refuses to start without a value. (src: docker/docker-compose.yml:149)

> [!question] No test pins this.

2. `SESSION_SECRET` set but shorter than 32 characters: Compose passes it on and the server refuses to start before it touches the database, with `SESSION_SECRET must be at least 32 characters`. 31 characters is refused and 32 accepted. The CI step checks the message and an ERROR-level log line. (src: .github/workflows/ci.yml:703) (src: backend/cmd/server/main.go#secretsKey) (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength)
3. `docker/.env` copied unedited from `docker/.env.example`: the example `SESSION_SECRET` is 47 characters, so it clears the minimum, the instance starts, and it logs `INSECURE CONFIGURATION: example secrets are in use` at ERROR, naming `SESSION_SECRET` and never its value; the comment in `run` says the warning is also surfaced to administrators through `/api/v1/admin/security-warnings`. A `JWT_SECRET` that is exactly one of the published examples is discarded with a warning and a generated key is used. (src: .github/workflows/ci.yml:805) (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_NamesNotValues) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ExampleJWTSecretIsDiscardedNotFlagged)
4. `CLAMAV_ADDR` unset and the `antivirus` profile off: the app starts, scanning is off, and the server logs the WARN `attachment scanning is OFF: no scanner address is configured` with an `impact` and a `fix` attribute naming `CLAMAV_ADDR`. (test: backend/cmd/server/scanwarning_test.go#TestScanningOffWarning)
5. `CLAMAV_ADDR` set and ClamAV unreachable, with no scan policy saved: the policy defaults to `required` where a scanner address exists, so a ticket attachment upload is refused with 503 `scanner_unavailable` and `Retry-After: 60`, and everything other than attachment upload keeps working. The first minutes after `docker compose up` with the profile on are this case, because ClamAV is still downloading its signatures while the app already serves. (src: docker/docker-compose.yml:161) (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy) (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_IsRefusedWhenItCannotBeScanned) (test: backend/internal/server/handler_attachments_scan_test.go#TestScanPolicy_DefaultsOnWhetherAScannerIsConfigured)
6. The attachments directory is not writable by uid 100 (a bind mount that is still `root:root`, which `attachments-init` exists to prevent): the server logs the WARN `attachment uploads are disabled until ATTACHMENT_DIR is fixed` (the reason is in its `error` field) at start, and ticket attachment uploads answer 503 `attachments_unavailable` until the directory is fixed; no restart is needed. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/attachment_storage.go#CheckAttachmentDir) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_UnwritableRefusesStaffUploadsAndTellsAdmins) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart)
7. A name in `docker/.env.example` (commented or not, matched as `NAME=` at the start of a line) that the `app` environment does not interpolate from `docker/.env`, and that is not one of the seven exempt names `GHD_VERSION`, `COMPOSE_PROFILES`, `HTTP_BIND`, `DB_PORT`, `DATABASE_URL`, `HTTP_PORT` and `ATTACHMENT_DIR`, fails `TestComposeForwardedEnvVars`. A hard-coded value does not count as a forward. A key that `.env.example` does not name is not checked. (test: backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars) (test: backend/internal/config/compose_env_test.go#TestInterpolates)
8. A forwarded default that differs from the pinned value fails `TestComposeEnvDefaults` for the five names it lists, `AUTH_RATE_LIMIT_PER_MINUTE` (`10`), `AUTH_THROTTLE_DELAY` (`1s`), `ACTOR_RATE_LIMIT_PER_MINUTE` (`300`), `OAUTH_RATE_LIMIT_PER_MINUTE` (`600`) and `LOG_LEVEL` (`info`); it checks that the compose value contains the expected text, not that it equals it. (test: backend/internal/config/compose_env_test.go#TestComposeEnvDefaults)
9. `docker compose` on a host without buildx, with the build override: `BUILDPLATFORM` is set only by buildx, and the Dockerfile comment says that without a default or fallback such a build stops with a clear `--platform` error. It also says a fallback would let the build finish with a binary for the wrong architecture, which the check in stage 2 cannot see ([#297](https://github.com/PubliciaLLC/go-help-desk/issues/297)). (src: backend/Dockerfile:36) (src: docker/docker-compose.build.yml:9)

> [!question] No test pins this.

10. `attachments-init` run by `scripts/check-compose-attachments.sh` against a volume in each of these states: root-owned and empty, missing, root-owned with files inside, owned by another uid with mode 700, and run twice. Each ends with a directory the app user can read, write and remove in. A directory that holds symlinks: the target of a link is left untouched. A directory already owned `100:101`: no file's owner, mode, mtime or `ctime` changes, and a root-owned file inside is not re-owned. (src: scripts/check-compose-attachments.sh#"root-owned and empty") (src: scripts/check-compose-attachments.sh#"no file's owner, mode, mtime or ctime changed") (src: scripts/check-compose-attachments.sh#"running it twice")

## Flows

```mermaid
flowchart LR
    db["db: postgres:17-alpine, healthy"] -->|service_healthy| app["app: ghcr image"]
    ai["attachments-init: chown /data/attachments"] -->|service_completed_successfully| app
    cv["clamav: profile antivirus"] -. not a dependency .-> app
```

Start order of the default stack. `clamav` is drawn dashed because `app` does not wait for it. Drawn from the `depends_on` blocks and the profile. (src: docker/docker-compose.yml:130) (src: docker/docker-compose.yml:39)

## Interfaces

### REST

Not applicable: Compose and the Dockerfile define no endpoints. The one route tooling uses is `GET /health` (rule 9). See [[release-process]].

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

### Variables Compose forwards

`app` in `docker/docker-compose.yml` sets 19 environment variables. Of the 21 fields of `config.Config`, 19 are set there; `APP_ENV` and `ATTACHMENT_DIR` are not. `APP_ENV` is read and has no effect (the server logs `APP_ENV is set but has no effect; it is ignored` when it is present), and `ATTACHMENT_DIR` takes its default `/data/attachments`, which is where the Compose file mounts `./data/attachments`. (method: `grep` of the `envconfig:"..."` tags in `backend/internal/config/config.go` counts 21; an `awk` over the `app` service's `environment:` keys counts 19; `comm` of the two lists leaves `APP_ENV` and `ATTACHMENT_DIR`.) (src: backend/internal/config/config.go#Config) (src: backend/cmd/server/main.go#appEnvNotice)

`docker/.env.example` names 21 variables (commented or not). 17 of them are forwarded to `app`; the other four, `GHD_VERSION`, `COMPOSE_PROFILES`, `HTTP_BIND` and `DB_PORT`, are read by Compose itself. `DATABASE_URL` and `HTTP_PORT` are forwarded but fixed, and are not in `.env.example`. (method: `perl` over `docker/.env.example` with the regular expression the test uses, `^#?\s*([A-Z_][A-Z0-9_]*)\s*=`, gives 21 distinct names; `comm` against the `app` keys gives 17 in common.) (test: backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars)

| Variable | Value in the Compose file | `config.Config` default | Source |
|---|---|---|---|
| `DATABASE_URL` | literal, rule 13 | none (required) | (src: docker/docker-compose.yml:138) |
| `BASE_URL` | `${BASE_URL:-http://localhost:8080}` | none (required) | (src: docker/docker-compose.yml:139) |
| `SESSION_SECRET` | `${SESSION_SECRET:?...}`, no default | none (required) | (src: docker/docker-compose.yml:149) |
| `JWT_SECRET` | `${JWT_SECRET:-}` | none | (src: docker/docker-compose.yml:152) |
| `HTTP_PORT` | literal `8080` | `8080` | (src: docker/docker-compose.yml:153) |
| `AUTH_RATE_LIMIT_PER_MINUTE` | `${...:-10}` | `10` | (src: docker/docker-compose.yml:168) |
| `AUTH_THROTTLE_DELAY` | `${...:-1s}` | `1s` | (src: docker/docker-compose.yml:169) |
| `TRUSTED_PROXIES` | `${...:-}` | none | (src: docker/docker-compose.yml:172) |
| `ACTOR_RATE_LIMIT_PER_MINUTE` | `${...:-300}` | `300` | (src: docker/docker-compose.yml:175) |
| `SETUP_TOKEN` | `${...:-}` | none | (src: docker/docker-compose.yml:177) |
| `OAUTH_RATE_LIMIT_PER_MINUTE` | `${...:-600}` | `600` | (src: docker/docker-compose.yml:178) |
| `CLAMAV_ADDR` | `${...:-}` | none | (src: docker/docker-compose.yml:179) |
| `SMTP_HOST` | `${...:-}` | none | (src: docker/docker-compose.yml:181) |
| `SMTP_PORT` | `${...:-587}` | `587` | (src: docker/docker-compose.yml:182) |
| `SMTP_USER` | `${...:-}` | none | (src: docker/docker-compose.yml:183) |
| `SMTP_PASSWORD` | `${...:-}` | none | (src: docker/docker-compose.yml:184) |
| `SMTP_FROM` | `${...:-}` | none | (src: docker/docker-compose.yml:185) |
| `SLA_ENABLED` | `${...:-false}` | `false` | (src: docker/docker-compose.yml:187) |
| `LOG_LEVEL` | `${...:-info}` | `info` | (src: docker/docker-compose.yml:188) |

Behind a reverse proxy, set `TRUSTED_PROXIES`: see [[env-vars#TRUSTED_PROXIES]] and "Behind a reverse proxy" in the README.

The meaning, validation and refusals for each variable are in [[env-vars]] and [[configuration-loading]]. Two facts matter to an operator and are in `Load` and `.env.example`: a negative `AUTH_RATE_LIMIT_PER_MINUTE` or `ACTOR_RATE_LIMIT_PER_MINUTE` or `OAUTH_RATE_LIMIT_PER_MINUTE` stops the server at start, and `0` turns the limit off; `SETUP_TOKEN`, when set, must be at least 16 bytes. (src: backend/internal/config/config.go#Load) (src: docker/.env.example#"a negative value stops the server at start")

Variables the server or its commands read that Compose does not forward: `SESSION_SECRET_PREVIOUS`, which `rotate-secrets` reads from the environment of that one command when it is the source of the old secret (see [[cli-subcommands]]); `GHD_ALLOW_ZERO_AUTH_THROTTLE`, a switch for tests that lets `AUTH_THROTTLE_DELAY` be zero when it is `1`; and `TEST_DATABASE_URL` and `TEST_DATABASE_OPTIONAL`, read only by the tests. (src: backend/cmd/server/secrets.go#rotateSecrets) (src: backend/internal/config/config.go#Load) (src: backend/internal/testutil/dbenv/dbenv.go#URL) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)

Changing `SESSION_SECRET` in Compose is three steps. Do it outside working hours, and ask people to save their work first: an open tab shows the maintenance screen at once, and unsent text is lost. Compose reads `docker/.env`, next to the compose file, for the new value. The old value is never written to that file.

```sh
# 1. Put the NEW value in docker/.env as SESSION_SECRET (keep the old value safe for step 2),
#    then restart the app. It starts in maintenance mode and the site shows "Maintenance in progress".
docker compose -f docker/docker-compose.yml up -d
# 2. Re-seal the stored secrets. It asks for the OLD value at a hidden prompt. Dry run first, then --confirm.
#    The prompt needs a terminal: `run` allocates one when you run it from a terminal, and -T turns that off.
docker compose -f docker/docker-compose.yml run --rm --no-deps app rotate-secrets
docker compose -f docker/docker-compose.yml run --rm --no-deps app rotate-secrets --confirm
# 3. Nothing else. The app leaves maintenance mode by itself, within a few seconds. Everyone signs in again.
```

A script has no terminal. Pipe the old value in as a file (`-T` turns the terminal off; `-` reads stdin, and `< old-secret.txt` feeds it from the script's own file):

```sh
docker compose -f docker/docker-compose.yml run --rm --no-deps -T app rotate-secrets --previous-secret-file - --confirm < old-secret.txt
```

`--previous-secret-file PATH` names a path inside the container, so it needs a bind mount that the container's user can read. The stdin form needs none.

The environment form (`-e SESSION_SECRET_PREVIOUS`, with the value read from the host shell) also works, but it puts the value in `docker inspect` for that run's container and in `/proc/1/environ` of it while it runs. Compose also reads `docker/.env` when it resolves `-e SESSION_SECRET_PREVIOUS`, so do not keep the old value in that file either. Prefer the prompt or the file:

```sh
read -rs SESSION_SECRET_PREVIOUS && export SESSION_SECRET_PREVIOUS
docker compose -f docker/docker-compose.yml run --rm --no-deps -T -e SESSION_SECRET_PREVIOUS app rotate-secrets --confirm
unset SESSION_SECRET_PREVIOUS
```

(src: backend/cmd/server/secrets.go#secretsCommand) (in this change: backend/cmd/server/secrets_previous_test.go, TestSecretsCommand_RotatesFromEachSource)

### Variables only Compose or the scripts read

- `GHD_VERSION`: the image tag, default `1.3.0-beta`. When 1.3.0 is released the default changes to `1.3.0` (the GA checklist is in [[release-process]]). The `.env.example` comment says the default is the beta tag until then, says released versions are published as `1.3.0` and `1.3`, the newest stable one also as `latest`, a prerelease under its exact name only, and `edge` is rebuilt on every push to the beta branch and is not for running an instance on. How the tags are produced is in [[release-process]]. (src: docker/docker-compose.yml:128) (src: docker/.env.example#"Not for running an instance on")
- `COMPOSE_PROFILES`: set to `antivirus`, together with `CLAMAV_ADDR=tcp://clamav:3310`, to start ClamAV; both lines are commented out in `docker/.env.example`. (src: docker/.env.example#"COMPOSE_PROFILES=antivirus")
- `GHD_TEST_PORT`, `GHD_TEST_INSTANCE`: the test database port and instance name, read by `scripts/test-db.sh` and, for the port, by the test Compose file (rules 21 and 24).
- `IMAGE`: read by `scripts/check-compose-attachments.sh`; with it unset the script builds `backend/Dockerfile` (slow, needs buildx). (src: scripts/check-compose-attachments.sh#"IMAGE=ghd-check-compose:local")

### Volumes

Bind mounts with host paths relative to the Compose file's directory, `docker/`:

| Host path | Container path | Service | Note |
|---|---|---|---|
| `./data/postgres` | `/var/lib/postgresql/data` | `db` | Database files. |
| `./data/clamav` | `/var/lib/clamav` | `clamav` | ClamAV signature database. |
| `./data/attachments` | `/data/attachments` | `attachments-init`, `app` | Attachment storage. |

(src: docker/docker-compose.yml:24) (src: docker/docker-compose.yml:50) (src: docker/docker-compose.yml:111) (src: docker/docker-compose.yml:190)

### Services and profiles

| Service | Image | Profile | Published ports | Networks |
|---|---|---|---|---|
| `db` | `postgres:17-alpine` | none | `127.0.0.1:5432` (`DB_PORT`) | `backend` |
| `clamav` | `clamav/clamav:stable`, `linux/amd64` | `antivirus` | none | `antivirus` |
| `attachments-init` | the app image, run as root | none | none | none (`network_mode: none`) |
| `app` | the app image | none | `8080:8080` (`HTTP_BIND`) | `backend`, `antivirus` |

Four services and one profile in total. (method: `awk` over the `services:` block of `docker/docker-compose.yml` for lines matching `^  [a-z-]+:$`, which lists `db`, `clamav`, `attachments-init`, `app`.) The test file defines one service, `testdb` (method: the same `awk` on `docker/docker-compose.test.yml`).

## Events and audit

Not applicable: the containers write to their logs only. The server's start log lines are in [[configuration-loading]].

## Security notes

- The database publishes to loopback only. The comment in the Compose file says Docker publishes a port ahead of the host firewall, so `"5432:5432"` would offer this database to the internet. The `app` port is published on every interface by default, and `HTTP_BIND` narrows it; nothing in the Compose file terminates TLS (rule 12). (src: docker/docker-compose.yml:15) (src: docker/docker-compose.yml:139)
- `SESSION_SECRET` has no default in the Compose file, so the only shared secret an operator can end up with is one copied from `.env.example`; the server starts on it, logs `INSECURE CONFIGURATION` at ERROR and flags it to administrators (edge case 3). (src: docker/docker-compose.yml:146) (src: backend/internal/config/insecure.go#Config.InsecureSecrets)
- `attachments-init` runs as root with two capabilities, for the time it takes to change an owner, and has no network (rule 15). `scripts/check-compose-attachments.sh` fails if the service gains a port, a second volume, another capability, a network, a different image from `app`, or a restart policy. (src: docker/docker-compose.yml:101) (src: scripts/check-compose-attachments.sh#"no capability beyond the ones it needs") (src: scripts/check-compose-attachments.sh#"it has no ports and nothing but the attachments mount")
- The runtime image adds `ca-certificates` and no other package (rule 5); the shell, `stat` and `find` that `attachments-init` runs are in the image it uses. (src: backend/Dockerfile:119)
- The database password in the Compose file is the fixed `helpdesk`. It is protected by the loopback binding and by the `backend` network, not by secrecy. (src: docker/docker-compose.yml:14)

## Tests that pin it

- `backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars`: each name in `docker/.env.example` is forwarded in the `app` environment with an interpolation of its own name, and the seven exempt names are skipped.
- `TestComposePublishedPorts` (in `backend/internal/config/compose_env_test.go`, added after this note's `verified_at`): the two `ports` entries, with their defaults and the database's loopback address.
- `backend/internal/config/compose_env_test.go#TestComposeEnvDefaults`: `AUTH_RATE_LIMIT_PER_MINUTE`, `AUTH_THROTTLE_DELAY`, `ACTOR_RATE_LIMIT_PER_MINUTE`, `OAUTH_RATE_LIMIT_PER_MINUTE` and `LOG_LEVEL` carry their defaults in the Compose file.
- `backend/cmd/server/args_test.go#TestServerArgsProblem` and `#TestMainRefusesAStrayArgument`: the entrypoint's argument rule, which the Dockerfile's `ENTRYPOINT` makes necessary.
- `backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength`, `backend/cmd/server/scanwarning_test.go#TestScanningOffWarning`, `backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_NamesNotValues`: what the server says when the Compose inputs are wrong or unedited.
- The attachments ownership check runs in CI as `scripts/check-compose-attachments.sh`. It is a shell script, not a Go test. It reads `attachments-init` out of `docker compose config`, asserts its shape (rule 15), and runs the service's own command against volumes in the states of edge case 10. (src: scripts/check-compose-attachments.sh#"the init service runs the same image as app") (src: .github/workflows/ci.yml:555)
- The CI image job builds `backend/Dockerfile` on an amd64 and an arm64 runner, starts the image with `docker run` (not with the Compose file) against a Postgres container, and polls `/health`; the steps "Reject a short SESSION_SECRET" and "Warn when running on the example env file" pin edge cases 2 and 3. No CI step runs `docker compose up` on `docker/docker-compose.yml`; `docker compose config` is the only call on it. See [[ci-pipelines]]. (src: .github/workflows/ci.yml:598) (src: .github/workflows/ci.yml:703) (src: .github/workflows/ci.yml:805) (src: scripts/check-compose-attachments.sh#"docker compose")
- The test Compose file is started by CI as `docker compose -f docker/docker-compose.test.yml up -d --wait`. (src: .github/workflows/ci.yml:205)

`TestComposeDefaultImageTag` pins the `GHD_VERSION` default to `1.3.0-beta` on all three Compose lines and in the `#GHD_VERSION=` example of `.env.example`, and fails with a message that names the GA flip. (in `backend/internal/config/compose_env_test.go`, added after this note's `verified_at`) No test pins the absence of `HEALTHCHECK`, the `db` credentials, the `restart` policies, the network layout or `scripts/test-db.sh` (a shell script with no test of its own).

## Rebuild checklist

- [x] C1 Not applicable: no tables.
- [x] C2 Not applicable: no routes of its own; `GET /health` is named in rule 9.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 Every forwarded variable is in the table under Configuration and in [[env-vars]].
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Not applicable: no events.
- [x] C7 Not applicable: no UI.
- [x] C8 Pinning tests named, and the shell checks that stand in for tests.
- [x] C9 Related ADRs: none. The Compose loopback binding has no ADR.
- [x] C10 Open questions flagged.
- [x] C11 Each service, profile, volume, network and forwarded variable is stated in this note.
- [x] Feature-specific: every compose service and profile described (the operations checklist item).
- To rebuild: write the three-stage `backend/Dockerfile` (rules 1 to 8), the root `.dockerignore` (rules 3 and 26), `docker/docker-compose.yml` with its four services, two networks and three bind mounts (rules 11 to 19), the build override (rule 20) and the test file with `scripts/test-db.sh` (rules 21 to 25). Proof: `TestComposeForwardedEnvVars`, `TestComposeEnvDefaults` and `TestServerArgsProblem` pass, `IMAGE=<image> scripts/check-compose-attachments.sh` prints `PASS`, and `docker compose up -d` with a 32-character `SESSION_SECRET` in `docker/.env` serves `GET /health` with 200.

## Open questions

- `GHD_VERSION` defaults to the literal `1.3.0-beta` on three lines of two Compose files, and `backend/internal/version/version.go` holds `1.3.0-beta.2`. The Compose default is deliberately the beta tag while 1.3.0 is unreleased, so no code compares it with the constant (`TestComposeDefaultImageTag` pins the literal, not the constant); `TestVersion_MatchesTheLatestTag` (in `backend/internal/version/version_test.go`) fails only when the newest `vX.Y.Z` tag is ahead of the constant. The Compose default is changed by hand at each release, and the GA checklist in [[release-process]] says so; is that the intended long-term mechanism? [[release-process]] says where the release steps are written down.
- The comment on the `db` service says: "The port is here so the test suite can run from the host." The suite now runs against `docker/docker-compose.test.yml` on port 5433, in CI and through `scripts/test-db.sh`. Does anything still need `127.0.0.1:5432` from the `db` service?

> [!question] DESIGN.md, in the paragraph under "Secrets at rest (1.3.0)" that begins "Compose makes the directory writable before the app starts.", says: "A named volume would strand 1.2 data, so `docker-compose.yml` has a one-shot `attachments-init` service instead: the same image as `app`, run as root with only `CHOWN` and `DAC_READ_SEARCH`, no network, which creates `/data/attachments` if missing and runs `chown -R 100:101` only when the top directory is not already owned by 100:101 (a restart on a large store walks nothing)." The service's script in `docker/docker-compose.yml` runs `find /data/attachments -depth -exec chown -h 100:101 {} +` inside that `if`.

> [!question] The comment above `TestComposeForwardedEnvVars` in `backend/internal/config/compose_env_test.go` reads: "TestComposeForwardedEnvVars verifies that every documented environment variable is forwarded in docker-compose.yml's app service, or is listed in Compose-only variables (GHD_VERSION, COMPOSE_PROFILES, HTTP_BIND, DB_PORT)." The `composeOnly` map in the test body lists seven names: `GHD_VERSION`, `COMPOSE_PROFILES`, `HTTP_BIND`, `DB_PORT`, `DATABASE_URL`, `HTTP_PORT` and `ATTACHMENT_DIR`.

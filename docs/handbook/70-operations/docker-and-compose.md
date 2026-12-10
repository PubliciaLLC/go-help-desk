---
title: Docker and Compose
type: note
area: operations
owner_area: ops
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/Dockerfile
  - docker/docker-compose.yml
  - docker/docker-compose.build.yml
  - docker/docker-compose.test.yml
  - docker/.env.example
  - scripts/test-db.sh
  - scripts/check-compose-attachments.sh
design_sections:
  - Tech Stack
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
("Go app + Postgres"). Everything else here is read from the files. DESIGN.md wins on conflict.

## Scope

In: `backend/Dockerfile`; the three Compose files under `docker/`; the variables Compose forwards from
`docker/.env` (named in [[env-vars]]); the volumes; the ports; the start order.

Out: what the release workflow does with the image ([[release-process]]); the CI jobs that build it
([[ci-pipelines]]); the console subcommands run with `docker compose exec` or `docker run`
([[cli-subcommands]]); moving an existing install to a new version ([[upgrade-and-rollback]]).

## Concepts

- **Image**: one image, `ghcr.io/publiciallc/go-help-desk`, with the tag `GHD_VERSION` (default `1.3.0`, a literal in the Compose file). Both the app and the attachments init service use it.
- **Service**: one container in the Compose file. Four are defined: `db`, `clamav`, `attachments-init` and `app`.
- **Profile**: a label that keeps a service from starting unless the profile is enabled. Only `clamav` has one, `antivirus`.
- **Test database**: a separate Compose project, `ghd-test` (`ghd-test-<instance>` when `scripts/test-db.sh` is given `GHD_TEST_INSTANCE`), that holds nothing after it stops. See [[testing-strategy]].

## Data

Not applicable: Compose defines no tables. The Postgres volume is a bind mount of `./data/postgres`, which holds the database files, see [[erd-overview]] for what the database holds.

## Rules

1. The image is built in three stages: a Node stage builds the frontend, a Go stage compiles `cmd/server` with `CGO_ENABLED=0`, and an Alpine stage runs the binary. (src: backend/Dockerfile:44) (src: backend/Dockerfile:59) (src: backend/Dockerfile:104)
2. The Go stage embeds the built frontend by copying it into `internal/ui/dist` before `go build`. (src: backend/Dockerfile:69) (src: backend/Dockerfile:80)
3. The runtime stage installs `ca-certificates` and nothing else, and the Dockerfile comment says the binary never shells out. (src: backend/Dockerfile:122)
4. The runtime user is `ghd`, uid 100 and gid 101, both pinned. The container runs as that user. (src: backend/Dockerfile:134) (src: backend/Dockerfile:141)
5. The image exposes port 8080 and its entrypoint is `/app/server`, so the arguments of `docker run` are arguments to the server binary. (src: backend/Dockerfile:143) (src: backend/Dockerfile:145)
6. The Dockerfile has no `HEALTHCHECK` instruction. Compose's `app` service has no `healthcheck:` either. (src: backend/Dockerfile:145)
7. A build checks that the binary's `GOARCH` equals the target architecture, and fails otherwise. (src: backend/Dockerfile:89)
8. `app` starts only after `db` reports healthy and `attachments-init` exits successfully. (src: docker/docker-compose.yml:130) (src: docker/docker-compose.yml:134)
9. `app` publishes `8080:8080`. `db` publishes `127.0.0.1:5432:5432` only, so the database is not reachable from other addresses. (src: docker/docker-compose.yml:136) (src: docker/docker-compose.yml:22)
10. `app` sets `HTTP_PORT` to the literal `8080`, and `DATABASE_URL` to the `db` service. Neither comes from `docker/.env`. (src: docker/docker-compose.yml:138) (src: docker/docker-compose.yml:153)
11. `app` reads `SESSION_SECRET` from `docker/.env` with no default. When it is unset, Compose stops with `set SESSION_SECRET in docker/.env (min 32 chars)`. (src: docker/docker-compose.yml:149)
12. `attachments-init` makes `/data/attachments` owned by uid 100 and gid 101 when its top directory is not already so, and runs as root with capabilities `CHOWN` and `DAC_READ_SEARCH` after `cap_drop: ALL`. It has no network. (src: docker/docker-compose.yml:60) (src: docker/docker-compose.yml:100) (src: docker/docker-compose.yml:107)
13. `clamav` runs only with the `antivirus` profile, and is pinned to `linux/amd64`. `app` does not depend on it. (src: docker/docker-compose.yml:39) (src: docker/docker-compose.yml:47)
14. Two networks separate the database from ClamAV: `db` is on `backend` only, `clamav` is on `antivirus` only, and `app` is on both. (src: docker/docker-compose.yml:1) (src: docker/docker-compose.yml:191)
15. `docker-compose.build.yml` replaces the image pull with a build from `backend/Dockerfile` with context at the repository root. It needs the buildx plugin. (src: docker/docker-compose.build.yml:17)
16. `docker-compose.test.yml` starts `testdb`, a Postgres 17 container with tmpfs data, no restart policy, and `fsync` turned off, on `127.0.0.1` at port `GHD_TEST_PORT` (default `5433`). (src: docker/docker-compose.test.yml:24) (src: docker/docker-compose.test.yml:39) (src: docker/docker-compose.test.yml:44) (src: docker/docker-compose.test.yml:53)
17. The test database is separate from the development database on purpose: the test file uses a database named `helpdesk_test` and the dev file uses `helpdesk`. (src: docker/docker-compose.test.yml:28) (src: docker/docker-compose.yml:12)
18. Health checks and restart policies. `db` runs `pg_isready -U helpdesk` every 5 s (timeout 5 s, 5 retries). `clamav` runs `clamdcheck.sh` every 30 s (timeout 10 s, 10 retries) with a 180 s start period. `db`, `clamav` and `app` have `restart: unless-stopped`. `attachments-init` has `restart: "no"`. `testdb` has no restart policy and its health check runs `pg_isready` every 1 s (timeout 3 s, 30 retries, 2 s start period). (src: docker/docker-compose.yml:10) (src: docker/docker-compose.yml:25) (src: docker/docker-compose.yml:51) (src: docker/docker-compose.yml:99) (src: docker/docker-compose.yml:129) (src: docker/docker-compose.test.yml:59)
19. Image build. The frontend stage runs `npm ci --prefer-offline` and `npm run build` on `node:24-alpine`. The Go stage runs `go build -trimpath -o /app ./cmd/server` on `golang:1.27-alpine`. Both build stages are pinned to `$BUILDPLATFORM`; the runtime stage on `alpine:3.23.5` is not. The image carries three OCI labels: `source` (`https://github.com/PubliciaLLC/go-help-desk`, which lets the registry link the package to the repository), `description`, and `licenses` (`AGPL-3.0-only`). (src: backend/Dockerfile:44) (src: backend/Dockerfile:48) (src: backend/Dockerfile:51) (src: backend/Dockerfile:59) (src: backend/Dockerfile:84) (src: backend/Dockerfile:104) (src: backend/Dockerfile:111)

## Edge cases

1. `docker compose up` with no `docker/.env`: stops at the `SESSION_SECRET` check, before any container starts. (src: docker/docker-compose.yml:149)
2. `CLAMAV_ADDR` unset and the `antivirus` profile off: the app starts and scanning is off. The compose comment says so. (test: backend/cmd/server/scanwarning_test.go#TestScanningOffWarning)
3. `CLAMAV_ADDR` set and ClamAV unreachable: uploads are refused while the scanner is down. The comment gives the policy default as "required". (src: docker/docker-compose.yml:161)

> [!question] No test pins edge case 3. The `required` default is in the scanner policy code, not in the Compose file, and this note did not read the policy code to confirm it.

4. A name in `docker/.env.example` that the `app` environment does not interpolate from `docker/.env` (and that is not one of the five exempt names) fails `TestComposeForwardedEnvVars`. A Compose key that `.env.example` does not name is not checked. (test: backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars)
5. A forwarded default that differs from the pinned value: fails `TestComposeEnvDefaults` for the five names it lists. (test: backend/internal/config/compose_env_test.go#TestComposeEnvDefaults)
6. `docker compose` on a host without buildx, with the build override: the Dockerfile stages need `BUILDPLATFORM`, which only buildx sets. The Dockerfile comment says the build fails rather than producing a wrong image. (src: backend/Dockerfile:36)

> [!question] No test pins edge case 6 for the classic builder. Compose's own comments in `docker-compose.build.yml` and `Dockerfile` say so, and this note did not run the classic builder.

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

Not applicable: Compose and the Dockerfile define no endpoints. The one route the image exposes that tooling uses is `GET /health`, which the release smoke test polls. See [[release-process]].

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

The variables Compose forwards from `docker/.env` to `app` are listed in [[env-vars]], with the compose column. Compose-only variables:

- `GHD_VERSION`: the image tag, default `1.3.0`. (src: docker/docker-compose.yml:128)
- `COMPOSE_PROFILES`: set to `antivirus` to start ClamAV. Named in `docker/.env.example` as a comment. (`docker/.env.example`)
- `GHD_TEST_PORT`, `GHD_TEST_INSTANCE`: the test database port and instance name, read by `scripts/test-db.sh`. With `GHD_TEST_INSTANCE` set and no port pinned or recorded, the script takes a free port from python3. With no instance it uses 5433 and refuses a pinned `GHD_TEST_PORT`. It refuses 5432 always. (src: docker/docker-compose.test.yml:39) (`scripts/test-db.sh`)

Volumes (bind mounts, relative to the directory Compose runs in, which is `docker/`):

| Host path | Container path | Service | Note |
|---|---|---|---|
| `./data/postgres` | `/var/lib/postgresql/data` | `db` | Database files. |
| `./data/clamav` | `/var/lib/clamav` | `clamav` | ClamAV signature database. |
| `./data/attachments` | `/data/attachments` | `attachments-init`, `app` | Attachment storage. |

Services and profiles, as defined in `docker/docker-compose.yml`:

| Service | Image | Profile | Published ports | Networks |
|---|---|---|---|---|
| `db` | `postgres:17-alpine` | none | `127.0.0.1:5432` | `backend` |
| `clamav` | `clamav/clamav:stable`, `linux/amd64` | `antivirus` | none | `antivirus` |
| `attachments-init` | the app image, run as root | none | none | none (`network_mode: none`) |
| `app` | the app image | none | `8080:8080` | `backend`, `antivirus` |

Four services and one profile in total. (method: `awk` over the `services:` block of `docker/docker-compose.yml` for lines matching `^  [a-z-]+:$`, which lists `db`, `clamav`, `attachments-init`, `app`.)

The test file defines one service, `testdb` (method: the same `awk` on `docker/docker-compose.test.yml`).

## Events and audit

Not applicable: the containers write to their logs only. The server's start log lines are in [[configuration-loading]].

## Security notes

- The database publishes to loopback only. The comment in the Compose file says a published port on `0.0.0.0` is reachable past a host firewall. (src: docker/docker-compose.yml:15)
- `SESSION_SECRET` has no default in the Compose file, so a copied example secret is the only way to start with a shared secret. The example file's value is refused or flagged by the server. (src: docker/docker-compose.yml:146)
- `attachments-init` runs as root with two capabilities, for the time it takes to change the owner, and has no network. (src: docker/docker-compose.yml:101)
- The runtime image has no shell utilities beyond what Alpine and `ca-certificates` bring. (src: backend/Dockerfile:119)

## Tests that pin it

- `backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars`: each name in `docker/.env.example` is forwarded in the `app` environment with an interpolation, and the Compose-only names are skipped.
- `backend/internal/config/compose_env_test.go#TestComposeEnvDefaults`: `AUTH_RATE_LIMIT_PER_MINUTE`, `AUTH_THROTTLE_DELAY`, `ACTOR_RATE_LIMIT_PER_MINUTE`, `OAUTH_RATE_LIMIT_PER_MINUTE` and `LOG_LEVEL` have their defaults.
- `backend/cmd/server/args_test.go#TestServerArgsProblem`: the entrypoint's argument rule, which the Dockerfile's `ENTRYPOINT` makes necessary.
- The attachments ownership check runs in CI as `scripts/check-compose-attachments.sh`. It is a shell script, not a Go test, and it runs `attachments-init` against root-owned, missing and already-owned directories. (`scripts/check-compose-attachments.sh`)

No test pins the `HEALTHCHECK` absence, the `GHD_VERSION` default or the `db` port binding. The CI image job checks that the image starts, see [[ci-pipelines]].

## Rebuild checklist

- [x] C1 Not applicable: no tables.
- [x] C2 Not applicable: no routes.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 Every forwarded variable is in [[env-vars]].
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Not applicable: no events.
- [x] C7 Not applicable: no UI.
- [x] C8 Pinning tests named.
- [x] C9 Related ADRs: none. The Compose loopback binding has no ADR.
- [x] C10 Open questions flagged.
- [x] C11 Each service, profile and volume is stated in this note.
- [x] Feature-specific: every compose service and profile described (the operations checklist item).

## Open questions

> [!question] `GHD_VERSION` defaults to the literal `1.3.0` in three places. No test ties it to the version constant or to the release tag. Is it updated by hand at each release?

> [!question] The Compose comment on `db` says the port is published for the test suite run from the host. The test suite now uses `docker-compose.test.yml` on port 5433, so the `db` port may be needed only for development. Is it still required?

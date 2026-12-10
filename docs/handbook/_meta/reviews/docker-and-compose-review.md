---
title: Review of docker-and-compose
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of docker-and-compose

Accuracy review of the note `docker-and-compose` (folder `70-operations`), read against
`backend/Dockerfile`, `docker/docker-compose.yml`, `docker/docker-compose.build.yml`,
`docker/docker-compose.test.yml`, `scripts/test-db.sh` and
`backend/internal/config/compose_env_test.go` at the pinned commit. Reviewer: Fable. The note was
not edited.

## Summary verdict

**PASS WITH FIXES.** 43 claims checked: 2 wrong, 2 imprecise, 0 unverifiable (9%).

Neither wrong claim is a security claim. The four security notes are true. Every Dockerfile and
Compose line citation in Rules 1 to 15 points at the line it claims. The service count (four) and
the profile count (one) were recounted and hold. The two wrong claims are about test tooling: what
`TestComposeForwardedEnvVars` catches, and when `scripts/test-db.sh` picks a free port.

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Three stages: Node, Go with `CGO_ENABLED=0`, Alpine | Rule 1 | TRUE | `Dockerfile` lines 44, 59, 80, 104 | none |
| 2 | The frontend is copied into `internal/ui/dist` before `go build` | Rule 2 | TRUE | lines 69, 80 | none |
| 3 | Runtime installs `ca-certificates` only | Rule 3 | TRUE | line 122 | none |
| 4 | User `ghd`, uid 100, gid 101, pinned | Rule 4 | TRUE | lines 134, 141 | none |
| 5 | Port 8080 exposed; entrypoint `/app/server` | Rule 5 | TRUE | lines 143, 145 | none |
| 6 | No `HEALTHCHECK`; `app` has no `healthcheck:` | Rule 6 | TRUE | whole files read | none |
| 7 | The build checks `GOARCH` against the target | Rule 7 | TRUE | lines 89 to 96 | none |
| 8 | `app` waits for `db` healthy and `attachments-init` completed | Rule 8 | TRUE | compose lines 130 to 134 | none |
| 9 | `8080:8080`; `db` on `127.0.0.1:5432:5432` | Rule 9 | TRUE | lines 136, 22 | none |
| 10 | `HTTP_PORT` literal, `DATABASE_URL` fixed | Rule 10 | TRUE | lines 138, 153 | none |
| 11 | `SESSION_SECRET` has no default; Compose stops with the message | Rule 11 | TRUE | line 149; the full message goes on `— copy docker/.env.example` | none |
| 12 | `attachments-init`: chown when not 100:101, root, `CHOWN` and `DAC_READ_SEARCH`, no network | Rule 12 | TRUE | lines 88 to 111 | none |
| 13 | `clamav` only with `antivirus`, pinned to `linux/amd64` | Rule 13 | TRUE | lines 39 to 47 | none |
| 14 | Two networks; `app` on both | Rule 14 | TRUE | lines 1 to 5, 30, 57, 191 | none |
| 15 | The build override builds `backend/Dockerfile` with context `..` | Rule 15 | TRUE | `docker-compose.build.yml` lines 17 to 22 | none |
| 16 | `testdb`: Postgres 17, tmpfs, no restart policy, `fsync` off, `127.0.0.1`, default 5433 | Rule 16 | IMPRECISE (A) | true; but `fsync=off` is line 53 and no cited line shows it | see A |
| 17 | Test database `helpdesk_test`, dev database `helpdesk` | Rule 17 | TRUE | test file line 28; compose line 12 | none |
| 18 | No `docker/.env`: stops at the `SESSION_SECRET` check | Edge case 1 | TRUE | line 149 (unless the shell exports the variable) | none |
| 19 | Scanning off when `CLAMAV_ADDR` unset | Edge case 2 | TRUE | `emitScanWarning` | none |
| 20 | The comment gives the policy default as "required" | Edge case 3 | TRUE | compose lines 161 to 166 | none |
| 21 | "A Compose `app` environment key that a `.env.example` name does not match: fails `TestComposeForwardedEnvVars`" | Edge case 4 | WRONG | the test walks the names in `.env.example` and requires each to be interpolated in `app.environment`; a Compose key with no `.env.example` name passes | see fixes |
| 22 | A changed default fails `TestComposeEnvDefaults` for five names | Edge case 5 | TRUE | the `cases` slice has five rows | none |
| 23 | Without buildx the stages have no `BUILDPLATFORM` | Edge case 6 | TRUE | `Dockerfile` lines 20 to 36 | none |
| 24 | Start-order diagram | Flows | TRUE | `depends_on`, `profiles` | none |
| 25 | `GHD_VERSION` default `1.3.0` | Configuration | TRUE | lines 88, 128; build file line 19 | none |
| 26 | `COMPOSE_PROFILES` named in `.env.example` as a comment | Configuration | TRUE | `.env.example` | none |
| 27 | "The script takes a free port from python3 when `GHD_TEST_PORT` is not set, so the `5433` default in the Compose file applies only when the file is run directly" | Configuration | WRONG | `scripts/test-db.sh`: the python3 pick runs only when `GHD_TEST_INSTANCE` is set and no port is pinned or recorded; with no instance the script sets `GHD_TEST_PORT="${GHD_TEST_PORT:-5433}"` and refuses a pinned port | see fixes |
| 28-30 | Three volume rows | Volumes table | TRUE | lines 24, 50, 111, 190 | none |
| 31-34 | Four service rows | Services table | TRUE | compose file | none |
| 35 | Four services, one profile; one service in the test file | Counts | TRUE | recount: `db`, `clamav`, `attachments-init`, `app`; `testdb` | none |
| 36 | Test database is "a separate Compose project, `ghd-test`" | Concepts | IMPRECISE (B) | `name: ghd-test` in the file; `test-db.sh` uses `ghd-test-<instance>` when an instance is named | see B |
| 37-40 | Four security notes | Security notes | TRUE | lines 15 to 22, 146 to 149, 99 to 109; `Dockerfile` 115 to 122 | none |
| 41-43 | Tests: the two compose tests, `TestServerArgsProblem`, the shell check run in CI | Tests that pin it | TRUE | `ci.yml` line 346 runs `IMAGE=ghd:ci scripts/check-compose-attachments.sh` | none |

## Gap list

A rebuilder would have to guess these, none of which is in the note:

1. The base image versions: `node:24-alpine`, `golang:1.27-alpine`, `alpine:3.23.5`.
2. The build commands: `npm ci --prefer-offline`, `npm run build`, `go build -trimpath -o /app ./cmd/server`,
   and that the two build stages are pinned to `$BUILDPLATFORM` while the runtime stage is not.
3. The three OCI labels (source, description, licence `AGPL-3.0-only`), and why the source label
   matters for the registry.
4. The exact `DATABASE_URL` Compose sets: `postgres://helpdesk:helpdesk@db:5432/helpdesk?sslmode=disable`,
   and the `db` credentials (`helpdesk` for database, user and password).
5. The health checks: `db` runs `pg_isready -U helpdesk` every 5 s (timeout 5 s, 5 retries);
   `clamav` runs `clamdcheck.sh` every 30 s with a 180 s start period and 10 retries.
6. The restart policies: `unless-stopped` for `db`, `clamav` and `app`; `"no"` for `attachments-init`.
7. The `attachments-init` command itself (the `stat` test and `find -depth -exec chown -h 100:101`),
   and why children are changed before the directory.
8. The test database's other settings: `synchronous_commit=off`, `full_page_writes=off`,
   `max_connections=200`, `POSTGRES_INITDB_ARGS: "--no-sync"`, and its health check (1 s interval,
   30 retries).

## Diagram check

One flowchart. Both edges into `app` match `depends_on` (lines 130 to 134). The dashed `clamav`
edge is right: `app` names no dependency on it. Three nodes plus `app`; within the size limit.

## Open questions check

Both are real. `GHD_VERSION:-1.3.0` appears three times and no test ties it to `version.Version`.
The `db` port comment does say the port is for running the suite from the host.

## Required fixes

1. Edge case 4. Old: `A Compose app environment key that a .env.example name does not match: fails TestComposeForwardedEnvVars.`
   New: `A name in docker/.env.example that the app environment does not interpolate from docker/.env (and that is not one of the five exempt names): fails TestComposeForwardedEnvVars. A Compose key that .env.example does not name is not checked.`
2. Configuration, `GHD_TEST_PORT`. Old: `The script takes a free port from python3 when GHD_TEST_PORT is not set, so the 5433 default in the Compose file applies only when the file is run directly.`
   New: `With GHD_TEST_INSTANCE set and no port pinned or recorded, the script takes a free port from python3. With no instance it uses 5433 and refuses a pinned GHD_TEST_PORT. It refuses 5432 always.`
3. Rule 16: add a citation to `docker/docker-compose.test.yml` line 53 for `fsync=off`.
4. Concepts. Old: `a separate Compose project, ghd-test` New:
   `a separate Compose project, ghd-test (ghd-test-<instance> when scripts/test-db.sh is given GHD_TEST_INSTANCE)`
5. Add the facts of gaps 1, 2, 4, 5 and 6 as rules or a table. C11 is ticked, and it is not met
   without them.

## What I could not check

- Edge case 3: the `required` default of the scan policy is in the scanner code, which this note
  does not cite and I did not trace. The note flags it.
- Edge case 6 for the classic builder: no build was run.
- `scripts/check-compose-attachments.sh` was not run (it needs the image).

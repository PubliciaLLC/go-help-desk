# Contributing to Go Help Desk

All contributions are welcome: bug reports, documentation improvements, and code changes.

## Before writing code

1. **Read [docs/DESIGN.md](docs/DESIGN.md).** It is the specification. Every feature and behavior described there is intentional. If something is ambiguous or you think the design is wrong, open an issue to discuss it. Don't work around it.
2. **Check the issue tracker.** Your bug may already be filed, or your feature may already be planned or deliberately excluded.
3. **Open an issue for non-trivial changes** before submitting a PR. This prevents wasted effort if the direction isn't right.
4. **Tests are required.** Write a failing test that defines "done" before implementing anything. No untested code will be merged.

Go Help Desk is licensed under the [GNU Affero General Public License v3.0](LICENSE). By contributing you agree that your contributions will be released under the same license.

---

## Development environment

### Requirements

- Go 1.27+
- Node.js 24+ and npm
- PostgreSQL 17+ (local or Docker)
- [sqlc](https://sqlc.dev) (for schema changes)

### Backend

```sh
cd backend
go mod download
```

Start the backend server:

```sh
DATABASE_URL="postgres://localhost:5432/helpdesk_dev?sslmode=disable" \
BASE_URL="http://localhost:8080" \
SESSION_SECRET="dev-session-secret-change-me-32c" \
ATTACHMENT_DIR="$HOME/ghd-attachments" \
go run ./cmd/server
```

`JWT_SECRET` is optional here: left unset, the server generates a key and stores it in the database. The example value `dev-jwt-secret-change-me` is ignored if you do set it.

`ATTACHMENT_DIR` defaults to `/data/attachments`, which a non-root developer cannot create. The server creates the directory at startup if it is missing, so the parent must be writable by your user; if it cannot be written, the server logs a warning and refuses uploads. Keep it outside the repository: `backend/data` is not gitignored.

### Frontend

```sh
cd frontend
npm ci
npm run dev   # starts at http://localhost:5173
```

The Vite dev server proxies `/api` and `/mcp` to `:8080`.

### Optional: local email

To test email notifications locally without an SMTP server, use [Mailpit](https://mailpit.axllent.org):

```sh
docker run -d -p 1025:1025 -p 8025:8025 axllent/mailpit
```

Then add to your backend environment:

```sh
SMTP_HOST=localhost
SMTP_PORT=1025
SMTP_FROM=dev@localhost
```

View captured emails at `http://localhost:8025`.

### Building and the version string

To override the version string at build time:

```sh
go build -ldflags "-X github.com/publiciallc/go-help-desk/backend/internal/version.Version=1.0.0" ./cmd/server
```

The Docker build path is `docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build`, run from the `docker/` directory. It needs Docker Buildx. See [Building from source](https://gohelpdesk.org/docs/getting-started#build-from-source).

---

## Running tests

### Integration tests (Postgres)

Integration tests skip themselves when `TEST_DATABASE_URL` is unset, so the unit tests (below) need nothing installed. To run the full suite you need a throwaway Postgres. `scripts/test-db.sh` manages one:

```sh
./scripts/test-db.sh up                                  # start it, wait until it accepts connections
./scripts/test-db.sh test                                # start it, run the suite, leave it running
./scripts/test-db.sh test ./internal/server/ -run OIDC   # the same, for one package; extra arguments go to go test
./scripts/test-db.sh once                                # start it, run the suite, tear everything down
./scripts/test-db.sh down                                # destroy it
```

The database is ephemeral: it lives in a tmpfs, listens on **5433** so it can never be confused with the dev stack on 5432, and runs with `fsync=off`. `test` leaves it running until you run `down`. `once` removes it when the run ends.

Without a name there is one shared database, `ghd-test` on port 5433, and two runs at once tear each other's database down, because `once` ends by removing it. To run several at once (two worktrees, or two agents), give each its own instance name, and each gets its own database on its own free port:

```sh
GHD_TEST_INSTANCE=pr368 ./scripts/test-db.sh once
```

Use one name per worktree. `GHD_TEST_PORT` pins the port of a named instance, and the script refuses it without an instance name, because on the shared database it would recreate the database under anyone using it. Nothing persists between runs and nothing needs seeding: `testutil.NewDB` applies the migrations on first connect, and each test rolls back its own transaction.

The suite records a checksum of every migration it applies. If it stops with "the test database was migrated by different migration files than this tree's", the database was migrated by another branch that numbered a migration the same as yours, or a migration you edited after it was applied. golang-migrate tracks only the number, so it would otherwise call the database up to date and your tests would fail on a missing table. The suite also stops when this tree has a migration that the database went past under a higher number another branch recorded, because golang-migrate never applies a version below the one a database is at. The remedy is the same: recreate the test database (`./scripts/test-db.sh down`, with the same `GHD_TEST_INSTANCE` if you set one). Pointing `TEST_DATABASE_URL` at the dev database adds one table, `testutil_migration_checksums`, which the server ignores. If two open branches both add the next migration number, the second one to merge renumbers.

On macOS the script will start [colima](https://colima.run) if no container runtime is responding, and stop it again on teardown, so no VM idles between runs:

```sh
brew install colima
```

Do **not** run `brew services start colima`, because that restarts the VM at every login, which is what this setup exists to avoid.

To run the suite against the development stack's database instead, which the suite will migrate:

```sh
cd backend
TEST_DATABASE_URL="postgres://helpdesk:helpdesk@localhost:5432/helpdesk?sslmode=disable" go test ./...
```

### Unit tests (no DB required)

```sh
cd backend
go test ./internal/domain/... ./internal/config/... ./internal/middleware/... ./internal/server/notify/...
```

### Full check

```sh
cd backend
go build ./...
go vet ./...
go test ./internal/domain/... ./internal/config/... ./internal/middleware/... ./internal/server/notify/...
TEST_DATABASE_URL="..." go test ./... -race -count=1 -timeout 20m
```

If `TEST_DATABASE_URL` is not set, integration tests are skipped (not failed), except under `CI=true`, where they fail unless `TEST_DATABASE_OPTIONAL=1` is set (CI sets it in the two steps that run without a database on purpose: the unit-test step and the site OpenAPI spec tests). `-timeout 20m` is what CI uses: `internal/server` alone can run longer than `go test`'s default ten minutes under `-race`.

### The SSO parity tests (SAML and OIDC)

`backend/internal/server/sso_parity_test.go` runs each sign-in scenario through SAML and through OIDC with one driver, and each row of its table says what each protocol must answer. A difference between the two is written into the row with its reason, so it is a decision and not a drift. `sso_oidc_decisions_test.go` holds the OIDC rules that have no SAML twin (https-only issuer, a save that must load, the sweep, the refusal log).

A part of a row that is not true yet carries a `pending` stage, and the test skips with that stage in its reason. The stage that fixes it deletes the `pending` field in the same commit. To run the table as it will be once every stage has landed, and watch the pending parts fail:

```sh
SSO_PARITY_PENDING=1 ./scripts/test-db.sh test ./internal/server/ -run 'TestSSOParity|TestOIDC|TestSaveOIDC|TestGetOIDCConfig|TestSecurityWarnings_AStoredRedirectURL|TestPatchSettings_RequireSAML|TestAdminClearsAnSSOBinding'
```

### The parity matrix (routes, tools, and who may call them)

Every route and every MCP tool is called as every kind of caller, under every setting that changes who may call it, and the class of each answer and the keys of its body are compared with two checked-in files: `backend/internal/server/testdata/parity/rest.golden` and `mcp.golden`. The tests are `TestParity*` in `backend/internal/server` and `TestCapability*` there and in `backend/internal/domain/capability`, beside the route-policy and OpenAPI tests that a new route also has to satisfy. They need the test database: without `TEST_DATABASE_URL` (the script sets it) they skip, and the run still says `ok` (under `CI=true` they fail unless `TEST_DATABASE_OPTIONAL=1` is set). Run the whole of both packages, with no `-run`:

```sh
./scripts/test-db.sh test ./internal/server/ ./internal/domain/capability/...
```

This takes about 165 seconds on a quiet machine, and over three minutes when other work is running (the `./internal/server/` package; the capability package is under a second). Do not narrow it to `-run 'TestParity|TestCapability|TestRoutePolicy|TestOpenAPI'`: `TestLeak*` (the canary and leak-rule tests), `TestTwin*` (the twin comparison's own tests) and `TestMCPRefusalClass*` (the MCP refusal classifier) are part of the same guards and are not in that pattern, so a narrowed run is green while one of them is red. The parity tests alone (`-run 'TestParity|TestCapability'`) take about 19 seconds on a quiet machine, and that is the time that has a budget: 45 seconds, or 120 seconds under `-race -shuffle=on` (about 98 measured). If a change pushes it past that, fix the change, not the budget.

The script runs `go test` in `backend/` with the arguments you give it. Working in a second worktree or beside another agent, set `GHD_TEST_INSTANCE` as described above, or the two runs share one database.

**When you add a route**

1. Run the tests above. `TestRoutePolicy_EveryMachineRouteIsListed` prints the line to paste into `routePolicy` (`internal/server/route_policy_test.go`). Paste it, then run `gofmt -w` on the file (CI checks formatting). A route that asks for a fresh sign-in for some bodies needs `stepUp: stepUpConditional` added by hand, and any step-up route changes the counts in `TestRoutePolicy_StepUpCounts`.
2. `TestCapability_EveryRouteHasACap` names the route and prints the line to add. Add `"METHOD /api/v1/path": {<Cap>},` to `RouteCaps` (`internal/domain/capability/captest/routes.go`) and run `gofmt -w` on it. If no row of the capability table describes what the route lets a caller do, that is a design change: add the row to the table in `docs/DESIGN.md` first.
3. If the route takes a body, give it one the route accepts in `parityBodies` (`internal/server/parity_bodies_test.go`). If its path has a parameter the harness does not know, add it to `parityParam` in the same file.
4. Add the route to `docs/api/openapi.yaml` (`TestOpenAPISpec_CoversEveryRoute` fails until you do). An operation that only some roles may call must start its description by saying so (`TestOpenAPISpec_AuthMatchesRouter`), so copy a neighbour.
5. Regenerate the goldens:

   ```sh
   ./scripts/test-db.sh test ./internal/server/ -run 'TestParityMatrix' -update-parity
   ```

   Then run the tests in the first command again, without the flag. They must pass. `-update-parity` writes the files even when a guard objects, so a regenerated file is not a passing one.
6. Read `git diff backend/internal/server/testdata/parity/`. Every changed row is a change in what some caller is answered. Expect one row per caller for a new route that no setting gates (53 callers) and more for a new `GET` route: `anon`, `guest`, `req` and `oauth_user_role` (the requester class, `parityRequesterClass`) send every `GET` key in each of the 21 REST settings profiles as well; no other caller gets a row for a route that is not under `/api/v1/tickets/{id}` and that no setting gates. Count the requester-class and guest callers from the caller table in `parity-harness.md` (rule 2) rather than from older figures; the 113 quoted there is the pre-CC count (49 + 4 × 16); by the same rule the CC build's figure is 137 (53 + 4 × 21), derived from the code and not run. The five `req_oauth/*` callers (MCP connection tokens) have rows on REST in the base profile only (and in `sso_on` for the six single sign-on routes that run only there), where every route but the public ones answers them `401`; they are served only on MCP, in the `connections_on` profile, so a new tool also gets rows for them there. A route that a setting gates, or that is under a ticket, gets more. A changed row you did not expect is the test doing its job: find out why before committing.

**When you remove a route**, take it out of the same places (`routePolicy`, `RouteCaps`, `parityBodies`, `docs/api/openapi.yaml`) and regenerate: the tests name what is left over, and `-update-parity` drops the stale golden rows.

**When you add an MCP tool.** Every tool has a REST route it mirrors (its twin): if that route is new, do the route steps first. Then:

1. Register the tool in `internal/mcp/server.go`, with its annotations in `toolHints` (`internal/mcp/envelope.go`) and its name in `ticketTools` or `nonTicketTools` (`internal/mcp/classification.go`).
2. Give its capability a constant (`capability/caps.go`) and a row in `capability/table.go` whose MCP column names the tool. A row names one tool, so a second tool on an existing capability is not possible; a new row is a design change, so add it to `docs/DESIGN.md` first. Add the tool to `ToolCaps` and `ToolScopes` (`capability/tools.go`) and to `captest.Twins` (`capability/captest/twins.go`; every tool has one, naming its REST route and declaring each way the answers differ).
3. Add a key to `mcpKeys` with its `Twin` route (`internal/server/parity_mcp_test.go`), and a case to the tests that drive every tool (`mcp_untrusted_test.go` and `protect_mcp_scope_test.go` in `internal/server`).
4. Update the tool counts, which are literals: `mcpExpectedList` (`parity_mcp_test.go`), the lists in `internal/server/mcp_envelope_test.go`, `capability_test.go` (`mcpNames` and the per-persona counts) and `tools_test.go` in `capability`, and `envelope_test.go` in `internal/mcp` (the counts, the read-tool list and the annotations table); and the counts in `README.md`, `docs/ITILFITGAP.md` and `docs/upgrade-notes-1.3.0.md`.
5. Run `./internal/mcp/` as well as the command above (`TestToolCaps_*`, `TestToolAnnotations` and the classification test live there), then steps 5 and 6 of the route list.

**When a test says an answer and the table disagree**: the capability table says a caller may not do something and the server let them (or the reverse). Fix the code or the table. If the answer is right and deliberate, declare it as an `Exception` with its reason in `internal/domain/capability/captest/exceptions.go`. Do not regenerate the golden to make a guard pass: the guards do not read it.

**In the pull request**, say how many golden rows changed and why. Copy this checklist into the description of a pull request that adds, removes or re-groups a route or a tool:

```markdown
- [ ] Routes added, removed or re-grouped: listed, each with its `routePolicy` row and `RouteCaps` capability
- [ ] `rest.golden`: N rows added, N removed, N changed. `mcp.golden`: N / N / N
- [ ] Every changed (not added) row is explained: which caller is now answered differently, and that it is intended
- [ ] No row's class moved from a refusal (401/403/404) to `2xx` or `ok` without a sentence saying why
- [ ] New Exceptions, `parityKnown*` or `parityUnexercised` entries: listed with their reason (none is the expected answer)
- [ ] Step-up counts (`TestRoutePolicy_StepUpCounts`) unchanged, or changed by decision
- [ ] `./scripts/test-db.sh test ./internal/server/ ./internal/domain/capability/...` passes in full (no `-run`)
- [ ] `./scripts/test-db.sh test -race -shuffle=on -run 'TestParity|TestCapability' ./internal/server/ ./internal/domain/capability/...` on a fresh test database: time taken
```

### Test-coverage guard

CI fails a pull request that adds or changes Go code without tests. Run the same check locally before you push:

```sh
scripts/check-test-coverage.sh            # defaults to origin/main...HEAD
scripts/check-test-coverage.sh main HEAD  # or name the refs explicitly
```

It reports two levels:

- **Blocking:** a change lands in a package with no tests at all, or adds a new `.go` file with no test accompanying it.
- **Warning:** a package with existing tests was changed but no test changed with it. Not fatal, but if the change alters behaviour, a test should move too.

Generated and wiring-only paths are exempt; the list is at the top of the script. Note that the guard only checks a test *exists*. It cannot tell a real assertion from a line that makes a fake satisfy a new interface. It is a floor, not a substitute for reading the tests.

### Frontend tests

```sh
cd frontend
npm test          # unit tests (vitest)
npm run test:e2e  # browser tests (Playwright)
```

`npm run test:e2e` runs the browser tests in Chromium and WebKit (plus a `markdown-dos` project that stresses the Markdown renderer). It builds the frontend (into `frontend/dist-e2e-<port>`, ignored by git) and serves that production build with `vite preview` itself, because the bundle is what ships and the dev server's on-demand module transforms and hot-reload socket flaked the timing tests under load. Set `PW_DEV=1` to use the dev server instead, for a test being written. Every backend call is mocked inside each test, so it needs neither Postgres nor the Go server. The spec files in `frontend/e2e/` cover phone-width layout (`mobile-layout.spec.ts`), Markdown rendering (`markdown.spec.ts`, `markdown-dos.spec.ts`), long text (`long-text.spec.ts`, `lazy-layout.spec.ts`), guest attachments (`guest-attach.spec.ts`), the after-upgrade wizard (`after-upgrade.spec.ts`), archive buttons on Admin → Categories (`categories-archive.spec.ts`), the email template editor (`email-templates.spec.ts`) and the shared select control (`select.spec.ts`). Install the browsers once with `npx playwright install chromium webkit` before the first run.

It starts its own server on port 5183 and fails if something already holds that port, rather than testing the wrong checkout. Running several worktrees at once: give each its own port with `PW_PORT=5190 npm run test:e2e`. `PW_REUSE=1` reuses a server already on `PW_PORT`; use it only if that server is this checkout's.

---

## Schema changes

1. Add a numbered migration pair to `backend/internal/database/migrations/` (e.g. `000010_foo.up.sql` / `000010_foo.down.sql`). Always write both directions.
2. Add queries to `backend/queries/`.
3. Run `sqlc generate` from `backend/`. Review the diff in `backend/internal/dbgen/`. Never hand-edit that directory.
4. Add store methods in `backend/internal/database/<feature>store/` that call the generated functions.
5. Add integration tests before using the new code in domain services or HTTP handlers.

---

## The website's copy of the API description

`docs/api/openapi.yaml` is the source. The website keeps a byte-identical copy, pinned to an app commit, on its own branch. Nobody copies it by hand: `.github/workflows/site-openapi.yml` pushes it to the site branch when the spec changes on the release branch, and again at each release tag. It runs the spec tests first and publishes nothing if they fail.

Two repository variables (Settings → Secrets and variables → Actions → Variables) say where it writes, and if either is unset the workflow does nothing and says so in its run summary:

- `SITE_OPENAPI_SOURCE`: the branch that feeds the site, for example `v1.3.0-beta`.
- `SITE_OPENAPI_BRANCH`: the site branch it commits to, for example `v1.3.0-beta-web`.

At the start of each minor version, point both at the new release branch and its site branch. Pushes to any other branch are ignored. A tag counts only if it is `v<major>.<minor>.<n>` for the line named by `SITE_OPENAPI_SOURCE` (`v1.3.0-beta` means `v1.3.<n>`), with no suffix, and its commit is on that branch, so cut release tags on the release branch. A `v1.2.x` hotfix tag, a pre-release tag or a tag of the next line is ignored, which matters because `main` is merged forward into the release branch and ancestry alone cannot tell the lines apart. A tag pins only a commit that descends from the current pin, so a late tag cannot move the site back. The site branch's own `scripts/openapi-sync.sh` documents the manual fallback (`pull`, `check`, `stale`).

---

## Code conventions

For code conventions, see [docs/code-conventions.md](docs/code-conventions.md).

---

## PR process

1. **Fork and branch.** Create a feature branch from `main`. Name it descriptively: `feat/webhook-retries`, `fix/sla-timer-pause`.
2. **Keep the diff small.** One logical change per PR. Split refactoring from feature work.
3. **Tests green.** Run the full test suite locally before opening the PR.
4. **Write a clear description.** Explain what the change does and why. Link to the relevant issue.

### What gets merged quickly

- Bug fixes with a regression test
- Documentation improvements
- Features explicitly called out in DESIGN.md for the current version
- Small, well-scoped refactors with clear motivation

### What gets rejected

- Features not in DESIGN.md without prior discussion
- Code without tests
- Breaking changes to existing API behavior without a migration path
- Speculative abstractions

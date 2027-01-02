---
title: Rebuild guide
type: note
area: rebuild
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/cmd/server/outbox_wiring.go
  - backend/internal/server/rootmux.go
  - backend/internal/database/migrate.go
  - backend/internal/atrest/atrest.go
  - backend/internal/database/atreststore/open.go
design_sections:
  - Tech Stack
  - Versioning Roadmap
migrations: []
openapi_tags: []
aliases: [build order, rebuild milestones]
---
# Rebuild guide

This note gives the order in which a team rebuilds Go Help Desk from the handbook. The order
has eleven milestones, from an empty Go module to a released image. Each milestone names the
notes to read, states what to build, and points to the tests in [[rebuild-acceptance]] that
prove its rules. The order is a reading and building order: the schema first, identity before
anything that asks who is calling, the permission table before the features that read it. It
is not the order of the Go import graph. Packages of M1 to M4 import packages of later
milestones, so a package is built in part at its milestone and grown later, and many gate
tests pass only at a later milestone. [[rebuild-guide#Packages grow across milestones]] lists the forward
imports; [[rebuild-acceptance]] gives each gate row the milestone at which it passes.

**Spec:** `DESIGN.md`, sections "Tech Stack" and "Versioning Roadmap". This note maps the spec
to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the build order; for each milestone, the notes to read, what to build and the gate that
closes it; the constraints in the code that fix the order.
Out: the rules of each feature (its chapter in [[moc-features]]); the tests named one by one
([[rebuild-acceptance]]); how to run each test suite ([[moc-testing]]).

The target is the product at the verified commit, version `1.3.0` (src: backend/internal/version/version.go#Version). Work that is not merged at that commit is not part of the target.

See also [[email-case]] for how email addresses are stored and compared ignoring case.

## Concepts

- Milestone: a set of notes, a set of things to build, and a gate. A milestone is a slice of
  behaviour, not a set of Go packages. It is done when every gate row whose "Passes at" column
  in [[rebuild-acceptance]] names it passes, and every row that passed before still passes. A
  row can belong to an earlier gate than the milestone at which it passes.
- Gate: the named tests and behaviours that prove a milestone. See [[rebuild-acceptance]].
- Persona: a column of the permission table. See [[glossary#Persona]].
- Parity matrix: the test contract for who may call what. See [[glossary#Parity matrix]].
- Golden file: a checked-in record of what the server answers. See [[glossary#Golden file]].

## Packages grow across milestones

The import graph of the production code at the verified commit (measured in `backend/` with
`go list -f '{{.ImportPath}}: {{.Imports}}' ./...`, which leaves out test files) has packages
of M1 to M4 that import packages of a later milestone. Below, a package belongs to the
milestone whose code map lists it, and a store to its domain package's milestone. Packages of
M5 to M11 import nothing from a later milestone.

| Package (milestone) | Imports from a later milestone |
|---|---|
| `cmd/server` and `internal/server` (M1) | the domain packages and stores of M3 to M9 |
| `internal/middleware` (M1; the authenticators are M3) | `domain/auth`, `domain/user`, `ratelimit` (M3); `domain/audit` (M4); `domain/catalogue` (M5); `domain/viewer` (M6); `domain/connection` (M9) |
| `internal/testutil` (M2) | `domain/ticket`, `domain/audit`, `database/ticketstore`, `database/auditstore`, `database/replyindex` (M4); `domain/notification` (M7). Its file `testdb.go`, which holds `NewDB`, imports only `database` and `dbgen` |
| `domain/admin` (setting policy in M2 item 7; code map M8) | the policy's file `settings.go` imports `domain/audit` (M4). The package as a whole also imports `domain/auth` (M3), `domain/ticket` (M4), `domain/viewer` (M6), `domain/notification` (M7) and `domain/attachment` (M8, for the scan policy type); it no longer imports `antivirus` |
| `domain/user` (M3) | `domain/audit` (M4) |
| `domain/registration` (M3) | `domain/notification` (M7) |
| `domain/passwordreset` (M3) | `domain/audit` (M4); `domain/notification` (M7) |
| `internal/database` (M1) | `database/dbretry` (M4), which `InTxRetry` in `tx.go` calls |
| `database/userstore`, `database/passwordresetstore` (M3) | `database/auditstore`, `domain/audit` (M4); `domain/connection` (M9). `userstore` also imports `database/dbretry` (M4) and `domain/admin` (M8), for `ErrSecretKeyMissing` |
| `database/authstore` (M3) | `database/auditstore`, `database/dbretry`, `domain/audit` (M4); `domain/notification` (M7); `domain/admin` (M8), for `ErrSecretKeyMissing` |
| `database/atreststore` (M3, with the secrets at rest) | `database/auditstore`, `domain/audit` (M4); `domain/admin` (M8), of which it uses only the setting policy's secret keys and key constants in `settings.go` |
| `database/setupstore` (M3) | `domain/admin` (M8) |
| `domain/ticket` (M4) | `domain/catalogue` (M5); `domain/capability`, `domain/viewer` (M6); `domain/notification` (M7) |
| `database/ticketstore` (M4) | `domain/notification` (M7); `domain/report` (M8); its tests also import `domain/group` (M5) |
| `database/txrunner` (M4) | `domain/notification` (M7) |

A rebuilder handles each row in one of two ways: build the earlier package in part and add
the importing code at the later milestone, or create the later package early with only the
types the earlier one needs. This guide already does the second for `domain/notification`: M3
builds stub senders, which use its `Event` type and `Dispatcher` interface, and M4 builds its
event collector. (src: backend/internal/domain/notification/notification.go#Dispatcher) (src: backend/internal/domain/notification/changes.go#Changes)

Go compiles every `_test.go` file of a directory into one test binary. The test files of
`cmd/server`, `internal/server`, `internal/middleware` and `internal/database/userstore` import
packages up to M9, and those of `internal/database` up to M8. A rebuild that copies a
directory's test files all at once runs none of them until the last of those imports exists.
[[rebuild-acceptance]] assumes test files are brought in one file at a time, with the milestone
that needs them, and its "Passes at" column gives the milestone at which each gate row can
pass. Every test that opens the server package's harness passes at M9 at the earliest,
because the harness wires the MCP connection service and its store. (src: backend/internal/server/server_test.go#newHarnessMode)

## Milestones

The milestones run in this order. Every milestone keeps green each gate row that already
passes: the project rule is that tests that passed before a change still pass after it
([[adr-0028-no-breaking-changes]]).

### M1 Skeleton and configuration

Read: [[product-and-scope]], [[personas-and-roles]], [[glossary]], [[system-context]],
[[runtime-and-processes]], [[layering-and-dependencies]], [[configuration-loading]],
[[env-vars]], [[request-lifecycle]], [[errors-and-envelope]], [[api-conventions]],
[[error-codes]], [[request-policy]], [[headers-and-csp]], [[adr-0001-concrete-service-pointers]],
[[adr-0014-fail-closed-defaults]], [[adr-0018-one-request-policy]],
[[adr-0028-no-breaking-changes]]. Code map: [[pkg-config]], [[pkg-apierr]], [[pkg-server]],
[[pkg-middleware]], [[pkg-version]], [[pkg-ui]].

Build:

1. A Go module under `backend/` with four layers: `cmd/server` (wiring), the transport
   packages (`internal/server`, `internal/mcp`, `internal/middleware`, `internal/ui`), the
   infrastructure packages (`internal/database`, `internal/config` and the other leaves) and
   `internal/domain`. A domain package declares the persistence it needs as an interface and
   does not import the database, server, middleware, MCP or config packages: no non-test file
   of `internal/domain` imports a package of the module outside `internal/domain`, and a test
   parses every one and fails on one that does (the scan policy type lives in
   `domain/attachment` and the attempt outcome in `domain/attempt` for that reason).
   [[layering-and-dependencies]] has the import graph. (src: backend/internal/domain/ticket/store.go#Atomic) (src: backend/internal/domain/attempt/attempt.go#Taken) (test: backend/internal/domain/layering_test.go#TestLayering_DomainImportsNothingOutward)
2. One binary. With no argument it runs the server; the only accepted first arguments are
   `reset-factors`, `unlock`, `prepare-reply-search`, the three secrets commands
   `rotate-secrets`, `adopt-secrets-key` and `unseal-secrets`, and the upgrade check
   `email-twins` (a read-only listing, plus `rename` and `retire`, which change one named account and are a dry run unless `--confirm` is given); any other argument exits with code 2 before anything else runs. (src: backend/cmd/server/args.go#serverArgsProblem) (src: backend/cmd/server/args.go#serverSubcommands)
3. Configuration from the environment with `envconfig`. `DATABASE_URL`, `BASE_URL` and
   `SESSION_SECRET` are required. (src: backend/internal/config/config.go#Config) (src: backend/internal/config/config.go#Load)
4. The root mux: `/mcp` and everything under it to the MCP chain, `/api/` and `/health` to the
   API router, `/.well-known/` and `/oauth/` to the OAuth router, every other path to the SPA
   handler. (src: backend/internal/server/rootmux.go#NewRootMux)
5. The API router with its shared middleware in the order [[request-lifecycle]] lists, and
   the JSON 404 and 405 answers. (src: backend/internal/server/server.go#Server.buildRouter)
6. One error envelope, `{"error":{"code":"...","message":"..."}}` as `application/json`,
   written by one function. (src: backend/internal/apierr/apierr.go#Write) A handler answers
   failures through `handleError`, which maps domain errors to a status and answers an error
   it does not know with `500 internal_error`. (src: backend/internal/server/respond.go#handleError)
7. One JSON body decoder: a body over 1 MiB is `413`, a non-JSON content type `415`, an
   unknown field `400`. (src: backend/internal/server/respond.go#decodeJSON)
8. The security headers on every chain, and a panic answered as `500` in the envelope. (src: backend/internal/server/security_headers.go#securityHeaders) (src: backend/internal/server/recover.go#jsonRecoverer)
9. The `http.Server` with a read timeout of 15 seconds, a write timeout of 30 seconds and an
   idle timeout of 120 seconds. (src: backend/cmd/server/main.go#run)

Gate: [[rebuild-acceptance#M1 Skeleton and configuration]].

### M2 Schema and stores

Read: [[erd-overview]], [[schema-conventions]], [[migration-history]],
[[data-identity-and-sessions]], [[data-credentials]], [[data-mcp-connections]],
[[data-catalogue-and-groups]], [[data-tickets]], [[data-custom-fields]], [[data-attachments]],
[[data-sla]], [[data-notifications]], [[data-audit]], [[data-instance-and-misc]],
[[settings-keys]], [[search-and-indexes]], [[schema-changes]], [[backend-integration-tests]],
[[adr-0019-settings-one-table]]. Code map: [[pkg-database]], [[pkg-database-stores]],
[[pkg-dbgen]], [[pkg-testutil]].

Build:

1. The migrations as numbered pairs of `.up.sql` and `.down.sql` files, embedded in the
   binary. At the verified commit there are 88 up migrations, numbered `000001` to `000090`
   with no `000048` and no `000086` (counted with `ls backend/internal/database/migrations | grep -c '\.up\.sql$'`
   and a scan for gaps in the numbers). (src: backend/internal/database/migrate.go#MigrationFiles)
2. The schema they build: 50 tables (counted as the distinct names in `CREATE TABLE`
   statements across the up migrations; no up migration drops one of them; migration
   `000028` creates and drops one temporary table, which is not counted). Every table is
   described in exactly one `data-*` note listed above.
3. Keep the numbered chain; do not squash it. Tests migrate a database to version 21 by hand
   and then let the server migrate the rest, and one test per data-changing migration checks
   what it did. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan)
4. Migrations run at start, before the pool opens, under golang-migrate's lock, and report
   "database migrated from N to M" or "database schema at N, no migrations needed". A database
   whose version is higher than the newest embedded migration is refused before anything is
   touched, with an error that names both versions. An upgrade across `000090` (addresses are
   stored lower case and unique ignoring case) is refused, before golang-migrate marks anything,
   while two live accounts hold one address that differs only in capitals; the error names
   `email-twins`, the command that lists them (read-only) and, with `rename` or `retire`, resolves a pair. (src: backend/internal/database/migrate.go#refuseLiveEmailTwins) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything) (src: backend/internal/database/migrate.go#MigrateReport) (src: backend/internal/database/migrate.go#latestVersion) (src: backend/cmd/server/main.go#run) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
5. Query code generated by sqlc from `backend/queries/` with the migrations as the schema,
   into package `dbgen`, with an interface, JSON tags and pointers for nullable columns. (src: backend/sqlc.yaml:3) (src: backend/sqlc.yaml:8)
6. One store package per domain area, each implementing the domain's interface. A store is
   built with its domain package, in the milestone that builds that package; M2 builds the
   migration runner, the generated queries and the shared helpers. The interfaces and types a
   store implements live in the domain packages of M3 to M9. See [[pkg-database-stores]].
7. The settings table and the setting policy: every settings key constant is one row that
   says who may write it and what the settings dump shows. The policy's file imports
   `domain/audit` (M4), so it compiles once that package's types exist. (src: backend/internal/domain/admin/settings.go#Policy) (src: backend/internal/domain/admin/settings.go#KnownKeys)
8. The test helper that opens a real Postgres database and skips the test when
   `TEST_DATABASE_URL` is unset. (src: backend/internal/testutil/testdb.go#NewDB)

Gate: [[rebuild-acceptance#M2 Schema and stores]].

### M3 Identity and authentication

Read: [[authn-overview]], [[threat-model]], [[local-auth-and-passwords]],
[[sessions-and-jwt]], [[mfa-totp]], [[passkeys]], [[passkey-required-roles]], [[saml]],
[[oidc]], [[self-service-signup]], [[idp-lockout-guard]], [[users-and-user-management]],
[[setup-and-first-run]], [[api-keys]], [[oauth-clients-and-service-users]], [[rate-limits]],
[[fresh-proof-reauth]], [[credential-lifecycle]], [[secrets-and-crypto]],
[[auth-methods-and-scopes]], [[accepted-risks]], ADRs [[adr-0005-account-audit-best-effort]],
[[adr-0006-sessions-are-server-rows]], [[adr-0007-security-epoch]],
[[adr-0008-secrets-stored-as-hashes]], [[adr-0009-credentials-follow-owner]],
[[adr-0010-fresh-proof-for-credentials]], [[adr-0011-rate-limits-in-database]],
[[adr-0012-jwt-key-stored-unencrypted]], [[adr-0029-last-admin-credential-guard]],
[[adr-0031-secrets-sealed-under-session-secret]]. Code map:
[[pkg-auth]], [[pkg-user]], [[pkg-webauthn]], [[pkg-registration]], [[pkg-passwordreset]],
[[pkg-ratelimit]].

Build:

1. Users and roles, and local sign-in. A password is 8 to 72 bytes, counted in bytes. (src: backend/internal/domain/user/service.go#ValidatePassword)
2. Browser sessions as server-side rows behind a cookie. Two keys are derived from
   `SESSION_SECRET` with HKDF; a secret shorter than 32 bytes stops the start. (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys)
3. The three authenticators in this order: `SessionAuth`, `APIKeyAuth`, `BearerAuth`. Each acts
   only when no earlier one attached an actor, and a credential that fails attaches nothing. (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth)
4. The route gates: `RequireRole` (401 with no actor, 403 for a role not listed) before
   `RequireMFA`. (src: backend/internal/middleware/auth.go#RequireRole) (src: backend/internal/middleware/auth.go#RequireMFA)
5. The second step at sign-in (TOTP, passkeys, the roles that must hold a passkey), decided
   by one function. (src: backend/internal/domain/auth/secondstep.go#SecondStep) A TOTP code
   is accepted once: the time step it matched is stored on the user row (`totp_last_step`) in
   the statement that accepts it, and a code whose step is at or before the stored one is
   refused. (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_ACodeIsAcceptedOnce)
6. Fresh proof: a session proves its identity again for sensitive routes; the window is 15
   minutes. (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (src: backend/internal/middleware/reauth.go#RequireRecentAuth)
7. SAML and OIDC sign-in, signup with email verification, password reset, first-run setup,
   API keys, OAuth client credentials with service users, and the credential lifecycle, each
   from its chapter above. Three account operations belong here with the sign-in rules: the administrator's confirmation
   of a new single sign-on identity for an account, `POST /api/v1/auth/saml/relink`, made on the
   session that has just signed in locally with a password ([[saml]]); the clearing of an
   account's single sign-on binding, `DELETE /api/v1/admin/users/{id}/sso-binding`; and an
   account's exemption from the allowed-domain list, `PUT /api/v1/admin/users/{id}/domain-exemption`
   ([[users-and-user-management]]). The last two are under `users:write` in M6's table. (src: backend/internal/domain/capability/routes.go#RouteCaps)
8. The rate limits, counted in Postgres and failing closed (the outcome of an attempt, `Taken`, is declared in the domain package `domain/attempt`, which `internal/ratelimit` aliases), and the client address taken
   from `X-Forwarded-For` only behind `TRUSTED_PROXIES`. (src: backend/internal/ratelimit/ratelimit.go#New) (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/middleware/actorlimit.go#ActorLimit)
9. The cleanup gate after the three authenticators: a session the factor rules mark restricted
   (`Actor.CleanupOnly`, computed by the session store on each load) reaches only the routes in
   the cleanup allow-list and is refused `403 mfa_cleanup_required` everywhere else, on both the
   API and the MCP chains. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow)
10. Secrets at rest: the package `internal/atrest` (standard library only) derives an AES-256-GCM
   key and a public key id from `SESSION_SECRET` with HKDF, and seals stored secrets as
   `enc:v1:<key id>:<data>` bound to their location. At start, after the migrations and the
   pool and before any store is built, `atreststore.Open` checks the `secret_key_check` row
   (migration `000078`) against the key; when the stored secrets were sealed under another key the
   start does not exit: it waits in maintenance mode, changing nothing, until they open, and then seals any secret still stored in clear. The user
   and auth stores seal TOTP secrets and webhook signing secrets; the admin store (M8) seals
   the secret settings. [[secrets-and-crypto]] has the rules. (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/database/atreststore/open.go#Open) (src: backend/cmd/server/main.go#run) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing)

Signup verification and password reset send their mail through the outbox, which M7 builds.
The server refuses to start while the outbox does not queue the `verification` channel or a
queued channel has no sender (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring), so
build the three channel names and their senders as stubs here and the real senders in M7.

Gate: [[rebuild-acceptance#M3 Identity and authentication]].

### M4 Tickets core

Read: [[ticket-model-and-statuses]], [[ticket-lifecycle]], [[ticket-submission-by-role]],
[[text-formatting]], [[follow-ups-and-linked-tickets]], [[followers-and-activity]], [[tags]],
[[requester-view-and-visibility]], [[ticket-list-views-and-filters]], [[ticket-search]],
[[transactions-and-atomic]], ADRs [[adr-0002-close-skips-transition-check]],
[[adr-0003-atomic-takes-audit-store]], [[adr-0022-replies-append-only]],
[[adr-0023-closed-is-terminal]]. Code map: [[pkg-ticket]], [[pkg-tag]], [[pkg-audit]].

Build:

1. The ticket, its statuses and its tracking number. (src: backend/internal/domain/ticket/ticket.go#GenerateTrackingNumber)
2. The description and each reply are limited to 50,000 bytes. (src: backend/internal/domain/ticket/service.go#MaxDescriptionLength) (src: backend/internal/domain/ticket/service.go#MaxReplyLength)
3. The status rules in one function, and `Close`, which does not call it. (src: backend/internal/domain/ticket/ticket.go#CanTransitionStatus) (src: backend/internal/domain/ticket/service.go#Service.Close)
4. The transaction runner: one transaction hands the callback a ticket store, an audit store
   and an event collector; the whole callback runs again on a deadlock or a serialization
   failure, three attempts in all. (src: backend/internal/domain/ticket/store.go#Atomic) (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/dbretry/dbretry.go#Attempts)
   Build the collector now. The outbox rows it feeds come in M7; the runner's own tests build
   it with no channels.
5. Auto-close of Resolved tickets past the reopen window, run by the scheduler every 5
   minutes, every eligible ticket in one tick (read 500 at a time, by cursor). (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (src: backend/cmd/server/main.go#run) (src: backend/internal/domain/ticket/status.go#autoClosePage)
6. Replies, follow-ups and links, followers, tags, list views and filters, full-text search,
   and the requester's view of a ticket, each from its chapter above.
7. The `Idempotency-Key` of a ticket create and a reply (REST and MCP): a key is 1 to 128 visible
   ASCII characters; the claim is written as the first statement of the change's own transaction
   in the table `idempotency_keys` (migration `000087`, no foreign keys), so the key exists exactly
   when the ticket or the reply does; a key is remembered for 24 hours and removed by the hourly
   sweep. (src: backend/internal/domain/ticket/idempotency.go#ValidIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (src: backend/cmd/server/idempotency_sweep.go#sweepIdempotencyKeys)

A ticket needs a category: the type and category columns are tied by a composite foreign key
(see [[data-tickets]]). Seed one category in the tests of this milestone; the catalogue's
management comes in M5. A new instance gets its first category from setup (see
[[setup-and-first-run]]).

Gate: [[rebuild-acceptance#M4 Tickets core]].

### M5 Catalogue and groups

Read: [[cti-classification]], [[cti-linked-groups]], [[groups-and-scope]]. Code map:
[[pkg-category]], [[pkg-catalogue]], [[pkg-group]].

Build:

1. The category, type and item tree, with archive and restore. Staff and administrator
   credentials cannot file a new ticket into an archived node, and neither can MCP or the
   guest form; [[cti-classification]] gives the rule for each surface.
2. Groups, members and the staff scope rule: one function decides whether a viewer sees one
   ticket, and one resolves the queue a listing reads. (src: backend/internal/domain/ticket/visibility.go#CanView) (src: backend/internal/domain/ticket/scope.go#ResolveQueue)
3. Routing of new tickets to a group or a round-robin list by CTI node.

Gate: [[rebuild-acceptance#M5 Catalogue and groups]].

### M6 Authorisation layer and parity

Read: [[viewer-layer]], [[capability-table]], [[parity-matrix]], [[parity-harness]],
[[route-map]], ADRs [[adr-0013-viewer-layer]], [[adr-0015-capability-table]],
[[adr-0016-parity-matrix-contract]], [[adr-0017-route-policy-table]]. Code map:
[[pkg-viewer]], [[pkg-capability]].

Build:

1. The viewer: the request's caller read as one kind, built once per request after the role,
   MFA and scope gates; a viewer that cannot be built is a `500`. (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (src: backend/internal/middleware/viewer.go#BuildViewer)
2. The capability table: one Go table with one rule per capability for each of six personas
   (Anonymous, Guest, Requester, CC, Staff, Admin). (src: backend/internal/domain/capability/capability.go#Persona) (src: backend/internal/domain/capability/capability.go#Rows)
3. The map from each route key to the capabilities it exercises, the map from each MCP tool to
   its capability, the declared Exceptions, and the settings profiles the matrix runs under. (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/tools.go#ToolCaps) (src: backend/internal/domain/capability/exceptions.go#Exceptions) (src: backend/internal/domain/capability/routes.go#Profiles)
4. The route policy table: the class, the scopes and the fresh-proof mark of each route. It
   lives in a test file and is held to the router by a test. (src: backend/internal/server/route_policy_test.go#routePolicy)
5. The parity harness and its two goldens, `rest.golden` and `mcp.golden`. See [[parity-harness]].

Grow the route map, the route policy and the OpenAPI document with each route from M1 on:
three tests walk the router and fail on a route that is missing from any of them (Rule 4).
`TestCapability_EveryRouteHasACap` also fails on a `RouteCaps` entry with no served route, so
add each entry with its route, not ahead of it. `TestRoutePolicy_StepUpCounts` wants exactly
22 routes that always ask for a fresh proof and 3 that ask for some bodies, one of the 22
being a connection route, so it passes only when every route exists, at M9.
The goldens cover every route, tool, caller and settings profile, so they match only when
M9 is done; they are the final gate (Rule 9).

Gate: [[rebuild-acceptance#M6 Authorisation layer and parity]].

### M7 Notifications and outbox

Read: [[events-and-outbox]], [[background-jobs]], [[notifications-and-email]],
[[email-templates]], [[webhooks]], [[webhook-payloads]], [[ssrf-and-outbound]], ADRs
[[adr-0024-one-event-transactional-outbox]], [[adr-0025-consumer-is-a-channel-row]],
[[adr-0027-outbound-address-checks]]. Code map: [[pkg-notification]], [[pkg-notify]],
[[pkg-emailtemplate]], [[pkg-safehttp]].

Build:

1. One event per ticket per committed change, written as one outbox row per channel that
   carries it, inside the change's transaction. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
2. Five channels: `email`, `webhook`, `verification`, `welcome` and `sla`. (src: backend/cmd/server/outbox_wiring.go#outboxChannels)
3. The outbox worker: one loop per channel, so a slow channel does not delay another; woken by a commit in this process, otherwise polling every 5 seconds;
   a lease of 10 minutes, a send timeout of 1 minute and at most 31 attempts for `email` and `welcome` (about 24 hours) 10 for `sla` and 8 for the other channels, with a backoff
   that doubles from 30 seconds up to an hour. (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#defaultBackoff) (src: backend/internal/server/notify/outbox.go#Worker.Run)
4. Mail from 30 templates (counted with `ls backend/internal/server/notify/templates | wc -l`),
   the staff and requester fan-out, SMTP, template overrides, webhooks with their formats and
   signature, and the outbound address guard. A Slack, Teams or Discord hook also carries a
   message layout for each event (which lines the message has and in what order, #697); it is
   stored on the hook and read by the chat renderer, see [[webhooks]]. (src: backend/internal/server/notify/layout.go#layoutFor)

Gate: [[rebuild-acceptance#M7 Notifications and outbox]].

### M8 Features

Read: [[sla-tracking]], [[attachment-upload-and-storage]], [[attachment-download-only]],
[[attachment-scanning]], [[attachment-reputation]], [[custom-fields]], [[canned-responses]],
[[dashboard]], [[kpi-reports]], [[guest-access]], [[audit]], [[settings]],
[[post-upgrade-wizard]], [[update-check]], [[branding-and-site-icon]],
[[appearance-dark-mode]], [[plugins-stub]], ADRs [[adr-0004-attachments-download-only]],
[[adr-0026-audit-access-retention-provenance]], [[adr-0030-circl-known-malicious-unread]].
Code map: [[pkg-sla]], [[pkg-attachment]], [[pkg-antivirus]], [[pkg-reputation]],
[[pkg-customfield]], [[pkg-cannedresponse]], [[pkg-dashboard]], [[pkg-report]],
[[pkg-admin]], [[pkg-siteicon]], [[pkg-updatecheck]], [[pkg-plugin]].

Build each feature from its chapter. These features read the capability table (M6) and raise
events (M7), so they come after both. One feature reaches back into M4: a ticket cannot be
resolved or closed by a person while a field its place requires "to resolve" is empty (#603).
The ticket service (M4) holds a narrow function for this, `Service.SetResolveGate`, and
`internal/domain/customfield` (this milestone) fills it: `server.New` wires it once, so the
REST, MCP and `Resolve` doors share it. Until `customfield` exists the gate is nil and the ticket
service resolves without it. See [[custom-fields]]. (src: backend/internal/domain/ticket/service.go#Service.SetResolveGate) (src: backend/internal/server/server.go#New) Their HTTP contract is proven in this milestone; their
pages come in M10.

Gate: [[rebuild-acceptance#M8 Features]].

### M9 MCP server and connections

Read: [[mcp-server]], [[mcp-tools]], [[mcp-connections]], [[oauth-and-well-known]], ADRs
[[adr-0020-mcp-mirrors-the-person]], [[adr-0021-mcp-connections-oauth-pkce]]. Code map:
[[pkg-mcp]], [[pkg-connection]].

Build:

1. The MCP handler: Streamable HTTP and SSE, each request body capped at 1 MiB. (src: backend/internal/mcp/server.go#Server.Handler) (src: backend/internal/mcp/server.go#MaxRequestBody)
2. The MCP chain around it, with the origin guard before every authenticator, the `mcp_enabled`
   switch, the connection token authenticator and the viewer. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/middleware/connection.go#ConnectionAuth)
3. The tools, each the twin of a REST route and calling the same server doors.
4. The OAuth authorisation server for MCP connections: registration, authorisation with PKCE,
   consent, tokens, refresh, revocation and the metadata documents. Redirect addresses are
   parsed by one function. (src: backend/internal/domain/connection/rules.go#ParseRedirect)

When M9 is done, every route and tool exists, and the parity goldens can match.

Gate: [[rebuild-acceptance#M9 MCP server and connections]].

### M10 Frontend

Read: [[frontend-architecture]], [[routing-and-guards]], [[api-client-and-data]],
[[state-stores]], [[theme-and-no-flash]], [[markdown-pipeline]],
[[settings-shell-and-drafts]], [[ui-components]], [[small-screens]], [[accessibility]],
[[xss-and-content]]. Code map: [[fe-api]], [[fe-components]], [[fe-lib]], [[fe-pages]],
[[fe-pages-admin]], [[fe-store]].

Build:

1. A React single-page application built with Vite, using TanStack Router and TanStack Query,
   Zustand stores and Tailwind CSS. (src: frontend/package.json:29) (src: frontend/package.json:31) (src: frontend/package.json:39) (src: frontend/package.json:48) (src: frontend/package.json:75) (src: frontend/package.json:78)
2. `npm run build` runs `tsc -b` and then `vite build`. (src: frontend/package.json:8)
3. The router and the API client. (src: frontend/src/router.tsx#router) (src: frontend/src/api/client.ts#api)
4. The built `dist` directory is embedded in the server binary; the repository holds only a
   placeholder so a fresh checkout compiles. (src: backend/internal/ui/ui.go#FS) The SPA
   handler serves an embedded file or `index.html`, and refuses API, MCP and OAuth paths, and
   any dotfile, dot directory or restricted file name, with `404`; no other path gets `index.html`
   in their place. (src: backend/internal/server/spa.go#NewSPAHandler)
5. The pages of every chapter in [[moc-features]], under the guards of [[routing-and-guards]].

Gate: [[rebuild-acceptance#M10 Frontend]].

### M11 Operations

Read: [[env-vars]], [[docker-and-compose]], [[cli-subcommands]], [[schema-changes]],
[[upgrade-and-rollback]], [[release-process]], [[ci-pipelines]],
[[website-and-openapi-sync]], [[testing-strategy]], [[test-guards]], [[frontend-unit-tests]],
[[end-to-end-and-csp-tests]].

Build:

1. The image in three stages: Node builds the frontend, Go cross-compiles `./cmd/server`
   with `CGO_ENABLED=0`, and the runtime stage holds `/app/server` and runs as uid 100. (src: backend/Dockerfile:44) (src: backend/Dockerfile:59) (src: backend/Dockerfile:80) (src: backend/Dockerfile:134) (src: backend/Dockerfile:137)
2. The compose files: `db`, `attachments-init` and `app`, with ClamAV (`clamav`) under the
   profile `antivirus`, and a separate test database (`testdb`). (src: docker/docker-compose.yml:8) (src: docker/docker-compose.yml:33) (src: docker/docker-compose.yml:39) (src: docker/docker-compose.yml:60) (src: docker/docker-compose.yml:113) (src: docker/docker-compose.test.yml:24)
3. The eight subcommands (the three secrets commands and `saml-signing-off` among them), the CI workflows, the release workflow and the OpenAPI document.

Gate: [[rebuild-acceptance#M11 Operations]], then the final gate
[[rebuild-acceptance#Final gate]].

## Data

Not applicable: this note orders the build. The tables are in the `data-*` notes listed under
M2.

## Rules

1. The server migrates the database before it opens the pool, and refuses a dirty database, so the schema (M2) precedes every store. (src: backend/cmd/server/main.go#run) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase)
2. A domain package declares the persistence it needs as an interface, so a domain service can be built and tested before its store exists. (src: backend/internal/domain/ticket/store.go#Store) (src: backend/internal/domain/ticket/store.go#Atomic)
3. The HTTP server holds concrete service pointers, not interfaces. (src: backend/internal/server/server.go#Server) See [[adr-0001-concrete-service-pointers]].
4. Every route the router serves must have a capability entry, a route policy row and an OpenAPI operation; three tests walk the router and fail on a missing one, so the three grow with each route. (test: backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute)
5. Every settings key constant must have a row in the setting policy, so a setting added in any milestone is added with its writer and dump rule. (src: backend/internal/domain/admin/settings.go#Policy) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow)
6. The server refuses to start when the outbox does not queue `verification` or a queued channel has no sender. (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring) (test: backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring)
7. The ticket write path runs through the transaction runner with an event collector before any notification channel exists; the runner's tests build it with no channels. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_PassesBothStores)
8. The JWT signing key, when generated, is stored in `instance_secrets`, so it is resolved after the migrations. (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/cmd/server/main.go#run)
9. The REST golden must hold a row for every planned caller, key and profile and no other row, so it matches only once every route exists. (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTGoldenIsComplete)
10. The numbered migration chain is part of the contract: a test migrates a database to version 21 by hand and expects the server to migrate the rest and report it. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan)
11. The SPA is embedded into the binary from the frontend build, so the image builds the frontend before the server. (src: backend/internal/ui/ui.go#FS) (src: backend/Dockerfile:44)
12. The secrets-at-rest check runs after the migrations (it reads the `secret_key_check` table of migration `000078`) and before any store is built, so a rebuilt start sequence is: migrations, pool, secrets-at-rest check, JWT key, stores. The at-rest key itself is derived from `SESSION_SECRET` earlier still, before the migrations, because that touches no database: a secret too short for the key stops the start with the schema as it was. (src: backend/cmd/server/main.go#secretsKey) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating) (src: backend/cmd/server/main.go#run) (src: backend/internal/database/atreststore/open.go#Open)

## Edge cases

1. A route is added without a route policy row: the route policy test fails and names the route. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
2. A route is added without a capability entry: the capability test fails and prints the line to add. (test: backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap)
3. Mail senders are left out while signup exists: the server does not start. (test: backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring)
4. `go test ./...` runs with no `TEST_DATABASE_URL`: the database tests skip (the shared helpers `testutil.NewDB` and `testutil.NewIsolatedDB` skip, and so do the gate tests read for this note that open a database of their own) and the packages report `ok`, so a green run without a database does not prove the database half of any milestone. (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB)

   > [!question] No test pins this.

5. The backend tests run in a checkout with no `frontend/`: the test that holds the browser tests' copy of the CSP reads `frontend/scripts/csp-server.mjs` and fails. (test: backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy)

## Flows

```mermaid
flowchart LR
    M1[M1 Skeleton and configuration] --> M2[M2 Schema and stores]
    M2 --> M3[M3 Identity and authentication]
    M3 --> M4[M4 Tickets core]
    M4 --> M5[M5 Catalogue and groups]
    M5 --> M6[M6 Authorisation layer and parity]
    M6 --> M7[M7 Notifications and outbox]
    M7 --> M8[M8 Features]
    M8 --> M9[M9 MCP server and connections]
    M9 --> M10[M10 Frontend]
    M10 --> M11[M11 Operations]
    M11 --> F[Final gate: parity goldens and full suites]
    M1 -. server, middleware .-> M9
    M2 -. testutil, setting policy .-> M4
    M2 -. testutil .-> M7
    M3 -. audit .-> M4
    M3 -. notification, stub senders .-> M7
    M3 -. setupstore, userstore, authstore, atreststore import admin .-> M8
    M3 -. userstore, passwordresetstore .-> M9
    M4 -. catalogue, group .-> M5
    M4 -. viewer, capability .-> M6
    M4 -. notification .-> M7
    M4 -. ticketstore imports report .-> M8
```

Caption: the build order (solid edges) and the forward imports of the production code
(dotted edges), one edge per pair of milestones, labelled with the importing or imported
package; the table under "Packages grow across milestones" has each import. The edge from M1
to M9 stands for `cmd/server`, `internal/server` and `internal/middleware`, which import
packages of every milestone from M3 to M9. Signup and password reset also queue mail on the
`verification` channel, whose sender M7 builds, so M3 builds stub senders. (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring) (src: backend/cmd/server/main.go#run)

## Interfaces

### REST

Not applicable: this note adds no route. The routes are in [[route-map]].

### MCP tools

Not applicable: this note adds no tool. The tools are in [[mcp-tools]].

### UI

Not applicable: the pages are built in M10 from [[moc-frontend]].

## Configuration

Not applicable to the product. The variables each milestone reads are in [[env-vars]] and the
settings keys in [[settings-keys]]. The tests read `TEST_DATABASE_URL`; see
[[backend-integration-tests]].

## Events and audit

Not applicable: this note raises no event. Events are built in M7 ([[events-and-outbox]]);
audit entries are written by the features that make them ([[audit]]).

## Security notes

- The security controls are built with the features they guard, not afterwards: the origin
  guard and the error envelope in M1, the authenticators in M3, the permission table in M6,
  the outbound address guard in M7. [[threat-model]] maps each trust boundary to its note.
- The accepted risks are listed in [[accepted-risks]], each with its ADR.

## Tests that pin it

The tests that close each milestone are named in [[rebuild-acceptance]].

## Rebuild checklist

- [ ] C1 Not applicable: no table. The `data-*` notes are listed under M2.
- [ ] C2 Not applicable: no route.
- [ ] C3 Not applicable: no MCP tool.
- [ ] C4 Not applicable: configuration is in [[env-vars]] and [[settings-keys]].
- [ ] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no event or audit entry.
- [ ] C7 Not applicable: no page.
- [ ] C8 Tests named in [[rebuild-acceptance]].
- [ ] C9 Every ADR is linked from the milestone that builds what it decides.
- [ ] C10 Open questions below.
- [ ] C11 The order and the constraints that fix it are stated here.
- [ ] Feature-specific: every feature chapter, data note, security note and ADR is linked from
  a milestone.

## Open questions

> [!question] The plan puts the catalogue (M5) and the viewer and capability table (M6) after
> tickets core (M4), but `domain/ticket` imports `domain/catalogue`, `domain/viewer` and
> `domain/capability`, and a ticket cannot be stored without a category. This guide keeps the
> plan's order: M4 seeds a category in its tests, and nine M4 rows and all seven M5 rows of
> [[rebuild-acceptance]] pass only at M6 or later. Building M5 and M6 (or the types of those
> three packages) before M4 would let more of those rows pass at their own gate. Which order
> does the owner prefer?

> [!question] The route policy table that the router is held to lives in a test file
> (`route_policy_test.go`), not in the server package's production code. A rebuild that puts it
> in production code would still pass the tests. Is the test-file location a decision to keep?
> See [[adr-0017-route-policy-table]].

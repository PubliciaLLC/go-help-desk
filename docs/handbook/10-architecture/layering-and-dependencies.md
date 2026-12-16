---
title: Layering and dependencies
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/go.mod
  - backend/sqlc.yaml
  - backend/cmd/server/main.go
  - backend/cmd/server/outbox_wiring.go
  - backend/internal/server/server.go
  - backend/internal/server/handler_ccs.go
  - backend/internal/mcp/server.go
  - backend/internal/database/db.go
  - backend/internal/database/tx.go
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/database/dbretry/dbretry.go
  - backend/internal/database/replyindex/replyindex.go
  - backend/internal/database/atreststore/ops.go
  - backend/internal/domain/ticket/store.go
  - backend/internal/domain/ticket/cc_service.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/auth/saml.go
  - backend/internal/domain/auth/oidc.go
  - backend/internal/domain/webauthn/service.go
  - backend/internal/domain/passwordreset/service.go
design_sections:
  - Tech Stack
migrations: []
openapi_tags: []
aliases: [dependency rule, package layers, domain purity]
---
# Layering and dependencies

The backend is one Go module, `github.com/publiciallc/go-help-desk/backend`, with 70 packages: one `main` package and 69 under `internal/`. They fall into four layers: the wiring in `cmd/server`, the transports (HTTP, MCP, middleware, notification senders, the embedded SPA), the infrastructure adapters (database stores, generated queries, scanner, reputation, rate limiting, secrets sealing, configuration), and the domain (25 packages of business rules). The project rule is that dependencies point inward and the domain imports no infrastructure. This note states the rule, gives the measured import graph at 8e0829e9, lists every place the code departs from the rule, and says what a rebuilder must reproduce.

**Spec:** `DESIGN.md`, section "Tech Stack" (Go, one binary). The layering rule itself is stated in `.claude/CLAUDE.md`, section "Project layout" (doc: .claude/CLAUDE.md, section "Project layout"). This note maps both to the code. DESIGN.md wins on conflict.

## Scope

In: the package layers, the allowed import directions, the measured import graph, the interfaces that cross layer boundaries, how `cmd/server` breaks the cycles the graph cannot hold, the departures from the rule, how to check the rule.
Out: each package's responsibilities ([[moc-code-map]] and its `pkg-*` notes); the order in which the process starts ([[runtime-and-processes]]); transactions ([[transactions-and-atomic]]); why `server.Server` holds concrete service pointers ([[adr-0001-concrete-service-pointers]]).

See also [[pkg-attempt]] for the attempt package that holds the counted-attempt outcome type.

## Concepts

- Domain package: a package under `backend/internal/domain/`. It holds types, rules and services; persistence is reached through interfaces it declares.
- Store: an adapter in `backend/internal/database/<name>store` that implements a domain package's `Store` interface over the sqlc queries. There are 23 `*store` packages.
- [[glossary#sqlc]]: the generator that writes `backend/internal/dbgen` from `backend/queries/*.sql` and the migrations; generated code is never edited by hand.
- Wiring: `cmd/server` builds every store and service by hand and passes them in; nothing registers itself.
- Package counts at 8e0829e9, from `go list ./...`: 70 packages in all; 25 under `internal/domain`; 27 under `internal/database` (the package itself and 26 sub-packages: 23 `*store`, `txrunner`, `dbretry`, `replyindex`); 17 others (`antivirus`, `apierr`, `atrest`, `config`, `dbgen`, `mcp`, `middleware`, `ratelimit`, `reputation`, `safehttp`, `server`, `server/notify`, `testutil`, `testutil/dbenv`, `ui`, `updatecheck`, `version`); and `cmd/server`.

## Data

Not applicable: this note describes code structure, not tables.

## Rules

### The layers

1. The backend has four layers, outermost first, and a package imports only its own layer or layers further in, never outward: (src: backend/cmd/server/main.go#run) (doc: .claude/CLAUDE.md, section "Project layout")

| Layer | Packages | May import |
|---|---|---|
| L0 Wiring | `cmd/server` | everything |
| L1 Transport | `internal/server`, `internal/server/notify`, `internal/mcp`, `internal/middleware`, `internal/ui` | L1 (`server` imports `middleware`, `notify` and `ui`; `mcp` imports `middleware`), L2, L3 |
| L2 Infrastructure | `internal/database` and its 26 sub-packages (23 `*store`, `txrunner`, `dbretry`, `replyindex`), `internal/dbgen`, `internal/config`, `internal/apierr`, `internal/antivirus`, `internal/atrest`, `internal/reputation`, `internal/safehttp`, `internal/ratelimit`, `internal/updatecheck`, `internal/version`, `internal/testutil` and `internal/testutil/dbenv` (test support, imported only from test files) | L3, other L2 |
| L3 Domain | the 25 packages under `internal/domain/` | L3 only, with the two exceptions of rules 14 and 18 |

At 8e0829e9 a script over `go list` (each package's non-test imports) found no import that points outward, and found these edges from L3 to L2: `domain/admin` to `antivirus` and `domain/ticket` to `ratelimit`. No L2 package imports an L1 or L0 package, and no L1 package imports `cmd/server`. (src: backend/cmd/server/main.go#run)
2. `cmd/server` is the only package that imports `internal/server`, and outside `internal/database` and the test-support packages it is the only one that constructs a store (the server imports five store packages for their types and errors, rule 9, and constructs none; a store builds `auditstore` itself to write its audit row): `run` constructs every store the server uses, wraps the `pgxpool` pool as a `*sql.DB` for sqlc (`stdlib.OpenDBFromPool`), and passes stores into services and into `server.New`, and services into `server.New`, explicitly. `main` dispatches six subcommands before `run` (`reset-factors`, `unlock`, `prepare-reply-search`, `rotate-secrets`, `adopt-secrets-key`, `unseal-secrets`); each opens its own pool, with the application name `go-help-desk-cli` where the server's is `go-help-desk`, and calls the few store packages it needs. The order in which `run` builds everything is in [[runtime-and-processes]]. (src: backend/cmd/server/main.go#main) (src: backend/cmd/server/main.go#run) (src: backend/internal/server/server.go#New)
3. No domain package imports `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp` or `internal/config` in a non-test build; checked with `go list -deps` on every domain package at 8e0829e9. The complete set of `internal/` packages outside the domain that any domain package reaches, directly or through another domain package, is `internal/antivirus` (reached by `admin`) and `internal/ratelimit` (reached directly by `ticket`, and through `ticket` by `admin`, `dashboard`, `report` and `sla`). No domain package reads the environment (no `os.Getenv` or `os.LookupEnv` in `internal/domain`). Test files are not covered: the external test package of `domain/auth` (`totpfingerprint_db_test.go`) imports `internal/atrest`, `internal/database/userstore`, `internal/dbgen` and `internal/testutil`, and `domain/webauthn`'s `clone_test.go` imports `internal/testutil`, which imports the database layer. (src: backend/internal/domain/ticket/store.go#Store) (doc: .claude/CLAUDE.md, section "Project layout")
4. A domain package declares what it needs from the outside as an interface. 18 domain packages declare a `Store` (`admin`, `audit`, `cannedresponse`, `category`, `connection`, `customfield`, `emailtemplate`, `group`, `passwordreset`, `plugin`, `registration`, `report`, `siteicon`, `sla`, `tag`, `ticket`, `user`, `webauthn`); `ticket.Atomic` and `connection.Atomic` run work in one transaction; `notification.Outbox` is the outbox's storage and `notification.Dispatcher` is a sender. A store package in L2 implements each of these, except that `notification.Dispatcher` is implemented in L1 (`server/notify`: among others the outbox, email, webhook, change-splitting and verification dispatchers) and that nothing implements `plugin.Store` (`plugin.NewRegistry` is in memory). `auth` declares `SecretStore`, `OAuthClientStore` and `APIKeyStore` instead of one `Store`. The domain never sees SQL: no domain package imports `database/sql` and none holds a SQL statement. (src: backend/internal/domain/ticket/store.go#Atomic) (src: backend/internal/domain/connection/store.go#Atomic) (src: backend/internal/domain/audit/audit.go#Store) (src: backend/internal/domain/notification/outbox.go#Outbox) (src: backend/internal/domain/notification/notification.go#Dispatcher)
5. Store packages import the package whose interface they implement (a domain package, or for `ratelimitstore` and `reputationstore` the L2 packages `internal/ratelimit` and `internal/reputation`), and `internal/dbgen`. Beyond that, measured at 8e0829e9: 13 import `internal/database` (the null-conversion helpers `NullUUID`, `UUIDPtr`, `NullString`, `StringPtr`, `NullTime`, `TimePtr`, `NullInt64`, `Int64Ptr`, `NullBool`, `BoolPtr`, and the transaction helpers `InTx`, `InSnapshot`, `LockForFactorWrite`, `LockForCredentialWrite`); 12 import `auditstore` (to write an audit row in the same transaction): `adminstore`, `atreststore`, `authstore`, `categorystore`, `connectionstore`, `customfieldstore`, `emailtemplatestore`, `groupstore`, `passwordresetstore`, `siteiconstore`, `txrunner` and `userstore`; 12 import `dbretry` (retry of a transaction Postgres aborted for a deadlock or a serialization failure); and four import `internal/atrest` (`adminstore`, `atreststore`, `authstore`, `userstore`, which seal and open stored secrets). `authstore` also imports `userstore`; `userstore` imports `sessionstore` (it decodes an account's session rows under its lock to end them on a factor change) and `domain/auth` (the restricted-session rule); `webauthnstore` imports `userstore` (for the first-factor session rule and the caller check) and `domain/user`; `txrunner` imports `ticketstore`. `replyindex` imports only `dbgen` from the module, and `dbretry` imports nothing from it. (src: backend/internal/database/txrunner/txrunner.go#Runner) (src: backend/internal/database/db.go#New) (src: backend/internal/database/tx.go#InTx) (src: backend/internal/database/dbretry/dbretry.go#IsRetryable)
6. `txrunner` is a separate package and not part of `internal/database`, because `ticketstore` imports `internal/database` and the runner imports `ticketstore`: inside `internal/database` it would close an import cycle. Its package comment says so. (src: backend/internal/database/txrunner/txrunner.go#New)
7. `internal/dbgen` is generated by sqlc from `backend/queries/` (33 `.sql` files) with `backend/internal/database/migrations/` as the schema, package `dbgen`, with an interface emitted, JSON tags, and pointers for nullable columns; `uuid` columns map to `github.com/google/uuid` (`uuid.UUID`, or `uuid.NullUUID` when nullable) and `text[]` to `[]string`. Each generated file starts `Code generated by sqlc. DO NOT EDIT.` and names `sqlc v1.31.1`. `dbgen` imports nothing else in the module (outside the module: `google/uuid`, `lib/pq`, `sqlc-dev/pqtype`). (src: backend/sqlc.yaml:4) (src: backend/sqlc.yaml:5) (src: backend/sqlc.yaml:8) (src: backend/sqlc.yaml:12) (src: backend/sqlc.yaml:14) (src: backend/sqlc.yaml:25) (doc: .claude/CLAUDE.md, section "Project layout")
8. `internal/server` holds the domain services as concrete `*Service` pointers, not interfaces; the interface-typed fields it has are narrow contracts at a package boundary (among them `AuthStoreIface`, `OAuthClientLookup`, `SessionStore`, the plugin registry, the audit, email-template, site-icon, passkey, reputation and rate-limit stores, and the API key lookup, which is a function type). One store is held concretely: `setup *setupstore.Store`. (src: backend/internal/server/server.go#Server) (src: backend/internal/server/server.go#Server.ProtectMCP)
9. `internal/server` also imports five store packages directly (`atreststore`, `authstore`, `setupstore`, `ticketstore`, `userstore`) and `internal/database` itself (for `database.StorableText`, which refuses a string the database cannot hold), so the transport layer reaches into L2 as well as L3: for their types (`authstore.WebhookConfig`, `atreststore.Report`) and error values (`userstore.ErrNotFound`, `ticketstore.ErrNotFound`, `setupstore.ErrAlreadyConfigured`). It imports no `dbgen`. `internal/server/notify` imports `authstore` too. (src: backend/internal/server/server.go#AuthStoreIface) (src: backend/internal/server/respond.go#handleError)
10. `internal/mcp` imports the domain, `internal/middleware`, `internal/apierr` and `internal/version`, never the database and never `internal/server`: its tools call the five doors in its `Doors` interface (create, reply, follow-up, list and view), and `cmd/server` passes the `*server.Server` in as that interface, so the tools run the functions REST's handlers run. A nil `Doors` denies. (src: backend/internal/mcp/server.go#Doors) (src: backend/internal/mcp/server.go#New) (src: backend/internal/mcp/server.go#Server.Handler) (src: backend/cmd/server/main.go#run)
11. Small packages are leaves: `antivirus`, `apierr`, `atrest`, `config`, `dbgen`, `ratelimit`, `reputation`, `safehttp`, `ui`, `version`, `database/dbretry` and `testutil/dbenv` import nothing else in the module; `internal/database` imports only `dbgen`; `updatecheck` imports only the domain (`admin`). `atrest`'s package comment says: "It imports only the standard library so that domain and store packages may use it." No domain package imports it. (src: backend/internal/antivirus/antivirus.go#New) (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/updatecheck/updatecheck.go#New) (src: backend/internal/atrest/atrest.go#Key)
12. No package in the module has an `init()` function. The one registration that needs a global (`gob.Register(auth.SessionData{})`) is done in `run()`, not at import. The one blank import in non-test code is the golang-migrate pgx driver in `internal/database/migrate.go`, which registers itself when imported. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#Migrate) (doc: .claude/CLAUDE.md, section "No magic")

### Inside the domain

13. Domain packages import each other only in this direction (measured with `go list` at 8e0829e9): (src: backend/internal/domain/ticket/store.go#Store)

| Package | Imports in the domain |
|---|---|
| `attachment`, `audit`, `cannedresponse`, `notification`, `tag`, `webauthn` | none |
| `category`, `emailtemplate`, `group`, `siteicon`, `user` | `audit` |
| `auth` | `user` |
| `catalogue` | `category`, `user` |
| `viewer` | `catalogue`, `user` |
| `capability` | `auth`, `viewer` |
| `plugin` | `notification` |
| `customfield` | `audit`, `capability`, `viewer` |
| `connection` | `audit`, `auth`, `user` |
| `registration` | `auth`, `notification`, `user` |
| `passwordreset` | `audit`, `auth`, `notification`, `user` |
| `ticket` | `audit`, `auth`, `capability`, `catalogue`, `notification`, `user`, `viewer`, and `internal/ratelimit` (see rule 18) |
| `dashboard` | `ticket`, `user` |
| `report` | `ticket` |
| `sla` | `audit`, `notification`, `ticket` |
| `admin` | `audit`, `auth`, `notification`, `ticket`, and `internal/antivirus` (see rule 14) |

The graph is acyclic, as Go requires. `user` sits below `auth` (`auth` imports `user`), so `user` cannot read `auth`'s credential-scope table, and `cmd/server` passes it in: `user.NewService(uStore, auth.KeyCeiling, ...)`. (src: backend/cmd/server/main.go#run)

### Departures from the rule

14. `domain/admin` imports `internal/antivirus`, an infrastructure package that dials the ClamAV daemon, to use its `Policy` type, its constants and `ValidPolicy`. (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy) (src: backend/internal/antivirus/antivirus.go#Policy) (doc: .claude/CLAUDE.md, section "Project layout")
15. `domain/user` imports the Postgres driver package `github.com/jackc/pgx/v5/pgconn` to recognise a unique-constraint violation by its SQLSTATE `23505`, matched on the code and not on the message. (src: backend/internal/domain/user/service.go#isUniqueViolation)
16. `domain/auth` imports `net/http`, `github.com/crewjam/saml`, `github.com/crewjam/saml/samlsp`, `github.com/coreos/go-oidc/v3/oidc`, `golang.org/x/oauth2` and `github.com/golang-jwt/jwt/v5`: it builds the SAML service-provider middleware, writes an HTTP error response on a failed assertion, fetches IdP metadata and OIDC discovery documents over the network, and exchanges OIDC codes. `domain/webauthn` imports `net/http` to read the WebAuthn ceremony's request. (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware) (src: backend/internal/domain/auth/saml.go#onACSError) (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin)
17. Three domain services log: `user` (a failed audit write, a failed password rehash, a failed store of the rehash), `passwordreset` (a failed audit write) and `webauthn` (a sign-in refused for a counter that did not advance), each through an injected `*slog.Logger`. All three fall back to `slog.Default()` when no logger is injected. `connection` imports `log/slog` only to redact its inputs when logged elsewhere. (src: backend/internal/domain/user/service.go#WithLogger) (src: backend/internal/domain/passwordreset/service.go#NewService) (src: backend/internal/domain/webauthn/service.go#NewService) (doc: .claude/CLAUDE.md, section "Error handling")
18. `domain/ticket` imports `internal/ratelimit`, the database-backed attempt counter, in one file, `cc_service.go`: `CCDeps` holds four `*ratelimit.Limiter` fields (`Hourly`, `Daily`, `Staff`, `GuestDay`) for the copy-recipient budgets, and the copy writes spend and refund units with `ratelimit.Taken`. `ratelimit` imports only the standard library and declares the `Store` interface its counts live behind (implemented by `ratelimitstore`), so the domain package opens no connection; `server.New` builds the limiters and gives them to the ticket service through `ccDeps`. Because `admin`, `dashboard`, `report` and `sla` import `ticket`, `go list -deps` on each of the five shows `internal/ratelimit`. See [[copy-recipients]]. (src: backend/internal/domain/ticket/cc_service.go#CCDeps) (src: backend/internal/server/handler_ccs.go#Server.ccDeps) (src: backend/internal/ratelimit/ratelimit.go#Limiter) (src: backend/internal/ratelimit/ratelimit.go#Store)

### Wiring and configuration

19. Configuration is read in `internal/config` (`config.Load`), imported by `cmd/server`, `internal/server` and `internal/server/notify`; the domain never reads the environment (rule 3). `cmd/server` reads three variables itself: `APP_ENV` (only to log that it has no effect), `DATABASE_URL` in the `prepare-reply-search` subcommand and `SESSION_SECRET_PREVIOUS` in the `secrets` subcommand. See [[configuration-loading]]. (src: backend/internal/config/config.go#Load) (src: backend/cmd/server/main.go#run)
20. Where two components need each other, `run` breaks the cycle with a value assigned later or with a setter, not with an import; the four cases in the code are these. The outbox worker needs the server (for the send-time guest-link step) and the ticket service needs a dispatcher before the server can be built, so `outboxWorker` is declared `nil` and the closures that wake it test for `nil`; the webhook dispatcher's redelivery needs the ticket service, so `SetSource` is called once the ticket service exists; the SLA policy service is built with a `nil` runner and the sweeper is built again from the same store after `txrunner`; the server hands the ticket service its copy-recipient dependencies with `SetCCDeps` from `server.New`. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.SetSource) (src: backend/internal/server/notify/outbox.go#Worker.Wake) (src: backend/internal/domain/ticket/cc_service.go#Service.SetCCDeps)
21. Wiring the compiler cannot check is guarded in `cmd/server`. `checkOutboxWiring` refuses to start when the outbox does not queue the `verification` channel or a queued channel has no sender; a test parses `main.go` and fails unless `uStore`, `aStore` and `authStore` are each built with `WithKey(atKey)`. (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring) (test: backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring) (test: backend/cmd/server/atrest_wiring_test.go#TestSecretsAtRest_StoresAreWiredWithTheKey)
22. Third-party libraries sit in the layers as follows (non-test imports at 8e0829e9, from `go list`; a rebuild may choose others, but these are what the rules above were measured against): (src: backend/cmd/server/main.go#run)

| Layer | Libraries |
|---|---|
| L0 `cmd/server` | `google/uuid`, `gorilla/sessions`, `jackc/pgx/v5/stdlib`, `x/crypto/bcrypt` |
| L1 `server`, `server/notify` | `crewjam/saml` (and `samlsp`), `go-chi/chi/v5` (and its `middleware`), `google/uuid`, `gorilla/sessions`, `skip2/go-qrcode`, `x/image/bmp`, `x/net/html`, `x/net/publicsuffix`, `x/sync/singleflight` |
| L1 `mcp` | `mark3labs/mcp-go` (`mcp`, `server`), `google/uuid` |
| L1 `middleware` | `google/uuid`, `gorilla/sessions` |
| L2 `database` and the stores | `golang-migrate/migrate/v4` (with its pgx v5 driver and `iofs` source), `jackc/pgx/v5` (`pgconn`, `pgxpool`, `stdlib`), `gorilla/securecookie`, `gorilla/sessions`, `sqlc-dev/pqtype`, `google/uuid` |
| L2 `dbgen` | `google/uuid`, `lib/pq`, `sqlc-dev/pqtype` |
| L2 `config` | `kelseyhightower/envconfig` |
| L2 `reputation` | `x/sync/singleflight` |
| L2 `antivirus`, `apierr`, `atrest`, `ratelimit`, `safehttp`, `ui`, `updatecheck`, `version` | standard library only (`updatecheck` also imports `domain/admin`) |
| L3 domain | `google/uuid` (most packages); `auth`: `coreos/go-oidc/v3`, `crewjam/saml` (and `samlsp`), `golang-jwt/jwt/v5`, `x/oauth2`; `user`: `jackc/pgx/v5/pgconn`, `pquerna/otp` (with `hotp` and `totp`), `x/crypto/bcrypt`, `x/net/idna`; `webauthn`: `go-webauthn/webauthn`; `attachment`: `gabriel-vasile/mimetype`, `yeka/zip`; `siteicon`: `x/image/draw` |

The module path and Go version are in `go.mod`; the `go` directive reads `go 1.27.3`.

## Edge cases

1. Adding a domain import of a store package: nothing in the test suite fails; the rule is held by review only. (src: backend/cmd/server/main.go#run)

> [!question] No test pins this.

2. A test file may cross a layer the build does not: `go list -deps` on a domain package ignores its test files, and two domain packages' tests import the database layer (rule 3). A check that reads only non-test imports would pass them. (src: backend/internal/domain/ticket/store.go#Store)
3. `internal/testutil` imports the database layer and the stores but is imported by no non-test package, so the binary does not link it. `testutil/dbenv` imports only the standard library (`os`, `testing`) so that an internal test in package `database` can import it: `testutil` imports `database`, so importing `testutil` there would cycle. (src: backend/internal/testutil/dbenv/dbenv.go#URL)

## Flows

```mermaid
flowchart TB
    main["L0 cmd/server"]
    subgraph L1["L1 Transport"]
        server["internal/server"]
        notify["internal/server/notify"]
        mcp["internal/mcp"]
        mw["internal/middleware"]
        ui["internal/ui"]
    end
    subgraph L2["L2 Infrastructure"]
        stores["internal/database/*store, txrunner"]
        db["internal/database"]
        dbgen["internal/dbgen (sqlc)"]
        cfg["internal/config"]
        atrest["internal/atrest"]
        leaves["apierr, antivirus, reputation, safehttp, ratelimit, version"]
        upd["internal/updatecheck"]
    end
    domain["L3 internal/domain/* (25 packages)"]
    main --> server
    main --> mcp
    main --> stores
    main --> db
    main --> notify
    main --> ui
    main --> cfg
    main --> dbgen
    main --> atrest
    main --> upd
    main --> domain
    server --> mw
    server --> notify
    server --> ui
    server --> stores
    server --> db
    server --> leaves
    server --> cfg
    server --> upd
    mcp --> mw
    mcp --> leaves
    mw --> leaves
    notify --> cfg
    notify --> stores
    notify --> leaves
    stores --> db
    stores --> dbgen
    stores --> atrest
    stores --> leaves
    db --> dbgen
    server --> domain
    mcp --> domain
    mw --> domain
    notify --> domain
    stores --> domain
    upd --> domain
    domain -.->|"departures: admin, ticket"| leaves
```

Package layers and the import edges between them at the pinned commit; `dbretry`, `replyindex`, `testutil` and `testutil/dbenv` are not drawn, and `cmd/server` does not import `internal/middleware`, `apierr` or `ratelimit`. Edges to `leaves` are to the packages named in that node that the source imports (for instance `mw` imports `apierr` and `ratelimit`, `stores` import `ratelimit` and `reputation`, `domain` imports `antivirus` and `ratelimit`). The dotted edge is the two domain imports of an infrastructure package (rules 14 and 18). Drawn from `go list -f '{{.ImportPath}} {{.Imports}}' ./...`. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/server.go#Server)

## Interfaces

### REST

Not applicable: this note describes code structure.

### MCP tools

Not applicable.

### UI

Not applicable. The frontend is a separate npm project embedded at build time; see [[frontend-architecture]].

## Configuration

Not applicable: configuration is loaded only in L2 (`internal/config`) and read by L0 and L1; the domain never reads the environment (rules 3 and 19). See [[configuration-loading]].

## Events and audit

Not applicable. The domain raises events into a `notification.Changes` collector and the store layer writes them; see [[events-and-outbox]]. The audit writer is the domain's `audit.Store`, implemented by `auditstore`, which 12 other packages under `internal/database` import so that an audit row commits with the change it describes (rule 5; [[adr-0003-atomic-takes-audit-store]]).

## Security notes

The layering keeps SQL out of the transports and the domain. Almost every query is a sqlc query with bound parameters. The hand-written statements are in these places. `internal/database/replyindex` (with one progress query in `cmd/server/prepare_reply_search.go`) runs index DDL built from constant names and a `SET LOCAL lock_timeout` built with `fmt.Sprintf` from a duration. `internal/database/atreststore` runs `SELECT pg_advisory_xact_lock($1)` with a constant key, and a count over `pg_stat_activity` bound to the constant application name `go-help-desk`, to refuse a secrets command while a server is connected. None of them takes request input. The departures in rules 14 to 18 do not add SQL to the domain. (src: backend/internal/database/replyindex/replyindex.go#indexes) (src: backend/internal/database/replyindex/replyindex.go#Preparer.applyDDL) (src: backend/cmd/server/prepare_reply_search.go#reportIndexBuild) (src: backend/internal/database/atreststore/ops.go#begin)

## Tests that pin it

No test pins the dependency rule. The commands that measure it, run from `backend/`:

- `go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./...`: every package's direct non-test imports; the layer table, the domain graph and the store imports above come from it.
- `go list -deps <package>`: the transitive imports, to find any `internal/` path outside `internal/domain/` (run over all 25 domain packages for rule 3).
- `go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./internal/domain/...`, read for third-party and standard-library paths (for example `github.com/jackc/pgx/v5/pgconn`, `net/http`): rules 15 and 16 were found this way. Add `-test` and use `.TestImports` and `.XTestImports` to see test-file imports (rule 3).

Two related wiring facts are pinned in `cmd/server` (rule 21).

## Rebuild checklist

- [ ] C1 n/a: no tables
- [ ] C2 n/a: no routes
- [ ] C3 n/a: no MCP tools
- [ ] C4 n/a: no settings
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a
- [ ] C7 n/a
- [ ] C8 the lack of a pinning test is stated, with the commands that measure the rule
- [ ] C9 [[adr-0001-concrete-service-pointers]] and [[adr-0003-atomic-takes-audit-store]] linked
- [ ] C10 open questions flagged
- [ ] C11 the layers, the allowed imports and the domain graph are stated here
- [ ] A rebuild has the four layers of rule 1; `go list -deps` on every domain package shows no `internal/` path outside `internal/domain/` other than the ones the rebuild keeps knowingly (the code keeps `antivirus` and `ratelimit`, rules 14 and 18; it may drop the departures of rules 14 to 18 or keep them).
- [ ] Stores implement interfaces the domain declares (rule 4); `txrunner` is its own package (rule 6); `cmd/server` is the only importer of both `internal/server` and the stores' constructors (rule 2); component cycles are broken in `run` (rule 20).

## Open questions

`.claude/CLAUDE.md` says: "`internal/domain` is the heart of the system. It must not import `database`, `server`, or any infrastructure package. Dependencies point inward." and describes `domain/` as "core business logic — no HTTP, no DB, no framework". At 8e0829e9, `domain/admin` imports `internal/antivirus` (rule 14), `domain/ticket` imports `internal/ratelimit` (rule 18), `domain/user` imports the Postgres driver's `pgconn` (rule 15), and `domain/auth` and `domain/webauthn` import `net/http`, and `domain/auth` also fetches IdP metadata and OIDC discovery documents over the network (rule 16). (doc: .claude/CLAUDE.md, section "Project layout")

`.claude/CLAUDE.md` says: "Only log at the boundary (handler or main). Domain code returns errors; it does not log them." At 8e0829e9 `user`, `passwordreset` and `webauthn` log through an injected `*slog.Logger` (rule 17). (doc: .claude/CLAUDE.md, section "Error handling")

The project layout in `.claude/CLAUDE.md` lists `config`, `database`, `dbgen`, `domain`, `mcp`, `middleware` and `server` under `internal/`. At 8e0829e9 `internal/` also holds `antivirus`, `apierr`, `atrest`, `ratelimit`, `reputation`, `safehttp`, `testutil`, `ui`, `updatecheck` and `version`. (doc: .claude/CLAUDE.md, section "Project layout")

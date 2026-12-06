---
title: Layering and dependencies
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/go.mod
  - backend/sqlc.yaml
  - backend/cmd/server/main.go
  - backend/internal/domain/**
  - backend/internal/database/**
  - backend/internal/server/server.go
design_sections:
  - Tech Stack
migrations: []
openapi_tags: []
aliases: [dependency rule, package layers, domain purity]
---
# Layering and dependencies

The backend is one Go module, `github.com/publiciallc/go-help-desk/backend`, with 67 packages: one `main` package and 66 under `internal/`. They fall into four layers: the wiring in `cmd/server`, the transports (HTTP, MCP, middleware, notification senders), the infrastructure adapters (database stores, generated queries, scanner, reputation, rate limiting, configuration), and the domain (25 packages of business rules). The project rule is that dependencies point inward and the domain imports no infrastructure. This note states the rule, gives the measured import graph at 886631b1 (the graph at the pinned commit differed only in the store packages; see rule 5), lists every place the code departs from the rule, and says what a rebuilder must reproduce.

**Spec:** `DESIGN.md`, section "Tech Stack" (Go, one binary). The layering rule itself is stated in `.claude/CLAUDE.md`, section "Project layout" (doc: .claude/CLAUDE.md, section "Project layout"). This note maps both to the code. DESIGN.md wins on conflict.

## Scope

In: the package layers, the allowed import directions, the measured import graph, the interfaces that cross layer boundaries, the departures from the rule, how to check the rule.
Out: each package's responsibilities ([[moc-code-map]] and its `pkg-*` notes); transactions ([[transactions-and-atomic]]); why `server.Server` holds concrete service pointers ([[adr-0001-concrete-service-pointers]]).

## Concepts

- Domain package: a package under `backend/internal/domain/`. It holds types, rules and services; persistence is reached through interfaces it declares.
- Store: an adapter in `backend/internal/database/<name>store` that implements a domain package's `Store` interface over the sqlc queries.
- [[glossary#sqlc]]: the generator that writes `backend/internal/dbgen` from `backend/queries/*.sql` and the migrations; generated code is never edited by hand.
- Wiring: `cmd/server` builds every store and service by hand and passes them in; nothing registers itself.

## Data

Not applicable: this note describes code structure, not tables.

## Rules

### The layers

1. The backend has four layers, outermost first, and a package imports only its own layer or layers further in, never outward: (src: backend/cmd/server/main.go#run) (doc: .claude/CLAUDE.md, section "Project layout")

| Layer | Packages | May import |
|---|---|---|
| L0 Wiring | `cmd/server` | everything |
| L1 Transport | `internal/server`, `internal/server/notify`, `internal/mcp`, `internal/middleware`, `internal/ui` | L2, L3 |
| L2 Infrastructure | `internal/database` and its 25 sub-packages (`*store`, `txrunner`, `dbretry`, `replyindex`), `internal/dbgen`, `internal/config`, `internal/apierr`, `internal/antivirus`, `internal/reputation`, `internal/safehttp`, `internal/ratelimit`, `internal/updatecheck`, `internal/version`, `internal/testutil` (test support, imported only from test files) | L3, other L2 |
| L3 Domain | the 25 packages under `internal/domain/` | L3 only |

2. `cmd/server` is the only package that imports both the database stores and the HTTP server; it constructs every store, wraps the `pgxpool` pool as a `*sql.DB` for sqlc, and passes stores into services and services into `server.New` explicitly. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/server.go#New)
3. No domain package imports `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp` or `internal/config` in a non-test build; checked with `go list -deps` on every domain package at 886631b1 (no match, as at the pinned commit). Test files are not covered: `domain/webauthn`'s tests import `internal/testutil`, which imports the database layer. (src: backend/internal/domain/ticket/store.go#Store) (doc: .claude/CLAUDE.md, section "Project layout")
4. A domain package declares the persistence it needs as an interface (`ticket.Store`, `ticket.Atomic`, `audit.Store`, `sla.Store`, `notification.Outbox`, `notification.Dispatcher` and one `Store` per service package), and a store package in L2 implements it; the domain never sees SQL. (src: backend/internal/domain/ticket/store.go#Atomic) (src: backend/internal/domain/audit/audit.go#Store) (src: backend/internal/domain/notification/notification.go#Dispatcher)
5. Store packages import the package whose interface they implement (a domain package, or for `ratelimitstore` and `reputationstore` the L2 packages `internal/ratelimit` and `internal/reputation`), `internal/dbgen`, and sometimes `internal/database` (shared null-conversion helpers), `auditstore` (to write an audit row in the same transaction) and `dbretry` (deadlock retry). `authstore` also imports `userstore`, and `txrunner` imports `ticketstore`. At 886631b1, `userstore` also imports `sessionstore` (it decodes an account's session rows under its lock to end them on a factor change) and `domain/auth` (the restricted-session rule), and `webauthnstore` imports `userstore` (for the first-factor session rule and the caller check) and `domain/user`. `replyindex` imports only `dbgen` from the module. (src: backend/internal/database/txrunner/txrunner.go#Runner) (src: backend/internal/database/db.go#New)
6. `txrunner` is a separate package and not part of `internal/database`, because `ticketstore` imports `internal/database` and the runner imports `ticketstore`: inside `internal/database` it would close an import cycle. (src: backend/internal/database/txrunner/txrunner.go#New)
7. `internal/dbgen` is generated by sqlc from `backend/queries/` with the migrations as the schema, package `dbgen`, with an interface emitted, JSON tags, and pointers for nullable columns; `uuid` columns map to `github.com/google/uuid` (`uuid.UUID`, or `uuid.NullUUID` when nullable) and `text[]` to `[]string`; it imports nothing else in the module. (src: backend/sqlc.yaml:3) (src: backend/sqlc.yaml:8) (src: backend/sqlc.yaml:14) (doc: .claude/CLAUDE.md, section "Project layout")
8. `internal/server` holds the domain services as concrete `*Service` pointers, not interfaces; the interface-typed fields it has are narrow contracts at a package boundary (among them stores, the plugin registry, the session store and the API key lookup). (src: backend/internal/server/server.go#Server) (src: backend/internal/server/server.go#Server.ProtectMCP)
9. `internal/server` also imports four store packages directly (`authstore`, `setupstore`, `ticketstore`, `userstore`) for their types and error values, so the transport layer reaches into L2 as well as L3. `internal/server/notify` imports `authstore` too. (src: backend/internal/server/server.go#AuthStoreIface) (src: backend/internal/server/respond.go#handleError)
10. `internal/mcp` imports the domain, `internal/middleware`, `internal/apierr` and `internal/version`, and never the database: its tools call the `Server` doors that REST's handlers call. (src: backend/internal/mcp/server.go#Server.Handler) (src: backend/cmd/server/main.go#run)
11. Small infrastructure packages are leaves: `antivirus`, `apierr`, `config`, `dbgen`, `ratelimit`, `reputation`, `safehttp`, `ui` and `version` import nothing else in the module; `updatecheck` imports only the domain (`admin`). (src: backend/internal/antivirus/antivirus.go#New) (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/updatecheck/updatecheck.go#New)
12. No package in the module has an `init()` function; the one registration that needs a global (`gob.Register(auth.SessionData{})`) is done in `run()`. (src: backend/cmd/server/main.go#run) (doc: .claude/CLAUDE.md, section "No magic")

### Inside the domain

13. Domain packages import each other only in this direction (measured with `go list`): (src: backend/internal/domain/ticket/store.go#Store)

| Package | Imports in the domain |
|---|---|
| `attachment`, `audit`, `cannedresponse`, `category`, `group`, `notification`, `tag`, `webauthn` | none |
| `user`, `emailtemplate`, `siteicon` | `audit` |
| `auth` | `user` |
| `catalogue` | `category`, `user` |
| `viewer` | `catalogue`, `user` |
| `capability` | `auth`, `viewer` |
| `plugin` | `notification` |
| `customfield` | `audit`, `capability`, `viewer` |
| `connection` | `audit`, `auth`, `user` |
| `registration` | `auth`, `notification`, `user` |
| `passwordreset` | `audit`, `auth`, `notification`, `user` |
| `ticket` | `audit`, `auth`, `capability`, `catalogue`, `notification`, `user`, `viewer` |
| `dashboard`, `report` | `ticket` (and `user` for `dashboard`) |
| `sla` | `audit`, `notification`, `ticket` |
| `admin` | `audit`, `auth`, `notification`, `ticket`, and `internal/antivirus` (see rule 14) |

### Departures from the rule

14. `domain/admin` imports `internal/antivirus`, an infrastructure package that dials the ClamAV daemon, to use its `Policy` type, its constants and `ValidPolicy`. (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy) (src: backend/internal/antivirus/antivirus.go#Policy) (doc: .claude/CLAUDE.md, section "Project layout")
15. `domain/user` imports the Postgres driver package `github.com/jackc/pgx/v5/pgconn` to recognise a unique-constraint violation by its SQLSTATE `23505`. (src: backend/internal/domain/user/service.go#isUniqueViolation)
16. `domain/auth` imports `net/http`, `github.com/crewjam/saml`, `github.com/crewjam/saml/samlsp`, `github.com/coreos/go-oidc/v3/oidc`, `golang.org/x/oauth2` and `github.com/golang-jwt/jwt/v5`: it builds the SAML service-provider middleware, writes an HTTP error response on a failed assertion, fetches IdP metadata and OIDC discovery documents over the network, and exchanges OIDC codes. `domain/webauthn` imports `net/http` to read the WebAuthn ceremony's request. (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware) (src: backend/internal/domain/auth/saml.go#onACSError) (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin)
17. Three domain services log: `user` (a failed audit write, a failed password rehash), `passwordreset` (a failed audit write) and `webauthn` (a sign-in refused for a counter that did not advance), each through an injected `*slog.Logger`. All three fall back to `slog.Default()` when no logger is injected. `connection` imports `log/slog` only to redact its inputs when logged elsewhere. (src: backend/internal/domain/user/service.go#WithLogger) (src: backend/internal/domain/passwordreset/service.go#NewService) (src: backend/internal/domain/webauthn/service.go#NewService) (doc: .claude/CLAUDE.md, section "Error handling")

## Edge cases

1. Adding a domain import of a store package: nothing in the test suite fails; the rule is held by review only. (src: backend/cmd/server/main.go#run)

> [!question] No test pins this. A test that runs `go list -deps` on `internal/domain/...` and fails on any `internal/` path outside the domain would hold rule 3.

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
        stores["internal/database/*store, txrunner, replyindex"]
        dbgen["internal/dbgen (sqlc)"]
        cfg["internal/config"]
        leaves["apierr, antivirus, reputation, safehttp, ratelimit, version"]
        upd["internal/updatecheck"]
    end
    domain["L3 internal/domain/* (25 packages)"]
    main --> server
    main --> mcp
    main --> stores
    main --> notify
    main --> ui
    main --> cfg
    main --> mw
    main --> dbgen
    main --> upd
    main --> domain
    server --> mw
    server --> notify
    server --> stores
    server --> leaves
    server --> cfg
    server --> upd
    mcp --> mw
    mcp --> leaves
    mw --> leaves
    notify --> cfg
    notify --> stores
    notify --> leaves
    stores --> dbgen
    stores --> leaves
    server --> domain
    mcp --> domain
    mw --> domain
    notify --> domain
    stores --> domain
    upd --> domain
    domain -.->|"departure: admin"| leaves
```

Package layers and the main import edges between them at the pinned commit; `dbretry` and `testutil` are not drawn. The dotted edge is the one domain import of an infrastructure package (rule 14). Drawn from `go list -f '{{.ImportPath}} {{.Imports}}' ./...`. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/server.go#Server)

## Interfaces

### REST

Not applicable: this note describes code structure.

### MCP tools

Not applicable.

### UI

Not applicable. The frontend is a separate npm project embedded at build time; see [[frontend-architecture]].

## Configuration

Not applicable: configuration is loaded only in L2 (`internal/config`) and read by L0 and L1; the domain never reads the environment. See [[configuration-loading]].

## Events and audit

Not applicable. The domain raises events into a `notification.Changes` collector and the store layer writes them; see [[events-and-outbox]].

## Security notes

The layering keeps SQL out of the transports and the domain. Almost every query is a sqlc query with bound parameters. The exception is the reply-search preparation (`internal/database/replyindex`, and one progress query in `cmd/server/prepare_reply_search.go`), which runs hand-written statements: index DDL built from constant names, and a `SET LOCAL lock_timeout` built with `fmt.Sprintf` from a duration. None of them takes request input. The departures in rules 14 to 16 do not add SQL to the domain. (src: backend/internal/database/replyindex/replyindex.go#indexes) (src: backend/internal/database/replyindex/replyindex.go#Preparer.applyDDL)

## Tests that pin it

No test pins the dependency rule. The commands that measure it, run from `backend/`:

- `go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./internal/domain/...`: each domain package's direct imports.
- `go list -deps <package>`: the transitive imports, to find any `internal/` path outside `internal/domain/`.
- `go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./internal/domain/...`, read for third-party and standard-library paths (for example `github.com/jackc/pgx/v5/pgconn`, `net/http`): rules 15 and 16 were found this way. Add `-test` and use `.TestImports` to see test-file imports (rule 3).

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
- [ ] A rebuild has the four layers of rule 1; `go list -deps` on every domain package shows no `internal/` path outside `internal/domain/` (the rebuild may drop the departures of rules 14 to 17 or keep them knowingly).

## Open questions

> [!question] `.claude/CLAUDE.md` says `internal/domain` "must not import `database`, `server`, or any infrastructure package" and is "core business logic — no HTTP, no DB, no framework". At 886631b1, as at the pinned commit, `domain/admin` imports `internal/antivirus`, `domain/user` imports the Postgres driver's `pgconn`, and `domain/auth` and `domain/webauthn` import `net/http` and do network I/O (rules 14 to 16). Should these move out of the domain, or should the rule name them as allowed? (doc: .claude/CLAUDE.md, section "Project layout")

> [!question] `.claude/CLAUDE.md` says "Domain code returns errors; it does not log them", and `user`, `passwordreset` and `webauthn` log (rule 17). In each case the error is one the service chose not to return (a best-effort audit write, a best-effort rehash, a refused sign-in). Is that an accepted exception? (doc: .claude/CLAUDE.md, section "Error handling")

> [!question] The project layout in `.claude/CLAUDE.md` lists `config`, `database`, `dbgen`, `domain`, `mcp`, `middleware` and `server` under `internal/`, and not `antivirus`, `apierr`, `ratelimit`, `reputation`, `safehttp`, `testutil`, `ui`, `updatecheck` or `version`, which exist. The layout is incomplete rather than wrong. (doc: .claude/CLAUDE.md, section "Project layout")

---
title: "Code map: backend/internal/mcp"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/internal/mcp/**
design_sections:
  - "MCP Interface"
  - "MCP hardening (1.3.0)"
  - "The capability table and the parity matrix (1.3.0)"
migrations: []
openapi_tags: []
aliases: [mcp package, mcp code map]
---
# Code map: backend/internal/mcp

`backend/internal/mcp`

## Responsibility

This package is the MCP transport and tool layer. It registers eleven tools with the `mcp-go` library, serves them over Streamable HTTP and SSE, and shapes the answers its tools return: it filters the tool list per caller, checks each tool's scope before it reads the arguments, wraps text that people wrote in an untrusted marker, and limits the request body and the open SSE streams. It does not decide what a caller may do. Each tool asks the capability table and calls the same doors (`Doors`) that the REST handlers call, so the rule is written once (src: backend/internal/mcp/server.go#New) (src: backend/internal/mcp/server.go#checked).

It deliberately does not own authentication. The chain that identifies the caller (session, API key, bearer token, connection token) and the mounting of `/mcp` are in `server` (src: backend/internal/server/server.go#Server.ProtectMCP), so the package receives an already-built viewer through the request context (src: backend/internal/mcp/server.go#requestActor) (src: backend/internal/mcp/server.go#viewerOf).

## Imports

- Allowed, and used: `internal/domain/*` (ticket, viewer, capability, auth, catalogue, category, customfield, sla, audit), `internal/middleware` (for `authmw.Actor`), `internal/apierr`, `internal/version`. The list is the output of `go list` at the pinned sha (`-f '{{.Imports}}'` on this package): `apierr`, `domain/audit`, `domain/auth`, `domain/capability`, `domain/catalogue`, `domain/category`, `domain/customfield`, `domain/sla`, `domain/ticket`, `domain/viewer`, `middleware`, `version`. The layering rule in [[layering-and-dependencies]] allows each one: the transport may import the domain and the middleware.
- Forbidden: `internal/database`, `internal/dbgen` and `internal/server`. The package reaches the database only through the domain services it is given. The `Doors` interface and the category and custom-field interfaces are declared here, and `server` supplies them.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Server` | type | Holds the `mcp-go` server, the ticket service, `Doors`, the `CategoryLister` and, optionally, `CustomFields` (src: backend/internal/mcp/server.go#Server). |
| `New` | func | Builds a `Server` with the three required collaborators and registers the eleven tools (src: backend/internal/mcp/server.go#New). |
| `Server.WithCustomFields` | method | Sets the custom-field source for `list_ticket_fields`; without it that tool refuses (src: backend/internal/mcp/server.go#Server.WithCustomFields). |
| `Doors` | interface | The five calls REST also makes: create ticket, add reply, create follow-up, list tickets and ticket view. `deniedDoors` is the deny-all implementation used when none is supplied (src: backend/internal/mcp/server.go#Doors) (src: backend/internal/mcp/server.go#deniedDoors). |
| `Server.Handler` | method | Routes `/mcp`, `/mcp/`, `/mcp/message` and `/mcp/sse` to the Streamable HTTP or SSE transport, with a body cap and session ownership checks (src: backend/internal/mcp/server.go#Server.Handler). |
| `MaxRequestBody` | const | 1 MiB, the request body cap on both transports (src: backend/internal/mcp/server.go#MaxRequestBody). |
| `MaxSSEStreamsPerActor` | const | 5 open SSE streams per actor (src: backend/internal/mcp/server.go#MaxSSEStreamsPerActor). |
| `sseSessionIDs` | type | Owns SSE session ids: it reserves a stream slot per owner and refuses a message POST that is not from the owner (src: backend/internal/mcp/server.go#sseSessionIDs.reserve) (src: backend/internal/mcp/server.go#sseSessionIDs.ownedBy). |
| `noSessions` | type | Makes the Streamable HTTP transport keep no session; `Terminate` always answers "not allowed" (src: backend/internal/mcp/server.go#noSessions.Terminate). |
| `requestActor` | func | Copies the actor's viewer and provenance (door `mcp`) onto the context a tool sees (src: backend/internal/mcp/server.go#requestActor). |
| `Server.toolFilter` | method | Lists a tool only to a requester, staff or administrator, only when the capability table allows the caller, and, for a machine credential, only when its scopes allow it (src: backend/internal/mcp/envelope.go#Server.toolFilter). |
| `scoped` | func | Wraps a tool handler: records faults, logs the call, and runs `checked` (src: backend/internal/mcp/server.go#scoped). |
| `checked` | func | Asks the tool's required scope before it looks at the arguments (src: backend/internal/mcp/server.go#checked). |
| `Server.resolveTicket` | method | Turns a `ticket_id` argument into a ticket that the viewer may see. A caller who may not see a ticket and a caller for a ticket that does not exist get the same words (src: backend/internal/mcp/server.go#Server.resolveTicket) (src: backend/internal/mcp/server.go#notFoundFor). |
| `identifierShape`, `maxIdentifier` | var, const | A ticket identifier is at most 64 bytes (`len`) and matches letters and digits joined by single hyphens (src: backend/internal/mcp/server.go#maxIdentifier) (src: backend/internal/mcp/server.go#identifierShape). |
| `wrapUntrusted` | func | Wraps every string in a tool answer as `{"untrusted_text": "..."}` except the values of keys the server wrote or checked (src: backend/internal/mcp/untrusted.go#wrapUntrusted) (src: backend/internal/mcp/untrusted.go#valueRules). |
| `TicketTools`, `NonTicketTools` | func | The six tools whose answers can contain a ticket, and the five that cannot (src: backend/internal/mcp/classification.go#TicketTools) (src: backend/internal/mcp/classification.go#NonTicketTools). |
| `toolHints` | var | The MCP annotations (read-only, destructive, idempotent, open-world) per tool (src: backend/internal/mcp/envelope.go#toolHints). |

### The eleven tools

The tool names are those passed to `newTool` in (src: backend/internal/mcp/server.go#Server.registerTools): `get_ticket`, `list_tickets`, `create_ticket`, `assign_ticket`, `update_ticket_status`, `create_follow_up`, `add_reply`, `list_attachments`, `list_categories`, `list_statuses`, `list_ticket_fields`. Each tool's REST twin and the caller rows are in [[capability-table]] and [[parity-matrix]]. The tool catalogue with arguments is in [[mcp-tools]].

## Who calls it

- `cmd/server` constructs the package (`mcp.New`) and mounts `Server.Handler` through `server.Server.ProtectMCP`. Nothing else imports it.
- `internal/server` does not import this package. The doors it passes in are its own methods (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/doors.go#Server.TicketView) (src: backend/internal/server/doors.go#Server.ListTickets).

## Tests

- (test: backend/internal/mcp/envelope_test.go#TestToolsList_PerCaller): the list a requester, a staff session, an administrator, and each kind of key sees. It asserts 11 tools in total and 9 for a requester.
- (test: backend/internal/mcp/envelope_test.go#TestToolCaps_EveryRegisteredToolHasARowAndViceVersa): every registered tool has a capability row and a scope row, and the reverse.
- (test: backend/internal/mcp/envelope_test.go#TestScoped_ScopeIsAskedBeforeArguments): a wrong scope is refused before an unknown argument would be.
- (test: backend/internal/mcp/authz_test.go#TestNotFoundFor_MatchesStoreWording): the not-found text matches the store's text.
- (test: backend/internal/mcp/authz_test.go#TestAddReply_InternalNoteAsksTheCapabilityBeforeTheTicket): `add_reply` with `internal: true` is refused to a requester by the capability table before the ticket is looked up, for any `ticket_id` (the test sends a random UUID and a malformed id, and names no real ticket); the test's comment says the ticket service is nil, so a lookup would panic rather than pass.
- (test: backend/internal/mcp/body_limit_test.go#TestHandler_OversizeBodyIs413WithJSONEnvelope) (test: backend/internal/mcp/body_limit_test.go#TestHandler_DeclaredLengthOverLimitIsRefusedUnread): the 1 MiB cap.
- (test: backend/internal/mcp/factor_tools_test.go#TestToolCaps_NoToolIsAccountSecurity): no MCP tool is mapped to the `AccountSecurity` capability. Its comment says that a tool mapped to it would be a machine route to a factor.
- (test: backend/internal/mcp/requester_tools_test.go#TestEveryToolIsClassifiedForRequesterTicketFields): every tool is listed in `TicketTools` or `NonTicketTools`.
- (test: backend/internal/mcp/scope_test.go#TestMCP_NoScopesReachesNoTool) (test: backend/internal/mcp/scope_test.go#TestMCP_ReadScopeCannotWrite): scope behaviour at the tool layer.
- (test: backend/internal/server/requester_fields_enforced_test.go#TestRequesterResponses_MCP): runs the requester path through the server package (the test lives in `server`, not here).

## Chapters it serves

- [[mcp-server]]: the transports, the tools and the untrusted-text rule.
- [[mcp-connections]]: the connection token is checked in `server`, but the tools it reaches are these.
- [[viewer-layer]] and [[capability-table]]: the viewer the tools receive, and the rows they ask.
- [[api-keys]] and [[oauth-clients-and-service-users]]: the machine credentials whose scopes `toolFilter` and `checked` read.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] Eleven tools, their REST twins and their caller rows are listed in [[mcp-server]] (C3)

## Open questions

> [!question] `mcp/classification.go` says a tool whose answer can contain a ticket "must send it through a door or shaped". The package does not enforce that by type. The test `TestEveryToolIsClassifiedForRequesterTicketFields` is the only check, and it needs a new tool to be listed by name.

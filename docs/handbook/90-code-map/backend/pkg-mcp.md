---
title: "Code map: backend/internal/mcp"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/mcp/**
design_sections:
  - "MCP Interface"
  - "MCP hardening (1.3.0)"
  - "The capability table and the parity matrix (1.3.0)"
  - "Idempotency-Key (1.3.0)"
migrations: []
openapi_tags: []
aliases: [mcp package, mcp code map]
---
# Code map: backend/internal/mcp

`backend/internal/mcp`

## Responsibility

This package is the MCP transport and tool layer. It registers eleven tools with the `mcp-go` library (`github.com/mark3labs/mcp-go`), serves them over Streamable HTTP and SSE, and shapes the answers its tools return: it filters the tool list per caller, checks each tool's scope before it reads the arguments, refuses an argument the tool does not declare, catches a tool's panic, wraps text that people wrote in an untrusted marker, and limits the request body and the open SSE streams. It does not decide what a caller may do. Each tool asks the capability table and calls the same doors (`Doors`) that the REST handlers call, so the rule is written once (src: backend/internal/mcp/server.go#New) (src: backend/internal/mcp/server.go#checked).

It deliberately does not own authentication. The chain that identifies the caller (session, API key, bearer token, connection token) and the mounting of `/mcp` are in `server` (src: backend/internal/server/server.go#Server.ProtectMCP), so the package receives an already-built viewer through the request context (src: backend/internal/mcp/server.go#requestActor) (src: backend/internal/mcp/server.go#viewerOf).

## Imports

- Allowed, and used: `internal/domain/*` (ticket, viewer, capability, auth, catalogue, category, customfield, sla, audit), `internal/middleware` (for `authmw.Actor`), `internal/apierr`, `internal/version`. The list is the output of `go list` at the pinned sha (`-f '{{.Imports}}'` on this package): `apierr`, `domain/audit`, `domain/auth`, `domain/capability`, `domain/catalogue`, `domain/category`, `domain/customfield`, `domain/sla`, `domain/ticket`, `domain/viewer`, `middleware`, `version`. The layering rule in [[layering-and-dependencies]] allows each one: the transport may import the domain and the middleware.
- Forbidden: `internal/database`, `internal/dbgen` and `internal/server`. The package reaches the database only through the domain services it is given. The `Doors` interface and the category and custom-field interfaces are declared here, and `server` supplies them (`server` does not import this package in non-test code; its tests do). Outside the module it uses `mark3labs/mcp-go` and `google/uuid`.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Server` | type | Holds the `mcp-go` server, the ticket service, `Doors`, the `CategoryLister` and, optionally, `CustomFields` (src: backend/internal/mcp/server.go#Server). |
| `New` | func | Builds a `Server` with the three required collaborators and registers the eleven tools (src: backend/internal/mcp/server.go#New). |
| `Server.WithCustomFields` | method | Sets the custom-field source for `list_ticket_fields`; without it that tool refuses (src: backend/internal/mcp/server.go#Server.WithCustomFields). |
| `CustomFields` | interface | One method, `FormFieldsFor(ctx, viewer, categoryID, typeID, itemID, archived)`, which returns the form fields for a category, type and item. `cmd/server` passes the custom-field service (src: backend/internal/mcp/server.go#CustomFields). |
| `CategoryLister` | interface | Three methods: `ListCategories(ctx, activeOnly)`, `ListTypes(ctx, categoryID, activeOnly)` and `ListItems(ctx, typeID, activeOnly)`. `list_categories` builds the category, type and item tree from them, and `New` takes it as its third argument (src: backend/internal/mcp/server.go#CategoryLister) (src: backend/internal/mcp/server.go#Server.handleListCategories). |
| `noUserIdentityMessage` | const | What a machine credential is told when a tool needs a user identity: "this credential has no user identity, so it cannot be recorded as having acted on a ticket" (src: backend/internal/mcp/server.go#noUserIdentityMessage). |
| `assignArgumentProblem` | func | Says what is wrong with an `assign_ticket` argument, for the refusal the caller sees (src: backend/internal/mcp/server.go#assignArgumentProblem). |
| `handleGetTicket` | method | Always asks the view door for the thread (`TicketView` with replies). When `include_replies` is given as false (the default is true), it removes `replies` and `links` from the answer (src: backend/internal/mcp/server.go#Server.handleGetTicket) (src: backend/internal/mcp/server.go#without). |
| `Doors` | interface | The five calls REST also makes: create ticket, add reply, create follow-up, list tickets and ticket view. `deniedDoors` is the deny-all implementation used when none is supplied. The create and reply calls return a result with a `Replayed` flag, which is true when the door answered a retry from the claim of an Idempotency-Key (src: backend/internal/mcp/server.go#Doors) (src: backend/internal/mcp/server.go#deniedDoors) (src: backend/internal/domain/ticket/create_rules.go#CreatedTicket) (src: backend/internal/domain/ticket/reply_rules.go#ReplyResult). |
| `idempotencyKeyArg` | func | Reads the optional `idempotency_key` argument of `create_ticket` and `add_reply` and hashes the call (1.3.0). No key, or a null one, gives no key and the call behaves as before. A value that is not a string is refused as any argument of the wrong type is; a string that is not 1 to 128 visible ASCII characters is refused with `ticket.ErrInvalidIdempotencyKey`, in the words REST answers with. The hash covers the other arguments as they were sent, the door's scope (`mcp.create_ticket` or `mcp.add_reply`), and, for a reply, the id of the ticket the call resolved (its `ticket_id` argument is left out, so a UUID and a tracking number that name one ticket hash alike); it does not cover the key. `add_reply` checks the key's form before it resolves the ticket, then hashes again with the ticket's id (src: backend/internal/mcp/server.go#idempotencyKeyArg) (src: backend/internal/domain/ticket/idempotency.go#NewRequestKey) (test: backend/internal/mcp/idempotency_test.go#TestTools_MalformedIdempotencyKeyIsRefusedBeforeAnything) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_HandsTheDoorTheKeyAndTheHashOfTheArguments). |
| `replayedAnswer` | func | Adds `"replayed": true` among the members of a tool's answer when the door says the answer is a replay, and returns the answer unchanged when it is not. The ticket's own members are still there, wrapped as any ticket text is. The refusal of a key reused for a different request is `ticket.ErrIdempotencyKeyReused`, worded as REST words it (`this Idempotency-Key was already used for a different request`) (src: backend/internal/mcp/server.go#replayedAnswer) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_ReplayedIsInTheAnswerOnlyOnAReplay) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_ReusedKeyIsRefusedInTheWordsOfREST). |
| `Server.Handler` | method | `/mcp` and `/mcp/` go to the Streamable HTTP transport (stateless, no session id issued, its GET stream disabled, `noSessions` refusing a terminate so `DELETE /mcp` answers 405); `/mcp/message` goes to the SSE transport after an ownership check (403 `forbidden` "session not available to this caller" for an unknown, closed, missing or someone else's `sessionId`) and the body cap; `/mcp/sse` goes through `serveStream`; any other path falls to the SSE server. Both transports run `requestActor` on every POST (src: backend/internal/mcp/server.go#Server.Handler). |
| `MaxRequestBody` | const | 1 MiB, the request body cap on both transports (src: backend/internal/mcp/server.go#MaxRequestBody). |
| `MaxSSEStreamsPerActor` | const | 5 open SSE streams per actor (src: backend/internal/mcp/server.go#MaxSSEStreamsPerActor). |
| `sseSessionIDs` | type | Owns SSE session ids. `generate` records who opened a stream (`sessionOwner`: user id, API key id, client id, machine flag and connection grant id, so two devices of one person are two owners); `reserve` and `release` count streams per owner, refusing the sixth with 429 `too_many_streams`; `ownedBy` refuses a message POST that is not from the owner (src: backend/internal/mcp/server.go#sseSessionIDs.reserve) (src: backend/internal/mcp/server.go#sseSessionIDs.ownedBy) (src: backend/internal/mcp/server.go#sseSessionIDs.serveStream). |
| `noSessions` | type | Makes the Streamable HTTP transport keep no session; `Terminate` always answers "not allowed" (src: backend/internal/mcp/server.go#noSessions.Terminate). |
| `requestActor` | func | Copies the actor's viewer and provenance (door `mcp`) onto the context a tool sees (src: backend/internal/mcp/server.go#requestActor). |
| `Server.toolFilter` | method | Lists a tool only to a requester, staff or administrator, only when the capability table allows the caller, and, for a machine credential, only when its scopes allow it (src: backend/internal/mcp/envelope.go#Server.toolFilter). |
| `scoped` | func | Wraps a tool handler: records faults, logs the call, and runs `checked` (src: backend/internal/mcp/server.go#scoped). |
| `checked` | func | Asks the tool's required scope before it looks at the arguments (src: backend/internal/mcp/server.go#checked). |
| `Server.resolveTicket` | method | Turns a `ticket_id` (or `id`) argument into a ticket that the viewer may open, and returns the viewer the ticket was reached by. An empty argument is "<arg> is required", one over 64 bytes is "invalid <arg>", the identifier is canonicalised (`ticket.CanonicalIdentifier`, so a tracking number in any case works), the ticket is read with `ByIdentifier`, and `Service.Access` decides whether it is open. A caller who may not open a ticket and a caller for a ticket that does not exist get the same words. A staff member who reaches a ticket only because they are copied on it comes back as a requester with the copy row attached (`Service.CopyViewer`, P1), so every tool uses that viewer from then on: `list_attachments`, `assign_ticket` and `update_ticket_status` ask `capability.Require` again with it, and `get_ticket`, `add_reply` and `create_follow_up` pass it to the door, which asks the table (`add_reply`'s internal-note check runs before the lookup) (src: backend/internal/mcp/server.go#Server.resolveTicket) (src: backend/internal/mcp/server.go#notFoundFor). |
| `identifierShape`, `maxIdentifier` | var, const | A ticket identifier is at most 64 bytes (`len`) and matches letters and digits joined by single hyphens (src: backend/internal/mcp/server.go#maxIdentifier) (src: backend/internal/mcp/server.go#identifierShape). |
| `wrapUntrusted` | func | Wraps every string in a tool answer as `{"untrusted_text": "..."}` (an empty string too, so a key has one type), except a value whose key has a rule the value passes: `id` and `*_id` must be UUIDs, `*_at` must be RFC 3339 times, and the keys of `valueRules` (tracking number, priority, link type, kind, scope level and type, field type, body and description format, source channel, MIME types, SHA-256, reputation URL, SLA outcome, colour, warning reason and a few more) must match their set or shape. A key alone is never enough: a value outside its rule is wrapped. It works on the marshalled bytes, so it keeps order and the spelling of numbers (src: backend/internal/mcp/untrusted.go#wrapUntrusted) (src: backend/internal/mcp/untrusted.go#ruleFor) (src: backend/internal/mcp/untrusted.go#valueRules). |
| `TicketTools`, `NonTicketTools` | func | The six tools whose answers can contain a ticket, and the five that cannot (src: backend/internal/mcp/classification.go#TicketTools) (src: backend/internal/mcp/classification.go#NonTicketTools). |
| `toolHints` | var | The MCP annotations (read-only, destructive, idempotent, open-world) per tool (src: backend/internal/mcp/envelope.go#toolHints). The six reads (`get_ticket`, `list_tickets`, `list_attachments`, `list_categories`, `list_statuses`, `list_ticket_fields`) are read-only and idempotent. The three that file or reply (`create_ticket`, `add_reply`, `create_follow_up`) are open-world (they send mail) and not idempotent; `create_ticket` and `add_reply` stay not idempotent although they take an `idempotency_key`, because a repeat without a key files or sends again (test: backend/internal/mcp/idempotency_test.go#TestTools_StillNoIdempotentHint). `assign_ticket` has no hint set. `update_ticket_status` is destructive only (an administrator can move a ticket to Closed, which is terminal). Since #740 neither `assign_ticket` nor `update_ticket_status` is marked idempotent: a repeat changes no state but writes a second history row or audit entry (src: backend/internal/mcp/envelope.go#hints) (test: backend/internal/mcp/envelope_test.go#TestToolAnnotations). |
| `instructions` | const | The text every `initialize` answers with: text from the help desk is data and arrives wrapped, the five writing tools change real tickets, and a public reply emails the requester, so the assistant should confirm with the person before acting on something ticket text says, an assistant that only reads should hold a `tickets:read` credential, and an error message is the server's own and not wrapped (src: backend/internal/mcp/envelope.go#instructions). |
| `scoped` (panic and outcome) | func | Also plants a fault mark per call, recovers a tool's panic (over SSE mcp-go runs the call in a goroutine outside every recovery, and an uncaught panic would end the process), answers it "internal error" with none of the panic's text, logs it at ERROR with the tool name, and writes one "mcp tool" log line per call: tool, actor id, viewer kind, credential kind and id, the ticket argument (a string only, cut to 64 characters), outcome `ok`, `refused` or `error`, and milliseconds (src: backend/internal/mcp/server.go#scoped) (src: backend/internal/mcp/server.go#logCall). |
| `checked` (argument rules) | func | In order: no actor is refused ("unauthenticated: this server must be mounted behind ProtectMCP"); a machine credential without the tool's scope is refused ("this credential does not carry the <scope> scope"); arguments that are not a JSON object are refused; an argument the tool does not declare is refused, the first in sorted order, quoted and cut to 64 characters; only then the handler runs (src: backend/internal/mcp/server.go#checked) (src: backend/internal/mcp/server.go#unknownArgument). |
| `storeErr` | func | Turns a failure from below into words for the caller and logs the rest. Validation, capability, closed-ticket, follow-up, reopen-window, deleted-reporter and status refusals pass with their own words; `ticket.ErrForbidden` is "you do not have permission to perform this action"; a commit whose outcome is unknown (`ticket.ErrCommitUnknown`, #740) is "<op>: the change may have been saved; check before trying again", logged as a fault, matching REST's `outcome_unknown`; anything else is "<op> failed" with the detail only in the log, marked as a fault (src: backend/internal/mcp/server.go#storeErr) (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_OutcomeSeparatesAFaultFromARefusal). |
| `limitBody` | func | Reads at most `MaxRequestBody`+1 bytes and puts them back; over the cap is 413 `request_too_large` with `Connection: close`, an unreadable body is 400 `bad_request`, so the envelope is the server's and not mcp-go's "parse error" (src: backend/internal/mcp/server.go#limitBody). |

### The eleven tools

Each tool is built by `newTool` (which adds its annotations and a schema that forbids undeclared properties) and registered by `addTool` behind `scoped` with the scope `capability.ToolScopes` names for it (a tool with none is one no machine credential may call). The tool names are those registered in (src: backend/internal/mcp/server.go#Server.registerTools): `get_ticket`, `list_tickets`, `create_ticket`, `assign_ticket`, `update_ticket_status`, `create_follow_up`, `add_reply`, `list_attachments`, `list_categories`, `list_statuses`, `list_ticket_fields`. Only `create_ticket` and `add_reply` take the optional `idempotency_key` argument (a string, 1 to 128 visible ASCII characters; a retry with the same key and the same arguments within 24 hours returns what the first call made with `replayed: true`, and the same key with other arguments is refused); no other tool declares it (test: backend/internal/mcp/idempotency_test.go#TestTools_IdempotencyKeyIsAnOptionalStringArgument). The description of `create_ticket` says who is mailed: nobody for a ticket filed for oneself, a receipt for the person filed for, and the group or person routing assigns it to under the usual notification rules. Each tool's REST twin and the caller rows are in [[capability-table]] and [[parity-matrix]]. The tool catalogue with arguments is in [[mcp-tools]].

## Who calls it

- `cmd/server` constructs the package (`mcp.New(ticketSvc, srv, categorySvc).WithCustomFields(customFieldSvc)`, where `srv` supplies the doors) and mounts `Server.Handler` through `server.Server.ProtectMCP` (src: backend/cmd/server/main.go#run). Nothing else imports it in non-test code; many `internal/server` test files do.
- `internal/server` does not import this package outside tests. The doors it passes in are its own methods (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/doors.go#Server.TicketView) (src: backend/internal/server/doors.go#Server.ListTickets).

## Tests

- (test: backend/internal/mcp/envelope_test.go#TestToolsList_PerCaller): the list a requester, a staff session, an administrator, and each kind of key sees. It asserts 11 tools in total and 9 for a requester.
- (test: backend/internal/mcp/envelope_test.go#TestToolCaps_EveryRegisteredToolHasARowAndViceVersa): every registered tool has a capability row and a scope row, and the reverse.
- (test: backend/internal/mcp/envelope_test.go#TestScoped_ScopeIsAskedBeforeArguments): a wrong scope is refused before an unknown argument would be.
- (test: backend/internal/mcp/authz_test.go#TestNotFoundFor_MatchesStoreWording): the not-found text matches the store's text.
- (test: backend/internal/mcp/authz_test.go#TestAddReply_InternalNoteAsksTheCapabilityBeforeTheTicket): `add_reply` with `internal: true` is refused to a requester by the capability table before the ticket is looked up, for any `ticket_id` (the test sends a random UUID and a malformed id, and names no real ticket); the test's comment says the ticket service is nil, so a lookup would panic rather than pass.
- (test: backend/internal/mcp/idempotency_test.go#TestTools_IdempotencyKeyIsAnOptionalStringArgument) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_ReplayedIsInTheAnswerOnlyOnAReplay): only the two tools take the key, a replay says so in the answer, and a refused key is refused in REST's words.
- (test: backend/internal/mcp/envelope_test.go#TestToolAnnotations): the annotation table above, written out a second time so a change to either is a decision.
- (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_OutcomeSeparatesAFaultFromARefusal): a fault is `error` and a refusal is `refused` in the call's log line, including the unknown-commit case.
- (test: backend/internal/mcp/sse_cap_test.go#TestSSEReserve_ConcurrentCallsCannotPassTheCap) (test: backend/internal/mcp/sse_cap_test.go#TestSSEReserve_CountsPerOwnerAndReleaseGivesTheSlotBack) (test: backend/internal/mcp/session_owner_test.go#TestOwnerOf): the stream cap and session ownership.
- (test: backend/internal/mcp/transport_test.go#TestHandler_RoutesBothTransports) (test: backend/internal/mcp/transport_test.go#TestHandler_DeleteMCPEndsNoSession): both transports, and `DELETE /mcp` ending nothing.
- (test: backend/internal/mcp/untrusted_test.go#TestUntrusted_WrapsAtAnyDepth) (test: backend/internal/mcp/untrusted_rules_test.go#TestUntrusted_EveryStructuralKeyHasAValueRule): the marker, and every left-as-is key having a value rule.
- (test: backend/internal/mcp/untrusted_property_test.go#TestRewrite_GeneratedDocuments) (test: backend/internal/mcp/untrusted_property_test.go#TestRewrite_VeryDeepNestingIsAnError): random documents checked against the marking rule, and the depth limit.
- (test: backend/internal/mcp/store_err_test.go#TestStoreErr_MapsWhatTheDoorsRefuse) (test: backend/internal/mcp/request_actor_test.go#TestRequestActor_CopiesTheViewerWithViaMCP): refusal wording and the door set to `mcp`.
- (test: backend/internal/mcp/body_limit_test.go#TestHandler_OversizeBodyIs413WithJSONEnvelope) (test: backend/internal/mcp/body_limit_test.go#TestHandler_DeclaredLengthOverLimitIsRefusedUnread): the 1 MiB cap.
- (test: backend/internal/mcp/factor_tools_test.go#TestToolCaps_NoToolIsAccountSecurity): no MCP tool is mapped to the `AccountSecurity` capability. Its comment says that a tool mapped to it would be a machine route to a factor.
- (test: backend/internal/mcp/requester_tools_test.go#TestEveryToolIsClassifiedForRequesterTicketFields): every tool is listed in `TicketTools` or `NonTicketTools`.
- (test: backend/internal/mcp/scope_test.go#TestMCP_NoScopesReachesNoTool) (test: backend/internal/mcp/scope_test.go#TestMCP_ReadScopeCannotWrite): scope behaviour at the tool layer.
- (test: backend/internal/server/requester_fields_enforced_test.go#TestRequesterResponses_MCP): runs the requester path through the server package (the test lives in `server`, not here).

The tests in this package use fake doors and stores and were read at the pinned sha; none was run for this note. Some tests that drive the tools through the full chain are in `internal/server` (the `protect_mcp_*`, `mcp_*` and `parity_mcp_test.go` files).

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

---
title: MCP server
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/mcp/server.go
  - backend/internal/mcp/envelope.go
  - backend/internal/mcp/untrusted.go
  - backend/internal/mcp/classification.go
  - backend/internal/domain/capability/tools.go
  - backend/internal/domain/capability/table.go
  - backend/internal/domain/capability/captest/twins.go
  - backend/internal/server/server.go
  - backend/internal/server/rootmux.go
  - backend/internal/server/origin_guard.go
  - backend/internal/server/mcp_origin.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/doors.go
  - backend/internal/domain/ticket/idempotency.go
  - backend/internal/middleware/actorlimit.go
  - backend/internal/middleware/auth.go
  - backend/internal/config/config.go
  - backend/internal/domain/admin/service.go
design_sections:
  - MCP Interface
  - MCP hardening (1.3.0)
  - Authentication Methods
  - Credential Scopes
migrations: ["000075"]
openapi_tags: []
aliases: [MCP, MCP endpoint, mcp, AI assistant endpoint, /mcp]
---
# MCP server

The MCP server exposes a fixed set of ticket operations to an AI assistant over the Model Context Protocol. It is one JSON-RPC endpoint at `/mcp`, with an older HTTP+SSE pair beside it. Every call is authenticated by the same credentials the REST API takes (a browser session, an API key, an OAuth client token), plus one MCP-only credential, the connection token, which is described in [[mcp-connections]]. A call acts as the person behind the credential, through the same domain rules and the same doors that REST uses. A tool can do no more than its credential's role and scopes allow.

**Spec:** `DESIGN.md`, sections "MCP Interface", "MCP hardening (1.3.0)", "Authentication Methods" and "Credential Scopes". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The connection flow (OAuth with PKCE, consent, the connection token) is in [[mcp-connections]]. The credentials themselves are in [[api-keys]] and [[oauth-clients-and-service-users]], and the marking and the rules in [[adr-0020-mcp-mirrors-the-person]].

## Scope

In: the two transports and their routes; the order of the request chain; the origin check; the `mcp_enabled` switch; the body cap; the SSE stream ownership and cap; the eleven tools, their arguments and who may call them; the per-caller tool list; the scope check per tool; the untrusted-text marking; the errors a caller sees; the per-call log line; and the per-account write budget as MCP spends it.

Out: the connection flow and the connection token ([[mcp-connections]]); the capability table and the viewer ([[capability-table]], [[viewer-layer]]); the ticket rules behind each tool ([[ticket-lifecycle]], [[requester-view-and-visibility]]); the audit provenance columns ([[data-audit]]); the per-account budget itself ([[rate-limits]]).

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Concepts

- **Tool**: one named operation in the MCP surface. Eleven exist. See [[mcp-tools]] for the catalogue as a reader sees it.
- **Persona**: the column of the capability table a caller reads: Requester, CC (a signed-in requester or staff member who is copied on a ticket they cannot otherwise reach; see [[copy-recipients]]), Staff, Admin, Guest, Anonymous. Only Requester, Staff and Admin can hold an MCP session. See [[glossary#Persona]].
- **Tool scope**: the scope a machine credential must hold to call a tool. Every tool takes `tickets:read` or `tickets:write`. A session carries no tool scope. A connection token is a machine credential too: its scopes are the token's own (`oauth_tokens.scopes`: the connection's scopes, or fewer when a refresh asked for fewer), and it is held to the same tool scopes as a key. (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/queries/oauth_connections.sql:189)
- **Untrusted text**: a string a person wrote, as it appears in a tool's answer. It is wrapped as `{"untrusted_text": "..."}` so that a model can see it is data. (src: backend/internal/mcp/untrusted.go#untrustedKey) See [[adr-0020-mcp-mirrors-the-person]].
- **Streamable HTTP**: the transport at `/mcp`. Each POST is one complete JSON-RPC exchange. No session id is issued.
- **SSE**: the older transport. A `GET /mcp/sse` opens a stream and `POST /mcp/message` sends to it.

## Data

Not applicable: the MCP server owns no table. The connection tables are in [[data-mcp-connections]]. The provenance columns on `audit_log` (`via`, `credential_kind`, `credential_id`, migration `000075`) are in [[data-audit]].

## Rules

1. The MCP handler is mounted at `/mcp` and `/mcp/`, and the root mux sends both to the same wrapped handler. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/mcp/server.go#Server.Handler)
2. The handler routes by path. `/mcp` and `/mcp/` take the Streamable HTTP transport. `/mcp/message` takes SSE posts. `/mcp/sse` opens an SSE stream. Any other path under `/mcp/` goes to the SSE server, which answers `404`. (src: backend/internal/mcp/server.go#Server.Handler) (test: backend/internal/mcp/transport_test.go#TestHandler_RoutesBothTransports)
3. The Streamable transport is stateless. A POST is answered with `application/json` and no `Mcp-Session-Id` is issued. `GET /mcp` and `DELETE /mcp` answer `405`. (src: backend/internal/mcp/server.go#noSessions) (src: backend/internal/mcp/server.go#Server.Handler) (test: backend/internal/mcp/transport_test.go#TestHandler_RoutesBothTransports) (test: backend/internal/mcp/transport_test.go#TestHandler_DeleteMCPEndsNoSession)
4. The chain in `ProtectMCP` runs outermost first: client address, security headers, request id, panic guard, request log, origin guard, the `mcp_enabled` switch, then the authenticators `SessionAuth`, `APIKeyAuth`, `BearerAuth` and `ConnectionAuth`, then `mcpChallenge`, the cleanup gate (`CleanupOnlyGate`, with the same allow-list as the `/api` chain), `RequireRole(admin, staff, user)`, `RequireMFA`, `ActorLimit`, `Provenance`, and `BuildViewer`, and then the transport. (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_OffIs404ForEveryCredential)
5. The origin guard runs before the switch and before any authenticator. A request with an `Origin` header must carry exactly one, and it must equal the origin of `BASE_URL` (scheme, host and port, compared in lower case with the default port filled in). Anything else, `null` included, answers `403 origin_not_allowed`. A request with no `Origin` header passes unless its method is not GET, HEAD or OPTIONS and it carries a `Sec-Fetch-Site` header whose value is not `same-origin` or `none`; that is refused with the same `403 origin_not_allowed`. Every MCP message is a POST, so that second check applies to every message. A POST that carries neither header passes, which is what a client that is not a browser sends. (spec: DESIGN.md, section "MCP Interface") (src: backend/internal/server/origin_guard.go#originGuard.refuses) (src: backend/internal/server/origin_guard.go#originGuard.wrap) (src: backend/internal/server/mcp_origin.go#originPolicy.allows) (src: backend/internal/server/mcp_origin.go#canonicalOrigin) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_ForeignOriginRefused) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication)
6. The origin check covers the SSE routes as well. A `POST /mcp/message` from a foreign origin is refused, and so is an SSE `GET` that carries an `Origin`. (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_SSEIsChecked) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_SSEMessageCheckedWhereNothingElseStopsIt)
7. When `BASE_URL` has no usable origin, every request that carries an `Origin` is refused. (src: backend/internal/server/origin_guard.go#newOriginGuard) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_NoBaseURLFailsClosed)
8. The `mcp_enabled` setting is read on each MCP request, after the origin guard and before authentication. While it is off, every MCP route answers `404 not_found` with the text "MCP is turned off on this help desk", whatever the credential. A setting that cannot be read answers `500 internal_error`. Turning it off revokes nothing. A missing row means on. (src: backend/internal/server/server.go#Server.mcpEnabled) (src: backend/internal/domain/admin/service.go#Service.MCPEnabled) (test: backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_OffIs404ForEveryCredential) (test: backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_AnUnreadableSwitchIs500) (test: backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_OffRevokesNothing)
9. The authenticators accept a session cookie, an API key, an OAuth client token and a connection token, and nothing else. An anonymous request answers `401 unauthorized`, and so does a request whose session cookie holds no user (the state `GET /api/v1/auth/oidc/login` and a passkey sign-in's challenge leave): `SessionAuth` lets it through as no session, so it is not an actor with no role and a `403`. (src: backend/internal/middleware/auth.go#SessionAuth) (spec: DESIGN.md, section "Authentication Methods") When connections are on and `BASE_URL` gives an issuer, that `401` also carries a `Bearer` `WWW-Authenticate` challenge (`mcpChallenge`). (src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge) (src: backend/internal/middleware/auth.go#RequireRole) (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller)
10. `RequireRole(admin, staff, user)` admits every signed-in role, including a requester. Authorization is decided by the tools, which ask the capability table and the doors. (src: backend/internal/server/server.go#Server.ProtectMCP) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
11. A request whose credential is a session that still owes its second factor is refused `403 mfa_required`. A session that owes a password change is refused `403 password_change_required` by the same check, first. The MCP chain applies `RequireMFA` after the authenticators. Before `RequireMFA`, the cleanup gate refuses a restricted session (one that passed its second step but has not proved a second factor the account holds now, see [[mfa-totp]]) with `403 mfa_cleanup_required`: no `/mcp` path is on the gate's allow-list. A machine credential is never restricted. (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (test: backend/internal/server/protect_mcp_streamable_test.go#TestMCPStreamable_MFAPendingSessionRefused) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession)
12. A POST body is capped at 1 MiB (`MaxRequestBody`, 1,048,576 bytes). A declared length over the cap is refused without reading the body. A body that is over the cap once read is refused. Either answers `413 request_too_large`, with the connection closed. The cap is applied in the handler, after the authenticators, so an anonymous caller is refused before any body is read. (src: backend/internal/mcp/server.go#MaxRequestBody) (src: backend/internal/mcp/server.go#limitBody) (test: backend/internal/mcp/body_limit_test.go#TestHandler_OversizeBodyIs413WithJSONEnvelope) (test: backend/internal/mcp/body_limit_test.go#TestHandler_DeclaredLengthOverLimitIsRefusedUnread) (test: backend/internal/server/protect_mcp_limits_test.go#TestMCPBodyLimit)
13. A body that cannot be read answers `400 bad_request`, "the request body could not be read". (src: backend/internal/mcp/server.go#limitBody) (test: backend/internal/mcp/body_limit_test.go#TestHandler_UnreadableBodyIs400WithJSONEnvelope)
14. An SSE stream records the owner that opened it: the user id, the API key id, the OAuth client id, whether the caller was a machine credential, and the connection grant id. A `POST /mcp/message` for that `sessionId` is processed only when its own actor has the same owner. Any other caller, an unknown id, and a closed stream all answer `403 forbidden`, "session not available to this caller", and the body is not read. (src: backend/internal/mcp/server.go#sseSessionIDs.ownedBy) (src: backend/internal/mcp/server.go#ownerOf) (src: backend/internal/mcp/server.go#sseSessionIDs.generate) (test: backend/internal/server/protect_mcp_limits_test.go#TestMCPSSE_SessionBoundToActor) (test: backend/internal/mcp/session_owner_test.go#TestOwnerOf)
15. An owner may hold five SSE streams open at once (`MaxSSEStreamsPerActor`). The count is kept per process. A sixth open answers `429 too_many_streams`, and the slot is given back when the stream ends, whether or not a session id was issued. An idle stream is not cut by the server's 30-second write timeout; instead each write to the stream has its own 30-second deadline, so a client that stops reading loses the stream. (src: backend/internal/mcp/server.go#MaxSSEStreamsPerActor) (src: backend/internal/mcp/server.go#sseSessionIDs.reserve) (src: backend/internal/mcp/server.go#sseSessionIDs.serveStream) (test: backend/internal/server/protect_mcp_streams_test.go#TestMCPSSE_SixthStreamIs429) (test: backend/internal/server/protect_mcp_streams_test.go#TestMCPSSE_ClosedStreamFreesASlot)
16. Every tool is registered behind `scoped`. `scoped` runs the checks in this order: an actor is present; a machine credential holds the tool's scope; the arguments are an object; every argument is declared. A failed check is a tool error, not an HTTP error. (src: backend/internal/mcp/server.go#scoped) (src: backend/internal/mcp/server.go#checked) (src: backend/internal/mcp/server.go#unknownArgument) (test: backend/internal/server/protect_mcp_scope_test.go#TestMCP_RestrictedKeyIsRefusedOverTheRealTransport) (test: backend/internal/mcp/envelope_test.go#TestEveryToolRefusesUnknownArguments) (test: backend/internal/mcp/envelope_test.go#TestEveryToolRefusesArgumentsThatAreNotAnObject)
17. The undeclared argument reported is the first in sorted order. The name is quoted and cut to 64 characters. (src: backend/internal/mcp/server.go#unknownArgument) (src: backend/internal/mcp/server.go#cut)
18. A session is not scoped. A machine credential must hold the tool's scope, and `tickets:write` covers `tickets:read` on the same resource. (src: backend/internal/domain/auth/scope.go#Allows) (src: backend/internal/domain/capability/tools.go#ToolScopes) (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller)
19. Every tool is listed only to a caller whose persona can reach its capability and, for a machine credential, who holds its scope. The list filter runs on `tools/list` only. A call to an unlisted tool is still refused by the tool. (src: backend/internal/mcp/envelope.go#Server.toolFilter) (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_ACallToAFilteredOutToolIsRefused) (test: backend/internal/mcp/envelope_test.go#TestToolsList_ACallToAToolNotListedIsStillRefused)
20. A requester is listed nine tools. A machine credential that holds only `tickets:read` is listed the six read tools. Staff and administrators are listed all eleven. Anyone who is not a requester, staff or administrator is listed none. (src: backend/internal/mcp/envelope.go#Server.toolFilter) (src: backend/internal/domain/capability/tools.go#ToolCaps) (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller)
21. `ToolCaps` names one capability for each tool, and `ToolScopes` names one scope for each tool. A test holds the two maps and the registered tools to each other. (src: backend/internal/domain/capability/tools.go#ToolCaps) (src: backend/internal/domain/capability/tools.go#ToolScopes) (test: backend/internal/mcp/envelope_test.go#TestToolCaps_EveryRegisteredToolHasARowAndViceVersa)
22. Each tool's description says who may call it, in a sentence that starts "Who may call it:". The five tools that write also say who is mailed. The annotations are read-only for the six read tools; `create_ticket`, `add_reply` and `create_follow_up` are open-world, because they send mail; `update_ticket_status` is destructive. (src: backend/internal/mcp/envelope.go#toolHints) (test: backend/internal/mcp/envelope_test.go#TestToolAnnotations) (test: backend/internal/mcp/envelope_test.go#TestToolDescriptions_NameWhoMayCall)
23. A tool's schema forbids any argument it does not declare (`additionalProperties` false), and the server refuses an undeclared argument as well, because a client need not validate. (src: backend/internal/mcp/server.go#newTool) (test: backend/internal/mcp/envelope_test.go#TestEveryToolSchemaForbidsAdditionalProperties)
24. A wrong JSON type for a declared argument is refused with "invalid <name>" and is not read as absent. A JSON null is read as not given, except for `reporter_email`, `custom_fields`, `format` and the two ids of `assign_ticket`, where it is refused. (src: backend/internal/mcp/server.go#optionalBool) (src: backend/internal/mcp/server.go#optionalID) (test: backend/internal/mcp/arg_types_test.go#TestArguments_WrongTypeIsRefusedNotIgnored) (test: backend/internal/mcp/arg_types_test.go#TestArguments_NullAndRightTypeStillWork)
25. A ticket reference (`id` or `ticket_id`) longer than 64 characters is refused before any lookup and is not echoed. (src: backend/internal/mcp/server.go#identifierShape) (src: backend/internal/mcp/server.go#maxIdentifier) (src: backend/internal/mcp/server.go#Server.resolveTicket) (test: backend/internal/mcp/arg_types_test.go#TestResolveTicket_RefusesALongIdentifierWithoutEchoingIt)
26. The `list_tickets` page size is 20 by default and 100 at most, on MCP. The REST list uses 100 and 200. (src: backend/internal/server/handler_tickets.go#pageLimitsFor) (src: backend/internal/server/handler_tickets.go#mcpPageDefault) (src: backend/internal/server/handler_tickets.go#pageValues) (test: backend/internal/server/mcp_envelope_test.go#TestListPaging_SurfaceMaxima)
27. A tool acts as the caller. The actor is copied from the request onto the call's context, with the viewer `ProtectMCP` built for the request and the door set to `mcp`, and the audit provenance set to `mcp`. A tool never builds its own viewer. (src: backend/internal/mcp/server.go#requestActor) (src: backend/internal/server/server.go#Server.ProtectMCP) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
28. Ticket text in a tool's answer is wrapped as `{"untrusted_text": ...}` where it stands, except under a structural key whose value the server wrote or can check. A structural key is one of `id`, every key ending `_id` (when the value is a UUID in its 36-character form), every key ending `_at` (when the value parses as RFC 3339 with `time.RFC3339Nano`, so fractional seconds pass), or one of the 18 keys in `valueRules`. An array's elements are judged under the array's own key. The 18 keys are `tracking_number`, `priority`, `link_type`, `kind`, `level`, `scope_type`, `field_type`, `body_format`, `description_format`, `source_channel`, `mime_type`, `detected_mime`, `sha256`, `reputation_url`, `outcome`, `color`, `reason` and `field`. Under each of these keys a string is left unwrapped only when it passes that key's own rule, and any other value is wrapped. The rules, each a fixed set or a pattern: `tracking_number` matches `^[A-Z0-9]{1,8}-[0-9]{4}-[0-9]{6,}$`; `priority` is `critical`, `high`, `medium` or `low`; `link_type` is `related_to`, `parent_child`, `caused_by` or `duplicate_of`; `kind` is `system` or `custom`; `level` and `scope_type` are `category`, `type` or `item`; `field_type` is `text`, `textarea`, `number` or `select`; `body_format` and `description_format` are `plain` or `markdown`; `source_channel` is `web`, `api`, `mcp`, `guest` or `phone`; `mime_type` and `detected_mime` match a lower-case RFC 6838 type and subtype pattern (`^[a-z0-9][a-z0-9!#$&^_.+-]{0,126}/[a-z0-9][a-z0-9!#$&^_.+-]{0,126}$`); `sha256` matches `^[a-f0-9]{64}$`; `reputation_url` matches `^https://[^\s"<>]+$`; `outcome` is `met` or `breached`; `color` is `green`, `amber`, `red` or a hex colour (`#` and 3 to 8 hex digits); `reason` is one of the ten warning reasons (`not_offered`, `invalid_field_id`, `duplicate_field_id`, `not_on_ticket`, `inactive`, `retired_option`, `not_an_option`, `not_a_number`, `too_long`, `not_saved`); `field` is `priority`, `type_id`, `item_id`, `custom_fields` or `notify_customer`. (src: backend/internal/mcp/untrusted.go#ruleFor) (src: backend/internal/mcp/untrusted.go#valueRules) (src: backend/internal/mcp/untrusted.go#wrapUntrusted) (src: backend/internal/mcp/server.go#answer) (test: backend/internal/server/mcp_untrusted_test.go#TestMCPResultKeys_EveryStringIsWrappedOrStructural)
29. Object keys are never wrapped. An empty string is wrapped, so that a key has one type. Inside a wrapper the tag characters (U+E0000 to U+E007F) are left out and a text-direction control is spelt out as `[U+202E]`; the joiners stay. A variation selector stays only as the single one directly after a character of a kind it can modify, and any other is left out: U+E0100 to U+E011F after a Han character; the Mongolian selectors after a Mongolian one; U+FE0E and U+FE0F after a keycap base or a symbol; U+FE00 to U+FE02 after Han, Egyptian, Myanmar, Phags-pa and Manichaean characters, maths symbols, script capitals, curly quotes, some CJK and fullwidth punctuation and the digit 0; U+FE03 to U+FE06 after Egyptian hieroglyphs. The rule goes by kind of character, not by Unicode's lists of sequences, so a selector nothing draws can still follow some characters. (src: backend/internal/mcp/untrusted.go#wrapUntrusted)
30. A tool error is a plain sentence the server wrote and is not wrapped. (src: backend/internal/mcp/server.go#errResult) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
31. Every tool call writes one INFO line, "mcp tool", with the tool name, the actor id, the viewer kind (`anonymous`, `requester`, and the staff and admin kinds), the credential (`session`, `api_key`, `oauth_client` or `oauth_token`), the credential id, the ticket identifier argument when it is a string (cut to 64 characters), the outcome (`ok`, `refused` or `error`) and the duration in milliseconds. No other argument and no result text is logged. (src: backend/internal/mcp/server.go#logCall) (src: backend/internal/mcp/server.go#ticketArgument) (src: backend/internal/domain/viewer/viewer.go#CredentialKind) (test: backend/internal/server/mcp_call_log_test.go#TestMCPToolCalls_AreLoggedWithTheCredentialTheyCameIn)
32. A machine credential's MCP calls draw on the account's machine budget, and a session's on its session budget. Every MCP message is a POST, so every JSON-RPC message counts, reads included. GET (the stream open) does not. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/middleware/actorlimit.go#actorBucket) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_RefusesThe301stWriteInAMinute) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_ReadsAreNeverCounted)
33. A creation that names another person with `reporter_email` is also limited to 40 an hour per staff member, separately from the account budget. (src: backend/internal/server/handler_tickets.go#onBehalfMailPerHour) (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (test: backend/internal/server/handler_create_on_behalf_limit_test.go#TestCreateTicket_OnBehalf_BudgetIsPerStaffMember)
34. Nothing in MCP accepts a file. `list_attachments` returns metadata only, and no tool reads a file body or starts a reputation lookup. (spec: DESIGN.md, section "MCP Interface") (src: backend/internal/mcp/server.go#Server.handleListAttachments)
35. `add_reply` with `internal` true asks the capability table (`TicketReplyInternal`) before the ticket is looked up. A caller without it (a requester) gets the tool error "only staff can post internal notes" for any `ticket_id`, one that exists or not, and the ticket is not read. The order is `internal` (parsed), the capability check, then the text format, the body and the ticket lookup. So a malformed `format` or `body` with `internal` true from a requester gets the capability refusal, not the argument error. The reply door asks the capability again. (src: backend/internal/mcp/server.go#Server.handleAddReply) (src: backend/internal/domain/capability/twins.go#Twins) (test: backend/internal/mcp/authz_test.go#TestAddReply_InternalNoteAsksTheCapabilityBeforeTheTicket)

36. MCP has no copy-recipient argument. `create_ticket` takes no copies, so a ticket it files has no copy recipients, and `list_tickets` takes no `relation` argument. The REST refusals of `relation=all` and `relation=cc` (`403 session_required`) therefore do not arise over MCP; they are in [[copy-recipients]]. A copy reaches `get_ticket`, `list_attachments` and `add_reply` through the same access check as REST: `Server.resolveTicket` asks `Service.Access` and takes the viewer the ticket is reached by, which for a copy is its copy view. (src: backend/internal/mcp/server.go#Server.handleCreateTicket) (src: backend/internal/mcp/server.go#Server.handleListTickets) (src: backend/internal/mcp/server.go#Server.resolveTicket) (test: backend/internal/server/ticket_cc_access_test.go#TestMCP_StaffCopyGetsTheCopyView)
37. `update_ticket_status` goes through `Service.UpdateStatus`, which asks the resolve gate (#603) before its transaction when the target is Resolved or Closed and the ticket is not already finished. While an active field whose place on the ticket's classification is `required_to_resolve` holds no value, the call is a tool error whose words are the field rules' own: `custom field "<name>" is required to resolve this ticket`, or `custom fields are required to resolve this ticket: "<a>", "<b>"` for several, in the order the form lists them. Nothing changes and nothing is announced. The tool maps the refusal as it maps any custom field validation error (`storeErr`). The same gate holds REST `PATCH /tickets/{id}`, `POST /tickets/{id}/resolve` and an administrator's close; see [[custom-fields]] for the rule itself. (src: backend/internal/mcp/server.go#Server.handleUpdateTicketStatus) (src: backend/internal/mcp/server.go#storeErr) (src: backend/internal/domain/ticket/service.go#Service.gateResolve) (src: backend/internal/domain/customfield/service.go#Service.CheckToResolve) (spec: DESIGN.md, section "Who sees a field") (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_MCP)
38. `create_ticket` and `add_reply` take an optional `idempotency_key`: 1 to 128 visible ASCII characters (0x21 to 0x7E). A value that is not a string is refused as any wrong-typed argument is, and a string of another shape is a tool error with REST's words, `Idempotency-Key must be 1 to 128 visible ASCII characters`; for `add_reply` the shape is checked before the ticket is looked up. A JSON null or an absent argument is no key. The key is scoped to the account the call acts as and to the tool (`mcp.create_ticket` or `mcp.add_reply`), so REST and MCP never share a key. The request hash covers every other argument as it was sent, and, for a reply, the ticket's id (the `ticket_id` argument itself is left out of the hash, since an id and a tracking number name one ticket). The same key with the same hash, for at least 24 hours (`ticket.IdempotencyKeyTTL`: the hourly sweep deletes older keys, and until it runs an older key still replays), returns what the first call made, as it is now and shaped for the caller, with `"replayed": true` among the members of the answer, and writes, announces and mails nothing and spends no on-behalf or copy unit. The same key with other arguments is the tool error `this Idempotency-Key was already used for a different request`. An answer that is not a replay has no `replayed` member. (src: backend/internal/mcp/server.go#idempotencyKeyArg) (src: backend/internal/mcp/server.go#replayedAnswer) (src: backend/internal/mcp/server.go#Server.handleCreateTicket) (src: backend/internal/mcp/server.go#Server.handleAddReply) (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/domain/ticket/idempotency.go#ValidIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (test: backend/internal/server/mcp_idempotency_test.go#TestCreateTicketTool_IdempotencyKeyReplays) (test: backend/internal/server/mcp_idempotency_test.go#TestAddReplyTool_IdempotencyKeyReplaysAndReusedIsRefused)
39. A signed-in requester's own reply through `add_reply` is charged the ticket's hourly budget (`requester-reply`, 20 an hour per ticket, #558) in the reply door, after the shape, the body rules and the identity checks and before anything is stored; staff and copies are not charged it (a copy has its own budget). Over it the tool answers the tool error `too many attempts; please wait and try again` (REST answers `429 rate_limited` with `Retry-After`), and the reply is not stored. A replay of an `idempotency_key` call spends none of it. (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (test: backend/internal/server/requester_reply_refusal_test.go#TestRequesterReply_TheRefusalCarriesWordsForMCP)
40. `get_ticket` (its `custom_fields` member) and `list_ticket_fields` never show a staff-only field, its name, its id or a value on it to a requester or a copy, whether the field is attached, detached or deactivated; staff and administrators see them, with `staff_only: true` on a staff-only field. (src: backend/internal/domain/customfield/viewer_rules.go#Readable) (src: backend/internal/domain/customfield/viewer_rules.go#Service.ValuesFor) (spec: DESIGN.md, section "MCP Interface") (spec: DESIGN.md, section "Who sees a field")

## Edge cases

1. While `mcp_enabled` is off, every credential, including a connection token, gets `404 not_found`. (test: backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_OffIs404ForEveryCredential)
2. A tool that the caller's persona does not reach is absent from `tools/list` and still refused when called. (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_ACallToAFilteredOutToolIsRefused)
3. A requester calling `assign_ticket` or `update_ticket_status` is refused. (test: backend/internal/mcp/authz_test.go#TestAssignAndStatus_RefuseARequester)
4. A key with `tickets:read` calling `create_ticket` gets the tool error "this credential does not carry the tickets:write scope" with HTTP 200. (test: backend/internal/server/protect_mcp_scope_test.go#TestMCP_RestrictedKeyIsRefusedOverTheRealTransport)
5. An anonymous `tools/list` answers `401`. (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller)
6. A requester's `list_tickets` returns only their own tickets and accepts no queue. (test: backend/internal/server/mcp_list_scope_test.go#TestMCP_ListTickets_RequesterHasNoQueues)
7. A staff key with `tickets:write` lists eleven tools. A staff key with `tickets:read` lists the six read tools. A key with `users:read` only lists none. (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller)
8. A key with the wildcard scope, or with a malformed scope, lists none. (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller)
9. A message to an SSE stream opened by another key is refused with `403` before the body is read. (test: backend/internal/server/protect_mcp_limits_test.go#TestMCPSSE_SessionBoundToActor)
10. A `POST /mcp` request above 1 MiB is refused with `413`. (test: backend/internal/server/protect_mcp_limits_test.go#TestMCPBodyLimit)
11. The 301st write by one account in a minute is refused with `429 rate_limited`. (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_RefusesThe301stWriteInAMinute)
12. A tool that panics answers the tool error "internal error", and the call writes one log line with outcome `error`; the log carries the panic value and the stack (src: backend/internal/mcp/server.go#scoped). (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_APanickingToolLeavesALineAndAnswersInternalError) (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_APanickingToolOverBothTransportsLeavesTheServerServing)
13. A failure from below a tool answers "<op> failed" and marks the call as an error in its log line. A COMMIT whose outcome is unknown answers "<op>: the change may have been saved; check before trying again", marked as an error too. (src: backend/internal/mcp/server.go#storeErr) (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_OutcomeSeparatesAFaultFromARefusal)
14. A request whose `Origin` names another site is refused before its credential is read, so a wrong key and a valid one get the same `403`. (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication)
15. `GET /mcp` answers `405`, and an unknown path under `/mcp/` answers `404`. (test: backend/internal/mcp/transport_test.go#TestHandler_RoutesBothTransports)

## Flows

A tool call over Streamable HTTP, in the order the code runs.

```mermaid
sequenceDiagram
    participant A as Assistant
    participant P as ProtectMCP chain
    participant T as Streamable handler
    participant S as scoped and checked
    participant D as Door (ticket service)
    A->>P: POST /mcp, JSON-RPC tools/call
    P->>P: origin guard, mcp_enabled, authenticators
    P->>P: cleanup gate, RequireRole, RequireMFA, ActorLimit, Provenance, BuildViewer
    P->>T: request with actor and viewer on the context
    T->>T: limitBody (1 MiB)
    T->>S: tool handler, wrapped
    S->>S: actor present, machine scope held, arguments object, all declared
    S->>D: the door the tool calls, with the caller's viewer
    D-->>S: result or error
    S->>S: answer: wrap untrusted text, or errResult
    S->>S: logCall: one "mcp tool" INFO line, in the deferred call of scoped
    S-->>T: CallToolResult
    T-->>A: 200 application/json
```

Caption: the order of one call. The request chain is the one `ProtectMCP` builds. The checks in `checked` run before the handler. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/mcp/server.go#Server.Handler) (src: backend/internal/mcp/server.go#checked) (src: backend/internal/mcp/server.go#logCall)

The chain in front of the transport. Each box is one layer, and a refusal at any layer stops the request there.

```mermaid
flowchart TD
    R[Request to /mcp or /mcp/sse or /mcp/message] --> O{Origin and Sec-Fetch-Site ok?}
    O -->|no| X1[403 origin_not_allowed]
    O -->|yes| M{mcp_enabled on?}
    M -->|off| X2[404 not_found]
    M -->|unreadable| X3[500 internal_error]
    M -->|on| A[SessionAuth, APIKeyAuth, BearerAuth, ConnectionAuth]
    A --> G{Cleanup gate: restricted session?}
    G -->|yes| X8[403 mfa_cleanup_required]
    G -->|no| R2{RequireRole admin, staff, user}
    R2 -->|no actor| X4[401 unauthorized]
    R2 -->|role not admitted| X5[403 forbidden]
    R2 -->|yes| F{RequireMFA}
    F -->|no| X6[403 mfa_required]
    F -->|yes| L{ActorLimit budget}
    L -->|spent| X7[429 rate_limited]
    L -->|left| H[Transport: body cap, stream owner, tool]
```

Caption: the layers in front of the transport, in the order `ProtectMCP` runs them. The cleanup gate lets a request with no actor through, so the `401` comes from `RequireRole` (with the challenge `mcpChallenge` adds). The rate limit runs after the second factor. The body cap and the stream owner check run inside the transport. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/origin_guard.go#originGuard.wrap) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/middleware/actorlimit.go#ActorLimit)

## Interfaces

### REST

Not applicable as a REST surface. The routes are `/mcp`, `/mcp/` (Streamable HTTP, POST), `/mcp/sse` (GET, opens a stream), `/mcp/message` (POST, sends to a stream). Their OpenAPI operations are not in docs/api/openapi.yaml. The shared error envelope is in backend/internal/apierr/apierr.go.

### MCP tools

Every tool is in the capability table under the capability named. "Requester" means a signed-in requester (a user-role account, its session or its connection token). "Scope" means the object check the tool makes for a staff member, who sees only what their groups cover while ticket scope enforcement is on. Each tool takes the scope named. The REST twin column is the `captest.Twins` table, one row per tool (src: backend/internal/domain/capability/twins.go#Twins).

| Tool | Capability | REST twin (`captest.Twins`) | Who may call it | Scope a key needs | Arguments |
|---|---|---|---|---|---|
| `get_ticket` | `TicketRead` | `GET /api/v1/tickets/{id}` (with its replies, links and custom-fields routes) | Requester (own tickets), staff (in scope), administrator | `tickets:read` | `id` (required; UUID or tracking number), `include_replies` (boolean, default true) |
| `list_tickets` | `ListOwn` | `GET /api/v1/tickets` (default scope `visible` over MCP, `mine` over REST) | Requester (own tickets only, no queues), staff (in scope), administrator | `tickets:read` | Many filters: `assignee_user_id`, `assignee_group_id`, `status_id`, `status_ids` (up to 20), `include_closed`, `awaiting_reply` (staff only), `priority` (one or up to 20), `category_id`, `type_id`, `item_id`, `reporter_id`, `requester` (needs `requester_search:read` for a key), `created_after`, `created_before`, `updated_after`, `updated_before`, `source_channel` (up to 20), `scope`, `held_by`, `sla`, `sort`, `order`, `q`, `search_replies`, `include_description`, `limit` (1 to 100, default 20), `offset` |
| `list_attachments` | `TicketAttachmentsRead` | `GET /api/v1/tickets/{id}/attachments` | Requester (own), staff (in scope), administrator | `tickets:read` | `ticket_id` (required). Metadata only. |
| `list_categories` | `CatalogueCategories` | `GET /api/v1/categories`, `GET /api/v1/categories/{id}/types`, `GET /api/v1/categories/{id}/types/{typeId}/items` | Requester, staff, administrator. Types and items are shown per the viewer's levels. | `tickets:read` | `include_inactive` (boolean; honoured for staff and administrators only) |
| `list_statuses` | `StatusesCounts` | `GET /api/v1/statuses` | Requester (counts for their own tickets), staff, administrator | `tickets:read` | None |
| `list_ticket_fields` | `FieldsForm` | `GET /api/v1/tickets/fields` | Requester, staff, administrator | `tickets:read` | `category_id` (required), `type_id`, `item_id` |
| `create_ticket` | `TicketCreate` | `POST /api/v1/tickets` | Requester (for themselves), staff and administrator (also for another reporter) | `tickets:write` | `subject` (required), `description` (required), `format` (`plain` or `markdown`), `category_id` (required), `type_id`, `item_id`, `priority`, `reporter_user_id` (staff only), `reporter_email` (staff only; needs `guest_name`), `guest_name`, `guest_phone`, `custom_fields` (object of field id to string), `idempotency_key` (optional; rule 38) |
| `add_reply` | `TicketReplyPublic` | `POST /api/v1/tickets/{id}/replies` | Requester (public replies on own visible tickets), staff (in scope, may post internal notes), administrator | `tickets:write` | `ticket_id` (required), `body` (required), `format` (`plain` or `markdown`), `internal` (boolean; staff only), `idempotency_key` (optional; rule 38) |
| `create_follow_up` | `TicketFollowUp` | `POST /api/v1/tickets/{id}/follow-up` | Requester (their own closed ticket, once), staff (in scope), administrator | `tickets:write` | `ticket_id` (required; must be Closed) |
| `assign_ticket` | `TicketAssign` | `PATCH /api/v1/tickets/{id}` (assignee) | Staff (in scope), administrator. Refused to a requester. | `tickets:write` | `ticket_id` (required), `assignee_user_id`, `assignee_group_id`, `clear_assignee` (boolean) |
| `update_ticket_status` | `TicketStatus` | `PATCH /api/v1/tickets/{id}` (status), `POST /api/v1/tickets/{id}/resolve`, `/close`, `/reopen` | Staff (in scope), administrator. Refused to a requester. A move into Resolved or Closed is held back while a field the ticket's place requires to resolve is empty (rule 37). | `tickets:write` | `ticket_id` (required), `status_id` (required) |

Counted from the tool list the code registers (`Server.registerTools`) and from the capability table. Requester list: nine tools, every tool but `assign_ticket` and `update_ticket_status`. Staff and administrator list: eleven. A read-only key: the six tools with `tickets:read` (`get_ticket`, `list_tickets`, `list_attachments`, `list_categories`, `list_statuses`, `list_ticket_fields`). (src: backend/internal/mcp/server.go#Server.registerTools) (src: backend/internal/domain/capability/tools.go#ToolCaps) (src: backend/internal/domain/capability/tools.go#ToolScopes) (src: backend/internal/domain/capability/table.go#buildTable) (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller)

Tool annotations, from `toolHints`: the six read tools are `readOnlyHint` and `idempotentHint`. `create_ticket`, `add_reply` and `create_follow_up` are `openWorldHint` (they send mail). `assign_ticket` and `update_ticket_status` are neither idempotent nor open-world: a repeat writes a second history row or audit entry. `update_ticket_status` is `destructiveHint`. `create_ticket` and `add_reply` take an optional `idempotency_key` that makes a retry safe (the same key and arguments return what the first call made, with `"replayed": true`); they are still not `idempotentHint`, because without a key a repeat files or sends again. (src: backend/internal/mcp/envelope.go#toolHints)

The initialize answer returns instructions that say the write tools change real tickets and mail people. (test: backend/internal/mcp/envelope_test.go#TestInitialize_HasInstructions)

### UI

- `frontend/src/pages/admin/settings/sections/MCPSection.tsx`: the administrator's switch for `mcp_enabled` under Authentication settings (`frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx`).

## Configuration

- [[settings-keys#mcp_enabled]]: boolean, on when absent. Session only. While it is off, `/mcp` answers 404 and nothing else changes.
- [[env-vars#BASE_URL]]: the one origin the origin guard accepts for MCP and for `/api/`.
- [[env-vars#ACTOR_RATE_LIMIT_PER_MINUTE]]: the write budget per account and per kind of credential, 300 a minute by default. `0` turns it off. (src: backend/internal/config/config.go#Config)

## Events and audit

Each tool call that writes is audited through the door it calls, with the provenance set to `mcp` and the credential kind and id, so the audit trail names the MCP door. The provenance is set on the request context by `ProtectMCP` and copied by `requestActor`. The list of audit actions is in [[audit]]. The per-call line is in the log, not in the audit table (see rule 31). (src: backend/internal/mcp/server.go#requestActor) (spec: DESIGN.md, section "MCP hardening (1.3.0)")

## Security notes

- The origin check stops a web page on another site from using a visitor's browser to reach `/mcp`. It checks `Origin`, and for an unsafe method it also checks `Sec-Fetch-Site` when no `Origin` is sent. It runs before authentication, so a refusal says nothing about the credential. (src: backend/internal/server/origin_guard.go#originGuard.wrap) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication)
- The SSE message route is bound to the stream's owner. A stream id is not enough to post to it. (src: backend/internal/mcp/server.go#sseSessionIDs.ownedBy)
- The body cap, the stream cap and the per-account budget bound what one caller can make the server hold. (src: backend/internal/mcp/server.go#MaxRequestBody) (src: backend/internal/mcp/server.go#MaxSSEStreamsPerActor) (src: backend/internal/middleware/actorlimit.go#ActorLimit)
- The untrusted-text marking is a marker, not a boundary. A model may still follow text it is told is data. What holds is that a tool can do no more than its credential. (src: backend/internal/mcp/untrusted.go#untrustedKey) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
- The tools call the same doors as REST, so a rule kept in a door applies to both surfaces. (spec: DESIGN.md, section "MCP hardening (1.3.0)") (src: backend/internal/server/server.go#Server.ProtectMCP)
- MCP has no scope of its own. A credential that may call the tools is held to the `tickets` scopes. An operator who wants no assistants turns `mcp_enabled` off. (spec: DESIGN.md, section "Credential Scopes") (spec: DESIGN.md, section "MCP hardening (1.3.0)")

## Tests that pin it

- backend/internal/server/mcp_envelope_test.go: `TestToolsList_PerCaller` (the nine, eleven and six lists, the wildcard and malformed scopes, and the anonymous 401), `TestToolsList_ACallToAFilteredOutToolIsRefused`, `TestListPaging_SurfaceMaxima`, `TestInitialize_OverTheTransportHasInstructions`.
- backend/internal/mcp/envelope_test.go: `TestToolCaps_EveryRegisteredToolHasARowAndViceVersa`, `TestToolAnnotations`, `TestEveryToolSchemaForbidsAdditionalProperties`, `TestEveryToolRefusesUnknownArguments`, `TestEveryToolRefusesArgumentsThatAreNotAnObject`, `TestToolDescriptions_NameWhoMayCall`, `TestInitialize_HasInstructions`.
- backend/internal/mcp/transport_test.go: `TestHandler_RoutesBothTransports`, `TestHandler_DeleteMCPEndsNoSession`.
- backend/internal/mcp/body_limit_test.go: `TestHandler_OversizeBodyIs413WithJSONEnvelope`, `TestHandler_DeclaredLengthOverLimitIsRefusedUnread`, `TestHandler_BodyAtTheLimitIsStillProcessed`, `TestHandler_UnreadableBodyIs400WithJSONEnvelope`.
- backend/internal/mcp/session_owner_test.go: `TestOwnerOf`.
- backend/internal/mcp/authz_test.go: `TestAssignAndStatus_RefuseARequester`, `TestCreateTicket_IsNotGatedOnRole`, `TestAddReply_InternalNoteAsksTheCapabilityBeforeTheTicket`.
- backend/internal/server/protect_mcp_limits_test.go: `TestMCPBodyLimit`, `TestMCPSSE_SessionBoundToActor`.
- backend/internal/server/protect_mcp_origin_test.go: `TestMCPOrigin_ForeignOriginRefused`, `TestMCPOrigin_RefusalComesBeforeAuthentication`, `TestMCPOrigin_SSEIsChecked`, `TestMCPOrigin_SSEMessageCheckedWhereNothingElseStopsIt`, `TestMCPOrigin_NoBaseURLFailsClosed`.
- backend/internal/server/protect_mcp_switch_test.go: `TestProtectMCP_OffIs404ForEveryCredential`, `TestProtectMCP_AnUnreadableSwitchIs500`, `TestProtectMCP_OffRevokesNothing`.
- backend/internal/server/protect_mcp_scope_test.go: `TestMCP_RestrictedKeyIsRefusedOverTheRealTransport`.
- backend/internal/server/protect_mcp_streamable_test.go: `TestMCPStreamable_MFAPendingSessionRefused`, `TestMCPStreamable_ReportingUserCanFileButNotAssign`, `TestMCPStreamable_NoCrossSiteSurface`.
- backend/internal/server/protect_mcp_streams_test.go: `TestMCPSSE_SixthStreamIs429`, `TestMCPSSE_ConcurrentOpensDoNotExceedTheCap`, `TestMCPSSE_ClosedStreamFreesASlot`, `TestMCPSSE_CapIsPerCredential`.
- backend/internal/server/mcp_call_log_test.go: `TestMCPToolCalls_AreLoggedWithTheCredentialTheyCameIn`.
- backend/internal/mcp/arg_types_test.go: `TestArguments_WrongTypeIsRefusedNotIgnored`, `TestArguments_NullAndRightTypeStillWork`, `TestResolveTicket_RefusesALongIdentifierWithoutEchoingIt`.
- backend/internal/server/mcp_untrusted_test.go: `TestMCPResultKeys_EveryStringIsWrappedOrStructural`.
- backend/internal/server/mcp_list_scope_test.go: `TestMCP_ListTickets_RequesterHasNoQueues`.
- backend/internal/server/mcp_origin_test.go: `TestOriginPolicy_Allows`.
- backend/internal/server/handler_create_on_behalf_limit_test.go: `TestCreateTicket_OnBehalf_TypedAddressIsCappedPerHour`, `TestCreateTicket_OnBehalf_BudgetIsPerStaffMember`.
- backend/internal/mcp/scoped_fault_test.go: `TestScoped_OutcomeSeparatesAFaultFromARefusal` (a failure below a tool and an unknown COMMIT, each marked as an error), `TestScoped_APanickingToolLeavesALineAndAnswersInternalError`, and `TestScoped_APanickingToolOverBothTransportsLeavesTheServerServing`.
- backend/internal/middleware/actorlimit_test.go: `TestActorLimit_RefusesThe301stWriteInAMinute`, `TestActorLimit_ReadsAreNeverCounted`, `TestActorLimit_TwoBucketsPerAccount`.

## Rebuild checklist

- [x] C1 Not applicable: no table of its own. Provenance columns and connection tables linked.
- [x] C2 Routes listed with method and path. No OpenAPI operations.
- [x] C3 Every tool listed with its REST twin in the door it calls. The tool table names each capability.
- [x] C4 Settings and environment variables linked: `mcp_enabled`, `BASE_URL`, `ACTOR_RATE_LIMIT_PER_MINUTE`.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Log line listed; audit provenance linked.
- [x] C7 UI section named by path.
- [x] C8 Pinning tests named.
- [x] C9 Related ADRs: [[adr-0020-mcp-mirrors-the-person]], [[adr-0021-mcp-connections-oauth-pkce]].
- [x] C10 Open questions flagged.
- [x] C11 Facts stated in this note. The counts nine, eleven and six were checked by `TestToolsList_PerCaller`.
- [ ] Feature-specific: rebuild the chain order, the origin rule, the switch, the eleven tools with their arguments and capabilities, the per-caller list, the scope check per tool, the body cap and the stream owner and cap, and the untrusted-text rule with its 18 keys. Pass: the tests in the list above.

## Open questions


None open.

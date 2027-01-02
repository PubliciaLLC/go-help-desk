---
title: MCP tools
type: note
area: api
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/mcp/server.go
  - backend/internal/mcp/envelope.go
  - backend/internal/domain/capability/tools.go
  - backend/internal/domain/capability/captest/twins.go
  - backend/internal/domain/capability/table.go
design_sections:
  - MCP Interface
  - Idempotency-Key (1.3.0)
migrations: []
openapi_tags: []
aliases: [tool catalogue, MCP tool list]
---
# MCP tools

The catalogue of the tools the MCP server registers, as a client author or a rebuilder needs
it: each tool's arguments, the scope a machine credential needs, which persona the capability
table lets call it, the REST route or routes that are its twin, and the differences between the
two that are declared on purpose. How the transport, the chain, the untrusted-text wrapping and
the per-call log work is in [[mcp-server]].

**Spec:** `DESIGN.md`, section "MCP Interface". This note maps the spec to the code and states
what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the eleven tools, their arguments (name, type, required, limits), scopes, persona cells,
annotations, REST twins and declared differences; who is listed which tools.

Out: the transports, the request chain, the body and stream caps, the untrusted-text rule and
the log line ([[mcp-server]]); the ticket rules behind each tool (the chapters linked from each
tool); MCP connection tokens ([[mcp-connections]]); the parity tests that compare a tool with its
twin ([[parity-matrix]]).

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Concepts

- **Tool**: one named operation, registered with an input schema that forbids undeclared arguments. (src: backend/internal/mcp/server.go#newTool)
- **Capability and cell**: the capability-table row a tool mirrors, and what each persona gets for it: `allowed`, `own` (the caller's own ticket), `in_scope` (what ticket visibility admits), `gated` (while a setting is on), `refused`, `no_such_door`. See [[capability-table]]. (src: backend/internal/domain/capability/capability.go#Cell)
- **Twin**: the REST route or routes that answer the same question. See [[glossary#Door]]. (src: backend/internal/domain/capability/twins.go#Twin)
- **Persona**: Anonymous, Guest, Requester, CC (a requester copied on one ticket), Staff, Admin. See [[glossary#Persona]].

## Data

Not applicable: the tools own no table; each calls the doors of the feature it mirrors.

## Rules

1. The server registers eleven tools: `get_ticket`, `list_attachments`, `create_ticket`, `add_reply`, `list_tickets`, `assign_ticket`, `update_ticket_status`, `create_follow_up`, `list_categories`, `list_ticket_fields` and `list_statuses`. A test holds the registered tools, `ToolCaps` and `ToolScopes` to each other, name for name. (src: backend/internal/mcp/server.go#Server.registerTools) (src: backend/internal/domain/capability/tools.go#ToolCaps) (test: backend/internal/mcp/envelope_test.go#TestToolCaps_EveryRegisteredToolHasARowAndViceVersa)
2. The tools declare 59 arguments in all; every schema sets `additionalProperties` false, and the server also refuses an undeclared argument itself. (src: backend/internal/mcp/server.go#newTool) (test: backend/internal/mcp/envelope_test.go#TestEveryToolSchemaForbidsAdditionalProperties) (test: backend/internal/mcp/envelope_test.go#TestEveryToolRefusesUnknownArguments)
3. The six read tools need `tickets:read` from a machine credential and the five write tools `tickets:write`; a session is not asked for a scope. (src: backend/internal/domain/capability/tools.go#ToolScopes) (spec: DESIGN.md, section "Credential Scopes")
4. `tools/list` lists nothing to a caller who is not a requester, staff member or administrator; to those it lists each tool whose capability the caller's persona reaches and, for a machine credential, whose scope it holds. A tool left out of the list is still refused when called. (src: backend/internal/mcp/envelope.go#Server.toolFilter) (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller) (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_ACallToAFilteredOutToolIsRefused)
5. With the cells below, a requester is listed nine tools (all but `assign_ticket` and `update_ticket_status`), staff and administrators eleven, and a key holding only `tickets:read` the six read tools. (src: backend/internal/domain/capability/table.go#buildTable) (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller)
6. The annotations are: the six read tools `readOnlyHint` and `idempotentHint`; `create_ticket`, `add_reply` and `create_follow_up` `openWorldHint` (they send mail); `update_ticket_status` `destructiveHint`. `assign_ticket` and `update_ticket_status` are not `idempotentHint`: a repeat writes a second history row or audit entry. `create_ticket`, `add_reply` and `create_follow_up` declare `idempotentHint` false too, and a repeat files or sends again, except that `create_ticket` and `add_reply` take an optional `idempotency_key` argument (1 to 128 visible ASCII characters): the same key and arguments within 24 hours return what the first call made with `"replayed": true`, and the same key with other arguments is refused. (src: backend/internal/mcp/envelope.go#toolHints) (src: backend/internal/mcp/server.go#newTool) (test: backend/internal/mcp/envelope_test.go#TestToolAnnotations)
7. Each tool's description contains a sentence that starts "Who may call it:". (test: backend/internal/mcp/envelope_test.go#TestToolDescriptions_NameWhoMayCall)
8. Every tool has a `Twin` naming its REST routes, and every twin declares the `untrusted_text` difference; other differences are declared per tool with the reason. (src: backend/internal/domain/capability/twins.go#Twins) (src: backend/internal/domain/capability/twins.go#UntrustedText) (spec: DESIGN.md, section "MCP Interface")
9. A ticket argument (`id` or `ticket_id`) takes a UUID or a tracking number, looked up by `ticket.Service.ByIdentifier` after `ticket.CanonicalIdentifier`, as REST does. An argument whose text, with surrounding white space trimmed, is longer than 64 bytes (Go `len`, so fewer than 64 characters when the text has multi-byte characters) is refused as `invalid ticket_id` (or `invalid id`) before any lookup, and the text is not echoed. (src: backend/internal/mcp/server.go#Server.resolveTicket) (src: backend/internal/mcp/server.go#maxIdentifier) (src: backend/internal/domain/ticket/service.go#Service.ByIdentifier) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (test: backend/internal/mcp/arg_types_test.go#TestResolveTicket_RefusesALongIdentifierWithoutEchoingIt)
10. A declared argument of the wrong JSON type is refused, and nothing is written: with "invalid <name>" for most arguments, with "reporter_email must be a string" and "custom_fields must be an object of field id to string value" for those two. A value inside `custom_fields` that is not a string is refused with "custom_fields values must be strings". A JSON `null` counts as not given, except for five arguments where it is refused: `format`, `reporter_email`, `custom_fields`, and `assignee_user_id` and `assignee_group_id` of `assign_ticket` (the refusal for the last two says to pass `clear_assignee`). (src: backend/internal/mcp/server.go#assignArgumentProblem) (src: backend/internal/mcp/server.go#mcpTextFormat) (src: backend/internal/mcp/server.go#customFieldArgs) (src: backend/internal/mcp/server.go#optionalBool) (src: backend/internal/mcp/server.go#optionalString) (test: backend/internal/mcp/arg_types_test.go#TestArguments_WrongTypeIsRefusedNotIgnored) (test: backend/internal/mcp/arg_types_test.go#TestArguments_NullAndRightTypeStillWork)
11. `assign_ticket` asks the capability table before it resolves the ticket, so a requester is refused whatever id they send. (src: backend/internal/mcp/server.go#Server.handleAssignTicket) (test: backend/internal/mcp/authz_test.go#TestAssignAndStatus_RefuseARequester)
12. `add_reply` with `internal` true asks the capability table (`ticket.reply.internal`) before it looks the ticket up, so a requester is refused the same sentence for any id, and the reply door asks again. With `internal` false the ticket is resolved first, as REST does, and the door decides the reply. (src: backend/internal/mcp/server.go#Server.handleAddReply) (test: backend/internal/mcp/authz_test.go#TestAddReply_InternalNoteAsksTheCapabilityBeforeTheTicket) (test: backend/internal/server/parity_twins_test.go#TestParityTwins_ToolAndRESTTwinAgree)
13. No copy recipient is reachable through a copy argument on MCP. `create_ticket` has no copies argument and its request carries no copy fields, so a ticket filed over MCP gets no copies. `list_tickets` has no `relation` argument, so a requester's list holds the tickets the caller reports and never the tickets the caller is copied on. A signed-in copy reaches a ticket through `get_ticket`, `list_attachments` and `add_reply`, which admit it by the same access as REST. (src: backend/internal/mcp/server.go#Server.handleCreateTicket) (src: backend/internal/mcp/server.go#Server.handleListTickets) (src: backend/internal/domain/ticket/filter.go#Relation) (src: backend/internal/domain/capability/table.go#buildTable) (spec: DESIGN.md, section "Ticket CC recipients") (spec: DESIGN.md, section "MCP Interface"). The copy feature is in [[copy-recipients]].
14. `create_ticket` and `add_reply` take an optional `idempotency_key` string, the MCP twin of the REST `Idempotency-Key` header ([[api-conventions]] rules 21 to 25). A value that is not a string is refused as every argument of the wrong type is; a string that is not 1 to 128 visible ASCII characters is refused in REST's words, "Idempotency-Key must be 1 to 128 visible ASCII characters"; `add_reply` checks the form before it looks the ticket up. The key's door is `mcp.create_ticket` or `mcp.add_reply`, so MCP and REST are separate key spaces. The request hash covers the door, the other arguments as they were sent (the key left out) and, for a reply, the ticket's id (the `ticket_id` argument is left out, so a UUID and a tracking number name one ticket). The same key and arguments within 24 hours return what the first call made, with `"replayed": true` added to the result and nothing written, audited or mailed; the same key with other arguments is refused with REST's words, "this Idempotency-Key was already used for a different request". Both tools declare `idempotentHint` false: the key makes a retry safe, but the hint describes the tool, and the tool is not idempotent without a key. (src: backend/internal/mcp/server.go#idempotencyKeyArg) (src: backend/internal/mcp/server.go#replayedAnswer) (src: backend/internal/domain/ticket/idempotency.go#ScopeMCPCreate) (src: backend/internal/domain/ticket/idempotency.go#ScopeMCPReply) (test: backend/internal/mcp/idempotency_test.go#TestTools_IdempotencyKeyIsAnOptionalStringArgument) (test: backend/internal/mcp/idempotency_test.go#TestTools_MalformedIdempotencyKeyIsRefusedBeforeAnything) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_ReplayedIsInTheAnswerOnlyOnAReplay) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_ReusedKeyIsRefusedInTheWordsOfREST) (test: backend/internal/server/mcp_idempotency_test.go#TestCreateTicketTool_IdempotencyKeyReplays) (test: backend/internal/server/mcp_idempotency_test.go#TestAddReplyTool_IdempotencyKeyReplaysAndReusedIsRefused) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")

## Edge cases

1. A key with `tickets:read` calls `create_ticket`: the tool error "this credential does not carry the tickets:write scope" inside a `200`. (test: backend/internal/server/protect_mcp_scope_test.go#TestMCP_RestrictedKeyIsRefusedOverTheRealTransport)
2. A requester calls `assign_ticket` or `update_ticket_status`: refused. (test: backend/internal/mcp/authz_test.go#TestAssignAndStatus_RefuseARequester)
3. `list_tickets` with `limit` 200 or 100000: 100 rows, clamped, no error. (test: backend/internal/server/mcp_envelope_test.go#TestListPaging_SurfaceMaxima)
4. `"internal": "true"` (a string) on `add_reply`: refused as "invalid internal", not read as a public reply. (test: backend/internal/mcp/arg_types_test.go#TestArguments_WrongTypeIsRefusedNotIgnored)
5. An argument the tool does not declare: refused with `unknown argument: "<name>"`, naming the first undeclared argument in sorted order. The name is cut to its first 64 characters (`cut(name, maxIdentifier)`, which counts runes) and then quoted with Go's `%q`, so a newline in it is echoed as `\n`. (src: backend/internal/mcp/server.go#unknownArgument) (src: backend/internal/mcp/server.go#cut) (test: backend/internal/mcp/envelope_test.go#TestEveryToolRefusesUnknownArguments) (test: backend/internal/mcp/error_text_test.go#TestScoped_UnknownArgumentNameIsQuotedAndCut)
6. The 41st typed `reporter_email` that one staff member files in an hour: over MCP the tool error is "too many tickets filed with reporter_email; please wait and try again"; over REST the answer is `429` `rate_limited` with "too many attempts; please wait and try again" and a `Retry-After` header. The 40 units are charged before the address is resolved. (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (src: backend/internal/server/respond.go#tooManyAttempts) (test: backend/internal/server/parity_mcp_test.go#TestMCPRefusalClass) (test: backend/internal/server/handler_create_on_behalf_limit_test.go#TestCreateTicket_OnBehalf_TypedAddressIsCappedPerHour)
7. A requester, or a copy at any tier, never sees a staff-only custom field over MCP: `list_ticket_fields` does not list its definition, and `get_ticket` sends neither the field nor a value it holds, even on a field that has since been deactivated or detached. Staff and administrators see them. (src: backend/internal/mcp/server.go#Server.handleGetTicket) (src: backend/internal/domain/customfield/viewer_rules.go#Service.ValuesFor) (test: backend/internal/server/handler_custom_fields_staffonly_test.go#TestStaffOnly_RequesterNeverSeesIt) (spec: DESIGN.md, section "Who sees a field")

## Flows

Not applicable: the order of one call is drawn in [[mcp-server]].

## Interfaces

### REST

Each tool's REST twin is in its row below; the routes are in [[route-map]].

### MCP tools

#### Who may call each tool

The cell of the tool's capability for each persona, read from the capability table (a gate in
brackets). Only Requester (and CC, a requester copied on a ticket), Staff and Admin can hold an MCP
session, so the Anonymous and Guest columns never apply over MCP: the chain in front of `/mcp` admits only an authenticated actor, and every handler refuses a call with none (see [[mcp-server]]). A restricted session (one that has not used the account's second step) is refused by the chain with `403 mfa_cleanup_required` before any tool or `tools/list` runs. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession) Rule 4 keeps them out of the tool list as well.
(src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/capability/tools.go#ToolCaps)

| Tool | Capability | Scope | Anonymous | Guest | Requester | CC | Staff | Admin |
|---|---|---|---|---|---|---|---|---|
| `get_ticket` | `ticket.read` | `tickets:read` | refused | own [guest_submission_enabled] | own | own | in_scope | allowed |
| `list_tickets` | `list.own` | `tickets:read` | refused | no_such_door | allowed | allowed | allowed | allowed |
| `list_attachments` | `ticket.attachments.read` | `tickets:read` | refused | refused | own | own | in_scope | allowed |
| `list_categories` | `catalogue.categories` | `tickets:read` | gated [guest_submission_enabled] | gated [guest_submission_enabled] | allowed | allowed | allowed | allowed |
| `list_statuses` | `statuses.counts` | `tickets:read` | refused | refused | own | own | allowed | allowed |
| `list_ticket_fields` | `fields.form` | `tickets:read` | refused | gated [guest_submission_enabled] | allowed | allowed | allowed | allowed |
| `create_ticket` | `ticket.create` | `tickets:write` | no_such_door | gated [guest_submission_enabled] | allowed | allowed | allowed | allowed |
| `add_reply` | `ticket.reply.public` | `tickets:write` | refused | gated [guest_submission_enabled] | own | allowed | in_scope | allowed |
| `create_follow_up` | `ticket.follow_up` | `tickets:write` | refused | gated [guest_submission_enabled] | own | refused | in_scope | allowed |
| `assign_ticket` | `ticket.assign` | `tickets:write` | refused | refused | refused | refused | in_scope | allowed |
| `update_ticket_status` | `ticket.status` | `tickets:write` | refused | refused | refused | refused | in_scope | allowed |

#### Arguments

Counted from `Server.registerTools`. `*` marks a required argument. (src: backend/internal/mcp/server.go#Server.registerTools)

| Tool | Arguments |
|---|---|
| `get_ticket` (2) | `id`* string (UUID or tracking number); `include_replies` boolean (default true: replies and links included) |
| `list_attachments` (1) | `ticket_id`* string |
| `create_ticket` (13) | `subject`* string; `description`* string; `format` `plain` or `markdown` (default markdown); `category_id`* UUID; `type_id`, `item_id` UUID; `priority` string: `critical`, `high`, `medium` or `low` (default medium; not an enum in the schema, the create door checks it); `reporter_user_id` UUID (staff and administrators; not with `reporter_email`); `reporter_email` string (staff and administrators; needs `guest_name`; each attempt that passes validation uses one of 40 an hour per staff member); `guest_name`, `guest_phone` string; `custom_fields` object of field id to string; `idempotency_key` string (1 to 128 visible ASCII characters; see rule 14) |
| `add_reply` (5) | `ticket_id`* string; `body`* string; `format` `plain` or `markdown` (default markdown); `internal` boolean (staff and administrators; default false); `idempotency_key` string (see rule 14) |
| `list_tickets` (27) | `assignee_user_id`, `assignee_group_id`, `status_id` UUID; `status_ids` array of at most 20 UUIDs; `include_closed` boolean; `awaiting_reply` boolean (staff and administrators); `priority` a string or an array of at most 20; `category_id`, `type_id`, `item_id`, `reporter_id` UUID; `requester` string of 2 to 254 characters (a machine credential needs `requester_search:read`); `created_after`, `created_before`, `updated_after`, `updated_before` RFC 3339; `source_channel` array of at most 20 of `web`, `api`, `mcp`, `guest`, `phone`; `scope` one of `mine`, `assigned_to_me`, `my_groups`, `unassigned`, `all`, `visible` (default `visible`); `held_by` `nobody`, `me`, `others`; `sla` `breached`, `at_risk`; `sort` `number`, `subject`, `status`, `priority`, `sla`, `created`, `updated`; `order` `asc`, `desc`; `q` string; `search_replies` boolean; `include_description` boolean (default false); `limit` 1 to 100 (default 20); `offset` |
| `assign_ticket` (4) | `ticket_id`* string; `assignee_user_id`, `assignee_group_id` UUID; `clear_assignee` boolean (required to unassign: naming neither id is refused) |
| `update_ticket_status` (2) | `ticket_id`* string; `status_id`* UUID |
| `create_follow_up` (1) | `ticket_id`* string (the ticket must be Closed) |
| `list_categories` (1) | `include_inactive` boolean (default false) |
| `list_ticket_fields` (3) | `category_id`* UUID; `type_id`, `item_id` UUID |
| `list_statuses` (0) | none |

What each argument does to the ticket is in the chapters: [[ticket-submission-by-role]]
(`create_ticket`), [[ticket-lifecycle]] (`add_reply`, `update_ticket_status`),
[[ticket-list-views-and-filters]] and [[ticket-search]] (`list_tickets`), [[groups-and-scope]]
(`assign_ticket`), [[follow-ups-and-linked-tickets]] (`create_follow_up`),
[[cti-classification]] (`list_categories`), [[custom-fields]] (`list_ticket_fields`),
[[ticket-model-and-statuses]] (`list_statuses`), [[attachment-upload-and-storage]]
(`list_attachments`).

#### REST twins and declared differences

From `captest.Twins`; every twin also has the `untrusted_text` difference (rule 8). (src: backend/internal/domain/capability/twins.go#Twins)

| Tool | REST twin | Declared differences besides `untrusted_text` |
|---|---|---|
| `get_ticket` | `GET /api/v1/tickets/{id}`, `/replies`, `/links`, `/custom-fields` | `include_replies: false` drops replies and links and keeps custom fields |
| `list_tickets` | `GET /api/v1/tickets?scope=visible` | default scope `visible` (REST: `mine`); no description unless asked; page 20/100 (REST 100/200); rows lack `sla`, `can_reopen`, `has_quarantined_attachment`; a reply search adds `reply_match` and a second text block |
| `list_attachments` | `GET /api/v1/tickets/{id}/attachments` | `reputation` and `reputation_url` always null |
| `list_categories` | `GET /api/v1/categories`, `/{id}/types`, `/{id}/types/{typeId}/items` | retired entries only with `include_inactive: true` (REST gives staff them always); one nested tree in one call |
| `list_statuses` | `GET /api/v1/statuses` | none |
| `list_ticket_fields` | `GET /api/v1/tickets/fields` | its own shape (`level` for `scope_type`); drops fields not on the new-ticket form or inactive |
| `create_ticket` | `POST /api/v1/tickets` | description Markdown by default (REST plain); no `source_channel`, the channel is `mcp` |
| `add_reply` | `POST /api/v1/tickets/{id}/replies` | body Markdown by default; no `notify_customer`; refusal order for an internal note only: the tool asks the capability before the ticket is looked up, REST looks the ticket up first (rule 12) |
| `assign_ticket` | `PATCH /api/v1/tickets/{id}` (assignee) | refusal order: the tool says forbidden where REST says not found |
| `update_ticket_status` | `PATCH /api/v1/tickets/{id}` (status), `POST .../resolve`, `.../close`, `.../reopen` | refusal order; generic refusal words where `/close` and `/reopen` have their own; a move to Resolved or Closed is refused while a field required to resolve is empty, as on REST ([[custom-fields]]) |
| `create_follow_up` | `POST /api/v1/tickets/{id}/follow-up` | the follow-up's channel is `mcp` |

### UI

Not applicable: the tools are used by MCP clients, not the app. The administrator's switch is
in [[mcp-server]].

## Configuration

- [[settings-keys#mcp_enabled]]: while off, every MCP route answers `404` and no tool is reachable.
- [[settings-keys#guest_submission_enabled]]: the gate in the cells above. A guest holds no MCP session, so the gate opens no tool over MCP (rule 4 and the Who may call it section).

## Events and audit

The write tools raise the events and write the audit entries of the doors they call, with the
provenance `mcp`; see [[mcp-server]] and [[audit]].

## Security notes

- A tool can do no more than its caller's persona and, for a machine credential, its scope
  (rules 3 and 4). See [[adr-0020-mcp-mirrors-the-person]].
- The tools call the same doors as REST, so a rule kept in a door holds on both surfaces; the
  differences that remain are declared (rule 8) and compared by the parity tests.
- No tool reads or accepts a file; `list_attachments` returns metadata only.

## Tests that pin it

- `backend/internal/mcp/envelope_test.go#TestToolCaps_EveryRegisteredToolHasARowAndViceVersa`: the eleven tools and their rows.
- `backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller`: what each caller is listed.
- `backend/internal/mcp/envelope_test.go#TestToolAnnotations`: annotations.
- `backend/internal/mcp/envelope_test.go#TestEveryToolSchemaForbidsAdditionalProperties`: schemas.
- `backend/internal/mcp/arg_types_test.go#TestArguments_WrongTypeIsRefusedNotIgnored`: argument types.
- `backend/internal/domain/capability/captest/twins_test.go`: the twins (see [[parity-matrix]]).

## Rebuild checklist

- [x] C1 n/a: no table
- [x] C2 twins listed per tool
- [x] C3 every tool listed with its REST twin
- [x] C4 settings linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 audit linked
- [x] C7 n/a
- [x] C8 pinning tests named
- [x] C9 related ADRs: [[adr-0020-mcp-mirrors-the-person]], [[adr-0015-capability-table]]
- [x] C10 open questions flagged
- [x] C11 arguments, scopes, cells and twins stated here

## Open questions

No open question at this pin. The 59 arguments are the sum of the per-tool counts in the Arguments table, and each per-tool count was recounted from `Server.registerTools` (src: backend/internal/mcp/server.go#Server.registerTools). No test pins these counts.

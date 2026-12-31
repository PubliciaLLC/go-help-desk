---
title: "ADR-0020: MCP does what the person can do on the web, through the same doors, and marks ticket text as untrusted"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/mcp/untrusted.go
  - backend/internal/mcp/server.go
  - backend/internal/server/server.go
  - backend/internal/domain/capability/tools.go
design_sections:
  - MCP hardening (1.3.0)
migrations: []
openapi_tags: []
aliases: [ADR-0020, MCP mirrors the person]
---
# ADR-0020: MCP does what the person can do on the web, through the same doors, and marks ticket text as untrusted

- **Decision status:** Proposed
- **Date:** 2026-11-29 (the untrusted-text marking first appears in source in commit d0cab37d, "feat(mcp): tool filter, instructions, annotations, unknown-argument refusal, untrusted-text marking, list summaries (H3-H5 WP-F2)"; the date the decision was taken is not recorded)
- **Decided by:** the owner. The specification records "MCP mirrors the person" as an owner decision. (spec: DESIGN.md, section "MCP hardening (1.3.0)")

## Context

MCP lets an assistant act for a person. An assistant that could do more than the person would be a way around the web's rules. Ticket text is written by people, and a model may follow what it reads. (src: backend/internal/mcp/untrusted.go#untrustedKey)

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Decision

Two parts.

**1. The same doors, the same viewer.** Each MCP tool calls the same domain rules and the same shared methods as REST. The viewer is the one `ProtectMCP` built for the request, with the door set to `mcp`. (src: backend/internal/mcp/server.go#requestActor) (src: backend/internal/server/server.go#Server.ProtectMCP) A tool never builds its own viewer. (spec: DESIGN.md, section "MCP hardening (1.3.0)")

The shared methods are the ones REST calls. One example is `Server.CreateTicket`, which `create_ticket` calls. (src: backend/internal/server/doors.go#Server.CreateTicket) The specification names all five shared methods: `CreateTicket`, `AddReply`, `CreateFollowUp`, `ListTickets` and `TicketView`. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

The table holds eleven tools. (src: backend/internal/domain/capability/tools.go#ToolCaps) A requester can call the create, reply, follow-up and read tools. `assign_ticket` and `update_ticket_status` stay with staff and administrators, because the web gives a requester neither. (spec: DESIGN.md, section "MCP hardening (1.3.0)")

Features with no tool, such as tags, followers, priority, links, uploads, downloads, history and audit, administration and reports, are "no tool" cells in the capability table. A tool added later is a recorded decision. (spec: DESIGN.md, section "MCP hardening (1.3.0)")

`tools/list` shows each caller only the tools it could call. The check inside each tool stays, so a call to a hidden tool is still refused. (spec: DESIGN.md, section "MCP hardening (1.3.0)")

**2. Ticket text is marked as data.** Every string in a tool's answer is wrapped where it stands, as `{"untrusted_text": "..."}`. (src: backend/internal/mcp/untrusted.go#wrapUntrusted) (src: backend/internal/mcp/untrusted.go#untrustedKey) The answer is built by `answer`, which calls the same marking code. (src: backend/internal/mcp/server.go#answer) (src: backend/internal/mcp/untrusted.go#rewriteText)

A string is left bare only when the server wrote it or can check it:

- `id` and every key ending in `_id`, when the value is a UUID in its 36-character form. (src: backend/internal/mcp/untrusted.go#ruleFor)
- every key ending in `_at`, when the value is a time. (src: backend/internal/mcp/untrusted.go#ruleFor)
- a key in `valueRules`, when the value passes that key's rule (an enum, a hash, a MIME type, a tracking number). (src: backend/internal/mcp/untrusted.go#valueRules) The 18 keys are `tracking_number`, `priority`, `link_type`, `kind`, `level`, `scope_type`, `field_type`, `body_format`, `description_format`, `source_channel`, `mime_type`, `detected_mime`, `sha256`, `reputation_url`, `outcome`, `color`, `reason` and `field`.

The marking is applied to the marshalled bytes of the answer, with Go's `encoding/json/jsontext`, keeping member order and number spelling; nesting past the decoder's depth limit is an error. (src: backend/internal/mcp/untrusted.go#rewriteText) In list rows, the summary answer also drops the named members. (src: backend/internal/mcp/untrusted.go#rewrite)

Object keys are never wrapped. An empty string is wrapped, so that a key has one type. (src: backend/internal/mcp/untrusted.go#wrapUntrusted)

The code comment says the marker is not a security boundary. A model may still follow text it was told is data. What holds is that a tool can do no more than the credential behind it. (src: backend/internal/mcp/untrusted.go#untrustedKey)

## Since then

- The internal-note check of `add_reply` runs before the ticket is looked up (#730). `handleAddReply` asks the capability table for `TicketReplyInternal` first, so a requester gets the same refusal for any ticket id, and the reply door asks again. The answer depends on the caller alone. (src: backend/internal/mcp/server.go#Server.handleAddReply) (test: backend/internal/mcp/authz_test.go#TestAddReply_InternalNoteAsksTheCapabilityBeforeTheTicket)

- **A copy recipient is reached through the same ticket lookup (#737).** `resolveTicket` now asks the ticket service for access to the ticket and returns the viewer the ticket is reached by. For a person copied on a ticket they could not otherwise open, that viewer is a requester with the copy row attached, whatever their account's role, and the tools that read the viewer after the lookup (`get_ticket`, `list_attachments`, `add_reply`, `assign_ticket`, `update_ticket_status`, `create_follow_up`) use it. `assign_ticket` and `update_ticket_status` ask the capability table again with that viewer, so a copy is refused as a requester is. The tool still does not build a viewer of its own: the narrowing is done by the ticket service, and REST narrows the same way, which is what keeps the two surfaces answering alike. (src: backend/internal/mcp/server.go#Server.resolveTicket) (test: backend/internal/server/parity_mcp_test.go#TestParityMCPCells_CopiesAreSentEveryTicketToolWhereCopiesAreOn)
- **An unknown commit outcome is told as such (#740).** A tool whose commit may have gone through answers that the change may have been saved and to check before repeating, as REST's `500 outcome_unknown` does; it is logged as a fault. (src: backend/internal/mcp/server.go#storeErr)
- **A retry can be made safe (the idempotency key).** `create_ticket` and `add_reply`, and no other tool, take an optional `idempotency_key` argument: 1 to 128 visible ASCII characters, the same rule as REST's `Idempotency-Key` header. The tool refuses a malformed key, in the words REST answers with, and a key that is not a string, as `invalid idempotency_key` (a JSON `null` counts as no key), before the ticket is looked up or a door is called. It hands the door a request key made of the scope (`mcp.create_ticket` or `mcp.add_reply`), the key and a hash of the other arguments as they were sent. For a reply the hash also covers the id of the ticket the call resolved, and leaves out the `ticket_id` argument, so a UUID and a tracking number for one ticket hash alike. A second call with the same key and arguments within 24 hours returns what the first one made, with `"replayed": true` added among the members and nothing filed or sent; the same key with different arguments is refused with REST's words. A call without a key files or sends again, so both tools still carry no idempotent hint. The marking is unchanged: a replay's strings are wrapped as any ticket text is. The keys' storage and the 24-hour window belong to the ticket domain, not to MCP. (src: backend/internal/mcp/server.go#idempotencyKeyArg) (src: backend/internal/mcp/server.go#replayedAnswer) (src: backend/internal/domain/ticket/idempotency.go#ValidIdempotencyKey) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_HandsTheDoorTheKeyAndTheHashOfTheArguments) (test: backend/internal/mcp/idempotency_test.go#TestTools_MalformedIdempotencyKeyIsRefusedBeforeAnything) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_ReplayedIsInTheAnswerOnlyOnAReplay) (test: backend/internal/mcp/idempotency_test.go#TestTools_StillNoIdempotentHint) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")
- **The `create_ticket` description says who is mailed.** It now names the group or person routing assigns the new ticket to as mailed under the usual notification rules, as well as the person a ticket is filed for. This is the tool's own description string, not a rule. (src: backend/internal/mcp/server.go#Server.registerTools)

## Consequences

- An assistant's power is the person's power, and the same rule answers both. A requester's assistant cannot do what a requester cannot do on the web.
- A feature that is not on the web for a role is not a tool for that role either.
- Every string in an answer costs the wrapper's bytes. The answer is larger than the bare JSON.
- The marker tells a model which text is data. It does not stop a model from following it, so the rules that limit what a tool can do remain the protection.

## Alternatives rejected

- **MCP-only rules or a separate permission set.** The specification's rule is that the same rules answer both surfaces. (spec: DESIGN.md, section "MCP hardening (1.3.0)")
- **Exposing every REST feature as a tool.** The specification lists the features that have no tool, on purpose. (spec: DESIGN.md, section "MCP hardening (1.3.0)")
- **Returning ticket text bare.** The code comment says wrapping by default is the point, because a key can hold person-written text in one answer and administrator-written text in another. Classifying keys by name would miss some. (src: backend/internal/mcp/untrusted.go#untrustedKey)

## Code that enforces it

- The marker and its value rules: (src: backend/internal/mcp/untrusted.go#wrapUntrusted), (src: backend/internal/mcp/untrusted.go#valueRules).
- The answer path every tool uses: (src: backend/internal/mcp/server.go#answer).
- The viewer and the door for an MCP request: (src: backend/internal/mcp/server.go#requestActor), (src: backend/internal/server/server.go#Server.ProtectMCP).
- The tool-to-capability map: (src: backend/internal/domain/capability/tools.go#ToolCaps).

## Tests that pin it

- `backend/internal/mcp/untrusted_test.go#TestUntrusted_StructuralOnlyWhenTheValueIsTheServers`: a structural key is left bare only when its value is one the server wrote.
- `backend/internal/mcp/untrusted_test.go#TestUntrusted_WrapsAtAnyDepth`: text is wrapped at any depth of an answer.
- `backend/internal/server/mcp_untrusted_test.go#TestMCPResultKeys_EveryStringIsWrappedOrStructural`: end to end, every string in a tool answer is wrapped or structural.
- `backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPToolsListPerCaller`: `tools/list` for each caller.
- `backend/internal/domain/capability/tools_test.go#TestToolCaps_AreRowsThatNameTheirTool`: the `ToolCaps` rows name the tools they belong to.
- `backend/internal/domain/capability/tools_test.go#TestToolCaps_NoToolCapIsGatedForAnMCPPersona`: no tool's capability is gated, which the tool filter assumes.
- `backend/internal/server/mcp_envelope_test.go#TestToolsList_ACallToAFilteredOutToolIsRefused`: a call to a tool that `tools/list` hid is refused.

The tool annotations and the refusal of an unknown argument are part of the same specification section and are not part of this decision.

## Do not "fix"

Do not return ticket text bare because it is more readable. Do not classify a key as structural by its name alone. Do not add a tool for a feature with a "no tool" cell without a capability row and a decision. Do not give MCP a permission set that the web does not have. Do not treat the wrapper as the security boundary.

## What would reverse it

A separate MCP permission model, or a tool that does more than the person can do on the web, would reverse it. Either needs a new ADR that supersedes this one.

## Sources

- (spec: DESIGN.md, section "MCP hardening (1.3.0)")
- (src: backend/internal/mcp/untrusted.go#untrustedKey)
- (src: backend/internal/mcp/untrusted.go#valueRules)
- (src: backend/internal/mcp/untrusted.go#wrapUntrusted)
- (src: backend/internal/mcp/server.go#requestActor)
- (src: backend/internal/server/server.go#Server.ProtectMCP)
- (src: backend/internal/domain/capability/tools.go#ToolCaps)
- (test: backend/internal/mcp/untrusted_test.go#TestUntrusted_StructuralOnlyWhenTheValueIsTheServers)
- (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPToolsListPerCaller)

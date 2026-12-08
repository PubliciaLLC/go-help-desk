---
title: "Review: adr-0020-mcp-mirrors-the-person"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0020-mcp-mirrors-the-person

Accuracy review of [[adr-0020-mcp-mirrors-the-person]] at the pinned commit. Zero-tolerance area (MCP). The tool count was recounted.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. One citation points at a section that names two of the five shared methods, not all of them.

Counts: 18 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Recount: `ToolCaps` in `backend/internal/domain/capability/tools.go` has **11** entries (`get_ticket`, `list_tickets`, `list_attachments`, `list_categories`, `list_statuses`, `list_ticket_fields`, `create_ticket`, `add_reply`, `create_follow_up`, `assign_ticket`, `update_ticket_status`). `ToolScopes` has the same 11: six under `tickets:read`, five under `tickets:write`. `TestToolCaps_AreRowsThatNameTheirTool` pins the 11.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The viewer is the one `ProtectMCP` built, with the door set to `mcp` | Decision 1 | TRUE | `ProtectMCP` installs `BuildViewer(s.buildViewer)` innermost; `requestActor` copies it and sets `ViaMCP` | none |
| 2 | A tool never builds its own viewer | Decision 1 | TRUE | DESIGN: "a tool never rebuilds one"; `TestViewer_NoLiteralOutsideTheBuilder` allows `mcp/server.go` to plant, not to make | none |
| 3 | `create_ticket` calls `Server.CreateTicket` | Decision 1 | TRUE | DESIGN; `ProtectMCP` comment names the five doors | none |
| 4 | "The specification names the others." cited to "MCP hardening (1.3.0)" | Decision 1 | IMPRECISE | That section names `Server.CreateTicket` and `Server.TicketView` only. All five are named in "One rule per question: the viewer layer (1.3.0)" | Cite the viewer-layer section, or name the five here |
| 5 | The table holds eleven tools | Decision 1 | TRUE | recount | none |
| 6 | A requester can call create, reply, follow-up and the read tools; `assign_ticket` and `update_ticket_status` stay with staff and administrators | Decision 1 | TRUE | DESIGN: a requester sees nine | none |
| 7 | The features with no tool | Decision 1 | TRUE | DESIGN, "What MCP does not do, on purpose" (the ADR lists a subset and says "such as") | none |
| 8 | `tools/list` shows only what the caller could call; the inner check stays | Decision 1 | TRUE | DESIGN, "What each caller is shown" | none |
| 9 | Every string is wrapped as `{"untrusted_text": "..."}` where it stands | Decision 2 | TRUE | `untrustedKey`; `wrapper.wrap` | none |
| 10 | `answer` builds the answer and calls the same marking code | Decision 2 | TRUE | `answer` marshals, then `rewriteText(b, drop)`; `jsonResult` calls `answer` | none |
| 11 | `id` and `*_id` are bare when the value is a UUID | Decision 2 | TRUE | `ruleFor` returns `isUUID` | none |
| 12 | `*_at` is bare when the value is a time | Decision 2 | TRUE | `ruleFor` returns `isTime` (RFC 3339) | none |
| 13 | A key in `valueRules` is bare when the value passes its rule | Decision 2 | TRUE | `valueRules` map; `value` wraps when the rule fails | none |
| 14 | Object keys are never wrapped; an empty string is wrapped | Decision 2 | TRUE | keys are written by `quoted`; the test expects `"description":{"untrusted_text":""}` | none |
| 15 | The marker is not a security boundary | Decision 2 | TRUE | file comment: "It is a marker, not a boundary" | none |
| 16 | `TestUntrusted_StructuralOnlyWhenTheValueIsTheServers` and `TestUntrusted_WrapsAtAnyDepth` | Tests | TRUE | both read: a non-UUID `id` is wrapped; nested objects and arrays are wrapped; numbers keep their spelling | none |
| 17 | `TestParityMatrix_MCPToolsListPerCaller`: `tools/list` for each caller | Tests | TRUE | for every caller, class and tool **count** (0, 6, 9 or 11), in the base and in `connections_on`; an empty list is `[]` | Say "the number of tools each caller is listed" |
| 18 | Date 2026-11-29, commit d0cab37d; decided by the owner | header | TRUE | `git log` (the commit adds `untrusted.go`); DESIGN: "**MCP mirrors the person** (owner decision)" | none |

## Gaps

1. `valueRules` has 18 keys; the ADR gives four kinds as examples. The full list is in DESIGN and the code. A rebuilder needs it: `tracking_number`, `priority`, `link_type`, `kind`, `level`, `scope_type`, `field_type`, `body_format`, `description_format`, `source_channel`, `mime_type`, `detected_mime`, `sha256`, `reputation_url`, `outcome`, `color`, `reason`, `field`.
2. The marking is applied to the marshalled bytes by a scanner that keeps member order and number spelling. Not stated.
3. `rewrite` also drops named members from list rows (the list summaries). Not stated.
4. The tool-list numbers per caller (six read tools for `tickets:read`, nine for a requester, eleven for staff and administrators, none for no `tickets` scope) are in DESIGN and pinned by the cited test; the ADR gives none.
5. `TestMCPResultKeys_EveryStringIsWrappedOrStructural` (DESIGN) and `TestToolsList_ACallToAFilteredOutToolIsRefused` are the tests that pin the two halves end to end. Neither is cited. `TestToolCaps_NoToolCapIsGatedForAnMCPPersona` guards the filter's assumption.
6. The tool annotations table and the unknown-argument refusal are part of the same DESIGN section and are not in this ADR; say they are out of scope.

## Diagram check

No diagram in the note.

## Required fixes

1. Fix the citation for "the specification names the others" (claim 4).

## Could not check

- That each of the eleven tools reaches a shared door. `create_ticket` was taken from DESIGN and the `ProtectMCP` comment; the tool handlers in `mcp/server.go` were not read one by one.
- No Go test was run.

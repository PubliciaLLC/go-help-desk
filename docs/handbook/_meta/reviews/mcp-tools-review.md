---
title: "Review: mcp-tools"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: mcp-tools

Accuracy review of [[mcp-tools]] at the pinned commit. Zero-tolerance area (who may call each tool): every numbered rule and edge case was checked, the whole persona table was compared with the capability table by script, and every argument was recounted from `Server.registerTools`.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. All 66 persona cells, the 11 capabilities, the 11 scopes, the 57 arguments and the 11 twins equal the code. Three statements are imprecise and one sentence leans on a document that is not in the vault.

Counts: 36 claims checked (12 rules, 5 edge cases, 3 tables, 7 numbers, 2 configuration lines, 3 security notes, 2 open questions, 2 concepts). 0 wrong, 3 imprecise, 1 unverifiable.

## Method

- A test file added to package `capability_test` through `go test -overlay` (no database, nothing written to the worktree) printed, for each tool, `ToolCaps`, `ToolScopes` and the six cells with their gates from `capability.Lookup`. The eleven printed lines equal the eleven rows of "Who may call each tool" character for character.
- `mcp/server.go` (`registerTools`, every handler, `checked`, `resolveTicket`, the argument readers), `mcp/envelope.go`, `capability/tools.go` and `capability/twins.go` were read in full.
- The tests the note cites were read. The ones in package `mcp` need no database; the ones in package `server` were not run (another agent holds the shared database).

## Recounts

| Number in the note | Recount | Result |
|---|---|---|
| Eleven tools, in the order named in rule 1 | eleven `s.addTool` calls, in that order | TRUE |
| 57 arguments | 2 + 1 + 12 + 4 + 27 + 4 + 2 + 1 + 1 + 3 + 0 = 57 `mcpgo.With...` property calls | TRUE |
| Per tool: 2, 1, 12, 4, 27, 4, 2, 1, 1, 3, 0 | the same | TRUE |
| Six read tools on `tickets:read`, five write tools on `tickets:write` | 6 and 5 in `ToolScopes` | TRUE |
| A requester is listed nine tools, staff and administrators eleven, a `tickets:read` key six | the requester column refuses only `ticket.assign` and `ticket.status`; `TestToolsList_PerCaller` expects those lists | TRUE |
| Identifier longer than 64 characters refused | `maxIdentifier = 64`; `len(strings.TrimSpace(raw)) > maxIdentifier` | TRUE |
| `status_ids`, `priority`, `source_channel` take at most 20 | `ticket.MaxRepeated = 20` | TRUE |
| `list_tickets` page 20 by default, 100 at most; REST 100 and 200 | `TestListPaging_SurfaceMaxima` | TRUE |

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Eleven tools; a test holds the registered tools, `ToolCaps` and `ToolScopes` to each other | Rule 1 | TRUE | `registerTools`; the comment on `ToolCaps`; `TestCapability_EveryRouteAndToolHasACap` holds the two maps together | none |
| 2 | 57 arguments; every schema sets `additionalProperties` false; the server also refuses an undeclared argument | Rule 2 | TRUE | `newTool` appends `WithSchemaAdditionalProperties(false)`; `checked` calls `unknownArgument` | none |
| 3 | Scopes per tool; a session is not asked for one | Rule 3 | TRUE | `ToolScopes`; `checked`: `a.Machine && !auth.Allows(...)` | none |
| 4 | `tools/list` lists nothing to a caller who is not requester, staff or admin; else by capability and, for a machine credential, scope; a filtered-out tool is still refused when called | Rule 4 | TRUE | `Server.toolFilter` and its comment | none |
| 5 | Nine, eleven and six tools listed | Rule 5 | TRUE | recount | none |
| 6 | Annotations per tool | Rule 6 | TRUE | `toolHints`, `readHints`, `mailHints` | none |
| 7 | Each description has a sentence that starts "Who may call it:" | Rule 7 | TRUE | all eleven `WithDescription` strings contain it | none |
| 8 | Every tool has a twin; every twin declares `untrusted_text` | Rule 8 | TRUE | `Twins`: eleven entries, each `Differs` starts with `UntrustedText` | none |
| 9 | A ticket argument takes a UUID or tracking number; longer than 64 is refused before any lookup and not echoed | Rule 9 | TRUE | `resolveTicket` answers `invalid <arg>` before `ByIdentifier` | none |
| 10 | "A declared argument of the wrong JSON type is refused with "invalid <name>"; a JSON `null` counts as not given" | Rule 10 | IMPRECISE | true for the arguments read by `optionalBool`, `optionalString`, `optionalID` and the list readers. Not true for three: `reporter_email` of the wrong type, or `null`, is refused with "reporter_email must be a string"; `custom_fields` that is not an object, or is `null`, is refused with "custom_fields must be an object of field id to string value"; `format: null` is refused (`mcpTextFormat`: "null is refused as it always was"). Also `assign_ticket` answers "assignee_user_id is not a valid id" for a string that is not a UUID | fix 1 |
| 11 | `assign_ticket` asks the capability table before it resolves the ticket | Rule 11 | TRUE | `handleAssignTicket`: `capability.Require(v, capability.TicketAssign)` is the first call after the actor check | none |
| 12 | `add_reply` resolves the ticket before the reply door checks the internal note | Rule 12 | TRUE | `handleAddReply`: `resolveTicket`, then `s.doors.AddReply` | none |
| 13 | A `tickets:read` key calling `create_ticket` gets the tool error "this credential does not carry the tickets:write scope" | Edge case 1 | TRUE | the string in `checked` | none |
| 14 | A requester calling `assign_ticket` or `update_ticket_status` is refused | Edge case 2 | TRUE | both handlers ask the capability first; both cells are `refused` | none |
| 15 | `limit` 200 or 100000 gives 100 rows, no error | Edge case 3 | TRUE | `TestListPaging_SurfaceMaxima` | none |
| 16 | `"internal": "true"` is refused as "invalid internal" | Edge case 4 | TRUE | `optionalBool`; first case of `TestArguments_WrongTypeIsRefusedNotIgnored` | none |
| 17 | An undeclared argument is refused, the first in sorted order named | Edge case 5 | TRUE | `unknownArgument` sorts and returns `unknown[0]` | none |
| 18 | The persona table (66 cells, 11 capabilities, 11 scopes, gates) | Interfaces | TRUE | overlay dump, 0 differences | none |
| 19 | "Only Requester ..., Staff and Admin can hold an MCP session, so the Anonymous and Guest columns never apply over MCP (rule 4)" | Interfaces | IMPRECISE | the conclusion is right, but rule 4 is the tool list filter. What keeps an anonymous caller and a guest out of every tool call is the authentication chain of `ProtectMCP` and the `actorFrom(ctx) == nil` check at the top of `checked` and of each handler | fix 2 |
| 20 | The arguments table (names, types, required marks, enums, defaults, limits) | Interfaces | TRUE | each of the 57 compared with `registerTools`; the required ones are `id`; `ticket_id` (five tools); `subject`, `category_id`; `body`; `status_id`; `category_id` of `list_ticket_fields` | none |
| 21 | `create_ticket` `priority` "`critical`, `high`, `medium`, `low`" | Interfaces | IMPRECISE | the schema declares no enum for `create_ticket`'s `priority` (only a description; `format` is the one enum on that tool); the values are enforced by the create door, not by the schema. On `list_tickets` the handler does check them. A rebuilder who copies the table into a schema would add an enum that the code does not have | fix 3 |
| 22 | The twins table (routes and declared differences) | Interfaces | TRUE | each row compared with `Twins` | none |
| 23 | `mcp_enabled` off: every MCP route answers 404 | Configuration | TRUE | `server.go#mcpEnabled` and its comment | none |
| 24 | `guest_submission_enabled` never opens a tool over MCP | Configuration | TRUE | `toolFilter` drops Anonymous and Guest; no handler runs without an actor | none |
| 25 | A tool can do no more than its caller's persona and scope | Security notes | TRUE | `checked`, the doors | none |
| 26 | No tool reads or accepts a file; `list_attachments` returns metadata only | Security notes | TRUE | `handleListAttachments` returns `ticket.AttachmentsFor(v, atts)`; no tool has a file argument | none |
| 27 | Open question 1: the `add_reply` twin's "refusal order" says the capability check comes first; the code resolves first | Open questions | TRUE | see the disagreements below | none |
| 28 | "The corrections list (S-16) records that the parity golden agrees with the code" | Open questions | UNVERIFIABLE | no note in the vault and no file in the repository is called the corrections list or holds an item S-16. A reader cannot follow it | fix 4 |
| 29 | Open question 2: no test pins the argument counts | Open questions | TRUE | no test counts properties | none |

Rules 1 to 12 and edge cases 1 to 5 are all in the table (claims 1 to 17).

## Diagram check

The note has no diagram ("Flows" points to the MCP server note). Nothing to check.

## Gaps (what a rebuilder would have to guess)

1. The answer shape of each tool is not in this note (it is the door's, and the twins table says how it differs from REST). A rebuilder needs the feature chapters and the parity matrix note for it; the note says so only for arguments.
2. The refusal texts other than the two quoted are not listed ("arguments must be an object", "unknown argument: ...", "<arg> is required", "not found: ticket <id>"). The MCP server note may hold them; this note does not say where.
3. `list_ticket_fields` answers with its own shape (`id`, `name`, `field_type`, `options`, `required`, `max_length`, `level`). The twins table says "its own shape (`level` for `scope_type`)" and does not list the seven keys.
4. `include_closed` defaults to true (the description says so); the arguments table gives no default for it.

## Disagreements between DESIGN.md and the code that this review confirms

- **`add_reply` refusal order.** DESIGN.md "The capability table and the parity matrix (1.3.0)" says `assign_ticket`, `update_ticket_status` and `add_reply` (an internal note) "check the capability before any ticket is looked up". `capability.Twins` repeats that for `add_reply`. `handleAddReply` calls `resolveTicket` first and leaves the capability to the reply door, so a requester who names a ticket they cannot open is told "not found", not "forbidden". `assign_ticket` and `update_ticket_status` do check the capability first, as DESIGN says. The note's open question is real and its rule 12 states the code.

## Required fixes

1. Rule 10, old: `A declared argument of the wrong JSON type is refused with "invalid <name>"; a JSON `null` counts as not given.` -> new: `A declared argument of the wrong JSON type is refused, and nothing is written: with "invalid <name>" for most arguments, with "reporter_email must be a string" and "custom_fields must be an object of field id to string value" for those two. A JSON `null` counts as not given, except for `format`, `reporter_email` and `custom_fields`, where it is refused.` Add `(src: backend/internal/mcp/server.go#mcpTextFormat)` and `(src: backend/internal/mcp/server.go#customFieldArgs)`.
2. "Who may call each tool", old: `so the Anonymous and Guest columns never apply over MCP (rule 4)` -> new: `so the Anonymous and Guest columns never apply over MCP: the chain in front of `/mcp` admits only an authenticated actor, and every handler refuses a call with none (see the MCP server note); rule 4 keeps them out of the tool list as well`.
3. Arguments table, `create_ticket`, old: `` `priority` `critical`, `high`, `medium`, `low` (default medium) `` -> new: `` `priority` string: `critical`, `high`, `medium` or `low` (default medium; not an enum in the schema, the create door checks it) ``.
4. Open question 1: delete `The corrections list (S-16) records that the parity golden agrees with the code and that the owner must choose:` and write `The parity golden (`backend/internal/server/testdata/parity/mcp.golden`) records what the code does. The owner must choose:`.

## What could not be checked

- The package `server` tests cited (`TestToolsList_PerCaller`, `TestToolsList_ACallToAFilteredOutToolIsRefused`, `TestListPaging_SurfaceMaxima`, `TestMCP_RestrictedKeyIsRefusedOverTheRealTransport`) were read and not run.
- The `requester` length (2 to 254 characters) was taken from the tool description and DESIGN.md "Credential Scopes"; the list door's check was not traced.

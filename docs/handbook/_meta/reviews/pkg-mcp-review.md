---
title: "Review: pkg-mcp"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-mcp

Accuracy review of [[pkg-mcp]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**FAIL.** 13 claims checked: 2 wrong, 0 imprecise, 0 unverifiable.

Two of 13 sampled claims are wrong (15%), above the 10% limit. The number of calls in `Doors` is wrong, and the note twice says the tool catalogue note does not exist, when it does.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Twelve module imports, listed (Imports) | TRUE | `go list` gives the same twelve. | none |
| 2 | Eleven tools, named (Responsibility, The eleven tools) | TRUE | Eleven `newTool("...")` calls with these names; DESIGN.md lists the same eleven. | none |
| 3 | `MaxRequestBody` is 1 MiB (Key types) | TRUE | `1 << 20`. | none |
| 4 | 5 SSE streams per actor (Key types) | TRUE | `MaxSSEStreamsPerActor = 5`. | none |
| 5 | Identifier at most 64 bytes, letters and digits joined by single hyphens (Key types) | TRUE | `maxIdentifier = 64`; the regexp. | none |
| 6 | "`Doors` ... The six calls REST also makes: create ticket, add reply, create follow-up, list tickets, ticket view, and a deny-all default" (Key types) | WRONG | The interface has five methods. `deniedDoors` is an implementation of the interface, not a sixth call. | See fixes. |
| 7 | Six ticket tools and five others (Key types) | TRUE | `classification.go`. | none |
| 8 | Four paths routed (Key types) | TRUE | `/mcp`, `/mcp/`, `/mcp/message`, `/mcp/sse`. | none |
| 9 | Only `cmd/server` imports the package (Who calls it) | TRUE | grep: `cmd/server/main.go`. | none |
| 10 | `mcp.New` then `ProtectMCP` (Who calls it) | TRUE | `main.go` lines 529 and 535. | none |
| 11 | 11 tools in total and 9 for a requester (Tests) | TRUE | `require.Len(t, all, 11)`, `require.Len(t, requester, 9)`. | none |
| 12 | The middleware import is for `authmw.Actor` (Imports) | TRUE | `actorFrom`. | none |
| 13 | "The tool catalogue with arguments is not in the vault yet (see [[mcp-tools]])" and "[[mcp-tools]] is planned" (The eleven tools, Open questions) | WRONG | `50-api/mcp-tools.md` exists (209 lines, status draft) and covers all eleven tools. | See fixes. |

## Gaps

- The note uses the "Code map:" title form and has no Rules section, unlike the other package notes. Not an accuracy point.
- The 413 status of the body cap appears only in a test name.

## Diagram check

No diagram in the note.

## Required fixes

1. Old text:

   ````text
   The six calls REST also makes: create ticket, add reply, create follow-up, list tickets, ticket view, and a deny-all default
   ````

   New text:

   ````text
   The five calls REST also makes: create ticket, add reply, create follow-up, list tickets and ticket view. `deniedDoors` is the deny-all implementation used when none is supplied
   ````

2. Old text:

   ````text
   The tool catalogue with arguments is not in the vault yet (see [[mcp-tools]]).
   ````

   New text:

   ````text
   The tool catalogue with arguments is in [[mcp-tools]].
   ````

3. Old text:

   ````text
   there is no complete table of it in the vault yet. [[mcp-tools]] is planned; this note does not restate the arguments.
   ````

   New text:

   ````text
   the table is in [[mcp-tools]]; this note does not restate the arguments. (Delete the callout: it is no longer a question.)
   ````

## Not checked

- `toolFilter`, `wrapUntrusted` and `resolveTicket` behaviour was not traced.

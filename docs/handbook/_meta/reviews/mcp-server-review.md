---
title: "Review: mcp-server"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: mcp-server

Accuracy review of [[mcp-server]] at the pinned commit. Zero-tolerance area (machine credentials,
MCP): every numbered rule and edge case was traced, plus every Security note, the tool table, both
diagrams and Configuration.

## Summary verdict

**FAIL.** Two WRONG rules in a zero-tolerance note. Rule 5 says a request with no `Origin` header
passes the origin guard; a POST whose `Sec-Fetch-Site` is anything but `same-origin` or `none` is
refused, and every MCP message is a POST. Rule 22 misdescribes the tool descriptions. One rule is
materially imprecise (rule 28, the 18 keys) and checklist item C3 is ticked without a REST twin
column. Everything else is true.

Counts: 78 claims checked (34 rules, 15 edge cases, 6 security notes, 23 others), 2 wrong,
2 imprecise, 0 unverifiable.

The writer's riskiest claims hold. The `ProtectMCP` order is exactly as rule 4 gives it. The body
cap is in `Handler`, after the whole chain. A message POST for another owner's stream is refused by
`sseSessionIDs.ownedBy` before `limitBody` is called. `valueRules` has 18 keys and the note names
all 18; an `_id` value that is not a UUID is wrapped. The lists are nine, eleven and six, and
`tickets:write` covers `tickets:read` through `auth.Allows`. A tool refused for its scope is a tool
error (`errResult`), so the HTTP status is 200.

Method: code read at the worktree HEAD. No Go test was run this round (the shared Postgres was in
use); cited tests were opened and read.

## Claims table

| # | Claim (short) | Verdict | Evidence |
|---|---|---|---|
| R1 | Mounted at `/mcp` and `/mcp/` | TRUE | `NewRootMux` |
| R2 | Routing by path; unknown path to the SSE server, `404` | TRUE | `Handler` switch; test case "unknown subpath" |
| R3 | Stateless; `GET` and `DELETE /mcp` are `405` | TRUE | `noSessions.Terminate`, `WithDisableStreaming(true)` |
| R4 | Chain order | TRUE | `ProtectMCP`: `ClientAddress`, `securityHeaders`, `RequestID`, `jsonRecoverer`, `requestLogger`, `origin.wrap`, `mcpEnabled`, `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ConnectionAuth`, `mcpChallenge`, `RequireRole`, `RequireMFA`, `ActorLimit`, `Provenance`, `BuildViewer` |
| R5 | "A request with no `Origin` header passes" | **WRONG** | `originGuard.refuses`: with no `Origin`, a request whose method is not GET, HEAD or OPTIONS and whose `Sec-Fetch-Site` is present and is not `same-origin` or `none` is refused `403 origin_not_allowed`. DESIGN.md, section "MCP Interface", says so ("an unsafe method whose `Sec-Fetch-Site` says `cross-site` or `same-site` is refused too"). The rest of the rule (one `Origin`, canonical comparison, `null` refused) is true |
| R6 | SSE routes are covered | TRUE | the guard wraps every path; tests |
| R7 | No usable `BASE_URL` origin: every `Origin` refused | TRUE | `originPolicy.allows`: `p.want == ""` |
| R8 | Switch: `404` text, `500`, revokes nothing, missing row means on | TRUE | `mcpEnabled`; `Service.MCPEnabled` maps `ErrSettingNotFound` to true |
| R9 | Four credentials; anonymous is `401` | TRUE (gap) | `RequireRole`. The `401` also carries the `WWW-Authenticate` challenge `mcpChallenge` adds |
| R10 | `RequireRole(admin, staff, user)` | TRUE | `ProtectMCP` |
| R11 | Pending second factor: `403 mfa_required` | TRUE (gap) | `RequireMFA`. It also answers `403 password_change_required` for a session that owes a password change |
| R12 | 1 MiB cap, declared and read, `413`, connection closed, after authentication | TRUE | `limitBody`, `writeTooLarge`, `MaxRequestBody = 1 << 20` |
| R13 | Unreadable body: `400 bad_request` | TRUE | `limitBody` |
| R14 | Stream owner; `403 forbidden`; body not read | TRUE | `sessionOwner` has the five fields; in `Handler`, `ownedBy` runs before `limitBody`. The client id recorded is the public one (`Actor.ClientID`) |
| R15 | Five streams per owner, per process, `429 too_many_streams` | TRUE | `reserve`, `serveStream` |
| R16 | `scoped` order: actor, scope, object, declared | TRUE | `checked` |
| R17 | First undeclared argument in sorted order, quoted, cut to 64 | TRUE | `unknownArgument`, `cut`, `%q` |
| R18 | Session not scoped; write covers read | TRUE | `checked`: `a.Machine && !auth.Allows(...)` |
| R19 | List filter on `tools/list` only | TRUE | `WithToolFilter(s.toolFilter)`; both tests |
| R20 | Nine, six, eleven, none | TRUE | `toolFilter`; `TestToolsList_PerCaller` body |
| R21 | `ToolCaps` and `ToolScopes`, one each, held by a test | TRUE | 11 entries each; the test compares both maps with the registered tools |
| R22 | "Each tool's description ends with "Who may call it:" and says who is mailed" | **WRONG** | Every description contains "Who may call it:" followed by who. In the five write tools more text follows it ("Who is mailed: ..."), so it does not end there. The six read tools say nothing about mail. `TestToolDescriptions_NameWhoMayCall` asserts `Contains`, and asks for mail wording on the five write tools only. The annotation half of the rule is true |
| R23 | `additionalProperties` false, and refused by the server too | TRUE | `newTool` |
| R24 | Wrong type refused as "invalid <name>"; null is absent | TRUE | `optionalBool`, `optionalString`, `optionalID` |
| R25 | Ticket reference over 64 refused, not echoed | TRUE | `resolveTicket` (length after trimming, in bytes) |
| R26 | 20 and 100 on MCP; 100 and 200 on REST | TRUE | `handler_tickets.go` constants, `pageLimitsFor` |
| R27 | Actor, viewer and provenance copied; door set to `mcp` | TRUE | `requestActor` |
| R28 | Wrapping rule and the 18 keys | IMPRECISE | The 18 names are right. The rule gives the value condition for `id`, `_id` and `_at` only. Each of the 18 keys also has a rule (a fixed set or a pattern), and a value that fails it is wrapped: `priority` only for the four priorities, `color` only for `green`, `amber`, `red` or a hex colour, `sha256` only for 64 hex characters, and so on. A rebuilder who leaves every string under these keys unwrapped builds the hole the rule exists to close |
| R29 | Keys never wrapped; empty string wrapped | TRUE | `untrusted.go` |
| R30 | Tool error not wrapped | TRUE | `errResult` |
| R31 | The "mcp tool" line and its fields | TRUE | `logCall`: `tool`, `actor_id`, `kind`, `credential`, `credential_id`, `ticket`, `outcome`, `ms`; kinds and credential kinds from `viewer.go` |
| R32 | Budgets; every POST counts | TRUE | `ActorLimit`, `actorBucket` |
| R33 | 40 an hour per staff member for `reporter_email` | TRUE | `onBehalfMailPerHour`, `ResolveOnBehalf` |
| R34 | No file accepted; metadata only | TRUE | `handleListAttachments` |

Edge cases: all 15 TRUE. Notes on three:

| # | Note |
|---|---|
| E4 | The test asserts the text contains "scope"; the exact sentence is from `checked`. True |
| E7 | The test pins an administrator's key with `tickets:write` (eleven) and a staff key with `tickets:read` (six); a staff key with only `tickets:write` is not a case in it. True by `toolFilter` |
| E9 | The test shows the `403` and that the message is not processed. "Before the body is read" is from the order in `Handler` |

Security notes: S2 to S6 TRUE. S1 ("the origin check ... runs before authentication") is true, and
shares rule 5's omission: nothing in the note mentions `Sec-Fetch-Site`.

Others.

| Claim | Verdict | Evidence |
|---|---|---|
| Tool table, 11 rows: capability, scope, arguments | TRUE | `registerTools` compared argument by argument (2, 27, 1, 1, 0, 3, 12, 4, 1, 4, 2 arguments); `ToolCaps`; `ToolScopes` |
| Annotations paragraph | TRUE | `toolHints`; `TestToolAnnotations` |
| Configuration (3 items) | TRUE | `settings.go:630` (`mcp_enabled` is a session-only key), `config.go:79` |
| Routes have no OpenAPI operations | TRUE | `docs/api/openapi.yaml` describes them in prose only |
| Checklist C3 "Every tool listed with its REST twin" | IMPRECISE | The table has no REST twin column. The twins are in `backend/internal/domain/capability/twins.go` (`Twins`, one row per tool) and are not cited |

## Gap list

1. The `Sec-Fetch-Site` half of the origin guard (see rule 5).
2. The value rule of each of the 18 keys (see rule 28). At least state the principle and cite
   `valueRules`; better, give the set or pattern per key.
3. The REST twin of each tool (C3).
4. A connection token is a machine credential here (`ConnectionAuth` sets `Machine` and the token's
   scopes), so `checked` and `toolFilter` hold it to `tickets:read` and `tickets:write` like a key.
   The Concepts entry "Tool scope" does not say which side of the line a connection token is on.
5. `RequireMFA` also refuses `403 password_change_required` (rule 11).
6. The `401` carries a `WWW-Authenticate` challenge (rule 9); a pointer to [[mcp-connections]] is
   enough.
7. `_at` accepts RFC 3339 with fractional seconds (`time.RFC3339Nano`), and an array's elements
   are judged under the array's key.

## Diagram check

- Tool call sequence: IMPRECISE in one place. `logCall` is drawn after the `200` is sent. It runs
  in `scoped`'s deferred function, before the result returns to the transport. Move it above
  `S-->>T: CallToolResult`. The rest matches.
- Chain flowchart: matches `ProtectMCP`. The origin box needs the `Sec-Fetch-Site` branch.

## Required fixes

1. Rule 5. Old: "A request with no `Origin` header passes." New: "A request with no `Origin` header
   passes, unless its method is not GET, HEAD or OPTIONS and it carries a `Sec-Fetch-Site` header
   that is not `same-origin` or `none`; that is refused the same way." Add
   `(src: backend/internal/server/origin_guard.go#originGuard.refuses)` and the spec citation for
   "MCP Interface". Mention it in Security note 1 and in the flowchart.
2. Rule 22. Old: "Each tool's description ends with "Who may call it:" and says who is mailed."
   New: "Each tool's description says who may call it, in a sentence that starts "Who may call it:".
   The five tools that write also say who is mailed."
3. Rule 28. After the list of 18 keys add: "Under each of these keys a string is left unwrapped only
   when it passes that key's own check, a fixed set or a pattern in `valueRules`; any other value is
   wrapped."
4. Add a REST twin column to the tool table, from `capability.Twins`, or untick C3.
5. Flow 1: move the `logCall` line above the result's return.
6. Gaps 4 to 6, one sentence each.

## What I could not check

- No Go test was run. Test bodies were read; that shows what a test asserts, not that it passes.
- Which capability cells let a requester reach each of the nine tools was taken from
  `TestToolsList_PerCaller`, not re-derived from `capability/table.go`.
- The "Who may call it" column of the tool table describes the object checks inside the doors
  (own tickets, in scope). Those were not traced; they belong to [[viewer-layer]] and the ticket
  notes.

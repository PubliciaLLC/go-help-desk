---
title: "Review: mcp-server (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: mcp-server (recheck)

Second-pass accuracy review of [[mcp-server]] at the pinned commit, after the note failed its first
review ([[mcp-server-review]]) and a fixer applied the findings. Reviewer: Fable. Zero-tolerance area
(MCP, machine credentials). Each first-round finding was checked against the code, and a new sample
was drawn, weighted to the text the fixer added: the `Sec-Fetch-Site` rule, the 18 value rules, the
REST twin column and the connection-token sentence.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Both WRONG rules of the first review (5 and 22) are fixed and
the new text is true in the code. The long addition to rule 28 was checked key by key against
`valueRules` and the constants behind it: all 18 are right. The new REST twin column matches
`capability.Twins` row for row. Two sentences the fixer added are IMPRECISE and need the small
rewrites below.

Counts: 52 new claims checked (21 in rule 28, 11 twin rows, 20 others), 0 wrong, 2 imprecise,
0 unverifiable. First-round findings: 6 of 6 applied, all true as applied.

Method: code read at the worktree HEAD. No Go test was run (the shared Postgres is in use by
another agent). Files opened: `server/server.go`, `server/origin_guard.go`, `server/mcp_origin.go`,
`server/mcp_challenge.go`, `middleware/auth.go`, `middleware/connection.go`, `mcp/server.go`,
`mcp/untrusted.go`, `mcp/envelope.go`, `mcp/envelope_test.go`, `capability/twins.go`,
`capability/tools.go`, `domain/connection/tokens.go`, `queries/oauth_connections.sql`, and the
constant declarations in `domain/ticket`, `domain/customfield` and `domain/sla`.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Rule 5: "a request with no `Origin` header passes" (WRONG) | rewritten | Yes. `originGuard.refuses`: with no `Origin`, a method that is not GET, HEAD or OPTIONS (`safeMethod`) and a `Sec-Fetch-Site` header whose value is not `same-origin` or `none` is refused; `wrap` answers `403 origin_not_allowed`. Security note 1 and the flowchart box say the same. One clause the fixer added at the end is IMPRECISE, see N3 |
| 2 | Rule 22: descriptions "end with" who may call, and all say who is mailed (WRONG) | rewritten | Yes. All 11 descriptions hold "Who may call it:"; the five write tools speak of mail (`add_reply` says "emails"); `TestToolDescriptions_NameWhoMayCall` asserts exactly that |
| 3 | Rule 28: the value rule of each of the 18 keys | added, in full | Yes, see N6 to N26 |
| 4 | REST twin column, or untick C3 | column added | Yes, see N27 to N37 |
| 5 | Flow 1: `logCall` drawn after the answer | moved | Yes. `scoped` calls `logCall` in its deferred function, before the result returns |
| 6 | Gaps 4 to 6: connection token as a machine credential; `password_change_required`; the challenge | added | Rule 11 and rule 9: yes. Concepts, "Tool scope": the machine part is true and the scope part is IMPRECISE, see N5 |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | An `Origin` must be the only one and equal `BASE_URL`'s origin, lower case, default port filled in; `null` refused (rule 5) | TRUE | `originPolicy.allows`, `canonicalOrigin` |
| N2 | No `Origin`: refused only for an unsafe method with a `Sec-Fetch-Site` that is not `same-origin` or `none` (rule 5) | TRUE | `originGuard.refuses`, `safeMethod` |
| N3 | "Every MCP message is a POST, so that second check applies to every message, and a missing `Origin` alone does not pass one." (rule 5) | IMPRECISE | The first half is true. The last clause can be read as "a POST with no `Origin` is refused", which is false: a POST with neither header passes, and that is every non-browser MCP client. The sentence before it states the rule exactly, so the clause adds only the risk of the wrong reading |
| N4 | A connection token is a machine credential (Concepts, "Tool scope") | TRUE | `ConnectionAuth` sets `Machine: true` |
| N5 | "its scopes come from its grant" (Concepts, "Tool scope") | IMPRECISE | The actor's scopes are the token's own: `LookupConnectionToken` selects `t.scopes` from `oauth_tokens`, not the grant's. A refresh that sends `scope` narrows the new access token below the connection's scopes (`Service.Refresh`: `scopes = scopeSet(read, write)`), so a token can hold `tickets:read` on a connection that holds both. A rebuild that reads the grant's scopes would hand a narrowed token write access |
| N6 | `id` and `_id` keys: unwrapped when a UUID (rule 28) | TRUE | `ruleFor`, `isUUID` |
| N7 | `_at` keys: `time.RFC3339Nano` (rule 28) | TRUE | `isTime` |
| N8 | An array's elements are judged under the array's key (rule 28) | TRUE | `wrapper.value` passes `key` down for `[` |
| N9 | `tracking_number` pattern | TRUE | `valueRules` |
| N10 | `priority`: four values | TRUE | `ticket.go` lines 17 to 20 |
| N11 | `link_type`: four values | TRUE | `ticket.go` lines 105 to 108 |
| N12 | `kind`: `system`, `custom` | TRUE | `ticket.go` lines 54, 55 |
| N13 | `level`: `category`, `type`, `item` | TRUE | `customfield.go` lines 44 to 46 |
| N14 | `scope_type`: the same set | TRUE | `scopeTypes` |
| N15 | `field_type`: four values | TRUE | `customfield.go` lines 15 to 18 |
| N16 | `body_format`: `plain`, `markdown` | TRUE | `ticket.go` lines 146, 147 |
| N17 | `description_format`: the same set | TRUE | `textFormats` |
| N18 | `source_channel`: five values | TRUE | `ticket.go` lines 172 to 176 |
| N19 | `mime_type` pattern | TRUE | `mediaType`, character for character |
| N20 | `detected_mime`: the same pattern | TRUE | `valueRules` |
| N21 | `sha256` pattern | TRUE | `valueRules` |
| N22 | `reputation_url` pattern | TRUE | `valueRules` |
| N23 | `outcome`: `met`, `breached` | TRUE | `sla/earlier.go` lines 14, 15 |
| N24 | `color`: three names or `#` and 3 to 8 hex digits | TRUE | `either(oneOf(...), matches(...))` |
| N25 | `reason`: the ten values | TRUE | `customfield.go` lines 155 to 164 and the literal `not_offered` |
| N26 | `field`: five values | TRUE | `valueRules` |
| N27 | Twin of `get_ticket` | TRUE | `Twins`: the ticket route and its replies, links and custom-fields routes |
| N28 | Twin of `list_tickets`, and the default scopes | TRUE | `GET /api/v1/tickets#?scope=visible`; "default scope" difference |
| N29 | Twin of `list_attachments` | TRUE | `Twins` |
| N30 | Twins of `list_categories` (three routes) | TRUE | `Twins` |
| N31 | Twin of `list_statuses` | TRUE | `Twins` |
| N32 | Twin of `list_ticket_fields` | TRUE | `Twins` |
| N33 | Twin of `create_ticket` | TRUE | `Twins` |
| N34 | Twin of `add_reply` | TRUE | `Twins` |
| N35 | Twin of `create_follow_up` | TRUE | `Twins` |
| N36 | Twin of `assign_ticket` | TRUE | `PATCH /api/v1/tickets/{id}#assignee` |
| N37 | Twins of `update_ticket_status` (four routes) | TRUE | `Twins` |
| N38 | The `401` carries a `Bearer` challenge when connections are on and `BASE_URL` gives an issuer (rule 9) | TRUE | `mcpChallenge`, `mcpChallengeValue` |
| N39 | `403 password_change_required` comes first in `RequireMFA` (rule 11) | TRUE | `RequireMFA`, `writePasswordChangeRequired` |
| N40 | The description sentence and the five mail texts (rule 22) | TRUE | `registerTools`; test body |
| N41 | The chain order (rule 4, flowchart) | TRUE | `ProtectMCP` read again |
| N42 | The switch: `404 not_found`, the text, `500 internal_error` (rule 8) | TRUE | `Server.mcpEnabled` |
| N43 | `scoped` order: actor, scope, object, declared; `%q`, cut to 64 (rules 16, 17) | TRUE | `checked`, `maxIdentifier = 64` |
| N44 | The scope refusal sentence (edge case 4) | TRUE | `checked` |
| N45 | A panic answers "internal error" and logs the stack (edge case 12) | TRUE | `scoped` |
| N46 | The log line's eight fields and three outcomes (rule 31) | TRUE | `logCall`, `ticketArgument` |
| N47 | The four credential kinds (rule 31) | TRUE | `viewer.go` lines 64 to 67 |
| N48 | 1 MiB, five streams, 64 (rules 12, 15, 25) | TRUE | `MaxRequestBody`, `MaxSSEStreamsPerActor`, `maxIdentifier` |
| N49 | 20 and 100 on MCP, 100 and 200 on REST (rule 26) | TRUE | `handler_tickets.go` lines 51, 52 |
| N50 | `ToolCaps` and `ToolScopes`, eleven each (rule 21, table) | TRUE | `tools.go` |
| N51 | `list_tickets` arguments: `status_ids` up to 20, `priority` one or up to 20, `source_channel` up to 20, `limit` 1 to 100 (table) | TRUE | `registerTools` lines 866 to 888 |
| N52 | Flow 1: `logCall` in the deferred call, before the result returns | TRUE | `scoped` |

## Gap list

1. The REST twin column names `capability.Twins` in its heading, but no citation points at it and
   `backend/internal/domain/capability/twins.go` is not in `code_sources`. A change to a twin would
   not flag this note as stale.
2. Rule 9 names `mcpChallenge` and cites only `RequireRole` and a test.
3. Edge cases 12 and 13 carry their question callout on the item's own line. The conventions put it
   below the item (the first review asked the same of [[api-keys]]).
4. The twin table does not carry the declared differences (`Twin.Differs`): for example that
   `description` and `body` are Markdown by default over MCP and plain over REST, and that
   `list_attachments` never returns a reputation. A rebuilder gets them from [[mcp-tools]] or not at
   all; a pointer is enough.

## Diagram check

- Tool call sequence: matches. `logCall` is now before the result's return.
- Chain flowchart: matches `ProtectMCP`. The first box now names `Sec-Fetch-Site`.

## Required fixes

1. Rule 5. Old: "Every MCP message is a POST, so that second check applies to every message, and a
   missing `Origin` alone does not pass one." New: "Every MCP message is a POST, so that second check
   applies to every message. A POST that carries neither header passes, which is what a client that
   is not a browser sends."
2. Concepts, "Tool scope". Old: "its scopes come from its grant, and it is held to the same tool
   scopes as a key." New: "its scopes are the token's own (`oauth_tokens.scopes`: the connection's
   scopes, or fewer when a refresh asked for fewer), and it is held to the same tool scopes as a
   key." Add a citation of `backend/queries/oauth_connections.sql:188`.
3. Add `(src: backend/internal/domain/capability/twins.go#Twins)` to the paragraph under the tool
   table and the file to `code_sources`. Add
   `(src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge)` to rule 9.
4. Move the two callouts of edge cases 12 and 13 to their own lines.

## What I could not check

- No Go test was run. Two test bodies were read (`TestToolDescriptions_NameWhoMayCall` and, by the
  first review, the rest).
- The "Who may call it" column describes object checks inside the doors; they were not traced here
  and belong to [[viewer-layer]].
- The UI file was not opened.

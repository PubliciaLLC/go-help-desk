---
title: "Review: capability-table"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: capability-table

Accuracy review of [[capability-table]] at the pinned commit. Zero-tolerance area (the heart of authorization): every numbered rule and edge case was checked, every number was recounted, and the whole 101-row table was compared with the code by script.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Every count is right. All 606 cells, all gates and the whole MCP tool column of "The whole table" equal the code. Six statements are imprecise; one of them (rule 28, the audit mask) would mislead a rebuilder and must be fixed.

Counts: 64 claims checked (29 rules, 9 edge cases, 20 counts and tables, 2 diagrams, 4 open questions) plus the 101-row table (606 cells, 101 tool entries, 101 meanings). 0 wrong, 6 imprecise, 0 unverifiable.

## Method

- An in-package test file was added through `go test -overlay` (nothing written to the worktree). It read `table`, `RouteCaps`, `Exceptions`, `ToolCaps`, `ToolScopes`, `Twins`, `Quirks`, `Profiles` and `settingDefault` and printed them. No database.
- A script parsed the 101 table rows of the note and compared each row, cell by cell (cell value, gate, "words of its own" mark) and the tool column, with the printed table: **0 differences in 101 rows**.
- `routePolicy` was counted with a script over `route_policy_test.go`.
- `go test ./internal/domain/capability/ ./internal/domain/viewer/ ./internal/middleware/` passed (no database). The server package tests were read, not run (another agent held the shared database).

## Recounts

| Number in the note | Recount | Result |
|---|---|---|
| 101 `Cap` constants, 101 rows | `len(table)` = 101; 101 `Name Cap = "..."` lines in `caps.go` | TRUE |
| 606 cells: 296 refused, 152 allowed, 16 own, 18 in scope, 58 session only, 45 gated, 21 no such door | exactly these (sum 606) | TRUE |
| 20 refused cells with words; no `NoSuchDoor` cell has words or a gate | 20; 0 | TRUE |
| 14 gate keys, by name | 14, the same names | TRUE |
| `settingDefault` has 17 keys (the 14 and three more) | 17; the three are `ticket_scope_enforced`, `sla_enabled`, `open_registration_enabled` | TRUE |
| `RouteCaps` 258 keys: 210 routes and 48 variants | 258, 210, 48 | TRUE |
| 63 Exceptions | 63 | TRUE |
| By class: `2xx` 15, `404:not_found` 15, `401` 6, `403:session_required` 6, `403:signup_disabled` 6, `403:reauth_required` 4, `404:unavailable` 3, `400:bad_request` 2, `409:ticket_closed` 2, `409:ticket_not_closed` 2, `403:forbidden` 1, `403:api_keys_not_allowed` 1 | exactly these | TRUE |
| `2xx` breakdown: 3 requester, 4 guest, 2 `assigned_to_me`, 6 catalogue | 3 + 4 + 2 + 6 = 15 | TRUE |
| `404:not_found`: 14 `/guest` keys and one key delete | 14 `EveryPersona` guest keys; `DELETE /admin/api-keys/{id}#other_key` for an admin machine credential | TRUE |
| 11 `ToolCaps`, 11 `ToolScopes`, the tool table | 11 and 11; every row of the note's table equals the two maps | TRUE |
| 11 Twins, 1 Quirk, 17 Profiles (by name) | 11, 1, 17, the same names in the same order | TRUE |
| 20 `capability.Require` calls in 9 files; per-file capabilities | 20 in 9: create_rules 2, reply_rules 2, service 6, statuses_with_counts 1, viewer_rules 1, doors 1, handler_attachments 2, handler_tickets 2, mcp/server 3; the capabilities named are right | TRUE |
| 2 `capability.Allowed` calls; no `RequireWith` outside the package | `reply_rules.go` (`TicketReplySilent`), `mcp/envelope.go` (tool filter); none | TRUE |
| `routePolicy` 210 rows: 28 public, 4 guest, 71 session, 107 machine | 210: 28, 4, 71, 107 | TRUE |
| 21 `always` and 3 `conditional` step-up rows; the three named | 21 and 3; `PATCH /admin/settings`, `PATCH /admin/users/{id}`, `PATCH /admin/webhooks/{id}` | TRUE |
| 71 of the 107 machine rows give no OAuth scopes | 71 rows have no `oauthScopes` | TRUE |
| CC column differs from requester in 13 rows, as listed | 13, the same rows and the same differences | TRUE |
| Nine tools on the requester column, eleven on staff | 9 and 11 once `all` and `tools/list` are left out, as the test does | TRUE |

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `PersonaOf` mapping; unknown kind is Anonymous | Rule 1 | TRUE | `capability.go#PersonaOf` | none |
| 2 | No row: `Refusal{ErrForbidden}`; else the cell of `PersonaOf(v, PartyNone)` | Rule 2 | TRUE | `capability.go#RequireWith` | none |
| 3 | A closed gate refuses with `ErrForbidden` and the cell's words before the cell's own answer | Rule 3 | TRUE | `open != nil && r.Gate != "" && !open(r.Gate)` is the first test after the lookup | none |
| 4 | `Yes`, `Own`, `InScope`, `Gated` pass; `SessionOnly` refuses a machine credential with `ErrSessionRequired`; the rest `ErrForbidden` | Rule 4 | TRUE | the `switch r.Cell` in `RequireWith` | none |
| 5 | `Require` is `RequireWith(v, c, nil)`; `Allowed` is `Require == nil` | Rule 5 | TRUE | `capability.go` | none |
| 6 | 20 calls in 9 files, 2 `Allowed`, no outside `RequireWith` | Rule 6 | TRUE | recount above | none |
| 7 | REST: `403 session_required` and `403 forbidden` with the cell's words or the two default sentences | Rule 7 | TRUE | `respond.go#handleError`; `middleware/auth.go#SessionRequiredMessage` | none |
| 8 | MCP: either refusal is a tool error with the cell's words, else the same two sentences | Rule 8 | TRUE | `mcp/server.go#storeErr`; `forbiddenMessage` is the same sentence | none |
| 9 | The CC column has no caller; 13 rows differ | Rule 9 | TRUE | no non-test use of `PartyCC` outside the package; recount above | none |
| 10 | Three rows have no route and no tool | Rule 10 | TRUE | `routes_test.go` `noDoor`: `mcp.use`, `mcp.tools.list`, `ticket.ccs.account_state`; none appears in `RouteCaps` | none |
| 11 | What a row must hold | Rule 11 | TRUE | `TestCapability_TableIsTotal`; `mcpNames` is the eleven tools plus `all` and `tools/list`; `pendingGates` is empty | none |
| 12 | Constants and rows are one set | Rule 12 | TRUE | `TestCapability_EveryConstantIsARow` | none |
| 13 | Nine and eleven tools; admin equals staff | Rule 13 | TRUE | `TestCapability_ToolsPerPersona` (leaves out `all` and `tools/list`) | none |
| 14 | Every gate is one `GateOpen` knows and has both states | Rule 14 | TRUE | the two tests exist and check this | none |
| 15 | The later capabilities of a key are "never a door"; cited to `TestRouteCaps_NoBodyCapIsADoor` | Rule 15 | IMPRECISE | The test holds only seven named capabilities (`neverADoor`) to never being a door. Seven other capabilities are a body capability of one key and the door of another: `fields.values.at_create`, `list.paging`, `ticket.create.item`, `ticket.create.priority`, `ticket.create.type`, `ticket.reply.internal`, `ticket.resolve`. An eighth body-only capability, `audit.requester_names`, is not in the test's list | Fix 2 |
| 16 | A variant's reach is its own AND its route's; how `ReachOf` reads cells; `AnonymousAs` | Rule 16 | TRUE | `routes.go#ReachOf`, `reachOfDoor`, `AnonymousAs` (two routes, both `Guest`) | none |
| 17 | `ObjectChecked` and `OutOfReach` (`404:not_found`) | Rule 17 | TRUE | `routes.go` | none |
| 18 | Router, `RouteCaps` and `routePolicy` name the same 210 routes | Rule 18 | TRUE | the two tests exist; 210 in both by count | none |
| 19 | Door and class agree; four routes are declared narrower | Rule 19 | TRUE | `TestCapability_RouteCapsAgreeWithRoutePolicy`; `narrowerThanRouter` has exactly the four routes named | none |
| 20 | Route policy counts | Rule 20 | TRUE | recount above | none |
| 21 | Four `guest` routes; seven base `/guest/` routes gated with a `404` Exception | Rule 21 | TRUE | `routePolicy`; `TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404` (`require.Equal(7, n)`). The guest cell of `ticket.read` is `own` carrying the gate, not `gated`; "gated on" is read loosely | none |
| 22 | `ToolCaps`, `ToolScopes`, the eleven | Rule 22 | TRUE | `tools.go` | none |
| 23 | `tools/list` filter; no tool capability gated for an MCP persona | Rule 23 | TRUE | `envelope.go#Server.toolFilter`; `TestToolCaps_NoToolCapIsGatedForAnMCPPersona` | none |
| 24 | 63 Exceptions and their fields; an Exception adds one class | Rule 24 | TRUE | `exceptions.go#Exception`, `Holds` | none |
| 25 | Every Exception is traced, real and needed | Rule 25 | TRUE | the three tests exist (the third was read, not run) | none |
| 26 | Each Twin names "the REST route keys whose door is the tool's capability" | Rule 26 | IMPRECISE | `TestTwins_NameRealRoutesAndToolsAndShareTheirDoor` asks that **one** of a Twin's routes has the tool's capability as its door. `get_ticket` names four routes; the door of `GET /tickets/{id}/links` is `ticket.links.read` and of `/custom-fields` is `fields.values.read`. `update_ticket_status` names the resolve, close and reopen routes too | Fix 3 |
| 27 | 14 gate keys | Rule 27 | TRUE | recount above | none |
| 28 | `GateOpen` "reads effective values", then a list of the special cases | Rule 28 | IMPRECISE (material) | The list leaves out `audit_mask_requester_names`. It is not a boolean: `gateOpenWith` reads it as a string and answers open when the value is not `"everywhere"`. A rebuilder who treats it as a boolean gets closed for `admin_log` and `ticket_log`, and `TestCapability_TheAuditMaskIsOpenWhereARequesterIsNamed` fails. Also `closed_reopen_policy` and `available_queue_roles` answer false for every persona but staff and admin | Fix 1 |
| 29 | 17 profiles by name | Rule 29 | TRUE | recount above | none |
| 30 | Edge cases 1 to 5 | Edge cases | TRUE | `TestRequire_Semantics` rows "unknown capability is refused", "zero viewer is refused", "session-only, machine", "a refused cell stays refused to a machine"; `TestRequireWith_TheGateOfTheCell` | none |
| 31 | Edge case 6: close words on requester, CC and staff | Edge cases | TRUE | the three cells are `refuse(closeWords)` | none |
| 32 | Edge cases 7 to 9 | Edge cases | TRUE | `TestPersonaOf`, `TestCapability_AccessorsAreReadOnly`, `TestToolsList_ACallToAToolNotListedIsStillRefused` exist | none |
| 33 | The types table; `Refusal.Error()` text | Data | TRUE | `capability.go` | none |
| 34 | How `row` spreads the tool and `Why` | Data | TRUE | `table.go#row` | none |
| 35 | Five named sentences, the generic one, and one own sentence | Data | TRUE | constants in `buildTable`; 2 + 2 + 3 + 3 + 3 + 3 + 3 + 1 = 20 cells | none |
| 36 | "The answers it produces on REST are `403 forbidden` (a refused, no-such-door or gate-closed cell ...)" | Interfaces, REST | IMPRECISE | Rule 6 of the same note says no production code calls `RequireWith`, so the table never answers for a closed gate at run time. A closed gate is answered by the door's own reader, in the door's own class (`404`, `401`, `403 signup_disabled`, `409`: the Exceptions) | Fix 4 |
| 37 | DESIGN's four class rules for the guard | Parity section | TRUE | DESIGN, "The capability table and the parity matrix (1.3.0)" | none |
| 38 | Every test named in "Adding a capability, a route or a tool" exists | Adding | TRUE | each `func Test...` found in the package the note implies | none |
| 39 | Open question 1: DESIGN's example names `ticket.custom_fields.write` and `list.available_queue` do not exist | Open questions | TRUE | DESIGN names both; `caps.go` has `fields.values.write` and `list.available` | none |
| 40 | Open question 2: no gate is read through the table at run time | Open questions | TRUE | no outside `RequireWith` | none |
| 41 | Open question 3: the code asks `Why` on every cell with a gate | Open questions | TRUE | `row`: `c.gate != ""` | none |
| 42 | Open question 4: nothing reads the CC column | Open questions | TRUE | claim 9 | none |

## The whole table

Script result: 101 rows in the note, 101 in the code, 0 rows differ in any of the six cells or the tool column. Notation checked: `N*` appears exactly on the 20 refused cells with words; a backquoted gate appears exactly on the 45 gated cells and on the gated `own` and `sess` cells (`ticket.read` guest, `account.api_keys.create` staff, `mcp.connect` four cells).

Meanings: all 101 were read against the routes that name each capability in `RouteCaps` (printed per capability, door and body separately). Every row of the `account.*` family (9 rows, `account.security` included), the `ticket.reply.*` rows (3) and `ticket.attach` was checked route by route.

- `account.security`: its seven routes are `PATCH /me/password`, `POST /me/mfa/enroll`, `POST /me/mfa/enroll/confirm`, `GET /me/passkeys`, `POST /me/passkeys/register/start`, `POST /me/passkeys/register/finish`, `DELETE /me/passkeys/{id}`. The meaning is right.
- `account.sessions.revoke`: the router's comment says "ends every session of this account, this one included, and leaves API keys alone". Right.
- `ticket.reply.public`, `ticket.reply.internal`, `ticket.reply.silent`, `ticket.attach`: right. `ticket.attach` is the door of both `POST /tickets/{id}/attachments` and `POST /guest/attachments`.
- The eight rows marked "Body:" are exactly the eight capabilities that are never a door in `RouteCaps`.

Two meanings are imprecise (counted above):

| Row | Note says | Code | Fix |
|---|---|---|---|
| `admin.other.session` | "... group members and scopes ..." | The session-only routes are the **writes** (`POST` and `DELETE` of `/admin/groups/{id}/members` and `/scopes`). `GET /admin/groups/{id}/members` and `/scopes` have the door `admin.other` and admit an admin key. Also covers `GET /admin/custom-fields/{id}/assignments` and the email template preview and test | "... group member and scope writes ..." |
| `admin.credentials.session` | "Issue a key, create, rotate or delete an OAuth client" | Also the door of the variant `DELETE /admin/api-keys/{id}#other_key` (revoking another person's key) | add "; revoke another person's key" |

## Gaps

1. Rule 28 (see claim 28): the audit mask's reading is missing. This is the one gap that would make a rebuild fail a test.
2. `Gates()`, `GateReads`, `ProfileTouches` and `SettingValue` (`gates.go`) are exported and used by the matrix. The note names none of them. `GateReads` is pinned by `TestCapability_GateReadsNamesEverySettingTheGateReads`.
3. `SplitKey` and the variant spelling (`#name` or `#?query=`) are used and never defined in the note. `TestCapability_VariantsHaveTheirRoute` and `TestRouteCaps_AVariantKeepsItsRoutesDoorUnlessItIsDeclared` are not named.
4. The note says `RouteCaps` has 258 keys and refers to [[route-map]] for the routes. The 48 variant keys and their doors are in neither note unless [[parity-matrix]] lists them; a rebuilder needs the list.
5. The `Why` text of each row is not in the note. It is data that `TestCapability_TableIsTotal` requires to be non-empty where `row` sets it, so any text passes; the exact words are not needed to rebuild.
6. `ticket.create.phone` is `sess` for staff and admin, but no code calls `Require` with it: `ChannelFor` refuses a machine credential with `400` (the two `400:bad_request` Exceptions). The note states the Exceptions and not that the cell has no `Require` caller.

## Diagram check

- Flowchart 1 (`RequireWith`): matches the code's order: row lookup, persona for `PartyNone`, gate, cell. The two REST answers and the MCP answer are right.
- Flowchart 2 (what holds what): every count on it is right (101, 210 and 48, 210, 11, 11, 63, 1).

## Required fixes

1. Rule 28, add after the `available_queue_roles` clause: "`audit_mask_requester_names` is not a boolean: it is open when the stored value is not `everywhere` (so `admin_log` and `ticket_log` open it); `closed_reopen_policy` and `available_queue_roles` are closed to every persona but staff and admin;".
2. Rule 15, old: "the rest are body capabilities (`BodyCaps`), read from the answer's body by the matrix and never a door." New: "the rest are the key's body capabilities (`BodyCaps`): for that key they never decide whether the call is let through. Eight capabilities are body capabilities only (the rows marked "Body:" in the table); a test holds seven of them (`neverADoor`; `audit.requester_names` is not in its list) to never being a door. Seven others are a body capability of one key and the door of another (`fields.values.at_create`, `list.paging`, `ticket.create.item`, `ticket.create.priority`, `ticket.create.type`, `ticket.reply.internal`, `ticket.resolve`)."
3. Rule 26, old: "each naming the REST route keys whose door is the tool's capability". New: "each naming the REST route keys the tool is compared with, at least one of which has the tool's capability as its door".
4. Interfaces, REST, old: "(a refused, no-such-door or gate-closed cell, with the cell's words or the generic sentence)". New: "(a refused or no-such-door cell, with the cell's words or the generic sentence; a closed gate is answered by the door's own setting reader, see rule 6 and the Exceptions)".
5. The two meanings in the table above.

## What I could not check

- The server package tests (`TestCapability_*` in `internal/server`, `TestRoutePolicy_*`, the parity tests) were read and not run this round, because another agent was running the suite on the shared database. The note's sentence that they "passed when run at the pinned commit without a database" is therefore not re-confirmed for the server package; it is confirmed for the capability package.
- The `Why` strings of the 63 Exceptions were not compared with the handlers they describe; `TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing` does part of that.

---
title: "Review: tags"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: tags

First accuracy review of [[tags]] at the pinned commit. Every numbered rule and edge case was
checked.

## Summary verdict

**PASS WITH FIXES.** One claim is wrong and two are imprecise.

1. The error list says a store failure answers `500 internal_error`. On five of the eight routes it
   does not. The handlers write their own codes (`list_failed`, `remove_failed`, `delete_failed`,
   `restore_failed`) and put the raw error text in the message.
2. Rule 9 cites a test for the API-key rule. That test uses no key. The chapter's own security note
   says so.
3. Two cross-references point at the wrong rule.

The writer's riskiest claims hold. `Resolve` goes on to an insert after any `GetByName` error
(Rule 5). Two concurrent creates of one new name break `tags_name_key`, nothing retries, and
`handleError` answers `500 internal_error` (edge case 7).

Counts: 38 claims checked, 1 wrong, 2 imprecise, 0 unverifiable.

Method: read `backend/internal/domain/tag/` whole, `tagstore.go` whole, `handler_tags.go` whole,
`backend/queries/tags.sql`, the tag routes in `Server.ticketRouter`, `Server.adminRouter` and
`Server.buildRouter`, `handleError`, and the OpenAPI operations `listActiveTags` and
`adminCreateTag`. Built a scratch database from every up file, read `tags` and `ticket_tags`, and
dropped it. No Go test was run this round; two test bodies were read.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The name is trimmed and lower-cased before lookup and storage | Rule 1 | TRUE | `Resolve`: `strings.ToLower(strings.TrimSpace(rawName))` | none |
| 2 | An empty name is `ErrValidation`, answered `400 bad_request` | Rule 2 | TRUE | `Resolve`; `respond.go` maps `tag.ErrValidation` to 400 `bad_request` | none |
| 3 | Lookup is an exact match | Rule 3 | TRUE | `tags.sql` line 11: `WHERE name = $1` | none |
| 4 | A name not found is created by the call that attaches it | Rule 4 | TRUE | `AddToTicket` calls `Resolve`, which calls `store.Create` | none |
| 5 | `Resolve` creates on any `GetByName` error | Rule 5 | TRUE | `if err == nil { ... }` then `return s.store.Create(ctx, name)`; no `errors.Is` test. `Store.GetByName` wraps every error the same way | none |
| 6 | A live tag is returned as it is; creating a live name returns it | Rule 6 | TRUE | `Resolve` returns `existing`; `handleAdminCreateTag` answers 201 | none |
| 7 | A deactivated tag: `403 tag_deleted` on the ticket route, `409 tag_deleted` on the admin route | Rule 7 | TRUE | `handleAddTicketTag` (403), `handleAdminCreateTag` (409). The cited test has the subtest "a deleted tag is still 403 tag_deleted" | none |
| 8 | The ticket tag routes are staff and administrator only | Rule 8 | TRUE | `RequireRole(admin, staff)` group in `ticketRouter`. The test covers list, add and the global list for a reporter; it does not cover remove | none |
| 9 | A key needs `tickets:write` to attach or remove and `tickets:read` to list; no `DenyMachineCredentials` | Rule 9 | **IMPRECISE** (citation) | The behaviour is true (`RequireResource(tickets)` on the subtree; no deny on the tag group). `TestTags_AreStaffOnly` uses sessions only: its four subtests are a reporter and "staff still can". It does not pin anything about a key | Drop the `test:` citation and add `> [!question] No test pins this for a key.` |
| 10 | A repeat attach is 201 and writes no second row | Rule 10 | TRUE | `tags.sql` line 31 `ON CONFLICT DO NOTHING`; primary key `(ticket_id, tag_id)` in the scratch database | none |
| 11 | A remove is 204 whether or not the tag was there, and works for a deactivated tag | Rule 11 | TRUE | `RemoveFromTicket` passes straight to the delete; `:exec` ignores the row count | none |
| 12 | A ticket's tags are listed by name, deactivated ones included | Rule 12 | TRUE | `tags.sql` lines 25 to 28: no `deleted_at` test, `ORDER BY t.name` | none |
| 13 | Deactivating keeps the first time; unknown id is 404 | Rule 13 | TRUE | `COALESCE(deleted_at, now())`; `SoftDelete` returns `ErrNotFound` for zero rows; `handleError` maps `tag.ErrNotFound` to 404 | none |
| 14 | Restore clears `deleted_at`; unknown id is 404 | Rule 14 | TRUE | `tags.sql` line 22; `Store.Restore` | none |
| 15 | `GET /tags`: staff and administrator, second factor; with `q` a prefix match, at most 20; without `q` every live tag | Rule 15 | TRUE | `server.go` line 925 to 928; `Search`; `tags.sql` line 8 `LIMIT 20`, line 2 no limit | none |
| 16 | `%` and `_` in `q` are wildcards | Rule 16 | TRUE | `Search` appends `%` to the unescaped text; the OpenAPI description says the same | none |
| 17 | Tags are flat | Rule 17 | TRUE | Scratch database: `tags` has `id`, `name`, `created_at`, `deleted_at` only | none |
| 18 | A tag change writes no audit entry | Rule 18 | TRUE | Neither `tag.Service` nor `handler_tags.go` holds or calls an audit store | none |
| 19 | Mixed case and padding are the same tag | Edge case 1 | TRUE | As rule 1 | none |
| 20 | Blank, tab or newline names are 400 | Edge case 2 | TRUE | `TestResolve_EmptyNameIsErrValidation` uses `""`, `"   "`, `"\t\n"` | none |
| 21 | A name of the wrong JSON type is 400 and names the field | Edge case 3 | TRUE | `decodeJSON`; the cited test exists | none |
| 22 | A deactivated name added by staff is 403 and stays deactivated | Edge case 4 | TRUE | `Resolve` returns before any write | none |
| 23 | An administrator creating a live name gets 201; the handler comment says 409 | Edge case 5 | TRUE | `handleAdminCreateTag` comment and body; OpenAPI `'201'`: "Either newly created or the active tag that already had this name" | none |
| 24 | An administrator creating a deactivated name gets `409 tag_deleted` | Edge case 6 | TRUE | `handleAdminCreateTag` | none |
| 25 | Two concurrent creates: the second breaks `tags_name_key`, no retry, `500 internal_error` | Edge case 7 | TRUE | Scratch database: `"tags_name_key" UNIQUE CONSTRAINT, btree (name)`. `respond.go` has no unique-violation branch, so the wrapped error reaches the final `internal_error`. The same holds on the admin create route | Say it applies to `POST /admin/tags` too |
| 26 | Deactivating a tag on five tickets leaves it on them and hides it from autocomplete | Edge case 8 | TRUE | Lines 25 and 8 | none |
| 27 | Deactivating twice is 204 both times | Edge case 9 | TRUE | `COALESCE` keeps the row count at 1 | none |
| 28 | Restoring a live tag is 204 | Edge case 10 | TRUE | The update matches the row by id alone | none |
| 29 | Removing a tag the ticket does not carry is 204 | Edge case 11 | TRUE | As rule 11 | none |
| 30 | Staff may tag a Closed ticket | Edge case 12 | TRUE | `handleAddTicketTag` reads no ticket state | none |
| 31 | The sequence diagram | Flows | TRUE | Matches `AddToTicket` and `Resolve` in order | none |
| 32 | The REST table: eight routes, who may call | Interfaces | TRUE | `ticketRouter`, `adminRouter` (`RequireResource(tags)`, administrator, second factor), `buildRouter` | none |
| 33 | `400 invalid_id` on the three id routes | Interfaces | TRUE | The three handlers | none |
| 34 | "`500 internal_error`: a racing create (edge case 7), and a store failure." | Interfaces, error list | **WRONG** | True for the two create paths only (`handleError`). `handleAdminListTags`, `handleListActiveTags` and `handleListTicketTags` answer `500 list_failed`; `handleRemoveTicketTag` answers `500 remove_failed`; `handleAdminDeleteTag` answers `500 delete_failed`; `handleAdminRestoreTag` answers `500 restore_failed`. Each passes `err.Error()` as the message | See fix 1 |
| 35 | No MCP tool for tags | Interfaces | TRUE | No tag tool in `backend/internal/mcp/server.go` | none |
| 36 | `TagInput.tsx` and `TagsPage.tsx` | UI | TRUE | Both files exist; `TicketDetailPage.tsx` line 738 renders `TagInput` for staff and administrators | none |
| 37 | "The concurrent create of one new name answers `500` (rule 7 and edge case 7)." | Open questions | **IMPRECISE** | Rule 7 is the deactivated-tag rule. The lookup rule is rule 5. "Audit actions written: none (edge case in rule 18)" has the same slip: rule 18 is a rule | Write "rule 5 and edge case 7" and "(rule 18)" |
| 38 | Security notes | Security notes | TRUE | As rules 8, 9 and 12 | none |

## Gaps a rebuilder would have to guess

1. **The five handler-local 500 codes** and the fact that their message is the raw error text. See
   claim 34. The raw text can carry a SQL error to the client, which is worth a `> [!question]`.
2. **The response body.** A tag is `id`, `name`, `created_at` and `deleted_at` (omitted when null),
   and every list is a bare JSON array (`tag.Tag`). The chapter does not list the fields.
3. **No length limit.** Neither the service nor the database limits the length of a name, and no
   character is refused. The chapter says the database does not check normalisation; it should
   say there is no length or character rule either.
4. **The admin create's own blank check.** `handleAdminCreateTag` answers `400 bad_request` with
   "name is required" before it reaches `Resolve`. The ticket route answers through `Resolve`
   with a different message. Same code, different words.
5. **Autocomplete order.** Both branches order by name. Not stated for the list without `q`.
6. **The partial index.** `tags_active_idx` on `(name) WHERE deleted_at IS NULL` serves the
   autocomplete. Belongs in [[data-tickets#tags]]; check it is there.

## Diagram check

The sequence diagram matches the code. Its caption states the two faults (any error treated as not
found; no retry) correctly.

## Required fixes

1. Error list, old: "`500 internal_error`: a racing create (edge case 7), and a store failure."
   New: "`500 internal_error`: a racing create (edge case 7), and any other store failure on the
   two create routes. `500 list_failed` on the three list routes, `500 remove_failed` on the
   ticket remove, `500 delete_failed` and `500 restore_failed` on the admin routes; these five
   carry the error's own text as the message. (src:
   backend/internal/server/handler_tags.go#Server.handleRemoveTicketTag)"
2. Rule 9: remove `(test: ...#TestTags_AreStaffOnly)` and add the "No test pins this" callout.
3. Open questions: "rule 7 and edge case 7" becomes "rule 5 and edge case 7". Events and audit:
   "(edge case in rule 18)" becomes "(rule 18)".
4. Add the response fields (gap 2).

## Open questions check

All four are real. The fourth is right that the comment is the stale one: the OpenAPI document and
the code agree on 201.

## Not checked

- No Go test was run.
- The behaviour of `TagInput.tsx` and `TagsPage.tsx` beyond their existence and where they render.

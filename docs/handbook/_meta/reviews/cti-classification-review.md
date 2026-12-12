---
title: "Review: cti-classification"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: cti-classification

First accuracy review of [[cti-classification]] at the pinned commit. Reviewed at zero tolerance
with its two sister notes, because its rules decide who may choose and see which level. Every
numbered rule and edge case was checked.

## Summary verdict

**PASS WITH FIXES.** No claim is wrong. Five are imprecise; each is a wording or citation fix.

The writer's riskiest claims hold:

- A reclassification is refused on a Resolved or Closed ticket unless the same request moves it to
  an open status (Rule 24). True in code. The cited test pins the refusal and the "leaves it
  finished" case, not the reopen case: see claim 31.
- The archived-pick check reads only the levels that changed, and a follow-up is exempt (Rules 10
  and 11). True for the service check. A requester's follow-up has its own, stricter rule: see
  claim 37.
- A requester's item is dropped with `not_offered` (Rule 16).
- A non-staff tree walk never reads the children of a retired parent (Rule 20).
- A key with `categories:write` can create, edit and delete nodes.

Counts: 62 claims checked, 0 wrong, 5 imprecise, 3 unverifiable.

Method: read `create_rules.go#ShapeCreate`, `ticket.Service` (`validateClassification`,
`doorPick`, `refuseArchivedPick`, `ValidateCTI`, `ValidatePatch`, `Update`, `ValidateReclassify`,
`classifyInTx`), `catalogue/tree.go`, `catalogue/catalogue.go`, `category/service.go`,
`categorystore.go`, `handler_admin_cti.go`, `handler_guest.go#guestPick`, `doors.go`,
`handleUpdateTicket`, `queries/categories.sql`, `CategoryExists`, `CTIIsCoherent` and
`ArchivedCTINode` in `queries/tickets.sql`, `routes.go`, the six cited migrations. Scratch
database for the foreign keys and indexes, dropped after. Tests run, all pass: `TestTreeFor*`,
`TestItemsOf`, `TestVisibleLevels` (domain/catalogue).

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Columns of the three tables; parents `NOT NULL`, `ON DELETE CASCADE` | Data | TRUE | `000001_init.up.sql` lines 31 to 52; `pg_constraint` | none |
| 2 | `name` has no uniqueness constraint | Data | TRUE | `pg_indexes`: primary keys and `types_category_id_id_key` only | none |
| 3 | 000069 adds `description text NOT NULL DEFAULT ''` with a 500-character CHECK on each table | Data | TRUE | lines 19 to 24 | none |
| 4 | 000013: `types_category_id_id_key`, `tickets_type_category_fk`, NO ACTION; no key ties an item to its type | Data | TRUE | lines 14 and 22; `pg_constraint` | none |
| 5 | Ticket keys are RESTRICT | Data | TRUE | lines 114 to 116 | none |
| 6 | `tickets` has indexes on `category_id` (000021) and `type_id` (000061); `items` has none on `type_id` | Data | TRUE, incomplete | `tickets_type_id_idx` is partial: `WHERE type_id IS NOT NULL` | say "partial" |
| 7 | Category required; "category_id is required" | Rules 1, 2 | TRUE | `ShapeCreate`: `refusedInput("category_id is required")` | none |
| 8 | Setup creates the first category only when none exists | Rule 3 | TRUE | `setupstore.Store.Run`: `AnyCategoryExists`, then `CreateCategory` | none |
| 9 | Names trimmed; blank is 400 `bad_request` | Rule 4 | TRUE | `category.Service` create and update of all three levels; `respond.go` | none |
| 10 | A type or item create checks its parent first; missing parent is 404 | Rule 5 | TRUE | `CreateTypeWithDescription` calls `GetCategory`; the store also maps the foreign key to `ErrNotFound` | none |
| 11 | The admin routes check the whole path | Rule 6 | TRUE | `verifyCTIPath`; used by the update and delete of a type and by every item route | see gap 3 |
| 12 | Type update ignores `category_id`; item update ignores `type_id` | Rule 7, Edge case 12 | TRUE | `handleUpdateType` reads `category_id` into a raw message and never uses it | none |
| 13 | Archive is `PATCH active`; children are left alone | Rule 8 | TRUE | `UpdateCategory` SQL updates one row | none |
| 14 | Nobody files under an archived node; the 400 names the level | Rule 9 | TRUE | `refuseArchivedPick`: `"%s_id is not an active %s"`; called from `validateClassification`, which every create runs | none |
| 15 | Nobody reclassifies into an archived node | Rule 10 | TRUE | `ValidateCTI` ends in `refuseArchivedPick(..., &current)` | none |
| 16 | Only the level being picked is checked | Rule 11 | TRUE | the category is checked only when it differs; `sameID` drops an unchanged type or item | none |
| 17 | Coherence: category exists, type in category, item in type, item needs a type | Rule 12 | TRUE | `CategoryExists`, `CTIIsCoherent` (`it.type_id = NULL` never matches) | none |
| 18 | "The answer is 400 `bad_request` with 'type_id and item_id must belong to the category and to each other'." | Rule 12 | **IMPRECISE** | That is the message of a reclassification and of an item mismatch. On a create through the door, `doorPick` runs first: a type of another category answers "type_id does not belong to category_id". An unknown category answers "category_id is not a category on this help desk" (a requester: "category_id is not an active category") | see Required fixes 1 |
| 19 | Classification is checked before a tracking number is taken | Rule 13 | TRUE | `create` calls `validateClassification` before `InTx`; `NextSeq` is inside it | none |
| 20 | "A requester's new ticket must name an active category and an active type." | Rule 14 | **IMPRECISE** | The type is optional: `doorPick` returns when `in.TypeID == nil`. The rule is "an active category, and an active type when it names one" | reword |
| 21 | Type always open to a requester; item only with `users_show_items` | Rule 15 | TRUE | `VisibleLevels`; test run passes | none |
| 22 | A requester's hidden item is dropped; warning `not_offered` for `item_id`; ticket created | Rule 16, Edge cases 1, 2 | TRUE | `ShapeCreate`: `case !v.Levels.Items`; the item is cut before any check, so a made-up id is never looked at | none |
| 23 | Staff choose any level and are never warned | Rule 17 | TRUE | `if v.IsStaff() { return out, nil }` | none |
| 24 | A guest's hidden level is not read; a malformed id for a shown level is 400 | Rule 18 | TRUE | `guestPick`, `optionalID` | none |
| 25 | Guest levels: types need guest submission and `guests_show_types`; items need `guests_show_items` too | Rule 19 | TRUE | `VisibleLevels`, guest arm | none |
| 26 | Non-staff get active nodes only; a list under a retired parent is empty; the walk never reads children it will not show | Rule 20 | TRUE | `TreeFor`: `activeOnly` for non-staff, so a retired category or type is never returned and its children never listed. `TypesOf`: returns before `ListTypes` when the category is inactive. `ItemsOf`: returns before `ListItems` when the type or its category is inactive. Tests run and pass | see gap 4 |
| 27 | Staff see archived nodes in the catalogue lists | Rule 21 | TRUE | `handleListPublicCategories` passes `IncludeInactive: true`, honoured for staff; `TypesOf` and `ItemsOf` list with `!staff`; MCP `list_categories` honours `include_inactive` for staff only | none |
| 28 | Reclassify is `PATCH` with `category_id`; replaces the whole classification; `type_id` alone has no effect | Rule 22, Edge cases 10, 11 | TRUE | `handleUpdateTicket`: `if body.CategoryID != nil { patch.CTI = &Classification{...} }` | none |
| 29 | Only staff and administrators reclassify; staff "in scope" | Rule 23 | TRUE | capability row `TicketReclassify`: refuse for guest, requester; `scope` for staff; `y` for administrators | none |
| 30 | Refused on Resolved or Closed, every role; 409 `ticket_closed`; a move to a finished status in the same request is refused; a move to an open status passes because the status step runs first | Rule 24 | TRUE | `validateOpenAfter`; `Update` runs status, assignment, classification, priority in that order in one transaction; `classifyInTx` checks again on the locked row; `respond.go` maps `ErrClosed` to 409 `ticket_closed` | none |
| 31 | The same, cited to `TestUpdateTicket_Reclassify_RefusedOnResolvedAndClosedHTTP` | Rule 24, Edge case 9 | **IMPRECISE** (citation) | The test pins the refusal for staff and administrators, and the refusal when the request leaves the ticket finished. The reopen-in-the-same-request case is a comment in the test, not an assertion. And whether a Closed ticket may be moved to an open status at all is the status rule's decision, not this check's | add a no-test callout for the exception; see Required fixes 3 |
| 32 | A change writes one `classified` entry and raises `ticket.classified`; no change writes nothing | Rule 25 | TRUE | `classifyInTx`: returns when `len(ev.Changes) == 0` | see gap 5 |
| 33 | A category change re-matches the SLA; a type or item change does not | Rule 26 | TRUE | `if was.CategoryID != t.CategoryID { s.rematchSLA(...) }` | none |
| 34 | Delete refusals: 409 `category_in_use`, `type_in_use`, `item_in_use`; count in the message; SLA records block a category; the foreign key maps to the same answer | Rule 27 | TRUE | `categorystore` delete functions; `respond.go` lines 383 to 392 | none |
| 35 | Category delete removes types, items, scopes, canned responses, SLA policies and assignments in one statement; each assignment audited in SQL | Rule 28 | TRUE | `DeleteCategory` CTE in `categories.sql`; cascades confirmed in `pg_constraint` (`sla_policies`, `canned_responses`, `group_scopes`, `types`, `items`) | none |
| 36 | Description: trimmed of white space and the byte order mark, counted in characters, 500 limit, NUL refused | Rules 29, Edge case 15 | TRUE | `cleanDescription`, `MaxDescription = 500` | none |
| 37 | "A follow-up of a closed ticket copies a classification that has been archived since. The follow-up is not refused for the archived level." | Edge case 7 | **IMPRECISE** | True for a staff or administrator follow-up (the cited test files as staff). A requester's or guest's follow-up drops an archived type or item silently (`followUpKeep`), and is refused when the category is archived (`requesterClassificationOpen`) | see Required fixes 2 |
| 38 | Plain text, a text node; most specific level shown | Rules 30, 31 | TRUE | `CtiDescription.tsx`; `mostSpecificDescription` walks item, type, category | none |
| 39 | Served with the row on the catalogue, admin routes and MCP | Rule 32 | TRUE | the store maps `Description` on every read; `TreeFor` returns the rows | none |
| 40 | Create, edit and archive write no audit entry | Rule 33 | TRUE | the handlers call the service and return; only the delete SQL writes `custom_field_detached` | none |
| 41 | A type of another category or an archived type from a requester is 400 | Edge case 3 | TRUE | the test's table has both cases and asserts 400 | none |
| 42 | An archived category from a requester is 400 | Edge case 4 | TRUE | `doorPick` | none |
| 43 | A staff member files under a retired type: 400 | Edge case 5 | TRUE | `reporter_limits_test.go` subtest "an archived type is closed to them, and to staff" | none |
| 44 | A ticket already in an archived type keeps it through an edit | Edge case 6 | TRUE | claim 16 | none |
| 45 | An item of another type on a reclassify is 400 | Edge case 8 | TRUE | `ValidateCTI` | none |
| 46 | A type or item may be created under an archived parent | Edge case 13 | TRUE | the service checks that the parent exists, not that it is active | none |
| 47 | Names may repeat | Edge case 14 | TRUE | claim 2 | none |
| 48 | Node state diagram | Flows | TRUE | see Diagram check | none |
| 49 | Create sequence diagram | Flows | TRUE | see Diagram check | none |
| 50 | Catalogue rows of the REST table | Interfaces | TRUE | `catalogueScope` asks a key for `tickets:read`; `requireSignedInOrGuestsEnabled`; operationIds present | none |
| 51 | Admin rows; a key with `categories:write` may create, edit and delete nodes | Interfaces, Security | TRUE | `RequireResource(ResourceCategories)` and no `DenyMachineCredentials` on any node route; `route_policy_test.go` rows `classMachine, categories:write` | none |
| 52 | MCP table; no MCP tool reclassifies | Interfaces | TRUE | `TicketReclassify` row has no tool; `handleListCategories` calls `TreeFor` | none |
| 53 | "All three are booleans, read with `admin.Service.GetBool`, so an absent row is `false`." | Configuration | **IMPRECISE** | On a request that builds a viewer they are read through `admin.Snapshot` (`viewerSettings`), where an absent row is false but a failed read answers 500. `GetBool` (through `levelsOf`) is the path of the guest follow-up and a few others, where a failed read is false | see Required fixes 4 |
| 54 | `guests_show_items` reads as off while types are off | Configuration | TRUE | `VisibleLevels` | none |
| 55 | The three switches are session-only | Configuration | TRUE | `settingPolicy` | none |
| 56 | Events and audit list | Events | TRUE | claims 32, 35, 40 | none |
| 57 | Levels are decided in one place | Security | TRUE | `VisibleLevels` is called by `finish`, `guestLevels` and `levelsOf` | none |
| 58 | A requester's ticket does not carry a hidden item | Security | UNVERIFIABLE | `FilterForViewer` not opened; the cited test name matches | none |
| 59 | Descriptions are public while guest submission is on | Security | TRUE | the catalogue routes admit a guest then | none |
| 60 | "Archived nodes are never offered for a new pick." | Rule 21 | UNVERIFIABLE | a claim about the forms; `NewTicketPage.tsx` and `ClassificationPanel.tsx` were not opened | none |
| 61 | The Item selector shows only when the server says so; a change of category clears type and item | UI | UNVERIFIABLE | same | none |
| 62 | Open questions 1 to 4 | Open questions | TRUE | each restates a verified fact (no `items.type_id` index, no CTI audit, the key's reach, the archived parent) | none |

## Gaps (what a rebuilder would have to guess)

1. **The refusal messages of a create.** See claim 18. The door has its own words, and they come
   first. List the four messages and when each is given.
2. **Follow-ups by role.** See claim 37. The note should state the requester rule here or link the
   exact rule in the follow-up chapter.
3. **Routes that do not use the path check.** The list and create of types under a category check
   the category only (the create by `GetCategory`; a list under an unknown category should be
   stated). The two group lists under a category and a type check nothing ([[cti-linked-groups]]).
4. **Unknown ids in the catalogue.** `TypesOf` treats an unknown category as active and then lists
   nothing; `ItemsOf` does the same for an unknown type. Both answer `200 []`, never 404. Worth one
   sentence, because a rebuilder might answer 404.
5. **The `classified` audit entry.** On a category change it also carries the SLA fields:
   `sla_policy_id` and `sla_record_id` before, and `sla_outcome`, `sla_policy_id`, `sla_record_id`
   after. The note says only "the ids before and after".
6. **The order of the description checks.** Length is tested before NUL, both after trimming.
7. **`sort_order`.** The lists' ordering (by `sort_order`, then what) is not stated.

## Diagram check

- State diagram: matches. Create sets `Active: true`; `PATCH active` moves both ways; a delete is
  refused while a ticket names the node, in either state. For a category an SLA record also blocks
  the delete; the caption could say so.
- Sequence diagram: matches `Server.CreateTicket` and `validateClassification`: `ShapeCreate`,
  `ValidateClassification` (`doorPick`, then `CategoryExists`, `CTIIsCoherent`, `ArchivedCTINode`),
  `CheckCreation`, `Routing`, `Create`. It leaves out `ResolveOnBehalf` and the tracking prefix
  read between the fields check and routing, which is fine for this note.

## Required fixes

1. Rule 12, last sentence. New: "The answer is 400 `bad_request`. A reclassification, and any item
   that does not fit, answers 'type_id and item_id must belong to the category and to each other'.
   A create through the door answers 'type_id does not belong to category_id' for a type of
   another category. An unknown category answers 'category_id is not a category on this help
   desk', or for a requester 'category_id is not an active category'." Cite
   `backend/internal/domain/ticket/service.go#Service.doorPick`.
2. Edge case 7. New: "A staff or administrator follow-up of a closed ticket copies a
   classification that has been archived since, and is not refused for the archived level. A
   requester's or a guest's follow-up drops an archived type or item, and is refused when the
   category is archived." Cite `backend/internal/server/handler_tickets.go#Server.followUpKeep`.
3. Rule 24 and Edge case 9: add "No test pins the reopen case; the cited test pins the refusals.
   Whether the status move itself is allowed is decided by the status rule
   ([[ticket-lifecycle]])."
4. Configuration, first paragraph. New: "All three are booleans. An absent row is `false`. A
   request that builds a viewer reads them in one `admin.Snapshot`, where a failed read answers
   500; the paths that call `levelsOf` read them with `GetBool`, where a failed read is `false`."
5. Rule 14: "an active category, and an active type when it names one".
6. Data, indexes: `tickets_type_id_idx` is partial (`WHERE type_id IS NOT NULL`).

## What I could not check

- `NewTicketPage.tsx`, `ClassificationPanel.tsx` and `FilterForViewer` were not opened.
- The server-package tests were read by name or by body, not run (review rules). The domain tests
  that pin the level and tree rules were run and pass.

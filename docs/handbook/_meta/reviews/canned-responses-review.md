---
title: "Review: canned-responses"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: canned-responses

Accuracy review of [[canned-responses]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run this round; test bodies were read. The constraint and cascade claims were probed on a scratch database (`hb_rev_wcp7`) built from the migrations, then dropped.

## Verdict

**PASS WITH FIXES.** 24 claims checked: 0 wrong, 3 imprecise, 0 unverifiable.

The rules are true, including the two the writer flagged as riskiest (rules 5 and 6). The fixes are omissions: PATCH replaces the whole record, and a key needs `tickets:read` on the picker route.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Template fields (rule 1) | TRUE | `cannedresponse.go#CannedResponse`. | none |
| 2 | Create and Update trim; blank refused (rule 2) | TRUE | `Service.Create`, `Service.Update`. | none |
| 3 | Type without category refused before the database (rule 3) | TRUE | `validateScope` runs before `store.Create`. | none |
| 4 | `sort_order` must fit 32 bits (rule 4) | TRUE | `validateSortOrder`. | none |
| 5 | `canned_responses_scope_chk` at 000012:14; composite FK `canned_responses_type_category_fk` on `(category_id, type_id)` to `types` at 000013:16 (rule 5) | TRUE | Migration lines as cited. Scratch database: a type with no category fails `canned_responses_scope_chk`; a type of another category fails `canned_responses_type_category_fk`; `\d` shows the FK referencing `types(category_id, id)`. | none |
| 6 | FK refusal mapped to `ErrUnknownScope`, answered `400 bad_request` (rule 6) | TRUE | `isUnknownScopeViolation`: SQLSTATE `23503` and one of the three constraint names; both handlers map `ErrValidation` and `ErrUnknownScope` to `400 bad_request`. `TestAdminCannedResponse_UnknownScopeIs400` read: unknown category, unknown type, type from another category, on create and update. | none |
| 7 | Availability rule (rule 7) | TRUE | `available`. | none |
| 8 | Picker order: sort order, then name (rule 8) | TRUE | `sortResponses`; name compared as Go strings (byte order, case-sensitive). | none |
| 9 | Hard delete at `canned_responses.sql:17` (rule 9) | TRUE | Line 17 is `DeleteCannedResponse :execrows`. | none |
| 10 | Deleting a category or a type removes scoped templates (rule 10) | TRUE | Scratch database: deleting the type removed the type-scoped row and kept the category and global rows; deleting the category removed both scoped rows. The composite FK has no ON DELETE action and does not block either delete. | Optional: say there are three foreign keys and the composite one has no cascade. |
| 11 | Admin routes need "the administrator role and a second factor" (rule 11) | IMPRECISE | `RequireMFA` refuses a session that has not passed a factor it owes, or owes a password change; a login that owes none passes, and key actors carry `MFAPassed: true`. The scope check and the role sentence are right (`RequireResource(canned_responses)`; `RequireRole` reads the actor's role). | "…the administrator role and a session that has passed any second factor it owes (`RequireMFA`)." |
| 12 | Picker route needs admin or staff; requester `403` (rule 12) | IMPRECISE | True as far as it goes (`RequireRole(RoleAdmin, RoleStaff)` gives `403 forbidden`). Unstated: the route is under `ticketRouter`, so a key also needs `tickets:read` (`route_policy_test.go` line 244 lists `keyScopes: tickets:read` and the same OAuth scope), and the per-ticket access check on `/{id}` applies before the handler. The REST row has the same omission. | Add the scope and the ticket-access sentence to rule 12 and to the REST row. |
| 13 | Body stored as typed; no placeholders (rule 13) | TRUE | `Service.Create`. | none |
| 14 | No audit entry, no event (rule 14) | TRUE | Neither the service nor the handler file references audit or a dispatcher. | none |
| 15 | Edge 1, 2 | TRUE | `TestService_Create` read: "empty name", "empty body", "type without category". | none |
| 16 | Edge 3 | TRUE | See claim 6. | none |
| 17 | Edge 8, 9 | TRUE | `TestService_Available` read. | none |
| 18 | Edge 12: update of an unknown id answers `404` | TRUE | `UpdateCannedResponse` is `:exec`, so no error; the reload returns `ErrNotFound`, wrapped with `%w`; `handleError` maps `cannedresponse.ErrNotFound` to 404. | none |
| 19 | Request fields for create and update (Interfaces) | IMPRECISE (omission) | The field list is right, but PATCH is a full replace, not a partial update: `handleAdminUpdateCannedResponse` builds the whole record from the body. A PATCH without `name` or `body` is `400`; one without `category_id` and `type_id` makes the template global; one without `sort_order` sets it to 0. A rebuilder would write a merge. | State it. |
| 20 | Errors list (Interfaces) | TRUE | `invalid_id`, `bad_request`, `not_found`, `list_failed`, `delete_failed` as in the handlers. The shared decoder's refusals also apply. | none |
| 21 | Capability cell `ticket.canned_responses` (Interfaces) | TRUE | `capability/caps.go`, `capability/routes.go`, `capability/table.go` (staff and administrator columns yes). | none |
| 22 | UI: scope options and the type sent only with a category | TRUE | `CannedResponsesPage.tsx` lines 41, 97, 110. | none |
| 23 | UI: picker filters by name, case-insensitive substring; inserts through `insertAtCursor` | TRUE | `ReplyComposer.tsx` lines 49 and 171. | none |
| 24 | No MCP twin | TRUE | No mention under `backend/internal/mcp`. The citation `mcp/server.go#sessionOwner` does not show it. | Re-cite. |

## Diagram

The sequence matches the code: the handler reads the ticket, calls `Available(t.CategoryID, t.TypeID)`, and the composer inserts with `insertAtCursor`. The filter runs in the browser, as drawn.

## Gaps a rebuilder would have to guess

1. PATCH is a full replace (claim 19). This is the one material gap.
2. A key on the picker route needs `tickets:read`, and the ticket must be visible to the caller (claim 12).
3. The admin list (`GET /admin/canned-responses`) is also ordered by sort order then name (`Service.List`); the note states the order only for the picker.
4. Create and update answer the row as re-read from the database, so `created_at` is the database's `now()`; update never changes `created_at`.
5. Name ordering is byte order, so upper case sorts before lower case.

## Open questions in the note

All three are real. For the second, DESIGN does say "at the cursor position (appended to the end when empty)"; the empty-editor behaviour of `insertAtCursor` was not checked by me either.

## Required fixes

1. Interfaces: add "PATCH replaces every field; an omitted field takes its zero value" with the three consequences in claim 19.
2. Rule 12 and the REST row: add `tickets:read` for a machine credential and the ticket-access check.
3. Rule 11: reword the second-factor phrase.
4. MCP citation: replace `sessionOwner`.

## What I could not check

- No Go test was run; the database tests cited in edge cases 4, 5 and 10 were replaced by the scratch-database probe, which showed the same outcomes.
- The frontend beyond the lines cited.

---
title: "Review: audit (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: audit (recheck)

Second-pass accuracy review of [[audit]] at the pinned commit, after the note failed its first review ([[audit-review]]). Reviewer: Fable. Zero-tolerance area (audit, authorisation). Each first-round finding was checked in the code, not in the first review. No database-backed Go test was run (another agent uses the shared database); every check below is a read of the code, the SQL or the migration.

## Verdict

**PASS WITH FIXES.** All six first-round fixes are in the note and each is true in the code. 20 new claims checked: 0 wrong, 1 imprecise, 0 unverifiable. The one imprecise sentence came in with the first review's own fix text (fix 6): the list of ticket entries that do not carry `ticketMap` leaves out `sla_restarted`. It is a one-clause change and does not send the note back.

## First-round findings

| # | First-round finding | Fixed | Is the fix true | Evidence |
|---|---|---|---|---|
| D1 (WRONG) | First diagram: root middlewares labelled "no refusal here" | yes | TRUE | The label now reads "origin guard (403 origin_not_allowed for a foreign Origin), identify caller, stamp provenance". `Server.buildRouter` in `backend/internal/server/server.go` installs `s.origin.wrap` before `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ActorLimit` and `Provenance`, in that order. `originGuard.refuses` in `backend/internal/server/origin_guard.go` refuses any request with an `Origin` header the policy does not allow, whatever the method; `originGuard.wrap` answers `403 origin_not_allowed` |
| R22 (IMPRECISE) | The diff goes to staff only while the change-history setting is on | yes | TRUE | Rule 22 now adds that a viewer who is sent a follow entry is always sent its diff. `handleListTicketAudit`: `if showDiff \|\| (showFollow && ticket.IsFollowAuditAction(e.Action))` |
| R9 (IMPRECISE) | The list of entries with no actor was not complete | yes | TRUE | Rule 9 now names a `connections_revoked` entry the server writes alone and the rows of migrations `000053` and `000072`. `passwordresetstore.go` builds the entry with no `ActorID`; `UserRevokedEntry` takes a nil actor "when the server decided it alone"; `000053` inserts `actor_id` NULL explicitly and `000072` leaves the column out |
| C-w (IMPRECISE) | Catalogue, `user` transactional row left out the connection service | yes | TRUE | The Writer cell now reads "userstore lifecycle, connection service and password-reset store (`connections_revoked`), `unlock` command; migration `000072`". Writers found: `userstore.go` (through `UserRevokedEntry`), `connection/grants.go` (twice), `passwordresetstore.go` |
| R2 (IMPRECISE) | `CreateAuditEntry` was listed as an insert "outside" `Store.Create` | yes | TRUE | Rule 2 now says `Store.Create` runs `CreateAuditEntry` and the three category-node deletes insert on their own. `Store.Create` calls `s.q.CreateAuditEntry`; the other three inserts are at `backend/queries/categories.sql` lines 34, 78 and 120; `TestAuditInsertsNameProvenance` requires `found == 4` and the three provenance columns on each |
| K1 (IMPRECISE) | "Ticket entries carry `ticketMap`" | yes | TRUE for every entry it names, IMPRECISE as a list | See new claim 10 |
| Gap 1 | `403 origin_not_allowed` missing from the error codes | yes | TRUE | The Interfaces paragraph now names it, "a GET included, before authentication". Both hold (see D1) |

## New claims

Weighted to the text the fixer added (claims 1 to 12), then a fresh sample of security and data-model claims.

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The origin guard answers before the caller is identified (Flows, first diagram; Interfaces) | TRUE | `Server.buildRouter`: `r.Use(s.origin.wrap)` precedes the three authentication layers | none |
| 2 | The guard refuses a GET that carries a foreign `Origin` (Interfaces) | TRUE | `originGuard.refuses`: the `Origin` branch does not look at the method; only the `Sec-Fetch-Site` branch is limited to unsafe methods | none |
| 3 | A viewer sent a follow entry is always sent its diff (rule 22) | TRUE | `handleListTicketAudit`, the condition quoted above; follow entries are left out by the query when `showFollow` is false | none |
| 4 | A password reset by email writes a `connections_revoked` entry with no actor (rule 9) | TRUE | `passwordresetstore.go`: the `audit.Entry` literal sets no `ActorID`; the comment says "no actor: nobody was signed in" | none |
| 5 | The rows of `000053` and `000072` have no actor (rule 9) | TRUE | `000053_unassign_deleted_assignees.up.sql`: `SELECT NULL, 'ticket', ticket_id, 'unassigned'`. `000072_api_keys_owner_cleanup.up.sql`: the column list is `(entity_type, entity_id, action, after)` | none |
| 6 | Four SQL inserts; `Store.Create` runs one; a test fails on a fifth or on a missing provenance column (rule 2) | TRUE | `grep 'INSERT INTO audit_log' backend/queries/*.sql` gives `audit.sql:5` and `categories.sql:34`, `78`, `120`; test body read | none |
| 7 | `connections_revoked` is written by the connection service in the change's transaction (catalogue) | TRUE | `connection/grants.go`: both calls are `au.Create(ctx, UserRevokedEntry(...))` on the transaction's audit store, and the error is returned | none |
| 8 | `reply_added` and `note_added` carry only `reply_id` and `internal` (Events and audit) | TRUE | `Service.addReply`: `auditEntry(actor.UserID, "ticket", ticketID, action, nil, map[string]any{"reply_id": reply.ID, "internal": internal})` | none |
| 9 | The bulk `unassigned` is written for a departing user or a deleted group and carries only `assignee_user_id` or `assignee_group_id` (Events and audit) | TRUE | `Service.UnassignForUser` and `Service.DeleteGroup`: `before` and `after` hold that one key each | none |
| 10 | "Most ticket entries carry `ticketMap` ... `reply_added`, `note_added`, `followed`, `unfollowed`, `custom_field_changed` and the bulk `unassigned` carry only their own keys" (Events and audit) | IMPRECISE | Every entry named is right. `sla_restarted` is not named and does not carry `ticketMap` either: `prev := map[string]any{"sla_record_id": ..., "sla_policy_id": ...}`, `next := map[string]any{"previous_sla_record_id": ...}` plus the new record and policy ids. All other ticket entries (`created`, both `assigned`, `status_changed`, `reopened`, `priority_changed`, `resolved`, `closed`, `classified` through `classificationMap`) do carry it | see required fix 1 |
| 11 | `custom_field_changed` carries `field_def_id`, `field_name`, `value_set`, never the value (Events and audit) | TRUE | `entriesForValueChange`: `{"field_def_id": ..., "field_name": ..., "value_set": value != ""}` | none |
| 12 | Follow entries carry their own keys (Events and audit) | TRUE | `followers.go`: `following`, plus `follower_user_id` when one person follows another, or `assignee_user_id` on the unfollow a reassignment causes. The note does not name the keys; see gap 1 | none |
| 13 | Admin router: administrator, passed second factor, then `RequireResource("audit")` (rule 18) | TRUE | `Server.adminRouter`: `RequireRole(user.RoleAdmin)`, `RequireMFA`; the route is `r.With(authmw.RequireResource(auth.ResourceAudit)).Get("/audit", ...)` | none |
| 14 | Ticket feed and history: `404` first for a ticket out of reach, then `403` for a requester (rule 21) | TRUE | `ticketRouter`: `requireTicketAccess` on the `/{id}` subtree, then a group with `RequireRole(user.RoleAdmin, user.RoleStaff)` holding `/history` and `/audit` | none |
| 15 | An entry with no `Via` takes the context's provenance; a bad door or kind is stored NULL (rule 4, second diagram) | TRUE | `Store.Create`, `provenanceColumns` | none |
| 16 | `created_at` is the Go clock, not the entry's own (rule 3) | TRUE | `Store.Create`: `CreatedAt: time.Now()` | none |
| 17 | Fixed values (Configuration): `TotalCap` 10,000; span 90 days plus an hour; `q` 200; paging 100 and 200; feed cap 500; batch 5,000; first sweep 2 minutes, then 24 hours; cap 36,525 | TRUE | `audit.go`, `handler_admin_audit.go#maxAuditQueryRunes`, `handler_tickets.go` (`restPageDefault, restPageMax = 100, 200`), `ticket/service.go#ticketAuditCap`, `auditstore.go#purgeBatchSize`, `auditretention.go`, `admin/settings.go#AuditRetentionMaxDays` | none |
| 18 | The cited SQL lines say what the rules say (rules 28, 29, 33, 37, 38) | TRUE | `audit.sql:15` names `SearchAuditLog`; `:34` is the `actor_id IN (` subquery; `:65` is `ORDER BY created_at DESC, id DESC`; `:128` is the `+ INTERVAL '0 seconds'` order; `:174` names `DeleteAuditLogBatch`; `:187` opens the materialised batch. `000001_init.up.sql:215` is `CREATE TABLE audit_log (` | none |
| 19 | `audit_mask_changed`: entity `setting`, derived id, `requester_name_mask` before and after, only on a real change (rule 17) | TRUE | `Server.auditMaskChange`: returns when `after == before`; the entry literal | none |
| 20 | UI: 50 a page, actor search from 2 characters, the entity type list, the masked-actor text, the three credential chips and the four door chips | TRUE | `AdminAuditPage.tsx` (`PAGE_SIZE = 50`, `ACTOR_MIN_QUERY = 2`, `ENTITY_TYPES`, "Requester (name hidden)"); `AuditProvenance.tsx`; the two cited test titles exist | none |

## Gap list

Still open from the first review, all minor; none makes a rule false:

1. The follow entries' keys (`following`, `follower_user_id`, `assignee_user_id`) are not stated. `following` is not allow-listed, so a self-follow entry's diff is sent as an empty object.
2. `Store.Create` discards a `before` or `after` map that cannot be marshalled and writes that side NULL with no error.
3. `provenanceColumns` also drops a credential kind with no id and an id with no kind. Rule 4 names only the unknown door and the unknown kind.
4. `all_connections_revoked` uses the nil UUID as its entity id.
5. An `offset` above 2,147,483,647 is clamped, not refused.
6. `saml_relinked` is written during sign-in with the account itself as actor.

## Diagram check

- First diagram: correct. The root step now names the origin guard first, which is the order in `Server.buildRouter`. The rest was correct in the first review and is unchanged.
- Second diagram: correct and unchanged.

## Required fixes

1. Events and audit, first bullet. Old: "`reply_added`, `note_added`, `followed`, `unfollowed`, `custom_field_changed` and the bulk `unassigned` (written for a departing user or a deleted group) carry only their own keys:". New: "`reply_added`, `note_added`, `followed`, `unfollowed`, `custom_field_changed`, `sla_restarted` and the bulk `unassigned` (written for a departing user or a deleted group) carry only their own keys:", and add to the key list that follows: "`sla_record_id`, `sla_policy_id` and `previous_sla_record_id` on `sla_restarted`;".

## What I could not check

- No database-backed test was run. Cited tests were read where a claim rested on them.
- The screenshot was not compared with the page (image lines under UI are managed by tooling and were left out of the review).
- The linked notes were not reviewed here.

---
title: "Review: audit"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: audit

Accuracy review of [[audit]] at the pinned commit. Reviewer: Fable. Zero-tolerance area (audit, authorisation). Every numbered rule and every edge case was checked against the code, and the cited test bodies were read. No database-backed Go test was run (another agent holds the shared database); the `audit` domain package tests, which need no database, were run and pass.

## Summary verdict

**FAIL**, narrowly. One WRONG statement, in the first sequence diagram: the root middlewares are labelled "no refusal here", and the origin guard in that chain refuses. A zero-tolerance note fails on one wrong claim. Everything a rebuilder would build from is otherwise right: the 39 rules hold, the catalogue recount gives 64 actions on 10 entity types, `shownKeys` and `searchSpellings` both have 80 entries and are the same set, and the retention, access, mask and immutability rules match the code and DESIGN.md.

Counts: 73 claims checked, 1 wrong, 5 imprecise, 0 unverifiable.

The fixes are five small text changes and one diagram label. The note needs no re-research.

## Method

- Catalogue: grepped every `Action:` field, every `auditEntry(` call, every `newEntry(` call, every `audit.Entry{` literal and every `INSERT INTO audit_log` in non-test Go, `backend/queries` and the up migrations, then resolved each variable action to its constants. Result by entity type: `ticket` 15, `custom_field` 15, `user` 13 (3 transactional, 10 best effort), `api_key` 2, `oauth_client` 3, `webhook` 4, `oauth_grant` 2, `oauth_connections` 1, `setting` 6, `email_template` 3. Total 64 names, 10 entity types. The note's table matches name for name.
- Allow-list: counted the `shownKeys` map literal (80 keys, no duplicate) and the `searchSpellings` slice (80). With underscores removed and sorted, the two lists are identical. No shown key trips `isSensitive`, so `SearchableKeys` returns 80.
- Search: ran one `jsonb_path_exists` call with the strict path shape `diffPath` builds, against literal JSON (no table touched). A number, a flag and a list under a searched key gave false; a string gave true, also when another key in the path was missing.
- Read `audit.go`, `search.go`, `provenance.go`, `auditstore.go`, `actions.go`, `queries/audit.sql`, `handler_admin_audit.go`, `audit_names.go`, the ticket feed and status-history handlers, `pageValues`, `routes.go`, `RequireResource`, `scope.go`, `provenance.go` (middleware), `origin_guard.go`, `actorlimit.go`, `auditretention.go`, the admin service readers, `settingPolicy`, every writer file, and DESIGN.md "Ticket Activity Feed", "Admin-Wide Audit View" and both "Audit" sections.

## Claims table

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| R1 | 64 action names on 10 entity types | TRUE | recount above | none |
| R2 | Every Go write goes through `Store.Create`; four SQL inserts in `backend/queries`; a test fails on a fifth; `000053` and `000072` inserted once | IMPRECISE | `TestAuditInsertsNameProvenance` requires `found == 4`. But `CreateAuditEntry` is the statement `Store.Create` runs, so it is not "outside it"; only the three category-node CTEs are | see required fix 5 |
| R3 | Store stamps `created_at` with the Go clock | TRUE | `Store.Create`: `CreatedAt: time.Now()` | none |
| R4 | Empty `Via` takes the context's provenance; none is NULL; a bad door or kind is stored NULL | TRUE | `Store.Create`, `provenanceColumns`; test body read | none |
| R5 | Where provenance is stamped at each root | TRUE | `Provenance`, `WithProvenanceVia(audit.ViaGuest)` in `routes.go`, `requestActor`, `schedulerContext`, `unlock.go` and `resetfactors.go` stamp `ViaCLI` | none |
| R6 | Three connection entries name their own provenance | TRUE | `clientRevokedEntry`, `refreshReusedEntry`, `codeReplayedEntry` set `ViaAPI`, `CredentialOAuthToken`, `&g.ID` | none |
| R7 | Transactional writers and the kinds listed | TRUE | `authstore.writeEntry`, `lifecycleWrite`, `unlock`, ticket `auditEntry` callers all return the error inside the transaction | none |
| R8 | Best-effort writers, detached with `context.WithoutCancel` | TRUE | `Server.writeAudit`; `ResetMFA`, `AdminRemovePasskey`, `RemoveOwnPasskey`, `AdminResetPassword`, `releaseAudit`, `RecordPasskeyCloneSuspected` and the SAML relink all detach; `passwordreset.Service` detaches before `Redeem` | none |
| R9 | Entries with no actor (the list) | IMPRECISE | Each listed case is true. The list is not complete: the `connections_revoked` entry the password-reset store writes has no actor, `UserRevokedEntry` takes a nil actor "when the server decided it alone", and the rows from `000053` and `000072` have a NULL actor | see required fix 3 |
| R10 | `Redact` keeps a key only when its normalised name is in `shownKeys` and its value is not a map or list; nil stays nil | TRUE | `redactMap`, `isContainer`, `normaliseKey` | none |
| R11 | Secret-looking keys show as `[redacted]`, allow-listed or not | TRUE | `isSensitive` is the first case in `redactMap`; fragments and suffixes match the note's list exactly | none |
| R12 | `shownKeys` has 80 entries; `subject` is not one | TRUE | recount; `ticketMap` writes `subject` | none |
| R13 | Both readers run every diff through `Redact` | TRUE | both handlers | none |
| R14 | `names`: six keys resolved, deleted user reads "Deleted account", batch lookups, failure drops names | TRUE | `auditNameFields`, `resolveAuditNames` | none |
| R15 | Actor naming, mask, deleted account, failed lookup | TRUE | `auditActorName`; `GetUserByID` has `deleted_at IS NULL` | none |
| R16 | Mask values, default `everywhere`, which view masks under which value | TRUE | `AuditMaskRequesterNames`, `masksRequestersIn`, `maskStatusHistory` | none |
| R17 | `audit_mask_changed` only on a real change; save and entry detached | TRUE | `auditMaskChange`, `saveAuditMask`; three test bodies read | none |
| R18 | Admin router, second factor, `RequireResource("audit")`; staff 403 on every credential | TRUE | `adminRouter`; test covers session, key, key with `audit:read`, two OAuth clients | none |
| R19 | `audit:read` only in the administrator's ceiling; no `audit:write` | TRUE | `ScopesForRole`, `writable`, `ParseScope` | none |
| R20 | Administrator sees every entity type, never scoped | TRUE | handler applies no scope | none |
| R21 | Ticket feed and history: staff and administrators; 404 then 403; `tickets:read`; guests have neither | TRUE | `ticketRouter` order: `requireTicketAccess`, then `RequireRole(admin, staff)` | none |
| R22 | Diff goes to staff only while `staff_can_view_ticket_change_history` is on | IMPRECISE | `handleListTicketAudit`: `showDiff \|\| (showFollow && ticket.IsFollowAuditAction(e.Action))`. A staff viewer who may see follow entries gets the diff of those entries with the change-history setting off | see required fix 2 |
| R23 | Admin view sends `credential_id`; ticket feed never | TRUE | the two view structs | none |
| R24 | `limit` default 100, clamp 200; `invalid_limit`, `invalid_offset` | TRUE | `pageValues`, `refusePaging`, `restPageDefault`, `restPageMax` | none |
| R25 | Trimmed text filters; NUL or invalid UTF-8 is 400 | TRUE | `parseAdminAuditQuery` | none |
| R26 | `via` closed set; UUID and RFC 3339 checks | TRUE | same | none |
| R27 | `q` at most 200 runes | TRUE | `maxAuditQueryRunes`, `utf8.RuneCountInString` | none |
| R28 | Exact-match filters; inclusive dates; `exclude_action` in the query | TRUE | `queries/audit.sql` | none |
| R29 | `q` literal substring over entity type, action, live actor name and email; requesters left out under the mask | TRUE | `likeLiteral`; the `actor_id IN` subquery | none |
| R30 | Details searched only with both bounds at most 90 days and an hour apart; 80 spellings; non-strings not searched | TRUE | `SearchesDetails`, `SearchableKeys`; jsonpath probe | none |
| R31 | `invalid_date_range`, `date_range_too_long`; without `q` any range | TRUE | reversed is checked before too long | none |
| R32 | `details_searched` always sent; `details_skipped_reason` | TRUE | response struct, `DetailsSkippedReason` | none |
| R33 | Order; `SearchAuditLogText` ordering | TRUE | `audit.sql` lines 65 and 128 | none |
| R34 | `limit + 1` rows; count stops at 10,001; `total_capped` always sent | TRUE | `Store.Search`, `CountCap: audit.TotalCap + 1` | none |
| R35 | Retention off by default; unset, zero, negative or unreadable keeps everything; above 36,525 read as 36,525 | TRUE | `AuditRetentionDays`. The note names no decider for the default, which is right: DESIGN says "The default is deliberate" and gives no name | none |
| R36 | PATCH refuses above the cap, null, string, fraction; accepts 0 and negatives; step-up | TRUE | handler; `TestAuditSettings_Validation` table; `settingPolicy` | none |
| R37 | Sweep timing, batches of 5,000, oldest first, `SKIP LOCKED`, cancellation between batches | TRUE | `runAuditRetention`, `DeleteOlderThan`, `DeleteAuditLogBatch` | none |
| R38 | No UPDATE; the retention batch is the only DELETE; nothing in the schema enforces it | TRUE | grep over queries, migrations and Go; see gap 4 for the foreign key | none |
| R39 | No export route, no MCP tool | TRUE | `routes.go`; no audit tool in `internal/mcp` | none |
| E1 to E10 | Edge cases 1 to 10 | TRUE | each test body read; values match (200 `é`, the two clock-change ranges, 10,000 and 10,001, the six bad `via` values) | none |
| E11 | Staff with the change-history setting off: no diff and no `names` | TRUE | the test plants a status entry; true for every entry except follow entries, see R22 | covered by fix 2 |
| E12, E13 | Retention 0, -1, forever; cancelled purge | TRUE | both test bodies read | none |
| E14 | `account_unlock` display | TRUE | `unlock.go` writes 11 keys; 2 contain "password", 3 more are not allow-listed | none |
| S1 to S6 | The six security notes | TRUE | each traced to the rule it restates and to DESIGN | none |
| C | Catalogue table, 64 names | TRUE | recount | none |
| C-w | Catalogue "Writer" column, `user` transactional row | IMPRECISE | `connections_revoked` is also written by the connection service (`grants.go`, twice, through `UserRevokedEntry`), which the row leaves out | see required fix 4 |
| K1 | "Ticket entries carry `ticketMap` ... plus what the action adds" | IMPRECISE | `reply_added` and `note_added` carry only `reply_id` and `internal`; `followed` and `unfollowed` carry `following` (not shown) and sometimes `follower_user_id` or `assignee_user_id`; `custom_field_changed` carries only its three keys. None of these carries `ticketMap` | see required fix 6 |
| K2 to K4 | API key, connection and setting entry contents | TRUE | `auditAPIKey`, `grantState`, `settingEntityID`, `emailTemplateEntityID` | none |
| N | "Not audited" list | TRUE | settings handler writes only the mask entry; DESIGN "Not audited" list | none |
| D1 | First sequence diagram | WRONG | see Diagram check | see required fix 1 |
| D2 | Second sequence diagram | TRUE | `Store.Create` | none |
| I1 to I5 | REST table, response shape, error codes, MCP none, UI | TRUE | capability ids in `caps.go`, route rows in `routes.go` (capability), `PAGE_SIZE = 50`, `ACTOR_MIN_QUERY = 2`, `ENTITY_TYPES`, `AuditProvenance` | none |
| F | Configuration list | TRUE | constants and `settingPolicy` | none |

## Diagram check

**First diagram (admin view request): one label is WRONG.** The step "identify caller, stamp provenance (no refusal here)" is false. The root chain in `server.go` runs the origin guard before authentication, and `originGuard.refuses` refuses any request that carries an `Origin` header the policy does not allow, a GET included, with `403 origin_not_allowed`. (The per-account rate limit in the same chain does not count a GET, so it does not refuse this request.) The rest of the diagram matches the code in order: `RequireRole`, `RequireMFA`, `RequireResource`; the parser's order (paging, text, `via`, `q` length, ids, dates, range); the mask read before the search; page query then count; `Redact` and the actor cache per entry; one names batch; the response fields.

**Second diagram (write path): correct.** `ProvenanceFrom(ctx)` only when `Via` is empty, then `provenanceColumns`, then the insert with `time.Now()`.

## Disagreements between DESIGN.md and the code that the note reports

All five open questions are real. Confirmed:

1. **Names in the diff.** DESIGN says "Only `status_id` (a status) and `assignee_user_id` (a user) are resolved" and that category, type, item and assignee-group ids "are neither written to audit entries nor allow-listed". The same paragraph then describes one query "for each of the category, type and item tables (`classified` entries)". The code allow-lists and resolves `category_id`, `type_id`, `item_id` and `follower_user_id` as well (`auditNameFields`, six keys), and `assignee_group_id` is allow-listed and written by `DeleteGroup`. The OpenAPI description of `listAdminAudit` says "each status and assignee id". Confirmed.
2. **`audit.Store` interface comment.** It says implementations "must not return errors for individual entry failures"; `Store.Create` returns the insert's error and every transactional writer relies on it. Confirmed.
3. **A change to `audit_retention_days` writes no entry**, while DESIGN calls shortening it "the one setting that destroys evidence". `handleUpdateSettings` writes an entry only for the mask. Confirmed.
4. **Entity type list on the page.** `ENTITY_TYPES` offers `group`, `sla_policy` and `category`, which no writer uses, and omits `setting`, `api_key` and `email_template`. Confirmed.
5. **`account_unlock` display.** `password_replaced` and `must_change_password` show as `[redacted]`. Confirmed.

## Gap list

What a rebuilder would still have to guess:

1. The root chain can refuse this route before the admin router: `403 origin_not_allowed`. The error-code paragraph under Interfaces names only `insufficient_scope`.
2. `Store.Create` discards a `before` or `after` map that cannot be marshalled: the entry is written with that side NULL and no error.
3. `provenanceColumns` also drops a credential kind that has no id, and an id with no kind, so the pair CHECK cannot fail. Rule 4 names only the unknown door and the unknown kind.
4. `audit_log.actor_id` is `REFERENCES users (id) ON DELETE SET NULL`. No query hard-deletes a user (accounts are soft-deleted), so rule 38 holds, but a hard delete of a user row would change audit rows. The note leaves this to the data note.
5. An `offset` above 2,147,483,647 is clamped, not refused.
6. `all_connections_revoked` uses the nil UUID as its entity id, and the site-icon entries use the key `site_icon`, which is not a settings key.
7. The follow entries' keys (`following`, `follower_user_id`) are not stated here; `following` is not allow-listed, so a follow entry's diff can be an empty object.
8. `saml_relinked` is written during sign-in with the account itself as actor; rule 9 does not say so.

## Required fixes

1. Flows, first diagram. Old: `R->>R: identify caller, stamp provenance (no refusal here)`. New: `R->>R: origin guard (403 origin_not_allowed for a foreign Origin), identify caller, stamp provenance`. Add `403 origin_not_allowed` to the error-code paragraph under Interfaces.
2. Rule 22. Old: "the diff goes to an administrator always and to staff only while `staff_can_view_ticket_change_history` is on; follow entries go to staff only while `staff_can_view_follow_audit` is on." New: "the diff goes to an administrator always and to staff only while `staff_can_view_ticket_change_history` is on; follow entries go to staff only while `staff_can_view_follow_audit` is on, and a viewer who is sent a follow entry is always sent its diff, whatever the change-history setting."
3. Rule 9. Old: "the three app-side connection revocations, and the console commands". New: "the three app-side connection revocations, a `connections_revoked` entry the server writes alone (a password reset by email, for example), the rows written by migrations `000053` and `000072`, and the console commands".
4. Catalogue, `user` transactional row, Writer column. Old: "userstore lifecycle, password-reset store, `unlock` command; migration `000072` (`api_keys_revoked`)". New: "userstore lifecycle, connection service and password-reset store (`connections_revoked`), `unlock` command; migration `000072` (`api_keys_revoked`)".
5. Rule 2. Old: "Outside it, four SQL statements in `backend/queries` insert into `audit_log`: `CreateAuditEntry` and the three category-node deletes". New: "Four SQL statements in `backend/queries` insert into `audit_log`: `CreateAuditEntry`, which `Store.Create` runs, and the three category-node deletes, which insert on their own".
6. Events and audit, first bullet. Old: "Ticket entries carry `ticketMap`: `id`, `status_id`, `priority`, `subject` (subject never shown), plus what the action adds:". New: "Most ticket entries carry `ticketMap`: `id`, `status_id`, `priority`, `subject` (subject never shown), plus what the action adds. `reply_added`, `note_added`, `followed`, `unfollowed`, `custom_field_changed` and the bulk `unassigned` carry only their own keys:".

## What I could not check

- No database-backed test was run. Each cited test was read, not executed.
- The screenshot was not compared with the page.
- The wording of the linked notes ([[data-audit]], [[followers-and-activity]], [[settings-keys]]) was not reviewed here.

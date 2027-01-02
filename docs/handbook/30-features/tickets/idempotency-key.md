---
title: Idempotency-Key
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/idempotency.go
  - backend/internal/database/ticketstore/idempotency.go
  - backend/queries/idempotency_keys.sql
  - backend/internal/database/migrations/000087_idempotency_keys.up.sql
  - backend/internal/database/migrations/000087_idempotency_keys.down.sql
  - backend/internal/server/doors.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/mcp/server.go
  - backend/cmd/server/idempotency_sweep.go
  - frontend/src/lib/idempotencyKey.ts
  - frontend/src/api/tickets.ts
  - frontend/src/pages/NewTicketPage.tsx
  - frontend/src/components/ticket/ReplyComposer.tsx
design_sections:
  - "Idempotency-Key (1.3.0)"
migrations: ["000087"]
openapi_tags: [Tickets]
aliases: [idempotency key, safe retries, Idempotent-Replayed]
---
# Idempotency-Key

A client that sent a ticket or a reply and did not hear back (a timeout, a dropped connection, a proxy that retried, a double click, `500 outcome_unknown`) cannot tell whether it was saved. An optional key makes the retry safe: the same key with the same request returns what the first request made and writes nothing. The key is read on two REST routes, on two MCP tools and by two forms of the web app. It is not read anywhere else.

**Spec:** `DESIGN.md`, section "Idempotency-Key (1.3.0)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the key's form and the four doors that read it; the claim row and its transaction; what a replay answers, what it spends and what it refuses; the 24 hour life and the hourly sweep; migration 000087 and the `idempotency_keys` table; the `outcome_unknown` caveat; the web app's key handling; the error codes.
Out: the guest form and the guest link page, which take no key (see rule 24 and [[guest-access]]). The create and reply rules themselves, which are in [[ticket-submission-by-role]] and [[ticket-lifecycle]]. Copy recipients, which are in [[copy-recipients]]. The transaction runner, which is in [[transactions-and-atomic]].

## Concepts

- **Key**: a string the client chooses, 1 to 128 visible ASCII characters, opaque to the server. A random UUID is the intended value.
- **Scope**: the door a key belongs to, one of four strings: `tickets.create`, `tickets.reply`, `mcp.create_ticket`, `mcp.add_reply`. REST and MCP hash different shapes of the same request, so they are separate key spaces. (src: backend/internal/domain/ticket/idempotency.go#ScopeCreate) (src: backend/internal/domain/ticket/idempotency.go#ScopeReply) (src: backend/internal/domain/ticket/idempotency.go#ScopeMCPCreate) (src: backend/internal/domain/ticket/idempotency.go#ScopeMCPReply)
- **Claim**: the row in `idempotency_keys` that records a key, written as the first statement of the transaction that makes the ticket or the reply. (src: backend/internal/domain/ticket/idempotency.go#claim)
- **Replay**: an answer built from the ticket or reply an earlier request with the same key made, read now and shaped for the caller now.
- **Request hash**: a SHA-256 over the scope, the ticket in the path and the decoded request. The key is not part of it. (src: backend/internal/domain/ticket/idempotency.go#NewRequestKey)

## Data

| Table | Role here | Data note |
|---|---|---|
| `idempotency_keys` | one row per (account, scope, key): the request hash, the ticket id and, for a reply, the reply id; written by the claim, read by the replay lookup, deleted by the sweep | [[data-tickets#idempotency_keys]] |

Columns of `idempotency_keys` (migration 000087):

| Column | Type | Null | Default | Constraint |
|---|---|---|---|---|
| `user_id` | uuid | no | none | part of the primary key |
| `scope` | text | no | none | part of the primary key |
| `key` | text | no | none | part of the primary key; `CHECK (char_length(key) BETWEEN 1 AND 128)` |
| `request_hash` | bytea | no | none | `CHECK (octet_length(request_hash) = 32)` |
| `ticket_id` | uuid | no | none | none |
| `reply_id` | uuid | yes | none | set for the reply doors, null for a create |
| `created_at` | timestamptz | no | `now()` | read by the sweep |

The primary key is `(user_id, scope, key)`. One index, `idempotency_keys_created_at` on `created_at`, serves the sweep. There are no foreign keys. (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:27) (test: backend/internal/database/migration_000087_idempotency_keys_test.go#TestMigration087_IdempotencyKeys)

## Rules

1. Two REST routes read the `Idempotency-Key` header: `POST /api/v1/tickets` and `POST /api/v1/tickets/{id}/replies`. Two MCP tools read an `idempotency_key` argument: `create_ticket` and `add_reply`. No other route or tool reads one, and every other tool refuses the argument as an undeclared argument. (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) (src: backend/internal/server/handler_tickets.go#Server.handleAddReply) (src: backend/internal/mcp/server.go#idempotencyKeyArg) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_IgnoredOnOtherRoutes) (test: backend/internal/mcp/idempotency_test.go#TestTools_IdempotencyKeyIsAnOptionalStringArgument)
2. The key is optional. A request without one writes no `idempotency_keys` row and behaves as it did before 1.3.0: a nil claim writes nothing. (src: backend/internal/domain/ticket/idempotency.go#claim) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_WithoutTheHeaderNothingChanges) (test: backend/internal/domain/ticket/idempotency_test.go#TestCreate_WithoutAClaimIsUnchanged)
3. A key is valid when it has 1 to 128 characters and every one is visible ASCII (0x21 to 0x7E). The check runs byte by byte, so a space, a control character or any non-ASCII letter makes it invalid. (src: backend/internal/domain/ticket/idempotency.go#ValidIdempotencyKey) (test: backend/internal/domain/ticket/idempotency_test.go#TestValidIdempotencyKey)
4. On REST the header is read before the body. A header that is empty, longer than 128 characters, holds another character, or is sent twice (even with the same value twice) is refused `400 invalid_idempotency_key` with the message "Idempotency-Key must be 1 to 128 visible ASCII characters". An absent header is no key. (src: backend/internal/server/doors.go#readIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#ErrInvalidIdempotencyKey) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_MalformedIs400BeforeTheBody)
5. On MCP the argument is a string. An absent argument or a JSON `null` is no key. A value that is not a string is a tool error "invalid idempotency_key". A string that is not a valid key is a tool error in the words REST uses. `add_reply` checks the form before it looks the ticket up. (src: backend/internal/mcp/server.go#idempotencyKeyArg) (src: backend/internal/mcp/server.go#optionalString) (test: backend/internal/mcp/idempotency_test.go#TestTools_MalformedIdempotencyKeyIsRefusedBeforeAnything) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_HandsTheDoorTheKeyAndTheHashOfTheArguments)
6. A key belongs to the account the request acts as and to the scope. The primary key is `(user_id, scope, key)`, so another account with the same key makes its own ticket, and a browser session, an API key and an OAuth client of one account share the key. (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:27) (src: backend/internal/server/doors.go#Server.lookupKey) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_OtherAccountSameKeyMakesItsOwn) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_SessionAndAPIKeyOfOneAccountShareTheKey) (test: backend/internal/database/ticketstore/idempotency_test.go#TestClaimIdempotencyKey_OtherAccountOrScopeIsIndependent)
7. The request hash is SHA-256 over the scope, a NUL byte, the ticket id, a NUL byte and the JSON of the decoded request. The ticket id is the nil UUID for a create and the ticket in the path for a REST reply. On REST the request is the decoded body struct, so key order and spacing in the client's JSON do not count. (src: backend/internal/domain/ticket/idempotency.go#NewRequestKey) (src: backend/internal/server/doors.go#idempotencyRequestKey) (test: backend/internal/domain/ticket/idempotency_test.go#TestNewRequestKey_HashCoversDoorTicketAndRequest) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_KeyOrderAndSpacingAreTheSameRequest)
8. On MCP the hashed request is the call's arguments as sent, without `idempotency_key` and, for a reply, without `ticket_id`. A reply is hashed with the id of the ticket the call resolved, so naming the ticket by id or by tracking number is the same request. (src: backend/internal/mcp/server.go#idempotencyKeyArg) (src: backend/internal/mcp/server.go#Server.handleAddReply) (test: backend/internal/server/mcp_idempotency_test.go#TestAddReplyTool_IdempotencyKeyReplaysAndReusedIsRefused)
9. The create door looks the key up after the create shape rules (`ShapeCreate`) and the check that a user is behind the credential, and before the classification check, the custom field check, the on-behalf resolution, the tracking prefix and routing. A key whose row has the same hash replays. A key whose row has another hash is refused. A key with no row is claimed in the create's own transaction. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.lookupKey)
10. The reply door looks the key up after the access check, the copy shaping and `ShapeReply`, and before the copy row's hourly charge (`cc-reply`) and the requester's hourly charge (`requester-reply`). The key is looked at only for a caller that has an account. (src: backend/internal/server/doors.go#Server.AddReply) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplaySpendsNoCopyReplyUnit)
11. The claim is `INSERT ... ON CONFLICT DO NOTHING`. One row written is a new key. Zero rows is `ticket.ErrIdempotencyKeyTaken`, and the transaction rolls back. (src: backend/queries/idempotency_keys.sql:9) (src: backend/internal/database/ticketstore/idempotency.go#Store.ClaimIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#claim) (test: backend/internal/database/ticketstore/idempotency_test.go#TestClaimIdempotencyKey_ASecondClaimOfTheSameKeyIsRefused)
12. The claim is the first statement of the change's transaction (`ticket.Atomic`): before a create plans a copy, draws a tracking number or takes a lock, and before a reply's closed re-check and reopen. The key therefore exists exactly when the ticket or the reply does: a change that does not commit takes its key with it. (src: backend/internal/domain/ticket/service.go#Service.Create) (src: backend/internal/domain/ticket/service.go#Service.AddReply) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (test: backend/internal/domain/ticket/idempotency_test.go#TestCreate_ATakenKeyRollsBackAndSpendsNoTrackingNumber) (test: backend/internal/domain/ticket/idempotency_test.go#TestAddReplyClaimed_AFailureAfterTheClaimLeavesTheKeyFree) (test: backend/internal/database/idempotency_atomic_test.go#TestCreate_AFailureAfterTheClaimTakesTheClaimWithIt)
13. A request whose key is still held by a transaction that has not ended waits: Postgres's unique index makes the second claim block until the first ends, then insert (the first rolled back) or do nothing (it committed). After a taken claim the door reads the row again and replays, or refuses the key as another request's. There is no `409`. (src: backend/queries/idempotency_keys.sql:9) (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.AddReply) (test: backend/internal/database/ticketstore/idempotency_test.go#TestClaimIdempotencyKey_WaitsForAnInFlightClaim) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ConcurrentDuplicatesMakeOneTicket) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ConcurrentDuplicateRepliesMakeOneReply)
14. The same key with the same request replays: the answer is `201` with the header `Idempotent-Replayed: true`. A first answer carries no such header. The body is the ticket or reply as it is now, shaped for the caller as any answer is, and carries no `warnings`. (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) (src: backend/internal/server/doors.go#idempotentReplayedHeader) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_CreateTwiceMakesOneTicketAndReplaysIt) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplyTwiceMakesOneReply)
15. On MCP a replay is the same JSON object with `"replayed": true` among its members. A first answer has no `replayed` member. (src: backend/internal/mcp/server.go#replayedAnswer) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_ReplayedIsInTheAnswerOnlyOnAReplay) (test: backend/internal/server/mcp_idempotency_test.go#TestCreateTicketTool_IdempotencyKeyReplays)
16. The same key with another request is refused `422 idempotency_key_reused` with the message "this Idempotency-Key was already used for a different request", and nothing is written. The request differs when the hash differs: another body, or, for a reply, another ticket. On MCP the refusal is a tool error with the same words. (src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/domain/ticket/idempotency.go#ErrIdempotencyKeyReused) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_DifferentBodyIs422) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplyKeyOnAnotherTicketIs422) (test: backend/internal/mcp/idempotency_test.go#TestCreateTicketTool_ReusedKeyIsRefusedInTheWordsOfREST)
17. A create replay reads the ticket by id, requires that the caller may still open it (`Access`), and shapes it with `FilterForViewer`. A ticket that is gone, or that the caller can no longer open, is `404 not_found`, as a `GET` would answer. (src: backend/internal/server/doors.go#Server.replayCreate) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayOfATicketTheCallerCanNoLongerOpenIs404) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayOfATicketThatIsGoneIs404)
18. A reply replay reads the reply by id and shapes it with `ReplyFor` for the viewer the reply door shaped (a copy's included). A reply the viewer cannot hold (an internal note for somebody who may no longer read the notes), or one that belongs to another ticket, is `404 not_found`. (src: backend/internal/server/doors.go#Server.replayReply) (src: backend/internal/database/ticketstore/idempotency.go#Store.GetReplyByID) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")
    > [!question] No test pins the 404 of a reply replay (a reply that was deleted or that the viewer can no longer read). The create replay's 404 is pinned; the reply's is read from the code only.
19. A replay writes, audits, announces and mails nothing, and spends no on-behalf unit and no copy-reply unit, because the lookup comes before the budgets. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.AddReply) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayMailsNobody) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplaySpendsNoOnBehalfUnit) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplaySpendsNoCopyReplyUnit)
20. A replay still counts against the per-account write budget. The budget middleware (`ActorLimit`) runs before the handler and counts every non-read request of a fully signed-in account, with `ACTOR_RATE_LIMIT_PER_MINUTE` (default 300 a minute, 0 is off) as the limit, kept apart for a session and for a machine credential. The same middleware guards `/mcp`. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/server/server.go#Server.buildRouter) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")
    > [!question] No test pins that a replay spends a unit of the write budget. The code path is the middleware order alone. See [[rate-limits]] and [[env-vars]].
21. A duplicate that arrives while the first request is still running may already have spent a unit of a budget that is charged before the transaction (the on-behalf and copy-reply budgets). The unit is not given back. (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")
22. A refused or failed request leaves no key, so the corrected request may use the same one. (src: backend/internal/domain/ticket/idempotency.go#claim) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ARefusedRequestStoresNothing) (test: backend/internal/domain/ticket/idempotency_test.go#TestCreate_ATakenKeyRollsBackAndSpendsNoTrackingNumber)
23. A key is remembered at least 24 hours (`ticket.IdempotencyKeyTTL`, a constant and not a setting). An hourly housekeeping step deletes keys whose `created_at` is older than that, oldest first, 5,000 to a statement, skipping rows a transaction holds locked. A lookup does not filter by age, so a key that the sweep has not yet removed still replays, and after the sweep removes it the same key makes a new ticket or reply. (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (src: backend/internal/database/ticketstore/idempotency.go#IdempotencySweepBatch) (src: backend/queries/idempotency_keys.sql:25) (src: backend/cmd/server/idempotency_sweep.go#sweepIdempotencyKeys) (test: backend/internal/domain/ticket/idempotency_test.go#TestSweepExpiredIdempotencyKeys_TheCutoffIsTheTTLAgo) (test: backend/internal/database/ticketstore/idempotency_test.go#TestDeleteExpiredIdempotencyKeys_DeletesOnlyOlderThanTheCutoffInBatches)
24. The guest form (`POST /api/v1/guest/tickets`) and the guest link page take no key. They do not read the header, even a malformed one, and write no row. (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_IgnoredOnOtherRoutes)
25. After `500 outcome_unknown` (a COMMIT that failed with an unknown outcome) the same request with the same key either returns what was saved or saves it once. (src: backend/internal/server/respond.go#handleError) (src: backend/internal/domain/ticket/idempotency.go#claim) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_AfterOutcomeUnknownTheRetryIsSafe)
26. What a key makes is the ticket (its SLA record included) or the reply. A ticket's custom field values are written after the commit, so a replay of a ticket whose first request committed but did not get that far returns `201` for the ticket as it is, without them and without saying so. A create whose classification requires a custom field and whose values then failed to save is answered `500` naming the tracking number (`FiledIncompleteError`); a create with no required field answers `201` without them. The retry of the `500` replays `201` the same way. A replay does not repair or re-check the ticket. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#FiledIncompleteError) (src: backend/internal/domain/ticket/service.go#Service.Create) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")
    > [!question] No test pins the incomplete replayed ticket. The documents of the route (OpenAPI, upgrade notes) state it; the tests pin the `outcome_unknown` retry for a ticket with no custom fields.
27. On REST, a create that carries copy recipients (`cc`) is refused while copy recipients are off, after the header is checked and the body decoded but before the key is looked up, as any such request is. A retry sent after the switch was turned off therefore gets that refusal and not the replay; with the switch on again the same key replays. MCP's `create_ticket` declares no copy argument, so the case does not arise there. (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) (src: backend/internal/mcp/server.go#Server.registerTools) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_CreateReplayWithCopiesIsRefusedWhileCopiesAreOff)
28. The web app sends a random key (a UUID) with the new-ticket form and the reply box. The key follows the request: the same request sent again (after a failure, or a double click) carries the key it had, a request whose content changed gets a new key, and a success renews the key. The form's request is fingerprinted as JSON; the reply box fingerprints `[ticketId, body, internal, notify]`. (src: frontend/src/lib/idempotencyKey.ts#useIdempotencyKey) (src: frontend/src/pages/NewTicketPage.tsx#NewTicketPage) (src: frontend/src/components/ticket/ReplyComposer.tsx#ReplyComposer) (test: frontend/src/lib/idempotencyKey.test.ts#"gives the same key to the same request, so a resubmit is a retry") (test: frontend/src/lib/idempotencyKey.test.ts#"gives a new key when the request changed, so an edit is a new request") (test: frontend/src/lib/idempotencyKey.test.ts#"renews after a success, so the same text sent later is a new ticket or reply")
29. The key is a UUID from `crypto.randomUUID` where it exists. Over plain http (not a secure context) that function is absent, so the fallback builds a version 4 UUID from `crypto.getRandomValues`. Either is 36 visible ASCII characters. (src: frontend/src/lib/idempotencyKey.ts#newIdempotencyKey) (test: frontend/src/lib/idempotencyKey.test.ts#"still makes a valid key where crypto.randomUUID does not exist")
30. The web app shows "We could not confirm this was saved. Try again: it will not be sent twice." for `500 outcome_unknown`, and the server's own message for every other error. (src: frontend/src/lib/idempotencyKey.ts#saveError) (test: frontend/src/lib/idempotencyKey.test.ts#"says it will not be sent twice for outcome_unknown") (test: frontend/src/lib/idempotencyKey.test.ts#"leaves every other answer to the server message")
31. The web client adds the header only when it is given a key; with none the request has no third argument at all. The guest form and the guest link page send none. (src: frontend/src/api/tickets.ts#keyed) (test: frontend/src/api/tickets.test.ts#"createTicket sends the Idempotency-Key it is given") (test: frontend/src/api/tickets.test.ts#"addReply sends the Idempotency-Key it is given")
32. Migration 000087 creates the table and has no data to move. Its down drops the table, so every key is forgotten and a retry sent before a downgrade makes a second ticket or reply, as in 1.2.0. A build that knows fewer migrations than the database refuses to start on it, so a build older than 000087 cannot run on a database that has the table until the down has run. (src: backend/internal/database/migrations/000087_idempotency_keys.down.sql:1) (src: backend/internal/database/migrate.go#migrateReport) (doc: docs/upgrade-notes-1.3.0.md, section "Safe retries: `Idempotency-Key` on ticket create and reply (new)") (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)

## Edge cases

1. A key of exactly 128 characters is accepted; one of 129 is `400 invalid_idempotency_key`. (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_MalformedIs400BeforeTheBody)
2. A malformed key with a body that is not JSON is `400 invalid_idempotency_key`, not `400 bad_request`: the key is read first. (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_MalformedIs400BeforeTheBody)
3. A replay of a create whose ticket was reassigned to another reporter, so the caller can no longer open it, is `404 not_found` and carries no `Idempotent-Replayed` header. (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayOfATicketTheCallerCanNoLongerOpenIs404)
4. Ten requests with one key sent at once on real connections make one ticket; nine answers are the replay of it, and the outbox holds the rows of one create. (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ConcurrentDuplicatesMakeOneTicket)
5. A COMMIT that reports an unknown outcome and saved nothing: the retry with the same key makes the ticket or reply once, with no replay header. A COMMIT that reports an unknown outcome and saved: the retry replays it. Both leave one ticket or reply. (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_AfterOutcomeUnknownTheRetryIsSafe)
6. A reply key used on another ticket is `422 idempotency_key_reused`, and no reply is written. (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplyKeyOnAnotherTicketIs422)
7. A taken key on a reply writes no reply and no reopen of a Resolved ticket. (test: backend/internal/domain/ticket/idempotency_test.go#TestAddReplyClaimed_ATakenKeyWritesNoReplyAndNoReopen)
8. A taken key on a create spends no copy day. (test: backend/internal/domain/ticket/idempotency_test.go#TestCreate_ATakenKeySpendsNoCopyDay)
9. The sweep failing does not stop the hourly step that follows it; the failure is logged at warning and the next hour carries on. (src: backend/cmd/server/idempotency_sweep.go#sweepIdempotencyKeys) (test: backend/cmd/server/idempotency_sweep_test.go#TestHousekeeping_SweepsIdempotencyKeysAndAFailureDoesNotStopTheRest)
10. A claim that finds a row, where the door then finds no row (the sweep removed it in between) returns `ErrIdempotencyKeyTaken` from the door unchanged. `handleError` has no case for it, so a REST client would read it as `500 internal_error`. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/respond.go#handleError)
    > [!question] No test pins this. The window is a claim racing the sweep on a key at the 24 hour mark; the code does not map the error.
11. The MCP tools do not claim to be idempotent without a key: the `idempotentHint` annotation of `create_ticket` and `add_reply` stays false. (test: backend/internal/mcp/idempotency_test.go#TestTools_StillNoIdempotentHint)

## Flows

```mermaid
sequenceDiagram
    participant C as Client
    participant H as Handler
    participant D as Create door
    participant S as ticket.Service
    participant DB as idempotency_keys
    C->>H: POST /tickets with Idempotency-Key
    H->>H: read key (400 if malformed), decode body, hash
    H->>D: CreateTicket with the RequestKey
    D->>DB: GetIdempotencyKey(account, scope, key)
    alt row with the same hash
        D->>D: replayCreate (read ticket, Access, shape)
        D-->>C: 201 and Idempotent-Replayed true
    else row with another hash
        D-->>C: 422 idempotency_key_reused
    else no row
        D->>S: Create with the claim
        S->>DB: INSERT ON CONFLICT DO NOTHING (first statement)
        alt taken
            S-->>D: ErrIdempotencyKeyTaken, rolled back
            D->>DB: GetIdempotencyKey again
            D-->>C: replay or 422
        else claimed
            S->>S: ticket, history, audit, outbox
            S-->>D: committed
            D-->>C: 201
        end
    end
```

Caption: the create door's use of the key. The reply door follows the same order after its access, shaping and `ShapeReply` steps. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.AddReply)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| POST | `/api/v1/tickets` | `createTicket` | any signed-in account, capability `ticket.create`; the guest form is another route (see [[capability-table]]) |
| POST | `/api/v1/tickets/{id}/replies` | `addReply` | an account that may open the ticket and reply on it, as `ShapeReply` decides (see [[capability-table]]) |

Both routes take the optional header `Idempotency-Key` (parameter `IdempotencyKey` in `docs/api/openapi.yaml`: a string, `minLength` 1, `maxLength` 128, pattern `^[\x21-\x7E]{1,128}$`). A replay carries the response header `Idempotent-Replayed: true` (`components.headers.IdempotentReplayed`). (src: docs/api/openapi.yaml#createTicket) (src: docs/api/openapi.yaml#addReply) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_IdempotencyKeyOnTheKeyedRoutesOnly)

Error codes this feature adds, to be listed in [[error-codes]]:

| Status | Code | When |
|---|---|---|
| 400 | `invalid_idempotency_key` | the header is empty, over 128 characters, not visible ASCII, or sent twice |
| 422 | `idempotency_key_reused` | the key was already used by this account for another request |
| 500 | `outcome_unknown` | not new: the COMMIT may have succeeded; the retry with the same key is the safe answer |

(src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/server/respond.go#handleError)

### MCP tools

| Tool | REST twin | Who may call |
|---|---|---|
| `create_ticket` with `idempotency_key` | `POST /api/v1/tickets` | any signed-in user; see [[mcp-server]] |
| `add_reply` with `idempotency_key` | `POST /api/v1/tickets/{id}/replies` | any signed-in user on a ticket they may see; see [[mcp-server]] |

The argument is an optional string whose description tells the model that a second call with the same key and the same arguments within 24 hours returns what the first made, with `replayed: true`. (src: backend/internal/mcp/server.go#Server.registerTools)

### UI

- New-ticket form: `frontend/src/pages/NewTicketPage.tsx`. It sends `idem.keyFor(request)` with `createTicket` and calls `idem.renew()` as soon as the create succeeds, before any attachment upload.
- Reply box: `frontend/src/components/ticket/ReplyComposer.tsx`. It sends `idem.keyFor([ticketId, body, internal, notify])` with `addReply` and renews on success.
- The hook and the error words: `frontend/src/lib/idempotencyKey.ts`. The header is added by `frontend/src/api/tickets.ts#keyed`.

(src: frontend/src/pages/NewTicketPage.tsx#NewTicketPage) (src: frontend/src/components/ticket/ReplyComposer.tsx#ReplyComposer) (src: frontend/src/api/tickets.ts#createTicket) (src: frontend/src/api/tickets.ts#addReply)

## Configuration

No setting and no environment variable controls the key. The 24 hours is the constant `ticket.IdempotencyKeyTTL`. The only configuration that touches a replay is the write budget, `ACTOR_RATE_LIMIT_PER_MINUTE` (see rule 20 and [[env-vars]]).

What an existing install sees: migration 000087 runs at the first start of a 1.3.0 build and creates the table empty. Requests without the header are unchanged. Nothing is backfilled and nothing has to be switched on. (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:27) (doc: docs/upgrade-notes-1.3.0.md, section "Safe retries: `Idempotency-Key` on ticket create and reply (new)")

## Events and audit

A replay raises no event and writes no audit entry. The first request raises and writes what any create or reply does, in the same transaction as the claim. The sweep logs `swept expired idempotency keys` at info when it removed any, and `sweeping expired idempotency keys failed` at warning on an error. (src: backend/cmd/server/idempotency_sweep.go#sweepIdempotencyKeys) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayMailsNobody)

## Security notes

- A key is scoped to the account, so one account cannot learn what another's key made, and a guessed key of another account never matches a row. (src: backend/queries/idempotency_keys.sql:17) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_OtherAccountSameKeyMakesItsOwn)
- A replay answers only what the caller may still read, so a key never returns a ticket or reply the caller can no longer open (rules 17 and 18).
- The stored hash is a SHA-256 of the request, not the request: the table holds no ticket text. (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:27)
- The table has no foreign keys on purpose. A key to `users` would take a share lock on the account row at insert, and the last-administrator guards lock every administrator row `FOR UPDATE`, which is the lock cycle the transaction runner retries on. A key to `tickets` could not be satisfied, because the claim is written before the ticket row. (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:1) (test: backend/internal/database/migration_000087_idempotency_keys_test.go#TestMigration087_IdempotencyKeys)

## Tests that pin it

- `backend/internal/server/handler_idempotency_test.go`: the REST behaviour (replay, 422, 400, scopes, budgets, mail, concurrency, `outcome_unknown`, copies off, routes that ignore the header).
- `backend/internal/server/mcp_idempotency_test.go` and `backend/internal/mcp/idempotency_test.go`: the MCP argument, the hash, `replayed` and the refusals.
- `backend/internal/domain/ticket/idempotency_test.go`: the claim in the create and reply transactions, the key's form, the hash, the sweep cutoff.
- `backend/internal/database/ticketstore/idempotency_test.go` and `backend/internal/database/idempotency_atomic_test.go`: the claim and the sweep on real rows.
- `backend/internal/database/migration_000087_idempotency_keys_test.go` and `backend/internal/database/migrate_older_source_test.go`: the table and the refusal of a schema newer than the build.
- `backend/cmd/server/idempotency_sweep_test.go`: the hourly step.
- `frontend/src/lib/idempotencyKey.test.ts`, `frontend/src/pages/new-ticket-idempotency.test.tsx`, `frontend/src/components/ticket/ReplyComposer.idempotency.test.tsx`: the web app's key.
- `frontend/e2e/idempotency-key.spec.ts`: in a real browser, the header leaves the page and the retry after `outcome_unknown` carries the same key. (test: frontend/e2e/idempotency-key.spec.ts#"a new ticket carries an Idempotency-Key, and the retry after outcome_unknown carries the same one") (test: frontend/e2e/idempotency-key.spec.ts#"a reply carries an Idempotency-Key, and the retry after outcome_unknown carries the same one")

## Rebuild checklist

- [ ] C1 the `idempotency_keys` table with the primary key, the two CHECKs, the `created_at` index and no foreign keys ([[data-tickets#idempotency_keys]])
- [ ] C2 the two routes read the header before the body; a malformed header is `400 invalid_idempotency_key`
- [ ] C3 `create_ticket` and `add_reply` take `idempotency_key`; a replay carries `"replayed": true`
- [ ] C4 no setting; `ACTOR_RATE_LIMIT_PER_MINUTE` counts a replay
- [ ] C5 rules 1 to 32 and the edge cases are numbered and cited
- [ ] C6 a replay writes no audit entry and raises no event
- [ ] C7 the new-ticket form and the reply box send a key that follows the request and renews on success
- [ ] C8 the tests listed above pass
- [ ] C9 related decisions: [[adr-0003-atomic-takes-audit-store]], [[adr-0024-one-event-transactional-outbox]]
- [ ] C10 the questions under rules 18, 20 and 26 and edge case 10 are open
- [ ] C11 every fact a rebuilder needs is stated here
- [ ] The claim is the first statement of the create's and the reply's transaction; a replay looks up before any budget is charged
- [ ] The sweep deletes keys older than 24 hours every hour, 5,000 at a time, with `FOR UPDATE SKIP LOCKED`

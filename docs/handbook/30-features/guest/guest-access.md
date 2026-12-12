---
title: Guest access
type: chapter
area: features
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_guest.go
  - backend/internal/middleware/guestauth.go
  - backend/internal/domain/ticket/guesttoken.go
  - backend/queries/guest_tokens.sql
  - backend/internal/database/migrations/000022_guest_access_tokens.up.sql
  - frontend/src/api/guest.ts
  - frontend/src/pages/GuestTicketPage.tsx
  - frontend/src/pages/GuestTicketViewPage.tsx
  - frontend/src/pages/GuestTrackPage.tsx
design_sections:
  - Guest Submission (Optional, Off by Default)
  - Guests
migrations: ["000005", "000022", "000054", "000065"]
openapi_tags: [Guest]
aliases: [guest submission, guest link, guest token]
---
# Guest access

A visitor with no account files a ticket on the public form, and the help desk mails them a
link to that one ticket. The link is the whole credential. With it the guest reads the
thread, replies, attaches files (when an administrator allows it) and opens a follow-up of a
closed ticket. A guest who lost the link asks for another with the tracking number and the
address. The whole surface is off until an administrator turns on guest submission.

**Spec:** `DESIGN.md`, sections "Guest Submission (Optional, Off by Default)" and "Guests"
(under Custom Fields). This note maps the spec to the code and states what a rebuilder needs.
DESIGN.md wins on conflict.

## Scope

In: the ten routes under `/api/v1/guest` (seven for the link and submission, three for copy recipients, 1.3.0), the guest token (how it is made, stored, looked
up, rotated, added, expired and swept), the send-time step that mints a link, the resend
flow, the guest reply, the guest's part of uploads and follow-ups, the per-address and
per-ticket budgets, the guest settings and catalogue levels, the three guest pages.

Out, with the note that holds the detail:

- The upload pipeline itself (type allow-list, scanning, storage, the order of the checks
  after the budgets): [[attachment-upload-and-storage]]. Download-only: [[attachment-download-only]].
- The follow-up rules shared with account holders (copy rules, one per closed ticket, the
  link flag): [[follow-ups-and-linked-tickets]].
- What a guest may write into custom fields, in full: [[custom-fields]].
- Which levels of the Category > Type > Item tree a guest sees: [[cti-classification]].
- Filing a ticket as staff for an address with no account (a "guest ticket" made by staff):
  [[ticket-submission-by-role]].
- The outbox worker and its retries: [[events-and-outbox]]. Mail templates:
  [[notifications-and-email]].
- The viewer and the capability cells: [[viewer-layer]], [[capability-table]].

## Concepts

- **Guest**: a person with no account who holds a link to one ticket. See [[glossary#Guest]].
- **Guest link**: `<BASE_URL>/g#<token>`. The token is in the URL fragment, which a browser
  never sends to a server.
- **Guest token**: 32 random bytes, hex-encoded (64 characters). The database keeps only its
  SHA-256. Sent in the header `Authorization: Guest <token>`.
- **Read lookup / write lookup**: two ways to resolve a token. The read lookup accepts a
  Closed ticket; the write lookup refuses it with the same error as a bad token.
- **Rotation**: on a ticket that is not Closed, issuing a token deletes every token the
  ticket holds first, so one link works at a time.
- **Send-time step**: the token is made when the mail carrying it is sent, not when the
  change commits, so the outbox never holds a raw token. See [[glossary#Outbox]].
- **Tracking number**: the human ticket number a guest is shown and types to ask for a new link.
- **Viewer**: a guest request is a `Guest` viewer bound to one ticket. See [[glossary#Viewer]],
  [[glossary#Persona]], [[glossary#Door]] (the door is `guest`).

## Data

| Table | Role here | Data note |
|---|---|---|
| `guest_access_tokens` | Insert on issue; delete per ticket on rotation (guest rows only, `cc_id IS NULL`) or per copy (`cc_id`); read by hash; stamp `last_used_at` on first use; batch delete of expired rows. Columns: `id`, `ticket_id` (FK `tickets`, ON DELETE CASCADE), `token_hash` (UNIQUE), `expires_at`, `created_at`, `last_used_at`; from 1.3.0 (migration 000079) also `cc_id` (the copy row a link belongs to, NULL for the guest) and `revoked_at` (set when a copy is converted to an account). Indexes on `ticket_id` and on `expires_at`. Migration 000022. | [[data-instance-and-misc#guest_access_tokens]] |
| `tickets` | Insert on submit and follow-up: `guest_email`, `guest_name` (000005), `guest_phone` (000005), `source_channel` = `guest`, `priority` = `medium`. Read by token join, by tracking number plus address, and locked `FOR UPDATE` when a link is issued. | [[data-tickets#tickets]] |
| `ticket_replies` | Insert of a guest reply with `author_id` NULL and `internal` false. | [[data-tickets#ticket_replies]] |
| `ticket_links` | Read for `has_follow_up`; written by a guest follow-up. | [[data-tickets#ticket_links]] |
| `attachments` | Insert with `uploaded_by_guest` true (000054); counted for the per-ticket cap. | [[data-attachments#attachments]] |
| `custom_field_assignments`, `ticket_custom_field_values` | `visible_to_guests` (000065) decides what the form offers; values written after a guest create. | [[data-custom-fields#custom_field_assignments]], [[data-custom-fields#ticket_custom_field_values]] |
| `rate_limit_counters` | The per-address, per-ticket resend, upload and refusal budgets. | [[data-instance-and-misc#rate_limit_counters]] |
| `notification_outbox` | Rows marked `GuestLink`; never a raw token. | [[data-notifications#notification_outbox]] |
| `settings` | The guest keys in [[guest-access#Configuration]] (seven, and from 1.3.0 the copy switches and limits, see [[settings-keys]]). | [[data-instance-and-misc#settings]] |

## Rules

### The surface

1. `guestRouter` is mounted at `/api/v1/guest`, outside the ticket router, and has ten routes: `POST /tickets`, `GET /fields` and `POST /resend` take no token; `GET /ticket`, `POST /follow-up`, `POST /replies`, `POST /attachments`, and the three copy routes `GET /ccs`, `POST /ccs` and `DELETE /ccs/{ccId}` (1.3.0) need one. The copy routes sit in the same write group as replies and uploads, so they resolve through the write lookup and refuse a Closed ticket with the generic `404`. (src: backend/internal/server/routes.go#Server.guestRouter) No route takes a ticket id in the path or body; the ticket comes from the token. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/server/handler_guest.go#Server.guestTicketFromRequest) (test: backend/internal/domain/capability/doors_test.go#TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404)
2. The first middleware of the guest router stamps the request's provenance door as `guest`, whatever credential header it carries. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/domain/audit/provenance.go#ViaGuest)
3. The route policy table classes `GET /ticket`, `POST /follow-up`, `POST /replies`, `POST /attachments` and the three copy routes as `guest`, and `POST /tickets`, `GET /fields` and `POST /resend` as `public`. (src: backend/internal/server/route_policy_test.go#routePolicy) (src: backend/internal/server/route_policy_test.go#routePolicy) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
4. Every guest handler answers `404 not_found` while `guest_submission_enabled` is off; the upload handler answers the same while `guest_attachments_enabled` is off, and that getter returns false whenever submission is off. Links already issued are suspended, not deleted, and work again when the setting is turned back on. (src: backend/internal/server/handler_guest.go#Server.handleGuestGetTicket) (src: backend/internal/domain/admin/service.go#Service.GuestAttachmentsEnabled) (test: backend/internal/server/handler_guest_test.go#TestGuest_TokenRoutesRefusedWhenSubmissionDisabled) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
5. A settings read that fails reads `guest_submission_enabled` as off. (src: backend/internal/domain/admin/service.go#Service.GuestSubmissionEnabled)

### The token

6. A token is made by `GenerateToken`: 32 bytes from `crypto/rand`, hex-encoded to 64 characters; the stored value is the SHA-256 of that hex text, hex-encoded (64 characters). (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_IsStoredHashedNotRaw) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
7. A token lives at most `GuestTokenTTL`, 30 days from issue (`expires_at = now + 30 days`, set by the server's clock). (src: backend/internal/domain/ticket/guesttoken.go#GuestTokenTTL) (src: backend/internal/domain/ticket/guesttoken.go#Service.issueGuestToken) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_ClosedTicketWithNoLiveLinkGetsANewReadOnlyOne)
8. The lookup hashes the raw value in the service and sends only the hash to the store; the query joins `guest_access_tokens` to `tickets` on `token_hash = $1 AND expires_at > clock_timestamp() AND revoked_at IS NULL`, so an expired or revoked row does not load, exactly like a missing one. It also returns `cc_id`: NULL for the guest's own link, the copy row's id for a copy's link (1.3.0, migration 000079). `GuestLinkForToken` returns both principals; `TicketForGuestToken` and `TicketForGuestWrite` accept only the guest's own link, so a copy's link is `ErrGuestTokenNotFound` to every caller that predates copies. (CC build, #696, not on beta yet: `backend/internal/domain/ticket/guesttoken.go#Service.GuestLinkForToken`) (CC build, #696, not on beta yet: `backend/queries/guest_tokens.sql:22`) An empty raw value is refused before any query. (src: backend/internal/domain/ticket/guesttoken.go#Service.TicketForGuestToken) (CC build, #696, not on beta yet: `backend/queries/guest_tokens.sql:22`) (test: backend/internal/server/handler_guest_test.go#TestGuest_AnExpiredRowIsRefusedByTheQuery)
9. A successful lookup stamps `last_used_at` on the row when it is still NULL; a failure to stamp is ignored and the read goes on. (src: backend/internal/domain/ticket/guesttoken.go#Service.TicketForGuestToken) (src: backend/queries/guest_tokens.sql:36)
10. The read lookup (`TicketForGuestToken`) accepts a Closed ticket. The write lookup (`TicketForGuestWrite`) runs the read lookup and then refuses a ticket whose status is Closed with `ErrGuestTokenNotFound`, the same error as an unknown token. (src: backend/internal/domain/ticket/guesttoken.go#Service.TicketForGuestWrite) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ClosedIsReadableAndNeverWritable) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
11. `GET /ticket` and `POST /follow-up` resolve through the read lookup; `POST /replies` and `POST /attachments` share one middleware group that resolves through the write lookup, so a write route added to that group inherits the Closed refusal. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/server/routes.go#Server.resolveGuestTokenForWrite) (test: backend/internal/server/handler_closed_readonly_test.go#TestGuest_EveryWriteRouteRefusesAClosedTicketWithTheGenericNotFound)

### The middleware

12. `GuestAuth` reads only the `Authorization` header with the exact prefix `Guest ` and trims the rest; a missing header, another scheme (`Bearer` included), an empty token, a token that does not resolve, and a resolved id that is not a UUID or is the nil UUID all answer one `404 not_found` written by `apierr.Write`, byte-identical across causes and without the token in it. A fault looking the token up is `500 internal_error`, logged, and the handler does not run. (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/middleware/guestauth.go#guestNotFound) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_ANonUUIDTicketIsRefusedLikeABadToken)
13. A request that passes gets a `Guest` viewer with `GuestTicketID` set, `Via` = `guest`, and the guest catalogue levels read once from a settings snapshot; the ticket id is also stored under a context key of its own, and `GuestAuth` sets no actor (the root chain may already have set one from a session cookie; no guest handler reads it). (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/server/viewer.go#Server.guestLevels) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_BuildsAGuestViewer) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_DoesNotProduceAnActor)
14. A refused token reads no settings; a fault reading the levels for a good token is `500 internal_error` and the handler does not run. (src: backend/internal/middleware/guestauth.go#GuestAuth) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_LevelsAreReadOnlyForAGoodTokenAndAFaultIs500)
15. The handler's own `404` (setting off, ticket gone) and the middleware's `404` are the same bytes. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (test: backend/internal/server/handler_guest_test.go#TestGuest_TheTwo404sAreByteIdentical)
16. A guest token authenticates nothing outside the guest router: on `/api/v1/tickets`, `/api/v1/tickets/{id}`, `/api/v1/admin/users` and `/api/v1/me` the answer is `401`. (test: backend/internal/server/handler_guest_test.go#TestGuest_TokenIsRejectedByEveryOtherSurface)

### Issue, rotation and the send-time step

17. A change that the guest is told about marks its event `GuestLink` and creates no token: the create, a public staff reply mailed to the guest, a status change other than to Closed, a resolution, and a reopen. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (src: backend/internal/domain/ticket/service.go#Service.resolveInTx) (src: backend/internal/domain/ticket/service.go#Service.Reopen) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_AChangeMarksTheEventAndCreatesNoToken) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_RotatesOnlyOnWhatTheGuestIsTold)
18. A reply marks the event only when it will be mailed to the guest (`reporterEmail` not empty and the ticket has a guest address). The guest's own reply, an internal note and a staff reply with `notify_customer` off mint nothing, and the guest's link keeps working. (src: backend/internal/domain/ticket/service.go#Service.addReply) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_SurvivesEveryReplyThatMailsNothing)
19. An assignment does not rotate the link. (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_RotatesOnlyOnWhatTheGuestIsTold)
20. Closing, by `Close`, by a status change to Closed or by the auto-close sweep, neither rotates nor deletes the guest's links; a status change to Closed mails nobody (no recipient, no link). (src: backend/internal/domain/ticket/guesttoken.go#guestNotifyTarget) (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_StatusChangeToClosedChangesNothing) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ClosingByStatusTellsNobody) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_AutoCloseKeepsTheLinkForReading) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
21. `EncodeEvent` refuses to queue an event that carries a raw token (`ErrRawGuestToken`), so no outbox row holds one. (src: backend/internal/domain/notification/codec.go#EncodeEvent) (test: backend/internal/domain/notification/codec_test.go#TestEncodeEvent_RefusesARawGuestToken)
22. Only the email channel carries guest links: `main` wraps the email dispatcher in `GuestLinkDispatcher`, which passes an event without `GuestLink` straight on and runs `Server.PrepareGuestLink` for one with it. A step error is returned for the worker to retry; "nobody to send to" is logged without the recipient and settled without sending. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch) (test: backend/internal/server/notify/outbox_test.go#TestGuestLinkDispatcher)
23. `IssueGuestLink` runs in one transaction: it locks the ticket row (`GetByIDForUpdate`), returns ok=false when the ticket is gone or has no guest address, and otherwise issues a token and returns the event with the raw token, the ticket's stored guest address as recipient and its tracking number. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink) (test: backend/internal/database/guest_link_rotation_race_test.go#TestIssueGuestLink_ConcurrentSendsLeaveOneWorkingLink)
24. On a ticket that is not Closed, issuing deletes every **guest** token of the ticket (`cc_id IS NULL`) and inserts the new one, with no grace period; a copy's tokens are not touched, because rotation is per principal. On a Closed ticket it deletes nothing and adds a token beside the existing ones, which the write lookup will refuse. (src: backend/queries/guest_tokens.sql:50) (src: backend/internal/domain/ticket/guesttoken.go#Service.issueGuestToken) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_IssueOnAnOpenTicketStillRotates) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_IssueOnAClosedTicketAddsAReadLinkAndKeepsTheOthers) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
25. A mail queued before a close is still sent after it and carries a working read link. (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_ReplyThenCloseDeliversAWorkingLink) (test: backend/internal/server/handler_closed_readonly_test.go#TestGuest_ReplyThenCloseDeliversAWorkingLink)
26. The rotation commits before the mail is attempted, so a send that then fails leaves the previous link dead until a retry sends the new one; a retry rotates again. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink) (src: backend/internal/domain/ticket/service.go#Service.addReply)
27. The mail's link is `strings.TrimRight(BASE_URL, "/") + "/g#" + token` when the event carries a token and is not a staff mail; otherwise `/tickets/<id>`. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (test: backend/internal/server/notify/email_injection_test.go#TestEmail_GuestLinkCarriesTheTokenAndNothingElse)
28. The issue path refuses to mint a token for a ticket with no guest address (`hasGuestRecipient`). (src: backend/internal/domain/ticket/guesttoken.go#hasGuestRecipient) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_NotMintedForAnAccountHoldersTicket) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_IsNeverMintedWithoutARecipient)
29. An hourly goroutine in `main` deletes expired tokens in batches of 5,000 (`expiredTokenBatch`), oldest first, with `FOR UPDATE SKIP LOCKED` in a materialised CTE, until a batch comes back short; a failure is logged as a warning. This is housekeeping: an expired token already resolves to nothing. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/ticketstore/ticketstore.go#Store.DeleteExpiredGuestTokens) (src: backend/queries/guest_tokens.sql:74) (test: backend/internal/database/guest_token_batch_test.go#TestDeleteExpiredGuestAccessTokens_NeverDeletesMoreThanItsBatch) (test: backend/internal/domain/ticket/followup_limits_test.go#TestSweepExpiredGuestTokens)

### Submission: `POST /guest/tickets`

30. The handler checks, in order: guest submission on (else `404`); the per-address budget under key `guest-submit:<client address>` (else `429 rate_limited` with `Retry-After`); a strict JSON body (unknown field `400 unknown_field`, wrong media type `415`); `source_channel` absent (any value is `400`); the text format; `guest_email` not blank after trimming; `guest_name` not blank after trimming; `category_id` in the active category list (else `400` "category_id is not a category open to guests"); `type_id` and `item_id` for shown levels; `custom_fields` against the offered fields. All of these run before a tracking number is taken. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (test: backend/internal/server/handler_guest_test.go#TestGuest_CategoryMustBeOneOpenToGuests) (test: backend/internal/server/handler_guest_test.go#TestGuest_NameIsRequired)
31. The ticket is created with `source_channel` `guest`, priority `medium` whatever the body says, `guest_phone` trimmed and optional, the instance tracking prefix, and auto-assignment from `Server.Routing` on the category and the chosen type. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/handler_tickets.go#Server.Routing) (test: backend/internal/server/handler_guest_test.go#TestGuest_CannotSetPriority)
32. The ticket service validates the address with `user.ValidateEmail`: non-ASCII, a display name, or a local part that needs quotation marks is `400`; unneeded quotes are dropped and the stored address is lower-cased. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/user/user.go#ValidateEmail) (test: backend/internal/server/handler_guest_test.go#TestGuest_AnAddressThatNeedsQuotesIsRefused) (test: backend/internal/server/handler_guest_test.go#TestGuest_AnAddressWithUnneededQuotesIsStoredWithoutThem) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
33. The ticket service bounds the subject to 500 bytes (not blank) and the description to 50,000 bytes, and refuses NUL or invalid UTF-8 in subject, description, guest name and guest phone. No other length limit on guest name or phone was found; the JSON body is capped at 1 MiB. (src: backend/internal/domain/ticket/service.go#MaxSubjectLength) (src: backend/internal/domain/ticket/service.go#checkCreateText) (src: backend/internal/server/respond.go#maxJSONBody)
34. `type_id` is read only while guests are shown types, and `item_id` only while they are shown items as well; otherwise the value, a malformed one included, is ignored. For a shown level, absent, `null` and `""` mean no choice and anything that is not a UUID string is `400`. (src: backend/internal/server/handler_guest.go#guestPick) (src: backend/internal/server/handler_guest.go#optionalID) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_GuestOff_TypeAndItemAreIgnored) (test: backend/internal/server/handler_cti_choice_more_test.go#TestCTIChoice_GuestOn_NullEmptyAndNumericIds)
35. `custom_fields` is judged by `CheckGuestValues` before the create, and the values are written after it by `SetGuestCreationValues`, held to the offered set again. A failure of that write after the ticket exists, with values sent, answers `201` with `tracking_number`, `custom_fields_saved: false` and a fixed `notice`; without values sent it answers the plain `201`. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/handler_guest.go#guestValuesNotSavedNotice) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestGuestCreate_AFailedValueWriteSaysTheTicketWasReceivedAndToCheckEmail) (spec: DESIGN.md, section "Guests")
36. A successful answer is `201` with exactly one key, `tracking_number`: no ticket id and no token. The link goes by the created mail. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (test: backend/internal/server/handler_guest_test.go#TestGuest_SubmissionIsRefusedUntilEnabled) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestGuestCreate_ASavedWriteIsStillTheTrackingNumberAlone)

### The form's fields: `GET /guest/fields`

37. The handler checks guest submission (`404`) and a budget of its own under `guest-fields:<client address>` (`429`) before it builds the guest form's viewer; then it requires a `category_id` query parameter that parses and names an active category (`400` otherwise). (src: backend/internal/server/handler_guest.go#Server.handleGuestFields) (src: backend/internal/server/handler_guest.go#Server.serveGuestFields) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_ViewerIsBuiltOnlyForAnAnsweredRequest) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_HasItsOwnBudget)
38. Each field is answered as `guestField`: `id`, `name`, `field_type`, `options` (omitted when empty), `required` and `max_length`, and nothing else; the viewer is the guest form's whatever credential the request carries. (src: backend/internal/server/handler_guest.go#guestField) (src: backend/internal/server/handler_custom_fields.go#Server.guestFormViewer) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_ListsOnlyWhatWasOffered_InANarrowShape)

### Reading: `GET /guest/ticket`

39. The answer is built from a map and passed through `FilterForGuest`: `tracking_number`, `subject`, `description`, `description_format`, `created_at`, `status` (the status name, empty if not found), `replies`, `has_follow_up`. Assignees, groups, reporter id, resolution notes and custom fields are not sent. (src: backend/internal/server/handler_guest.go#Server.handleGuestGetTicket) (src: backend/internal/domain/ticket/requester_view.go#FilterForGuest) (test: backend/internal/server/handler_guest_test.go#TestGuest_ViewHidesInternalNotesAndStaffIdentities) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestTicketView_ShowsNoCustomFields)
40. Replies leave out internal notes, and each is `{id, body, body_format, created_at, from_you}`, where `from_you` is true when the reply has no author. (src: backend/internal/domain/ticket/requester_view.go#RepliesFor) (src: backend/internal/domain/ticket/requester_view.go#guestReply) (test: backend/internal/server/handler_guest_test.go#TestGuest_FromYouDistinguishesTheTwoSides)
41. `has_follow_up` is computed only for a Closed ticket: true when a follow-up link out of it targets a ticket with no account and the same guest address, compared by ASCII case only. (src: backend/internal/server/handler_guest.go#sameGuest) (src: backend/internal/server/handler_guest.go#equalASCIIFold) (test: backend/internal/server/handler_followup_visibility_test.go#TestGuestTicket_SameGuestIsDecidedOnTheAddressByASCIICaseAndNoAccount)

### Replying: `POST /guest/replies`

42. The body takes `body`, an optional `format` and an `internal` flag that is accepted and ignored. The reply is written through the shared reply path with no author, never internal, never mailed to the guest, and with the lifecycle check only (`CanGuestUpdate`): Closed is refused, a Resolved ticket past `reopen_window_days` is `409 reopen_window_closed`, and a Resolved ticket inside the window is reopened to the configured target status. (src: backend/internal/server/handler_guest.go#Server.handleGuestAddReply) (src: backend/internal/domain/ticket/service.go#Service.AddGuestReply) (src: backend/internal/domain/ticket/ticket.go#CanGuestUpdate) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestReply_HasNoAuthorAndIsNeverInternal) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestReply_ObeysTheLifecycleItDidNotAuthor)
43. The reply body must not be blank after trimming and is at most 50,000 bytes (`MaxReplyLength`). A guest's own link is budgeted per ticket, 20 an hour (`guest-reply`); a reply refused for its body is checked first and not counted. (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/service.go#MaxReplyLength)
44. The service decides Closed again on the locked row inside the write transaction; an `ErrClosed` from that check is mapped by `guestWriteError` to the generic `404`, not the `409 ticket_closed` an account holder gets. (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed) (src: backend/internal/server/handler_guest.go#guestWriteError) (test: backend/internal/server/handler_guest_write_error_test.go#TestGuestWriteError_ClosedIsTheGenericNotFound) (test: backend/internal/server/handler_closed_readonly_test.go#TestGuest_AWriteRacingTheCloseIsStillRefusedByTheService)
45. The answer is `201` with the reply in the guest shape (rule 40). (src: backend/internal/server/handler_guest.go#Server.handleGuestAddReply) (src: backend/internal/domain/ticket/requester_view.go#ReplyFor)

### Uploading: `POST /guest/attachments`

46. The handler's order is: `guest_attachments_enabled` (with submission) else `404`; the ticket; `CanGuestUploadAttachment` (lifecycle only); the per-ticket cap `guest_attachment_max_per_ticket` (`409 guest_attachment_limit`, spends no budget); one unit of the fixed refusal budget, 20 per hour per ticket (`429` with `Retry-After` in whole seconds); one unit of the hourly budget `guest_attachment_uploads_per_hour`, keyed by ticket id (`429` with `Retry-After` in whole seconds, at least 1); then the shared upload pipeline with a per-file limit of the lower of `guest_attachment_max_mb` and `attachment_max_mb`. (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/server/handler_guest.go#guestRefusalsPerHour) (src: backend/internal/server/handler_guest.go#Server.guestAttachmentMaxBytes) (src: backend/internal/server/handler_guest.go#retryAfterSeconds) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_ARefusedByCapUploadDoesNotSpendTheRate) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_RateIsPerLinkPerHourAndRecovers) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
47. The refusal unit is given back when the upload is accepted and when the hourly budget refuses or fails; the hourly unit is given back only for a 4xx with code `too_large`, `bad_request`, `invalid_filename` or `unsupported_type`. The refunds made after the pipeline has answered run on a context that ignores the client hanging up; the refusal-budget refunds made when the hourly budget refuses or fails use the request context. A refund failure is logged and swallowed. (src: backend/internal/server/handler_guest.go#refundable) (src: backend/internal/server/handler_guest.go#Server.refundGuestUnit) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_APreScanMistakeIsRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AMalwareVerdictIsNotRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AnHourly429DoesNotSpendTheRefusalBudget)
48. The insert goes through `CreateGuestAttachment`, which locks the ticket row, refuses Closed, counts guest uploads and refuses at the cap inside the same transaction; the row has `uploaded_by_guest` true. Staff and reporter files do not count toward the cap. (src: backend/internal/domain/ticket/service.go#Service.CreateGuestAttachment) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (test: backend/internal/database/guest_attachment_cap_race_test.go#TestCreateGuestAttachment_ParallelUploadsCannotOvershootTheCap) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_StaffAttachmentsDoNotCountTowardTheCap)
49. The guest cannot list or download attachments: the guest read has no attachment list and no guest route serves a file. See [[adr-0004-attachments-download-only]]. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/server/handler_guest.go#Server.handleGuestGetTicket) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")

### Follow-up: `POST /guest/follow-up`

50. The handler checks, in order: the ticket from the read lookup is Closed (else `404`); guest submission on (else `404`); the per-address budget, shared with submission under `guest-submit:<client address>` (`429`). The request body is not read. (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_SharesTheGuestSubmissionBudget)
51. The new ticket is made by `CreateRequesterFollowUpKeeping` as a `RoleUser` actor with no user id, channel `guest`, the original's guest address, name and phone, and the original's type (and item) only while guests are shown them and they are still active; the service's `ErrNotClosed`, `ErrFollowUpExists` and `ErrForbidden` answer `404`, and `ErrValidation` (an archived category) answers `400` with the reason. A type or item archived since is not a refusal: an archived item drops only the item, and an archived type (or a type that cannot be read) drops the type and the item, so the follow-up is filed on the category alone and answers `201`. The answer is `201 {tracking_number}`; the new link goes by the follow-up mail. (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (src: backend/internal/domain/ticket/service.go#Service.CreateRequesterFollowUpKeeping) (src: backend/internal/server/handler_tickets.go#Server.followUpKeep) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_EveryRefusalIsTheGenericNotFound) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_AnArchivedCategoryIsA400WithTheReason) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestFollowUpKeepsWhatIsShownAndRoutesOnTheType)

### Resend: `POST /guest/resend`

52. The handler answers `404` unless the guest position is submission or copy recipients only (a switch that cannot be read is `500`, not `404`) (1.3.0; the route also serves a copy's own resend in copy recipients only). It then checks the per-address budget under `guest-resend:<client address>` (`429`), decodes an optional JSON body (none is `{}`), trims `tracking_number` and `email`, and, when both are non-empty, queues one `guest.link_resent` event carrying what was typed, with no lookup, unless either holds a NUL or is not valid UTF-8: then nothing is queued (`RequestGuestLink` refuses it before the dispatch), and the answer is the same `202`. A queueing failure is logged. The answer is `202` with an empty body in every case past the decoder. (src: backend/internal/server/handler_guest.go#Server.handleGuestResend) (src: backend/internal/domain/ticket/guesttoken.go#Service.RequestGuestLink) (test: backend/internal/server/handler_guest_outbox_test.go#TestGuestResend_TheRequestDoesTheSameWorkForAMatchAndAMiss) (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendIsNotAnExistenceOracle)
53. At send time `PrepareGuestLink` matches the typed pair with `GuestTicketIDFor`: a non-ASCII or invalid address matches nothing; otherwise the query needs the exact tracking number and `lower(guest_email) = lower(<typed>)`, and a Closed ticket matches. A miss sends nothing and spends nothing. (src: backend/internal/server/handler_guest.go#Server.PrepareGuestLink) (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestTicketIDFor) (src: backend/queries/guest_tokens.sql:54) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ReRequestNeedsBothHalvesAndStillFindsAClosedTicket) (test: backend/internal/server/handler_guest_test.go#TestGuest_AMissDoesNotSpendTheTicketsBudget)
54. A match spends the per-ticket budget, one per ticket per 5 minutes, charged once per outbox row (a retry skips the charge only when an earlier attempt of that row was counted and allowed, recorded in a marker kept 24 hours; a retry with no marker is counted, and dropped if the budget is spent); over the budget nothing is sent and nothing rotates; a counter error is returned so the worker retries. Then `IssueGuestLink` mails the stored address. (src: backend/internal/server/handler_guest.go#Server.PrepareGuestLink) (src: backend/internal/server/handler_password_reset.go#allowOncePerRow) (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce) (src: backend/internal/server/server.go#New) (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendBudgetIsOnePerTicketPerFiveMinutes) (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendBudgetIsActuallyConsulted) (test: backend/internal/server/handler_guest_outbox_test.go#TestGuestResend_AFailedSendIsRetriedNotSwallowedByTheBudget)

> [!question] DESIGN.md ("Guest Submission (Optional, Off by Default)") says a row whose first claim never reached the budget (the worker stopped mid-batch, or the lookup failed) "comes back on a later attempt uncharged, at the cost of one extra rotation". The code counts that retry, because no marker exists, and drops it if the budget is spent. DESIGN's "Once per queued row" bullet under Rate limits describes the code. Which is meant?

55. `guest.link_resent` uses the `guest_link.tmpl` mail template and is not delivered to webhooks. (src: backend/internal/server/notify/email.go#emailTemplateFor) (test: backend/internal/server/notify/webhook_test.go#TestDispatch_WildcardExcludesGuestLinkResent)

### Budgets

56. The three per-address budgets (`guest-submit:`, `guest-fields:`, `guest-resend:`) share the `auth` limiter: `AUTH_RATE_LIMIT_PER_MINUTE` per one-minute window (default 10), keyed by the client address, which `ClientAddr` returns as `ClientAddress` decided once for the request, reduced to its /64 for an IPv6 client; `ClientAddress` reads `X-Forwarded-For` only from proxies in `TRUSTED_PROXIES`, and `ClientAddr` never reads the header itself. A limit of 0 allows everything. A counter that cannot be taken refuses the request with `500` (tested on `GET /guest/fields`). (src: backend/internal/server/server.go#New) (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/middleware/ratelimit.go#ClientAddr) (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_IsThrottled) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_RefusesWhenTheCounterCannotBeUsed)
57. The per-ticket budgets live in the database like every limiter: `guest-resend` (1 per 5 minutes), `guest-upload` (the setting per hour, read on each use), `guest-refusal` (20 per hour), and `guest-reply` (20 per hour per ticket, for the replies a guest's own link makes; a reply refused for its body is not counted, and a refused attempt is counted like any other). (src: backend/internal/server/server.go#New) (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_RefusedAttemptsHaveTheirOwnBudget)

Stored counter keys. `Limiter.storeKey` puts the limiter's name first, so the rows are `auth:guest-submit:<client address>`, `auth:guest-fields:<client address>` and `auth:guest-resend:<client address>` (the three per-address budgets share the `auth` limiter), `guest-resend:<ticket id>`, `guest-upload:<ticket id>` and `guest-refusal:<ticket id>`, and the rule 54 marker `guest-resend:once:<outbox row id>:<ticket id>`. The client address is stored as the text `ClientAddr` returns, reduced to the /64 for an IPv6 client (so the row is `auth:guest-submit:2001:db8:1:2::/64`, not the full address); it is not hashed. The guest's own reply budget is `guest-reply:<ticket id>`. (src: backend/internal/ratelimit/ratelimit.go#Limiter.storeKey) (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce)

### What `GET /site` tells the guest pages

58. `GET /api/v1/site` (public) carries `guest_submission_enabled`, `guest_attachments_enabled`, and the effective `guests_show_types` and `guests_show_items`; while guest uploads are on it adds `guest_attachment_max_bytes` (the lower limit), `guest_attachment_max_per_ticket` and `guest_attachment_uploads_per_hour`. (src: backend/internal/server/server.go#Server.handleGetSiteConfig) (test: backend/internal/server/handler_guest_attachments_setting_test.go#TestSiteConfig_SaysWhetherGuestsMayAttachAndTheEffectiveLimit) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestSiteConfig_CarriesThePerTicketCap)

### Copy recipients: `GET`, `POST` and `DELETE /guest/ccs` (1.3.0, #696)

The rules for copies as a whole (the three guest positions, who may add and remove, the budgets, the
mail and the conversion on proof) are in [[copy-recipients]]. The paragraphs below cover the guest's
routes only.

A guest's own link lists, adds and removes copies on its ticket; a copy's link (`cc_id` set) sees and removes only its own row. Each route needs the ticket's copy switch (`ticket_cc_enabled`) and a guest position that lets the link reach copies (`ccLinkMayReach`: on a guest's ticket, guest submission; on an account's ticket, copy recipients only is enough). A copy's link cannot add. The token rotation and the send-time link of a copy follow the same rules as the guest's, per principal:

- A copy's link is issued by `IssueCCLink`, under a lock on its row. It rotates only that copy's tokens (`DeleteCCGuestAccessTokens`), and a row that has since been linked to an account gets none. (CC build, #696, not on beta yet: `backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink`) (CC build, #696, not on beta yet: `backend/queries/guest_tokens.sql:58`) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
- The copy's resend (`POST /guest/resend` with an email-only copy's address) is matched by `prepareCCResend`, and is spent against the copy's own budget, not the guest's. (CC build, #696, not on beta yet: `backend/internal/server/handler_guest.go#Server.prepareCCResend`) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
- A guest add of a copy on a ticket that is Closed is the generic `404`; the requester's own add gets `409 ticket_closed` (see Ticket CC recipients in DESIGN.md). (CC build, #696: DESIGN.md, "Ticket CC recipients") (test: backend/internal/server/handler_closed_readonly_test.go#TestGuest_EveryWriteRouteRefusesAClosedTicketWithTheGenericNotFound)

(CC build, #696, not on beta yet: `backend/internal/server/handler_guest.go#Server.handleGuestAddCC`) (CC build, #696, not on beta yet: `backend/internal/server/handler_guest.go#Server.handleGuestRemoveCC`) (CC build, #696, not on beta yet: `backend/internal/server/handler_guest_position.go#ccLinkMayReach`) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (CC build, #696: DESIGN.md, "Ticket CC recipients")

- Copy conversion on proof reads `allowed_email_domains`. A list that cannot be read converts no copy: the copy stays email-only, the proof itself still succeeds, and the failure is logged at ERROR with the ids only. The copy converts at a later proof. This is the one place the list's failure does not refuse: it is a copy's conversion, not a sign-in (see [[authn-overview]]). (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")

## Edge cases

1. A token that was never issued, a near miss of a real one, a non-hex value, or no header: one byte-identical `404`. (test: backend/internal/server/handler_guest_test.go#TestGuest_TokenReachesOneTicketAndEveryRefusalLooksAlike)
2. The guest token sent as `Bearer` to `GET /guest/ticket`: `404`. (test: backend/internal/server/handler_guest_test.go#TestGuest_TokenIsRejectedByEveryOtherSurface)
3. A token for ticket B used on the guest routes: only ticket B is reached; there is no parameter to change. (test: backend/internal/server/handler_guest_test.go#TestGuest_CanReplyToTheirOwnTicketOnly) (test: backend/internal/server/handler_attachments_guest_test.go#TestGuestUploadAttachment_ReachesOneTicketAndNoOther)
4. A row with `expires_at` in the past beside a live one: the old token is `404`, the live one `200`. (test: backend/internal/server/handler_guest_test.go#TestGuest_AnExpiredRowIsRefusedByTheQuery)
5. A ticket closed without `Close()` (status set directly): the read still answers `200`, the reply `404`. (test: backend/internal/server/handler_guest_test.go#TestGuest_AQueryServesAClosedTicketToAReadAndTheWriteLookupRefusesIt)
6. A reply with an empty body to a Closed ticket: `404`, not the `400` "body is required" that would say the link resolved. (test: backend/internal/server/handler_closed_readonly_test.go#TestGuest_EveryWriteRouteRefusesAClosedTicketWithTheGenericNotFound)
7. An upload to a Closed ticket with uploads on: the same `404` as a bad link, nothing stored. (test: backend/internal/server/handler_attachments_guest_test.go#TestGuestUploadAttachment_AClosedTicketRefusesLikeABadToken)
8. An upload with uploads off: the same `404` body as a bad link and as submission off. (test: backend/internal/server/handler_guest_attachments_setting_test.go#TestGuestAttachmentsSetting_OffByDefaultRefusesWithTheSame404AsABadLink)
9. An upload to a Resolved ticket past its reopen window: `409 reopen_window_closed`. (test: backend/internal/server/handler_attachments_guest_test.go#TestGuestUploadAttachment_RefusedPastTheReopenWindow)
10. A file over the guest limit: `413 too_large`, the message names the limit that applied. (test: backend/internal/server/handler_guest_attachments_setting_test.go#TestGuestAttachmentsSetting_OverTheGuestLimitIs413)
11. A resend whose first send fails: the retry is not refused by the per-ticket budget and delivers a working link. (test: backend/internal/server/handler_guest_outbox_test.go#TestGuestResend_AFailedSendIsRetriedNotSwallowedByTheBudget)
12. A resend for a ticket closed after the request was queued: the mail goes out with a read-only link added beside the one held; both read, neither writes. (test: backend/internal/server/handler_guest_outbox_test.go#TestGuestLink_AResendForATicketClosedBeforeTheSendGetsAReadOnlyLink)
13. Four resends in a row with the budget spent: four identical `202` answers. (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendAnswersIdenticallyWhenTheBudgetIsExhausted)
14. A resend with guest submission off: `404`. (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendIsRefusedUntilEnabled)
15. A Closed ticket whose links have all expired gets a mail: the mail carries a new read-only link that expires 30 days after issue. (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_ClosedTicketWithNoLiveLinkGetsANewReadOnlyOne)
16. Concurrent sends for one open ticket: exactly one link works afterwards. (test: backend/internal/database/guest_link_rotation_race_test.go#TestIssueGuestLink_ConcurrentSendsLeaveOneWorkingLink)
17. An operator with `closed_reopen_policy` allowing it reopens a guest's Closed ticket: a link issued after the reopen writes again. (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_AReopenedGuestTicketIsWritableAgain)
18. A guest tries to reopen a Closed ticket by any route, under every policy: refused, the ticket stays Closed. (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_GuestsNeverReopen)
19. A follow-up link that points at another person's ticket: `has_follow_up` is false; a look-alike address (Kelvin sign, long s) is not the same guest. (test: backend/internal/server/handler_followup_visibility_test.go#TestGuestTicket_AFollowUpLinkToSomeoneElsesTicketIsNotCounted) (test: backend/internal/server/handler_followup_visibility_test.go#TestGuestTicket_SameGuestIsDecidedOnTheAddressByASCIICaseAndNoAccount)
20. A guest with a valid link while guest submission is off: the middleware resolves the token (one query, and `last_used_at` is stamped if still NULL) before the handler answers `404`. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/domain/ticket/guesttoken.go#Service.TicketForGuestToken)

> [!question] No test pins edge case 20 (a suspended link still costs a lookup and can stamp first use).

## Flows

```mermaid
sequenceDiagram
    participant B as Guest browser
    participant R as Root chain
    participant G as guestRouter
    participant M as GuestAuth
    participant T as ticket.Service
    participant H as Handler
    B->>R: Authorization Guest token
    R->>G: origin guard may answer 403, a session cookie or key is identified, a signed-in non-GET is counted (429 or 500)
    G->>G: provenance door = guest
    G->>M: read group or write group
    M->>T: TicketForGuestToken or TicketForGuestWrite
    T->>T: SHA-256, join on hash and expires_at
    alt unknown, expired, or Closed on write
        M-->>B: 404 not_found (one body)
    else resolved
        M->>M: guest levels snapshot, Guest viewer
        M->>H: request with ticket id
        H->>H: guest_submission_enabled, else 404
        H->>T: re-read ticket, then the route's work
        H-->>B: 2xx, 404, 409, 413 or 429
    end
```

A request to a token route, in the code's order. The root chain runs before the guest router: the
origin guard answers first, and `ActorLimit` counts a signed-in session's non-GET request against
its account. The setting check is in the handler, after the token lookup. On the follow-up the
handler checks Closed before the setting. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/origin_guard.go#originGuard.wrap) (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/middleware/guestauth.go#GuestAuth)

```mermaid
sequenceDiagram
    participant C as Change or resend
    participant O as Outbox row
    participant W as Worker
    participant D as GuestLinkDispatcher
    participant P as PrepareGuestLink
    participant I as IssueGuestLink
    participant E as Email channel
    C->>O: event with GuestLink, no token
    W->>D: claim row
    D->>P: prepare
    opt resend with no ticket id
        P->>P: match tracking number and address
        P->>P: per-ticket budget, once per row
    end
    P->>I: issue
    I->>I: lock ticket row in a transaction
    I->>I: open ticket: delete tokens, insert one
    I->>I: Closed ticket: insert one beside the rest
    I-->>D: event with raw token and stored address
    D->>E: send BASE_URL/g#token
```

How a link is made at send time. A miss or a spent budget returns "nobody to send to" and the
row is settled; an error is retried. (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch) (src: backend/internal/server/handler_guest.go#Server.PrepareGuestLink) (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink)

## Interfaces

### REST

| Method | Path | operationId | Who may call | Answers |
|---|---|---|---|---|
| POST | `/api/v1/guest/tickets` | `guestCreateTicket` | Anyone (persona Guest), `ticket.create` cell gated on `guest_submission_enabled` | `201 {tracking_number}` (or with `custom_fields_saved`, `notice`); `400`, `404`, `413`, `415`, `429` |
| GET | `/api/v1/guest/fields?category_id=` | `guestListFields` | Anyone (persona Guest), `fields.form` gated on `guest_submission_enabled` | `200 [guestField]`; `400`, `404`, `429` |
| POST | `/api/v1/guest/resend` | `guestResend` | Anyone, `guest.resend` gated on `guest_submission_enabled` | `202` empty; `400`, `404`, `413`, `415`, `429` |
| GET | `/api/v1/guest/ticket` | `guestGetTicket` | Guest token, `ticket.read` own, gated on `guest_submission_enabled` | `200` guest view; `404`; `500` on a levels fault |
| POST | `/api/v1/guest/replies` | `guestAddReply` | Guest token (write lookup), `ticket.reply.public` gated on `guest_submission_enabled` | `201` guest reply; `400`, `404`, `409 reopen_window_closed`, `413`, `415`, `429` (a guest's own link over 20 an hour) |
| POST | `/api/v1/guest/follow-up` | `guestFollowUp` | Guest token (read lookup, Closed only), `ticket.follow_up` gated on `guest_submission_enabled` | `201 {tracking_number}`; `400`, `404`, `429` |
| POST | `/api/v1/guest/attachments` | `guestUploadAttachment` | Guest token (write lookup), `ticket.attach` gated on `guest_attachments_enabled` | `201` attachment row; `400`, `404`, `409`, `413`, `415`, `422`, `429`, `503` |

Sources: (src: backend/internal/server/routes.go#Server.guestRouter) (src: docs/api/openapi.yaml#guestCreateTicket) (src: docs/api/openapi.yaml#guestListFields) (src: docs/api/openapi.yaml#guestResend) (src: docs/api/openapi.yaml#guestGetTicket) (src: docs/api/openapi.yaml#guestAddReply) (src: docs/api/openapi.yaml#guestFollowUp) (src: docs/api/openapi.yaml#guestUploadAttachment). The capability cells are in [[capability-table]]; each of the ten routes has an Exception that makes the closed gate `404:not_found` for every caller (src: backend/internal/domain/capability/exceptions.go#Exceptions). The upload's full status list is the pipeline's, in [[attachment-upload-and-storage]].

### MCP tools

Not applicable: no MCP tool reaches the guest routes, and an MCP call is never a guest. Staff
filing for an address with no account through `create_ticket` makes a guest ticket whose guest is
mailed a link: see [[ticket-submission-by-role]] (src: backend/internal/mcp/server.go#Server.registerTools).

### UI

- `frontend/src/pages/GuestTicketPage.tsx` at `/submit`: the public form. Name, email, phone,
  subject, description, category; type and item while `GET /site` says guests see them; asks
  `GET /guest/fields` when a category is chosen and keeps submit disabled until it answers, with
  "Try again" on a failure. Shows the tracking number on success, and the notice when values were
  not saved. (src: frontend/src/pages/GuestTicketPage.tsx#GuestTicketPage)
- `frontend/src/pages/GuestTicketViewPage.tsx` at `/g`: reads the token from `location.hash` once,
  then `history.replaceState(null, '', '/g')` removes it from the address bar and history. Shows
  the thread; a reply box on an open ticket; on a Closed ticket, no reply box and a "Create
  follow-up" button unless `has_follow_up`; "Add files" when `guest_attachments_enabled`, sending
  each file in turn, offering at most what the per-ticket cap and the hourly figure allow. With no
  token it says to open the link from the email, not that the link is dead. (src: frontend/src/pages/GuestTicketViewPage.tsx#GuestTicketViewPage)
- `frontend/src/pages/GuestTrackPage.tsx` at `/track`: tracking number and email; always shows the
  same confirmation, network failure included. (src: frontend/src/pages/GuestTrackPage.tsx#GuestTrackPage)
- `frontend/src/api/guest.ts`: a separate axios instance at `/api/v1/guest` that does not set
  `withCredentials` and never redirects to login. On the same origin the browser still attaches a
  session cookie it holds; the server reads it (rule 13), but no guest handler uses the actor it
  sets. Maps every read failure to `GuestLinkInvalid`. (src: frontend/src/api/guest.ts#getGuestTicket) (src: frontend/src/api/guest.ts#resendGuestLink)
- `frontend/src/pages/admin/settings/GuestAccessSettingsPage.tsx` at `/admin/settings/guest-access`:
  the switches and figures below.
- Routes: (src: frontend/src/router.tsx#guestViewRoute) (src: frontend/src/router.tsx#guestTrackRoute) (src: frontend/src/router.tsx#submitRoute). Code map: [[fe-pages]].

![Guest request form with name, email, optional phone, subject, rich-text description and category](../../assets/screenshots/28-guest-submit.png)

*Screen: guest request form, signed out, main seed. Shot 28-guest-submit.png, captured at 886631b18f9b.*

![Guest ticket page with the reply composer and the name of an attached file shown below the Add files control](../../assets/screenshots/40-guest-ticket-attach.png)

*Screen: guest ticket page, attaching a file, signed out, extras seed. Shot 40-guest-ticket-attach.png, captured at 886631b18f9b.*

## Configuration

| Key | Default | What it changes here |
|---|---|---|
| [[settings-keys#guest_submission_enabled]] | off | Every guest route; turning it on is `400 email_required` while `SMTP_HOST` or `SMTP_FROM` is unset and the stored value is not already on. |
| [[settings-keys#guest_attachments_enabled]] | off | The upload route; read as off while submission is off. |
| [[settings-keys#guest_attachment_max_mb]] | 5 | Guest per-file limit, held to the lower of it and `attachment_max_mb`; out of 1 to 100 reads as 5. |
| [[settings-keys#guest_attachment_max_per_ticket]] | 5 (1 to 50) | Per-ticket cap of guest files. |
| [[settings-keys#guest_attachment_uploads_per_hour]] | 3 (1 to 30) | Hourly uploads per ticket. |
| [[settings-keys#guests_show_types]] | off | Whether the form offers a type; needs submission on. |
| [[settings-keys#guests_show_items]] | off | Whether the form offers an item; needs `guests_show_types`. |
| [[settings-keys]] `guest_cc_enabled` | off | The guest position "Copy recipients only" (1.3.0): guests may be copied and use their copy links, but not file. Refused without email. |
| [[settings-keys]] `ticket_cc_enabled` | off | Copy recipients of every kind (1.3.0); the copy routes and the copy's link answer while it is on. |
| [[settings-keys#reopen_window_days]] | 7 | How long a guest reply may reopen a Resolved ticket. |
| [[settings-keys#closed_reopen_policy]] | `off` | Whether staff may reopen a Closed ticket, after which the guest's links write again. |
| [[settings-keys#ticket_prefix]] | default prefix | Tracking number prefix of guest tickets. |

The five `guest_*` keys and the two `guests_show_*` keys are session-only writes (src: backend/internal/domain/admin/settings.go#settingPolicy). The `email_required` check is in (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings). The getters fall back to the defaults when a value is unset or damaged (src: backend/internal/domain/admin/service.go#Service.GuestAttachmentMaxPerTicket). The save is stricter than that read: `guest_attachment_max_mb` above the instance limit `attachment_max_mb` (or outside 1 to 100) is refused with `400 bad_request`, and nothing is stored (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings).

Environment: [[env-vars#AUTH_RATE_LIMIT_PER_MINUTE]] (default 10, the per-address budget),
[[env-vars#TRUSTED_PROXIES]] (which address is the client), [[env-vars#BASE_URL]] (the link's
origin), `SMTP_HOST` and `SMTP_FROM` (email on) (src: backend/internal/config/config.go#Config.AuthRateLimitPerMinute) (src: backend/internal/config/config.go#Config.EmailEnabled).

## Events and audit

- Events raised that mail a guest link: `ticket.created`, `ticket.replied` (public reply mailed to
  the guest), `ticket.status_changed` (not to Closed), `ticket.resolved`, `ticket.reopened`, and
  `guest.link_resent`. See [[events-and-outbox]] and [[notifications-and-email]].
- A guest reply raises `ticket.replied` with no recipient; a guest upload raises
  `ticket.attachment_added` (src: backend/internal/domain/ticket/service.go#Service.CreateGuestAttachment).
- Audit: a guest submission writes `created`; a guest reply writes `reply_added` with no actor id
  and, when it reopens, `reopened`; every entry from a guest route carries `via` = `guest`
  (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/service.go#AuditActionReplyAdded). The upload path writes no audit entry of its own.
- Logs: a resend that could not be queued (error); a guest-link mail with nobody to send to (info,
  no recipient); a refund that failed (error); the sweep count (info) or failure (warning).

## Security notes

- **The link is the credential.** Only the SHA-256 is stored; the raw token exists in one mail
  and, briefly, in the worker's memory. The outbox refuses a raw token. See
  [[adr-0008-secrets-stored-as-hashes]].
- **Fragment, not path.** The token never reaches a server in a URL: the mail puts it after `#`,
  the page removes it from the address bar, and the API receives it only in the `Authorization`
  header. The guest routes take no token in a path or query.
- **One answer.** Every reason a token fails, a Closed ticket on a write, a setting that is off, and
  a follow-up the route will not make answer the same `404` body, except an archived category (`400`
  with the reason) and a spent address budget (`429`) on the follow-up. The resend answers `202` whatever
  matched, does no lookup on the request, and matches at send time.
- **Remaining timing signal (accepted).** A matched resend holds the single sending worker for a
  mail round trip and a miss for one query; someone who queues a probe and then a mail of their
  own can time their own mail. DESIGN records this rather than claiming it closed. No ADR
  records it yet. (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
- **`GET /site` discloses** whether guest uploads are on and the limits, which the upload route's
  `404` does not; the code comment records this as accepted (src: backend/internal/server/server.go#Server.handleGetSiteConfig).
- **Closed is read-only, not revoked.** A leaked link to a Closed ticket reads it until it
  expires; each resend on a Closed ticket extends read access by 30 days for whoever holds the
  mailbox. See [[adr-0023-closed-is-terminal]].
- **Sequential tracking numbers** make the pair guessable by anyone who knows the address; the
  per-ticket resend budget bounds the lockout this could cause on an open ticket.
- **Attachments stay download-only**: a guest can upload but no guest route renders or lists a
  file. See [[adr-0004-attachments-download-only]].
- **The origin guard runs before the guest token is read.** On every one of the ten guest routes a
  request whose `Origin` the policy does not allow answers `403 origin_not_allowed`, whatever
  credential it carries (src: backend/internal/server/origin_guard.go#originGuard.wrap).
- Budgets count in the database ([[adr-0011-rate-limits-in-database]]); the route classes are in
  [[adr-0017-route-policy-table]]; the viewer is [[adr-0013-viewer-layer]].

## Tests that pin it

- `backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical`: one 404 for every refusal, no token echoed.
- `backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_LevelsAreReadOnlyForAGoodTokenAndAFaultIs500`: levels read only for a good token; a fault is 500.
- `backend/internal/server/handler_guest_test.go#TestGuest_TokenIsRejectedByEveryOtherSurface`: the token is worthless outside the guest router.
- `backend/internal/server/handler_guest_test.go#TestGuest_TokenRoutesRefusedWhenSubmissionDisabled`: the switch suspends links and they come back.
- `backend/internal/server/handler_guest_test.go#TestGuest_AnExpiredRowIsRefusedByTheQuery`: expiry is in the query.
- `backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_RotatesOnlyOnWhatTheGuestIsTold`: which changes rotate.
- `backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_IssueOnAClosedTicketAddsAReadLinkAndKeepsTheOthers`: add, not rotate, on Closed.
- `backend/internal/database/guest_link_rotation_race_test.go#TestIssueGuestLink_ConcurrentSendsLeaveOneWorkingLink`: one link after racing sends.
- `backend/internal/server/handler_guest_outbox_test.go#TestGuestResend_TheRequestDoesTheSameWorkForAMatchAndAMiss`: no lookup on the request.
- `backend/internal/server/handler_guest_outbox_test.go#TestGuestResend_ThroughTheOutbox`: the row holds no token; the send rotates.
- `backend/internal/server/notify/email_injection_test.go#TestEmail_GuestLinkCarriesTheTokenAndNothingElse`: `/g#token`, no ticket id.
- `backend/internal/domain/notification/codec_test.go#TestEncodeEvent_RefusesARawGuestToken`: the outbox refuses a token.
- `backend/internal/server/handler_closed_readonly_test.go#TestGuest_EveryWriteRouteRefusesAClosedTicketWithTheGenericNotFound`: write routes on Closed.
- `backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_RefusedAttemptsHaveTheirOwnBudget`: the refusal budget.
- `backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_EveryRefusalIsTheGenericNotFound`: follow-up refusals.
- `backend/internal/domain/capability/doors_test.go#TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404`: ten routes, each gated with a 404 Exception.

## Rebuild checklist

- [x] C1 tables listed and linked
- [x] C2 routes listed with operationId and capability cell
- [x] C3 MCP twins listed (none)
- [x] C4 settings keys and environment variables linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit actions listed
- [x] C7 UI pages and components named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked
- [x] C10 open questions flagged, not guessed
- [x] C11 every fact a rebuilder needs is stated here, not only cited
- [ ] Feature-specific, token lifetime and scope: a rebuild passes when (a) a token is 32 random
  bytes, stored only as SHA-256, sent as `Authorization: Guest`, and reaches one ticket; (b) it
  expires 30 days after issue in the query; (c) issuing rotates on an open ticket and adds on a
  Closed one, under the ticket row lock, at send time; (d) the write lookup refuses Closed with
  the same 404; (e) every refusal is byte-identical; (f) resend does no lookup and answers 202;
  (g) the budgets in rules 46, 54 and 56 hold. The tests above prove each.

## Open questions

> [!question] DESIGN.md ("Guests") says `GET /guest/fields` answers with `id`, `name`, `field_type`, `options` and `required` "and nothing else". The code's `guestField` also sends `max_length`, and the test allows it. Code and spec disagree; which is meant?

> [!question] DESIGN.md says that when a forced reopen's mail "cannot be sent, the older links stay live until they expire". The code rotates inside `IssueGuestLink`, which commits before the mail is attempted (the comment in `Service.addReply` says a failed send "leaves the old link dead until the retry succeeds"). So after an SMTP failure the older links are already deleted. They stay live only when no send step runs at all. Which reading does DESIGN mean?

> [!question] OpenAPI `guestFollowUp` says the follow-up's "type and item are not copied". Since #711 the code copies the original's type (and item) while guests are shown them and they are still active (`followUpKeep`). The OpenAPI text is stale.

> [!question] `GuestTrackPage` says "If those details match an open ticket ... Any link you were sent before this one has stopped working." The code matches Closed tickets too, and on a Closed ticket the new link is added and older links keep working. The page text disagrees with the code for Closed tickets.

> [!question] Code comments disagree with the code: `handler_guest.go` opens with "Five routes" (there are seven); the upload handler says the cap and the rate are "Neither ... a transaction with the insert" (the cap is checked again inside `CreateGuestAttachment`'s transaction); it also says switching guest submission off "revoked" links (they are suspended and work again).

> [!question] No test pins that `GuestTicketViewPage` removes the token from the address bar (`history.replaceState`). The three page tests (`guest-reply-limit`, `guest-ticket-closed`, `guest-ticket-attach`) set `location.hash` but do not assert it is cleared.

> [!question] `from_you` is true for any reply with no author. `ticket_replies.author_id` is `ON DELETE SET NULL`; no user-delete path was found in the code read, so a staff reply cannot lose its author today, but a future hard delete of users would mark that staff member's replies as the guest's.

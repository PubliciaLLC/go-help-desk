---
title: Guest access
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_guest.go
  - backend/internal/server/handler_guest_position.go
  - backend/internal/middleware/guestauth.go
  - backend/internal/domain/ticket/guesttoken.go
  - backend/queries/guest_tokens.sql
  - backend/internal/database/migrations/000022_guest_access_tokens.up.sql
  - frontend/src/api/guest.ts
  - frontend/src/pages/GuestTicketPage.tsx
  - frontend/src/pages/GuestTicketViewPage.tsx
  - frontend/src/pages/GuestTrackPage.tsx
  - frontend/src/pages/admin/settings/GuestAccessSettingsPage.tsx
design_sections:
  - Guest Submission (Optional, Off by Default)
  - Guests
migrations: ["000005", "000022", "000054", "000065", "000079"]
openapi_tags: [Guest]
aliases: [guest submission, guest link, guest token]
---


# Guest access

A visitor with no account files a ticket on the public form, and the help desk mails them a
link to that one ticket. The link is the whole credential. With it the guest reads the
thread, replies, attaches files (when an administrator allows it), copies other people on the
ticket and opens a follow-up of a closed ticket. A guest who lost the link asks for another
with the tracking number and the address. From 1.3.0 the same link mechanism also carries the
own link of an email-only copy recipient, and a three-state guest position decides what a link
may do. The whole surface is off until an administrator turns on guest submission or the
copy-recipients-only position.

**Spec:** `DESIGN.md`, sections "Guest Submission (Optional, Off by Default)" and "Guests"
(under Custom Fields). This note maps the spec to the code and states what a rebuilder needs.
DESIGN.md wins on conflict.

## Scope

In: the ten routes under `/api/v1/guest` (seven for the link and submission, three for copy
recipients), the guest token (how it is made, stored, looked up, rotated, added, expired and
swept), the send-time step that mints a link, the resend flow, the guest reply and its budget,
the guest's part of uploads and follow-ups, the per-address and per-ticket budgets, the guest
settings and catalogue levels, the guest position as it gates each route, and the three guest
pages.

Out, with the note that holds the detail:

- The copy recipient as a whole (the copy row and its tiers, who may add and remove, the copy
  budgets and mail, the conversion of a copy to an account): [[copy-recipients]]. This note
  covers only the guest routes a copy's link reaches and what they answer.
- The upload pipeline itself (type allow-list, scanning, storage, the order of the checks
  after the budgets): [[attachment-upload-and-storage]]. Download-only: [[attachment-download-only]].
- The follow-up rules shared with account holders (copy rules, one per closed ticket, the
  link flag): [[follow-ups-and-linked-tickets]].
- What a guest may write into custom fields, in full: [[custom-fields]].
- Which levels of the Category > Type > Item tree a guest sees: [[cti-classification]].
- Filing a ticket as staff for an address with no account (a "guest ticket" made by staff):
  [[ticket-submission-by-role]].
- The outbox worker and its retries: [[events-and-outbox]]. Mail templates:
  [[notifications-and-email]], [[email-templates]].
- The viewer and the capability cells: [[viewer-layer]], [[capability-table]].
- The rate-limit store itself: [[rate-limits]].

See also [[email-case]] for how email addresses are stored and compared ignoring case; [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[copy-reach]] for what a copy recipient sees at each copy reach.

## Concepts

- **Guest**: a person with no account who holds a link to one ticket. See [[glossary#Guest]].
- **Guest link**: `<BASE_URL>/g#<token>`. The token is in the URL fragment, which a browser
  never sends to a server.
- **Guest token**: 32 random bytes, hex-encoded (64 characters). The database keeps only its
  SHA-256. Sent in the header `Authorization: Guest <token>`.
- **Principal**: a link belongs to the guest (`guest_access_tokens.cc_id` is NULL, the guest's
  own link) or to one email-only copy recipient (`cc_id` names the copy row, a copy's link).
  Rotation, budgets and what a link may do are per principal. See [[copy-recipients]].
- **Guest position**: one of Off, Copy recipients only and Guest submission, derived from the
  two switches `guest_submission_enabled` and `guest_cc_enabled` (submission wins). See
  [[copy-recipients]] for what each position allows a copy.
- **Read lookup / write lookup**: two ways to resolve a token. The read lookup accepts a
  Closed ticket; the write lookup refuses it with the same error as a bad token.
- **Rotation**: on a ticket that is not Closed, issuing a token first deletes the same
  principal's tokens that existed when the mail was queued, so normally one link per principal works
  at a time.
- **Send-time step**: the token is made when the mail carrying it is sent, not when the
  change commits, so the outbox never holds a raw token. See [[glossary#Outbox]].
- **Tracking number**: the human ticket number a guest is shown and types to ask for a new link.
- **Viewer**: a guest request is a `Guest` viewer bound to one ticket (and, for a copy's link,
  to one copy row). See [[glossary#Viewer]], [[glossary#Persona]], [[glossary#Door]] (the door
  is `guest`).

## Data

| Table | Role here | Data note |
|---|---|---|
| `guest_access_tokens` | Insert on issue; delete per ticket on rotation (guest rows only, `cc_id IS NULL`) or per copy (`cc_id`); read by hash; stamp `last_used_at` on first use; batch delete of expired rows. Columns: `id`, `ticket_id` (FK `tickets`, ON DELETE CASCADE), `token_hash` (UNIQUE), `expires_at`, `created_at`, `last_used_at`; from migration 000079 also `cc_id` (the copy row a link belongs to, NULL for the guest) and `revoked_at` (set when a copy is converted to an account), a composite foreign key `(cc_id, ticket_id)` to `ticket_ccs(id, ticket_id)` ON DELETE CASCADE, and `CHECK (revoked_at IS NULL OR cc_id IS NOT NULL)`, so a guest's own token is never revoked. Indexes on `ticket_id`, on `expires_at` and, partial, on `cc_id`. Migration 000022 made the table and dropped `ticket_replies.guest_token`, which had never held a value. (src: backend/internal/database/migrations/000022_guest_access_tokens.up.sql:12) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:39) | [[data-instance-and-misc#guest_access_tokens]] |
| `tickets` | Insert on submit and follow-up: `guest_email`, `guest_name` (000005), `guest_phone` (000005), `source_channel` = `guest`, `priority` = `medium`. Read by token join, by tracking number plus address, and locked `FOR UPDATE` when a link is issued. | [[data-tickets#tickets]] |
| `ticket_replies` | Insert of a guest reply with `author_id` NULL and `internal` false. A copy's reply through its link also sets `by_cc`, `cc_id` and `cc_email` (000079). | [[data-tickets#ticket_replies]] |
| `ticket_links` | Read for `has_follow_up`; written by a guest follow-up. | [[data-tickets#ticket_links]] |
| `attachments` | Insert with `uploaded_by_guest` true (000054) for a guest's file and for a file a copy uploads through its link; counted for the per-ticket cap. | [[data-attachments#attachments]] |
| `ticket_ccs` | The copy rows the three copy routes list, add and remove, and the row a copy's link names. | [[data-tickets#ticket_ccs]] |
| `custom_field_assignments`, `ticket_custom_field_values` | `visible_to_guests` (000065) decides what the form offers; values written after a guest create. | [[data-custom-fields#custom_field_assignments]], [[data-custom-fields#ticket_custom_field_values]] |
| `rate_limit_counters` | The per-address, per-ticket resend, upload, refusal and reply budgets. | [[data-instance-and-misc#rate_limit_counters]] |
| `notification_outbox` | Rows marked `GuestLink`; never a raw token. | [[data-notifications#notification_outbox]] |
| `settings` | The guest keys in [[guest-access#Configuration]] (see [[settings-keys]]). | [[data-instance-and-misc#settings]] |

## Rules

### The surface

1. `guestRouter` is mounted at `/api/v1/guest`, outside the ticket router, and has ten routes. `POST /tickets`, `GET /fields` and `POST /resend` take no token. The other seven need one and sit in four middleware groups, each its own `GuestAuth`: the read group (`GET /ticket`, `GET /ccs`), the follow-up group (`POST /follow-up`), the remove group (`DELETE /ccs/{ccId}`) and the write group (`POST /replies`, `POST /attachments`, `POST /ccs`). No route takes a ticket id in the path or body: the ticket comes from the token. `DELETE /ccs/{ccId}` takes a copy row id, which the handler compares with the link before it removes anything. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/server/handler_guest.go#Server.guestTicketFromRequest) (src: backend/internal/server/handler_guest.go#Server.handleGuestRemoveCC) (test: backend/internal/domain/capability/doors_test.go#TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404)
2. The first middleware of the guest router stamps the request's provenance door as `guest`, whatever credential header it carries. A ticket created through the public form is audited with `via` = `guest`, no credential kind and no credential id. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/domain/audit/provenance.go#ViaGuest) (test: backend/internal/server/audit_provenance_test.go#TestAuditProvenance_GuestCreateIsGuest)
3. The route policy table classes `GET /ticket`, `POST /follow-up`, `POST /replies`, `POST /attachments` and the three copy routes as `guest`, and `POST /tickets`, `GET /fields` and `POST /resend` as `public`. (src: backend/internal/server/route_policy_test.go#routePolicy) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
4. What a request may do is decided by the guest position, the principal and the kind of ticket (submitted by a guest, which carries a guest address, or by an account). The three routes with no token read the switches in their handler: `POST /tickets` and `GET /fields` need `guest_submission_enabled` (`ReadGuestSubmission`), and `POST /resend` needs a position other than Off (`ReadGuestSwitches`). Every token route reads the five switches once through `admitGuest` after the token is resolved and then asks its gate; the gate functions are in `handler_guest_position.go` and nothing else reads the switches for a guest route. The gates are in the table below. (src: backend/internal/server/handler_guest_position.go#Server.admitGuest) (src: backend/internal/server/handler_guest_position.go#guestLinkMayReach) (src: backend/internal/server/handler_guest_position.go#ccLinkMayReach) (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/server/handler_guest.go#Server.handleGuestResend) (src: backend/internal/domain/admin/service.go#Service.ReadGuestSwitches) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestPosition_EverySiteByPrincipal) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")

| Route | Gate | Answers more than the generic `404` when |
|---|---|---|
| `POST /tickets`, `GET /fields` | `Service.ReadGuestSubmission` | the position is Guest submission |
| `POST /resend` | position from `Service.ReadGuestSwitches` | the position is not Off |
| `GET /ticket`, `POST /replies` | `guestLinkMayReach` | the guest's own link: Guest submission. A copy's link: `ccLinkMayReach` |
| `POST /attachments` | `guestUploadsMayReach` | the guest's own link: `guest_attachments_enabled` and `guestLinkMayReach`. A copy's link: `ticket_cc_attachments_enabled` and `guestLinkMayReach` |
| `POST /follow-up` | own link, Guest submission and a Closed ticket | the guest's own link on a Closed ticket in Guest submission; a copy's link never |
| `GET /ccs`, `DELETE /ccs/{ccId}` | `guestCCsMayReach` | `ticket_cc_enabled` and `guestLinkMayReach` |
| `POST /ccs` | own link and `guestCCsMayReach` | the guest's own link only; a copy's link never |

`ccLinkMayReach` is false while `ticket_cc_enabled` is off or the position is Off. On a guest's ticket it needs Guest submission; on an account's ticket it holds in Copy recipients only as well. It delegates to `admin.CopyReachOf(ccOn, position).Reaches(guestTicket)`, the one rule that `viewer.CopyReach` gives a signed-in copy, a copy's list and a copy's mail too (`CopyReachNone`: switch off or Off; `CopyReachAccountTickets`: Copy recipients only; `CopyReachAll`: Guest submission), so a signed-in copy and a copy's link on one ticket are admitted or refused together. `TestGuestPosition_EverySiteByPrincipal` pins the answers at the three positions (Off, Copy recipients only, Guest submission, with copy recipients and both upload switches on): `GET /ticket` is `404, 404, 200` for the guest's link and for a copy's link on a guest's ticket, and `404, 200, 200` for a copy on an account's ticket; `POST /replies` and `POST /attachments` answer `404, 404, 201` for the first two and `404, 201, 201` for the third; `POST /follow-up` on a Closed ticket is `404, 404, 201` for the guest and `404` throughout for a copy; `GET /fields` is `404, 404, 200`, `POST /tickets` `404, 404, 201` and `POST /resend` `404, 202, 202`. (src: backend/internal/server/handler_guest_position.go#guestUploadsMayReach) (src: backend/internal/server/handler_guest_position.go#guestCCsMayReach) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestPosition_EverySiteByPrincipal)

5. Every "no" from a gate, a missing ticket, or a link the position does not reach is the generic `404 not_found` (`guestNotFound`, the same bytes as the middleware's). A ticket or a switch that cannot be read is a fault: `500 internal_error`, logged, never `404` and never read as off. This holds for the token routes (the guest's link and a copy's), for the upload (a multipart handler of its own), and for the three public routes. (src: backend/internal/server/handler_guest_position.go#Server.admitGuest) (src: backend/internal/server/handler_guest.go#guestNotFound) (test: backend/internal/server/guest_door_faults_test.go#TestGuestDoor_AnUnreadableSwitchIs500) (test: backend/internal/server/guest_door_faults_test.go#TestGuestPublicRoutes_AnUnreadableSwitchIs500) (test: backend/internal/server/guest_door_faults_test.go#TestGuestDoor_ATicketReadFaultIs500) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
6. Links already issued are suspended, not deleted, when the position takes the route from them, and work again when the setting is turned back on. (src: backend/internal/server/handler_guest_position.go#Server.admitGuest) (test: backend/internal/server/handler_guest_test.go#TestGuest_TokenRoutesRefusedWhenSubmissionDisabled) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")

> [!question] DESIGN.md ("Guest Submission (Optional, Off by Default)") says: "**Toggle in admin settings:** when off, all guest routes (both public submission and token-based read/reply/attach) answer 404 to visitors, suspending any links already issued until the setting is turned back on (#424)." The comment above `guestRouter` says: "guestRouter is the whole surface a per-ticket token reaches. Mounted at /api/v1/guest, outside ticketRouter. Submission and re-request are public and throttled; the token routes require a token, which the middleware resolves to exactly one ticket. There is no id parameter anywhere below, so there is nothing for a guest to change in order to reach a different ticket. All routes, public and token-based, are gated on guest_submission_enabled: when off, the instance answers 404 to all guest routes rather than advertising routes it will not serve, suspending existing links until the setting is on again (#424)." The code gates a token route by `admitGuest` and the gate functions, and the resend by the position: with `guest_submission_enabled` off and `guest_cc_enabled` on, `POST /resend` answers `202` and a copy's link reads and replies on an account's ticket (`TestGuestPosition_EverySiteByPrincipal`). The two passages and the code describe different scopes for the same switch. Owner to rule which the spec keeps.

### The token

7. A token is made by `GenerateToken`: 32 bytes from `crypto/rand`, hex-encoded to 64 characters; the stored value is the SHA-256 of that hex text, hex-encoded (64 characters). (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_IsStoredHashedNotRaw) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
8. A token lives at most `GuestTokenTTL`, 30 days from issue (`expires_at = now + 30 days`, set by the server's clock). (src: backend/internal/domain/ticket/guesttoken.go#GuestTokenTTL) (src: backend/internal/domain/ticket/guesttoken.go#Service.issueGuestToken) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_ClosedTicketWithNoLiveLinkGetsANewReadOnlyOne)
9. The lookup hashes the raw value in the service and sends only the hash to the store. The query joins `guest_access_tokens` to `tickets` on `token_hash = $1 AND expires_at > clock_timestamp() AND revoked_at IS NULL`, so an expired or revoked row does not load, exactly like a missing one, and it returns `cc_id`: NULL for the guest's own link, the copy row's id for a copy's. The router's resolvers call `GuestLinkForToken` and `GuestLinkForWrite`, which answer both principals as a `GuestLink` (`Ticket` and `CCID`, the nil UUID for the guest). `TicketForGuestToken` and `TicketForGuestWrite` answer only the guest's own link, so a copy's link is `ErrGuestTokenNotFound` to them; no production code calls them. An empty raw value is refused before any query. (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestLinkForToken) (src: backend/internal/domain/ticket/guesttoken.go#Service.TicketForGuestToken) (src: backend/internal/server/routes.go#guestLinkResult) (src: backend/queries/guest_tokens.sql:35) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLinkForToken_ReportsTheCCRow) (test: backend/internal/server/handler_guest_test.go#TestGuest_AnExpiredRowIsRefusedByTheQuery)
10. A successful lookup stamps `last_used_at` on the row when it is still NULL; a failure to stamp is ignored and the read goes on. (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestLinkForToken) (src: backend/queries/guest_tokens.sql:44)

    > [!question] No test pins this.

11. The read lookup (`GuestLinkForToken`) accepts a Closed ticket. The write lookup (`GuestLinkForWrite`) runs the read lookup and then refuses a ticket whose status is Closed with `ErrGuestTokenNotFound`, the same error as an unknown token. (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestLinkForWrite) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ClosedIsReadableAndNeverWritable) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
12. `GET /ticket`, `GET /ccs`, `POST /follow-up` and `DELETE /ccs/{ccId}` resolve through the read lookup (`resolveGuestToken`). `POST /replies`, `POST /attachments` and `POST /ccs` share one middleware group that resolves through the write lookup (`resolveGuestTokenForWrite`), so a write route added to that group inherits the Closed refusal. The follow-up requires Closed itself; a copy's "Remove me" resolves for a read so that a copy can leave a Closed ticket. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/server/routes.go#Server.resolveGuestTokenForWrite) (test: backend/internal/server/handler_closed_readonly_test.go#TestGuest_EveryWriteRouteRefusesAClosedTicketWithTheGenericNotFound) (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestCCs_ACopyRemovesItselfOnAClosedTicket)

### The middleware

13. `GuestAuth` reads only the `Authorization` header with the exact prefix `Guest ` and trims the rest; a missing header, another scheme (`Bearer` included), an empty token, a token that does not resolve, and a resolved id that is not a UUID or is the nil UUID all answer one `404 not_found` written by `apierr.Write`, byte-identical across causes and without the token in it. A fault looking the token up is `500 internal_error`, logged ("looking up a guest token failed; refusing", without the token), and the handler does not run. (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/middleware/guestauth.go#guestNotFound) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_ANonUUIDTicketIsRefusedLikeABadToken) (test: backend/internal/server/guest_door_faults_test.go#TestGuestDoor_ATokenLookupFaultIs500)
14. A request that passes gets a `Guest` viewer with `GuestTicketID` set, `GuestCCID` set to the copy row for a copy's link and the nil UUID for the guest's own, `Via` = `guest`, and the guest catalogue levels read once from a settings snapshot; the ticket id is also stored under a context key of its own. `GuestAuth` sets no actor. The root chain may already have set one from a session cookie, and no guest handler file refers to the session, which a static test holds. A guest route answers the same whatever session cookie the caller carries (a restricted one, a signed-in one, none). (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/server/viewer.go#Server.guestLevels) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_BuildsAGuestViewer) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_DoesNotProduceAnActor) (test: backend/internal/server/handler_guest_session_independence_test.go#TestGuestHandlers_DoNotReadTheSession) (test: backend/internal/server/handler_guest_session_independence_test.go#TestGuestRoutes_AnswerTheSameWhateverTheSessionCookie)
15. A refused token reads no settings; a fault reading the levels for a good token is `500 internal_error` and the handler does not run. (src: backend/internal/middleware/guestauth.go#GuestAuth) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_LevelsAreReadOnlyForAGoodTokenAndAFaultIs500)
16. The handler's own `404` (position says no, ticket gone) and the middleware's `404` are the same bytes. (src: backend/internal/server/handler_guest.go#guestNotFound) (test: backend/internal/server/handler_guest_test.go#TestGuest_TheTwo404sAreByteIdentical)
17. A guest token authenticates nothing outside the guest router: a `GET` of `/api/v1/tickets`, `/api/v1/tickets/{id}`, `/api/v1/tickets/{id}/replies`, `/api/v1/admin/users` and `/api/v1/me` with it answers `401`. (test: backend/internal/server/handler_guest_test.go#TestGuest_TokenIsRejectedByEveryOtherSurface)
18. All ten guest routes are on the restricted-session allow-list by exact path (the last as the prefix `DELETE /api/v1/guest/ccs/*`), because they never read the session, so a browser with a restricted session still reaches them. The one session effect a guest route keeps is the actor rate limit: it counts a signed-in browser's non-`GET` guest request against that account's session budget. (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/middleware/actorlimit.go#ActorLimit) (test: backend/internal/server/guest_gate_safety_test.go#TestGuestWrites_CountAgainstTheSignedInAccountsBudget)

### Issue, rotation and the send-time step

19. A change that the guest is told about marks its event `GuestLink` and creates no token: the create, a public staff reply mailed to the guest, a status change other than to Closed, a resolution, and a reopen. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (src: backend/internal/domain/ticket/service.go#Service.resolveInTx) (src: backend/internal/domain/ticket/service.go#Service.Reopen) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_AChangeMarksTheEventAndCreatesNoToken) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_RotatesOnlyOnWhatTheGuestIsTold)
20. A reply marks the event only when it will be mailed to the guest (`reporterEmail` not empty and the ticket has a guest address). The guest's own reply, an internal note and a staff reply with `notify_customer` off mint nothing, and the guest's link keeps working. A copy's reply on a guest's ticket is mailed to the guest (`ReplyRecipient` is the guest address), so it does mark the event and rotates the guest's link. (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/service.go#Service.ReplyRecipient) (src: backend/internal/domain/ticket/service.go#Service.AddCopyReplyByLink) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_SurvivesEveryReplyThatMailsNothing) No test pins that a copy's reply on a guest's ticket rotates the guest's link.


21. An assignment does not rotate the link. (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_RotatesOnlyOnWhatTheGuestIsTold)
22. Closing, by `Close`, by a status change to Closed or by the auto-close sweep, neither rotates nor deletes the guest's links; a status change to Closed gives the guest no recipient and no link. (src: backend/internal/domain/ticket/guesttoken.go#guestNotifyTarget) (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_StatusChangeToClosedChangesNothing) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ClosingByStatusTellsNobody) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_AutoCloseKeepsTheLinkForReading) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
23. `EncodeEvent` refuses to queue an event that carries a raw token (`ErrRawGuestToken`), so no outbox row holds one. (src: backend/internal/domain/notification/codec.go#EncodeEvent) (test: backend/internal/domain/notification/codec_test.go#TestEncodeEvent_RefusesARawGuestToken)
24. Only the email channel carries guest links. `notify.NewEmailChannel`, which `main` hands to the change splitter, builds the chain staff-mail step, then `GuestLinkDispatcher`, then the copy-mail step, then the sender. `GuestLinkDispatcher` passes an event without `GuestLink`, and a copy's own mail, straight on; it runs `Server.PrepareGuestLink` for one with it. A step error is returned for the worker to retry; "nobody to send to" is logged at info with the event type (and the ticket id when the event has one), never the recipient, and settled without sending. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/notify/cc_mail.go#NewEmailChannel) (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch) (test: backend/internal/server/notify/outbox_test.go#TestGuestLinkDispatcher)
25. `IssueGuestLink` runs in one transaction: it locks the ticket row (`GetByIDForUpdate`), returns ok=false when the ticket is gone or has no guest address, and otherwise issues a token and returns the event with the raw token, the ticket's stored guest address as recipient and its tracking number. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink) (test: backend/internal/database/guest_link_rotation_race_test.go#TestIssueGuestLink_ConcurrentSendsLeaveOneWorkingLink)
26. On a ticket that is not Closed, issuing deletes every **guest** token of the ticket (`cc_id IS NULL`) made before the mail was queued and inserts the new one, with no grace period; a copy's tokens are not touched, because rotation is per principal. On a Closed ticket it deletes nothing and adds a token beside the existing ones, which the write lookup will refuse. (src: backend/queries/guest_tokens.sql:56) (src: backend/internal/domain/ticket/guesttoken.go#Service.issueGuestToken) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_IssueOnAnOpenTicketStillRotates) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_IssueOnAClosedTicketAddsAReadLinkAndKeepsTheOthers) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
27. A mail queued before a close is still sent after it and carries a working read link. (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_ReplyThenCloseDeliversAWorkingLink) (test: backend/internal/server/handler_closed_readonly_test.go#TestGuest_ReplyThenCloseDeliversAWorkingLink)
28. The rotation commits before the mail is attempted, so a send that then fails leaves the previous link dead until a retry sends a new one; a retry makes another link and removes only links that existed when the mail was queued, so it cannot end a newer mail's link. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink) (src: backend/internal/domain/ticket/service.go#Service.addReply)

> [!question] DESIGN.md ("Guest Submission (Optional, Off by Default)") says of a forced reopen: "Closed is terminal by default; if an operator enables forced reopen (`closed_reopen_policy`) and a staff member reopens the ticket, the guest's links write again as soon as it is not Closed (they belong to the same guest), and the reopen's own mail rotates them all into one fresh link, as any reopen does. If that mail cannot be sent, the older links stay live until they expire." The comment above the guest link step in `Service.addReply` says: "The reply and, when it triggers one, the reopen commit together. Before this the reply could persist while the reopen failed, leaving the ticket Resolved with a user reply sitting under it. Mark the event for a guest link if and only if the reply will be mailed to the guest. The link itself is created when the mail is sent (#164), by IssueGuestLink under the ticket's row lock. reporterEmail is the address this reply will be mailed to, and it is empty in three cases that all used to rotate anyway: an internal note, a staff reply with notify_customer off, and — worst — the guest's own reply, which passes "" because mailing customers their own words back is noise. Each minted a token that reached nobody and killed the one the guest was holding, so replying, the single thing a guest comes back to do, locked them out of their own ticket. Rotation once ran here on autocommit, a DELETE and an INSERT after the reply had landed, and two concurrent replies interleaved into two live tokens. It moved into this transaction, and since #164 to the send, where it holds the ticket's row lock for the same reason. The honest limit: a send rotates before it knows whether the mail got through, so a failed send leaves the old link dead until the retry succeeds. The outbox retries, and /resend mints another." The comment on `IssueGuestLink` says: "IssueGuestLink is the send-time half of a guest link (#164). Given an event marked GuestLink, it re-reads the ticket, issues a token and returns the event carrying the raw token, the current guest address and the tracking number. ok is false when there is no longer anyone to send it to: the ticket was deleted after the event, or has no guest address. The caller then sends nothing. On an open ticket the token rotates. Rotating here rather than at the change moves the moment the previous link dies from the commit to the send — normally seconds later. A rotation does not wait on the mail server succeeding: a retry rotates again. A ticket closed after the event STILL GETS ITS MAIL (#349; #346 skipped it, which is why a guest could not read an answer sent just before the close). It gets a link added beside the existing ones rather than a rotation, and that link can only read: see issueGuestToken. Raw tokens are stored hashed, so the link the guest already holds cannot be re-sent verbatim; when none is live — all expired, or the ticket never had one — this is the guest's only way to the thread, which is why it is issued rather than skipped." `IssueGuestLink` commits the rotation inside its own transaction before the mail is attempted, so after an SMTP failure the older links are already deleted. They stay live only when no send step runs at all. Owner to rule which the spec keeps.

29. The mail's link is `strings.TrimRight(BASE_URL, "/") + "/g#" + token` when the event carries a token and is not a staff mail; otherwise `/tickets/<id>`, and `/track` for the notice that tells a guest requester a copy was added for them. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (test: backend/internal/server/notify/email_injection_test.go#TestEmail_GuestLinkCarriesTheTokenAndNothingElse)
30. The issue path refuses to mint a token for a ticket with no guest address (`hasGuestRecipient`). (src: backend/internal/domain/ticket/guesttoken.go#hasGuestRecipient) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_NotMintedForAnAccountHoldersTicket) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_IsNeverMintedWithoutARecipient)
31. A copy's own link is issued by `IssueCCLink` under the lock of the ticket row and then of the copy row. On a ticket that is not Closed it deletes only that copy's tokens (`DeleteCCGuestAccessTokens`); on a Closed ticket it adds one beside the others. A row that has since been linked to an account gets none. The guest's link and every other copy's are untouched. The copy rules around it are in [[copy-recipients]]. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink) (src: backend/queries/guest_tokens.sql:60) (test: backend/internal/domain/ticket/guesttoken_test.go#TestIssueCCLink_RotatesOnlyThatCC) (test: backend/internal/domain/ticket/guesttoken_test.go#TestIssueCCLink_ALinkedRowGetsNoToken) (test: backend/internal/domain/ticket/guesttoken_test.go#TestIssueCCLink_ClosedTicketAddsBesideTheOthers)
32. An hourly goroutine in `main` deletes expired tokens in batches of 5,000 (`expiredTokenBatch`), oldest first, with `FOR UPDATE SKIP LOCKED` in a materialised CTE, until a batch comes back short; a failure is logged as a warning and a non-zero count at info. It runs after the SAML metadata refresh and before the session sweep. This is housekeeping: an expired token already resolves to nothing. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/ticketstore/ticketstore.go#Store.DeleteExpiredGuestTokens) (src: backend/queries/guest_tokens.sql:76) (test: backend/internal/database/guest_token_batch_test.go#TestDeleteExpiredGuestAccessTokens_NeverDeletesMoreThanItsBatch) (test: backend/internal/domain/ticket/followup_limits_test.go#TestSweepExpiredGuestTokens)

### Submission: `POST /guest/tickets`

33. The handler checks, in order: guest submission on (else `404`; an unreadable switch is `500`); the per-address budget under key `guest-submit:<client prefix>` (else `429 rate_limited` with `Retry-After`); a strict JSON body (unknown field `400 unknown_field`, wrong media type `415`, over 1 MiB `413 request_too_large`); `source_channel` absent (any value sent is `400`); the text format; `guest_email` not blank after trimming; `guest_name` not blank after trimming; `category_id` in the active category list (else `400` "category_id is not a category open to guests"); the guest catalogue levels (a fault is `500` and files nothing); `type_id` and `item_id` for shown levels; `custom_fields` against the offered fields. All of these run before a tracking number is taken. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/respond.go#readJSON) (test: backend/internal/server/handler_guest_test.go#TestGuest_CategoryMustBeOneOpenToGuests) (test: backend/internal/server/handler_guest_test.go#TestGuest_NameIsRequired) (test: backend/internal/server/handler_source_channel_test.go#TestSourceChannel_GuestFormCannotSetIt) (test: backend/internal/server/guest_door_faults_test.go#TestGuestCreate_UnreadableLevelsIs500AndFilesNothing)
34. The body's `format` is optional: absent means `plain`; present, it must be exactly `plain` or `markdown`, else `400 invalid_format`. The body's `priority` is accepted and ignored. (src: backend/internal/server/text_format.go#restTextFormat) (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (test: backend/internal/server/handler_guest_test.go#TestGuest_CannotSetPriority)
35. The ticket is created with `source_channel` `guest`, priority `medium` whatever the body says, `guest_phone` trimmed and optional, the instance tracking prefix, and auto-assignment from `Server.Routing` on the category and the chosen type. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/handler_tickets.go#Server.Routing) (test: backend/internal/server/handler_guest_test.go#TestGuest_CannotSetPriority)
36. The ticket service validates the address with `user.ValidateEmail`: non-ASCII, a display name, or a local part that needs quotation marks is `400`; unneeded quotes are dropped and the stored address is lower-cased. A follow-up that copies the address its ticket already holds is not validated again. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/user/user.go#ValidateEmail) (test: backend/internal/server/handler_guest_test.go#TestGuest_AnAddressThatNeedsQuotesIsRefused) (test: backend/internal/server/handler_guest_test.go#TestGuest_AnAddressWithUnneededQuotesIsStoredWithoutThem) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
37. The ticket service bounds the subject to 500 bytes (not blank) and the description to 50,000 bytes, and refuses NUL or invalid UTF-8 in subject, description, guest name and guest phone. No other length limit on guest name or phone was found: both are `TEXT` columns (`NOT NULL DEFAULT ''`), and the JSON body is capped at 1 MiB. (src: backend/internal/domain/ticket/service.go#MaxSubjectLength) (src: backend/internal/domain/ticket/service.go#checkCreateText) (src: backend/internal/server/respond.go#maxJSONBody) (src: backend/internal/database/migrations/000005_guest_fields.up.sql:2) (src: backend/internal/database/migrations/000005_guest_fields.up.sql:3)
38. `type_id` is read only while guests are shown types, and `item_id` only while they are shown items as well; otherwise the value, a malformed one included, is ignored. For a shown level, absent, `null` and `""` mean no choice and anything that is not a UUID string is `400`. (src: backend/internal/server/handler_guest.go#guestPick) (src: backend/internal/server/handler_guest.go#optionalID) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_GuestOff_TypeAndItemAreIgnored) (test: backend/internal/server/handler_cti_choice_more_test.go#TestCTIChoice_GuestOn_NullEmptyAndNumericIds)
39. `custom_fields` is judged by `CheckGuestValues` before the create, and the values are written after it by `SetGuestCreationValues`, held to the offered set again. It does not end with the request: a client that disconnects does not stop it, and it is given 10 seconds. A failure of that write after the ticket exists, with values sent, answers `201` with `tracking_number`, `custom_fields_saved: false` and a fixed `notice`; without values sent it answers the plain `201`. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/handler_guest.go#guestValuesNotSavedNotice) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestGuestCreate_AFailedValueWriteSaysTheTicketWasReceivedAndToCheckEmail) (spec: DESIGN.md, section "Guests")
40. A successful answer is `201` with exactly one key, `tracking_number`: no ticket id and no token. The link goes by the created mail. A commit whose outcome is unknown (`ErrCommitUnknown`) is `500 outcome_unknown`, "the change may have been saved; check before trying again", on every guest write that ends in `handleError`. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_guest_test.go#TestGuest_SubmissionIsRefusedUntilEnabled) (test: backend/internal/server/handler_custom_fields_limits_test.go#TestGuestCreate_ASavedWriteIsStillTheTrackingNumberAlone) (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved)
41. A guest's create carries no copies: the public form has no copy field, and a create whose actor has no account and names copies is `ErrForbidden`. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket)

### The form's fields: `GET /guest/fields`

42. The handler checks guest submission (`404`) and a budget of its own under `guest-fields:<client prefix>` (`429`) before it builds the guest form's viewer; then it requires a `category_id` query parameter that parses and names an active category (`400` otherwise). (src: backend/internal/server/handler_guest.go#Server.handleGuestFields) (src: backend/internal/server/handler_guest.go#Server.serveGuestFields) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_ViewerIsBuiltOnlyForAnAnsweredRequest) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_HasItsOwnBudget)
43. A staff-only field (#603) is never offered to a guest: `GuestFields` leaves it out whatever its attachment says, and the admin routes refuse to offer a staff-only field to guests. The reverse is refused too: making a field staff only while any place offers it to guests is `400 bad_request` ("field ... is offered to guests at ...: turn off Offer to guests there before making it staff only"), so the administrator turns the offer off first. (src: backend/internal/domain/customfield/service.go#Service.checkNotOfferedToGuests) Each field is answered as `guestField`: `id`, `name`, `field_type`, `options` (omitted when empty), `required` and `max_length`, and nothing else; the viewer is the guest form's whatever credential the request carries. (src: backend/internal/server/handler_guest.go#guestField) (src: backend/internal/server/handler_custom_fields.go#Server.guestFormViewer) (src: backend/internal/domain/customfield/service.go#Service.GuestFields) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_ListsOnlyWhatWasOffered_InANarrowShape) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestGuestOffer_RefusedOnStaffOnlyField)

### Reading: `GET /guest/ticket`

44. The answer is built from a map and passed through `FilterForGuest`: `tracking_number`, `subject`, `description`, `description_format`, `created_at`, `status` (the status name, empty if not found), `replies`, `has_follow_up`. Assignees, groups, reporter id, resolution notes and custom fields are not sent. A copy's link reads the same answer, where its position lets it reach the ticket. (src: backend/internal/server/handler_guest.go#Server.handleGuestGetTicket) (src: backend/internal/domain/ticket/requester_view.go#FilterForGuest) (test: backend/internal/server/handler_guest_test.go#TestGuest_ViewHidesInternalNotesAndStaffIdentities) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestTicketView_ShowsNoCustomFields)
45. Replies leave out internal notes, whoever holds the link, and each is `{id, body, body_format, created_at, from_you, side}`. `side` says who wrote the reply from the viewer's seat: `you` (the only case where `from_you` is true), `requester`, `copy` (another copy's words) or `support`. On the guest's own link, a reply with no author and no copy row is `you`; a copy's reply is `copy`; a reply whose author is the requester account is `requester`; any other is `support`. On a copy's link the guest's words are `requester` and the copy's own are `you`. No reply names its author. (src: backend/internal/domain/ticket/requester_view.go#RepliesFor) (src: backend/internal/domain/ticket/requester_view.go#guestReply) (src: backend/internal/domain/ticket/requester_view.go#guestSide) (test: backend/internal/server/handler_guest_test.go#TestGuest_FromYouDistinguishesTheTwoSides)
46. `has_follow_up` is computed only for a Closed ticket: true when a follow-up link out of it targets a ticket with no account and the same guest address, compared by ASCII case only. (src: backend/internal/server/handler_guest.go#sameGuest) (src: backend/internal/server/handler_guest.go#equalASCIIFold) (test: backend/internal/server/handler_followup_visibility_test.go#TestGuestTicket_SameGuestIsDecidedOnTheAddressByASCIICaseAndNoAccount)

### Replying: `POST /guest/replies`

47. The body takes `body`, an optional `format` and an `internal` flag that is accepted and ignored. The guest's own reply is written through the shared reply path with no author, never internal, never mailed to the guest, and with the lifecycle check only (`CanGuestUpdate`): Closed is refused, a Resolved ticket past `reopen_window_days` is `409 reopen_window_closed`, and a Resolved ticket inside the window is reopened to the configured target status. (src: backend/internal/server/handler_guest.go#Server.handleGuestAddReply) (src: backend/internal/domain/ticket/service.go#Service.AddGuestReply) (src: backend/internal/domain/ticket/ticket.go#CanGuestUpdate) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestReply_HasNoAuthorAndIsNeverInternal) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestReply_ObeysTheLifecycleItDidNotAuthor)
48. A copy's reply through its link is written by `AddCopyReplyByLink`, as the copy and on the copy side, at the tier its row gives; a copy at read, and a row that is not on the ticket, are the generic `404`. Its budget, mail and labelling are in [[copy-recipients]]. (src: backend/internal/server/handler_guest.go#Server.handleGuestAddReply) (src: backend/internal/domain/ticket/service.go#Service.AddCopyReplyByLink) (test: backend/internal/server/handler_guest_cc_reply_test.go#TestGuestReplyByCCLink_ReadOnlyIs404) (test: backend/internal/server/handler_guest_cc_reply_test.go#TestGuestReplyByCCLink_CanReplyIsAccepted)
49. The reply body must not be blank after trimming (`400 bad_request`, "body is required"), must not hold NUL or invalid UTF-8, and is at most 50,000 bytes (`MaxReplyLength`; over it `400 body_too_long`). The guest's own link is budgeted per ticket under `guest-reply:<ticket id>`, 20 an hour (`guestReplyPerHour`): the body is checked first, so a reply refused for its body is not counted; the unit is then taken before the lifecycle check, so a refused attempt (the 21st, and a reply refused with `409 reopen_window_closed`) is counted like any other, and the answer over the budget is `429 rate_limited` with `Retry-After` and stores nothing. A copy's link writes no `guest-reply` row. (src: backend/internal/domain/ticket/service.go#CheckReplyText) (src: backend/internal/domain/ticket/service.go#MaxReplyLength) (src: backend/internal/server/cc_mail.go#guestReplyPerHour) (src: backend/internal/server/handler_guest.go#Server.handleGuestAddReply) (test: backend/internal/server/handler_guest_reply_budget_test.go#TestGuestReply_OwnLinkIsBudgetedPerTicket) (test: backend/internal/server/handler_guest_reply_budget_test.go#TestGuestReply_OwnLinkRefusedBodyIsNotCharged) (test: backend/internal/server/handler_guest_reply_budget_test.go#TestGuestReply_CopyLinkWritesNoOwnLinkRow) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
50. The service decides Closed again on the locked row inside the write transaction; an `ErrClosed` from that check is mapped by `guestWriteError` to the generic `404`, not the `409 ticket_closed` an account holder gets. (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed) (src: backend/internal/server/handler_guest.go#guestWriteError) (test: backend/internal/server/handler_guest_write_error_test.go#TestGuestWriteError_ClosedIsTheGenericNotFound) (test: backend/internal/server/handler_closed_readonly_test.go#TestGuest_AWriteRacingTheCloseIsStillRefusedByTheService)
51. The answer is `201` with the reply in the guest shape (rule 45). (src: backend/internal/server/handler_guest.go#Server.handleGuestAddReply) (src: backend/internal/domain/ticket/requester_view.go#ReplyFor)

### Uploading: `POST /guest/attachments`

52. The handler's order is: `admitGuest` with `guestUploadsMayReach` (else `404`; a fault `500`); for a copy's link, `CopyUploadActor` (a row not on the ticket or at read is the generic `404`, before any budget is spent or byte read); `CanGuestUploadAttachment` (lifecycle only); the per-ticket cap `guest_attachment_max_per_ticket` (`409 guest_attachment_limit`, "This ticket already has the most files a guest can attach (N).", spends no budget); one unit of the fixed refusal budget, 20 per hour per ticket (`429` with `Retry-After` in whole seconds); one unit of the hourly budget `guest_attachment_uploads_per_hour`, keyed by ticket id (`429` with `Retry-After` in whole seconds, at least 1); then the shared upload pipeline with a per-file limit of the lower of `guest_attachment_max_mb` and `attachment_max_mb`. A copy's link spends the same per-ticket cap and the same hourly and refusal budgets as the guest. (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/server/handler_guest.go#guestRefusalsPerHour) (src: backend/internal/server/handler_guest.go#Server.guestAttachmentMaxBytes) (src: backend/internal/server/handler_guest.go#retryAfterSeconds) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_ARefusedByCapUploadDoesNotSpendTheRate) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_RateIsPerLinkPerHourAndRecovers) (test: backend/internal/server/handler_guest_cc_upload_test.go#TestGuestUpload_CopyLinkSharesTheCap) (test: backend/internal/server/handler_guest_cc_upload_test.go#TestGuestUpload_ACCLinkSpendsTheGuestsHour) (test: backend/internal/server/handler_guest_cc_upload_test.go#TestGuestUpload_ReadOnlyCCSpendsNothingReadsNothing) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
53. The refusal unit is given back when the upload is accepted and when the hourly budget refuses or fails; the hourly unit is given back only for a 4xx with code `too_large`, `bad_request`, `invalid_filename` or `unsupported_type`. The refunds made after the pipeline has answered run on a context that ignores the client hanging up; the refusal-budget refunds made when the hourly budget refuses or fails use the request context. A refund failure is logged and swallowed. (src: backend/internal/server/handler_guest.go#refundable) (src: backend/internal/server/handler_guest.go#Server.refundGuestUnit) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_APreScanMistakeIsRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AMalwareVerdictIsNotRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AnHourly429DoesNotSpendTheRefusalBudget)
54. The insert goes through `CreateGuestAttachment`, which locks the ticket row, refuses Closed (and a Resolved ticket past its reopen window), counts guest uploads and refuses at the cap inside the same transaction; the row has `uploaded_by_guest` true. Staff and reporter files do not count toward the cap. A commit whose outcome is unknown keeps the file and answers `500 outcome_unknown` (pinned through a session upload; the guest route runs the same pipeline). (src: backend/internal/domain/ticket/service.go#Service.CreateGuestAttachment) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (test: backend/internal/database/guest_attachment_cap_race_test.go#TestCreateGuestAttachment_ParallelUploadsCannotOvershootTheCap) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_StaffAttachmentsDoNotCountTowardTheCap) (test: backend/internal/server/handler_attachments_outcome_test.go#TestUpload_AnUnknownCommitKeepsTheFileAndSaysSo)
55. The guest cannot list or download attachments: the guest read has no attachment list and no guest route serves a file. See [[adr-0004-attachments-download-only]]. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/server/handler_guest.go#Server.handleGuestGetTicket) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")

### Follow-up: `POST /guest/follow-up`

56. The handler checks, in order: the gate (a ticket from the read lookup that is Closed, the guest's own link, Guest submission; else `404`, and a fault `500`); the per-address budget, shared with submission under `guest-submit:<client prefix>` (`429`). The request body is not read. (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_SharesTheGuestSubmissionBudget)
57. The new ticket is made by `CreateRequesterFollowUpKeeping` as a `RoleUser` actor with no user id, channel `guest`, the original's guest address, name and phone, and the original's type (and item) only while guests are shown them and they are still active; the service's `ErrNotClosed`, `ErrFollowUpExists` and `ErrForbidden` answer `404`, and `ErrValidation` (an archived category) answers `400` with the reason. A type or item archived since is not a refusal: an archived item drops only the item, and an archived type drops the type and the item, so the follow-up is filed on the category alone and answers `201`. The answer is `201 {tracking_number}`; the new link goes by the follow-up mail. The OpenAPI description of `guestFollowUp` still says "Its type and item are not copied", which the code no longer does (since #711). (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (src: backend/internal/domain/ticket/service.go#Service.CreateRequesterFollowUpKeeping) (src: backend/internal/server/handler_tickets.go#Server.followUpKeep) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_EveryRefusalIsTheGenericNotFound) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_AnArchivedCategoryIsA400WithTheReason) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestFollowUpKeepsWhatIsShownAndRoutesOnTheType)

### Resend: `POST /guest/resend`

58. The handler answers `404` when the guest position is Off (a switch that cannot be read is `500`, not `404`). It then checks the per-address budget under `guest-resend:<client prefix>` (`429`), decodes an optional JSON body (none is `{}`), trims `tracking_number` and `email`, and, when both are non-empty, queues one `guest.link_resent` event carrying what was typed, with no lookup, unless either holds a NUL or is not valid UTF-8: then nothing is queued (`RequestGuestLink` refuses it before the dispatch), and the answer is the same `202`. A queueing failure is logged. The answer is `202` with an empty body in every case past the decoder. (src: backend/internal/server/handler_guest.go#Server.handleGuestResend) (src: backend/internal/domain/ticket/guesttoken.go#Service.RequestGuestLink) (test: backend/internal/server/handler_guest_outbox_test.go#TestGuestResend_TheRequestDoesTheSameWorkForAMatchAndAMiss) (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendIsNotAnExistenceOracle) (test: backend/internal/domain/ticket/guesttoken_test.go#TestRequestGuestLink_ANULInEitherHalfQueuesNothing) (test: backend/internal/server/guest_door_faults_test.go#TestGuestPublicRoutes_AnUnreadableSwitchIs500)
59. At send time `PrepareGuestLink` matches the typed pair with `GuestTicketIDFor`: a non-ASCII or invalid address matches nothing; otherwise the query needs the exact tracking number and `lower(guest_email) = lower(<typed>)`, and a Closed ticket matches. When it matches, the guest's own link is sent in Guest submission only (the switches are read again at send time, and a read fault is returned for a retry); in Copy recipients only it sends nothing for a guest's ticket, whatever address matched. A pair that names no guest ticket goes on to `prepareCCResend`. A miss sends nothing and spends nothing. (src: backend/internal/server/handler_guest.go#Server.PrepareGuestLink) (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestTicketIDFor) (src: backend/queries/guest_tokens.sql:62) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ReRequestNeedsBothHalvesAndStillFindsAClosedTicket) (test: backend/internal/server/handler_guest_test.go#TestGuest_AMissDoesNotSpendTheTicketsBudget) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestResend_CopyOnlyNeverSendsAGuestTicketsLink)
60. A match in Guest submission spends the per-ticket budget, one per ticket per 5 minutes, charged once per outbox row (a retry skips the charge only when an earlier attempt of that row was counted and allowed, recorded in a marker kept seven days; a retry with no marker is counted, and dropped if the budget is spent; outside the worker, with no row, the call is simply counted); over the budget nothing is sent and nothing rotates; a counter error is returned so the worker retries. Then `IssueGuestLink` mails the stored address. (src: backend/internal/server/handler_guest.go#Server.PrepareGuestLink) (src: backend/internal/server/handler_password_reset.go#allowOncePerRow) (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce) (src: backend/internal/server/server.go#New) (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendBudgetIsOnePerTicketPerFiveMinutes) (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendBudgetIsActuallyConsulted) (test: backend/internal/server/handler_guest_outbox_test.go#TestGuestResend_AFailedSendIsRetriedNotSwallowedByTheBudget)
61. A copy's resend (the typed pair is an email-only copy's address on that ticket, and the guest's own address is never matched as a copy) is decided by `prepareCCResend`: it is sent when `ccLinkMayReach` says the link reaches that kind of ticket, and it is charged to the copy row's own budget, one per row per 5 minutes under `guest-resend:<ticket id>:<copy id>`, so the guest's budget is not spent. It then runs `IssueCCLink` (rule 31). (src: backend/internal/server/handler_guest.go#Server.prepareCCResend) (src: backend/internal/domain/ticket/guesttoken.go#Service.CCLinkTargetFor) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestResend_CopyOnlyCCGetsItsLink) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestResend_ACopysBudgetIsOnePerRowPerFiveMinutes) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestResend_ACopyOnAGuestTicketGetsItsLink) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestResend_ACopyOnAGuestTicketIsNotSentInCopyOnly)

> [!question] DESIGN.md ("Guest Submission (Optional, Off by Default)") says: "The per-ticket resend budget is charged on a row's first delivery attempt only, so a resend whose first send fails is retried rather than refused. The exception: a row whose first claim never reached the budget (the worker stopped mid-batch, or the lookup failed) comes back on a later attempt uncharged, at the cost of one extra rotation." The comment on `Limiter.AllowOnce` says: "AllowOnce is Allow for a send-time budget charged once per queued row, where the worker may run the same row several times. onceID identifies the row. A retry skips the charge only if an earlier attempt of THAT row really made it, which is recorded (as a marker key of its own) after the count came back allowed. The attempt number cannot say this: the first attempt may have failed before it reached the budget, or its count may have failed to write, and a retry that skipped on "attempt > 1" went through uncounted. Without a marker the retry is counted like any first attempt, and refused if the budget is spent. A row that was charged and allowed is allowed on every retry, whatever has been counted since: the budget was spent on it, and refusing it now would drop a request half-delivered. If the marker cannot be written the call is an error and the retry counts again, which can charge a row twice and never lets one through uncounted." The code counts that retry, because no marker exists, and drops it if the budget is spent. DESIGN's "Once per queued row" bullet under "Rate limits (#621)" describes the code. Owner to rule which the spec keeps.

62. `guest.link_resent` uses the `guest_link.tmpl` mail template and is not delivered to webhooks. (src: backend/internal/server/notify/email.go#emailTemplateFor) (test: backend/internal/server/notify/webhook_test.go#TestDispatch_WildcardExcludesGuestLinkResent)

### Budgets

63. The three per-address budgets (`guest-submit:`, `guest-fields:`, `guest-resend:`) share the `auth` limiter: `AUTH_RATE_LIMIT_PER_MINUTE` per one-minute window (default 10), keyed by the client address. `ClientAddr` returns the address that `ClientAddress` decided once for the request; the handler reduces it with `ticket.ClientPrefix`, which keeps an IPv4 address whole, unmaps an IPv4-mapped one and reduces an IPv6 address to its /64. `ClientAddress` reads `X-Forwarded-For` only from proxies in `TRUSTED_PROXIES`, and `ClientAddr` never reads the header itself. A limit of 0 allows everything; a negative value stops the server at start. A counter that cannot be taken refuses the request with `500` (tested on `GET /guest/fields`). (src: backend/internal/server/server.go#New) (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/domain/ticket/actor.go#ClientPrefix) (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/middleware/ratelimit.go#ClientAddr) (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_IsThrottled) (test: backend/internal/server/handler_guest_custom_fields_test.go#TestGuestFields_RefusesWhenTheCounterCannotBeUsed) (test: backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative)
64. The per-ticket budgets live in the database like every limiter: `guest-resend` (1 per 5 minutes), `guest-upload` (the setting per hour, read on each use), `guest-refusal` (20 per hour) and `guest-reply` (20 per hour per ticket, for the replies a guest's own link makes). A refused attempt is counted like any other, so the row reads one more than the limit after the first refusal. (src: backend/internal/server/server.go#New) (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_RefusedAttemptsHaveTheirOwnBudget) (test: backend/internal/server/handler_guest_reply_budget_test.go#TestGuestReply_OwnLinkIsBudgetedPerTicket)

Stored counter keys. `Limiter.storeKey` puts the limiter's name first, so the rows are `auth:guest-submit:<client prefix>`, `auth:guest-fields:<client prefix>` and `auth:guest-resend:<client prefix>` (the three per-address budgets share the `auth` limiter), `guest-resend:<ticket id>`, `guest-upload:<ticket id>`, `guest-refusal:<ticket id>`, `guest-reply:<ticket id>`, and the rule 60 marker `guest-resend:once:<outbox row id>:<ticket id>`. A copy's resend is `guest-resend:<ticket id>:<copy id>` with the marker `guest-resend:once:<outbox row id>:<ticket id>:<copy id>`. The client prefix is stored as text and is not hashed: `2001:db8:1:2::/64` for an IPv6 client, so the row is `auth:guest-submit:2001:db8:1:2::/64`, not the full address. (src: backend/internal/ratelimit/ratelimit.go#Limiter.storeKey) (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce) (src: backend/internal/domain/ticket/actor.go#ClientPrefix)

### What `GET /site` tells the guest pages

65. `GET /api/v1/site` (public) carries `guest_submission_enabled`, `guest_attachments_enabled`, `guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_max_per_ticket`, `ticket_cc_attachments_enabled` and the effective `guests_show_types` and `guests_show_items`; while either upload switch is effective it adds `guest_attachment_max_bytes` (the lower limit), `guest_attachment_max_per_ticket`, `guest_attachment_uploads_per_hour` and `attachment_allowed_types` (the accepted extensions, sorted). `guest_submission_enabled` and `guest_attachments_enabled` here are display reads that fall back to off; the guest routes themselves read with errors (rule 5). (src: backend/internal/server/server.go#Server.handleGetSiteConfig) (src: backend/internal/domain/admin/service.go#Service.GuestSubmissionEnabled) (test: backend/internal/server/handler_guest_attachments_setting_test.go#TestSiteConfig_SaysWhetherGuestsMayAttachAndTheEffectiveLimit) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestSiteConfig_CarriesThePerTicketCap) (test: backend/internal/server/handler_cc_settings_test.go#TestSite_CarriesCCKeys)

### The copy routes: `GET`, `POST` and `DELETE /guest/ccs`

The rules for copies as a whole (the three guest positions, who may add and remove, the budgets, the mail and the conversion on proof) are in [[copy-recipients]]. The rules below cover what the guest routes answer.

66. `GET /ccs` answers `200 {ccs, total}`. The guest's own link gets the copies in the requester's shape (`id`, `email`, `added_by`, `removable`); a copy's link gets its own row only (`id`, `email`, `self: true`, and `access` when the tier has a name). (src: backend/internal/server/handler_guest.go#Server.handleGuestListCCs) (src: backend/internal/server/handler_ccs.go#requesterCCList) (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestCCs_OwnLinkAddsListsAndRemoves) (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestCCs_CCLinkSeesItselfAndChangesNothingElse)
67. `POST /ccs` takes `{"emails": [...]}` and only the guest's own link adds (a copy's link is the generic `404`); the call is made as a guest actor carrying the client address, and answers `200` with the list in the requester's shape. A refused copy is the answer `ccAnswerErr` gives (`400`, `409 cc_is_requester` or `cc_limit`, `422 cc_address_unavailable` or `cc_needs_account`, `429 rate_limited` with `Retry-After`); a Closed ticket is the generic `404`, where the requester's own add gets `409 ticket_closed`. (src: backend/internal/server/handler_guest.go#Server.handleGuestAddCC) (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestCCs_AddOnAClosedTicketIs404) (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestCCs_OwnLinkAddsListsAndRemoves)
68. `DELETE /ccs/{ccId}` answers `204`. A `ccId` that is not a UUID, a row of another ticket, a row a copy's link does not own, and a row on this ticket that the link may not remove (one staff added) are the same generic `404`: a `403` would say the row is there. (src: backend/internal/server/handler_guest.go#Server.handleGuestRemoveCC) (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestRemoveCC_AnotherTicketsRowIsTheSame404) (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestRemoveCC_AStaffRowOnTheSameTicketIsTheSame404)
69. After a proof of an address (signup, a password reset, OIDC or SAML), `convertCopies` links the email-only copy rows for that address to the account. The conversion reads `allowed_email_domains` at each conversion. A list that cannot be read converts no copy: the copy stays email-only, the proof itself still succeeds with its usual answer, and the failure is logged at ERROR as `copy conversion failed` with the user id, the proof kind and the error; the copy converts at a later proof. A sign-in, a signup or a provisioning refuses when the list cannot be read, so a conversion is the part of a proof that keeps its copy instead (see [[authn-overview]]). (src: backend/internal/server/handler_proof_convert.go#Server.convertCopies) (src: backend/internal/domain/ticket/cc_convert.go#Service.ConvertEmailOnlyCCs) (test: backend/internal/server/allowed_domains_fault_test.go#TestResetPassword_AnUnreadableDomainListKeepsTheCopy) (test: backend/internal/server/allowed_domains_fault_test.go#TestOIDC_AnUnreadableDomainListRefusesTheSignIn) (test: backend/internal/server/allowed_domains_fault_test.go#TestSignup_AnUnreadableDomainListIs500)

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
14. A resend with the guest position Off: `404`. (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendIsRefusedUntilEnabled)
15. A Closed ticket whose links have all expired gets a mail: the mail carries a new read-only link that expires 30 days after issue. (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_ClosedTicketWithNoLiveLinkGetsANewReadOnlyOne)
16. Concurrent sends for one open ticket: exactly one link works afterwards. (test: backend/internal/database/guest_link_rotation_race_test.go#TestIssueGuestLink_ConcurrentSendsLeaveOneWorkingLink)
17. An operator with `closed_reopen_policy` allowing it reopens a guest's Closed ticket: a link issued after the reopen writes again. (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_AReopenedGuestTicketIsWritableAgain)
18. A guest tries to reopen a Closed ticket by any route, under every policy: refused, the ticket stays Closed. (test: backend/internal/server/handler_closed_reopen_policy_test.go#TestClosedReopenPolicy_GuestsNeverReopen)
19. A follow-up link that points at another person's ticket: `has_follow_up` is false; a look-alike address (Kelvin sign, long s) is not the same guest. (test: backend/internal/server/handler_followup_visibility_test.go#TestGuestTicket_AFollowUpLinkToSomeoneElsesTicketIsNotCounted) (test: backend/internal/server/handler_followup_visibility_test.go#TestGuestTicket_SameGuestIsDecidedOnTheAddressByASCIICaseAndNoAccount)
20. A guest with a valid link while the position takes the route away: the middleware resolves the token (one query, and `last_used_at` is stamped if still NULL) and `admitGuest` reads the switches before the handler answers `404`. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestLinkForToken) (src: backend/internal/server/handler_guest_position.go#Server.admitGuest)

    > [!question] No test pins this.

21. The twenty-first reply in an hour on one guest ticket: `429 rate_limited` with `Retry-After`, nothing stored, and the counter reads 21. Another guest ticket has a budget of its own. (test: backend/internal/server/handler_guest_reply_budget_test.go#TestGuestReply_OwnLinkIsBudgetedPerTicket)
22. A reply refused for its body (blank, over 50,000 bytes, a NUL byte): `400`, nothing stored and no unit spent. (test: backend/internal/server/handler_guest_reply_budget_test.go#TestGuestReply_OwnLinkRefusedBodyIsNotCharged)
23. A copy's link on a guest's ticket in Copy recipients only: the generic `404` on read, reply and upload; the same link answers in Guest submission. (test: backend/internal/server/handler_guest_cc_reply_test.go#TestGuestReplyByCCLink_IsRefusedWhereTheLinkDoesNotReach) (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_OnGuestTicketNeedsSubmission) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestPosition_EverySiteByPrincipal)
24. A copy's link on an account's ticket with `ticket_cc_enabled` off: the generic `404` on read and on reply, and it reads again when the switch is back. (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_DiesWhenTicketCCIsOff) (test: backend/internal/server/handler_guest_cc_reply_test.go#TestGuestReplyByCCLink_IsRefusedWhereTheLinkDoesNotReach)
25. A copy's link tries to open a follow-up: `404`. (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_FollowUpIs404)
26. A browser whose session is restricted calls a guest route: it is answered as with no session. (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_WorksWithRestrictedCookie) (test: backend/internal/server/handler_guest_session_independence_test.go#TestGuestRoutes_AnswerTheSameWhateverTheSessionCookie)
27. The token lookup, the ticket read or a switch read fails: `500 internal_error`, not `404`, and the log line never carries the raw token. (test: backend/internal/server/guest_door_faults_test.go#TestGuestDoor_ATokenLookupFaultIs500) (test: backend/internal/server/guest_door_faults_test.go#TestGuestDoor_AnUnreadableSwitchIs500)
28. A guest ticket filed by staff while email is off has no working link until email is on and guest submission is on. The 201 and its warning are pinned by a test (Added with #858, not yet at verified_at: `TestCreateTicket_OnBehalf_EmailOff_SwitchDoesNotChangeTheAnswer`). That with email off `IssueGuestLink` still mints a token that no mail carries is read from the code and not pinned by a test: the send-time step runs first, then the mail is dropped. (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch) (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch)
29. A restart with email configured, before a `created` outbox row for such a ticket is settled, can still send that row, and with it a guest link. That link answers `404` while guest submission is off. Read from the code, not pinned by a test. (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch)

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
    G->>M: read, follow-up, remove or write group
    M->>T: GuestLinkForToken or GuestLinkForWrite
    T->>T: SHA-256, join on hash, expiry and revoked_at
    alt unknown, expired, revoked, or Closed on write
        M-->>B: 404 not_found (one body)
    else resolved
        M->>M: guest levels snapshot, Guest viewer (ticket id, copy row or nil)
        M->>H: request with ticket id
        H->>H: admitGuest: read the ticket and the five switches, ask the route's gate
        alt the gate says no, or a read fails
            H-->>B: 404 (one body) or 500
        else the gate admits
            H->>T: the route's work
            H-->>B: 2xx, 404, 409, 413 or 429
        end
    end
```

A request to a token route, in the code's order. The root chain runs before the guest router: the origin guard answers first, and `ActorLimit` counts a signed-in session's non-GET request against its account. The position check is in the handler, after the token lookup. On the follow-up the gate asks Closed, the guest's own link and Guest submission together. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/origin_guard.go#originGuard.wrap) (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/server/handler_guest_position.go#Server.admitGuest)

```mermaid
sequenceDiagram
    participant C as Change or resend
    participant O as Outbox row
    participant W as Worker
    participant D as GuestLinkDispatcher
    participant P as PrepareGuestLink
    participant I as IssueGuestLink
    participant E as Copy-mail step and email sender
    C->>O: event with GuestLink, no token
    W->>D: claim row
    D->>P: prepare
    opt resend with no ticket id
        P->>P: match tracking number and address
        P->>P: no guest match: prepareCCResend for a copy
        P->>P: Guest submission only, then per-ticket budget once per row
    end
    P->>I: issue
    I->>I: lock ticket row in a transaction
    I->>I: open ticket: delete guest tokens, insert one
    I->>I: Closed ticket: insert one beside the rest
    I-->>D: event with raw token and stored address
    D->>E: send BASE_URL/g#token
```

How a link is made at send time. A miss, a position that does not send, or a spent budget returns "nobody to send to" and the row is settled; an error is retried. (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch) (src: backend/internal/server/handler_guest.go#Server.PrepareGuestLink) (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink)

**Changing the requester (#857).** When a staff change moves a guest ticket to a different address, every guest link the ticket has is deleted in the change's transaction, whatever the status, so the old address's link answers the generic `404`. A change that keeps the same address (only the name or phone changes) keeps the links. Copy links are not touched. The resend form then matches only the new address. A change to an account ends the guest links the same way.

## Interfaces

### REST

| Method | Path | operationId | Who may call | Answers |
|---|---|---|---|---|
| POST | `/api/v1/guest/tickets` | `guestCreateTicket` | Anyone (persona Guest), `ticket.create` cell gated on `guest_submission_enabled` | `201 {tracking_number}` (or with `custom_fields_saved`, `notice`); `400`, `404`, `413`, `415`, `429`, `500` |
| GET | `/api/v1/guest/fields?category_id=` | `guestListFields` | Anyone (persona Guest), `fields.form` gated on `guest_submission_enabled` | `200 [guestField]`; `400`, `404`, `429`, `500` |
| POST | `/api/v1/guest/resend` | `guestResend` | Anyone, `guest.resend` gated on `guest_submission_enabled` (the code lets Copy recipients only through: rule 58) | `202` empty; `400`, `404`, `413`, `415`, `429`, `500` |
| GET | `/api/v1/guest/ticket` | `guestGetTicket` | Guest token, `ticket.read` own, gated by `guestLinkMayReach` | `200` guest view; `404`; `500` on a fault |
| POST | `/api/v1/guest/replies` | `guestAddReply` | Guest token (write lookup), `ticket.reply.public` gated by `guestLinkMayReach` | `201` guest reply; `400`, `404`, `409 reopen_window_closed`, `413`, `415`, `429` (a guest's own link over 20 an hour), `500` |
| POST | `/api/v1/guest/follow-up` | `guestFollowUp` | The guest's own token (read lookup, Closed only), `ticket.follow_up` | `201 {tracking_number}`; `400`, `404`, `429`, `500` |
| POST | `/api/v1/guest/attachments` | `guestUploadAttachment` | Guest token (write lookup), `ticket.attach` gated by `guestUploadsMayReach` | `201` attachment row; `400`, `404`, `409`, `413`, `415`, `422`, `429`, `503`, `500` |
| GET | `/api/v1/guest/ccs` | `guestListCCs` | Guest token (read lookup), `guestCCsMayReach` | `200 {ccs, total}`; `404`, `500` |
| POST | `/api/v1/guest/ccs` | `guestAddCCs` | The guest's own token (write lookup), `guestCCsMayReach` | `200 {ccs, total}`; `400`, `404`, `409`, `413`, `415`, `422`, `429`, `500` |
| DELETE | `/api/v1/guest/ccs/{ccId}` | `guestRemoveCC` | Guest token (read lookup), `guestCCsMayReach` | `204`; `404`, `500` |

Sources: (src: backend/internal/server/routes.go#Server.guestRouter) (src: docs/api/openapi.yaml#guestCreateTicket) (src: docs/api/openapi.yaml#guestListFields) (src: docs/api/openapi.yaml#guestResend) (src: docs/api/openapi.yaml#guestGetTicket) (src: docs/api/openapi.yaml#guestAddReply) (src: docs/api/openapi.yaml#guestFollowUp) (src: docs/api/openapi.yaml#guestUploadAttachment) (src: docs/api/openapi.yaml#guestListCCs) (src: docs/api/openapi.yaml#guestAddCCs) (src: docs/api/openapi.yaml#guestRemoveCC). The capability cells are in [[capability-table]]; each of the ten routes has an Exception that makes the closed gate `404:not_found` for every caller (src: backend/internal/domain/capability/exceptions.go#Exceptions). The upload's full status list is the pipeline's, in [[attachment-upload-and-storage]]. The copy routes' bodies are in [[copy-recipients]].

### MCP tools

Not applicable: no MCP tool reaches the guest routes, and an MCP call is never a guest. Staff
filing for an address with no account through `create_ticket` makes a guest ticket whose guest is
mailed a link: see [[ticket-submission-by-role]] (src: backend/internal/mcp/server.go#Server.registerTools).

### UI

- `frontend/src/pages/GuestTicketPage.tsx` at `/submit`: the public form. Name, email, phone,
  subject, description, category; type and item while `GET /site` says guests see them; asks
  `GET /guest/fields` when a category is chosen and keeps submit disabled until it answers, with
  "Try again" on a failure. Sends `format: 'markdown'`. Shows the tracking number on success, and the notice when values were
  not saved. (src: frontend/src/pages/GuestTicketPage.tsx#GuestTicketPage)
- `frontend/src/pages/GuestTicketViewPage.tsx` at `/g`: reads the token from `location.hash` once,
  then `history.replaceState(null, '', '/g')` removes it from the address bar and history. Shows
  the thread, each reply labelled by its `side` (`guestReplyLabel`); a reply box on an open ticket
  and the text "You have sent a lot of replies in the last hour. Please wait a while and try again."
  on a `429`; on a Closed ticket, no reply box and, for a guest's own link, a "Create follow-up" button unless `has_follow_up`;
  "Add files" when the link may attach (a guest's own link follows `guest_attachments_enabled`, a copy's
  link `ticket_cc_attachments_enabled`, and the page waits for the copy list before it decides), sending
  each file in turn, offering at most what the per-ticket cap and the hourly figure allow. A copy's own
  link also shows a "You were copied on this ticket" notice with "Remove me" and, for a read-only copy,
  no reply box and no upload. With no token it says to open the link from the email, not that the link is
  dead, and redeems a copy link kept in the tab through `POST /me/cc-link` after sign-in. (src: frontend/src/pages/GuestTicketViewPage.tsx#GuestTicketViewPage) (src: frontend/src/lib/guestReplyLabel.ts#guestReplyLabel) (test: frontend/src/pages/guest-reply-limit.test.tsx#"says the hourly budget is spent when the server answers 429") (test: frontend/src/pages/guest-cc-link.test.tsx#"notice: a read-only copy gets no reply box and no attach") Tested by `frontend/src/pages/guest-token-address.test.tsx`.


- `frontend/src/pages/GuestTrackPage.tsx` at `/track`: tracking number and email; always shows the
  same confirmation, network failure included. (src: frontend/src/pages/GuestTrackPage.tsx#GuestTrackPage)
- `frontend/src/api/guest.ts`: a separate axios instance at `/api/v1/guest` that does not set
  `withCredentials` and never redirects to login. On the same origin the browser still attaches a
  session cookie it holds; the server reads it (rule 14), but no guest handler uses the actor it
  sets. Maps a `401` or `404` on the ticket read to `GuestLinkInvalid`. It has calls for the copy list and "Remove me"
  and none for the add. (src: frontend/src/api/guest.ts#getGuestTicket) (src: frontend/src/api/guest.ts#resendGuestLink) (src: frontend/src/api/guest.ts#listGuestCCs)
- `frontend/src/pages/admin/settings/GuestAccessSettingsPage.tsx` at `/admin/settings/guest-access`:
  the three-position radio group (Off, Copy recipients only, Guest submission), the switch "Guests may
  attach files", "Show Types to guests" and "Show Items to guests", the guest per-file size slider and the
  two number fields below. The page says the three limits also cover a copy's uploads, which have their own
  switch under System, General, Tickets. (src: frontend/src/pages/admin/settings/GuestAccessSettingsPage.tsx#GuestAccessSettingsPage)
- Routes: (src: frontend/src/router.tsx#guestViewRoute) (src: frontend/src/router.tsx#guestTrackRoute) (src: frontend/src/router.tsx#submitRoute). Code map: [[fe-pages]].

The page text of `/track` says "If those details match a ticket, we have emailed a new link to that address." and "Use the newest link you have; an older one may no longer work." The code matches a Closed ticket too, and on a Closed ticket the new link is added and older links keep working (rule 26 and rule 59).

When the ticket cannot be read for any reason other than a refusal, `/g` says "We could not open that ticket", that the link has not necessarily stopped working, and offers "Try again" but no new link. A failed refresh keeps the ticket and any reply being typed, with a line saying it may be out of date.

![Guest request form with name, email, optional phone, subject, rich-text description and category](../../assets/screenshots/28-guest-submit.png)

*Screen: guest request form, signed out, main seed. Shot 28-guest-submit.png, captured at 7ca7e671078d.*

![Guest ticket page with the reply composer and the name of an attached file shown below the Add files control](../../assets/screenshots/40-guest-ticket-attach.png)

*Screen: guest ticket page, attaching a file, signed out, extras seed. Shot 40-guest-ticket-attach.png, captured at 7ca7e671078d.*

## Configuration

| Key | Default | What it changes here |
|---|---|---|
| [[settings-keys#guest_submission_enabled]] | off | The guest position Guest submission; the public form, the guest's own link and the follow-up. Turning it on is `400 email_required` while `SMTP_HOST` or `SMTP_FROM` is unset and the stored value is not already on. |
| [[settings-keys]] `guest_cc_enabled` | off | The guest position "Copy recipients only" (1.3.0): guests may be copied and use their copy links, but not file. Same `email_required` refusal. |
| [[settings-keys]] `ticket_cc_enabled` | off | Copy recipients of every kind (1.3.0); the copy routes, a copy's link and a signed-in copy answer only while it is on and the position lets the copy reach the ticket (rule 4). Same `email_required` refusal. |
| [[settings-keys]] `ticket_cc_attachments_enabled` | off | A copy's upload through its link; separate from `guest_attachments_enabled`. |
| [[settings-keys#guest_attachments_enabled]] | off | The guest's own upload; read as off while submission is off (the gate asks both). |
| [[settings-keys#guest_attachment_max_mb]] | 5 | Guest per-file limit, held to the lower of it and `attachment_max_mb`; out of 1 to 100 reads as 5. |
| [[settings-keys#guest_attachment_max_per_ticket]] | 5 (1 to 50) | Per-ticket cap of guest files, copies' included. |
| [[settings-keys#guest_attachment_uploads_per_hour]] | 3 (1 to 30) | Hourly uploads per ticket. |
| [[settings-keys#guests_show_types]] | off | Whether the form offers a type; needs submission on. |
| [[settings-keys#guests_show_items]] | off | Whether the form offers an item; needs `guests_show_types`. |
| [[settings-keys#reopen_window_days]] | 7 | How long a guest reply may reopen a Resolved ticket. |
| [[settings-keys#closed_reopen_policy]] | `off` | Whether staff may reopen a Closed ticket, after which the guest's links write again. |
| [[settings-keys#ticket_prefix]] | default prefix | Tracking number prefix of guest tickets. |

The keys `guest_submission_enabled`, `guest_attachments_enabled`, `guest_attachment_max_mb`, `guest_attachment_max_per_ticket`, `guest_attachment_uploads_per_hour`, `guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_attachments_enabled`, `guests_show_types` and `guests_show_items` are session-only writes (src: backend/internal/domain/admin/settings.go#settingPolicy). The `email_required` check is in (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings): the message reads "<key> cannot be turned on while email is not configured: it sends an email the person needs. Set SMTP_HOST and SMTP_FROM first". The getters fall back to the defaults when a value is unset or damaged (src: backend/internal/domain/admin/service.go#Service.GuestAttachmentMaxPerTicket). The save is stricter than that read: `guest_attachment_max_mb` above the instance limit `attachment_max_mb` (or below 1) is refused with `400 bad_request`, "guest_attachment_max_mb must be between 1 and N MB, the per-file limit for every upload", and nothing is stored (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings).

Environment: [[env-vars#AUTH_RATE_LIMIT_PER_MINUTE]] (default 10, the per-address budget; 0 turns the three per-address budgets off, a negative value stops the server at start),
[[env-vars#TRUSTED_PROXIES]] (which address is the client), [[env-vars#BASE_URL]] (the link's
origin), `SMTP_HOST` and `SMTP_FROM` (email on) (src: backend/internal/config/config.go#Config.AuthRateLimitPerMinute) (src: backend/internal/config/config.go#Config.EmailEnabled).

## Events and audit

- Events raised that mail a guest link: `ticket.created`, `ticket.replied` (public reply mailed to
  the guest), `ticket.status_changed` (not to Closed), `ticket.resolved`, `ticket.reopened`, and
  `guest.link_resent`. See [[events-and-outbox]] and [[notifications-and-email]].
- A guest reply raises `ticket.replied` with no recipient; a guest upload raises
  `ticket.attachment_added` (src: backend/internal/domain/ticket/service.go#Service.CreateGuestAttachment).
- Audit: a guest submission writes `created`; a guest reply writes `reply_added` with no actor id
  and, when it reopens, `reopened`; the entries written while a guest route is served carry `via` =
  `guest` (pinned for `created`) (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/domain/ticket/service.go#AuditActionReplyAdded). The upload path writes no audit entry of its own.
- Logs: a resend that could not be queued (error); a guest-link mail with nobody to send to (info,
  no recipient); a token or levels lookup that failed (error, no token); a refund that failed (error);
  the sweep count (info) or failure (warning).

## Security notes

- **The link is the credential.** Only the SHA-256 is stored; the raw token exists in one mail
  and, briefly, in the worker's memory. The outbox refuses a raw token. See
  [[adr-0008-secrets-stored-as-hashes]].
- **Fragment, not path.** The token never reaches a server in a URL: the mail puts it after `#`,
  the page removes it from the address bar, and the API receives it only in the `Authorization`
  header. The guest routes take no token in a path or query.
- **One answer.** Every reason a token fails, a Closed ticket on a write, a position that does not
  reach the route, and a follow-up the route will not make answer the same `404` body, except an
  archived category (`400` with the reason) and a spent address budget (`429`) on the follow-up. The
  resend answers `202` whatever matched, does no lookup on the request, and matches at send time.
- **A fault is not a refusal.** A token, ticket, switch or levels read that fails is `500`, never
  `404`: it does not depend on whether the token is real, so it is no oracle, and a `404` would send
  a guest to ask for a new link, which rotates the one they hold (rule 5).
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
  request that carries an `Origin` the policy does not allow, or a non-read request with no `Origin`
  whose `Sec-Fetch-Site` is neither same-origin nor none, answers `403 origin_not_allowed`, whatever
  credential it carries (src: backend/internal/server/origin_guard.go#originGuard.refuses).
- Budgets count in the database ([[adr-0011-rate-limits-in-database]]); the route classes are in
  [[adr-0017-route-policy-table]]; the viewer is [[adr-0013-viewer-layer]].

## Tests that pin it

- `backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical`: one 404 for every refusal, no token echoed.
- `backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_LevelsAreReadOnlyForAGoodTokenAndAFaultIs500`: levels read only for a good token; a fault is 500.
- `backend/internal/server/guest_door_faults_test.go#TestGuestDoor_AnUnreadableSwitchIs500`: a switch that cannot be read is 500 on every token route.
- `backend/internal/server/handler_guest_cc_link_test.go#TestGuestPosition_EverySiteByPrincipal`: the answer of every route by principal and position.
- `backend/internal/server/handler_guest_session_independence_test.go#TestGuestHandlers_DoNotReadTheSession`: no guest handler file reads the session.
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
- `backend/internal/server/handler_guest_reply_budget_test.go#TestGuestReply_OwnLinkIsBudgetedPerTicket`: 20 replies an hour per guest ticket.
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
  expires 30 days after issue in the query; (c) issuing rotates one principal's links on an open
  ticket and adds on a Closed one, under the ticket row lock, at send time; (d) the write lookup
  refuses Closed with the same 404; (e) every refusal is byte-identical and every fault is a
  `500`; (f) resend does no lookup and answers 202; (g) the budgets in rules 49, 52, 60 and 63 hold;
  (h) each route answers the matrix of rule 4 at all three guest positions. The tests above prove each.

## Open questions

> [!question] DESIGN.md ("Guests") says: "**`GET /guest/fields?category_id=`** answers with `id`, `name`, `field_type`, `options` (in use) and `required` for each, and nothing else: it is a struct of its own, so a key added to the definition later reaches a guest only by being added there." The code's `guestField` struct also has `max_length` ("The longest value the form may send, in characters: what the API will accept, so the form can set maxlength (the field's own limit, else the type's)."), and `TestGuestFields_ListsOnlyWhatWasOffered_InANarrowShape` allows it. DESIGN.md ("Values") says: "The limit that applies is `min(max_length, the type's cap)`, `FieldDef.EffectiveMaxLength`, which every route that returns a definition or a value's field sends as `effective_max_length`, `GET /guest/fields` and MCP `list_ticket_fields` send as `max_length`, and the forms (new ticket, ticket page, guest form) set as `maxlength` and check inline before submitting." So DESIGN disagrees with itself on whether `GET /guest/fields` sends `max_length`; the code sends it. This note records what the code does and decides nothing.

> [!question] Code comments disagree with the code. The first comment block of `handler_guest.go` says: "The guest surface. Five routes, each doing one thing, mounted outside the ticket router. Deliberately not achieved by relaxing RequireRole on /tickets. Doing that would put all nineteen routes under /tickets/{id} in the position of each re-deriving whether the caller is a guest and what that permits — which is the shape of the BFLA fixed in 1.2.0, where the check lived in two handlers and not in the seventeen beneath them. Here /tickets keeps one total rule: you are signed in, or you are not there." The router has ten. The comment above the upload handler says: "POST /api/v1/guest/attachments Same multipart pipeline as handleUploadAttachment (storeUploadedAttachment — size cap, filename rules, the operator's allowlist, image recompression, virus scanning), reached with a token instead of a ticket id in the path. Deliberately not `/tickets/{id}/attachments/{token}`: the token is a bearer credential for the whole ticket, and a token in the URL is a token in Referer headers, browser history, proxy logs and error reports — everywhere else in this codebase it travels in the Authorization header instead. A path id alongside it would also give a guest something to tamper with; see guestRouter's own comment for why every route here takes its ticket from the token and nothing else. Gated on guest_submission_enabled. When the setting is off, existing guest links are revoked and cannot upload until the setting is turned back on (#424). And on guest_attachments_enabled (#445), off by default. It refuses with the same 404 body as a bad link and as guest submission being off, like every other guest refusal: a different answer would tell an anonymous caller which setting is in force. The per-file limit is the lower of the guest setting and the instance-wide maximum." A comment inside the handler says: "The per-ticket cap, then the hourly rate. The cap first, so a refusal for a full ticket does not also spend the guest's hour. Neither is a transaction with the insert: two uploads racing can both pass the cap by the number in flight, which the rate bounds (at most the hourly figure)." The code suspends links rather than revoking them (rule 6), and `CreateGuestAttachment` counts the cap inside the transaction that holds the ticket's row lock; its comment reads: "CreateGuestAttachment is CreateAttachment for a guest, and the authority on the per-ticket cap (#445): the count is taken inside the transaction that holds the ticket's row lock, so uploads racing for the last slot cannot all pass. Returns ErrGuestAttachmentLimit when the ticket already holds max guest files. The closure is safe to run again (the transaction runner retries a deadlock, #541): it captures nothing it writes to; n and err are its own."

The comment above `levelsOf` in `server.go` names its two callers, `handleGetSiteConfig` and `meView`; the public guest create reads its levels through `Server.guestLevels`, which returns the read error (`500`). (src: backend/internal/server/server.go#Server.levelsOf) (src: backend/internal/server/viewer.go#Server.guestLevels) (test: backend/internal/server/guest_door_faults_test.go#TestGuestCreate_UnreadableLevelsIs500AndFilesNothing)

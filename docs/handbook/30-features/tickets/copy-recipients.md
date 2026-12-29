---
title: Copy recipients
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/cc.go
  - backend/internal/domain/ticket/cc_service.go
  - backend/internal/domain/ticket/cc_convert.go
  - backend/internal/domain/ticket/cc_link.go
  - backend/internal/domain/ticket/cc_mail.go
  - backend/internal/domain/ticket/guesttoken.go
  - backend/internal/domain/ticket/actor.go
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/domain/ticket/requester_view.go
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/filter.go
  - backend/internal/domain/ticket/create_rules.go
  - backend/internal/domain/audit/audit.go
  - backend/internal/domain/notification/notification.go
  - backend/internal/database/setupstore/setupstore.go
  - backend/internal/database/ticketstore/ccs.go
  - backend/internal/database/ticketstore/cc_convert.go
  - backend/internal/database/userstore/userstore.go
  - backend/queries/ticket_ccs.sql
  - backend/queries/tickets.sql
  - backend/internal/database/migrations/000079_ticket_ccs.up.sql
  - backend/internal/server/handler_ccs.go
  - backend/internal/server/handler_guest.go
  - backend/internal/server/handler_guest_position.go
  - backend/internal/server/handler_me_cc_link.go
  - backend/internal/server/handler_proof_convert.go
  - backend/internal/server/handler_attachments.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/server/doors.go
  - backend/internal/server/server.go
  - backend/internal/server/cc_mail.go
  - backend/internal/server/notify/cc_mail.go
  - backend/internal/server/notify/split.go
  - backend/internal/server/notify/staff.go
  - backend/internal/server/notify/email.go
  - backend/internal/server/notify/templates/ticket_cc_added.tmpl
  - backend/internal/server/notify/templates/ticket_cc_added_notice.tmpl
  - backend/internal/server/notify/templates/ticket_cc_added_notice_guest.tmpl
  - backend/internal/domain/admin/settings.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/capability/capability.go
  - backend/internal/domain/capability/table.go
  - backend/internal/domain/viewer/viewer.go
  - backend/internal/domain/capability/caps.go
  - backend/internal/domain/capability/routes.go
  - backend/internal/domain/capability/exceptions.go
  - backend/internal/domain/capability/gates.go
  - frontend/src/components/ticket/CCChips.tsx
  - frontend/src/components/ticket/CopiedOnCard.tsx
  - frontend/src/components/ticket/CanReplyBox.tsx
  - frontend/src/components/ticket/RelationPicker.tsx
  - frontend/src/components/ticket/AuditFeed.tsx
  - frontend/src/pages/GuestTicketViewPage.tsx
  - frontend/src/pages/AfterUpgradePage.tsx
  - frontend/src/pages/admin/settings/sections/TicketsSection.tsx
  - frontend/src/pages/admin/settings/GuestPositionGroup.tsx
  - frontend/src/pages/TicketListPage.tsx
  - frontend/src/lib/ccLink.ts
  - frontend/src/lib/copyPosition.ts
  - frontend/src/lib/replyByline.ts
  - frontend/src/lib/guestReplyLabel.ts
  - backend/internal/domain/ticket/reply_rules.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/cleanup_gate.go
  - backend/internal/middleware/cleanup_gate.go
design_sections:
  - Ticket CC recipients
migrations: ["000079"]
openapi_tags: [Tickets, Guest, Account]
aliases: [copy recipients, CC, copies, copied on, copy recipient]
---


# Copy recipients

A copy recipient (a **CC**) is an extra requester on one ticket: an email address that hears what the
requester hears, sees what the requester sees, and may reply in the public conversation. The address
may belong to an account or to nobody. A requester or staff member adds the copy; a copy can only
read, or read and reply, and can remove itself. This chapter describes the feature as built in 1.3.0
(issue #696) at the pinned commit. Where the code and the specification differ, the chapter says so in
a question callout.

**Spec:** `DESIGN.md`, section "Ticket CC recipients". This note maps the spec to the code and states
what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the copy row and its tiers; who may add, read and remove copies, per caller and per guest position;
the caps, budgets and refusals of an add; the mail a copy receives and the notice on it; a copy's own
link (issue, rotation, resend, reach); conversion of an email-only copy when its address is proved; the
copy's reply and upload rules; the `relation` filter a signed-in copy uses to find its tickets; the
settings, the audit entries, the capability cells and the UI.

Out, with the note that holds the detail:

- The guest's own link, its token table and the guest pages: [[guest-access]].
- Who may do what on a ticket, the viewer and the capability table: [[viewer-layer]], [[capability-table]].
- Follow-ups: a copy never opens one, and a follow-up ticket starts with no copies; the rule for requesters is in [[follow-ups-and-linked-tickets]].
- The ticket lifecycle that a copy's reply and a copy's upload obey: [[ticket-lifecycle]].
- Upload type rules, scanning and storage: [[attachment-upload-and-storage]].
- The outbox and its retries: [[events-and-outbox]]; mail templates: [[notifications-and-email]].
- The rate-limit rows: [[rate-limits]].
- The settings keys and the environment variables: [[settings-keys]], [[env-vars]].

See also [[allowed-email-domains]] for the allowed email domain list and the administrator exemption; [[email-case]] for how email addresses are stored and compared ignoring case; [[pkg-attempt]] for the attempt package that holds the counted-attempt outcome type; [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[copy-reach]] for what a copy recipient sees at each copy reach.

## Concepts

- **Requester**: the person a ticket is for, the reporting account or the guest. See [[glossary]].
- **Requester's side**: the requester and every copy. `Actor.RequesterSide` decides it for each
  action (`backend/internal/domain/ticket/actor.go#Actor.RequesterSide`).
- **Copy row**: one `ticket_ccs` row. **Linked** when it names an account (`user_id` set); **email-only**
  when it does not (`backend/internal/domain/ticket/cc_service.go#CCRecord`).
- **added_by**: `requester` or `staff`. A copy never adds, so every copy row has one of these two values
  (`backend/internal/domain/ticket/cc.go#CCAddedBy`).
- **Tier**: what a copy may do on one ticket: `read`, `reply` or `reply_notes`
  (`backend/internal/domain/ticket/cc.go#EffectiveCCAccess`).
- **Party**: a caller's relation to one ticket: requester, copy or neither
  (`backend/internal/domain/ticket/visibility.go#Service.Access`).
- **Guest position**: one of three states derived from two switches: "Guest submission", "Copy
  recipients only" and "Off" (`backend/internal/domain/admin/service.go#PositionOf`).
- **Copy link**: a guest access token that names a copy row as well as the ticket
  (`guest_access_tokens.cc_id`).
- **Opt-out**: the record a copy leaves when it removes itself. It stops the requester's side from
  adding the address again (`ticket_cc_optouts`).

## Data

| Table | Role here | Data note |
|---|---|---|
| `ticket_ccs` | One row per address on a ticket: `email` (lower-cased, at most 254 octets), `user_id` (null for email-only), `added_by`, `can_reply`, `staff_grant`, `added_by_user_id`, `created_at`. Unique on `(ticket_id, email)`, and a partial unique index `ticket_ccs_ticket_user` on `(ticket_id, user_id)` where `user_id` is set. Also `UNIQUE (id, ticket_id)` (the target of the token's composite foreign key); the indexes `ticket_ccs_user` and `ticket_ccs_email_only`; `CHECK (added_by <> 'staff' OR staff_grant)`, so a staff-added row carries `staff_grant`; and `CHECK (can_reply OR staff_grant)`, so a row without `can_reply` carries `staff_grant` and every requester's row can reply (rule 17). `ticket_id` and `user_id` are `ON DELETE CASCADE`, and `added_by_user_id` is `ON DELETE SET NULL` (`backend/internal/database/migrations/000079_ticket_ccs.up.sql:7`, `:9`, `:17`). | [[data-tickets]] (the H2 for this table is added by the data-model work package) |
| `ticket_cc_optouts` | One row per `(ticket_id, email)` a copy removed itself from. The address is lower-case by CHECK. Keyed by address, so it survives the account's deletion. | [[data-tickets]] |
| `guest_access_tokens` | Adds `cc_id` (the copy row; a composite foreign key keeps it on the same ticket, cascade on delete) and `revoked_at`, with `CHECK (revoked_at IS NULL OR cc_id IS NOT NULL)`, so a guest's own token (`cc_id` null) is never revoked. | [[data-instance-and-misc#guest_access_tokens]] |
| `ticket_replies` | Adds `cc_id` (nulled when the row is removed), `cc_email` (the address that wrote it) and `by_cc` (the side, set at write and never changed). | [[data-tickets#ticket_replies]] |
| `attachments` | Adds `cc_id` (`ON DELETE SET NULL`, so the file stays when the copy is removed) and `cc_email`, for an upload through a copy's link or signed in. | [[data-attachments#attachments]] |
| `password_reset_tokens` | Adds `sent_to`: the address a reset link was mailed to, which proves that address on completion. | [[data-identity-and-sessions#password_reset_tokens]] |

Migration `000079_ticket_ccs` creates the two tables and adds the columns above (the `CREATE TABLE`
statements are at `backend/internal/database/migrations/000079_ticket_ccs.up.sql:5` and `:29`). The
migration writes no settings row; the switches read as their defaults. The same migration adds the
partial indexes `idx_guest_access_tokens_cc` (`backend/internal/database/migrations/000079_ticket_ccs.up.sql:45`),
`ticket_replies_cc_id` (`:56`) and `attachments_cc_id` (`:57`). The table notes for those three tables
are for the data-model work package.

## Rules

Model and tiers

1. A copy row names one address on one ticket, and no two rows on a ticket name the same address or the same account. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:19) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:23)
2. The column `added_by` holds `requester` or `staff` and nothing else. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:10) (src: backend/internal/domain/ticket/cc.go#CCAddedBy)
3. A row's tier is `read` unless `can_reply` is set, which gives `reply`. (src: backend/internal/domain/ticket/cc.go#EffectiveCCAccess) (spec: DESIGN.md, section "Ticket CC recipients")
4. A linked row with `staff_grant` gets `reply_notes` while the person acts as staff or an administrator. An email-only row never gets `reply_notes`. (src: backend/internal/domain/ticket/cc.go#EffectiveCCAccess)
5. The tier is computed from the account's current role on every read, so a promotion or a demotion changes it at once. (src: backend/internal/domain/ticket/cc_mail.go#DecideCopyMail) (src: backend/internal/domain/ticket/cc_service.go#ccAccessName)
6. A signed-in caller is a copy on a ticket only when the copy reaches that ticket (`viewer.CopyReach`: `ticket_cc_enabled` on, the guest position not Off, and a guest's ticket only in Guest submission; rule 36), the caller is a requester or a staff member, and a live linked row names the caller. CanView is tried first, so a staff member in scope keeps staff access. The reach comes from the viewer, built once per request from the three switches, so every door that opens a ticket asks the same question. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (src: backend/internal/domain/admin/service.go#Snapshot.CopyReach) (test: backend/internal/server/cc_position_access_test.go#TestCCAccess_SignedInCopyFollowsThePosition)
7. A copy's request is shaped as a requester with the copy row attached, so every requester rule applies. (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy) (spec: DESIGN.md, section "Ticket CC recipients")
8. A staff member copied outside their scope acts as a copy on that ticket, and a staff-only action there answers `403 forbidden`. An administrator is always in scope (`CanView` admits every administrator), so in the code only a staff member becomes a copy this way. The tier is computed from the acting kind before the copy shape applies, so an out-of-scope staff member on a staff-granted row gets `reply_notes`; a half-signed-in session never does. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/ticket/cc.go#EffectiveCCAccess) (src: backend/internal/domain/ticket/visibility.go#CanView) (spec: DESIGN.md, section "Ticket CC recipients")
    > [!question] DESIGN says a staff member or administrator copied outside their scope acts as a copy. The code never makes an administrator a copy, because `CanView` admits every administrator. Owner to rule whether DESIGN's wording for administrators should be kept.
9. A linked row is inert when its account is deleted, disabled or a service account: it gives no tier, no access and no mail. (src: backend/queries/ticket_ccs.sql:62) (src: backend/internal/domain/ticket/cc_mail.go#DecideCopyMail)
10. A reply's side is stored in `ticket_replies.by_cc` at write time and is not derived later, so removing a copy does not change the side of its past replies. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:51) (src: backend/internal/domain/ticket/requester_view.go#requesterCopy)

Who may add

11. `AddCCs` refuses a copy with `ErrForbidden`, because a copy never adds. A guest's own link adds as the requester side. (src: backend/internal/domain/ticket/cc_service.go#Service.AddCCs)
12. An add needs staff on the ticket or the requester side. A closed ticket refuses the add with `ErrClosed`, after the ticket is read under its row lock. In a session that answers `409 ticket_closed` ("this ticket is closed"); through a guest's own link it answers the generic `404 not_found`. The write lookup of the guest router refuses a Closed ticket before the handler runs, and `guestWriteError` maps `ErrClosed` to 404 for a close that lands in between. (src: backend/internal/server/routes.go#Server.resolveGuestTokenForWrite) (src: backend/internal/domain/ticket/cc_service.go#Service.AddCCs) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/handler_guest.go#guestWriteError)
13. The signed-in add route answers a copy `403 forbidden` with the words "copy recipients cannot add others". The words are the CC column of the capability cell `ticket.ccs.add`, which `capability.Require` reads for a viewer whose `CC` is set; the handler no longer holds a constant of its own. (src: backend/internal/server/handler_ccs.go#Server.handleAddCCs) (src: backend/internal/domain/capability/capability.go#Require) (src: backend/internal/domain/capability/table.go#buildTable)
14. In guest position Off, a requester's add answers `403 forbidden` with "copy recipients are turned off on this help desk", whatever the address. Staff are not affected. With `ticket_cc_enabled` off, the add answers the same `403` to everyone, staff included. (src: backend/internal/server/handler_ccs.go#requesterCopiesOff) (src: backend/internal/server/handler_ccs.go#Server.handleAddCCs) (spec: DESIGN.md, section "Ticket CC recipients")
15. The "Can reply" box is staff's. On `POST /tickets/{id}/ccs` a requester who sends it gets `400 bad_request` with "can_reply is set by staff only". A copy is refused the add first, with `403` (rule 13). On `POST /tickets` a requester who sends `cc_can_reply` gets `400 bad_request` with "cc_can_reply is set by staff only"; with a non-empty `cc` while copy recipients are off, the `403` of rule 99 comes first. (src: backend/internal/server/handler_ccs.go#Server.handleAddCCs) (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/domain/capability/exceptions.go#Exceptions)
16. A staff add of an address with no account makes an email-only copy that can reply only when the box is ticked. A new linked row from a staff add always gets `can_reply`. An existing linked row keeps its stored value: a converted read-only row stays read-only until staff tick the box on a re-add. (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy)
17. A requester's add always makes `can_reply` true. A staff add sets `staff_grant`. (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy)
18. An address that already has a row, or an account that already has a row under another address, changes nothing for a requester, and the outcome says `Changed: false`. (src: backend/internal/domain/ticket/cc_service.go#findCopy) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_RequesterReAddChangesNothing)
19. A staff re-add raises a row's `can_reply` only when the box is ticked, always sets `staff_grant`, and never lowers either. (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_StaffReAddUpgradesNeverDowngrades)

Addresses

20. Every address is normalised first: `user.ValidateEmail` (ASCII, no display name, lower-cased), at most 254 octets, and not in a `.invalid` domain. A failure on any address refuses the whole add with `ErrCCInvalidAddress`. (src: backend/internal/domain/ticket/cc.go#normaliseCCAddress) (src: backend/internal/domain/user/user.go#ValidateEmail) (spec: DESIGN.md, section "Ticket CC recipients")
21. The help desk's own sending address (from `SMTP_FROM`) is refused as a copy. It answers `400 bad_request`, and, unlike a malformed address, it is decided after the hourly unit is spent. (src: backend/internal/domain/ticket/cc.go#CheckCCAdd) (src: backend/internal/server/handler_ccs.go#Server.sendingAddress)
22. The requester's own address is refused with `409 cc_is_requester`. (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (test: backend/internal/server/handler_ccs_refusals_test.go#TestCCAdd_RefusalsOverHTTP)
23. A service account's address is in the reserved `.invalid` domain, so rule 20 refuses it with `400 bad_request` on both sides, whoever adds it. `CheckCCAdd` also refuses a service-account holder (`CCRefusedService`, which answers the neutral `422`), but the wired holder lookup (`GetUserByEmail`) never returns a service account, so the code does not reach that branch. (src: backend/internal/domain/ticket/cc.go#CheckCCAdd) (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy) (src: backend/internal/server/handler_ccs.go#Server.ccDeps) (src: backend/queries/users.sql:42) (src: backend/queries/auth.sql:104)
    > [!question] DESIGN gives a service account's address two answers: `400 bad_request`, because the address is in the `.invalid` domain, and `422 cc_address_unavailable` with words for staff, from its own bullet. The code answers `400 bad_request` on both sides. Owner to rule which answer the spec keeps.
24. For the requester side, an address that removed itself from this ticket is refused with the neutral `422 cc_address_unavailable`. Staff may add it back, and that clears the opt-out. (src: backend/internal/domain/ticket/cc.go#CheckCCAdd) (src: backend/internal/domain/ticket/cc_service.go#Service.writeCopy) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_OptOutStickyForRequesterClearedByStaff)
25. A live account of any role holding the address links the row at once. A disabled account also links, and its row is inert (rule 9). (src: backend/internal/domain/ticket/cc.go#CheckCCAdd) (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy)
26. An address held only by a deleted account is treated as having no account, and it becomes an email-only copy. The holder is found by `GetUserByEmail`, which skips a deleted account and a service account and still finds a disabled one; that is why rules 23, 25 and 26 come out as they do. (src: backend/internal/domain/ticket/cc.go#CheckCCAdd) (src: backend/internal/server/handler_ccs.go#Server.ccDeps) (src: backend/queries/users.sql:42) (test: backend/internal/domain/ticket/cc_create_test.go#TestCreate_DeletedAccountAddressBecomesEmailOnly)
27. An address with no live account becomes an email-only copy only in a position that allows it (rule 36). Otherwise the requester side gets the neutral `422 cc_address_unavailable`, and staff get `422 cc_needs_account`. (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy) (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (test: backend/internal/server/handler_ccs_refusals_test.go#TestCCAdd_StaffNoAccountIsCCNeedsAccount)
28. A ticket holds at most `ticket_cc_max_per_ticket` rows. The check runs under the ticket's row lock, and every row counts, including a deleted account's. Over the cap the add answers `409 cc_limit`. (src: backend/internal/domain/ticket/cc_service.go#Service.planCopies) (src: backend/queries/ticket_ccs.sql:39)
29. Syntax is checked for every address before any budget is charged or any holder is looked up, so a malformed address refuses the add with nothing spent. (src: backend/internal/domain/ticket/cc_service.go#Service.planCopies) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_MalformedAddressSpendsNothing)

Budgets on an add

30. Each address that reaches the holder lookup spends one unit of the adder's hourly budget, and keeps it whatever the answer. A requester's key is `cc-add:<user id>` with the limit `ticket_cc_adds_per_hour` (default 10). A guest's key is `cc-add:guest:<digest of the guest address>`, or `cc-add:guest:<ticket id>` when the ticket has no guest address (`backend/internal/domain/ticket/actor.go#Actor.budgetKey`). Staff spend `cc-add-staff:<user id>` at 60 an hour (`CCStaffAddsPerHour`). (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy) (src: backend/internal/domain/ticket/actor.go#Actor.budgetKey) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_UnitsOfAddressesThatReachALookupStaySpent)
31. A guest's add also spends a unit under the client's key, `cc-add:ip:<client digest>`. An IPv6 client is counted per /64. A request with no client address shares one key, so it is never unlimited. The client key is held to `ticket_cc_adds_per_hour` too. (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy) (src: backend/internal/domain/ticket/actor.go#ClientPrefix) (test: backend/internal/domain/ticket/cc_guest_budget_test.go#TestGuestCopies_IPv6ClientIsCountedPerSixtyFourBits)
32. A requester's new copy of an address spends that address's day unit, `cc-target:<SHA-256 of the address>`, whose limit is `ticket_cc_new_per_address_per_day` (default 3). Staff are exempt. The unit is taken after the whole add has passed its checks, and it is given back when the add does not commit. A refused day answers the neutral `422`. (src: backend/internal/domain/ticket/cc_service.go#Service.planCopies) (src: backend/internal/domain/ticket/cc_service.go#copyDays.refund) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_PerAddressDayIsTheNeutral422)
33. A guest's new copy also spends the guest side's day unit, `cc-add-guest:all` (limit `ticket_cc_guest_adds_per_day`, default 100), and that client's quarter of it, `cc-add-guest:client:<digest>`, which is never less than one. Only an add that commits spends it. (src: backend/internal/domain/ticket/cc_service.go#guestDayUnits) (src: backend/internal/domain/ticket/cc_service.go#guestClientShare) (test: backend/internal/domain/ticket/cc_guest_budget_test.go#TestGuestCopies_ANonCommittedAddGivesTheGuestDayBack)
34. A refused unit is refunded, and so are the day units of an add that rolls back. An add whose commit outcome is unknown keeps its day units spent (fail closed). (src: backend/internal/domain/ticket/cc_service.go#Service.AddCCs) (src: backend/internal/domain/ticket/cc_service.go#takeCCUnits) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_UnknownCommitKeepsTheDaySpent)
35. A budget refusal answers `429 rate_limited` with `Retry-After`. A counter that cannot be read answers `500`. (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (src: backend/internal/domain/ticket/cc_service.go#takeCCUnit)

Position and reach

36. A copy reaches its ticket, by its own link or signed in, when `ticket_cc_enabled` is on and the position is not Off. On a guest's ticket the position must be Guest submission. On an account's ticket Copy recipients only also reaches. One function decides it for a link, a session, a list and mail: `admin.CopyReachOf` gives `CopyReachNone` (switch off, or position Off), `CopyReachAccountTickets` (Copy recipients only) or `CopyReachAll` (Guest submission), and `CopyReach.Reaches(guestTicket)` answers for a ticket's kind. (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (src: backend/internal/server/handler_guest_position.go#ccLinkMayReach) (test: backend/internal/domain/admin/guest_switches_test.go#TestCopyReachOf) (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_OnGuestTicketNeedsSubmission)
37. A guest's own link needs `guest_submission_enabled`. The copy-list routes on a guest link also need `ticket_cc_enabled`. (src: backend/internal/server/handler_guest_position.go#guestCCsMayReach) (src: backend/internal/server/handler_guest_position.go#guestLinkMayReach)
38. The position is derived from two switches. Submission wins. With Submission off, `guest_cc_enabled` gives Copy recipients only, and with both off the position is Off. (src: backend/internal/domain/admin/service.go#PositionOf) (spec: DESIGN.md, section "Ticket CC recipients")
39. In Off, no copy reaches any ticket: a copy's link reads, replies, uploads and resends nothing, a signed-in linked copy is a stranger to the ticket (the generic `404` on the ticket, its replies and its copy list, and nothing in its `relation=cc` list), and no copy is mailed, whether linked or email-only. The rows are kept. Staff, and a signed-in requester while `ticket_cc_enabled` is on, may still list and remove rows; staff may do so even with `ticket_cc_enabled` off (`backend/internal/server/handler_ccs.go#Server.handleListCCs`, `#Server.handleRemoveCC`). The same holds on a guest's ticket in Copy recipients only, for every copy. (src: backend/internal/server/handler_guest_position.go#ccLinkMayReach) (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/server/cc_mail.go#Server.PrepareCCMail) (test: backend/internal/server/cc_position_access_test.go#TestCCAccess_SignedInCopyFollowsThePosition) (test: backend/internal/domain/ticket/cc_mail_test.go#TestCCMail_PositionPausesEveryCopy) (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_DiesWhenTicketCCIsOff)

Removal

40. `CCMayRemove` allows staff to remove any row, the requester side to remove only rows whose `added_by` is `requester`, and a copy to remove only its own row. Every other case is `ErrForbidden`. (src: backend/internal/domain/ticket/cc.go#CCMayRemove) (src: backend/internal/domain/ticket/cc_service.go#Service.RemoveCC) (test: backend/internal/domain/ticket/cc_service_test.go#TestRemoveCC_RequesterRemovesOnlyRowsTheyAdded)
41. A copy that removes itself also writes an opt-out for its address. Removal by staff or by the requester side writes none. (src: backend/internal/domain/ticket/cc_service.go#Service.RemoveCC) (src: backend/queries/ticket_ccs.sql:49)
42. A removed row is deleted, and its links go with it (`ON DELETE CASCADE`). A row that is not on the ticket answers `404 not_found`. A requester's refusal on a row staff added is `403 forbidden` in a session and the generic `404` through a link. A removal answers `204`. (src: backend/internal/server/handler_ccs.go#Server.handleRemoveCC) (src: backend/internal/server/handler_guest.go#Server.handleGuestRemoveCC) (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestRemoveCC_AStaffRowOnTheSameTicketIsTheSame404)

The copy list

43. Staff see each row's tier, flags and `added_by`. The account's name and state are shown only in a session, never to a machine credential. (src: backend/internal/server/handler_ccs.go#Server.staffCCRow) (src: backend/internal/server/handler_ccs.go#accountState)
44. A requester sees every row's address, `added_by` and `removable`, and no account fields. (src: backend/internal/server/handler_ccs.go#Server.ccListFor) (src: backend/internal/server/handler_ccs.go#requesterCCList)
    > [!question] DESIGN says the requester sees every row, "including one whose account has been deleted", and, for a linked copy whose account is deleted, that "the requester's side no longer sees it". The code lists every row to the requester (`backend/queries/ticket_ccs.sql:33`). Owner to rule which the spec keeps.
45. A copy sees only its own row, with `self: true` and its tier. (src: backend/internal/server/handler_ccs.go#Server.ccListFor) (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestCCs_CCLinkSeesItselfAndChangesNothingElse)
46. The list answer carries `total`, the number of rows shown. (src: backend/internal/server/handler_ccs.go#ccsAnswer)

Mail

47. A copy is mailed a change only when the requester is mailed for it, and the copy who made the change is never mailed about it. The copy's template is the requester's: the first kind of the change, in the order of `requesterTemplates` (created, reopened, resolved, replied, status changed), decides it. A reply that reopens a Resolved ticket carries both kinds, so every mailed copy gets `ticket_reopened`. A copy named at creation gets `ticket_cc_added` only, never `ticket_created` (rule 60). (src: backend/internal/server/notify/split.go#copyMails) (src: backend/internal/server/notify/staff.go#templateKind) (src: backend/internal/server/notify/staff.go#requesterTemplates) (test: backend/internal/domain/ticket/cc_reply_mail_test.go#TestCopyMail_ExactMailedSet)
    > [!question] DESIGN's table gives a linked copy on an account's ticket `ticket_replied` for a reply that reopens. The code gives every mailed copy `ticket_reopened`, because `templateKind` takes the first kind in the requester order. Owner to rule which the spec keeps.
48. Internal notes, and replies sent with notify off, mail no copy. (src: backend/internal/server/notify/split.go#copyMails) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_NotifyCustomerOffMailsNoCC)
49. One mail goes to each address per change. A staff mail wins over the requester's mail, and the requester's wins over a copy's. (src: backend/internal/domain/ticket/cc_mail.go#DecideCopyMail) (test: backend/internal/domain/ticket/cc_mail_test.go#TestCCMail_Dedupe)
50. A copy is mailed only when it reaches the ticket (rule 36; `DecideCopyMail` is given the answer as `reaches` and returns nothing for a copy that does not reach, linked or email-only). A linked copy is then mailed only when its account is active, is not a service account and has an address. A linked copy whose account is a staff member or an administrator is mailed even when that person cannot see the ticket. An email-only copy is mailed whatever account, deleted or not, holds its address. (src: backend/internal/domain/ticket/cc_mail.go#DecideCopyMail) (test: backend/internal/domain/ticket/cc_mail_test.go#TestCCMail_DeletedOrDisabledSkipped) (test: backend/internal/domain/ticket/cc_mail_test.go#TestCCMail_PositionPausesEveryCopy)
51. Each copy mail is one outbox row, built fresh and read again at send time. A copy removed meanwhile is not mailed. (src: backend/internal/server/cc_mail.go#Server.PrepareCCMail) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_PrepSendsOnlyWhatItDecides)
52. With `ticket_cc_enabled` off, queued copy mail is dropped at send, and the outbox does not retry it; with the switch on, `PrepareCCMail` reads the position and the ticket's kind and drops the mail of a copy that does not reach the ticket (rule 36), linked or email-only. An unreadable switch is retried, not settled. (src: backend/internal/server/cc_mail.go#Server.PrepareCCMail) (src: backend/internal/server/notify/cc_mail.go#CCMailDispatcher.Dispatch) (test: backend/internal/server/cc_mail_prep_test.go#TestPrepareCCMail_DecidesWhoIsMailedAndHow)
53. A copy's mail is charged once per queued row to one of two budgets of 10 an hour each, keyed by the receiving copy's row id: `cc-mail:<receiving copy's row id>` when a copy made the change as itself, and `cc-mail-staff:<receiving copy's row id>` for any other change. An over-budget mail is settled unsent and logged as spent. The change is still stored and the requester is still mailed. (src: backend/internal/server/cc_mail.go#Server.PrepareCCMail) (src: backend/internal/server/cc_mail.go#ccMailPerHour) (src: backend/internal/server/notify/cc_mail.go#ErrCCBudgetSpent) (test: backend/internal/server/handler_guest_cc_budget_test.go#TestCopyBudget_EachReceivingCopyIsMailedTenTimes)
54. Every copy mail ends with the notice. The notice is built in code from the site name, the tracking number and `BASE_URL`, and it never carries a display name. It names the requester by role ("the person who opened ticket …") when the requester added the copy, and names the help desk otherwise. The text is: "You are receiving this because {who} added this address as a copy recipient {where}. To stop receiving email about this ticket, open the link above and choose "Remove me". To contact {site}, reply on the ticket through that link, or visit {BASE_URL}." A read-only copy's text ends "To contact {site}, visit {BASE_URL}." When the requester added the copy, {who} is "the person who opened ticket {tracking}" and {where} is "on that ticket". Otherwise {who} is "the {site} help desk" and {where} is "on ticket {tracking}"; a site name that already ends in "help desk" (any case) is not given the words twice, so {who} is "the {site}". (src: backend/internal/server/notify/cc_mail.go#ccNotice) (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_EveryCopyMailEndsWithTheNotice) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_NoticeNamesTheRequesterOrTheHelpDesk)
55. A read-only copy's mail carries "You can read the conversation through the link above." before the notice, and the notice leaves out the offer to reply through the link (it reads "To contact <site>, visit <BASE_URL>."). (src: backend/internal/server/notify/cc_mail.go#ccReadOnlyNotice) (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_ReadOnlyNoticeEndsTheMail)
56. The notice is appended to the text part, and to the HTML part as a paragraph. The save-time size check of the HTML part counts the longest notice. (src: backend/internal/server/notify/email.go#endWith) (src: backend/internal/server/notify/cc_mail.go#ccNoticeWorstBytes) (src: backend/internal/server/notify/html_joined.go#CheckJoinedHTML) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_NoticeCountsAgainstTheSizeLimit)
57. Every copy mail carries the header `Auto-Submitted: auto-generated`. Other mail carries no such header. (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_AutoSubmittedOnCCOnly)
58. The requester's guest link is never carried on a copy's mail. A copy's mail carries a guest-token link (`{BASE_URL}/g#<token>`) only when the copy is email-only, and then it is the copy's own link. A linked copy's mail carries the ticket's address behind sign-in (`{BASE_URL}/tickets/{id}`). (src: backend/internal/server/notify/cc_mail.go#CCMailDispatcher.Dispatch) (src: backend/internal/domain/ticket/cc_mail.go#DecideCopyMail) (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_CopyRowNeverGetsAGuestLink)
59. When a copy is added to an existing ticket, the requester is told unless the copy was added from the requester's own signed-in session. An account requester gets `ticket_cc_added_notice`, and a guest requester gets `ticket_cc_added_notice_guest`. The notice carries no guest link, so adding a copy does not rotate the guest's link. (src: backend/internal/domain/ticket/cc_service.go#copyAddNotifiesRequester) (src: backend/internal/domain/ticket/cc_service.go#requesterCopyNotice) (src: backend/internal/domain/ticket/cc_service.go#Service.raiseCopiesAdded) (src: backend/internal/server/notify/split.go#copyMails) (src: backend/internal/server/notify/email.go#emailTemplateFor) (test: backend/internal/domain/ticket/cc_events_test.go#TestAddCCs_StaffAddNotifiesTheRequester)
60. A copy added at creation is announced on the create event (`created.CCAdded`), and the requester is told only when the filer is not the requester. The create names the requester as a guest exactly as a later add does: `Service.create` calls `requesterCopyNotice`, which sets `CCNotifyRequester` and, for a ticket with a guest address, `CCRequesterGuest`. So a guest requester of a ticket that staff file with copies is sent `ticket_cc_added_notice_guest`, with the request page `/track`, and an account requester is sent `ticket_cc_added_notice`, with `/tickets/{id}`. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/ticket/cc_service.go#requesterCopyNotice) (spec: DESIGN.md, section "Ticket CC recipients") (test: backend/internal/domain/ticket/cc_events_test.go#TestCreate_OneEventCarriesCCAdded) (test: backend/internal/domain/ticket/cc_events_test.go#TestCreate_CopyNoticeNamesAGuestRequesterAsAGuest)

Copy links

61. A copy's link is a guest access token with `cc_id` set. Only its SHA-256 is stored. The raw value exists only in the mail, and it expires 30 days after issue (`GuestTokenTTL`). (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink) (src: backend/internal/domain/ticket/guesttoken.go#GuestTokenTTL) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_IsStoredHashedNotRaw)
62. A link is issued only for a row that is still email-only, under the row's lock. A row that is linked gets no token. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink) (test: backend/internal/domain/ticket/guesttoken_test.go#TestIssueCCLink_ALinkedRowGetsNoToken)
63. Issuing on an open ticket deletes that copy's tokens made before the mail was queued and creates one new token. Issuing on a Closed ticket adds a read-only token beside the existing ones. The guest's tokens are never touched. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink) (test: backend/internal/domain/ticket/guesttoken_test.go#TestIssueCCLink_RotatesOnlyThatCC) (test: backend/internal/domain/ticket/guesttoken_test.go#TestIssueCCLink_ClosedTicketAddsBesideTheOthers)
64. A copy's resend request (`POST /guest/resend` with the tracking number and the address of an email-only copy) sends that copy its own link. The request answers `202` whether or not anything matched. It first spends the per-client unit `guest-resend:<client prefix>` on the login limiter, which the guest's resends share, and a `429` from that unit is not a `202`. The send is budgeted once per copy row in five minutes, under `guest-resend:<ticket id>:<copy id>`, so the guest's budget is not spent. Off answers `404`. (src: backend/internal/server/handler_guest.go#Server.handleGuestResend) (src: backend/internal/server/handler_guest.go#Server.prepareCCResend) (src: backend/internal/domain/ticket/guesttoken.go#Service.CCLinkTargetFor) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestResend_ACopysBudgetIsOnePerRowPerFiveMinutes)
65. A copy's link never follows up and never adds a copy. (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (src: backend/internal/server/handler_guest.go#Server.handleGuestAddCC) (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_FollowUpIs404)
66. A copy's link lists only its own row, with `self: true`. (src: backend/internal/server/handler_guest.go#Server.handleGuestListCCs) (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestCCs_CCLinkSeesItselfAndChangesNothingElse)

Conversion on proof

67. When someone proves an address, every email-only row with that address converts to the account. Proof is a self-service signup verified by its link, a password reset sent to the account's current address, an OIDC sign-in whose ID token asserts that address as verified, or a SAML sign-in that asserts it. (src: backend/internal/domain/ticket/cc_convert.go#Service.ConvertEmailOnlyCCs) (spec: DESIGN.md, section "Ticket CC recipients")
68. Conversion needs a live account with the role `user`, not a service account, whose current address equals the proven one, and, when the allowed-domains list is set, an address on it. Staff and administrator accounts never take a copy row. (src: backend/internal/domain/ticket/cc_convert.go#ccConvertible) (test: backend/internal/domain/ticket/cc_convert_test.go#TestConvert_OnlyUserRole) (test: backend/internal/domain/ticket/cc_convert_test.go#TestConvert_NeverServiceAccount) (test: backend/internal/domain/ticket/cc_convert_test.go#TestConvert_DomainListWhenSet)
69. A row whose ticket's requester is the account is deleted. A row whose account already copies the ticket is deleted, and its links move to the surviving row, revoked (`RepointCCGuestTokens` sets `revoked_at`), so they open the ticket only through `POST /me/cc-link` (rule 72). Any other row is linked, and its links are revoked. (src: backend/internal/domain/ticket/cc_convert.go#convertCC) (src: backend/queries/ticket_ccs.sql:119)
    > [!question] DESIGN says that when the account already copies the ticket, the email-only row is deleted instead, with its links. The code moves its links to the surviving row, revoked, so an old link still leads to the ticket through `/me/cc-link`. Owner to rule which the spec keeps.
70. Each converted or merged row writes one `cc_linked` entry, with the proof (`signup`, `password_reset`, `oidc` or `saml`) and `merged`. (src: backend/internal/domain/ticket/cc_convert.go#Service.ConvertEmailOnlyCCs) (src: backend/internal/domain/ticket/cc_convert.go#CCLinkedVia)
71. A proof that cannot convert changes nothing and does not fail the sign-in or the signup. The caller logs a conversion failure and carries on, so an unreadable domain list does not fail the proof. (src: backend/internal/domain/ticket/cc_convert.go#Service.ConvertEmailOnlyCCs) (src: backend/internal/server/handler_proof_convert.go#Server.convertCopies)
72. A revoked copy link opens its ticket only for the signed-in account that owns the converted row, while that row is still the account's copy and the copy still reaches the ticket (rule 36: in Off, or on a guest's ticket short of Guest submission, the answer is the generic `404`). Every other case is the generic `404 not_found`. A staff or administrator caller is refused the same way. (src: backend/internal/domain/ticket/cc_link.go#Service.CCLinkTicket) (src: backend/internal/server/handler_me_cc_link.go#Server.handleMeCCLink) (test: backend/internal/server/handler_me_cc_link_test.go#TestCCLink_EveryMismatchIsTheGeneric404) (test: backend/internal/server/handler_me_cc_link_test.go#TestCCLink_OutOfReachIsTheGeneric404) (test: backend/internal/server/handler_me_cc_link_test.go#TestCCLink_GuestTicketNeedsGuestSubmission)
73. `POST /me/cc-link` answers `403 forbidden` in the words of copies being off while `ticket_cc_enabled` is off. (src: backend/internal/server/handler_me_cc_link.go#Server.handleMeCCLink) (test: backend/internal/server/handler_me_cc_link_test.go#TestCCLink_SwitchOffIs403WithWords)

Replies and uploads

74. A copy's public reply is a requester's reply for every purpose that asks: staff are mailed "Requester replied", a Resolved ticket inside the reopen window reopens, and it never counts as the first staff response for SLA. The `awaiting_reply` filter is the exception: its clause leaves out every copy reply (`by_cc`), so a copy's reply neither sets nor clears the mark that staff owe an answer. (spec: DESIGN.md, section "Ticket CC recipients") (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/queries/tickets.sql:511) (test: backend/internal/database/ticketstore_cc_reply_test.go#TestListFiltered_AwaitingReply_CopyRepliesDoNotCount)
    > [!question] DESIGN says a copy's reply is read as the requester's side for `awaiting_reply`. The code leaves every `by_cc` reply out of that clause, and a test pins it. Owner to rule which the spec keeps.
75. A copy reads internal notes only at tier `reply_notes`. Every other reply shape carries no `internal` key for a copy below that tier. (src: backend/internal/domain/ticket/requester_view.go#seesNotes) (test: backend/internal/domain/ticket/cc_reply_test.go#TestReplies_Tier2ReadsNotes_Tier1DoesNot)
76. A copy's link reply is charged to `cc-reply:<copy id>`, 20 an hour, after the body is checked and before anything is stored. A refused body is not charged. A signed-in copy's reply is charged the same budget in `Server.AddReply`, after the shape and the body are checked. A reply over the budget is `429 rate_limited` with `Retry-After`, and it is not stored. A signed-in copy's reply sent with an `Idempotency-Key` that is a replay is answered before this charge and spends no copy budget ([[ticket-lifecycle]] rule 44). (src: backend/internal/server/handler_guest.go#Server.handleGuestAddReply) (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/doors.go#Server.chargeCopyReply) (src: backend/internal/server/cc_mail.go#ccReplyPerHour) (test: backend/internal/server/handler_guest_cc_budget_test.go#TestCopyBudget_ASignedInReplyRefusedForItsBodyIsNotCharged)
77. A guest's own link is charged `guest-reply:<ticket id>`, 20 an hour, at the same point. A ticket's signed-in requester is charged `requester-reply` (key: the ticket id), also 20 an hour and shared by REST and MCP, after the shape, the body rules and the identity are checked; staff and copies are not charged it. A replay of an `Idempotency-Key` is answered before any budget is charged, so it spends neither the requester's `requester-reply` unit nor a copy's `cc-reply` unit ([[ticket-lifecycle]] rules 44 and 45). (src: backend/internal/server/handler_guest.go#Server.handleGuestAddReply) (src: backend/internal/server/cc_mail.go#guestReplyPerHour) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_IsBudgetedPerTicket)
78. A copy's reply mails the requester and every other copy, and never the writer. The requester's own reply mails no copy. A copy's `notify_customer` false is not honoured: the reply is stored with it true, and the answer carries a warning (`reason not_offered`). (src: backend/internal/server/notify/split.go#copyMails) (src: backend/internal/domain/capability/exceptions.go#Exceptions) (test: backend/internal/server/handler_guest_cc_reply_test.go#TestCopyMail_ACopysRepliesCannotFloodTheOtherCopies)
79. Attachments carry no copy-only flag, so every file on a ticket is shown to the requester and to every copy at every tier. The staff reply form says so above the file chooser while "Internal note" is ticked. (src: frontend/src/components/ticket/ReplyComposer.tsx#ReplyComposer) (spec: DESIGN.md, section "Ticket CC recipients")
80. A copy's upload, by its link or signed in, is refused while `ticket_cc_attachments_enabled` is off: the generic `404`, before any byte is read or any budget is spent. The switch is separate from `guest_attachments_enabled`. (src: backend/internal/server/handler_guest_position.go#guestUploadsMayReach) (test: backend/internal/server/handler_guest_cc_upload_test.go#TestGuestUpload_CopyLinkRefusedWhileCopyUploadsAreOff) (test: backend/internal/server/handler_attachments_cc_test.go#TestUploadAttachment_CopyRefusedWhileCopyUploadsAreOff)
81. A copy's upload through its link shares the ticket's guest per-ticket cap and hourly budget with the guest. A signed-in copy's upload is held to neither, as a requester's is not. (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/server/handler_attachments.go#Server.handleUploadAttachment) (test: backend/internal/server/handler_guest_cc_upload_test.go#TestGuestUpload_CopyLinkSharesTheCap)

Relation filter

82. A signed-in requester's ticket list takes `relation`: `mine` when absent, `cc` for the tickets where the caller is a linked copy, or `all` for both. Any other value is `400`. The copy tickets are added only as far as the caller's copy reaches (`viewer.CopyReach`, copied into the filter as `Filter.Copies`): with the switch off, or the position Off, `cc` and `all` answer the caller's own tickets, as `mine` does, and not an empty list. In Copy recipients only the copied tickets of guests are left out (the query takes a `guest_tickets` flag, true only for `CopyReachAll`), so a copy of a guest's ticket is not listed there. (src: backend/internal/domain/ticket/filter.go#Filter.TakesReported) (src: backend/internal/domain/ticket/filter.go#Filter.TakesCopied) (src: backend/queries/ticket_ccs.sql:75) (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/internal/server/doors.go#Server.ListTickets) (spec: DESIGN.md, section "Ticket CC recipients") (test: backend/internal/domain/ticket/relation_test.go#TestRelation_TakesWhatTheReachAllows) (test: backend/internal/database/ticketstore_relation_test.go#TestList_RelationCCFollowsReach)
83. A requester's OAuth client (a requester owns no API key) that sends `relation=all` or `cc` is refused `403 session_required`. A staff or administrator caller, a session or a key alike, gets `400 bad_request` for any `relation` value, because that check comes first. (spec: DESIGN.md, section "Ticket CC recipients") (src: backend/internal/server/doors.go#Server.ListTickets)

Setup, settings and roles

84. Setup writes `ticket_cc_enabled` and `guest_cc_enabled` as true only when email is configured. (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (src: backend/internal/server/handler_setup.go#Server.handleSetup)
85. A copy switch that cannot be read answers `500 internal_error`, and is never read as off. (src: backend/internal/domain/admin/service.go#Service.ReadGuestSwitches) (test: backend/internal/server/handler_ccs_faults_test.go#TestCCRoutes_AnUnreadableSwitchIs500NotTurnedOff)
86. The copy switches and limits are session-only settings, and the three copy switches (`guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_attachments_enabled`) must be JSON booleans. Turning `ticket_cc_enabled` or `guest_cc_enabled` on while email is not configured answers `400 email_required`. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/domain/admin/cc_settings_test.go#TestCCLimits_DefaultsAndRanges)
87. A role change writes `user.role_changed` with the counts of copy rows whose tier changed in that transaction, as `cc_grants_widened` and `cc_grants_narrowed`. (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged) (spec: DESIGN.md, section "Ticket CC recipients")

Audit and events

88. An add writes `cc_added`. A removal writes `cc_removed`, with `cc_removed_by` set to `staff`, `requester` or `copy`. A staff change of an existing copy writes `cc_access_changed`. The actor is the account that acted, or none for a link. (src: backend/internal/domain/ticket/cc_service.go#ccAuditFields) (src: backend/internal/domain/ticket/cc_service.go#Service.RemoveCC) (src: backend/internal/domain/ticket/cc_service.go#Service.writeCopy)
89. Audit values hold ids, booleans and fixed words, never an address. The keys are on the audit allow-list. (src: backend/internal/domain/audit/audit.go#shownKeys) (src: backend/internal/domain/audit/search.go#SearchableKeys) (test: backend/internal/domain/ticket/cc_service_test.go#TestAudit_CCFieldsHoldNoAddress)
90. The event `ticket.cc_added` is internal. It is in neither the webhook list nor `KindOrder`, so no hook receives it. (src: backend/internal/domain/notification/notification.go#EventTicketCCAdded) (src: backend/internal/domain/notification/changes.go#KindOrder) (test: backend/internal/domain/notification/cc_event_test.go#TestEventTicketCCAdded_IsInternal)
91. The feed labels the three entries "Copy added", "Copy removed" and "Copy access changed". No label exists for `cc_linked`. (src: frontend/src/components/ticket/AuditFeed.tsx#ACTION_LABELS)
92. A copy's address is kept on the replies and attachments it wrote (`cc_email`) and on its opt-outs, for as long as the ticket exists. No erasure route exists for an address without an account. (spec: DESIGN.md, section "Ticket CC recipients") (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:50)

Reply labels and shapes

93. Every reply answered in a session carries `copy_recipient`, which is `null` unless a copy wrote the reply. Staff are given `{email, self: false}`, with the address from the reply's stored `cc_email`, so the address survives the copy's removal. A requester, or a copy, is given `{self}` with no address; `self` is true only when the viewer is the copy who wrote the reply. (src: backend/internal/domain/ticket/requester_view.go#staffCopy) (src: backend/internal/domain/ticket/requester_view.go#requesterCopy)
94. A reply answered on a link (the guest's or a copy's) carries `id`, `body`, `body_format`, `created_at`, `from_you` and `side`, and no name. `side` says who wrote the reply, from the viewer's seat: `you` (the viewer's own words, and the only case where `from_you` is true), `requester`, `copy` (another copy's words) or `support`. (src: backend/internal/domain/ticket/requester_view.go#guestSide) (src: backend/internal/domain/ticket/requester_view.go#replyView)
95. The ticket page labels a reply that a copy wrote. Staff see "Copy recipient (address)". The copy who wrote it sees "You". Another copy sees "Another copy recipient", and a requester sees "Copy recipient". A linked copy's account name goes first, as "Name · label". On a link the labels are "You", "The requester", "Another copy recipient" and "Support". (src: frontend/src/lib/replyByline.ts#replyByline) (src: frontend/src/lib/guestReplyLabel.ts#guestReplyLabel)

Guest copy routes

96. The three guest copy routes are on the restricted-session allow-list by exact entry: `GET /api/v1/guest/ccs`, `POST /api/v1/guest/ccs`, and the prefix `DELETE /api/v1/guest/ccs/*`. A copy's link therefore works in a browser whose session is restricted. A route that is not on the list is refused with `403 mfa_cleanup_required` in a restricted session. (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_WorksWithRestrictedCookie)

Refusals and their fields

97. A refusal of one address carries `field` in the error object, beside `code` and `message`: `emails[n]` on the add routes and `cc[n]` on `POST /tickets`, where n is the address's place in the request. The refusals that name an address are `bad_request`, `cc_is_requester`, `cc_address_unavailable` and `cc_needs_account`. `cc_limit` and `429 rate_limited` name no field. (src: backend/internal/server/handler_ccs.go#ccFieldAnswer) (src: backend/internal/domain/ticket/cc_service.go#CCFieldError) (test: backend/internal/server/handler_ccs_refusals_test.go#TestCCAdd_RefusalsOverHTTP)
98. A copy at `read` writes nothing, and each of its refusals is decided before the reply budget is charged. A `read` copy that replies in a session gets `403 forbidden` with "you were copied on this ticket to read it"; through its link the answer is the generic `404 not_found`. A `read` copy's upload is `403` in a session and the generic `404` through its link. A copy at `reply` or `reply_notes` that sends `internal: true` in a session gets `403 forbidden` with "only staff can post internal notes"; through a link the flag is accepted and ignored. (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) (src: backend/internal/server/handler_guest.go#Server.handleGuestAddReply) (test: backend/internal/server/handler_guest_cc_reply_test.go#TestGuestReplyByCCLink_ReadOnlyIs404)

Copies at creation

99. Copies named on `POST /tickets` (`cc`) go through the same checks and budgets as an add: the address checks, the hourly units, the cap and the per-address day. They are decided in the create's own transaction, before the tracking number is drawn, so a refused copy files no ticket and takes no tracking number. A staff filer's copies are staff adds (`added_by` `staff`, the staff budget, and the "Can reply" box). Anyone else's are requester adds. With a non-empty `cc`, the handler answers `403 forbidden` with "copy recipients are turned off on this help desk" when `ticket_cc_enabled` is off, or when the caller is not staff and the position is Off. A machine credential that sends `cc` or `cc_can_reply` gets `403 session_required`. (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (test: backend/internal/server/handler_ccs_routes_test.go#TestCreateTicket_CopiesAreTheRequestersAndOffIs403) (test: backend/internal/server/handler_ccs_routes_test.go#TestCreateTicket_MachineCopiesAreSessionRequired)

## Edge cases

1. A requester adds an address that another copy of the ticket already holds: the answer is `200` with the copy list, in the caller's shape, and nothing is written. (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_RequesterReAddChangesNothing)
2. A requester adds a second address for an account that is already a copy under its first address: `200` with the copy list, in the caller's shape, and nothing new is written. (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_LinkedAccountUnderNewAddressIsAlreadyThere)
3. An add that would take the ticket past its cap is refused whole with `409 cc_limit`, and no row is written. (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_CapCountsNewRows)
4. A requester adds an address whose per-day allowance is spent: the answer is the neutral `422 cc_address_unavailable`, and the hourly unit stays spent. (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_PerAddressDayIsTheNeutral422)
5. The create is cancelled before it commits: the address's day unit is given back. (test: backend/internal/domain/ticket/cc_cancel_test.go#TestCreate_CancelledCreateGivesTheAddressDayBack)
6. An add to a Closed ticket writes no copy and spends no budget. (test: backend/internal/domain/ticket/cc_closed_test.go#TestAddCCs_ClosedTicketTakesNoCopiesAndSpendsNothing)
7. A copy's link on a ticket that is Closed reads the ticket and writes nothing. (test: backend/internal/server/handler_guest_cc_reply_test.go#TestGuestReplyByCCLink_ClosedIs404)
8. A copy's own link removes itself from a Closed ticket. (test: backend/internal/server/handler_ccs_routes_test.go#TestGuestCCs_ACopyRemovesItselfOnAClosedTicket)
9. A copy is removed while its mail waits in the outbox: the mail is not sent. (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_PrepSendsOnlyWhatItDecides)
10. An address proved by an account whose role is staff converts nothing. (test: backend/internal/domain/ticket/cc_convert_test.go#TestConvert_OnlyUserRole)
11. A copy's link on a guest's ticket in Copy recipients only answers the generic `404`. (test: backend/internal/server/handler_guest_cc_link_test.go#TestCCLink_OnGuestTicketNeedsSubmission)
12. A copy's upload through a read-only row is refused, and nothing is stored. (test: backend/internal/server/handler_attachments_cc_test.go#TestUploadAttachment_ReadOnlyCopyIs403AndStoresNothing)
13. A guest's create that names copies is refused with `ErrForbidden`, because a guest has no account to charge the copy budgets to. The public form has no copy field. (src: backend/internal/domain/ticket/service.go#Service.create)
    > [!question] No test pins this. The refusal is in `Service.create`, and the public route has no copy field; the signed-in create route is pinned by `TestCreateTicket_CopiesAreTheRequestersAndOffIs403` only for requesters.
14. A staff member copied outside their scope gets the copy's view of the ticket, and a staff-only action answers `403`. (test: backend/internal/server/ticket_cc_access_test.go#TestCCPersona_StaffCopyGetsTheCopyViewAndNoPower)

## Flows

```mermaid
sequenceDiagram
    participant R as Requester or staff
    participant H as handleAddCCs
    participant S as Service.AddCCs
    participant B as Budgets
    participant DB as ticket_ccs (locked)
    participant O as Outbox
    R->>H: POST /tickets/{id}/ccs
    H->>H: copy caller refused 403, switches read, Off refused to requesters
    H->>H: can_reply sent by a requester gets 400
    H->>S: emails, can_reply, actor
    S->>DB: GetByIDForUpdate
    S->>S: requester side or staff else 403, refuse closed
    S->>S: normalise every address first
    loop each address
        S->>B: spend hourly unit
        S->>S: lookup holder, CheckCCAdd
    end
    S->>DB: count rows against the cap
    S->>B: spend each new requester copy's day
    S->>DB: insert or upgrade rows, audit each
    S->>O: one ticket.cc_added event
    S-->>H: outcomes
    H-->>R: 200 copy list
```

Caption: the add path of a copy, in the order the code runs it. A copy caller is refused first, every
address's syntax is checked before any budget is charged, and the day units are spent only after the
whole add has passed its checks. (src: backend/internal/domain/ticket/cc_service.go#Service.AddCCs)

```mermaid
stateDiagram-v2
    [*] --> EmailOnly: added, address has no account
    [*] --> Linked: added, a live account holds the address
    [*] --> Inert: added, a disabled account holds the address
    EmailOnly --> Linked: proof converts the row (cc_linked)
    EmailOnly --> [*]: removed
    EmailOnly --> [*]: proof by the requester, or by an account already copied (merged, cc_linked)
    Linked --> Inert: account deleted or disabled
    Inert --> Linked: account enabled again (disabled only)
    Linked --> [*]: removed
    Inert --> [*]: removed
```

Caption: the states of a copy row and the edges between them. A deleted account's row never returns to
email-only. (src: backend/queries/ticket_ccs.sql:62) (src: backend/internal/domain/ticket/cc_convert.go#convertCC)

```mermaid
flowchart TD
    A[Guest position] --> B{Submission on?}
    B -- yes --> S[Guest submission: copies and links on]
    B -- no --> C{Copy recipients only on?}
    C -- yes --> P[Copy recipients only: copies and links on account tickets, not guest tickets]
    C -- no --> O[Off: requesters cannot copy; copy links and email-only mail suspended]
```

Caption: the three guest positions and what each allows a copy. (src: backend/internal/domain/admin/service.go#PositionOf) (src: backend/internal/server/handler_guest_position.go#ccLinkMayReach)

**A copy who becomes the requester (#857).** When a change of requester names an account, or an address, that a copy recipient already holds, that copy is removed in the same transaction, with its links. The removal is audited as `cc_removed` after the change's own `requester_changed` entry, and no opt-out is recorded. The old requester is not made a copy. A requester is never a copy.

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/tickets/{id}/ccs` | `listTicketCCs` | `ticket.ccs.read`; requester, copy (its own row) and staff; a machine credential gets no account state |
| POST | `/api/v1/tickets/{id}/ccs` | `addTicketCCs` | `ticket.ccs.add`; session only; a requester in Off is refused |
| DELETE | `/api/v1/tickets/{id}/ccs/{ccId}` | `removeTicketCC` | `ticket.ccs.remove`; session only; the rules in rule 40 |
| GET | `/api/v1/guest/ccs` | `guestListCCs` | the guest's own link: requester shape; a copy's link: its own row |
| POST | `/api/v1/guest/ccs` | `guestAddCCs` | the guest's own link only; a copy's link gets the generic `404` |
| DELETE | `/api/v1/guest/ccs/{ccId}` | `guestRemoveCC` | the guest's link removes the rows it added; a copy's link removes its own row |
| POST | `/api/v1/me/cc-link` | `meCCLink` | `account.cc_link`; session only; user role only |
| GET | `/api/v1/tickets` (`relation`) | `listTickets` | `list.relation`; requesters in a session; staff are refused `relation`; rule 82 |
| POST | `/api/v1/tickets` (`cc`, `cc_can_reply`) | `createTicket` | `ticket.create.cc` and `ticket.ccs.grant_reply`; requester or staff; session only for copies |

The route registrations are in `backend/internal/server/routes.go#Server.ticketRouter`,
`#Server.guestRouter` and `#Server.meRouter`. The OpenAPI entries are at `docs/api/openapi.yaml`
under the operation ids above (`(src: docs/api/openapi.yaml#listTicketCCs)`,
`(src: docs/api/openapi.yaml#guestAddCCs)`, `(src: docs/api/openapi.yaml#meCCLink)`).

Bodies. The add takes `{"emails": [...], "can_reply": bool}` and answers `{"ccs": [...], "total": n}`, the copy list in the caller's shape. The guest add takes `{"emails": [...]}` only. `POST /me/cc-link` takes `{"token"}` and answers `{"ticket_id"}`. (src: backend/internal/server/handler_ccs.go#Server.handleAddCCs) (src: backend/internal/server/handler_ccs.go#ccsAnswer) (src: backend/internal/server/handler_me_cc_link.go#Server.handleMeCCLink)

Capability rows (eight, in `backend/internal/domain/capability/caps.go`): `ticket.ccs.account_state`,
`ticket.ccs.read`, `ticket.ccs.add`, `ticket.ccs.remove`, `ticket.ccs.grant_reply` (the `can_reply` input
of `addTicketCCs` and the `cc_can_reply` input of `createTicket`), `ticket.create.cc` (copies at creation, the `POST /tickets#cc` cell),
`list.relation` (the `listTickets` row's `relation` filter) and `account.cc_link`. The cell
for each route is `backend/internal/domain/capability/routes.go#RouteCaps`. The exceptions that close a
cell for a copy or in a position are in `backend/internal/domain/capability/exceptions.go#Exceptions`.

### MCP tools

No copy tool exists. `get_ticket` and `list_attachments` admit a signed-in copy by the same rule as REST,
and MCP `add_reply` admits a copy through the same access check. `list_attachments` goes through
`resolveTicket` (`backend/internal/mcp/server.go#Server.handleListAttachments`), and `add_reply` through
`Server.AddReply` (`backend/internal/server/doors.go#Server.AddReply`). The test that pins the copy view
through MCP calls only `get_ticket`
(`(test: backend/internal/server/ticket_cc_access_test.go#TestMCP_StaffCopyGetsTheCopyView)`).
(spec: DESIGN.md, section "Ticket CC recipients")

### UI

- `frontend/src/components/ticket/CopiedOnCard.tsx#CopiedOnCard`: the "Copied on" card on the ticket
  page, in three views (`staff`, `requester`, `copy`). `frontend/src/pages/TicketDetailPage.tsx` mounts it.
- `frontend/src/components/ticket/CCChips.tsx#CCChips`: the address field on the new-ticket form
  (`frontend/src/pages/NewTicketPage.tsx`), bounded by `ticket_cc_max_per_ticket` from `/site`.
- `frontend/src/components/ticket/CanReplyBox.tsx#CanReplyBox`: the staff "Can reply" box.
- `frontend/src/components/ticket/RelationPicker.tsx`: the picker above the requester's ticket list, with
  three options: "All" (`all`), "My requests" (`mine`) and "Copied to me" (`cc`). It shows only for a
  requester where a copy can reach a ticket: `/site` reports `ticket_cc_enabled` on and guest submission or guest copies on (`mayAddCopies` in `frontend/src/lib/copyPosition.ts`; in Off the server answers the caller's own tickets for every `relation`, so the picker is hidden) (`frontend/src/pages/TicketListPage.tsx`). The
  default is `mine`, which is sent as no parameter.
- `frontend/src/pages/GuestTicketViewPage.tsx#GuestTicketViewPage`: the guest and copy link page, with
  "Remove me" for a copy and the sign-in path for a converted link. On a link that no longer works the
  card says "If you were copied on this ticket, Sign in to open it." (`GuestTicketViewPage.tsx#BadLink`).
- `frontend/src/lib/ccLink.ts#keepCCLink`: keeps a copy's link in `sessionStorage` across the sign-in, so
  `POST /me/cc-link` can trade it for the ticket.
- `frontend/src/pages/admin/settings/GuestPositionGroup.tsx#GuestPositionGroup`: the three-position radio
  group that sets the guest position from the switches.
- `frontend/src/pages/admin/settings/sections/TicketsSection.tsx#TicketsSection`: the copy switches and
  limits on Admin → System → General → Tickets.

![General settings, Tickets section: Allow copy recipients on tickets switched on, Allow file uploads from copy recipients off, and four limits set to 10 copies per ticket, 10 added per hour, 3 new per address per day and 100 added by guests per day](../../assets/screenshots/60-system-general-copy-recipients.png)

*Screen: Admin, System, General, the copy recipient switches and limits, signed in as Alex Rivera (admin), extras seed. Shot 60-system-general-copy-recipients.png, captured at 7ca7e671078d.*

![Guest access settings with the Off position selected, whose text says copies are paused, above the guest file and form switches shown as unavailable](../../assets/screenshots/61-system-guest-access-position-off.png)

*Screen: Admin, System, Guest Access with the guest position Off, signed in as Alex Rivera (admin), extras seed. Shot 61-system-guest-access-position-off.png, captured at 7ca7e671078d.*

![Copied on card on a ticket, listing pat.lee@example.com who can reply and facilities.desk@example.com who is read only, both added by staff, above a field to add dana.ortiz@example.com with Can reply ticked and an Add button](../../assets/screenshots/64-ticket-copied-on.png)

*Screen: the staff view of the Copied on card on a ticket, signed in as Alex Rivera (admin), extras seed. Shot 64-ticket-copied-on.png, captured at 7ca7e671078d.*

## Configuration

Session-only settings. A key with no row reads as its default
(`backend/internal/domain/admin/settings.go#settingPolicy`). The full key table is in [[settings-keys]].

| Key | Type and range | Default | Read by |
|---|---|---|---|
| `guest_submission_enabled` | boolean | off | `backend/internal/domain/admin/service.go#Service.ReadGuestSwitches` (a guest's own link needs it) |
| `guest_cc_enabled` | boolean; the Copy recipients only position | off; setup writes it on only when email is configured | `Service.ReadGuestSwitches` |
| `ticket_cc_enabled` | boolean; the master switch | off on upgrade; setup writes it on when email is configured | `Service.ReadGuestSwitches` |
| `ticket_cc_attachments_enabled` | boolean | off | `Service.ReadGuestSwitches` (field `CCUploads`) for a copy's link; the signed-in upload gate reads the viewer's field `TicketCCAttachmentsEnabled` (`backend/internal/server/handler_attachments.go#Server.handleUploadAttachment`) |
| `ticket_cc_max_per_ticket` | integer 1 to 25 | 10 (`TicketCCMaxPerTicketDefault`) | `Service.TicketCCMaxPerTicket` |
| `ticket_cc_adds_per_hour` | integer 1 to 50 | 10 (`TicketCCAddsPerHourDefault`) | `Service.TicketCCAddsPerHour` |
| `ticket_cc_new_per_address_per_day` | integer 1 to 20 | 3 (`TicketCCNewPerAddressPerDayDefault`) | `Service.TicketCCNewPerAddressPerDay` |
| `ticket_cc_guest_adds_per_day` | integer 4 to 1000 | 100 (`TicketCCGuestAddsPerDayDefault`) | `Service.TicketCCGuestAddsPerDay` |

Fixed figures, not settings: copy mail 10 an hour per budget (`ccMailPerHour`, `ccStaffMailPerHour`, in
`backend/internal/server/cc_mail.go`); copy replies 20 an hour (`ccReplyPerHour`) and guest replies 20 an
hour (`guestReplyPerHour`), both in the same file; staff adds 60 an hour (`CCStaffAddsPerHour`, in
`backend/internal/domain/ticket/cc_service.go`); a copy's link resend once per five minutes per row (the
`guest-resend` limiter, in `backend/internal/server/server.go`); a copy link lives 30 days (`GuestTokenTTL`,
in `backend/internal/domain/ticket/guesttoken.go`).

`GET /site` carries `guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_max_per_ticket` and
`ticket_cc_attachments_enabled` (`backend/internal/server/server.go#Server.handleGetSiteConfig`); the
new-ticket form bounds its address chips by the max. After an upgrade, the post-upgrade wizard's sixth
step, titled "Copy recipients", sets `ticket_cc_enabled`, `guest_submission_enabled` and
`guest_cc_enabled`, which together set the guest position, and points to the upload switch under Admin,
System, General, Tickets (`frontend/src/pages/AfterUpgradePage.tsx#CopyRecipientsStep`, its keys in
`COPY_KEYS`). The wizard's step writes nothing for `ticket_cc_attachments_enabled`.

Environment: the help desk's own sending address is `SMTP_FROM`, which a copy may not be (rule 21).
Email is on only when `SMTP_HOST` and `SMTP_FROM` are set (`backend/internal/config/config.go#Config.EmailEnabled`,
and [[env-vars]]). `BASE_URL` is the base of the links in the notice.

## Events and audit

Audit actions, each written in the same transaction as its change:

- `cc_added`: after `cc_id`, `cc_added_by`, `cc_can_reply`, `cc_staff_grant`, `cc_access`, and for a linked row `cc_user_id`, `cc_user_role` and `cc_outside_scope` (`backend/internal/domain/ticket/cc_service.go#AuditActionCCAdded`).
- `cc_removed`: before the same fields; after `cc_removed_by` (`backend/internal/domain/ticket/cc_service.go#AuditActionCCRemoved`).
- `cc_access_changed`: before and after `cc_id`, `cc_can_reply`, `cc_staff_grant` and `cc_access` (`backend/internal/domain/ticket/cc_service.go#AuditActionCCAccessChanged`).
- `cc_linked`: after `cc_id`, `cc_user_id`, `cc_linked_via` and `merged` (`backend/internal/domain/ticket/cc_convert.go#AuditActionCCLinked`).
- `user.role_changed`: before and after `role`, and `cc_grants_widened` and `cc_grants_narrowed` in the after; when the change dropped an administrator's allowed-domain exemption it also carries `domain_exempt` (true before, false after) (`backend/internal/database/userstore/userstore.go#Store.writeRoleChanged`).

Events raised: `ticket.cc_added` (`backend/internal/domain/notification/notification.go#EventTicketCCAdded`),
internal only. A copy's mail is built from the requester's kind (`backend/internal/server/notify/staff.go#templateKind`)
and one of three templates chosen by `backend/internal/server/notify/email.go#emailTemplateFor`:
`ticket_cc_added` (to the copy), `ticket_cc_added_notice` and `ticket_cc_added_notice_guest` (to the requester).
Their subjects use `backend/internal/server/notify/templates.go#subjectRef`.

## Security notes

- **Relay.** A copy never adds (rule 11), and the public form has no copy field. A copy's own link cannot follow up or add (rule 65). `(test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_RequesterSideEveryWriteAsCCRefused)` pins the requester-side writes.
- **Enumeration.** The requester side gets one neutral answer for every refusal of an address that rules 24, 27 and 32 describe, so a requester cannot tell from the answer whether an address has an account. Staff get the account-specific words, and in Off every requester gets the switch's words for every address (rule 14). Question 2 records the one answer that names a cause. The neutral `422` sends the error's text. On the two add routes the text is "adding copies: that address cannot be copied", because `Service.AddCCs` wraps every refusal with that prefix. On `POST /tickets` it is "that address cannot be copied", because the create does not wrap it (`backend/internal/domain/ticket/cc_service.go#ErrCCAddressUnavailable`, answered by `backend/internal/server/handler_ccs.go#ccAnswerErr`). The words differ from DESIGN's (question 8).
- **Loop.** A copy's reply mails every other copy. The per-copy mail budgets (rule 53) and the reply budget (rule 76) bound that loop. `(test: backend/internal/server/handler_guest_cc_reply_test.go#TestCopyMail_ACopysRepliesCannotFloodTheOtherCopies)`
- **Addresses in the audit.** Audit values never hold an address (rule 89).
- **Link secrecy.** A copy's link is stored hashed and expires after 30 days (rule 61). A converted link no longer opens the ticket (rule 72).
- **Accepted behaviour: attachments.** Every copy sees every file on the ticket, including a file staff uploaded "for staff" (rule 79). DESIGN accepts this for 1.3.0. No ADR records it.
- **Off suspends every copy.** In the position Off, or on a guest's ticket short of Guest submission, a copy has no access (signed in or by link) and is mailed nothing, so a copy cannot keep reading a conversation after an administrator withdrew the position (rule 39).

## Tests that pin it

- `backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_RequesterReAddChangesNothing`: an existing copy changes nothing.
- `backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_StaffReAddUpgradesNeverDowngrades`: staff re-adds upgrade and never downgrade.
- `backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_MalformedAddressSpendsNothing`: syntax is checked before budgets.
- `backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_UnknownCommitKeepsTheDaySpent`: fail closed on an unknown commit.
- `backend/internal/domain/ticket/cc_service_test.go#TestRemoveCC_RequesterRemovesOnlyRowsTheyAdded`: who may remove.
- `backend/internal/domain/ticket/cc_service_test.go#TestAudit_CCFieldsHoldNoAddress`: no address in an audit entry.
- `backend/internal/domain/ticket/cc_convert_test.go#TestConvert_OnlyUserRole`, `#TestConvert_NeverServiceAccount`, `#TestConvert_DomainListWhenSet`: the conversion rules.
- `backend/internal/domain/ticket/guesttoken_test.go#TestIssueCCLink_RotatesOnlyThatCC`, `#TestIssueCCLink_ClosedTicketAddsBesideTheOthers`: link rotation.
- `backend/internal/domain/ticket/cc_reply_mail_test.go#TestCopyMail_ExactMailedSet`: the mail rule as one table.
- `backend/internal/server/notify/cc_mail_test.go#TestCCMail_EveryCopyMailEndsWithTheNotice`: the notice on every copy mail.
- `backend/internal/server/handler_ccs_routes_test.go#TestCCRoutes_OffClosesCopiesToRequestersOnly`: Off for requesters, staff unaffected.
- `backend/internal/server/handler_ccs_faults_test.go#TestCCRoutes_AnUnreadableSwitchIs500NotTurnedOff`: an unreadable switch is a 500.
- `backend/internal/server/handler_guest_cc_link_test.go#TestGuestPosition_EverySiteByPrincipal`: the position gates every guest route by principal.
- `backend/internal/domain/capability/routes.go#Profiles`: the parity profiles `cc_on`, `cc_guest_only`, `cc_uploads_off`, `cc_scope_on` (copy switch and Copy recipients only, with scope enforced) and `cc_off_position` (the copy switch on in the position Off: a copy reaches no ticket and a requester may not copy; the only profile in that state) that the parity matrix runs the copy callers under.

## Rebuild checklist

- [ ] C1 Tables listed and linked: `ticket_ccs`, `ticket_cc_optouts`, and the added columns of `guest_access_tokens`, `ticket_replies`, `attachments` and `password_reset_tokens`.
- [ ] C2 Routes listed with operationId and capability cell (REST table).
- [ ] C3 MCP twins: no copy tool; `get_ticket`, `list_attachments` and `add_reply` admit a copy (MCP tools).
- [ ] C4 Settings keys and environment variables linked (Configuration).
- [ ] C5 Rules and edge cases numbered and cited.
- [ ] C6 Events and audit actions listed (Events and audit).
- [ ] C7 UI components named by path (UI).
- [ ] C8 Pinning tests named (Tests that pin it, and the citations in the rules).
- [ ] C9 Related ADRs: none records copy recipients.
- [ ] C10 Open questions flagged (below).
- [ ] C11 Every fact a rebuilder needs is stated here.
- [ ] Feature-specific: the tier rules (3 and 4), the add order (11 to 35), the position reach (36 to 39), the mail rule (47 to 53), the notice text (54 to 56), the copy link lifecycle (61 to 64), conversion on proof (67 to 71), the copy's reply and upload rules (74 to 81), the relation filter, setup and switch rules (82 to 86), the audit, event, label and address rules (87 to 92), the reply shapes and labels (93 to 95), the allow-list entries (96), the refusal fields and a read-only copy's refusals (97, 98), and copies at creation (99).

## Open questions

> [!question] DESIGN says `ticket_cc_attachments_enabled` "is refused without email". The email-off refusal in `backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings` lists self-signup, `guest_submission_enabled`, `guest_cc_enabled` and `ticket_cc_enabled`, but not `ticket_cc_attachments_enabled`. Owner to rule whether the upload switch should be refused without email.

> [!question] DESIGN says the requester side sees one neutral `422 cc_address_unavailable` for every refusal that remains, and that a retired `.invalid` address is refused "whoever adds it" with `400` for staff. The code answers `400 bad_request` for a malformed address, a retired address and the sending address, to requesters as well as to staff (`backend/internal/server/handler_ccs.go#ccAnswerErr`). That answer shows that the address is retired or is the sending address, though not whether an account exists. Owner to rule which answer the requester side gets.

> [!question] Copies at `reply_notes` see internal notes on the ticket (DESIGN, "Ticket CC recipients"), but the list's reply search includes internal notes only for staff: `backend/internal/server/doors.go#Server.ListTickets` sets `IncludeInternal` to `v.IsStaff()`, which is false for a copy. A copy at `reply_notes` therefore gets no internal-note hits from the list search. This is the item E4 of the owner's decisions (OD13). Owner to rule.

> [!question] Conversion excludes staff and administrator accounts (`backend/internal/domain/ticket/cc_convert.go#ccConvertible`). DESIGN's conversion text does not say so. An email-only copy whose address is later proved by a staff member stays email-only, and is mailed as a guest with a link. Owner to rule.

> [!question] DESIGN says rotation "revokes" the copy's earlier tokens. The code deletes them (`backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink`, through `DeleteCCGuestTokens`), and sets `revoked_at` only on conversion. The viewer sees the same result. Recorded for the spec owner as a wording difference.

> [!question] Mail subjects differ from DESIGN. DESIGN gives "You were copied on a ticket" and "A copy recipient was added to your ticket". The templates use `subjectRef`, so the subjects read "You have been copied on [tracking]" and "A copy recipient was added to [tracking]" (`backend/internal/server/notify/templates.go#subjectRef`). Owner to rule which text is the product's.

> [!question] DESIGN says the requester's ticket list picker has two choices, "My requests" and "Copied to me", and that the picker offers no "All". The code offers three: "All" (`all`), "My requests" (`mine`) and "Copied to me" (`cc`), in `frontend/src/components/ticket/RelationPicker.tsx`. Owner to rule which the spec keeps.

> [!question] The words of three refusals differ from DESIGN. The neutral `422 cc_address_unavailable`: DESIGN gives "That address cannot be added as a copy recipient. Ask the help desk if you need it added."; the code sends "that address cannot be copied". `409 cc_limit`: DESIGN gives "This ticket already has the most copy recipients it can have (10)."; the code sends "the ticket has the most copies it can have". `400 bad_request` for a `.invalid` address: DESIGN gives "that address cannot receive email (.invalid is a reserved domain)"; the code sends "that is not an address that can be copied". On the two add routes each code text is prefixed "adding copies: " (`backend/internal/domain/ticket/cc_service.go#ErrCCAddressUnavailable`, `#ErrCCLimit`, `#ErrCCInvalidAddress`). Owner to rule which words are the product's.

> [!question] DESIGN gives the extra line on a link that no longer works as "If you have an account with the address this link was sent to, sign in to see the ticket." The page says "If you were copied on this ticket, Sign in to open it." (`frontend/src/pages/GuestTicketViewPage.tsx#BadLink`). Owner to rule which words are the product's.

## Questions for the owner

Every question the chapter raises is a `> [!question]` callout, placed where it arises. This index
lists them. The author has decided none of them.

Under a rule:

- Rule 8: whether DESIGN's wording for an administrator copied outside their scope is kept.
- Rule 23: which answer a service account's address gets, `400 bad_request` or `422 cc_address_unavailable`.
- Rule 44: whether the requester sees the row of a copy whose account is deleted.
- Rule 47: which template a linked copy gets for a reply that reopens.
- Rule 69: the links of a converted row when the account already copies the ticket.
- Rule 74: whether a copy's reply counts for `awaiting_reply`.

Under an edge case:

- Edge case 13: no test pins the refusal of a guest's create that names copies. This is a test gap, not a difference from DESIGN.

Under Open questions, numbered in the order they appear there:

1. Whether the upload switch is refused without email.
2. Which answer the requester side gets for a refused address.
3. Whether a copy at `reply_notes` sees internal notes in the list search.
4. Whether conversion excludes staff and administrator accounts.
5. Whether rotation "revokes" a copy's earlier tokens, or deletes them.
6. Which mail subjects are the product's.
7. Whether the relation picker offers "All".
8. Which refusal words are the product's.
9. Which words the bad-link card uses.

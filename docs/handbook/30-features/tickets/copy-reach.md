---
title: Copy reach
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/viewer/viewer.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/domain/ticket/filter.go
  - backend/internal/domain/ticket/cc_mail.go
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/queries/ticket_ccs.sql
  - backend/internal/server/viewer.go
  - backend/internal/server/handler_guest_position.go
  - backend/internal/server/handler_ccs.go
  - backend/internal/server/handler_me_cc_link.go
  - backend/internal/server/cc_mail.go
  - backend/internal/server/doors.go
  - backend/internal/domain/capability/captest/routes.go
  - frontend/src/lib/copyPosition.ts
  - frontend/src/pages/admin/settings/guestPosition.ts
  - frontend/src/pages/admin/settings/GuestPositionGroup.tsx
design_sections:
  - "Ticket CC recipients"
migrations: []
openapi_tags: [Tickets]
aliases: [copy reach, guest position, CopyReach, cc_off_position]
---
# Copy reach

A copy recipient's row says who is copied on a ticket. Whether that row opens anything depends on two settings read together: the copy switch (`ticket_cc_enabled`) and the guest position (Guest submission, Copy recipients only or Off). The result is one value, `viewer.CopyReach`, carried on every viewer and read by every door that has to decide whether a copy still reaches its ticket. This note states that value, where it is computed, who reads it and what a copy sees and may do at each of its three settings. It also states the requester's reply budget (#558), because that budget is charged to everyone who is not a copy and not staff.

**Spec:** `DESIGN.md`, section "Ticket CC recipients". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The copy row, its tiers, the add rules and the mail are in [[copy-recipients]]; the viewer is in [[viewer-layer]]; the guest routes are in [[guest-access]].

## Scope

In: the three values of `CopyReach` and how they are derived from the switch and the position; the guest position and its admin control; every place the value is read (access, ticket lists, mail, the converted copy link, the guest-token routes, the add and create refusals, the settings page and the list picker); what a copy sees and may do at each value; the parity-matrix profiles that cover the three values; the requester's hourly reply budget and the other budgets a copy is charged.
Out: the copy row, the tiers, the add order, the caps and the notices ([[copy-recipients]]); the capability cells ([[capability-table]]); the matrix harness ([[parity-harness]]); the settings table ([[settings-keys]]).

## Concepts

- **Copy switch**: the setting `ticket_cc_enabled`. Off ends every copy of every kind. See [[settings-keys#ticket_cc_enabled]].
- **Guest position**: Guest submission, Copy recipients only or Off, derived from the two settings `guest_submission_enabled` and `guest_cc_enabled`. See [[settings-keys#guest_cc_enabled]].
- **Copy reach** (`viewer.CopyReach`): how far a copy row reaches its ticket, one of `CopyReachNone`, `CopyReachAccountTickets`, `CopyReachAll`. The zero value reaches nothing. (src: backend/internal/domain/viewer/viewer.go#CopyReach)
- **Account ticket / guest ticket**: a ticket with no guest address / a ticket submitted by a guest (its `guest_email` is set). The reach rule asks which of the two it is. (src: backend/internal/server/handler_guest_position.go#guestTicket)
- **CC persona**: the persona a signed-in copy reads a ticket as. See [[glossary#Persona]].

## Data

| Table | Role here | Data note |
|---|---|---|
| `ticket_ccs` | the copy rows; read by the access check (`GetLinkedTicketCC`) and by the list (`ListCopiedTicketIDs`); never deleted by a change of reach | [[data-tickets#ticket_ccs]] |
| `tickets` | `guest_email` decides whether a ticket is a guest ticket | [[data-tickets#tickets]] |
| `settings` | the three switches that make the reach | [[data-instance-and-misc#settings]] |
| `rate_limit_counters` | the hourly budgets in the last section | [[data-instance-and-misc#rate_limit_counters]] |

No column or table is added by the feature; the reach is computed on every request from the settings. (src: backend/internal/server/viewer.go#Server.finish)

## Rules

### The value

1. `CopyReach` is an integer type with three constants: `CopyReachNone` (0: the copy switch is off, or the position is Off), `CopyReachAccountTickets` (1: Copy recipients only) and `CopyReachAll` (2: Guest submission). A viewer that was not given a reach holds the zero value and reaches nothing. (src: backend/internal/domain/viewer/viewer.go#CopyReach) (test: backend/internal/domain/viewer/viewer_test.go#TestCopyReach_ZeroValueReachesNothing)
2. `Reaches(guestTicket)` is true for `CopyReachAll` on any ticket and for `CopyReachAccountTickets` on a ticket that is not a guest's. `CopyReachNone` reaches nothing. (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (test: backend/internal/domain/viewer/viewer_test.go#TestCopyReach_Reaches)
3. `admin.PositionOf(submission, guestCC)` derives the guest position: `guest_submission_enabled` on gives Guest submission whatever `guest_cc_enabled` holds, else `guest_cc_enabled` on gives Copy recipients only, else Off. It is the one place that reads the pair. (src: backend/internal/domain/admin/service.go#PositionOf) (test: backend/internal/domain/admin/cc_settings_test.go#TestGuestPosition_Table)
4. `admin.CopyReachOf(ticketCC, position)` is `CopyReachNone` when `ticket_cc_enabled` is off or the position is Off, `CopyReachAccountTickets` in Copy recipients only, and `CopyReachAll` in Guest submission. (src: backend/internal/domain/admin/service.go#CopyReachOf) (spec: DESIGN.md, section "Ticket CC recipients") (test: backend/internal/domain/admin/guest_switches_test.go#TestCopyReachOf)
5. A setting with no row, or whose stored value is not a JSON boolean, reads as off, so an upgraded install (where neither copy switch has a row) starts at `CopyReachNone`. (src: backend/internal/domain/admin/service.go#Snapshot.bool) (spec: DESIGN.md, section "Ticket CC recipients") (test: backend/internal/domain/admin/cc_settings_test.go#TestCCSwitches_AbsentAndUnreadableAreOff)
6. The viewer's reach is set when the viewer is built: one statement reads `guest_submission_enabled`, `guest_cc_enabled` and `ticket_cc_enabled` (with the other viewer settings), and `Snapshot.CopyReach` applies `CopyReachOf`. (src: backend/internal/server/viewer.go#Server.finish) (src: backend/internal/domain/admin/service.go#Snapshot.CopyReach) (test: backend/internal/domain/admin/guest_switches_test.go#TestSnapshot_CopyReach)
7. A settings read that fails does not build a viewer. `BuildViewer` answers `500 internal_error` and the handler does not run, so a fault is never read as `CopyReachNone` and a copy is never told "not found" because the database was down. (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/server/viewer.go#Server.finish)

### The position and its control

8. Turning `ticket_cc_enabled`, `guest_cc_enabled` or `ticket_cc_attachments_enabled` on is refused `400 email_required` while email is not configured, unless the key is already on. All must be JSON booleans. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_cc_settings_test.go#TestGuestCCEnabled_RefusedWithoutEmail) (test: backend/internal/server/handler_cc_settings_test.go#TestTicketCCEnabled_RefusedWithoutEmail)
9. The settings page offers the position as one radio group, Off, Copy recipients only and Guest submission. Off writes `guest_submission_enabled` false and `guest_cc_enabled` false. Copy recipients only writes the first false and the second true. Guest submission writes only `guest_submission_enabled` true and leaves `guest_cc_enabled` as it was. The copy switch is a separate control. (src: frontend/src/pages/admin/settings/guestPosition.ts#guestPositionWrites) (src: frontend/src/pages/admin/settings/GuestPositionGroup.tsx#GuestPositionGroup) (test: frontend/src/pages/admin/settings/guestPosition.test.ts#"guest submission leaves guest_cc_enabled out of the write")
10. The three switches are in the public site answer (`GET /api/v1/site`) as `guest_submission_enabled`, `guest_cc_enabled` and `ticket_cc_enabled`, so a page can decide what to offer before sign-in. (src: backend/internal/server/server.go#Server.handleGetSiteConfig)

### Who reads the reach

11. Access: a signed-in requester or staff member who is neither the reporter nor staff in scope reaches a ticket as a copy only when `v.CopyReach.Reaches(ticket is a guest's)` holds and a live copy row names the account. `CanView` is asked first, so the reporter and staff in scope never pay for the copy lookup and never lose access when the reach changes. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (test: backend/internal/domain/ticket/access_test.go#TestAccess_CopyFollowsReach) (test: backend/internal/domain/ticket/access_test.go#TestAccess_NoCCQueryForReporterOrStaffInScope)
12. The copy row used by Access is the one on a live, enabled, non-service account. A deleted, disabled or service account's row is inert. (src: backend/queries/ticket_ccs.sql:62) (src: backend/internal/domain/ticket/visibility.go#Service.Access)
13. A copy that does not reach a ticket is a stranger to it. Every door answers `404 not_found` for it (the ticket, its replies, its copy list, a reply, an upload) and MCP `get_ticket` answers "not found: ticket <id>". Its rows are kept, so raising the reach again restores the access with no other change. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (test: backend/internal/server/cc_position_access_test.go#TestCCAccess_SignedInCopyFollowsThePosition) (test: backend/internal/server/cc_position_access_test.go#TestCCAccess_MCPGetTicketFollowsThePosition)
14. The tier decides what a copy may do once it reaches the ticket, never whether it reaches: at every tier (read, reply, reply with internal notes) the reach is the same. A read-only copy that reaches the ticket is refused a reply `403` with "you were copied on this ticket to read it". (src: backend/internal/domain/ticket/cc.go#EffectiveCCAccess) (test: backend/internal/server/cc_position_access_test.go#TestCCAccess_SignedInCopyFollowsThePosition)
15. The ticket list takes the caller's copied tickets only for a requester (visibility `VisibilityReporter`): the list handler sets `Filter.Copies` to the viewer's reach for a requester and leaves it zero for staff and administrators. Staff are refused every `relation` value with `400`. (src: backend/internal/server/doors.go#Server.ListTickets) (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (test: backend/internal/domain/ticket/relation_test.go#TestList_RelationStaffIs400)
16. With `CopyReachNone` the `relation` filter answers the caller's own tickets whatever it says (`cc`, `all`, `mine` and absent alike): `TakesReported` is true and `TakesCopied` is false. With any other reach `cc` takes only the copied tickets, `all` takes both and `mine` or absent takes the caller's own. (src: backend/internal/domain/ticket/filter.go#Filter.TakesReported) (src: backend/internal/domain/ticket/filter.go#Filter.TakesCopied) (test: backend/internal/domain/ticket/relation_test.go#TestRelation_TakesWhatTheReachAllows)
17. The store reads the copied ticket ids with `ListCopiedTicketIDs`, passing `guest_tickets` as `Copies.Reaches(true)`, so under `CopyReachAccountTickets` the guest's tickets are left out of both `cc` and `all`, and under `CopyReachAll` they are kept. Only linked rows count: an email-only row is not the account's. (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/queries/ticket_ccs.sql:75) (test: backend/internal/database/ticketstore_relation_test.go#TestList_RelationCCFollowsReach)
18. The list picker ("My requests", "Copied to me") is shown to a requester only where a copy can reach a ticket: `mayAddCopies(site, false)`, which is true when the copy switch is on and either `guest_submission_enabled` or `guest_cc_enabled` is on. That is the condition under which the reach is not `CopyReachNone`. Staff lists have no picker. (src: frontend/src/lib/copyPosition.ts#mayAddCopies) (src: frontend/src/pages/TicketListPage.tsx#TicketListPage) (test: frontend/src/lib/copyPosition.test.ts#"requester, position Off") (test: frontend/src/lib/copyPosition.test.ts#"requester, copy recipients only")
19. Copy mail is decided at send time by `PrepareCCMail`. With the copy switch off nothing is sent and the row is settled, not retried. Otherwise `ccLinkMayReach(true, position, guest ticket)` becomes the `reaches` argument of `DecideCopyMail`: a copy that does not reach the ticket is mailed nothing, linked or email-only. A switch that cannot be read is retried, not settled. (src: backend/internal/server/cc_mail.go#Server.PrepareCCMail) (src: backend/internal/domain/ticket/cc_mail.go#DecideCopyMail) (test: backend/internal/domain/ticket/cc_mail_test.go#TestCCMail_PositionPausesEveryCopy) (test: backend/internal/server/cc_mail_prep_test.go#TestPrepareCCMail_DecidesWhoIsMailedAndHow) (test: backend/internal/server/send_time_faults_test.go#TestPrepareCCMail_AnUnreadableSwitchIsRetried)
20. A resend of a copy's link follows the same rule: `prepareCCResend` sends nothing when `ccLinkMayReach` is false for the ticket's kind, and a switch that cannot be read is retried. (src: backend/internal/server/handler_guest.go#Server.prepareCCResend) (test: backend/internal/server/send_time_faults_test.go#TestPrepareCCResend_AnUnreadableSwitchIsRetried) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestResend_ACopyOnAGuestTicketIsNotSentInCopyOnly)
    > [!question] No test pins the refusal itself (a copy's link not resent in Off or on a guest's ticket short of Guest submission). The test pins the healthy send and the retried fault.
21. `POST /api/v1/me/cc-link` is the route that trades a copy link for a signed-in copy's ticket. It answers `403 forbidden` in the words "copy recipients are turned off on this help desk" while the copy switch is off, the generic `404 not_found` for a caller who is not a requester, and the same generic `404` when the ticket is out of reach (Off, or a guest's ticket short of Guest submission), byte for byte as for an unknown link. (src: backend/internal/server/handler_me_cc_link.go#Server.handleMeCCLink) (test: backend/internal/server/handler_me_cc_link_test.go#TestCCLink_OutOfReachIsTheGeneric404) (test: backend/internal/server/handler_me_cc_link_test.go#TestCCLink_GuestTicketNeedsGuestSubmission) (test: backend/internal/server/handler_me_cc_link_test.go#TestCCLink_SwitchOffIs403WithWords) (test: backend/internal/server/handler_me_cc_link_test.go#TestCCLink_StaffCallerIs404)
22. The guest-token routes decide by principal, position and the ticket's kind: the guest's own link needs `guest_submission_enabled` (Guest submission); a copy's link follows `ccLinkMayReach`; the copy-list routes on a guest link also need the copy switch; an upload by a copy's link needs `ticket_cc_attachments_enabled` and the reach, by the guest's own link `guest_attachments_enabled` and Guest submission. (src: backend/internal/server/handler_guest_position.go#guestLinkMayReach) (src: backend/internal/server/handler_guest_position.go#guestCCsMayReach) (src: backend/internal/server/handler_guest_position.go#guestUploadsMayReach) (test: backend/internal/server/handler_guest_cc_link_test.go#TestGuestPosition_EverySiteByPrincipal)
23. In Off a requester cannot copy: `POST /api/v1/tickets/{id}/ccs` and `POST /api/v1/tickets` with `cc` answer `403 forbidden` in the same words as for a switch that is off ("copy recipients are turned off on this help desk"), whatever the address, so the answer says nothing of accounts. Staff are not affected by the position. With the copy switch off every caller of the add is refused. (src: backend/internal/server/handler_ccs.go#requesterCopiesOff) (src: backend/internal/server/handler_ccs.go#Server.handleAddCCs) (src: backend/internal/server/handler_tickets.go#Server.handleCreateTicket) (spec: DESIGN.md, section "Ticket CC recipients") (test: backend/internal/server/handler_ccs_routes_test.go#TestCCRoutes_OffClosesCopiesToRequestersOnly) (test: backend/internal/server/handler_ccs_routes_test.go#TestCCRoutes_OffIs403WithWords)
24. An address with no account may be copied only where a copy's link reaches the ticket: `ccLinkMayReach` answers the add's `EmailOnlyOK`. A requester gets the neutral `422 cc_address_unavailable`; staff get `422 cc_needs_account`. (src: backend/internal/server/handler_ccs.go#Server.ccDeps) (src: backend/internal/domain/ticket/cc_service.go#Service.planCopies) (src: backend/internal/server/handler_ccs.go#ccAnswerErr)
25. The copy list and the removal read the copy switch and never the position. A caller who is not staff needs the switch on (the list also lets a copy through), and staff list and remove in every setting, so an administrator can clear the rows a switch has hidden. An unreadable switch is `500`, never the "turned off" words. (src: backend/internal/server/handler_ccs.go#Server.handleListCCs) (src: backend/internal/server/handler_ccs.go#Server.handleRemoveCC) (test: backend/internal/server/handler_ccs_faults_test.go#TestCCRoutes_AnUnreadableSwitchIs500NotTurnedOff)

### What a copy sees and does at each reach

26. At `CopyReachNone` (the copy switch off, or the position Off) a signed-in copy and a copy's link reach no ticket. The reporter, staff in scope, administrators and staff and requesters in their other roles are unchanged. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/admin/service.go#CopyReachOf) (test: backend/internal/server/cc_position_access_test.go#TestCCAccess_SignedInCopyFollowsThePosition)
27. At `CopyReachAccountTickets` (Copy recipients only) a copy reaches the tickets of accounts and not a guest's ticket. A copy row on a guest's ticket stays, is not mailed, reads nothing and is not listed. (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (test: backend/internal/domain/ticket/access_test.go#TestAccess_CopyFollowsReach) (test: backend/internal/database/ticketstore_relation_test.go#TestList_RelationCCFollowsReach)
28. At `CopyReachAll` (Guest submission) a copy reaches every ticket, a guest's included. (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (test: backend/internal/domain/ticket/access_test.go#TestAccess_CopyFollowsReach)
29. Once a signed-in copy reaches a ticket it is read as a requester with the copy row attached and no staff scope (`AsCopy`), with the requester's catalogue levels (`CopyViewer`), at the tier of its row: read (public replies only), reply (reply and attach) or reply with notes (a staff or administrator account with a staff grant, which also reads the internal notes). (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy) (src: backend/internal/domain/ticket/visibility.go#Service.CopyViewer) (src: backend/internal/domain/ticket/cc.go#EffectiveCCAccess) (test: backend/internal/domain/ticket/access_test.go#TestAsCopy_IsRequesterShaped) (test: backend/internal/domain/ticket/access_test.go#TestCopyViewer_CarriesTheRequesterLevels)

| Surface | `CopyReachNone` | `CopyReachAccountTickets` | `CopyReachAll` |
|---|---|---|---|
| signed-in copy: ticket, replies, copy list, reply, upload | `404` on every ticket | open on an account's ticket, `404` on a guest's | open on every ticket |
| `relation=cc` or `all` list of a requester | the caller's own tickets only | the copied account tickets, plus own for `all` | the copied tickets of both kinds, plus own for `all` |
| mail to a copy (linked or email-only) | none | account tickets only | every ticket |
| `POST /me/cc-link` | `404` (`403` when the switch is off) | account tickets only; `404` otherwise | every ticket |
| copy's link on `/guest/*` routes | `404` | account tickets only | every ticket |
| requester's add of a copy, or a create with `cc` | refused `403` in the position Off; every caller refused when the switch is off | allowed | allowed |
| add of an address with no account | switch off: refused `403` for everyone; position Off: staff get `422 cc_needs_account`, a requester is refused `403` | account tickets only (a requester gets `422 cc_address_unavailable` elsewhere, staff `422 cc_needs_account`) | allowed |

Caption: the three reaches and each surface that reads them. (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/server/handler_guest_position.go#ccLinkMayReach)

### Parity profiles

30. The parity matrix runs five copy profiles. `cc_on` sets the copy switch, guest submission and both upload switches (reach `All`). `cc_guest_only` sets the copy switch and `guest_cc_enabled` (reach `AccountTickets`). `cc_uploads_off` is `cc_on` without the copy upload switch. `cc_scope_on` sets the copy switch, `guest_cc_enabled` and `ticket_scope_enforced`, so staff outside their scope are copies on an account's ticket. `cc_off_position` sets only the copy switch: the guest position is Off, reach `None`, and it is the only profile in that state. (src: backend/internal/domain/capability/routes.go#Profiles) (test: backend/internal/domain/capability/gates_test.go#TestProfiles_CopyProfilesOpenTheirSwitches)
31. In `cc_off_position` the copy persona's gate `ticket_cc_enabled` is open, and the guest gates `guest_cc_enabled` and `guest_submission_enabled` are closed. (src: backend/internal/domain/capability/routes.go#Profiles) (test: backend/internal/domain/capability/gates_test.go#TestProfiles_CopyProfilesOpenTheirSwitches)
32. The matrix records one known disagreement in the Off profile: `POST /api/v1/me/cc-link` for the copy persona. The cell is open for the CC column, and the route answers the generic `404` because a copy reaches nothing there; the judge reads the 404 as a request the route does not accept. (src: backend/internal/server/parity_leakguard_test.go#parityKnownDisagreements) (spec: DESIGN.md, section "Ticket CC recipients")
33. `captest.Profiles` holds 22 profiles: fifteen settings profiles, the five copy profiles, `connections_on` and `signup_on`. (src: backend/internal/domain/capability/routes.go#Profiles) (test: backend/internal/domain/capability/gates_test.go#TestProfiles_CopyProfilesOpenTheirSwitches)

### The requester's reply budget (#558) and the budgets a copy is charged

34. A ticket's signed-in requester has an hourly reply budget of its own: the limiter `requester-reply`, keyed by the ticket id, 20 replies an hour. It is charged in the reply door (`Server.AddReply`), so REST `POST /api/v1/tickets/{id}/replies` and MCP `add_reply` share one budget, whichever credential signed the requester in. (src: backend/internal/server/server.go#Server.requesterReplyLimiter) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (spec: DESIGN.md, section "Rate limits (#621)") (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_IsBudgetedPerTicket) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestMCPAddReply_RequesterSharesTheRESTBudget)
35. The 21st reply in an hour on one ticket is `429 rate_limited` with `Retry-After` (the time left in the window) and stores nothing; MCP reads the words "too many attempts; please wait and try again". The refused attempt is counted too, so the row reads 21. Another ticket has its own budget. (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_IsBudgetedPerTicket) (test: backend/internal/server/requester_reply_refusal_test.go#TestRequesterReply_TheRefusalCarriesWordsForMCP)
36. The charge comes after the checks that waiting cannot put right: the reply shape (`ShapeReply`), the body rules (`CheckReplyText`) and the identity check. A blank body, an oversize body, a NUL byte or an internal note by a requester spends nothing. (src: backend/internal/server/doors.go#Server.AddReply) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_RefusedIsNotCharged)
37. The charge applies to a caller who is not staff and not a copy (`!v.IsStaff() && v.CC == nil`). Staff and administrators are never charged it, on a requester's ticket or on one they filed. A signed-in copy is charged its copy row's budget, `cc-reply:<copy row id>`, 20 an hour, shared with the copy's link replies, and nothing on `requester-reply`. A guest's own link keeps `guest-reply:<ticket id>`, 20 an hour. (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/cc_mail.go#ccReplyPerHour) (src: backend/internal/server/cc_mail.go#guestReplyPerHour) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_StaffAreNotCharged) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_ACopyIsChargedItsRowOnly) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_GuestLinkIsUnaffected) (test: backend/internal/server/handler_guest_cc_budget_test.go#TestCopyBudget_TheSignedInAndLinkRepliesShareOneBudget)
38. A copy row's mail is limited to 10 an hour for a change a copy made (`cc-mail`) and a separate 10 an hour for every other change (`cc-mail-staff`), charged once per queued row at send time; a mail over its budget is settled unsent and the change stays stored. (src: backend/internal/server/cc_mail.go#ccMailPerHour) (src: backend/internal/server/cc_mail.go#ccStaffMailPerHour) (src: backend/internal/server/cc_mail.go#Server.PrepareCCMail) (test: backend/internal/server/handler_guest_cc_budget_test.go#TestCopyBudget_EachReceivingCopyIsMailedTenTimes) (test: backend/internal/server/handler_guest_cc_budget_test.go#TestCopyBudget_ACopysRepliesDoNotSpendTheStaffMailBudget)
39. A reply replayed by an Idempotency-Key is looked up before the copy row's and the requester's hourly charges, so a replay spends none of them. See [[idempotency-key]]. (src: backend/internal/server/doors.go#Server.AddReply) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplaySpendsNoCopyReplyUnit)
    > [!question] No test pins that a requester's replay spends no `requester-reply` unit. The order in `Server.AddReply` puts the lookup first, and the copy-row twin is pinned.

## Edge cases

1. Under `CopyReachNone` the reporter of a ticket still opens it as the requester: reach does not touch the reporter. (test: backend/internal/domain/ticket/access_test.go#TestAccess_CopyFollowsReach)
2. A staff member copied outside their scope reaches the ticket as a copy only where the reach admits it, and is told "not found" over MCP `get_ticket` otherwise. (test: backend/internal/server/cc_position_access_test.go#TestCCAccess_MCPGetTicketFollowsThePosition)
3. In Copy recipients only a copy of a guest's ticket gets the generic `404` from `POST /me/cc-link`, byte for byte as for an unknown link. (test: backend/internal/server/handler_me_cc_link_test.go#TestCCLink_GuestTicketNeedsGuestSubmission)
4. `relation=all` under Copy recipients only keeps the caller's own tickets and the copied account tickets, and drops the copied guest ticket. (test: backend/internal/database/ticketstore_relation_test.go#TestList_RelationCCFollowsReach)
5. With reach none, `relation=cc` answers the caller's own tickets, not an empty list and not an error. (test: backend/internal/database/ticketstore_relation_test.go#TestList_RelationCCFollowsReach)
6. In Off an address with an account and one without get the same refusal bytes from a requester's add. (test: backend/internal/server/handler_ccs_routes_test.go#TestCCRoutes_OffClosesCopiesToRequestersOnly)
7. In Off the copy rows are kept: lowering the reach and raising it again restores a copy's access with no other change. (test: backend/internal/server/cc_position_access_test.go#TestCCAccess_SignedInCopyFollowsThePosition)
8. The 21st requester reply on one ticket is refused and counted: the stored row reads 21. (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_IsBudgetedPerTicket)

## Flows

```mermaid
flowchart TD
    A[ticket_cc_enabled] --> C{CopyReachOf}
    B[guest_submission_enabled, guest_cc_enabled] --> P[PositionOf]
    P --> C
    C -->|switch off or position Off| N[CopyReachNone]
    C -->|Copy recipients only| T[CopyReachAccountTickets]
    C -->|Guest submission| L[CopyReachAll]
    N --> V[viewer.CopyReach]
    T --> V
    L --> V
    V --> X1[Service.Access]
    V --> X2[Filter.Copies and ListCopiedTicketIDs]
    V --> X3[ccLinkMayReach: mail, resend, me/cc-link, guest routes, add]
```

Caption: where the copy switch and the guest position become `CopyReach` and which code reads it. (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/server/handler_guest_position.go#ccLinkMayReach) (src: backend/internal/domain/ticket/visibility.go#Service.Access)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Reads the reach |
|---|---|---|---|
| GET | `/api/v1/tickets/{id}`, `/replies`, `/ccs` | `getTicket`, `listReplies`, `listTicketCCs` | through `Service.Access` for a signed-in copy |
| POST | `/api/v1/tickets/{id}/replies` | `addReply` | the copy's access, then the reply budgets (rules 34 to 37) |
| GET | `/api/v1/tickets` (`relation`) | `listTickets` | `Filter.Copies` for a requester |
| POST | `/api/v1/me/cc-link` | `meCCLink` | `ccLinkMayReach` (rule 21) |
| POST | `/api/v1/tickets/{id}/ccs` and `POST /api/v1/tickets` with `cc` | `addTicketCCs`, `createTicket` | `requesterCopiesOff` and `EmailOnlyOK` (rules 23, 24) |

The `/api/v1/guest/*` routes read it through the guest gates of rule 22. Who may call each route, by capability row and cell, is in [[capability-table]]. (src: docs/api/openapi.yaml#listTickets) (src: docs/api/openapi.yaml#addReply)

### MCP tools

| Tool | REST twin | Reads the reach |
|---|---|---|
| `get_ticket`, `list_attachments` | `GET /api/v1/tickets/{id}` | the ticket lookup (`resolveTicket`) uses `Access` |
| `list_tickets` | `GET /api/v1/tickets` | the same list door as REST (`ListTickets`) |
| `add_reply` | `POST /api/v1/tickets/{id}/replies` | the reply door and its budgets |

(src: backend/internal/mcp/server.go#Server.resolveTicket)

### UI

- Admin settings, Guest access: `frontend/src/pages/admin/settings/GuestPositionGroup.tsx` (the three radios) with `frontend/src/pages/admin/settings/guestPosition.ts` (read and write of the pair).
- Ticket list picker: `frontend/src/pages/TicketListPage.tsx` shows "My requests" and "Copied to me" for a requester only where `mayAddCopies(site, false)` holds. `frontend/src/lib/copyPosition.ts` also hides the copy field on the new-ticket form for a requester in Off.

(src: frontend/src/lib/copyPosition.ts#mayAddCopies) (src: frontend/src/pages/admin/settings/GuestPositionGroup.tsx#GuestPositionGroup)

## Configuration

| Setting | Default | Effect here |
|---|---|---|
| `ticket_cc_enabled` | off (no row) | off gives `CopyReachNone` for every copy. See [[settings-keys#ticket_cc_enabled]] |
| `guest_submission_enabled` | off | on gives Guest submission and `CopyReachAll` (with the copy switch on). See [[settings-keys#guest_submission_enabled]] |
| `guest_cc_enabled` | off (no row) | on with submission off gives Copy recipients only and `CopyReachAccountTickets`. See [[settings-keys#guest_cc_enabled]] |

There is no environment variable. What an existing install sees: an install upgraded from 1.2 has neither copy key, so it starts at `CopyReachNone` and no copy reaches anything until an administrator turns the switch on; a stored value is always kept. (src: backend/internal/domain/admin/settings.go#KeyTicketCCEnabled) (spec: DESIGN.md, section "Ticket CC recipients")

## Events and audit

A change of reach writes nothing and raises no event: it changes what the next request computes. The copy audit entries (`cc_added`, `cc_removed`, `cc_access_changed`, `cc_linked`) are in [[copy-recipients]]. A settings change is audited by the settings route ([[audit]]).

## Security notes

- A copy that does not reach a ticket is told "not found", the same as for a ticket that does not exist, so the reach cannot be used to probe tracking numbers. (src: backend/internal/domain/ticket/visibility.go#Service.Access)
- In Off a requester's add is refused in the words of the copy switch being off, and staff's is not, so a requester learns nothing about accounts from the refusal. (src: backend/internal/server/handler_ccs.go#requesterCopiesOff)
- A fault reading the switches is never read as "off": the viewer is not built, the copy routes, `/me/cc-link` and create with `cc` answer `500`. (src: backend/internal/middleware/viewer.go#BuildViewer) (test: backend/internal/server/handler_ccs_faults_test.go#TestCCRoutes_AnUnreadableSwitchIs500NotTurnedOff)
- A copy's reply is charged to its own row's budget and a requester's to the ticket's, so neither a copy nor a requester can use a reply loop to mail the other side without a bound. (src: backend/internal/server/doors.go#Server.AddReply)

## Tests that pin it

- `backend/internal/domain/viewer/viewer_test.go#TestCopyReach_Reaches` and `#TestCopyReach_ZeroValueReachesNothing`: the value and its zero.
- `backend/internal/domain/admin/guest_switches_test.go#TestCopyReachOf` and `#TestSnapshot_CopyReach`: the derivation.
- `backend/internal/domain/ticket/access_test.go#TestAccess_CopyFollowsReach`: access at every reach, tier and ticket kind.
- `backend/internal/server/cc_position_access_test.go`: the signed-in copy over REST and MCP in every setting.
- `backend/internal/domain/ticket/relation_test.go` and `backend/internal/database/ticketstore_relation_test.go`: the list.
- `backend/internal/server/cc_mail_prep_test.go`, `backend/internal/domain/ticket/cc_mail_test.go`: the mail.
- `backend/internal/server/handler_me_cc_link_test.go`, `backend/internal/server/handler_guest_cc_link_test.go`: the converted link and the guest routes.
- `backend/internal/server/handler_ccs_routes_test.go`: the add and create refusals.
- `backend/internal/server/handler_requester_reply_budget_test.go`: the requester's reply budget.
- `backend/internal/domain/capability/captest/gates_test.go#TestProfiles_CopyProfilesOpenTheirSwitches`: the five copy profiles.
- `frontend/src/lib/copyPosition.test.ts`, `frontend/src/pages/admin/settings/guestPosition.test.ts`, `frontend/src/pages/admin/settings/GuestPositionGroup.test.tsx`: the picker and the radio group.

## Rebuild checklist

- [ ] C1 the tables read ([[data-tickets#ticket_ccs]]); no table added
- [ ] C2 the routes that read the reach, in the Interfaces table
- [ ] C3 MCP twins: `get_ticket`, `list_tickets`, `add_reply`
- [ ] C4 the three settings linked; no environment variable
- [ ] C5 rules 1 to 39 and the edge cases numbered and cited
- [ ] C6 no event and no audit action of its own
- [ ] C7 the radio group, the list picker and the new-ticket copy field
- [ ] C8 the tests above pass
- [ ] C9 related decisions: [[adr-0013-viewer-layer]], [[adr-0014-fail-closed-defaults]]
- [ ] C10 the questions under rules 20 and 39 are open
- [ ] C11 every fact a rebuilder needs is stated here
- [ ] `CopyReachOf` and `PositionOf` give the table of rules 3 and 4, and the viewer is built with the reach on every request
- [ ] A copy that does not reach a ticket is answered `404` on every door, and its rows are kept
- [ ] `requester-reply` is 20 an hour per ticket, charged after the shape, body and identity checks, for a caller who is neither staff nor a copy

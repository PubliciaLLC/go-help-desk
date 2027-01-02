---
title: "ADR-0013: One rule per question, decided in the domain by who is asking"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/viewer/viewer.go
  - backend/internal/middleware/viewer.go
  - backend/internal/server/viewer.go
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/domain/ticket/create_rules.go
  - backend/internal/domain/ticket/reply_rules.go
  - backend/internal/server/doors.go
  - backend/internal/mcp/server.go
design_sections:
  - "One rule per question: the viewer layer (1.3.0)"
migrations: []
openapi_tags: []
aliases: [ADR-0013, viewer layer]
---
# ADR-0013: One rule per question, decided in the domain by who is asking

- **Decision status:** Proposed
- **Date:** 2026-11-29 (the viewer type first appears in source in commit 00e61550, "feat(viewer): viewer and capability domain types, CanView(t, v), settings snapshot (H3-H5 WP-A1)"; the date the decision was taken is not recorded)
- **Decided by:** the owner, as the specification states the principle: "**The principle** (owner, 1.3.0)". (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

## Context

Before 1.3.0, ticket visibility already had one rule: `CanViewTicket` and `TicketVisibility`, called by REST and by MCP alike. Five API audits of the 1.3.0 betas found every other question answered in more than one place: the catalogue, field definitions and values, links, replies, attachments, the staff list, status counts, identifier spelling, the requester's create and reply rules, and the queue refusals. Each finding was a rule written in a REST handler (which MCP never passes through), in the browser, or nowhere. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

The owner's principle is that an API key, an OAuth client or token, an MCP call or a script acting for a person never sees or does more than that person's own web session could. A scope may narrow a credential below its owner. Nothing widens it. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

See also [[copy-reach]] for what a copy recipient sees at each copy reach.

## Decision

Each request has one `viewer.Viewer` value. It records who is asking: the kind of caller, the account, the guest ticket a guest token opens (and the copy row, when the token is a copy recipient's own link), the catalogue levels, the staff scope, the door the request came through, the credential, the copy party when the request reaches its ticket as a copy recipient, how far a copy row reaches (`CopyReach`, worked out from `ticket_cc_enabled` and the guest position) and the copy attachments switch, both as they were when the viewer was built. (src: backend/internal/domain/viewer/viewer.go#Viewer)

1. **Built once per request.** The server builds the viewer in `buildViewer` from the actor the auth layers attached. A nil actor is the zero value, which is Anonymous. (src: backend/internal/server/viewer.go#Server.buildViewer) On the public catalogue the same nil actor is the guest form instead of Anonymous, so the catalogue's type and item pickers still work for a guest. (src: backend/internal/server/viewer.go#Server.buildCatalogueViewer) The middleware `BuildViewer` runs the builder on the route groups whose handlers decide, and stores the result on the request. (src: backend/internal/middleware/viewer.go#BuildViewer) The specification lists the groups that do not build one: `/health`, `/site`, sign-in, `/tags` and `/staff`. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
2. **Kind comes from the role.** `KindOfRole` maps `admin` to Admin and `staff` to Staff. Any other role, including a role the code does not recognise, is a Requester. So is any session that has not finished MFA or still owes a password change. (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
3. **Passed explicitly to the rules.** Every domain function that decides what to show or accept takes the viewer, or the part of it the question needs. Examples: `ticket.CanView` decides ticket visibility (src: backend/internal/domain/ticket/visibility.go#CanView); `ShapeCreate` decides what a create may set (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate); `ShapeReply` decides what a reply may set (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply). The specification's table lists the rest.
4. **One door for REST and MCP.** REST and MCP call the same five shared methods: `Server.CreateTicket`, `AddReply`, `CreateFollowUp`, `ListTickets` and `TicketView`. (src: backend/internal/server/doors.go#Server.CreateTicket) The specification names the other four. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)") Outside tests the five have ten callers at 075d1109: five in the REST handlers of `backend/internal/server/handler_tickets.go` and five in `backend/internal/mcp/server.go`, which reaches them through its `doors` field. A copy recipient's own-link routes are not among them: they go through `handleGuestAddReply` and the ticket service's copy methods. The guest routes do not call them. `GuestAuth` builds the guest viewer, and the guest create handler builds its own `ticket.CreateInput` and calls the ticket service's `Create` itself. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/middleware/guestauth.go#GuestAuth)
5. **Another person's viewer.** The three checks that ask whether someone other than the caller may see a ticket build a viewer with `viewerForUser`: adding a follower (`handler_followers.go`), the out-of-scope test of a copy add (`handler_ccs.go`) and the send-time check that a follower may still see the ticket (`ticket_scope.go`). It takes the kind from the stored role and the scope from the same loader. It has no credential. (src: backend/internal/server/viewer.go#Server.viewerForUser)
6. **The door is recorded.** The REST viewer carries `web`, or `api` for a machine credential. (src: backend/internal/server/viewer.go#Server.buildViewer) A guest-token request carries `guest`. (src: backend/internal/middleware/guestauth.go#GuestAuth) So does a caller with no credential on the public catalogue. (src: backend/internal/server/viewer.go#Server.buildCatalogueViewer) The MCP handler sets `mcp`, whatever the credential. (src: backend/internal/mcp/server.go#requestActor)
7. **Authorisation before validation.** A door asks whether the caller may do the thing at all before it checks the input. A ticket, reply, link or custom-field handler refuses only input it cannot parse; every other refusal comes from the service. The handlers for uploads, the guest form and administration are outside this rule. The test that enforces it reads two files, `handler_tickets.go` and `handler_custom_fields.go`. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)") (test: backend/internal/server/handler_sweep_static_test.go#TestHandlers_RefuseOnlyMalformedInput)
8. **Refuse or warn, never drop, for a signed-in caller.** A value a requester may not set is refused, or the request goes ahead without it and the answer carries a `warnings` entry with reason `not_offered`. A `priority` other than `medium` is dropped and the ticket is filed at `medium`; a `type_id` or `item_id` for a level not shown to the requester is left off. Each is said in a warning. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) A requester's `notify_customer: false` on a reply is sent as `true`, with a warning. (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) Staff may set all of these, so they get no warning. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
9. **The guest form is the recorded exception.** On `POST /guest/tickets` a guest's `priority` is accepted and ignored: the ticket is filed at `medium`. A `type_id` or `item_id` for a level not shown to guests is ignored too, even a malformed one. Neither case gives a warning: a successful answer holds only the tracking number, with one exception. When a guest sends `custom_fields` values and they cannot be saved (the save after the ticket is created fails), the `201` is `{tracking_number, custom_fields_saved: false, notice}` instead, and the notice tells the guest to check email and add the details there. Values the save drops on its own check are not reported. Neither `priority`, `type_id` nor `item_id` gets a warning in either answer. DESIGN keeps this on purpose: the form is the application's own, a guest is never warned, and a form left open while a setting is switched off must still file. Once a level is shown to guests, its id is parsed and checked, and a bad one is a `400`. (src: backend/internal/server/handler_guest.go#guestPick) (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/handler_guest.go#guestValuesNotSaved) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_GuestOn_StillCannotSetPriority) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_GuestOff_TypeAndItemAreIgnored) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

10. **A copy recipient is a requester with a copy row (1.3.0).** A signed-in person who is not the reporter and is not staff in scope for a ticket, but holds a live copy row on it while a copy reaches that ticket, reaches the ticket as the copy persona. A copy reaches nothing while `ticket_cc_enabled` is off or the guest position is Off; with the position Copy recipients only it reaches tickets of accounts; with Guest submission it also reaches a ticket filed by a guest (`viewer.CopyReach`, built by `admin.CopyReachOf`). `Service.Access` decides this in one place: the first rule that holds wins, which is `CanView` (administrator, staff in scope, the reporter), then a live copy row for a requester or staff viewer when `CopyReach.Reaches` the ticket, then out of reach, answered as not found. The copy row is read only after `CanView` has said no, so the reporter and staff in scope pay no extra read. `Access.AsCopy` and `Service.CopyViewer` then reshape the viewer: its kind becomes Requester, its staff scope is cleared, the `CC` party (row id and tier) is attached and its catalogue levels are the requester's, so every requester rule applies to a copy at once and none is written again. The viewer's identity, credential and door are unchanged. The tiers are `read`, `reply` and `reply_notes`, ordered; the reply door refuses a read-only copy and refuses an internal note from any copy, and `ShapeCreate` refuses copies at creation to a machine credential and `cc_can_reply` to anyone but staff. REST reaches this through `requireTicketAccess` and the doors, MCP through `resolveTicket`, which now returns the viewer the ticket is reached by and every tool reads that one. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/viewer/viewer.go#CopyReach) (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy) (src: backend/internal/domain/ticket/visibility.go#Service.CopyViewer) (src: backend/internal/domain/viewer/viewer.go#CCParty) (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/mcp/server.go#Server.resolveTicket) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

11. **An Idempotency-Key is looked up in the door (1.3.0).** A ticket create or a reply may carry a key: the `Idempotency-Key` header on REST (1 to 128 visible ASCII characters, sent once; anything else is `400 invalid_idempotency_key`, answered before the body is read) or the `idempotency_key` argument of the MCP tools `create_ticket` and `add_reply`. The surface hashes the request it decoded (not the key) into a `RequestKey` with the door's scope (`tickets.create`, `tickets.reply`, `mcp.create_ticket`, `mcp.add_reply`), so REST and MCP never share a key. The door acts only for a caller with an account. It looks the key up after `ShapeCreate` or `ShapeReply`, only for a viewer with an account id, and before anything that spends a budget (the create door reads no setting before it; the reply door reads a copy recipient's catalogue levels in `CopyViewer` first); the create door refuses a caller with no user identity first, while the reply door looks the key up before it checks the identity (`ActorOf`). A key already used for the same request replays: the ticket or reply the first request made is read again, shaped for the viewer now, with no warnings, nothing written, audited, announced or mailed, and no budget spent. The caller must still be able to open the ticket, or the replay is not found. REST marks a replay with the response header `Idempotent-Replayed: true`, and MCP adds `replayed: true` to the result. A key used for a different request is `422 idempotency_key_reused`. A key that is new is claimed in the change's own transaction (ADR-0003), and a claim that finds the key taken by a request still running reads the row again to replay or to refuse. Keys are kept at least 24 hours. (src: backend/internal/server/doors.go#Server.lookupKey) (src: backend/internal/server/doors.go#Server.replayCreate) (src: backend/internal/server/doors.go#Server.replayReply) (src: backend/internal/server/doors.go#readIdempotencyKey) (src: backend/internal/server/doors.go#idempotentReplayedHeader) (src: backend/internal/mcp/server.go#idempotencyKeyArg) (src: backend/internal/mcp/server.go#replayedAnswer) (src: backend/internal/domain/ticket/idempotency.go#NewRequestKey) (test: backend/internal/domain/ticket/idempotency_test.go#TestAddReplyClaimed_TheClaimCommitsWithTheReply)
12. **A requester's own reply is budgeted per ticket (#558).** In the reply door, after the shape, the body rules and the identity check, a reply by the ticket's requester (not staff, not a copy) spends one of 20 an hour for that ticket (`requester-reply`, ADR-0011), so REST and MCP share the budget. A reply refused by the shape, body or identity checks spends nothing; a reply the service refuses after the charge (a Closed ticket, 409 `ticket_closed`, or one past the reopen window) is not stored but keeps its unit. Staff and copies are not charged it. (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestMCPAddReply_RequesterSharesTheRESTBudget)

**Since then (#730).** Over MCP, `add_reply` asks the capability table whether the caller may post an internal note before it parses the format and before it looks the ticket up. A requester therefore gets the same refusal for any ticket id, and the answer names no ticket. The reply door asks again, so the rule is still applied in one place. REST keeps its order: `requireTicketAccess` looks the ticket up first, so a requester who asks for an internal note on a ticket that is not theirs gets `404`. The two surfaces differ in the class of that refusal, which the parity matrix declares (see [[adr-0016-parity-matrix-contract]]). Who is refused is the same on both. (src: backend/internal/mcp/server.go#Server.handleAddReply) (test: backend/internal/server/parity_twins_test.go#TestParityTwins_ToolAndRESTTwinAgree)

## Consequences

- A new surface gets the same answers by calling the same functions. A rule that changes changes in one place.
- A handler that shapes a response by itself is a defect under this decision. A test reads the handler source for refusals outside a short allow-list. (test: backend/internal/server/handler_sweep_static_test.go#TestHandlers_RefuseOnlyMalformedInput)
- Every viewer built for a caller with an actor, the guest-token viewer built by `GuestAuth` (through `guestLevels`) and the guest catalogue viewer, reads eight settings in one statement before the handler runs: the guest submission switch, `guests_show_types`, `guests_show_items`, `users_show_items`, the staff scope switch and the three copy switches (`guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_attachments_enabled`). (src: backend/internal/server/viewer.go#viewerSettings) (src: backend/internal/server/viewer.go#Server.guestLevels) A staff viewer also reads the staff member's groups when scope enforcement is on. A failed read stops the request. An anonymous request gets the zero viewer and reads none of them. (src: backend/internal/server/viewer.go#Server.finish) That is covered in [[adr-0014-fail-closed-defaults]].
- A viewer literal, or a `WithViewer` call, outside the builders fails a test. No code can make itself an administrator by writing a `viewer.Viewer` value. (test: backend/internal/server/viewer_wiring_test.go#TestViewer_NoLiteralOutsideTheBuilder)
- The viewer is an argument, not an interface. The decision in [[adr-0001-concrete-service-pointers]] is unaffected.

## Alternatives rejected

- **Rules in REST handlers.** MCP never passes through a handler, so a rule there is not applied to MCP. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
- **Dropping a value without a word.** An agent then reports success for an item that was never set. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
- **Validating before authorising.** A requester sending a field id would be told "400, not a field on this ticket" for one id and "403" for another, which tells them which fields the ticket has. (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

## Code that enforces it

- The viewer value and its kinds: (src: backend/internal/domain/viewer/viewer.go#Viewer), (src: backend/internal/domain/viewer/viewer.go#KindOfRole).
- The builder and the middleware that places the result: (src: backend/internal/server/viewer.go#Server.buildViewer), (src: backend/internal/middleware/viewer.go#BuildViewer).
- The rules that read the viewer: (src: backend/internal/domain/ticket/visibility.go#CanView), (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate), (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply).
- The shared doors that REST and MCP both call: (src: backend/internal/server/doors.go#Server.CreateTicket).

## Tests that pin it

- `backend/internal/server/viewer_test.go#TestBuildViewer_CredentialViaAndScopes`: the viewer's door, credential, credential id, machine flag, scopes and account for a session, an API key and an OAuth client. It does not assert the kind.
- `backend/internal/server/viewer_test.go#TestBuildViewer_LevelsAreTheCataloguePolicy`: the kind built for a nil actor, a requester, staff, an admin, an unknown role, a half-signed-in admin and a staff member who owes a password change.
- `backend/internal/domain/viewer/viewer_test.go#TestKindOfRole`: the kind for each role and for a session not fully signed in.
- `backend/internal/server/viewer_wiring_test.go#TestViewer_NoLiteralOutsideTheBuilder`: no viewer literal and no `WithViewer` call outside the builders.
- `backend/internal/server/handler_sweep_static_test.go#TestHandlers_RefuseOnlyMalformedInput`: a handler refuses only malformed input, apart from a short allow-list.

## Do not "fix"

Do not move a rule back into a handler, a tool or the browser because it is quicker there. Do not build a `viewer.Viewer` literal outside the builders, including in a test helper that ships. Do not validate a request before the caller's authority is checked. Do not drop a signed-in caller's value silently. Do not add a warning or a refusal for the guest form's ignored `priority`, `type_id` and `item_id` (rule 9): that silence is deliberate.

## What would reverse it

A decision that lets each surface answer "who is asking" for itself would reverse it. So would a second permission set for one surface, such as MCP-only rules. Either needs a new ADR that supersedes this one, and the five tests above would have to change with it.

## Sources

- (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
- (spec: DESIGN.md, section "API hardening (1.3.0): request policy and credential lifecycle")
- (src: backend/internal/domain/viewer/viewer.go#Viewer)
- (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
- (src: backend/internal/middleware/viewer.go#BuildViewer)
- (src: backend/internal/middleware/guestauth.go#GuestAuth)
- (src: backend/internal/server/viewer.go#Server.buildViewer)
- (src: backend/internal/server/viewer.go#Server.buildCatalogueViewer)
- (src: backend/internal/server/viewer.go#Server.viewerForUser)
- (src: backend/internal/domain/ticket/visibility.go#CanView)
- (src: backend/internal/mcp/server.go#requestActor)
- (test: backend/internal/server/viewer_test.go#TestBuildViewer_CredentialViaAndScopes)
- (test: backend/internal/server/viewer_wiring_test.go#TestViewer_NoLiteralOutsideTheBuilder)
- (test: backend/internal/server/handler_sweep_static_test.go#TestHandlers_RefuseOnlyMalformedInput)

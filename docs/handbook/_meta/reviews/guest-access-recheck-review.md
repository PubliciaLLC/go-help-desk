---
title: "Review: guest-access (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: guest-access (recheck)

Second-pass accuracy review of [[guest-access]] at the pinned commit, after the note failed its first review ([[guest-access-review]]). Reviewer: Fable. Zero-tolerance note (token handling). Each first-round finding was checked in the code, not in the first review. No database-backed Go test was run (another agent uses the shared database); every check below is a read of the code, the SQL, the migration or DESIGN.md.

## Verdict

**PASS.** All four wrong claims and all seven imprecise claims of the first round are fixed, and each fix is true in the code. 22 new claims checked: 0 wrong, 0 imprecise, 0 unverifiable. Three small gaps remain and are listed; none makes a rule false.

## First-round findings

| # | First-round finding | Fixed | Is the fix true | Evidence |
|---|---|---|---|---|
| W1 | Rule 51: an archived type answers `400` | yes | TRUE | The rule now says only an archived category is `400`, and a type or item archived since is dropped. `Server.followUpKeep` in `handler_tickets.go`: a type that is not active, or cannot be read, returns `catalogue.Levels{}`; an item that is not active sets `keep.Items = false`. `CreateRequesterFollowUpKeeping` copies the type only when `keep.Types`, and the item only when `keep.Items` as well, then runs `requesterClassificationOpen` on what is left |
| W2 | First diagram: the root chain "refuses nothing here" | yes | TRUE | The arrow now names the origin guard (`403`), the session identification and the per-account count (`429` or `500`). `Server.buildRouter` order: origin guard, `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ActorLimit`, `Provenance`. `ActorLimit` skips GET, HEAD, OPTIONS, a missing actor and an actor not fully signed in; it answers `429 rate_limited` or `500 internal_error` |
| W3 | `guest.ts` "sends no session" | yes | TRUE | The bullet now says the instance does not set `withCredentials`, the browser still attaches a same-origin cookie, the server reads it and no guest handler uses the actor. `guest.ts`: `axios.create({ baseURL: '/api/v1/guest' })`. `SessionAuth` skips the cookie only when `hasExplicitCredential` sees `ApiKey ` or `Bearer `. `handler_guest.go` has no `GetActor` call |
| W4 | "The two page tests set `location.hash`" | yes | TRUE | Now three, named. `grep location.hash` over the guest page tests gives `guest-reply-limit.test.tsx`, `guest-ticket-closed.test.tsx` and `guest-ticket-attach.test.tsx`; the only `replaceState` to `/g` is in `GuestTicketViewPage.tsx` |
| I1 | Rule 13: "no actor is set" | yes | TRUE | Now "`GuestAuth` sets no actor (the root chain may already have set one from a session cookie; no guest handler reads it)". `GuestAuth` writes only the ticket id key and the viewer |
| I2 | Rule 46: `Retry-After` only on the hourly refusal | yes | TRUE | The refusal budget's `429` now carries it in the rule. `handleGuestUploadAttachment` sets `Retry-After` from `retryAfterSeconds` on both refusals; that function returns at least 1 |
| I3 | Rule 47: every refund ignores the client hanging up | yes | TRUE | The rule now separates the two. The refunds after `storeUploadedAttachment` use `context.WithoutCancel(ctx)`; the two refusal-unit refunds on the hourly path use `ctx` |
| I4 | Rule 54: "a retry of the same row is not charged again" | yes | TRUE | The rule now states the marker. `Limiter.AllowOnce`: a marker is read first; with none, `Take` counts the attempt and a refused or failed count returns false; the marker is written only after an allowed count, with `onceMarkerWindow = 24 * time.Hour`. The question callout quotes DESIGN exactly (see new claim 9) |
| I5 | Rule 56: `ClientAddr` reads `X-Forwarded-For` | yes | TRUE | The rule now says `ClientAddress` decides once and `ClientAddr` returns that. `ClientAddress` calls `clientFor`, which reads the header only when the connecting address is in the trusted list; `ClientAddr` reads the context value |
| I6 | REST table, upload row lacked `400` | yes | TRUE | The row now lists `400`. `refundable` names `bad_request` and `invalid_filename` as codes the pipeline answers |
| I7 | Security, "One answer" | yes | TRUE | The exception for an archived category (`400`) and a spent address budget (`429`) on the follow-up is now stated. `handleGuestFollowUp`: `ErrValidation` is `400 bad_request`; `allowOrRefuse` on `guest-submit:` answers `429` |
| Gap 1 | Stored counter keys | yes | TRUE | See new claims 12 to 14 |
| Gap 3 | The origin guard on the guest routes | yes | TRUE | See new claim 16 |
| Gap 5 | `guest_attachment_max_mb` refused at save above `attachment_max_mb` | yes | TRUE | See new claim 17 |

## New claims

Weighted to the text the fixer added (claims 1 to 18), then a fresh sample of token and data-model claims.

| # | Claim (note location) | Verdict | Evidence |
|---|---|---|---|
| 1 | An archived item drops only the item (rule 51) | TRUE | `followUpKeep`: `keep.Items = false`, `keep.Types` untouched |
| 2 | An archived type, or a type that cannot be read, drops the type and the item; the follow-up is filed on the category alone and answers `201` (rule 51) | TRUE | `followUpKeep`: `if ty, err := ...GetType(...); err != nil \|\| !ty.Active { return catalogue.Levels{} }`. The cited test has the subtest "the type has been archived since: the category alone, silently" |
| 3 | `ErrNotClosed`, `ErrFollowUpExists` and `ErrForbidden` answer `404`; `ErrValidation` answers `400` with the reason (rule 51) | TRUE | The `switch` in `handleGuestFollowUp`; the service wraps the `open` callback's refusal in `ErrValidation` |
| 4 | The root chain counts a signed-in non-GET and may answer `429` or `500` (first diagram, caption) | TRUE | `ActorLimit`. Note: on a request that carries `Authorization: Guest`, only a session cookie can be identified, because `APIKeyAuth` and `BearerAuth` read the same header; the label's "or key" holds for the root chain in general and for a guest route called with another scheme, which `GuestAuth` then refuses |
| 5 | On the follow-up the handler checks Closed before the setting (caption; rule 50) | TRUE | `handleGuestFollowUp`: `!ok \|\| !s.tickets.IsClosed(t)` is the first statement, `GuestSubmissionEnabled` the second |
| 6 | The refusal budget is 20 per hour per ticket and its `429` carries `Retry-After` in whole seconds (rule 46) | TRUE | `ratelimit.New(s.rateStore, "guest-refusal", guestRefusalsPerHour, time.Hour)`; `retryAfterSeconds` is `max(1, ceil(seconds))` |
| 7 | The hourly unit is given back only for a 4xx with code `too_large`, `bad_request`, `invalid_filename` or `unsupported_type` (rule 47) | TRUE | `refundable` |
| 8 | A retry with no marker is counted, and dropped if the budget is spent; nothing is sent and nothing rotates (rule 54) | TRUE | `AllowOnce` returns false; `PrepareGuestLink` returns `ev, false, nil` before `IssueGuestLink` |
| 9 | DESIGN says such a row "comes back on a later attempt uncharged, at the cost of one extra rotation", and the "Once per queued row" bullet under Rate limits describes the code (question callout under rule 54) | TRUE | `docs/DESIGN.md`, section "Guest Submission (Optional, Off by Default)": the sentence is there word for word. Section "Rate limits (#621)": "An unmarked retry is counted and, if the budget is spent, dropped without sending and without rotating the guest's link" |
| 10 | `ClientAddr` never reads the header itself (rule 56) | TRUE | `ClientAddr` returns the context value, or the transport address when the middleware did not run |
| 11 | A limit of 0 allows everything; a counter that cannot be taken refuses (rule 56) | TRUE | `TakeWithLimit`: `if limit <= 0 { return Taken{Allowed: true}, nil }`; `allowOrRefuse` sends a store error to `handleError` |
| 12 | Stored keys of the three per-address budgets start `auth:` (Budgets) | TRUE | `storeKey` is `l.name + ":" + key`; `loginLimiter` is `ratelimit.New(s.rateStore, "auth", ...)`; the handlers pass `guest-submit:`, `guest-fields:` and `guest-resend:` plus `ClientAddr(r)` |
| 13 | Per-ticket keys are `guest-resend:<ticket id>`, `guest-upload:<ticket id>` and `guest-refusal:<ticket id>`; the marker is `guest-resend:once:<outbox row id>:<ticket id>` (Budgets) | TRUE | The three `ratelimit.New` names; `AllowOnce`: `l.storeKey("once:" + onceID + ":" + key)` with `onceID` the row id from `allowOncePerRow` and `key` the ticket id from `PrepareGuestLink` |
| 14 | The client address is stored as text, not hashed (Budgets) | TRUE | No hash anywhere in `internal/ratelimit` or `ratelimitstore`; the key is concatenated as given |
| 15 | No guest handler uses the actor a session cookie sets (UI; rule 13) | TRUE | No `GetActor` in `handler_guest.go`; the upload passes `ticket.Actor{Role: user.RoleUser}`; the follow-up passes the same |
| 16 | The origin guard runs before the guest token is read, on all seven routes (Security notes) | TRUE | `r.Mount("/guest", s.guestRouter())` is inside the router `buildRouter` wraps with `s.origin.wrap`; the guard's one exemption is `POST /api/v1/auth/saml/acs` |
| 17 | `guest_attachment_max_mb` above `attachment_max_mb`, or below 1, is `400 bad_request` at save (Configuration) | TRUE | `handleUpdateSettings`: `if mb < admin.GuestAttachmentMaxMBMin \|\| mb > overallMB`, where `overallMB` is the body's own `attachment_max_mb` when sent (itself held to 1 to 100), else the stored one. See gap 3 |
| 18 | The three page tests set `location.hash` and none asserts it is cleared (Open questions) | TRUE | The three files; no test spies on `replaceState` for `/g` |
| 19 | `expires_at = now + 30 days`; an open ticket's tokens are deleted first, a Closed ticket's are kept (rules 7, 24) | TRUE | `issueGuestToken`: `if t.StatusID != s.sys.closedID { DeleteGuestTokensForTicket }`, then `CreateGuestToken(..., time.Now().Add(GuestTokenTTL))`; `GuestTokenTTL = 30 * 24 * time.Hour` |
| 20 | `guest_access_tokens`: columns, `token_hash` UNIQUE, `ticket_id` ON DELETE CASCADE, indexes on `ticket_id` and `expires_at` (Data) | TRUE | `000022_guest_access_tokens.up.sql` |
| 21 | The resend match needs the exact tracking number and `lower(guest_email) = lower(<typed>)`; an invalid address matches nothing; a Closed ticket matches (rule 53) | TRUE | `GuestTicketIDFor`; `guest_tokens.sql:54` and the three lines after it; no status condition in the query |
| 22 | `CreateGuestAttachment` locks the row, refuses Closed, counts and caps in one transaction, and writes no audit entry (rule 48; Events and audit) | TRUE | `CreateGuestAttachment`: `refuseRequesterOnClosed` (`GetByIDForUpdate`), `CountGuestAttachments`, `ErrGuestAttachmentLimit`; the audit store argument is `_` |

## Gap list

What a rebuilder would still have to guess. All minor.

1. The resend match passes the address to the query as typed; the result of `ValidateEmail` is discarded. An address typed with unneeded quotes validates and then matches nothing. (First review, gap 6; not added.)
2. `expires_at` is written from the application's clock and judged by the database's `clock_timestamp()`. Rules 7 and 8 each state one half; neither says the two clocks differ. (First review, gap 4.)
3. The save-time bound on `guest_attachment_max_mb` is the instance limit as it will be once the same body is applied: a body that sends both keys is judged against its own `attachment_max_mb`.
4. The first diagram's last line lists `2xx, 404, 409, 413 or 429`; the REST table is the full list (`400`, `415`, `422`, `500` and `503` also occur). A count that cannot be taken on the upload's two budgets is `500`.

## Diagram check

- First diagram: correct. The root-chain arrow and the caption now match `Server.buildRouter`, `originGuard.wrap` and `ActorLimit`. From `guestRouter` down it matches the read, the reply and the upload; the caption states the follow-up's different order.
- Second diagram: correct and unchanged.

## Required fixes

None. Optional: add gaps 1 to 3 as one sentence each (rule 53, rule 7, Configuration).

## What I could not check

- No database-backed test was run. Cited tests were read where a claim rested on them.
- The two screenshots were not compared with the product (image lines under UI are managed by tooling and were left out of the review).
- The linked notes were not reviewed here.

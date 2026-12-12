---
title: "Review: guest-access"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: guest-access

Accuracy review of [[guest-access]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (token handling), so every numbered rule and every edge case was traced to the code, and the diagrams, the interface tables, the configuration, the security notes and the open questions were checked as well. Database-backed tests were read, not run (another agent holds the shared database). Three database-free packages were run and pass: the guest token tests in `backend/internal/domain/ticket`, the `GuestAuth` tests in `backend/internal/middleware`, and `TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404` in `backend/internal/domain/capability`.

## Verdict

**FAIL** (zero tolerance: any wrong claim fails). 110 claims checked: 4 wrong, 7 imprecise, 0 unverifiable.

The token core is sound. Every claim about how a token is made, hashed, looked up, expired, rotated, added on a Closed ticket, swept and carried in the link is true. The wrong claims are at the edges: one follow-up answer, what the root middleware chain does to a guest request, what the guest browser client sends, and one count. The note goes back to its writer for the fixes below; none needs a redesign of the note.

## Wrong claims

| # | Location | Claim | What the code does |
|---|---|---|---|
| W1 | Rule 51 | `ErrValidation` "(an archived category or type)" answers `400` with the reason | Only an archived category does. An archived type is dropped before the create: `Server.followUpKeep` in `backend/internal/server/handler_tickets.go` returns empty levels when the original's type is not active, so the follow-up is filed on the category alone and answers `201`. The test the rule itself cites pins it: `TestCTIChoice_GuestFollowUpKeepsWhatIsShownAndRoutesOnTheType`, subtest "the type has been archived since: the category alone, silently". The same rule says, correctly, that the type is carried "only while ... they are still active", so the rule contradicts itself |
| W2 | Flows, first diagram, arrow from Root chain to guestRouter | The root chain "identifies any session or key, refuses nothing here" | It refuses in two places before `guestRouter` runs. `originGuard.wrap` (`backend/internal/server/origin_guard.go`) answers `403 origin_not_allowed` to any request that carries an `Origin` the policy does not allow, before any credential is read. `ActorLimit` (`backend/internal/middleware/actorlimit.go`) counts every non-GET request that carries a fully signed-in actor and answers `429 rate_limited` or `500 internal_error`; a guest `POST` sent by a browser that also holds a session cookie is such a request (see W3). Order in `Server.buildRouter`: `ClientAddress`, request id, recoverer, logger, security headers, origin guard, reputation deadline, `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ActorLimit`, `Provenance` |
| W3 | Interfaces, UI, bullet on `frontend/src/api/guest.ts` | The separate axios instance "sends no session" | The instance only leaves `withCredentials` unset. The API and the SPA share one origin, and a browser attaches cookies to a same-origin request whatever `withCredentials` says, so a guest page opened in a browser that is signed in does send the session cookie. The server then reads it: `SessionAuth` skips the cookie only for an `ApiKey ` or `Bearer ` header (`hasExplicitCredential`), and `Guest ` is neither. The actor that results is not read by any guest handler (no `GetActor` in `handler_guest.go`; the upload passes a fixed `ticket.Actor{Role: user.RoleUser}`; `guestFormViewer` ignores its actor; `WithProvenanceVia` drops the credential from the audit stamp), but it is charged by `ActorLimit` |
| W4 | Open questions, sixth callout | "The two page tests set `location.hash`" | Three do: `frontend/src/pages/guest-reply-limit.test.tsx`, `guest-ticket-closed.test.tsx` and `guest-ticket-attach.test.tsx`. None asserts the hash is cleared, so the question itself stands |

## Imprecise claims

| # | Location | Claim | What is missing |
|---|---|---|---|
| I1 | Rule 13 | "no actor is set" | True of `GuestAuth`, which is what the cited test drives in isolation. In the served chain `SessionAuth` has already set an actor when the browser holds a session cookie (W3). The true statement is that `GuestAuth` sets none and no guest handler reads one |
| I2 | Rule 46 | `Retry-After` is attached only to the hourly refusal | The refusal-budget `429` carries `Retry-After` too, through the same `retryAfterSeconds` |
| I3 | Rule 47 | "Refunds run on a context that ignores the client hanging up" | Only the two refunds after the pipeline has answered use `context.WithoutCancel`. The refusal-unit refunds made when the hourly budget refuses or fails use the request context |
| I4 | Rule 54 | "a retry of the same row is not charged again" | A retry skips the charge only when an earlier attempt of that row was counted and allowed, which `Limiter.AllowOnce` records in a marker key (`once:<row id>:<ticket id>` under the limiter's name, kept 24 hours). A retry with no marker is counted like a first attempt and, with the budget spent, is dropped with no mail and no rotation. Outside the worker (no row id) every call is counted |
| I5 | Rule 56 | `ClientAddr` "reads `X-Forwarded-For` only from proxies in `TRUSTED_PROXIES`" | `ClientAddr` never reads the header; it returns what the `ClientAddress` middleware decided once for the request. `ClientAddress` is the symbol that supports the sentence |
| I6 | Interfaces, REST table, upload row | Answers `201`, `404`, `409`, `413`, `415`, `422`, `429`, `503` | `400` is missing (`bad_request`, `invalid_filename`), although rule 47 names both codes |
| I7 | Security notes, "One answer" | "a follow-up the route will not make" answers the same `404` | Not every one: an archived category is `400` with the reason and a spent address budget is `429` (rules 50 and 51 say so) |

## Claims

Verdicts: T true, W wrong, I imprecise. Evidence names the file and symbol read.

### Rules

| # | Claim (short) | Verdict | Evidence |
|---|---|---|---|
| 1 | Seven routes under `/api/v1/guest`; three public, four token; no ticket id in path or body | T | `Server.guestRouter`; `guestTicketFromRequest` reads `GuestTicketID` only; capability test counts seven |
| 2 | First middleware stamps the door `guest` | T | `r.Use(authmw.WithProvenanceVia(audit.ViaGuest))` is the first `Use` |
| 3 | Route policy: four `guest`, three `public` | T | `routePolicy` in `route_policy_test.go`, the seven `/guest/` keys |
| 4 | Every handler `404` while submission is off; upload on `guest_attachments_enabled`; links suspended, not deleted | T | First statement of each handler (the follow-up checks Closed first, same `404`); `Service.GuestAttachmentsEnabled` returns false while submission is off; nothing deletes tokens on the setting |
| 5 | A failed settings read reads as off | T | `GuestSubmissionEnabled` discards the error of `GetBool` |
| 6 | 32 bytes of `crypto/rand`, hex (64); stored value is hex SHA-256 of the hex text | T | `GenerateToken`, `HashToken` in `apikey.go` |
| 7 | 30 days from issue, set by the server's clock | T | `GuestTokenTTL = 30 * 24 * time.Hour`; `time.Now().Add(GuestTokenTTL)` in `issueGuestToken` |
| 8 | Hash in the service; join on `token_hash` and `expires_at > clock_timestamp()`; empty value refused before a query | T | `TicketForGuestToken`; `GetTicketByGuestToken` |
| 9 | Stamps `last_used_at` when NULL; a failed stamp is ignored | T | `_ = s.store.TouchGuestToken(ctx, hashed)`; `TouchGuestAccessToken` |
| 10 | Read lookup accepts Closed; write lookup refuses it with `ErrGuestTokenNotFound` | T | `TicketForGuestWrite` |
| 11 | `GET /ticket` and `POST /follow-up` use the read lookup; replies and attachments share one write group | T | The three `r.Group` blocks of `guestRouter` |
| 12 | Only `Authorization`, prefix `Guest `, trimmed; one `404` for every cause | T | `GuestAuth`, `guestNotFound` |
| 13 | Guest viewer, `GuestTicketID`, `Via` guest, levels from one snapshot, own context key, no actor set | I | See I1 |
| 14 | A refused token reads no settings; a levels fault is `500` | T | `levels` is called after `resolve` and the UUID check |
| 15 | Handler `404` and middleware `404` are the same bytes | T | Both go through `apierr.Write`; `TestGuest_TheTwo404sAreByteIdentical` |
| 16 | The token is `401` on the signed-in surfaces | T | `TestGuest_TokenIsRejectedByEveryOtherSurface` (five paths; the note lists four of them) |
| 17 | Create, mailed public reply, status change not to Closed, resolution and reopen mark `GuestLink` and create no token | T | `create`, `addReply`, `updateStatusInTx`, `resolveInTx`, `Reopen` set `ev.GuestLink`; none calls `issueGuestToken` |
| 18 | A reply marks only when mailed to the guest | T | `rotateFor := t.GuestEmail != nil && *t.GuestEmail != "" && reporterEmail != ""` |
| 19 | An assignment does not rotate | T | Subtest "an assignment does not rotate" |
| 20 | Closing neither rotates nor deletes; a change to Closed mails nobody | T | `guestNotifyTarget(t, closing)`; `ev.GuestLink = !closing && hasGuestRecipient(t)`; auto-close test read and run |
| 21 | `EncodeEvent` refuses a raw token | T | `if ev.GuestToken != "" { return nil, ErrRawGuestToken }` |
| 22 | Only the email channel carries links; error retried; nobody-to-send settled and logged without the recipient | T | `main.go` wraps `emailDisp` in `NewGuestLinkDispatcher` (inside the staff mail dispatcher and the change splitter); `GuestLinkDispatcher.Dispatch` |
| 23 | `IssueGuestLink`: one transaction, row lock, ok false when gone or no address, returns token, stored address, tracking number | T | `IssueGuestLink` |
| 24 | Open ticket: delete all, insert one, no grace; Closed: insert beside the rest | T | `issueGuestToken` |
| 25 | A mail queued before a close is sent after it with a working read link | T | Both cited tests read |
| 26 | Rotation commits before the mail is attempted; a retry rotates again | T | `IssueGuestLink` returns before `d.next.Dispatch`; comment in `addReply` |
| 27 | Link is trimmed `BASE_URL` + `/g#` + token unless a staff mail | T | `EmailDispatcher.eventToEmail` |
| 28 | No token for a ticket with no guest address | T | `hasGuestRecipient` checked in `issueGuestToken` and `IssueGuestLink` |
| 29 | Hourly sweep, batches of 5,000, oldest first, `SKIP LOCKED`, materialised CTE, until a short batch; failure is a warning | T | `main.go` ticker; `expiredTokenBatch = 5000`; `DeleteExpiredGuestAccessTokens` |
| 30 | Order of checks on submission, all before a tracking number | T | `handleGuestCreateTicket`, in the order given |
| 31 | Channel `guest`, priority `medium`, phone trimmed, prefix, routing on category and chosen type | T | `ticket.CreateInput` literal in the handler |
| 32 | `ValidateEmail`: ASCII, no display name, no needed quotes; lower-cased | T | `user.ValidateEmail` |
| 33 | Subject 500 bytes and not blank; description 50,000 bytes; NUL and bad UTF-8 refused in four fields; body 1 MiB | T | `ValidateCreate`, `checkCreateText`, `maxJSONBody` |
| 34 | `type_id` and `item_id` read only for a shown level; absent, null and "" are no choice | T | `guestPick`, `optionalID` |
| 35 | `CheckGuestValues` before, `SetGuestCreationValues` after; failed write with values sent is `201` with the notice | T | Handler; `guestValuesNotSaved` |
| 36 | Success is `201` with `tracking_number` alone | T | Handler, through `guestJSON` |
| 37 | Setting, then own budget, then the viewer, then `category_id` | T | `handleGuestFields`, `serveGuestFields` |
| 38 | `guestField` keys; viewer is the guest form's | T | `guestField`; `guestFormViewer` ignores its actor |
| 39 | Keys of the guest read; what is not sent | T | Handler map; `guestTicketKeys` and `guestWrapperKeys` |
| 40 | Reply shape; `from_you` is "no author" | T | `guestReply`, `replyView` |
| 41 | `has_follow_up` only for Closed; same guest by ASCII case | T | `IsClosed` guard; `sameGuest`, `equalASCIIFold` |
| 42 | Reply body, ignored `internal`, no author, never mailed, lifecycle only | T | `handleGuestAddReply`; `AddGuestReply`; `lifecycleAllowsReply` |
| 43 | Not blank after trimming; at most 50,000 bytes | T | `checkReplyBody`; `MaxReplyLength = MaxDescriptionLength` |
| 44 | Closed decided again on the locked row; mapped to the generic `404` | T | `refuseRequesterOnClosed`; `guestWriteError` |
| 45 | `201` with the guest reply shape | T | `ticket.ReplyFor` with the guest viewer |
| 46 | Upload order: setting, ticket, lifecycle, cap, refusal budget, hourly budget, pipeline | I | Order true; see I2 |
| 47 | When each unit is given back | I | Refund conditions true; see I3 |
| 48 | `CreateGuestAttachment` locks, refuses Closed, counts and caps in the transaction | T | `CreateGuestAttachment`; `UploadedByGuest` set in `storeUploadedAttachment` |
| 49 | No guest list or download | T | No such route in `guestRouter`; no attachment key in the guest read |
| 50 | Follow-up order: Closed, setting, shared address budget; body not read | T | `handleGuestFollowUp` |
| 51 | How the follow-up is made and what each error answers | W | See W1. The rest of the rule is true |
| 52 | Resend: setting, budget, optional body, one queued event, no lookup, `202` | T | `handleGuestResend`; `RequestGuestLink` |
| 53 | Send-time match: invalid address matches nothing; exact tracking number and case-folded address; Closed matches | T | `GuestTicketIDFor`; `GetTicketIDByTrackingAndGuestEmail` |
| 54 | Per-ticket budget 1 per 5 minutes, once per row; error retried | I | See I4 |
| 55 | `guest.link_resent` uses `guest_link.tmpl`; not sent to webhooks | T | `emailTemplateFor`; cited webhook test |
| 56 | Address budgets share the `auth` limiter, default 10 a minute; limit 0 allows all; a failed count refuses | I | See I5. The rest is true |
| 57 | `guest-resend`, `guest-upload`, `guest-refusal` limiters | T | `server.New` lines that build them |
| 58 | What `GET /site` carries | T | `handleGetSiteConfig` |

### Edge cases

| # | Verdict | Evidence |
|---|---|---|
| 1 | T | Test table: never issued, near miss, not hex, no header |
| 2 | T | Last block of `TestGuest_TokenIsRejectedByEveryOtherSurface` |
| 3 | T | Both cited tests exist; the handlers take no id |
| 4 | T | Test read |
| 5 | T | Test read |
| 6 | T | The write group's middleware refuses before the decoder runs |
| 7 | T | Test read |
| 8 | T | Test read |
| 9 | T | `require.Equal(t, http.StatusConflict, ...)` in the cited test |
| 10 | T | `too_large` and "1 MB" asserted |
| 11 | T | Test read |
| 12 | T | Test read |
| 13 | T | Four calls, four `202`, equal bodies |
| 14 | T | Test read |
| 15 | T | Expiry asserted within a minute of now plus `GuestTokenTTL` |
| 16 | T | Test read |
| 17 | T | Test read |
| 18 | T | Test read |
| 19 | T | Both tests read |
| 20 | T | The middleware runs before the handler; the callout that no test pins it is right |

### Other sections

| # | Location | Claim (short) | Verdict | Evidence |
|---|---|---|---|---|
| D1 | Flows, first diagram | A token route in the code's order | W | See W2. Also, for the follow-up the handler re-reads the ticket and checks Closed before the setting, the reverse of the two handler lines |
| D2 | Flows, second diagram | How a link is made at send time | T | `GuestLinkDispatcher.Dispatch`, `PrepareGuestLink`, `IssueGuestLink` |
| U1 | UI, `guest.ts` | Separate instance, sends no session, never redirects, read failures become `GuestLinkInvalid` | W | See W3. The rest is true |
| U2 | UI, view page | Token from the hash once, `replaceState` to `/g`, follow-up button, Add files, no-token text | T | `GuestTicketViewPage.tsx` |
| U3 | UI, track page | Same confirmation always | T | `setSent(true)` in `finally` |
| U4 | UI, submit page | Fields asked per category, submit held, Try again | T | `fieldsPending`; `fieldsQuery.refetch()` |
| U5 | UI, routes | `/g`, `/track`, `/submit`, `/admin/settings/guest-access` | T | `router.tsx` |
| R1 | REST table | Seven rows, operation ids, cells, answers | I | Capability names match `caps.go`; exceptions match `exceptions.go`; see I6 |
| C1 | Configuration table | Defaults and ranges | T | `settings.go` constants; getters in `service.go` |
| C2 | Configuration | Seven keys are session-only | T | `settingPolicy` |
| C3 | Configuration | `email_required` | T | `handleUpdateSettings` |
| C4 | Configuration | Environment variables | T | `AuthRateLimitPerMinute` default 10 |
| DA1 | Data, `guest_access_tokens` | Columns, constraints, indexes, migration | T | Migration 000022 |
| DA2 | Data, other tables | Migrations 000005, 000054, 000065 | T | Migration file names |
| E1 | Events | The six events that mail a link | T | Event constants; rule 17 |
| E2 | Audit | `created`, `reply_added` with no actor, `reopened`, `via` guest | T | `addReply`; `auditstore` reads the provenance from the context |
| S1 | Security | The link is the credential | T | Rules 6, 21 |
| S2 | Security | Fragment, not path | T | `eventToEmail`; the view page |
| S3 | Security | One answer | I | See I7 |
| S4 | Security | Remaining timing signal | T | DESIGN "What is left of that signal" |
| S5 | Security | `GET /site` discloses | T | Comment in `handleGetSiteConfig` |
| S6 | Security | Closed is read-only, not revoked | T | Rules 10, 24 |
| S7 | Security | Sequential tracking numbers | T | Comment in `PrepareGuestLink` |
| S8 | Security | Attachments stay download-only | T | Rule 49 |
| S9 | Security | The three ADR links | T | The notes exist |
| Q1 | Open questions | `max_length` in `guestField` against DESIGN "Guests" | T | Confirmed below |
| Q2 | Open questions | Forced reopen mail that fails | T | Confirmed below |
| Q3 | Open questions | OpenAPI `guestFollowUp` text is stale | T | Confirmed below |
| Q4 | Open questions | `GuestTrackPage` text against Closed tickets | T | Confirmed below |
| Q5 | Open questions | Three stale code comments | T | Confirmed below |
| Q6 | Open questions | No test pins the hash being cleared | W | See W4 |
| Q7 | Open questions | `from_you` and a future user delete | T | `author_id ... ON DELETE SET NULL` in migration 000001; no user delete in `backend/queries` |

## Disagreements the writer raised, confirmed

1. **`max_length`.** DESIGN "Guests" lists `id`, `name`, `field_type`, `options` and `required` "and nothing else". `guestField` in `handler_guest.go` has a sixth key, `max_length`. Confirmed.
2. **Forced reopen, mail fails.** DESIGN says the older links "stay live until they expire" if the reopen's mail cannot be sent. `IssueGuestLink` deletes them in a transaction that commits before the mail is attempted. Confirmed for a send that fails after the step ran.
3. **OpenAPI `guestFollowUp`.** The description says "Its type and item are not copied". `handleGuestFollowUp` carries them through `followUpKeep` while guests are shown them. Confirmed.
4. **`GuestTrackPage` wording.** "match an open ticket" and "Any link you were sent before this one has stopped working" are both untrue for a Closed ticket. Confirmed.
5. **Code comments.** "Five routes" (there are seven), "Neither is a transaction with the insert" (the cap is checked again inside `CreateGuestAttachment`), and "existing guest links are revoked" (they are suspended). Confirmed, all three.

One disagreement the note does not raise: DESIGN "Guest Submission (Optional, Off by Default)" says a row whose first claim never reached the budget "comes back on a later attempt uncharged, at the cost of one extra rotation". The code (`Limiter.AllowOnce`) and DESIGN's own Rate limits section say the opposite: an unmarked retry is counted and, with the budget spent, dropped. The note should carry a question callout for it beside rule 54.

## Gaps a rebuilder would have to guess

1. The stored key of each counter. `Limiter.storeKey` puts the limiter's name first, so the rows are `auth:guest-submit:<address>`, `auth:guest-fields:<address>`, `auth:guest-resend:<address>`, `guest-resend:<ticket id>`, `guest-upload:<ticket id>`, `guest-refusal:<ticket id>`, and the marker in I4. The address is stored as text. It is not hashed; the SHA-256 key in this code base is the sign-in key (`loginRateKey`), which the guest routes do not use.
2. What a session cookie on a guest request does (W2, W3, I1): it is read, it sets an actor no guest handler uses, and it puts non-GET guest requests under the per-account budget.
3. The origin guard applies to the guest routes like every other route, so `403 origin_not_allowed` is a possible answer on all seven.
4. `expires_at` is written from the application's clock and judged by the database's (`clock_timestamp()`); `created_at` is the database's `now()`.
5. `guest_attachment_max_mb` is also refused at save when it is above `attachment_max_mb` (`400 bad_request`, in `handleUpdateSettings`); the configuration table gives only the read-side fallback.
6. The resend match passes the typed address to the query as typed (the result of `ValidateEmail` is discarded), so an address typed with unneeded quotes validates and then matches nothing.

## Diagram check

- First diagram: wrong label on the root chain (W2), and the handler order shown is not the follow-up's. Everything from `guestRouter` down is right for the read, the reply and the upload.
- Second diagram: matches the code.

## Required fixes

1. Rule 51. Old: "and `ErrValidation` (an archived category or type) answers `400` with the reason". New: "and `ErrValidation` (an archived category) answers `400` with the reason; a type or item archived since is dropped without a refusal, and the follow-up is filed on what is left".
2. First diagram. Old: `R->>G: identifies any session or key, refuses nothing here`. New: `R->>G: origin guard may answer 403, a session cookie or key is identified, a signed-in non-GET is counted (429)`. Add one sentence to the caption naming `originGuard.wrap` and `ActorLimit`. Add a note that the follow-up checks Closed before the setting.
3. UI bullet on `guest.ts`. Old: "a separate axios instance at `/api/v1/guest` that sends no session and never redirects to login". New: "a separate axios instance at `/api/v1/guest` that does not ask for credentials and never redirects to login; on the same origin the browser still attaches a session cookie if it holds one, and no guest handler reads it".
4. Sixth open question. Old: "The two page tests set `location.hash`". New: "The three page tests (`guest-reply-limit`, `guest-ticket-closed`, `guest-ticket-attach`) set `location.hash`".
5. Rule 13. Old: "and no actor is set". New: "and `GuestAuth` sets no actor (the root chain may already have set one from a session cookie; no guest handler reads it)".
6. Rule 46. After "one unit of the fixed refusal budget, 20 per hour per ticket (`429`" add "with `Retry-After`".
7. Rule 47. Old: "Refunds run on a context that ignores the client hanging up". New: "The refunds made after the pipeline has answered run on a context that ignores the client hanging up".
8. Rule 54. Old: "(a retry of the same row is not charged again)". New: "(a retry skips the charge only when an earlier attempt of that row was counted and allowed, recorded in a marker kept 24 hours; a retry with no marker is counted, and dropped if the budget is spent)". Add the question callout about DESIGN's "uncharged".
9. Rule 56. Replace the `ClientAddr` citation for the `X-Forwarded-For` sentence with `ClientAddress` in the same file, and say that `ClientAddr` returns what that middleware decided.
10. REST table, upload row: add `400`.
11. Security notes, "One answer": add "except an archived category (`400`) and a spent address budget (`429`) on the follow-up".
12. Add gaps 1, 3 and 5 to the note.

## What could not be checked

- Database-backed tests were read, not run. That covers every cited test in `backend/internal/server` and `backend/internal/database`.
- The two screenshots were not compared with a running product.
- The linked notes ([[capability-table]], [[settings-keys]], [[data-instance-and-misc]]) were checked for existence only, not for agreement with this note.

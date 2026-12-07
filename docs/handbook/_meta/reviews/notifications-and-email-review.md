---
title: "Review: notifications-and-email"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: notifications-and-email

Accuracy review of [[notifications-and-email]] at the pinned commit. `StaffFanout.candidates`, `replyRule`, `followerCandidates`, `recipients`, `Dispatch`, `StaffRecipients`, `Carries`, `MailsStaff`, `Worker.deliver`, `EmailDispatcher.Dispatch`, `eventToEmail`, `sendMail` and `ReplyRecipient` were read whole. No Go test was run this round.

## Summary verdict

**PASS WITH FIXES**, close to the line. One WRONG cell in the events matrix (a requester who replies on their own ticket **is** mailed a copy). Three IMPRECISE rules, all in the recipient logic. One citation that does not support its sentence. The flagged claims: Rule 11 holds with one wording fault; Rule 42 is true; Rule 15 is true.

Counts: 48 claims checked, 1 wrong, 3 imprecise, 0 unverifiable (8.3%). If the Rule 42 miscitation is counted as imprecise the note is at 10.4%.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Three channels | Concepts | TRUE | `outboxChannels` returns `email`, `webhook`, `verification` | none |
| 2 | Email carries an event with a recipient, a guest link, a staff user, or a kind that may mean staff mail; never a password reset | Rule 2 | TRUE | `Carries` | none |
| 3 | Staff-mail changes are queued whole; the worker decides | Rule 3 | TRUE | `MailsStaff`, `StaffFanout` | none |
| 4 | Kinds that can mean staff mail: assigned, reopened, SLA, a requester's reply | Rule 4 | TRUE | `MailsStaff`; `SuppressStaffMail` turns it off | Optional: mention `SuppressStaffMail` (bulk unassignment) |
| 5 | Status change, resolution, reopen mailed to a guest only | Rule 6 | TRUE | `guestNotifyTarget`, `guestRecipient` | See gap 1 (closing) |
| 6 | A staff or admin author is not mailed a copy of their own reply | Rule 7 | TRUE | `ReplyRecipient`: empty when the author is the reporter and not `RoleUser` | none |
| 7 | "A ticket filed by its own reporter sends no creation mail." | Rule 8 | IMPRECISE | True for an account holder (`filedForAddress`). A guest files their own ticket and is mailed `ticket_created` (the matrix says so) | "An account holder who files their own ticket gets no creation mail; a guest does." |
| 8 | Three staff reasons | Rule 9 | TRUE | `SwitchAssigned`/`SwitchActivity`, `SwitchGroup`, `SwitchFollow` candidates | none |
| 9 | Assignment mails the assignee and the group's members | Rule 10 | TRUE | `candidates`, the `EventTicketAssigned` branch; followers too, minus the group | none |
| 10 | Reply, reopen, SLA: assignee when there is one, otherwise the group; followers either way, "except the assignee and any group member already mailed for the same event" | Rule 11 | IMPRECISE | `replyRule` and `followerCandidates` match the structure. The exclusion is by **membership**, not by having been mailed: when the group is mailed for the event, every mailable member is left out of follower mail, including one whose Group switch is off and who therefore gets nothing ("following on top must not bring back mail they turned off") | "... except the assignee, and every member of the assigned group when the group is mailed for the event, whether or not that member's Group switch let a mail through." |
| 11 | Reply on an unheld ticket with no group mails nobody | Rule 12 | TRUE | `groupMembers` returns nil with no group; followers would still be mailed if any | Add "and no follower" |
| 12 | "Nobody is mailed about their own action. The actor is removed from the recipients." | Rule 13 | IMPRECISE | `StaffRecipients` skips the actor. `StaffFanout.recipients` sets `actor = nil` when `ev.RoutedAssignment`: an assignment that routing made inside a create **does** mail the creator if routing picked them. SLA events have no actor | Add the routed-assignment exception |
| 13 | One mail per person; two accounts with one address give one mail | Rule 14 | TRUE | `seen` by user id in `StaffRecipients`; `seen` by normalised address in `Dispatch` (first in candidate order kept) | none |
| 14 | Requester mail and staff mail to one address: the staff mail is kept | Rule 15 | TRUE | `if hasReq && !seen[normalAddress(req.Recipient)]`. Compared lower-cased and trimmed. Guest events carry the address at queue time (`ev.Recipient = guestNotifyTarget(...)`), so they are compared too | none |
| 15 | Switch on by default; override `on`/`off` wins; unrecognised reads as `user` | Rule 17 | TRUE | `StaffOverrides.Allows`; columns `NOT NULL DEFAULT TRUE` in 000042 and 000067 | none |
| 16 | Follow answers to the Activity switch; SLA switch alone decides SLA events | Rule 18 | TRUE | `Allows`: `SwitchActivity, SwitchFollow`; `rr[i].sw = SwitchSLA` | none |
| 17 | Migration 000052: three overrides `off` when a person exists; service accounts do not count | Rule 20 | TRUE | `000052_staff_email_off_on_upgrade.up.sql:20` | none |
| 18 | Migration 000067: SLA override `off` on the same condition | Rule 21 | TRUE | `000067_sla_alerts.up.sql:42` | none |
| 19 | One outbox row per recipient; the row names the person | Rule 23 | TRUE | `Dispatch` builds events with `StaffUserID`, no `Recipient` | none |
| 20 | Send-time drop unless still able, still entitled; address read at send | Rule 24 | TRUE | `StaffMailDispatcher.Dispatch` | The question under this rule refers to "the test name in this row"; the row cites no test. Remove or cite one |
| 21 | Staff mail: tracking number and a link only | Rule 25 | TRUE | `eventToEmail` view | For SLA mail there is also `SLAStatus`; say so |
| 22 | Requester mail: tracking number and link, no subject or reply text | Rule 26 | TRUE | `eventToEmail` | none |
| 23 | Guest link `/g#token`; staff mail `/tickets/{id}`, never a guest token | Rule 27 | TRUE | `if event.GuestToken != "" && !isStaffMail(event.Type)` | An account holder's mail also links to `/tickets/{id}`; say so |
| 24 | Guest link request queues one identical event | Rule 29 | TRUE | `RequestGuestLink` | none |
| 25 | Batch of four, ten-minute lease, delete after success | Rule 31 | TRUE | `NewWorker`: `Batch: 4`, `Lease: 10 * time.Minute`; `store.Delete` | none |
| 26 | 30 s, doubling, capped at one hour; `Retry-After` when longer, up to one hour | Rule 32 | TRUE | `defaultBackoff`, `maxRetryAfter` | none |
| 27 | Failed after eight attempts or at once on a permanent error; kept thirty days; hourly cleanup | Rule 33 | TRUE | `MaxAttempts: 8`, `ErrPermanent`, `KeepFailed: 30 * 24 * time.Hour`, `time.NewTicker(time.Hour)` | none |
| 28 | Addresses redacted to `[address]` | Rule 37 | TRUE | `redactAddresses` | none |
| 29 | Verification and reset on the `verification` channel only | Rule 39 | TRUE | `Carries`; the signup event carries a `pending_id` in the payload and no recipient | none |
| 30 | Start refused without `verification` or with a senderless channel | Rule 40 | TRUE | `checkOutboxWiring` | none |
| 31 | Email on only with both variables; three status lines | Rule 41 | TRUE | `EmailEnabled`, `EmailStatus` | none |
| 32 | Email off: the dispatcher sends nothing and returns success, so the row is deleted | Rule 42 | TRUE | `EmailDispatcher.Dispatch`: `if !d.cfg.EmailEnabled() { return nil }`; `Worker.deliver` deletes on nil | Citation fault: see Citations |
| 33 | Port 465 implicit TLS; otherwise STARTTLS when offered | Rule 43 | TRUE | `sendMail`, `o.Implicit` | none |
| 34 | A password is sent only over TLS | Rule 44 | TRUE | `else if o.Password != ""` refusal | none |
| 35 | A user name alone is refused without STARTTLS | Rule 45 | TRUE | `else if o.User != ""` refusal | none |
| 36 | Plain SMTP only to loopback or private; the reached address is used | Rule 46 | TRUE | `isPrivateIP` is `IsLoopback() \|\| IsPrivate()` after `Unmap`; `peerIP` | none |
| 37 | `SMTP_USER` set and no AUTH: fails | Rule 47 | TRUE | `sendMail` | none |
| 38 | Certificate always verified | Rule 48 | TRUE | `tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: o.RootCAs}`; no `InsecureSkipVerify` | Add: TLS 1.2 minimum |
| 39 | One deadline for the exchange | Rule 49 | TRUE | `conn.SetDeadline` | none |
| 40 | `400 email_required` | Rule 55 | TRUE | `handler_admin_settings.go` | none |
| 41 | `email` object in security warnings | Rule 54 | TRUE | `Server.emailStatus` | none |
| 42 | "Public reply: the reporter ... **Not the author.**" | Events matrix | WRONG | `ReplyRecipient` returns the reporter's own address when the author is the reporter with role `user`: "An ordinary requester replying on their own ticket still is [mailed]: the copy is their receipt". `ShapeReply` sets `Notify: true` by default and `Server.AddReply` passes the address. Only a staff or admin author who is the reporter is skipped, and a guest replying by link (`AddGuestReply` passes no address) | "The reporter (guest or account holder). A requester who replies on their own ticket by signing in gets the copy too. Not mailed: a staff or admin author who is the reporter, and a guest replying by link." |
| 43 | "Ticket created: staff mail None" | Events matrix | IMPRECISE (counted with claim 12) | `ticket.Service` raises `ticket.assigned` with `RoutedAssignment` in the create's transaction when routing assigns. Staff mail follows the Assigned row, and the creator is not excluded | Add "unless routing assigns it: then as Assigned, and the creator is not skipped" |
| 44 | Reopened: assignee, or group when nobody holds it, plus followers | Events matrix | TRUE | `replyRule` | none |
| 45 | SLA: same people under the SLA switch | Events matrix | TRUE | `candidates` | none |
| 46 | `SMTP_PORT` default 587; `BASE_URL` required | Configuration | TRUE | `config.go` | none |
| 47 | Flow diagram | Flows | TRUE | split, then per-person rows back into the outbox | none |
| 48 | Staff decision diagram: actor skipped, override before preference, one mail per person | Flows | TRUE | `StaffRecipients` | none |

## Gaps

1. **Closing sends no mail to anyone.** `guestNotifyTarget(t, closing)` returns empty when closing, and `Close()` sends nothing. The matrix has no Closed row, and Rule 6 says "a status change" without the exception. A rebuilder would mail guests on close.
2. A ticket closed after the event still gets its guest mail, with an added read-only link instead of a rotation (`IssueGuestLink`). Rule 28 states only the rotation.
3. With email off the guest-link step still runs before the email dispatcher (the dispatcher chain is guest link, then email). Whether a token is rotated with no mail sent was not traced; the note should state the order of the wrappers on the email channel (`ChangeSplitter`/`StaffFanout`, `GuestLinkDispatcher`, `StaffMailDispatcher`, `EmailDispatcher`) and what each does when email is off.
4. When a person qualifies for several kinds in one change, the mail is the first kind, in the order assigned, reopened, requester replied, whose switch is on (`candidates` doc). Not stated.
5. The requester template is chosen from the change's kinds in the order created, reopened, resolved, replied, status changed (`requesterTemplates`). Not stated.
6. The staff template variant comes from the reason: no suffix for the assignee, `_group`, `_follow` (`emailTemplateFor`). Stated as a concept, never as a rule with the names.
7. A failed lookup of followers, group members or accounts fails the whole split, so nothing is queued and the change is retried (`StaffFanout.Dispatch`). Not stated.
8. Worker constants not in the note: poll every 5 seconds, send timeout one minute, `ChannelOverrun` 40 seconds, and `safeBatch` shrinking the batch to fit the lease.
9. The switch PATCH body keys and the response shape are not listed.
10. Between two staff accounts with one address, the kept mail is the strongest reason first (assignee, group, follower). Rule 14 does not say which is kept.

## Diagram check

Both diagrams match the code (claims 47 and 48). The first does not show the guest-link step for a staff row (there is none), which is right.

## Citations

- Rule 42 cites `TestOutboxDispatcher_QueuesOnlyForChannelsThatCarryTheEvent`. That test is about which channels a row is queued for. It does not exercise `EmailDispatcher.Dispatch` with email off. The note's own question says no test pins the off path; drop the test citation.
- Rule 5 cites `TestStaffFanout_StaffRepliesAndOtherEventsMailNobody` for "a staff-only note never queues mail"; that test is about staff mail. The queue-side fact is `addReply` clearing `notifyCustomer` and `reporterEmail` for an internal note.
- Rule 33's question restates the citation and adds nothing; shorten it to "no test read for the thirty-day keep".

## Open questions in the note

Real: Rules 15, 38, 42, 45, 52, 53, 55 and Rule 7's exception. Not real: the question under Rule 24 (no test is cited in that row). The last open question ("an administrator filing for a requester was not checked") is answerable: `ReplyRecipient` skips only an author who is the reporter; an administrator who filed for someone else is not the reporter, so the reporter is mailed and the administrator is not.

## Required fixes

1. Events matrix, Public reply: replace "Not the author." as in claim 42.
2. Rule 13: add "except an assignment that routing made inside a create: the creator is mailed if routing picked them".
3. Rule 11: replace "any group member already mailed for the same event" as in claim 10.
4. Rule 8: scope the sentence to account holders.
5. Add a Closed row to the matrix: no requester mail, no staff mail.
6. Rule 42: drop the test citation.

## Not checked

- Rules 1, 5, 16, 19, 22, 28, 30, 34, 35, 36, 38, 50, 51, 52, 53 were not traced line by line.
- No test was run. Cited test bodies were read only for Rule 39.
- `StillEntitled` (the send-time access rule) was not opened.
- Frontend paths in "UI" were not opened.

---
title: "Review: email-templates"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: email-templates

Accuracy review of [[email-templates]] at the pinned commit. `handlePutEmailTemplate`, `handlePreviewEmailTemplate`, `handleTestEmailTemplate`, `EmailDispatcher.compose`, `composeHTML`, `PreviewDraftHTML`, `Templates`, `contentDefs`, `ValidateTemplate` and `emailtemplatestore.Store.Save` were read whole. No Go test was run this round; one cited test body was read.

## Summary verdict

**FAIL.** One WRONG rule (Rule 19, the status of a test send of a template that does not validate) whose own cited test asserts the opposite, and four IMPRECISE statements: 5 of 30 sampled claims, 16.7%, over the 10% line. The note also never lists the 24 template names, which a rebuilder cannot guess.

The fixes are small and are given below as old text and new text. The flagged claims: Rules 12 and 13 hold; Rule 28 holds; the count of 24 plus 2 holds; Rule 20 holds.

Counts: 30 claims checked, 1 wrong, 4 imprecise, 0 unverifiable.

Recount of `contentDefs` in `backend/internal/server/notify/templates.go`:

- requester, 7: `ticket_created`, `ticket_follow_up_created`, `ticket_replied`, `ticket_status_changed`, `ticket_resolved`, `ticket_reopened`, `guest_link`
- staff, 15: `staff_assigned`, `staff_requester_replied`, `staff_reopened`, each with `_group` and `_follow` (9); `staff_sla_breached`, `staff_sla_at_risk`, each with `_group` and `_follow` (6)
- account, 2: `email_verification`, `password_reset`
- shared, 2 shells: `_header`, `_footer`

24 content templates and 2 shells, 26 in all.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 24 content templates and two shells | Rule 1 | TRUE | recount above | none |
| 2 | Groups: requester 7, staff 15 (nine and six), account 2, shared | Rule 2 | TRUE | recount above | none |
| 3 | Variables: `TrackingNumber`, `TicketURL`; SLA adds `SLAStatus`; `VerifyURL`; `ResetURL`; shells `SiteName` | Rule 3 | TRUE | `Templates()`, `slaVars`, `varVerify`, `varReset`, `varSite` | none |
| 4 | Required link at top level; none for a shell | Rule 4 | TRUE | `TemplateDef.Required`; default `TicketURL`; `checkText(..., !def.Shell)` | none |
| 5 | Caps: body 8 KiB, subject 200 bytes on one line, rendered 64 KiB | Rule 6 | TRUE | `MaxBodyBytes`, `MaxSubjectBytes`, `MaxRenderedBytes` | none |
| 6 | Default subject is a template; default body is the embedded file | Rule 7 | TRUE | `templateFS.ReadFile("templates/" + c.name + ".tmpl")`; panics if missing | none |
| 7 | "Saving text equal to the default deletes the row." | Rule 8 | IMPRECISE | The row is kept when there is HTML: `if subject != def.DefaultSubject \|\| body != def.DefaultBody \|\| html != ""`. With the `html` key absent the stored HTML is carried in, so default text over a row with HTML keeps the row | "Saving text equal to the default, with no HTML (sent empty, or absent with none stored), deletes the row." |
| 8 | Shells stored as `_header` and `_footer`, default empty | Rule 9 | TRUE | `NameHeader`, `NameFooter` | none |
| 9 | One lookup per send | Rule 10 | TRUE | `storedOverrides(ctx, name, NameHeader, NameFooter)` | none |
| 10 | Save validates subject, body and HTML together and checks the joined size; `400 invalid_template` with `field`, `line`, `col`, `errors` | Rule 12 | TRUE | `handlePutEmailTemplate`, `invalidTemplate` | none |
| 11 | Absent `html` keeps the stored HTML; empty removes it; decided under the lock | Rule 13 | TRUE | `if in.HTML == nil && prev != nil { html = prev.HTML }` inside the `Save` callback; the store takes a name lock and `LockEmailTemplateOverride` first | none |
| 12 | `email_template_saved` in the row's transaction, full text before and after | Rule 14 | TRUE | callback returns the entry; `Store.Save` runs both in one transaction. No entry when the default is saved over no row | Add the no-op case |
| 13 | Revert writes `email_template_reverted` with the edited text as before | Rule 15 | TRUE | `handleRevertEmailTemplate`; no entry when nothing was edited; answers 204 | none |
| 14 | Preview always 200; "a draft that is valid but cannot render with the sample data answers `valid: true` with `preview_error`" | Rule 16 | IMPRECISE | The `preview_error` branch is `errors.Is(err, notify.ErrPermanent)`: the draft is valid but cannot be rendered **with what is saved**, in practice a stored header or footer that no longer works, or a joined render over the cap. It is not about the sample data | "... but cannot be rendered with the saved header and footer ..." |
| 15 | Test send to the signed-in administrator only; `[Test] ` prefix; audit names the template, never the address | Rule 17 | TRUE | `handleTestEmailTemplate`, `SendTest` | none |
| 16 | Five per administrator in ten minutes, in the database | Rule 18 | TRUE | `templateTestsPerWindow = 5`, `templateTestWindow = 10 * time.Minute`, `ratelimit.New(s.rateStore, "template-test", ...)`, key the user id | none |
| 17 | "A test send of a stored template that does not validate answers `409 template_broken`." | Rule 19 | WRONG | The text under test is validated first by `PreviewDraftHTML`, whether it came from the request or from the stored row, and an invalid one is `*InvalidTemplateError`, answered by `invalidTemplate`: **`400 invalid_template`**. `409 template_broken` is every other error from that call: the text is valid but cannot be rendered with what is saved (a stored header or footer that no longer validates, a `staleTemplateError`), and a failed read of the stored rows also lands there. The cited test `TestEmailTemplatesHTML_TestSendRefusesInvalidHTML` asserts `400` and `invalid_template`. No test in `backend/internal/server` mentions `template_broken` | "A test send of text that does not validate, sent as a draft or read from the stored row, answers `400 invalid_template`. A test send of valid text that cannot be rendered with the saved header or footer answers `409 template_broken`." Update the question to say no test pins the 409 |
| 18 | 503 with email off; 502 `send_failed` with the SMTP error | Rule 19 | TRUE | handler | none |
| 19 | The slot is spent before the send and not given back | Rule 20 | TRUE | `allowOrRefuse(... s.templateTestLimiter ...)` runs after validation and before `SendTest`; the comment says so. A 400, 409 or 503 answered earlier spends no slot | Add: "A refused draft or email being off spends no slot." |
| 20 | Session-only; PUT needs a recent proof | Rule 21 | TRUE | `routes.go`: `RequireResource(auth.ResourceSettings)`, `DenyMachineCredentials` on the group, `RequireRecentAuth` on PUT only | none |
| 21 | A stale override fails the mail permanently and names the template | Rule 22 | TRUE | `staleTemplateError`, `Is(ErrPermanent)` | none |
| 22 | No HTML anywhere: one text part | Rule 27 | TRUE | `compose`: `htmlPart` stays nil unless own, header or footer HTML is set | none |
| 23 | Once the header or footer has HTML, every mail gets an HTML part; text becomes paragraphs | Rule 28 | TRUE | `compose` condition; `composeHTML` calls `contentFromText` when the template has no HTML | The condition is in `compose`; cite it. Add that a text-only header or footer is carried in as paragraphs (`renderShellHTML`) |
| 24 | The text part is never generated from the HTML | Rule 29 | TRUE | `text = []byte(header + content + footer)` from the text templates | none |
| 25 | HTML source 64 KiB; joined 100 KiB; long links | Rule 35 | TRUE | `MaxHTMLBytes = 64 * 1024`, `MaxRenderedHTMLBytes = 100 * 1024`, `worstURLBytes = 2048` | The open question about the 2,048 figure can be closed: it is `worstURLBytes` in `html_joined.go` |
| 26 | Route table and operationIds | Interfaces | TRUE | six routes; all six ids in `openapi.yaml` | none |
| 27 | Audit keys `template_name`, `template_subject`, `template_body`, `template_html` | Events and audit | TRUE | `templateText` | none |
| 28 | "Its variables are the four listed in Rule 3 and the site name" | Security notes | IMPRECISE | Rule 3 lists five besides the site name: `TrackingNumber`, `TicketURL`, `SLAStatus`, `VerifyURL`, `ResetURL` | "the five listed in Rule 3 and the site name" |
| 29 | Save diagram: "equal to default: delete row", with the audit shown only on the write branch | Flows | IMPRECISE | A save that deletes an existing row also writes `email_template_saved` (the entry is returned whenever `prev` or `next` is set). The order is also lock, read, validate, as drawn | Add "S->>AU: email_template_saved" to the delete branch, and a no-op branch for default over no row |
| 30 | Broken templates listed in security warnings | Rule 24 | TRUE | `emailStatus.BrokenTemplates` | none |

## Gaps

1. **Material (C11).** The 24 template names, their labels and their default subjects are not in the note. The rebuild checklist ticks "the 24 content templates (Rule 1 and the group list in Rule 2)", but Rule 2 gives counts only. The names are the row keys, the route parameter and the embedded file names. List them (see the recount above), with `subjectRef` and `slaSubject` as the two subject shapes.
2. `SLAStatus` is "one of eight fixed phrases the server builds" (`slaStatus`). The phrases are not given.
3. The audit entity id is `uuid.NewSHA1(uuid.NameSpaceOID, "email_template:" + name)` (`emailTemplateEntityID`). The note says "derived from the template name" without the derivation.
4. Every save first takes one shared lock (`LockEmailTemplateName(ctx, "*all saves*")`), then the name, then the row, so two saves cannot both pass the joined-size check. Not stated.
5. A shell with a subject is refused ("the header has no subject"). Not stated.
6. `checkText` also refuses invalid UTF-8 and a NUL byte, and returns at most one error per field. Rule 5 mentions only constructs.
7. A draft of a shell is previewed around a sample `ticket_created` mail; `SiteName` in a preview is the real name. Not stated.
8. Test send without `subject` and `body` uses the saved text; without `html` uses the saved HTML. Rule 17 does not say what is sent when the request has no draft.
9. The test-send audit entry is best effort and outside any transaction (`s.writeAudit`), unlike the save's. Rule 17 does not distinguish them.
10. A template's own HTML makes that one mail multipart even when the shells have none. Rules 27 and 28 imply it; say it.
11. The rendered HTML is checked again after joining (`checkRenderedHTML` in `joinHTML`), and a failure there is permanent. Not stated.
12. A failed read of the override rows at send time is a retry, not a fallback to the default (`storedOverrides`). Not stated.

## Diagram check

One diagram. See claim 29: the delete branch omits its audit entry and there is no no-op branch. The 400 ms note under it is honest about not reading the frontend.

## Citations

- Rule 19 cites `TestEmailTemplatesHTML_TestSendRefusesInvalidHTML` for a 409. The test asserts 400 `invalid_template`.
- Rule 28 cites `composeHTML` for the condition that lives in `compose`.
- Rule 8 cites `emailtemplate.Override` for behaviour that is in `handlePutEmailTemplate`.

## Open questions in the note

Rules 20, 26, 38: real. Rule 19: real, but the rule above it is wrong (claim 17). Rule 35 and the last question (the 2,048 figure): closable from `html_joined.go`.

## Required fixes

1. Rule 19: replace the third sentence as in claim 17.
2. Rule 8: as in claim 7.
3. Rule 16: "cannot render with the sample data" -> "cannot be rendered with the saved header and footer".
4. Security notes: "the four listed in Rule 3" -> "the five listed in Rule 3".
5. Diagram: add the audit entry to the delete branch.
6. Add the table of 24 names (gap 1).

## Not checked

- Rule 5 (`walker`) and Rules 30 to 34 (`html_validate.go`) were not read; the element and attribute lists are unverified by this review.
- Rules 9 (golden test), 11, 23, 25, 26, 36, 37, 38 were not traced.
- The `email_template_overrides` columns were not probed against a scratch database.
- No test was run. Frontend paths were not opened.

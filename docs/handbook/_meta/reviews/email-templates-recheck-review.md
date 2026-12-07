---
title: "Review: email-templates (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: email-templates (recheck)

Second-pass accuracy review of [[email-templates]] at the pinned commit, after the fixes for the
first review ([[email-templates-review]]), which was a FAIL.

## Summary verdict

**PASS WITH FIXES.** Every finding of the first review is fixed, and each fix is true in the code.
The one WRONG rule of the first review (Rule 19) now states what the handler does. No security or
data-model claim is wrong.

Three things remain:

1. One `> [!question]` is false. Rule 7 says no test pins that the default body is the embedded
   file. A test does.
2. The new table of 26 templates gives the default subject of 16 rows as `subjectRef` alone. Each
   of those subjects is a lead phrase followed by `subjectRef`. The phrases are not in the note, so
   a rebuilder cannot write the default subjects.
3. Rule 19 says a failed read of the stored rows answers 409. That holds for one of the two reads
   the handler makes.

Counts: 40 claims checked, 1 wrong, 2 imprecise, 0 unverifiable. The wrong one is a statement
about test coverage, not about behaviour.

Method: read whole `handler_admin_email_templates.go`, `emailtemplatestore.go`,
`queries/email_templates.sql`, `html_joined.go` to `overCapBroken`, `templates.go` to `checkText`,
and in `email.go` the functions `compose`, `composeHTML`, `joinHTML`, `storedOverrides`,
`renderShell`, `renderShellHTML`, `PreviewDraftHTML`, `SendTest`, `sendMessage` and `slaStatus`.
Read `html_validate.go` to `checkHTML` and the attribute cases of `htmlCheck.tag`. Read migrations
`000057` and `000058` and the `/email-templates` group in `routes.go`. Four test bodies were read.
No Go test was run and no scratch database was built: the table is two short migrations, read
directly.

## First-round findings

| First-round finding | State now | Is the fix true? |
|---|---|---|
| Claim 17, WRONG: a test send of a template that does not validate is `409 template_broken` | Rule 19 now says `400 invalid_template` for text that does not validate, draft or saved, and `409 template_broken` for valid text that cannot be rendered with the saved header or footer | Yes. `handleTestEmailTemplate`: `errors.As(err, &invalid)` goes to `invalidTemplate` (400); any other error from `PreviewDraftHTML` is 409. `TestEmailTemplatesHTML_TestSendRefusesInvalidHTML` asserts 400. The new question (no test pins the 409) is real: `template_broken` appears in no test file |
| Claim 7, IMPRECISE: saving the default deletes the row | Rule 8 now says only when there is no HTML, sent or kept | Yes. `if subject != def.DefaultSubject \|\| body != def.DefaultBody \|\| html != ""` |
| Claim 14, IMPRECISE: `preview_error` and the sample data | Rule 16 now says the saved header and footer | Yes. The branch is `errors.Is(err, notify.ErrPermanent)`: a `staleTemplateError` from `renderShell` or `renderShellHTML`, or `joinHTML` |
| Claim 28, IMPRECISE: "the four listed in Rule 3" | "the five listed in Rule 3" | Yes |
| Claim 29, IMPRECISE: the diagram's delete branch | Three branches: write with audit, delete with audit, default over no row with nothing written | Yes. The callback returns `nil, nil, nil` only when `prev == nil && next == nil` |
| Gap 1: the 24 names | A table of 26 rows | Names, labels, groups, variables and required links are right, all 26. The default subject column is incomplete: see claim 4 |
| Gap 2: the eight phrases | Listed in Rule 3 | Yes, all eight, word for word against `slaStatus` |
| Gap 3: the audit entity id | Stated under Events and audit | Yes. `uuid.NewSHA1(uuid.NameSpaceOID, []byte("email_template:"+name))` |
| Gap 4: the lock shared by all saves | Rule 13 | Yes. `Store.update`: `LockEmailTemplateName(ctx, "*all saves*")`, then the name, then `LockEmailTemplateOverride`, then `ListEmailTemplateOverrides` |
| Gaps 5 and 6: a shell with a subject; UTF-8 and NUL | Edge case 8 and Rule 5 | Yes. `ValidateTemplate`, `checkText` |
| Gaps 7 to 9: shell preview, test send with no draft, best-effort audit | Rules 16 and 17 | Yes. `PreviewDraftHTML` (the sample is `ticket_created`); `handleTestEmailTemplate`; `s.writeAudit` after the send |
| Gaps 10 to 12: own HTML makes one mail multipart; the check after the join; a failed read is a retry | Rules 28, 35 and 10 | Yes. `compose`, `joinHTML`, `storedOverrides` |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | 24 content names and 2 shells, in this order | table | TRUE | `contentDefs`, `Templates()`; 24 files in `notify/templates/` |
| 2 | The 26 labels | table | TRUE | `contentDefs`, and `Header`, `Footer` |
| 3 | The groups: rows 1 to 7 requester, 8 to 22 staff, 23 and 24 account, shells shared | table | TRUE | `contentDefs` |
| 4 | Default subject of rows 1 and 3 to 16 is `subjectRef` | table | **IMPRECISE** | Each is a lead phrase plus `subjectRef`: for example `"We have received " + subjectRef`. The code comment calls `subjectRef` "the reference every ticket subject ends on". The 16 phrases are not in the note. See fix 2 |
| 5 | Row 2: `We have opened a follow-up ticket` plus ` [TrackingNumber]` when there is one | table | TRUE | `contentDefs` |
| 6 | `slaSubject` is `SLA alert on a ticket <who>: {{.SLAStatus}}` with ` [TrackingNumber]` appended; who is "assigned to you", "assigned to your group", "you follow" | table | TRUE | `slaSubject` and its six callers |
| 7 | Rows 23 and 24 are the literals `Verify your email address` and `Reset your password` | table | TRUE | `contentDefs` |
| 8 | Required link: rows 1 to 22 `TicketURL`, 23 `VerifyURL`, 24 `ResetURL`; variables per row | table | TRUE | `Templates()` default; `slaVars`; `varVerify`, `varReset` |
| 9 | The row name is the embedded file name `templates/<name>.tmpl` | table intro | TRUE for the 24 | The two shells have no file. The sentence says "the 26" |
| 10 | The eight `SLAStatus` phrases | Rule 3 | TRUE | `slaStatus` |
| 11 | A field must be valid UTF-8 with no NUL byte before the language is read; at most one error per field | Rule 5 | TRUE | `checkText` steps 1 to 3; `ValidateHTML` returns one |
| 12 | The default is deleted only when there is no HTML | Rule 8 | TRUE | `handlePutEmailTemplate` |
| 13 | "No test pins that the default body is the embedded file" | Rule 7 question | **WRONG** | `templates_test.go#TestRegistry_EveryDefaultPassesAndRendersAsTheFile` reads `templates/<name>.tmpl` and asserts `require.Equal(t, string(raw), def.DefaultBody)` |
| 14 | A failed read at send is returned, so the send is retried; never the default text | Rule 10 | TRUE | `storedOverrides` wraps without `ErrPermanent`; `compose` returns it |
| 15 | Lock order: all saves, the name, the row; stored rows read inside | Rule 13 | TRUE | `Store.update` |
| 16 | The entry is written when the save deletes the row; default over no row writes nothing | Rule 14 | TRUE | `handlePutEmailTemplate` |
| 17 | `valid: true` with `preview_error` for a saved header or footer that no longer works, or the joined HTML over the cap | Rule 16 | TRUE | `PreviewDraftHTML`. An over-cap found by the worst-case measure (`CheckJoinedHTML`) is `valid: false`; only `joinHTML` reaches `preview_error` |
| 18 | A shell draft is shown around a sample ticket mail; `SiteName` is the real name | Rule 16 | TRUE | `PreviewDraftHTML` |
| 19 | A failed read in preview goes to the generic error handler | Rule 16 | TRUE | `case err != nil: handleError(w, err)` |
| 20 | No `subject` and no `body` sends the saved text; no `html` key sends the saved HTML | Rule 17 | TRUE | `handleTestEmailTemplate`. "Saved" is the default when there is no row (`templateDetail`) |
| 21 | The test-send audit entry is best effort, outside any transaction | Rule 17 | TRUE | `s.writeAudit`, after `SendTest` |
| 22 | `400 invalid_template` for the draft or the saved text | Rule 19 | TRUE | as above |
| 23 | `409 template_broken` for valid text that cannot be rendered with the saved shells | Rule 19 | TRUE | as above |
| 24 | "so does a failed read of the stored rows" | Rule 19 | **IMPRECISE** | Two reads. The read inside `PreviewDraftHTML` (`storedOverrides`) fails to 409. The read of the saved text (`s.templateDetail`), made when the request leaves out the draft or the `html` key, goes to `handleError`, the generic handler. See fix 3 |
| 25 | No test pins the 409 | Rule 19 question | TRUE | no test file contains `template_broken` |
| 26 | A refused draft or email being off spends no slot | Rule 20 | TRUE | `allowOrRefuse` is after both |
| 27 | The condition for an HTML part; a text-only shell is carried and does not make one; own HTML makes that mail multipart | Rule 28 | TRUE | `compose`, `renderShellHTML` |
| 28 | `multipart/alternative`, plain text first | Rule 28 | TRUE | `sendMessage` |
| 29 | The joined HTML is checked again at send in `joinHTML`, which runs `checkRenderedHTML`; a failure is permanent | Rule 35 | TRUE | `joinHTML` |
| 30 | `worstURLBytes` is 2,048; the cap is `MaxRenderedHTMLBytes`, 100 KiB; source 64 KiB | Rule 35 | TRUE | `html_joined.go`, `html_validate.go` |
| 31 | `the header has no subject`; a shell body may be empty; a blank subject is refused | Edge case 8 | TRUE | `ValidateTemplate`; `checkText` ("cannot be empty") |
| 32 | The audit entity id | Events and audit | TRUE | `emailTemplateEntityID` |
| 33 | The three diagram branches | Flows | TRUE | as in the table above |
| 34 | Columns `name` (primary key), `subject`, `body`, `html` (added by 000058), `updated_at`, `updated_by` | Data | TRUE | `000057` creates five columns; `000058` adds `html TEXT`, nullable |
| 35 | Session only on every route; `PUT` needs a recent proof | Rule 21 | TRUE | `routes.go`: `RequireResource(auth.ResourceSettings)`, `DenyMachineCredentials` on the group; `RequireRecentAuth` on `PUT` only |
| 36 | Five per administrator in ten minutes, in the database | Rule 18 | TRUE | `ratelimit.New(s.rateStore, "template-test", ...)`, keyed by the user id |
| 37 | The 15 elements refused by name | Rule 31 | TRUE | `refusedElements` |
| 38 | `on*`, `srcdoc`, `formaction`, `xlink:href` refused; `href` is `https:`, `http:`, `mailto:` or one link variable; media attributes `https:` | Rule 32 | TRUE | `refusedAttributes`; `htmlCheck.tag`; `httpsOnly` |
| 39 | CSS refusals: backslash, comment, `expression`, `@import`, `javascript:`, `data:`, `url(` not `https:` | Rule 33 | TRUE | `checkCSS`. The list is a subset; see gap 2 |
| 40 | HTML comments are refused; a repeated attribute is refused | Rule 34 | TRUE | `html.CommentToken` case; `repeatedAttribute` |

## Gaps

1. **Material.** The 16 lead phrases of the default subjects (claim 4, fix 2).
2. `checkCSS` also refuses `behavior`, `-moz-binding`, `vbscript:`, `image-set(`, `image(`,
   `src(`, `cross-fade(`, `progid:` and control characters. Rule 33 names seven of the refusals.
   The allowed elements and attributes are not listed either. A rebuilder would write a different
   allow list.
3. The Rebuild checklist still points to "the variable table in Rule 3" and "the group list in
   Rule 2" for the 24 templates. The table above Rule 1 now holds them.
4. The Open questions section names Rules 19, 20, 26 and 38. Rules 7, 35 and 38 and Edge case 2
   also carry a question in place.

## Diagram check

One sequence diagram. It matches `handlePutEmailTemplate` and `Store.update`: lock and read, then
validate, then the joined size, then one of three outcomes. The audit entry is on both branches
that change a row. Correct.

## Required fixes

1. Rule 7, remove the question. Old: "> [!question] No test pins that the default body is the
   embedded file." New: add to the rule's citations
   (test: backend/internal/server/notify/templates_test.go#TestRegistry_EveryDefaultPassesAndRendersAsTheFile).
2. Table, default subject column. Replace `subjectRef` in each row with the phrase and
   `subjectRef`:
   - `ticket_created`: `We have received ` + `subjectRef`
   - `ticket_replied`: `There is a new reply on ` + `subjectRef`
   - `ticket_status_changed`: `There is an update on ` + `subjectRef`
   - `ticket_resolved`: `We have resolved ` + `subjectRef`
   - `ticket_reopened`: `We have reopened ` + `subjectRef`
   - `guest_link`: `Your link to ` + `subjectRef`
   - `staff_assigned`: `A ticket is assigned to you: ` + `subjectRef`
   - `staff_assigned_group`: `A ticket is assigned to your group: ` + `subjectRef`
   - `staff_assigned_follow`: `A ticket you follow is assigned: ` + `subjectRef`
   - `staff_requester_replied`: `The requester replied on ` + `subjectRef`
   - `staff_requester_replied_group`: `The requester replied on a ticket assigned to your group: ` + `subjectRef`
   - `staff_requester_replied_follow`: `The requester replied on a ticket you follow: ` + `subjectRef`
   - `staff_reopened`: `A ticket assigned to you was reopened: ` + `subjectRef`
   - `staff_reopened_group`: `A ticket assigned to your group was reopened: ` + `subjectRef`
   - `staff_reopened_follow`: `A ticket you follow was reopened: ` + `subjectRef`

   In the paragraph above the table, old: "Every content template's default subject is one of
   three shapes: `subjectRef` (the reference is `[TrackingNumber]`, or `your ticket` when there is
   none)". New: "Every content template's default subject is one of three shapes: a lead phrase
   that ends on `subjectRef` (`{{if .TrackingNumber}}[{{.TrackingNumber}}]{{else}}your ticket{{end}}`)".
   In the same paragraph say that the embedded file exists for the 24 content templates and not
   for the shells.
3. Rule 19, old: "answers `409 template_broken`; so does a failed read of the stored rows." New:
   "answers `409 template_broken`; so does a failed read of the stored header and footer inside
   the render. A failed read of the saved text, made when the request leaves out the draft or the
   `html` key, goes to the generic error handler."
4. Rebuild checklist: point C11 and the feature-specific line at the table above Rule 1.

## What I could not check

- No Go test was run. Database-backed tests were excluded for this round.
- Rules 9, 11, 22 to 26, 30, 36 and 37 were not traced in this round.
- Outlook conditionals and processing instructions (Rule 34) were not traced past the comment
  token case.
- The frontend paths and the sandbox of the preview frame (Rule 38) were not opened.
- The 400 ms debounce.

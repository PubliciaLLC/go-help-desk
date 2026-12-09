---
title: Email templates
type: chapter
area: features
owner_area: backend
status: stale
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/server/notify/templates.go
  - backend/internal/server/notify/templates/**
  - backend/internal/server/notify/html_validate.go
  - backend/internal/server/notify/html_joined.go
  - backend/internal/server/notify/email.go
  - backend/internal/server/handler_admin_email_templates.go
  - backend/internal/domain/emailtemplate/**
  - backend/internal/database/emailtemplatestore/**
  - backend/queries/email_templates.sql
design_sections:
  - Notifications (v1)
migrations: ["000057", "000058"]
openapi_tags: ["Admin: Email templates"]
aliases: [mail templates, email editor]
---
# Email templates

> [!warning] Stale: the CC build (copy recipients, #696) adds three content templates, `ticket_cc_added`, `ticket_cc_added_notice` and `ticket_cc_added_notice_guest`, so the registry holds 27 (not 24) and the table, counts and test names below follow the code at the branch head. This note is not re-verified at a commit on `v1.3.0-beta`, so `verified_at` stays at its old value until the CC build lands on beta.

An administrator edits the wording of the help desk's mail under **Admin → System → Email → Templates**. The editor holds 27 content templates, plus a shared header and footer that wrap every mail. Each template can also have an HTML part. A template gets no ticket content: its variables are a tracking number, server-built links, and the site name. Edits are checked on save, and a stored edit that stops working fails the mail that needs it rather than falling back silently.

**Spec:** `DESIGN.md`, section "Notifications (v1)", under "Editable email templates" and "The HTML part" (#158). This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The rules for when each mail is sent are in [[notifications-and-email]].

## Scope

In: the template registry, the variables each template may use, the restricted template language, the size caps, the override rows, the save, revert, preview and test-send routes, the HTML part and its validator, the joined-size check, the broken-template notice, and the audit entries.

Out: when a mail is sent and to whom ([[notifications-and-email]]), the SLA alert templates' trigger ([[sla-tracking]]), and the table layout ([[data-notifications]]).

## Concepts

- **Content template**: one of the 27 mails, each with a subject and a body. The subject is itself a template.
- **Shell**: the header or footer. It has no subject and no required link. Its one variable is the site name.
- **Override**: an edited row in `email_template_overrides`. With no row, the shipped text is used.
- **Required link**: the variable the mail exists to deliver. It must be printed at the top level of the body, not inside an `{{if}}`.
- **Broken template**: a stored override that no longer validates, or whose header and footer together are too large.

## Data

| Table | Role here | Data note |
|---|---|---|
| `email_template_overrides` | One row per edited template, keyed by name (the reserved names `_header` and `_footer` for the shells). Columns: `name` (primary key), `subject`, `body`, `html` (added by 000058), `updated_at`, `updated_by` | [[data-notifications]] |
| `audit_log` | `email_template_saved`, `email_template_reverted` and `email_template_test_sent` entries | [[data-audit]] |

## Rules

The registry

The 27 editable templates, by row name (the registry key, the route parameter and the embedded file name `templates/<name>.tmpl`). The embedded file exists for the 27 content templates and not for the two shells. Every content template's default subject is one of three shapes: a lead phrase that ends on `subjectRef` (`{{if .TrackingNumber}}[{{.TrackingNumber}}]{{else}}your ticket{{end}}`), `slaSubject` (`SLA alert on a ticket <who>: {{.SLAStatus}}` with ` [TrackingNumber]` appended when there is one), or a literal. The required link is `TicketURL` for the ticket mails; the account rows require their own link. Labels are the editor's list labels (src: backend/internal/server/notify/templates.go#contentDefs).

| # | Name | Label | Group | Default subject | Variables it may print |
|---|---|---|---|---|---|
| 1 | `ticket_created` | Ticket received | requester | `We have received ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 2 | `ticket_follow_up_created` | Follow-up ticket opened | requester | literal: `We have opened a follow-up ticket` plus ` [TrackingNumber]` when there is one | `TrackingNumber`, `TicketURL` |
| 3 | `ticket_replied` | New reply on a ticket | requester | `There is a new reply on ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 4 | `ticket_status_changed` | Ticket update (guest) | requester | `There is an update on ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 5 | `ticket_resolved` | Ticket resolved (guest) | requester | `We have resolved ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 6 | `ticket_reopened` | Ticket reopened (guest) | requester | `We have reopened ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 7 | `guest_link` | New guest link | requester | `Your link to ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 8 | `ticket_cc_added` | Copied on a ticket | requester | `You have been copied on ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 9 | `ticket_cc_added_notice` | Copy recipient added | requester | `A copy recipient was added to ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 10 | `ticket_cc_added_notice_guest` | Copy recipient added (guest) | requester | `A copy recipient was added to ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 11 | `staff_assigned` | Assigned to you | staff | `A ticket is assigned to you: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 12 | `staff_assigned_group` | Assigned to your group | staff | `A ticket is assigned to your group: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 13 | `staff_assigned_follow` | Assigned, a ticket you follow | staff | `A ticket you follow is assigned: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 14 | `staff_requester_replied` | Requester replied | staff | `The requester replied on ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 15 | `staff_requester_replied_group` | Requester replied, your group | staff | `The requester replied on a ticket assigned to your group: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 16 | `staff_requester_replied_follow` | Requester replied, a ticket you follow | staff | `The requester replied on a ticket you follow: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 17 | `staff_reopened` | Reopened, assigned to you | staff | `A ticket assigned to you was reopened: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 18 | `staff_reopened_group` | Reopened, your group | staff | `A ticket assigned to your group was reopened: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 19 | `staff_reopened_follow` | Reopened, a ticket you follow | staff | `A ticket you follow was reopened: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 20 | `staff_sla_breached` | SLA breached, assigned to you | staff | `slaSubject` (assigned to you) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 21 | `staff_sla_breached_group` | SLA breached, your group | staff | `slaSubject` (assigned to your group) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 22 | `staff_sla_breached_follow` | SLA breached, a ticket you follow | staff | `slaSubject` (you follow) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 23 | `staff_sla_at_risk` | SLA at risk, assigned to you | staff | `slaSubject` (assigned to you) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 24 | `staff_sla_at_risk_group` | SLA at risk, your group | staff | `slaSubject` (assigned to your group) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 25 | `staff_sla_at_risk_follow` | SLA at risk, a ticket you follow | staff | `slaSubject` (you follow) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 26 | `email_verification` | Verify your email address | account | literal: `Verify your email address` | `VerifyURL` |
| 27 | `password_reset` | Reset your password | account | literal: `Reset your password` | `ResetURL` |
| shell | `_header` | Header | shared | none (a shell has no subject) | `SiteName` |
| shell | `_footer` | Footer | shared | none (a shell has no subject) | `SiteName` |

The required link of rows 1 to 25 is `TicketURL`; row 26 requires `VerifyURL` and row 27 requires `ResetURL`. The 27 content templates are rows 1 to 27: 10 requester, 15 staff (9 ticket mails and 6 SLA alerts), 2 account. The two shells are the last two rows.

1. The registry holds 27 content templates and two shells, the header and the footer. (src: backend/internal/server/notify/templates.go#Templates) (tests, named in prose until the CC build is on beta and the citation can be checked: `TestRegistry_HasTwentySevenContentTemplatesAndTwoShells` in `backend/internal/server/notify/templates_test.go`, and `TestEmailTemplates_ListHasAllTwentyNineInGroups` in `backend/internal/server/handler_admin_email_templates_test.go`)
2. The groups are requester (10 templates), staff (15: nine ticket mails and six SLA alerts), account (2: verification and password reset), and shared (the header and footer). (src: backend/internal/server/notify/templates.go#contentDefs) (test: backend/internal/server/notify/templates_test.go#TestRegistry_VariableSetsArePinned)
3. A template may print only the variables its registry entry lists. Requester and staff mails may print `TrackingNumber` and `TicketURL`. SLA mails add `SLAStatus`. Verification prints `VerifyURL`, reset prints `ResetURL`, and the shells print `SiteName`. `SLAStatus` is one of eight fixed phrases the server builds from which targets are breached and which are at risk, never ticket text: `Response breached`, `Resolution breached`, `Response and resolution breached`, `Response breached; resolution at risk`, `Resolution breached; response at risk`, `Response at risk`, `Resolution at risk`, `Response and resolution at risk`. (src: backend/internal/server/notify/email.go#slaStatus) (src: backend/internal/server/notify/templates.go#Variable) (test: backend/internal/server/notify/templates_test.go#TestRegistry_VariableSetsArePinned)
4. The required link must be printed at the top level of the body, not inside an `{{if}}`. The shells have no required link. (src: backend/internal/server/notify/templates.go#TemplateDef) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveRefusesWhatTheValidatorRefuses)
5. The template language is `text/template` restricted to words, `{{.Name}}` for a listed variable, and `{{if .Name}}…{{else}}…{{end}}`. Any other construct is refused with its line and column. Before the language is read, a field must be valid UTF-8 with no NUL byte. A field reports at most one error. (src: backend/internal/server/notify/templates.go#ValidateTemplate) (src: backend/internal/server/notify/templates.go#checkText) (src: backend/internal/server/notify/templates.go#walker) (test: backend/internal/server/notify/templates_test.go#TestValidate_BodyTable)
6. Caps: body 8 KiB, subject 200 bytes on one line, rendered output 64 KiB. (src: backend/internal/server/notify/templates.go#MaxBodyBytes) (src: backend/internal/server/notify/templates.go#MaxRenderedBytes) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveRefusesAHugeBody)
7. A default subject is itself a template, and the default body is the embedded file of the same name, so the default the editor shows is the text an unedited install sends. (src: backend/internal/server/notify/templates.go#Templates) (test: backend/internal/server/notify/templates_test.go#TestRegistry_EveryDefaultPassesAndRendersAsTheFile)

Storage and the shipped text

8. No row means the shipped text. Saving text equal to the default deletes the row only when there is no HTML: a save of the default subject and body with an HTML part (sent, or kept because the `html` key is absent and a row has HTML) keeps the row. Reverting deletes the row. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate) (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update) (src: backend/internal/domain/emailtemplate/emailtemplate.go#Override) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SavingTheDefaultDeletesTheRow) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_RevertDeletesIsIdempotentAndAuditsOnce)
9. The header and footer are stored in the same table under `_header` and `_footer`. They default to empty, and they are placed around the body verbatim. With nothing edited, every mail is byte-identical to the mail before the editor existed. (src: backend/internal/server/notify/templates.go#NameHeader) (test: backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride) (test: backend/internal/server/notify/email_override_test.go#TestShell_EmptyRowsAreIdenticalMail)
10. A send reads the rows it needs in one primary-key lookup, with no cache, so replicas agree. A failed read is returned to the worker as it is, so the send is retried; the mail never falls back to the default text. (src: backend/internal/server/notify/email.go#EmailDispatcher.storedOverrides) (test: backend/internal/server/notify/email_override_test.go#TestOverride_OneLookupPerMail)
11. There is no version table. The audit log holds the history. (spec: DESIGN.md, section "Notifications (v1)")

Saving, reverting, previewing and testing

12. A save validates the subject, the body and the HTML together, and checks that the joined header, body and footer fit. A refusal is `400 invalid_template` with `field`, `line`, `col` and `errors`. Nothing is rewritten. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveReportsBothBadFields) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_SaveRefusesWhatTheValidatorRefuses)
13. A save with the `html` key absent keeps the stored HTML. An explicit empty `html` removes it. The merge is decided under the row's lock. Every save takes one lock shared by all saves first, then the template's name lock, then the row, in that order; the stored rows are read inside the same lock. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate) (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_AnAbsentHTMLKeyKeepsTheStoredHTMLAndAnEmptyOneClearsIt)
14. A save writes `email_template_saved` in the same transaction as the row. Its entry holds the full subject, body and HTML before and after. The entry is written also when the save deletes the row (a return to the default), and a save of the default over no row writes nothing. (src: backend/internal/server/handler_admin_email_templates.go#templateText) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveStoresAndAuditsTheFullText) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_AuditKeepsTheFullHTMLBeforeAndAfter)
15. A revert writes `email_template_reverted`, with the edited text as "before". (src: backend/internal/server/handler_admin_email_templates.go#Server.handleRevertEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_RevertDeletesIsIdempotentAndAuditsOnce)
16. Preview answers `200` for a draft, valid or not. A draft with problems answers `valid: false` and every problem. A draft that is valid but cannot be rendered with the saved header and footer answers `valid: true` with `preview_error`: a saved header or footer that no longer works, or the rendered HTML joined with them over the cap. A valid draft is rendered with sample data inside the saved header and footer. The draft of a shell is shown around a sample ticket mail, and `SiteName` is the real name. A failed read of the stored rows is not a 200; it goes to the generic error handler. Nothing is stored or sent. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePreviewEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_PreviewRendersSampleDataAndSendsNothing) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_PreviewValidatesBothFieldsWithoutStoring)
17. A test send goes to the signed-in administrator's own address and only there. Its subject begins `[Test] `. The audit entry `email_template_test_sent` records the template name and never the address. A request with no `subject` and no `body` sends the saved subject and body; a request with no `html` key sends the saved HTML. The audit entry is best effort and is written outside any transaction, unlike a save's entry. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (src: backend/internal/server/notify/email.go#EmailDispatcher.SendTest) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendGoesOnlyToTheSignedInAdmin) (test: backend/internal/server/notify/email_override_test.go#TestSendTest_PrependsTestToTheSubjectAndSendsToTheGivenAddress)
18. A test send is limited to five per administrator in ten minutes. The count is kept in the database. (src: backend/internal/server/handler_admin_email_templates.go#templateTestsPerWindow) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendIsLimitedToFiveEveryTenMinutes)
19. A test send with email off answers `503 email_not_configured`. A test send of text that does not validate answers `400 invalid_template`, whether the text is the draft in the request or, when the request gives none, the saved text. A test send of valid text that cannot be rendered with the saved header or footer answers `409 template_broken`; so does a failed read of the stored header and footer inside the render. A failed read of the saved text, made when the request leaves out the draft or the `html` key, goes to the generic error handler. A test send whose SMTP call fails answers `502 send_failed` with the SMTP error. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendWithEmailOffIs503) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendReturnsTheSMTPError) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_TestSendRefusesInvalidHTML)
    > [!question] No test pins the 409 `template_broken` answer: the string appears only in the handler. The cited test pins the 400 for an invalid draft.
20. A test send counts against the limit before it sends, and the count is not given back when the send fails. A refused draft, or email being off, answers before the count and spends no slot. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate)
    > [!question] No test pins that a failed send still uses up a slot.
21. The template routes are session-only. An API key or OAuth client is refused on every template route, on top of the administrator role and MFA. `PUT` also needs a recent proof of sign-in. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_OnlyASignedInAdministrator)

Stale and broken templates

22. A stored override that no longer validates fails every mail that uses it, with a permanent error that names the template, and is not replaced by the default. (src: backend/internal/server/notify/email.go#staleTemplateError) (test: backend/internal/server/notify/email_override_test.go#TestStale_ContentOverrideFailsPermanentlyAndNamesTheTemplate) (test: backend/internal/server/notify/email_override_test.go#TestStale_ADeadVariableFailsTheMail)
23. A broken header or footer fails every mail. The footer's error names the footer. (test: backend/internal/server/notify/email_override_test.go#TestStale_ABrokenHeaderFailsEveryMail) (test: backend/internal/server/notify/email_override_test.go#TestStale_ABrokenFooterNamesTheFooter)
24. The broken templates are listed live in `GET /admin/security-warnings`, under `email.broken_templates`, and the admin banner offers a revert for each. (src: backend/internal/server/notify/templates.go#BrokenTemplatesFor) (test: backend/internal/server/notify/email_override_test.go#TestBrokenTemplates_ListsOnlyTheRowsThatFailValidation) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_AStaleOverrideIsListedAsBroken)
25. At startup, each broken template is logged as a warning. Startup is never blocked by it. (src: backend/internal/server/notify/templates.go#WarnBrokenTemplates) (test: backend/internal/server/notify/email_override_test.go#TestWarnBrokenTemplates_LogsEachOneAndNeverBlocks)
26. Mail that failed before a revert is not sent again. (spec: DESIGN.md, section "Notifications (v1)")
    > [!question] No test pins this. The outbox row is marked failed by the worker and is not reclaimed; the spec states the rule.

The HTML part

27. With no HTML saved anywhere (no header, footer or body HTML), every mail is a single `text/plain` part, as before. (src: backend/internal/server/notify/email.go#EmailDispatcher.compose) (test: backend/internal/server/notify/email_html_test.go#TestHTML_NoHTMLMeansTheSameMailAsBefore)
28. Once the header or the footer has HTML, every mail gets an HTML part. The condition is in `compose`: an HTML part is built when the template's own HTML, the saved header's HTML or the saved footer's HTML is set. A template with no HTML of its own has its text turned into paragraphs, and a header or footer with text but no HTML is carried into the HTML part as paragraphs too; such a text-only shell does not by itself make an HTML part. A template's own HTML makes that one mail multipart even when the shells have none. The mail is `multipart/alternative`, plain text first. (src: backend/internal/server/notify/email.go#EmailDispatcher.compose) (src: backend/internal/server/notify/email.go#EmailDispatcher.composeHTML) (src: backend/internal/server/notify/email.go#EmailDispatcher.renderShellHTML) (test: backend/internal/server/notify/email_html_all_test.go#TestHTMLAll_EveryMailGetsAnHTMLPartOnceTheShellHasHTML) (test: backend/internal/server/notify/email_html_test.go#TestHTML_TheMailIsMultipartAlternativeTextFirst)
29. The text part is always the separately edited text template. It is never generated from the HTML. (src: backend/internal/server/notify/email.go#EmailDispatcher.compose) (spec: DESIGN.md, section "Notifications (v1)")
30. HTML is rendered with `html/template`, so each value is escaped for its place. The guest fragment survives in the link. (src: backend/internal/server/notify/html_validate.go#RenderHTML) (test: backend/internal/server/notify/html_validate_test.go#TestRenderHTML_EscapesValuesInHTMLContext) (test: backend/internal/server/notify/email_html_test.go#TestHTML_TheGuestFragmentSurvivesInTheHref)
31. The HTML validator refuses an element outside its allow list, and names `script`, `iframe`, `frame`, `object`, `embed`, `form`, `input`, `button`, `select`, `textarea`, `base`, `link`, `meta`, `svg` and `math` by name. (src: backend/internal/server/notify/html_validate.go#ValidateHTML) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Table) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_RefusalNamesWhy)
32. Attributes are an allow list. `on*`, `srcdoc`, `formaction` and `xlink:href` are refused by name. An `href` must be `https:`, `http:` or `mailto:`, or exactly one link variable. Media attributes must be `https:`. (src: backend/internal/server/notify/html_validate.go#ValidateHTML) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_ALinkVariableIsAcceptedAsAHrefInEveryMail)
33. CSS containing a backslash, a comment, `expression`, `@import`, `javascript:`, `data:`, or a `url(` not followed by `https:` is refused. (src: backend/internal/server/notify/html_validate.go#ValidateHTML) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Table)
34. HTML comments, Outlook conditionals and processing instructions are refused, because `html/template` drops them silently. A template may appear only in text or as a whole `href`. A repeated attribute is refused. (src: backend/internal/server/notify/html_validate.go#ValidateHTML) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_TheTokenizerDropsARepeatedAttributeSoTheRawTagIsRead)
35. The HTML source is capped at 64 KiB. The header, body and footer together are capped at 100 KiB, measured with long links and the real site name. A save is checked against what it would join with. The joined HTML is checked again at send, after the join: over the cap, or markup the checker refuses in the bytes that would be sent, fails the mail permanently (`joinHTML`, which runs `checkRenderedHTML`). (src: backend/internal/server/notify/html_joined.go#CheckJoinedHTML) (src: backend/internal/server/notify/email.go#joinHTML) (test: backend/internal/server/notify/email_html_all_test.go#TestJoined_BigShellsPutEveryTemplateOver)
    > [!question] Closed from code: every link variable is measured at `worstURLBytes` (2,048 bytes) in `html_joined.go`, and the cap is `MaxRenderedHTMLBytes` (100 KiB). Whether the cited test exercises both is not checked.
36. A site name that would push a template over the joined cap is refused when it is saved, with `site_name_too_long_for_email`. (src: backend/internal/server/handler_admin_email_templates.go#Server.refuseSiteNameTooLongForEmail) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_ALongSiteNameThatWouldBreakAHeaderIsRefused)
37. A stored HTML part that is stale fails the mail the same way a stale text does. (test: backend/internal/server/notify/email_html_test.go#TestHTML_AStaleHTMLPartFailsTheMailPermanently) (test: backend/internal/server/notify/email_html_test.go#TestHTML_BrokenTemplatesIncludesAStaleHTMLPart)
38. The preview of a draft's HTML is shown in a sandboxed frame. No script runs in it, and remote images do not load there. (spec: DESIGN.md, section "Notifications (v1)")
    > [!question] The sandbox attributes are a frontend property. The page component is `frontend/src/pages/admin/settings/EmailTemplatesTab.tsx`, and no test was read that pins the sandbox.

## Edge cases

1. A body over 8 KiB is refused on save. (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveRefusesAHugeBody)
2. The caps are checked in bytes, as the constants name them. (src: backend/internal/server/notify/templates.go#MaxBodyBytes)
   > [!question] No test pins the byte count for a multi-byte body.
3. Saving a template to its default text deletes its row. (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SavingTheDefaultDeletesTheRow)
4. A save that leaves the joined size over 100 KiB is refused, and a revert or a smaller save of an over-cap combination is never refused. (test: backend/internal/server/notify/email_html_all_test.go#TestJoined_ARevertOrASmallerSaveIsNeverRefused)
5. A header with no HTML when the footer has HTML is converted to paragraphs, so the header's text is not lost. (test: backend/internal/server/notify/email_html_round3_test.go#TestHTMLAll_ATextOnlyHeaderIsNotLostWhenTheFooterHasHTML)
6. Text-only header and footer alone make no HTML part. (test: backend/internal/server/notify/email_html_round3_test.go#TestHTMLAll_TextOnlyShellsAloneStillMakeNoHTMLPart)
7. A link variable as the whole `href` is accepted in every mail. (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_ALinkVariableIsAcceptedAsAHrefInEveryMail)
8. A shell draft with a subject is refused with `the header has no subject` (or footer). A shell's body may be empty; a content template's subject may not be (a blank or spaces-only subject is refused). (src: backend/internal/server/notify/templates.go#ValidateTemplate) (src: backend/internal/server/notify/templates.go#checkText)

## Flows

Save and the live check:

```mermaid
sequenceDiagram
    participant A as Administrator (editor)
    participant P as POST preview
    participant S as PUT save
    participant DB as Override row (locked)
    participant AU as Audit
    A->>P: draft, 400 ms after the last keystroke
    P-->>A: valid or the problems, with line and column
    A->>S: save (disabled until the draft is valid)
    S->>DB: lock row, read previous
    S->>S: validate subject, body and HTML
    S->>S: joined size against stored header and footer
    alt refused
        S-->>A: 400 invalid_template
    else valid and not the bare default (differs, or has HTML)
        S->>DB: write row (html kept when key absent)
        S->>AU: email_template_saved (full text before and after)
    else equal to default and no HTML, over a stored row
        S->>DB: delete row
        S->>AU: email_template_saved (full text before and after)
    else equal to default and no HTML, over no row
        S-->>A: 200, nothing written
    end
```

Caption: the editor's check and the save, which repeats the check on the server. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate) (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePreviewEmailTemplate)

Note: the 400 ms debounce is the spec's figure for the editor; the frontend timing was not read.

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/admin/email-templates` | listEmailTemplates | Administrator, MFA, session only |
| GET | `/api/v1/admin/email-templates/{name}` | getEmailTemplate | Administrator, MFA, session only |
| PUT | `/api/v1/admin/email-templates/{name}` | saveEmailTemplate | Administrator, MFA, session only, recent proof of sign-in |
| DELETE | `/api/v1/admin/email-templates/{name}` | revertEmailTemplate | Administrator, MFA, session only |
| POST | `/api/v1/admin/email-templates/{name}/preview` | previewEmailTemplate | Administrator, MFA, session only |
| POST | `/api/v1/admin/email-templates/{name}/test` | testEmailTemplate | Administrator, MFA, session only |

The capability row and cell for each route are in [[capability-table]]. `DenyMachineCredentials` is applied to the whole group (src: backend/internal/server/routes.go#Server.adminRouter).

### MCP tools

None.

### UI

- `frontend/src/pages/admin/settings/EmailTemplatesSettingsPage.tsx`: the templates list, grouped.
- `frontend/src/pages/admin/settings/EmailTemplatesTab.tsx`: the editor for one template, with the live check and the test send.

![Email template editor for Ticket received, with subject, body and HTML fields, the variables, and the rendered preview](../../assets/screenshots/31-email-template-html.png)

*Screen: email template, HTML, signed in as Alex Rivera (admin), extras seed. Shot 31-email-template-html.png, captured at 886631b18f9b.*

![Email template editor with a red error under the HTML field, because the template uses a variable that is not available](../../assets/screenshots/32-email-template-refused.png)

*Screen: email template, refused, signed in as Alex Rivera (admin), extras seed. Shot 32-email-template-refused.png, captured at 886631b18f9b.*

## Configuration

No settings key is read here beyond the site name, which comes from Branding (see [[settings-keys]]). The send needs `SMTP_HOST` and `SMTP_FROM` and the links need `BASE_URL` (see [[notifications-and-email]] and [[env-vars]]).

## Events and audit

Audit actions, with their entity type `email_template` and the entity id `uuid.NewSHA1` of the OID namespace over the text `email_template:` plus the template name (src: backend/internal/server/handler_admin_email_templates.go#emailTemplateEntityID):

- `email_template_saved`: the full subject, body and HTML before and after (`template_name`, `template_subject`, `template_body`, `template_html`).
- `email_template_reverted`: the edited text as "before".
- `email_template_test_sent`: the template name only.

The audit view shows the `template_*` keys and hides the plain `subject` and `body` keys (src: backend/internal/server/handler_admin_email_templates.go#templateText) (spec: DESIGN.md, section "Notifications (v1)").

No webhook event is raised.

## Security notes

- A template gets no ticket content. Its variables are the five listed in Rule 3 and the site name, so text a requester wrote cannot reach a mail sent from the operator's domain (spec: DESIGN.md, section "Notifications (v1)").
- The template language is an allow list, not a function map, because `printf`, `call` and `index` are built in and `range` takes a count (src: backend/internal/server/notify/templates.go#walker).
- The HTML part is checked for what a browser would read, not only for what the source says (spec: DESIGN.md, section "Notifications (v1)"). Remote images are allowed, by the administrator's choice, and the audit records the HTML.
- A test send goes to the signed-in administrator only, so the route cannot be used to mail an arbitrary address (Rule 17).

## Tests that pin it

- `backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride`: with nothing edited, every mail is byte-identical.
- `backend/internal/server/notify/email_override_test.go#TestStale_ContentOverrideFailsPermanentlyAndNamesTheTemplate`: a stale edit fails the mail.
- `backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveStoresAndAuditsTheFullText`: the save and its audit entry.
- `backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendIsLimitedToFiveEveryTenMinutes`: the test-send limit.
- `backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Table`: the HTML allow list.
- `backend/internal/server/notify/email_html_test.go#TestHTML_TheMailIsMultipartAlternativeTextFirst`: the part order.

## Rebuild checklist

- [ ] C1 table listed and linked: `email_template_overrides` ([[data-notifications]]).
- [ ] C2 routes listed with operationId and who may call (table above).
- [ ] C3 MCP twins: none.
- [ ] C4 settings and environment variables linked (Configuration).
- [ ] C5 rules and edge cases numbered and cited (Rules 1-38, Edge cases 1-8).
- [ ] C6 audit actions listed (Events and audit).
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: [[adr-0019-settings-one-table]] for where settings live; the template rows are not settings.
- [ ] C10 open questions flagged below.
- [ ] C11 every fact a rebuilder needs is stated above, including the template table above Rule 1 (variables, default subjects and groups).
- [ ] Feature-specific: template variables list (the template table above Rule 1); the 27 content templates (the template table above Rule 1); the preview and test-send behaviour (Rules 16-19).

## Open questions

> [!question] Rules 19, 20, 26 and 38 are flagged in place.

The 2,048-byte link figure of the joined measure is `worstURLBytes` in `backend/internal/server/notify/html_joined.go` (see Rule 35).

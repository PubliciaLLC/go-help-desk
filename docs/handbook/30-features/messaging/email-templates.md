---
title: Email templates
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/notify/templates.go
  - backend/internal/server/notify/templates/**
  - backend/internal/server/notify/html_validate.go
  - backend/internal/server/notify/html_joined.go
  - backend/internal/server/notify/email.go
  - backend/internal/server/notify/cc_mail.go
  - backend/internal/server/handler_admin_email_templates.go
  - backend/internal/domain/emailtemplate/**
  - backend/internal/database/emailtemplatestore/**
  - backend/queries/email_templates.sql
  - frontend/src/pages/admin/settings/EmailTemplatesTab.tsx
  - frontend/src/pages/admin/settings/EmailTemplatesSettingsPage.tsx
design_sections:
  - Notifications (v1)
migrations: ["000057", "000058"]
openapi_tags: ["Admin: Email templates"]
aliases: [mail templates, email editor]
---
# Email templates

An administrator edits the wording of the help desk's mail under **Admin → System → Email → Templates**. The editor holds 31 content templates, plus a shared header and footer that wrap every mail. Each template can also have an HTML part. A template gets no ticket content: its variables are a tracking number, server-built links, a fixed SLA status phrase, and the site name. Edits are checked on save, and a stored edit that stops working fails the mail that needs it rather than falling back silently.

**Spec:** `DESIGN.md`, section "Notifications (v1)", under "Editable email templates" and "The HTML part" (#158). This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The rules for when each mail is sent and to whom are in [[notifications-and-email]]. The copy-recipient mails and their notice are in [[copy-recipients]]. The text of the three copy templates and the notice that follows them are described here only as far as the editor and the size check touch them.

## Scope

In: the template registry and the shipped text, the variables each template may use, the restricted template language, the size caps, the override rows, the list, read, save, revert, preview and test-send routes, which template each event uses and what link it is given, the HTML part and its validator, the joined-size check, the broken-template notice, how a copy's notice meets a template, the audit entries, and the editor page.

Out: when a mail is sent and to whom ([[notifications-and-email]]), the SLA alert's trigger ([[sla-tracking]]), the copy-recipient rules ([[copy-recipients]]), the guest link lifecycle ([[guest-access]]), and the outbox table and its retries ([[data-notifications]]).

## Concepts

- **Content template**: one of the 31 mails, each with a subject and a body. The subject is itself a template.
- **Shell**: the header or footer. It has no subject and no required link. Its one variable is the site name. Its default is empty.
- **Override**: an edited row in `email_template_overrides`. With no row, the shipped text is used.
- **Shipped text**: the default subject (a string in the registry) and the default body (the embedded file of the same name).
- **Required variables**: what the mail exists to deliver, the link first. Each must be printed at the top level of the body, not inside an `{{if}}`. Every content template requires its link; `account_created_password` also requires `Password` and `ExpiresAt`.
- **Broken template**: a stored override that no longer validates, or whose header, body and footer together are too large for the HTML part.
- **Copy notice**: the fixed paragraph a copy recipient's mail ends with. It is built in code and is not a template.

## Data

| Table | Role here | Data note |
|---|---|---|
| `email_template_overrides` | One row per edited template, keyed by name (the reserved names `_header` and `_footer` for the shells). Columns: `name` (`TEXT PRIMARY KEY`, `CHECK (name <> '')`), `subject` (`TEXT NOT NULL`, the empty string for a shell), `body` (`TEXT NOT NULL`, the plain-text part), `html` (nullable `TEXT`, added by 000058, `NULL` for no HTML part, no default), `updated_at` (`TIMESTAMPTZ NOT NULL DEFAULT now()`, set to `now()` by every upsert), `updated_by` (`UUID` referencing `users (id)` with `ON DELETE SET NULL`, so the text outlives the account). The database does not check `name` against the registry: a template added or retired in a later release needs no migration. | [[data-notifications]] |
| `audit_log` | `email_template_saved`, `email_template_reverted` and `email_template_test_sent` entries | [[data-audit]] |

(src: backend/internal/database/migrations/000057_email_template_overrides.up.sql:15) (src: backend/internal/database/migrations/000058_email_template_html.up.sql:12)

A row whose name is no longer in the registry is never read by a send, is left out of the broken list, and is not listed by the editor. (src: backend/internal/server/notify/templates.go#BrokenTemplatesFor) (test: backend/internal/server/notify/email_override_test.go#TestBrokenTemplates_ListsOnlyTheRowsThatFailValidation)

## Rules

The registry

The 31 editable content templates and the two shells, by row name (the registry key, the route parameter and, for a content template, the embedded file name `templates/<name>.tmpl`). The registry lists them in this order, which is the order the editor shows them within a group. Every content template's default subject is one of three shapes: a lead phrase that ends on `subjectRef` (`{{if .TrackingNumber}}[{{.TrackingNumber}}]{{else}}your ticket{{end}}`), `slaSubject` (`SLA alert on a ticket <who>: {{.SLAStatus}}` with ` [TrackingNumber]` appended when there is one), or a literal. The required link is `TicketURL` for the ticket mails; the account rows require their own link. Labels are the editor's list labels (src: backend/internal/server/notify/templates.go#contentDefs).

| # | Name | Label | Group | Default subject | Variables it may print |
|---|---|---|---|---|---|
| 1 | `ticket_created` | Ticket received | requester | `We have received ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 2 | `ticket_follow_up_created` | Follow-up ticket opened | requester | literal: `We have opened a follow-up ticket` plus ` [TrackingNumber]` when there is one | `TrackingNumber`, `TicketURL` |
| 3 | `ticket_replied` | New reply on a ticket | requester | `There is a new reply on ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 4 | `ticket_status_changed` | Ticket update (guest) | requester | `There is an update on ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 5 | `ticket_resolved` | Ticket resolved (guest) | requester | `We have resolved ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 6 | `ticket_reopened` | Ticket reopened (guest) | requester | `We have reopened ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 7 | `guest_link` | New guest link | requester | `Your link to ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 8 | `ticket_requester_changed` | Ticket moved to you | requester | literal: `A ticket has been moved to you` + tracking number | `TrackingNumber`, `TicketURL` |
| 9 | `ticket_cc_added` | Copied on a ticket | requester | `You have been copied on ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 10 | `ticket_cc_added_notice` | Copy recipient added | requester | `A copy recipient was added to ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 11 | `ticket_cc_added_notice_guest` | Copy recipient added (guest) | requester | `A copy recipient was added to ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 12 | `staff_assigned` | Assigned to you | staff | `A ticket is assigned to you: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 13 | `staff_assigned_group` | Assigned to your group | staff | `A ticket is assigned to your group: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 14 | `staff_assigned_follow` | Assigned, a ticket you follow | staff | `A ticket you follow is assigned: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 15 | `staff_requester_replied` | Requester replied | staff | `The requester replied on ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 16 | `staff_requester_replied_group` | Requester replied, your group | staff | `The requester replied on a ticket assigned to your group: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 17 | `staff_requester_replied_follow` | Requester replied, a ticket you follow | staff | `The requester replied on a ticket you follow: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 18 | `staff_reopened` | Reopened, assigned to you | staff | `A ticket assigned to you was reopened: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 19 | `staff_reopened_group` | Reopened, your group | staff | `A ticket assigned to your group was reopened: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 20 | `staff_reopened_follow` | Reopened, a ticket you follow | staff | `A ticket you follow was reopened: ` + `subjectRef` | `TrackingNumber`, `TicketURL` |
| 21 | `staff_sla_breached` | SLA breached, assigned to you | staff | `slaSubject` (assigned to you) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 22 | `staff_sla_breached_group` | SLA breached, your group | staff | `slaSubject` (assigned to your group) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 23 | `staff_sla_breached_follow` | SLA breached, a ticket you follow | staff | `slaSubject` (you follow) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 24 | `staff_sla_at_risk` | SLA at risk, assigned to you | staff | `slaSubject` (assigned to you) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 25 | `staff_sla_at_risk_group` | SLA at risk, your group | staff | `slaSubject` (assigned to your group) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 26 | `staff_sla_at_risk_follow` | SLA at risk, a ticket you follow | staff | `slaSubject` (you follow) | `TrackingNumber`, `TicketURL`, `SLAStatus` |
| 27 | `email_verification` | Verify your email address | account | literal: `Verify your email address` | `VerifyURL` |
| 28 | `password_reset` | Reset your password | account | literal: `Reset your password` | `ResetURL` |
| 29 | `account_created` | Account created (password) | account | literal: `Your account has been created` | `SignInURL` |
| 30 | `account_created_sso` | Account created (single sign-on) | account | literal: `Your account has been created` | `SignInURL` |
| 31 | `account_created_password` | Account created (temporary password) | account | literal: `Your account has been created` | `SignInURL`, `Password`, `ExpiresAt` |
| shell | `_header` | Header | shared | none (a shell has no subject) | `SiteName` |
| shell | `_footer` | Footer | shared | none (a shell has no subject) | `SiteName` |

The required link of rows 1 to 26 is `TicketURL`; row 27 requires `VerifyURL`, row 28 requires `ResetURL` rows 29 and 30 require `SignInURL`, and row 31 requires `SignInURL`, `Password` and `ExpiresAt`. The 31 content templates are rows 1 to 31: 11 requester, 15 staff (9 ticket mails and 6 SLA alerts), 5 account. The two shells are the last two rows. The shipped default body of every content template is listed under "Shipped default bodies" below.

1. The registry holds 31 content templates and two shells, the header and the footer, so the editor's list has 33 entries. The embedded files and the registry match one to one, and a registry entry with no embedded file stops the build of the registry with a panic. (src: backend/internal/server/notify/templates.go#Templates) (test: backend/internal/server/notify/templates_test.go#TestRegistry_HasTwentySevenContentTemplatesAndTwoShells) (test: backend/internal/server/notify/templates_test.go#TestRegistry_MatchesTheEmbeddedFiles) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_ListHasAllTwentyNineInGroups) (the two tests are now named TestRegistry_HasThirtyContentTemplatesAndTwoShells and TestEmailTemplates_ListHasAllThirtyTwoInGroups; the citations keep the names they had at verified_at)
2. The groups are requester (11 templates), staff (15: nine ticket mails and six SLA alerts), account (4: verification, password reset and the two account-created mails of the CSV import), and shared (the header and footer), in that order in the editor. (src: backend/internal/server/notify/templates.go#contentDefs) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_ListHasAllTwentyNineInGroups) (test: backend/internal/server/notify/templates_test.go#TestRegistry_VariableSetsArePinned)
3. A template may print only the variables its registry entry lists. Requester and staff ticket mails may print `TrackingNumber` and `TicketURL`. SLA mails add `SLAStatus`. Verification prints `VerifyURL`, reset prints `ResetURL`, account created prints `SignInURL`, and the shells print `SiteName`. The registry and a test pin the sets; a template's data is a string-only map, so no ticket field can reach it. (src: backend/internal/server/notify/templates.go#Variable) (src: backend/internal/server/notify/templates.go#TemplateDef) (test: backend/internal/server/notify/templates_test.go#TestRegistry_VariableSetsArePinned) (test: backend/internal/server/notify/templates_test.go#TestRegistry_TheViewBuiltPerEventHasExactlyTheAllowedKeys)
4. The editor shows each variable with the description below, and the live check, the preview and the test send use the sample value below. The save-time check uses base `https://help.example.com` and prefix `GHD`; the preview and the test send use `BASE_URL` and the configured ticket prefix. A sample link carries no live credential, so a test mail cannot be a way in. (src: backend/internal/server/notify/templates.go#SampleVars) (src: backend/internal/server/notify/templates.go#varTicket) (test: backend/internal/server/notify/templates_test.go#TestSampleVars_AreSafeToMail) (test: backend/internal/server/notify/staff_sla_test.go#TestSampleVars_SLAStatusIsOneOfTheEight)

    | Variable | Description shown | Sample value |
    |---|---|---|
    | `TrackingNumber` | The ticket's tracking number, such as GHD-2026-000042. It can be empty. | the ticket prefix, the current year and sequence 42 (`GHD-<year>-000042` with the default prefix) |
    | `TicketURL` | The link to the ticket. For a guest it is their own link, and it replaces any earlier one. | `<base>/tickets/00000000-0000-0000-0000-000000000000` |
    | `VerifyURL` | The link that verifies the address and activates the account. | `<base>/verify-email#token=sample-not-a-real-link` |
    | `ResetURL` | The link that lets the person choose a new password. | `<base>/reset-password#token=sample-not-a-real-link` |
    | `SiteName` | The help desk's name from System → Branding. | `Go Help Desk` (the preview and the test send replace it with the real name) |
    | `SLAStatus` | Which SLA targets breached or are at risk, in words, such as: Response breached; resolution at risk. | `Response breached; resolution at risk` |
5. `SLAStatus` is one of eight fixed phrases the server builds from which targets are breached and which are at risk, never ticket text: `Response breached`, `Resolution breached`, `Response and resolution breached`, `Response breached; resolution at risk`, `Resolution breached; response at risk`, `Response at risk`, `Resolution at risk`, `Response and resolution at risk`. A list that names something other than the two targets, a target in both lists, or no alert at all is not a status, and the mail is not sent. (src: backend/internal/server/notify/email.go#slaStatus) (test: backend/internal/server/notify/staff_sla_test.go#TestSLAStatus_EightStrings) (test: backend/internal/server/notify/staff_sla_test.go#TestSLAStatus_NothingElseIsAStatus) (test: backend/internal/server/notify/staff_sla_test.go#TestEventToEmail_SLAStaffMailNeedsAnAlert)
6. The required link must be printed at the top level of the body, not inside an `{{if}}`. The shells have no required link. The subject needs none. (src: backend/internal/server/notify/templates.go#TemplateDef) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveRefusesWhatTheValidatorRefuses) (test: backend/internal/server/notify/templates_test.go#TestRegistry_EveryContentTemplateRequiresItsLink)
7. The template language is `text/template` restricted to words, `{{.Name}}` for a listed variable, and `{{if .Name}}…{{else}}…{{end}}`. The parse tree is walked and any other construct is refused with its line and column, because a function map cannot remove `printf`, `call` or `index`, and `{{range 1000000000}}` is legal in current Go. A text template with `missingkey=error` and an empty function map renders what passes. (src: backend/internal/server/notify/templates.go#ValidateTemplate) (src: backend/internal/server/notify/templates.go#walker) (src: backend/internal/server/notify/templates.go#execute) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/server/notify/templates_test.go#TestValidate_BodyTable)
8. A field is checked in this order and reports at most one error, the first: valid UTF-8; no NUL byte; size in bytes; for a subject, one line and not blank; an empty shell body passes at once; the text parses as exactly one template; only allowed nodes are in the tree; for a content body, the required link is present at the top level; and the text renders against the sample data. The subject and the body are checked in one pass, so the editor can mark both. Positions are 1-based and the column counts characters, not bytes; an error with no place in the text (a length, say) has line and column 0. (src: backend/internal/server/notify/templates.go#checkText) (src: backend/internal/server/notify/templates.go#ValidateTemplate) (src: backend/internal/server/notify/templates.go#lineCol) (test: backend/internal/server/notify/templates_test.go#TestValidate_ReportsBothFields) (test: backend/internal/server/notify/templates_test.go#TestValidate_ColumnCountsCharactersNotBytes)
9. The text refusals, with the message each one carries (the field name, the line and the column are added by the error type), are listed below. A parser error carries the parser's own wording after its line prefix is removed. (src: backend/internal/server/notify/templates.go#checkText) (src: backend/internal/server/notify/templates.go#walker) (src: backend/internal/server/notify/templates.go#locateParseError) (test: backend/internal/server/notify/templates_test.go#TestValidate_BodyTable) (test: backend/internal/server/notify/templates_test.go#TestShell_HeaderAndFooterRules)

    | Cause | Message |
    |---|---|
    | not UTF-8 | `must be valid UTF-8` |
    | a NUL byte | `must not contain a NUL byte` |
    | over the cap | `is <n> bytes; the limit is <cap>` |
    | a line break in a subject | `must be one line` |
    | a blank subject | `cannot be empty` |
    | a subject on a shell | `the header has no subject` (or `the footer has no subject`) |
    | `{{define}}` or `{{block}}` | `{{define}} and {{block}} are not allowed` |
    | `{{range}}`, `{{with}}`, `{{template}}`, `{{break}}`, `{{continue}}` | `{{range}} is not allowed` (and likewise for the other four) |
    | a variable declaration | `variables ($x) are not allowed` |
    | a pipe | `pipes (\|) are not allowed` |
    | a function call | `the function <name> is not allowed; templates have no functions` |
    | anything but one variable | `only a variable such as {{.<first variable>}} is allowed here` |
    | a nested field such as `.Ticket.Subject` | `.<Ticket.Subject> is not allowed; templates only get the variables listed beside the editor, never nested data` |
    | a variable the template does not have | `.<Name> is not available in this template; the variables are <.A, .B>` |
    | any other node | `this is not allowed in a template` |
    | a missing required link | `must include {{.<Required>}} outside any {{if}}; without it the person cannot reach the link` |
    | an unclosed `{{if}}` | `unexpected end of the text: an {{if}} is missing its {{end}}` |
10. Caps: body 8 KiB (8192 bytes), subject 200 bytes on one line, rendered text output 64 KiB (`the result is longer than 64 KiB`). A body of exactly the cap passes and one byte more is refused; the same holds for a subject. A subject that renders with a CR or LF in it is refused at render with `the subject came out with a line break in it`, because a line break in a subject is a header break. (src: backend/internal/server/notify/templates.go#MaxBodyBytes) (src: backend/internal/server/notify/templates.go#MaxSubjectBytes) (src: backend/internal/server/notify/templates.go#MaxRenderedBytes) (src: backend/internal/server/notify/templates.go#RenderTemplate) (test: backend/internal/server/notify/templates_test.go#TestValidate_Caps) (test: backend/internal/server/notify/templates_test.go#TestRender_RefusesALineBreakInTheRenderedSubject) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveRefusesAHugeBody)
11. A default subject is itself a template, and the default body is the embedded file of the same name, so the default the editor shows is the text an unedited install sends. Every default passes its own validator and renders as the file. (src: backend/internal/server/notify/templates.go#Templates) (test: backend/internal/server/notify/templates_test.go#TestRegistry_EveryDefaultPassesAndRendersAsTheFile)

Which mail uses which template, and what it is given

12. The template for a mail is chosen from the event's type and flags, as the table below says (the first column is the event type, the second the template or templates). An event with no template there sends nothing. A copy's mail about a change reuses the change's own requester template. (src: backend/internal/server/notify/email.go#emailTemplateFor) (src: backend/internal/server/notify/email.go#EmailDispatcher.SendVerificationEmail) (src: backend/internal/server/notify/email.go#EmailDispatcher.SendPasswordResetEmail) (test: backend/internal/server/notify/email_test.go#TestEventToEmail_UsesTheEventFieldsNotThePayload) (test: backend/internal/server/notify/staff_sla_test.go#TestEventToEmail_SLAStaffMail)

    | Event | Template |
    |---|---|
    | `ticket.created` | `ticket_created`; `ticket_follow_up_created` when the event is flagged as a follow-up |
    | `ticket.replied` | `ticket_replied` |
    | `ticket.status_changed` | `ticket_status_changed` |
    | `ticket.resolved` | `ticket_resolved` |
    | `ticket.reopened` | `ticket_reopened` |
    | `guest.link_resent` | `guest_link` |
    | `ticket.requester_changed` | `ticket_requester_changed`, to the new requester only, once (#1124) |
    | `ticket.cc_added` | `ticket_cc_added_notice_guest` when the event notifies the requester and the requester is a guest; `ticket_cc_added_notice` when it notifies the requester; otherwise `ticket_cc_added`, the mail to the copy |
    | `staff.assigned`, `staff.requester_replied`, `staff.reopened`, `staff.sla_breached`, `staff.sla_at_risk` | `staff_assigned`, `staff_requester_replied`, `staff_reopened`, `staff_sla_breached`, `staff_sla_at_risk`, with `_group` added when the staff reason is the group switch and `_follow` when it is the follow switch |
    | a signup (`SendVerificationEmail`) | `email_verification` |
    | a password-reset request (`SendPasswordResetEmail`) | `password_reset` |
    | `account.created` (`SendAccountCreatedEmail`, #876) | `account_created`, whose `SignInURL` is `BASE_URL` plus `/forgot-password`, or `account_created_sso` for a single sign-on account, or `account_created_password` for a temporary password (`SendAccountPasswordEmail`), the `SignInURL` of both being `BASE_URL` plus `/login`. With email off these fail and are kept, not dropped |
13. The data a ticket mail is given is two strings built from the event, never from its payload: `TrackingNumber` (the persisted ticket's number, possibly empty) and `TicketURL`, which is `BASE_URL` without a trailing slash plus a path. The path is `/tickets/<ticket id>`; or `/g#<token>` when the event carries a guest token and the mail is not a staff mail (the token rides in the URL fragment, which no server receives, and a staff mail never carries a guest credential); or `/track` for the copy notice to a guest requester, which asks for a fresh link and so does not rotate the one the guest holds. An SLA mail adds `SLAStatus`. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (src: backend/internal/server/notify/email.go#isStaffMail) (test: backend/internal/server/notify/email_injection_test.go#TestEmail_WithoutATokenTheLinkIsTheTicketID) (test: backend/internal/server/notify/cc_mail_test.go#TestCCNotice_GuestRequesterIsSentTheRequestPage) (test: backend/internal/server/notify/email_test.go#TestEventToEmail_UsesTheEventFieldsNotThePayload)
14. The signup and reset mails are given one link each: `VerifyURL` is the caller's base URL plus `/verify-email#token=<token>`, and `ResetURL` is the base URL plus `/reset-password#token=<token>`. The base URL is the `BASE_URL` the registration and password-reset services are wired with, not a value from a request. (src: backend/internal/server/notify/email.go#EmailDispatcher.SendVerificationEmail) (src: backend/internal/server/notify/email.go#EmailDispatcher.SendPasswordResetEmail) (test: backend/internal/server/notify/password_reset_test.go#TestSendPasswordResetEmail_LinkComesFromConfigNotTheRequest) (test: backend/internal/server/notify/email_injection_test.go#TestEmail_VerificationLinkComesFromConfigNotTheRequest)
15. An event with no recipient sends nothing, and the address is never taken from the payload. A missing tracking number costs the subject its reference (`your ticket`, or no bracket in the follow-up subject), not the mail. A mail is also not sent when email is off (`SMTP_HOST` and `SMTP_FROM` unset: `Dispatch` returns nil). (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (src: backend/internal/server/notify/email.go#EmailDispatcher.sendAccountMail) (test: backend/internal/server/notify/email_test.go#TestEventToEmail_WithoutARecipientSendsNothing) (test: backend/internal/server/notify/email_test.go#TestEventToEmail_WithoutATrackingNumberStillSends)
16. The message is built by `sendMessageWith`: `From` is the parsed From address in force (`SMTP_FROM`, or the saved server's), `To` is the bare address only (never a display name, so no text of a requester's choosing lands in a header), `Subject` has CR and LF replaced by spaces (ASCII is then sent as it is; anything else as RFC 2047 encoded words, folded one word to a line), then `Date`, then `Message-ID` (48 random hex characters at the domain of the `From` address), then any extra server-made header lines, then `MIME-Version: 1.0`. With no HTML part the body is one `text/plain; charset=utf-8` part, quoted-printable. With one, it is `multipart/alternative` with a random 24-byte hex boundary, `text/plain` first and `text/html` last (the last part is the one a client prefers), each quoted-printable, closed by the delimiter. One delivery has a 20-second timeout, and a password is never sent without TLS. The SMTP rules are in [[notifications-and-email]]. (src: backend/internal/server/notify/email.go#EmailDispatcher.sendMessageWith) (src: backend/internal/server/notify/email.go#sendMail) (src: backend/internal/server/notify/email.go#smtpTimeout) (test: backend/internal/server/notify/email_html_test.go#TestHTML_TheMailIsMultipartAlternativeTextFirst) (test: backend/internal/server/notify/email_html_test.go#TestHTML_TheBoundaryIsRandomPerMail) A send succeeds once the relay has accepted the message; a failed `QUIT` after that is ignored. `email_headers_test.go` pins the two headers, the subject encoding and the ignored `QUIT`.

Storage and the shipped text

17. No row means the shipped text. Saving text equal to the default deletes the row only when there is no HTML: a save of the default subject and body with an HTML part (sent, or kept because the `html` key is absent and the stored row has HTML) keeps the row, because there is no default HTML. Reverting deletes the row. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate) (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update) (src: backend/internal/domain/emailtemplate/emailtemplate.go#Override) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SavingTheDefaultDeletesTheRow) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_AnAbsentKeyWithTheDefaultTextStillKeepsTheRowBecauseOfItsHTML) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_RevertDeletesIsIdempotentAndAuditsOnce)
18. The header and footer are stored in the same table under `_header` and `_footer`. They default to empty, and they are placed around the body verbatim, with no separator added. With nothing edited, every mail is byte-identical to the mail before the editor existed: the golden files under `backend/internal/server/notify/testdata/golden` hold the whole MIME message of each case they cover, and a stored header or footer row that is empty changes nothing. (src: backend/internal/server/notify/templates.go#NameHeader) (src: backend/internal/server/notify/email.go#EmailDispatcher.compose) (test: backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride) (test: backend/internal/server/notify/email_override_test.go#TestShell_EmptyRowsAreIdenticalMail)
19. A send reads the rows it needs in one primary-key lookup (the template, `_header` and `_footer`), with no cache, so replicas agree. A failed read is returned to the worker as it is and is not permanent, so the send is retried; the mail never falls back to the default text. (src: backend/internal/server/notify/email.go#EmailDispatcher.storedOverrides) (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.Overrides) (test: backend/internal/server/notify/email_override_test.go#TestOverride_OneLookupPerMail) (test: backend/internal/server/notify/email_override_test.go#TestOverrideReadError_IsRetriedNotPermanent)
20. An unedited template is rendered from the compiled default, and an edited one is validated and rendered at send. A compiled default that fails to render fails the mail permanently (`rendering <name>.tmpl: ... permanent delivery error`) instead of dropping it. (src: backend/internal/server/notify/email.go#EmailDispatcher.compose)
    > [!question] No test pins this.
21. There is no version table. The audit log holds the history. (spec: DESIGN.md, section "Notifications (v1)")

Saving, reverting, previewing and testing

22. Every template route reads a JSON body through the shared decoder: no body is `400 bad_request` (`a JSON body is required`), a type other than `application/json` is `415 unsupported_media_type`, a body over 1 MiB is `413 request_too_large`, an unknown field is `400 unknown_field` (`unknown field "<name>"`), and a value of the wrong type is `400 bad_request` naming the field. The three keys are `subject`, `body` and `html`, each optional, so a client can tell "not sent" from "empty". An unknown template name is `404 not_found` (`no such email template`). (src: backend/internal/server/respond.go#decodeJSON) (src: backend/internal/server/handler_admin_email_templates.go#templateDraft) (src: backend/internal/server/handler_admin_email_templates.go#templateFromPath) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_UnknownNameIs404) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendGoesOnlyToTheSignedInAdmin)
23. A save validates the subject, the body and the HTML together, then checks that the joined header, body and footer fit (rule 51). A refusal is `400 invalid_template`; the envelope's `message` is the first problem as text, and `field`, `line`, `col` and `errors` (every problem, at most one per field) are alongside it. Nothing is rewritten, nothing is stored and no audit entry is written. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate) (src: backend/internal/server/handler_admin_email_templates.go#invalidTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveRefusesWhatTheValidatorRefuses) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveReportsBothBadFields) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_SaveRefusesWhatTheValidatorRefuses)
24. A save with the `html` key absent keeps the stored HTML. An explicit empty `html` removes it. The merge is decided inside the save's transaction, under the row's lock (rule 64), so two saves cannot bring back HTML the other removed. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate) (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_AnAbsentHTMLKeyKeepsTheStoredHTMLAndAnEmptyOneClearsIt)
25. A save writes `email_template_saved` in the same transaction as the row. Its entry holds the full subject, body and HTML before and after; for a first edit "before" is the default subject, the default body and no HTML. The entry is written also when the save deletes the row (a return to the default), and a save of the default over no row writes nothing and still answers 200 with the unedited detail. The save answers `200` with the same detail a read returns, and `updated_by` is the signed-in administrator. (src: backend/internal/server/handler_admin_email_templates.go#templateText) (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveStoresAndAuditsTheFullText) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SavingTheDefaultDeletesTheRow) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_AuditKeepsTheFullHTMLBeforeAndAfter)
26. A revert answers `204`, deletes the row and writes `email_template_reverted` with the edited text as "before" and no "after". Reverting a template with no row answers `204`, writes nothing and changes nothing. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleRevertEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_RevertDeletesIsIdempotentAndAuditsOnce)
27. Preview answers `200` for a draft, valid or not. A draft with problems answers `{"valid": false, "errors": [...]}` with every problem, including a draft whose HTML would come to more than the size limit once joined with the saved header and footer (measured as in rule 51). A valid draft is rendered with sample data inside the saved header and footer and answers `{"valid": true, "errors": [], "subject", "body", "html"}`, where `html` is empty when the mail would have no HTML part. The draft of a shell is shown around a sample `ticket_created` mail, and `SiteName` is the real name. Nothing is stored or sent. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePreviewEmailTemplate) (src: backend/internal/server/notify/email.go#EmailDispatcher.PreviewDraftHTML) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_PreviewRendersSampleDataAndSendsNothing) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_PreviewValidatesBothFieldsWithoutStoring) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_PreviewOfAnOverCapDraftIsInvalid) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_PreviewOfAHeaderShowsItAroundASampleMail)
28. A test send goes to the signed-in administrator's own address and only there: the request has no recipient field, and a request that names `to`, `recipient` or `email` is refused `400 unknown_field` before anything is sent. Its subject begins `[Test] `. The audit entry `email_template_test_sent` records the template name and never the address. A request with neither `subject` nor `body` sends the saved subject and body; a request with no `html` key sends the saved HTML. A request that names only one of `subject` and `body` takes the other as empty, so a content template is refused for a missing link. The audit entry is best effort and is written outside any transaction, unlike a save's entry. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (src: backend/internal/server/notify/email.go#EmailDispatcher.SendTest) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendGoesOnlyToTheSignedInAdmin) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendOfTheSavedTextWhenNoDraftIsGiven) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_TestSendOfTheSavedTemplateCarriesItsHTML) (test: backend/internal/server/notify/email_override_test.go#TestSendTest_PrependsTestToTheSubjectAndSendsToTheGivenAddress)
29. A test send is limited to five per administrator in ten minutes, answered `429 rate_limited` with a `Retry-After` of at most 600 seconds. The limiter is named `template-test`, is keyed by the administrator's user id, and counts in the database. (src: backend/internal/server/handler_admin_email_templates.go#templateTestsPerWindow) (src: backend/internal/server/server.go#Server.templateTestLimiter) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendIsLimitedToFiveEveryTenMinutes)
30. The test route answers in this order: `404` for an unknown name; `503 email_not_configured` when email is off (before the body is read); the body decode refusals; a read of the saved text when the draft leaves something out (a failed read goes to the generic error handler); the administrator's own account (a failed read goes to the generic error handler); the render of the draft inside the saved header and footer, where a saved header or footer that no longer renders is asked for first and answers `409 template_broken` (rule 67), then text that does not validate answers `400 invalid_template` (whether the text is the draft or, when the request gives none, the saved text), and any other failure (a failed read of the stored rows) goes to the generic error handler as `500 internal_error`; then the count against the limit; then the send, where `SendTest` checks again that email is on and answers `503 email_not_configured` if it is not (a second guard in the sender; the limiter charge is already spent by then), and an SMTP failure answers `502 send_failed` with the SMTP error as the message; then the audit entry; then `200 {"sent": true}`. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendWithEmailOffIs503) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendRefusesAnInvalidDraft) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendReturnsTheSMTPError) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_TestSendRefusesInvalidHTML) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_ABrokenSavedShellIsNotBlamedOnTheDraft) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_AFailedReadOfTheOverridesIsA500)
31. A test send counts against the limit before it sends, and the count is not given back when the send fails. A refused draft, or email being off, answers before the count and spends no slot. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate)
    > [!question] No test pins this.
32. The template routes are session-only. An API key or OAuth client is refused with `403` on every template route, on top of the administrator role and MFA; staff and requester sessions are `403` and no credential is `401`. `PUT` also needs a recent proof of sign-in. The group also holds the `settings` scope check, which a machine credential would meet first. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_OnlyASignedInAdministrator) (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix)

Stale and broken templates

33. A stored override that no longer validates fails every mail that uses it, with a permanent error that is not retried, and is not replaced by the default. Its text is `email template "<label>": your edited version does not work with this release (<reason>); revert it under Admin, Email templates`, which names the template and holds no address. (src: backend/internal/server/notify/email.go#staleTemplateError) (src: backend/internal/server/notify/email.go#EmailDispatcher.compose) (test: backend/internal/server/notify/email_override_test.go#TestStale_ContentOverrideFailsPermanentlyAndNamesTheTemplate) (test: backend/internal/server/notify/email_override_test.go#TestStale_ADeadVariableFailsTheMail)
34. A broken header or footer fails every mail. The footer's error names the footer. (src: backend/internal/server/notify/email.go#EmailDispatcher.renderShell) (test: backend/internal/server/notify/email_override_test.go#TestStale_ABrokenHeaderFailsEveryMail) (test: backend/internal/server/notify/email_override_test.go#TestStale_ABrokenFooterNamesTheFooter)
35. The worker fails a row at once on a permanent error (`ErrPermanent`) and retries any other error on its schedule until it runs out of attempts. A failed row is never claimed again. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (src: backend/queries/outbox.sql:23) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestRetryFailDelete)
36. The broken templates are listed live in `GET /api/v1/admin/security-warnings`, under `email.broken_templates` (each with `name`, `label`, `reason` and `updated_at`), computed from the stored rows on every request so that a revert clears the notice at once on every replica. The list holds a row that fails the text check or the HTML check, and a combination of header, body and footer that is over the joined cap; a read failure reports nothing. The admin banner shows a red notice for each with a one-click "Revert to default" (it asks nothing; the text stays in the audit log) and an "Edit" link to `/admin/settings/email/templates?t=<name>`. (src: backend/internal/server/notify/templates.go#BrokenTemplatesFor) (src: backend/internal/server/handler_admin_email_templates.go#Server.brokenTemplates) (src: backend/internal/server/handler_admin_settings.go#emailStatus) (src: frontend/src/components/InsecureConfigBanner.tsx#BrokenTemplateNotice) (test: backend/internal/server/notify/email_override_test.go#TestBrokenTemplates_ListsOnlyTheRowsThatFailValidation) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_AStaleOverrideIsListedAsBroken) (test: frontend/src/components/InsecureConfigBanner.templates.test.tsx#"reverts with one click, no confirmation, and asks again for the warnings") (test: frontend/src/components/InsecureConfigBanner.templates.test.tsx#"has an Edit link to that template")
37. At startup, each broken template is logged as a warning (`an edited email template does not work with this release, so mail that uses it fails; revert it under Admin, Email templates`, with the template name, label and reason). Startup is never blocked by it, and a failure to read the rows is logged and counts as none. (src: backend/internal/server/notify/templates.go#WarnBrokenTemplates) (test: backend/internal/server/notify/email_override_test.go#TestWarnBrokenTemplates_LogsEachOneAndNeverBlocks) (test: backend/internal/server/notify/email_override_test.go#TestWarnBrokenTemplates_AReadFailureIsLoggedNotFatal)
38. Mail that failed before a revert is not sent again by itself. A revert changes no outbox row. An administrator can queue failed ticket and account-created mail again (`POST /admin/email/resend-failed`, [[events-and-outbox]] rule 24). A row that is still retrying is sent with the reverted text. (src: backend/queries/outbox.sql:53) (src: backend/internal/server/handler_admin_email_templates.go#Server.handleRevertEmailTemplate) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestRetryFailDelete) (spec: DESIGN.md, section "Notifications (v1)")

The HTML part

39. With no HTML saved anywhere (no header, footer or body HTML), every mail is a single `text/plain` part, as before. (src: backend/internal/server/notify/email.go#EmailDispatcher.compose) (test: backend/internal/server/notify/email_html_test.go#TestHTML_NoHTMLMeansTheSameMailAsBefore)
40. Once the header or the footer has HTML, every mail gets an HTML part. The condition is in `compose`: an HTML part is built when the template's own HTML, the saved header's HTML or the saved footer's HTML is set. A template with no HTML of its own has its text turned into paragraphs, and a header or footer with text but no HTML is carried into the HTML part as paragraphs too; such a text-only shell does not by itself make an HTML part. A template's own HTML makes that one mail multipart even when the shells have none. The mail is `multipart/alternative`, plain text first. (src: backend/internal/server/notify/email.go#EmailDispatcher.compose) (src: backend/internal/server/notify/email.go#EmailDispatcher.composeHTML) (src: backend/internal/server/notify/email.go#EmailDispatcher.renderShellHTML) (test: backend/internal/server/notify/email_html_all_test.go#TestHTMLAll_EveryMailGetsAnHTMLPartOnceTheShellHasHTML) (test: backend/internal/server/notify/email_html_all_test.go#TestHTMLAll_JustOneOfTheTwoIsEnough) (test: backend/internal/server/notify/email_html_test.go#TestHTML_TheMailIsMultipartAlternativeTextFirst)
41. The text part is always the separately edited text template, with the text header and footer around it. It is never generated from the HTML. The HTML part is the header's HTML, then the template's, then the footer's, joined with nothing between. (src: backend/internal/server/notify/email.go#EmailDispatcher.compose) (src: backend/internal/server/notify/email.go#joinHTML) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/server/notify/email_html_test.go#TestHTML_TheShellWrapsTheHTMLPartAndTheTextShellWrapsTheTextPart)
42. A text turned into HTML becomes a `<p>` for each blank-line-separated block, a `<br>` plus newline for each line break inside a block, no paragraph for leading or trailing blank lines, and each link variable written as `<a href="{{.X}}">{{.X}}</a>`. The text is HTML-escaped and each `{` and `}` is written as `&#123;` and `&#125;` (a brace next to an action would make `{{{`, which does not parse); each `{{.Name}}` and each `{{if}}` is kept as an action so `html/template` escapes the value where it lands. A text that does not parse cannot be converted, and that is a refusal or a broken template, never a size of 0. (src: backend/internal/server/notify/html_joined.go#htmlFromText) (src: backend/internal/server/notify/html_joined.go#htmlescape) (test: backend/internal/server/notify/email_html_all_test.go#TestHTMLFromText_Shape) (test: backend/internal/server/notify/email_html_round3_test.go#TestHTMLFromText_BracesInTheTextAreLiteral) (test: backend/internal/server/notify/email_html_round3_test.go#TestJoined_ATextThatCannotBecomeHTMLIsARefusalNotZeroBytes)
43. HTML is rendered with `html/template`, so each value is escaped for its place. The guest fragment survives in the link. A value that is not a web address in an `href` is neutralised. (src: backend/internal/server/notify/html_validate.go#RenderHTML) (src: backend/internal/server/notify/html_validate.go#executeHTML) (test: backend/internal/server/notify/html_validate_test.go#TestRenderHTML_EscapesValuesInHTMLContext) (test: backend/internal/server/notify/html_validate_test.go#TestRenderHTML_AHrefValueThatIsNotAWebAddressIsNeutralised) (test: backend/internal/server/notify/email_html_test.go#TestHTML_TheGuestFragmentSurvivesInTheHref)
44. The HTML source is checked in this order, and the first problem is reported by position: valid UTF-8, no NUL byte, at most 64 KiB (`is <n> bytes; the limit is 65536`), the same allowed template nodes as the text part, the markup, the required link (a content template must print its link variable outside any `{{if}}`, as text or as the whole `href` of a link; a shell needs none), a render against the sample data, and finally the same markup check on the rendered bytes (`the HTML that would be sent is refused: ...`). Empty source means no HTML part and is always fine. The markup is read with `golang.org/x/net/html`; each list of nodes (the top level, each `{{if}}` branch) is read on its own with each action stood in for by a private-use character, and must come out whole, so no branch can finish a tag another began. (src: backend/internal/server/notify/html_validate.go#ValidateHTML) (src: backend/internal/server/notify/html_validate.go#checkHTML) (src: backend/internal/server/notify/html_validate.go#htmlCheck) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Table) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Caps) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_ReportsTheEarliestProblem) (test: backend/internal/server/notify/html_validate_test.go#TestCheckRenderedHTML_IsTheSameCheckOnTheFinalBytes)
45. The validator refuses an element outside its allow list. The allow list is 49 elements: `html`, `head`, `body`, `style`, `table`, `thead`, `tbody`, `tfoot`, `tr`, `td`, `th`, `caption`, `colgroup`, `col`, `div`, `p`, `span`, `a`, `img`, `br`, `hr`, `h1` to `h6`, `ul`, `ol`, `li`, `dl`, `dt`, `dd`, `b`, `strong`, `i`, `em`, `u`, `s`, `small`, `big`, `sub`, `sup`, `center`, `font`, `blockquote`, `pre`, `code`, `abbr`. It names `script`, `iframe`, `frame`, `object`, `embed`, `form`, `input`, `button`, `select`, `textarea`, `base`, `link`, `meta`, `svg` and `math` by name, each with its own reason (the refusal reads `<script> is not allowed: ...`). Any other element reads `<x> is not allowed: email clients do not show it reliably; use tables, div, p, span, a, img, headings or lists`. (src: backend/internal/server/notify/html_validate.go#allowedElements) (src: backend/internal/server/notify/html_validate.go#refusedElements) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Table) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_RefusalNamesWhy)
46. Attributes are an allow list of 43 names plus the `aria-*` family: `class`, `id`, `style`, `title`, `lang`, `dir`, `role`, `align`, `valign`, `width`, `height`, `bgcolor`, `color`, `border`, `cellpadding`, `cellspacing`, `colspan`, `rowspan`, `nowrap`, `face`, `size`, `alt`, `target`, `rel`, `type`, `start`, `summary`, `scope`, `headers`, `abbr`, `hspace`, `vspace`, `span`, `xmlns`, and the URL-bearing `href`, `src`, `srcset`, `background`, `lowsrc`, `dynsrc`, `ping`, `cite`, `longdesc`. Names must be letters, digits and hyphens. `on*`, `srcdoc`, `formaction` and `xlink:href` are refused by name. An `href` must start `https:`, `http:` or `mailto:` (read the way a browser reads it: character references decoded, tabs and line breaks dropped, leading control characters and spaces trimmed) or be exactly one link variable (`TicketURL`, `VerifyURL` or `ResetURL`; any other variable as a whole `href` is refused). The other eight URL attributes (`src`, `srcset` for every candidate, `background`, `lowsrc`, `dynsrc`, `ping`, `cite`, `longdesc`) must be `https:`. (src: backend/internal/server/notify/html_validate.go#allowedAttributes) (src: backend/internal/server/notify/html_validate.go#httpsOnly) (src: backend/internal/server/notify/html_validate.go#linkVariables) (src: backend/internal/server/notify/html_validate.go#urlHasScheme) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_ALinkVariableIsAcceptedAsAHrefInEveryMail) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Table)
47. CSS (a `style` attribute value, or the text of a `<style>` block, which stay allowed) is refused when, matched on the lower-cased text, it holds a control or replacement character (an entity such as `&#x0;` decodes to one), a comment `/*`, a backslash, any of `expression`, `behavior`, `-moz-binding`, `@import`, `javascript:`, `vbscript:`, `data:`, `image-set(`, `image(`, `src(`, `cross-fade(` or `progid:`, or any `url(` not followed, after optional white space and quotes, by `https:`. A template action is not allowed inside `<style>`. A self-closing `<style/>` is read as an open `<style>`, because browsers read what follows as CSS. (src: backend/internal/server/notify/html_validate.go#checkCSS) (src: backend/internal/server/notify/html_validate.go#cssRefusals) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Table)
48. HTML comments, Outlook conditionals and processing instructions are refused, because `html/template` drops them silently; a note to oneself is `{{/* */}}`. A template action may appear only in text or as a whole `href`; never in a tag, an attribute name, a comment or a `<style>`. A literal `<` in text is written `&lt;`. A tag or comment left open at the end of a list is refused. A repeated attribute in one tag is refused, because the tokenizer keeps the first and some mail clients read the last, so the raw tag is read for repeats by the HTML5 tokenizer's rules. Remote images are allowed, by the administrator's choice, and the audit records the HTML. (src: backend/internal/server/notify/html_validate.go#htmlCheck) (src: backend/internal/server/notify/html_validate.go#repeatedAttribute) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_TheTokenizerDropsARepeatedAttributeSoTheRawTagIsRead) (test: backend/internal/server/notify/html_validate_test.go#TestRepeatedAttribute_FollowsTheTokenizerRules) (test: backend/internal/server/notify/html_validate_test.go#TestTreeProblem_SeesWhatABrowserWouldSee)
49. The HTML source is capped at 64 KiB (`MaxHTMLBytes`), and any one HTML render is capped at 100 KiB (`MaxRenderedHTMLBytes`, `the HTML is longer than 100 KiB, which mail clients cut off`). The header, body and footer together are capped at 100 KiB, because Gmail clips a message near 102 KB. (src: backend/internal/server/notify/html_validate.go#MaxHTMLBytes) (src: backend/internal/server/notify/html_validate.go#MaxRenderedHTMLBytes) (src: backend/internal/server/notify/html_validate.go#executeHTML) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Caps) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_RenderedSizeIsCapped)
50. At send, the joined parts are checked after the join: over 100 KiB (`email template "<label>": the HTML part comes to <n> bytes with the header and footer, and mail clients cut off what is over 100 KiB; shorten it`), or markup the checker refuses in the bytes that would be sent, fails the mail permanently (`joinHTML`, which runs `checkRenderedHTML`). The notice of a copy's mail is added after this check (rule 62), so the save-time measure counts it. (src: backend/internal/server/notify/email.go#joinHTML) (src: backend/internal/server/notify/html_validate.go#checkRenderedHTML) (test: backend/internal/server/notify/html_validate_test.go#TestSend_RefusesFinalHTMLThatFailsTheCheck) (test: backend/internal/server/notify/email_html_test.go#TestHTML_APartThatRendersTooLongFailsTheMail)
51. A save is checked against what it would join with. Saving a content template is checked against the stored header and footer; saving the header or the footer is checked against every content template, because each has an HTML part once a shell has HTML. The measure of one template's HTML part is the header's size plus the template's own size plus the notice, all rendered with worst-case values (rule 68) and with the real site name for `SiteName`, since the settings do not cap it. The notice is the longest of the four copy notices (`ccNoticeWorstBytes`), as an HTML paragraph. A template with no HTML of its own is measured as its text turned into paragraphs, but only when a shell has HTML; with no HTML in either shell a body alone is not measured. The refusal names the template that would go over, with its size, and says the limit is 100 KiB. A text that cannot be turned into HTML is a refusal naming the template, never counted as 0 bytes. A revert or a smaller save of an over-cap combination is never refused. The measure parses and walks a stored row's HTML with the same node rules as a save before it runs anything, so a row written straight to the database that uses a function, a pipe or a range is not executed by the size check: it counts 0 bytes there and is reported on its own as a broken template (#584). (src: backend/internal/server/notify/html_joined.go#CheckJoinedHTML) (src: backend/internal/server/notify/html_joined.go#OverCapHTML) (src: backend/internal/server/notify/html_joined.go#worstCaseVars) (test: backend/internal/server/notify/email_html_all_test.go#TestJoined_EachPartPassesAloneAndTogetherTheyDoNot) (test: backend/internal/server/notify/email_html_all_test.go#TestJoined_BigShellsPutEveryTemplateOver) (test: backend/internal/server/notify/email_html_all_test.go#TestJoined_ABodyAloneIsOnlyChecked_WhenNoShellHasHTML) (test: backend/internal/server/notify/email_html_all_test.go#TestJoined_MeasuredWithLongLinksSoWhatSavesCanBeSent) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_NoticeCountsAgainstTheSizeLimit) (test: backend/internal/server/notify/html_joined_test.go#TestHTMLSize_ExecutesOnlyWhatTheWalkAccepts) (test: backend/internal/server/notify/html_joined_test.go#TestOverCapHTML_AHostileStoredRowIsNotExecuted) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_AHostileStoredHeaderIsListedOnceAndNotExecuted)
52. A stored combination that is over the joined cap appears as a broken template (the reason reads `html: the HTML part comes to <n> bytes with the header and footer (measured with long links); the limit is 100 KiB, where mail clients cut a message off`) and fails the send. (src: backend/internal/server/notify/html_joined.go#overCapBroken) (test: backend/internal/server/notify/email_html_all_test.go#TestJoined_BrokenTemplatesReportsAnOverCapCombination) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_AnOverCapCombinationInTheDatabaseIsBrokenAndSaysSo)
53. A change of the help desk's name that would push a template over the joined cap is refused when it is saved, `400 site_name_too_long_for_email`, with the message `with this name the HTML part of the email "<label>" would come to <n> bytes; the limit is 100 KiB, where mail clients cut a message off. Use a shorter name, or shorten the HTML header or footer that prints it`. Only a change that makes things worse is refused: a template already over the cap with the current name does not block a rename, and a name that no template prints is fine. A failed read of the rows is not a reason to refuse a rename. (src: backend/internal/server/handler_admin_email_templates.go#Server.refuseSiteNameTooLongForEmail) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_ALongSiteNameThatWouldBreakAHeaderIsRefused) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_ALongSiteNameIsFineWhenNoTemplatePrintsIt) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_ANameAlreadyLongMakesTheNoticeAppear)
54. A stored HTML part that is stale fails the mail the same way a stale text does, and a stale header HTML fails every mail that has an HTML part. (src: backend/internal/server/notify/email.go#EmailDispatcher.renderShellHTML) (test: backend/internal/server/notify/email_html_test.go#TestHTML_AStaleHTMLPartFailsTheMailPermanently) (test: backend/internal/server/notify/email_html_test.go#TestHTML_AStaleHeaderHTMLFailsEveryMailThatHasHTML) (test: backend/internal/server/notify/email_html_test.go#TestHTML_BrokenTemplatesIncludesAStaleHTMLPart)
55. There are no HTML defaults, so an upgrade makes no mail multipart. The editor's "Start from a basic layout" button fills an empty HTML field with a starter and saves nothing: the header opens a layout that the footer closes, and a content template gets its own text as paragraphs with its link made clickable. The button is off while the field holds anything. (src: backend/internal/server/handler_admin_email_templates.go#templateDetail) (src: frontend/src/pages/admin/settings/EmailTemplatesTab.tsx#EditorForm) (spec: DESIGN.md, section "Notifications (v1)") (test: frontend/src/pages/admin/EmailTemplatesPage.test.tsx#"gives the header and the footer the two halves of one layout") (test: frontend/src/pages/admin/EmailTemplatesPage.test.tsx#"keeps the starter free of anything the server refuses") (test: frontend/src/pages/admin/EmailTemplatesPage.test.tsx#"is for an empty field only: it never replaces what was written")
56. The preview of a draft's HTML is shown in an iframe with an empty `sandbox` (no scripts, no same-origin), written as `srcdoc` with a Content-Security-Policy meta first (after a leading doctype, so the frame is not in quirks mode): `default-src 'none'; style-src 'unsafe-inline'; img-src data:`. So no script runs in it and remote images do not load there, and the page says so and points to Send test. The HTML is never written into the page: a test pins that the source holds no `innerHTML`-style call and one iframe whose sandbox is the empty string. (src: frontend/src/pages/admin/settings/EmailTemplatesTab.tsx#PREVIEW_CSP) (src: frontend/src/pages/admin/settings/EmailTemplatesTab.tsx#Preview) (spec: DESIGN.md, section "Notifications (v1)") (test: frontend/src/pages/admin/settings/EmailTemplatesTab.preview-safety.test.ts#"has one iframe, and its sandbox is the empty string") (test: frontend/src/pages/admin/EmailTemplatesPage.test.tsx#"puts a Content-Security-Policy meta first in the document it shows")

Copy mails

57. The three copy templates are ordinary editable templates, with the variables `TrackingNumber` and `TicketURL`: `ticket_cc_added` goes to the copy when it is added, `ticket_cc_added_notice` goes to a requester with an account, and `ticket_cc_added_notice_guest` goes to a guest requester. A copy's mail about a later change uses the change's own requester template (rule 12), so no template of its own exists for it. Who is mailed and when is in [[copy-recipients]], including the create-time case where a guest requester is sent `ticket_cc_added_notice` ([[copy-recipients#Rules]] rule 60). (src: backend/internal/server/notify/email.go#emailTemplateFor) (src: backend/internal/server/notify/templates.go#contentDefs) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_EveryCopyMailEndsWithTheNotice)
58. The `TicketURL` of the guest notice is `<BASE_URL>/track`, which asks for a fresh link; it carries no token and no ticket id, so adding a copy does not rotate the link a guest holds. The `TicketURL` of the account notice is `<BASE_URL>/tickets/<ticket id>`. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (test: backend/internal/server/notify/cc_mail_test.go#TestCCNotice_GuestRequesterIsSentTheRequestPage)
59. A copy's mail is automated and says so: every mail to a copy (a copy of a change, or "you were copied") carries the header `Auto-Submitted: auto-generated`, written after `Message-ID`. The requester's mail and the requester's notice carry none. (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (src: backend/internal/server/notify/cc_mail.go#isCopyMail) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_AutoSubmittedOnCCOnly)
60. Every mail a copy receives ends with the copy notice, after the shared footer, whatever the template or any edit of it. The notice is a fixed text built in code from the site name, the tracking number, `BASE_URL` and the role of whoever added the copy, never a name, so it is not a template and an administrator cannot edit or drop it. A copy who may read and not reply gets one more line, `You can read the conversation through the link above.`, before the notice. The exact wording is in [[copy-recipients]]. (src: backend/internal/server/notify/cc_mail.go#ccNotice) (src: backend/internal/server/notify/cc_mail.go#ccReadOnlyNotice) (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_EveryCopyMailEndsWithTheNotice) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_ReadOnlyNoticeEndsTheMail) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_RequesterMailHasNoNotice)
61. The notice is appended to the text part as a newline, the line and a final newline, and to the HTML part as a `<p>` holding the escaped line, placed before the last `</body>` when there is one and at the end otherwise. (src: backend/internal/server/notify/email.go#endWith) (src: backend/internal/server/notify/cc_mail.go#ccNoticeParagraph) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_EveryCopyMailEndsWithTheNotice)
62. The notice is added after the joined size check at send, and the save-time check counts the longest notice for every template it measures (rule 51), so a template that just fits does not fail only on a copy's send. (src: backend/internal/server/notify/html_joined.go#OverCapHTML) (src: backend/internal/server/notify/cc_mail.go#ccNoticeWorstBytes) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_NoticeCountsAgainstTheSizeLimit)
63. A preview and a test send carry no copy notice and no `Auto-Submitted` header, for any template. (src: backend/internal/server/notify/email.go#EmailDispatcher.PreviewDraftHTML) (src: backend/internal/server/notify/email.go#EmailDispatcher.SendTest)
    > [!question] No test pins this.

Further behaviour

64. Every save takes two transaction-scoped advisory locks in this order: first one lock shared by all saves (keyed `email_template_override:*all saves*`), then the lock of the template's name (keyed `email_template_override:<name>`), then the row `FOR UPDATE`; the stored rows are read inside the same transaction and handed to the decision. The first lock exists because a header, a footer and a body are measured against each other, so two saves that each fit could commit past the cap; the name lock exists because a row lock holds nothing when there is no row yet. A revert goes through the same path and takes the same locks. The transaction is run again when Postgres aborts it to break a lock cycle. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update) (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.Save) (src: backend/queries/email_templates.sql:12) (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestUpdate_TwoFirstSavesOfOneNameAreSerialisedToo) (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestSave_SavesOfDifferentNamesAreSerialisedAndSeeEachOthersRows)
65. A ticket mail whose default subject cannot be rendered for the ticket is not sent, and no error is raised, because `eventToEmail` returns "not a mail". A signup or reset mail whose default subject cannot be rendered fails with a permanent error. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (src: backend/internal/server/notify/email.go#EmailDispatcher.sendAccountMail)
    > [!question] No test pins this.
66. A valid draft that cannot be rendered with what is saved (a saved header or footer that no longer renders, or a joined part refused at the real sizes) answers preview `200` with `{"valid": true, "errors": [], "preview_error": "<text>"}`. The handler asks for that case (`ErrPermanent`) before it asks whether the error is an invalid template, because the stale shell's error wraps an `InvalidTemplateError` that must not be blamed on the draft. A draft that does not validate itself, or whose HTML would go over the joined cap at worst-case sizes, answers `200 {"valid": false, "errors": [...]}`. A failed read of the stored rows is not a 200; it goes to the generic error handler, which answers `500 internal_error`. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePreviewEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_ABrokenSavedShellIsNotBlamedOnTheDraft) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_AFailedReadOfTheOverridesIsA500)
67. When the test route cannot render a draft that validates because a saved header or footer no longer renders, or because an HTML part is refused when joined, it answers `409 template_broken` with the render's error as the message. The handler asks for that case (`ErrPermanent`) before the draft's own errors, for the same reason as rule 66, and sends nothing. A failed read of the stored header and footer is not a template fault: it goes to the generic error handler and answers `500 internal_error`. The `409` is in `docs/api/openapi.yaml`. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (src: docs/api/openapi.yaml#testEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_ABrokenSavedShellIsNotBlamedOnTheDraft) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_AFailedReadOfTheOverridesIsA500)
68. The worst-case values of the size measure are: every link variable (`TicketURL`, `VerifyURL`, `ResetURL`) is 2,048 bytes (`https://` followed by `h` repeated; `worstURLBytes`), `TrackingNumber` and `SLAStatus` are 64 `N` bytes (`worstTrackingBytes`), and `SiteName` is the real site name. (src: backend/internal/server/notify/html_joined.go#worstCaseVars) (src: backend/internal/server/notify/html_joined.go#worstURLBytes) (src: backend/internal/server/notify/html_joined.go#worstTrackingBytes)
    > [!question] No test pins this.
69. The editor routes answer `503 not_available` (`email templates are not available`) when the editor is not wired into the server; the shipped server always wires it. (src: backend/internal/server/handler_admin_email_templates.go#Server.templatesAvailable) (src: backend/internal/server/handler_admin_email_templates.go#WithEmailTemplates)
    > [!question] No test pins this.

## Edge cases

1. A body over 8 KiB is refused on save. (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveRefusesAHugeBody)
2. The caps are checked in bytes, as the constants name them. (src: backend/internal/server/notify/templates.go#MaxBodyBytes)
   > [!question] No test pins this.
3. Saving a template to its default text deletes its row. (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SavingTheDefaultDeletesTheRow)
4. Saving the default text with an HTML part keeps the row, and removing the HTML (an explicit empty `html`) over the default text deletes it. (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_AnAbsentKeyWithTheDefaultTextStillKeepsTheRowBecauseOfItsHTML) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_TheDefaultTextWithNoHTMLStillDeletesTheRow)
5. A save that leaves the joined size over 100 KiB is refused, and a revert or a smaller save of an over-cap combination is never refused. (test: backend/internal/server/notify/email_html_all_test.go#TestJoined_ARevertOrASmallerSaveIsNeverRefused)
6. A header with no HTML when the footer has HTML is converted to paragraphs, so the header's text is not lost, and the same holds for a footer. (test: backend/internal/server/notify/email_html_round3_test.go#TestHTMLAll_ATextOnlyHeaderIsNotLostWhenTheFooterHasHTML) (test: backend/internal/server/notify/email_html_round3_test.go#TestHTMLAll_ATextOnlyFooterIsNotLostWhenTheHeaderHasHTML)
7. Text-only header and footer alone make no HTML part. (test: backend/internal/server/notify/email_html_round3_test.go#TestHTMLAll_TextOnlyShellsAloneStillMakeNoHTMLPart)
8. A link variable as the whole `href` is accepted in every mail. (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_ALinkVariableIsAcceptedAsAHrefInEveryMail)
9. A shell draft with a subject is refused with `the header has no subject` (or footer). A shell's body may be empty, and a header or footer needs no link; a content template's subject may not be empty (a blank or spaces-only subject is refused). (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveRefusesWhatTheValidatorRefuses) (test: backend/internal/server/notify/templates_test.go#TestValidate_Caps) (test: backend/internal/server/notify/templates_test.go#TestShell_HeaderAndFooterRules)
10. A header or footer cannot print `TicketURL`, `TrackingNumber`, `ResetURL` or a nested field; only `SiteName`. (test: backend/internal/server/notify/templates_test.go#TestShell_HeaderAndFooterRules)
11. A NUL byte or invalid UTF-8 in the subject, body or HTML is refused before the language is read. (test: backend/internal/server/notify/templates_test.go#TestValidate_Caps) (test: backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Caps)
12. A subject with a line break is refused with `must be one line`, whether the break is LF, CR or CRLF. (test: backend/internal/server/notify/templates_test.go#TestValidate_Caps)
13. A template name that is not in the registry is `404` on read, save and revert. (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_UnknownNameIs404)
14. A request to the test route that names a recipient is refused `400 unknown_field` and mails nobody. (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendGoesOnlyToTheSignedInAdmin)
15. A test send with an empty JSON object sends the saved text, or the shipped text when nothing is saved. (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendOfTheSavedTextWhenNoDraftIsGiven) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendIsLimitedToFiveEveryTenMinutes)
16. An event for an SLA mail with no alert, or with an alert that names no usable target, sends nothing. (test: backend/internal/server/notify/staff_sla_test.go#TestEventToEmail_SLAStaffMailNeedsAnAlert)
17. A ticket mail with no tracking number is still sent, with `your ticket` in place of the reference. (test: backend/internal/server/notify/email_test.go#TestEventToEmail_WithoutATrackingNumberStillSends)
18. A text with a brace right before an action still converts and sends as HTML. (test: backend/internal/server/notify/email_html_round3_test.go#TestHTMLAll_ATextWithABraceBeforeAnActionStillSends)
19. A site name that no template prints is accepted however long. (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_ALongSiteNameIsFineWhenNoTemplatePrintsIt)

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
    S->>DB: lock all saves, lock the name, lock row, read previous and every stored row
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

Caption: the editor's check and the save, which repeats the check on the server. The 400 ms is the editor's `CHECK_DELAY_MS`. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate) (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePreviewEmailTemplate) (src: frontend/src/pages/admin/settings/EmailTemplatesTab.tsx#CHECK_DELAY_MS) (test: frontend/src/pages/admin/EmailTemplatesPage.test.tsx#"asks the server 400 ms after the last keystroke, once, with the latest text")

One mail, from event to relay:

```mermaid
sequenceDiagram
    participant W as Outbox worker
    participant E as EmailDispatcher
    participant DB as email_template_overrides
    participant R as SMTP relay
    W->>E: Dispatch(event)
    E->>E: eventToEmail: template, default subject, TrackingNumber, TicketURL (and SLAStatus)
    E->>DB: one lookup: template, _header, _footer
    alt read failed
        E-->>W: error, retried
    else a stored row no longer validates
        E-->>W: permanent error naming the template, row failed at once
    else
        E->>E: text part = header + body + footer
        opt template, header or footer has HTML
            E->>E: HTML part = header HTML + body HTML (or the text as paragraphs) + footer HTML, size and markup checked
        end
        opt a copy's mail
            E->>E: add Auto-Submitted, end both parts with the copy notice
        end
        E->>R: send (multipart/alternative when there is an HTML part)
    end
```

Caption: the send path of one mail, in the order the code takes it. (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (src: backend/internal/server/notify/email.go#EmailDispatcher.compose)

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

The capability row and cell for each route are in [[capability-table]]. `DenyMachineCredentials` is applied to the whole group (src: backend/internal/server/routes.go#Server.adminRouter). The routes are in `docs/api/openapi.yaml` (src: docs/api/openapi.yaml#testEmailTemplate). The routes answer `503 not_available` when the editor is not wired (rule 69).

Response shapes (JSON, snake_case):

| Route | Success | Fields |
|---|---|---|
| list | `200`, an array of 33 | `name`, `label`, `group`, `shell`, `customised`, `has_html`, `broken`, `updated_at` (null when there is no row), `updated_by_name` (empty when there is no row or the account cannot be looked up) |
| get and save | `200`, one object | the list fields plus `subject`, `body`, `default_subject`, `default_body`, `html`, `required`, `variables` (each `name` and `description`), `broken_reason` (omitted unless broken), `max_body_bytes` (8192), `max_subject_bytes` (200), `max_html_bytes` (65536). With no row, `subject` and `body` equal the defaults and `html` is empty. There is no `default_html`. |
| revert | `204`, no body | |
| preview | `200` | `valid`, `errors` (each `field`, `line`, `col`, `message`), and `subject`, `body`, `html` when valid, or `preview_error` (rule 27) |
| test | `200` | `{"sent": true}` |

(src: backend/internal/server/handler_admin_email_templates.go#templateSummary) (src: backend/internal/server/handler_admin_email_templates.go#templateDetail) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_DetailCarriesTheDefaultTheVariablesAndTheRequiredLink)

### MCP tools

None.

### UI

- `frontend/src/pages/admin/settings/EmailTemplatesSettingsPage.tsx`: System → Email → Templates (`/admin/settings/email/templates`). It has no draft, no leave guard and no save bar: each template saves itself.
- `frontend/src/pages/admin/settings/EmailTemplatesTab.tsx`: the list, grouped under "Mail to requesters", "Mail to staff", "Account mail" and "Header and footer", each row with a "Broken", "Customised" or "HTML" badge as the list fields say; and the editor for one template. The open template is kept in the address as `?t=<name>`, so the banner's "Edit" link opens it. The editor has a subject field (not for a shell), a body field, an HTML field, variable chips that insert `{{.Name}}` into the field last used, a "Start from a basic layout" button, Save, Send test, "Revert to default" (after a confirmation; only when customised), and the preview. The check goes to the preview route 400 ms after the last change, an answer for an older draft is ignored, a problem shows beside its field with line and column and the field is marked `aria-invalid`, and Save is on only when the draft differs from what is saved, has been checked and is valid. Send test is on only when the draft is valid. The editor always sends all three keys, `html` empty when there is none, because an absent key means "leave it alone". The server's refusal of a save is shown the same way. (src: frontend/src/pages/admin/settings/EmailTemplatesTab.tsx#EditorForm) (src: frontend/src/pages/admin/settings/EmailTemplatesTab.tsx#CHECK_DELAY_MS) (test: frontend/src/pages/admin/EmailTemplatesPage.test.tsx#"cannot be used while the draft is invalid: no click, no Enter, no request") (test: frontend/src/pages/admin/EmailTemplatesPage.test.tsx#"sends the HTML with the draft to be checked, always, empty when there is none") (test: frontend/src/pages/admin/EmailTemplatesPage.test.tsx#"removing the HTML is a save with an empty html, and counts as a change")
- `frontend/src/components/InsecureConfigBanner.tsx`: the red notice for each broken template, with "Revert to default" and "Edit" (rule 36).

![Email template editor for Ticket received, with subject, body and HTML fields, the variables, and the rendered preview](../../assets/screenshots/31-email-template-html.png)

*Screen: email template, HTML, signed in as Alex Rivera (admin), extras seed. Shot 31-email-template-html.png, captured at 7ca7e671078d.*

![Email template editor with a red error under the HTML field, because the template uses a variable that is not available](../../assets/screenshots/32-email-template-refused.png)

*Screen: email template, refused, signed in as Alex Rivera (admin), extras seed. Shot 32-email-template-refused.png, captured at 7ca7e671078d.*

## Configuration

No settings key is read here beyond the site name, which comes from Branding (see [[settings-keys]]). The send needs a complete mail server in force and the Send email switch on, and the links need `BASE_URL` (see [[notifications-and-email]] and [[env-vars]]). The sample tracking number uses the configured ticket prefix. The test-send limit (five in ten minutes) is a constant, not a setting. (src: backend/internal/server/handler_admin_email_templates.go#templateTestsPerWindow)

## Events and audit

Audit actions, with their entity type `email_template` and the entity id `uuid.NewSHA1` of the OID namespace over the text `email_template:` plus the template name (src: backend/internal/server/handler_admin_email_templates.go#emailTemplateEntityID):

- `email_template_saved`: the full subject, body and HTML before and after (`template_name`, `template_subject`, `template_body`, `template_html`; the HTML key is present, empty when there is none).
- `email_template_reverted`: the edited text as "before", with no "after".
- `email_template_test_sent`: the template name only, in "after".

The audit view shows the `template_*` keys and hides the plain `subject` and `body` keys, because ticket entries keep the ticket's own text under those names. (src: backend/internal/domain/audit/audit.go#shownKeys) (src: backend/internal/server/handler_admin_email_templates.go#templateText) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_EmailTemplateTextIsShownUnderItsOwnKeysOnly) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_EmailTemplateHTMLIsShown) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_TheAuditViewShowsTheHTML)

No webhook event is raised.

## Security notes

- A template gets no ticket content. Its variables are the five listed in rules 3 to 5 and the site name, so text a requester wrote cannot reach a mail sent from the operator's domain (spec: DESIGN.md, section "Notifications (v1)"). The data is built from the persisted ticket and server-made links, never from an event's payload (rule 13).
- The template language is an allow list, not a function map, because `printf`, `call` and `index` are built in and `range` takes a count (src: backend/internal/server/notify/templates.go#walker).
- The HTML part is checked for what a browser would read, not only for what the source says: the same markup check runs on the rendered bytes at save, in the preview and at send (spec: DESIGN.md, section "Notifications (v1)"). Remote images are allowed, by the administrator's choice, and the audit records the HTML.
- A test send goes to the signed-in administrator only, so the route cannot be used to mail an arbitrary address, and a request naming a recipient is refused (rule 28).
- The template routes are session-only, because a key that could edit the reset mail could point it at a link of its own (rule 32).
- The HTML preview runs in a frame with an empty sandbox and a policy that blocks scripts and remote loads (rule 56).
- The `To` header carries the bare address and the `Subject` has its line breaks replaced, so text in a header cannot add a header (rule 16).

## Shipped default bodies

The embedded files `backend/internal/server/notify/templates/<name>.tmpl`, one for each content template, in registry order. Each file ends with one newline. A rebuilder may change the wording, but the golden files pin these exact bytes for the cases they hold (rule 18). (src: backend/internal/server/notify/templates.go#Templates) (test: backend/internal/server/notify/templates_test.go#TestRegistry_EveryDefaultPassesAndRendersAsTheFile)

`ticket_created`

```text
We have received your ticket.

Ticket: {{.TrackingNumber}}

View it here:
{{.TicketURL}}

You will be notified when there is an update.
```

`ticket_follow_up_created`

```text
We have opened a new ticket to follow up on your earlier one.

Ticket: {{.TrackingNumber}}

View it here:
{{.TicketURL}}

You will be notified when there is an update.
```

`ticket_replied`

```text
There is a new reply on your ticket.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}
```

`ticket_status_changed`

```text
There is an update on your ticket.

Ticket: {{.TrackingNumber}}

See where it stands:
{{.TicketURL}}
```

`ticket_resolved`

```text
We have marked your ticket resolved.

Ticket: {{.TrackingNumber}}

If this is not fixed, reply here and the ticket reopens:
{{.TicketURL}}
```

`ticket_reopened`

```text
Your ticket has been reopened.

Ticket: {{.TrackingNumber}}

Follow it here:
{{.TicketURL}}
```

`guest_link`

```text
Here is a new link to your ticket.

Ticket: {{.TrackingNumber}}

Open it here:
{{.TicketURL}}

Any link you were sent before this one no longer works.
```

`ticket_requester_changed`

```text
The help desk has moved a ticket to you. You are now its requester.

Ticket: {{.TrackingNumber}}

View it here:
{{.TicketURL}}
```

`ticket_cc_added`

```text
You have been copied on a ticket with the help desk.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}
```

`ticket_cc_added_notice`

```text
A copy recipient has been added to your ticket.

Ticket: {{.TrackingNumber}}

Open it here:
{{.TicketURL}}
```

`ticket_cc_added_notice_guest`

```text
A copy recipient has been added to your ticket.

Ticket: {{.TrackingNumber}}

Use your original link to open it, or request a fresh one here:
{{.TicketURL}}
```

`staff_assigned`

```text
A ticket has been assigned to you.

Ticket: {{.TrackingNumber}}

Open it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_assigned_group`

```text
A ticket has been assigned to a group you belong to.

Ticket: {{.TrackingNumber}}

Open it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_assigned_follow`

```text
A ticket you follow has been assigned.

Ticket: {{.TrackingNumber}}

Open it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_requester_replied`

```text
The requester has replied on a ticket assigned to you.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_requester_replied_group`

```text
The requester has replied on a ticket assigned to a group you belong to.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_requester_replied_follow`

```text
The requester has replied on a ticket you follow.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_reopened`

```text
A ticket assigned to you has been reopened.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_reopened_group`

```text
A ticket assigned to a group you belong to has been reopened.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_reopened_follow`

```text
A ticket you follow has been reopened.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_sla_breached`

```text
An SLA target on a ticket assigned to you has been breached.

{{.SLAStatus}}.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_sla_breached_group`

```text
An SLA target on a ticket assigned to a group you belong to, which nobody has picked up, has been breached.

{{.SLAStatus}}.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_sla_breached_follow`

```text
An SLA target on a ticket you follow has been breached.

{{.SLAStatus}}.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_sla_at_risk`

```text
An SLA target on a ticket assigned to you is at risk: 80% of its time has been used.

{{.SLAStatus}}.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_sla_at_risk_group`

```text
An SLA target on a ticket assigned to a group you belong to, which nobody has picked up, is at risk: 80% of its time has been used.

{{.SLAStatus}}.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`staff_sla_at_risk_follow`

```text
An SLA target on a ticket you follow is at risk: 80% of its time has been used.

{{.SLAStatus}}.

Ticket: {{.TrackingNumber}}

Read it here:
{{.TicketURL}}

You can choose which of these emails you get under your profile.
```

`email_verification`

```text
Thanks for signing up. Click the link below to verify your email address, choose your password and activate your account.

{{.VerifyURL}}

This link expires in 24 hours. If you did not request an account, you can ignore this email.
```

`password_reset`

```text
Someone asked to reset the password for your account. Click the link below to choose a new password.

{{.ResetURL}}

This link expires in 30 minutes and can be used once. After you choose a new password you will be taken to the sign-in page, and you will be signed out everywhere else. If you did not ask for this, you can ignore this email: your password has not changed.
```

`account_created`

```text
An account has been created for you. To choose your password, open the link below and enter this email address. We will send you a link to set it.

{{.SignInURL}}

If you were not expecting this, you can ignore this email.
```

`account_created_sso`

```text
An account has been created for you. Sign in with your organisation's single sign-on at the link below. You do not need a password here.

{{.SignInURL}}

If you were not expecting this, you can ignore this email.
```

`account_created_password`

```text
An account has been created for you. Sign in at the link below with this email address and this temporary password. You will be asked to choose your own password.

{{.Password}}

{{.SignInURL}}

This temporary password stops working on {{.ExpiresAt}}. After that, choose Forgot password on the sign-in page and we will email you a link to choose a new one.

If you receive more than one of these emails, use the newest. If you were not expecting this, you can ignore this email.
```

## Tests that pin it

- `backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride`: with nothing edited, every mail is byte-identical.
- `backend/internal/server/notify/email_override_test.go#TestStale_ContentOverrideFailsPermanentlyAndNamesTheTemplate`: a stale edit fails the mail.
- `backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveStoresAndAuditsTheFullText`: the save and its audit entry.
- `backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendIsLimitedToFiveEveryTenMinutes`: the test-send limit.
- `backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_ABrokenSavedShellIsNotBlamedOnTheDraft` and `#TestEmailTemplates_AFailedReadOfTheOverridesIsA500`: a broken saved header or footer is `409 template_broken` on the test route and `valid: true` with `preview_error` on the preview, and a failed read of the stored rows is `500` on both.
- `backend/internal/server/notify/html_joined_test.go#TestHTMLSize_ExecutesOnlyWhatTheWalkAccepts`: the size measure does not execute stored HTML the walk refuses.
- `backend/internal/server/notify/html_validate_test.go#TestValidateHTML_Table`: the HTML allow list.
- `backend/internal/server/notify/email_html_test.go#TestHTML_TheMailIsMultipartAlternativeTextFirst`: the part order.
- `backend/internal/server/notify/cc_mail_test.go#TestCCMail_EveryCopyMailEndsWithTheNotice`: the copy notice on every copy mail.
- `backend/internal/server/notify/templates_test.go#TestRegistry_VariableSetsArePinned`: the variables of all 33 entries.

## Rebuild checklist

- [ ] C1 table listed and linked: `email_template_overrides` ([[data-notifications]]).
- [ ] C2 routes listed with operationId and who may call (table above).
- [ ] C3 MCP twins: none.
- [ ] C4 settings and environment variables linked (Configuration).
- [ ] C5 rules and edge cases numbered and cited (Rules 1-69, Edge cases 1-19).
- [ ] C6 audit actions listed (Events and audit).
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: [[adr-0019-settings-one-table]] for where settings live; the template rows are not settings.
- [ ] C10 open questions flagged below.
- [ ] C11 every fact a rebuilder needs is stated above, including the template table above Rule 1 (variables, default subjects and groups), the shipped default bodies, the refusal messages (rule 9), the HTML allow lists (rules 45 to 47) and the size measure (rule 51).
- [ ] Feature-specific: template variables list (the template table above Rule 1 and rule 4); the 31 content templates (the template table above Rule 1); the preview and test-send behaviour (Rules 27 to 31, 66 and 67); the copy templates and notice (Rules 57 to 63, and [[copy-recipients]]).

## Open questions

Rules 20, 31, 63, 64, 65, 68 and 69 and Edge case 2 are flagged in place where no test pins the behaviour.

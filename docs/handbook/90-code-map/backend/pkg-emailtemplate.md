---
title: Package emailtemplate
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/emailtemplate/**
  - backend/internal/database/emailtemplatestore/**
design_sections:
  - Notifications (v1)
migrations: []
openapi_tags: []
aliases: [emailtemplate package, email template overrides]
---
# Package emailtemplate

`backend/internal/domain/emailtemplate`

## Responsibility

The package holds the stored overrides of the compiled email templates. A row replaces one template's subject, plain-text body and optional HTML body. No row means the compiled default is used, and reverting a template deletes its row. The package defines what a stored override looks like and the operations that write it, with the audit entry in the same transaction. It does not validate template text or render a mail: the `notify` package owns the restricted template language and the size checks.

## Imports

- Allowed: the standard library, `github.com/google/uuid`, and `internal/domain/audit` (the audit entry written with each change).
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. Persistence is the `Store` interface here, implemented by `backend/internal/database/emailtemplatestore` (see [[layering-and-dependencies]]).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Override` | type | Name, Subject, Body, HTML, UpdatedAt, UpdatedBy. The Subject is empty for the shared header and footer (src: backend/internal/domain/emailtemplate/emailtemplate.go#Override) |
| `Reader` | interface | `Overrides(ctx, names...)`: the stored rows for some names, with no cache (src: backend/internal/domain/emailtemplate/emailtemplate.go#Reader) |
| `Store` | interface | `Reader` plus `List`, `Apply`, `Update` and `Save`. The last two take a decision function that runs under a lock (src: backend/internal/domain/emailtemplate/emailtemplate.go#Store) |
| `Store.Apply` | method | Sets or removes one row, with an audit entry from a callback given the row as it was (src: backend/internal/domain/emailtemplate/emailtemplate.go#Store.Apply) |
| `Store.Update` | method | Runs a decision under the row's lock, and writes the row and its audit entry in one transaction (src: backend/internal/domain/emailtemplate/emailtemplate.go#Store.Update) |
| `Store.Save` | method | As `Update`, and the decision also sees every stored row, read under a lock that holds off other saves (src: backend/internal/domain/emailtemplate/emailtemplate.go#Store.Save) |
| `emailtemplatestore.Store.update` | method | The database side: takes two locks in a fixed order, reads the row and the others, runs the decision, then writes the row and the audit entry (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update) |

## Rules

1. A save runs in one transaction with its audit entry. The store commits the row and the entry together, or neither. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update) (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestApply_AFailedAuditWriteRollsTheChangeBack) (DB test)
2. Every save takes a lock on the name `*all saves*` first, then a lock on the template name, so two saves do not interleave and so a body and the header that sizes it are measured against each other. The comment in the store gives the reason. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update) (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestSave_SavesOfDifferentNamesAreSerialisedAndSeeEachOthersRows) (DB test)
3. A decision that returns no row removes the stored row. The audit callback may return nil, and then no entry is written; the test pins that a revert of a template with no row receives a nil previous row and may return nil. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update) (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestApply_RevertingWhatWasNeverOverriddenWritesNoEntry) (DB test)
4. The audit callback is given the row as it was before the change, or nil when there was none. (src: backend/internal/domain/emailtemplate/emailtemplate.go#Store.Apply) (test: backend/internal/domain/emailtemplate/emailtemplate_test.go#TestApplyContract_EntryIsToldWhatWasThereAndMayDeclineToWrite)
5. The HTML part is optional. An empty HTML is stored as NULL, and the mail is plain text only. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#fromRow) (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestApply_HTMLRoundTripsAndNoneIsNull) (DB test)
6. The decision's error is returned as it is and leaves the transaction with nothing written. (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestUpdate_ADecisionToRemoveDeletesAndAnErrorChangesNothing) (DB test)

## Edge cases

1. A name with no row is absent from the result of `Overrides`, and a caller gets the compiled default. (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestOverrides_AbsentNameIsAbsent) (DB test)
2. Two first saves of one name are serialised, so neither decides against "no row". (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestUpdate_TwoFirstSavesOfOneNameAreSerialisedToo) (DB test)

## Who calls it

- `backend/internal/server/handler_admin_email_templates.go`: the admin editor. `Server.handlePutEmailTemplate` saves through `Save` (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate). `Server.handleRevertEmailTemplate` reverts through `Apply` with a nil row (src: backend/internal/server/handler_admin_email_templates.go#Server.handleRevertEmailTemplate).
- `backend/internal/server/notify/templates.go`, `backend/internal/server/notify/email.go` and `backend/internal/server/notify/html_joined.go` import the package. The send path is in `notify`, not traced here.
- `backend/internal/server/server.go` holds the store behind `WithEmailTemplates`.
- `backend/internal/database/emailtemplatestore/emailtemplatestore.go` implements `Store`.

## Tests

- `backend/internal/domain/emailtemplate/emailtemplate_test.go`: `TestApplyContract_EntryIsToldWhatWasThereAndMayDeclineToWrite`, which uses an in-memory store to pin the callback contract. It does not need Postgres.
- `backend/internal/database/emailtemplatestore/emailtemplatestore_test.go`: set, replace, remove, lock and rollback tests. They need Postgres.

## Chapters it serves

- [[email-templates]]: the admin editor, the template names and the size limits.
- [[notifications-and-email]]: the send path that reads the overrides.
- [[data-notifications]] (the `email_template_overrides` table).
- [[audit]] for the audit entries each save writes.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] The store's `*all saves*` lock serialises every template save, not only those whose sizes interact. The comment accepts this because saves are rare. No test measures the cost. Confirm that this is accepted, not an oversight.

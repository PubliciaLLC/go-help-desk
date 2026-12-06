---
title: Review of moc-testing
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of moc-testing

Accuracy review of the map of content `moc-testing` (folder `80-testing`), read against the six
notes it lists, `_meta/note-inventory.md` and `docs/DESIGN.md` at the pinned commit. Reviewer:
Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 10 claims checked: 0 wrong, 2 imprecise, 0 unverifiable.

A map of content holds no rules, so the sample is every statement it makes. Fewer than 12
falsifiable claims exist; all were checked.

## Claims

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `testing-strategy`: "Test pyramid, the test-first rule, what is never mocked" | IMPRECISE (A) | the note has the layers and the test-first rule; it has no rule on what is never mocked (its Scope line promises one) | see A |
| 2 | `backend-integration-tests`: `TEST_DATABASE_URL`, testutil, rollback, isolated databases, migration check | TRUE | the note's rules 1 to 10 | none |
| 3 | `parity-harness`: how the parity tests are built | TRUE | the note | none |
| 4 | `test-guards`: "PR test guard, coverage check, gofmt job" | TRUE | rules 1 to 13 and 15; the note also covers `go mod tidy` and the image-tags self-test | none |
| 5 | `frontend-unit-tests`: Vitest layout and conventions | TRUE | the note | none |
| 6 | `end-to-end-and-csp-tests`: "Playwright, the mock server, the CSP server, screenshots" | IMPRECISE (B) | there is no mock server: the mocks are Playwright route handlers in `frontend/e2e/mock.ts`; the note does not cover screenshots | see B |
| 7 | Every note is in the inventory | TRUE | inventory rows 168 to 173, all `draft` | none |
| 8 | The six files exist and no other note is in the folder | TRUE | `ls docs/handbook/80-testing` | none |
| 9 | `status: planned` | TRUE as a convention, but see fix 3 | all six notes are written | see fixes |
| 10 | Related section: "The capability table and the parity matrix (1.3.0)" | TRUE | the heading exists | none |

## Gap list

1. Related DESIGN.md sections lists one heading. The six notes cite four more: "9. Tests",
   "Tests that define done", "Docs, screenshots and tests" and "KPI reports".
2. The map does not say which suites CI runs and which it does not. One line would save a reader
   the search: CI runs the Go suite, Vitest and the default Playwright suite; it does not run the
   CSP suite.
3. Three of the six notes it lists fail this review round (`testing-strategy`, `parity-harness`,
   `end-to-end-and-csp-tests`). The map itself is unaffected.

## Diagram check

No diagram.

## Required fixes

1. Line for `testing-strategy`. Old: `Test pyramid, the test-first rule, what is never mocked.`
   New: `The test layers, the test-first rule, the CI steps that run them.` Or add the rule on
   what is never mocked to the note (the database), which its Scope promises.
2. Line for `end-to-end-and-csp-tests`. Old: `Playwright, the mock server, the CSP server, screenshots.`
   New: `Playwright, the route mocks, the CSP server.`
3. Frontmatter: `status: draft`, with the inventory row, once the map is treated as written.
4. Add the four headings of gap 1.

## What I could not check

Nothing. Every line was checked.

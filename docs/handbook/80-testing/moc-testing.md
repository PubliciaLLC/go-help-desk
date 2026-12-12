---
title: Testing
type: moc
area: testing
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: []
---
# Testing

How the system is tested, how to run each suite, and the guards that keep tests honest.

Every note below is listed in [[note-inventory]], which gives each note's status.

## Notes

- [[testing-strategy]]: The test layers, the test-first rule, the CI steps that run them.
- [[backend-integration-tests]]: TEST_DATABASE_URL, testutil, rollback, isolated databases, migration check.
- [[parity-harness]]: How the parity tests are built.
- [[test-guards]]: PR test guard, coverage check, gofmt job.
- [[frontend-unit-tests]]: Vitest layout and conventions.
- [[end-to-end-and-csp-tests]]: Playwright, the route mocks, the CSP server.

CI runs the Go suite, Vitest and the default Playwright suite. It does not run the CSP suite.

## Related DESIGN.md sections

Plain-text references; DESIGN.md is outside this vault. [[design-map]] maps every heading to a note.

- DESIGN.md, section "The capability table and the parity matrix (1.3.0)"
- DESIGN.md, section "9. Tests"
- DESIGN.md, section "Tests that define done"
- DESIGN.md, section "Docs, screenshots and tests"
- DESIGN.md, section "KPI reports"

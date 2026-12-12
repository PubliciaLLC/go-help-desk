---
title: "Review: pkg-antivirus"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-antivirus

Accuracy review of [[pkg-antivirus]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS WITH FIXES.** 15 claims checked: 1 wrong, 0 imprecise, 0 unverifiable.

Every rule about verdicts, the wire protocol and the handler is true. One open question states the deadline arithmetic wrongly.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports: standard library only (Imports) | TRUE | `go list` shows no module or third-party import. | none |
| 2 | Three verdicts and three policies with these string values (Key types) | TRUE | `antivirus.go` constants. | none |
| 3 | `zINSTREAM` NUL, 4096-byte chunks with 4-byte big-endian length, zero-length end (rule 1) | TRUE | `Scanner.Scan`: `chunkSize = 4096`, `binary.BigEndian.PutUint32`, four zero bytes. | none |
| 4 | Clean only on a reply that ends in `OK` after trimming NUL and newline (rule 2) | TRUE | `strings.TrimRight(reply, "\x00\n")` then `HasSuffix(reply, "OK")`; `FOUND` is tested first. | none |
| 5 | Virus name is the second-to-last field, else `unknown` (rule 3) | TRUE | `fields[len(fields)-2]`, default `unknown`. | none |
| 6 | Dial timeout 5 seconds; `unix://` and `tcp://` handling (rule 7) | TRUE | `New` sets `5 * time.Second`; `Scanner.dial`. | none |
| 7 | Deadline formula and the one-minute floor (rule 8) | TRUE | `max(time.Minute, time.Duration(n)*time.Second/(25<<20)*60)`. | none |
| 8 | `Ping` sends `zPING` and needs an exact `PONG` (rule 10) | TRUE | `Scanner.Ping`. | none |
| 9 | `ValidPolicy` is case-sensitive, three values (rule 11) | TRUE | Switch on `Policy(s)`. | none |
| 10 | 422 `infected`; 503 `scanner_unavailable` with `Retry-After: 60`; reason withheld (rule 15) | TRUE | `Server.scanUpload` in `handler_attachments.go`. | none |
| 11 | Warning logged for infected and permissive, error for a refusal under `required` (Events and audit) | TRUE | `slog.WarnContext` twice and `slog.ErrorContext` once in `scanUpload`. | none |
| 12 | Four callers (Who calls it) | TRUE | `Server.scanner`, `Server.scanUpload`, `Server.scanStatus`, `admin.Service.AttachmentScanPolicy` all exist and use the package. | none |
| 13 | `TestScanTimeoutFor` pins 0, 25, 50 and 100 MiB (Tests) | TRUE | Test table read. | none |
| 14 | A key PATCH of the scanner settings is 403 `session_required` (Security notes) | TRUE | Test body asserts `session_required`. | none |
| 15 | "Rule 8 uses integer arithmetic on whole seconds, so a file of 25 MiB plus one byte gets the same deadline as 25 MiB" (Open questions) | WRONG | `time.Duration` counts nanoseconds. A run of the formula gives 1m0s for 25 MiB and 1m0.00000228s for 25 MiB plus one byte. | See fixes. |

## Gaps

- The note does not say that the reply is read with `bufio.ReadString(0)` and that a read error with a non-empty reply is still parsed. A rebuilder would otherwise treat a reply without NUL as a failure.

## Diagram check

The sequence diagram matches `Scanner.Scan` branch for branch.

## Required fixes

1. Old text:

   ````text
   Rule 8 uses integer arithmetic on whole seconds, so a file of 25 MiB plus one byte gets the same deadline as 25 MiB.
   ````

   New text:

   ````text
   Rule 8 uses integer arithmetic on nanoseconds: the division truncates to a nanosecond before the result is multiplied by 60, so the deadline is a multiple of 60 ns. A file of 25 MiB plus one byte gets 1m0.00000228s, not one minute.
   ````

## Not checked

- Server tests need Postgres and were read, not run.

---
title: "Review: attachment-scanning"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: attachment-scanning

Accuracy review of [[attachment-scanning]] at the pinned commit. Zero-tolerance area (attachments,
security). Every numbered rule and every edge case was checked.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Two imprecise statements. The protocol, the three policies, the
verdict handling, the timeouts and the status fields match the code.

Counts: 40 claims checked (21 rules, 7 edge cases, 12 other), 0 wrong, 2 imprecise, 0 unverifiable.

Method: read `backend/internal/antivirus/antivirus.go` whole, `Server.scanner` in
`backend/internal/server/server.go`, `Server.scanUpload` and `Server.storeUploadedAttachment`,
`scanStatus`, `validScannerAddr` and the settings write in `handler_admin_settings.go`,
`Service.AttachmentScanPolicy`, `AttachmentScanPolicyExplicit`, `AttachmentScanAddress`,
`InfectedHandling`, `settingPolicy`, `InsecureConfigBanner.tsx`, `MalwareScanningSection.tsx`, and
the bodies of the cited tests. No database test was run.

## Claims

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| R1 | Saved address wins, else `CLAMAV_ADDR`; read on every call | TRUE | `Server.scanner` | none |
| R2 | `tcp://host:port` or `unix:///path`; 400 `invalid_scanner_address`; environment value not checked; bare `host:port` dialled as TCP | TRUE | `validScannerAddr`; `Scanner.dial` | none |
| R3 | Dial timeout 5 s; scan timeout max(1 min, n x 60 s / 25 MiB) | TRUE | `New`; `scanTimeoutFor` | none |
| R4 | Request context closes the connection | TRUE | `context.AfterFunc` | none |
| R5 | `zINSTREAM\0`, 4096-byte chunks, four-byte big-endian length, zero terminator | TRUE | `Scanner.Scan` | none |
| R6 | Reply read to its NUL terminator | TRUE | `bufio.NewReader(conn).ReadString(0)` | none |
| R7 | `FOUND`, the name, `unknown`, `OK`, anything else | TRUE | `strings.HasSuffix`, `strings.Fields` | none |
| R8 | "`clean` is returned only after a completed scan that ended in `OK`. Every error path returns `unavailable`." | IMPRECISE | A read error is treated as a failure only when nothing was read: `if err != nil && reply == ""`. A reply that ends without its NUL terminator is still judged by its text. The rule is stricter than the code. The same applies to the sentence in the introduction. | "Every error path returns `unavailable`." -> "Every error before the reply returns `unavailable`. A read error after some reply text has arrived is not an error path: the text read so far is judged." Raise a `> [!question]` on whether an unterminated reply should be `unavailable`. |
| R9 | `zPING\0`, exact `PONG`, status only | TRUE | `Scanner.Ping`; only caller is `scanStatus` | none |
| R10 | Policy default from the address; an unrecognised value never becomes `off` | TRUE | `Service.AttachmentScanPolicy` | none |
| R11 | 400 `invalid_scan_policy` | TRUE | settings write | none |
| R12 | `off` does not scan | TRUE | `scanUpload` first branch | none |
| R13 | Position of the scan in the upload | TRUE | `storeUploadedAttachment` | none |
| R14 | Quarantine accepts, WARN | TRUE | `scanUpload` | none |
| R15 | 422 `infected`, `file rejected: <name>`, WARN, default `refuse` | TRUE | `scanUpload`; `InfectedHandling` | none |
| R16 | Unrecognised handling reads as `refuse` | TRUE | `InfectedHandling` | none |
| R17 | Permissive accepts, WARN | TRUE | `scanUpload` | none |
| R18 | 503 `scanner_unavailable`, `Retry-After: 60`, reason only in the ERROR log | TRUE | `scanUpload` | none |
| R19 | Clean accepted, `virus_name` NULL | TRUE | `scanUpload` returns `"", true` | none |
| R20 | "The verdict is not cached and is not written to any table." | IMPRECISE | Not cached: true. An `infected` verdict under `quarantine` is written, as `attachments.virus_name` (Rule 14). | "is not written to any table" -> "is not stored, except the scanner's name on a quarantined row (Rule 14)" |
| R21 | Infected handling has no effect without a verdict | TRUE | `scanUpload` | none |
| Policy table | Three rows | TRUE | as R10, R17, R18 | none |
| E1 | Unconfigured and `required`: 503 | TRUE | `Scan` returns `ErrNotConfigured`; test read | none |
| E2 to E5 | Dead scanner; clean; unrecognised policy; saved address wins | TRUE | cited tests exist and match | none |
| E6, E7 | `size limit exceeded`; hung daemon | TRUE | default branch; connection deadline | none |
| Flows | State diagram and the 422-before-415 paragraph | TRUE | see below | none |
| Interfaces | `getSecurityWarnings`, `updateSettings`; status fields; step-up keys; 15 minutes | TRUE | `scanStatus` struct tags; `settingPolicy`; `auth.RecentAuthWindow = 15 * time.Minute` | none |
| UI | Two banners and their conditions; settings section and route | TRUE | `InsecureConfigBanner.tsx` lines 77 to 81, 180, 546 | none |
| Configuration | Keys and defaults; compose profile "not read" | TRUE | I read it: `docker/docker-compose.yml` gives the `clamav` service `profiles: [antivirus]`. The note may now cite it. | cite the compose file |
| Security notes | Six items | TRUE | code and Rule references | none |

## Gaps a rebuilder would have to guess

1. `Ping` uses the five-second dial timeout as its whole deadline. Not stated.
2. With no address, `Scan` and `Ping` return `ErrNotConfigured` without dialling.
3. The four `effect` sentences are not given. A rebuilt status would differ in text; `TestSecurityWarnings_ReportWhatScanningIsActuallyDoing` should be read for what it pins.
4. `attachment_storage` in the same response has `writable` and `problem`; the note names the object only.
5. `validScannerAddr` in full: `unix://` with a non-empty path; `tcp://` with a host and a port that `net.SplitHostPort` accepts, both non-empty. An empty string is accepted and clears the setting.
6. The saved address is trimmed. The environment value is not.

## Diagram check

The state diagram matches `scanUpload`: off, clean, infected (quarantine or 422), unavailable
(permissive or 503). Correct.

## Open questions check

All three are real.

## Required fixes

1. Rule 8 and the introduction: weaken the absolute, and raise the question.
2. Rule 20: the quarantine exception.

## Not checked

No database-backed test was run this round. No real `clamd` was used; the protocol was checked
against the client code only.

---
title: "Package antivirus"
type: package
area: code-map
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/antivirus/**
  - backend/internal/domain/attachment/scanpolicy.go
design_sections:
  - Attachment scanning
migrations: []
openapi_tags: []
aliases: [antivirus package, clamd client]
---
# Package antivirus

`backend/internal/antivirus`

## Responsibility

The package sends an uploaded file to a ClamAV `clamd` daemon and returns one of three verdicts: Clean, Infected, or Unavailable. It also pings the daemon. It never decides what an Unavailable verdict means for an upload: that choice belongs to the scan policy (defined in the attachment domain, read by the admin domain) and the upload handler (see Rules 12 to 15). The package does not store files, read settings, or write audit rows.

**Spec:** `DESIGN.md`, section "Attachment scanning". This note maps the spec to the package. DESIGN.md wins on conflict.

See also [[pkg-attempt]] for the attempt package that holds the counted-attempt outcome type.

## Imports

- Allowed: the standard library (`bufio`, `context`, `encoding/binary`, `errors`, `fmt`, `net`, `strings`, `time`) and one package of the module, `internal/domain/attachment`, for the scan-policy type and its three constants (see `Policy` below). The package is no longer a leaf: since the policy moved into the attachment domain, the dependency points from the scanner to the domain, and `internal/domain/admin` no longer imports `internal/antivirus`. (src: backend/internal/domain/attachment/scanpolicy.go#ScanPolicy)
- Forbidden: the code forbids no import. The package reads no settings and no environment variables; the address is passed in by `New`, so the precedence between the saved setting and `CLAMAV_ADDR` stays in the server (Rule 14).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Verdict` | type | String type with three values (below). (src: backend/internal/antivirus/antivirus.go#Verdict) |
| `Clean` | const | The file was scanned and nothing was found. Set only after a completed scan. (src: backend/internal/antivirus/antivirus.go#Clean) |
| `Infected` | const | The daemon named a virus. (src: backend/internal/antivirus/antivirus.go#Infected) |
| `Unavailable` | const | No scan happened: no address, unreachable, a failed conversation, or an unparseable reply. (src: backend/internal/antivirus/antivirus.go#Unavailable) |
| `Result` | type | The outcome of one scan: `Verdict`, `Virus` (the name, for Infected) and `Reason` (an error, for Unavailable and for operators). (src: backend/internal/antivirus/antivirus.go#Result) |
| `Policy` | type | An alias of `attachment.ScanPolicy`: what an Unavailable verdict means for an upload (`off`, `required` or `permissive`). The type and its values are declared in the attachment domain so the settings reader needs no scanner. (src: backend/internal/antivirus/antivirus.go#Policy) (src: backend/internal/domain/attachment/scanpolicy.go#ScanPolicy) |
| `PolicyOff`, `PolicyRequired`, `PolicyPermissive` | const | The three policy values, each an alias of `attachment.ScanPolicyOff`, `ScanPolicyRequired` and `ScanPolicyPermissive`. (src: backend/internal/antivirus/antivirus.go#PolicyOff) (src: backend/internal/antivirus/antivirus.go#PolicyRequired) (src: backend/internal/antivirus/antivirus.go#PolicyPermissive) |
| `ValidPolicy` | func | Reports whether a string is exactly one of the three policy values; it calls `attachment.ValidScanPolicy`. (src: backend/internal/antivirus/antivirus.go#ValidPolicy) (src: backend/internal/domain/attachment/scanpolicy.go#ValidScanPolicy) |
| `ErrNotConfigured` | var | The reason on every scan of an unconfigured scanner. (src: backend/internal/antivirus/antivirus.go#ErrNotConfigured) |
| `Scanner` | type | A client for one daemon address. It holds the address and the dial timeout, and no connection. (src: backend/internal/antivirus/antivirus.go#Scanner) |
| `New` | func | Returns a `*Scanner` for an address, including an empty one. It never returns nil. (src: backend/internal/antivirus/antivirus.go#New) |
| `Scanner.Configured` | method | True when the address is not empty. (src: backend/internal/antivirus/antivirus.go#Scanner.Configured) |
| `Scanner.Scan` | method | Streams the bytes to the daemon with INSTREAM and maps the reply to a Result. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) |
| `Scanner.Ping` | method | Sends `zPING` and requires the exact reply `PONG`. (src: backend/internal/antivirus/antivirus.go#Scanner.Ping) |
| `Scanner.dial` | method | Dials a `unix://` path or a `tcp://` address. (src: backend/internal/antivirus/antivirus.go#Scanner.dial) |
| `scanTimeoutFor` | func | The deadline for a scan of n bytes. (src: backend/internal/antivirus/antivirus.go#scanTimeoutFor) |

## Who calls it

- `internal/server` (`Server.scanner`) builds a scanner per upload from the saved address, else `CLAMAV_ADDR`, and returns an error when the saved address cannot be read. (src: backend/internal/server/server.go#Server.scanner) (src: backend/internal/server/server.go#Server.scannerAt)
- `internal/server` upload path (`Server.scanUpload`) calls `Scan` and branches on the verdict and the policy. (src: backend/internal/server/handler_attachments.go#Server.scanUpload)
- `internal/server` (`Server.scanStatus`) calls `Ping` to report whether the configured scanner is reachable to the admin screens. (src: backend/internal/server/handler_admin_settings.go#Server.scanStatus)
- `internal/server` settings validation uses `ValidPolicy` for the `attachment_scan_policy` key. (src: backend/internal/server/handler_admin_settings.go#choiceSettings)
- `internal/domain/admin` no longer imports this package. It reads the policy through the attachment domain's type and derives the default itself. (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanPolicy)

## Rules

1. A scan opens a new connection, sends `zINSTREAM` followed by a NUL byte, sends the file in chunks of at most 4096 bytes, each prefixed with its length as a 4-byte big-endian integer, and ends with a zero-length chunk. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan)
2. `Scan` returns Clean only when the reply, after trimming trailing NUL and newline bytes, ends in `OK`. Every other path returns Unavailable, and no path returns Clean without a completed scan. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning)
3. A reply that ends in `FOUND` is Infected. The virus name is the second-to-last whitespace-separated field of the reply, and `unknown` when the reply has fewer than two fields. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_ReadsARealVerdict)
4. A reply that matches neither suffix, including an `ERROR` reply, is Unavailable, and its text is kept in `Reason`. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning)
5. The reply is read up to the NUL terminator, not with one read, so a reply split across TCP segments is read whole. Any read error, including one after some of the reply has arrived, makes the scan Unavailable. A reply that is cut before its NUL terminator is therefore not a verdict, whatever text it holds. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_ASplitReplyIsNotMistakenForClean) (test: backend/internal/antivirus/antivirus_test.go#TestScan_AnUnterminatedReplyIsNotAVerdict) (test: backend/internal/antivirus/antivirus_test.go#TestScan_ACancelAfterAPartialReplyIsUnavailable)
6. An empty address gives a Scanner whose every scan returns Unavailable with `ErrNotConfigured`. `New` never returns nil, so a caller cannot dereference a nil scanner. (src: backend/internal/antivirus/antivirus.go#New) (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning)
7. The dial timeout is 5 seconds. A `unix://` address dials a Unix socket at the path after the prefix. Any other address is dialled as TCP with a `tcp://` prefix removed. (src: backend/internal/antivirus/antivirus.go#New) (src: backend/internal/antivirus/antivirus.go#Scanner.dial)
8. The connection deadline for a scan is `scanTimeoutFor(len(data))`: about one minute for every 25 MiB of file, computed as the byte count times one second, divided by 25 MiB, times 60. The result is never less than one minute, so a file of 25 MiB or less gets one minute. (src: backend/internal/antivirus/antivirus.go#scanTimeoutFor) (test: backend/internal/antivirus/scan_timeout_test.go#TestScanTimeoutFor)
9. Cancelling the context closes the connection, so an abandoned upload does not hold a daemon worker until the deadline. A cancelled scan returns Unavailable. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_CancellingReleasesTheScan)
10. `Ping` sends `zPING`, reads the reply up to its NUL terminator, trims trailing NUL and newline bytes from it, and succeeds only on an exact `PONG`. Any read error fails the ping, including a `PONG` cut before its terminator. Any other reply is an error that names the reply. (src: backend/internal/antivirus/antivirus.go#Scanner.Ping) (test: backend/internal/antivirus/antivirus_test.go#TestPing_RequiresAnActualPong) (test: backend/internal/antivirus/antivirus_test.go#TestPing_AnUnterminatedPongIsNotAlive)
11. `ValidPolicy` is case-sensitive and accepts exactly `off`, `required` and `permissive`. (src: backend/internal/antivirus/antivirus.go#ValidPolicy) (test: backend/internal/antivirus/antivirus_test.go#TestValidPolicy)
12. The package names no default policy. The default is chosen in the admin domain: a stored valid policy wins; otherwise `required` when a scanner address is configured, and `off` when none is. An invalid stored value falls back to the same default, so a typo does not disable scanning. A read of the setting that fails is an error, never the derived default: `Service.ReadAttachmentScanPolicy` returns it, and `Service.AttachmentScanPolicy` (used only for display) falls back to the derived default. (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanPolicy) (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy) (test: backend/internal/server/handler_attachments_scan_test.go#TestScanPolicy_DefaultsOnWhetherAScannerIsConfigured) (test: backend/internal/server/handler_attachments_scan_test.go#TestScanPolicy_AnUnrecognisedValueDoesNotDisableScanning)
13. The upload handler, when the policy is `off`, accepts the upload without calling `Scan`. When it cannot read the saved scanner address or the saved policy, it refuses the upload with the generic internal error (status 500, code `internal_error`), logs the key, and stores nothing, because with no address the derived policy is `off` and a read fault must not store a file unscanned. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScannerAddressIs500NotUnscanned) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScanPolicyIs500NotUnscanned) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_OffSkipsScanningEntirely)
14. The scanner address is the saved `attachment_scan_address` setting (trimmed) when it is not empty, and the `CLAMAV_ADDR` environment value otherwise. The saved value wins. A saved value that is not a string reads as no address. (src: backend/internal/server/server.go#Server.scannerAt) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanAddress) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_TheSavedAddressWinsOverTheEnvironment)
15. For an Infected verdict the upload handler refuses the file with status 422 and code `infected`, unless the administrator chose quarantine; under quarantine the handler accepts the file and returns the virus name to its caller. For an Unavailable verdict the handler accepts the file only under `permissive`. Under `required` it refuses with status 503, code `scanner_unavailable` and `Retry-After: 60`, and the message does not name the internal reason. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_IsRefusedWhenItCannotBeScanned) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_InfectedFileIsRefused) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_PermissiveAcceptsWhatItCannotScan)

## Edge cases

1. The daemon accepts the connection and hangs up mid-stream: Unavailable, never Clean. (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning)
2. Nothing listens on the address: Unavailable. (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning)
3. The daemon replies `stream: ERROR size limit exceeded`: Unavailable with the reply in `Reason`. (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning)
4. The daemon replies with text that is neither OK nor FOUND (for example `what`): Unavailable. (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning)
5. A file larger than one 4096-byte chunk: the chunks are sent and the reply is read as a verdict. (test: backend/internal/antivirus/antivirus_test.go#TestScan_ReadsARealVerdict)
6. The verdict `Win.Trojan.LOOK FOUND` arrives as two TCP segments split after `OK`: Infected with that name, not Clean. (test: backend/internal/antivirus/antivirus_test.go#TestScan_ASplitReplyIsNotMistakenForClean)
7. Ping on an unconfigured scanner: `ErrNotConfigured`. (test: backend/internal/antivirus/antivirus_test.go#TestPing)
8. Ping on an address nothing listens on: an error. (test: backend/internal/antivirus/antivirus_test.go#TestPing)
9. A reply cut before its NUL terminator, for example `stream: OK` or `stream: Eicar-Test-Signature FOUND` with no NUL: Unavailable, never Clean or Infected. (test: backend/internal/antivirus/antivirus_test.go#TestScan_AnUnterminatedReplyIsNotAVerdict)
10. The connection is cancelled after `stream: OK` has arrived but before the NUL: Unavailable, not Clean. (test: backend/internal/antivirus/antivirus_test.go#TestScan_ACancelAfterAPartialReplyIsUnavailable)
11. A `PONG` cut before its NUL terminator: Ping returns an error. (test: backend/internal/antivirus/antivirus_test.go#TestPing_AnUnterminatedPongIsNotAlive)
12. The `unix://` address form: the dial uses a Unix socket. No test pins this. (src: backend/internal/antivirus/antivirus.go#Scanner.dial)

> [!question] No test pins this. The `unix://` branch in `Scanner.dial` has no test that dials a socket. Only `tcp://` addresses appear in the antivirus tests.

13. A scan with no `infected` name in the reply: the name is `unknown` (Rule 3). No test pins this. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan)

> [!question] No test pins this. The `unknown` fallback when a `FOUND` reply has fewer than two fields is not exercised.

14. A deadline on a scan whose file is larger than 25 MiB: the deadline grows with the file (Rule 8). The test pins the deadline function, not a live scan. (src: backend/internal/antivirus/antivirus.go#scanTimeoutFor)

## Flows

```mermaid
sequenceDiagram
    participant H as Upload handler
    participant S as Scanner
    participant D as clamd
    H->>S: Scan(ctx, data)
    alt address empty
        S-->>H: Unavailable (ErrNotConfigured)
    else dial fails
        S-->>H: Unavailable
    else connected
        S->>D: zINSTREAM NUL
        loop each 4096-byte chunk
            S->>D: 4-byte length, chunk
        end
        S->>D: 4 zero bytes
        D-->>S: reply up to NUL (a read error before NUL is Unavailable)
        alt ends in FOUND
            S-->>H: Infected (name)
        else ends in OK
            S-->>H: Clean
        else anything else
            S-->>H: Unavailable
        end
    end
```

Scan path of the package, with every branch that returns a verdict. The handler then applies the policy (Rule 15). Drawn from `Scanner.Scan`. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan)

## Interfaces

### REST

Not applicable: the package has no routes. The admin settings and upload routes that use it are in [[attachment-scanning]] and [[settings-keys]].

### MCP tools

Not applicable.

### UI

Not applicable: the package has no pages. The scanner state the admin screens show comes from `Ping` (Rule 10), through `Server.scanStatus`.

## Configuration

- `CLAMAV_ADDR` (no default; empty means no scanner): the fallback address when no saved address exists. Read in `internal/config` (`Config.ClamAVAddr`), see [[configuration-loading]] and [[env-vars]]. (src: backend/internal/config/config.go#Config.ClamAVAddr)
- `attachment_scan_address` (saved setting, empty by default): the address that wins over `CLAMAV_ADDR`. See [[settings-keys]]. (src: backend/internal/domain/admin/service.go#Service.AttachmentScanAddress)
- `attachment_scan_policy` (saved setting): `off`, `required` or `permissive`. See [[settings-keys]] and [[attachment-scanning]].
- The dial timeout (5 seconds, set in `New`) and the scan deadline (Rule 8) are fixed in this package, not settings.

> [!question] The comment on `Config.ClamAVAddr` says "When empty, virus scanning is skipped." At the pinned commit an empty address makes the scanner unconfigured, and the policy default is then `off`, so scanning is skipped only by default. An operator who sets the policy to `required` and leaves the address empty gets every upload refused with `scanner_unavailable`. The comment describes the default, not every case. (src: backend/internal/config/config.go#Config.ClamAVAddr) (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy)

## Events and audit

The package writes no events and no audit rows. The upload handler logs a warning for an infected upload, for an upload accepted under `permissive`, and an error for an upload refused under `required` (`internal/server/handler_attachments.go#Server.scanUpload`). Those are log lines, not audit entries.

## Security notes

- The package keeps "could not scan" apart from "clean" in its type (`Verdict`), so a failed scan cannot read as a pass. (src: backend/internal/antivirus/antivirus.go#Verdict)
- The refusal under `required` does not repeat the internal reason to the caller (Rule 15). (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_IsRefusedWhenItCannotBeScanned)
- A PATCH of `attachment_scan_address` or `attachment_scan_policy` with an API key stored with the legacy `settings:write` scope is refused with status 403 and code `session_required` (an administrator's key without it gets `insufficient_scope`; a staff member's key and an OAuth client get `forbidden`), so a machine credential cannot disable scanning or repoint it. (test: backend/internal/server/handler_attachments_scan_test.go#TestSettings_ScannerKeysRequireASession)
- The package reads the reply up to the NUL terminator, so a split reply cannot be taken for Clean, and a reply cut short by a read error is Unavailable (Rule 5).

## Tests that pin it

- `backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning`: Clean is never returned for an unconfigured, unreachable, hung-up or garbled scan.
- `backend/internal/antivirus/antivirus_test.go#TestScan_ReadsARealVerdict`: a clean reply, an infected reply with its name, and a multi-chunk file.
- `backend/internal/antivirus/antivirus_test.go#TestScan_CancellingReleasesTheScan`: cancellation ends a scan against a daemon that never answers.
- `backend/internal/antivirus/antivirus_test.go#TestScan_ASplitReplyIsNotMistakenForClean`: a reply in two segments.
- `backend/internal/antivirus/antivirus_test.go#TestScan_AnUnterminatedReplyIsNotAVerdict`: three replies cut before the NUL terminator are Unavailable.
- `backend/internal/antivirus/antivirus_test.go#TestScan_ACancelAfterAPartialReplyIsUnavailable`: a cancel after `stream: OK` has arrived is Unavailable.
- `backend/internal/antivirus/antivirus_test.go#TestPing`: a live daemon, an absent one, and an unconfigured scanner.
- `backend/internal/antivirus/antivirus_test.go#TestPing_RequiresAnActualPong`: only `PONG` counts.
- `backend/internal/antivirus/antivirus_test.go#TestPing_AnUnterminatedPongIsNotAlive`: a `PONG` without its NUL is not a live daemon.
- `backend/internal/antivirus/antivirus_test.go#TestValidPolicy`: the accepted and refused policy strings.
- `backend/internal/domain/attachment/scanpolicy_test.go#TestScanPolicy_AntivirusAliases`: the antivirus package's policy names are the attachment package's (an external test in `package attachment_test`), and `#TestValidScanPolicy` holds the accepted values.
- `backend/internal/antivirus/scan_timeout_test.go#TestScanTimeoutFor`: the deadline at 0, 25, 50 and 100 MiB.
- `backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScannerAddressIs500NotUnscanned` and `#TestUpload_AnUnreadableScanPolicyIs500NotUnscanned`: a failed read of either setting refuses the upload with 500 and stores nothing (server tests need Postgres).
- `backend/internal/server/handler_attachments_scan_test.go#TestUpload_UsesTheSavedScannerAddressNotOnlyTheEnvironment`: the saved address is used (server tests need Postgres; this note cites the body only).

## Rebuild checklist

- [ ] C1 n/a: the package has no tables
- [ ] C2 n/a: no routes
- [ ] C3 n/a: no MCP tools
- [ ] C4 `CLAMAV_ADDR` and the two saved keys linked (Configuration)
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: no events or audit entries (log lines only, stated)
- [ ] C7 n/a: no pages
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: none governs the scanner itself; [[adr-0004-attachments-download-only]] concerns the download route and is linked from [[attachment-scanning]]
- [ ] C10 open questions flagged
- [ ] C11 the three verdicts, the chunk framing, the deadline formula, and the policy default are stated here
- [ ] A rebuild talks to clamd with the framing of Rule 1, never returns Clean without an `OK` reply, and keeps Unavailable as a distinct verdict.

## Open questions

> [!question] Rule 8 uses integer arithmetic on nanoseconds: the division truncates to a whole nanosecond before the result is multiplied by 60, so the deadline is a multiple of 60 ns. A file of 25 MiB plus one byte gets 1m0.00000228s, not one minute. Whether a rebuild should match this exactly is not stated in DESIGN.md.

> [!question] The comment on `Config.ClamAVAddr` and the actual default disagree in one case (see Configuration). Which is the intended behaviour?

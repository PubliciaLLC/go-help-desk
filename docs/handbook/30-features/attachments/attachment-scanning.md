---
title: Attachment scanning
type: chapter
area: features
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/antivirus/**
  - backend/internal/server/handler_attachments.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/server/server.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/domain/admin/service.go
  - backend/internal/config/config.go
  - backend/internal/domain/attachment/quarantine.go
  - backend/internal/domain/attachment/scanpolicy.go
  - frontend/src/components/InsecureConfigBanner.tsx
  - frontend/src/pages/admin/settings/sections/MalwareScanningSection.tsx
design_sections:
  - Attachment scanning
migrations: ["000023"]
openapi_tags: ["Attachments", "Admin: Settings"]
aliases: [ClamAV, scanner, attachment_scan_policy, quarantine]
---
# Attachment scanning

Every upload is sent to a ClamAV daemon before it is stored. A file the daemon
identifies is refused, or kept wrapped as a quarantine sample, at the operator's
choice. A file the daemon cannot look at is refused or accepted, by a policy the
operator chooses. The scanner reports a file clean only when the daemon's reply ends in
`OK` and is read to its NUL terminator (Rule 8). This chapter covers the scanner, the three policies, the verdicts, and
the warnings an administrator sees when scanning is not doing what the settings say.

**Spec:** `DESIGN.md`, section "Attachment scanning". This note maps the spec to the
code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the ClamAV client, the scanner address and where it comes from, the three policies,
the verdict handling in the upload, the quarantine choice, the live status and the two
banners.

Out: the upload checks before and after the scan ([[attachment-upload-and-storage]]).
The reputation providers, which look up a hash and do not scan
([[attachment-reputation]]). The download refusal ([[attachment-download-only]]).

## Concepts

- **Scanner**: a ClamAV `clamd` daemon, reached over TCP or a Unix socket, using the
  `INSTREAM` command. See [[glossary#Scanner]].
- **Verdict**: `clean`, `infected` or `unavailable` (`antivirus.Verdict`). `unavailable`
  means no scan happened, and is never read as clean.
- **Policy**: what an `unavailable` verdict means for an upload: `off`, `required` or
  `permissive`. The type is `attachment.ScanPolicy` in the domain package, so the settings
  reader needs no scanner; `antivirus.Policy` and its three constants are aliases of it.
  (src: backend/internal/domain/attachment/scanpolicy.go#ScanPolicy) (src: backend/internal/antivirus/antivirus.go#Policy)
- **Infected handling**: what an `infected` verdict does for an upload: `refuse` or
  `quarantine` (`admin.InfectedHandling*`).
- **Quarantine**: the operator's choice to keep an infected upload as a ZIP, with the
  password `infected`, under the name plus `.zip` (see [[attachment-upload-and-storage]] Rule 18).
- **Stale off**: scanning is off only by default, no valid policy is stored (an unset or unrecognised value), no address is
  set, and the instance already holds attachments (`StaleOff`).

## Data

| Table | Role here | Data note |
|---|---|---|
| `attachments` | `virus_name` is set only on a quarantined row. NULL means the file was not identified as malicious. NULL does not mean scanned and clean. | [[data-attachments#attachments]] |
| `settings` | The scanner address, the policy, the infected handling, and the policy-explicit flag are read from here. | [[settings-keys]] |

The migration that added `virus_name` is `000023`. The schema records no scan status: a
NULL `virus_name` covers a clean scan, a scan under policy `off`, and an acceptance under
`permissive` with the scanner down (see Security notes).

## Rules

1. The scanner address comes from the saved setting `attachment_scan_address` when it is non-empty after trimming. Otherwise it comes from the environment variable `CLAMAV_ADDR`, read into `Config.ClamAVAddr` with no default. The saved value is read on every upload, so a change applies without a restart. A missing row, and a value that is not a string, read as no saved address, so the environment's stands. (src: backend/internal/server/server.go#Server.scanner) (src: backend/internal/server/server.go#Server.scannerAt) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanAddress) (src: backend/internal/config/config.go#Config.ClamAVAddr) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_TheSavedAddressWinsOverTheEnvironment)
2. An address is accepted as `tcp://host:port` or `unix:///path/to/socket`. The settings write refuses any other non-empty string with 400 `invalid_scanner_address`, and a value that is not a string with 400 `bad_request`. The environment value is not checked. The dialler treats a `unix://` prefix as a Unix socket and any other value as TCP, after removing a leading `tcp://`, so a bare `host:port` from the environment is dialled as TCP. (src: backend/internal/server/handler_admin_settings.go#validScannerAddr) (src: backend/internal/antivirus/antivirus.go#Scanner.dial) (test: backend/internal/server/handler_attachments_scan_test.go#TestSettings_RefuseAnInvalidScanPolicyAndAddress)
3. The dial timeout is five seconds (`antivirus.New`). A scan over a healthy connection is bounded by `scanTimeoutFor` of the file's size: one minute for every 25 MiB of file, and never less than one minute (so 60 seconds up to 25 MiB, two minutes at 50 MiB, four at 100 MiB). The deadline covers the whole conversation. (src: backend/internal/antivirus/antivirus.go#scanTimeoutFor) (src: backend/internal/antivirus/antivirus.go#New) (test: backend/internal/antivirus/scan_timeout_test.go#TestScanTimeoutFor)
4. The upload context is also watched. If the request ends, the connection is closed, so an abandoned upload does not hold a daemon worker for the whole timeout. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_CancellingReleasesTheScan)
5. A scan writes `zINSTREAM\0`, then the bytes in chunks of at most 4096 bytes, each preceded by its length as a four-byte big-endian integer, then a zero-length chunk. The bytes are read from the received file a chunk at a time (`Scanner.ScanReader`; `Scanner.Scan` of a slice is the same call over the slice), so the file is never held whole. A file that cannot be read to its end is `unavailable`, never `clean`. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan)
6. The reply is read up to its NUL terminator, not in one read, so a reply split across packets is read whole. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_ASplitReplyIsNotMistakenForClean)
7. A reply ending in `FOUND` is `infected`. The name is the second-last whitespace-separated field, and `unknown` when there are fewer than two fields. A reply ending in `OK` is `clean`. Any other reply, including `ERROR` and clamd's `size limit exceeded`, is `unavailable`. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_ReadsARealVerdict)
8. `clean` is returned only when the reply text ends in `OK`, and only after the reply has been read to its NUL terminator. Any error on the way returns `unavailable`: a dial, a deadline, a failed stream write, and a failed read of the verdict. The read error counts whether or not some reply text arrived first, so a reply cut off before its NUL terminator is `unavailable` and never `clean`, even when its text ends in `OK`. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning) (test: backend/internal/antivirus/antivirus_test.go#TestScan_AnUnterminatedReplyIsNotAVerdict) (test: backend/internal/antivirus/antivirus_test.go#TestScan_ACancelAfterAPartialReplyIsUnavailable)
9. `Scanner.Ping` sends `zPING\0` and accepts only the exact reply `PONG`. The whole exchange, write and read, has a five-second deadline (the dial timeout). It is used only by the live status below, never on an upload. (src: backend/internal/antivirus/antivirus.go#Scanner.Ping) (test: backend/internal/antivirus/antivirus_test.go#TestPing_RequiresAnActualPong)
10. The policy is `attachment_scan_policy` when that holds `off`, `required` or `permissive`. Otherwise it is `required` when a scanner address is configured, and `off` when none is. An unrecognised stored value takes the same default as an unset one: `required` when a scanner address is configured, and `off` when none is. An upload reads it with `ReadAttachmentScanPolicy`, which reports a failed read as an error (Rule 23). `AttachmentScanPolicy` is the display form for the status page: on a failed read it gives the same derived default. (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanPolicy) (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy) (src: backend/internal/domain/attachment/scanpolicy.go#ValidScanPolicy) (test: backend/internal/server/handler_attachments_scan_test.go#TestScanPolicy_DefaultsOnWhetherAScannerIsConfigured) (test: backend/internal/server/handler_attachments_scan_test.go#TestScanPolicy_AnUnrecognisedValueDoesNotDisableScanning)
11. The settings write refuses a value other than `off`, `required` or `permissive` with 400 `invalid_scan_policy`. A value that is not a string and not `null` (a number, a boolean, an object or a list) is refused with the same code and the message "scan policy must be a string"; `null` and any other string get "scan policy must be one of: off, required, permissive". (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_attachments_scan_test.go#TestSettings_RefuseAnInvalidScanPolicyAndAddress) (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_ChoiceSettingsRefusalsAreUnchanged)
12. The policy `off` does not scan. The upload is stored with `virus_name` NULL, and the admin page says so. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_OffSkipsScanningEntirely)
13. The scan runs for every upload that reaches it, after the type check, the read, the detection and the mismatch check, and before any rewrite of the bytes. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
14. An `infected` verdict with infected handling `quarantine` accepts the upload. The scanner's name goes to `virus_name`, and the bytes are wrapped (attachment upload Rule 18). A log line at WARN records the quarantine. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (test: backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_QuarantineStoresTheSampleWrappedAndSaysWhatItIs)
15. An `infected` verdict with any other infected handling answers 422 `infected`. The message is `file rejected: <virus name>`, which names the signature to the caller. The upload is not stored, and a WARN line records it. The default infected handling is `refuse`. Naming the detection to whoever uploaded the file, a guest included, is intended (owner ruling S-13): the name is how an operator tells a false positive from a real detection, and a quarantined file's `virus_name` is already shown to requesters and guests. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (spec: DESIGN.md, section "Attachment scanning") (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_InfectedFileIsRefused) (src: backend/internal/domain/admin/service.go#Service.InfectedHandling) (test: backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_InfectedIsRefusedUnlessTheOperatorChoseQuarantine)
16. An unrecognised infected-handling value reads as `refuse`. (src: backend/internal/domain/admin/service.go#Service.InfectedHandling)
17. An `unavailable` verdict under policy `permissive` accepts the upload with `virus_name` NULL and logs a WARN line. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_PermissiveAcceptsWhatItCannotScan)
18. An `unavailable` verdict under policy `required` answers 503 `scanner_unavailable` with `Retry-After: 60`. The message says the scanner is unavailable and does not give the reason. The reason goes to an ERROR log line. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_IsRefusedWhenItCannotBeScanned)
19. A clean verdict accepts the upload with `virus_name` NULL. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_CleanFileFromALiveScannerIsAccepted)
20. The verdict is not cached. Each upload scans again. The only verdict kept is an `infected` one under `quarantine`, as the scanner's name in `attachments.virus_name` (Rule 14). (src: backend/internal/antivirus/antivirus.go#Scanner.Scan)
21. The scanner handles an `infected` verdict only when one was returned. With policy `off`, or with an unreachable scanner under `permissive`, no file is identified as infected, so infected handling has no effect. (src: backend/internal/domain/admin/service.go#Service.InfectedHandling) (test: backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_QuarantineStoresTheSampleWrappedAndSaysWhatItIs)
22. A restricted session (the account holds a second factor that the session has not proved, `auth.Restricted`) is refused every route in the Interfaces table with `403 mfa_cleanup_required` before the route's own checks run, including the security-warnings read and the settings PATCH. None of those routes is on the cleanup allow list. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)
23. A saved `attachment_scan_address` or `attachment_scan_policy` that cannot be read answers 500 `internal_error`, and the upload is not stored. The read error goes to the log naming the key, and the body carries no address. This is a fault, not "no address": with no address the default policy is `off`, so a read failure treated as absent would store the file unscanned. `scanUpload` checks the scanner address first, then the policy, before it scans. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (src: backend/internal/server/server.go#Server.scanner) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanPolicy) (spec: DESIGN.md, section "Attachment scanning") (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScannerAddressIs500NotUnscanned) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScanPolicyIs500NotUnscanned)
24. The security-warnings status reads the address and the policy in their display forms (`AttachmentScanAddress`, `AttachmentScanPolicy`): a failed read shows the environment's scanner and the derived policy for that page load, and does not fail the page. (src: backend/internal/server/handler_admin_settings.go#Server.scanStatus) (src: backend/internal/domain/admin/service.go#Service.AttachmentScanAddress) (spec: DESIGN.md, section "Attachment scanning")

### The three policies

| Policy | Unscannable upload (verdict `unavailable`) | Default when |
|---|---|---|
| `off` | Not scanned at all. Accepted. | No address is configured and no valid policy is saved. |
| `required` | 503 `scanner_unavailable`, `Retry-After: 60`. | An address is configured and no valid policy is saved. |
| `permissive` | Accepted, `virus_name` NULL, WARN log. | Only when an administrator saves it. |

The infected verdict is independent of the policy. Infected handling applies under
`required` and `permissive` alike (Rules 14 and 15).

## Flows

The scanner verdict decides the upload, as `scanUpload` runs it.

```mermaid
stateDiagram-v2
    [*] --> PolicyCheck
    PolicyCheck --> Stored: policy off, no scan
    PolicyCheck --> Scan: policy required or permissive
    Scan --> Clean: OK
    Scan --> Infected: FOUND
    Scan --> Unavailable: any other reply, error or timeout
    Clean --> Stored: virus_name NULL
    Infected --> Quarantined: infected handling quarantine
    Infected --> Refused422: infected handling refuse (default)
    Unavailable --> Stored: policy permissive, WARN
    Unavailable --> Refused503: policy required
    Quarantined --> [*]: wrapped with virus_name set
    Refused422 --> [*]
    Refused503 --> [*]
    Stored --> [*]
```

Caption: the verdict states and what the upload does with each, as
`Server.scanUpload` and `Scanner.Scan` decide them. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (src: backend/internal/antivirus/antivirus.go#Scanner.Scan)

Order of the refusals on a single upload, for a file that is both infected and a
mismatch: the scan runs first, so the 422 `infected` answer comes before the 415
`invalid_file` mismatch answer. A mismatch that is not infected reaches its own refusal
after the scan. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/admin/security-warnings` | `getSecurityWarnings` | Administrator (the admin router requires the settings resource). Returns `attachment_scanning` and `attachment_storage`. |
| PATCH | `/api/v1/admin/settings` | `updateSettings` | Session only; a machine credential is refused (an administrator's key `403 insufficient_scope`, a staff member's key or an OAuth client `403 forbidden`). `attachment_scan_policy`, `attachment_infected_handling` and `attachment_scan_address` need a step-up session (a session that proved itself in the last 15 minutes). See [[settings]]. |

`attachment_scanning` carries `policy`, `configured`, `reachable` (a live ping, Rule 9),
`effect` (one sentence), `policy_explicit` and `stale_off`
(src: backend/internal/server/handler_admin_settings.go#scanStatus). The route is
registered in `Server.adminRouter` (src: backend/internal/server/routes.go#Server.adminRouter).

Settings write-policy: `attachment_scan_policy`, `attachment_infected_handling`,
`attachment_mismatch_handling`, `attachment_allowed_types` and `attachment_scan_address`
are step-up writes. A machine credential cannot write any setting
(src: backend/internal/domain/admin/settings.go#settingPolicy).

### MCP tools

None.

### UI

- `frontend/src/components/InsecureConfigBanner.tsx`: two banners. "Attachment scanner
  unreachable" shows when the policy is not `off` and `reachable` is false. "Attachments
  are not being scanned" shows when `stale_off` is true.
- `frontend/src/pages/admin/settings/sections/MalwareScanningSection.tsx`: the policy,
  the infected handling and the address, under File Attachments
  (route `/admin/settings/attachments`). The mismatch handling is on the same page, in
  `frontend/src/pages/admin/settings/sections/UploadsSection.tsx`.
- `frontend/src/components/ticket/QuarantinedBadge.tsx` and
  `frontend/src/components/ticket/AttachmentList.tsx` show the quarantined state on a row.
  In the ticket list, staff and administrators see a "Quarantined file" badge.

![Ticket with a red quarantine banner, and an attachment panel showing a flagged file with its scanner signature and its VirusTotal and CIRCL results](../../assets/screenshots/12-quarantined-attachment.png)

*Screen: ticket with a quarantined attachment, signed in as Jordan Blake (staff), main seed. Shot 12-quarantined-attachment.png, captured at 7ca7e671078d.*

![File Attachments settings: allowed file types, the malware scanning policy and the reputation lookup switches](../../assets/screenshots/14-admin-settings-attachments.png)

*Screen: system settings, file attachments, signed in as Alex Rivera (admin), main seed. Shot 14-admin-settings-attachments.png, captured at 7ca7e671078d.*

## Configuration

| Key or variable | Default | What it changes here |
|---|---|---|
| [[settings-keys#attachment_scan_policy]] | unset, so `required` with an address and `off` without | The policy (Rule 10). |
| [[settings-keys#attachment_scan_address]] | unset | The scanner address. It overrides `CLAMAV_ADDR` once saved (Rule 1). |
| [[settings-keys#attachment_infected_handling]] | `refuse` | `refuse` or `quarantine` for an infected verdict (Rules 14 and 15). |
| `CLAMAV_ADDR` | none | The scanner address when the setting is unset (Rule 1). See [[env-vars]]. |

Compose ships ClamAV as an opt-in profile. The banner text names the profile
`COMPOSE_PROFILES=antivirus` (src: frontend/src/components/InsecureConfigBanner.tsx#InsecureConfigBanner). The
compose file is not read for this note.

## Events and audit

- No event is raised for a scan.
- No `audit_log` row is written for a scan or a refusal. The handler writes structured log
  lines instead: WARN for an infected upload (refused or quarantined), WARN for a permissive
  acceptance, and ERROR for a refusal because the scanner could not scan
  (src: backend/internal/server/handler_attachments.go#Server.scanUpload). See [[audit]].

## Security notes

- **Clean is not the absence of a finding.** A NULL `virus_name` is the same value for a
  clean scan, a file stored under policy `off` (never scanned), and a file accepted under `permissive`
  with the scanner down. Anyone reading the table must read the policy too (Rule 12, Rule 17, Rule 19).
- **`refuse` reveals the signature.** The 422 message carries the scanner's name for the
  detection, as Rule 15 states.
- **The quarantine password is public.** The ZIP password `infected` is a constant in the
  source. It keeps an on-access scanner from removing the sample from storage, and it is
  not a secret (src: backend/internal/domain/attachment/quarantine.go#QuarantinePassword).
- **A hostile daemon can answer clean.** The address is therefore a step-up setting, and
  an API key cannot change it (src: backend/internal/domain/admin/settings.go#settingPolicy).
- **Address validation.** The settings write validates the address shape, so a typo
  fails at save time. Private addresses are allowed, because a ClamAV on the same network
  is the normal deployment (src: backend/internal/server/handler_admin_settings.go#validScannerAddr).
- **The 503 hides the reason.** The message says the scanner is unavailable, and not
  why, so internal hosts are not shown to the caller (Rule 18).

## Tests that pin it

Go, `backend/internal/antivirus/`:

- `antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning`: no path returns clean without a scan.
- `antivirus_test.go#TestScan_ReadsARealVerdict`: `FOUND` and `OK` replies.
- `antivirus_test.go#TestScan_ASplitReplyIsNotMistakenForClean`: a split reply.
- `antivirus_test.go#TestScan_CancellingReleasesTheScan`: cancellation closes the connection.
- `antivirus_test.go#TestPing_RequiresAnActualPong`: exact `PONG`.
- `antivirus_test.go#TestScan_AnUnterminatedReplyIsNotAVerdict`: a reply cut off before its NUL terminator, even one whose text ends in `OK`, is not a verdict.
- `antivirus_test.go#TestScan_ACancelAfterAPartialReplyIsUnavailable`: a cancel after a partial reply is `unavailable`.
- `antivirus_test.go#TestPing_AnUnterminatedPongIsNotAlive`: a `PONG` with no NUL terminator does not count as alive.
- `antivirus_test.go#TestPing`, `#TestValidPolicy`: the ping and the policy set.
- `backend/internal/domain/attachment/scanpolicy_test.go#TestValidScanPolicy`, `#TestScanPolicy_AntivirusAliases`: the policy set, and that the antivirus names are the domain's.
- `scan_timeout_test.go#TestScanTimeoutFor`: the timeout per size.
- `scanner_hang_test.go`: a scanner that never answers, for `Ping` and `Scan`.

Go, `backend/internal/server/`:

- `handler_attachments_scan_test.go#TestUpload_IsRefusedWhenItCannotBeScanned`: 503, `Retry-After`, `scanner_unavailable`, and no dial in the message.
- `handler_attachments_scan_test.go#TestUpload_PermissiveAcceptsWhatItCannotScan`: 201 under permissive.
- `handler_attachments_scan_test.go#TestUpload_OffSkipsScanningEntirely`: 201 under off.
- `handler_attachments_scan_test.go#TestUpload_InfectedFileIsRefused`: 422 for a detection.
- `handler_attachments_scan_test.go#TestUpload_RefusedWhenAConfiguredScannerIsDead`: 503 with a dead address.
- `handler_attachments_scan_test.go#TestUpload_UsesTheSavedScannerAddressNotOnlyTheEnvironment`: the saved address is used.
- `handler_attachments_scan_test.go#TestSettings_ScannerKeysRequireASession`: session gating.
- `handler_attachments_scan_test.go#TestUpload_AnUnreadableScannerAddressIs500NotUnscanned`, `#TestUpload_AnUnreadableScanPolicyIs500NotUnscanned`: a failed settings read refuses the upload 500 and stores nothing.
- `handler_attachments_scan_test.go#TestSecurityWarnings_ReportWhatScanningIsActuallyDoing`: the status fields.
- `handler_attachments_scan_test.go#TestSecurityWarnings_ReachabilityIsAPingNotASetting`: `reachable` is a live ping.
- `handler_security_warnings_stale_off_test.go#TestSecurityWarnings_StaleOff`: when `stale_off` is true.
- `handler_security_warnings_stale_off_test.go#TestSecurityWarnings_InvalidStoredPolicyIsNotExplicit`: an invalid stored value is not an explicit policy.
- `handler_attachments_quarantine_test.go#TestUpload_InfectedIsRefusedUnlessTheOperatorChoseQuarantine`: refuse by default.
- `handler_attachments_quarantine_test.go#TestUpload_QuarantineStoresTheSampleWrappedAndSaysWhatItIs`: quarantine stores the wrapped sample with `virus_name`.

## Rebuild checklist

- [x] C1 Tables listed and linked (`attachments`, `settings`).
- [x] C2 Routes listed with operationId and capability cell.
- [x] C3 MCP twins: none.
- [x] C4 Settings keys and environment variables linked.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Events and audit listed (none; log lines only).
- [x] C7 UI components named by path.
- [x] C8 Pinning tests named.
- [x] C9 Related ADRs: none for scanning. The spec's scanner decisions are recorded in the spec only.
- [x] C10 Open questions flagged.
- [x] C11 Facts stated in this note.
- [ ] Feature-specific: the policy table, the verdict-to-action table and the timeout
  formulas, each reproducible from the Rules.
- [ ] Feature-specific: the two banners and the status fields, so an administrator sees
  the same answer the upload gives.

## Edge cases

1. The scanner is unconfigured and the policy is saved as `required`: every upload is 503 `scanner_unavailable`. (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_IsRefusedWhenItCannotBeScanned)
2. A scanner that was reachable and has died: 503 under `required`. (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_RefusedWhenAConfiguredScannerIsDead)
3. A file scanned clean on a live scanner: 201, `virus_name` NULL. (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_CleanFileFromALiveScannerIsAccepted)
4. An unrecognised stored policy under a configured address: the default `required` applies, so scanning is not disabled. (test: backend/internal/server/handler_attachments_scan_test.go#TestScanPolicy_AnUnrecognisedValueDoesNotDisableScanning)
5. An address saved in the settings while the environment holds another: the saved address is used. (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_TheSavedAddressWinsOverTheEnvironment)
6. A reply that clamd sends as `size limit exceeded`: unavailable, so the policy decides. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning)
7. The scanner accepts the connection and never answers: the scan times out at `scanTimeoutFor` and is unavailable. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (src: backend/internal/antivirus/antivirus.go#scanTimeoutFor) `scanner_hang_test.go` pins this.
8. The saved scan address cannot be read: 500 `internal_error`, nothing stored, even though the default policy with no address would be `off`. (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScannerAddressIs500NotUnscanned)
9. The saved scan policy is `required`, no scanner is configured, and the policy read fails: 500 `internal_error`, not the 503 of Edge case 1 and not an unscanned store. (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScanPolicyIs500NotUnscanned)

## Open questions

None open in this chapter. The code and the spec agree on the policies, the default `required` and the unterminated reply (spec: DESIGN.md, section "Attachment scanning").

## Notes on the code

- A NULL `virus_name` does not say whether a file was scanned. The schema has no scan-status column (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment).
- A 422 `infected` answer names the signature to the caller, as `file rejected: <name>` (src: backend/internal/server/handler_attachments.go#Server.scanUpload).
- Under `permissive` with the scanner down, the row looks like a clean scan (`virus_name` NULL) and the ticket shows nothing. The banner reports the state to an administrator only (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings).

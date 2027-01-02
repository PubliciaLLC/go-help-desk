---
title: Attachment upload and storage
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_attachments.go
  - backend/internal/server/jpeg_orientation.go
  - backend/internal/server/attachment_storage.go
  - backend/internal/server/handler_guest.go
  - backend/internal/server/handler_guest_position.go
  - backend/internal/server/routes.go
  - backend/internal/server/ticket_access.go
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/domain/viewer/viewer.go
  - backend/internal/domain/attachment/**
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/attachments.go
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/domain/ticket/requester_view.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/domain/admin/service.go
  - backend/internal/config/config.go
design_sections:
  - Per-file size limit (#673)
  - What an upload actually is
  - The three tiers an upload is stored in
  - Ticket Submission by Role
migrations: ["000001", "000023", "000054"]
openapi_tags: ["Attachments", "Guest"]
aliases: [attachment upload, attachment storage, ATTACHMENT_DIR]
---
# Attachment upload and storage

A person attaches a file to a ticket by uploading it. The server checks who may
send it, the name, the claimed type and the size. It reads the bytes, records what
the content actually is, scans the bytes, and then stores a blob on disk and one
row in `attachments`. This chapter covers the write path and the blob store.
Downloads are in [[attachment-download-only]]. The scanner is in
[[attachment-scanning]]. The third-party hash lookup is in [[attachment-reputation]].

**Spec:** `DESIGN.md`, sections "Per-file size limit (#673)", "What an upload actually
is" and "The three tiers an upload is stored in". This note maps the spec to the
code and states what a rebuilder needs. DESIGN.md wins on conflict, and the
differences found are in the question callouts below.

## Scope

In: who may upload, the allowed types, the size limits, the per-ticket guest cap and
hourly guest budget, the order of the upload checks, the content record, the
wrapping and recompression, the blob path and its permissions, the storage probe,
and the race with a ticket close.

Out: the scan itself and its policies ([[attachment-scanning]]). The reputation
lookup ([[attachment-reputation]]). Downloads and their headers
([[attachment-download-only]]). The guest link and its token ([[guest-access]]).
Table definitions ([[data-attachments]]).

See also [[copy-reach]] for what a copy recipient sees at each copy reach.

## Concepts

- **Upload**: one multipart request with one file in the field `file`. See [[glossary#Attachment]].
- **Claimed extension**: the lower-cased `filepath.Ext` of the uploaded name, with its dot.
- **Detected type**: what the bytes sniff as. The detector returns its own canonical
  extension and bare media type (`attachment.Detect`).
- **Content mismatch**: the detected extension differs from the claimed one, after the
  relaxations in `attachment.IsMismatch`. Both extensions are first lower-cased, given a leading dot if they lack one, and `.jpeg` is read as `.jpg`. Then these rules apply in order: an empty claimed extension is a mismatch; a detected type of `application/octet-stream` is a mismatch unless the claimed extension is a text extension; equal extensions are not a mismatch; otherwise a claimed text extension whose content is inert text is not a mismatch, and anything else is. Inert text is a media type that descends from `text/plain` in the `mimetype` library's tree, or, for a media type the library does not know, any type that starts with `text/`. The text extensions are `.txt`, `.log`, `.csv` and `.md`. It is recorded, and it is refused only in the
  one arm described in Rule 15.
- **Shipped extension**: one of the nine keys of the server's `allowedExt` map
  (`.pdf`, `.docx`, `.xlsx`, `.txt`, `.log`, `.jpg`, `.jpeg`, `.png`, `.bmp`). Only these
  are judged for a mismatch (`shippedExt`).
- **Quarantine**: an upload the scanner identified, kept at the operator's choice and
  stored wrapped. See [[attachment-scanning]].
- **Wrap**: a ZIP that holds the file as its only entry (`attachment.Wrap`).
- **Storage probe**: a write-and-remove test of the attachment directory, run on
  every upload attempt that reaches `storeUploadedAttachment`, before its body is read
  (`CheckAttachmentDir`). It also runs at startup (src: backend/cmd/server/main.go#run) and
  on every read of the security warnings (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings).

## Data

| Table | Role here | Data note |
|---|---|---|
| `attachments` | One row is written per accepted upload. Columns written: `id`, `ticket_id`, `filename`, `mime_type`, `size_bytes`, `storage_path`, `created_at`, `detected_mime`, `sha256`, `virus_name`, `content_mismatch`, `uploaded_by_guest`, `cc_id` and `cc_email`. `cc_id` names the copy row for an upload through a copy's link or signed in as a copy; `cc_email` is read from that row in the same statement (src: backend/queries/tickets.sql:217). Nothing here updates or deletes a row. The copy columns are described in [[copy-recipients]]. | [[data-attachments#attachments]] |
| `tickets` | Read, and locked with `SELECT ... FOR UPDATE` for a requester or guest insert (`GetByIDForUpdate`). The lock is what the close race in Rule 24 relies on. | [[data-tickets]] |
| `settings` | Read per request for the settings in Configuration that the request's path reaches (for example, the guest keys only on the guest route, and `attachment_mismatch_handling` only in the mismatch arm). | [[settings-keys]] |

The blob is a file under `ATTACHMENT_DIR`, not a table column. Its layout is in Rule 22.

## Rules

1. The authenticated route sits in the ticket router, behind `RequireRole` (admin, staff or user), `RequireMFA`, `RequireResource` for tickets and `BuildViewer`, and then, for every path under `/{id}`, `requireTicketAccess`. With no actor, `RequireRole` answers 401 `unauthorized` ("authentication required") before the handler runs; the handler repeats the check and would answer 401 `unauthorized` ("login required to upload attachments"). `requireTicketAccess` answers 404 `not_found` for a ticket that does not exist and for one the caller may not see (`ticket.CanView`: a requester sees only a ticket whose reporter they are; a copy sees the ticket at its tier, see [[copy-recipients]]). The other middleware refusals are in [[pkg-middleware]]. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/domain/ticket/visibility.go#CanView) (src: backend/internal/server/handler_attachments.go#Server.handleUploadAttachment) (test: backend/internal/server/handler_attachments_guest_test.go#TestUploadAttachment_ReporterStillRefusedOnSomeoneElsesTicket) (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_ReqOtherIsNotFoundForEveryTicketKey)
2. The capability row for `ticket.attach` (`TicketAttach`) gives Anonymous `no`, a Guest the guest set `guestAttach` (the guest route also needs `guest_attachments_enabled`), a Requester `own`, a copy (CC) `Yes`, Staff `in scope` and Admin `Yes`. A copy is a person on the ticket's copy list, and its access comes from its row's tier: `Service.CanUploadAttachment` refuses a read-only copy with `ErrForbidden`, and the copy's link answers 404 for a read-only row (Rule 31). A requester who is not the reporter is answered 404 by `requireTicketAccess` (Rule 1). A signed-in copy reaches the ticket only while the viewer's `CopyReach` reaches it: `Service.Access` admits the copy persona only when `viewer.CopyReach.Reaches` the ticket, so with the copy switch off, or the guest position Off, or the ticket a guest's under Copy recipients only, the copy is not open and the route answers 404 like any ticket out of reach. `capability.Require` reads a copy from the CC column of the table, not the Requester one. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/viewer/viewer.go#CopyReach) (src: backend/internal/domain/capability/capability.go#Require) (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/capability/capability.go#PersonaOf) (src: backend/internal/domain/ticket/service.go#Service.CopyUploadActor) (test: backend/internal/server/handler_attachments_cc_test.go#TestUploadAttachment_ReadOnlyCopyIs403AndStoresNothing)
3. Before any body is read, the handler works out how the viewer reaches the ticket (`Service.Access`), then, for a copy (persona CC) while `ticket_cc_attachments_enabled` is off, answers 404 `not_found` ("not found") before the lifecycle is read; the reporter and staff are not governed by that switch. Then it reads `reopen_window_days` and calls `Service.CanUploadAttachment` with that access. `CanUploadAttachment` loads the ticket and its status and applies `CanAccessUpdate` for the persona the viewer reaches the ticket as (the same rule as a reply, #696). An access that is not open returns `ErrForbidden`. Staff and admin pass with no state check. A read-only copy returns `ErrForbidden` too. Through this route `requireTicketAccess` has already answered 404 for a ticket the viewer cannot reach, so a 403 here is a second line. For a requester the lifecycle rule applies: a Closed ticket answers 409 `ticket_closed` ("this ticket is closed"), and a Resolved ticket answers 409 `reopen_window_closed` when it has no `resolved_at` or when now is after `resolved_at` plus `reopen_window_days` days. (src: backend/internal/server/handler_attachments.go#Server.handleUploadAttachment) (src: backend/internal/domain/ticket/service.go#Service.CanUploadAttachment) (src: backend/internal/domain/ticket/ticket.go#CanAccessUpdate) (src: backend/internal/domain/ticket/ticket.go#lifecycleAllowsReply) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/domain/ticket/attachment_auth_test.go#TestCanUploadAttachment_ObeysTheLifecycle) (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_PinnedAnswers) (test: backend/internal/server/handler_attachments_cc_test.go#TestUploadAttachment_CopyRefusedWhileCopyUploadsAreOff)
4. The storage probe runs next, before the body is read. If the attachment directory cannot be written, the answer is 503 `attachments_unavailable` with no `Retry-After` header and the message "attachments are temporarily unavailable: the server cannot store them (REASON). Ask an administrator." REASON is the inner error of a path error (the operating system's words, without the path), the error text otherwise, and "ATTACHMENT_DIR is empty" when the setting is empty; for an almost full disk it is "less than 1 GiB is free on the attachment disk (a tenth of a disk smaller than 10 GiB)". The probe runs on every upload attempt, so a fixed directory works without a restart. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/attachment_storage.go#attachmentStorageProblem) (src: backend/internal/server/attachment_storage.go#CheckAttachmentDir) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_UnwritableRefusesStaffUploadsAndTellsAdmins) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_EmptyDirIsUnwritable) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart) Before the probe, a reporting account (role user) is charged one of its 20 uploads an hour over all its tickets (limiter `upload`), stored or not; past it the answer is `429 rate_limited`; staff are not charged. The probe also fails while the disk is almost full: under 1 GiB free, or under a tenth of a disk smaller than 10 GiB, with the same `503` and banner. The space is read with `statfs` on Linux and macOS; elsewhere, or on an error, it is unknown and nothing is refused. (src: backend/internal/server/handler_attachments.go#Server.handleUploadAttachment)
5. The probe runs against two directories: the attachment root and `<root>/tickets`. For each it creates the directory with `MkdirAll` at mode `0700`, creates a `.write-check-*` file with `os.CreateTemp` (which makes it `0600`), writes one byte, syncs it, closes it and removes it. An empty `ATTACHMENT_DIR` fails the probe with the reason "ATTACHMENT_DIR is empty", because `os.CreateTemp("")` would write to the system temp directory. (src: backend/internal/server/attachment_storage.go#probeWrite) (src: backend/internal/server/attachment_storage.go#CheckAttachmentDir) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_EmptyDirIsUnwritable)
6. After the probe, the connection's read and write deadlines are set to now plus `transferTimeout(maxBytes)`: 300 seconds per 25 MiB of limit, pro rata, and never less than five minutes (so five minutes up to 25 MiB, 10 minutes at 50 MiB, 20 minutes at 100 MiB, and 20 minutes 12 seconds at 101 MiB). Both calls are best effort: a failure is logged at debug level and the upload goes on. (src: backend/internal/server/handler_attachments.go#transferTimeout) (test: backend/internal/server/handler_attachments_transfer_timeout_test.go#TestTransferTimeout)
7. The body is capped at `maxBytes + 1 MiB` for multipart framing. The body is read with `MultipartReader`, in order, as it arrives: nothing parses the whole form first, and the file part is the first part named `file` that has a filename (other parts are skipped). A body over the cap answers 413 `too_large`. A request that is not multipart, or whose body cannot be read, answers 400 `bad_request` ("could not parse upload"). (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) Before the body is read, the uploader (the account, or for a guest the ticket) takes one of its two upload turns, shared by browser and machine credentials and held until the request ends; ten more wait up to 30 seconds with their bodies unread, then `429` with `Retry-After`. Then the body's size (its `Content-Length`, or the cap when unknown) is set aside against free disk space. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
8. A request with no form field `file` answers 400 `bad_request` ("field 'file' is required"). (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
9. A file above the limit answers 413 `too_large`. The size of a part is not known until it has been read, so this is decided as the file arrives: the copy stops one byte past the limit (Rule 13). The name is checked before that, as soon as the part's headers are read (Rules 10 and 11). The message is "file exceeds N MB limit", with N the limit that applied. (src: backend/internal/server/handler_attachments.go#tooLargeMessage) (test: backend/internal/server/handler_attachments_limit_test.go#TestUpload_PerFileLimitFollowsTheSetting)
10. The uploaded name is checked in this order, and each failure answers 400 `invalid_filename`: it must be valid UTF-8 with no NUL byte; it must hold no C0 or DEL control, no C1 control and no bidirectional formatting character (U+202A to U+202E, U+2066 to U+2069, U+200E, U+200F, U+061C) and no zero-width space (U+200B); the zero-width joiner and non-joiner are allowed; and it must be at most 255 bytes long (`len`, so bytes, not characters). These checks see only a name that Go's multipart parser hands over: a name that carries a raw control character the MIME parser will not accept is refused earlier, by the multipart parse or the `file` lookup of Rules 7 and 8, with 400 `bad_request` (pinned for `a\x01b.txt` by `TestGuestUploadLimits_APreScanMistakeIsRefunded`). A tab passes the MIME parser and is refused here with `invalid_filename`. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_attachments.go#deceptiveRune) (src: backend/internal/server/handler_attachments.go#maxFilenameBytes) (test: backend/internal/server/handler_attachments_types_test.go#TestUpload_RefusesAFilenameThatIsNotText) (test: backend/internal/server/handler_attachments_types_test.go#TestUpload_RefusesANULInTheFilename) (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_AHostileFilenameCannotEscapeTheHeader) (test: backend/internal/server/handler_attachments_longname_test.go#TestUpload_RefusesAFilenameNoArchiveCouldHold) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_APreScanMistakeIsRefunded)
11. The claimed extension must be in the instance's allowed set, read from `attachment_allowed_types` on every request. If it is not, the answer is 415 `unsupported_type`, and the file's bytes are not read: the check runs as soon as the file part's headers are read, before any of its content. The check runs before the scan and before the content is detected. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/domain/admin/service.go#Service.AllowedTypes) (test: backend/internal/server/handler_attachments_allowlist_test.go#TestUpload_TheTypeIsRefusedBeforeTheContentIsLookedAt)
12. The allowed set is the stored JSON array when one is set, and the default list when the key is unset, cannot be read, is null, or does not parse as an array of strings. The default is `.pdf`, `.docx`, `.xlsx`, `.txt`, `.log`, `.jpg`, `.jpeg`, `.png` and `.bmp`. A stored empty array allows nothing. Entries are lower-cased and trimmed, and `.jpg` and `.jpeg` are added together. (src: backend/internal/domain/admin/service.go#DefaultAllowedTypes) (src: backend/internal/domain/admin/service.go#Service.AllowedTypes) (test: backend/internal/server/handler_attachments_allowlist_test.go#TestUpload_DefaultAllowedTypesAreExactlyTodaysSet) (test: backend/internal/server/handler_attachments_allowlist_test.go#TestUpload_AnEmptyAllowlistMeansNoAttachmentsNotUnset)
13. The file part is copied, through `io.LimitReader` at `maxBytes + 1`, to a file named `.incoming-*` in the ticket's attachment directory (created at mode `0700` if it is not there, the file at `0600`; if the directory cannot be created the answer is 500 `storage_error`, "could not create storage directory"). The SHA-256 and the CRC-32 are taken on the bytes as they are written, so nothing holds the file. Longer content answers 413 `too_large`, the same answer as the body cap of Rule 7. A failure reading the request answers 400 `bad_request` ("could not parse upload"); a failure writing the file answers 500 `storage_error` ("could not write file"); either removes the file. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
14. The handler takes the content type with `attachment.DetectReader`, which reads only the first bytes of the received file and gives the answer `attachment.Detect` gives for the same bytes (a failure to read the file answers 500 `read_error`), and the SHA-256 from the copy of Rule 13. `attachment.Detect` is built on `github.com/gabriel-vasile/mimetype`: it returns the library's extension lower-cased and its media type without parameters (`application/octet-stream` when that cannot be parsed). Both run on the bytes as uploaded, before any recompression or wrapping. `sha256` is the lower-case hex SHA-256 digest of those bytes, so for a recompressed image it is not the hash of the stored file. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/domain/attachment/hash.go#SHA256) (test: backend/internal/server/handler_attachments_detection_test.go#TestUpload_HashAndTypeAreOfTheBytesAsUploaded)
15. The mismatch is computed for every upload and refused in one arm only. It is recorded as `ContentMismatch` only when the claimed extension is shipped (`shippedExt`); for any other extension the column stays NULL, meaning not judged. The arm that refuses or wraps applies only when all four hold: the mismatch is true, the extension is shipped, the claimed extension is not a text extension (`IsTextExtension`), and the detected extension is not in the allowed set. Unless `attachment_mismatch_handling` is exactly `wrap` (unset, `refuse`, and any other stored value such as `Wrap` all read as `refuse`), that arm answers 415 `invalid_file` ("file content does not match the expected type") and stores nothing. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/domain/attachment/mismatch.go#IsMismatch) (src: backend/internal/domain/admin/service.go#Service.MismatchHandling) (test: backend/internal/server/handler_attachments_mismatch_handling_test.go#TestUpload_AContentMismatchIsRefusedUnlessTheOperatorChoseWrap) (test: backend/internal/server/handler_attachments_textnames_test.go#TestUpload_AClaimedTextExtensionIsNeverRefusedOrWrapped)
16. A content mismatch that the arm in Rule 15 does not take (the detected extension is allowed, the claimed extension is a text one, or the claimed extension is not shipped) keeps the uploaded name as its `filename`; `content_mismatch` is true for a shipped extension and NULL otherwise. Such a file can still reach the image arm of Rule 18 when its claimed extension is an image one. A claimed text extension is never refused or wrapped for its content, because the mismatch arm excludes it. A text-named file that the scanner identifies is still quarantined under Rule 18 (the quarantine test uploads `notes.txt`). (test: backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_QuarantineStoresTheSampleWrappedAndSaysWhatItIs) (test: backend/internal/server/handler_attachments_mismatch_handling_test.go#TestUpload_AMismatchOfAnAllowedTypeIsStoredUnderEitherSetting) (test: backend/internal/server/handler_attachments_textnames_test.go#TestUpload_AClaimedTextExtensionIsNeverRefusedOrWrapped)
17. The scan runs after the detection, the hash and the mismatch computation, and before the arms of Rule 18 rewrite or refuse anything. An infected or unscannable file can therefore answer 422 `infected` (message `file rejected: <name>`, which names the scanner's detection to whoever uploaded it, a guest included: intended, owner ruling S-13, see [[attachment-scanning]] rule 15) or 503 `scanner_unavailable` (with `Retry-After: 60`) ahead of the 415 mismatch refusal. Under the scan policy `off` no scan runs. The scan address and the scan policy are read just before the scan, and a read of either that fails answers 500 `internal_error` and stores nothing, rather than reading as "no scanner, policy off". See [[attachment-scanning]] (rule 23 there). (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScannerAddressIs500NotUnscanned)
18. The bytes are then rewritten by the first arm that applies. Each ZIP here holds one Deflate entry named as the upload with `/` and `\` removed (`attachment` when nothing is left), with the UTF-8 flag (bit 11) set when the name holds any byte of 0x80 or above. The ZIP writer is `github.com/yeka/zip`, because the standard library cannot write ZipCrypto. An archive is written to a file of its own as the received file is read (`attachment.WrapTo`, which `attachment.Wrap` calls), and the received file is removed once the archive is written. The arms are alternatives and are tried in this order: (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/domain/attachment/wrap.go#Wrap)
    1. **Quarantine** (the scanner returned a name). The ticket list shows staff and administrators a "Quarantined file" badge on the ticket (src: frontend/src/components/ticket/QuarantinedBadge.tsx#QuarantinedBadge). The bytes become a ZIP with one entry named as the upload, encrypted with ZipCrypto (`zip.StandardEncryption`) under the password `infected` (`attachment.QuarantinePassword`). The stored name is the upload name plus `.zip`, and the stored `mime_type` is `application/zip`.
    2. **Wrap** (the mismatch arm above, when the setting is `wrap`). The bytes become an unencrypted ZIP with one entry named as the upload. The stored name is `suspicious-<crc32>.zip`, where the CRC is `crc32.ChecksumIEEE` of the uploaded bytes, written as eight lower-case hexadecimal digits (`%08x`), and `mime_type` is `application/zip`.
    3. **Image** (the claimed extension is one of `.jpg`, `.jpeg`, `.png`, `.bmp`). The bytes are recompressed (Rule 19).
    4. Otherwise the bytes are stored exactly as they arrived.

   If writing the archive fails in arm 1 or arm 2, the answer is 500 `storage_error` ("could not wrap the file"). The quarantine test opens the stored archive and recovers the sample with the password; the download test opens a mismatch archive with no password and finds the entry named as the upload.

   (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/domain/attachment/quarantine.go#QuarantinePassword) (src: backend/internal/domain/attachment/wrap.go#Wrap) (test: backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_QuarantineStoresTheSampleWrappedAndSaysWhatItIs) (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender)
19. Recompression decodes the image (a claimed `.bmp` with `golang.org/x/image/bmp`'s decoder, any other claimed extension with `image.Decode`, which picks the decoder from the content) and, when the decoded image reports itself opaque, encodes it as JPEG at quality 85. An image type with no `Opaque` method is treated as transparent. When the content is a JPEG, that JPEG is what is stored and no PNG is made, whatever the claimed extension. Any other image is also encoded as PNG: an opaque one is stored as whichever of the two encodings is smaller, and a transparent one is always stored as PNG. Neither encoder writes metadata, so a JPEG's EXIF orientation (1 to 8, read by `jpegOrientation`; anything unreadable counts as 1) is applied to the pixels before encoding, through a view (`orientedImage`) that needs no second pixel buffer. Before any decode, `decodedSizeWithin` reads only the header (`image.DecodeConfig`) and refuses the image when the header cannot be read, when a side is zero or negative, when the pixel count is above 25 × 2^20 (26,214,400), or when the estimated decoded size is above 100 MiB (104,857,600 bytes); a value equal to either limit passes. For an upload, the slot comes first: the file is read into memory, and checked by `decodedSizeWithin`, only once one of four slots of a process-wide semaphore (`imageWork`, which the logo and site-icon handlers share) is held, so the images held in memory at once are those four, and the recompressed bytes are written to a file of their own (`compressImageFrom`). The decode and both encodes hold the same slot. The estimate is computed as follows. (src: backend/internal/server/handler_attachments.go#decodedSizeWithin)
    - Any format: the pixel count times a bytes-per-pixel figure for the header's colour model (`bytesPerPixel`): grey and alpha 1, grey16 and alpha16 2, YCbCr 3, RGBA, NRGBA and CMYK 4, RGBA64 and NRGBA64 8, any palette 1, and 8 for any other model.
    - JPEG: the figure above is replaced by `jpegDecodeBytes`, which walks every marker to the end-of-image marker, including those after the scan data. With hmax and vmax the largest horizontal and vertical sampling factors of the frame, the image is mcusX = ceil(width / (8·hmax)) by mcusY = ceil(height / (8·vmax)) MCUs. Each component with factors h and v adds a plane of (mcusX·8·h) × (mcusY·8·v) bytes, and, for a progressive frame (SOF2, SOF6, SOF10 or SOF14), a further mcusX·mcusY·h·v·256 bytes. A JPEG with four components, or with three components that the decoder treats as RGB, adds width × height × 4. Three components are RGB when the file has no JFIF APP0 segment and either holds an Adobe APP14 segment with transform 0 or has the component ids `R`, `G`, `B` (`jpegIsRGB`). A JPEG whose header this cannot read (for example: no frame header, a frame header too short for its components, zero or more than four components, a sampling factor outside 1 to 4, a zero width or height, or a segment that runs past the end of the data) is refused, not budgeted by its colour model.
    - PNG: when the header's colour model is 8-bit grey (16-bit grey) and a `tRNS` chunk comes before the first `IDAT` or `IEND` chunk, the figure is 4 (8) bytes a pixel, because the decoder then builds an NRGBA (NRGBA64) image. A chunk stream that cannot be walked to `IDAT` or `IEND` is counted as carrying `tRNS` (`pngUsesTransparency`).

   A header, budget, decode or encode failure answers 422 `invalid_image` with the message "could not decode image: " and the reason; for the pixel cap the reason gives both sizes in megapixels and says to upload a smaller copy. The stored `mime_type` is `image/jpeg` or `image/png`. `image_bomb_test.go` pins the pixel cap (a 12000 × 12000 PNG is refused from its header). `image_bomb_bitdepth_test.go` pins the byte budget (5120 × 5120 at 8-bit RGBA, exactly 100 MiB, is accepted, and the same size at 16-bit is refused) and eight rows of `bytesPerPixel` (grey, grey16, YCbCr, NRGBA, NRGBA64, RGBA64, a palette, and an unknown model at 8); RGBA, CMYK, alpha and alpha16 are not in its table. `jpeg_budget_test.go` pins the JPEG arithmetic and the refusal of an unreadable JPEG, and `png_trns_budget_test.go` the `tRNS` figures and the unwalkable-stream rule. No test pins the slot count of four. (src: backend/internal/server/handler_attachments.go#compressImage) (src: backend/internal/server/handler_attachments.go#decodedSizeWithin) (src: backend/internal/server/handler_attachments.go#bytesPerPixel) (src: backend/internal/server/handler_attachments.go#jpegDecodeBytes) (src: backend/internal/server/handler_attachments.go#jpegIsRGB) (src: backend/internal/server/handler_attachments.go#pngUsesTransparency) (src: backend/internal/server/handler_attachments.go#imageWork) (src: backend/internal/server/handler_attachments.go#maxImagePixels) (src: backend/internal/server/handler_attachments.go#maxDecodedBytes) (test: backend/internal/server/image_bomb_test.go#TestCompressImage_RefusesADecompressionBomb) (test: backend/internal/server/image_bomb_bitdepth_test.go#TestDecodedSizeWithin_CountsBytesAndNotJustPixels) (test: backend/internal/server/image_bomb_bitdepth_test.go#TestBytesPerPixel_IsPessimisticAboutWhatItDoesNotKnow) (test: backend/internal/server/jpeg_budget_test.go#TestJPEGDecodeBytes_CountsWhatTheDecoderActuallyNeeds) (test: backend/internal/server/jpeg_budget_test.go#TestDecodedSizeWithin_RefusesAJPEGItCannotRead) (test: backend/internal/server/png_trns_budget_test.go#TestPNGBudget_GrayscaleWithTransparencyIsCostedProperly) (test: backend/internal/server/png_trns_budget_test.go#TestPNGBudget_AnUnwalkableChunkStreamIsBudgetedAsTransparent) (test: backend/internal/server/image_alpha_test.go#TestUpload_ATransparentImageKeepsItsTransparency) (test: backend/internal/server/image_alpha_test.go#TestUpload_AnOpaqueImageStillTakesTheSmallerEncoding)
20. The stored `mime_type` is the shipped map's type (`allowedExt`) when the claimed extension is a shipped one, and otherwise the detected media type. The wrap and quarantine arms overwrite it with `application/zip`, and the image arm overwrites it with the encoder's type. The row's `filename` is the uploaded name, except in the two ZIP arms, where it is the upload name plus `.zip` or `suspicious-<crc32>.zip`. The image arm changes only the blob's extension and `mime_type`, so `photo.png` can hold JPEG bytes stored with `image/jpeg`. An opaque image whose JPEG and PNG encodings are the same size is stored as JPEG. So `mime_type` describes the stored blob, and is not used to decide how it is served. `TestUpload_AnOpaqueImageStillTakesTheSmallerEncoding` uploads `photo.png` and reads back `image/jpeg`; it does not assert the `filename`. No test pins the size tie. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (test: backend/internal/server/image_alpha_test.go#TestUpload_AnOpaqueImageStillTakesTheSmallerEncoding)
21. `size_bytes` is the length of the stored blob, after any recompression or wrap. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
22. The blob is written to `<AttachmentDir>/tickets/<ticket id>/<uuid><ext>`, where the uuid is the new `attachments.id` and `<ext>` is the stored extension, lower case. The directory is created with `MkdirAll` at mode `0700`; if that fails the answer is 500 `storage_error` ("could not create storage directory"). The file is already there, received into the directory (Rule 13), so storing it is a rename to that name, at mode `0600`; a failed rename answers 500 `storage_error` ("could not write file"), and every refusal after the file was received removes it. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/config/config.go#Config.AttachmentDir) Right before the rename, the size set aside is exchanged for exactly the size of the file to be stored, checked against the disk as it is then; if that would leave it almost full the answer is `503 attachments_unavailable` and nothing is stored.
23. `ATTACHMENT_DIR` is read into `Config.AttachmentDir` with the default `/data/attachments`. (src: backend/internal/config/config.go#Config.AttachmentDir)
24. The row is inserted inside a transaction. When the actor is on the requester side (role user, which covers a signed-in requester and a guest, or any actor with a copy id), the insert first takes the ticket's row lock (`refuseRequesterOnClosed`, `SELECT ... FOR UPDATE`) and runs `lifecycleAllowsReply` on the locked row with `reopen_window_days`. A Closed ticket returns `ErrClosed`, and a Resolved ticket with no `resolved_at` or past its window returns `ErrReopenWindowClosed`; in both cases the blob is removed. Staff and admin without a copy id are not locked and are not refused for a Closed ticket. (src: backend/internal/domain/ticket/service.go#Service.CreateAttachment) (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed) (test: backend/internal/server/handler_attachments_race_test.go#TestUpload_AReporterUploadLosingTheRaceToTheCloseIsConflict) (test: backend/internal/server/handler_attachments_race_test.go#TestUpload_AStaffUploadRacingTheCloseStillLands) (test: backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_CopyUploadIsLockedAndChecked)
25. If the insert fails, the blob is removed, except when the COMMIT outcome is unknown: the row may already point at the blob, so the blob is kept and the error goes through `handleError` as `500 outcome_unknown` ("the change may have been saved; check before trying again"). Otherwise the error is mapped as follows: a guest-cap refusal answers 409 `guest_attachment_limit` ("This ticket already has the most files a guest can attach (N)."), a Closed ticket answers 409 `ticket_closed` for a signed-in reporter and 404 `not_found` for a guest (an actor with no user id), and a Resolved ticket past its window answers 409 `reopen_window_closed` to both; any other error answers 500 `db_error` ("could not record attachment"). (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/handler_guest.go#guestWriteError)
26. The row's `uploaded_by_guest` is true when the actor is a guest (a `RoleUser` with no user id). The guest cap counts only those rows. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/domain/ticket/service.go#Service.CountGuestAttachments)
27. The row is inserted with `CreateAttachment` or, for a guest, with `CreateGuestAttachment`, which counts the guest files and refuses at the cap inside the same transaction. (src: backend/internal/domain/ticket/service.go#Service.CreateGuestAttachment) (test: backend/internal/database/guest_attachment_cap_race_test.go#TestCreateGuestAttachment_ParallelUploadsCannotOvershootTheCap)
28. The insert also raises `ticket.attachment_added` with `attachment_id` in its payload, inside the same transaction. No audit entry is written by this path. (src: backend/internal/domain/ticket/service.go#Service.addAttachment)
29. On success the handler sets `reputation_url` when the file is worth a second opinion (Rule 30 of [[attachment-reputation]]) and answers 201 with the caller's view of the row (`AttachmentFor`). Staff and admin get the row's JSON plus `quarantined` (true when `virus_name` is set); `storage_path` and `uploaded_by_guest` are never serialised. Anyone else, a guest included, gets only the eleven keys of `requesterAttachmentKeys`: `id`, `filename`, `mime_type`, `size_bytes`, `created_at`, `detected_mime`, `sha256`, `virus_name`, `mismatch` (the `content_mismatch` column), `reputation_url` and `quarantined`; if that filtering fails the answer is an empty object. (src: backend/internal/server/handler_attachments.go#Server.addReputationURL) (src: backend/internal/domain/ticket/requester_view.go#AttachmentFor) (src: backend/internal/domain/ticket/requester_view.go#requesterAttachmentKeys)

### Guest uploads

30. A guest upload runs only when `guest_submission_enabled` and `guest_attachments_enabled` are both on. `GuestAttachmentsEnabled` returns false when submission is off. When the switch is off the route answers 404 `not_found`, the same answer as a bad link. A copy's link is admitted by `guestUploadsMayReach` instead, which reads `ticket_cc_attachments_enabled` (the `CCUploads` field of the guest switches) and not `guest_attachments_enabled`. The copy's link also needs `ticket_cc_enabled` on and the guest position to admit it (`ccLinkMayReach`): on a ticket a guest submitted, a copy's link uploads only while the position is guest submission. (src: backend/internal/server/handler_guest_position.go#ccLinkMayReach) (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/server/handler_guest_position.go#guestUploadsMayReach) (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/domain/admin/service.go#Service.GuestAttachmentsEnabled) (test: backend/internal/server/handler_guest_attachments_setting_test.go#TestGuestAttachmentsSetting_OffByDefaultRefusesWithTheSame404AsABadLink)
31. The guest's ticket comes from the guest token in the `Authorization: Guest <token>` header, not from a path. The order is: the `GuestAuth` middleware resolves the token through the write lookup (`resolveGuestTokenForWrite`), which answers 404 `not_found` for a missing, unknown or dead token and for a Closed ticket; then the handler loads the ticket the token named (404 `not_found` when it is not found; any other read fault goes to `handleError`), reads the guest switches (a read fault goes to `handleError`), checks the switch (Rule 30), and applies `CanGuestUploadAttachment`, the lifecycle rule of Rule 3 without the ownership check. For a copy's link the `CopyUploadActor` check described next runs between the switch and that lifecycle check. A token that names a copy row (a copy's link, not the guest's own) takes its actor from `Service.CopyUploadActor` instead: a row not on the ticket, or a read-only row, answers the generic 404 `not_found` before any budget is spent and before the body is read. Its refusals go through `guestWriteError`, which turns `ErrClosed` into 404 `not_found` and passes anything else to `handleError`, so a Resolved ticket past its reopen window answers 409 `reopen_window_closed`. `TestGuestUploadAttachment_RefusedPastTheReopenWindow` asserts the 409 status, and the parity pin `POST /api/v1/guest/attachments#expired` asserts `409:reopen_window_closed`. (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/server/routes.go#Server.resolveGuestTokenForWrite) (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/server/handler_guest.go#guestWriteError) (src: backend/internal/server/handler_guest_position.go#Server.admitGuest) (test: backend/internal/server/handler_attachments_guest_test.go#TestGuestUploadAttachment_AClosedTicketRefusesLikeABadToken) (test: backend/internal/server/handler_attachments_guest_test.go#TestGuestUploadAttachment_RefusedPastTheReopenWindow) (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_PinnedAnswers)
32. The per-ticket guest cap is checked before any budget is spent. When the ticket already holds `guest_attachment_max_per_ticket` guest files (default 5, range 1 to 50), the answer is 409 `guest_attachment_limit`. Staff and signed-in reporter files do not count. A failure to count is passed to `handleError`. The cap is checked again inside the insert transaction (Rule 27). (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/domain/admin/service.go#Service.GuestAttachmentMaxPerTicket) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_PerTicketCapRefusesTheNextOne) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_StaffAttachmentsDoNotCountTowardTheCap) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AReportersFileIsNotAGuestFile)
33. Each guest attempt first takes one unit from the refusal budget: the limiter `guest-refusal`, a fixed allowance of `guestRefusalsPerHour` (20) per one-hour window, keyed by ticket id. When it is spent the answer is 429 `rate_limited` ("Too many of this ticket's uploads were refused. Please try again later.") with `Retry-After` in whole seconds, rounded up and at least 1. A limiter error is passed to `handleError`. The unit is given back when the upload is accepted (any status below 400), and when the hourly budget (Rule 35) turns the attempt away or returns an error, both before anything is read. The 429 path of that refund is pinned by `TestGuestUploadLimits_AnHourly429DoesNotSpendTheRefusalBudget`; no test pins the error path. (src: backend/internal/server/server.go#New) (src: backend/internal/server/handler_guest.go#guestRefusalsPerHour) (src: backend/internal/server/handler_guest.go#retryAfterSeconds) (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_RefusedAttemptsHaveTheirOwnBudget) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AcceptedUploadsDoNotUseTheRefusalBudget) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AnHourly429DoesNotSpendTheRefusalBudget)
34. The refusal budget is charged before the hourly upload budget, so an attempt the refusal budget turns away spends no hourly unit. A cap refusal (Rule 32) is decided before either budget is charged. (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_ARefusalBudget429DoesNotSpendAnHourlyUpload) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_ARefusedByCapUploadDoesNotSpendTheRate)
35. The hourly upload budget is the limiter `guest-upload`, a one-hour window keyed by ticket id (`t.ID.String()`), one unit per attempt, with a limit of `guest_attachment_uploads_per_hour` (default 3, range 1 to 30) read on each attempt (`TakeWithLimit`). An attempt over the limit answers 429 `rate_limited` ("You can attach at most N files an hour to this ticket. Please try again later.") with `Retry-After` as in Rule 33. A limiter error is passed to `handleError`. The key is the ticket, which a guest link resolves to, so another guest link is not held up. (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/domain/admin/service.go#Service.GuestAttachmentUploadsPerHour) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_RateIsPerLinkPerHourAndRecovers)
36. The hourly unit is given back when the attempt is refused before the scan with one of these codes: `too_large`, `bad_request`, `invalid_filename` or `unsupported_type`. It is not given back when the upload is accepted: an accepted upload keeps its hourly unit, because that unit is the budget. The four codes are refunded only on a 4xx status. Any other refusal, including `invalid_file`, `infected`, `scanner_unavailable` and `invalid_image`, keeps the unit. (src: backend/internal/server/handler_guest.go#refundable) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_APreScanMistakeIsRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AMalwareVerdictIsNotRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AServerFaultIsNotRefunded)
37. A guest's per-file limit is the lower of `guest_attachment_max_mb` (default 5 MB, range 1 to 100) and `attachment_max_mb`. (src: backend/internal/server/handler_guest.go#Server.guestAttachmentMaxBytes) (test: backend/internal/server/handler_attachments_limit_test.go#TestGuestUpload_IsHeldToTheLowerOfGuestAndOverallLimit)
38. A signed-in requester may upload to their own ticket while it is open, and is refused once it is Closed; a staff member may upload to a Closed ticket. A requester's file is not a guest file (`uploaded_by_guest` false). (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AReportersFileIsNotAGuestFile) (test: backend/internal/server/handler_attachments_guest_test.go#TestUploadAttachment_ReporterRefusedOnTheirOwnClosedTicket) (test: backend/internal/server/handler_attachments_guest_test.go#TestUploadAttachment_StaffMayStillAttachToAClosedTicket)

### Per-file limit

39. The per-file limit is `attachment_max_mb`, an integer from 1 to 100 with a default of 25; the limit in bytes is that value × 2^20, and a file of exactly that many bytes is accepted. An unset, unreadable or out-of-range stored value reads as 25. A write outside 1 to 100, or of a non-integer, is refused with 400. The unset default is pinned by `TestUpload_PerFileLimitFollowsTheSetting`; no test pins the read of a stored out-of-range value. (src: backend/internal/domain/admin/service.go#Service.AttachmentMaxMB) (src: backend/internal/domain/admin/settings.go#ValidAttachmentMaxMB) (test: backend/internal/server/handler_attachment_max_setting_test.go#TestAttachmentMaxMBSetting_AcceptsOneToOneHundred) (test: backend/internal/server/handler_attachment_max_setting_test.go#TestAttachmentMaxMBSetting_RefusesWhatIsNotAnIntegerInRange) (test: backend/internal/server/handler_attachments_limit_test.go#TestUpload_PerFileLimitFollowsTheSetting)
40. The limit is read once per request, at the start, through `attachmentMaxBytes`, so a request is judged by one limit even if an administrator saves a new one while the body arrives. (src: backend/internal/server/handler_attachments.go#Server.attachmentMaxBytes)

### Restricted sessions

41. A restricted session (the account holds a second factor that the session has not proved, `auth.Restricted`) is refused `POST /api/v1/tickets/{id}/attachments` with `403 mfa_cleanup_required` before rule 1's checks run, because the cleanup gate sits in `Server.buildRouter` ahead of routing. The guest route `POST /api/v1/guest/attachments` is on the cleanup allow list, so the gate does not refuse it, and its answer comes from the guest token alone. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)

## Flows

Upload pipeline, authenticated route. The order is the order of the code. The scan is
detailed in [[attachment-scanning]].

```mermaid
sequenceDiagram
    participant C as Client
    participant M as Ticket router middleware
    participant H as handleUploadAttachment
    participant T as ticket.Service
    participant S as storeUploadedAttachment
    participant AV as Scanner
    participant D as Disk
    participant DB as Store
    C->>M: POST /tickets/{id}/attachments
    M->>M: RequireRole, RequireMFA, RequireResource, BuildViewer, requireTicketAccess
    alt refused
        M-->>C: 401, 403 or 404
    end
    M->>H: request with actor and ticket id
    H->>T: Access, copy switch, CanUploadAttachment (owner or copy tier, lifecycle)
    alt refused
        H-->>C: 403 or 409
    end
    H->>S: maxBytes = attachmentMaxBytes
    S->>D: storage probe
    alt probe fails
        S-->>C: 503 attachments_unavailable
    end
    S->>S: set read and write deadlines
    S->>S: multipart parse, file field, declared size, name, extension
    S->>S: read body, Detect, SHA-256, mismatch computed
    S->>AV: scanUpload
    alt infected (refuse) or unavailable (required)
        S-->>C: 422 infected or 503 scanner_unavailable
    end
    S->>S: quarantine wrap, mismatch wrap or refuse, or image recompress
    S->>D: write blob (0700 dir, 0600 file)
    S->>DB: insert row and event (locked for requester or guest)
    alt insert fails, COMMIT outcome known
        S->>D: remove blob
        S-->>C: 409 ticket_closed or 409 reopen_window_closed (guest on a Closed ticket: 404 not_found)
    else COMMIT outcome unknown
        S-->>C: 500 outcome_unknown, blob kept
    end
    S-->>C: 201 with AttachmentFor view
```

Caption: the order of the upload checks as the code runs them, from the ticket
router's middleware through `Server.handleUploadAttachment` and
`Server.storeUploadedAttachment`. The `alt` branches list the main refusals; every
status is in Rules 1 to 25. The guest route differs before `storeUploadedAttachment`
(Rules 30 to 35).
(src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| POST | `/api/v1/tickets/{id}/attachments` | `uploadAttachment` | `ticket.attach`: Requester (own ticket, lifecycle), copy (CC, at its tier, while `ticket_cc_attachments_enabled` is on), Staff (in scope), Admin. See Rules 2 and 3. |
| POST | `/api/v1/guest/attachments` | `guestUploadAttachment` | `ticket.attach`, Guest cell, gated by `guest_attachments_enabled`. The token names the ticket, or a copy's row on it (gated by `ticket_cc_attachments_enabled`, Rule 30). |

The routes are registered in `Server.ticketRouter` and `Server.guestRouter`
(src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/routes.go#Server.guestRouter).
The download and list routes are in [[attachment-download-only]] and [[attachment-reputation]].

Error codes written on these routes by the handlers, `storeUploadedAttachment`,
`scanUpload`, `requireTicketAccess`, `RequireRole` and `GuestAuth`: `unauthorized` 401,
`forbidden` 403, `not_found` 404, `ticket_closed` 409, `reopen_window_closed` 409,
`guest_attachment_limit` 409, `too_large` 413, `unsupported_type` 415, `invalid_file` 415,
`invalid_image` 422, `infected` 422, `bad_request` 400, `invalid_filename` 400,
`rate_limited` 429, `attachments_unavailable` 503, `scanner_unavailable` 503,
`storage_error` 500, `read_error` 500, `db_error` 500, `outcome_unknown` 500 (an unknown COMMIT outcome, rule 25), and `internal_error` 500 from `GuestAuth` when the token lookup faults or the guest catalogue levels cannot be read, and from `scanUpload` when the saved scan address or scan policy cannot be read (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment).
`RequireMFA` and `RequireResource` add their own refusals ([[pkg-middleware]]), and a
store fault passed to `handleError` (for example from the guest cap count or a limiter)
is mapped there. The shared codes are in [[error-codes]].

### MCP tools

`list_attachments` is the only attachment tool. It reads (`TicketAttachmentsRead`) and
does not upload (src: backend/internal/domain/capability/tools.go#ToolCaps). No upload twin exists.

### UI

- `frontend/src/components/AttachmentUpload.tsx`: the picker used on the reply composer
  and the new-ticket page (`frontend/src/components/ticket/ReplyComposer.tsx`,
  `frontend/src/pages/NewTicketPage.tsx`).
- `frontend/src/pages/GuestTicketViewPage.tsx` and `frontend/src/api/guest.ts`
  (`uploadGuestAttachment`, which posts to `/attachments`): the guest upload.
- Limits shown to people come from `GET /me` (`attachment_max_bytes`) and from `GET /site`
  (`guest_attachment_max_bytes`, `guest_attachment_max_per_ticket`,
  `guest_attachment_uploads_per_hour`) (src: backend/internal/server/server.go#Server.handleGetSiteConfig).
  `GET /site` always carries `guest_attachments_enabled`. It carries the three guest limit
  keys while `guest_attachments_enabled` or `ticket_cc_attachments_enabled` is true, so a
  copy-only instance still shows the size (src: backend/internal/server/server.go#Server.handleGetSiteConfig).
  `guest_attachment_max_bytes` is the Rule 37 figure.
- Accepted types are sent as `attachment_allowed_types`, a sorted list of extensions: on
  `GET /me` for every role, and on `GET /site` with the three guest limit keys. The list is
  `[]` when no type is accepted. The upload check is still what refuses a file
  (src: backend/internal/server/handler_me.go#Server.meView) (src: backend/internal/server/server.go#Server.handleGetSiteConfig).
  See [[settings]].

![File size section of File Attachments with the limit set to 50 MB and a note that the virus scanner must accept files that large](../../assets/screenshots/50-system-file-size.png)

*Screen: system settings, file size, signed in as Alex Rivera (admin), extras seed. Shot 50-system-file-size.png, captured at 7ca7e671078d.*

## Configuration

Settings keys and their defaults. Each is read per request.

| Key | Default and range | What it changes here |
|---|---|---|
| [[settings-keys#attachment_max_mb]] | 25 MB, 1 to 100 | Per-file limit for everyone (Rule 39). |
| [[settings-keys#attachment_allowed_types]] | the nine defaults in Rule 12 | Which extensions are accepted (Rule 11). |
| [[settings-keys#attachment_mismatch_handling]] | `refuse`; `wrap` is the other value | Refuse or wrap the mismatch arm (Rule 15). |
| [[settings-keys#attachment_infected_handling]] | `refuse`; `quarantine` is the other value | Changes arm 1 of Rule 18, not this chapter's refusals. See [[attachment-scanning]]. |
| [[settings-keys#attachment_scan_policy]] and [[settings-keys#attachment_scan_address]] | derived default (`required` with an address, `off` without), unset | Whether and where the scan runs (Rule 17). See [[attachment-scanning]]. |
| [[settings-keys#reopen_window_days]] | 7 | The reopen window in Rule 3 and Rule 31. |
| [[settings-keys#guest_submission_enabled]] | off | Must be on for the guest route (Rule 30). |
| [[settings-keys#guest_attachments_enabled]] | off | Turns on the guest route (Rule 30). |
| [[settings-keys#guest_attachment_max_mb]] | 5 MB, 1 to 100 | Guest per-file limit (Rule 37). |
| [[settings-keys#guest_attachment_max_per_ticket]] | 5, 1 to 50 | Guest cap per ticket (Rule 32). |
| [[settings-keys#guest_attachment_uploads_per_hour]] | 3, 1 to 30 | Guest hourly budget (Rule 35). |

Environment variables: `ATTACHMENT_DIR` (default `/data/attachments`, Rule 23). See [[env-vars]].

Constants in code, not settings: `incomingPrefix` (`.incoming-`, the name of a file being received or converted); `transferAnchorBytes`
25 MiB (five minutes of transfer time each); `maxFilenameBytes` 255; `jpegQuality` 85;
`maxImagePixels` 25 × 2^20; `maxDecodedBytes` 100 MiB; the `imageWork` semaphore size 4;
`guestRefusalsPerHour` 20; `uploadsPerHour` 20, two uploads at once per account with ten waiting 30 seconds, and the 1 GiB disk floor; the two guest limiters' window of one hour
(src: backend/internal/server/handler_attachments.go#jpegQuality) (src: backend/internal/server/handler_attachments.go#transferAnchorBytes) (src: backend/internal/server/handler_guest.go#guestRefusalsPerHour) (src: backend/internal/server/server.go#New).

## Events and audit

- `ticket.attachment_added`, payload `attachment_id`, raised in the insert transaction
  (Rule 28). It is one of `WebhookEvents`, so a webhook subscribed to it (or to all
  events) receives it. No email is sent for it: it carries no recipient, no guest link,
  no staff user and no kind that mails staff (src: backend/internal/domain/notification/channels.go#Carries) (src: backend/internal/domain/notification/channels.go#WebhookEvents).
  See [[events-and-outbox]].
- No audit entry. The upload, the refusals and the quarantine decision do not write
  `audit_log`. The scanner's decisions are written as structured log lines, not audit
  entries (src: backend/internal/server/handler_attachments.go#Server.scanUpload). See [[audit]].

## Security notes

- **Blob permissions.** The attachment tree is `0700` and each blob is `0600`, so on a
  host shared with other accounts only the process's own account (and root) can read
  uploads. The code comment
  records the reason (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment).
- **Filename.** A name that Postgres would refuse, a control or bidirectional character,
  or a name over 255 bytes is refused before anything is stored (Rule 10). The database
  checks none of these (see [[data-attachments]]).
- **Quarantine password.** The ZIP password `infected` is a constant in the source and is
  published. It exists so that an on-access scanner does not remove a stored sample.
  It protects nothing (src: backend/internal/domain/attachment/quarantine.go#QuarantinePassword).
- **Content and name.** The recorded type and mismatch flag are facts about the bytes.
  They never change the stored name except through the arms in Rule 18.
- **Download side.** The stored `mime_type` is not used to serve a file. The download
  headers are in [[attachment-download-only]] and [[adr-0004-attachments-download-only]].
- **Decode budget.** Image decodes are bounded in pixels and decoded bytes, because the
  byte size of an image does not bound its memory (src: backend/internal/server/handler_attachments.go#maxDecodedBytes).
- **Unauthenticated route.** The guest route answers the same 404 `not_found` body for a
  bad or dead token, a Closed ticket, either switch being off, and a ticket that closes
  during the upload, so an anonymous caller cannot tell them apart (Rules 25, 30, 31).

## Tests that pin it

- `backend/internal/server/handler_attachments_limit_test.go#TestUpload_PerFileLimitFollowsTheSetting`: the setting moves the limit.
- `backend/internal/server/handler_attachments_allowlist_test.go#TestUpload_DefaultAllowedTypesAreExactlyTodaysSet`: the default set.
- `backend/internal/server/handler_attachments_allowlist_test.go#TestUpload_TheTypeIsRefusedBeforeTheContentIsLookedAt`: the 415 comes before the content is read.
- `backend/internal/server/handler_attachments_detection_test.go#TestUpload_HashAndTypeAreOfTheBytesAsUploaded`: the hash and type come from the bytes as uploaded.
- `backend/internal/server/handler_attachments_mismatch_handling_test.go#TestUpload_AContentMismatchIsRefusedUnlessTheOperatorChoseWrap`: refuse by default, wrap on request.
- `backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_QuarantineStoresTheSampleWrappedAndSaysWhatItIs`: the quarantine name, the encrypted single entry, the password, and the hash of the unwrapped sample (it does not assert `mime_type`).
- `backend/internal/domain/attachment/quarantine_test.go#TestQuarantine_WrapsTheSampleSoItCanBeRecoveredExactly`: the wrap round-trips the sample.
- `backend/internal/server/handler_attachments_longname_test.go#TestUpload_RefusesAFilenameNoArchiveCouldHold`: the 255-byte limit (400 status; 255 bytes accepted).
- `backend/internal/server/handler_attachments_textnames_test.go#TestUpload_AClaimedTextExtensionIsNeverRefusedOrWrapped`: text names are not wrapped.
- `backend/internal/server/image_alpha_test.go#TestUpload_ATransparentImageKeepsItsTransparency`: transparent images stay PNG.
- `backend/internal/server/jpeg_orientation_test.go#TestCompressImage_TurnsAPhotoUpright` and `backend/internal/server/image_orientation_test.go#TestUpload_APhoneJPEGIsStoredUpright`: a JPEG's EXIF orientation is applied.
- `backend/internal/server/handler_attachments_race_test.go#TestUpload_AReporterUploadLosingTheRaceToTheCloseIsConflict`: the close race for a reporter.
- `backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_UnwritableRefusesStaffUploadsAndTellsAdmins`: the probe refuses upload and the banner reports it.
- `backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart`: no restart is needed.
- `backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_PerTicketCapRefusesTheNextOne`: the guest cap.
- `backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_RateIsPerLinkPerHourAndRecovers`: the hourly budget.
- `backend/internal/database/guest_attachment_cap_race_test.go#TestCreateGuestAttachment_ParallelUploadsCannotOvershootTheCap`: the transaction holds the cap under concurrency.
- `backend/internal/domain/ticket/attachment_auth_test.go#TestCanUploadAttachment_ObeysTheLifecycle`: the lifecycle rule for the owner (Closed, Resolved inside and past the window) and the staff exemption.
- `backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_ResolvedPastWindowRefused_Attachment`: a Resolved ticket past its window, at the locked insert, is refused.
- `backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_ResolvedPastWindowRefused_GuestAttachment`: the same for a guest upload.
- `backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_CopyUploadIsLockedAndChecked`: a copy's upload takes the lock and runs the check.
- `backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_StaffUnaffected`: staff uploads are not locked or refused.
- `backend/internal/server/parity_gaps_test.go#TestParityMatrix_PinnedAnswers`: the codes `409:ticket_closed` and `409:reopen_window_closed` for a requester, `2xx` for staff on a Closed ticket and an admin past the window, and `404:not_found` and `409:reopen_window_closed` for a guest.
- `backend/internal/server/upload_body_cap_test.go#TestUpload_AnOversizedBodyIsRefusedWithoutBeingSwallowed`: a 120 MB body is refused with 413 before it is read to the end.
- `backend/internal/server/image_bomb_bitdepth_test.go#TestDecodedSizeWithin_CountsBytesAndNotJustPixels`, `backend/internal/server/jpeg_budget_test.go#TestJPEGDecodeBytes_CountsWhatTheDecoderActuallyNeeds` and `backend/internal/server/png_trns_budget_test.go#TestPNGBudget_GrayscaleWithTransparencyIsCostedProperly`: the decode budget (Rule 19).
- `backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_APreScanMistakeIsRefunded`: three of the four refundable codes (`unsupported_type`, `too_large`, `bad_request`; not `invalid_filename`) and the accepted upload keeping its unit.

## Rebuild checklist

- [x] C1 Tables listed and linked: `attachments` ([[data-attachments#attachments]]), `tickets` ([[data-tickets]]), `settings` ([[settings-keys]]).
- [x] C2 Routes listed with operationId and capability cell (REST table).
- [x] C3 MCP twins: none for upload; `list_attachments` reads only.
- [x] C4 Settings keys and environment variables linked (Configuration).
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Events and audit actions listed.
- [x] C7 UI components named by path.
- [x] C8 Pinning tests named.
- [x] C9 Related ADRs linked ([[adr-0004-attachments-download-only]]).
- [x] C10 Open questions flagged as callouts.
- [x] C11 Facts stated in this note, with citations as support.
- [ ] Feature-specific: the storage probe runs on every upload attempt that passes the
  authorisation checks (and, for a guest, the cap and both budgets), before the body is
  read, and a fixed directory works without a restart. Rebuild it as a per-request probe, not
  as a startup check only.
- [ ] Feature-specific: Rules 1 to 25 give the order of the checks. Rebuild the same
  order. Tests pin parts of it: the type check before the decode and before the scan
  (`TestUpload_TheTypeIsRefusedBeforeTheContentIsLookedAt`,
  `TestUpload_ADisallowedTypeIsRefusedBeforeItIsEverScanned`), and the quarantine arm
  before the mismatch arm
  (`TestUpload_AnInfectedMismatchIsQuarantinedWhateverTheMismatchSettingSays`).

## Edge cases

Edge cases are numbered below, each with the test that pins it.

1. A reporter uploads to a Closed ticket: refused with 409 `ticket_closed` before the body is read, and nothing is stored. `TestUploadAttachment_ReporterRefusedOnTheirOwnClosedTicket` asserts the 409 status and the empty list; the parity pin `POST /api/v1/tickets/{id}/attachments#closed` asserts `409:ticket_closed` for `req` and `oauth_user_role`. (test: backend/internal/server/handler_attachments_guest_test.go#TestUploadAttachment_ReporterRefusedOnTheirOwnClosedTicket) (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_PinnedAnswers)
2. A reporter's ticket closes while the file is read and scanned: the locked insert refuses it, the blob is removed, and the answer is 409 `ticket_closed`. (test: backend/internal/server/handler_attachments_race_test.go#TestUpload_AReporterUploadLosingTheRaceToTheCloseIsConflict)
3. A guest's ticket closes during the same race: the answer is 404 `not_found`. (test: backend/internal/server/handler_attachments_race_test.go#TestUpload_AGuestUploadLosingTheRaceToTheCloseIsTheGenericNotFound)
4. A Resolved ticket past its reopen window refuses a requester before the body is read: 409 `reopen_window_closed`. The parity pins in `backend/internal/server/parity_gaps_test.go` hold both forms with their code: `POST /api/v1/tickets/{id}/attachments#expired` answers `409:reopen_window_closed` for `req` and `oauth_user_role` (and `2xx` for `admin`), and `POST /api/v1/guest/attachments#expired` answers `409:reopen_window_closed` for `guest`. `TestParityMatrix_PinnedAnswers` checks those rows against the recorded REST matrix. `TestGuestUploadAttachment_RefusedPastTheReopenWindow` pins the guest status, and `TestCanUploadAttachment_ObeysTheLifecycle` the lifecycle rule. (src: backend/internal/domain/ticket/ticket.go#lifecycleAllowsReply) (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_PinnedAnswers) (test: backend/internal/server/handler_attachments_guest_test.go#TestGuestUploadAttachment_RefusedPastTheReopenWindow) (test: backend/internal/domain/ticket/attachment_auth_test.go#TestCanUploadAttachment_ObeysTheLifecycle)
5. A Resolved ticket whose reopen window closes while the file is being read and scanned is refused at the insert: the locked check runs the lifecycle rule again on the locked row, the blob is removed, and a requester gets 409 `reopen_window_closed` (a guest too, through `guestWriteError`). (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed) (test: backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_ResolvedPastWindowRefused_Attachment) (test: backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_ResolvedPastWindowRefused_GuestAttachment)
6. A `.exe` upload on an instance that does not accept `.exe` answers 415 `unsupported_type`, and the file is never scanned. (test: backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_ADisallowedTypeIsRefusedBeforeItIsEverScanned)
7. A name of 256 bytes is refused with 400 `invalid_filename`, and a name of 255 bytes is accepted. The test asserts the 400 status and the 201, not the code; the code `invalid_filename` is pinned for other name refusals in Rule 10. (test: backend/internal/server/handler_attachments_longname_test.go#TestUpload_RefusesAFilenameNoArchiveCouldHold)
8. A `.jpg` whose bytes are a PDF, on an instance that allows `.pdf` (the default): the mismatch arm does not apply, because the detected `.pdf` is in the allowed set, so the file reaches the image arm and answers 422 `invalid_image`. No test pins this exact case. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
   > [!question] No test pins this.
9. A `.txt` that holds HTML is stored under its own name, is not refused or wrapped, and is not flagged (`content_mismatch` false, because HTML is inert text). `TestUpload_RecordsWhetherTheContentMatchedTheName` pins this for `notes.txt` with the setting at `wrap`; `TestUpload_AClaimedTextExtensionIsNeverRefusedOrWrapped` pins the same for HTML named `.log` with no setting written. (test: backend/internal/server/handler_attachments_mismatch_test.go#TestUpload_RecordsWhetherTheContentMatchedTheName) (test: backend/internal/server/handler_attachments_textnames_test.go#TestUpload_AClaimedTextExtensionIsNeverRefusedOrWrapped)
10. A `.log` holding a gzip file is flagged and stored under its own name. (src: backend/internal/domain/attachment/mismatch.go#IsMismatch) (test: backend/internal/server/handler_attachments_textnames_test.go#TestUpload_AClaimedTextExtensionIsNeverRefusedOrWrapped)
11. A file whose content cannot be identified under a binary name is refused with 415 `invalid_file` under `refuse`. (test: backend/internal/server/handler_attachments_textnames_test.go#TestUpload_UnidentifiableContentUnderABinaryNameIsStillRefused)
12. A file the operator wraps for a mismatch is stored as `suspicious-<crc32>.zip` with no password, and the stored `mime_type` is `application/zip`. `TestUpload_AContentMismatchIsRefusedUnlessTheOperatorChoseWrap` pins the name; `TestAttachmentDownload_IsAlwaysADownloadNeverARender` pins that the archive opens with no password and holds one entry named as the upload. No test pins the `mime_type` of an uploaded wrap. (test: backend/internal/server/handler_attachments_mismatch_handling_test.go#TestUpload_AContentMismatchIsRefusedUnlessTheOperatorChoseWrap) (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender)
13. A body larger than the per-file limit plus 1 MiB is cut off during parsing and answered 413 `too_large` with the size message. The row "10, an oversize body is cut off by the body cap" of `TestUpload_PerFileLimitFollowsTheSetting` sends 12 MiB against a 10 MiB limit and asserts 413, `too_large` and "file exceeds 10 MB limit". `TestUpload_AnOversizedBodyIsRefusedWithoutBeingSwallowed` sends a 120 MB body and asserts 413 and that the server read less than 2 × (25 MiB + 1 MiB) of it; it does not assert the code. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (test: backend/internal/server/handler_attachments_limit_test.go#TestUpload_PerFileLimitFollowsTheSetting) (test: backend/internal/server/upload_body_cap_test.go#TestUpload_AnOversizedBodyIsRefusedWithoutBeingSwallowed)
14. A body slower than the server-wide write deadline is still answered. (test: backend/internal/server/handler_attachments_slowbody_test.go#TestUpload_SlowBodyOutlastingWriteTimeoutIsStillAnswered)
15. A staff member can upload to a Closed ticket. (test: backend/internal/server/handler_attachments_guest_test.go#TestUploadAttachment_StaffMayStillAttachToAClosedTicket)
16. A blob whose row insert fails is removed from disk. (test: backend/internal/server/handler_attachments_race_test.go#TestUpload_AReporterUploadLosingTheRaceToTheCloseIsConflict) (test: backend/internal/server/handler_attachments_race_test.go#TestUpload_AGuestUploadLosingTheRaceToTheCloseIsTheGenericNotFound) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)

## Open questions

A copy may attach a file to a ticket it may reply on. The upload goes through `CanAccessUpdate`, the same rule as a reply (Rule 3), and the file records the copy in `cc_id` and its address in `cc_email` (Data). Every copy sees every file on the ticket (see [[copy-recipients]]).


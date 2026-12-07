---
title: "Review: attachment-upload-and-storage"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: attachment-upload-and-storage

Accuracy review of [[attachment-upload-and-storage]] at the pinned commit. Zero-tolerance area
(attachments). Every numbered rule and every edge case was checked.

## Summary verdict

**FAIL.** Two WRONG claims, both in the guest budget rules (Rules 33 and 36). Four imprecise
statements. The rest of the write path (check order, arm order, the mismatch arm, the transfer
formula, the blob path and modes, the lock at insert) matches the code.

Counts: 66 claims checked (40 rules, 16 edge cases, 10 other), 2 wrong, 4 imprecise, 0 unverifiable.

Method: read `backend/internal/server/handler_attachments.go` (`transferTimeout`, `compressImage`,
`decodedSizeWithin`, `Server.handleUploadAttachment`, `Server.storeUploadedAttachment`,
`Server.scanUpload`, `worthLookingUp`, `shippedExt`, `deceptiveRune`),
`backend/internal/server/attachment_storage.go`, `backend/internal/server/handler_guest.go`
(`Server.handleGuestUploadAttachment`, `refundable`, `guestWriteError`, `refusalRecorder`),
`backend/internal/domain/attachment/` (all five source files),
`backend/internal/domain/ticket/service.go` and `ticket.go`, `requester_view.go`,
`backend/internal/domain/admin/service.go` and `settings.go`, `backend/internal/domain/capability/table.go`,
`backend/internal/server/respond.go`, and the bodies of the cited tests. No database test was run
(another agent held the shared database). The schema was read from a scratch database built from
every up migration. `tools/handbookcheck` reports 0 errors for this note.

## Claims

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| R1 | No actor answers 401 `unauthorized` | TRUE | `Server.handleUploadAttachment` | none |
| R2 | `ticket.attach` row; CC cell `Yes` but refused in practice | TRUE | `buildTable`: `row("", ..., no, set(guestAttach), own, y, scope, y)`; `CanUserUpdate` returns `ErrForbidden` for a user who is not the reporter | none |
| R3 | Pre-check before the body; 403, 409 `ticket_closed`, 409 `reopen_window_closed` | TRUE | `Service.CanUploadAttachment`, `lifecycleAllowsReply`, `handleError` | none |
| R4 | Probe before the body; 503 `attachments_unavailable`, no `Retry-After`, every upload | TRUE | `storeUploadedAttachment` first statement; `attachmentStorageProblem` | none |
| R5 | One byte, synced, `.write-check-*`, root and `tickets`, `0700` | TRUE | `probeWrite`, `CheckAttachmentDir` | none |
| R6 | `transferTimeout`: max(5 min, n x 300 s / 25 MiB); 5, 10, 20 minutes | TRUE | `max(5*time.Minute, time.Duration(n)*time.Second/transferAnchorBytes*300)`; `TestTransferTimeout` (also 101 MiB = 20 min 12 s) | none |
| R7 | Body cap `maxBytes + 1 MiB`; 25 MiB in memory; 413 or 400 | TRUE | `http.MaxBytesReader`, `ParseMultipartForm(multipartMemoryBytes)` | none |
| R8 | No `file` field answers 400 `bad_request` | TRUE | `r.FormFile("file")` | none |
| R9 | Declared size check before the name; message text | TRUE | `header.Size > maxBytes`; `tooLargeMessage` | none |
| R10 | Name checks and their order; 255 bytes | TRUE | `utf8.ValidString` and NUL, then `deceptiveRune`, then `len(origName) > maxFilenameBytes` | none |
| R11 | Claimed extension against the allowed set; 415 `unsupported_type`; "the body is not read" | IMPRECISE | The check is right. The request body was already parsed in Rule 7. What is not read is the file part (`io.ReadAll` comes after). | "and the body is not read" -> "and the file part is not read into memory" |
| R12 | Allowed set: stored array, default nine, empty array allows nothing, `.jpg`/`.jpeg` paired | TRUE | `Service.AllowedTypes`, `DefaultAllowedTypes` | none |
| R13 | `LimitReader` at `maxBytes + 1`; 413; 500 `read_error` | TRUE | `storeUploadedAttachment` | none |
| R14 | Detect and SHA-256 on the bytes as uploaded | TRUE | `attachment.Detect`, `attachment.SHA256` before the arms | none |
| R15 | Mismatch flag and the refusing arm | IMPRECISE | The predicate is right: `mismatch && shippedExt(ext) && !attachment.IsTextExtension(ext) && !allowed[detectedExt]`. The rule says "all three hold" and lists four conditions, and its first sentence ("recorded for every upload") contradicts its second ("only when the claimed extension is shipped"). | "The mismatch flag is recorded for every upload and refused in one arm only." -> "The mismatch is computed for every upload and refused in one arm only."; "only when all three hold" -> "only when all four hold" |
| R16 | Unrefused mismatch stored under its own name; text names never refused or wrapped; an identified text-named file is still quarantined | TRUE | The quarantine arm is the first `case` and does not look at the extension. No test pins the last sentence for a text name. | add `> [!question] No test pins quarantine of a text-named file.` |
| R17 | Scan runs after detection and before any rewrite; 422 or 503 can precede the 415 mismatch refusal | TRUE | `scanUpload` is called before the `switch`; the 415 `invalid_file` is inside arm 2 | none |
| R18 | Arm order: quarantine, wrap, image, as-is; names; `application/zip` | TRUE (one gap) | `switch { case virusName != "": ... case mismatch && ...: ... case imageExt[ext]: }`; `Wrap` with `zip.StandardEncryption`; `QuarantinePassword = "infected"` | State the format of the CRC: eight lower-case hex digits (`suspicious-%08x.zip`). See I4. |
| R19 | Recompression; opaque takes the smaller, transparent always PNG; 25 x 2^20 pixels, 100 MiB, four at once; 422 `invalid_image` | TRUE | `compressImage`: `if !opaque { return pngBuf.Bytes(), ".png", nil }`; `imageWork` has capacity 4 | none |
| R20 | `mime_type` from the shipped map else detected; overwritten by the arms | TRUE | `mime, known := allowedExt[ext]` | none |
| R21 | `size_bytes` is the stored length | TRUE | `SizeBytes: int64(len(data))` after the arms | none |
| R22 | Blob path, `0700` directory, `0600` file, partial file removed, 500 `storage_error` | TRUE | `os.MkdirAll(subdir, 0o700)`, `os.WriteFile(diskPath, data, 0o600)` | none |
| R23 | `ATTACHMENT_DIR` default `/data/attachments` | TRUE | `Config.AttachmentDir` | none |
| R24 | Requester insert locks the ticket; Closed returns `ErrClosed`; staff not locked | TRUE | `refuseRequesterOnClosed` | none |
| R25 | Insert failure removes the blob; 409, 409 or 404, 500 `db_error` | TRUE | `storeUploadedAttachment`, `guestWriteError` | none |
| R26 | `uploaded_by_guest` and the guest count | TRUE | `actor.Role == user.RoleUser && actor.UserID == nil`; `CountGuestAttachments` query | none |
| R27 | `CreateGuestAttachment` counts under the lock | TRUE | `Service.CreateGuestAttachment` | none |
| R28 | `ticket.attachment_added` in the transaction; no audit entry | TRUE | `Service.addAttachment` | none |
| R29 | `reputation_url`, 201, `AttachmentFor` | TRUE | end of `storeUploadedAttachment` | none |
| R30 | Guest route needs both switches; 404 otherwise | TRUE | `GuestAttachmentsEnabled`; handler | none |
| R31 | Ticket from the token; closed or unknown answers 404 | TRUE (gap) | `guestWriteError` maps only `ErrClosed` to 404. A Resolved ticket past its window answers 409 `reopen_window_closed` to a guest (`TestGuestUploadAttachment_RefusedPastTheReopenWindow`). | add that case |
| R32 | Cap checked first; 409; default 5, 1 to 50 | TRUE | handler order; `GuestAttachmentMaxPerTicket` | none |
| R33 | Refusal budget 20 an hour per ticket; "The unit is given back only when the upload is accepted." | WRONG | The unit is also given back when the hourly limiter refuses the attempt and when the hourly limiter errors: `s.refundGuestUnit(ctx, s.guestRefusalLimiter, refusalKey, refusal.Window)` on both paths in `Server.handleGuestUploadAttachment`. `TestGuestUploadLimits_AnHourly429DoesNotSpendTheRefusalBudget` pins it. | "The unit is given back only when the upload is accepted." -> "The unit is given back when the upload is accepted, and when the hourly budget (Rule 35) turns the attempt away before anything is read." Cite the test. |
| R34 | Refusal budget charged before the hourly budget; a cap refusal spends neither | TRUE | handler order | none |
| R35 | Hourly budget keyed by ticket; default 3, 1 to 30; 429 | TRUE | `TakeWithLimit(ctx, t.ID.String(), perHour)` | none |
| R36 | Hourly unit refunded for four codes; "It is also given back when the upload is accepted." | WRONG | `refundable` returns false for `status < 400`, so an accepted upload keeps its hourly unit. That is the budget. `TestGuestUploadLimits_APreScanMistakeIsRefunded` ends with a 429 and the message "the accepted one does spend it"; `TestGuestUploadLimits_RateIsPerLinkPerHourAndRecovers` accepts two and refuses the third. DESIGN.md says the unit is "given back only when the refusal was decided before the scanner". The four codes are right, and they are refunded only on a 4xx status. | Delete "It is also given back when the upload is accepted." Add: "An accepted upload keeps its unit. A refund needs a 4xx status and one of the four codes." |
| R37 | Guest limit is the lower of the two settings | TRUE | `guestAttachmentMaxBytes` | none |
| R38 | Requester while open; staff on Closed | TRUE | cited tests | none |
| R39 | `attachment_max_mb` 1 to 100, default 25 | TRUE | `Service.AttachmentMaxMB` | none |
| R40 | Limit read once per request | TRUE | `attachmentMaxBytes` passed as a parameter | none |
| E1 to E3 | Closed ticket, the race, guest race | TRUE | cited tests read | none |
| E4, E5 | Reopen window before the body; not re-checked at insert | TRUE | `lifecycleAllowsReply`; `refuseRequesterOnClosed` tests only Closed | none |
| E6, E7 | `.exe` not scanned; 256 bytes refused | TRUE | cited tests | none |
| E8 | `.jpg` holding a PDF answers 422 `invalid_image` | TRUE | arm 2 skipped because `allowed[".pdf"]`; `decodedSizeWithin` fails on the header | none |
| E9, E10 | `.txt` with HTML stored; `.log` with gzip flagged and stored | TRUE | `IsMismatch`, `isInertText` | none |
| E11, E12 | Unidentifiable content 415; wrap name and type | TRUE | cited tests | none |
| E13 to E16 | Body over the cap; slow body; staff on Closed; blob removed | TRUE | code and cited tests | none |
| Data | "The lock is what the close race in Rule 22 relies on"; "Its layout is in Rule 18" | IMPRECISE | The close race is Rule 24. The blob layout is Rule 22. | "Rule 22" -> "Rule 24"; "Rule 18" -> "Rule 22" |
| Concepts | Nine shipped extensions | TRUE | `allowedExt` | none |
| Configuration | Eight keys, defaults and ranges; constants | TRUE | `settings.go` constants; `handler_attachments.go` | none |
| Interfaces | Two routes and operationIds | TRUE | `routes.go`; `openapi.yaml` | none |
| Events | `ticket.attachment_added`, no email | TRUE (gap) | `Carries`; the event is in `WebhookEvents`, so webhooks do carry it | say so |
| Security | Modes, password, decode budget | TRUE | code comments | none |
| I4 | `suspicious-<crc32>.zip` | IMPRECISE | The format is `%08x`. Tests compare the exact name. | state "eight lower-case hexadecimal digits" |

## Gaps a rebuilder would have to guess

1. **The mismatch rule itself.** The note names `IsMismatch` and `IsTextExtension` and gives neither. Needed: the text extensions are `.txt`, `.log`, `.csv` and `.md`; an empty claimed extension is a mismatch; a detected type of `application/octet-stream` is a mismatch unless the claimed extension is a text one; `.jpeg` equals `.jpg`; equal extensions are no mismatch; a claimed text extension with content that descends from `text/plain` is no mismatch.
2. **Libraries.** Detection is `github.com/gabriel-vasile/mimetype`. The ZIP writer is `github.com/yeka/zip`, because the standard library cannot write ZipCrypto. The entry is Deflate, its name is the upload name with `/` and `\` removed (`attachment` when empty), and the UTF-8 flag is set for a non-ASCII name.
3. **The decode budget.** Rule 19 names `decodedSizeWithin` only. The bytes-per-pixel table, the JPEG header arithmetic (progressive, CMYK, RGB) and the PNG `tRNS` rule are what `image_bomb_test.go`, `image_bomb_bitdepth_test.go` and `image_slot_test.go` pin. None is in the note, and those tests are not listed.
4. **Recompressed name.** The row keeps the uploaded `filename`. Only the blob extension and `mime_type` change, so `photo.png` can hold JPEG bytes with `image/jpeg`. A size tie goes to JPEG.
5. **Guest answers.** Both 429 answers carry `Retry-After`. The limiter names are `guest-upload` and `guest-refusal`, each a one-hour window per ticket. A Resolved ticket past its window answers 409 to a guest.
6. **Requester view.** The eleven keys of `requesterAttachmentKeys` are not listed, nor that staff get the row plus `quarantined`.
7. **Probe message.** The reason is the inner error of the `PathError`, without the path. An empty directory setting answers "ATTACHMENT_DIR is empty".
8. **Other 500s.** A failed wrap and a failed `MkdirAll` both answer 500 `storage_error`.

## Diagram check

The sequence diagram matches `storeUploadedAttachment`: probe, parse, size, name, extension, read,
detect and hash, scan, arms, write, insert. Correct.

## Open questions check

All three are real. DESIGN.md, section "The three tiers an upload is stored in", says an image is
"recompressed to whichever of JPEG (quality 85) or PNG is smaller"; the code skips JPEG for a
non-opaque image.

## Required fixes

1. Rule 36: remove the refund on acceptance (WRONG).
2. Rule 33: add the refund when the hourly budget refuses (WRONG).
3. Rule 15: "three" to "four", and the first sentence.
4. Data section: the two rule numbers.
5. Rule 11: "body" to "file part".
6. Rule 18: the CRC format.
7. Add gaps 1 and 2 at least; they are needed to rebuild Rules 15 and 18.

## Not checked

No database-backed test was run this round. Test bodies were read instead. The frontend files were
checked for existence and for the upload call only.

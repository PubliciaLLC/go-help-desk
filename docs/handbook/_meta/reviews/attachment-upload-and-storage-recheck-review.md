---
title: "Review: attachment-upload-and-storage (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: attachment-upload-and-storage (recheck)

Second-pass accuracy review of [[attachment-upload-and-storage]] at the pinned commit, after the note failed its first review ([[attachment-upload-and-storage-review]]). Reviewer: Fable. Zero-tolerance area (attachments).

## Verdict

**FAIL (second fail).** Every first-round finding is fixed, and every fix is true in the code. Every security, authorisation, data-model and behaviour claim that was sampled is true. The note fails on two false statements about test coverage: Edge case 4 and Edge case 13 each say "No test pins" something that a test does pin. A third sentence, which the fixer added to Rule 19 by following the first reviewer's gap 3, names the wrong test files. Two more additions to Rule 19 are imprecise.

Counts: 10 first-round findings rechecked (10 fixed; 9 true, 1 partly true: the decode-budget addition). 33 new claims checked: 2 wrong, 3 imprecise, 0 unverifiable.

The errors are confined to three sentences about tests and two sentences of arithmetic in Rule 19. Under the review protocol a second fail in a zero-tolerance note goes to Opus. The coordinator should know that the write path itself (order of checks, status codes, the four arms, the blob path and modes, the lock, the guest budgets) was found true twice.

Method: read `backend/internal/server/handler_attachments.go` (whole upload path, `bytesPerPixel`, `decodedSizeWithin`, `pngUsesTransparency`, `jpegDecodeBytes`, `compressImage`, `shippedExt`, `deceptiveRune`), `backend/internal/server/handler_guest.go` (`Server.handleGuestUploadAttachment`, `refundable`, `guestWriteError`, `refusalRecorder`), `backend/internal/domain/attachment/mismatch.go`, `wrap.go`, `quarantine.go`, `detect.go`, `backend/internal/domain/admin/service.go`, `backend/internal/domain/ticket/service.go`, `backend/internal/server/server.go` (`Server.handleGetSiteConfig`), and the bodies of the tests named below. No database-backed test was run (another agent holds the shared database).

## First-round findings

| # | First-round finding | Fixed | Is the fix true | Evidence |
|---|---|---|---|---|
| R36 (WRONG) | Hourly unit "also given back when the upload is accepted" | yes | TRUE | Now: "It is not given back when the upload is accepted". `refundable` returns false for `status < 400 \|\| status >= 500`, and true only for `too_large`, `bad_request`, `invalid_filename`, `unsupported_type` |
| R33 (WRONG) | Refusal unit "given back only when the upload is accepted" | yes | TRUE | Now adds the hourly-budget refusal and the hourly-limiter error. `Server.handleGuestUploadAttachment` calls `refundGuestUnit(..., s.guestRefusalLimiter, ...)` on the `TakeWithLimit` error path, on `!upload.Allowed`, and when `rec.status < 400` |
| R15 (IMPRECISE) | "all three hold" with four conditions; "recorded for every upload" | yes | TRUE | Now "computed for every upload" and "all four hold". Code: `mismatch && shippedExt(ext) && !attachment.IsTextExtension(ext) && !allowed[detectedExt]`; `judged` is set only when `shippedExt(ext)` |
| Data (IMPRECISE) | Rule numbers 22 and 18 | yes | TRUE | Now Rule 24 (the lock) and Rule 22 (the blob layout); both are the right rules |
| R11 (IMPRECISE) | "the body is not read" | yes | TRUE | Now "the file's bytes are not read (the read comes after this check; the multipart parse under Rule 7 has already buffered the part)". `io.ReadAll` follows the `allowed[ext]` check |
| R18 / I4 (IMPRECISE) | CRC format | yes | TRUE | `fmt.Sprintf("suspicious-%08x.zip", crc32.ChecksumIEEE(data))`, computed before `data = archive`, so it is the CRC of the uploaded bytes |
| Gap 1 | The mismatch rule | yes | TRUE | See new claims 1 and 2 |
| Gap 2 | Libraries and the ZIP entry | yes | TRUE | See new claims 4, 6, 7, 8 |
| R31 gap | Guest past the reopen window answers 409 | yes | TRUE | See new claim 16 |
| Gap 3 | Decode budget and its tests | yes | PARTLY | The arithmetic was added and is mostly true (claims 10 to 13). The test list was copied from the first review and is wrong (claim 14). The first reviewer's gap 3 named the wrong files |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `IsMismatch` order: empty claimed extension is a mismatch; detected `application/octet-stream` is a mismatch unless the claimed extension is a text one; equal extensions are not; otherwise a claimed text extension with inert text is not, anything else is (Concepts) | TRUE | `IsMismatch` in `mismatch.go`, in that order; `normaliseExt` maps `.jpeg` to `.jpg`; `isInertText` walks `mimetype` parents to `text/plain` | none |
| 2 | Text extensions are `.txt`, `.log`, `.csv`, `.md` (Concepts) | TRUE | `textExt` | none |
| 3 | The allowed-type check comes before the read; the part is already buffered (Rule 11) | TRUE | order in `storeUploadedAttachment` | none |
| 4 | `attachment.Detect` is built on `github.com/gabriel-vasile/mimetype` (Rule 14) | TRUE | `detect.go` import and `mimetype.Detect(data)` | none |
| 5 | `ContentMismatch` is recorded only for a shipped extension, else NULL (Rule 15) | TRUE | `var judged *bool; if shippedExt(ext) { judged = &mismatch }` | none |
| 6 | One Deflate entry, named as the upload with `/` and `\` removed, `attachment` when nothing is left (Rule 18) | TRUE | `newEntry` (`Method: zip.Deflate`), `entryName` | none |
| 7 | UTF-8 flag (bit 11) set when the name holds a byte of 0x80 or above (Rule 18) | TRUE | `if filename[i] >= 0x80 { fh.Flags \|= 0x800 }` | none |
| 8 | The writer is `github.com/yeka/zip`; ZipCrypto is `zip.StandardEncryption`; password `infected` (Rule 18) | TRUE | `wrap.go` import; `fh.SetEncryptionMethod(zip.StandardEncryption)`; `QuarantinePassword` | none |
| 9 | The wrap name uses the CRC-32 (IEEE) of the uploaded bytes as eight lower-case hex digits (Rule 18) | TRUE | see first-round table | none |
| 10 | Bytes per pixel: "grey 1, grey16 2, YCbCr 3, RGBA, NRGBA and CMYK 4, RGBA64 and NRGBA64 8, palette 1, and 8 for any other model" (Rule 19) | IMPRECISE | `bytesPerPixel` also has `color.AlphaModel` at 1 and `color.Alpha16Model` at 2. As written, "8 for any other model" is false for those two. No decoder this route uses reports them, so the effect is nil, but the list is given as complete | "grey 1, grey16 2" -> "grey and alpha 1, grey16 and alpha16 2" |
| 11 | JPEG budget: "each component plane padded to whole 8×8 blocks" (Rule 19) | IMPRECISE | `jpegDecodeBytes` pads to whole MCUs, not to whole blocks: `mxx = (width + 8*hmax - 1) / (8*hmax)`, `myy` likewise, and each plane is `(mxx*8*h) * (myy*8*v)`. For a 17-pixel-wide 4:2:0 image the luma plane is 32 wide, not 24. The progressive surcharge (`mxx*myy*h*v*256`) and the conversion surcharge (`width*height*4` for four components or an RGB JPEG) are stated correctly | "each component plane padded to whole 8×8 blocks" -> "each component plane padded to whole MCUs (the image is `ceil(w / 8·hmax)` by `ceil(h / 8·vmax)` MCUs, and a component with factors h, v has a plane of `mcusX·8·h` by `mcusY·8·v` bytes)" |
| 12 | A JPEG whose header cannot be read is refused (Rule 19) | TRUE | `decodedSizeWithin`, `case "jpeg"`: `if !ok { return errors.New(...) }`; `TestDecodedSizeWithin_RefusesAJPEGItCannotRead` | none |
| 13 | A grey PNG with `tRNS` before its pixel data is budgeted at 4 or 8 bytes a pixel; an unwalkable chunk stream gets the same (Rule 19) | TRUE | `pngUsesTransparency` returns true on every unreadable path; `need = px * 4` for `GrayModel`, `px * 8` for `Gray16Model` | none |
| 14 | "The tests `image_bomb_test.go`, `image_bomb_bitdepth_test.go` and `image_slot_test.go` pin these figures." (Rule 19) | IMPRECISE (citation; false for three of the five figures) | `image_bomb_test.go` pins the pixel cap. `image_bomb_bitdepth_test.go` pins the 100 MiB budget and `bytesPerPixel`. `image_slot_test.go` holds one test, `TestWithImageSlot_ReleasesOnPanic`, about the site-icon helper `withImageSlot`; it pins no figure. The JPEG arithmetic is pinned by `jpeg_budget_test.go` (`TestJPEGDecodeBytes_CountsWhatTheDecoderActuallyNeeds`, `TestDecodedSizeWithin_RefusesAJPEGItCannotRead`). The `tRNS` figures are pinned by `png_trns_budget_test.go` (`TestPNGBudget_GrayscaleWithTransparencyIsCostedProperly`, `TestPNGBudget_AnUnwalkableChunkStreamIsBudgetedAsTransparent`). Neither file is named in the note | see required fix 3 |
| 15 | The row keeps the uploaded `filename` in the image arm; `photo.png` can hold JPEG bytes with `image/jpeg`; an equal-size pair is stored as JPEG (Rule 20) | TRUE | `storedName` is not changed in `case imageExt[ext]`; `if jpegBuf.Len() <= pngBuf.Len()` | none |
| 16 | A guest past the reopen window answers 409 `reopen_window_closed`, pinned by `TestGuestUploadAttachment_RefusedPastTheReopenWindow` (Rule 31) | TRUE | `guestWriteError` maps only `ErrClosed` to 404. The cited test asserts the status 409 only; the code is pinned by the parity matrix row `POST /api/v1/guest/attachments#expired` (`409:reopen_window_closed`) | none |
| 17 | Refusal unit refund paths (Rule 33) | TRUE | see first-round table | none |
| 18 | Hourly unit: four codes, 4xx only, kept on acceptance (Rule 36) | TRUE | `refundable` | none |
| 19 | "The lock is what the close race in Rule 24 relies on"; "Its layout is in Rule 22" (Data) | TRUE | Rules 24 and 22 | none |
| 20 | Allowed set: default when unset, null or unparseable; a stored empty array allows nothing; entries lower-cased and trimmed; `.jpg` and `.jpeg` paired (Rule 12) | TRUE | `Service.AllowedTypes`: `err == nil && stored != nil` | none |
| 21 | `GuestAttachmentsEnabled` is false when submission is off (Rule 30) | TRUE | `Service.GuestAttachmentsEnabled` | none |
| 22 | Guest limit is the lower of the two (Rule 37) | TRUE | `min(int64(GuestAttachmentMaxMB)<<20, attachmentMaxBytes)` | none |
| 23 | `ticket.attachment_added` with `attachment_id`, in the transaction (Rule 28) | TRUE | `Service.addAttachment` | none |
| 24 | `CreateGuestAttachment` counts and refuses inside the transaction, under the ticket lock (Rule 27) | TRUE | `refuseRequesterOnClosed`, then `CountGuestAttachments`, then `n >= max` | none |
| 25 | `reputation_url` follows Rule 30 of [[attachment-reputation]] (Rule 29) | TRUE | that rule is `worthLookingUp`: quarantined, or `ContentMismatch` true | none |
| 26 | `GET /site` carries `guest_attachment_max_bytes`, `guest_attachment_max_per_ticket`, `guest_attachment_uploads_per_hour`; `GET /me` carries `attachment_max_bytes` (UI) | TRUE (gap) | `Server.handleGetSiteConfig`; `handler_me.go`. The three guest keys are sent only while `guest_attachments_enabled` is true, and that key is sent always. The note says neither | add one clause |
| 27 | `list_attachments` is the only attachment tool (MCP tools) | TRUE | `ToolCaps` | none |
| 28 | "No test pins the requester form of this status." (Edge case 4) | **WRONG** | The parity matrix pins it, with the code. `parity_gaps_test.go`: `{"POST /api/v1/tickets/{id}/attachments#expired", "req", "base", "409:reopen_window_closed"}` (and the same for `oauth_user_role`, and `2xx` for `admin`). `parity_bodies_test.go` gives the row its class and reason; `parity_rest_test.go` arranges it with `parityExpireTicket`; `TestParityMatrix_REST` runs it | see required fix 1 |
| 29 | "No test pins this exact case; `handler_attachments_limit_test.go` pins the declared-size check." (Edge case 13) | **WRONG** | `backend/internal/server/upload_body_cap_test.go#TestUpload_AnOversizedBodyIsRefusedWithoutBeingSwallowed` sends a 120 MB body, requires 413, and requires that the server read less than twice the cap. It asserts the status, not the code `too_large` | see required fix 2 |
| 30 | A `.jpg` holding a PDF answers 422 `invalid_image`; no test pins it (Edge case 8) | TRUE | arm 2 is skipped because `allowed[".pdf"]`; no upload test sends a PDF under an image name | none |
| 31 | `attachment_max_mb` 1 to 100, default 25; unset, unreadable or out of range reads 25 (Rule 39) | TRUE | `Service.AttachmentMaxMB` | none |
| 32 | Constants: 25 MiB, 255, 85, 25 × 2^20, 100 MiB, 4, 20 (Configuration) | TRUE | `multipartMemoryBytes`, `maxFilenameBytes`, `jpegQuality`, `maxImagePixels`, `maxDecodedBytes`, `imageWork`, `guestRefusalsPerHour` | none |
| 33 | Name checks: C0, DEL, C1, U+202A to U+202E, U+2066 to U+2069 (Rule 10) | TRUE | `deceptiveRune` | none |

## Number recounts

- Shipped extensions: **9** keys in `allowedExt`. Default allowed types: 9.
- Conditions of the mismatch arm: **4**.
- Refundable codes: **4**.
- Bytes-per-pixel cases in `bytesPerPixel`: **10** named models in 5 groups, plus palette, plus the default of 8. The note names 8 of the 10 (it omits the two alpha models).
- Tests in `image_slot_test.go`: 1. Tests in `jpeg_budget_test.go`: 4. Tests in `png_trns_budget_test.go`: 2.

## Gaps a rebuilder would still have to guess

1. Both guest 429 answers carry `Retry-After` (whole seconds, rounded up, never 0). First-round gap 5; not added.
2. A failed wrap and a failed `MkdirAll` answer 500 `storage_error` ("could not wrap the file", "could not create storage directory"). First-round gap 8; not added.
3. The eleven keys of `requesterAttachmentKeys`. First-round gap 6; not added. The note names the symbol only.
4. The probe's message text (first-round gap 7); not added.
5. `ticket.attachment_added` is carried by webhooks (first-round Events gap); the note still says only that no email is sent.
6. `GET /site` omits the three guest limit keys while guest uploads are off (new claim 26).
7. The ZIP entry carries a local-time MS-DOS timestamp packed by hand (`newEntry`). Needed to rebuild a byte-compatible archive; minor.

## Diagram check

Unchanged since the first review and still correct against `storeUploadedAttachment`: probe, parse, size, name, extension, read, detect and hash, scan, arms, write, insert.

## Open questions check

All three are real. Unchanged.

## Required fixes

1. Edge case 4. Old: "No test pins the requester form of this status. The guest form is pinned by `TestGuestUploadAttachment_RefusedPastTheReopenWindow`, and the lifecycle rule by `TestCanUploadAttachment_ObeysTheLifecycle`." New: "The parity matrix pins both forms with their code: the rows `POST /api/v1/tickets/{id}/attachments#expired` (requester, `409:reopen_window_closed`) and `POST /api/v1/guest/attachments#expired` in `backend/internal/server/parity_gaps_test.go`, run by `TestParityMatrix_REST`. `TestGuestUploadAttachment_RefusedPastTheReopenWindow` pins the guest status, and `TestCanUploadAttachment_ObeysTheLifecycle` the lifecycle rule."
2. Edge case 13. Old: "No test pins this exact case; `handler_attachments_limit_test.go` pins the declared-size check." New: a test citation for `backend/internal/server/upload_body_cap_test.go#TestUpload_AnOversizedBodyIsRefusedWithoutBeingSwallowed`, with "It pins the 413 and that the body is not read to the end; it does not assert the code `too_large`."
3. Rule 19. Old: "The tests `image_bomb_test.go`, `image_bomb_bitdepth_test.go` and `image_slot_test.go` pin these figures." New: "`image_bomb_test.go` pins the pixel cap, `image_bomb_bitdepth_test.go` the byte budget and the bytes-per-pixel table, `jpeg_budget_test.go` the JPEG arithmetic and the refusal of an unreadable JPEG, and `png_trns_budget_test.go` the `tRNS` figures."
4. Rule 19, the JPEG plane padding: see claim 11.
5. Rule 19, the alpha models: see claim 10.

## Not checked

No database-backed test was run. The frontend files were not re-read this round. The `mimetype` library's tree (which media types descend from `text/plain`) is taken from the code comment.

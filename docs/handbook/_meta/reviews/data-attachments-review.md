---
title: "Review: data-attachments"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-attachments

Accuracy review of [[data-attachments]] at the pinned commit. Zero-tolerance area (data model and
attachments).

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Three imprecise statements. Both column tables, the keys and
the CHECKs match the database, and the blob storage, hash, size and download descriptions match
`backend/internal/server/handler_attachments.go`.

Counts: 26 claims checked, 0 wrong, 3 imprecise, 1 unverifiable.

Method: scratch database built from all 75 up files; catalogue read for both tables. Code read in
`handler_attachments.go` (`storeUploadedAttachment`, `scanUpload`, `handleDownloadAttachment`,
`deceptiveRune`), `backend/internal/domain/ticket/service.go` (`CreateAttachment`,
`CreateGuestAttachment`, `addAttachment`, `refuseRequesterOnClosed`),
`backend/internal/domain/attachment/hash.go`, `backend/internal/reputation/service.go`,
`backend/internal/database/reputationstore/reputationstore.go`, `backend/queries/attachment_reputation.sql`.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `attachments` column table (12 columns) | attachments | TRUE | catalogue matches type, null and default for every row | none |
| 2 | One index besides the key, `attachments_ticket_idx`; no CHECK; one foreign key, CASCADE | attachments | TRUE | `pg_indexes`, `pg_constraint` | none |
| 3 | `attachment_reputation` column table (9 columns); `known_feeds` default `'{}'`; primary key `(sha256, provider)` | reputation | TRUE | catalogue | none |
| 4 | Provider CHECK has four names; state CHECK has six, `known` and `unavailable` included | reputation, Rules 5 to 6 | TRUE | `pg_get_constraintdef` for both | none |
| 5 | Neither `sha256` column has a hex CHECK | both tables, Open questions | TRUE | no such constraint in `pg_constraint` | none |
| 6 | `sha256` is the hex SHA-256 of the bytes as uploaded, before wrapping or recompression | attachments, Rules 9 | TRUE | `sha := attachment.SHA256(data)` runs before the wrap and compress switch; `hash.go` returns `hex.EncodeToString` | none |
| 7 | `size_bytes` is the length of the stored blob | attachments, Rules 10 | TRUE | `SizeBytes: int64(len(data))` after `data` is replaced by the archive or the recompressed image | none |
| 8 | `id` is the name the blob is stored under | attachments | TRUE | `ID: storageID`, path is `storageID.String()+storedExt` | none |
| 9 | Blob path `<dir>/tickets/<ticket id>/<attachment id><extension>`; directory `0700`, file `0600`; `storage_path` is the full path | Blob storage | TRUE | `attachSubdir = "tickets"`, `os.MkdirAll(subdir, 0o700)`, `os.WriteFile(diskPath, data, 0o600)`, `StoragePath: diskPath` | none |
| 10 | `ATTACHMENT_DIR` default `/data/attachments` | Blob storage | TRUE | `config.go` struct tag | none |
| 11 | Filename at most 255 bytes, valid UTF-8, no NUL, no control or text-direction character | Rules 11 | TRUE | `maxFilenameBytes = 255`; `deceptiveRune` covers C0, DEL, C1, U+202A to U+202E and U+2066 to U+2069 | none |
| 12 | Quarantined file is stored as name plus `.zip`; a wrapped mismatch as `suspicious-<crc32>.zip` with no password | attachments, Edge cases 2 and 5 | TRUE | `storedName = origName + ".zip"`; `fmt.Sprintf("suspicious-%08x.zip", crc32.ChecksumIEEE(data))`; `attachment.Wrap(data, origName, "")` | none |
| 13 | `mime_type` is "the type the file claims to be, for display" | attachments | IMPRECISE | it is the type of the blob as stored: the shipped map's type for the extension, or the sniffed type for an extension outside that map, then `application/zip` for a wrapped file, and `image/jpeg` or `image/png` after recompression | say so in the Meaning column |
| 14 | `virus_name` is set only on a quarantined file | Rules 12 | TRUE | `scanUpload` returns a name only under `InfectedHandlingQuarantine`; the row sets it only when non-empty | none |
| 15 | `content_mismatch` is set only for a `shippedExt` extension | Rules 13 | TRUE | `if shippedExt(ext) { judged = &mismatch }` | none |
| 16 | `uploaded_by_guest` marks a guest's link upload | attachments | TRUE | `actor.Role == user.RoleUser && actor.UserID == nil` | none |
| 17 | A requester's insert locks the ticket and is refused when Closed; a guest's count and insert run under the same lock | Rules 17 to 18 | TRUE | `refuseRequesterOnClosed` uses `GetByIDForUpdate`; `CreateGuestAttachment` counts in the same `InTx` and refuses at `n >= max` | none |
| 18 | "The upload handler is the only code that removes a blob, and it does so only when the insert of that blob's row fails" | Rules 19 | IMPRECISE | the handler also removes the file when `os.WriteFile` itself fails (a partial file), before any insert. The other `os.Remove` in `attachment_storage.go` removes the storage probe file, not a blob | add "or when the write of the file fails" |
| 19 | `ticket.Service.DeleteAttachment` has no production caller | Rules 19, Open questions | TRUE | no call outside tests and the store method it wraps | none |
| 20 | "The application does (Rules 11 to 13)" after the list of things the database does not check (filename length, sign of size, form of hash, form of path) | attachments, CHECK | IMPRECISE (cross-reference) | Rules 9 to 11 are the hash, the size and the filename. Rules 12 and 13 are `virus_name` and `content_mismatch` | "(Rules 9 to 11)" |
| 21 | The upload raises `ticket.attachment_added` in the insert's transaction with `attachment_id` | Rules 20 | TRUE | `addAttachment` raises on `ch` inside `InTx`, payload `attachment_id` | none |
| 22 | Download: `application/octet-stream`, `Content-Disposition: attachment`, `Vary: Sec-Fetch-Dest`, `Cache-Control: private, no-cache`; a render request is 403 `not_downloadable` | Blob storage, Edge cases 6 to 7 | TRUE | `handleDownloadAttachment` sets the four headers and refuses a `Sec-Fetch-Dest` that is set and is neither `document` nor `empty` | none (see gap 1) |
| 23 | Counts stored only for `clean` and `detected` | Rules 14 | TRUE | `reputationstore.go#hasCounts` | none |
| 24 | `detected` and `known` never expire; others expire after `RefreshAfter` when above zero; manual re-check floor is seven days from `fetched_at` | Rules 16 | TRUE | `final`, `Service.stale`, `ManualRefreshFloor = 7 * 24 * time.Hour` | none |
| 25 | The upsert sets `fetched_at = clock_timestamp()` on every write | reputation, Queries | TRUE | `attachment_reputation.sql` | none |
| 26 | "No email is sent for it" (the attachment event) | Events and audit | UNVERIFIABLE here | not traced through the email channel's event list | cite the channel's kind list |

Status codes checked and correct: 422 `infected`, 503 `scanner_unavailable` with `Retry-After: 60`,
415 `invalid_file`, 409 `guest_attachment_limit`, 403 `not_downloadable`.

## Diagram check

The erDiagram shows one foreign key (`tickets` to `attachments`, CASCADE) and a dotted value link
to the reputation cache. Both match the catalogue. Pass.

## Gaps a rebuilder would have to guess

1. The exact `Sec-Fetch-Dest` rule. The note says a request "that says it will be rendered" is
   refused. The code allows a missing header, `document` and `empty`, and refuses every other
   value. State the three allowed cases here or link the rule in the download chapter.
2. The stored extension is the upload's extension in lower case (`strings.ToLower(filepath.Ext(...))`).
3. The upload size limit, the multipart memory limit and the allowed-type lookup are out of scope
   here and are not linked from the Lifecycle line beyond the upload chapter.

## Open questions in the note

All three are real. No column records that a scan ran; neither hash column has a hex CHECK; and
`DeleteAttachment` has no production caller at this commit.

## Required fixes

1. `mime_type` Meaning: describe the stored-blob type as in claim 13.
2. Rule 19: add the failed-write removal.
3. `attachments`, CHECK constraints: "(Rules 11 to 13)" becomes "(Rules 9 to 11)".

## What I could not check

- Whether the email channel sends for `ticket.attachment_added` (claim 26).
- I did not run the named tests. Each named test function exists.
- `reputation.ErrNotCached` on a miss was not traced.

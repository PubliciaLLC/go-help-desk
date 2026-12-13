---
title: Attachment tables
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000023_attachment_detection_and_quarantine.up.sql
  - backend/internal/database/migrations/000024_attachment_reputation.up.sql
  - backend/internal/database/migrations/000054_attachment_uploaded_by_guest.up.sql
  - backend/queries/tickets.sql
  - backend/queries/attachment_reputation.sql
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/internal/database/reputationstore/**
  - backend/internal/domain/attachment/**
  - backend/internal/domain/ticket/service.go
  - backend/internal/server/handler_attachments.go
  - backend/internal/reputation/**
  - backend/internal/antivirus/**
  - backend/internal/database/migrations/000079_ticket_ccs.up.sql
design_sections:
  - Attachment scanning
  - What an upload actually is
  - The three tiers an upload is stored in
  - Reputation lookup
migrations: ["000001", "000023", "000024", "000054", "000079"]
openapi_tags: ["Attachments", "Guest"]
aliases: [attachment tables, attachments table, reputation cache]
---
# Attachment tables

These two tables hold the files people attach to tickets and the reputation cache for file
hashes. `attachments` has one row per uploaded file. The row names the file, records what
was stored, and points at the blob on disk. `attachment_reputation` caches what one
reputation provider said about one hash. The blobs themselves are not in the database. They
are files under the attachment directory (see Blob storage). The feature is described in
[[attachment-upload-and-storage]], [[attachment-download-only]], [[attachment-scanning]] and
[[attachment-reputation]]. Every column was read from the migrations in order, and a database
built from all 80 up files at the pinned sha has these tables exactly as described here.

```mermaid
erDiagram
    tickets ||--o{ attachments : "ticket_id CASCADE"
    ticket_ccs |o--o{ attachments : "cc_id, ON DELETE SET NULL"
    attachments }o..o{ attachment_reputation : "sha256 equals sha256, no foreign key"
```

Caption: the two foreign keys of `attachments` (the ticket, and the copy row an upload came through), and the logical link from an attachment's hash
to the reputation cache, which the schema does not enforce. (src: backend/internal/database/migrations/000001_init.up.sql:179) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:52) (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:18)

## attachments

One row is one uploaded file on one ticket. The row is written after the blob is on disk.
Rows are never deleted by the application (see Rule 19).

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 | Identifier. The upload sets it to the name the blob is stored under. |
| `ticket_id` | `uuid` | no | none | foreign key to `tickets(id)`, ON DELETE CASCADE | 000001 | The ticket the file is on. |
| `filename` | `text` | no | none | none | 000001 | The uploaded name. For a quarantined file it is the name plus `.zip`. For a mismatched file that was wrapped it is `suspicious-<crc32>.zip`. |
| `mime_type` | `text` | no | none | none | 000001 | The type of the blob as stored, for display. It is the shipped map's type for the claimed extension (the extension the upload was named with, not the stored one) when the map has one; otherwise the type the content detector sniffed (`application/octet-stream` when that cannot place the bytes); `application/zip` for a wrapped file; `image/jpeg` or `image/png` after recompression. It is not the type the download sends (Blob storage). (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `size_bytes` | `bigint` | no | none | none | 000001 | Size of the stored blob in bytes, after any recompression or wrapping. It is not the size of the upload. |
| `storage_path` | `text` | no | none | none | 000001 | The path the blob was written to under the attachment directory. Never sent to clients (`Attachment.StoragePath` is tagged `json:"-"`). |
| `created_at` | `timestamptz` | no | `now()` | none | 000001 | Time of the upload. The upload sets it from the Go clock, so the default does not apply. |
| `detected_mime` | `text` | yes | none | none | 000023 | The type the uploaded bytes sniff as, whatever the name says. NULL for a file uploaded before 000023. |
| `sha256` | `text` | yes | none | none (no hex CHECK) | 000023 | Hex SHA-256 of the uploaded bytes, taken before recompression or wrapping. NULL for a file uploaded before 000023, and such a file gets no reputation lookup. |
| `virus_name` | `text` | yes | none | none | 000023 | The scanner's name for the detection. Set only on a quarantined file. NULL does not mean scanned, and does not mean clean (Rules 14). |
| `content_mismatch` | `boolean` | yes | none | none | 000023 | Whether the content contradicted the name. Set only for an extension in the server's allowed-type map (`shippedExt`). NULL means not judged or not recorded. |
| `uploaded_by_guest` | `boolean` | no | `false` | none | 000054 | True for a file a guest attached through their link, and for a file a copy recipient attached through a copy's link (the actor there has no account, so no `UserID`). The guest per-ticket cap counts these and nothing else. (src: backend/internal/domain/ticket/service.go#Service.CopyUploadActor) |
| `cc_id` | `uuid` | yes | none | foreign key to `ticket_ccs(id)`, ON DELETE SET NULL | 000079 | The copy row the file came through, set only for an upload by a copy recipient. NULL for every other upload. (src: backend/queries/tickets.sql:206) |
| `cc_email` | `text` | yes | none | none | 000079 | The copy row's address at the time of the upload, read from `ticket_ccs.email` in the same INSERT. Staff see it; it is NULL when `cc_id` is NULL. (src: backend/queries/tickets.sql:206) |

- **Primary key**: `attachments_pkey` on `id`.
- **Indexes**: `attachments_ticket_idx`, btree on `ticket_id` (000001). It serves the list of a ticket's files and the quarantine marker query. `attachments_cc_id`, a btree on `cc_id` with `WHERE cc_id IS NOT NULL` (000079), a partial index. `attachments_pkey` (the primary key) is the only other index. No index on `sha256`, `virus_name` or `uploaded_by_guest`. (src: backend/internal/database/migrations/000001_init.up.sql:187) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:57)
- **Foreign keys**: two. `attachments_ticket_id_fkey`: `ticket_id` to `tickets(id)`, ON DELETE CASCADE (000001). `attachments_cc_id_fkey`: `cc_id` to `ticket_ccs(id)`, ON DELETE SET NULL (000079). Nothing refers to `attachments`. The reputation cache is linked by value, not by key. (src: backend/internal/database/migrations/000001_init.up.sql:179) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:52)
- **CHECK constraints**: None on this table (the schema has no `attachments_*_check` constraint). The database does not check the length of `filename`, the sign of `size_bytes`, the form of `sha256` or the form of `storage_path`. The application does (Rules 9 to 11).
- **Triggers**: None.
- **Data-repair migrations**: None. `000023` adds four nullable columns with no default, so it rewrites no row, and every earlier upload keeps NULL, which means "never inspected" for those columns. Its down file drops the four columns, which loses everything the inspection recorded. `000054` adds `uploaded_by_guest` with `DEFAULT false`, so existing rows count as staff or reporter uploads for the guest cap. Its down file drops the column. (src: backend/internal/database/migrations/000023_attachment_detection_and_quarantine.up.sql:7) (src: backend/internal/database/migrations/000054_attachment_uploaded_by_guest.up.sql:11)
- **Migrations that created or changed it**: `000001` creates it. `000023` adds `detected_mime`, `sha256`, `virus_name` and `content_mismatch`. `000054` adds `uploaded_by_guest`. `000079` adds `cc_id` and `cc_email` and the partial index on `cc_id`.
- **Queries**: `backend/queries/tickets.sql`: `CreateAttachment` (line 206, which writes `cc_id` and `cc_email` in the same statement), `CountGuestAttachments` (line 216), `GetAttachmentByID` (line 221), `ListAttachments` (line 224), `AnyAttachmentExists` (line 227), `ListQuarantinedTicketIDs` (line 230), `DeleteAttachment` (line 237). Store: `ticketstore.Store.CreateAttachment`, `Store.GetAttachmentByID`, `Store.ListAttachments`, `Store.CountGuestAttachments`, `Store.QuarantinedTicketIDs` and `Store.DeleteAttachment` in `backend/internal/database/ticketstore/ticketstore.go`.
- **Used by**: [[attachment-upload-and-storage]], [[attachment-download-only]], [[attachment-scanning]], [[attachment-reputation]], [[guest-access]], [[copy-recipients]] (the copy row `cc_id` names), [[data-tickets]] (the ticket it belongs to), [[data-audit]] (the upload's audit trail), [[pkg-attachment]], [[pkg-database-stores]].
- **Lifecycle**: The upload handler checks the ticket, reads and scans the file, writes the blob to disk, then inserts the row in a transaction (Flows in [[attachment-upload-and-storage]]). A requester's insert locks the ticket row and refuses it when the ticket is Closed. A guest's insert counts the guest uploads under the same lock and refuses an upload once the ticket already holds the cap. If the write of the file fails, the handler removes the partial file and answers `500 storage_error`. If the insert fails, it removes the blob (Rule 19) and answers `409 guest_attachment_limit` for a full guest cap, the closed or past-window error for a requester, or `500 db_error` for any other failure. The exception is an unknown COMMIT outcome: the row may have been saved and point at the blob, so the blob is kept and the answer is `500 outcome_unknown`. Nothing else in the application deletes a row. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) `ticket.Service.DeleteAttachment` exists, and no production code calls it. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/domain/ticket/service.go#Service.CreateGuestAttachment) (src: backend/internal/domain/ticket/service.go#Service.DeleteAttachment)

## attachment_reputation

One row is one reputation provider's verdict on one file hash. The verdict is a cache. The
row stays after every attachment with that hash is gone, because nothing refers to it.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `sha256` | `text` | no | none | primary key part; no foreign key; no hex CHECK | 000024 | The hash looked up. The same value as `attachments.sha256`. |
| `provider` | `text` | no | none | primary key part; CHECK in `virustotal`, `metadefender`, `polyswarm`, `circl` | 000024 | Which service gave the verdict. Stored so a later change of the setting does not relabel the row. |
| `state` | `text` | no | none | CHECK in `unseen`, `unscanned`, `clean`, `detected`, `known`, `unavailable` | 000024 | The verdict. `unavailable` is in the CHECK, but the application never writes it (Rules 15). |
| `detected` | `integer` | yes | none | none | 000024 | Engines that flagged the file. NULL unless the state is `clean` or `detected`. |
| `total` | `integer` | yes | none | none | 000024 | Engines that ran. NULL unless the state is `clean` or `detected`. |
| `known_feeds` | `text[]` | no | `'{}'` | none | 000024 | Names of the catalogues that list the file, for state `known`. Empty otherwise. |
| `threat_name` | `text` | yes | none | none | 000024 | The provider's name for what it found. NULL when nothing was detected or nothing was analysed. Attacker-influenced text. |
| `analysed_at` | `timestamptz` | yes | none | none | 000024 | When the provider last analysed the file. NULL when it never did, or gave no answer. |
| `fetched_at` | `timestamptz` | no | `now()` | none | 000024 | When this server fetched the verdict. The upsert sets it with `clock_timestamp()`. Both refresh rules read it. |

- **Primary key**: `attachment_reputation_pkey` on `(sha256, provider)`. A verdict belongs to one provider, so two providers hold two rows for one hash. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:118)
- **Indexes**: Only the primary key.
- **Foreign keys**: None, in either direction. The schema does not link `sha256` to `attachments.sha256`. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:18)
- **CHECK constraints**: `attachment_reputation_provider_check` (line 30) and `attachment_reputation_state_check` (line 56). Nothing else. The database does not check the form of `sha256`, and does not check that `detected` and `total` are non-negative or that `detected` is at most `total`.
- **Triggers**: None.
- **Data-repair migrations**: None. The table is created by `000024`, and its down file drops it, which loses every cached verdict.
- **Migrations that created or changed it**: `000024` creates it.
- **Queries**: `backend/queries/attachment_reputation.sql`: `GetAttachmentReputation` (line 1) and `UpsertAttachmentReputation` (line 10). The upsert writes `fetched_at = clock_timestamp()` on every write, including a write that changes nothing. Store: `reputationstore.Store.Get` and `Store.Put` in `backend/internal/database/reputationstore/reputationstore.go`. A miss returns `reputation.ErrNotCached`.
- **Used by**: [[attachment-reputation]], [[attachment-scanning]], [[pkg-reputation]], [[pkg-database-stores]], [[settings-keys]] (the provider and refresh settings).
- **Lifecycle**: A lookup that completes writes a row, or overwrites the row for that hash and provider. A lookup that fails writes nothing. No query deletes a row, so a verdict is kept until it is overwritten by a newer lookup for the same hash and provider.

## Rules

Rules 1 to 8 are enforced by the database. Rules 9 to 20 are enforced by the application only, or by the application with the database as a backstop that does not cover the whole rule.

1. Each attachment belongs to one ticket, and its row is deleted when the ticket is. (src: backend/internal/database/migrations/000001_init.up.sql:179)
2. An attachment has a name, a claimed type, a size and a blob path, and none of them may be NULL. (src: backend/internal/database/migrations/000001_init.up.sql:180)
3. `uploaded_by_guest` is never NULL, and it is false for every row that existed before 000054. (src: backend/internal/database/migrations/000054_attachment_uploaded_by_guest.up.sql:11)
4. A reputation verdict is one row per hash and provider, so one provider's verdict cannot overwrite another's for the same hash. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:118) (test: backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_AVerdictBelongsToOneProvider)
5. `provider` is one of the four provider names the database knows. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:30) (test: backend/internal/database/known_test.go#TestAttachmentReputation_StillRefusesAnUnknownProvider)
6. `state` is one of the six states. The database refuses an empty state, so a zero-valued verdict cannot be stored. The CHECK lists all six, `known` included (`unseen`, `unscanned`, `clean`, `detected`, `known`, `unavailable`). The refusal test's name says "NotOneOfTheFive", but its cases are the empty string and four invented values, and it does not test `known`; the test that stores all five Go constants is `TestAttachmentReputation_AcceptsAllFiveStates`, and `known` is covered by `TestAttachmentReputation_AcceptsTheKnownState`. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:56) (test: backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_RefusesAStateThatIsNotOneOfTheFive) (test: backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_AcceptsAllFiveStates) (test: backend/internal/database/known_test.go#TestAttachmentReputation_AcceptsTheKnownState)
7. `known_feeds` is never NULL, and it is empty for every verdict with no feeds. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:87) (test: backend/internal/database/known_test.go#TestReputationStore_AVerdictWithNoFeedsReadsBackWithNone)
8. `fetched_at` is never NULL and defaults to the time of the write. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:116)
9. The upload handler takes the SHA-256 of the bytes as uploaded, before any wrapping or recompression, and stores that value in `sha256`. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (test: backend/internal/server/handler_attachments_detection_test.go#TestUpload_HashAndTypeAreOfTheBytesAsUploaded)
10. `size_bytes` is the length of the blob that was written, not of the upload. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
11. A filename is at most 255 bytes, valid UTF-8, with no NUL, no control character and no text-direction control character. The database does not check any of this. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
12. `virus_name` is set only on a quarantined file. A file the scanner passed, and a file that was not scanned, have NULL there. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
13. `content_mismatch` is set only for an extension in the allowed-type map (`shippedExt`), and is NULL for the rest. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
14. A verdict's counts are stored only for states `clean` and `detected`. For every other state they are NULL, because a count of 0 of 0 would read as a finding. (src: backend/internal/database/reputationstore/reputationstore.go#hasCounts) (test: backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_NoNumbersMeansNullNotZero)
15. The application never writes `unavailable`. A failed or unreachable lookup is returned to the caller and not cached, so the next lookup asks again. (src: backend/internal/reputation/service.go#Service.lookup) (src: backend/internal/reputation/service.go#Service.doLookup)
16. A `detected` or `known` verdict never expires. Any other verdict expires after the refresh interval, when automatic re-checking is on (`RefreshAfter` above zero). A person may force a re-check of one hash at most once every seven days (`ManualRefreshFloor`), measured from `fetched_at`. (src: backend/internal/reputation/service.go#Service.stale) (src: backend/internal/reputation/service.go#final) (src: backend/internal/reputation/service.go#ManualRefreshFloor)
17. A requester's upload is refused when the ticket is Closed, and the check holds a row lock on the ticket for the insert. (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed) (src: backend/internal/domain/ticket/service.go#Service.CreateAttachment)
18. A guest's upload is refused once the ticket holds the guest cap of uploads, and the count and the insert run in one transaction under the ticket's row lock, so parallel uploads cannot pass the cap together. (src: backend/internal/domain/ticket/service.go#Service.CreateGuestAttachment) (test: backend/internal/database/guest_attachment_cap_race_test.go#TestCreateGuestAttachment_ParallelUploadsCannotOvershootTheCap)
19. No production code deletes an `attachments` row. The upload handler is the only code that removes a blob. (The storage probe, `CheckAttachmentDir`, removes its own temporary file, which is not a blob.) It does so in two cases: when the write of the file fails (it removes the partial file, before any row is inserted), and when the insert of that blob's row fails. In both cases no row points at the removed file. Cross-reference Rules 9 to 11 for what the handler stores. (src: backend/internal/domain/ticket/service.go#Service.DeleteAttachment) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/attachment_storage.go#CheckAttachmentDir)
20. An upload raises the `ticket.attachment_added` event as part of the transaction that writes its row, with the attachment's id as the payload. A copy recipient's upload writes `cc_id` in the same row. (src: backend/internal/domain/ticket/service.go#Service.addAttachment) (src: backend/internal/domain/notification/notification.go#EventTicketAttachmentAdded)

## Edge cases

1. A file the scanner identifies as infected is refused with 422 `infected` when the operator keeps the default `refuse`, and no row or blob is written. (test: backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_InfectedIsRefusedUnlessTheOperatorChoseQuarantine)
2. A file the operator chose to quarantine is stored as a ZIP under the name plus `.zip`, with `virus_name` set and `mime_type` `application/zip`. (test: backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_QuarantineStoresTheSampleWrappedAndSaysWhatItIs)
3. The scanner is unavailable and the policy is strict: the upload is refused with 503 `scanner_unavailable`. (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_IsRefusedWhenItCannotBeScanned)
4. The scanner is unavailable and the policy is permissive: the file is stored with `virus_name` NULL, which is the same value a scanned clean file has. (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_PermissiveAcceptsWhatItCannotScan) (src: backend/internal/server/handler_attachments.go#Server.scanUpload)

5. A file whose content contradicts its name is refused with 415 `invalid_file` under the default `refuse`, or wrapped as `suspicious-<crc32>.zip` with no password under `wrap`. (test: backend/internal/server/handler_attachments_mismatch_handling_test.go#TestUpload_AContentMismatchIsRefusedUnlessTheOperatorChoseWrap)
6. A download that a browser asks to render (`Sec-Fetch-Dest` of `image`, for example) is refused with 403 `not_downloadable`. A request with no `Sec-Fetch-Dest` header, or with `document` or `empty`, is served. (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
7. A download is answered as `application/octet-stream` with `Content-Disposition: attachment`, whatever `mime_type` says. (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender)
8. A guest's upload past the per-ticket cap is refused with 409 `guest_attachment_limit`. Staff uploads do not count toward it. (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_PerTicketCapRefusesTheNextOne) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_StaffAttachmentsDoNotCountTowardTheCap) (test: backend/internal/server/handler_guest_cc_upload_test.go#TestGuestUpload_CopyLinkSharesTheCap)
9. A requester uploads to a ticket that is Closed. The pre-check refuses it, and the locked check at insert refuses it again if the ticket closed while the file was being read. The blob is then removed. (test: backend/internal/domain/ticket/attachment_auth_test.go#TestCanUploadAttachment_ObeysTheLifecycle) (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
10. A download or a re-check names an attachment that is on another ticket. The answer is the same 404 as for an attachment that does not exist. (test: backend/internal/server/ticket_views_test.go#TestDownload_AttachmentOfAnotherTicketIsNotFoundVerbatim) (src: backend/internal/domain/ticket/service.go#Service.AttachmentOn)
11. A row from before 000023 has no `sha256`, so it gets no reputation link. (test: backend/internal/server/handler_attachments_reputation_test.go#TestAttachments_WithoutAHashCarryNoLookupLink) (src: backend/internal/server/handler_attachments.go#Server.addReputationURL)
12. A re-check of a row with no `sha256` is refused with 409 `no_verdict`. (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation)
    > [!question] No test pins this.

## Blob storage

The blob is a file, not a row. It is written under the attachment directory, `ATTACHMENT_DIR`,
which the config package reads into `Config.AttachmentDir` with the default
`/data/attachments` (src: backend/internal/config/config.go#Config.AttachmentDir). Each
blob is at `<dir>/tickets/<ticket id>/<attachment id><extension>`. The upload creates the
ticket directory with mode `0700` and the file with mode `0600` (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment). The extension is `.zip` for a wrapped file,
`.jpg` or `.png` for a recompressed image (the encoder's choice), and otherwise the uploaded extension in lower case (`strings.ToLower(filepath.Ext(...))`). `storage_path` in the row is the full path that was written.

The content type of a download is not in the database. The download handler sets
`Content-Type: application/octet-stream` and `Content-Disposition: attachment` on every
response, and sets `Vary: Sec-Fetch-Dest` and `Cache-Control: private, no-cache`. A request
whose `Sec-Fetch-Dest` says it will be rendered is refused. The check is an allow list: a request with no `Sec-Fetch-Dest` header, or with `document` or `empty`, is served; any other value is refused with 403 `not_downloadable` (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment). The stored `mime_type` is a record of the stored blob's
type, shown in the attachment list. It does not decide how the download is
served. ADR [[adr-0004-attachments-download-only]] records the decision.

No cascade removes a blob. Deleting a ticket's rows would leave its files on disk. No
production path deletes a ticket, and no production path deletes an attachment row (Rule 19).

## Events and audit

- An upload raises `ticket.attachment_added` with `attachment_id` in the payload, in the same transaction as the row. No email is sent for it: the event carries no recipient, no guest link and no staff user, and is not one of the kinds that mail staff, so the email channel's `Carries` answers false. (src: backend/internal/domain/ticket/service.go#Service.addAttachment) (src: backend/internal/domain/notification/channels.go#Carries) (src: backend/internal/domain/notification/channels.go#Event.MailsStaff)
- The upload writes no `audit_log` entry. For a quarantined or refused infected upload, and for an upload refused because the scanner could not scan it, `scanUpload` writes a structured log line with the filename and the ticket; for the scanner-unavailable case it also logs the reason. (src: backend/internal/server/handler_attachments.go#Server.scanUpload)

## Security notes

- A `virus_name` that is NULL is not a clean verdict. It is the absence of a detection, and it is also what a file gets when the scanner was off or permissive. Anyone reading the table must read the scan policy too. (src: backend/internal/server/handler_attachments.go#Server.scanUpload)
- A `sha256` is a fact about the upload, not a verdict. The reputation verdict is in `attachment_reputation`, and that table holds the provider's answer per provider.
- A `storage_path` is never sent to a client (`Attachment.StoragePath` is tagged `json:"-"`). (src: backend/internal/domain/ticket/ticket.go#Attachment.StoragePath)
- The blob content type and the download headers are the defence against stored XSS on the help desk origin. The database does not hold them, so a change to the download handler is the only place they can change. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)

## Tests that pin it

- `backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_AVerdictBelongsToOneProvider`: one row per provider and hash.
- `backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_NoNumbersMeansNullNotZero`: the counts stay NULL for states without counts.
- `backend/internal/database/known_test.go#TestAttachmentReputation_AcceptsTheKnownState`: the `known` state is accepted.
- `backend/internal/database/reputationstore_fetchedat_test.go#TestReputationStore_AnUnchangedVerdictStillMovesTheFetchTime`: a re-check that returns the same answer still moves `fetched_at`.
- `backend/internal/database/guest_attachment_cap_race_test.go#TestCreateGuestAttachment_ParallelUploadsCannotOvershootTheCap`: the guest cap under concurrency.
- `backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender`: the download headers.
- `backend/internal/server/handler_attachments_cc_test.go#TestUploadAttachment_CopyUploadsAsTheCopy`: a copy's account upload names the copy row (`cc_id`), its address (`cc_email`), and is not a guest's upload.
- `backend/internal/server/handler_guest_cc_upload_test.go#TestGuestUpload_CopyLinkSharesTheCap`: a copy's link upload takes the ticket's guest slot.
- `backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered`: the `Sec-Fetch-Dest` refusal.
- `backend/internal/server/handler_attachments_detection_test.go#TestUpload_HashAndTypeAreOfTheBytesAsUploaded`: the hash is of the bytes as uploaded.
- `backend/internal/domain/attachment/quarantine_test.go#TestQuarantine_WrapsTheSampleSoItCanBeRecoveredExactly`: the quarantine wrapper.
- `backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_UnwritableRefusesStaffUploadsAndTellsAdmins`: the storage probe.

## Rebuild checklist

- [x] Both tables are H2s (`attachments`, `attachment_reputation`)
- [x] Every column: type, null, default, constraints, introducing migration
- [x] Every index, foreign key (with ON DELETE), CHECK and trigger listed
- [x] Data-repair migrations explained (none here; 000023 and 000054 down behaviour stated)
- [x] Query files and store packages named
- [x] Chapters that use each table linked
- [x] Diagram matches the foreign keys
- [x] Blob location, content type and download headers stated
- [x] C5 rules and edge cases numbered and cited
- [x] C8 tests named; C9 related ADR linked; C10 open questions written as callouts

## Open questions

Three points are open for the owner. None is a DESIGN-versus-code disagreement, so none is raised as a callout here. The facts:

- No column records whether a scan ran. A file that was scanned and passed, and a file that was not scanned (policy off or permissive), both have `virus_name` NULL (Rule 12, Edge case 4).
- `attachments.sha256` and `attachment_reputation.sha256` have no hex CHECK. The schema has none on either column (see [[schema-conventions]]).
- `ticket.Service.DeleteAttachment` has no production caller (Rule 19).

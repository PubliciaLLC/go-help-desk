---
title: Attachment tables
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000023_attachment_detection_and_quarantine.up.sql
  - backend/internal/database/migrations/000024_attachment_reputation.up.sql
  - backend/internal/database/migrations/000054_attachment_uploaded_by_guest.up.sql
  - backend/internal/database/migrations/000079_ticket_ccs.up.sql
  - backend/queries/tickets.sql
  - backend/queries/attachment_reputation.sql
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/internal/database/reputationstore/reputationstore.go
  - backend/internal/domain/attachment/detect.go
  - backend/internal/domain/attachment/hash.go
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/ticket.go
  - backend/internal/server/handler_attachments.go
  - backend/internal/server/reputation.go
  - backend/internal/reputation/service.go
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
[[attachment-reputation]]. Copy recipients, whose uploads fill `cc_id` and `cc_email`, are
described in [[copy-recipients]]. Every column was read from the migrations in order, from
all 88 up files (000001 to 000090, 000048 and 000086 absent) at the pinned sha.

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
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 | Identifier. The upload sets it to the name the blob is stored under, so the default does not apply. |
| `ticket_id` | `uuid` | no | none | foreign key to `tickets(id)`, ON DELETE CASCADE | 000001 | The ticket the file is on. |
| `filename` | `text` | no | none | none | 000001 | The uploaded name. For a quarantined file it is the uploaded name plus `.zip`. For a mismatched file that was wrapped it is `suspicious-<crc32>.zip`, where `<crc32>` is the CRC-32 (IEEE) of the uploaded bytes as eight lower-case hex digits (`suspicious-%08x.zip`). |
| `mime_type` | `text` | no | none | none | 000001 | The type of the blob as stored, for display. It is the shipped map's type for the claimed extension (the extension the upload was named with, not the stored one) when the map has one; otherwise the type the content detector sniffed (`application/octet-stream` when that cannot place the bytes); `application/zip` for a wrapped file; `image/jpeg` or `image/png` after recompression. It is not the type the download sends (Blob storage). (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `size_bytes` | `bigint` | no | none | none | 000001 | Size of the stored blob in bytes, after any recompression or wrapping. It is not the size of the upload. |
| `storage_path` | `text` | no | none | none | 000001 | The path the blob was written to, under the attachment directory. Never sent to clients (`Attachment.StoragePath` is tagged `json:"-"`). |
| `created_at` | `timestamptz` | no | `now()` | none | 000001 | Time of the upload. The upload sets it from the Go clock, so the default does not apply. |
| `detected_mime` | `text` | yes | none | none | 000023 | The type the uploaded bytes sniff as, whatever the name says. Every upload since 000023 sets it. NULL for a file uploaded before 000023. |
| `sha256` | `text` | yes | none | none (no hex CHECK) | 000023 | SHA-256 of the uploaded bytes as 64 lower-case hex digits (`hex.EncodeToString`), taken before recompression or wrapping. Every upload since 000023 sets it. NULL for a file uploaded before 000023, and such a file gets no reputation link, no lookup and no re-check. (src: backend/internal/domain/attachment/hash.go#SHA256) |
| `virus_name` | `text` | yes | none | none | 000023 | The scanner's name for the detection. Set only on a quarantined file. NULL does not mean scanned, and does not mean clean (Rule 12). |
| `content_mismatch` | `boolean` | yes | none | none | 000023 | Whether the content contradicted the name. Set only for an extension in the server's shipped type map (`shippedExt`). NULL means not judged or not recorded. |
| `uploaded_by_guest` | `boolean` | no | `false` | none | 000054 | True for a file a guest attached through their link, and for a file a copy recipient attached through a copy's link (the actor there has no account, so no `UserID`). The guest per-ticket cap counts these and nothing else. Only `CountGuestAttachments` reads it: the store does not load it into `Attachment`, and no response carries it. (src: backend/internal/domain/ticket/service.go#Service.CopyUploadActor) (src: backend/queries/tickets.sql:227) |
| `cc_id` | `uuid` | yes | none | foreign key to `ticket_ccs(id)`, ON DELETE SET NULL | 000079 | The copy row the file came through. It is set for an upload by a copy recipient, signed in or through a copy's link. NULL for every other upload, and cleared when the copy row is deleted. (src: backend/queries/tickets.sql:217) (src: backend/internal/domain/ticket/service.go#Service.addAttachment) |
| `cc_email` | `text` | yes | none | none | 000079 | The copy row's address at the time of the upload, read from `ticket_ccs.email` in the same INSERT. It is NULL when `cc_id` was NULL at the insert. Deleting the copy row clears `cc_id` and leaves `cc_email` in place. The store reads it into `Attachment.CCEmail`, which is tagged `json:"-"`, so no attachment response carries it. (src: backend/queries/tickets.sql:217) (src: backend/internal/domain/ticket/ticket.go#Attachment.CCEmail) |

- **Primary key**: `attachments_pkey` on `id`.
- **Indexes**: `attachments_ticket_idx`, btree on `ticket_id` (000001). It serves the list of a ticket's files and the quarantine marker query. `attachments_cc_id`, a btree on `cc_id` with `WHERE cc_id IS NOT NULL` (000079), a partial index. `attachments_pkey` (the primary key) is the only other index. No index on `sha256`, `virus_name` or `uploaded_by_guest`. (src: backend/internal/database/migrations/000001_init.up.sql:187) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:57)
- **Foreign keys**: two. `attachments_ticket_id_fkey`: `ticket_id` to `tickets(id)`, ON DELETE CASCADE (000001). `attachments_cc_id_fkey`: `cc_id` to `ticket_ccs(id)`, ON DELETE SET NULL (000079). Nothing refers to `attachments`. The reputation cache is linked by value, not by key. (src: backend/internal/database/migrations/000001_init.up.sql:179) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:52)
- **CHECK constraints**: None on this table (the schema has no `attachments_*_check` constraint). The database does not check the length of `filename`, the sign of `size_bytes`, the form of `sha256` or the form of `storage_path`. The application checks the filename and computes the other three (Rules 9 to 11).
- **Triggers**: None.
- **Data-repair migrations**: None. `000023` adds four nullable columns with no default, so it rewrites no row, and every earlier upload keeps NULL, which means "never inspected" for those columns. Its down file drops the four columns, which loses everything the inspection recorded. `000054` adds `uploaded_by_guest` with `DEFAULT false`, so existing rows count as staff or reporter uploads for the guest cap. Its down file drops the column. `000079` adds `cc_id` and `cc_email` as nullable columns with no default, so it rewrites no row. Its down file drops the partial index and both columns, so a copy's upload keeps its row and loses which copy sent it and that copy's address. (src: backend/internal/database/migrations/000023_attachment_detection_and_quarantine.up.sql:7) (src: backend/internal/database/migrations/000054_attachment_uploaded_by_guest.up.sql:11) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:52)
- **Migrations that created or changed it**: `000001` creates it. `000023` adds `detected_mime`, `sha256`, `virus_name` and `content_mismatch`. `000054` adds `uploaded_by_guest`. `000079` adds `cc_id` and `cc_email` and the partial index on `cc_id`.
- **Queries**: `backend/queries/tickets.sql`: `CreateAttachment` (line 217, which writes `cc_id` and `cc_email` in the same statement), `CountGuestAttachments` (line 227), `GetAttachmentByID` (line 232), `ListAttachments` (line 235, oldest first by `created_at`), `AnyAttachmentExists` (line 238), `ListQuarantinedTicketIDs` (line 241), `DeleteAttachment` (line 248). Store: `ticketstore.Store.CreateAttachment`, `Store.GetAttachmentByID`, `Store.ListAttachments`, `Store.CountGuestAttachments`, `Store.QuarantinedTicketIDs`, `Store.AnyAttachmentExists` and `Store.DeleteAttachment` in `backend/internal/database/ticketstore/ticketstore.go`. `AnyAttachmentExists` feeds the scan-status warning: with no saved scan policy and no scanner address, the settings handler reads it to say whether files were already accepted unscanned (a read fault counts as "none"). (src: backend/internal/server/handler_admin_settings.go#Server.scanStatus)
- **Used by**: [[attachment-upload-and-storage]], [[attachment-download-only]], [[attachment-scanning]], [[attachment-reputation]], [[guest-access]], [[copy-recipients]] (the copy row `cc_id` names), [[data-tickets]] (the ticket it belongs to), [[data-audit]] (no upload writes an audit entry; see Events and audit), [[pkg-attachment]], [[pkg-database-stores]].
- **Lifecycle**: The upload handler checks the ticket, reads and scans the file, writes the blob to disk, then inserts the row in a transaction (Flows in [[attachment-upload-and-storage]]). A requester-side insert (the reporter, a guest, or a copy) locks the ticket row and refuses it when the ticket is Closed, or Resolved past its reopen window (Rule 17). A guest's insert, which includes a copy's link, also counts the guest uploads under the same lock and refuses an upload once the ticket already holds the cap (Rule 18). If creating the ticket's folder fails, the handler answers `500 storage_error`. If the write of the file fails, it removes the partial file and answers `500 storage_error`. If the insert fails, it removes the blob (Rule 19) and answers as follows. A full guest cap gets `409 guest_attachment_limit`. A Closed ticket gets `409 ticket_closed` for a signed-in caller and the generic `404 not_found` for a guest link. A ticket past its window gets `409 reopen_window_closed`. Any other failure gets `500 db_error`. The exception is an unknown COMMIT outcome (`ticket.ErrCommitUnknown`): the row may have been saved and point at the blob, so the handler keeps the blob and answers `500 outcome_unknown`. Nothing else in the application deletes a row. `ticket.Service.DeleteAttachment` exists, and no production code calls it. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/domain/ticket/service.go#Service.CreateGuestAttachment) (src: backend/internal/server/handler_guest.go#guestWriteError) (src: backend/internal/domain/ticket/service.go#Service.DeleteAttachment)

## attachment_reputation

One row is one reputation provider's verdict on one file hash. The verdict is a cache. The
row stays after every attachment with that hash is gone, because nothing refers to it.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `sha256` | `text` | no | none | primary key part; no foreign key; no hex CHECK | 000024 | The hash looked up. The same value as `attachments.sha256`. |
| `provider` | `text` | no | none | primary key part; CHECK in `virustotal`, `metadefender`, `polyswarm`, `circl` | 000024 | Which service gave the verdict. Stored so a later change of the setting does not relabel the row. |
| `state` | `text` | no | none | CHECK in `unseen`, `unscanned`, `clean`, `detected`, `known`, `unavailable` | 000024 | The verdict. `unavailable` is in the CHECK, but the application never writes it (Rule 15). |
| `detected` | `integer` | yes | none | none | 000024 | Engines that flagged the file. NULL unless the state is `clean` or `detected` (Rule 14). |
| `total` | `integer` | yes | none | none | 000024 | Engines that ran. NULL unless the state is `clean` or `detected` (Rule 14). |
| `known_feeds` | `text[]` | no | `'{}'` | none | 000024 | Names of the catalogues that list the file, for state `known`. Empty otherwise. |
| `threat_name` | `text` | yes | none | none | 000024 | The provider's name for what it found. The store writes NULL for an empty name, so it is NULL when nothing was detected or nothing was analysed. Attacker-influenced text. |
| `analysed_at` | `timestamptz` | yes | none | none | 000024 | When the provider last analysed the file. NULL when it never did, or gave no answer. |
| `fetched_at` | `timestamptz` | no | `now()` | none | 000024 | When this server fetched the verdict. The upsert sets it with `clock_timestamp()`. Both refresh rules read it. |

- **Primary key**: `attachment_reputation_pkey` on `(sha256, provider)`. A verdict belongs to one provider, so two providers hold two rows for one hash. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:118)
- **Indexes**: Only the primary key.
- **Foreign keys**: None, in either direction. The schema does not link `sha256` to `attachments.sha256`. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:18)
- **CHECK constraints**: `attachment_reputation_provider_check` (line 30) and `attachment_reputation_state_check` (line 56). Nothing else. The database does not check the form of `sha256`, and does not check that `detected` and `total` are non-negative or that `detected` is at most `total`. The store clamps each count it writes to the range 0 to 2,147,483,647. (src: backend/internal/database/reputationstore/reputationstore.go#count)
- **Triggers**: None.
- **Data-repair migrations**: None. The table is created by `000024`, and its down file drops it, which loses every cached verdict.
- **Migrations that created or changed it**: `000024` creates it.
- **Queries**: `backend/queries/attachment_reputation.sql`: `GetAttachmentReputation` (line 1) and `UpsertAttachmentReputation` (line 10). The upsert writes `fetched_at = clock_timestamp()` on every write, including a write that changes nothing, and writes `'{}'` when no feeds are passed. Store: `reputationstore.Store.Get` and `Store.Put` in `backend/internal/database/reputationstore/reputationstore.go`. A miss returns `reputation.ErrNotCached`.
- **Used by**: [[attachment-reputation]], [[attachment-scanning]], [[pkg-reputation]], [[pkg-database-stores]], [[settings-keys]] (the provider and refresh settings).
- **Lifecycle**: Two paths write a row, and both run in the REST server only. The first is the lazy lookup: when a staff or administrator viewer lists a ticket's attachments (`GET /api/v1/tickets/{id}/attachments`), each file that has a hash and is quarantined (`virus_name` set) is looked up with each enabled provider that has the key it needs, when that provider's cached verdict is missing or stale and its budget allows a call. The second is the re-check route (`POST /api/v1/tickets/{id}/attachments/{attachId}/reputation`, staff and administrators, session only), which re-asks only where a row already exists. So every row is for the hash of a file that was quarantined when it was first looked up. A lookup that completes writes a row, or overwrites the row for that hash and provider. A lookup that fails writes nothing. The MCP `list_attachments` tool reads no verdict and writes none. No query deletes a row, so a verdict is kept until a newer lookup for the same hash and provider overwrites it. (src: backend/internal/server/reputation.go#Server.addReputation) (src: backend/internal/server/handler_attachments.go#Server.handleListAttachments) (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) (src: backend/internal/reputation/service.go#Service.Refresh)

## Rules

Rules 1 to 8 are enforced by the database. Rules 9 to 20 are enforced by the application only, or by the application with the database as a backstop that does not cover the whole rule.

1. Each attachment belongs to one ticket, and its row is deleted when the ticket is. (src: backend/internal/database/migrations/000001_init.up.sql:179)
2. An attachment has a name, a claimed type, a size and a blob path, and none of them may be NULL. (src: backend/internal/database/migrations/000001_init.up.sql:180)
3. `uploaded_by_guest` is never NULL, and it is false for every row that existed before 000054. (src: backend/internal/database/migrations/000054_attachment_uploaded_by_guest.up.sql:11)
4. A reputation verdict is one row per hash and provider, so one provider's verdict cannot overwrite another's for the same hash. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:118) (test: backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_AVerdictBelongsToOneProvider)
5. `provider` is one of the four provider names the database knows. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:30) (test: backend/internal/database/known_test.go#TestAttachmentReputation_StillRefusesAnUnknownProvider)
6. `state` is one of the six states. The database refuses an empty state, so a zero-valued verdict cannot be stored. The CHECK lists all six, `known` included (`unseen`, `unscanned`, `clean`, `detected`, `known`, `unavailable`). The refusal test's name says "NotOneOfTheFive", but its cases are the empty string and four invented values, and it does not test `known`. `TestAttachmentReputation_AcceptsAllFiveStates` stores five of the six states, every state but `known`, and `known` is covered by `TestAttachmentReputation_AcceptsTheKnownState`. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:56) (test: backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_RefusesAStateThatIsNotOneOfTheFive) (test: backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_AcceptsAllFiveStates) (test: backend/internal/database/known_test.go#TestAttachmentReputation_AcceptsTheKnownState)
7. `known_feeds` is never NULL, and it is empty for every verdict with no feeds. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:87) (test: backend/internal/database/known_test.go#TestReputationStore_AVerdictWithNoFeedsReadsBackWithNone)
8. `fetched_at` is never NULL and defaults to the time of the write. (src: backend/internal/database/migrations/000024_attachment_reputation.up.sql:116)
9. The upload handler takes the SHA-256 of the bytes as uploaded, before any wrapping or recompression, and stores that value in `sha256`. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (test: backend/internal/server/handler_attachments_detection_test.go#TestUpload_HashAndTypeAreOfTheBytesAsUploaded)
10. `size_bytes` is the length of the blob that was written, not of the upload. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
11. A filename is at most 255 bytes (`maxFilenameBytes`), valid UTF-8, with no NUL, no C0 or C1 control character, no DEL and no text-direction control character or zero-width space (U+200B, U+200E, U+200F, U+061C, U+202A to U+202E, U+2066 to U+2069). After it has parsed the multipart form and checked the part's declared size, the handler refuses any other name with `400 invalid_filename`. This happens before the extension check (`415 unsupported_type`), before it reads the file's bytes and before the scan. The database does not check any of this. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_attachments.go#deceptiveRune)
12. `virus_name` is set only on a quarantined file. A file the scanner passed, and a file that was not scanned, have NULL there. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
13. `content_mismatch` is set only for an extension in the shipped type map (`shippedExt`), and is NULL for the rest. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
14. A verdict's counts are stored only for states `clean` and `detected`. For every other state the store writes NULL, because a count of 0 of 0 would read as a finding. (src: backend/internal/database/reputationstore/reputationstore.go#hasCounts) (test: backend/internal/database/reputationstore_test.go#TestReputationStore_WritesNoNumbersAsNull) (test: backend/internal/database/reputationstore_test.go#TestReputationStore_KeepsTheCountsOnACleanVerdict) (test: backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_NoNumbersMeansNullNotZero)
15. The application never writes `unavailable`. A failed or unreachable lookup, and a provider answer of `unavailable`, are returned to the caller and not cached, so the next lookup asks again. (src: backend/internal/reputation/service.go#Service.lookup) (src: backend/internal/reputation/service.go#Service.doLookup)
16. A `detected` or `known` verdict never expires, and a person's re-check does not refresh it (`reputation.ErrDetectionIsFinal`). The answer is `409 detection_is_final` only when every provider asked (every enabled one, or the one named by `?provider=`) has a final verdict. When other providers are asked too, the answer comes from them: `200` when one of them was refreshed, otherwise `429 checked_recently` when one was checked less than seven days ago, and otherwise `503 reputation_unavailable` (also when the others have no verdict yet: `409 no_verdict` is sent only when no provider asked has one). (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_ADetectionIsNotReChecked) (test: backend/internal/server/handler_attachments_recheck_known_test.go#TestRecheckReputation_AKnownVerdictIsNotReChecked) Any other verdict expires after the refresh interval, when automatic re-checking is on (`RefreshAfter` above zero). A person may force a re-check of one hash with one provider at most once every seven days (`ManualRefreshFloor`), measured from that row's `fetched_at`. (src: backend/internal/reputation/service.go#Service.stale) (src: backend/internal/reputation/service.go#final) (src: backend/internal/reputation/service.go#ManualRefreshFloor) (src: backend/internal/reputation/service.go#Service.Refresh)
17. A requester-side upload (the reporter, a guest, or a copy recipient) is refused at the insert when the ticket is Closed, or Resolved past its reopen window. The check runs on the ticket row locked for the insert. Staff and administrators take no lock and are not asked. (src: backend/internal/domain/ticket/service.go#Service.refuseRequesterOnClosed) (src: backend/internal/domain/ticket/service.go#Service.CreateAttachment) (test: backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_AnAttachmentRacingTheCloseIsRefused) (test: backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_ResolvedPastWindowRefused_Attachment) (test: backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_ResolvedPastWindowRefused_GuestAttachment) (test: backend/internal/domain/ticket/attachment_locked_test.go#TestLockedInsert_CopyUploadIsLockedAndChecked) (test: backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_StaffReplyAndAttachmentOnAClosedTicketStand)
18. A guest's upload, through the guest's own link or a copy's link, is refused once the ticket holds the guest cap of uploads (`guest_attachment_max_per_ticket`, 1 to 50, default 5). The count and the insert run in one transaction under the ticket's row lock, so parallel uploads cannot pass the cap together. (src: backend/internal/domain/ticket/service.go#Service.CreateGuestAttachment) (src: backend/internal/domain/admin/settings.go#KeyGuestAttachmentMaxPerTicket) (test: backend/internal/database/guest_attachment_cap_race_test.go#TestCreateGuestAttachment_ParallelUploadsCannotOvershootTheCap)
19. No production code deletes an `attachments` row. The upload handler is the only code that removes a blob. (The storage probe, `CheckAttachmentDir`, removes its own temporary file, which is not a blob.) It does so in two cases: when the write of the file fails (it removes the partial file, before any row is inserted), and when the insert of that blob's row fails with any error other than an unknown COMMIT outcome. In both cases no row points at the removed file. Cross-reference Rules 9 to 11 for what the handler stores. (src: backend/internal/domain/ticket/service.go#Service.DeleteAttachment) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/attachment_storage.go#CheckAttachmentDir)
20. An upload raises the `ticket.attachment_added` event as part of the transaction that writes its row, with the attachment's id as the payload. A copy recipient's upload writes `cc_id` in the same row. (src: backend/internal/domain/ticket/service.go#Service.addAttachment) (src: backend/internal/domain/notification/notification.go#EventTicketAttachmentAdded) (test: backend/internal/domain/ticket/g4_events_test.go#TestCreateAttachment_AnnouncesAttachmentAdded)

## Edge cases

1. A file the scanner identifies as infected is refused with 422 `infected` when the operator keeps the default `refuse`, and no row or blob is written. (test: backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_InfectedIsRefusedUnlessTheOperatorChoseQuarantine)
2. A file the operator chose to quarantine is stored as a ZIP under the uploaded name plus `.zip`, with `virus_name` set and `sha256` the hash of the uploaded bytes, not of the archive. (test: backend/internal/server/handler_attachments_quarantine_test.go#TestUpload_QuarantineStoresTheSampleWrappedAndSaysWhatItIs)
3. The quarantined row's `mime_type` is `application/zip`. (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
    > [!question] No test pins this.
4. The scanner is unavailable and the scan policy is `required`: the upload is refused with 503 `scanner_unavailable` and `Retry-After: 60` (the test checks that the header is present, not its value). (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_IsRefusedWhenItCannotBeScanned) (src: backend/internal/server/handler_attachments.go#Server.scanUpload)
5. The scanner is unavailable and the scan policy is `permissive`: the upload is accepted with 201. (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_PermissiveAcceptsWhatItCannotScan)
6. The row of a file accepted unscanned under `permissive` has `virus_name` NULL, which is the same value a scanned clean file has. (src: backend/internal/server/handler_attachments.go#Server.scanUpload)
    > [!question] No test pins this.
7. A file whose claimed extension is a shipped, non-text one and whose content is a type this instance does not accept is refused with 415 `invalid_file` under the default `refuse`, or wrapped as `suspicious-<crc32>.zip` with no password under `wrap`. A mismatch outside that arm (a claimed text extension, an extension that is not shipped, or detected content of an accepted type) is stored under its own name. Its `content_mismatch` is true for a shipped extension and NULL otherwise. (test: backend/internal/server/handler_attachments_mismatch_handling_test.go#TestUpload_AContentMismatchIsRefusedUnlessTheOperatorChoseWrap) (test: backend/internal/server/handler_attachments_mismatch_handling_test.go#TestUpload_AMismatchOfAnAllowedTypeIsStoredUnderEitherSetting) (test: backend/internal/server/handler_attachments_textnames_test.go#TestUpload_AClaimedTextExtensionIsNeverRefusedOrWrapped)
    > [!question] The comment on `detected_mime` in `000023_attachment_detection_and_quarantine.up.sql` says: "What the content sniffs as, independent of what the filename claimed. Compared against the claimed extension to flag a mismatch; the mismatch is shown and never blocks, because legitimate ones exist (a .log holding a captured HTML response is an ordinary help desk attachment). Note what this control is for, so it is not deleted as redundant: downloads are served as application/octet-stream with an attachment disposition and nothing renders, so a mismatch is not an XSS risk to us. It is a deception risk for the person about to open the file." The code refuses a mismatch in the arm above: unless `attachment_mismatch_handling` is `wrap`, `storeUploadedAttachment` answers `Error(w, http.StatusUnsupportedMediaType, "invalid_file", "file content does not match the expected type")` and stores nothing.
8. A download that a browser asks to render (`Sec-Fetch-Dest` of `image`, for example) is refused with 403 `not_downloadable`. A request with no `Sec-Fetch-Dest` header, or with `document` or `empty`, is served. (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
9. A download is answered as `application/octet-stream` with `Content-Disposition: attachment`, whatever `mime_type` says. (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender)
10. A download request for several byte ranges at once is answered by `http.ServeContent` with `Content-Type: multipart/byteranges`, not `application/octet-stream`. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)
    > [!question] No test pins this.
11. A guest's upload past the per-ticket cap is refused with 409 `guest_attachment_limit`. Staff uploads do not count toward it, and a copy's link upload does. (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_PerTicketCapRefusesTheNextOne) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_StaffAttachmentsDoNotCountTowardTheCap) (test: backend/internal/server/handler_guest_cc_upload_test.go#TestGuestUpload_CopyLinkSharesTheCap)
12. A requester uploads to a ticket that is Closed. The pre-check refuses it, and the locked check at insert refuses it again if the ticket closed while the file was being read. The handler then removes the blob. (test: backend/internal/domain/ticket/attachment_auth_test.go#TestCanUploadAttachment_ObeysTheLifecycle) (test: backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_AnAttachmentRacingTheCloseIsRefused) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
13. A download or a re-check names an attachment that is on another ticket. The answer is the same 404 as for an attachment that does not exist. (test: backend/internal/server/ticket_views_test.go#TestDownload_AttachmentOfAnotherTicketIsNotFoundVerbatim) (src: backend/internal/domain/ticket/service.go#Service.AttachmentOn)
14. A row from before 000023 has no `sha256`, so it gets no reputation link. (test: backend/internal/server/handler_attachments_reputation_test.go#TestAttachments_WithoutAHashCarryNoLookupLink) (src: backend/internal/server/handler_attachments.go#Server.addReputationURL)
15. A re-check of a row with no `sha256` is refused with 409 `no_verdict`. (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation)
    > [!question] No test pins this.
16. A re-check of a hashed file that no provider has a row for is also refused with 409 `no_verdict`, and asks no provider. (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_AFileWithNoVerdictIsNotAWayToLookOneUp)
17. An upload whose saved scanner address cannot be read, or whose saved scan policy cannot be read, is refused with 500 `internal_error` and stores nothing. A failed read of the policy is an error, never the derived default: with no address the derived default is `off`, and a saved `required` would otherwise store the file unscanned. The failure is logged with the settings key. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanPolicy) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScannerAddressIs500NotUnscanned) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScanPolicyIs500NotUnscanned)
18. A successful re-check answers 200 with the attachment as the list shows it for that viewer (the row is shaped by `ticket.AttachmentFor`, as the upload's 201 and the list are), so the row the page swaps in carries the same keys as the list. (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) (src: backend/internal/domain/ticket/requester_view.go#AttachmentFor) (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_AnswersWithTheListsShape)

## Blob storage

The blob is a file, not a row. It is written under the attachment directory, `ATTACHMENT_DIR`,
which the config package reads into `Config.AttachmentDir` with the default
`/data/attachments` (src: backend/internal/config/config.go#Config.AttachmentDir). Each
blob is at `<dir>/tickets/<ticket id>/<attachment id><extension>`. The upload creates the
ticket directory with mode `0700` and the file with mode `0600` (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment). The extension is `.zip` for a wrapped file,
`.jpg` or `.png` for a recompressed image (the encoder's choice), and otherwise the uploaded extension in lower case (`strings.ToLower(filepath.Ext(...))`). `storage_path` in the row is the full path that was written.

The content type of a download is not in the database. The download handler sets
`Content-Type: application/octet-stream` and `Content-Disposition: attachment`, and sets
`Vary: Sec-Fetch-Dest` and `Cache-Control: private, no-cache`. The one exception to the
content type is a request for several ranges, which `http.ServeContent` answers as
`multipart/byteranges` (Edge case 10). A request whose `Sec-Fetch-Dest` says it will be
rendered is refused. The check is an allow list: a request with no `Sec-Fetch-Dest` header, or with `document` or `empty`, is served; any other value is refused with 403 `not_downloadable` (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment). A row whose file is missing is answered `404 not_found` ("file not found on disk") and logged; any other failure to open the file is a 500. The stored `mime_type` is a record of the stored blob's
type, shown in the attachment list. It does not decide how the download is
served. ADR [[adr-0004-attachments-download-only]] records the decision.

No cascade removes a blob. Deleting a ticket's rows would leave its files on disk. No
production path deletes a ticket, and no production path deletes an attachment row (Rule 19).

## Events and audit

- An upload raises `ticket.attachment_added` with `attachment_id` in the payload, in the same transaction as the row. It is one of the webhook events (`WebhookEvents`), so a hook subscribed to it, or to every event, is sent it. No email is sent for it: the event carries no recipient, no guest link, no staff user and no copy recipients, and is not one of the kinds that mail staff, so the email channel's `Carries` answers false. (src: backend/internal/domain/ticket/service.go#Service.addAttachment) (src: backend/internal/domain/notification/channels.go#WebhookEvents) (src: backend/internal/domain/notification/channels.go#Carries) (src: backend/internal/domain/notification/channels.go#Event.MailsStaff) (test: backend/internal/domain/ticket/g4_events_test.go#TestCreateAttachment_AnnouncesAttachmentAdded)
- The upload writes no `audit_log` entry. For a quarantined or refused infected upload, and for an upload refused because the scanner could not scan it, `scanUpload` writes a structured log line with the filename and the ticket. For a quarantined or refused infected upload the line also names the virus. For the scanner-unavailable case, and for a file accepted unscanned under `permissive`, it also logs the reason. (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (test: backend/internal/domain/ticket/g4_events_test.go#TestCreateAttachment_AnnouncesAttachmentAdded)

## Security notes

- A `virus_name` that is NULL is not a clean verdict. It is the absence of a detection, and it is also what a file gets when the scanner was off or permissive. Anyone reading the table must read the scan policy too. (src: backend/internal/server/handler_attachments.go#Server.scanUpload)
- A `sha256` is a fact about the upload, not a verdict. The reputation verdict is in `attachment_reputation`, and that table holds the provider's answer per provider.
- A `storage_path` is never sent to a client (`Attachment.StoragePath` is tagged `json:"-"`). (src: backend/internal/domain/ticket/ticket.go#Attachment.StoragePath)
- `cc_email` is personal data: the address of a copy recipient who attached a file. It is kept as long as the ticket, and removing the copy row does not clear it. (spec: DESIGN.md, section "Ticket CC recipients") (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:52)
- The blob content type and the download headers are the defence against stored XSS on the help desk origin. The database does not hold them, so a change to the download handler is the only place they can change. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)

## Tests that pin it

- `backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_AVerdictBelongsToOneProvider`: one row per provider and hash.
- `backend/internal/database/reputationstore_test.go#TestReputationStore_WritesNoNumbersAsNull`: the store writes NULL counts for states without counts.
- `backend/internal/database/known_test.go#TestAttachmentReputation_AcceptsTheKnownState`: the `known` state is accepted.
- `backend/internal/database/reputationstore_fetchedat_test.go#TestReputationStore_AnUnchangedVerdictStillMovesTheFetchTime`: a re-check that returns the same answer still moves `fetched_at`.
- `backend/internal/database/guest_attachment_cap_race_test.go#TestCreateGuestAttachment_ParallelUploadsCannotOvershootTheCap`: the guest cap under concurrency.
- `backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_AnAttachmentRacingTheCloseIsRefused`: the locked insert refuses a ticket closed after the pre-check.
- `backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender`: the download headers.
- `backend/internal/server/ticket_views_test.go#TestDownload_ProtectionsUnchanged`: the download's `Cache-Control: private, no-cache`.
- `backend/internal/server/handler_attachments_cc_test.go#TestUploadAttachment_CopyUploadsAsTheCopy`: a signed-in copy's upload names the copy row (`cc_id`) and stores its address (`cc_email`).
- `backend/internal/server/handler_guest_cc_upload_test.go#TestGuestUpload_CopyLinkSharesTheCap`: a copy's link upload takes the ticket's guest slot.
- `backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered`: the `Sec-Fetch-Dest` refusal.
- `backend/internal/server/handler_attachments_detection_test.go#TestUpload_HashAndTypeAreOfTheBytesAsUploaded`: the hash is of the bytes as uploaded.
- `backend/internal/domain/attachment/quarantine_test.go#TestQuarantine_WrapsTheSampleSoItCanBeRecoveredExactly`: the quarantine wrapper.
- `backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_UnwritableRefusesStaffUploadsAndTellsAdmins`: the storage probe.

## Rebuild checklist

- [x] Both tables are H2s (`attachments`, `attachment_reputation`)
- [x] Every column: type, null, default, constraints, introducing migration
- [x] Every index, foreign key (with ON DELETE), CHECK and trigger listed
- [x] Data-repair migrations explained (none here; 000023, 000054 and 000079 down behaviour stated)
- [x] Query files and store packages named
- [x] Chapters that use each table linked
- [x] Diagram matches the foreign keys
- [x] Blob location, content type and download headers stated
- [x] Which paths write a reputation row stated
- [x] C5 rules and edge cases numbered and cited
- [x] C8 tests named; C9 related ADR linked; C10 open questions written as callouts

## Open questions

Four points are open for the owner. The one disagreement between a comment and the code is raised as a callout under Edge case 7. The other facts:

- No column records whether a scan ran. A file that was scanned and passed, and a file that was not scanned (policy off or permissive), both have `virus_name` NULL (Rule 12, Edge case 6).
- `attachments.sha256` and `attachment_reputation.sha256` have no hex CHECK. The schema has none on either column (see [[schema-conventions]]).
- `ticket.Service.DeleteAttachment` has no production caller (Rule 19).
- `attachments.cc_email` is written on every copy upload and read into `Attachment.CCEmail`, but no response carries it, so no screen shows it at the pinned sha. DESIGN.md says only that an attachment through a CC's link records the CC (`attachments.cc_id`, `cc_email`).

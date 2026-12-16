---
title: Package attachment
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/attachment/**
design_sections:
  - Attachment scanning
migrations: []
openapi_tags:
  - Attachments
aliases: [attachment package]
---
# Package attachment

`backend/internal/domain/attachment`

## Responsibility

The package answers four questions about the bytes of an uploaded file, and does nothing else. What the content is (`Detect`), what it hashes to (`SHA256`), whether the content contradicts the name it was uploaded under (`IsMismatch`), and how a file is wrapped in a ZIP archive before it is stored (`Wrap`). Every function is a pure function of its input. The package has no HTTP, no database and no filesystem code. The upload handler decides what to do with the answers, and the store decides where the bytes go.

See also [[pkg-attempt]] for the attempt package that holds the counted-attempt outcome type.

## Imports

- Allowed: the standard library, `github.com/gabriel-vasile/mimetype` (content detection) and `github.com/yeka/zip` (a ZIP writer that supports the legacy encryption method). No other module package.
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, `internal/antivirus` and any other infrastructure package. The virus scan is in `internal/antivirus`, not here. See [[layering-and-dependencies]].

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Detect` | func | The content's canonical extension, with a leading dot and in lower case, and its bare MIME type. Unrecognised content returns an empty extension and `application/octet-stream` (src: backend/internal/domain/attachment/detect.go#Detect) |
| `SHA256` | func | The hex SHA-256 of the bytes as uploaded (src: backend/internal/domain/attachment/hash.go#SHA256) |
| `IsMismatch` | func | Whether the content contradicts the claimed extension, after the three relaxations (src: backend/internal/domain/attachment/mismatch.go#IsMismatch) |
| `IsTextExtension` | func | Whether an extension is one of `.txt`, `.log`, `.csv` or `.md` (src: backend/internal/domain/attachment/mismatch.go#IsTextExtension) |
| `isInertText` | func | Whether a detected media type descends from `text/plain` in the detector's tree (src: backend/internal/domain/attachment/mismatch.go#isInertText) |
| `normaliseExt` | func | Lower-cases, adds the leading dot, and maps `.jpeg` to `.jpg` (src: backend/internal/domain/attachment/mismatch.go#normaliseExt) |
| `QuarantinePassword` | const | `infected`. It is published, and it protects nothing except against an on-access scanner (src: backend/internal/domain/attachment/quarantine.go#QuarantinePassword) |
| `Wrap` | func | A ZIP archive holding the bytes as one entry, with a password when one is given (src: backend/internal/domain/attachment/wrap.go#Wrap) |
| `entryName` | func | The uploaded name with forward and back slashes removed, or `attachment` when nothing is left (src: backend/internal/domain/attachment/wrap.go#entryName) |
| `newEntry` | func | Creates the entry. It writes the DOS date and time from the server's wall clock, sets the UTF-8 flag for a non-ASCII name, and applies the standard ZIP encryption when a password is given (src: backend/internal/domain/attachment/wrap.go#newEntry) |

## Rules

1. `Detect` reports the detector's own extension and the bare media type, without parameters. The extension is lower-cased. The function returns no error. (src: backend/internal/domain/attachment/detect.go#Detect) (test: backend/internal/domain/attachment/detect_test.go#TestDetect)
2. `SHA256` is taken over the bytes as uploaded. The handler calls it before it wraps the file. (src: backend/internal/domain/attachment/hash.go#SHA256) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (test: backend/internal/domain/attachment/hash_test.go#TestSHA256)
3. A claimed extension of empty string is a mismatch. (src: backend/internal/domain/attachment/mismatch.go#IsMismatch)

> [!question] No test pins this.
4. Two extensions are compared after `normaliseExt`, so `.JPEG` and `.jpeg` are the same, and `.jpeg` and `.jpg` are the same. (src: backend/internal/domain/attachment/mismatch.go#normaliseExt) (test: backend/internal/domain/attachment/mismatch_test.go#TestIsMismatch_NormalisesBothArguments) (test: backend/internal/domain/attachment/mismatch_test.go#TestIsMismatch)
5. When the detected media type is `application/octet-stream`, the content is a mismatch unless the claimed extension is one of the text extensions. A detector failure under a text name is not flagged. (src: backend/internal/domain/attachment/mismatch.go#IsMismatch) (test: backend/internal/domain/attachment/unrecognised_test.go#TestIsMismatch_UnrecognisedIsAboutTheMediaTypeNotTheExtension)
6. A claimed text extension accepts any content whose detected media type descends from `text/plain`, such as JSON, XML, NDJSON, vCard, SVG or HTML. A ZIP, and every type that descends from `application/zip`, is still a mismatch. A media type the detector's tree does not hold counts as text when it starts with `text/`. (src: backend/internal/domain/attachment/mismatch.go#isInertText) (test: backend/internal/domain/attachment/mismatch_test.go#TestIsMismatch_StructuredJSONAndXMLAreTextUnderATextName) (test: backend/internal/domain/attachment/mismatch_test.go#TestIsMismatch_AnArchiveUnderATextNameIsStillAContradiction)
7. A claimed binary extension whose content is text is a mismatch. (src: backend/internal/domain/attachment/mismatch.go#IsMismatch) (test: backend/internal/domain/attachment/mismatch_test.go#TestIsMismatch)
8. An executable detected under a text name is a mismatch, and so are the other formats the detector recognises that have no filename extension. (test: backend/internal/domain/attachment/unrecognised_test.go#TestIsMismatch_TwoExecutablesUnderATextNameAgree) (test: backend/internal/domain/attachment/unrecognised_test.go#TestIsMismatch_UnrecognisedIsAboutTheMediaTypeNotTheExtension)
9. `Wrap` writes one entry named with `entryName(filename)`. A slash or a backslash is removed from the name, so an uploaded path cannot become a path inside the archive. (src: backend/internal/domain/attachment/wrap.go#entryName) (test: backend/internal/domain/attachment/wrap_header_test.go#TestWrap_TheEntryNameCannotBeReadAsAPath)
10. A non-empty password makes `Wrap` use the standard ZIP encryption. An empty password writes an unencrypted entry. The entry is compressed with Deflate (`zip.Deflate` in `newEntry`). (src: backend/internal/domain/attachment/wrap.go#newEntry) (test: backend/internal/domain/attachment/quarantine_test.go#TestQuarantine_WrapsTheSampleSoItCanBeRecoveredExactly)
11. The entry's timestamp is the server's wall-clock time, packed in MS-DOS fields. (src: backend/internal/domain/attachment/wrap.go#newEntry) (test: backend/internal/domain/attachment/wrap_header_test.go#TestWrap_TheTimestampIsTheServersWallClock)
12. `QuarantinePassword` is `infected`. A test pins the constant by its literal value. (src: backend/internal/domain/attachment/quarantine.go#QuarantinePassword) (test: backend/internal/domain/attachment/quarantine_test.go#TestQuarantine_WrapsTheSampleSoItCanBeRecoveredExactly)

## Edge cases

1. Content that `Detect` cannot place, under a text name, is not a mismatch. (test: backend/internal/domain/attachment/unrecognised_test.go#TestIsMismatch_UnrecognisedIsAboutTheMediaTypeNotTheExtension)
2. A `.log` file that holds JSON, a `.txt` file that holds XML, and a `.txt` file that holds HTML are not mismatches for their text name. (src: backend/internal/domain/attachment/mismatch.go#isInertText) (test: backend/internal/domain/attachment/mismatch_test.go#TestIsMismatch_StructuredJSONAndXMLAreTextUnderATextName) (test: backend/internal/domain/attachment/mismatch_test.go#TestIsMismatch)
3. An archive, named `.txt`, is a mismatch. (test: backend/internal/domain/attachment/mismatch_test.go#TestIsMismatch_AnArchiveUnderATextNameIsStillAContradiction)
4. A `.pdf` file whose content is plain text is a mismatch, and so is a `.pdf` file whose content is HTML. (test: backend/internal/domain/attachment/mismatch_test.go#TestIsMismatch)

## Who calls it

- `backend/internal/server/handler_attachments.go` is the only non-test importer. `Server.storeUploadedAttachment` calls `Detect`, `SHA256`, `IsMismatch`, `IsTextExtension` and `Wrap`.
- On the path where the scanner identified a virus, the handler wraps the file with `QuarantinePassword` (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment). On the path where the name and content disagree and the instance does not accept the content, it wraps the file with no password. Both paths are decided in the handler, and their rules belong to [[attachment-scanning]] and [[attachment-upload-and-storage]].

## Tests

- `backend/internal/domain/attachment/detect_test.go`: `TestDetect`.
- `backend/internal/domain/attachment/hash_test.go`: `TestSHA256`, `TestSHA256_ReadsPastAnyPrefix`.
- `backend/internal/domain/attachment/mismatch_test.go`: `TestIsMismatch` (a table of claimed and detected pairs), `TestIsMismatch_NormalisesBothArguments`, `TestIsMismatch_StructuredJSONAndXMLAreTextUnderATextName`, `TestIsMismatch_AnArchiveUnderATextNameIsStillAContradiction`.
- `backend/internal/domain/attachment/unrecognised_test.go`: `TestIsMismatch_UnrecognisedIsAboutTheMediaTypeNotTheExtension`, `TestIsMismatch_TwoExecutablesUnderATextNameAgree`.
- `backend/internal/domain/attachment/quarantine_test.go`: `TestQuarantine_WrapsTheSampleSoItCanBeRecoveredExactly`.
- `backend/internal/domain/attachment/wrap_header_test.go`: `TestWrap_HeaderFieldsAReaderOutsideGoNeeds`, `TestWrap_TheEntryNameCannotBeReadAsAPath`, `TestWrap_TheTimestampIsTheServersWallClock`.

## Chapters it serves

- [[attachment-upload-and-storage]]: the upload path that calls these functions.
- [[attachment-scanning]]: the virus scan result that selects the quarantine wrap.
- [[attachment-download-only]]: why downloads are blobs and nothing is rendered.
- [[attachment-reputation]]: the hash the reputation check uses.
- [[data-attachments]] for the `attachments` table and the detected type and hash columns.
- [[adr-0004-attachments-download-only]] is the decision behind the download-only rule.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] Rule 3 (an empty claimed extension is a mismatch) has no test in the package. The code returns true before any comparison. Add a test, or confirm the handler never passes an empty extension.

> [!question] The `Wrap` comment says the password "protects nothing". The quarantine test pins the literal `infected`. A rebuild must keep the literal, because analysts' tooling expects it (the test says so).
